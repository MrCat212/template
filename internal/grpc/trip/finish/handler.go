package finish

import (
	"context"

	"github.com/google/uuid"

	"github.com/MrCat212/template/internal/domain/trip"
	pb "github.com/MrCat212/template/internal/generated/trip/v1"
	"github.com/MrCat212/template/internal/grpc/domainerror"
	"github.com/MrCat212/template/internal/grpc/trip/convert"
)

//go:generate go tool mockgen -source=handler.go -destination=mocks_test.go -package=finish

type usecase interface {
	Execute(context.Context, uuid.UUID) (trip.Trip, error)
}

type Handler struct{ usecase usecase }

func New(usecase usecase) *Handler { return &Handler{usecase: usecase} }

func (h *Handler) Handle(ctx context.Context, req *pb.FinishTripRequest) (*pb.Trip, error) {
	id, err := convert.ID(req.GetTripId(), "trip_id")
	if err != nil {
		return nil, domainerror.Map(err)
	}
	result, err := h.usecase.Execute(ctx, id)
	if err != nil {
		return nil, domainerror.Map(err)
	}
	return convert.Trip(result), nil
}
