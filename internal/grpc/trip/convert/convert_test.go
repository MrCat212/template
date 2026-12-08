package convert_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/MrCat212/template/internal/domain/trip"
	pb "github.com/MrCat212/template/internal/generated/trip/v1"
	"github.com/MrCat212/template/internal/grpc/trip/convert"
)

func TestTrip(t *testing.T) {
	now := time.Now().UTC()
	value := trip.Trip{ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(), Status: trip.StatusCompleted, Price: 500, StartedAt: now, FinishedAt: &now, LastPositionAt: &now}
	result := convert.Trip(value)
	if result.GetId() != value.ID.String() || result.GetUserId() != value.UserID.String() || result.GetDriverId() != value.DriverID.String() || result.GetStatus() != pb.TripStatus_TRIP_STATUS_COMPLETED || result.GetPrice() != value.Price {
		t.Fatal(result)
	}
	for _, stamp := range []*timestamppb.Timestamp{result.GetStartedAt(), result.GetFinishedAt(), result.GetLastPositionAt()} {
		if stamp == nil || !stamp.AsTime().Equal(now) {
			t.Fatal(stamp)
		}
	}
	zero := time.Time{}
	result = convert.Trip(trip.Trip{Status: trip.StatusActive, FinishedAt: &zero})
	if result.GetStartedAt() != nil || result.GetFinishedAt() != nil || result.GetLastPositionAt() != nil || result.GetStatus() != pb.TripStatus_TRIP_STATUS_ACTIVE {
		t.Fatal(result)
	}
	if convert.Trip(trip.Trip{}).GetStatus() != pb.TripStatus_TRIP_STATUS_UNSPECIFIED {
		t.Fatal("unexpected default status")
	}
}

func TestPosition(t *testing.T) {
	now := time.Now().UTC()
	value := trip.Position{ID: 1, TripID: uuid.New(), Latitude: 55, Longitude: 37, RecordedAt: now}
	result := convert.Position(value)
	if result.GetId() != value.ID || result.GetTripId() != value.TripID.String() || result.GetCoordinates().GetLatitude() != value.Latitude || result.GetCoordinates().GetLongitude() != value.Longitude || !result.GetRecordedAt().AsTime().Equal(now) {
		t.Fatal(result)
	}
	got, err := convert.Time(result.GetRecordedAt(), "recorded_at")
	if err != nil || !got.Equal(now) {
		t.Fatalf("got %v, %v", got, err)
	}
	if convert.Position(trip.Position{}).GetRecordedAt() != nil {
		t.Fatal("zero timestamp must be absent")
	}
}

func TestInputConversions(t *testing.T) {
	for _, value := range []*timestamppb.Timestamp{nil, {Nanos: -1}, {Seconds: 253402300800}} {
		if _, err := convert.Time(value, "recorded_at"); err == nil {
			t.Errorf("accepted %v", value)
		}
	}
	id := uuid.New()
	if got, err := convert.ID(id.String(), "trip_id"); err != nil || got != id {
		t.Fatalf("got %s, %v", got, err)
	}
	for _, value := range []string{"", "invalid", uuid.Nil.String()} {
		if _, err := convert.ID(value, "trip_id"); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
}
