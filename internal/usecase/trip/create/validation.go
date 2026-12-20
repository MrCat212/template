package create

import (
	"math"

	"github.com/google/uuid"

	"github.com/MrCat212/template/internal/domain/trip"
)

const reasonRequired = "must not be empty"

func (i Input) Validate() error {
	switch {
	case i.UserID == uuid.Nil:
		return &trip.ValidationError{Field: "user_id", Reason: reasonRequired}
	case i.DriverID == uuid.Nil:
		return &trip.ValidationError{Field: "driver_id", Reason: reasonRequired}
	case i.Price < 0:
		return &trip.ValidationError{Field: "price", Reason: "must be nonnegative"}
	case !validCoordinates(i.StartLatitude, i.StartLongitude):
		return &trip.ValidationError{Field: "start_point", Reason: "invalid coordinates"}
	case !validCoordinates(i.EndLatitude, i.EndLongitude):
		return &trip.ValidationError{Field: "end_point", Reason: "invalid coordinates"}
	}

	return nil
}

func validCoordinates(latitude, longitude float64) bool {
	return !math.IsNaN(latitude) &&
		!math.IsNaN(longitude) &&
		latitude >= -90 && latitude <= 90 &&
		longitude >= -180 && longitude <= 180
}
