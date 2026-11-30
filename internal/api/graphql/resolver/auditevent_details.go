package resolver

import (
	"context"
	"time"

	graphql "github.com/graph-gophers/graphql-go"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/gid"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
)

/* AuditEventDetails union. Each details schema in the event catalog has one member type, which converts the
stored opaque IDs to global IDs and resolves them through the data loaders. Every field is nullable, so a type
can follow its schema's compatible changes; see the versioning rules in core/audit/details.go. */

// AuditEventDetailsResolver resolves the AuditEventDetails union.
type AuditEventDetailsResolver struct {
	result any
}

// newAuditEventDetailsResolver wraps the value audit.ParseDetails returned in its union member, or returns nil
// for a schema with no fields. A test checks that every details schema with fields has a member here.
func newAuditEventDetailsResolver(details any) *AuditEventDetailsResolver {
	switch d := details.(type) {
	case *audit.AdminModeDetails:
		return &AuditEventDetailsResolver{result: &AuditEventAdminModeDetailsResolver{details: d}}
	case *audit.LogRecoveredDetails:
		return &AuditEventDetailsResolver{result: &AuditEventAuditLogRecoveredDetailsResolver{details: d}}
	case *audit.MembershipUpdateDetails:
		return &AuditEventDetailsResolver{result: &AuditEventMembershipUpdateDetailsResolver{details: d}}
	case *audit.ServiceAccountLoginDetails:
		return &AuditEventDetailsResolver{result: &AuditEventServiceAccountLoginDetailsResolver{details: d}}
	case *audit.UserAuditPIIEraseDetails:
		return &AuditEventDetailsResolver{result: &AuditEventUserAuditPIIEraseDetailsResolver{details: d}}
	default:
		return nil
	}
}

// ToAuditEventAdminModeDetails resolves the admin_mode member type.
func (r *AuditEventDetailsResolver) ToAuditEventAdminModeDetails() (*AuditEventAdminModeDetailsResolver, bool) {
	res, ok := r.result.(*AuditEventAdminModeDetailsResolver)
	return res, ok
}

// ToAuditEventAuditLogRecoveredDetails resolves the audit_log.recovered member type.
func (r *AuditEventDetailsResolver) ToAuditEventAuditLogRecoveredDetails() (*AuditEventAuditLogRecoveredDetailsResolver, bool) {
	res, ok := r.result.(*AuditEventAuditLogRecoveredDetailsResolver)
	return res, ok
}

// ToAuditEventMembershipUpdateDetails resolves the membership.update member type.
func (r *AuditEventDetailsResolver) ToAuditEventMembershipUpdateDetails() (*AuditEventMembershipUpdateDetailsResolver, bool) {
	res, ok := r.result.(*AuditEventMembershipUpdateDetailsResolver)
	return res, ok
}

// ToAuditEventServiceAccountLoginDetails resolves the service_account.login member type.
func (r *AuditEventDetailsResolver) ToAuditEventServiceAccountLoginDetails() (*AuditEventServiceAccountLoginDetailsResolver, bool) {
	res, ok := r.result.(*AuditEventServiceAccountLoginDetailsResolver)
	return res, ok
}

// ToAuditEventUserAuditPIIEraseDetails resolves the user.audit_pii_erase member type.
func (r *AuditEventDetailsResolver) ToAuditEventUserAuditPIIEraseDetails() (*AuditEventUserAuditPIIEraseDetailsResolver, bool) {
	res, ok := r.result.(*AuditEventUserAuditPIIEraseDetailsResolver)
	return res, ok
}

/* admin_mode */

// AuditEventAdminModeDetailsResolver resolves admin_mode details.
type AuditEventAdminModeDetailsResolver struct {
	details *audit.AdminModeDetails
}

// ExpiresAt resolver
func (r *AuditEventAdminModeDetailsResolver) ExpiresAt() *graphql.Time {
	return optionalTime(r.details.ExpiresAt)
}

/* audit_log.recovered */

// AuditEventAuditLogRecoveredDetailsResolver resolves audit_log.recovered details.
type AuditEventAuditLogRecoveredDetailsResolver struct {
	details *audit.LogRecoveredDetails
}

// LostStart resolver
func (r *AuditEventAuditLogRecoveredDetailsResolver) LostStart() *Int64 {
	value := Int64(r.details.LostStart)
	return &value
}

// LostEnd resolver
func (r *AuditEventAuditLogRecoveredDetailsResolver) LostEnd() *Int64 {
	value := Int64(r.details.LostEnd)
	return &value
}

/* service_account.login */

// AuditEventServiceAccountLoginDetailsResolver resolves service_account.login details.
type AuditEventServiceAccountLoginDetailsResolver struct {
	details *audit.ServiceAccountLoginDetails
}

// Method resolver
func (r *AuditEventServiceAccountLoginDetailsResolver) Method() *string {
	switch r.details.Method {
	case audit.ServiceAccountLoginMethodOIDCFederated, audit.ServiceAccountLoginMethodClientCredentials:
		return optionalString(toGraphqlEnum(string(r.details.Method)))
	default:
		return nil
	}
}

