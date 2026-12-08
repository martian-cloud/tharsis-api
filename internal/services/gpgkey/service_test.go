package gpgkey

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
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
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

type mockDBClient struct {
	*db.Client
	MockTransactions   *db.MockTransactions
	MockGroups         *db.MockGroups
	MockResourceLimits *db.MockResourceLimits
	MockActivityEvents *db.MockActivityEvents
	MockGPGKeys        *db.MockGPGKeys
}

func buildDBClientWithMocks(t *testing.T) *mockDBClient {
	mockTransactions := db.MockTransactions{}
	mockTransactions.Test(t)

	mockGroups := db.MockGroups{}
	mockGroups.Test(t)

	mockResourceLimits := db.MockResourceLimits{}
	mockResourceLimits.Test(t)

	mockActivityEvents := db.MockActivityEvents{}
	mockActivityEvents.Test(t)

	mockGPGKeys := db.MockGPGKeys{}
	mockGPGKeys.Test(t)

	return &mockDBClient{
		Client: &db.Client{
			Transactions:   &mockTransactions,
			Groups:         &mockGroups,
			ResourceLimits: &mockResourceLimits,
			ActivityEvents: &mockActivityEvents,
			GPGKeys:        &mockGPGKeys,
		},
		MockTransactions:   &mockTransactions,
		MockGroups:         &mockGroups,
		MockResourceLimits: &mockResourceLimits,
		MockActivityEvents: &mockActivityEvents,
		MockGPGKeys:        &mockGPGKeys,
	}
}

