package listpositions

import (
	"context"

	"github.com/google/uuid"

	"github.com/MrCat212/template/internal/domain/trip"
	pb "github.com/MrCat212/template/internal/generated/trip/v1"
	"github.com/MrCat212/template/internal/grpc/domainerror"
	"github.com/MrCat212/template/internal/grpc/trip/convert"
	uc "github.com/MrCat212/template/internal/usecase/trip/positions/list"
)

//go:generate go tool mockgen -source=handler.go -destination=mocks_test.go -package=listpositions

type usecase interface {
	ExecuteFiltered(context.Context, uuid.UUID, uc.Filter) ([]trip.Position, error)
}

type Handler struct{ usecase usecase }

func New(usecase usecase) *Handler { return &Handler{usecase: usecase} }

func (h *Handler) Handle(ctx context.Context, req *pb.ListPositionsRequest) (*pb.ListPositionsResponse, error) {
	id, err := convert.ID(req.GetTripId(), "trip_id")
	if err != nil {
		return nil, domainerror.Map(err)
	}
	filter, err := toFilter(req)
	if err != nil {
		return nil, domainerror.Map(err)
	}
	positions, err := h.usecase.ExecuteFiltered(ctx, id, filter)
	if err != nil {
		return nil, domainerror.Map(err)
	}
	result := &pb.ListPositionsResponse{Positions: make([]*pb.Position, 0, len(positions))}
	for _, position := range positions {
		result.Positions = append(result.Positions, convert.Position(position))
	}
	return result, nil
}

func toFilter(req *pb.ListPositionsRequest) (uc.Filter, error) {
	filter := uc.Filter{Limit: req.GetLimit()}
	if req.GetFrom() != nil {
		value, err := convert.Time(req.GetFrom(), "from")
		if err != nil {
			return uc.Filter{}, err
		}
		filter.From = &value
	}
	if req.GetTo() != nil {
		value, err := convert.Time(req.GetTo(), "to")
		if err != nil {
			return uc.Filter{}, err
		}
		filter.To = &value
	}
	return filter, nil
}
