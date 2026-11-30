package resolver

import (
	"context"
	"encoding/hex"
	stderrors "errors"
	"strings"

	graphql "github.com/graph-gophers/graphql-go"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/auditevent"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/auditproof"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

/* AuditEvent query args */

// AuditEventConnectionQueryArgs are the arguments of every auditEvents connection. Only first and after are
// supported: the view always starts from the newest event and pages back in time.
type AuditEventConnectionQueryArgs struct {
	First              *int32
	After              *string
	TimeRangeStart     *graphql.Time
	TimeRangeEnd       *graphql.Time
	Actions            *[]string
	ActorID            *string
	ActorTypes         *[]string
	ResourceTypes      *[]string
	Results            *[]string
	AdminModeOnly      *bool
	TargetID           *graphql.ID
	RequestID          *string
	ActorIP            *string
	IncludeDescendants *bool
}

// AuditEventsQueryArgs are the arguments of the top-level auditEvents query.
type AuditEventsQueryArgs struct {
	AuditEventConnectionQueryArgs
	NamespacePath *string
}

func (args *AuditEventConnectionQueryArgs) toInput(ctx context.Context, namespacePath *string) (*auditevent.GetAuditEventsInput, error) {
	input := &auditevent.GetAuditEventsInput{
		NamespacePath: namespacePath,
		PageOptions:   &auditevent.PageOptions{First: args.First, After: args.After},
		Filter:        &auditevent.EventFilter{},
	}

	if args.TimeRangeStart != nil {
		input.Filter.TimeRangeStart = &args.TimeRangeStart.Time
	}

	if args.TimeRangeEnd != nil {
		input.Filter.TimeRangeEnd = &args.TimeRangeEnd.Time
	}

	if args.Actions != nil {
		for _, action := range *args.Actions {
			input.Filter.Actions = append(input.Filter.Actions, audit.Action(action))
		}
	}

	if args.ActorID != nil {
		actorID, err := auditActorRecordID(ctx, *args.ActorID)
		if err != nil {
			return nil, err
		}
		input.Filter.ActorID = &actorID
	}

	// The enums are the catalog's values in UPPER_SNAKE form.
	for _, actorType := range ptrSlice(args.ActorTypes) {
		input.Filter.ActorTypes = append(input.Filter.ActorTypes, audit.ActorType(strings.ToLower(actorType)))
	}
	for _, resourceType := range ptrSlice(args.ResourceTypes) {
		input.Filter.ResourceTypes = append(input.Filter.ResourceTypes, audit.TargetType(strings.ToLower(resourceType)))
	}
	for _, result := range ptrSlice(args.Results) {
		input.Filter.OutcomeResults = append(input.Filter.OutcomeResults, audit.OutcomeResult(strings.ToLower(result)))
	}

	if args.AdminModeOnly != nil {
		input.Filter.AdminModeOnly = *args.AdminModeOnly
	}

	if args.TargetID != nil {
		targetID, err := auditTargetRecordID(ctx, string(*args.TargetID))
		if err != nil {
			return nil, err
		}
		input.Filter.TargetID = &targetID
	}

	input.Filter.RequestID = args.RequestID
	input.Filter.ActorIP = args.ActorIP
	input.Filter.IncludeDescendants = args.IncludeDescendants

	return input, nil
}

// auditActorRecordID returns the record ID of an actor filter, which must be the global ID or TRN of a principal:
// a user, service account, job or VCS provider.
func auditActorRecordID(ctx context.Context, value string) (string, error) {
	globalID, err := auditFilterGlobalID(ctx, "actorId", value)
	if err != nil {
		return "", err
	}
	for _, modelType := range models.ActorModelTypes() {
		if modelType.GIDCode() == globalID.Code {
			return globalID.ID, nil
		}
	}
	return "", errors.New("actorId must be the global ID or TRN of a user, service account, job or VCS provider", errors.WithErrorCode(errors.EInvalid))
}

// auditTargetRecordID returns the record ID of a target filter, which must be the global ID or TRN of a resource
// of a catalog target type.
func auditTargetRecordID(ctx context.Context, value string) (string, error) {
	globalID, err := auditFilterGlobalID(ctx, "targetId", value)
	if err != nil {
		return "", err
	}
	for _, modelType := range auditTargetModelTypes {
		if modelType.GIDCode() == globalID.Code {
			return globalID.ID, nil
		}
	}
	return "", errors.New("targetId must be the global ID or TRN of a resource that can be an audit event target", errors.WithErrorCode(errors.EInvalid))
}

// auditFilterGlobalID returns the global ID an ID filter names, given as a global ID or a TRN; a record's bare
// UUID is refused. A global ID is only parsed, so it also finds the events of a resource that has since been
// deleted. A TRN is a path, so it is resolved to its resource, which must still exist and be visible to the caller.
func auditFilterGlobalID(ctx context.Context, field string, value string) (*gid.GlobalID, error) {
	if !trn.IsTRN(value) {
		globalID, err := gid.ParseGlobalID(value)
		if err != nil {
			return nil, errors.New("%s must be a global ID or TRN", field, errors.WithErrorCode(errors.EInvalid))
		}
		return globalID, nil
	}

	model, err := getServiceCatalog(ctx).FetchModel(ctx, value)
	if err != nil {
		return nil, err
	}
	return gid.NewGlobalID(model.GetModelType(), model.GetID()), nil
}

func ptrSlice(values *[]string) []string {
	if values == nil {
		return nil
	}
	return *values
}

/* Query and field resolvers */

// AuditEvents resolves a group's audit events: the group and everything under it.
func (r *GroupResolver) AuditEvents(ctx context.Context, args *AuditEventConnectionQueryArgs) (*AuditEventConnectionResolver, error) {
	input, err := args.toInput(ctx, &r.group.FullPath)
	if err != nil {
		return nil, err
	}

	result, err := getServiceCatalog(ctx).AuditEventService.GetAuditEvents(ctx, input)
	if err != nil {
		return nil, err
	}
	return newAuditEventConnectionResolver(result)
}

// AuditEvents resolves a workspace's audit events.
func (r *WorkspaceResolver) AuditEvents(ctx context.Context, args *AuditEventConnectionQueryArgs) (*AuditEventConnectionResolver, error) {
	input, err := args.toInput(ctx, &r.workspace.FullPath)
	if err != nil {
		return nil, err
	}

	result, err := getServiceCatalog(ctx).AuditEventService.GetAuditEvents(ctx, input)
	if err != nil {
		return nil, err
	}
	return newAuditEventConnectionResolver(result)
}

func auditEventsQuery(ctx context.Context, args *AuditEventsQueryArgs) (*AuditEventConnectionResolver, error) {
	input, err := args.toInput(ctx, args.NamespacePath)
	if err != nil {
		return nil, err
	}

	result, err := getServiceCatalog(ctx).AuditEventService.GetAuditEvents(ctx, input)
	if err != nil {
		return nil, err
	}
	return newAuditEventConnectionResolver(result)
}

func auditEventActionsQuery() []string {
	actions := audit.Actions()
	result := make([]string, len(actions))
	for i, action := range actions {
		result[i] = string(action)
	}
	return result
}

/* AuditEvent connection */

// AuditEventConnectionResolver resolves an audit event connection. It has no totalCount: counting a large
// subtree means reading every row.
type AuditEventConnectionResolver struct {
	connection Connection
}

func newAuditEventConnectionResolver(result *db.AuditEventsResult) (*AuditEventConnectionResolver, error) {
	events := result.Events

	edges := make([]Edge, len(events))
	for i, event := range events {
		edges[i] = Edge{CursorFunc: result.PageInfo.Cursor, Node: event}
	}

	pageInfo := PageInfo{
		HasNextPage:     result.PageInfo.HasNextPage,
		HasPreviousPage: result.PageInfo.HasPreviousPage,
	}

	if len(events) > 0 {
		var err error
		if pageInfo.StartCursor, err = result.PageInfo.Cursor(&events[0]); err != nil {
			return nil, err
		}
		if pageInfo.EndCursor, err = result.PageInfo.Cursor(&events[len(events)-1]); err != nil {
			return nil, err
		}
	}

	return &AuditEventConnectionResolver{connection: Connection{PageInfo: pageInfo, Edges: edges}}, nil
}

// PageInfo resolver
func (r *AuditEventConnectionResolver) PageInfo() *PageInfoResolver {
	return &PageInfoResolver{pageInfo: r.connection.PageInfo}
}

// Edges resolver
func (r *AuditEventConnectionResolver) Edges() *[]*AuditEventEdgeResolver {
	resolvers := make([]*AuditEventEdgeResolver, len(r.connection.Edges))
	for i, edge := range r.connection.Edges {
		resolvers[i] = &AuditEventEdgeResolver{edge: edge}
	}
	return &resolvers
}

// AuditEventEdgeResolver resolves an audit event edge.
type AuditEventEdgeResolver struct {
	edge Edge
}

// Cursor returns the opaque cursor.
func (r *AuditEventEdgeResolver) Cursor() (string, error) {
	event, ok := r.edge.Node.(models.AuditEvent)
	if !ok {
		return "", errors.New("failed to convert node type")
	}
	cursor, err := r.edge.CursorFunc(&event)
	if err != nil {
		return "", err
	}
	return *cursor, nil
}

// Node resolver
func (r *AuditEventEdgeResolver) Node() (*AuditEventResolver, error) {
	event, ok := r.edge.Node.(models.AuditEvent)
	if !ok {
		return nil, errors.New("failed to convert node type")
	}
	return newAuditEventResolver(&event)
}

/* AuditEvent */

// AuditEventResolver resolves an audit event from its stored bytes.
type AuditEventResolver struct {
	event  *models.AuditEvent
	parsed *audit.Event
}

func newAuditEventResolver(event *models.AuditEvent) (*AuditEventResolver, error) {
	parsed, err := audit.ParseEvent(event.EventBytes)
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse audit event %s", event.Metadata.ID)
	}
	return &AuditEventResolver{event: event, parsed: parsed}, nil
}

