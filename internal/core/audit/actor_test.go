package audit

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
)

func TestResolveActor(t *testing.T) {
	const (
		serviceAccountID = "cccccccc-cccc-cccc-cccc-cccccccccccc"
		vcsProviderID    = "dddddddd-dddd-dddd-dddd-dddddddddddd"
	)

	tests := []struct {
		caller auth.Caller
		name   string
		want   Actor
	}{
		{
			name:   "a user has no TRN snapshot, since its TRN names its username",
			caller: auth.NewUserCaller(&models.User{Metadata: models.ResourceMetadata{ID: callerUserID, TRN: "trn:user:jane"}, Username: "jane"}, nil, nil, nil, nil),
			want:   Actor{Type: ActorTypeUser, ID: callerUserID, Auth: ActorAuth{Method: AuthMethodIDPToken}},
		},
		{
			name:   "a service account has the TRN of its path",
			caller: &auth.ServiceAccountCaller{ServiceAccountID: serviceAccountID, ServiceAccountPath: "root/sub/deployer"},
			want: Actor{
				Type:        ActorTypeServiceAccount,
				ID:          serviceAccountID,
				TRNSnapshot: "trn:service_account:root/sub/deployer",
				Auth:        ActorAuth{Method: AuthMethodServiceAccountToken},
			},
		},
		{
			name:   "a job has its TRN",
			caller: &auth.JobCaller{Job: &models.Job{Metadata: models.ResourceMetadata{ID: jobID}}, JobTRN: "trn:job:root/sub/ws/" + jobID},
			want:   Actor{Type: ActorTypeJob, ID: jobID, TRNSnapshot: "trn:job:root/sub/ws/" + jobID, Auth: ActorAuth{Method: AuthMethodJobToken}},
		},
		{
			name: "a VCS provider has its TRN",
			caller: auth.NewVCSWorkspaceLinkCaller(
				&models.VCSProvider{Metadata: models.ResourceMetadata{ID: vcsProviderID, TRN: "trn:vcs_provider:root/gitlab"}}, nil, nil, nil),
			want: Actor{
				Type:        ActorTypeVCSProvider,
				ID:          vcsProviderID,
				TRNSnapshot: "trn:vcs_provider:root/gitlab",
				Auth:        ActorAuth{Method: AuthMethodVCSLinkToken},
			},
		},
		{
			name:   "the system has no record and no TRN",
			caller: &auth.SystemCaller{},
			want:   Actor{Type: ActorTypeSystem, Auth: ActorAuth{Method: AuthMethodInternal}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actor, err := resolveActor(context.Background(), test.caller)
			require.NoError(t, err)
			assert.Equal(t, test.want, actor)
		})
	}
}

func TestClientIP(t *testing.T) {
	for value, want := range map[string]*string{
		"203.0.113.7":        ptr("203.0.113.7"),
		"2001:DB8::1":        ptr("2001:db8::1"),
		"::ffff:203.0.113.7": ptr("203.0.113.7"),
		"fe80::1%eth0":       ptr("fe80::1"),
		"":                   nil,
		"not-an-ip":          nil,
		"203.0.113.7:443":    nil,
		"203.0.113.0/24":     nil,
	} {
		t.Run(value, func(t *testing.T) {
			assert.Equal(t, want, clientIP(auth.WithClientIP(context.Background(), value)))
		})
	}
}
