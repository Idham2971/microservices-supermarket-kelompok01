package publisher

import (
    "context"
    "encoding/json"
    "fmt"
    "log/slog"
    "time"

    amqp "github.com/rabbitmq/amqp091-go"
    "go.opentelemetry.io/otel"
    "go.opentelemetry.io/otel/attribute"
    "go.opentelemetry.io/otel/trace"
)

type AMQPCarrier amqp.Table

func (c AMQPCarrier) Get(key string) string {
    if v, ok := c[key]; ok {
        if s, ok := v.(string); ok {
            return s
        }
    }
    return ""
}
func (c AMQPCarrier) Set(key, value string) { c[key] = value }
func (c AMQPCarrier) Keys() []string {
    keys := make([]string, 0, len(c))
    for k := range c {
        keys = append(keys, k)
    }
    return keys
}

type EventPublisher struct {
    conn    *amqp.Connection
    channel *amqp.Channel
}

type PrescriptionItem struct {
    DrugCode string `json:"drug_code"`
    Quantity int    `json:"quantity"`
    Dosage   string `json:"dosage"`
}
type PrescriptionData struct {
    PrescriptionID string             `json:"prescription_id"`
    Items          []PrescriptionItem `json:"items"`
}
type BillingData struct {
    ConsultationFee float64 `json:"consultation_fee"`
    TriageUrgency   string  `json:"triage_urgency"`
}
type ConsultationPayload struct {
    AppointmentID      string           `json:"appointment_id"`
    PatientID          string           `json:"patient_id"`
    DoctorID           string           `json:"doctor_id"`
    ConsultationStatus string           `json:"consultation_status"`
    Prescription       PrescriptionData `json:"prescription"`
    BillingSummary     BillingData      `json:"billing_summary"`
}
type ConsultationCompletedEvent struct {
    EventID    string              `json:"event_id"`
    EventName  string              `json:"event_name"`
    OccurredAt string              `json:"occurred_at"`
    Producer   string              `json:"producer"`
    Payload    ConsultationPayload `json:"payload"`
}

func NewEventPublisher(amqpURI string) (*EventPublisher, error) {
    conn, err := amqp.Dial(amqpURI)
    if err != nil {
        return nil, fmt.Errorf("gagal koneksi ke RabbitMQ: %w", err)
    }
    ch, err := conn.Channel()
    if err != nil {
        return nil, fmt.Errorf("gagal membuka channel AMQP: %w", err)
    }
    err = ch.ExchangeDeclare("medcore.clinical.events", "topic", true, false, false, false, nil)
    if err != nil {
        return nil, fmt.Errorf("gagal mendeklarasikan exchange: %w", err)
    }
    return &EventPublisher{conn: conn, channel: ch}, nil
}

func (p *EventPublisher) PublishConsultationCompleted(ctx context.Context, event ConsultationCompletedEvent) error {
    ctx, span := otel.Tracer("appointment-service").Start(ctx, "amqp_publish_consultation",
        trace.WithSpanKind(trace.SpanKindProducer),
        trace.WithAttributes(attribute.String("event.id", event.EventID)),
    )
    defer span.End()

    body, err := json.Marshal(event)
    if err != nil {
        return fmt.Errorf("gagal serialisasi JSON event: %w", err)
    }

    headers := amqp.Table{}
    otel.GetTextMapPropagator().Inject(ctx, AMQPCarrier(headers))

    routingKey := "clinical.consultation.completed"
    err = p.channel.PublishWithContext(ctx,
        "medcore.clinical.events",
        routingKey,
        true, false,
        amqp.Publishing{
            DeliveryMode: amqp.Persistent,
            ContentType:  "application/json",
            MessageId:    event.EventID,
            Timestamp:    time.Now(),
            Type:         event.EventName,
            Headers:      headers,
            Body:         body,
        },
    )
    if err != nil {
        return fmt.Errorf("gagal menerbitkan pesan: %w", err)
    }
    sc := trace.SpanContextFromContext(ctx)
    slog.InfoContext(ctx, "event published",
        "event_id", event.EventID,
        "trace_id", sc.TraceID().String(),
    )
    return nil
}

func (p *EventPublisher) Close() {
    if p.channel != nil {
        p.channel.Close()
    }
    if p.conn != nil {
        p.conn.Close()
    }
}


