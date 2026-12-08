package trip

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/MrCat212/template/internal/infra/postgres"
)

func (r *Repository) Claim(ctx context.Context, commandID, tripID uuid.UUID) (bool, error) {
	queryCtx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()
	queryCtx = postgres.WithCollection(queryCtx, "processed_commands")
	db := postgres.GetDBTX(queryCtx, r.pool)
	tag, err := db.Exec(queryCtx, `INSERT INTO processed_commands (command_id, trip_id)
        VALUES ($1, $2) ON CONFLICT (command_id) DO NOTHING`, commandID, tripID)
	if err != nil {
		return false, fmt.Errorf("claim command: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}