// ID resolver
func (r *AuditEventResolver) ID() graphql.ID {
	return graphql.ID(r.event.GetGlobalID())
}

// Metadata resolver
func (r *AuditEventResolver) Metadata() *MetadataResolver {
	return &MetadataResolver{metadata: &r.event.Metadata}
}

// AuditLog resolves the log the event is in. It is null when the caller can't view the log, as for a subgroup
// member reading its subgroup's events.
func (r *AuditEventResolver) AuditLog(ctx context.Context) (*AuditLogResolver, error) {
	log, err := loadAuditLog(ctx, r.event.LogID)
	if err != nil {
		return nil, nilIfNotFoundOrForbidden(err)
	}

	return &AuditLogResolver{log: log}, nil
}

// LogIndex resolver
func (r *AuditEventResolver) LogIndex() Int64 {
	return Int64(r.event.LogIndex)
}

// OccurredAt resolver
func (r *AuditEventResolver) OccurredAt() graphql.Time {
	return graphql.Time{Time: r.event.OccurredAt}
}

// SequencedAt resolver
func (r *AuditEventResolver) SequencedAt() graphql.Time {
	return graphql.Time{Time: *r.event.Metadata.CreationTimestamp}
}

// Action resolver
func (r *AuditEventResolver) Action() string {
	return string(r.parsed.Action)
}

