//go:build integration

package measure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
)

const statTileSpec = `{"chart_type": "stat", "calculations": [{"name": "taps", "collection": "gestures", "op": "count"}]}`

func statTile(name string) NewDashboardTile {
	return NewDashboardTile{DashboardTileDraft: DashboardTileDraft{Name: name, Spec: json.RawMessage(statTileSpec)}}
}

type dashboardStoreFixture struct {
	ctx            context.Context
	teamID, appID  uuid.UUID
	otherAppID     uuid.UUID
	otherTeamAppID uuid.UUID
	userID         string
}

// newDashboardStoreFixture seeds an app, a second app in the same team and an
// app in another team, so that scoping checks cover both boundaries.
func newDashboardStoreFixture(t *testing.T) dashboardStoreFixture {
	t.Helper()
	ctx := context.Background()
	cleanupAll(ctx, t)

	f := dashboardStoreFixture{ctx: ctx, teamID: uuid.New(), appID: uuid.New(), otherAppID: uuid.New(), otherTeamAppID: uuid.New(), userID: uuid.NewString()}
	otherTeamID := uuid.New()
	seedTeam(ctx, t, f.teamID, testTeamName)
	seedTeam(ctx, t, otherTeamID, "other team")
	seedApp(ctx, t, f.appID, f.teamID, 30)
	seedApp(ctx, t, f.otherAppID, f.teamID, 30)
	seedApp(ctx, t, f.otherTeamAppID, otherTeamID, 30)
	seedUser(ctx, t, f.userID, "dashboards@example.com")
	return f
}

func (f dashboardStoreFixture) create(t *testing.T, appID uuid.UUID, name string) Dashboard {
	t.Helper()
	dashboard, err := CreateDashboard(f.ctx, th.PgPool, appID, f.userID, DashboardDraft{Name: name})
	if err != nil {
		t.Fatalf("CreateDashboard %q: %v", name, err)
	}
	return dashboard
}

func dashboardNames(items []DashboardListItem) []string {
	names := []string{}
	for _, item := range items {
		names = append(names, item.Name)
	}
	return names
}

func TestDashboardCreateReadUpdateDelete(t *testing.T) {
	f := newDashboardStoreFixture(t)

	dashboard, err := CreateDashboard(f.ctx, th.PgPool, f.appID, f.userID, DashboardDraft{Name: "  Overview  ", Description: "Key numbers"})
	if err != nil {
		t.Fatalf("CreateDashboard: %v", err)
	}
	if dashboard.Name != "Overview" || dashboard.Description != "Key numbers" || dashboard.AppID != f.appID || dashboard.Pinned || dashboard.PinOrder != nil {
		t.Errorf("created dashboard = %+v, want a trimmed name, the description, the app and no pin", dashboard.DashboardInfo)
	}
	if dashboard.CreatedByEmail == nil || *dashboard.CreatedByEmail != "dashboards@example.com" || dashboard.CreatedBy == nil || dashboard.CreatedBy.String() != f.userID {
		t.Errorf("created by = %v %v, want the creating user and email", dashboard.CreatedBy, dashboard.CreatedByEmail)
	}
	if dashboard.Tiles == nil || len(dashboard.Tiles) != 0 {
		t.Errorf("tiles = %#v, want an empty list", dashboard.Tiles)
	}

	updated, err := UpdateDashboard(f.ctx, th.PgPool, f.appID, dashboard.ID, DashboardDraft{Name: " Renamed ", Description: ""})
	if err != nil {
		t.Fatalf("UpdateDashboard: %v", err)
	}
	if updated.Name != "Renamed" || updated.Description != "" || !updated.UpdatedAt.After(dashboard.UpdatedAt) || updated.CreatedAt != dashboard.CreatedAt {
		t.Errorf("updated dashboard = %+v, want the new name, a later updated_at and the same created_at", updated.DashboardInfo)
	}

	tile, err := CreateDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, statTile("Taps"))
	if err != nil {
		t.Fatalf("CreateDashboardTile: %v", err)
	}
	read, err := GetDashboard(f.ctx, th.PgPool, f.appID, dashboard.ID)
	if err != nil || len(read.Tiles) != 1 || read.Tiles[0].ID != tile.ID {
		t.Fatalf("GetDashboard = %+v, %v; want the dashboard with its tile", read.Tiles, err)
	}

	if err := DeleteDashboard(f.ctx, th.PgPool, f.appID, dashboard.ID); err != nil {
		t.Fatalf("DeleteDashboard: %v", err)
	}
	if _, err := GetDashboard(f.ctx, th.PgPool, f.appID, dashboard.ID); !errors.Is(err, ErrDashboardNotFound) {
		t.Errorf("GetDashboard after delete: err = %v, want ErrDashboardNotFound", err)
	}
	if _, err := GetDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, tile.ID); !errors.Is(err, ErrDashboardTileNotFound) {
		t.Errorf("GetDashboardTile after the dashboard was deleted: err = %v, want ErrDashboardTileNotFound", err)
	}
	if err := DeleteDashboard(f.ctx, th.PgPool, f.appID, dashboard.ID); !errors.Is(err, ErrDashboardNotFound) {
		t.Errorf("DeleteDashboard twice: err = %v, want ErrDashboardNotFound", err)
	}
	if _, err := UpdateDashboard(f.ctx, th.PgPool, f.appID, uuid.New(), DashboardDraft{Name: "x"}); !errors.Is(err, ErrDashboardNotFound) {
		t.Errorf("UpdateDashboard of an unknown dashboard: err = %v, want ErrDashboardNotFound", err)
	}
}

