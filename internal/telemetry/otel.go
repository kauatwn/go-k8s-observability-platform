// Package telemetry configura os provedores de Traces e Métricas do OpenTelemetry
// e exporta os sinais via OTLP gRPC para o OpenTelemetry Collector.
package telemetry

import (
	"context"
	"errors"
	"sync"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	"go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/semconv/v1.26.0"
)

const instrumentationName = "go-k8s-observability-platform"

// Setup inicializa o TracerProvider e o MeterProvider lendo as variáveis padrão
// (OTEL_EXPORTER_OTLP_ENDPOINT, OTEL_EXPORTER_OTLP_INSECURE, OTEL_SERVICE_NAME).
func Setup(ctx context.Context) (func(context.Context) error, error) {
	// WithFromEnv vem depois para que OTEL_SERVICE_NAME sobrescreva o valor padrão.
	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName(instrumentationName),
		),
		resource.WithFromEnv(),
	)
	if err != nil {
		return nil, err
	}

	traceExporter, err := otlptracegrpc.New(ctx)
	if err != nil {
		return nil, err
	}

	tracerProvider := trace.NewTracerProvider(
		trace.WithBatcher(traceExporter),
		trace.WithResource(res),
	)

	metricExporter, err := otlpmetricgrpc.New(ctx)
	if err != nil {
		return nil, err
	}

	meterProvider := metric.NewMeterProvider(
		metric.WithReader(metric.NewPeriodicReader(metricExporter)),
		metric.WithResource(res),
	)

	otel.SetTracerProvider(tracerProvider)
	otel.SetMeterProvider(meterProvider)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	// Encerra os provedores em paralelo para que um exporter lento não impeça o flush do outro.
	shutdown := func(shutdownCtx context.Context) error {
		var (
			wg        sync.WaitGroup
			traceErr  error
			metricErr error
		)

		wg.Go(func() {
			traceErr = tracerProvider.Shutdown(shutdownCtx)
		})

		wg.Go(func() {
			metricErr = meterProvider.Shutdown(shutdownCtx)
		})

		wg.Wait()

		return errors.Join(traceErr, metricErr)
	}

	return shutdown, nil
}
