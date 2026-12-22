//go:build integration

package chquery

import (
	"context"
	"testing"
	"time"

	"backend/testinfra"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"
)

// TestRowPolicies verifies that row policies restrict queries without a team_id
// filter to the teams in scope. It checks reader and agent connections against
// event and span rows for one team, two teams, and no scope.
func TestRowPolicies(t *testing.T) {
	ctx := context.Background()
	conns, cleanup := testinfra.SetupClickHouse(ctx)
	defer cleanup()

	th := testinfra.NewTestHelper(nil, conns.Admin, nil)
	teamA, teamB, teamC := uuid.New(), uuid.New(), uuid.New()
	now := time.Now().UTC()
	for teamID, count := range map[uuid.UUID]int{teamA: 1, teamB: 2, teamC: 4} {
		th.SeedEventRows(ctx, t, teamID.String(), uuid.NewString(), count, testinfra.EventRow{Timestamp: now})
		th.SeedSpanRows(ctx, t, teamID.String(), uuid.NewString(), count, testinfra.SpanRow{StartTime: now})
	}

	users := []struct {
		name  string
		conn  driver.Conn
		scope func(context.Context, ...uuid.UUID) context.Context
	}{
		{"reader", conns.Reader, WithTeamScope},
		{"agent", conns.AgentSQL, WithAgentScope},
	}
	scopes := []struct {
		name    string
		teamIDs []uuid.UUID
		want    uint64
	}{
		{"one team", []uuid.UUID{teamA}, 1},
		{"two teams", []uuid.UUID{teamA, teamB}, 3},
		{"no scope", nil, 0},
	}

	for _, user := range users {
		for _, scope := range scopes {
			t.Run(user.name+"/"+scope.name, func(t *testing.T) {
				queryCtx := ctx
				if scope.teamIDs != nil {
					queryCtx = user.scope(ctx, scope.teamIDs...)
				}
				for _, table := range []string{"events", "spans"} {
					var got uint64
					if err := user.conn.QueryRow(queryCtx, "select count() from "+table).Scan(&got); err != nil {
						t.Fatalf("count %s: %v", table, err)
					}
					if got != scope.want {
						t.Errorf("%s rows = %d, want %d", table, got, scope.want)
					}
				}
			})
		}
	}
}