// TODO: Add the rest of the test cases needed to fully test this function.
// At present, it only tests the limit on number of GPG keys per group.
func TestCreateGPGKey(t *testing.T) {

	group1Name := "group-1-name"
	group1 := &models.Group{
		Metadata: models.ResourceMetadata{
			ID: "0193a1b2-0000-7000-8000-000000000001",
		},
		Name:        group1Name,
		Description: "group 1 description",
		ParentID:    "", // simulate a root group
		FullPath:    group1Name,
	}

	// a made-up GPG key for testing and its resulting fields
	armor := `-----BEGIN PGP PUBLIC KEY BLOCK-----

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
=HJT6
-----END PGP PUBLIC KEY BLOCK-----
`
	gpgKeyID := uint64(0x41F57AB6741F92F1)
	fingerprint := "C48F7F19B14E59433DF9402341F57AB6741F92F1"

	positiveGPGKey := models.GPGKey{
		Metadata: models.ResourceMetadata{
			ID: "0193a1b2-0000-7000-8000-000000000002",
		},
		GroupID:     "0193a1b2-0000-7000-8000-000000000001",
		ASCIIArmor:  armor,
		Fingerprint: fingerprint,
		GPGKeyID:    gpgKeyID,
	}

	publicArmor, privateArmor, privateInPublicArmor := newArmoredEntity(t)

	type testCase struct {
		expectErrorCode errors.CodeType
		input           *models.GPGKey
		expectOutput    *models.GPGKey
		name            string
		limit           int
		keyCount        int32
	}

	testCases := []testCase{

		{
			name:            "positive",
			input:           &positiveGPGKey,
			limit:           5,
			keyCount:        5,
			expectOutput:    &positiveGPGKey,
			expectErrorCode: "",
		},

		{
			name:            "negative, limit exceeded",
			input:           &positiveGPGKey,
			limit:           5,
			keyCount:        6,
			expectOutput:    nil,
			expectErrorCode: errors.EInvalid,
		},

		{
			name:            "negative, private key block",
			input:           &models.GPGKey{GroupID: "group-id-1", ASCIIArmor: privateArmor},
			expectErrorCode: errors.EInvalid,
		},

		{
			name:            "negative, private key material in a public key block",
			input:           &models.GPGKey{GroupID: "group-id-1", ASCIIArmor: privateInPublicArmor},
			expectErrorCode: errors.EInvalid,
		},

		{
			name:            "negative, second armor block",
			input:           &models.GPGKey{GroupID: "group-id-1", ASCIIArmor: armor + publicArmor},
			expectErrorCode: errors.EInvalid,
		},

		{
			name:         "positive, leading content is not stored",
			input:        &models.GPGKey{GroupID: "group-id-1", ASCIIArmor: "junk\n" + armor},
			limit:        5,
			keyCount:     5,
			expectOutput: &positiveGPGKey,
		},

		{
			name:         "positive, trailing content is not stored",
			input:        &models.GPGKey{GroupID: "group-id-1", ASCIIArmor: armor + "junk\n"},
			limit:        5,
			keyCount:     5,
			expectOutput: &positiveGPGKey,
		},

		{
			name:         "positive, content after the checksum line is not stored",
			input:        &models.GPGKey{GroupID: "group-id-1", ASCIIArmor: strings.Replace(armor, "=HJT6\n", "=HJT6\njunk\n", 1)},
			limit:        5,
			keyCount:     5,
			expectOutput: &positiveGPGKey,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			dbClient := buildDBClientWithMocks(t)
			rec := audittest.Stub(t, dbClient.Client)
			limiter := limits.NewLimitChecker(dbClient.Client)

			dbClient.MockTransactions.On("BeginTx", mock.Anything).Return(
				func(ctx context.Context) context.Context { return ctx },
				nil,
			)
			dbClient.MockTransactions.On("RollbackTx", mock.Anything).Return(nil)
			dbClient.MockTransactions.On("CommitTx", mock.Anything).Return(nil)

			mockAuthorizer := auth.MockAuthorizer{}
			mockAuthorizer.Test(t)

			mockMaintenanceMonitor := maintenance.NewMockMonitor(t)

			mockMaintenanceMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil)

			mockAuthorizer.On("RequireAccess", mock.Anything, mock.Anything, mock.Anything).Return(nil)

			dbClient.MockGroups.On("GetGroupByID", mock.Anything, mock.Anything).Return(group1, nil)

			var stored *models.GPGKey
			dbClient.MockGPGKeys.On("CreateGPGKey", mock.Anything, mock.Anything).
				Run(func(args mock.Arguments) { stored = args.Get(1).(*models.GPGKey) }).
				Return(
					func(_ context.Context, _ *models.GPGKey) *models.GPGKey {
						return test.expectOutput
					},
					nil,
				)

			dbClient.MockGPGKeys.On("GetGPGKeys", mock.Anything, mock.Anything).
				Return(
					func(ctx context.Context, input *db.GetGPGKeysInput) *db.GPGKeysResult {
						_ = ctx
						_ = input

						return &db.GPGKeysResult{
							PageInfo: &pagination.PageInfo{
								TotalCount: pagination.StaticCount(test.keyCount),
							},
						}
					},
					func(_ context.Context, _ *db.GetGPGKeysInput) error {
						return nil
					},
				)

			dbClient.MockResourceLimits.On("GetResourceLimit", mock.Anything, string(limits.ResourceLimitGPGKeysPerGroup)).
				Return(&models.ResourceLimit{
					Value: test.limit,
				}, nil)

			testCaller := auth.NewUserCaller(
				&models.User{
					Metadata: models.ResourceMetadata{
						ID: "0193a1b2-0000-7000-8000-000000000003",
					},
					Admin:    false,
					Username: "user1",
				},
				&mockAuthorizer,
				dbClient.Client,
				mockMaintenanceMonitor,
				nil,
			)

			logger, _ := logger.NewForTest()
			service := NewService(logger, dbClient.Client, limiter)

			// Call the service function.
			toCreate := CreateGPGKeyInput{
				GroupID:    test.input.GroupID,
				ASCIIArmor: test.input.ASCIIArmor,
			}

			actualOutput, actualError := service.CreateGPGKey(auth.WithCaller(ctx, testCaller), &toCreate)

			assert.Equal(t, test.expectErrorCode, errors.ErrorCode(actualError))
			assert.Equal(t, test.expectOutput, actualOutput)

			if test.expectErrorCode == "" {
				require.Equal(t, []audit.Action{audit.ActionGPGKeyCreate}, rec.Actions())
				event := rec.Event(audit.ActionGPGKeyCreate)
				assert.Equal(t, []audit.Target{{
					Type:      trn.TypeGPGKey,
					ID:        positiveGPGKey.Metadata.ID,
					Name:      "41F57AB6741F92F1",
					GroupPath: group1.FullPath,
				}}, event.Targets)
				assert.JSONEq(t, `{"fingerprint":"`+fingerprint+`","gpg_key_id":"41F57AB6741F92F1"}`, string(event.Details))

				activityEvents := rec.ActivityEvents()
				require.Len(t, activityEvents, 1)
				assert.Equal(t, models.ActionCreate, activityEvents[0].Action)
				assert.Equal(t, models.TargetGPGKey, activityEvents[0].TargetType)
				assert.Equal(t, positiveGPGKey.Metadata.ID, activityEvents[0].TargetID)
				assert.Equal(t, &group1.FullPath, activityEvents[0].NamespacePath)
			} else {
				assert.Empty(t, rec.Actions())
			}

			if stored != nil {
				// Only the parsed key is stored, re-armored, never content the decoder ignored.
				assert.Equal(t, fingerprint, stored.Fingerprint)
				assert.NotContains(t, stored.ASCIIArmor, "junk")
				entityList, err := openpgp.ReadArmoredKeyRing(strings.NewReader(stored.ASCIIArmor))
				require.NoError(t, err)
				require.Len(t, entityList, 1)
				assert.Equal(t, fingerprint, fmt.Sprintf("%016X", entityList[0].PrimaryKey.Fingerprint))
			}
		})
	}
}

