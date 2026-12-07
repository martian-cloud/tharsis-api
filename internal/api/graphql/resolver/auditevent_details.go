package resolver

import (
	"context"
	"slices"
	"strings"

	graphql "github.com/graph-gophers/graphql-go"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

/* AuditEvent details: the recorded fields typed by core/audit's DescribeDetails, with references' resources queued
as the details are built so those of every event on a page load in one batch. */

// AuditEventDetails resolves an event's details.
type AuditEventDetails struct {
	Fields        []*AuditEventDetailField
	Changes       []*AuditEventDetailChange
	ChangedFields []string
}

// AuditEventDetailField resolves a recorded field. A nil Value is a recorded null.
type AuditEventDetailField struct {
	Name  string
	Value *AuditEventDetailValueResolver
}

// AuditEventDetailChange resolves a field an update recorded a previous value for.
type AuditEventDetailChange struct {
	Name     string
	Previous *AuditEventDetailValueResolver
	Current  *AuditEventDetailValueResolver
	Summary  bool
}

// AuditEventDetailValueResolver resolves the AuditEventDetailValue union.
type AuditEventDetailValueResolver struct {
	result any
}

// AuditEventStringValue is a recorded string.
type AuditEventStringValue struct{ String string }

// AuditEventBooleanValue is a recorded boolean.
type AuditEventBooleanValue struct{ Boolean bool }

// AuditEventIntegerValue is a recorded integer.
type AuditEventIntegerValue struct{ Integer Int64 }

// AuditEventTimeValue is a recorded time.
type AuditEventTimeValue struct{ Time graphql.Time }

// AuditEventEnumValue is a recorded value of one of a schema's enums.
type AuditEventEnumValue struct{ Enum string }

// AuditEventListValue is a recorded list.
type AuditEventListValue struct {
	Items []*AuditEventDetailValueResolver
}

// AuditEventObjectValue is a recorded object.
type AuditEventObjectValue struct {
	Fields []*AuditEventDetailField
}

// AuditEventReferenceValue is a recorded ID of a resource.
type AuditEventReferenceValue struct {
	ResourceType string
	ResourceID   graphql.ID
	wait         func() *NodeResolver
}

// Resource resolves the resource, or null when it has been deleted or the caller can't view it.
func (r *AuditEventReferenceValue) Resource() *NodeResolver {
	if r.wait == nil {
		return nil
	}
	return r.wait()
}

// ToAuditEventStringValue resolver
func (r *AuditEventDetailValueResolver) ToAuditEventStringValue() (*AuditEventStringValue, bool) {
	v, ok := r.result.(*AuditEventStringValue)
	return v, ok
}

// ToAuditEventBooleanValue resolver
func (r *AuditEventDetailValueResolver) ToAuditEventBooleanValue() (*AuditEventBooleanValue, bool) {
	v, ok := r.result.(*AuditEventBooleanValue)
	return v, ok
}

// ToAuditEventIntegerValue resolver
func (r *AuditEventDetailValueResolver) ToAuditEventIntegerValue() (*AuditEventIntegerValue, bool) {
	v, ok := r.result.(*AuditEventIntegerValue)
	return v, ok
}

// ToAuditEventTimeValue resolver
func (r *AuditEventDetailValueResolver) ToAuditEventTimeValue() (*AuditEventTimeValue, bool) {
	v, ok := r.result.(*AuditEventTimeValue)
	return v, ok
}

// ToAuditEventEnumValue resolver
func (r *AuditEventDetailValueResolver) ToAuditEventEnumValue() (*AuditEventEnumValue, bool) {
	v, ok := r.result.(*AuditEventEnumValue)
	return v, ok
}

// ToAuditEventReferenceValue resolver
func (r *AuditEventDetailValueResolver) ToAuditEventReferenceValue() (*AuditEventReferenceValue, bool) {
	v, ok := r.result.(*AuditEventReferenceValue)
	return v, ok
}

// ToAuditEventListValue resolver
func (r *AuditEventDetailValueResolver) ToAuditEventListValue() (*AuditEventListValue, bool) {
	v, ok := r.result.(*AuditEventListValue)
	return v, ok
}

// ToAuditEventObjectValue resolver
func (r *AuditEventDetailValueResolver) ToAuditEventObjectValue() (*AuditEventObjectValue, bool) {
	v, ok := r.result.(*AuditEventObjectValue)
	return v, ok
}

// buildAuditEventDetails builds the details of an event. loadResources queues the load of every resource they
// reference, which is skipped when the query selects no resource, since the details cost nothing.
func buildAuditEventDetails(ctx context.Context, event *audit.Event, loadResources bool) *AuditEventDetails {
	details := &AuditEventDetails{
		Fields:        []*AuditEventDetailField{},
		Changes:       []*AuditEventDetailChange{},
		ChangedFields: []string{},
	}

	described, err := audit.DescribeDetails(event.DetailsSchema, event.Details)
	if err != nil {
		// The details passed the catalog when they were written, so this is a bug; canonicalJson still has them.
		if log := getLogger(ctx); log != nil {
			log.WithContextFields(ctx).Errorf("failed to read the details of audit event %s: %v", event.EventID, err)
		}
		return details
	}

	b := &detailsBuilder{ctx: ctx, eventID: event.EventID, loadResources: loadResources}
	details.Fields = b.fields(described.Fields)
	for _, change := range described.Changes {
		details.Changes = append(details.Changes, &AuditEventDetailChange{
			Name:     change.Name,
			Previous: b.value(change.Previous),
			Current:  b.value(change.Current),
			Summary:  change.Summary,
		})
	}
	details.ChangedFields = described.ChangedFields
	return details
}

type detailsBuilder struct {
	ctx           context.Context
	eventID       string
	loadResources bool
}

func (b *detailsBuilder) fields(fields []audit.DetailField) []*AuditEventDetailField {
	resolved := make([]*AuditEventDetailField, len(fields))
	for i, field := range fields {
		resolved[i] = &AuditEventDetailField{Name: field.Name, Value: b.value(field.Value)}
	}
	return resolved
}

func (b *detailsBuilder) value(value *audit.DetailValue) *AuditEventDetailValueResolver {
	if value == nil {
		return nil
	}

	var result any
	switch value.Kind {
	case audit.DetailValueBoolean:
		result = &AuditEventBooleanValue{Boolean: value.Boolean}
	case audit.DetailValueInteger:
		result = &AuditEventIntegerValue{Integer: Int64(value.Integer)}
	case audit.DetailValueTime:
		result = &AuditEventTimeValue{Time: graphql.Time{Time: value.Time}}
	case audit.DetailValueEnum:
		result = &AuditEventEnumValue{Enum: value.Text}
	case audit.DetailValueReference:
		result = b.reference(value.ResourceType, value.Text)
	case audit.DetailValueList:
		list := &AuditEventListValue{Items: []*AuditEventDetailValueResolver{}}
		for _, item := range value.Items {
			// A null in a list isn't representable, and the catalog's lists hold none.
			if item != nil {
				list.Items = append(list.Items, b.value(item))
			}
		}
		result = list
	case audit.DetailValueObject:
		result = &AuditEventObjectValue{Fields: b.fields(value.Fields)}
	default:
		result = &AuditEventStringValue{String: value.Text}
	}
	return &AuditEventDetailValueResolver{result: result}
}

// reference returns a reference to a resource, with its load queued. A failed load other than not found or
// forbidden is logged rather than failing the details: they're non-null, and the batch is shared with every event
// resolved alongside this one.
func (b *detailsBuilder) reference(resourceType trn.Type, id string) *AuditEventReferenceValue {
	reference := &AuditEventReferenceValue{ResourceType: string(resourceType), ResourceID: graphql.ID(id)}
	modelType, ok := types.ModelTypeForTRNType(resourceType)
	if !ok {
		return reference
	}
	reference.ResourceID = graphql.ID(gid.ToGlobalID(modelType, id))

	if b.loadResources {
		reference.wait = queueAuditResource(b.ctx, resourceType, id, b.eventID)
	}
	return reference
}

// queueAuditResource queues the load of a resource an audit event names, and returns a function that waits for
// it, or nil for a type that isn't loaded. The resource is null when it's gone or the caller can't view it. Any
// other failure is logged rather than failing the event, since the batch is shared with the events resolved
// alongside it.
func queueAuditResource(ctx context.Context, resourceType trn.Type, id string, eventID string) func() *NodeResolver {
	queue, ok := resourceQueues[resourceType]
	if !ok {
		return nil
	}
	wait := queue(ctx, id)
	return func() *NodeResolver {
		model, err := wait()
		if err != nil {
			if err = nilIfNotFoundOrForbidden(err); err != nil {
				if log := getLogger(ctx); log != nil {
					log.WithContextFields(ctx).Errorf("failed to load %s %s named by audit event %s: %v", resourceType, id, eventID, err)
				}
			}
			return nil
		}
		return &NodeResolver{result: model}
	}
}

// queueModel adapts a queue function to queue a model for a Node.
func queueModel[M any](queue func(context.Context, string) func() (*M, error)) func(context.Context, string) func() (any, error) {
	return func(ctx context.Context, id string) func() (any, error) {
		wait := queue(ctx, id)
		return func() (any, error) {
			model, err := wait()
			if err != nil {
				return nil, err
			}
			return model, nil
		}
	}
}

// resourceQueues are the queue functions of the resource types details reference. A reference of another type
// resolves its ID, with no resource.
var resourceQueues = map[trn.Type]func(context.Context, string) func() (any, error){
	trn.TypeUser:                 queueModel(queueUser),
	trn.TypeServiceAccount:       queueModel(queueServiceAccount),
	trn.TypeTeam:                 queueModel(queueTeam),
	trn.TypeGroup:                queueModel(queueGroup),
	trn.TypeRole:                 queueModel(queueRole),
	trn.TypeRun:                  queueModel(queueRun),
	trn.TypePolicy:               queueModel(queuePolicy),
	trn.TypeFederatedRegistry:    queueModel(queueFederatedRegistry),
	trn.TypeManagedIdentity:      queueModel(queueManagedIdentity),
	trn.TypeConfigurationVersion: queueModel(queueConfigurationVersion),
	trn.TypeStateVersion:         queueModel(queueStateVersion),
	trn.TypeAuditLog:             queueModel(queueAuditLog),
	trn.TypeWorkspace:            queueModel(queueWorkspace),
	trn.TypeJob:                  queueModel(queueJob),
	trn.TypeRunner:               queueModel(queueRunner),
	trn.TypeVCSProvider:          queueModel(queueVCSProvider),
	trn.TypeTerraformModule:      queueModel(queueTerraformModule),
	trn.TypeTerraformProvider:    queueModel(queueTerraformProvider),
	trn.TypePackage:              queueModel(queuePackage),
	trn.TypeCleanupPolicy:        queueModel(queueCleanupPolicy),
	trn.TypeNamespaceMembership:  queueModel(queueNamespaceMembership),
	trn.TypeVariable:             queueModel(queueVariable),
}

// selectsResource reports whether a query selects a reference's resource anywhere under the details.
func selectsResource(ctx context.Context) bool {
	return slices.ContainsFunc(graphql.SelectedFieldNames(ctx), func(path string) bool {
		return path == "resource" || strings.HasSuffix(path, ".resource")
	})
}
