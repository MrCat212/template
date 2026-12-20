package watch

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/MrCat212/template/internal/domain/trip"
)

func TestIndependentSubscribers(t *testing.T) {
	hub := New(1)
	defer hub.Close()
	id := uuid.New()
	slow := hub.Subscribe(context.Background(), id)
	fast := hub.Subscribe(context.Background(), id)
	other := hub.Subscribe(context.Background(), uuid.New())
	first := trip.Position{ID: 1, TripID: id}
	second := trip.Position{ID: 2, TripID: id}
	hub.Publish(first)
	assertPosition(t, fast, first)
	hub.Publish(second)
	assertPosition(t, fast, second)
	if !errors.Is(context.Cause(slow.Context()), ErrSlowSubscriber) {
		t.Fatal("slow subscriber was not disconnected")
	}
	if fast.Context().Err() != nil || other.Context().Err() != nil {
		t.Fatal("unrelated subscribers were disconnected")
	}
	select {
	case <-other.Updates():
		t.Fatal("position sent to another trip")
	default:
	}
	hub.Complete(id)
	if !errors.Is(context.Cause(fast.Context()), ErrFinished) || other.Context().Err() != nil {
		t.Fatal("finish did not close only the selected trip")
	}
	hub.Close()
	if !errors.Is(context.Cause(other.Context()), ErrShutdown) || len(hub.trips) != 0 {
		t.Fatal("shutdown did not remove subscribers")
	}
	late := hub.Subscribe(context.Background(), id)
	if !errors.Is(context.Cause(late.Context()), ErrShutdown) {
		t.Fatal("subscription accepted after shutdown")
	}
}

func TestUnsubscribe(t *testing.T) {
	hub := New(2)
	id := uuid.New()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub := hub.Subscribe(ctx, id)
	cancel()
	hub.Unsubscribe(sub)
	hub.Unsubscribe(sub)
	if !errors.Is(context.Cause(sub.Context()), context.Canceled) || len(hub.trips) != 0 {
		t.Fatal("canceled subscription was not removed")
	}
}

func assertPosition(t *testing.T, sub *Subscription, want trip.Position) {
	t.Helper()
	select {
	case got := <-sub.Updates():
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	default:
		t.Fatal("position not delivered")
	}
}
