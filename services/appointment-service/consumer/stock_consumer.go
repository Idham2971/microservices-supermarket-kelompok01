package consumer

import (
    "context"
    "encoding/json"
    "log/slog"
    "time"

    amqp "github.com/rabbitmq/amqp091-go"
    "go.opentelemetry.io/otel"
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

type StockExhaustedEnvelope struct {
    EventID string `json:"event_id"`
    Payload struct {
        AppointmentID string `json:"appointment_id"`
    } `json:"payload"`
}

func StartStockExhaustedConsumer(amqpURI string) {
    var conn *amqp.Connection
    for {
        c, err := amqp.Dial(amqpURI)
        if err == nil {
            conn = c
            break
        }
        slog.Warn("consumer menunggu RabbitMQ siap", "err", err)
        time.Sleep(3 * time.Second)
    }
    defer conn.Close()

    var ch *amqp.Channel
    for {
        c, err := conn.Channel()
        if err == nil {
            ch = c
            break
        }
        slog.Warn("gagal buka channel, retry", "err", err)
        time.Sleep(2 * time.Second)
    }
    defer ch.Close()

    q, err := ch.QueueDeclare("appointment.stock.exhausted.q", true, false, false, false, nil)
    if err != nil {
        slog.Error("gagal deklarasi queue", "err", err)
        return
    }
    err = ch.QueueBind(q.Name, "pharmacy.stock.exhausted", "medcore.clinical.events", false, nil)
    if err != nil {
        slog.Error("gagal binding", "err", err)
        return
    }
    msgs, err := ch.Consume(q.Name, "appointment-worker", false, false, false, false, nil)
    if err != nil {
        slog.Error("gagal consume", "err", err)
        return
    }

    slog.Info("appointment stock consumer aktif", "queue", q.Name)

    for d := range msgs {
        var evt StockExhaustedEnvelope
        if err := json.Unmarshal(d.Body, &evt); err != nil {
            d.Nack(false, false)
            continue
        }
        ctx := otel.GetTextMapPropagator().Extract(context.Background(), AMQPCarrier(d.Headers))
        ctx, span := otel.Tracer("appointment-service").Start(ctx, "consume_stock_exhausted",
            trace.WithSpanKind(trace.SpanKindConsumer),
        )
        sc := trace.SpanContextFromContext(ctx)
        slog.InfoContext(ctx, "menerima kompensasi stok",
            "event_id", evt.EventID,
            "appointment_id", evt.Payload.AppointmentID,
            "trace_id", sc.TraceID().String(),
        )
        span.End()
        d.Ack(false)
    }
}


