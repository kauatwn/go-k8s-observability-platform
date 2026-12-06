package api

import (
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

func SetupRouter() http.Handler {
	mux := http.NewServeMux()
	home := NewHomeHandler()
	health := NewHealthHandler()

	mux.HandleFunc("/{$}", home.Home)
	mux.HandleFunc("/process", home.Process)
	mux.HandleFunc("/downstream", home.Downstream)

	mux.HandleFunc("/healthz", health.Healthz)
	mux.HandleFunc("/ready", health.Ready)

	// Filtra probes de infraestrutura para não poluir o armazenamento de traces
	probeFilter := otelhttp.WithFilter(func(r *http.Request) bool {
		return r.URL.Path != "/healthz" && r.URL.Path != "/ready"
	})

	return otelhttp.NewHandler(
		RecordMetricsMiddleware(mux),
		"http-server",
		probeFilter,
	)
}
