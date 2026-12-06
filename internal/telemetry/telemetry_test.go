package telemetry

import (
	"context"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestSetupAndShutdown(t *testing.T) {
	ctx := t.Context()

	shutdown, err := Setup(ctx)
	if err != nil {
		t.Fatalf("expected Setup to succeed, got error: %v", err)
	}

	// Verifica se o propagador W3C TraceContext foi registrado globalmente
	fields := otel.GetTextMapPropagator().Fields()
	if len(fields) == 0 {
		t.Error("expected global TextMapPropagator to register propagation fields")
	}

	shutdownCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	// Como não há collector escutando no teste unitário, o flush pode retornar timeout/unavailable,
	// mas não deve causar panic.
	_ = shutdown(shutdownCtx)
}

func TestRecordHTTPRequest(t *testing.T) {
	reader := metric.NewManualReader()
	mp := metric.NewMeterProvider(metric.WithReader(reader))
	defer func() { _ = mp.Shutdown(t.Context()) }()

	otel.SetMeterProvider(mp)
	initInstruments()

	RecordHTTPRequest(t.Context(), "/process", "GET", 200, 0.042)

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &rm); err != nil {
		t.Fatalf("failed to collect metrics: %v", err)
	}

	foundMetrics := map[string]bool{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			foundMetrics[m.Name] = true
		}
	}

	if !foundMetrics["http_requests_total"] {
		t.Error("expected metric 'http_requests_total' to be recorded")
	}
	if !foundMetrics["http_request_duration_seconds"] {
		t.Error("expected metric 'http_request_duration_seconds' to be recorded")
	}
}
