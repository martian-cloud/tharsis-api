package user

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit/audittest"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/namespace"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

func TestGetUserByID(t *testing.T) {
	sampleUser := &models.User{
		Metadata: models.ResourceMetadata{
			ID: "user-id-1",
		},
		Username: "user-1",
		Email:    "user@test.com",
		Active:   true,
		Admin:    false,
	}

	type testCase struct {
		caller          auth.Caller
		name            string
		user            *models.User
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:   "successfully get user by ID",
			caller: &auth.SystemCaller{},
			user:   sampleUser,
		},
		{
			name:            "user not found",
			caller:          &auth.SystemCaller{},
			expectErrorCode: errors.ENotFound,
		},
		{
			name:            "without caller",
			expectErrorCode: errors.EUnauthorized,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockUsers := db.NewMockUsers(t)

			if test.caller != nil {
				ctx = auth.WithCaller(ctx, test.caller)
				mockUsers.On("GetUserByID", mock.Anything, sampleUser.Metadata.ID).Return(test.user, nil)
			}

			dbClient := &db.Client{
				Users: mockUsers,
			}

			service := &service{
				dbClient: dbClient,
			}

			actualUser, err := service.GetUserByID(ctx, sampleUser.Metadata.ID)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.user, actualUser)
		})
	}
}

func TestGetUserByTRN(t *testing.T) {
	sampleUser := &models.User{
		Metadata: models.ResourceMetadata{
			ID:  "user-id-1",
			TRN: trn.TypeUser.Build("user-1"),
		},
		Username: "user-1",
		Email:    "user@test.com",
		Active:   true,
		Admin:    false,
	}

	type testCase struct {
		caller          auth.Caller
		name            string
		user            *models.User
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:   "successfully get user by trn",
			caller: &auth.SystemCaller{},
			user:   sampleUser,
		},
		{
			name:            "user not found",
			caller:          &auth.SystemCaller{},
			expectErrorCode: errors.ENotFound,
		},
		{
			name:            "without caller",
			expectErrorCode: errors.EUnauthorized,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockUsers := db.NewMockUsers(t)

			if test.caller != nil {
				ctx = auth.WithCaller(ctx, test.caller)
				mockUsers.On("GetUserByTRN", mock.Anything, sampleUser.Metadata.TRN).Return(test.user, nil)
			}

			dbClient := &db.Client{
				Users: mockUsers,
			}

			service := &service{
				dbClient: dbClient,
			}

			actualUser, err := service.GetUserByTRN(ctx, sampleUser.Metadata.TRN)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.user, actualUser)
		})
	}
}

func TestGetNotificationPreference(t *testing.T) {
	userID := "user123"
	scope := models.NotificationPreferenceScopeAll

	type testCase struct {
		name               string
		input              *GetNotificationPreferenceInput
		caller             func() auth.Caller
		existingPreference *models.NotificationPreference
		expectErrCode      errors.CodeType
		expectPreference   *namespace.NotificationPreferenceSetting
	}

	testCases := []testCase{
		{
			name:  "successfully get global notification preference",
			input: &GetNotificationPreferenceInput{},
			caller: func() auth.Caller {
				return &auth.UserCaller{
					User: &models.User{
						Metadata: models.ResourceMetadata{
							ID: userID,
						},
					},
				}
			},
			expectPreference: &namespace.NotificationPreferenceSetting{
				Inherited: false,
				Scope:     scope,
			},
		},
		{
			name: "successfully get group notification preference",
			input: &GetNotificationPreferenceInput{
				NamespacePath: ptr.String("test-namespace"),
			},
			caller: func() auth.Caller {
				mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)

				mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.ViewGroupPermission}, mock.Anything).Return(nil)

				return auth.NewUserCaller(&models.User{
					Metadata: models.ResourceMetadata{
						ID: userID,
					},
				}, mockAuthorizer, nil, mockMaintenanceMonitor, nil)
			},
			expectPreference: &namespace.NotificationPreferenceSetting{
				Inherited:     false,
				Scope:         scope,
				NamespacePath: ptr.String("test-namespace"),
			},
		},
		{
			name: "successfully get workspace notification preference",
			input: &GetNotificationPreferenceInput{
				NamespacePath: ptr.String("test-namespace/workspace"),
			},
			caller: func() auth.Caller {
				mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)

				mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.ViewWorkspacePermission}, mock.Anything).Return(nil)

				return auth.NewUserCaller(&models.User{
					Metadata: models.ResourceMetadata{
						ID: userID,
					},
				}, mockAuthorizer, nil, mockMaintenanceMonitor, nil)
			},
			expectPreference: &namespace.NotificationPreferenceSetting{
				Inherited:     false,
				Scope:         scope,
				NamespacePath: ptr.String("test-namespace/workspace"),
			},
		},
		{
			name: "user does not have permission to access group",
			input: &GetNotificationPreferenceInput{
				NamespacePath: ptr.String("test-namespace"),
			},
			caller: func() auth.Caller {
				mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)

				mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.ViewGroupPermission}, mock.Anything).
					Return(errors.New("forbidden", errors.WithErrorCode(errors.EForbidden)))

				return auth.NewUserCaller(&models.User{
					Metadata: models.ResourceMetadata{
						ID: userID,
					},
				}, mockAuthorizer, nil, mockMaintenanceMonitor, nil)
			},
			expectErrCode: errors.EForbidden,
		},
		{
			name: "caller cannot get preference because the caller is not a user",
			input: &GetNotificationPreferenceInput{
				NamespacePath: ptr.String("test-namespace"),
			},
			caller: func() auth.Caller {
				return &auth.ServiceAccountCaller{}
			},
			expectErrCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockGroups := db.NewMockGroups(t)
			mockInheritedSettingsResolver := namespace.NewMockInheritedSettingResolver(t)

			if test.input.NamespacePath != nil {
				var response *models.Group
				if !strings.Contains(*test.input.NamespacePath, "/") {
					response = &models.Group{}
				}
				mockGroups.On("GetGroupByTRN", mock.Anything, trn.TypeGroup.Build(*test.input.NamespacePath)).Return(response, nil).Maybe()
			}

			if test.expectPreference != nil {
				mockInheritedSettingsResolver.On("GetNotificationPreference", mock.Anything, userID, test.input.NamespacePath).Return(test.expectPreference, nil)
			}

			dbClient := &db.Client{
				Groups: mockGroups,
			}

			logger, _ := logger.NewForTest()

			service := NewService(logger, dbClient, mockInheritedSettingsResolver)

			result, err := service.GetNotificationPreference(auth.WithCaller(ctx, test.caller()), test.input)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if test.expectPreference != nil {
				assert.Equal(t, test.expectPreference, result)
			}
		})
	}
}

