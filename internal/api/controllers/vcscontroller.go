package controllers

import (
	"encoding/json"
	stderrors "errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/middleware"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/response"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/services/vcs"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

const (
	// gitLabEventHeader is the header containing the event type for GitLab.
	gitLabEventHeader = "X-Gitlab-Event"

	// gitHubEventHeader is the header containing the event type for GitHub.
	gitHubEventHeader = "X-GitHub-Event"

	// oAuthCallbackResponseBody is the response returned for a successful
	// OAuth flow completion.
	oAuthCallbackResponseBody = `
	<html>
	<head>
	<title>VCS Provider OAuth Setup</title>
	<style type="text/css">
	body {
		font-family: monospace;
		color: #fff;
		background-color: #000;
	}
	</style>
	</head>
	<body>
	<p>Tharsis has authenticated with the VCS provider successfully. This page can now be closed.</p>
	</body>
	</html>
	`
)

// gitLabWebhookRequest represents a GitLab webhook request.
type gitLabWebhookRequest struct {
	// Used only for merge requests.
	ObjectAttributes struct {
		Source struct {
			// Contains the full path of the source repository.
			PathWithNamespace string `json:"path_with_namespace"`
		} `json:"source"`

		// The branch this MR is for.
		TargetBranch string `json:"target_branch"`
		// The branch this MR originated from.
		SourceBranch string `json:"source_branch"`
		// Allows filtering merge requests based on action.
		Action string `json:"action"`
		// Web URL of the merge request.
		URL string `json:"url"`
		// Project-scoped merge request number.
		IID int `json:"iid"`

		// Used only for merge requests.
		LastCommit struct {
			// Contains the ID for the head commit.
			ID string `json:"id"`
		} `json:"last_commit"`
	} `json:"object_attributes"`

	// Used only for merge requests.
	User struct {
		Username string `json:"username"`
	} `json:"user"`

	UserUsername string `json:"user_username"` // User who pushed, for push and tag events.
	Before       string `json:"before"`        // Commit SHA before push event.
	After        string `json:"after"`         // Commit SHA after push event.
	Ref          string `json:"ref"`           // Tag or branch name.
}

// gitHubWebhookRequest represents a GitHub webhook request.
type gitHubWebhookRequest struct {
	// Allows filtering merge requests based on action.
	Action string `json:"action"`

	// Used only for pull requests.
	PullRequest struct {
		Head struct {
			CommitSHA    string `json:"sha"`
			SourceBranch string `json:"ref"`
			Repo         struct {
				SourceRepository string `json:"full_name"`
			} `json:"repo"`
		} `json:"head"`

		Base struct {
			TargetBranch string `json:"ref"`
		} `json:"base"`

		HTMLURL string `json:"html_url"`
		Number  int    `json:"number"`
	} `json:"pull_request"`

	// User who triggered the event.
	Sender struct {
		Login string `json:"login"`
	} `json:"sender"`

	Before string `json:"before"` // Commit SHA before push event.
	After  string `json:"after"`  // Commit SHA after push event.
	Ref    string `json:"ref"`    // Tag or branch name.
}

type vcsController struct {
	logger         logger.Logger
	respWriter     response.Writer
	authenticator  auth.Authenticator
	serviceCatalog *services.Catalog
}

// NewVCSController creates an instance of vcsController.
func NewVCSController(
	logger logger.Logger,
	respWriter response.Writer,
	authenticator auth.Authenticator,
	serviceCatalog *services.Catalog,
) Controller {
	return &vcsController{
		logger,
		respWriter,
		authenticator,
		serviceCatalog,
	}
}

// maxVCSWebhookBodySize caps a VCS webhook payload. Push and merge request events are usually a few KB;
// this leaves room for large pushes without accepting GitHub's 25 MB maximum.
const maxVCSWebhookBodySize = 5 * 1024 * 1024 // 5 MiB

// RegisterRoutes adds routes to the router.
func (c *vcsController) RegisterRoutes(router chi.Router) {
	// OAuth handler.
	router.Get("/vcs/auth/callback", c.OAuthHandler)

	// Webhook handler.
	// Webhooks authenticate in the handler, so they would otherwise get the unauthenticated cap.
	router.With(middleware.LimitRequestBody(maxVCSWebhookBodySize, c.respWriter)).
		Post("/vcs/events", c.DesignateEventHandler)
}

func (c *vcsController) OAuthHandler(w http.ResponseWriter, r *http.Request) {
	queries := r.URL.Query()

	// Use the system caller.
	request := r.WithContext(auth.WithCaller(r.Context(), &auth.SystemCaller{}))

	if err := c.serviceCatalog.VCSService.ProcessOAuth(request.Context(), &vcs.ProcessOAuthInput{
		AuthorizationCode: queries.Get("code"),
		State:             queries.Get("state"),
	}); err != nil {
		// Return a simple EUnauthorized here.
		c.logger.WithContextFields(r.Context()).Infof("Unauthorized request to %s %s: %v", r.Method, r.URL.Path, err)
		c.respWriter.RespondWithError(r.Context(), w, errors.New("Unauthorized", errors.WithErrorCode(errors.EUnauthorized)))
		return
	}

	// Return some HTML indicating the flow has completed.
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write([]byte(oAuthCallbackResponseBody)); err != nil {
		c.logger.WithContextFields(r.Context()).Errorf("failed to write callback response body in OAuthHandler: %v", err)
		c.respWriter.RespondWithError(r.Context(), w, errors.New("Internal error has occurred"))
	}
}

func (c *vcsController) DesignateEventHandler(w http.ResponseWriter, r *http.Request) {
	// Authenticate the request.
	caller, err := c.authenticator.Authenticate(r.Context(), findToken(r), false)
	if err != nil {
		c.logger.WithContextFields(r.Context()).Infof("Unauthorized request to %s %s: %v", r.Method, r.URL.Path, err)
		c.respWriter.RespondWithError(r.Context(), w, errors.Wrap(err, "unauthorized", errors.WithErrorCode(errors.EUnauthorized)))
		return
	}

	// Make sure this is a VCS caller.
	vcsCaller, ok := caller.(*auth.VCSWorkspaceLinkCaller)
	if !ok {
		c.respWriter.RespondWithError(r.Context(), w, errors.New("Invalid token", errors.WithErrorCode(errors.EForbidden)))
		return
	}

	// Add caller to request context.
	r = r.WithContext(auth.WithCaller(r.Context(), caller))

	// Call the appropriate handler for provider type.
	switch models.VCSProviderType(vcsCaller.Provider.Type) {
	case models.GitLabProviderType:
		err = c.gitLabHandler(r)
	case models.GitHubProviderType:
		err = c.gitHubHandler(r)

	default:
		// Should never happen, but we'll handle it anyway.
		err = errors.New("invalid provider type: %s", vcsCaller.Provider.Type, errors.WithErrorCode(errors.EInvalid))
	}

	if err != nil {
		c.respWriter.RespondWithError(r.Context(), w, err)
		return
	}

	c.respWriter.RespondWithJSON(r.Context(), w, nil, http.StatusOK)
}

func (c *vcsController) gitLabHandler(r *http.Request) error {
	var req gitLabWebhookRequest
	if err := decodeWebhookPayload(r, &req); err != nil {
		return err
	}

	sender := req.UserUsername
	if sender == "" {
		sender = req.User.Username
	}

	return c.serviceCatalog.VCSService.ProcessWebhookEvent(r.Context(), &vcs.ProcessWebhookEventInput{
		Action:             req.ObjectAttributes.Action,
		HeadCommitID:       req.ObjectAttributes.LastCommit.ID,
		EventHeader:        r.Header.Get(gitLabEventHeader),
		SourceRepository:   req.ObjectAttributes.Source.PathWithNamespace,
		SourceBranch:       req.ObjectAttributes.SourceBranch,
		TargetBranch:       req.ObjectAttributes.TargetBranch,
		MergeRequestURL:    req.ObjectAttributes.URL,
		MergeRequestNumber: req.ObjectAttributes.IID,
		Sender:             sender,
		Before:             req.Before,
		After:              req.After,
		Ref:                req.Ref,
	})
}

func (c *vcsController) gitHubHandler(r *http.Request) error {
	var req gitHubWebhookRequest
	if err := decodeWebhookPayload(r, &req); err != nil {
		return err
	}

	return c.serviceCatalog.VCSService.ProcessWebhookEvent(r.Context(), &vcs.ProcessWebhookEventInput{
		Action:             req.Action,
		HeadCommitID:       req.PullRequest.Head.CommitSHA,
		EventHeader:        r.Header.Get(gitHubEventHeader),
		SourceRepository:   req.PullRequest.Head.Repo.SourceRepository,
		SourceBranch:       req.PullRequest.Head.SourceBranch,
		TargetBranch:       req.PullRequest.Base.TargetBranch,
		MergeRequestURL:    req.PullRequest.HTMLURL,
		MergeRequestNumber: req.PullRequest.Number,
		Sender:             req.Sender.Login,
		Before:             req.Before,
		After:              req.After,
		Ref:                req.Ref,
	})
}

// decodeWebhookPayload decodes the webhook request body into req.
func decodeWebhookPayload(r *http.Request, req any) error {
	if err := json.NewDecoder(r.Body).Decode(req); err != nil {
		// A body with no Content-Length is only found to be over the limit while reading it.
		var maxBytesErr *http.MaxBytesError
		if stderrors.As(err, &maxBytesErr) {
			return errors.New("webhook payload exceeds maximum size of %d bytes", maxVCSWebhookBodySize, errors.WithErrorCode(errors.ETooLarge))
		}
		return errors.Wrap(err, "failed to decode webhook payload", errors.WithErrorCode(errors.EInvalid))
	}
	return nil
}

// findToken find the token from the request and returns it.
func findToken(r *http.Request) string {
	// Check if GitHub token, passed in via query param.
	gitHub := r.URL.Query().Get("token")
	if len(gitHub) > 0 {
		return gitHub
	}

	// Check if GitLab webhook token.
	return r.Header.Get("X-Gitlab-Token")
}
