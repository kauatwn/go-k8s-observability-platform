package telemetry

import (
	"context"
	"strconv"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

var (
	httpRequestsTotal   metric.Int64Counter
	httpRequestDuration metric.Float64Histogram
)

func init() {
	initInstruments()
}

func initInstruments() {
	meter := otel.Meter(instrumentationName)

	// Inicializa os instrumentos a partir do Meter global (no-op seguro durante testes unitários)
	httpRequestsTotal, _ = meter.Int64Counter(
		"http_requests_total",
		metric.WithDescription("Total HTTP requests received."),
	)

	httpRequestDuration, _ = meter.Float64Histogram(
		"http_request_duration_seconds",
		metric.WithDescription("Duration of HTTP requests in seconds."),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10),
	)
}

// RecordHTTPRequest atualiza o contador de requisições e observa a duração
// propagando o contexto para vincular Exemplars (trace_id) às métricas.
func RecordHTTPRequest(ctx context.Context, path, method string, statusCode int, durationSeconds float64) {
	status := strconv.Itoa(statusCode)

	httpRequestsTotal.Add(ctx, 1, metric.WithAttributes(
		attribute.String("path", path),
		attribute.String("method", method),
		attribute.String("status", status),
	))

	httpRequestDuration.Record(ctx, durationSeconds, metric.WithAttributes(
		attribute.String("path", path),
		attribute.String("method", method),
	))
}