// Actor resolves the principal by its opaque ID through the usual data loaders, so a principal that still
// exists is shown with its current identity and no user_pii envelope is read. Service accounts, jobs and VCS
// providers also carry the TRN snapshot recorded with the event, which still names a deleted principal.
func (r *AuditEventResolver) Actor() *ActorResolver {
	switch r.parsed.Actor.Type {
	case audit.ActorTypeUser:
		return newActorResolver(models.NewUserActor(r.parsed.Actor.ID))
	case audit.ActorTypeServiceAccount:
		return newActorResolver(models.NewServiceAccountActor(r.parsed.Actor.ID).WithTRN(r.parsed.Actor.TRNSnapshot))
	case audit.ActorTypeJob:
		return newActorResolver(models.NewJobActor(r.parsed.Actor.ID).WithTRN(r.parsed.Actor.TRNSnapshot))
	case audit.ActorTypeVCSProvider:
		return newActorResolver(models.NewVCSProviderActor(r.parsed.Actor.ID).WithTRN(r.parsed.Actor.TRNSnapshot))
	case audit.ActorTypeSystem:
		return newActorResolver(models.SystemActor())
	case audit.ActorTypeSCIM:
		return newActorResolver(models.SCIMActor())
	case audit.ActorTypeFederatedRegistry:
		return newActorResolver(models.FederatedRegistryActor())
	default:
		return nil
	}
}

