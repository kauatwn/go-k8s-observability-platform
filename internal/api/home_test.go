package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestHomeHandler(t *testing.T) {
	handler := NewHomeHandler()

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()

	handler.Home(rr, req)

	if status := rr.Code; status != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, status)
	}

	var resp map[string]string
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to parse JSON response: %v", err)
	}

	expected := "Welcome to Go K8s Observability Platform!"
	if resp["message"] != expected {
		t.Errorf("expected message '%s', got '%s'", expected, resp["message"])
	}
}

func TestProcessPropagatesDistributedTrace(t *testing.T) {
	// Configura TracerProvider e propagador W3C em memória
	exporter := tracetest.NewInMemoryExporter()
	tp := trace.NewTracerProvider(trace.WithSyncer(exporter))
	defer func() { _ = tp.Shutdown(t.Context()) }()

	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.TraceContext{})

	home := NewHomeHandler()
	mux := http.NewServeMux()
	mux.HandleFunc("/process", home.Process)
	mux.HandleFunc("/downstream", home.Downstream)

	// Sobe um servidor HTTP de teste envolvido pelo otelhttp
	ts := httptest.NewServer(otelhttp.NewHandler(mux, "test-server"))
	defer ts.Close()

	home.downstreamURL = ts.URL + "/downstream"

	resp, err := http.Get(ts.URL + "/process")
	if err != nil {
		t.Fatalf("failed to call /process: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, resp.StatusCode)
	}

	spans := exporter.GetSpans()
	if len(spans) < 4 {
		t.Fatalf("expected at least 4 spans (process, validate, client/downstream, query), got %d", len(spans))
	}

	// Garante que todos os spans gerados na cadeia compartilham o mesmo TraceID
	rootTraceID := spans[0].SpanContext.TraceID()
	for _, s := range spans {
		if s.SpanContext.TraceID() != rootTraceID {
			t.Errorf("span %q has trace_id %s, expected %s", s.Name, s.SpanContext.TraceID(), rootTraceID)
		}
	}
}
