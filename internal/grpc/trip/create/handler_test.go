package create

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/MrCat212/template/internal/domain/trip"
	pb "github.com/MrCat212/template/internal/generated/trip/v1"
	uc "github.com/MrCat212/template/internal/usecase/trip/create"
)

func TestHandle(t *testing.T) {
	mock := NewMockusecase(gomock.NewController(t))
	handler := New(mock)
	input := uc.Input{UserID: uuid.New(), DriverID: uuid.New(), StartLatitude: 55, StartLongitude: 37, EndLatitude: 56, EndLongitude: 38, Price: 500}
	req := &pb.CreateTripRequest{UserId: input.UserID.String(), DriverId: input.DriverID.String(), StartPoint: &pb.Coordinates{Latitude: 55, Longitude: 37}, EndPoint: &pb.Coordinates{Latitude: 56, Longitude: 38}, Price: 500}
	id := uuid.New()
	mock.EXPECT().Execute(gomock.Any(), input).Return(trip.Trip{ID: id}, nil)
	result, err := handler.Handle(context.Background(), req)
	if err != nil || result.GetId() != id.String() {
		t.Fatalf("got %v, %v", result, err)
	}
	for _, tc := range []struct {
		err  error
		code codes.Code
	}{
		{trip.ErrDriverBusy, codes.AlreadyExists},
		{errors.New("database error"), codes.Internal},
	} {
		mock.EXPECT().Execute(gomock.Any(), input).Return(trip.Trip{}, tc.err)
		if _, err := handler.Handle(context.Background(), req); status.Code(err) != tc.code {
			t.Errorf("got %v, want %v", err, tc.code)
		}
	}
	req.Price = -1
	if _, err := handler.Handle(context.Background(), req); status.Code(err) != codes.InvalidArgument {
		t.Fatal(err)
	}
	if _, err := handler.Handle(context.Background(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatal(err)
	}
}
