package kafka

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.uber.org/mock/gomock"

	"github.com/MrCat212/template/internal/domain/trip"
)

func TestPublishCompleted(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{name: "success"}, {name: "broker failure", err: errors.New("broker unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			client := NewMockrecordProducer(ctrl)
			var logs bytes.Buffer
			p, err := newProducer(client, "trip.events.v1", time.Second, slog.New(slog.NewJSONHandler(&logs, nil)))
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			item := trip.Trip{ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(), Price: 500, StartedAt: now.Add(-time.Minute), FinishedAt: &now}
			client.EXPECT().ProduceSync(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, records ...*kgo.Record) kgo.ProduceResults {
				if _, ok := ctx.Deadline(); !ok {
					t.Error("missing deadline")
				}
				r := records[0]
				var event TripCompletedEvent
				if err := json.Unmarshal(r.Value, &event); err != nil {
					t.Error(err)
				}
				h := headerCarrier{record: r}
				if r.Topic != "trip.events.v1" || string(r.Key) != item.ID.String() || event.TripID != item.ID || event.EventID == uuid.Nil || event.UserID != item.UserID || event.DriverID != item.DriverID || event.Price != item.Price || !event.StartedAt.Equal(item.StartedAt) || !event.FinishedAt.Equal(now) || event.OccurredAt.IsZero() {
					t.Error("incorrect event payload or key")
				}
				if event.EventType != completedEventType || h.Get("event_type") != completedEventType || h.Get("event_id") != event.EventID.String() || h.Get("content-type") != "application/json" {
					t.Error("incorrect event headers")
				}
				return kgo.ProduceResults{{Record: r, Err: tc.err}}
			})
			p.PublishCompleted(context.Background(), item)
			if tc.err != nil && !strings.Contains(logs.String(), "broker unavailable") {
				t.Error("missing error log")
			}
			if tc.err == nil && logs.Len() != 0 {
				t.Error("unexpected error log")
			}
			client.EXPECT().Close()
			p.Close()
		})
	}
}

func TestHeaderCarrier(t *testing.T) {
	c := headerCarrier{record: &kgo.Record{}}
	c.Set("traceparent", "first")
	c.Set("traceparent", "second")
	if c.Get("Traceparent") != "second" || c.Get("missing") != "" || len(c.Keys()) != 1 {
		t.Fatal("incorrect headers")
	}
}
