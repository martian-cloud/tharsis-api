package auth

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSourceIP(t *testing.T) {
	tests := []struct {
		name         string
		remoteAddr   string
		forwardedFor []string
		expectIP     string
		expectErr    bool
	}{
		{
			name:       "no X-Forwarded-For uses the connection address",
			remoteAddr: "10.0.0.5:4321",
			expectIP:   "10.0.0.5",
		},
		{
			name:       "IPv6 loopback is normalized",
			remoteAddr: "[::1]:4321",
			expectIP:   "127.0.0.1",
		},
		{
			name:         "single X-Forwarded-For entry is the client",
			remoteAddr:   "10.0.0.5:4321",
			forwardedFor: []string{"203.0.113.7"},
			expectIP:     "203.0.113.7",
		},
		{
			// The load balancer appends the address it saw to the client-supplied header.
			name:         "client-supplied X-Forwarded-For entries are ignored",
			remoteAddr:   "10.0.0.5:4321",
			forwardedFor: []string{"1.2.3.4, 5.6.7.8, 203.0.113.7"},
			expectIP:     "203.0.113.7",
		},
		{
			name:         "the last of several X-Forwarded-For lines is used",
			remoteAddr:   "10.0.0.5:4321",
			forwardedFor: []string{"1.2.3.4", "5.6.7.8, 203.0.113.7"},
			expectIP:     "203.0.113.7",
		},
		{
			name:         "an empty last X-Forwarded-For entry falls back to the connection address",
			remoteAddr:   "10.0.0.5:4321",
			forwardedFor: []string{"1.2.3.4, "},
			expectIP:     "10.0.0.5",
		},
		{
			// A per-connection source port would otherwise give every request a fresh bucket.
			name:         "a port on the X-Forwarded-For entry is dropped",
			remoteAddr:   "10.0.0.5:4321",
			forwardedFor: []string{"1.2.3.4, 203.0.113.7:51234"},
			expectIP:     "203.0.113.7",
		},
		{
			name:         "a port on a bracketed IPv6 X-Forwarded-For entry is dropped",
			remoteAddr:   "10.0.0.5:4321",
			forwardedFor: []string{"[2001:db8::7]:51234"},
			expectIP:     "2001:db8::7",
		},
		{
			name:         "a bare IPv6 X-Forwarded-For entry is unchanged",
			remoteAddr:   "10.0.0.5:4321",
			forwardedFor: []string{"2001:db8::7"},
			expectIP:     "2001:db8::7",
		},
		{
			name:         "a bracketed IPv6 X-Forwarded-For entry without a port is unbracketed",
			remoteAddr:   "10.0.0.5:4321",
			forwardedFor: []string{"[2001:db8::7]"},
			expectIP:     "2001:db8::7",
		},
		{
			name:         "X-Forwarded-For is used when the remote address is unusable",
			remoteAddr:   "10.0.0.5",
			forwardedFor: []string{"203.0.113.7"},
			expectIP:     "203.0.113.7",
		},
		{
			name:       "a remote address without a port and no X-Forwarded-For is an error",
			remoteAddr: "10.0.0.5",
			expectErr:  true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ip, err := SourceIP(test.forwardedFor, test.remoteAddr)
			if test.expectErr {
				assert.Error(t, err)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.expectIP, ip)
		})
	}
}
