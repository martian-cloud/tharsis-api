package announcement

import (
	"context"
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
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/email"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

// announcementTestID is the ID of the announcement each write test changes; audit targets must be UUIDs.
const announcementTestID = "0193a1b2-0000-7000-8000-000000000331"

func TestNewService(t *testing.T) {
	logger, _ := logger.NewForTest()
	dbClient := &db.Client{}
	mockEnqueuer := email.NewMockEnqueuer(t)

	expect := &service{
		logger:        logger,
		dbClient:      dbClient,
		emailEnqueuer: mockEnqueuer,
	}

	assert.Equal(t, expect, NewService(logger, dbClient, mockEnqueuer))
}

func TestGetAnnouncementByID(t *testing.T) {
	testID := "test-announcement-id"
	endTime := time.Now().Add(time.Hour)
	sampleAnnouncement := &models.Announcement{
		Metadata: models.ResourceMetadata{
			ID: testID,
		},
		Message:     "Test announcement",
		StartTime:   time.Now().Add(-time.Hour),
		EndTime:     &endTime,
		Type:        models.AnnouncementTypeInfo,
		Dismissible: true,
		CreatedBy:   models.Actor{Subject: "test-user"},
	}

	type testCase struct {
		name               string
		expectAnnouncement *models.Announcement
		expectErrorCode    errors.CodeType
		withCaller         bool
		announcementFromDB *models.Announcement
	}

	tests := []testCase{
		{
			name:               "successfully get announcement by ID",
			expectAnnouncement: sampleAnnouncement,
			withCaller:         true,
			announcementFromDB: sampleAnnouncement,
		},
		{
			name:            "no caller returns error",
			expectErrorCode: errors.EUnauthorized,
		},
		{
			name:            "announcement not found",
			expectErrorCode: errors.ENotFound,
			withCaller:      true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockAnnouncements := db.NewMockAnnouncements(t)
			mockCaller := auth.NewMockCaller(t)

			if test.withCaller {
				ctx = auth.WithCaller(ctx, mockCaller)
				mockAnnouncements.On("GetAnnouncementByID", mock.Anything, testID).Return(test.announcementFromDB, nil)
			}

			dbClient := &db.Client{
				Announcements: mockAnnouncements,
			}

			service := &service{
				dbClient: dbClient,
			}

			announcement, err := service.GetAnnouncementByID(ctx, testID)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.expectAnnouncement, announcement)
		})
	}
}

func TestGetAnnouncementByTRN(t *testing.T) {
	testTRN := "test-announcement-trn"
	endTime := time.Now().Add(time.Hour)
	sampleAnnouncement := &models.Announcement{
		Metadata: models.ResourceMetadata{
			ID: "test-id",
		},
		Message:     "Test announcement",
		StartTime:   time.Now().Add(-time.Hour),
		EndTime:     &endTime,
		Type:        models.AnnouncementTypeInfo,
		Dismissible: true,
		CreatedBy:   models.Actor{Subject: "test-user"},
	}

	type testCase struct {
		name               string
		expectAnnouncement *models.Announcement
		expectErrorCode    errors.CodeType
		withCaller         bool
		announcementFromDB *models.Announcement
	}

	tests := []testCase{
		{
			name:               "successfully get announcement by TRN",
			expectAnnouncement: sampleAnnouncement,
			withCaller:         true,
			announcementFromDB: sampleAnnouncement,
		},
		{
			name:            "no caller returns error",
			expectErrorCode: errors.EUnauthorized,
		},
		{
			name:            "announcement not found",
			expectErrorCode: errors.ENotFound,
			withCaller:      true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockAnnouncements := db.NewMockAnnouncements(t)
			mockCaller := auth.NewMockCaller(t)

			if test.withCaller {
				ctx = auth.WithCaller(ctx, mockCaller)
				mockAnnouncements.On("GetAnnouncementByTRN", mock.Anything, testTRN).Return(test.announcementFromDB, nil)
			}

			dbClient := &db.Client{
				Announcements: mockAnnouncements,
			}

			service := &service{
				dbClient: dbClient,
			}

			announcement, err := service.GetAnnouncementByTRN(ctx, testTRN)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.expectAnnouncement, announcement)
		})
	}
}

