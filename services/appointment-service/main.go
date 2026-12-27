package main

import (
    "context"
    "encoding/json"
    "fmt"
    "log/slog"
    "net/http"
    "os"
    "strconv"
    "sync"
    "time"

    "appointment-service/consumer"
    "appointment-service/publisher"

    "github.com/prometheus/client_golang/prometheus/promhttp"
    "go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
    "go.opentelemetry.io/otel"
    "go.opentelemetry.io/otel/attribute"
    "go.opentelemetry.io/otel/codes"
    "go.opentelemetry.io/otel/trace"
)

var (
    pubMu sync.RWMutex
    pub   *publisher.EventPublisher
)

func getPublisher() *publisher.EventPublisher {
    pubMu.RLock()
    defer pubMu.RUnlock()
    return pub
}

func main() {
    initTelemetry("appointment-service")
    newJSONLogger()
    startTelemetryServer("appointment-service")

    amqpURI := os.Getenv("RABBITMQ_URI")
    if amqpURI == "" {
        amqpURI = "amqp://admin_medcore:SecuredPassRabbit2026!@rabbitmq-svc:5672/%2Fmedcore_vhost"
    }

    // Background: koneksi RabbitMQ publisher dengan retry
    go func() {
        for {
            p, err := publisher.NewEventPublisher(amqpURI)
            if err == nil {
                pubMu.Lock()
                pub = p
                pubMu.Unlock()
                slog.Info("event publisher siap")
                return
            }
            slog.Warn("menunggu RabbitMQ siap", "err", err)
            time.Sleep(3 * time.Second)
        }
    }()

    // Consumer
    go consumer.StartStockExhaustedConsumer(amqpURI)

    mux := http.NewServeMux()
    mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
        w.WriteHeader(http.StatusOK)
        _, _ = w.Write([]byte("ok"))
    })
    mux.Handle("/metrics", promhttp.Handler())
    mux.HandleFunc("/publish", func(w http.ResponseWriter, r *http.Request) {
        qty, _ := strconv.Atoi(r.URL.Query().Get("qty"))
        if r.URL.Query().Get("qty") == "" {
            qty = 1
        }
        sleepMS, _ := strconv.Atoi(r.URL.Query().Get("sleep_ms"))
        eventID := r.URL.Query().Get("event_id")
        if eventID == "" {
            eventID = fmt.Sprintf("evt-%d", time.Now().UnixNano())
        }

        ctx, span := otel.Tracer("appointment-service").Start(r.Context(), "publish_consultation",
            trace.WithAttributes(
                attribute.String("event.id", eventID),
                attribute.Int("drug.qty", qty),
                attribute.Int("sleep.ms", sleepMS),
            ),
        )
        defer span.End()

        if sleepMS > 0 {
            time.Sleep(time.Duration(sleepMS) * time.Millisecond)
        }

        prescriptionID := "RX-2026-9901"
        if qty <= 0 {
            prescriptionID = "RX-STOCK-EMPTY"
            err := fmt.Errorf("poison quantity %d", qty)
            span.RecordError(err)
            span.SetStatus(codes.Error, err.Error())
        } else if sleepMS > 0 {
            prescriptionID = "RX-SLOW-9901"
        }

        evt := publisher.ConsultationCompletedEvent{
            EventID:    eventID,
            EventName:  "ConsultationCompletedEvent",
            OccurredAt: time.Now().UTC().Format(time.RFC3339),
            Producer:   "appointment-service",
            Payload: publisher.ConsultationPayload{
                AppointmentID:      "b1111111-1111-1111-1111-111111111111",
                PatientID:          "a0000000-0000-0000-0000-000000000001",
                DoctorID:           "b0000000-0000-0000-0000-000000000001",
                ConsultationStatus: "COMPLETED",
                Prescription: publisher.PrescriptionData{
                    PrescriptionID: prescriptionID,
                    Items: []publisher.PrescriptionItem{
                        {DrugCode: "MED-AMX-500", Quantity: qty, Dosage: "3x1 sehari sesudah makan"},
                    },
                },
                BillingSummary: publisher.BillingData{
                    ConsultationFee: 150000.0,
                    TriageUrgency:   "GREEN",
                },
            },
        }

        p := getPublisher()
        if p == nil {
            span.SetStatus(codes.Error, "publisher belum siap")
            w.WriteHeader(http.StatusServiceUnavailable)
            _ = json.NewEncoder(w).Encode(map[string]any{"error": "publisher not ready"})
            return
        }

        if err := p.PublishConsultationCompleted(ctx, evt); err != nil {
            span.RecordError(err)
            span.SetStatus(codes.Error, err.Error())
            w.WriteHeader(http.StatusInternalServerError)
            _ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
            return
        }
        sc := trace.SpanContextFromContext(ctx)
        _ = json.NewEncoder(w).Encode(map[string]any{
            "status":   "published",
            "event_id": eventID,
            "trace_id": sc.TraceID().String(),
        })
    })

    h := otelhttp.NewHandler(metricsMiddleware(mux, "appointment-service"), "appointment-http")
    go func() {
        slog.Info("appointment HTTP listening", "addr", ":8080")
        if err := http.ListenAndServe(":8080", h); err != nil {
            slog.Error("HTTP server error", "err", err)
        }
    }()

    // Periodik publish event
    go func() {
        ticker := time.NewTicker(20 * time.Second)
        defer ticker.Stop()
        for range ticker.C {
            p := getPublisher()
            if p == nil {
                continue
            }
            ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
            evt := publisher.ConsultationCompletedEvent{
                EventID:    fmt.Sprintf("evt-periodic-%d", time.Now().Unix()),
                EventName:  "ConsultationCompletedEvent",
                OccurredAt: time.Now().UTC().Format(time.RFC3339),
                Producer:   "appointment-service",
                Payload: publisher.ConsultationPayload{
                    AppointmentID:      "b1111111-1111-1111-1111-111111111111",
                    PatientID:          "a0000000-0000-0000-0000-000000000001",
                    DoctorID:           "b0000000-0000-0000-0000-000000000001",
                    ConsultationStatus: "COMPLETED",
                    Prescription: publisher.PrescriptionData{
                        PrescriptionID: "RX-2026-9901",
                        Items: []publisher.PrescriptionItem{
                            {DrugCode: "MED-AMX-500", Quantity: 1, Dosage: "3x1"},
                        },
                    },
                    BillingSummary: publisher.BillingData{ConsultationFee: 150000, TriageUrgency: "GREEN"},
                },
            }
            _ = p.PublishConsultationCompleted(ctx, evt)
            cancel()
        }
    }()

    select {}
}
