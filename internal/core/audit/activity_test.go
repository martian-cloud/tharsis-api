package audit

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
)

func TestCreateActivityEvent(t *testing.T) {
	const serviceAccountID = "cccccccc-cccc-cccc-cccc-cccccccccccc"

	userCaller := auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: callerUserID}}, nil, nil, nil, nil)
	serviceAccountCaller := auth.NewServiceAccountCaller(serviceAccountID, "trn:service_account:root/deployer", nil, nil, nil)

	input := &activityEvent{
		action:     models.ActionCreate,
		targetType: models.TargetGroup,
		targetID:   subGroupID,
		payload:    &models.ActivityEventMigrateGroupPayload{PreviousGroupPath: "old"},
	}

	tests := []struct {
		caller    auth.Caller
		want      *models.ActivityEvent
		name      string
		wantError bool
	}{
		{
			name:   "user caller",
			caller: userCaller,
			want: &models.ActivityEvent{
				UserID:        ptr(callerUserID),
				NamespacePath: ptr("root/sub"),
				NamespaceID:   ptr(namespaceRow),
				Action:        models.ActionCreate,
				TargetType:    models.TargetGroup,
				TargetID:      subGroupID,
				Payload:       []byte(`{"previousGroupPath":"old"}`),
			},
		},
		{
			name:   "service account caller",
			caller: serviceAccountCaller,
			want: &models.ActivityEvent{
				ServiceAccountID: ptr(serviceAccountID),
				NamespacePath:    ptr("root/sub"),
				NamespaceID:      ptr(namespaceRow),
				Action:           models.ActionCreate,
				TargetType:       models.TargetGroup,
				TargetID:         subGroupID,
				Payload:          []byte(`{"previousGroupPath":"old"}`),
			},
		},
		{
			// The feed only shows users and service accounts.
			name:   "system caller writes nothing",
			caller: &auth.SystemCaller{},
		},
		{
			name:      "no caller",
			wantError: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			activityEvents := db.NewMockActivityEvents(t)
			if test.want != nil {
				activityEvents.On("CreateActivityEvent", mock.Anything, test.want).Return(test.want, nil)
			}

			ctx := context.Background()
			if test.caller != nil {
				ctx = auth.WithCaller(ctx, test.caller)
			}

			err := createActivityEvent(ctx, &db.Client{ActivityEvents: activityEvents}, ptr("root/sub"), ptr(namespaceRow), input)
			if test.wantError {
				require.Error(t, err)
				return
			}
			assert.NoError(t, err)
		})
	}
}
