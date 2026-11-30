package auth

import (
	"net"
	"strings"
)

// SourceIP returns a request's client IP from its X-Forwarded-For values and the connection's remote address.
// HTTP and gRPC requests share it, so both report the same client IP for the rate-limit subject and the audit
// log.
//
// Only the right-most X-Forwarded-For entry is trusted: it is the address the load balancer in front of the API
// saw, and a load balancer appends to whatever X-Forwarded-For the client sent rather than replacing it, so
// every earlier entry is client-supplied. The Forwarded header is ignored for the same reason: load balancers
// such as AWS ALB pass it through untouched, so a client could set a new value on every request to get a fresh
// rate-limit bucket.
func SourceIP(forwardedFor []string, remoteAddr string) (string, error) {
	// A client may send several X-Forwarded-For lines; the proxy's entry is the last one overall.
	if len(forwardedFor) > 0 {
		parts := strings.Split(forwardedFor[len(forwardedFor)-1], ",")
		if ip := stripPort(strings.TrimSpace(parts[len(parts)-1])); ip != "" {
			return ip, nil
		}
	}

	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return "", err
	}

	if host == "::1" {
		return "127.0.0.1", nil
	}

	return host, nil
}

// stripPort removes a port from an X-Forwarded-For entry ("1.2.3.4:5678", "[::1]:5678"). Some proxies append
// the client's source port, which changes on every connection and would otherwise give each request its own
// rate-limit bucket. A bare IPv6 address is returned unchanged.
func stripPort(entry string) string {
	if host, _, err := net.SplitHostPort(entry); err == nil {
		return host
	}
	return strings.TrimSuffix(strings.TrimPrefix(entry, "["), "]")
}
