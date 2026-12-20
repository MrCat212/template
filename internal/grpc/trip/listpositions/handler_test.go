package listpositions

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
	uc "github.com/MrCat212/template/internal/usecase/trip/positions/list"
)

func TestHandle(t *testing.T) {
	mock := NewMockusecase(gomock.NewController(t))
	handler := New(mock)
	id := uuid.New()
	now := time.Now().UTC()
	req := &pb.ListPositionsRequest{TripId: id.String(), From: timestamppb.New(now), Limit: 1}
	filter := uc.Filter{From: &now, Limit: 1}
	mock.EXPECT().ExecuteFiltered(gomock.Any(), id, filter).Return([]trip.Position{{ID: 1, TripID: id}}, nil)
	result, err := handler.Handle(context.Background(), req)
	if err != nil || len(result.GetPositions()) != 1 || result.GetPositions()[0].GetId() != 1 {
		t.Fatalf("got %v, %v", result, err)
	}
	for _, tc := range []struct {
		err  error
		code codes.Code
	}{
		{trip.ErrTripNotFound, codes.NotFound},
		{errors.New("database error"), codes.Internal},
		{&trip.ValidationError{Field: "limit", Reason: "invalid"}, codes.InvalidArgument},
	} {
		mock.EXPECT().ExecuteFiltered(gomock.Any(), id, filter).Return(nil, tc.err)
		if _, err := handler.Handle(context.Background(), req); status.Code(err) != tc.code {
			t.Errorf("got %v, want %v", err, tc.code)
		}
	}
	if _, err := handler.Handle(context.Background(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatal(err)
	}
}
