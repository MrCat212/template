package domainerror_test

import (
	"errors"
	"fmt"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/MrCat212/template/internal/domain/trip"
	"github.com/MrCat212/template/internal/grpc/domainerror"
)

func TestMap(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want codes.Code
	}{
		{nil, codes.OK},
		{&trip.ValidationError{Field: "price", Reason: "invalid"}, codes.InvalidArgument},
		{trip.ErrTripNotFound, codes.NotFound},
		{trip.ErrTripCompleted, codes.FailedPrecondition},
		{trip.ErrDriverBusy, codes.AlreadyExists},
		{errors.New("private database details"), codes.Internal},
	} {
		err := tc.err
		if err != nil {
			err = fmt.Errorf("wrapped: %w", err)
		}
		got := domainerror.Map(err)
		if status.Code(got) != tc.want {
			t.Errorf("map %v: got %v, want %v", tc.err, got, tc.want)
		}
		if tc.want == codes.Internal && status.Convert(got).Message() != "internal server error" {
			t.Errorf("unexpected internal error: %v", got)
		}
	}
}