func TestSetNotificationPreference(t *testing.T) {
	userID := "user123"
	scope := models.NotificationPreferenceScopeAll

	type testCase struct {
		name               string
		input              *SetNotificationPreferenceInput
		caller             func() auth.Caller
		existingPreference *models.NotificationPreference
		expectErrCode      errors.CodeType
		expectPreference   *namespace.NotificationPreferenceSetting
	}

	testCases := []testCase{
		{
			name: "successfully set global notification preference when no existing preference exists",
			input: &SetNotificationPreferenceInput{
				Scope: &scope,
			},
			caller: func() auth.Caller {
				return &auth.UserCaller{
					User: &models.User{
						Metadata: models.ResourceMetadata{
							ID: userID,
						},
					},
				}
			},
			expectPreference: &namespace.NotificationPreferenceSetting{
				Inherited: false,
				Scope:     scope,
			},
		},
		{
			name: "successfully set global notification preference when existing preference exists",
			input: &SetNotificationPreferenceInput{
				Scope: &scope,
			},
			caller: func() auth.Caller {
				return &auth.UserCaller{
					User: &models.User{
						Metadata: models.ResourceMetadata{
							ID: userID,
						},
					},
				}
			},
			existingPreference: &models.NotificationPreference{
				UserID: userID,
				Scope:  scope,
			},
			expectPreference: &namespace.NotificationPreferenceSetting{
				Inherited: false,
				Scope:     scope,
			},
		},
		{
			name: "successfully set group notification preference when no existing preference exists",
			input: &SetNotificationPreferenceInput{
				Scope:         &scope,
				NamespacePath: ptr.String("test-namespace"),
			},
			caller: func() auth.Caller {
				mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)

				mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.ViewGroupPermission}, mock.Anything).Return(nil)

				return auth.NewUserCaller(&models.User{
					Metadata: models.ResourceMetadata{
						ID: userID,
					},
				}, mockAuthorizer, nil, mockMaintenanceMonitor, nil)
			},
			expectPreference: &namespace.NotificationPreferenceSetting{
				Inherited:     false,
				Scope:         scope,
				NamespacePath: ptr.String("test-namespace"),
			},
		},
		{
			name: "successfully clear group notification preference when no existing preference exists",
			input: &SetNotificationPreferenceInput{
				Inherit:       true,
				NamespacePath: ptr.String("test-namespace"),
			},
			caller: func() auth.Caller {
				mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)

				mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.ViewGroupPermission}, mock.Anything).Return(nil)

				return auth.NewUserCaller(&models.User{
					Metadata: models.ResourceMetadata{
						ID: userID,
					},
				}, mockAuthorizer, nil, mockMaintenanceMonitor, nil)
			},
			expectPreference: &namespace.NotificationPreferenceSetting{
				Inherited: true,
				Scope:     scope,
			},
		},
		{
			name: "successfully clear group notification preference when existing preference exists",
			input: &SetNotificationPreferenceInput{
				Inherit:       true,
				NamespacePath: ptr.String("test-namespace"),
			},
			caller: func() auth.Caller {
				mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)

				mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.ViewGroupPermission}, mock.Anything).Return(nil)

				return auth.NewUserCaller(&models.User{
					Metadata: models.ResourceMetadata{
						ID: userID,
					},
				}, mockAuthorizer, nil, mockMaintenanceMonitor, nil)
			},
			existingPreference: &models.NotificationPreference{
				UserID:        userID,
				Scope:         scope,
				NamespacePath: ptr.String("test-namespace"),
			},
			expectPreference: &namespace.NotificationPreferenceSetting{
				Inherited: true,
				Scope:     scope,
			},
		},
		{
			name: "successfully set workspace notification preference when no existing preference exists",
			input: &SetNotificationPreferenceInput{
				Scope:         &scope,
				NamespacePath: ptr.String("test-namespace/workspace"),
			},
			caller: func() auth.Caller {
				mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)

				mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.ViewWorkspacePermission}, mock.Anything).Return(nil)

				return auth.NewUserCaller(&models.User{
					Metadata: models.ResourceMetadata{
						ID: userID,
					},
				}, mockAuthorizer, nil, mockMaintenanceMonitor, nil)
			},
			expectPreference: &namespace.NotificationPreferenceSetting{
				Inherited:     false,
				Scope:         scope,
				NamespacePath: ptr.String("test-namespace/workspace"),
			},
		},
		{
			name: "user does not have permission to access group",
			input: &SetNotificationPreferenceInput{
				Scope:         &scope,
				NamespacePath: ptr.String("test-namespace"),
			},
			caller: func() auth.Caller {
				mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)

				mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.ViewGroupPermission}, mock.Anything).
					Return(errors.New("forbidden", errors.WithErrorCode(errors.EForbidden)))

				return auth.NewUserCaller(&models.User{
					Metadata: models.ResourceMetadata{
						ID: userID,
					},
				}, mockAuthorizer, nil, mockMaintenanceMonitor, nil)
			},
			expectErrCode: errors.EForbidden,
		},
		{
			name: "caller cannot set preference because the caller is not a user",
			input: &SetNotificationPreferenceInput{
				Scope:         &scope,
				NamespacePath: ptr.String("test-namespace"),
			},
			caller: func() auth.Caller {
				return &auth.ServiceAccountCaller{}
			},
			expectErrCode: errors.EForbidden,
		},
		{
			name: "cannot set global notification preference to inherit",
			input: &SetNotificationPreferenceInput{
				Inherit: true,
				Scope:   &scope,
			},
			caller: func() auth.Caller {
				return &auth.UserCaller{
					User: &models.User{
						Metadata: models.ResourceMetadata{
							ID: userID,
						},
					},
				}
			},
			expectErrCode: errors.EInvalid,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockNotificationPreferences := db.NewMockNotificationPreferences(t)
			mockGroups := db.NewMockGroups(t)

			mockInheritedSettingsResolver := namespace.NewMockInheritedSettingResolver(t)

			if test.input.NamespacePath != nil {
				var response *models.Group
				if !strings.Contains(*test.input.NamespacePath, "/") {
					response = &models.Group{}
				}
				mockGroups.On("GetGroupByTRN", mock.Anything, trn.TypeGroup.Build(*test.input.NamespacePath)).Return(response, nil).Maybe()
			}

			existingPreferences := []models.NotificationPreference{}
			if test.existingPreference != nil {
				existingPreferences = append(existingPreferences, *test.existingPreference)

				if !test.input.Inherit {
					mockNotificationPreferences.On("UpdateNotificationPreference", mock.Anything, &models.NotificationPreference{
						UserID:        userID,
						Scope:         scope,
						NamespacePath: test.input.NamespacePath,
						CustomEvents:  test.input.CustomEvents,
					}).Return(nil, nil).Maybe()
				} else {
					mockNotificationPreferences.On("DeleteNotificationPreference", mock.Anything, test.existingPreference).Return(nil, nil).Maybe()
				}
			} else {
				mockNotificationPreferences.On("CreateNotificationPreference", mock.Anything, &models.NotificationPreference{
					UserID:        userID,
					Scope:         scope,
					NamespacePath: test.input.NamespacePath,
					CustomEvents:  test.input.CustomEvents,
				}).Return(nil, nil).Maybe()
			}

			var globalFilter *bool
			if test.input.NamespacePath == nil {
				globalFilter = ptr.Bool(true)
			}
			mockNotificationPreferences.On("GetNotificationPreferences", mock.Anything, &db.GetNotificationPreferencesInput{
				Filter: &db.NotificationPreferenceFilter{
					UserIDs:       []string{userID},
					NamespacePath: test.input.NamespacePath,
					Global:        globalFilter,
				},
			}).Return(&db.NotificationPreferencesResult{
				NotificationPreferences: existingPreferences,
			}, nil).Maybe()

			if test.expectPreference != nil {
				mockInheritedSettingsResolver.On("GetNotificationPreference", mock.Anything, userID, test.input.NamespacePath).Return(test.expectPreference, nil)
			}

			dbClient := &db.Client{
				NotificationPreferences: mockNotificationPreferences,
				Groups:                  mockGroups,
			}

			logger, _ := logger.NewForTest()

			service := NewService(logger, dbClient, mockInheritedSettingsResolver)

			result, err := service.SetNotificationPreference(auth.WithCaller(ctx, test.caller()), test.input)

			if test.expectErrCode != "" {
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}

			if test.expectPreference != nil {
				assert.Equal(t, test.expectPreference, result)
			}
		})
	}
}

func TestUpdateAdminStatusForUser(t *testing.T) {
	userID := userTestTargetUserID

	type testCase struct {
		name            string
		callerType      string
		callerUserID    string
		newAdminStatus  bool
		userToUpdate    *models.User
		callerIsAdmin   bool
		expectAdmin     bool
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:            "non user callers cannot modify admin status",
			callerType:      "not-user",
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "non admin users cannot modify admin status",
			callerType:      "user",
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "target user not found",
			callerType:      "user",
			callerIsAdmin:   true,
			expectErrorCode: errors.ENotFound,
		},
		{
			name:            "caller cannot modify their own admin status",
			callerType:      "user",
			callerUserID:    userID,
			newAdminStatus:  true,
			callerIsAdmin:   true,
			expectErrorCode: errors.EInvalid,
		},
		{
			name:           "cannot make an inactive user an admin",
			callerType:     "user",
			callerUserID:   userID,
			newAdminStatus: true,
			callerIsAdmin:  true,
			userToUpdate: &models.User{
				Metadata: models.ResourceMetadata{
					ID: userID,
				},
				Username: "user.name",
			},
			expectErrorCode: errors.EInvalid,
		},
		{
			name:       "successfully set non admin active user as admin",
			callerType: "user",
			userToUpdate: &models.User{
				Metadata: models.ResourceMetadata{
					ID: userID,
				},
				Username: "user.name",
				Active:   true,
			},
			callerIsAdmin:  true,
			newAdminStatus: true,
			expectAdmin:    true,
		},
		{
			name:          "successfully set admin active user as non admin",
			callerType:    "user",
			callerIsAdmin: true,
			userToUpdate: &models.User{
				Metadata: models.ResourceMetadata{
					ID: userID,
				},
				Username:            "user.name",
				Admin:               true,
				AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				Active:              true,
			},
		},
		{
			name:          "successfully set admin inactive user as non admin",
			callerType:    "user",
			callerIsAdmin: true,
			userToUpdate: &models.User{
				Metadata: models.ResourceMetadata{
					ID: userID,
				},
				Username:            "user.name",
				Admin:               true,
				AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				Active:              false,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockUsers := db.NewMockUsers(t)

			mockUsers.On("GetUserByID", mock.Anything, userID).Return(tc.userToUpdate, nil).Maybe()

			mockUsers.On("UpdateUser", mock.Anything, tc.userToUpdate).Return(tc.userToUpdate, nil).Maybe()

			logger, _ := logger.NewForTest()

			dbClient := &db.Client{
				Users:        mockUsers,
				Transactions: userTestTransactions(t),
			}
			rec := audittest.Stub(t, dbClient)

			callerUserID := tc.callerUserID
			if callerUserID == "" {
				callerUserID = userTestCallerUserID
			}

			var mockCaller auth.Caller
			if tc.callerType == "user" {
				callerUser := &models.User{
					Metadata: models.ResourceMetadata{
						ID: callerUserID,
					},
					Username: "calling user",
					Admin:    tc.callerIsAdmin,
					AdminModeExpiration: func() *time.Time {
						if tc.callerIsAdmin {
							t := time.Now().Add(time.Hour)
							return &t
						}
						return nil
					}(),
				}
				callerMockUsers := db.NewMockUsers(t)
				callerMockUsers.On("GetUserByID", mock.Anything, callerUser.Metadata.ID).Return(callerUser, nil).Maybe()
				mockCaller = auth.NewUserCaller(callerUser, nil, &db.Client{Users: callerMockUsers}, nil, nil)
			} else {
				mockCaller = auth.NewMockCaller(t)
			}

			service := &service{
				dbClient: dbClient,
				logger:   logger,
			}

			actualUser, err := service.UpdateAdminStatusForUser(auth.WithCaller(ctx, mockCaller), &UpdateAdminStatusForUserInput{
				UserID: userID,
				Admin:  tc.newAdminStatus,
			})

			if tc.expectErrorCode != "" {
				assert.Equal(t, tc.expectErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			require.NotNil(t, actualUser)
			assert.Equal(t, tc.expectAdmin, actualUser.Admin)
			if !tc.newAdminStatus {
				assert.Nil(t, actualUser.AdminModeExpiration)
			}

			assert.Equal(t, []audit.Action{audit.ActionUserAdminStatusUpdate}, rec.Actions())
			event := rec.Event(audit.ActionUserAdminStatusUpdate)
			assert.Equal(t, []audit.Target{{Type: trn.TypeUser, ID: userID}}, event.Targets)
			assert.JSONEq(t, fmt.Sprintf(`{"admin":%t,"previous":{"admin":%t}}`, tc.expectAdmin, !tc.expectAdmin), string(event.Details))
		})
	}
}

func TestGetUserSessions(t *testing.T) {
	userID := "user-id"
	adminUserID := "admin-user-id"
	otherUserID := "other-user-id"
	userSessionID := "user-session-id"

	testCases := []struct {
		name            string
		input           *GetUserSessionsInput
		caller          auth.Caller
		expectError     bool
		expectErrorCode errors.CodeType
	}{
		{
			name: "admin can query any user's sessions",
			input: &GetUserSessionsInput{
				UserID: userID,
			},
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: adminUserID},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
		},
		{
			name: "user can query their own sessions",
			input: &GetUserSessionsInput{
				UserID: userID,
			},
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
					Admin:    false,
				},
			},
		},
		{
			name: "user cannot query other user's sessions",
			input: &GetUserSessionsInput{
				UserID: otherUserID,
			},
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
					Admin:    false,
				},
			},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
		{
			name: "service account cannot query user sessions",
			input: &GetUserSessionsInput{
				UserID: userID,
			},
			caller:          &auth.ServiceAccountCaller{},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockUsers := db.NewMockUsers(t)
			mockUserSessions := db.NewMockUserSessions(t)

			dbClient := &db.Client{
				Users:        mockUsers,
				UserSessions: mockUserSessions,
			}

			if !tc.expectError {
				mockUserSessions.On("GetUserSessions", mock.Anything, mock.MatchedBy(func(input *db.GetUserSessionsInput) bool {
					return input.Filter != nil && input.Filter.UserID != nil && *input.Filter.UserID == tc.input.UserID
				})).Return(&db.UserSessionsResult{
					UserSessions: []models.UserSession{
						{
							Metadata: models.ResourceMetadata{ID: userSessionID},
							UserID:   tc.input.UserID,
						},
					},
				}, nil)
			}

			logger, _ := logger.NewForTest()
			testService := NewService(logger, dbClient, nil)

			caller := tc.caller
			if uc, ok := caller.(*auth.UserCaller); ok {
				mockUsers := db.NewMockUsers(t)
				mockUsers.On("GetUserByID", mock.Anything, uc.User.Metadata.ID).Return(uc.User, nil).Maybe()
				caller = auth.NewUserCaller(uc.User, nil, &db.Client{Users: mockUsers}, nil, nil)
			}

			ctx = auth.WithCaller(ctx, caller)

			result, err := testService.GetUserSessions(ctx, tc.input)

			if tc.expectError {
				assert.Error(t, err)
				assert.Equal(t, tc.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.NotNil(t, result)
			assert.Len(t, result.UserSessions, 1)
			assert.Equal(t, userSessionID, result.UserSessions[0].Metadata.ID)
		})
	}
}