// Issuer resolver
func (r *AuditEventServiceAccountLoginDetailsResolver) Issuer() *string {
	if r.details.Issuer == "" {
		return nil
	}
	return &r.details.Issuer
}

// ExpiresAt resolver
func (r *AuditEventServiceAccountLoginDetailsResolver) ExpiresAt() *graphql.Time {
	return optionalTime(r.details.ExpiresAt)
}

/* membership.update */

// AuditEventMembershipUpdateDetailsResolver resolves membership.update details.
type AuditEventMembershipUpdateDetailsResolver struct {
	details *audit.MembershipUpdateDetails
}

// memberModelTypes maps a membership's member type to the model type of its principal.
var memberModelTypes = map[audit.MemberType]types.ModelType{
	audit.MemberTypeUser:           types.UserModelType,
	audit.MemberTypeServiceAccount: types.ServiceAccountModelType,
	audit.MemberTypeTeam:           types.TeamModelType,
}

// MemberType resolver
func (r *AuditEventMembershipUpdateDetailsResolver) MemberType() *string {
	if _, ok := memberModelTypes[r.details.MemberType]; !ok {
		return nil
	}
	return optionalString(toGraphqlEnum(string(r.details.MemberType)))
}

// MemberID resolver
func (r *AuditEventMembershipUpdateDetailsResolver) MemberID() *graphql.ID {
	modelType, ok := memberModelTypes[r.details.MemberType]
	if !ok {
		return nil
	}
	return optionalGlobalID(modelType, r.details.MemberID)
}

// Member resolver
func (r *AuditEventMembershipUpdateDetailsResolver) Member(ctx context.Context) (*MemberResolver, error) {
	if r.details.MemberID == "" {
		return nil, nil
	}

	id := &r.details.MemberID

	var member *MemberResolver
	var err error
	switch r.details.MemberType {
	case audit.MemberTypeUser:
		member, err = makeMemberResolver(ctx, id, nil, nil)
	case audit.MemberTypeServiceAccount:
		member, err = makeMemberResolver(ctx, nil, id, nil)
	case audit.MemberTypeTeam:
		member, err = makeMemberResolver(ctx, nil, nil, id)
	default:
		return nil, nil
	}
	if err != nil {
		return nil, nilIfNotFoundOrForbidden(err)
	}
	return member, nil
}

// PreviousRoleID resolver
func (r *AuditEventMembershipUpdateDetailsResolver) PreviousRoleID() *graphql.ID {
	return optionalGlobalID(types.RoleModelType, r.details.PreviousRoleID)
}

// PreviousRole resolver
func (r *AuditEventMembershipUpdateDetailsResolver) PreviousRole(ctx context.Context) (*RoleResolver, error) {
	return loadAuditDetailsRole(ctx, r.details.PreviousRoleID)
}

// RoleID resolver
func (r *AuditEventMembershipUpdateDetailsResolver) RoleID() *graphql.ID {
	return optionalGlobalID(types.RoleModelType, r.details.RoleID)
}

// Role resolver
func (r *AuditEventMembershipUpdateDetailsResolver) Role(ctx context.Context) (*RoleResolver, error) {
	return loadAuditDetailsRole(ctx, r.details.RoleID)
}

/* Helpers */

// optionalTime parses a recorded RFC 3339 time, or returns nil when it's absent or not a time; the recorded
// value is still in canonicalJson.
func optionalTime(value string) *graphql.Time {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return nil
	}
	return &graphql.Time{Time: parsed}
}

// optionalGlobalID returns the global ID of a recorded opaque ID, or nil when the details don't have it.
func optionalGlobalID(modelType types.ModelType, id string) *graphql.ID {
	if id == "" {
		return nil
	}
	globalID := graphql.ID(gid.ToGlobalID(modelType, id))
	return &globalID
}

// loadAuditDetailsRole loads a role a details field references, or nil when it's not recorded, has been
// deleted, or the caller can't view it.
func loadAuditDetailsRole(ctx context.Context, id string) (*RoleResolver, error) {
	if id == "" {
		return nil, nil
	}
	role, err := loadRole(ctx, id)
	if err != nil {
		return nil, nilIfNotFoundOrForbidden(err)
	}
	return &RoleResolver{role: role}, nil
}

/* user.audit_pii_erase */

// AuditEventUserAuditPIIEraseDetailsResolver resolves user.audit_pii_erase details.
type AuditEventUserAuditPIIEraseDetailsResolver struct {
	details *audit.UserAuditPIIEraseDetails
}

// KeyID resolver
func (r *AuditEventUserAuditPIIEraseDetailsResolver) KeyID() *string {
	return optionalString(r.details.KID)
}

// ErasureRef resolver
func (r *AuditEventUserAuditPIIEraseDetailsResolver) ErasureRef() *string {
	return optionalString(r.details.ErasureRef)
}