// AuthMethod resolver
func (r *AuditEventResolver) AuthMethod() string {
	return toGraphqlEnum(string(r.parsed.Actor.Auth.Method))
}

// AdminMode resolver
func (r *AuditEventResolver) AdminMode() bool {
	return r.parsed.Actor.Auth.AdminMode
}

// Targets resolver
func (r *AuditEventResolver) Targets() []*AuditEventTargetResolver {
	targets := make([]*AuditEventTargetResolver, len(r.parsed.Targets))
	for i := range r.parsed.Targets {
		targets[i] = &AuditEventTargetResolver{target: &r.parsed.Targets[i]}
	}
	return targets
}

// Outcome resolver
func (r *AuditEventResolver) Outcome() *AuditEventOutcomeResolver {
	return &AuditEventOutcomeResolver{outcome: &r.parsed.Outcome}
}

// NamespacePathSnapshot resolver
func (r *AuditEventResolver) NamespacePathSnapshot() *string {
	return optionalString(r.parsed.NamespacePathSnapshot)
}

// CurrentNamespacePath resolves the current path of the event's group or workspace. It is null when the
// namespace has been deleted or the caller can't view it.
func (r *AuditEventResolver) CurrentNamespacePath(ctx context.Context) (*string, error) {
	lineageIDs := r.event.LineageIDs
	if len(lineageIDs) == 0 {
		return nil, nil
	}

	// The last lineage entry is the event's namespace: its group, or its workspace when it's not the group.
	namespaceID := lineageIDs[len(lineageIDs)-1]

	if r.event.GroupID != nil && *r.event.GroupID == namespaceID {
		group, err := loadGroup(ctx, namespaceID)
		if err != nil {
			return nil, nilIfNotFoundOrForbidden(err)
		}
		return &group.FullPath, nil
	}

	workspace, err := loadWorkspace(ctx, namespaceID)
	if err != nil {
		return nil, nilIfNotFoundOrForbidden(err)
	}
	return &workspace.FullPath, nil
}

// Request resolves the request the action was made in. The event stores the request ID at the top level and the
// IP and user agent in a request object only machine actors have; GraphQL groups them.
func (r *AuditEventResolver) Request() *AuditEventRequestResolver {
	if r.parsed.RequestID == "" && r.parsed.Request == nil {
		return nil
	}
	return &AuditEventRequestResolver{id: r.parsed.RequestID, metadata: r.parsed.Request}
}

// DetailsSchema resolver
func (r *AuditEventResolver) DetailsSchema() *string {
	return optionalString(r.parsed.DetailsSchema)
}

// Details resolves the event's details as the type of the details schema they were written with. A schema this
// API doesn't know resolves to null rather than failing the event, since canonicalJson still has them.
func (r *AuditEventResolver) Details() (*AuditEventDetailsResolver, error) {
	details, err := audit.ParseDetails(r.parsed.DetailsSchema, r.parsed.Details)
	if err != nil {
		if stderrors.Is(err, audit.ErrUnknownDetailsSchema) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to parse details of audit event %s", r.event.Metadata.ID)
	}
	return newAuditEventDetailsResolver(details), nil
}