func TestGetAnnouncements(t *testing.T) {
	endTime := time.Now().Add(time.Hour)
	sampleResult := &db.AnnouncementsResult{
		Announcements: []models.Announcement{
			{
				Metadata:    models.ResourceMetadata{ID: "test-1"},
				Message:     "Test announcement 1",
				StartTime:   time.Now().Add(-time.Hour),
				EndTime:     &endTime,
				Type:        models.AnnouncementTypeInfo,
				Dismissible: true,
				CreatedBy:   models.Actor{Subject: "test-user"},
			},
		},
		PageInfo: &pagination.PageInfo{},
	}

	type testCase struct {
		name            string
		input           *GetAnnouncementsInput
		expectResult    *db.AnnouncementsResult
		expectErrorCode errors.CodeType
		withCaller      bool
	}

	tests := []testCase{
		{
			name: "successfully get announcements",
			input: &GetAnnouncementsInput{
				Active: ptr.Bool(true),
			},
			expectResult: sampleResult,
			withCaller:   true,
		},
		{
			name:            "no caller returns error",
			expectErrorCode: errors.EUnauthorized,
			input:           &GetAnnouncementsInput{},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockAnnouncements := db.NewMockAnnouncements(t)
			mockCaller := auth.NewMockCaller(t)

			if test.withCaller {
				ctx = auth.WithCaller(ctx, mockCaller)

				expectedDBInput := &db.GetAnnouncementsInput{
					Sort:              test.input.Sort,
					PaginationOptions: test.input.PaginationOptions,
				}
				if test.input.Active != nil {
					expectedDBInput.Filter = &db.AnnouncementFilter{
						Active: test.input.Active,
					}
				}

				mockAnnouncements.On("GetAnnouncements", mock.Anything, expectedDBInput).Return(test.expectResult, nil)
			}

			dbClient := &db.Client{
				Announcements: mockAnnouncements,
			}

			service := &service{
				dbClient: dbClient,
			}

			result, err := service.GetAnnouncements(ctx, test.input)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.expectResult, result)
		})
	}
}

