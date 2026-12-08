package tripcommands

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/MrCat212/template/internal/usecase/trip/create"
)

type coordinates struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

type command struct {
	ID       uuid.UUID    `json:"command_id"`
	UserID   uuid.UUID    `json:"user_id"`
	DriverID uuid.UUID    `json:"driver_id"`
	Start    *coordinates `json:"start_point"`
	End      *coordinates `json:"end_point"`
	Price    *int64       `json:"price"`
	IssuedAt time.Time    `json:"issued_at"`
}

func (c *coordinates) valid() bool {
	return c != nil && c.Latitude != nil && c.Longitude != nil
}

func decode(record *kgo.Record) (uuid.UUID, create.Input, error) {
	var cmd command
	if err := json.Unmarshal(record.Value, &cmd); err != nil {
		return uuid.Nil, create.Input{}, fmt.Errorf("decode command: %w", err)
	}
	if cmd.ID == uuid.Nil || cmd.Price == nil || cmd.IssuedAt.IsZero() || !cmd.Start.valid() || !cmd.End.valid() {
		return uuid.Nil, create.Input{}, fmt.Errorf("required command fields are missing")
	}
	if string(record.Key) != cmd.DriverID.String() {
		return uuid.Nil, create.Input{}, fmt.Errorf("message key must equal driver_id")
	}
	input := create.Input{
		UserID: cmd.UserID, DriverID: cmd.DriverID,
		StartLatitude: *cmd.Start.Latitude, StartLongitude: *cmd.Start.Longitude,
		EndLatitude: *cmd.End.Latitude, EndLongitude: *cmd.End.Longitude, Price: *cmd.Price,
	}
	if err := input.Validate(); err != nil {
		return uuid.Nil, create.Input{}, err
	}
	return cmd.ID, input, nil
}
