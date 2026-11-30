package audit

import (
	"context"
	"fmt"
	"net/netip"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
)

// Bounds from the envelope schema's request object.
const (
	maxRequestIPLength        = 64
	maxRequestUserAgentLength = 512
)

// resolveActor returns the acting principal for the caller. Every caller type the API authenticates is
// recorded, including jobs and the system, which get audit events but no activity events. Service accounts, jobs
// and VCS providers also carry a snapshot of their TRN; a user never does, since its TRN names its username.
func resolveActor(ctx context.Context, caller auth.Caller) (Actor, error) {
	switch c := caller.(type) {
	case *auth.UserCaller:
		actor := Actor{Type: ActorTypeUser, ID: c.User.Metadata.ID, Auth: ActorAuth{Method: AuthMethodIDPToken}}
		if c.UserSessionID != nil {
			actor.Auth.Method = AuthMethodUserSession
			actor.Auth.TokenID = *c.UserSessionID
		}
		// Reads the user only when it is an admin, to get the current admin mode expiry.
		actor.Auth.AdminMode = c.IsAdminModeActivated(ctx)
		return actor, nil
	case *auth.ServiceAccountCaller:
		return Actor{
			Type:        ActorTypeServiceAccount,
			ID:          c.ServiceAccountID,
			TRNSnapshot: c.GetActor().TRN,
			Auth:        ActorAuth{Method: AuthMethodServiceAccountToken},
		}, nil
	case *auth.JobCaller:
		if c.Job == nil {
			return Actor{}, fmt.Errorf("job caller has no job")
		}
		return Actor{Type: ActorTypeJob, ID: c.Job.Metadata.ID, TRNSnapshot: c.JobTRN, Auth: ActorAuth{Method: AuthMethodJobToken}}, nil
	case *auth.VCSWorkspaceLinkCaller:
		return Actor{
			Type:        ActorTypeVCSProvider,
			ID:          c.Provider.Metadata.ID,
			TRNSnapshot: c.Provider.Metadata.TRN,
			Auth:        ActorAuth{Method: AuthMethodVCSLinkToken},
		}, nil
	case *auth.SCIMCaller:
		return Actor{Type: ActorTypeSCIM, Auth: ActorAuth{Method: AuthMethodSCIMToken}}, nil
	case *auth.FederatedRegistryCaller:
		// The caller is identified only by its token's subject, which isn't an opaque record ID.
		return Actor{Type: ActorTypeFederatedRegistry, Auth: ActorAuth{Method: AuthMethodFederatedRegistryToken}}, nil
	case *auth.SystemCaller:
		return Actor{Type: ActorTypeSystem, Auth: ActorAuth{Method: AuthMethodInternal}}, nil
	default:
		// Fail closed: an action by a caller the catalog can't describe doesn't happen.
		return Actor{}, fmt.Errorf("unsupported caller type %T", caller)
	}
}

// resolveRequest returns the request metadata recorded for a machine actor, or nil. A user's IP and user agent
// are personal data, so they are never recorded in plaintext; they are in the event's encrypted actor_pii.
func resolveRequest(ctx context.Context, actor Actor) *Request {
	if actor.Type == ActorTypeUser {
		return nil
	}

	request := &Request{
		IP:        truncate(auth.GetClientIP(ctx), maxRequestIPLength),
		UserAgent: truncate(auth.GetUserAgent(ctx), maxRequestUserAgentLength),
	}

	if request.IP == "" && request.UserAgent == "" {
		return nil
	}

	return request
}

// clientIP returns the caller's client IP for the event's search column, or nil when the request has none or it
// isn't an IP address. It is canonical, so that a search matches however the address was written: an
// IPv4-mapped IPv6 address is its IPv4 address, and a zone is dropped.
func clientIP(ctx context.Context) *string {
	addr, err := netip.ParseAddr(auth.GetClientIP(ctx))
	if err != nil {
		return nil
	}

	ip := addr.Unmap().WithZone("").String()
	return &ip
}

// truncate shortens s to at most maxRunes characters.
func truncate(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}