// CanonicalJSON returns the stored canonical bytes.
func (r *AuditEventResolver) CanonicalJSON() string {
	return string(r.event.EventBytes)
}

// EventHash resolver
func (r *AuditEventResolver) EventHash() string {
	return hex.EncodeToString(r.event.EventHash)
}

// auditTargetModelTypes maps each catalog target type to the model type of its resource, for its global ID.
var auditTargetModelTypes = map[audit.TargetType]types.ModelType{
	"announcement":                       types.AnnouncementModelType,
	"asym_signing_key":                   types.AsymSigningKeyModelType,
	"audit_log":                          types.AuditLogModelType,
	"cleanup_policy":                     types.CleanupPolicyModelType,
	"configuration_version":              types.ConfigurationVersionModelType,
	"email_suppression":                  types.EmailSuppressionModelType,
	"federated_registry":                 types.FederatedRegistryModelType,
	"gpg_key":                            types.GPGKeyModelType,
	"group":                              types.GroupModelType,
	"job":                                types.JobModelType,
	"maintenance_mode":                   types.MaintenanceModeModelType,
	"managed_identity":                   types.ManagedIdentityModelType,
	"managed_identity_access_rule":       types.ManagedIdentityAccessRuleModelType,
	"namespace_membership":               types.NamespaceMembershipModelType,
	"package":                            types.PackageModelType,
	"package_version":                    types.PackageVersionModelType,
	"policy":                             types.PolicyModelType,
	"resource_limit":                     types.ResourceLimitModelType,
	"role":                               types.RoleModelType,
	"run":                                types.RunModelType,
	"run_gate":                           types.RunGateModelType,
	"runner":                             types.RunnerModelType,
	"runner_session":                     types.RunnerSessionModelType,
	"service_account":                    types.ServiceAccountModelType,
	"state_version":                      types.StateVersionModelType,
	"team":                               types.TeamModelType,
	"terraform_module":                   types.TerraformModuleModelType,
	"terraform_module_attestation":       types.TerraformModuleAttestationModelType,
	"terraform_module_version":           types.TerraformModuleVersionModelType,
	"terraform_provider":                 types.TerraformProviderModelType,
	"terraform_provider_platform":        types.TerraformProviderPlatformModelType,
	"terraform_provider_platform_mirror": types.TerraformProviderPlatformMirrorModelType,
	"terraform_provider_version":         types.TerraformProviderVersionModelType,
	"terraform_provider_version_mirror":  types.TerraformProviderVersionMirrorModelType,
	"user":                               types.UserModelType,
	"user_session":                       types.UserSessionModelType,
	"variable":                           types.VariableModelType,
	"vcs_provider":                       types.VCSProviderModelType,
	"workspace":                          types.WorkspaceModelType,
	"workspace_role_binding":             types.WorkspaceRoleBindingModelType,
	"workspace_vcs_provider_link":        types.WorkspaceVCSProviderLinkModelType,
}

// AuditEventTargetResolver resolves an audit event target.
type AuditEventTargetResolver struct {
	target *audit.Target
}

// Type resolver
func (r *AuditEventTargetResolver) Type() string {
	return toGraphqlEnum(string(r.target.Type))
}

// ResourceID resolves the target's global ID. Every catalog target type has a model type, which a test
// checks; an ID of a type without one is returned as recorded rather than failing the event.
func (r *AuditEventTargetResolver) ResourceID() graphql.ID {
	modelType, ok := auditTargetModelTypes[r.target.Type]
	if !ok {
		return graphql.ID(r.target.ID)
	}
	return graphql.ID(gid.ToGlobalID(modelType, r.target.ID))
}

// Name resolver
func (r *AuditEventTargetResolver) Name() *string {
	return optionalString(r.target.Name)
}

