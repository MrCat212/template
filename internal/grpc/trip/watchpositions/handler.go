package watchpositions

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/MrCat212/template/internal/domain/trip"
	pb "github.com/MrCat212/template/internal/generated/trip/v1"
	"github.com/MrCat212/template/internal/grpc/domainerror"
	"github.com/MrCat212/template/internal/grpc/trip/convert"
	"github.com/MrCat212/template/internal/usecase/trip/positions/watch"
)

//go:generate go tool mockgen -source=handler.go -destination=mocks_test.go -package=watchpositions

type getter interface {
	Execute(context.Context, uuid.UUID) (trip.Trip, error)
}

type Handler struct {
	getter getter
	hub    *watch.Hub
}

func New(getter getter, hub *watch.Hub) *Handler {
	return &Handler{getter: getter, hub: hub}
}

func (h *Handler) Handle(req *pb.WatchTripPositionsRequest, stream grpc.ServerStreamingServer[pb.Position]) error {
	id, err := convert.ID(req.GetTripId(), "trip_id")
	if err != nil {
		return domainerror.Map(err)
	}
	sub := h.hub.Subscribe(stream.Context(), id)
	defer h.hub.Unsubscribe(sub)
	item, err := h.getter.Execute(stream.Context(), id)
	if err != nil {
		return domainerror.Map(err)
	}
	if item.Status == trip.StatusCompleted {
		return domainerror.Map(trip.ErrTripCompleted)
	}
	if sub.Context().Err() != nil {
		return subscriptionError(sub.Context())
	}
	if err := stream.SendHeader(metadata.Pairs("trip-position-stream", "ready")); err != nil {
		return err
	}
	return sendPositions(sub, stream.Send)
}

func sendPositions(sub *watch.Subscription, send func(*pb.Position) error) error {
	ctx := sub.Context()
	result := make(chan error, 1)
	go func() {
		for ctx.Err() == nil {
			select {
			case <-ctx.Done():
				return
			case position := <-sub.Updates():
				if ctx.Err() != nil {
					return
				}
				if err := send(convert.Position(position)); err != nil {
					result <- err
					return
				}
			}
		}
	}()
	select {
	case <-ctx.Done():
		return subscriptionError(ctx)
	case err := <-result:
		if ctx.Err() != nil {
			return subscriptionError(ctx)
		}
		return err
	}
}

func subscriptionError(ctx context.Context) error {
	cause := context.Cause(ctx)
	switch {
	case errors.Is(cause, watch.ErrFinished):
		return nil
	case errors.Is(cause, watch.ErrSlowSubscriber):
		return status.Error(codes.ResourceExhausted, cause.Error())
	case errors.Is(cause, watch.ErrShutdown):
		return status.Error(codes.Unavailable, cause.Error())
	default:
		return status.FromContextError(ctx.Err()).Err()
	}
}
