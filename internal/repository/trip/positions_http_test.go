//go:build integration

package trip_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	api "github.com/MrCat212/template/internal/generated"
	positionhandler "github.com/MrCat212/template/internal/http/trip/positions/create"
	"github.com/MrCat212/template/internal/infra/postgres"
	positioncreate "github.com/MrCat212/template/internal/usecase/trip/positions/create"
)

func TestCreatePositionHTTPTripErrors(t *testing.T) {
	ctx := context.Background()
	pool, repo := setupRepository(t)
	tx := postgres.NewTxManager(pool, 3*time.Second)
	handler := positionhandler.New(positioncreate.New(repo, tx))

	completed := makeTrip()
	cleanupTrip(t, pool, completed.ID)
	if err := repo.Create(ctx, completed); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Finish(ctx, completed.ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		id     uuid.UUID
		status int
		code   string
	}{
		{name: "unknown trip", id: uuid.New(), status: http.StatusNotFound, code: "trip_not_found"},
		{name: "completed trip", id: completed.ID, status: http.StatusConflict, code: "trip_completed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"coordinates":{"latitude":55.75,"longitude":37.61},"recorded_at":%q}`, time.Now().UTC().Format(time.RFC3339Nano))
			req := httptest.NewRequest(http.MethodPost, "/api/v1/trips/"+tt.id.String()+"/positions", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			handler.Handle(rec, req, tt.id)
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tt.status, rec.Body.String())
			}
			var problem api.Problem
			if err := json.Unmarshal(rec.Body.Bytes(), &problem); err != nil {
				t.Fatal(err)
			}
			if problem.Code != tt.code {
				t.Errorf("problem code = %q, want %q", problem.Code, tt.code)
			}
			var count int
			if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM trip_positions WHERE trip_id = $1", tt.id).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != 0 {
				t.Errorf("failed position request left %d rows", count)
			}
		})
	}
	var untouched bool
	if err := pool.QueryRow(ctx, "SELECT last_position_at IS NULL FROM trips WHERE id = $1", completed.ID).Scan(&untouched); err != nil {
		t.Fatal(err)
	}
	if !untouched {
		t.Error("failed position request changed last_position_at")
	}
}
