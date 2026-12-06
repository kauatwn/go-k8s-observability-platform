package api

import (
	"go-k8s-observability-platform/internal/telemetry"
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/trace"
)

type statusResponseWriter struct {
	http.ResponseWriter
	statusCode  int
	wroteHeader bool
}

func (w *statusResponseWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.statusCode = code
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusResponseWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.wroteHeader = true
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// RecordMetricsMiddleware coleta métricas RED via OpenTelemetry e injeta
// trace_id e span_id nos logs estruturados para correlação no Grafana.
func RecordMetricsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		sw := &statusResponseWriter{
			ResponseWriter: w,
			statusCode:     http.StatusOK,
		}

		defer func() {
			path := r.Pattern
			if path == "" {
				path = "unmatched"
			}

			duration := time.Since(start).Seconds()
			telemetry.RecordHTTPRequest(r.Context(), path, r.Method, sw.statusCode, duration)

			logAttrs := []any{
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", sw.statusCode),
				slog.Float64("duration_seconds", duration),
				slog.String("remote_addr", r.RemoteAddr),
			}

			// Anexa identificadores do trace ativo caso a requisição esteja rastreada
			spanCtx := trace.SpanFromContext(r.Context()).SpanContext()
			if spanCtx.HasTraceID() {
				logAttrs = append(logAttrs,
					slog.String("trace_id", spanCtx.TraceID().String()),
					slog.String("span_id", spanCtx.SpanID().String()),
				)
			}

			slog.Info("HTTP request received", logAttrs...)
		}()

		next.ServeHTTP(sw, r)
	})
}