func TestGetUserSessionByID(t *testing.T) {
	userID := "user-id"
	adminUserID := "admin-user-id"
	otherUserID := "other-user-id"
	userSessionID := "user-session-id"

	testCases := []struct {
		name            string
		userSessionID   string
		caller          auth.Caller
		expectError     bool
		expectErrorCode errors.CodeType
	}{
		{
			name:          "admin can access any user session",
			userSessionID: userSessionID,
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: adminUserID},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
		},
		{
			name:          "user can access their own session",
			userSessionID: userSessionID,
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
					Admin:    false,
				},
			},
		},
		{
			name:          "user cannot access other user's session",
			userSessionID: userSessionID,
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: otherUserID},
					Admin:    false,
				},
			},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "service account cannot access user sessions",
			userSessionID:   userSessionID,
			caller:          &auth.ServiceAccountCaller{},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockUserSessions := db.NewMockUserSessions(t)

			dbClient := &db.Client{
				UserSessions: mockUserSessions,
			}

			if !tc.expectError {
				mockUserSessions.On("GetUserSessionByID", mock.Anything, tc.userSessionID).Return(&models.UserSession{
					Metadata: models.ResourceMetadata{ID: tc.userSessionID},
					UserID:   userID,
				}, nil)
			} else if tc.expectErrorCode == errors.EForbidden {
				// For forbidden cases where we need to check ownership, we still need to return the session
				userCaller, isUserCaller := tc.caller.(*auth.UserCaller)
				if isUserCaller && !userCaller.User.IsAdminModeActive() {
					mockUserSessions.On("GetUserSessionByID", mock.Anything, tc.userSessionID).Return(&models.UserSession{
						Metadata: models.ResourceMetadata{ID: tc.userSessionID},
						UserID:   userID, // Session belongs to userID, but caller is otherUserID
					}, nil)
				}
				// For service accounts, we don't mock the database call since it should fail before that
			}

			logger, _ := logger.NewForTest()
			testService := NewService(logger, dbClient, nil)

			caller := tc.caller
			if uc, ok := caller.(*auth.UserCaller); ok {
				mockUsers := db.NewMockUsers(t)
				mockUsers.On("GetUserByID", mock.Anything, uc.User.Metadata.ID).Return(uc.User, nil).Maybe()
				caller = auth.NewUserCaller(uc.User, nil, &db.Client{Users: mockUsers}, nil, nil)
			}

			ctx = auth.WithCaller(ctx, caller)

			result, err := testService.GetUserSessionByID(ctx, tc.userSessionID)

			if tc.expectError {
				assert.Error(t, err)
				assert.Equal(t, tc.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.NotNil(t, result)
			assert.Equal(t, tc.userSessionID, result.Metadata.ID)
		})
	}
}

func TestGetUserSessionByTRN(t *testing.T) {
	userID := "user-id"
	adminUserID := "admin-user-id"
	otherUserID := "other-user-id"
	userSessionID := "user-session-id"
	username := "test-user"
	sessionTRN := "trn:user_session:" + username + "/US_" + userSessionID

	testCases := []struct {
		name            string
		trn             string
		caller          auth.Caller
		expectError     bool
		expectErrorCode errors.CodeType
	}{
		{
			name: "admin can access any user session by TRN",
			trn:  sessionTRN,
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: adminUserID},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
		},
		{
			name: "user can access their own session by TRN",
			trn:  sessionTRN,
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
					Admin:    false,
				},
			},
		},
		{
			name: "user cannot access other user's session by TRN",
			trn:  sessionTRN,
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: otherUserID},
					Admin:    false,
				},
			},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "service account cannot access user sessions by TRN",
			trn:             sessionTRN,
			caller:          &auth.ServiceAccountCaller{},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
		{
			name: "invalid TRN format",
			trn:  "invalid-trn",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: adminUserID},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			expectError:     true,
			expectErrorCode: errors.EInvalid,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockUserSessions := db.NewMockUserSessions(t)

			dbClient := &db.Client{
				UserSessions: mockUserSessions,
			}

			if !tc.expectError {
				mockUserSessions.On("GetUserSessionByTRN", mock.Anything, tc.trn).Return(&models.UserSession{
					Metadata: models.ResourceMetadata{ID: userSessionID, TRN: tc.trn},
					UserID:   userID,
				}, nil)
			} else if tc.expectErrorCode == errors.EForbidden {
				// For forbidden cases where we need to check ownership, we still need to return the session
				userCaller, isUserCaller := tc.caller.(*auth.UserCaller)
				if isUserCaller && !userCaller.User.IsAdminModeActive() {
					mockUserSessions.On("GetUserSessionByTRN", mock.Anything, tc.trn).Return(&models.UserSession{
						Metadata: models.ResourceMetadata{ID: userSessionID, TRN: tc.trn},
						UserID:   userID, // Session belongs to userID, but caller is otherUserID
					}, nil)
				}
				// For service accounts, we don't mock the database call since it should fail before that
			} else if tc.expectErrorCode == errors.EInvalid {
				// For invalid TRN, the database call should return an error
				mockUserSessions.On("GetUserSessionByTRN", mock.Anything, tc.trn).Return(nil, errors.New("invalid TRN format", errors.WithErrorCode(errors.EInvalid)))
			}

			logger, _ := logger.NewForTest()
			testService := NewService(logger, dbClient, nil)

			caller := tc.caller
			if uc, ok := caller.(*auth.UserCaller); ok {
				mockUsers := db.NewMockUsers(t)
				mockUsers.On("GetUserByID", mock.Anything, uc.User.Metadata.ID).Return(uc.User, nil).Maybe()
				caller = auth.NewUserCaller(uc.User, nil, &db.Client{Users: mockUsers}, nil, nil)
			}

			ctx = auth.WithCaller(ctx, caller)

			result, err := testService.GetUserSessionByTRN(ctx, tc.trn)

			if tc.expectError {
				assert.Error(t, err)
				assert.Equal(t, tc.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.NotNil(t, result)
			assert.Equal(t, userSessionID, result.Metadata.ID)
			assert.Equal(t, tc.trn, result.Metadata.TRN)
		})
	}
}