func TestGetDashboardsListsOnePageNewestFirstWithSearchAndPreview(t *testing.T) {
	f := newDashboardStoreFixture(t)
	names := []string{"Alpha", "Beta 100%", "Gamma", "Delta"}
	byName := map[string]Dashboard{}
	for _, name := range names {
		byName[name] = f.create(t, f.appID, name)
	}
	f.create(t, f.otherAppID, "Other app")

	// Tiles show the preview: the lowest y, then the lowest x.
	for _, placement := range []struct {
		name string
		x, y int
	}{{"top right", 6, 0}, {"low right", 6, 4}, {"top left", 0, 0}} {
		tile := statTile(placement.name)
		tile.Layout = &DashboardTileLayout{X: placement.x, Y: placement.y, W: 6, H: 4}
		if _, err := CreateDashboardTile(f.ctx, th.PgPool, f.appID, byName["Alpha"].ID, tile); err != nil {
			t.Fatalf("CreateDashboardTile: %v", err)
		}
	}
	// Updating a dashboard moves it to the top of the list.
	if _, err := UpdateDashboard(f.ctx, th.PgPool, f.appID, byName["Gamma"].ID, DashboardDraft{Name: "Gamma"}); err != nil {
		t.Fatalf("UpdateDashboard: %v", err)
	}

	tests := []struct {
		name           string
		search         string
		limit, offset  int
		want           []string
		next, previous bool
	}{
		{"newest first", "", 10, 0, []string{"Gamma", "Alpha", "Delta", "Beta 100%"}, false, false},
		{"first page", "", 2, 0, []string{"Gamma", "Alpha"}, true, false},
		{"last page", "", 2, 2, []string{"Delta", "Beta 100%"}, false, true},
		{"search ignores case", "ALPH", 10, 0, []string{"Alpha"}, false, false},
		{"search treats a percent sign as text", "100%", 10, 0, []string{"Beta 100%"}, false, false},
		{"search with no match", "zzz", 10, 0, []string{}, false, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, next, previous, err := GetDashboards(f.ctx, th.PgPool, f.appID, test.search, test.limit, test.offset)
			if err != nil {
				t.Fatalf("GetDashboards: %v", err)
			}
			if fmt.Sprint(dashboardNames(got)) != fmt.Sprint(test.want) || next != test.next || previous != test.previous {
				t.Errorf("got %v next=%v previous=%v, want %v next=%v previous=%v", dashboardNames(got), next, previous, test.want, test.next, test.previous)
			}
		})
	}

	listed, _, _, err := GetDashboards(f.ctx, th.PgPool, f.appID, "", 10, 0)
	if err != nil {
		t.Fatalf("GetDashboards: %v", err)
	}
	for _, item := range listed {
		switch {
		case item.Name == "Alpha" && (item.PreviewTile == nil || item.PreviewTile.Name != "top left"):
			t.Errorf("preview of Alpha = %+v, want the top left tile", item.PreviewTile)
		case item.Name != "Alpha" && item.PreviewTile != nil:
			t.Errorf("preview of %s = %+v, want nil without tiles", item.Name, item.PreviewTile)
		}
	}
}

