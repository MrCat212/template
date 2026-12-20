package tripcommands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/MrCat212/template/internal/domain/trip"
	"github.com/MrCat212/template/internal/usecase/trip/create"
)

//go:generate go tool mockgen -source=handler.go -destination=mocks_test.go -package=tripcommands

const invalidCommand = "invalid_command"

type commandCreator interface {
	ExecuteCommand(context.Context, uuid.UUID, create.Input) (trip.Trip, bool, error)
}

type deadLetterPublisher interface {
	PublishDLQ(context.Context, *kgo.Record) error
}

type tripEvents interface {
	Created(context.Context, uuid.UUID)
}

type Handler struct {
	creator   commandCreator
	publisher deadLetterPublisher
	events    tripEvents
	logger    *slog.Logger
	topic     string
	consumed  metric.Int64Counter
}

func New(creator commandCreator, publisher deadLetterPublisher, events tripEvents, logger *slog.Logger, topic string) (*Handler, error) {
	counter, err := otel.Meter("trip-service.kafka").Int64Counter("tripgo.commands.consumed", metric.WithUnit("{command}"))
	if err != nil {
		return nil, fmt.Errorf("create consumed commands metric: %w", err)
	}
	return &Handler{creator: creator, publisher: publisher, events: events, logger: logger, topic: topic, consumed: counter}, nil
}

func (h *Handler) Process(ctx context.Context, record *kgo.Record) error {
	id, input, err := decode(record)
	if err != nil {
		return h.deadLetter(ctx, record, invalidCommand, err)
	}
	item, duplicate, err := h.creator.ExecuteCommand(ctx, id, input)
	if err != nil {
		reason := "processing_error"
		var validation *trip.ValidationError
		switch {
		case errors.Is(err, trip.ErrDriverBusy):
			reason = "driver_busy"
		case errors.As(err, &validation):
			reason = invalidCommand
		}
		return h.deadLetter(ctx, record, reason, err)
	}
	if duplicate {
		h.count(ctx, "duplicate")
		h.logger.InfoContext(ctx, "duplicate command ignored", "command_id", id.String())
		return nil
	}
	h.count(ctx, "ok")
	if h.events != nil {
		h.events.Created(ctx, item.ID)
	}
	h.logger.InfoContext(ctx, "command processed", "command_id", id.String(), "trip_id", item.ID.String())
	return nil
}

func (h *Handler) count(ctx context.Context, result string) {
	h.consumed.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
}

func (h *Handler) deadLetter(ctx context.Context, record *kgo.Record, reason string, cause error) error {
	headers := append([]kgo.RecordHeader(nil), record.Headers...)
	headers = append(headers,
		kgo.RecordHeader{Key: "dlq.reason", Value: []byte(reason)},
		kgo.RecordHeader{Key: "dlq.error", Value: []byte(cause.Error())},
		kgo.RecordHeader{Key: "dlq.original_topic", Value: []byte(record.Topic)},
		kgo.RecordHeader{Key: "dlq.original_partition", Value: []byte(strconv.FormatInt(int64(record.Partition), 10))},
		kgo.RecordHeader{Key: "dlq.original_offset", Value: []byte(strconv.FormatInt(record.Offset, 10))},
		kgo.RecordHeader{Key: "dlq.occurred_at", Value: []byte(time.Now().UTC().Format(time.RFC3339Nano))},
	)
	dead := &kgo.Record{Topic: h.topic, Key: record.Key, Value: record.Value, Headers: headers}
	if err := h.publisher.PublishDLQ(ctx, dead); err != nil {
		return fmt.Errorf("send command to DLQ: %w", err)
	}
	h.count(ctx, "dlq")
	h.logger.ErrorContext(ctx, "command sent to DLQ", "reason", reason, "error", cause,
		"topic", record.Topic, "partition", record.Partition, "offset", record.Offset)
	return nil
}
