package api

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"go-k8s-observability-platform/internal/telemetry"
	"go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestRecordMetricsMiddleware(t *testing.T) {
	called := false

	// Handler simulado que retorna um status diferente do padrão (201 Created)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusCreated)
	})

	handler := RecordMetricsMiddleware(next)
	req := httptest.NewRequest(http.MethodPost, "/test-path", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	if !called {
		t.Error("expected next handler to be called")
	}
	if rr.Code != http.StatusCreated {
		t.Errorf("expected status %d, got %d", http.StatusCreated, rr.Code)
	}
}

func TestRecordMetricsMiddleware_InjectsTraceContextInLogs(t *testing.T) {
	// Captura a saída JSON do slog em memória usando o TraceContextHandler real
	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(&telemetry.TraceContextHandler{
		Handler: slog.NewJSONHandler(&logBuf, nil),
	}))
	defer slog.SetDefault(prevLogger)

	// Cria um TracerProvider em memória para gerar um span válido
	exporter := tracetest.NewInMemoryExporter()
	tp := trace.NewTracerProvider(trace.WithSyncer(exporter))
	defer func() { _ = tp.Shutdown(t.Context()) }()

	ctx, span := tp.Tracer("test").Start(t.Context(), "test-span")
	expectedTraceID := span.SpanContext().TraceID().String()
	expectedSpanID := span.SpanContext().SpanID().String()
	span.End()

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := RecordMetricsMiddleware(next)
	req := httptest.NewRequest(http.MethodGet, "/traced", nil).WithContext(ctx)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	var logEntry map[string]any
	if err := json.Unmarshal(logBuf.Bytes(), &logEntry); err != nil {
		t.Fatalf("failed to parse structured JSON log: %v", err)
	}

	if logEntry["trace_id"] != expectedTraceID {
		t.Errorf("expected trace_id %q, got %v", expectedTraceID, logEntry["trace_id"])
	}
	if logEntry["span_id"] != expectedSpanID {
		t.Errorf("expected span_id %q, got %v", expectedSpanID, logEntry["span_id"])
	}
}

func TestRecordMetricsMiddleware_RecoversPanic(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	})

	handler := RecordMetricsMiddleware(next)
	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusInternalServerError {
		t.Errorf("expected status %d, got %d", http.StatusInternalServerError, rr.Code)
	}
}