func TestDashboardsAreScopedToTheirApp(t *testing.T) {
	f := newDashboardStoreFixture(t)
	dashboard := f.create(t, f.appID, "Private")
	tile, err := CreateDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, statTile("Taps"))
	if err != nil {
		t.Fatalf("CreateDashboardTile: %v", err)
	}
	pinned, err := SetDashboardPinned(f.ctx, th.PgPool, f.appID, dashboard.ID, true)
	if err != nil || !pinned.Pinned {
		t.Fatalf("SetDashboardPinned: %+v, %v", pinned.DashboardInfo, err)
	}

	for _, foreign := range []struct {
		name  string
		appID uuid.UUID
	}{{"app of the same team", f.otherAppID}, {"app of another team", f.otherTeamAppID}} {
		t.Run(foreign.name, func(t *testing.T) {
			dashboardCalls := map[string]func() error{
				"get": func() error { _, err := GetDashboard(f.ctx, th.PgPool, foreign.appID, dashboard.ID); return err },
				"update": func() error {
					_, err := UpdateDashboard(f.ctx, th.PgPool, foreign.appID, dashboard.ID, DashboardDraft{Name: "Taken"})
					return err
				},
				"delete": func() error { return DeleteDashboard(f.ctx, th.PgPool, foreign.appID, dashboard.ID) },
				"pin": func() error {
					_, err := SetDashboardPinned(f.ctx, th.PgPool, foreign.appID, dashboard.ID, false)
					return err
				},
				"add tile": func() error {
					_, err := CreateDashboardTile(f.ctx, th.PgPool, foreign.appID, dashboard.ID, statTile("Intruder"))
					return err
				},
				"layout": func() error {
					_, err := SetDashboardLayout(f.ctx, th.PgPool, foreign.appID, dashboard.ID, DashboardLayout{})
					return err
				},
			}
			for name, call := range dashboardCalls {
				if err := call(); !errors.Is(err, ErrDashboardNotFound) {
					t.Errorf("%s: err = %v, want ErrDashboardNotFound", name, err)
				}
			}
			tileCalls := map[string]func() error{
				"get tile": func() error {
					_, err := GetDashboardTile(f.ctx, th.PgPool, foreign.appID, dashboard.ID, tile.ID)
					return err
				},
				"update tile": func() error {
					_, err := UpdateDashboardTile(f.ctx, th.PgPool, foreign.appID, dashboard.ID, tile.ID, statTile("Taken").DashboardTileDraft)
					return err
				},
				"delete tile": func() error { return DeleteDashboardTile(f.ctx, th.PgPool, foreign.appID, dashboard.ID, tile.ID) },
			}
			for name, call := range tileCalls {
				if err := call(); !errors.Is(err, ErrDashboardTileNotFound) {
					t.Errorf("%s: err = %v, want ErrDashboardTileNotFound", name, err)
				}
			}
			if listed, _, _, err := GetDashboards(f.ctx, th.PgPool, foreign.appID, "", 10, 0); err != nil || len(listed) != 0 {
				t.Errorf("list = %v, %v; want no dashboards", dashboardNames(listed), err)
			}
			if listed, err := GetPinnedDashboards(f.ctx, th.PgPool, foreign.appID); err != nil || len(listed) != 0 {
				t.Errorf("pinned list = %v, %v; want no dashboards", dashboardNames(listed), err)
			}
		})
	}

	// The calls above must not have changed the dashboard.
	read, err := GetDashboard(f.ctx, th.PgPool, f.appID, dashboard.ID)
	if err != nil || read.Name != "Private" || !read.Pinned || len(read.Tiles) != 1 || read.Tiles[0].Name != "Taps" {
		t.Errorf("dashboard after foreign calls = %+v, %v; want it unchanged", read, err)
	}

	// A tile is found only through its own dashboard.
	other := f.create(t, f.appID, "Other")
	if _, err := GetDashboardTile(f.ctx, th.PgPool, f.appID, other.ID, tile.ID); !errors.Is(err, ErrDashboardTileNotFound) {
		t.Errorf("tile read through another dashboard: err = %v, want ErrDashboardTileNotFound", err)
	}
	if err := DeleteDashboardTile(f.ctx, th.PgPool, f.appID, other.ID, tile.ID); !errors.Is(err, ErrDashboardTileNotFound) {
		t.Errorf("tile delete through another dashboard: err = %v, want ErrDashboardTileNotFound", err)
	}
}