func TestRevokeUserSession(t *testing.T) {
	userID := userTestTargetUserID
	adminUserID := userTestCallerUserID
	otherUserID := "0193a1b2-0000-7000-8000-000000000304"
	userSessionID := userTestUserSessionID

	testCases := []struct {
		name            string
		input           *RevokeUserSessionInput
		caller          auth.Caller
		expectError     bool
		expectErrorCode errors.CodeType
	}{
		{
			name: "admin can revoke any user session",
			input: &RevokeUserSessionInput{
				UserSessionID: userSessionID,
			},
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: adminUserID},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
		},
		{
			name: "user can revoke their own session",
			input: &RevokeUserSessionInput{
				UserSessionID: userSessionID,
			},
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
					Admin:    false,
				},
			},
		},
		{
			name: "user cannot revoke other user's session",
			input: &RevokeUserSessionInput{
				UserSessionID: userSessionID,
			},
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: otherUserID},
					Admin:    false,
				},
			},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
		{
			name: "service account cannot revoke user sessions",
			input: &RevokeUserSessionInput{
				UserSessionID: userSessionID,
			},
			caller:          &auth.ServiceAccountCaller{},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
		{
			name: "session not found",
			input: &RevokeUserSessionInput{
				UserSessionID: "non-existent-session",
			},
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: adminUserID},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			expectError:     true,
			expectErrorCode: errors.ENotFound,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			mockUserSessions := db.NewMockUserSessions(t)

			dbClient := &db.Client{
				UserSessions: mockUserSessions,
				Transactions: userTestTransactions(t),
			}
			rec := audittest.Stub(t, dbClient)

			if tc.name == "session not found" {
				mockUserSessions.On("GetUserSessionByID", mock.Anything, tc.input.UserSessionID).Return(nil, nil)
			} else if !tc.expectError {
				// Mock successful case
				mockUserSessions.On("GetUserSessionByID", mock.Anything, tc.input.UserSessionID).Return(&models.UserSession{
					Metadata: models.ResourceMetadata{ID: tc.input.UserSessionID},
					UserID:   userID,
				}, nil)
				mockUserSessions.On("DeleteUserSession", mock.Anything, mock.MatchedBy(func(session *models.UserSession) bool {
					return session.Metadata.ID == tc.input.UserSessionID
				})).Return(nil)
			} else if tc.expectErrorCode == errors.EForbidden {
				// For forbidden cases where we need to check ownership, we still need to return the session
				userCaller, isUserCaller := tc.caller.(*auth.UserCaller)
				if isUserCaller && !userCaller.User.IsAdminModeActive() {
					mockUserSessions.On("GetUserSessionByID", mock.Anything, tc.input.UserSessionID).Return(&models.UserSession{
						Metadata: models.ResourceMetadata{ID: tc.input.UserSessionID},
						UserID:   userID, // Session belongs to userID, but caller is otherUserID
					}, nil)
				}
			}

			logger, _ := logger.NewForTest()
			testService := NewService(logger, dbClient, nil)

			caller := tc.caller
			if uc, ok := caller.(*auth.UserCaller); ok {
				mockUsers := db.NewMockUsers(t)
				mockUsers.On("GetUserByID", mock.Anything, uc.User.Metadata.ID).Return(uc.User, nil).Maybe()
				caller = auth.NewUserCaller(uc.User, nil, &db.Client{Users: mockUsers}, nil, nil)
			}

			ctx = auth.WithCaller(ctx, caller)

			err := testService.RevokeUserSession(ctx, tc.input)

			if tc.expectError {
				assert.Error(t, err)
				if tc.expectErrorCode != "" {
					assert.Equal(t, tc.expectErrorCode, errors.ErrorCode(err))
				}
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			assert.Equal(t, []audit.Action{audit.ActionUserSessionRevoke}, rec.Actions())
			assert.Equal(t, []audit.Target{
				{Type: trn.TypeUserSession, ID: userSessionID},
				{Type: trn.TypeUser, ID: userID},
			}, rec.Event(audit.ActionUserSessionRevoke).Targets)
		})
	}
}

func TestService_CreateUser(t *testing.T) {
	userID := "user-id-1"
	adminUserID := userTestCallerUserID

	type testCase struct {
		name            string
		caller          auth.Caller
		input           *CreateUserInput
		expectError     bool
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name: "admin creates user successfully",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: adminUserID},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			input: &CreateUserInput{
				Username: "newuser",
				Email:    "newuser@test.com",
				Password: ptr.String("password123"),
				Admin:    false,
			},
		},
		{
			name: "admin creates user without password",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: adminUserID},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			input: &CreateUserInput{
				Username: "newuser",
				Email:    "newuser@test.com",
				Admin:    false,
			},
		},
		{
			name: "non-admin user cannot create user",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
					Admin:    false,
				},
			},
			input: &CreateUserInput{
				Username: "newuser",
				Email:    "newuser@test.com",
				Password: ptr.String("password123"),
				Admin:    false,
			},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
		{
			name: "service account cannot create user",
			caller: &auth.ServiceAccountCaller{
				ServiceAccountID: "sa-id",
			},
			input: &CreateUserInput{
				Username: "newuser",
				Email:    "newuser@test.com",
				Password: ptr.String("password123"),
				Admin:    false,
			},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
		{
			name: "validation fails for empty username",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: adminUserID},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			input: &CreateUserInput{
				Username: "",
				Email:    "newuser@test.com",
				Password: ptr.String("password123"),
				Admin:    false,
			},
			expectError:     true,
			expectErrorCode: errors.EInvalid,
		},
		{
			name: "validation fails for empty email",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: adminUserID},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			input: &CreateUserInput{
				Username: "newuser",
				Email:    "",
				Password: ptr.String("password123"),
				Admin:    false,
			},
			expectError:     true,
			expectErrorCode: errors.EInvalid,
		},
		{
			name: "validation fails for password longer than 72 bytes",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: adminUserID},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			input: &CreateUserInput{
				Username: "newuser",
				Email:    "newuser@test.com",
				Password: ptr.String(strings.Repeat("p", 73)),
				Admin:    false,
			},
			expectError:     true,
			expectErrorCode: errors.EInvalid,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			caller := tc.caller
			if uc, ok := caller.(*auth.UserCaller); ok {
				mockUsers := db.NewMockUsers(t)
				mockUsers.On("GetUserByID", mock.Anything, uc.User.Metadata.ID).Return(uc.User, nil).Maybe()
				caller = auth.NewUserCaller(uc.User, nil, &db.Client{Users: mockUsers}, nil, nil)
			}

			ctx = auth.WithCaller(ctx, caller)

			mockUsers := db.NewMockUsers(t)

			if !tc.expectError {
				mockUsers.On("CreateUser", mock.Anything, mock.MatchedBy(func(user *models.User) bool {
					return user.Username == tc.input.Username && user.Email == tc.input.Email && user.Admin == tc.input.Admin
				})).Return(func(_ context.Context, user *models.User) (*models.User, error) {
					// The database returns the stored user, password hash included.
					created := *user
					created.Metadata.ID = userTestTargetUserID
					return &created, nil
				})
			}

			dbClient := &db.Client{
				Users:        mockUsers,
				Transactions: userTestTransactions(t),
			}
			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			testService := NewService(logger, dbClient, nil)

			result, err := testService.CreateUser(ctx, tc.input)

			if tc.expectError {
				require.Error(t, err)
				if tc.expectErrorCode != "" {
					assert.Equal(t, tc.expectErrorCode, errors.ErrorCode(err))
				}
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			assert.Equal(t, []audit.Action{audit.ActionUserCreate}, rec.Actions())
			expectDetails := fmt.Sprintf(`{"source":"admin","admin":%t}`, tc.input.Admin)
			if tc.input.Password != nil {
				expectDetails = fmt.Sprintf(`{"source":"admin","admin":%t,"password_set":true}`, tc.input.Admin)
			}
			assert.JSONEq(t, expectDetails, string(rec.Event(audit.ActionUserCreate).Details))
			assert.Equal(t, tc.input.Username, result.Username)
			assert.Equal(t, tc.input.Email, result.Email)
			assert.Equal(t, tc.input.Admin, result.Admin)
			assert.True(t, result.Active)
		})
	}
}

func TestService_DeleteUser(t *testing.T) {
	userID := "user-id-1"
	adminUserID := userTestCallerUserID
	targetUserID := userTestTargetUserID

	type testCase struct {
		name            string
		caller          auth.Caller
		input           *DeleteUserInput
		expectError     bool
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name: "admin deletes user successfully",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: adminUserID},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			input: &DeleteUserInput{
				UserID: targetUserID,
			},
		},
		{
			name: "non-admin user cannot delete user",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
					Admin:    false,
				},
			},
			input: &DeleteUserInput{
				UserID: targetUserID,
			},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
		{
			name: "admin cannot delete themselves",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: adminUserID},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			input: &DeleteUserInput{
				UserID: adminUserID,
			},
			expectError:     true,
			expectErrorCode: errors.EInvalid,
		},
		{
			name: "user not found",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: adminUserID},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			input: &DeleteUserInput{
				UserID: "nonexistent-user-id",
			},
			expectError:     true,
			expectErrorCode: errors.ENotFound,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			caller := tc.caller
			if uc, ok := caller.(*auth.UserCaller); ok {
				mockUsers := db.NewMockUsers(t)
				mockUsers.On("GetUserByID", mock.Anything, uc.User.Metadata.ID).Return(uc.User, nil).Maybe()
				caller = auth.NewUserCaller(uc.User, nil, &db.Client{Users: mockUsers}, nil, nil)
			}

			ctx = auth.WithCaller(ctx, caller)

			mockUsers := db.NewMockUsers(t)

			if tc.name == "user not found" {
				mockUsers.On("GetUserByID", mock.Anything, tc.input.UserID).Return(nil, nil)
			} else if tc.name != "admin cannot delete themselves" && tc.name != "non-admin user cannot delete user" {
				targetUser := &models.User{
					Metadata: models.ResourceMetadata{ID: tc.input.UserID},
					Username: "targetuser",
					Email:    "target@test.com",
				}
				mockUsers.On("GetUserByID", mock.Anything, tc.input.UserID).Return(targetUser, nil)
				if !tc.expectError {
					mockUsers.On("DeleteUser", mock.Anything, targetUser).Return(nil)
				}
			}

			dbClient := &db.Client{
				Users:        mockUsers,
				Transactions: userTestTransactions(t),
			}
			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			testService := NewService(logger, dbClient, nil)

			err := testService.DeleteUser(ctx, tc.input)

			if tc.expectError {
				require.Error(t, err)
				if tc.expectErrorCode != "" {
					assert.Equal(t, tc.expectErrorCode, errors.ErrorCode(err))
				}
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			assert.Equal(t, []audit.Action{audit.ActionUserDelete}, rec.Actions())
			assert.Equal(t, []audit.Target{{Type: trn.TypeUser, ID: targetUserID}}, rec.Event(audit.ActionUserDelete).Targets)
		})
	}
}