// GroupPath resolver
func (r *AuditEventTargetResolver) GroupPath() *string {
	return optionalString(r.target.GroupPath)
}

// AuditEventOutcomeResolver resolves an audit event outcome.
type AuditEventOutcomeResolver struct {
	outcome *audit.Outcome
}

// Result resolver
func (r *AuditEventOutcomeResolver) Result() string {
	return toGraphqlEnum(string(r.outcome.Result))
}

// Reason resolver
func (r *AuditEventOutcomeResolver) Reason() *string {
	return optionalString(toGraphqlEnum(r.outcome.Reason))
}

// AuditEventRequestResolver resolves the request an action was made in.
type AuditEventRequestResolver struct {
	// metadata is the event's request object, nil for user actors.
	metadata *audit.Request
	id       string
}

// ID resolver
func (r *AuditEventRequestResolver) ID() *string {
	return optionalString(r.id)
}

// IP resolver
func (r *AuditEventRequestResolver) IP() *string {
	if r.metadata == nil {
		return nil
	}
	return optionalString(r.metadata.IP)
}

// UserAgent resolver
func (r *AuditEventRequestResolver) UserAgent() *string {
	if r.metadata == nil {
		return nil
	}
	return optionalString(r.metadata.UserAgent)
}

// AuditEventActorPIIResolver resolves a user actor's decrypted personal data.
type AuditEventActorPIIResolver struct {
	pii *audit.ActorPII
}

// Username resolver
func (r *AuditEventActorPIIResolver) Username() *string {
	return optionalString(r.pii.Username)
}

// Email resolver
func (r *AuditEventActorPIIResolver) Email() *string {
	return optionalString(r.pii.Email)
}

// IP resolver
func (r *AuditEventActorPIIResolver) IP() *string {
	return optionalString(r.pii.IP)
}

// UserAgent resolver
func (r *AuditEventActorPIIResolver) UserAgent() *string {
	return optionalString(r.pii.UserAgent)
}

func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// nilIfNotFoundOrForbidden turns a lookup of a deleted or hidden resource into a null field.
func nilIfNotFoundOrForbidden(err error) error {
	switch errors.ErrorCode(err) {
	case errors.ENotFound, errors.EForbidden:
		return nil
	default:
		return err
	}
}

/* AuditEvent verification */

// AuditEventVerificationResolver resolves the server's check of an event against its log's latest signed
// checkpoint.
type AuditEventVerificationResolver struct {
	result *auditproof.EventVerification
}

// Verified resolver
func (r *AuditEventVerificationResolver) Verified() bool {
	return r.result.Verified
}

// Failure resolver
func (r *AuditEventVerificationResolver) Failure() *string {
	if r.result.Verified {
		return nil
	}
	return &r.result.Failure
}

// TreeSize resolver
func (r *AuditEventVerificationResolver) TreeSize() Int64 {
	return Int64(r.result.TreeSize)
}

// SignedAt resolver
func (r *AuditEventVerificationResolver) SignedAt() *graphql.Time {
	if !r.result.Verified {
		return nil
	}
	return &graphql.Time{Time: r.result.SignedAt}
}

/* VerifyAuditEvent mutation */

// VerifyAuditEventInput is the input for verifying an audit event.
type VerifyAuditEventInput struct {
	ClientMutationID *string
	// ID is the event's global ID or TRN.
	ID string
}

// VerifyAuditEventPayload is the result of verifying an audit event.
type VerifyAuditEventPayload struct {
	ClientMutationID *string
	Problems         []Problem
	verification     *auditproof.EventVerification
}

// VerifyAuditEventPayloadResolver resolves a VerifyAuditEventPayload.
type VerifyAuditEventPayloadResolver struct {
	VerifyAuditEventPayload
}

// Verification resolver
func (r *VerifyAuditEventPayloadResolver) Verification() *AuditEventVerificationResolver {
	if r.verification == nil {
		return nil
	}
	return &AuditEventVerificationResolver{result: r.verification}
}

