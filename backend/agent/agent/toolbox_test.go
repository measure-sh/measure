package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"backend/libs/dynamicquery"
	"backend/libs/measure"

	"github.com/google/uuid"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// An incomplete scope (nil team, empty app set) is refused before the query
// reaches ClickHouse or any dependency.
func TestRunSQLRejectsIncompleteScope(t *testing.T) {
	teamID := uuid.MustParse("0196792a-0000-7000-8000-000000000000")
	appID := uuid.MustParse("0196792b-0000-7000-8000-000000000000")
	from := time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC)

	cases := []struct {
		name   string
		teamID uuid.UUID
		appIDs []uuid.UUID
	}{
		{"nil team", uuid.Nil, []uuid.UUID{appID}},
		{"no apps", teamID, nil},
		{"both missing", uuid.Nil, nil},
	}

	c := &Config{}
	for _, tc := range cases {
		_, err := c.runSQL(context.Background(), `select count(*) from {{events}}`, tc.teamID, tc.appIDs, from, to)
		if err == nil {
			t.Errorf("%s: expected refusal, got nil", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), "scope is incomplete") {
			t.Errorf("%s: expected scope error, got %q", tc.name, err)
		}
	}
}

func TestRedactJWTSignatures(t *testing.T) {
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjMifQ.c2lnbmF0dXJl"
	cases := []struct {
		name, in, want string
	}{
		{"jwt", jwt, "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjMifQ.[redacted]"},
		{"bearer in message", "401 Bearer " + jwt + " rejected", "401 Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjMifQ.[redacted] rejected"},
		{"two jwts", jwt + " " + jwt, "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjMifQ.[redacted] eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjMifQ.[redacted]"},
		{"no signature", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjMifQ", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjMifQ"},
		{"plain text", "select http.url from events", "select http.url from events"},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := redactJWTSignatures(tc.in); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

var dashboardReadTools = []string{
	"get_dashboards", "get_pinned_dashboards", "get_dashboard", "get_dashboard_collections",
	"get_dashboard_fields", "get_dashboard_field_values", "get_dashboard_tile_data", "preview_dashboard_query",
}

var dashboardWriteTools = []string{
	"create_dashboard", "update_dashboard", "delete_dashboard", "set_dashboard_pinned", "reorder_pinned_dashboards",
	"create_dashboard_tile", "update_dashboard_tile", "delete_dashboard_tile", "set_dashboard_layout",
}

func TestDashboardToolsOfferedToTheAgentLoop(t *testing.T) {
	c := &Config{}
	c.initTools()
	names := func(tools []chatTool) []string {
		out := make([]string, len(tools))
		for i, tool := range tools {
			out[i] = tool.Function.Name
		}
		return out
	}
	all, readOnly := names(c.modelTools), names(c.readOnlyModelTools)

	for _, name := range append(slices.Clone(dashboardReadTools), dashboardWriteTools...) {
		if !slices.Contains(all, name) {
			t.Errorf("%s is missing from the tools of a full turn", name)
		}
	}
	for _, name := range dashboardReadTools {
		if !slices.Contains(readOnly, name) {
			t.Errorf("%s is missing from the tools of a read-only turn", name)
		}
	}
	for _, name := range dashboardWriteTools {
		if slices.Contains(readOnly, name) {
			t.Errorf("%s is offered on a read-only turn", name)
		}
	}
}

func TestProfileDownloadURLIsNotOfferedToTheAgentLoop(t *testing.T) {
	c := &Config{}
	c.initTools()
	for _, tool := range c.modelTools {
		if tool.Function.Name == "get_profile_download_url" {
			t.Error("get_profile_download_url is only for MCP clients")
		}
	}
}

// The dashboard tools check their input before they read the app, so a
// Config without dependencies is enough.
func TestDashboardToolsRejectInvalidInput(t *testing.T) {
	ctx := context.Background()
	c := &Config{}
	id := uuid.NewString()
	validSpec := map[string]any{"chart_type": "stat", "calculations": []map[string]any{{"name": "events", "collection": "custom_events", "op": "count"}}}
	yes := true
	name := "Release health"
	position := func(x, w int) mcpDashboardTilePosition {
		return mcpDashboardTilePosition{TileID: id, mcpDashboardTileLayout: mcpDashboardTileLayout{X: x, Y: 0, W: w, H: 4}}
	}
	tooManyTiles := make([]mcpDashboardTilePosition, measure.MaxDashboardTiles+1)
	for i := range tooManyTiles {
		tooManyTiles[i] = position(0, 6)
	}
	errOf := func(_ *mcpsdk.CallToolResult, _ any, err error) error { return err }
	runTile := func(from, to, timezone, filterExpr string) error {
		return errOf(c.mcpRunDashboardTile(ctx, uuid.New(), uuid.New(), measure.DashboardTileSpec{}, from, to, timezone, filterExpr))
	}
	from, to := "2025-03-01T00:00:00Z", "2025-03-02T00:00:00Z"

	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"offset below zero", errOf(c.mcpGetDashboards(ctx, mcpGetDashboardsInput{Offset: -1})), "offset cannot be negative"},
		{"dashboard id missing", errOf(c.mcpGetDashboard(ctx, mcpGetDashboardInput{})), "dashboard_id is required"},
		{"dashboard id not a UUID", errOf(c.mcpGetDashboard(ctx, mcpGetDashboardInput{DashboardID: "x"})), "dashboard_id is not a valid UUID"},
		{"fields without collections", errOf(c.mcpGetDashboardFields(ctx, mcpGetDashboardFieldsInput{})), "give the collections used by the tile's calculations"},
		{"fields with unknown collection", errOf(c.mcpGetDashboardFields(ctx, mcpGetDashboardFieldsInput{Collections: []string{"planets"}})), `unknown collection "planets"`},
		{"field values without field", errOf(c.mcpGetDashboardFieldValues(ctx, mcpGetDashboardFieldValuesInput{Collections: []string{"custom_events"}})), "field is required"},
		{"field values over the limit", errOf(c.mcpGetDashboardFieldValues(ctx, mcpGetDashboardFieldValuesInput{Collections: []string{"custom_events"}, Field: "version_name", Limit: dynamicquery.MaxValueLimit + 1})), fmt.Sprintf("limit cannot be more than %d", dynamicquery.MaxValueLimit)},
		{"tile data without tile id", errOf(c.mcpGetDashboardTileData(ctx, mcpGetDashboardTileDataInput{DashboardID: id})), "tile_id is required"},
		{"tile data with no time zone", runTile(from, to, "", ""), "timezone is required"},
		{"tile data with an unknown time zone", runTile(from, to, "Mars/Base", ""), `timezone must be a valid IANA time zone name, got "Mars/Base"`},
		{"tile data with an invalid start time", runTile("yesterday", to, "UTC", ""), "from is not a valid RFC3339 time"},
		{"tile data with an invalid end time", runTile(from, "tomorrow", "UTC", ""), "to is not a valid RFC3339 time"},
		{"tile data with a start time after the end time", runTile(to, from, "UTC", ""), "from cannot be later than to"},
		{"tile data with an unparseable filter expression", runTile(from, to, "UTC", "version_name:in:[1.0"), "filter_expr could not be parsed"},
		{"preview without spec", errOf(c.mcpPreviewDashboardQuery(ctx, mcpPreviewDashboardQueryInput{})), "spec is required"},
		{"preview with unknown spec key", errOf(c.mcpPreviewDashboardQuery(ctx, mcpPreviewDashboardQueryInput{Spec: map[string]any{"colour": "red"}})), "unknown field"},
		{"update dashboard with nothing to change", errOf(c.mcpUpdateDashboard(ctx, mcpUpdateDashboardInput{DashboardID: id})), "give at least one of name or description"},
		{"update dashboard id not a UUID", errOf(c.mcpUpdateDashboard(ctx, mcpUpdateDashboardInput{DashboardID: "x", Name: &name})), "dashboard_id is not a valid UUID"},
		{"delete dashboard id missing", errOf(c.mcpDeleteDashboard(ctx, mcpDeleteDashboardInput{})), "dashboard_id is required"},
		{"pin without pinned", errOf(c.mcpSetDashboardPinned(ctx, mcpSetDashboardPinnedInput{DashboardID: id})), "pinned is required (true to pin, false to unpin)"},
		{"pin id not a UUID", errOf(c.mcpSetDashboardPinned(ctx, mcpSetDashboardPinnedInput{DashboardID: "x", Pinned: &yes})), "dashboard_id is not a valid UUID"},
		{"reorder without ids", errOf(c.mcpReorderPinnedDashboards(ctx, mcpReorderPinnedDashboardsInput{})), "dashboard_ids is required"},
		{"reorder with an id that is not a UUID", errOf(c.mcpReorderPinnedDashboards(ctx, mcpReorderPinnedDashboardsInput{DashboardIDs: []string{id, "x"}})), `dashboard_ids has "x", which is not a valid UUID`},
		{"create tile without spec", errOf(c.mcpCreateDashboardTile(ctx, mcpCreateDashboardTileInput{DashboardID: id, Name: "Events"})), "spec is required"},
		{"create tile id not a UUID", errOf(c.mcpCreateDashboardTile(ctx, mcpCreateDashboardTileInput{DashboardID: "x", Name: "Events", Spec: validSpec})), "dashboard_id is not a valid UUID"},
		{"update tile with nothing to change", errOf(c.mcpUpdateDashboardTile(ctx, mcpUpdateDashboardTileInput{DashboardID: id, TileID: id})), "give at least one of name, description or spec"},
		{"update tile id missing", errOf(c.mcpUpdateDashboardTile(ctx, mcpUpdateDashboardTileInput{DashboardID: id, Name: &name})), "tile_id is required"},
		{"delete tile id not a UUID", errOf(c.mcpDeleteDashboardTile(ctx, mcpDeleteDashboardTileInput{DashboardID: id, TileID: "x"})), "tile_id is not a valid UUID"},
		{"layout without tiles", errOf(c.mcpSetDashboardLayout(ctx, mcpSetDashboardLayoutInput{DashboardID: id})), "tiles is required"},
		{"layout with a tile id that is not a UUID", errOf(c.mcpSetDashboardLayout(ctx, mcpSetDashboardLayoutInput{DashboardID: id, Tiles: []mcpDashboardTilePosition{{TileID: "x"}}})), `tiles has the tile_id "x", which is not a valid UUID`},
		{"layout past the grid edge", errOf(c.mcpSetDashboardLayout(ctx, mcpSetDashboardLayoutInput{DashboardID: id, Tiles: []mcpDashboardTilePosition{position(10, 4)}})), "end inside the grid"},
		{"layout with more tiles than a dashboard holds", errOf(c.mcpSetDashboardLayout(ctx, mcpSetDashboardLayoutInput{DashboardID: id, Tiles: tooManyTiles})), fmt.Sprintf("a dashboard can have at most %d tiles", measure.MaxDashboardTiles)},
	} {
		if tc.err == nil || !strings.Contains(tc.err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want it to contain %q", tc.name, tc.err, tc.want)
		}
	}
}