func TestGPGKeyByID(t *testing.T) {
	sampleGPGKey := &models.GPGKey{
		Metadata: models.ResourceMetadata{
			ID:  "gpg-key-id-1",
			TRN: trn.TypeGPGKey.Build("my-group/123341"),
		},
		GroupID: "group-1",
	}

	type testCase struct {
		name            string
		authError       error
		gpgkey          *models.GPGKey
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:   "successfully get gpg key by id",
			gpgkey: sampleGPGKey,
		},
		{
			name:            "gpg key not found",
			expectErrorCode: errors.ENotFound,
		},
		{
			name:            "subject is not authorized to view gpg key",
			gpgkey:          sampleGPGKey,
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()

			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("UnauthorizedError", mock.Anything, false).Return(errors.New("not found", errors.WithErrorCode(errors.ENotFound))).Maybe()
			mockGPGKeys := db.NewMockGPGKeys(t)

			mockGPGKeys.On("GetGPGKeyByID", mock.Anything, sampleGPGKey.Metadata.ID).Return(test.gpgkey, nil)

			if test.gpgkey != nil {
				mockCaller.On("RequireAccessToInheritableResource", mock.Anything, types.GPGKeyModelType, mock.Anything).Return(test.authError)
			}

			dbClient := &db.Client{
				GPGKeys: mockGPGKeys,
			}

			service := &service{
				dbClient: dbClient,
			}

			actualGPGKey, err := service.GetGPGKeyByID(auth.WithCaller(ctx, mockCaller), sampleGPGKey.Metadata.ID)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.gpgkey, actualGPGKey)
		})
	}
}

func TestDeleteGPGKey(t *testing.T) {
	type testCase struct {
		authError       error
		name            string
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{
			name:            "subject is not authorized",
			authError:       errors.New("Forbidden", errors.WithErrorCode(errors.EForbidden)),
			expectErrorCode: errors.EForbidden,
		},
		{
			name: "subject is authorized",
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			gpgKey := &models.GPGKey{
				Metadata:    models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000002"},
				GroupID:     "0193a1b2-0000-7000-8000-000000000001",
				Fingerprint: "C48F7F19B14E59433DF9402341F57AB6741F92F1",
				GPGKeyID:    uint64(0x41F57AB6741F92F1),
			}

			// The audit write runs on the transaction's context, so it carries a caller it can record.
			userCaller := auth.NewUserCaller(&models.User{
				Metadata: models.ResourceMetadata{ID: "0193a1b2-0000-7000-8000-000000000003"},
				Username: "user1",
			}, nil, nil, nil, nil)

			mockCaller := auth.NewMockCaller(t)
			mockCaller.On("RequirePermission", mock.Anything, models.DeleteGPGKeyPermission, mock.Anything).Return(test.authError)

			mockTransactions := db.NewMockTransactions(t)
			mockGPGKeys := db.NewMockGPGKeys(t)
			mockGroups := db.NewMockGroups(t)

			if test.authError == nil {
				mockTransactions.On("BeginTx", mock.Anything).Return(auth.WithCaller(ctx, userCaller), nil)
				mockTransactions.On("RollbackTx", mock.Anything).Return(nil)
				mockTransactions.On("CommitTx", mock.Anything).Return(nil)
				mockGPGKeys.On("DeleteGPGKey", mock.Anything, gpgKey).Return(nil)
				mockGroups.On("GetGroupByID", mock.Anything, gpgKey.GroupID).Return(&models.Group{
					Metadata: models.ResourceMetadata{ID: gpgKey.GroupID},
					FullPath: "group-1",
				}, nil)
			}

			dbClient := &db.Client{
				Transactions: mockTransactions,
				GPGKeys:      mockGPGKeys,
				Groups:       mockGroups,
			}
			rec := audittest.Stub(t, dbClient)

			logger, _ := logger.NewForTest()
			service := &service{
				dbClient: dbClient,
				logger:   logger,
			}

			err := service.DeleteGPGKey(auth.WithCaller(ctx, mockCaller), gpgKey)

			if test.expectErrorCode != "" {
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				assert.Empty(t, rec.Actions())
				return
			}

			require.NoError(t, err)
			require.Equal(t, []audit.Action{audit.ActionGPGKeyDelete}, rec.Actions())
			assert.JSONEq(t, `{"fingerprint":"C48F7F19B14E59433DF9402341F57AB6741F92F1","gpg_key_id":"41F57AB6741F92F1"}`,
				string(rec.Event(audit.ActionGPGKeyDelete).Details))

			activityEvents := rec.ActivityEvents()
			require.Len(t, activityEvents, 1)
			assert.Equal(t, models.ActionDeleteChildResource, activityEvents[0].Action)
			assert.Equal(t, models.TargetGroup, activityEvents[0].TargetType)
			assert.Equal(t, gpgKey.GroupID, activityEvents[0].TargetID)
			assert.JSONEq(t, `{"name":"41F57AB6741F92F1","id":"`+gpgKey.Metadata.ID+`","type":"GPG_KEY"}`,
				string(activityEvents[0].Payload))
		})
	}
}

