package controllers

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/response"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/sign"
)

// auditLogKeysCacheControl lets clients and proxies cache the key list briefly. A rotation creates the new key and
// signs with it at once, so a cached list can miss the key the latest checkpoints are signed with for up to max-age.
// The cap is kept short for that reason, and a verifier that meets a checkpoint signed by a key it doesn't know
// must refetch the list, skipping its cache, before rejecting the checkpoint. The server's own cache of the list
// (sign.CheckpointKeyManager.PublishedKeys) is dropped on every key change, so that refetch sees the new key.
const auditLogKeysCacheControl = "public, max-age=60"

// auditLogKeysResponse is the body of GET /.well-known/audit-log-keys.
type auditLogKeysResponse struct {
	Keys []sign.PublishedCheckpointKey `json:"keys"`
}

type auditLogKeysController struct {
	respWriter     response.Writer
	checkpointKeys sign.CheckpointKeyManager
}

// NewAuditLogKeysController returns the controller for the audit log keys endpoint, which serves every checkpoint
// signing key that has ever signed, the way OIDC providers serve a JWKS. It is unauthenticated: verifiers trust the
// keys the platform publishes, and exports embed the response.
func NewAuditLogKeysController(respWriter response.Writer, checkpointKeys sign.CheckpointKeyManager) Controller {
	return &auditLogKeysController{respWriter: respWriter, checkpointKeys: checkpointKeys}
}

// RegisterRoutes adds the audit log keys route to the router.
func (c *auditLogKeysController) RegisterRoutes(router chi.Router) {
	router.Get("/.well-known/audit-log-keys", c.getKeys)
}

func (c *auditLogKeysController) getKeys(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	keys, err := c.checkpointKeys.PublishedKeys(ctx)
	if err != nil {
		c.respWriter.RespondWithError(ctx, w, err)
		return
	}

	w.Header().Set("Cache-Control", auditLogKeysCacheControl)
	c.respWriter.RespondWithJSON(ctx, w, &auditLogKeysResponse{Keys: keys}, http.StatusOK)
}