func handleVerifyAuditEventMutationProblem(e error, clientMutationID *string) (*VerifyAuditEventPayloadResolver, error) {
	problem, err := buildProblem(e)
	if err != nil {
		return nil, err
	}
	payload := VerifyAuditEventPayload{ClientMutationID: clientMutationID, Problems: []Problem{*problem}}
	return &VerifyAuditEventPayloadResolver{VerifyAuditEventPayload: payload}, nil
}

// verifyAuditEventMutation checks on the server that an event is in its log's latest signed checkpoint. It changes
// nothing; it is a mutation because each call does the check afresh, rather than reading a stored result.
func verifyAuditEventMutation(ctx context.Context, input *VerifyAuditEventInput) (*VerifyAuditEventPayloadResolver, error) {
	serviceCatalog := getServiceCatalog(ctx)

	eventID, err := serviceCatalog.FetchModelID(ctx, input.ID)
	if err != nil {
		return nil, err
	}

	verification, err := serviceCatalog.AuditProofService.VerifyEvent(ctx, eventID)
	if err != nil {
		return nil, err
	}

	payload := VerifyAuditEventPayload{ClientMutationID: input.ClientMutationID, Problems: []Problem{}, verification: verification}
	return &VerifyAuditEventPayloadResolver{VerifyAuditEventPayload: payload}, nil
}

/* DecryptAuditEventActorPII mutation */

// DecryptAuditEventActorPIIInput is the input for decrypting a user actor's personal data recorded with an event.
type DecryptAuditEventActorPIIInput struct {
	ClientMutationID *string
	// ID is the event's global ID or TRN.
	ID string
}

// DecryptAuditEventActorPIIPayload is the decrypted personal data of an event's user actor.
type DecryptAuditEventActorPIIPayload struct {
	ClientMutationID *string
	Problems         []Problem
	pii              *audit.ActorPII
}

// DecryptAuditEventActorPIIPayloadResolver resolves a DecryptAuditEventActorPIIPayload.
type DecryptAuditEventActorPIIPayloadResolver struct {
	DecryptAuditEventActorPIIPayload
}

// ActorPii resolver
func (r *DecryptAuditEventActorPIIPayloadResolver) ActorPii() *AuditEventActorPIIResolver {
	if r.pii == nil {
		return nil
	}
	return &AuditEventActorPIIResolver{pii: r.pii}
}

func handleDecryptAuditEventActorPIIMutationProblem(e error, clientMutationID *string) (*DecryptAuditEventActorPIIPayloadResolver, error) {
	problem, err := buildProblem(e)
	if err != nil {
		return nil, err
	}
	payload := DecryptAuditEventActorPIIPayload{ClientMutationID: clientMutationID, Problems: []Problem{*problem}}
	return &DecryptAuditEventActorPIIPayloadResolver{DecryptAuditEventActorPIIPayload: payload}, nil
}

// decryptAuditEventActorPIIMutation decrypts the personal data recorded with an event's user actor. It changes
// nothing; it is a mutation so that reading personal data is an explicit action for one event, never a field a
// page of events returns.
func decryptAuditEventActorPIIMutation(ctx context.Context, input *DecryptAuditEventActorPIIInput) (*DecryptAuditEventActorPIIPayloadResolver, error) {
	serviceCatalog := getServiceCatalog(ctx)

	eventID, err := serviceCatalog.FetchModelID(ctx, input.ID)
	if err != nil {
		return nil, err
	}

	pii, err := serviceCatalog.AuditEventService.DecryptActorPII(ctx, eventID)
	if err != nil {
		return nil, err
	}

	payload := DecryptAuditEventActorPIIPayload{ClientMutationID: input.ClientMutationID, Problems: []Problem{}, pii: pii}
	return &DecryptAuditEventActorPIIPayloadResolver{DecryptAuditEventActorPIIPayload: payload}, nil
}