func TestDashboardTileUpdateDeleteAndLimit(t *testing.T) {
	f := newDashboardStoreFixture(t)
	dashboard := f.create(t, f.appID, "Tiles")

	// Tile and layout changes move the dashboard to the top of the list.
	updatedAt := dashboard.UpdatedAt
	checkMovedUp := func(change string) {
		t.Helper()
		read, err := GetDashboard(f.ctx, th.PgPool, f.appID, dashboard.ID)
		if err != nil {
			t.Fatalf("GetDashboard: %v", err)
		}
		if !read.UpdatedAt.After(updatedAt) {
			t.Errorf("dashboard updated_at after %s = %v; want a later time than %v", change, read.UpdatedAt, updatedAt)
		}
		updatedAt = read.UpdatedAt
	}

	tile, err := CreateDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, statTile("  Taps  "))
	if err != nil {
		t.Fatalf("CreateDashboardTile: %v", err)
	}
	if tile.Name != "Taps" || tile.DashboardID != dashboard.ID {
		t.Errorf("created tile = %+v, want a trimmed name on the dashboard", tile)
	}
	checkMovedUp("tile create")

	draft := DashboardTileDraft{Name: " Errors ", Description: "All errors", Spec: json.RawMessage(`{"chart_type": "stat", "calculations": [{"name": "errs", "collection": "errors", "op": "count"}]}`)}
	updated, err := UpdateDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, tile.ID, draft)
	if err != nil {
		t.Fatalf("UpdateDashboardTile: %v", err)
	}
	if updated.Name != "Errors" || updated.Description != "All errors" || updated.Spec.Calculations[0].Name != "errs" || updated.Layout != tile.Layout || !updated.UpdatedAt.After(tile.UpdatedAt) {
		t.Errorf("updated tile = %+v, want the new content, the same layout and a later updated_at", updated)
	}
	checkMovedUp("tile update")
	if _, err := UpdateDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, tile.ID, DashboardTileDraft{Name: "x", Spec: json.RawMessage(`{"chart_typ": "stat"}`)}); err == nil {
		t.Errorf("UpdateDashboardTile with a misspelled spec field: err = nil, want an error")
	}
	if read, _ := GetDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, tile.ID); read.Name != "Errors" {
		t.Errorf("tile after a rejected update = %+v, want it unchanged", read)
	}
	if _, err := UpdateDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, uuid.New(), draft); !errors.Is(err, ErrDashboardTileNotFound) {
		t.Errorf("UpdateDashboardTile of an unknown tile: err = %v, want ErrDashboardTileNotFound", err)
	}
	if _, err := SetDashboardLayout(f.ctx, th.PgPool, f.appID, dashboard.ID, DashboardLayout{Tiles: []DashboardTilePosition{{ID: tile.ID, DashboardTileLayout: tile.Layout}}}); err != nil {
		t.Fatalf("SetDashboardLayout: %v", err)
	}
	checkMovedUp("layout save")

	for i := 1; i < MaxDashboardTiles; i++ {
		if _, err := CreateDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, statTile(fmt.Sprint("Tile ", i))); err != nil {
			t.Fatalf("CreateDashboardTile %d: %v", i, err)
		}
	}
	if _, err := CreateDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, statTile("One too many")); !errors.Is(err, ErrDashboardTileLimit) {
		t.Errorf("tile %d: err = %v, want ErrDashboardTileLimit", MaxDashboardTiles+1, err)
	}
	if _, err := CreateDashboardTile(f.ctx, th.PgPool, f.appID, uuid.New(), statTile("Orphan")); !errors.Is(err, ErrDashboardNotFound) {
		t.Errorf("tile on an unknown dashboard: err = %v, want ErrDashboardNotFound", err)
	}

	checkMovedUp("tile creates")
	if err := DeleteDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, tile.ID); err != nil {
		t.Fatalf("DeleteDashboardTile: %v", err)
	}
	checkMovedUp("tile delete")
	if err := DeleteDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, tile.ID); !errors.Is(err, ErrDashboardTileNotFound) {
		t.Errorf("DeleteDashboardTile twice: err = %v, want ErrDashboardTileNotFound", err)
	}
	if _, err := CreateDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, statTile("Fits again")); err != nil {
		t.Errorf("tile after a delete freed a slot: %v", err)
	}
}

