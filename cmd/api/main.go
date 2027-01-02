package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"go-k8s-observability-platform/internal/api"
	"go-k8s-observability-platform/internal/telemetry"
)

func main() {
	// Configura o logger JSON em stdout enriquecendo automaticamente registros com trace_id e span_id.
	logger := slog.New(&telemetry.TraceContextHandler{
		Handler: slog.NewJSONHandler(os.Stdout, nil),
	})
	slog.SetDefault(logger)

	// Executa o ciclo de vida da aplicação e trata qualquer erro fatal na raiz.
	if err := run(); err != nil {
		slog.Error("Application failed to run", "error", err)
		os.Exit(1)
	}
}

func run() error {
	slog.Info("Starting application", slog.String("env", "development"))

	// Configura o contexto para capturar sinais de interrupção (Ctrl+C) e SIGTERM do Kubernetes.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Inicializa os provedores de traces e métricas do OpenTelemetry.
	shutdownTelemetry, err := telemetry.Setup(ctx)
	if err != nil {
		return err
	}

	// Garante o envio dos spans e métricas restantes em qualquer saída de run(), com prazo próprio.
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if flushErr := shutdownTelemetry(flushCtx); flushErr != nil {
			slog.Error("Failed to flush OpenTelemetry providers", "error", flushErr)
		}
	}()

	// Configura as rotas da API.
	mux := api.SetupRouter()

	// Configura o servidor HTTP com timeouts estritos de segurança.
	server := &http.Server{
		Addr:              ":8080",
		Handler:           mux,
		ReadHeaderTimeout: 2 * time.Second,   // Mitiga ataques de Slowloris
		ReadTimeout:       5 * time.Second,   // Limite para leitura do corpo da requisição
		WriteTimeout:      10 * time.Second,  // Limite para escrita da resposta
		IdleTimeout:       120 * time.Second, // Tempo máximo de inatividade antes de fechar a conexão (keep-alive)
	}

	// Canal buffered para capturar erros de inicialização ou execução do servidor HTTP.
	serverErrors := make(chan error, 1)

	var wg sync.WaitGroup

	// Inicia o servidor HTTP em uma goroutine gerenciada pelo WaitGroup (Go 1.25+).
	wg.Go(func() {
		slog.Info("Server is listening", slog.String("addr", server.Addr))
		serverErrors <- server.ListenAndServe()
	})
	defer wg.Wait()

	// Aguarda falha inesperada no servidor OU sinal de término do sistema operacional/Kubernetes.
	select {
	case err := <-serverErrors:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err

	case <-ctx.Done():
		// Libera a captura de sinais: um segundo Ctrl+C encerra o processo imediatamente.
		stop()
		slog.Info("Received shutdown signal, starting graceful shutdown...")
	}

	// Cria um contexto com tempo limite de 10s para drenar as requisições em andamento.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Tenta encerrar o servidor graciosamente; se falhar, força o fechamento antes de aguardar a goroutine e fazer flush.
	if err := server.Shutdown(shutdownCtx); err != nil {
		return errors.Join(err, server.Close())
	}

	slog.Info("Server stopped gracefully, flushing telemetry...")
	return nil
}
