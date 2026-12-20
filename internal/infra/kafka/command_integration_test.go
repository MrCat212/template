//go:build integration

package kafka_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/MrCat212/template/internal/config"
	"github.com/MrCat212/template/internal/consumer/tripcommands"
	"github.com/MrCat212/template/internal/infra/kafka"
	"github.com/MrCat212/template/internal/infra/postgres"
	"github.com/MrCat212/template/internal/infra/telemetry"
	repository "github.com/MrCat212/template/internal/repository/trip"
	"github.com/MrCat212/template/internal/usecase/trip/create"
)

const integrationTimeout = 2 * time.Minute

func TestKafkaCommandIntegration(t *testing.T) {
	if os.Getenv("DATABASE_URL") == "" || os.Getenv("BROKER_BROKERS") == "" {
		t.Skip("integration environment is not configured")
	}
	t.Setenv("OTEL_TRACES_SAMPLER", "always_on")
	ctx, cancel := context.WithTimeout(context.Background(), integrationTimeout)
	defer cancel()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	signals, err := telemetry.New(ctx, cfg.LogLevel)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
		defer stop()
		if err := signals.Shutdown(cleanupCtx); err != nil {
			t.Error(err)
		}
	})
	pool, err := postgres.NewPool(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	client, err := kgo.NewClient(kgo.SeedBrokers(cfg.BrokerBrokers...), kgo.RecordDeliveryTimeout(15*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	suffix := uuid.NewString()
	topic, dlq, group := cfg.TripCommandsTopic+".test."+suffix, cfg.TripCommandsDLQTopic+".test."+suffix, cfg.ConsumerGroup+".test."+suffix
	setupTopics(t, ctx, client, topic, dlq, group)
	driverID, commandID := uuid.New(), uuid.New()
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM trips WHERE driver_id = $1", driverID); err != nil {
			t.Error(err)
		}
	})
	startConsumer(t, ctx, cfg, signals, pool, topic, dlq, group)
	traceID := publishCommand(t, ctx, client, topic, commandID, driverID)
	tripID := waitForTrip(t, ctx, pool, commandID, driverID)
	t.Logf("PASS: Kafka command %s created trip %s", commandID, tripID)
	t.Logf("JAEGER_TRACE_ID=%s", traceID)
}

func setupTopics(t *testing.T, ctx context.Context, client *kgo.Client, topic, dlq, group string) {
	t.Helper()
	admin := kadm.NewClient(client)
	responses, err := admin.CreateTopics(ctx, 1, 1, nil, topic, dlq)
	if err != nil {
		t.Fatal(err)
	}
	if err := responses.Error(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if _, err := admin.DeleteGroups(cleanupCtx, group); err != nil {
			t.Error(err)
		}
		if _, err := admin.DeleteTopics(cleanupCtx, topic, dlq); err != nil {
			t.Error(err)
		}
	})
}

func startConsumer(t *testing.T, ctx context.Context, cfg config.Config, signals *telemetry.Telemetry, pool *pgxpool.Pool, topic, dlq, group string) {
	t.Helper()
	repo := repository.NewRepository(pool, cfg.DatabaseQueryTimeout)
	creator := create.New(repo, postgres.NewTxManager(pool, cfg.DatabaseQueryTimeout)).WithInbox(repo)
	producer, err := kafka.NewProducer(cfg.BrokerBrokers, cfg.TripEventsTopic, cfg.BrokerRequestTimeout, signals.Logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(producer.Close)
	handler, err := tripcommands.New(creator, producer, signals, signals.Logger, dlq)
	if err != nil {
		t.Fatal(err)
	}
	consumer, err := kafka.NewConsumer(kafka.ConsumerConfig{
		Brokers: cfg.BrokerBrokers, Topic: topic, Group: group,
		Timeout: cfg.BrokerRequestTimeout, BatchSize: cfg.ConsumerBatchSize, LagInterval: cfg.ConsumerLagInterval,
	}, handler, signals.Logger)
	if err != nil {
		t.Fatal(err)
	}
	consumer.Start(ctx)
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := consumer.Close(closeCtx); err != nil {
			t.Error(err)
		}
	})
}

func publishCommand(t *testing.T, ctx context.Context, client *kgo.Client, topic string, commandID, driverID uuid.UUID) trace.TraceID {
	t.Helper()
	ctx, span := otel.Tracer("trip-service.integration.publisher").Start(ctx, "trip.commands publish",
		trace.WithSpanKind(trace.SpanKindProducer), trace.WithAttributes(attribute.String("messaging.destination.name", topic)))
	defer span.End()
	body, err := json.Marshal(map[string]any{
		"command_id": commandID, "user_id": uuid.New(), "driver_id": driverID,
		"start_point": map[string]float64{"latitude": 59.9398, "longitude": 30.3146},
		"end_point":   map[string]float64{"latitude": 59.9290, "longitude": 30.3626},
		"price":       1450, "issued_at": time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	record := &kgo.Record{
		Topic: topic, Key: []byte(driverID.String()), Value: body,
		Headers: []kgo.RecordHeader{{Key: "content-type", Value: []byte("application/json")}},
	}
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	for key, value := range carrier {
		record.Headers = append(record.Headers, kgo.RecordHeader{Key: key, Value: []byte(value)})
	}
	if err := client.ProduceSync(ctx, record).FirstErr(); err != nil {
		t.Fatal(err)
	}
	return span.SpanContext().TraceID()
}

func waitForTrip(t *testing.T, ctx context.Context, pool *pgxpool.Pool, commandID, driverID uuid.UUID) uuid.UUID {
	t.Helper()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		var tripID uuid.UUID
		var status string
		var price int64
		queryCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err := pool.QueryRow(queryCtx, `SELECT t.id, t.status, t.price FROM processed_commands p
            JOIN trips t ON t.id = p.trip_id WHERE p.command_id = $1 AND t.driver_id = $2`, commandID, driverID).Scan(&tripID, &status, &price)
		cancel()
		if err == nil {
			if status != "active" || price != 1450 {
				t.Fatalf("unexpected trip: %s %d", status, price)
			}
			return tripID
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
			t.Fatal("command did not create a trip before deadline")
		case <-ticker.C:
		}
	}
}
