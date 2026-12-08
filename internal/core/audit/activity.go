package audit

import (
	"context"
	"encoding/json"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

// activityEvent is the activity feed item an audited action also writes. Only CreateAuditEvent writes activity
// events, so the feed can't have an item without its audit event.
type activityEvent struct {
	// namespacePath is the feed the item is in when it isn't the audit event's namespace, such as a role
	// binding's, which is shown on the workspace's parent group. Nil means the event's namespace.
	namespacePath *string
	payload       any
	action        models.ActivityEventAction
	targetType    models.ActivityEventTargetType
	targetID      string
}

// deleteChildActivity is the feed item for a deleted resource: DELETE_CHILD_RESOURCE on the group or workspace
// the resource was in, which names the resource in its payload.
func deleteChildActivity(
	parentType models.ActivityEventTargetType,
	parentID string,
	childType models.ActivityEventTargetType,
	childID string,
	childName string,
) *activityEvent {
	return &activityEvent{
		action:     models.ActionDeleteChildResource,
		targetType: parentType,
		targetID:   parentID,
		payload: &models.ActivityEventDeleteChildResourcePayload{
			Name: childName,
			ID:   childID,
			Type: string(childType),
		},
	}
}

// createActivityEvent writes the activity event attributed to the caller on the context, which the feed shows
// only for users and service accounts: for any other caller it writes nothing. namespaceID, when set, is the
// namespaces row of namespacePath, which saves the write a lookup.
func createActivityEvent(ctx context.Context, dbClient *db.Client, namespacePath, namespaceID *string, input *activityEvent) error {
	ctx, span := tracer.Start(ctx, "audit.createActivityEvent")
	defer span.End()

	caller, err := auth.AuthorizeCaller(ctx)
	if err != nil {
		return err
	}

	var userID, serviceAccountID *string
	switch c := caller.(type) {
	case *auth.UserCaller:
		userID = &c.User.Metadata.ID
	case *auth.ServiceAccountCaller:
		serviceAccountID = &c.ServiceAccountID
	default:
		return nil
	}

	var payload []byte
	if input.payload != nil {
		if payload, err = json.Marshal(input.payload); err != nil {
			return errors.Wrap(err, "failed to marshal activity event payload", errors.WithSpan(span))
		}
	}

	if _, err = dbClient.ActivityEvents.CreateActivityEvent(ctx, &models.ActivityEvent{
		UserID:           userID,
		ServiceAccountID: serviceAccountID,
		NamespacePath:    namespacePath,
		NamespaceID:      namespaceID,
		Action:           input.action,
		TargetType:       input.targetType,
		TargetID:         input.targetID,
		Payload:          payload,
	}); err != nil {
		return errors.Wrap(err, "failed to create activity event", errors.WithSpan(span))
	}

	return nil
}
