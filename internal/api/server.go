package api

import (
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

func SetupRouter() http.Handler {
	mux := http.NewServeMux()
	home := NewHomeHandler()
	health := NewHealthHandler()

	mux.HandleFunc("GET /{$}", home.Home)
	mux.HandleFunc("GET /process", home.Process)
	mux.HandleFunc("GET /downstream", home.Downstream)

	mux.HandleFunc("GET /healthz", health.Healthz)
	mux.HandleFunc("GET /ready", health.Ready)

	// Filtra probes de infraestrutura para não poluir o armazenamento de traces.
	probeFilter := otelhttp.WithFilter(func(r *http.Request) bool {
		return r.URL.Path != "/healthz" && r.URL.Path != "/ready"
	})

	return otelhttp.NewHandler(
		RecordMetricsMiddleware(mux),
		"http-server",
		probeFilter,
	)
}
