package consumer

import (
    "context"
    "encoding/json"
    "fmt"
    "log/slog"
    "os"
    "time"

    amqp "github.com/rabbitmq/amqp091-go"
    "go.mongodb.org/mongo-driver/bson"
    "go.mongodb.org/mongo-driver/mongo"
    "go.opentelemetry.io/otel"
    "go.opentelemetry.io/otel/attribute"
    "go.opentelemetry.io/otel/codes"
    "go.opentelemetry.io/otel/trace"

    "pharmacy-service/publisher"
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

type EventEnvelope struct {
    EventID string `json:"event_id"`
    Payload struct {
        AppointmentID string `json:"appointment_id"`
        Prescription  struct {
            PrescriptionID string `json:"prescription_id"`
            Items          []struct {
                DrugCode string `json:"drug_code"`
                Quantity int    `json:"quantity"`
            } `json:"items"`
        } `json:"prescription"`
    } `json:"payload"`
}

type ProcessedEventRecord struct {
    EventID     string    `bson:"event_id"`
    ProcessedAt time.Time `bson:"processed_at"`
    Status      string    `bson:"status"`
}

func StartPrescriptionConsumer(amqpURI string, mongoClient *mongo.Client) {
    redisAddr := os.Getenv("REDIS_ADDR")
    if redisAddr == "" {
        redisAddr = "redis-svc:6379"
    }
    idem := NewRedisIdempotency(redisAddr)

    var conn *amqp.Connection
    for {
        c, err := amqp.Dial(amqpURI)
        if err == nil {
            conn = c
            break
        }
        slog.Warn("pharmacy consumer menunggu RabbitMQ", "err", err)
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
        time.Sleep(2 * time.Second)
    }
    defer ch.Close()

    err := ch.ExchangeDeclare("medcore.clinical.events", "topic", true, false, false, false, nil)
    if err != nil {
        slog.Error("gagal declare exchange", "err", err)
        return
    }

    args := amqp.Table{"x-dead-letter-exchange": "medcore.deadletter.exchange"}
    q, err := ch.QueueDeclare("pharmacy.prescription.order.q", true, false, false, false, args)
    if err != nil {
        slog.Error("gagal declare queue", "err", err)
        return
    }
    err = ch.QueueBind(q.Name, "clinical.consultation.*", "medcore.clinical.events", false, nil)
    if err != nil {
        slog.Error("gagal bind queue", "err", err)
        return
    }
    _ = ch.Qos(10, 0, false)
    msgs, err := ch.Consume(q.Name, "pharmacy-worker", false, false, false, false, nil)
    if err != nil {
        slog.Error("gagal consume", "err", err)
        return
    }

    slog.Info("pharmacy consumer aktif", "queue", q.Name)

    for d := range msgs {
        var evt EventEnvelope
        if err := json.Unmarshal(d.Body, &evt); err != nil {
            slog.Error("format pesan tidak valid", "err", err)
            d.Nack(false, false)
            continue
        }

        ctx := otel.GetTextMapPropagator().Extract(context.Background(), AMQPCarrier(d.Headers))
        ctx, span := otel.Tracer("pharmacy-service").Start(ctx, "consume_prescription_event",
            trace.WithSpanKind(trace.SpanKindConsumer),
            trace.WithAttributes(
                attribute.String("event.id", evt.EventID),
                attribute.String("appointment.id", evt.Payload.AppointmentID),
            ),
        )
        sc := trace.SpanContextFromContext(ctx)
        slog.InfoContext(ctx, "menerima resep baru",
            "event_id", evt.EventID,
            "prescription_id", evt.Payload.Prescription.PrescriptionID,
            "trace_id", sc.TraceID().String(),
        )

        isPoison := false
        for _, item := range evt.Payload.Prescription.Items {
            if item.Quantity <= 0 {
                isPoison = true
            }
        }
        if isPoison {
            err := fmt.Errorf("poison message: quantity <= 0")
            span.RecordError(err)
            span.SetStatus(codes.Error, err.Error())
            slog.ErrorContext(ctx, "poison message ke DLQ", "trace_id", sc.TraceID().String())
            d.Nack(false, false)
            span.End()
            continue
        }

        stokHabis := evt.Payload.Prescription.PrescriptionID == "RX-STOCK-EMPTY" || os.Getenv("SIMULATE_STOCK_EXHAUSTED") == "true"
        if stokHabis {
            err := fmt.Errorf("stok habis untuk resep %s", evt.Payload.Prescription.PrescriptionID)
            span.RecordError(err)
            span.SetStatus(codes.Error, err.Error())
            publisher.PublishStockExhausted(amqpURI, evt.Payload.AppointmentID, "MED-AMX-500")
            d.Ack(false)
            span.End()
            continue
        }

        // Custom child span: Redis idempotency
        ctx, rspan := otel.Tracer("pharmacy-service").Start(ctx, "redis_idempotency_check",
            trace.WithAttributes(attribute.String("event.id", evt.EventID)),
        )
        status, acquired, err := idem.TryAcquire(ctx, evt.EventID)
        if err != nil {
            rspan.RecordError(err)
            rspan.SetStatus(codes.Error, err.Error())
            rspan.End()
            span.End()
            d.Nack(false, true)
            continue
        }
        if !acquired {
            if status == "SUCCESS" {
                slog.InfoContext(ctx, "event duplikat di Redis, ACK", "event_id", evt.EventID)
                d.Ack(false)
            } else {
                d.Nack(false, true)
            }
            rspan.End()
            span.End()
            continue
        }
        rspan.End()

        // Custom child span: MongoDB query/insert
        ctx, mspan := otel.Tracer("pharmacy-service").Start(ctx, "mongo_record_event",
            trace.WithAttributes(attribute.String("event.id", evt.EventID)),
        )
        if evt.Payload.Prescription.PrescriptionID == "RX-SLOW-9901" {
            time.Sleep(1500 * time.Millisecond)
        }
        eventColl := mongoClient.Database("medcore_pharmacy_db").Collection("processed_events")
        var existing ProcessedEventRecord
        err = eventColl.FindOne(ctx, bson.M{"event_id": evt.EventID}).Decode(&existing)
        if err == nil {
            _ = idem.MarkSuccess(ctx, evt.EventID)
            mspan.End()
            d.Ack(false)
            span.End()
            continue
        }
        _, err = eventColl.InsertOne(ctx, ProcessedEventRecord{
            EventID:     evt.EventID,
            ProcessedAt: time.Now(),
            Status:      "SUCCESS",
        })
        if err != nil {
            mspan.RecordError(err)
            mspan.SetStatus(codes.Error, err.Error())
            mspan.End()
            span.End()
            d.Nack(false, true)
            continue
        }
        mspan.End()

        _ = idem.MarkSuccess(ctx, evt.EventID)
        d.Ack(false)
        slog.InfoContext(ctx, "transaksi selesai", "event_id", evt.EventID)
        span.End()
    }
}