func TestCreateAnnouncement(t *testing.T) {
	testActor := mockCallerActor().WithSubject("testSubject")
	startTime := time.Now().Add(time.Hour)
	endTime := time.Now().Add(2 * time.Hour)

	type testCase struct {
		name               string
		input              *CreateAnnouncementInput
		expectAnnouncement *models.Announcement
		expectErrorCode    errors.CodeType
		isAdmin            bool
		authError          error
		expectEmailSubject string
	}

	tests := []testCase{
		{
			name: "admin can create announcement",
			input: &CreateAnnouncementInput{
				Message:     "Test announcement",
				StartTime:   &startTime,
				EndTime:     &endTime,
				Type:        models.AnnouncementTypeInfo,
				Dismissible: true,
			},
			expectAnnouncement: &models.Announcement{
				Metadata: models.ResourceMetadata{
					ID: announcementTestID,
				},
				Message:     "Test announcement",
				StartTime:   startTime,
				EndTime:     &endTime,
				Type:        models.AnnouncementTypeInfo,
				Dismissible: true,
				CreatedBy:   testActor,
			},
			isAdmin: true,
		},
		{
			name: "admin can create announcement with nil start time",
			input: &CreateAnnouncementInput{
				Message:     "Test announcement",
				StartTime:   nil,
				EndTime:     &endTime,
				Type:        models.AnnouncementTypeInfo,
				Dismissible: true,
			},
			expectAnnouncement: &models.Announcement{
				Metadata: models.ResourceMetadata{
					ID: announcementTestID,
				},
				Message:     "Test announcement",
				StartTime:   time.Now().UTC(),
				EndTime:     &endTime,
				Type:        models.AnnouncementTypeInfo,
				Dismissible: true,
				CreatedBy:   testActor,
			},
			isAdmin: true,
		},
		{
			name: "admin creates announcement and broadcasts email with default subject",
			input: &CreateAnnouncementInput{
				Message:     "Test announcement",
				StartTime:   &startTime,
				EndTime:     &endTime,
				Type:        models.AnnouncementTypeInfo,
				Dismissible: true,
				SendEmail:   true,
			},
			expectAnnouncement: &models.Announcement{
				Metadata:    models.ResourceMetadata{ID: announcementTestID},
				Message:     "Test announcement",
				StartTime:   startTime,
				EndTime:     &endTime,
				Type:        models.AnnouncementTypeInfo,
				Dismissible: true,
				CreatedBy:   testActor,
			},
			isAdmin:            true,
			expectEmailSubject: defaultAnnouncementEmailSubject,
		},
		{
			name: "admin creates announcement and broadcasts email with custom subject",
			input: &CreateAnnouncementInput{
				Message:      "Test announcement",
				StartTime:    &startTime,
				EndTime:      &endTime,
				Type:         models.AnnouncementTypeInfo,
				Dismissible:  true,
				SendEmail:    true,
				EmailSubject: ptr.String("Custom Subject"),
			},
			expectAnnouncement: &models.Announcement{
				Metadata:    models.ResourceMetadata{ID: announcementTestID},
				Message:     "Test announcement",
				StartTime:   startTime,
				EndTime:     &endTime,
				Type:        models.AnnouncementTypeInfo,
				Dismissible: true,
				CreatedBy:   testActor,
			},
			isAdmin:            true,
			expectEmailSubject: "Custom Subject",
		},
		{
			name: "email subject exceeding max length is rejected",
			input: &CreateAnnouncementInput{
				Message:      "Test announcement",
				StartTime:    &startTime,
				EndTime:      &endTime,
				Type:         models.AnnouncementTypeInfo,
				Dismissible:  true,
				SendEmail:    true,
				EmailSubject: ptr.String(strings.Repeat("a", models.MaxEmailSubjectLength+1)),
			},
			isAdmin:         true,
			expectErrorCode: errors.EInvalid,
		},
		{
			name: "non-admin caller cannot create announcement",
			input: &CreateAnnouncementInput{
				Message:     "Test announcement",
				StartTime:   &startTime,
				EndTime:     &endTime,
				Type:        models.AnnouncementTypeInfo,
				Dismissible: true,
			},
			expectErrorCode: errors.EForbidden,
		},
		{
			name: "auth error",
			input: &CreateAnnouncementInput{
				Message:     "Test announcement",
				StartTime:   &startTime,
				EndTime:     &endTime,
				Type:        models.AnnouncementTypeInfo,
				Dismissible: true,
			},
			expectErrorCode: errors.EUnauthorized,
			authError:       errors.New("auth error", errors.WithErrorCode(errors.EUnauthorized)),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockAnnouncements := db.NewMockAnnouncements(t)
			mockCaller := auth.NewMockCaller(t)
			mockUsers := db.NewMockUsers(t)
			mockEnqueuer := email.NewMockEnqueuer(t)
			mockTransactions := db.NewMockTransactions(t)

			mockTransactions.On("BeginTx", mock.Anything).Return(func(ctx context.Context) context.Context {
				return auth.WithCaller(ctx, &auth.SystemCaller{})
			}, nil).Maybe()
			mockTransactions.On("RollbackTx", mock.Anything).Return(nil).Maybe()
			mockTransactions.On("CommitTx", mock.Anything).Return(nil).Maybe()

			if test.authError == nil {
				ctx = auth.WithCaller(ctx, mockCaller)
				mockCaller.On("IsAdminModeActivated", mock.Anything).Return(test.isAdmin)

				if test.isAdmin && test.expectErrorCode == "" {
					mockCaller.On("GetActor").Return(testActor)
					mockAnnouncements.On("CreateAnnouncement", mock.Anything, mock.AnythingOfType("*models.Announcement")).Return(test.expectAnnouncement, nil)
				}

				if test.input.SendEmail && test.isAdmin && test.expectErrorCode == "" {
					mockEnqueuer.On("EnqueueEmail", mock.Anything, mock.MatchedBy(func(in *email.EnqueueEmailInput) bool {
						// Announcement emails are retained (never ephemeral).
						return in.Subject == test.expectEmailSubject && in.SendToAllUsers && in.Retain
					})).Return(nil)
				}
			}

			dbClient := &db.Client{
				Announcements: mockAnnouncements,
				Users:         mockUsers,
				Transactions:  mockTransactions,
			}
			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()

			service := &service{
				logger:        logger,
				dbClient:      dbClient,
				emailEnqueuer: mockEnqueuer,
			}

			announcement, err := service.CreateAnnouncement(ctx, test.input)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.expectAnnouncement, announcement)
			require.Equal(t, []audit.Action{audit.ActionAnnouncementCreate}, rec.Actions())
			event := rec.Event(audit.ActionAnnouncementCreate)
			assert.Equal(t, []audit.Target{{Type: trn.TypeAnnouncement, ID: announcementTestID}}, event.Targets)
			// The message is free text and is never recorded.
			assert.JSONEq(t, `{}`, string(event.Details))
		})
	}
}