func TestService_SetUserPassword(t *testing.T) {
	userID := userTestTargetUserID
	adminUserID := userTestCallerUserID
	targetUserID := "0193a1b2-0000-7000-8000-000000000304"

	type testCase struct {
		name            string
		caller          auth.Caller
		input           *SetUserPasswordInput
		expectError     bool
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name: "admins cannot set user password",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: adminUserID},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			input: &SetUserPasswordInput{
				UserID:      targetUserID,
				NewPassword: "newpassword123",
			},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
		{
			name: "user sets own password with correct current password",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
					Admin:    false,
				},
			},
			input: &SetUserPasswordInput{
				UserID:          userID,
				CurrentPassword: "currentpassword",
				NewPassword:     "newpassword123",
			},
		},
		{
			name: "user sets own password without current password",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
					Admin:    false,
				},
			},
			input: &SetUserPasswordInput{
				UserID:      userID,
				NewPassword: "newpassword123",
			},
			expectError:     true,
			expectErrorCode: errors.EInvalid,
		},
		{
			name: "user sets own password with incorrect current password",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
					Admin:    false,
				},
			},
			input: &SetUserPasswordInput{
				UserID:          userID,
				CurrentPassword: "wrongpassword",
				NewPassword:     "newpassword123",
			},
			expectError:     true,
			expectErrorCode: errors.EInvalid,
		},
		{
			name: "non-admin user cannot set other user password",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
					Admin:    false,
				},
			},
			input: &SetUserPasswordInput{
				UserID:      targetUserID,
				NewPassword: "newpassword123",
			},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			ctx = auth.WithCaller(ctx, tc.caller)

			mockUsers := db.NewMockUsers(t)

			if !tc.expectError || tc.expectErrorCode == errors.EInvalid {
				targetUser := &models.User{
					Metadata: models.ResourceMetadata{ID: tc.input.UserID},
					Username: "targetuser",
					Email:    "target@test.com",
				}

				targetUser.SetPassword("currentpassword")

				mockUsers.On("GetUserByID", mock.Anything, tc.input.UserID).Return(targetUser, nil)

				if !tc.expectError {
					mockUsers.On("UpdateUser", mock.Anything, mock.MatchedBy(func(user *models.User) bool {
						return user.Metadata.ID == tc.input.UserID
					})).Return(targetUser, nil)
				}
			}

			dbClient := &db.Client{
				Users:        mockUsers,
				Transactions: userTestTransactions(t),
			}
			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			testService := NewService(logger, dbClient, nil)

			result, err := testService.SetUserPassword(ctx, tc.input)

			if tc.expectError {
				require.Error(t, err)
				if tc.expectErrorCode != "" {
					assert.Equal(t, tc.expectErrorCode, errors.ErrorCode(err))
				}
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tc.input.UserID, result.Metadata.ID)
			assert.Equal(t, []audit.Action{audit.ActionUserPasswordSet}, rec.Actions())
			assert.JSONEq(t, `{}`, string(rec.Event(audit.ActionUserPasswordSet).Details))
		})
	}
}

func TestGetNamespaceFavorites(t *testing.T) {
	userID := "user-id-1"

	// The root namespaces the caller's authorizer reports; the service forwards them as the membership
	// filter so a favorite whose namespace the caller is no longer a member of is not returned.
	rootNamespaces := []models.MembershipNamespace{{Path: "root-group"}, {Path: "other-group/sub-group"}}

	// memberCaller is a non-admin user caller with the memberships above.
	memberCaller := func(t *testing.T) auth.Caller {
		mockAuthorizer := auth.NewMockAuthorizer(t)
		mockAuthorizer.On("GetRootNamespaces", mock.Anything).Return(rootNamespaces, nil)

		return auth.NewUserCaller(&models.User{
			Metadata: models.ResourceMetadata{ID: userID},
		}, mockAuthorizer, nil, nil, nil)
	}

	type testCase struct {
		name            string
		caller          func(*testing.T) auth.Caller
		input           *GetNamespaceFavoritesInput
		mockResult      *db.NamespaceFavoritesResult
		expectError     bool
		expectErrorCode errors.CodeType
		// expectRootNamespaceMemberships is the membership filter the db layer should be given. Nil
		// means no filter, which is what an admin-mode caller gets.
		expectRootNamespaceMemberships []models.MembershipNamespace
	}

	testCases := []testCase{
		{
			name:                           "successfully get namespace favorites for user",
			caller:                         memberCaller,
			expectRootNamespaceMemberships: rootNamespaces,
			input:                          &GetNamespaceFavoritesInput{},
			mockResult: &db.NamespaceFavoritesResult{
				NamespaceFavorites: []models.NamespaceFavorite{
					{
						UserID: userID,
					},
				},
			},
		},
		{
			name:                           "get namespace favorites with namespace filter",
			caller:                         memberCaller,
			expectRootNamespaceMemberships: rootNamespaces,
			input: &GetNamespaceFavoritesInput{
				NamespacePath: ptr.String("test-namespace"),
			},
			mockResult: &db.NamespaceFavoritesResult{
				NamespaceFavorites: []models.NamespaceFavorite{
					{
						UserID: userID,
					},
				},
			},
		},
		{
			name:                           "get namespace favorites with search filter",
			caller:                         memberCaller,
			expectRootNamespaceMemberships: rootNamespaces,
			input: &GetNamespaceFavoritesInput{
				Search: ptr.String("test-search"),
			},
			mockResult: &db.NamespaceFavoritesResult{
				NamespaceFavorites: []models.NamespaceFavorite{
					{
						UserID: userID,
					},
				},
			},
		},
		{
			// An admin-mode caller can view every namespace, so no membership filter is applied and the
			// caller sees all of its own favorites.
			name: "admin mode applies no membership filter",
			caller: func(t *testing.T) auth.Caller {
				adminUser := &models.User{
					Metadata:            models.ResourceMetadata{ID: userID},
					Admin:               true,
					AdminModeExpiration: ptr.Time(time.Now().UTC().Add(time.Hour)),
				}
				mockUsers := db.NewMockUsers(t)
				mockUsers.On("GetUserByID", mock.Anything, userID).Return(adminUser, nil)

				return auth.NewUserCaller(adminUser, nil, &db.Client{Users: mockUsers}, nil, nil)
			},
			input: &GetNamespaceFavoritesInput{},
			mockResult: &db.NamespaceFavoritesResult{
				NamespaceFavorites: []models.NamespaceFavorite{
					{
						UserID: userID,
					},
				},
			},
			expectRootNamespaceMemberships: nil,
		},
		{
			name:            "non-user caller cannot get namespace favorites",
			caller:          func(*testing.T) auth.Caller { return &auth.ServiceAccountCaller{} },
			input:           &GetNamespaceFavoritesInput{},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "unauthenticated caller cannot get namespace favorites",
			caller:          nil,
			input:           &GetNamespaceFavoritesInput{},
			expectError:     true,
			expectErrorCode: errors.EUnauthorized,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()

			mockNamespaceFavorites := db.NewMockNamespaceFavorites(t)

			var caller auth.Caller
			if tc.caller != nil {
				caller = tc.caller(t)
			}

			// The filter the service builds is read off the call itself, so the membership filter is
			// asserted rather than merely allowed through by a permissive matcher.
			var capturedInput *db.GetNamespaceFavoritesInput
			if _, ok := caller.(*auth.UserCaller); ok {
				mockNamespaceFavorites.On("GetNamespaceFavorites", mock.Anything, mock.Anything).
					Run(func(args mock.Arguments) {
						capturedInput = args.Get(1).(*db.GetNamespaceFavoritesInput)
					}).
					Return(tc.mockResult, nil).Maybe()
			}

			dbClient := &db.Client{
				NamespaceFavorites: mockNamespaceFavorites,
			}

			if caller != nil {
				ctx = auth.WithCaller(ctx, caller)
			}

			logger, _ := logger.NewForTest()
			testService := NewService(logger, dbClient, nil)

			result, err := testService.GetNamespaceFavorites(ctx, tc.input)

			if tc.expectError {
				assert.Error(t, err)
				assert.Equal(t, tc.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.NotNil(t, result)
			assert.Equal(t, len(tc.mockResult.NamespaceFavorites), len(result.NamespaceFavorites))

			require.NotNil(t, capturedInput)
			require.NotNil(t, capturedInput.Filter)
			assert.Equal(t, []string{userID}, capturedInput.Filter.UserIDs)
			assert.Equal(t, tc.input.NamespacePath, capturedInput.Filter.NamespacePath)
			assert.Equal(t, tc.input.Search, capturedInput.Filter.Search)
			assert.Equal(t, tc.expectRootNamespaceMemberships, capturedInput.Filter.RootNamespaceMemberships)
		})
	}
}

func TestCreateNamespaceFavorite(t *testing.T) {
	userID := "user-id-1"

	type testCase struct {
		name            string
		caller          auth.Caller
		input           *CreateNamespaceFavoriteInput
		mockGroup       *models.Group
		expectError     bool
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name: "successfully create favorite for group",
			caller: func() auth.Caller {
				mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)

				mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.ViewGroupPermission}, mock.Anything).Return(nil)

				return auth.NewUserCaller(&models.User{
					Metadata: models.ResourceMetadata{ID: userID},
				}, mockAuthorizer, nil, mockMaintenanceMonitor, nil)
			}(),
			input: &CreateNamespaceFavoriteInput{
				NamespacePath: "test-namespace",
				NamespaceType: models.NamespaceTypeGroup,
			},
			mockGroup: &models.Group{
				Metadata: models.ResourceMetadata{ID: "group-id"},
				FullPath: "test-namespace",
			},
		},
		{
			name: "successfully create favorite for workspace",
			caller: func() auth.Caller {
				mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)

				mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.ViewWorkspacePermission}, mock.Anything).Return(nil)

				return auth.NewUserCaller(&models.User{
					Metadata: models.ResourceMetadata{ID: userID},
				}, mockAuthorizer, nil, mockMaintenanceMonitor, nil)
			}(),
			input: &CreateNamespaceFavoriteInput{
				NamespacePath: "test-group/test-workspace",
				NamespaceType: models.NamespaceTypeWorkspace,
			},
		},
		{
			name: "non-user caller cannot create favorite",
			caller: &auth.ServiceAccountCaller{
				ServiceAccountID: "sa-id",
			},
			input: &CreateNamespaceFavoriteInput{
				NamespacePath: "test-namespace",
				NamespaceType: models.NamespaceTypeGroup,
			},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "unauthenticated caller cannot create favorite",
			caller:          nil,
			input:           &CreateNamespaceFavoriteInput{NamespacePath: "test-namespace", NamespaceType: models.NamespaceTypeGroup},
			expectError:     true,
			expectErrorCode: errors.EUnauthorized,
		},
		{
			name: "returns existing favorite on conflict",
			caller: func() auth.Caller {
				mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)
				mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.ViewGroupPermission}, mock.Anything).Return(nil)
				return auth.NewUserCaller(&models.User{
					Metadata: models.ResourceMetadata{ID: userID},
				}, mockAuthorizer, nil, mockMaintenanceMonitor, nil)
			}(),
			input: &CreateNamespaceFavoriteInput{
				NamespacePath: "test-namespace",
				NamespaceType: models.NamespaceTypeGroup,
			},
			mockGroup: &models.Group{
				Metadata: models.ResourceMetadata{ID: "group-id"},
				FullPath: "test-namespace",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()

			mockGroups := db.NewMockGroups(t)
			mockNamespaceFavorites := db.NewMockNamespaceFavorites(t)

			mockWorkspaces := db.NewMockWorkspaces(t)

			if !tc.expectError {
				if tc.input.NamespaceType == models.NamespaceTypeGroup {
					mockGroups.On("GetGroupByTRN", mock.Anything, trn.TypeGroup.Build(tc.input.NamespacePath)).Return(tc.mockGroup, nil)
				} else if tc.input.NamespaceType == models.NamespaceTypeWorkspace {
					mockWorkspaces.On("GetWorkspaceByTRN", mock.Anything, trn.TypeWorkspace.Build(tc.input.NamespacePath)).Return(&models.Workspace{
						Metadata: models.ResourceMetadata{ID: "workspace-id"},
						FullPath: tc.input.NamespacePath,
					}, nil)
				}
				if tc.name == "returns existing favorite on conflict" {
					mockNamespaceFavorites.On("CreateNamespaceFavorite", mock.Anything, mock.MatchedBy(func(fav *models.NamespaceFavorite) bool {
						return fav.UserID == userID
					})).Return(nil, errors.New("conflict", errors.WithErrorCode(errors.EConflict)))
					mockNamespaceFavorites.On("GetNamespaceFavorites", mock.Anything, mock.MatchedBy(func(input *db.GetNamespaceFavoritesInput) bool {
						return input.Filter != nil && len(input.Filter.UserIDs) > 0
					})).Return(&db.NamespaceFavoritesResult{
						NamespaceFavorites: []models.NamespaceFavorite{
							{
								Metadata: models.ResourceMetadata{ID: "existing-favorite-id"},
								UserID:   userID,
							},
						},
					}, nil)
				} else {
					mockNamespaceFavorites.On("CreateNamespaceFavorite", mock.Anything, mock.MatchedBy(func(fav *models.NamespaceFavorite) bool {
						return fav.UserID == userID
					})).Return(&models.NamespaceFavorite{
						UserID: userID,
					}, nil)
				}
			}

			dbClient := &db.Client{
				Groups:             mockGroups,
				Workspaces:         mockWorkspaces,
				NamespaceFavorites: mockNamespaceFavorites,
			}

			if tc.caller != nil {
				ctx = auth.WithCaller(ctx, tc.caller)
			}

			logger, _ := logger.NewForTest()
			testService := NewService(logger, dbClient, nil)

			result, err := testService.CreateNamespaceFavorite(ctx, tc.input)

			if tc.expectError {
				assert.Error(t, err)
				assert.Equal(t, tc.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.NotNil(t, result)
			assert.Equal(t, userID, result.UserID)

		})
	}
}

