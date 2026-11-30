package controllers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/response"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

func TestAuditLogKeysController(t *testing.T) {
	testLogger, _ := logger.NewForTest()

	serve := func(keys *sign.MockCheckpointKeyManager) *httptest.ResponseRecorder {
		router := chi.NewRouter()
		NewAuditLogKeysController(response.NewWriter(testLogger), keys).RegisterRoutes(router)
		recorder := httptest.NewRecorder()
		// No caller on the request: the endpoint is public, like a JWKS.
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/.well-known/audit-log-keys", nil))
		return recorder
	}

	t.Run("lists every key that has signed", func(t *testing.T) {
		keys := sign.NewMockCheckpointKeyManager(t)
		keys.On("PublishedKeys", mock.Anything).Return([]sign.PublishedCheckpointKey{
			{VerifierKey: "tharsis-audit/key/a+1a2b3c4d+AR", Status: models.AsymSigningKeyStatusDecommissioned},
			{VerifierKey: "tharsis-audit/key/b+5e6f7a8b+AT", Status: models.AsymSigningKeyStatusActive},
		}, nil)

		recorder := serve(keys)
		require.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t, "public, max-age=60", recorder.Header().Get("Cache-Control"))
		assert.Contains(t, recorder.Header().Get("Content-Type"), "application/json")

		var body struct {
			Keys []struct {
				VerifierKey string `json:"verifier_key"`
				Status      string `json:"status"`
			} `json:"keys"`
		}
		require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
		require.Len(t, body.Keys, 2)
		assert.Equal(t, "tharsis-audit/key/a+1a2b3c4d+AR", body.Keys[0].VerifierKey)
		assert.Equal(t, "decommissioned", body.Keys[0].Status)
		assert.Equal(t, "active", body.Keys[1].Status)
	})

	t.Run("no keys is an empty list, not null", func(t *testing.T) {
		keys := sign.NewMockCheckpointKeyManager(t)
		keys.On("PublishedKeys", mock.Anything).Return([]sign.PublishedCheckpointKey{}, nil)

		recorder := serve(keys)
		require.Equal(t, http.StatusOK, recorder.Code)
		assert.JSONEq(t, `{"keys":[]}`, recorder.Body.String())
	})

	t.Run("errors", func(t *testing.T) {
		keys := sign.NewMockCheckpointKeyManager(t)
		keys.On("PublishedKeys", mock.Anything).Return(nil, errors.New("database down", errors.WithErrorCode(errors.EServiceUnavailable)))

		recorder := serve(keys)
		assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
	})
}