func TestUpdateAnnouncement(t *testing.T) {
	testSubject := "testSubject"
	testID := announcementTestID
	endTime := time.Now().Add(2 * time.Hour)

	existingAnnouncement := &models.Announcement{
		Metadata: models.ResourceMetadata{
			ID: testID,
		},
		Message:     "Original message",
		StartTime:   time.Now().Add(time.Hour),
		EndTime:     &endTime,
		Type:        models.AnnouncementTypeInfo,
		Dismissible: true,
		CreatedBy:   models.Actor{Subject: testSubject},
	}

	updatedMessage := "Updated message"
	updatedType := models.AnnouncementTypeWarning

	type testCase struct {
		name                 string
		expectAnnouncement   *models.Announcement
		expectErrorCode      errors.CodeType
		isAdmin              bool
		existingAnnouncement *models.Announcement
	}

	tests := []testCase{
		{
			name: "admin can update announcement",
			expectAnnouncement: &models.Announcement{
				Metadata: models.ResourceMetadata{
					ID: testID,
				},
				Message:     updatedMessage,
				StartTime:   existingAnnouncement.StartTime,
				Type:        updatedType,
				Dismissible: existingAnnouncement.Dismissible,
				CreatedBy:   models.Actor{Subject: testSubject},
			},
			isAdmin:              true,
			existingAnnouncement: existingAnnouncement,
		},
		{
			name:            "non-admin caller cannot update announcement",
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "announcement not found",
			expectErrorCode: errors.ENotFound,
			isAdmin:         true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockAnnouncements := db.NewMockAnnouncements(t)
			mockTransactions := db.NewMockTransactions(t)
			mockCaller := auth.NewMockCaller(t)

			mockCaller.On("IsAdminModeActivated", mock.Anything).Return(test.isAdmin)

			if test.isAdmin {
				mockCaller.On("GetSubject").Return(testSubject).Maybe()
				mockAnnouncements.On("GetAnnouncementByID", mock.Anything, testID).Return(test.existingAnnouncement, nil)

				if test.existingAnnouncement != nil {
					mockAnnouncements.On("UpdateAnnouncement", mock.Anything, test.expectAnnouncement).Return(test.expectAnnouncement, nil)
					mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
					mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
					mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				}
			}

			dbClient := &db.Client{
				Announcements: mockAnnouncements,
				Transactions:  mockTransactions,
			}
			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()

			service := &service{
				logger:   logger,
				dbClient: dbClient,
			}

			announcement, err := service.UpdateAnnouncement(auth.WithCaller(ctx, mockCaller), &UpdateAnnouncementInput{
				ID:      testID,
				Message: &updatedMessage,
				Type:    &updatedType,
			})

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.expectAnnouncement, announcement)
			require.Equal(t, []audit.Action{audit.ActionAnnouncementUpdate}, rec.Actions())
			event := rec.Event(audit.ActionAnnouncementUpdate)
			assert.Equal(t, []audit.Target{{Type: trn.TypeAnnouncement, ID: announcementTestID}}, event.Targets)
			// The input clears the end time, which is the only field it doesn't name.
			assert.JSONEq(t, `{"changed_fields":["message","end_time","type"]}`, string(event.Details))
		})
	}
}

func TestDeleteAnnouncement(t *testing.T) {
	testSubject := "testSubject"
	testID := announcementTestID
	endTime := time.Now().Add(2 * time.Hour)

	existingAnnouncement := &models.Announcement{
		Metadata: models.ResourceMetadata{
			ID:      testID,
			Version: 1,
		},
		Message:     "Test message",
		StartTime:   time.Now().Add(time.Hour),
		EndTime:     &endTime,
		Type:        models.AnnouncementTypeInfo,
		Dismissible: true,
		CreatedBy:   models.Actor{Subject: testSubject},
	}

	type testCase struct {
		name                 string
		expectErrorCode      errors.CodeType
		isAdmin              bool
		existingAnnouncement *models.Announcement
	}

	tests := []testCase{
		{
			name:                 "admin can delete announcement",
			isAdmin:              true,
			existingAnnouncement: existingAnnouncement,
		},
		{
			name:            "non-admin caller cannot delete announcement",
			expectErrorCode: errors.EForbidden,
		},
		{
			name:            "announcement not found",
			expectErrorCode: errors.ENotFound,
			isAdmin:         true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockAnnouncements := db.NewMockAnnouncements(t)
			mockTransactions := db.NewMockTransactions(t)
			mockCaller := auth.NewMockCaller(t)

			mockCaller.On("IsAdminModeActivated", mock.Anything).Return(test.isAdmin)

			if test.isAdmin {
				mockCaller.On("GetSubject").Return(testSubject).Maybe()
				mockAnnouncements.On("GetAnnouncementByID", mock.Anything, testID).Return(test.existingAnnouncement, nil)

				if test.existingAnnouncement != nil {
					mockAnnouncements.On("DeleteAnnouncement", mock.Anything, existingAnnouncement).Return(nil)
					mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, &auth.SystemCaller{}), nil)
					mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
					mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				}
			}

			dbClient := &db.Client{
				Announcements: mockAnnouncements,
				Transactions:  mockTransactions,
			}
			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()

			service := &service{
				logger:   logger,
				dbClient: dbClient,
			}

			err := service.DeleteAnnouncement(auth.WithCaller(ctx, mockCaller), &DeleteAnnouncementInput{
				ID: testID,
			})

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			require.Equal(t, []audit.Action{audit.ActionAnnouncementDelete}, rec.Actions())
			assert.Equal(t, []audit.Target{{Type: trn.TypeAnnouncement, ID: announcementTestID}},
				rec.Event(audit.ActionAnnouncementDelete).Targets)
		})
	}
}

// mockCallerActor returns a valid user actor for mock caller GetActor stubs.
func mockCallerActor() models.Actor {
	return models.NewUserActor("9c8b7a6d-5e4f-3a2b-1c0d-9e8f7a6b5c4d")
}