// newArmoredEntity generates a small EdDSA key and returns its armored public form, its armored private
// form, and its private key packets mislabelled as a public key block.
func newArmoredEntity(tb testing.TB) (string, string, string) {
	entity, err := openpgp.NewEntity("test", "", "test@invalid.example", &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA})
	require.NoError(tb, err)

	var public, private, privateInPublic bytes.Buffer

	w, err := armor.Encode(&public, openpgp.PublicKeyType, nil)
	require.NoError(tb, err)
	require.NoError(tb, entity.Serialize(w))
	require.NoError(tb, w.Close())

	w, err = armor.Encode(&private, openpgp.PrivateKeyType, nil)
	require.NoError(tb, err)
	require.NoError(tb, entity.SerializePrivate(w, nil))
	require.NoError(tb, w.Close())

	w, err = armor.Encode(&privateInPublic, openpgp.PublicKeyType, nil)
	require.NoError(tb, err)
	require.NoError(tb, entity.SerializePrivate(w, nil))
	require.NoError(tb, w.Close())

	return public.String(), private.String(), privateInPublic.String()
}

// A caller with no access to a resource gets the caller's denial for a missing ID and for an existing
// one, so the response does not say which IDs exist.
func TestGPGKeyIDMethodsMissingMatchesDenied(t *testing.T) {
	const gpgKeyID = "gpg-key-1"

	existing := &models.GPGKey{
		Metadata: models.ResourceMetadata{ID: gpgKeyID},
		GroupID:  "group-1",
	}

	tests := []struct {
		name string
		call func(ctx context.Context, svc *service) error
	}{
		{
			name: "GetGPGKeyByID",
			call: func(ctx context.Context, svc *service) error {
				_, err := svc.GetGPGKeyByID(ctx, gpgKeyID)

				return err
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			run := func(exists bool) error {
				mockGPGKeys := db.NewMockGPGKeys(t)
				mockAuthorizer := auth.NewMockAuthorizer(t)
				mockMonitor := maintenance.NewMockMonitor(t)

				mockMonitor.On("InMaintenanceMode", mock.Anything).Return(false, nil).Maybe()

				var found *models.GPGKey
				if exists {
					found = existing
				}

				mockGPGKeys.On("GetGPGKeyByID", mock.Anything, gpgKeyID).Return(found, nil)

				caller := auth.NewUserCaller(&models.User{Username: "no-access"}, mockAuthorizer, nil, mockMonitor, nil)
				denied := caller.UnauthorizedError(t.Context(), false)
				mockAuthorizer.On("RequireAccess", mock.Anything, mock.Anything, mock.Anything).Return(denied).Maybe()
				mockAuthorizer.On("RequireAccessToInheritableResource", mock.Anything, mock.Anything, mock.Anything).Return(denied).Maybe()

				svc := &service{dbClient: &db.Client{GPGKeys: mockGPGKeys}}

				return test.call(auth.WithCaller(t.Context(), caller), svc)
			}

			missingErr := run(false)
			deniedErr := run(true)

			require.Error(t, missingErr)
			require.Error(t, deniedErr)
			assert.Equal(t, errors.ENotFound, errors.ErrorCode(missingErr))
			assert.Equal(t, errors.ErrorCode(deniedErr), errors.ErrorCode(missingErr))
			assert.Equal(t, deniedErr.Error(), missingErr.Error())
		})
	}
}
