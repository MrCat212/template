package kafka

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/MrCat212/template/internal/domain/trip"
)

const (
	completedEventType   = "trip.completed"
	instrumentationName  = "trip-service.kafka"
	destinationAttribute = "messaging.destination.name"
)

//go:generate go tool mockgen -source=producer.go -destination=producer_mock_test.go -package=kafka

type recordProducer interface {
	ProduceSync(context.Context, ...*kgo.Record) kgo.ProduceResults
	Close()
}

type Producer struct {
	client    recordProducer
	topic     string
	timeout   time.Duration
	logger    *slog.Logger
	duration  metric.Float64Histogram
	published metric.Int64Counter
}

type TripCompletedEvent struct {
	EventID    uuid.UUID `json:"event_id"`
	EventType  string    `json:"event_type"`
	TripID     uuid.UUID `json:"trip_id"`
	UserID     uuid.UUID `json:"user_id"`
	DriverID   uuid.UUID `json:"driver_id"`
	Price      int64     `json:"price"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	OccurredAt time.Time `json:"occurred_at"`
}

func NewProducer(brokers []string, topic string, timeout time.Duration, logger *slog.Logger) (*Producer, error) {
	if len(brokers) == 0 || topic == "" || timeout <= 0 {
		return nil, fmt.Errorf("invalid Kafka producer configuration")
	}
	client, err := kgo.NewClient(kgo.SeedBrokers(brokers...), kgo.RecordDeliveryTimeout(timeout))
	if err != nil {
		return nil, fmt.Errorf("create Kafka producer: %w", err)
	}
	p, err := newProducer(client, topic, timeout, logger)
	if err != nil {
		client.Close()
		return nil, err
	}
	return p, nil
}

func newProducer(client recordProducer, topic string, timeout time.Duration, logger *slog.Logger) (*Producer, error) {
	meter := otel.Meter(instrumentationName)
	duration, err := meter.Float64Histogram("messaging.publish.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, fmt.Errorf("create publish duration metric: %w", err)
	}
	published, err := meter.Int64Counter("tripgo.events.published", metric.WithUnit("{event}"))
	if err != nil {
		return nil, fmt.Errorf("create published events metric: %w", err)
	}
	return &Producer{client: client, topic: topic, timeout: timeout, logger: logger, duration: duration, published: published}, nil
}

func (p *Producer) PublishCompleted(ctx context.Context, item trip.Trip) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), p.timeout)
	defer cancel()
	destination := attribute.String(destinationAttribute, p.topic)
	ctx, span := otel.Tracer(instrumentationName).Start(ctx, "trip.completed publish",
		trace.WithSpanKind(trace.SpanKindProducer), trace.WithAttributes(destination, attribute.String("messaging.system", "kafka")))
	defer span.End()
	started := time.Now()
	err := p.publish(ctx, item)
	p.duration.Record(ctx, time.Since(started).Seconds(), metric.WithAttributes(destination))
	result := "ok"
	if err != nil {
		result = "error"
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		p.logger.ErrorContext(ctx, "publish trip completed event failed", "trip_id", item.ID.String(), "error", err)
	}
	p.published.Add(ctx, 1, metric.WithAttributes(attribute.String("event_type", completedEventType), attribute.String("result", result)))
}

func (p *Producer) publish(ctx context.Context, item trip.Trip) error {
	if item.FinishedAt == nil {
		return fmt.Errorf("finished_at is required for completed event")
	}
	event := TripCompletedEvent{
		EventID: uuid.New(), EventType: completedEventType, TripID: item.ID,
		UserID: item.UserID, DriverID: item.DriverID, Price: item.Price,
		StartedAt: item.StartedAt.UTC(), FinishedAt: item.FinishedAt.UTC(), OccurredAt: time.Now().UTC(),
	}
	body, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode completed event: %w", err)
	}
	record := &kgo.Record{Topic: p.topic, Key: []byte(item.ID.String()), Value: body, Headers: []kgo.RecordHeader{
		{Key: "event_type", Value: []byte(event.EventType)},
		{Key: "event_id", Value: []byte(event.EventID.String())},
		{Key: "content-type", Value: []byte("application/json")},
	}}
	otel.GetTextMapPropagator().Inject(ctx, headerCarrier{record: record})
	if err := p.client.ProduceSync(ctx, record).FirstErr(); err != nil {
		return fmt.Errorf("publish Kafka record: %w", err)
	}
	return nil
}

func (p *Producer) PublishDLQ(ctx context.Context, record *kgo.Record) error {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	destination := attribute.String(destinationAttribute, record.Topic)
	ctx, span := otel.Tracer(instrumentationName).Start(ctx, "dlq publish",
		trace.WithSpanKind(trace.SpanKindProducer), trace.WithAttributes(destination))
	defer span.End()
	started := time.Now()
	err := p.client.ProduceSync(ctx, record).FirstErr()
	p.duration.Record(ctx, time.Since(started).Seconds(), metric.WithAttributes(destination))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return fmt.Errorf("publish DLQ record: %w", err)
	}
	return nil
}

func (p *Producer) Close() {
	p.client.Close()
}