func TestDeleteNamespaceFavorite(t *testing.T) {
	userID := "user-id-1"
	favoriteID := "favorite-id-1"

	type testCase struct {
		name            string
		caller          auth.Caller
		input           *DeleteNamespaceFavoriteInput
		mockFavorites   *db.NamespaceFavoritesResult
		expectError     bool
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name: "successfully delete group favorite",
			caller: func() auth.Caller {
				mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)

				mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.ViewGroupPermission}, mock.Anything).Return(nil)

				return auth.NewUserCaller(&models.User{
					Metadata: models.ResourceMetadata{ID: userID},
				}, mockAuthorizer, nil, mockMaintenanceMonitor, nil)
			}(),
			input: &DeleteNamespaceFavoriteInput{
				NamespacePath: "test-namespace",
				NamespaceType: models.NamespaceTypeGroup,
			},
			mockFavorites: &db.NamespaceFavoritesResult{
				NamespaceFavorites: []models.NamespaceFavorite{
					{
						Metadata: models.ResourceMetadata{
							ID:      favoriteID,
							Version: 1,
						},
						UserID: userID,
					},
				},
			},
		},
		{
			name: "successfully delete workspace favorite",
			caller: func() auth.Caller {
				mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)

				mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.ViewWorkspacePermission}, mock.Anything).Return(nil)

				return auth.NewUserCaller(&models.User{
					Metadata: models.ResourceMetadata{ID: userID},
				}, mockAuthorizer, nil, mockMaintenanceMonitor, nil)
			}(),
			input: &DeleteNamespaceFavoriteInput{
				NamespacePath: "test-group/test-workspace",
				NamespaceType: models.NamespaceTypeWorkspace,
			},
			mockFavorites: &db.NamespaceFavoritesResult{
				NamespaceFavorites: []models.NamespaceFavorite{
					{
						Metadata: models.ResourceMetadata{
							ID:      favoriteID,
							Version: 1,
						},
						UserID: userID,
					},
				},
			},
		},
		{
			name: "non-user caller cannot delete favorite",
			caller: &auth.ServiceAccountCaller{
				ServiceAccountID: "sa-id",
			},
			input: &DeleteNamespaceFavoriteInput{
				NamespacePath: "test-namespace",
				NamespaceType: models.NamespaceTypeGroup,
			},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "unauthenticated caller cannot delete favorite",
			caller:          nil,
			input:           &DeleteNamespaceFavoriteInput{NamespacePath: "test-namespace", NamespaceType: models.NamespaceTypeGroup},
			expectError:     true,
			expectErrorCode: errors.EUnauthorized,
		},
		{
			name: "favorite not found returns success",
			caller: func() auth.Caller {
				mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)

				mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
				mockAuthorizer.On("RequireAccess", mock.Anything, []models.Permission{models.ViewGroupPermission}, mock.Anything).Return(nil)

				return auth.NewUserCaller(&models.User{
					Metadata: models.ResourceMetadata{ID: userID},
				}, mockAuthorizer, nil, mockMaintenanceMonitor, nil)
			}(),
			input: &DeleteNamespaceFavoriteInput{
				NamespacePath: "test-namespace",
				NamespaceType: models.NamespaceTypeGroup,
			},
			mockFavorites: &db.NamespaceFavoritesResult{
				NamespaceFavorites: []models.NamespaceFavorite{},
			},
		},
		{
			name: "user without permission cannot delete favorite",
			caller: func() auth.Caller {
				mockMaintenanceMonitor := maintenance.NewMockMonitor(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)

				mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)
				mockAuthorizer.On("RequireAccess", mock.Anything, mock.Anything, mock.Anything).
					Return(errors.New("forbidden", errors.WithErrorCode(errors.EForbidden)))

				return auth.NewUserCaller(&models.User{
					Metadata: models.ResourceMetadata{ID: userID},
				}, mockAuthorizer, nil, mockMaintenanceMonitor, nil)
			}(),
			input: &DeleteNamespaceFavoriteInput{
				NamespacePath: "test-namespace",
				NamespaceType: models.NamespaceTypeGroup,
			},
			mockFavorites: &db.NamespaceFavoritesResult{
				NamespaceFavorites: []models.NamespaceFavorite{
					{
						Metadata: models.ResourceMetadata{
							ID:      favoriteID,
							Version: 1,
						},
						UserID: userID,
					},
				},
			},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()

			mockNamespaceFavorites := db.NewMockNamespaceFavorites(t)
			mockGroups := db.NewMockGroups(t)
			mockWorkspaces := db.NewMockWorkspaces(t)
			if tc.input != nil && tc.expectErrorCode != errors.EForbidden && tc.expectErrorCode != errors.EUnauthorized {
				if tc.input.NamespaceType == models.NamespaceTypeGroup {
					mockGroups.On("GetGroupByTRN", mock.Anything, trn.TypeGroup.Build(tc.input.NamespacePath)).Return(&models.Group{
						Metadata: models.ResourceMetadata{ID: "group-id"},
						FullPath: tc.input.NamespacePath,
					}, nil)
				} else if tc.input.NamespaceType == models.NamespaceTypeWorkspace {
					mockWorkspaces.On("GetWorkspaceByTRN", mock.Anything, trn.TypeWorkspace.Build(tc.input.NamespacePath)).Return(&models.Workspace{
						Metadata: models.ResourceMetadata{ID: "workspace-id"},
						FullPath: tc.input.NamespacePath,
					}, nil)
				}
			}

			if tc.mockFavorites != nil {
				if tc.expectErrorCode != errors.EForbidden {
					mockNamespaceFavorites.On("GetNamespaceFavorites", mock.Anything, mock.MatchedBy(func(input *db.GetNamespaceFavoritesInput) bool {
						return input.Filter != nil && len(input.Filter.UserIDs) > 0
					})).Return(tc.mockFavorites, nil)
				}

				if !tc.expectError && len(tc.mockFavorites.NamespaceFavorites) > 0 {
					mockNamespaceFavorites.On("DeleteNamespaceFavorite", mock.Anything, mock.MatchedBy(func(fav *models.NamespaceFavorite) bool {
						return fav.Metadata.ID == tc.mockFavorites.NamespaceFavorites[0].Metadata.ID
					})).Return(nil)
				}
			}

			dbClient := &db.Client{
				NamespaceFavorites: mockNamespaceFavorites,
				Groups:             mockGroups,
				Workspaces:         mockWorkspaces,
			}

			if tc.caller != nil {
				ctx = auth.WithCaller(ctx, tc.caller)
			}

			logger, _ := logger.NewForTest()
			testService := NewService(logger, dbClient, nil)

			err := testService.DeleteNamespaceFavorite(ctx, tc.input)

			if tc.expectError {
				assert.Error(t, err)
				assert.Equal(t, tc.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
		})
	}
}

