package interceptors

import (
	"context"
	"fmt"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	log "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
)

// SubjectUnary adds the subject to unary requests
func SubjectUnary() grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req interface{},
		_ *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (interface{}, error) {
		return handler(withSubject(ctx), req)
	}
}

// SubjectStream adds the subject to stream requests
func SubjectStream() grpc.StreamServerInterceptor {
	return func(srv interface{}, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		return handler(srv, newWrappedStream(withSubject(ss.Context()), ss))
	}
}

func withSubject(ctx context.Context) context.Context {
	var subject string

	ip, hasIP := clientIP(ctx)
	if hasIP {
		// The audit log records the IP of machine actors.
		ctx = auth.WithClientIP(ctx, ip)
	}

	caller := auth.GetCaller(ctx)
	if caller != nil {
		subject = caller.GetSubject()
	} else {
		if !hasIP {
			return ctx
		}

		subject = fmt.Sprintf("anonymous-%s", ip)
	}

	// Add subject to auth context
	ctx = auth.WithSubject(ctx, subject)
	// Add subject to logger context
	ctx = log.WithSubject(ctx, subject)

	return ctx
}

// clientIP returns the client's IP. Behind the load balancer the peer is the load balancer, so this reads
// X-Forwarded-For from the metadata the same way the HTTP middleware does.
func clientIP(ctx context.Context) (string, bool) {
	var remoteAddr string
	if p, ok := peer.FromContext(ctx); ok {
		remoteAddr = p.Addr.String()
	}

	md, _ := metadata.FromIncomingContext(ctx)
	ip, err := auth.SourceIP(md.Get("x-forwarded-for"), remoteAddr)
	if err != nil {
		return "", false
	}

	return ip, true
}
