package addposition

import (
	"context"

	"github.com/MrCat212/template/internal/domain/trip"
	pb "github.com/MrCat212/template/internal/generated/trip/v1"
	"github.com/MrCat212/template/internal/grpc/domainerror"
	"github.com/MrCat212/template/internal/grpc/trip/convert"
	uc "github.com/MrCat212/template/internal/usecase/trip/positions/create"
)

//go:generate go tool mockgen -source=handler.go -destination=mocks_test.go -package=addposition

type usecase interface {
	Execute(context.Context, uc.Input) (trip.Position, error)
}

type Handler struct{ usecase usecase }

func New(usecase usecase) *Handler { return &Handler{usecase: usecase} }

func (h *Handler) Handle(ctx context.Context, req *pb.AddPositionRequest) (*pb.Position, error) {
	id, err := convert.ID(req.GetTripId(), "trip_id")
	if err != nil {
		return nil, domainerror.Map(err)
	}
	point := req.GetCoordinates()
	if point == nil {
		return nil, domainerror.Map(&trip.ValidationError{Field: "coordinates", Reason: "must not be empty"})
	}
	recordedAt, err := convert.Time(req.GetRecordedAt(), "recorded_at")
	if err != nil {
		return nil, domainerror.Map(err)
	}
	saved, err := h.usecase.Execute(ctx, uc.Input{
		TripID: id, Latitude: point.GetLatitude(), Longitude: point.GetLongitude(), RecordedAt: recordedAt,
	})
	if err != nil {
		return nil, domainerror.Map(err)
	}
	return convert.Position(saved), nil
}
