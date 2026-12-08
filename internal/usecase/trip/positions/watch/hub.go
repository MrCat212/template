package watch

import (
	"context"
	"errors"
	"sync"

	"github.com/google/uuid"

	"github.com/MrCat212/template/internal/domain/trip"
)

var (
	ErrFinished       = errors.New("trip completed")
	ErrSlowSubscriber = errors.New("position subscriber buffer full")
	ErrShutdown       = errors.New("position subscriptions shutting down")
)

type Subscription struct {
	id      uuid.UUID
	ctx     context.Context
	cancel  context.CancelCauseFunc
	updates chan trip.Position
}

func (s *Subscription) Context() context.Context      { return s.ctx }
func (s *Subscription) Updates() <-chan trip.Position { return s.updates }

type Hub struct {
	mu         sync.Mutex
	bufferSize int
	closed     bool
	trips      map[uuid.UUID]map[*Subscription]struct{}
}

func New(bufferSize int) *Hub {
	return &Hub{bufferSize: max(1, bufferSize), trips: make(map[uuid.UUID]map[*Subscription]struct{})}
}

func (h *Hub) Subscribe(ctx context.Context, id uuid.UUID) *Subscription {
	ctx, cancel := context.WithCancelCause(ctx)
	s := &Subscription{id: id, ctx: ctx, cancel: cancel, updates: make(chan trip.Position, h.bufferSize)}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		cancel(ErrShutdown)
		return s
	}
	if h.trips[id] == nil {
		h.trips[id] = make(map[*Subscription]struct{})
	}
	h.trips[id][s] = struct{}{}
	return s
}

func (h *Hub) Unsubscribe(s *Subscription) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.remove(s, context.Canceled)
}

func (h *Hub) remove(s *Subscription, cause error) {
	s.cancel(cause)
	delete(h.trips[s.id], s)
	if len(h.trips[s.id]) == 0 {
		delete(h.trips, s.id)
	}
}

func (h *Hub) Publish(position trip.Position) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.trips[position.TripID] {
		if s.ctx.Err() != nil {
			h.remove(s, context.Cause(s.ctx))
			continue
		}
		select {
		case s.updates <- position:
		default:
			h.remove(s, ErrSlowSubscriber)
		}
	}
}

func (h *Hub) Complete(id uuid.UUID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.trips[id] {
		h.remove(s, ErrFinished)
	}
}

func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for _, subscriptions := range h.trips {
		for s := range subscriptions {
			h.remove(s, ErrShutdown)
		}
	}
}
