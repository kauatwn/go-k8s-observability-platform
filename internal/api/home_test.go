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
	oteltrace "go.opentelemetry.io/otel/trace"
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

	// Garante que validate-payload e a chamada cliente são irmãos sob o span servidor raiz
	var rootServerID, validateParentID, clientParentID oteltrace.SpanID
	for _, s := range spans {
		switch {
		case s.SpanKind == oteltrace.SpanKindServer && !s.Parent.IsValid():
			rootServerID = s.SpanContext.SpanID()
		case s.Name == "validate-payload":
			validateParentID = s.Parent.SpanID()
		case s.SpanKind == oteltrace.SpanKindClient:
			clientParentID = s.Parent.SpanID()
		}
	}
	if !rootServerID.IsValid() || !validateParentID.IsValid() || !clientParentID.IsValid() {
		t.Fatal("expected valid root server, validate-payload, and client spans")
	}
	if validateParentID != rootServerID || clientParentID != rootServerID {
		t.Errorf("expected validate-payload (parent %s) and client span (parent %s) under root server span %s",
			validateParentID, clientParentID, rootServerID)
	}
}

func TestProcessDownstreamError(t *testing.T) {
	// Servidor falso que sempre responde 500
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()

	home := NewHomeHandler()
	home.downstreamURL = ts.URL

	rr := httptest.NewRecorder()
	home.Process(rr, httptest.NewRequest(http.MethodGet, "/process", nil))

	if rr.Code != http.StatusBadGateway {
		t.Errorf("expected status %d, got %d", http.StatusBadGateway, rr.Code)
	}
}
