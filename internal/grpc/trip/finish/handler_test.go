package finish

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
)

func TestHandle(t *testing.T) {
	mock := NewMockusecase(gomock.NewController(t))
	handler := New(mock)
	id := uuid.New()
	req := &pb.FinishTripRequest{TripId: id.String()}
	mock.EXPECT().Execute(gomock.Any(), id).Return(trip.Trip{ID: id}, nil)
	result, err := handler.Handle(context.Background(), req)
	if err != nil || result.GetId() != id.String() {
		t.Fatalf("got %v, %v", result, err)
	}
	for _, tc := range []struct {
		err  error
		code codes.Code
	}{
		{trip.ErrTripNotFound, codes.NotFound},
		{trip.ErrTripCompleted, codes.FailedPrecondition},
		{errors.New("database error"), codes.Internal},
	} {
		mock.EXPECT().Execute(gomock.Any(), id).Return(trip.Trip{}, tc.err)
		if _, err := handler.Handle(context.Background(), req); status.Code(err) != tc.code {
			t.Errorf("got %v, want %v", err, tc.code)
		}
	}
	if _, err := handler.Handle(context.Background(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("got %v", err)
	}
}