func TestPinnedDashboards(t *testing.T) {
	f := newDashboardStoreFixture(t)
	dashboards := []Dashboard{}
	for i := range MaxPinnedDashboards + 1 {
		dashboards = append(dashboards, f.create(t, f.appID, fmt.Sprint("D", i)))
	}
	foreign := f.create(t, f.otherAppID, "Foreign")

	pinnedNames := func() string {
		t.Helper()
		pinned, err := GetPinnedDashboards(f.ctx, th.PgPool, f.appID)
		if err != nil {
			t.Fatalf("GetPinnedDashboards: %v", err)
		}
		return fmt.Sprint(dashboardNames(pinned))
	}
	pin := func(dashboard Dashboard, pinned bool) (Dashboard, error) {
		return SetDashboardPinned(f.ctx, th.PgPool, f.appID, dashboard.ID, pinned)
	}

	for _, i := range []int{2, 0, 1} {
		if _, err := pin(dashboards[i], true); err != nil {
			t.Fatalf("pin D%d: %v", i, err)
		}
	}
	if got := pinnedNames(); got != "[D2 D0 D1]" {
		t.Errorf("pinned = %s, want pin order [D2 D0 D1]", got)
	}
	again, err := pin(dashboards[2], true)
	if err != nil || again.PinOrder == nil || *again.PinOrder != 0 {
		t.Errorf("pinning a pinned dashboard: pin order = %v, %v; want 0 and no error", again.PinOrder, err)
	}

	// Another app's pins neither count against the limit nor appear in the list.
	if _, err := SetDashboardPinned(f.ctx, th.PgPool, f.otherAppID, foreign.ID, true); err != nil {
		t.Fatalf("pin in another app: %v", err)
	}

	unpinned, err := pin(dashboards[0], false)
	if err != nil || unpinned.Pinned || unpinned.PinOrder != nil {
		t.Errorf("unpin: %+v, %v; want a dashboard without a pin", unpinned.DashboardInfo, err)
	}
	if _, err := pin(dashboards[0], false); err != nil {
		t.Errorf("unpinning an unpinned dashboard: %v", err)
	}
	if got := pinnedNames(); got != "[D2 D1]" {
		t.Errorf("pinned after unpin = %s, want [D2 D1]", got)
	}

	for i := 3; i < MaxPinnedDashboards+1; i++ {
		if _, err := pin(dashboards[i], true); err != nil {
			t.Fatalf("pin D%d: %v", i, err)
		}
	}
	if _, err := pin(dashboards[0], true); !errors.Is(err, ErrPinnedDashboardsFull) {
		t.Errorf("pin beyond the limit: err = %v, want ErrPinnedDashboardsFull", err)
	}
	if _, err := pin(dashboards[1], true); err != nil {
		t.Errorf("pinning a pinned dashboard when full: %v", err)
	}
	if _, err := pin(Dashboard{DashboardInfo: DashboardInfo{ID: uuid.New()}}, true); !errors.Is(err, ErrDashboardNotFound) {
		t.Errorf("pin an unknown dashboard: err = %v, want ErrDashboardNotFound", err)
	}
}

