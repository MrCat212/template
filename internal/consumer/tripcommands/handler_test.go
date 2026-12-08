package tripcommands

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.uber.org/mock/gomock"

	"github.com/MrCat212/template/internal/domain/trip"
	"github.com/MrCat212/template/internal/usecase/trip/create"
)

func validCommand(t *testing.T) (*kgo.Record, uuid.UUID, create.Input) {
	t.Helper()
	input := create.Input{UserID: uuid.New(), DriverID: uuid.New(), StartLatitude: 55, StartLongitude: 37, EndLatitude: 56, EndLongitude: 38, Price: 500}
	id := uuid.New()
	body, err := json.Marshal(map[string]any{
		"command_id": id, "user_id": input.UserID, "driver_id": input.DriverID,
		"start_point": map[string]float64{"latitude": 55, "longitude": 37}, "end_point": map[string]float64{"latitude": 56, "longitude": 38},
		"price": input.Price, "issued_at": time.Now().UTC(), "future_field": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &kgo.Record{Topic: "trip.commands.v1", Partition: 2, Offset: 7, Key: []byte(input.DriverID.String()), Value: body}, id, input
}

func TestProcessCommand(t *testing.T) {
	for _, tc := range []struct {
		name      string
		duplicate bool
		cause     error
		invalid   bool
		dlqErr    error
	}{
		{name: "success"},
		{name: "duplicate", duplicate: true},
		{name: "invalid JSON", invalid: true},
		{name: "driver busy", cause: trip.ErrDriverBusy},
		{name: "database error", cause: errors.New("database failure")},
		{name: "DLQ unavailable", invalid: true, dlqErr: errors.New("broker unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			creator := NewMockcommandCreator(ctrl)
			publisher := NewMockdeadLetterPublisher(ctrl)
			events := NewMocktripEvents(ctrl)
			h, err := New(creator, publisher, events, slog.New(slog.NewTextHandler(io.Discard, nil)), "trip.commands.v1.dlq")
			if err != nil {
				t.Fatal(err)
			}
			record, id, input := validCommand(t)
			item := trip.Trip{ID: uuid.New()}
			if tc.invalid {
				record.Value = []byte("{bad")
			} else {
				creator.EXPECT().ExecuteCommand(gomock.Any(), id, input).Return(item, tc.duplicate, tc.cause)
			}
			if tc.invalid || tc.cause != nil {
				publisher.EXPECT().PublishDLQ(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, dead *kgo.Record) error {
					if dead.Topic != "trip.commands.v1.dlq" || string(dead.Key) != string(record.Key) || string(dead.Value) != string(record.Value) {
						t.Error("incorrect DLQ message")
					}
					headers := make(map[string]string)
					for _, header := range dead.Headers {
						headers[header.Key] = string(header.Value)
					}
					reason := invalidCommand
					if errors.Is(tc.cause, trip.ErrDriverBusy) {
						reason = "driver_busy"
					} else if tc.cause != nil {
						reason = "processing_error"
					}
					if headers["dlq.reason"] != reason || headers["dlq.error"] == "" || headers["dlq.original_topic"] != record.Topic || headers["dlq.original_partition"] != "2" || headers["dlq.original_offset"] != "7" {
						t.Error("incorrect DLQ headers")
					}
					if _, err := time.Parse(time.RFC3339Nano, headers["dlq.occurred_at"]); err != nil {
						t.Error(err)
					}
					return tc.dlqErr
				})
			} else if !tc.duplicate {
				events.EXPECT().Created(gomock.Any(), item.ID)
			}
			if err := h.Process(context.Background(), record); !errors.Is(err, tc.dlqErr) {
				t.Fatalf("unexpected result: %v", err)
			}
		})
	}
}
