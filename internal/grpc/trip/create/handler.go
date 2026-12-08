package create

import (
	"context"

	"github.com/MrCat212/template/internal/domain/trip"
	pb "github.com/MrCat212/template/internal/generated/trip/v1"
	"github.com/MrCat212/template/internal/grpc/domainerror"
	"github.com/MrCat212/template/internal/grpc/trip/convert"
	uc "github.com/MrCat212/template/internal/usecase/trip/create"
)

//go:generate go tool mockgen -source=handler.go -destination=mocks_test.go -package=create

type usecase interface {
	Execute(context.Context, uc.Input) (trip.Trip, error)
}

type Handler struct{ usecase usecase }

func New(usecase usecase) *Handler { return &Handler{usecase: usecase} }

func (h *Handler) Handle(ctx context.Context, req *pb.CreateTripRequest) (*pb.Trip, error) {
	input, err := toInput(req)
	if err != nil {
		return nil, domainerror.Map(err)
	}
	created, err := h.usecase.Execute(ctx, input)
	if err != nil {
		return nil, domainerror.Map(err)
	}
	return convert.Trip(created), nil
}

func toInput(req *pb.CreateTripRequest) (uc.Input, error) {
	userID, err := convert.ID(req.GetUserId(), "user_id")
	if err != nil {
		return uc.Input{}, err
	}
	driverID, err := convert.ID(req.GetDriverId(), "driver_id")
	if err != nil {
		return uc.Input{}, err
	}
	start, end := req.GetStartPoint(), req.GetEndPoint()
	if start == nil || end == nil {
		return uc.Input{}, &trip.ValidationError{Field: "coordinates", Reason: "start_point and end_point are required"}
	}
	input := uc.Input{
		UserID: userID, DriverID: driverID, Price: req.GetPrice(),
		StartLatitude: start.GetLatitude(), StartLongitude: start.GetLongitude(),
		EndLatitude: end.GetLatitude(), EndLongitude: end.GetLongitude(),
	}
	return input, input.Validate()
}