func TestReorderPinnedDashboards(t *testing.T) {
	f := newDashboardStoreFixture(t)
	ids := []uuid.UUID{}
	for _, name := range []string{"A", "B", "C"} {
		dashboard := f.create(t, f.appID, name)
		if _, err := SetDashboardPinned(f.ctx, th.PgPool, f.appID, dashboard.ID, true); err != nil {
			t.Fatalf("pin %s: %v", name, err)
		}
		ids = append(ids, dashboard.ID)
	}
	unpinned := f.create(t, f.appID, "Unpinned")
	foreign := f.create(t, f.otherAppID, "Foreign")

	reordered, err := ReorderPinnedDashboards(f.ctx, th.PgPool, f.appID, []uuid.UUID{ids[2], ids[0], ids[1]})
	if err != nil {
		t.Fatalf("ReorderPinnedDashboards: %v", err)
	}
	if got := dashboardNames(reordered); fmt.Sprint(got) != "[C A B]" {
		t.Errorf("reordered = %v, want [C A B]", got)
	}
	for i, item := range reordered {
		if item.PinOrder == nil || *item.PinOrder != i {
			t.Errorf("pin order of %s = %v, want %d", item.Name, item.PinOrder, i)
		}
	}
	next := f.create(t, f.appID, "D")
	if pinned, err := SetDashboardPinned(f.ctx, th.PgPool, f.appID, next.ID, true); err != nil || *pinned.PinOrder != 3 {
		t.Errorf("pin after a reorder: %+v, %v; want pin order 3", pinned.PinOrder, err)
	}

	stale := map[string][]uuid.UUID{
		"a dashboard is missing":           {ids[0], ids[1]},
		"a dashboard repeats":              {ids[0], ids[1], ids[2], ids[2]},
		"a dashboard is not pinned":        {ids[0], ids[1], ids[2], unpinned.ID},
		"a dashboard belongs to other app": {ids[0], ids[1], foreign.ID},
	}
	for name, order := range stale {
		if _, err := ReorderPinnedDashboards(f.ctx, th.PgPool, f.appID, order); !errors.Is(err, ErrPinnedDashboardsChanged) {
			t.Errorf("%s: err = %v, want ErrPinnedDashboardsChanged", name, err)
		}
	}
	pinned, _ := GetPinnedDashboards(f.ctx, th.PgPool, f.appID)
	if got := dashboardNames(pinned); fmt.Sprint(got) != "[C A B D]" {
		t.Errorf("pinned after rejected reorders = %v, want [C A B D]", got)
	}
}

func TestDashboardLayoutIsAllOrNothing(t *testing.T) {
	f := newDashboardStoreFixture(t)
	dashboard := f.create(t, f.appID, "Grid")
	other := f.create(t, f.appID, "Other grid")
	tile, _ := CreateDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, statTile("A"))
	otherTile, _ := CreateDashboardTile(f.ctx, th.PgPool, f.appID, other.ID, statTile("B"))
	moved := DashboardTileLayout{X: 4, Y: 0, W: 8, H: 5}

	bad := map[string][]DashboardTilePosition{
		"a repeated tile":         {{ID: tile.ID, DashboardTileLayout: moved}, {ID: tile.ID, DashboardTileLayout: moved}},
		"a tile of the dashboard": {{ID: otherTile.ID, DashboardTileLayout: moved}},
		"an extra tile":           {{ID: tile.ID, DashboardTileLayout: moved}, {ID: otherTile.ID, DashboardTileLayout: moved}},
		"a missing tile":          {},
	}
	for name, positions := range bad {
		if _, err := SetDashboardLayout(f.ctx, th.PgPool, f.appID, dashboard.ID, DashboardLayout{Tiles: positions}); !errors.Is(err, ErrDashboardLayoutTiles) {
			t.Errorf("%s: err = %v, want ErrDashboardLayoutTiles", name, err)
		}
	}
	for _, check := range []struct {
		dashboard Dashboard
		tile      DashboardTile
	}{{dashboard, tile}, {other, otherTile}} {
		if read, _ := GetDashboardTile(f.ctx, th.PgPool, f.appID, check.dashboard.ID, check.tile.ID); read.Layout != check.tile.Layout {
			t.Errorf("layout of %s = %v after rejected layouts, want %v", read.Name, read.Layout, check.tile.Layout)
		}
	}

	saved, err := SetDashboardLayout(f.ctx, th.PgPool, f.appID, dashboard.ID, DashboardLayout{Tiles: []DashboardTilePosition{{ID: tile.ID, DashboardTileLayout: moved}}})
	if err != nil || saved.Tiles[0].Layout != moved {
		t.Errorf("saved layout = %+v, %v; want %v", saved.Tiles, err, moved)
	}
}