func TestMCPDashboardError(t *testing.T) {
	_, specErr := measure.ParseDashboardTileSpec([]byte(`{"colour":"red"}`))
	if specErr == nil {
		t.Fatal("expected the spec to be rejected")
	}
	filterErr := &dynamicquery.ValidationError{Issues: []dynamicquery.FilterExprIssue{
		{Message: "os_name is not a control", Span: &dynamicquery.TextSpan{Start: 0, End: 7}},
		{Message: "second issue"},
	}}

	passThrough := []error{measure.ErrDashboardNotFound, measure.ErrDashboardTileNotFound, measure.ErrDashboardTileLimit, specErr}
	for _, err := range passThrough {
		if got := mcpDashboardError("do it", err); got != err {
			t.Errorf("%v was changed to %v", err, got)
		}
	}

	got := mcpDashboardError("run the tile query", filterErr)
	if want := "filter_expr is invalid: os_name is not a control (characters 0-7); second issue"; got == nil || got.Error() != want {
		t.Errorf("filter error = %v, want %q", got, want)
	}
	got = mcpDashboardError("delete tile", errors.New("connection reset"))
	if want := "failed to delete tile: connection reset"; got == nil || got.Error() != want {
		t.Errorf("other error = %v, want %q", got, want)
	}
}
