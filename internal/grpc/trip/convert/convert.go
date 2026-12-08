package convert

import (
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/MrCat212/template/internal/domain/trip"
	pb "github.com/MrCat212/template/internal/generated/trip/v1"
)

func ID(value, field string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, &trip.ValidationError{Field: field, Reason: "must be a nonzero UUID"}
	}
	return id, nil
}

func Time(value *timestamppb.Timestamp, field string) (time.Time, error) {
	if value == nil {
		return time.Time{}, &trip.ValidationError{Field: field, Reason: "must not be empty"}
	}
	if err := value.CheckValid(); err != nil {
		return time.Time{}, &trip.ValidationError{Field: field, Reason: "invalid timestamp"}
	}
	return value.AsTime(), nil
}

func timestamp(value time.Time) *timestamppb.Timestamp {
	if value.IsZero() {
		return nil
	}
	return timestamppb.New(value)
}

func optionalTimestamp(value *time.Time) *timestamppb.Timestamp {
	if value == nil {
		return nil
	}
	return timestamp(*value)
}

func Trip(value trip.Trip) *pb.Trip {
	state := pb.TripStatus_TRIP_STATUS_UNSPECIFIED
	switch value.Status {
	case trip.StatusActive:
		state = pb.TripStatus_TRIP_STATUS_ACTIVE
	case trip.StatusCompleted:
		state = pb.TripStatus_TRIP_STATUS_COMPLETED
	}
	return &pb.Trip{
		Id: value.ID.String(), UserId: value.UserID.String(), DriverId: value.DriverID.String(),
		StartPoint: &pb.Coordinates{Latitude: value.StartLatitude, Longitude: value.StartLongitude},
		EndPoint:   &pb.Coordinates{Latitude: value.EndLatitude, Longitude: value.EndLongitude},
		Price:      value.Price, Status: state, StartedAt: timestamp(value.StartedAt),
		FinishedAt: optionalTimestamp(value.FinishedAt), LastPositionAt: optionalTimestamp(value.LastPositionAt),
	}
}

func Position(value trip.Position) *pb.Position {
	return &pb.Position{
		Id: value.ID, TripId: value.TripID.String(),
		Coordinates: &pb.Coordinates{Latitude: value.Latitude, Longitude: value.Longitude},
		RecordedAt:  timestamp(value.RecordedAt),
	}
}