func TestGetNamespaceFavoriteByID(t *testing.T) {
	favoriteID := "favorite-id"
	userID := "user-id"
	otherUserID := "other-user-id"

	testCases := []struct {
		name            string
		favoriteID      string
		caller          auth.Caller
		mockFavorite    *models.NamespaceFavorite
		expectError     bool
		expectErrorCode errors.CodeType
	}{
		{
			name:       "successfully get namespace favorite by ID",
			favoriteID: favoriteID,
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
				},
			},
			mockFavorite: &models.NamespaceFavorite{
				Metadata: models.ResourceMetadata{ID: favoriteID},
				UserID:   userID,
			},
		},
		{
			name:       "user cannot access another user's favorite",
			favoriteID: favoriteID,
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: otherUserID},
				},
			},
			mockFavorite: &models.NamespaceFavorite{
				Metadata: models.ResourceMetadata{ID: favoriteID},
				UserID:   userID,
			},
			expectError:     true,
			expectErrorCode: errors.ENotFound,
		},
		{
			name:       "admin cannot access other user's favorite",
			favoriteID: favoriteID,
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: "admin-user-id"},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			mockFavorite: &models.NamespaceFavorite{
				Metadata: models.ResourceMetadata{ID: favoriteID},
				UserID:   userID,
			},
			expectError:     true,
			expectErrorCode: errors.ENotFound,
		},
		{
			name:       "namespace favorite not found",
			favoriteID: favoriteID,
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
				},
			},
			mockFavorite:    nil,
			expectError:     true,
			expectErrorCode: errors.ENotFound,
		},
		{
			name:            "service account cannot access favorites",
			favoriteID:      favoriteID,
			caller:          &auth.ServiceAccountCaller{},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "unauthenticated caller",
			favoriteID:      favoriteID,
			caller:          nil,
			expectError:     true,
			expectErrorCode: errors.EUnauthorized,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()

			mockNamespaceFavorites := db.NewMockNamespaceFavorites(t)

			if tc.caller != nil {
				ctx = auth.WithCaller(ctx, tc.caller)
				if _, ok := tc.caller.(*auth.UserCaller); ok {
					mockNamespaceFavorites.On("GetNamespaceFavoriteByID", mock.Anything, tc.favoriteID).Return(tc.mockFavorite, nil)
				}
			}

			dbClient := &db.Client{
				NamespaceFavorites: mockNamespaceFavorites,
			}

			logger, _ := logger.NewForTest()
			testService := NewService(logger, dbClient, nil)

			result, err := testService.GetNamespaceFavoriteByID(ctx, tc.favoriteID)

			if tc.expectError {
				assert.Error(t, err)
				assert.Equal(t, tc.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.NotNil(t, result)
			assert.Equal(t, tc.mockFavorite.Metadata.ID, result.Metadata.ID)
			assert.Equal(t, tc.mockFavorite.UserID, result.UserID)

		})
	}
}

func TestGetNamespaceFavoriteByTRN(t *testing.T) {
	favoriteID := "favorite-id"
	userID := "user-id"
	otherUserID := "other-user-id"
	resourcePath := "testresource"
	favoriteTRN := "trn:namespace_favorite:" + resourcePath

	testCases := []struct {
		name            string
		trn             string
		caller          auth.Caller
		mockFavorite    *models.NamespaceFavorite
		expectError     bool
		expectErrorCode errors.CodeType
	}{
		{
			name: "successfully get namespace favorite by TRN",
			trn:  favoriteTRN,
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
				},
			},
			mockFavorite: &models.NamespaceFavorite{
				Metadata: models.ResourceMetadata{ID: favoriteID, TRN: favoriteTRN},
				UserID:   userID,
			},
		},
		{
			name: "user cannot access another user's favorite",
			trn:  favoriteTRN,
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: otherUserID},
				},
			},
			mockFavorite: &models.NamespaceFavorite{
				Metadata: models.ResourceMetadata{ID: favoriteID, TRN: favoriteTRN},
				UserID:   userID,
			},
			expectError:     true,
			expectErrorCode: errors.ENotFound,
		},
		{
			name: "admin cannot access other user's favorite by TRN",
			trn:  favoriteTRN,
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata:            models.ResourceMetadata{ID: "admin-user-id"},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				},
			},
			mockFavorite: &models.NamespaceFavorite{
				Metadata: models.ResourceMetadata{ID: favoriteID, TRN: favoriteTRN},
				UserID:   userID,
			},
			expectError:     true,
			expectErrorCode: errors.ENotFound,
		},
		{
			name:            "service account cannot access favorites",
			trn:             favoriteTRN,
			caller:          &auth.ServiceAccountCaller{},
			expectError:     true,
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "unauthenticated caller",
			trn:             favoriteTRN,
			caller:          nil,
			expectError:     true,
			expectErrorCode: errors.EUnauthorized,
		},
		{
			name: "invalid TRN format",
			trn:  "invalid-trn",
			caller: &auth.UserCaller{
				User: &models.User{
					Metadata: models.ResourceMetadata{ID: userID},
				},
			},
			expectError:     true,
			expectErrorCode: errors.EInvalid,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()

			mockNamespaceFavorites := db.NewMockNamespaceFavorites(t)

			if tc.caller != nil {
				ctx = auth.WithCaller(ctx, tc.caller)
				if _, ok := tc.caller.(*auth.UserCaller); ok {
					if !tc.expectError {
						mockNamespaceFavorites.On("GetNamespaceFavoriteByTRN", mock.Anything, tc.trn).Return(tc.mockFavorite, nil)
					} else if tc.expectErrorCode == errors.EInvalid {
						mockNamespaceFavorites.On("GetNamespaceFavoriteByTRN", mock.Anything, tc.trn).Return(nil, errors.New("invalid TRN", errors.WithErrorCode(errors.EInvalid)))
					} else if tc.expectErrorCode == errors.ENotFound && tc.mockFavorite != nil {
						mockNamespaceFavorites.On("GetNamespaceFavoriteByTRN", mock.Anything, tc.trn).Return(tc.mockFavorite, nil)
					}
				}
			}

			dbClient := &db.Client{
				NamespaceFavorites: mockNamespaceFavorites,
			}

			logger, _ := logger.NewForTest()
			testService := NewService(logger, dbClient, nil)

			result, err := testService.GetNamespaceFavoriteByTRN(ctx, tc.trn)

			if tc.expectError {
				assert.Error(t, err)
				assert.Equal(t, tc.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			require.NotNil(t, result)
			assert.Equal(t, tc.mockFavorite.Metadata.ID, result.Metadata.ID)
			assert.Equal(t, tc.mockFavorite.UserID, result.UserID)

		})
	}
}

// adminModeTestCaller returns the caller for an admin mode test: a user caller whose admin mode reads come from
// mockUsers, or a mock caller for a caller that isn't a user.
func adminModeTestCaller(t *testing.T, user *models.User, mockUsers *db.MockUsers) auth.Caller {
	if user == nil {
		return auth.NewMockCaller(t)
	}
	// The audit writer reads an admin's current admin mode, which is the state before the change.
	mockUsers.On("GetUserByID", mock.Anything, user.Metadata.ID).Return(user, nil).Maybe()
	return auth.NewUserCaller(user, nil, &db.Client{Users: mockUsers}, nil, nil)
}

