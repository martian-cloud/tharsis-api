package resourcelimit

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/limits"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

func TestUpdateResourceLimit(t *testing.T) {
	userMemberID := "0193a1b2-0000-7000-8000-000000000341"
	limitID := "0193a1b2-0000-7000-8000-000000000342"
	serviceAccountMemberID := "this is a fake-service-account-member-ID"
	serviceAccountPath := "this/is/a/fake/service/account/path"
	testBadInput := &UpdateResourceLimitInput{
		Name:  "not-a-valid-resource-limit-name",
		Value: 56,
	}

	testGoodInput := &UpdateResourceLimitInput{
		Name:  string(limits.ResourceLimitGroupTreeDepth),
		Value: 47,
	}

	testUpdatedInput := &UpdateResourceLimitInput{
		Name:  string(limits.ResourceLimitGroupTreeDepth),
		Value: 91,
	}

	testGoodLimit := &models.ResourceLimit{
		Name:  string(testGoodInput.Name),
		Value: testGoodInput.Value,
	}

	testUpdatedLimit := &models.ResourceLimit{
		Metadata: models.ResourceMetadata{ID: limitID},
		Name:     string(testUpdatedInput.Name),
		Value:    testUpdatedInput.Value,
	}

	type testCase struct {
		name            string
		callerType      string // "admin", "user", "service-account"
		input           *UpdateResourceLimitInput
		willGetLimit    bool
		injectOldLimit  *models.ResourceLimit
		injectNewLimit  *models.ResourceLimit
		expectLimit     *models.ResourceLimit
		expectErrorCode errors.CodeType
		// expectPreviousValue is the limit's value before a successful update.
		expectPreviousValue int
	}

	/*
		template test case:
		{
			name            string
			callerType      string // "admin", "user", "service-account"
			input           *UpdateResourceLimitInput
			willGetLimit    bool
			injectOldLimit  *models.ResourceLimit
			injectNewLimit  *models.ResourceLimit
			expectLimit     *models.ResourceLimit
			expectErrorCode errors.CodeType
		}
	*/

	// Test cases
	testCases := []testCase{
		{
			name:            "service account cannot create/update limits",
			callerType:      "service-account",
			input:           testGoodInput,
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "non-admin user cannot create/update limits",
			callerType:      "user",
			input:           testGoodInput,
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "admin user cannot create/update a limit with a bad name",
			callerType:      "admin",
			input:           testBadInput,
			willGetLimit:    true,
			injectOldLimit:  nil,
			expectErrorCode: errors.EInvalid,
		},
		{
			name:            "admin user cannot set a negative limit value",
			callerType:      "admin",
			input:           &UpdateResourceLimitInput{Name: string(limits.ResourceLimitGroupTreeDepth), Value: -1},
			expectErrorCode: errors.EInvalid,
		},
		{
			name:           "admin user can set a limit value of zero",
			callerType:     "admin",
			input:          &UpdateResourceLimitInput{Name: string(limits.ResourceLimitGroupTreeDepth), Value: 0},
			willGetLimit:   true,
			injectOldLimit: &models.ResourceLimit{Name: string(limits.ResourceLimitGroupTreeDepth), Value: 47},
			injectNewLimit: &models.ResourceLimit{Metadata: models.ResourceMetadata{ID: limitID}, Name: string(limits.ResourceLimitGroupTreeDepth), Value: 0},
			expectLimit:    &models.ResourceLimit{Metadata: models.ResourceMetadata{ID: limitID}, Name: string(limits.ResourceLimitGroupTreeDepth), Value: 0},

			expectPreviousValue: 47,
		},
		// There is no such thing as creating a new limit in the DB, because they are all pre-populated.
		{
			name:           "admin user can update an existing limit",
			callerType:     "admin",
			input:          testUpdatedInput,
			willGetLimit:   true,
			injectOldLimit: testGoodLimit,
			injectNewLimit: testUpdatedLimit,
			expectLimit:    testUpdatedLimit,

			expectPreviousValue: testGoodInput.Value,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockAuthorizer := auth.MockAuthorizer{}
			mockAuthorizer.Test(t)

			mockTransactions := db.NewMockTransactions(t)
			mockTransactions.Test(t)

			mockResourceLimits := db.NewMockResourceLimits(t)
			mockResourceLimits.Test(t)

			if test.willGetLimit {
				mockResourceLimits.On("GetResourceLimit", mock.Anything, test.input.Name).Return(test.injectOldLimit, nil)
			}

			if (test.expectErrorCode == "") && (test.injectOldLimit != nil) {
				// for the update existing limit case
				mockResourceLimits.On("UpdateResourceLimit", mock.Anything, mock.Anything).Return(test.injectNewLimit, nil)
				mockTransactions.On("BeginTx", mock.Anything).Return(func(ctx context.Context) (context.Context, error) { return ctx, nil })
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
			}

			mockMaintenanceMonitor := maintenance.NewMockMonitor(t)

			mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil).Maybe()

			mockUsers := db.NewMockUsers(t)

			dbClient := &db.Client{
				Transactions:   mockTransactions,
				ResourceLimits: mockResourceLimits,
				Users:          mockUsers,
			}
			rec := audittest.Stub(t, dbClient)

			var testCaller auth.Caller
			switch test.callerType {
			case "admin":
				adminUser := &models.User{
					Metadata: models.ResourceMetadata{
						ID: userMemberID,
					},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
					Username:            "user1",
				}
				mockUsers.On("GetUserByID", mock.Anything, adminUser.Metadata.ID).Return(adminUser, nil).Maybe()
				testCaller = auth.NewUserCaller(
					adminUser,
					&mockAuthorizer,
					dbClient,
					mockMaintenanceMonitor,
					nil,
				)
			case "user":
				nonAdminUser := &models.User{
					Metadata: models.ResourceMetadata{
						ID: userMemberID,
					},
					Admin:    false,
					Username: "user1",
				}
				mockUsers.On("GetUserByID", mock.Anything, nonAdminUser.Metadata.ID).Return(nonAdminUser, nil).Maybe()
				testCaller = auth.NewUserCaller(
					nonAdminUser,
					&mockAuthorizer,
					dbClient,
					mockMaintenanceMonitor,
					nil,
				)
			case "service-account":
				testCaller = auth.NewServiceAccountCaller(
					serviceAccountMemberID,
					serviceAccountPath,
					&mockAuthorizer,
					dbClient,
					mockMaintenanceMonitor,
				)
			default:
				assert.Fail(t, "invalid caller type in test")
			}

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient)

			// Call the service function.
			actualOutput, actualError := service.UpdateResourceLimit(auth.WithCaller(ctx, testCaller), test.input)

			assert.Equal(t, (test.expectErrorCode == ""), (actualError == nil))
			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(actualError))
			}

			assert.Equal(t, test.expectLimit, actualOutput)

			if test.expectErrorCode != "" {
				assert.Empty(t, rec.Actions())
				return
			}

			require.Equal(t, []audit.Action{audit.ActionResourceLimitUpdate}, rec.Actions())
			event := rec.Event(audit.ActionResourceLimitUpdate)
			assert.Equal(t, []audit.Target{{Type: trn.TypeResourceLimit, ID: limitID}}, event.Targets)
			assert.Equal(t, audit.ActorTypeUser, event.Actor.Type)
			assert.JSONEq(t, fmt.Sprintf(`{"limit_name":%q,"value":%d,"previous":{"value":%d}}`,
				test.expectLimit.Name, test.expectLimit.Value, test.expectPreviousValue), string(event.Details))
		})
	}
}