// New tiles follow existing tiles unless a layout is provided. A layout must
// place each tile exactly once, and every tile must meet the minimum size.
// Each tile moves up until it touches a tile above it or the top row,
// including after a tile is deleted.
func TestDashboardTilesAndLayout(t *testing.T) {
	f := newDashboardStoreFixture(t)
	dashboard := f.create(t, f.appID, "Overview")
	tile := statTile("Clicks")
	first, err := CreateDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, tile)
	if err != nil {
		t.Fatalf("CreateDashboardTile: %v", err)
	}
	second, err := CreateDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, tile)
	if err != nil {
		t.Fatalf("CreateDashboardTile: %v", err)
	}
	if second.Spec.ChartType != "stat" || second.Spec.Calculations[0].Name != "taps" {
		t.Errorf("second tile spec = %+v, want the saved spec", second.Spec)
	}
	if want := (DashboardTileLayout{X: 0, Y: 4, W: 6, H: 4}); second.Layout != want {
		t.Errorf("second tile layout = %v, want %v", second.Layout, want)
	}
	placed := tile
	placed.Layout = &DashboardTileLayout{X: 6, Y: 4, W: 6, H: 4}
	third, err := CreateDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, placed)
	if err != nil {
		t.Fatalf("CreateDashboardTile: %v", err)
	}
	if want := (DashboardTileLayout{X: 6, Y: 0, W: 6, H: 4}); third.Layout != want {
		t.Errorf("third tile layout = %v, want %v moved up to the top row", third.Layout, want)
	}
	placed.Layout = &DashboardTileLayout{X: 4, Y: 4, W: 4, H: 4}
	if _, err := CreateDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, placed); !errors.Is(err, ErrDashboardTileOverlap) {
		t.Errorf("tile over another tile: err = %v; want ErrDashboardTileOverlap", err)
	}

	updated, err := SetDashboardLayout(f.ctx, th.PgPool, f.appID, dashboard.ID, DashboardLayout{Tiles: []DashboardTilePosition{
		{ID: first.ID, DashboardTileLayout: DashboardTileLayout{X: 6, Y: 3, W: 6, H: 3}},
		{ID: second.ID, DashboardTileLayout: DashboardTileLayout{X: 0, Y: 0, W: 6, H: 3}},
		{ID: third.ID, DashboardTileLayout: DashboardTileLayout{X: 0, Y: 6, W: 6, H: 3}},
	}})
	if err != nil {
		t.Fatalf("SetDashboardLayout: %v", err)
	}
	if updated.Tiles[0].ID != second.ID || updated.Tiles[1].Layout.X != 6 {
		t.Errorf("tiles = %+v, want the tile at y 0 first and the other at x 6", updated.Tiles)
	}

	placed.Layout = &DashboardTileLayout{X: 0, Y: 190, W: 12, H: 10}
	wide, err := CreateDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, placed)
	if err != nil {
		t.Fatalf("CreateDashboardTile: %v", err)
	}
	if wide.Layout.Y != 6 {
		t.Errorf("tile placed at the last rows: y = %d, want 6 below the tiles above", wide.Layout.Y)
	}
	below, err := CreateDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, tile)
	if err != nil {
		t.Fatalf("CreateDashboardTile below the tile placed at the last rows: %v", err)
	}
	if err := DeleteDashboardTile(f.ctx, th.PgPool, f.appID, dashboard.ID, third.ID); err != nil {
		t.Fatalf("DeleteDashboardTile: %v", err)
	}
	got, err := GetDashboard(f.ctx, th.PgPool, f.appID, dashboard.ID)
	if err != nil {
		t.Fatalf("GetDashboard: %v", err)
	}
	ys := map[uuid.UUID]int{}
	for _, tile := range got.Tiles {
		ys[tile.ID] = tile.Layout.Y
	}
	if ys[wide.ID] != 3 || ys[below.ID] != 13 {
		t.Errorf("after deleting a tile: wide y = %d, below y = %d, want 3 and 13 moved up into its rows", ys[wide.ID], ys[below.ID])
	}
}
