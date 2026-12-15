package telemetry

import (
	"FlightStrips/internal/metrics"
	"context"
	"errors"
	"log/slog"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	otelruntime "go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/log/global"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	sdkresource "go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.21.0"
	"go.opentelemetry.io/otel/trace"
)

type Config struct {
	ServiceName    string
	ServiceVersion string
	Environment    string
}

type Telemetry struct {
	tracerProvider *sdktrace.TracerProvider
	meterProvider  *sdkmetric.MeterProvider
	loggerProvider *sdklog.LoggerProvider
}

func Initialize(ctx context.Context, cfg Config) (*Telemetry, error) {
	// Create resource
	res, err := sdkresource.New(ctx,
		sdkresource.WithAttributes(
			semconv.ServiceName(cfg.ServiceName),
			semconv.ServiceVersion(cfg.ServiceVersion),
			semconv.DeploymentEnvironment(cfg.Environment),
		),
	)
	if err != nil {
		return nil, err
	}

	// Initialize tracer provider
	// Endpoint, protocol and headers are configured via OTEL_EXPORTER_OTLP_* env vars
	traceExporter, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}

	tracerProvider := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(traceExporter),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tracerProvider)

	// Initialize meter provider
	metricExporter, err := otlpmetrichttp.New(ctx)
	if err != nil {
		return nil, err
	}

	meterProvider := sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metrics.WithPlaybackHistogramBaselines(metricExporter))),
		sdkmetric.WithResource(res),
	)
	otel.SetMeterProvider(meterProvider)
	if err := startRuntimeMetrics(meterProvider); err != nil {
		return nil, err
	}

	// Initialize logger provider
	logExporter, err := otlploghttp.New(ctx)
	if err != nil {
		return nil, err
	}

	loggerProvider := sdklog.NewLoggerProvider(
		sdklog.WithProcessor(sdklog.NewBatchProcessor(logExporter)),
		sdklog.WithResource(res),
	)
	global.SetLoggerProvider(loggerProvider)

	// Set global propagator
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	// Export actual zero samples for connection and playback event counters before
	// serving traffic so the first burst has a baseline.
	metrics.InitializeConnectionEvents()
	baselineCtx, cancelBaseline := context.WithTimeout(ctx, 5*time.Second)
	if err := meterProvider.ForceFlush(baselineCtx); err != nil {
		slog.Warn("Failed to export event counter zero baselines; startup queries may undercount", "error", err)
	}
	cancelBaseline()

	return &Telemetry{
		tracerProvider: tracerProvider,
		meterProvider:  meterProvider,
		loggerProvider: loggerProvider,
	}, nil
}

// startRuntimeMetrics publishes the upstream Go runtime instrumentation
// (heap, goroutines, GC counts) alongside the CPU attribution, scheduler, and
// mutex contention metrics needed to explain high CPU load from the collector.
func startRuntimeMetrics(provider *sdkmetric.MeterProvider) error {
	if err := otelruntime.Start(otelruntime.WithMeterProvider(provider)); err != nil {
		return err
	}
	// Failing to register the CPU attribution instruments costs visibility, not
	// service. Initialize's error aborts process startup, so degrade to a warning
	// rather than refusing to boot over an observability problem.
	if err := metrics.StartRuntimeMetrics(provider); err != nil {
		slog.Warn("Failed to start Go runtime performance metrics", slog.Any("error", err))
	}
	return nil
}

func (t *Telemetry) Shutdown(ctx context.Context) error {
	var errs []error

	if err := t.tracerProvider.Shutdown(ctx); err != nil {
		errs = append(errs, err)
	}

	if err := t.meterProvider.Shutdown(ctx); err != nil {
		errs = append(errs, err)
	}

	if err := t.loggerProvider.Shutdown(ctx); err != nil {
		errs = append(errs, err)
	}

	return errors.Join(errs...)
}

// SetupLogger configures slog to send logs to OpenTelemetry
func SetupLogger() {
	otelHandler := otelslog.NewHandler("FlightStrips")
	logger := slog.New(otelHandler)
	slog.SetDefault(logger)
}

// SetupDualLogger configures slog to output to both the supplied console handler and OpenTelemetry.
func SetupDualLogger(consoleHandler slog.Handler) {
	otelHandler := otelslog.NewHandler("FlightStrips")
	multi := &multiHandler{
		handlers: []slog.Handler{consoleHandler, otelHandler},
	}
	slog.SetDefault(slog.New(&traceContextHandler{handler: multi}))
}

// traceContextHandler injects traceID and spanID as slog attributes when the
// context carries an active span, making them visible in console output and
// queryable in Loki as structured metadata alongside the OTel-native TraceId field.
type traceContextHandler struct {
	handler slog.Handler
}

func (h *traceContextHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.handler.Enabled(ctx, level)
}

func (h *traceContextHandler) Handle(ctx context.Context, record slog.Record) error {
	if span := trace.SpanFromContext(ctx); span.SpanContext().IsValid() {
		sc := span.SpanContext()
		record = record.Clone()
		record.AddAttrs(
			slog.String("trace_id", sc.TraceID().String()),
			slog.String("span_id", sc.SpanID().String()),
		)
	}
	return h.handler.Handle(ctx, record)
}

func (h *traceContextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &traceContextHandler{handler: h.handler.WithAttrs(attrs)}
}

func (h *traceContextHandler) WithGroup(name string) slog.Handler {
	return &traceContextHandler{handler: h.handler.WithGroup(name)}
}

// multiHandler implements slog.Handler to send to multiple handlers
type multiHandler struct {
	handlers []slog.Handler
}

func (m *multiHandler) Enabled(ctx context.Context, level slog.Level) bool {
	for _, h := range m.handlers {
		if h.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

func (m *multiHandler) Handle(ctx context.Context, record slog.Record) error {
	for _, h := range m.handlers {
		if !h.Enabled(ctx, record.Level) {
			continue
		}
		if err := h.Handle(ctx, record.Clone()); err != nil {
			return err
		}
	}
	return nil
}

func (m *multiHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	handlers := make([]slog.Handler, len(m.handlers))
	for i, h := range m.handlers {
		handlers[i] = h.WithAttrs(attrs)
	}
	return &multiHandler{handlers: handlers}
}

func (m *multiHandler) WithGroup(name string) slog.Handler {
	handlers := make([]slog.Handler, len(m.handlers))
	for i, h := range m.handlers {
		handlers[i] = h.WithGroup(name)
	}
	return &multiHandler{handlers: handlers}
}

// WaitForShutdown waits a reasonable amount of time for shutdown to complete
func WaitForShutdown(fn func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return fn(ctx)
}
