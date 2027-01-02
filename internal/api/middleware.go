package api

import (
	"fmt"
	"go-k8s-observability-platform/internal/telemetry"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"go.opentelemetry.io/otel/codes"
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

func extractRoutePattern(pattern string) string {
	if pattern == "" {
		return "unmatched"
	}
	if _, path, found := strings.Cut(pattern, " "); found {
		pattern = path
	}
	if pattern == "/{$}" {
		return "/"
	}
	return pattern
}

// metricMethod limita os valores do label "method" para controlar a cardinalidade.
func metricMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return method
	default:
		return "OTHER"
	}
}

// RecordMetricsMiddleware coleta métricas RED via OpenTelemetry, captura panics
// e emite logs estruturados usando o contexto da requisição para correlação no Grafana.
func RecordMetricsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		aborted := false

		sw := &statusResponseWriter{
			ResponseWriter: w,
			statusCode:     http.StatusOK,
		}

		// Executado por último (LIFO): registra métricas, nome do span e log de acesso.
		defer func() {
			if aborted {
				return
			}

			path := extractRoutePattern(r.Pattern)
			method := metricMethod(r.Method)
			duration := time.Since(start).Seconds()

			telemetry.RecordHTTPRequest(r.Context(), path, method, sw.statusCode, duration)

			span := trace.SpanFromContext(r.Context())
			if span.IsRecording() && path != "unmatched" {
				span.SetName(method + " " + path)
			}

			// trace_id e span_id são injetados automaticamente pelo traceContextHandler configurado em main.go.
			slog.InfoContext(r.Context(), "HTTP request received",
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", sw.statusCode),
				slog.Float64("duration_seconds", duration),
				slog.String("remote_addr", r.RemoteAddr),
			)
		}()

		// Executado primeiro (LIFO): intercepta panics antes do defer de telemetria.
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}

			if rec == http.ErrAbortHandler {
				aborted = true
				panic(rec)
			}

			slog.ErrorContext(r.Context(), "Unhandled panic in HTTP handler",
				slog.Any("panic", rec),
				slog.String("stack", string(debug.Stack())),
			)

			if span := trace.SpanFromContext(r.Context()); span.IsRecording() {
				span.RecordError(fmt.Errorf("panic: %v", rec))
				span.SetStatus(codes.Error, "handler panic")
			}

			if !sw.wroteHeader {
				respondJSON(sw, http.StatusInternalServerError, map[string]string{
					"error": "internal server error",
				})
			}
		}()

		next.ServeHTTP(sw, r)
	})
}
