package api

import (
	"io"
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
)

type HomeHandler struct {
	client        *http.Client
	downstreamURL string
}

func NewHomeHandler() *HomeHandler {
	return &HomeHandler{
		// otelhttp.NewTransport injeta automaticamente o cabeçalho traceparent nas requisições de saída.
		client: &http.Client{
			Transport: otelhttp.NewTransport(http.DefaultTransport),
			Timeout:   3 * time.Second,
		},
		downstreamURL: "http://localhost:8080/downstream",
	}
}

func (h *HomeHandler) Home(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, map[string]string{
		"message": "Welcome to Go K8s Observability Platform!",
	})
}

// Process simula uma operação de negócio com span manual e chamada HTTP encadeada
// para demonstrar distributed tracing de ponta a ponta.
func (h *HomeHandler) Process(w http.ResponseWriter, r *http.Request) {
	tracer := otel.Tracer("go-k8s-observability-platform/api")

	// Cria um span filho para medir o tempo de validação interna.
	_, span := tracer.Start(r.Context(), "validate-payload")
	time.Sleep(15 * time.Millisecond)
	span.SetAttributes(attribute.Bool("payload.valid", true))
	span.End()

	// Usa r.Context() para que a chamada downstream seja irmã de validate-payload sob o span do servidor.
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, h.downstreamURL, nil)
	if err != nil {
		slog.ErrorContext(r.Context(), "Failed to build downstream request", "error", err)
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to build downstream request"})
		return
	}

	resp, err := h.client.Do(req)
	if err != nil {
		slog.ErrorContext(r.Context(), "Downstream call failed", "error", err)
		respondJSON(w, http.StatusBadGateway, map[string]string{"error": "downstream unavailable"})
		return
	}
	defer func() {
		// Drena até 64 KiB do corpo antes de fechar para permitir reuso de conexão keep-alive.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		if closeErr := resp.Body.Close(); closeErr != nil {
			slog.WarnContext(r.Context(), "Failed to close downstream response body", "error", closeErr)
		}
	}()

	// client.Do não retorna erro para respostas 4xx/5xx.
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		slog.ErrorContext(r.Context(), "Downstream returned non-2xx status", slog.Int("status_code", resp.StatusCode))
		respondJSON(w, http.StatusBadGateway, map[string]string{"error": "downstream failed"})
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{
		"status":     "processed",
		"downstream": "ok",
	})
}

// Downstream atua como serviço de destino recebendo o contexto distribuído via HTTP.
func (h *HomeHandler) Downstream(w http.ResponseWriter, r *http.Request) {
	tracer := otel.Tracer("go-k8s-observability-platform/api")

	_, span := tracer.Start(r.Context(), "query-downstream-data")
	time.Sleep(25 * time.Millisecond)
	// Atributo simulado para demonstrar semântica de banco no trace (não há PostgreSQL real conectado).
	span.SetAttributes(attribute.String("db.system", "postgresql"))
	span.End()

	respondJSON(w, http.StatusOK, map[string]string{"data": "downstream-result"})
}