// expectAdminModeAuditEvent sets up a transaction that writes one audit event matching match.
func expectAdminModeAuditEvent(ctx context.Context, t *testing.T, match func(event *db.AuditOutboxEvent) bool) (*db.MockTransactions, *db.MockAuditEventOutbox) {
	mockTransactions := db.NewMockTransactions(t)
	mockTransactions.On("BeginTx", mock.Anything).Return(ctx, nil)
	mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
	mockTransactions.On("CommitTx", mock.Anything).Return(nil)

	mockAuditOutbox := db.NewMockAuditEventOutbox(t)
	mockAuditOutbox.On("CreateOutboxEvent", mock.Anything, mock.MatchedBy(match)).Return(&db.AuditOutboxEvent{}, nil)

	return mockTransactions, mockAuditOutbox
}

func TestActivateAdminMode(t *testing.T) {
	adminUserID := "0193a1b2-0000-7000-8000-0000000000ad"
	admin := func() *models.User {
		return &models.User{Metadata: models.ResourceMetadata{ID: adminUserID}, Admin: true}
	}

	type testCase struct {
		name            string
		user            *models.User
		input           *ActivateAdminModeInput
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:  "admin activates with default duration",
			user:  admin(),
			input: &ActivateAdminModeInput{},
		},
		{
			name: "admin activates with custom duration",
			user: admin(),
			input: &ActivateAdminModeInput{
				Duration: func() *time.Duration { d := 2 * time.Hour; return &d }(),
			},
		},
		{
			name:            "non-admin user cannot activate",
			user:            &models.User{Metadata: models.ResourceMetadata{ID: "regular-user"}},
			input:           &ActivateAdminModeInput{},
			expectErrorCode: errors.EForbidden,
		},
		{
			name: "duration exceeds maximum",
			user: admin(),
			input: &ActivateAdminModeInput{
				Duration: func() *time.Duration { d := 7 * time.Hour; return &d }(),
			},
			expectErrorCode: errors.EInvalid,
		},
		{
			name: "duration is zero",
			user: admin(),
			input: &ActivateAdminModeInput{
				Duration: func() *time.Duration { d := time.Duration(0); return &d }(),
			},
			expectErrorCode: errors.EInvalid,
		},
		{
			name:            "non-user caller cannot activate",
			input:           &ActivateAdminModeInput{},
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			mockUsers := db.NewMockUsers(t)
			ctx := auth.WithCaller(context.Background(), adminModeTestCaller(t, tc.user, mockUsers))
			dbClient := &db.Client{Users: mockUsers}

			if tc.expectErrorCode == "" {
				mockUsers.On("UpdateUser", mock.Anything, mock.MatchedBy(func(u *models.User) bool {
					return u.AdminModeExpiration != nil && u.AdminModeExpiration.After(time.Now())
				})).Run(func(args mock.Arguments) {
					// Later reads see the update, so an event written after it would record admin mode on.
					tc.user.AdminModeExpiration = args.Get(1).(*models.User).AdminModeExpiration
				}).Return(&models.User{
					Metadata:            models.ResourceMetadata{ID: adminUserID},
					Admin:               true,
					AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
				}, nil)

				// The activation is in the system log, and the user wasn't in admin mode when activating it.
				dbClient.Transactions, dbClient.AuditEventOutbox = expectAdminModeAuditEvent(ctx, t, func(event *db.AuditOutboxEvent) bool {
					payload := string(event.Payload)
					return strings.Contains(string(event.Payload), `"action":"user.admin_mode_activate"`) &&
						event.RootGroupID == nil &&
						strings.Contains(payload, `"details_schema":"expiry"`) &&
						strings.Contains(payload, `"expires_at":"`) &&
						strings.Contains(payload, `"targets":[{"id":"`+adminUserID+`","type":"user"}]`) &&
						!strings.Contains(payload, `"admin_mode":true`)
				})
			}

			testLogger, _ := logger.NewForTest()
			svc := NewService(testLogger, dbClient, nil)

			result, err := svc.ActivateAdminMode(ctx, tc.input)

			if tc.expectErrorCode != "" {
				require.Error(t, err)
				assert.Equal(t, tc.expectErrorCode, errors.ErrorCode(err))
				assert.Nil(t, result)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, result)
			assert.True(t, result.AdminModeExpiration.After(time.Now()))
		})
	}
}

func TestDeactivateAdminMode(t *testing.T) {
	adminUserID := "0193a1b2-0000-7000-8000-0000000000ad"

	type testCase struct {
		name            string
		user            *models.User
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name: "admin deactivates successfully",
			user: &models.User{
				Metadata:            models.ResourceMetadata{ID: adminUserID},
				Admin:               true,
				AdminModeExpiration: func() *time.Time { t := time.Now().Add(time.Hour); return &t }(),
			},
		},
		{
			name:            "admin mode not active",
			user:            &models.User{Metadata: models.ResourceMetadata{ID: adminUserID}, Admin: true},
			expectErrorCode: errors.EInvalid,
		},
		{
			name:            "non-user caller cannot deactivate",
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			mockUsers := db.NewMockUsers(t)
			ctx := auth.WithCaller(context.Background(), adminModeTestCaller(t, tc.user, mockUsers))
			dbClient := &db.Client{Users: mockUsers}

			if tc.expectErrorCode == "" {
				mockUsers.On("UpdateUser", mock.Anything, mock.MatchedBy(func(u *models.User) bool {
					return u.AdminModeExpiration == nil
				})).Run(func(mock.Arguments) {
					// Later reads see the update, so an event written after it would record admin mode off.
					tc.user.AdminModeExpiration = nil
				}).Return(&models.User{
					Metadata: models.ResourceMetadata{ID: adminUserID},
					Admin:    true,
				}, nil)

				// The user deactivated admin mode while in it, so the actor is recorded in admin mode.
				dbClient.Transactions, dbClient.AuditEventOutbox = expectAdminModeAuditEvent(ctx, t, func(event *db.AuditOutboxEvent) bool {
					payload := string(event.Payload)
					return strings.Contains(string(event.Payload), `"action":"user.admin_mode_deactivate"`) &&
						event.RootGroupID == nil &&
						strings.Contains(payload, `"details_schema":"empty"`) &&
						strings.Contains(payload, `"admin_mode":true`)
				})
			}

			testLogger, _ := logger.NewForTest()
			svc := NewService(testLogger, dbClient, nil)

			result, err := svc.DeactivateAdminMode(ctx)

			if tc.expectErrorCode != "" {
				require.Error(t, err)
				assert.Equal(t, tc.expectErrorCode, errors.ErrorCode(err))
				assert.Nil(t, result)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, result)
			assert.Nil(t, result.AdminModeExpiration)
		})
	}
}

func TestSetNotificationPreferenceInputValidate(t *testing.T) {
	all := models.NotificationPreferenceScopeAll
	custom := models.NotificationPreferenceScopeCustom
	unknown := models.NotificationPreferenceScope("all")

	tests := []struct {
		name          string
		input         *SetNotificationPreferenceInput
		expectErrCode errors.CodeType
	}{
		{
			name:  "global scope",
			input: &SetNotificationPreferenceInput{Scope: &all},
		},
		{
			name:  "namespace inherits",
			input: &SetNotificationPreferenceInput{Inherit: true, NamespacePath: ptr.String("group")},
		},
		{
			name: "custom scope with custom events",
			input: &SetNotificationPreferenceInput{
				NamespacePath: ptr.String("group"),
				Scope:         &custom,
				CustomEvents:  &models.NotificationPreferenceCustomEvents{},
			},
		},
		{
			name:          "inherit without a namespace path",
			input:         &SetNotificationPreferenceInput{Inherit: true},
			expectErrCode: errors.EInvalid,
		},
		{
			name:          "inherit with a scope",
			input:         &SetNotificationPreferenceInput{Inherit: true, NamespacePath: ptr.String("group"), Scope: &all},
			expectErrCode: errors.EInvalid,
		},
		{
			name:          "empty namespace path",
			input:         &SetNotificationPreferenceInput{NamespacePath: ptr.String(""), Scope: &all},
			expectErrCode: errors.EInvalid,
		},
		{
			name:          "unknown scope",
			input:         &SetNotificationPreferenceInput{Scope: &unknown},
			expectErrCode: errors.EInvalid,
		},
		{
			name:          "custom scope without custom events",
			input:         &SetNotificationPreferenceInput{Scope: &custom},
			expectErrCode: errors.EInvalid,
		},
		{
			name:          "custom events without custom scope",
			input:         &SetNotificationPreferenceInput{Scope: &all, CustomEvents: &models.NotificationPreferenceCustomEvents{}},
			expectErrCode: errors.EInvalid,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.input.Validate()

			if test.expectErrCode != "" {
				require.Error(t, err)
				assert.Equal(t, test.expectErrCode, errors.ErrorCode(err))
				return
			}
			require.NoError(t, err)
		})
	}
}

// Record IDs the audit writer accepts as targets and actors.
const (
	userTestTargetUserID  = "0193a1b2-0000-7000-8000-000000000301"
	userTestCallerUserID  = "0193a1b2-0000-7000-8000-000000000302"
	userTestUserSessionID = "0193a1b2-0000-7000-8000-000000000303"
)

// userTestTransactions returns transactions that run on the caller's context, for tests that may not reach them.
func userTestTransactions(t *testing.T) *db.MockTransactions {
	mockTransactions := db.NewMockTransactions(t)
	mockTransactions.On("BeginTx", mock.Anything).Return(func(ctx context.Context) (context.Context, error) { return ctx, nil }).Maybe()
	mockTransactions.On("RollbackTx", mock.Anything).Return(nil).Maybe()
	mockTransactions.On("CommitTx", mock.Anything).Return(nil).Maybe()
	return mockTransactions
}
