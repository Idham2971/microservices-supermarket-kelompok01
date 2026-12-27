package main

import (
    "context"
    "log/slog"
    "net/http"
    "os"
    "strconv"
    "time"

    "github.com/prometheus/client_golang/prometheus"
    "github.com/prometheus/client_golang/prometheus/promhttp"
    "go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
    "go.opentelemetry.io/otel"
    "go.opentelemetry.io/otel/attribute"
    "go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
    "go.opentelemetry.io/otel/propagation"
    "go.opentelemetry.io/otel/sdk/resource"
    sdktrace "go.opentelemetry.io/otel/sdk/trace"
    "go.opentelemetry.io/otel/trace"
)

var (
    httpRequestsTotal = prometheus.NewCounterVec(
        prometheus.CounterOpts{Name: "http_requests_total", Help: "Total HTTP requests"},
        []string{"service", "route", "method", "status"},
    )
    httpRequestDuration = prometheus.NewHistogramVec(
        prometheus.HistogramOpts{
            Name:    "http_request_duration_seconds",
            Help:    "HTTP request duration seconds",
            Buckets: prometheus.DefBuckets,
        },
        []string{"service", "route", "method"},
    )
    grpcRequestsTotal = prometheus.NewCounterVec(
        prometheus.CounterOpts{Name: "grpc_requests_total", Help: "Total gRPC requests"},
        []string{"service", "method", "code"},
    )
    grpcRequestDuration = prometheus.NewHistogramVec(
        prometheus.HistogramOpts{
            Name:    "grpc_request_duration_seconds",
            Help:    "gRPC request duration seconds",
            Buckets: prometheus.DefBuckets,
        },
        []string{"service", "method"},
    )
)

func init() {
    prometheus.MustRegister(httpRequestsTotal, httpRequestDuration, grpcRequestsTotal, grpcRequestDuration)
}

func initTelemetry(serviceName string) *sdktrace.TracerProvider {
    endpoint := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
    if endpoint == "" {
        endpoint = "jaeger:4317"
    }
    exporter, err := otlptracegrpc.New(context.Background(),
        otlptracegrpc.WithInsecure(),
        otlptracegrpc.WithEndpoint(endpoint),
    )
    if err != nil {
        slog.Error("gagal membuat OTLP exporter", "err", err)
        return nil
    }
    res, _ := resource.New(context.Background(),
        resource.WithAttributes(attribute.String("service.name", serviceName)),
    )
    tp := sdktrace.NewTracerProvider(
        sdktrace.WithBatcher(exporter),
        sdktrace.WithResource(res),
    )
    otel.SetTracerProvider(tp)
    otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
        propagation.TraceContext{},
        propagation.Baggage{},
    ))
    return tp
}

func newJSONLogger() {
    slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
}

func logWithTrace(ctx context.Context, msg string, args ...any) {
    sc := trace.SpanContextFromContext(ctx)
    if sc.IsValid() {
        args = append(args, "trace_id", sc.TraceID().String(), "span_id", sc.SpanID().String())
    }
    slog.InfoContext(ctx, msg, args...)
}

type statusWriter struct {
    http.ResponseWriter
    status int
}

func (s *statusWriter) WriteHeader(code int) {
    s.status = code
    s.ResponseWriter.WriteHeader(code)
}

func metricsMiddleware(next http.Handler, service string) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        start := time.Now()
        sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
        next.ServeHTTP(sw, r)
        dur := time.Since(start).Seconds()
        route := r.URL.Path
        httpRequestsTotal.WithLabelValues(service, route, r.Method, strconv.Itoa(sw.status)).Inc()
        httpRequestDuration.WithLabelValues(service, route, r.Method).Observe(dur)
    })
}

func startTelemetryServer(serviceName string) {
    mux := http.NewServeMux()
    mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
        w.WriteHeader(http.StatusOK)
        _, _ = w.Write([]byte("ok"))
    })
    mux.Handle("/metrics", promhttp.Handler())
    h := otelhttp.NewHandler(metricsMiddleware(mux, serviceName), serviceName+"-http")
    go func() {
        slog.Info("telemetry server listening", "addr", ":9090")
        _ = http.ListenAndServe(":9090", h)
    }()
}
