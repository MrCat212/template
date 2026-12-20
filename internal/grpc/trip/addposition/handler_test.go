package addposition

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/MrCat212/template/internal/domain/trip"
	pb "github.com/MrCat212/template/internal/generated/trip/v1"
	uc "github.com/MrCat212/template/internal/usecase/trip/positions/create"
)

func TestHandle(t *testing.T) {
	mock := NewMockusecase(gomock.NewController(t))
	handler := New(mock)
	now := time.Now().UTC()
	input := uc.Input{TripID: uuid.New(), Latitude: 55, Longitude: 37, RecordedAt: now}
	req := &pb.AddPositionRequest{TripId: input.TripID.String(), Coordinates: &pb.Coordinates{Latitude: 55, Longitude: 37}, RecordedAt: timestamppb.New(now)}
	mock.EXPECT().Execute(gomock.Any(), input).Return(trip.Position{ID: 1, TripID: input.TripID}, nil)
	result, err := handler.Handle(context.Background(), req)
	if err != nil || result.GetId() != 1 || result.GetTripId() != input.TripID.String() {
		t.Fatalf("got %v, %v", result, err)
	}
	for _, tc := range []struct {
		err  error
		code codes.Code
	}{
		{trip.ErrTripNotFound, codes.NotFound},
		{trip.ErrTripCompleted, codes.FailedPrecondition},
		{&trip.ValidationError{Field: "coordinates", Reason: "invalid"}, codes.InvalidArgument},
		{errors.New("database error"), codes.Internal},
	} {
		mock.EXPECT().Execute(gomock.Any(), input).Return(trip.Position{}, tc.err)
		if _, err := handler.Handle(context.Background(), req); status.Code(err) != tc.code {
			t.Errorf("got %v, want %v", err, tc.code)
		}
	}
	req.RecordedAt = nil
	if _, err := handler.Handle(context.Background(), req); status.Code(err) != codes.InvalidArgument {
		t.Fatal(err)
	}
}
