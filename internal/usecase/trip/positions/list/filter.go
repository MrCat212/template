package list

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/MrCat212/template/internal/domain/trip"
)

type Filter struct {
	From  *time.Time
	To    *time.Time
	Limit int32
}

func (u *Usecase) ExecuteFiltered(ctx context.Context, id uuid.UUID, filter Filter) ([]trip.Position, error) {
	if filter.Limit < 0 {
		return nil, &trip.ValidationError{Field: "limit", Reason: "must be nonnegative"}
	}
	if filter.From != nil && filter.To != nil && filter.From.After(*filter.To) {
		return nil, &trip.ValidationError{Field: "from", Reason: "must not be after to"}
	}
	positions, err := u.Execute(ctx, id)
	if err != nil {
		return nil, err
	}
	result := make([]trip.Position, 0, len(positions))
	for _, position := range positions {
		if filter.From != nil && position.RecordedAt.Before(*filter.From) {
			continue
		}
		if filter.To != nil && position.RecordedAt.After(*filter.To) {
			continue
		}
		result = append(result, position)
		if filter.Limit > 0 && len(result) >= int(filter.Limit) {
			break
		}
	}
	return result, nil
}
