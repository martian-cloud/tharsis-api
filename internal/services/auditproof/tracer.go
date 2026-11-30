package auditproof

import "go.opentelemetry.io/otel"

var tracer = otel.Tracer("auditproof")
