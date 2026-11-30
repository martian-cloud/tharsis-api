package signingkey

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/maintenance"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

func TestRotateSigningKey(t *testing.T) {
	newKey := &models.AsymSigningKey{Metadata: models.ResourceMetadata{ID: "new-key"}, Status: models.AsymSigningKeyStatusActive}
	activeAdminMode := time.Now().Add(time.Hour)
	expiredAdminMode := time.Now().Add(-time.Hour)

	type testCase struct {
		name            string
		caller          string // admin, admin-mode-off, user or service-account
		usage           models.AsymSigningKeyUsage
		rotateJWS       bool
		rotateAudit     bool
		rotateErr       error
		expectErrorCode errors.CodeType
	}

	testCases := []testCase{
		{name: "admin rotates the JWT signing key", caller: "admin", usage: models.AsymSigningKeyUsageJWS, rotateJWS: true},
		{name: "admin rotates the audit checkpoint key", caller: "admin", usage: models.AsymSigningKeyUsageAuditCheckpoint, rotateAudit: true},
		{name: "a concurrent rotation keeps its error code", caller: "admin", usage: models.AsymSigningKeyUsageJWS, rotateJWS: true,
			rotateErr: errors.New("already being rotated", errors.WithErrorCode(errors.EConflict)), expectErrorCode: errors.EConflict},
		{name: "unknown usage", caller: "admin", usage: "unspecified", expectErrorCode: errors.EInvalid},
		{name: "admin without admin mode", caller: "admin-mode-off", usage: models.AsymSigningKeyUsageJWS, expectErrorCode: errors.EForbidden},
		{name: "non-admin user", caller: "user", usage: models.AsymSigningKeyUsageJWS, expectErrorCode: errors.EForbidden},
		{name: "service account", caller: "service-account", usage: models.AsymSigningKeyUsageJWS, expectErrorCode: errors.EForbidden},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			mockUsers := db.NewMockUsers(t)
			dbClient := &db.Client{Users: mockUsers}
			mockAuthorizer := auth.NewMockAuthorizer(t)
			mockMaintenanceMonitor := maintenance.NewMockMonitor(t)

			var caller auth.Caller
			switch test.caller {
			case "admin", "admin-mode-off", "user":
				user := &models.User{Metadata: models.ResourceMetadata{ID: "user-1"}, Username: "user1", Admin: test.caller != "user"}
				switch test.caller {
				case "admin":
					user.AdminModeExpiration = &activeAdminMode
				case "admin-mode-off":
					user.AdminModeExpiration = &expiredAdminMode
				}
				mockUsers.On("GetUserByID", mock.Anything, "user-1").Return(user, nil).Maybe()
				caller = auth.NewUserCaller(user, mockAuthorizer, dbClient, mockMaintenanceMonitor, nil)
			case "service-account":
				caller = auth.NewServiceAccountCaller("sa-1", "group/sa", mockAuthorizer, dbClient, mockMaintenanceMonitor)
			}

			jwtKeys := sign.NewMockJWTKeyManager(t)
			checkpointKeys := sign.NewMockCheckpointKeyManager(t)
			if test.rotateJWS {
				jwtKeys.On("RotateKey", mock.Anything).Return(resultFor(newKey, test.rotateErr), test.rotateErr)
			}
			if test.rotateAudit {
				checkpointKeys.On("RotateKey", mock.Anything).Return(resultFor(newKey, test.rotateErr), test.rotateErr)
			}

			testLogger, _ := logger.NewForTest()
			service := NewService(testLogger, jwtKeys, checkpointKeys)

			key, err := service.RotateSigningKey(auth.WithCaller(context.Background(), caller), &RotateSigningKeyInput{KeyUsage: test.usage})

			if test.expectErrorCode != "" {
				require.Error(t, err)
				assert.Equal(t, test.expectErrorCode, errors.ErrorCode(err))
				assert.Nil(t, key)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, newKey, key)
		})
	}
}

// resultFor returns the key a mocked rotation returns: none when it fails.
func resultFor(key *models.AsymSigningKey, err error) *models.AsymSigningKey {
	if err != nil {
		return nil
	}
	return key
}
