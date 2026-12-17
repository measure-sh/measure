//go:build integration

package handlers

import (
	"backend/libs/dynamicquery"
	"backend/libs/measure"
	"backend/testinfra"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const (
	dashboardRange = "from=2024-01-01T00:00:00Z&to=2024-01-02T00:00:00Z&timezone=UTC"
	statSpec       = `{"chart_type":"stat","controls":["version_name"],"calculations":[{"name":"total","collection":"events","op":"count"}]}`
)

type dashboardFixture struct {
	teamID, appID, siblingAppID, foreignAppID uuid.UUID
	// userIDs holds one user for each team role. The "outsider" user owns
	// another team and has no role in the team of appID.
	userIDs map[string]string
}

func seedDashboardFixture(ctx context.Context, t *testing.T) dashboardFixture {
	t.Helper()
	f := dashboardFixture{teamID: uuid.New(), appID: uuid.New(), siblingAppID: uuid.New(), foreignAppID: uuid.New(), userIDs: map[string]string{}}
	seedTeam(ctx, t, f.teamID, testTeamName)
	for _, role := range []string{"owner", "admin", "developer", "viewer"} {
		userID := uuid.NewString()
		seedUser(ctx, t, userID, role+"-dashboard@test.com")
		seedTeamMembership(ctx, t, f.teamID, userID, role)
		f.userIDs[role] = userID
	}
	seedApp(ctx, t, f.appID, f.teamID, 30)
	seedApp(ctx, t, f.siblingAppID, f.teamID, 30)
	outsiderID, foreignTeamID := seedTeamAndMemberWithRole(t, ctx, "owner")
	seedApp(ctx, t, f.foreignAppID, foreignTeamID, 30)
	f.userIDs["outsider"] = outsiderID
	return f
}

func seedDashboard(ctx context.Context, t *testing.T, appID uuid.UUID, userID, name string) measure.Dashboard {
	t.Helper()
	dashboard, err := measure.CreateDashboard(ctx, th.PgPool, appID, userID, measure.DashboardDraft{Name: name})
	if err != nil {
		t.Fatalf("seed dashboard: %v", err)
	}
	return dashboard
}

func seedDashboardWithTile(ctx context.Context, t *testing.T, appID uuid.UUID, userID, name string) (measure.Dashboard, measure.DashboardTile) {
	t.Helper()
	dashboard := seedDashboard(ctx, t, appID, userID, name)
	return dashboard, seedTile(ctx, t, appID, dashboard.ID, name+" tile")
}

func seedTile(ctx context.Context, t *testing.T, appID, dashboardID uuid.UUID, name string) measure.DashboardTile {
	t.Helper()
	tile, err := measure.CreateDashboardTile(ctx, th.PgPool, appID, dashboardID, measure.NewDashboardTile{
		DashboardTileDraft: measure.DashboardTileDraft{Name: name, Spec: json.RawMessage(statSpec)},
	})
	if err != nil {
		t.Fatalf("seed tile: %v", err)
	}
	return tile
}

func serveDashboard(handler gin.HandlerFunc, method, target, body, userID string, params gin.Params) *httptest.ResponseRecorder {
	c, w := newTestGinContext(method, target, strings.NewReader(body))
	c.Set("userId", userID)
	c.Params = params
	handler(c)
	return w
}

// dashboardEndpoint describes one route. The placeholders {app}, {dashboard}
// and {tile} in path, query and body are replaced with the ids of a request.
type dashboardEndpoint struct {
	name    string
	handler gin.HandlerFunc
	method  string
	path    string
	query   string
	body    string
	write   bool
	want    int
}

type dashboardIDs struct{ app, dashboard, tile string }

func (e dashboardEndpoint) serveQuery(userID string, ids dashboardIDs, query string) *httptest.ResponseRecorder {
	fill := strings.NewReplacer("{app}", ids.app, "{dashboard}", ids.dashboard, "{tile}", ids.tile).Replace
	params := gin.Params{{Key: "id", Value: ids.app}}
	if strings.Contains(e.path, "{dashboard}") {
		params = append(params, gin.Param{Key: "dashboardId", Value: ids.dashboard})
	}
	if strings.Contains(e.path, "{tile}") {
		params = append(params, gin.Param{Key: "tileId", Value: ids.tile})
	}
	return serveDashboard(e.handler, e.method, fill("/apps/{app}"+e.path+"?"+query), fill(e.body), userID, params)
}

func (e dashboardEndpoint) serve(userID string, ids dashboardIDs) *httptest.ResponseRecorder {
	return e.serveQuery(userID, ids, e.query)
}

func (e dashboardEndpoint) hasTile() bool { return strings.Contains(e.path, "{tile}") }

func (e dashboardEndpoint) hasDashboard() bool { return strings.Contains(e.path, "{dashboard}") }

func dashboardEndpoints() []dashboardEndpoint {
	const tileBody = `{"name":"Total","spec":` + statSpec + `}`
	const tilePath = "/dashboards/{dashboard}/tiles/{tile}"
	return []dashboardEndpoint{
		{name: "list", handler: h.GetDashboards, method: "GET", path: "/dashboards", want: 200},
		{name: "create", handler: h.CreateDashboard, method: "POST", path: "/dashboards", body: `{"name":"New"}`, write: true, want: 201},
		{name: "get pinned", handler: h.GetPinnedDashboards, method: "GET", path: "/dashboards/pinned", want: 200},
		{name: "reorder pinned", handler: h.ReorderPinnedDashboards, method: "PUT", path: "/dashboards/pinned", body: `{"dashboard_ids":[]}`, write: true, want: 200},
		{name: "preview", handler: h.PreviewDashboardQuery, method: "POST", path: "/dashboards/query", query: dashboardRange, body: `{"spec":` + statSpec + `}`, want: 200},
		{name: "collections", handler: h.GetDashboardCollections, method: "GET", path: "/dashboards/collections", want: 200},
		{name: "fields", handler: h.GetDashboardFields, method: "GET", path: "/dashboards/fields", query: "collection=events", want: 200},
		{name: "field values", handler: h.GetDashboardFieldValues, method: "GET", path: "/dashboards/fields/values", query: "collection=errors&field=error_type", want: 200},
		{name: "get", handler: h.GetDashboard, method: "GET", path: "/dashboards/{dashboard}", want: 200},
		{name: "update", handler: h.UpdateDashboard, method: "PATCH", path: "/dashboards/{dashboard}", body: `{"name":"Renamed"}`, write: true, want: 200},
		{name: "delete", handler: h.DeleteDashboard, method: "DELETE", path: "/dashboards/{dashboard}", write: true, want: 200},
		{name: "pin", handler: h.PinDashboard, method: "PUT", path: "/dashboards/{dashboard}/pin", write: true, want: 200},
		{name: "unpin", handler: h.UnpinDashboard, method: "DELETE", path: "/dashboards/{dashboard}/pin", write: true, want: 200},
		{name: "set layout", handler: h.SetDashboardLayout, method: "PUT", path: "/dashboards/{dashboard}/layout", body: `{"tiles":[{"id":"{tile}","x":0,"y":0,"w":6,"h":4}]}`, write: true, want: 200},
		{name: "create tile", handler: h.CreateDashboardTile, method: "POST", path: "/dashboards/{dashboard}/tiles", body: tileBody, write: true, want: 201},
		{name: "update tile", handler: h.UpdateDashboardTile, method: "PATCH", path: tilePath, body: tileBody, write: true, want: 200},
		{name: "delete tile", handler: h.DeleteDashboardTile, method: "DELETE", path: tilePath, write: true, want: 200},
		{name: "tile data", handler: h.GetDashboardTileData, method: "GET", path: tilePath + "/data", query: dashboardRange, want: 200},
	}
}

func dashboardEndpointByName(t *testing.T, name string) dashboardEndpoint {
	t.Helper()
	for _, endpoint := range dashboardEndpoints() {
		if endpoint.name == name {
			return endpoint
		}
	}
	t.Fatalf("no endpoint %q", name)
	return dashboardEndpoint{}
}

func expectErrorContaining(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantError string) {
	t.Helper()
	expectStatus(t, w, wantStatus)
	if got, _ := decodeBody[map[string]any](t, w)["error"].(string); !strings.Contains(got, wantError) {
		t.Fatalf("error = %q, want it to contain %q", got, wantError)
	}
}

func expectKeys(t *testing.T, w *httptest.ResponseRecorder, keys ...string) map[string]any {
	t.Helper()
	body := decodeBody[map[string]any](t, w)
	got := make([]string, 0, len(body))
	for key := range body {
		got = append(got, key)
	}
	slices.Sort(got)
	slices.Sort(keys)
	if !slices.Equal(got, keys) {
		t.Fatalf("response keys = %v, want %v", got, keys)
	}
	return body
}

var dashboardInfoKeys = []string{"id", "app_id", "name", "description", "pinned", "pin_order", "created_by", "created_by_email", "created_at", "updated_at"}

func TestDashboardEndpointsAuthorization(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)
	f := seedDashboardFixture(ctx, t)

	for _, endpoint := range dashboardEndpoints() {
		for _, role := range []string{"owner", "admin", "developer", "viewer", "outsider"} {
			t.Run(endpoint.name+" as "+role, func(t *testing.T) {
				// Each request gets a new dashboard because an earlier request can
				// change or delete it.
				ids := dashboardIDs{app: f.appID.String()}
				if endpoint.hasDashboard() {
					dashboard, tile := seedDashboardWithTile(ctx, t, f.appID, f.userIDs["owner"], "Release health")
					ids = dashboardIDs{f.appID.String(), dashboard.ID.String(), tile.ID.String()}
				}
				w := endpoint.serve(f.userIDs[role], ids)
				if role == "outsider" || (endpoint.write && role == "viewer") {
					expectError(t, w, http.StatusForbidden, "you are not authorized to access this app")
					return
				}
				expectStatus(t, w, endpoint.want)
			})
		}
	}

	t.Run("outsider's own app is denied to the team's owner", func(t *testing.T) {
		w := dashboardEndpointByName(t, "list").serve(f.userIDs["owner"], dashboardIDs{app: f.foreignAppID.String()})
		expectError(t, w, http.StatusForbidden, "you are not authorized to access this app")
	})

	t.Run("app without a team is rejected", func(t *testing.T) {
		w := dashboardEndpointByName(t, "list").serve(f.userIDs["owner"], dashboardIDs{app: uuid.NewString()})
		expectStatus(t, w, http.StatusBadRequest)
	})

	for role, want := range map[string]bool{"owner": true, "admin": true, "developer": true, "viewer": false} {
		t.Run("can_change_dashboards as "+role, func(t *testing.T) {
			c, w := newGetAuthzRolesContext(f.userIDs[role], f.teamID)
			h.GetAuthzRoles(c)
			expectStatus(t, w, http.StatusOK)
			wantJSON(t, w, "can_change_dashboards", want)
		})
	}
}

func TestDashboardEndpointsRejectInvalidIDs(t *testing.T) {
	valid := uuid.NewString()
	for _, endpoint := range dashboardEndpoints() {
		t.Run(endpoint.name, func(t *testing.T) {
			cases := []struct {
				ids       dashboardIDs
				wantError string
				applies   bool
			}{
				{dashboardIDs{"nope", valid, valid}, "app id invalid or missing", true},
				{dashboardIDs{valid, "nope", valid}, "dashboard id invalid or missing", endpoint.hasDashboard()},
				{dashboardIDs{valid, valid, "nope"}, "tile id invalid or missing", endpoint.hasTile()},
			}
			for _, tc := range cases {
				if tc.applies {
					expectError(t, endpoint.serve(uuid.NewString(), tc.ids), http.StatusBadRequest, tc.wantError)
				}
			}
		})
	}
}

func TestDashboardEndpointsNotFound(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)
	f := seedDashboardFixture(ctx, t)
	owner := f.userIDs["owner"]
	own, ownTile := seedDashboardWithTile(ctx, t, f.appID, owner, "Own")
	siblings, siblingsTile := seedDashboardWithTile(ctx, t, f.siblingAppID, owner, "Sibling")
	_, otherTile := seedDashboardWithTile(ctx, t, f.appID, owner, "Other")
	app := f.appID.String()
	unknown := uuid.NewString()

	for _, endpoint := range dashboardEndpoints() {
		if !endpoint.hasDashboard() {
			continue
		}
		dashboardError := "Dashboard not found"
		if endpoint.hasTile() {
			dashboardError = "Tile not found"
		}
		t.Run(endpoint.name, func(t *testing.T) {
			cases := []struct {
				name      string
				ids       dashboardIDs
				wantError string
				applies   bool
			}{
				{"unknown dashboard", dashboardIDs{app, unknown, ownTile.ID.String()}, dashboardError, true},
				{"dashboard of another app", dashboardIDs{app, siblings.ID.String(), siblingsTile.ID.String()}, dashboardError, true},
				{"unknown tile", dashboardIDs{app, own.ID.String(), unknown}, "Tile not found", endpoint.hasTile()},
				{"tile of another dashboard", dashboardIDs{app, own.ID.String(), otherTile.ID.String()}, "Tile not found", endpoint.hasTile()},
			}
			for _, tc := range cases {
				if tc.applies {
					expectError(t, endpoint.serve(owner, tc.ids), http.StatusNotFound, tc.wantError)
				}
			}
		})
	}
}

func TestDashboardLifecycle(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)
	f := seedDashboardFixture(ctx, t)
	owner := f.userIDs["owner"]
	app := f.appID.String()
	endpoint := func(name string) dashboardEndpoint { return dashboardEndpointByName(t, name) }

	create := endpoint("create")
	create.body = `{"name":"  Release health  ","description":"  Crashes and launches  "}`
	w := create.serve(owner, dashboardIDs{app: app})
	expectStatus(t, w, http.StatusCreated)
	created := expectKeys(t, w, append(dashboardInfoKeys, "tiles")...)
	if created["name"] != "Release health" || created["description"] != "Crashes and launches" || created["app_id"] != app {
		t.Fatalf("created dashboard = %v", created)
	}
	if created["created_by"] != owner || created["created_by_email"] != "owner-dashboard@test.com" {
		t.Fatalf("created_by = %v, created_by_email = %v, want the creating user", created["created_by"], created["created_by_email"])
	}
	if created["pinned"] != false || created["pin_order"] != nil {
		t.Fatalf("pinned = %v, pin_order = %v, want an unpinned dashboard", created["pinned"], created["pin_order"])
	}
	if tiles, ok := created["tiles"].([]any); !ok || len(tiles) != 0 {
		t.Fatalf("tiles = %v, want an empty list", created["tiles"])
	}
	ids := dashboardIDs{app: app, dashboard: created["id"].(string)}

	t.Run("adds tiles below each other and returns the tile shape", func(t *testing.T) {
		var positions []measure.DashboardTileLayout
		for range 2 {
			w := endpoint("create tile").serve(owner, ids)
			expectStatus(t, w, http.StatusCreated)
			tile := expectKeys(t, w, "id", "dashboard_id", "name", "description", "spec", "layout", "updated_at")
			if tile["dashboard_id"] != ids.dashboard || tile["name"] != "Total" {
				t.Fatalf("tile = %v", tile)
			}
			positions = append(positions, decodeBody[measure.DashboardTile](t, w).Layout)
			ids.tile = tile["id"].(string)
		}
		if want := []measure.DashboardTileLayout{{X: 0, Y: 0, W: 6, H: 4}, {X: 0, Y: 4, W: 6, H: 4}}; !slices.Equal(positions, want) {
			t.Fatalf("layouts = %v, want %v", positions, want)
		}
	})

	t.Run("updates a tile and keeps its position", func(t *testing.T) {
		update := endpoint("update tile")
		update.body = `{"name":"  Events  ","description":"  All events  ","spec":` + statSpec + `}`
		w := update.serve(owner, ids)
		expectStatus(t, w, http.StatusOK)
		tile := decodeBody[measure.DashboardTile](t, w)
		if tile.Name != "Events" || tile.Description != "All events" || tile.Layout != (measure.DashboardTileLayout{X: 0, Y: 4, W: 6, H: 4}) {
			t.Fatalf("tile = %+v", tile)
		}
	})

	t.Run("sets the layout of every tile", func(t *testing.T) {
		dashboard := decodeBody[measure.Dashboard](t, endpoint("get").serve(owner, ids))
		layout := measure.DashboardLayout{}
		for i, tile := range dashboard.Tiles {
			layout.Tiles = append(layout.Tiles, measure.DashboardTilePosition{ID: tile.ID, DashboardTileLayout: measure.DashboardTileLayout{X: 6 * i, Y: 0, W: 6, H: 5}})
		}
		set := endpoint("set layout")
		set.body = string(must(json.Marshal(layout)))
		w := set.serve(owner, ids)
		expectStatus(t, w, http.StatusOK)
		expectKeys(t, w, append(dashboardInfoKeys, "tiles")...)
		for i, tile := range decodeBody[measure.Dashboard](t, w).Tiles {
			if want := layout.Tiles[i].DashboardTileLayout; tile.Layout != want {
				t.Fatalf("tile %d layout = %+v, want %+v", i, tile.Layout, want)
			}
		}
	})

	t.Run("updates the dashboard", func(t *testing.T) {
		w := endpoint("update").serve(owner, ids)
		expectStatus(t, w, http.StatusOK)
		got := expectKeys(t, w, append(dashboardInfoKeys, "tiles")...)
		if got["name"] != "Renamed" || got["description"] != "" || len(got["tiles"].([]any)) != 2 {
			t.Fatalf("dashboard = %v, want the new name, an empty description and both tiles", got)
		}
	})

	t.Run("pins, reorders and unpins dashboards", func(t *testing.T) {
		other := seedDashboard(ctx, t, f.appID, owner, "Other")
		otherIDs := dashboardIDs{app: app, dashboard: other.ID.String()}
		pinnedNames := func() []string {
			w := endpoint("get pinned").serve(owner, ids)
			expectStatus(t, w, http.StatusOK)
			var names []string
			for _, item := range decodeBody[struct {
				Results []measure.DashboardListItem `json:"results"`
			}](t, w).Results {
				names = append(names, item.Name)
			}
			return names
		}

		for _, pinIDs := range []dashboardIDs{ids, otherIDs} {
			w := endpoint("pin").serve(owner, pinIDs)
			expectStatus(t, w, http.StatusOK)
			got := expectKeys(t, w, append(dashboardInfoKeys, "tiles")...)
			if got["pinned"] != true || got["pin_order"] == nil {
				t.Fatalf("pinned = %v, pin_order = %v, want a pinned dashboard", got["pinned"], got["pin_order"])
			}
		}
		reorder := endpoint("reorder pinned")
		reorder.body = fmt.Sprintf(`{"dashboard_ids":[%q,%q]}`, other.ID, ids.dashboard)
		w := reorder.serve(owner, ids)
		expectStatus(t, w, http.StatusOK)
		expectKeys(t, w, "results")
		if got := pinnedNames(); !slices.Equal(got, []string{"Other", "Renamed"}) {
			t.Fatalf("pinned after reorder = %v, want Other then Renamed", got)
		}

		for range 2 {
			w = endpoint("unpin").serve(owner, ids)
			expectStatus(t, w, http.StatusOK)
			if got := decodeBody[measure.Dashboard](t, w); got.Pinned || got.PinOrder != nil {
				t.Fatalf("pinned = %v, pin_order = %v, want an unpinned dashboard", got.Pinned, got.PinOrder)
			}
		}
		if got := pinnedNames(); !slices.Equal(got, []string{"Other"}) {
			t.Fatalf("pinned after unpin = %v, want Other", got)
		}
	})

	t.Run("deletes a tile", func(t *testing.T) {
		w := endpoint("delete tile").serve(owner, ids)
		expectStatus(t, w, http.StatusOK)
		wantJSON(t, w, "ok", "done")
		expectError(t, endpoint("tile data").serve(owner, ids), http.StatusNotFound, "Tile not found")
	})

	t.Run("deletes the dashboard with its tiles", func(t *testing.T) {
		w := endpoint("delete").serve(owner, ids)
		expectStatus(t, w, http.StatusOK)
		wantJSON(t, w, "ok", "done")
		expectError(t, endpoint("get").serve(owner, ids), http.StatusNotFound, "Dashboard not found")
		var tiles int
		if err := th.PgPool.QueryRow(ctx, `select count(*) from measure.dashboard_tiles where dashboard_id = $1`, ids.dashboard).Scan(&tiles); err != nil || tiles != 0 {
			t.Fatalf("tiles left = %d, err = %v, want 0", tiles, err)
		}
	})
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func TestDashboardBodies(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)
	f := seedDashboardFixture(ctx, t)
	owner := f.userIDs["owner"]
	dashboard, tile := seedDashboardWithTile(ctx, t, f.appID, owner, "Release health")
	ids := dashboardIDs{f.appID.String(), dashboard.ID.String(), tile.ID.String()}

	const payload = "invalid request payload"
	tileWithSpec := func(spec string) string { return `{"name":"Total","spec":` + spec + `}` }
	layoutWith := func(position string) string {
		return fmt.Sprintf(`{"tiles":[{"id":%q,%s}]}`, tile.ID, position)
	}
	manyTiles := make([]string, measure.MaxDashboardTiles+1)
	for i := range manyTiles {
		manyTiles[i] = fmt.Sprintf(`{"id":%q,"x":0,"y":0,"w":6,"h":4}`, uuid.NewString())
	}

	badDashboard := []struct{ name, body, wantError string }{
		{"malformed json", `{"name":`, payload},
		{"blank name", `{"name":"   "}`, "dashboard name is required"},
		{"name too long", `{"name":"` + strings.Repeat("é", 257) + `"}`, "dashboard name must be at most 256 characters"},
		{"description too long", `{"name":"Stability","description":"` + strings.Repeat("é", 257) + `"}`, "dashboard description must be at most 256 characters"},
	}
	for _, name := range []string{"create", "update"} {
		for _, tc := range badDashboard {
			t.Run(name+" rejects "+tc.name, func(t *testing.T) {
				endpoint := dashboardEndpointByName(t, name)
				endpoint.body = tc.body
				expectError(t, endpoint.serve(owner, ids), http.StatusBadRequest, tc.wantError)
			})
		}
	}

	badTile := []struct{ name, body, wantError string }{
		{"malformed json", `{"name":`, payload},
		{"blank name", `{"name":"  ","spec":` + statSpec + `}`, "tile name is required"},
		{"name too long", `{"name":"` + strings.Repeat("é", 257) + `","spec":` + statSpec + `}`, "tile name must be at most 256 characters"},
		{"description over 256 characters", `{"name":"Total","description":"` + strings.Repeat("é", 257) + `","spec":` + statSpec + `}`, "tile description must be at most 256 characters"},
		{"missing spec", `{"name":"Total"}`, "spec is empty; give the spec of the tile as JSON"},
		{"spec that is not an object", tileWithSpec(`"stat"`), "spec is not valid JSON"},
		{"misspelled spec field", tileWithSpec(`{"chart_typ":"stat"}`), `spec has an unknown field "chart_typ"`},
		{"unknown collection", tileWithSpec(`{"chart_type":"stat","calculations":[{"name":"total","collection":"nope","op":"count"}]}`), `unknown collection "nope"; use one of`},
	}
	for _, name := range []string{"create tile", "update tile"} {
		for _, tc := range badTile {
			t.Run(name+" rejects "+tc.name, func(t *testing.T) {
				endpoint := dashboardEndpointByName(t, name)
				endpoint.body = tc.body
				expectErrorContaining(t, endpoint.serve(owner, ids), http.StatusBadRequest, tc.wantError)
			})
		}
	}

	for _, tc := range []struct{ name, layout, wantError string }{
		{"x past the grid", `{"x":12,"y":0,"w":6,"h":4}`, "tile x must be between 0 and 11"},
		{"tile past the right edge", `{"x":8,"y":0,"w":6,"h":4}`, "tile width must be between 4 and 12 and end inside the grid"},
		{"negative y", `{"x":0,"y":-1,"w":6,"h":4}`, "tile y cannot be negative"},
	} {
		t.Run("create tile rejects "+tc.name, func(t *testing.T) {
			endpoint := dashboardEndpointByName(t, "create tile")
			endpoint.body = `{"name":"Total","spec":` + statSpec + `,"layout":` + tc.layout + `}`
			expectError(t, endpoint.serve(owner, ids), http.StatusBadRequest, tc.wantError)
		})
	}

	for _, tc := range []struct {
		name, body, wantError string
		wantStatus            int
	}{
		{"malformed json", `{"tiles":`, payload, 400},
		{"position outside the grid", layoutWith(`"x":0,"y":0,"w":6,"h":2`), "tile height must be between 3 and 20", 400},
		{"more tiles than a dashboard can have", `{"tiles":[` + strings.Join(manyTiles, ",") + `]}`, "a dashboard can have at most 10 tiles", 400},
		{"unknown tile", fmt.Sprintf(`{"tiles":[{"id":%q,"x":0,"y":0,"w":6,"h":4}]}`, uuid.NewString()), "Dashboard tiles have changed, please arrange the tiles again", 409},
	} {
		t.Run("set layout rejects "+tc.name, func(t *testing.T) {
			endpoint := dashboardEndpointByName(t, "set layout")
			endpoint.body = tc.body
			expectError(t, endpoint.serve(owner, ids), tc.wantStatus, tc.wantError)
		})
	}

	for _, tc := range []struct {
		name, body, wantError string
		wantStatus            int
	}{
		{"missing list", `{}`, payload, 400},
		{"dashboard that is not pinned", fmt.Sprintf(`{"dashboard_ids":[%q]}`, dashboard.ID), "Pinned dashboards have changed, refresh the page to see the latest pins", 409},
	} {
		t.Run("reorder pinned rejects "+tc.name, func(t *testing.T) {
			endpoint := dashboardEndpointByName(t, "reorder pinned")
			endpoint.body = tc.body
			expectError(t, endpoint.serve(owner, ids), tc.wantStatus, tc.wantError)
		})
	}
}

func TestGetDashboards(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)
	f := seedDashboardFixture(ctx, t)
	owner := f.userIDs["owner"]
	list := dashboardEndpointByName(t, "list")
	ids := dashboardIDs{app: f.appID.String()}

	names := []string{"Alpha", "Beta", "Release 100%", "release notes"}
	var dashboards []measure.Dashboard
	for _, name := range names {
		dashboards = append(dashboards, seedDashboard(ctx, t, f.appID, owner, name))
	}
	// "Alpha" is updated last, so it comes first.
	if _, err := measure.UpdateDashboard(ctx, th.PgPool, f.appID, dashboards[0].ID, measure.DashboardDraft{Name: "Alpha"}); err != nil {
		t.Fatal(err)
	}
	seedDashboardWithTile(ctx, t, f.siblingAppID, owner, "Sibling")
	top := seedDashboard(ctx, t, f.appID, owner, "Zeta")
	var topTile measure.DashboardTile
	for _, position := range []measure.DashboardTileLayout{{X: 6, Y: 0, W: 6, H: 4}, {X: 0, Y: 0, W: 6, H: 4}, {X: 0, Y: 4, W: 6, H: 4}} {
		tile := seedTile(ctx, t, f.appID, top.ID, "Tile")
		if _, err := th.PgPool.Exec(ctx, `update measure.dashboard_tiles set layout = $1 where id = $2`, string(must(json.Marshal(position))), tile.ID); err != nil {
			t.Fatal(err)
		}
		if position.X == 0 && position.Y == 0 {
			topTile = tile
		}
	}
	if _, err := th.PgPool.Exec(ctx, `update measure.dashboards set updated_at = now() - interval '1 day' where id = $1`, top.ID); err != nil {
		t.Fatal(err)
	}

	type page struct {
		Results []measure.DashboardListItem `json:"results"`
		Meta    struct{ Next, Previous bool }
	}
	get := func(query string) page {
		w := list.serveQuery(owner, ids, query)
		expectStatus(t, w, http.StatusOK)
		expectKeys(t, w, "results", "meta")
		return decodeBody[page](t, w)
	}
	namesOf := func(p page) []string {
		var got []string
		for _, item := range p.Results {
			got = append(got, item.Name)
		}
		return got
	}

	t.Run("shows the top-left tile as the preview tile", func(t *testing.T) {
		w := list.serveQuery(owner, ids, "search=zeta")
		raw := decodeBody[struct{ Results []map[string]any }](t, w)
		if len(raw.Results) != 1 {
			t.Fatalf("results = %v, want one dashboard", raw.Results)
		}
		for _, key := range append(dashboardInfoKeys, "preview_tile") {
			if _, ok := raw.Results[0][key]; !ok {
				t.Fatalf("list item has no %q key: %v", key, raw.Results[0])
			}
		}
		if _, ok := raw.Results[0]["tiles"]; ok {
			t.Fatalf("list item has a tiles key, want only preview_tile")
		}
		if got := get("search=zeta").Results[0].PreviewTile; got == nil || got.ID != topTile.ID {
			t.Fatalf("preview tile = %+v, want tile %s", got, topTile.ID)
		}
		w = list.serveQuery(owner, ids, "search=beta")
		if got := decodeBody[struct{ Results []map[string]any }](t, w).Results[0]["preview_tile"]; got != nil {
			t.Fatalf("preview_tile = %v, want null for a dashboard without tiles", got)
		}
	})

	for _, tc := range []struct {
		name, query string
		want        []string
		next, prev  bool
	}{
		{"every dashboard, most recently updated first", "", []string{"Alpha", "release notes", "Release 100%", "Beta", "Zeta"}, false, false},
		{"first page", "limit=2", []string{"Alpha", "release notes"}, true, false},
		{"middle page", "limit=2&offset=2", []string{"Release 100%", "Beta"}, true, true},
		{"last page", "limit=2&offset=4", []string{"Zeta"}, false, true},
		{"offset past the end", "offset=50", nil, false, true},
		{"search ignoring case", "search=RELEASE", []string{"release notes", "Release 100%"}, false, false},
		{"search with a wildcard character", "search=100%25", []string{"Release 100%"}, false, false},
		{"search without a match", "search=nothing", nil, false, false},
		{"largest limit", "limit=1000", []string{"Alpha", "release notes", "Release 100%", "Beta", "Zeta"}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := get(tc.query)
			if !slices.Equal(namesOf(got), tc.want) || got.Meta.Next != tc.next || got.Meta.Previous != tc.prev {
				t.Fatalf("names = %v, next = %v, previous = %v, want %v, %v, %v", namesOf(got), got.Meta.Next, got.Meta.Previous, tc.want, tc.next, tc.prev)
			}
		})
	}

	for _, tc := range []struct{ name, query, wantError string }{
		{"limit of zero", "limit=0", "`limit` must be between 1 and 1000"},
		{"limit over the maximum", "limit=1001", "`limit` must be between 1 and 1000"},
		{"negative limit", "limit=-5", "`limit` must be between 1 and 1000"},
		{"negative offset", "offset=-1", "`offset` cannot be negative"},
		{"limit that is not a number", "limit=many", "Failed to parse query parameters"},
		{"offset that is not a number", "offset=1.5", "Failed to parse query parameters"},
	} {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			expectError(t, list.serveQuery(owner, ids, tc.query), http.StatusBadRequest, tc.wantError)
		})
	}

	t.Run("returns an empty list for an app without dashboards", func(t *testing.T) {
		w := list.serveQuery(f.userIDs["outsider"], dashboardIDs{app: f.foreignAppID.String()}, "")
		expectStatus(t, w, http.StatusOK)
		if body := decodeBody[map[string]any](t, w); body["results"] == nil || len(body["results"].([]any)) != 0 {
			t.Fatalf("results = %v, want an empty list", body["results"])
		}
	})
}

func TestDashboardTileData(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)
	f := seedDashboardFixture(ctx, t)
	owner := f.userIDs["owner"]
	dashboard, tile := seedDashboardWithTile(ctx, t, f.appID, owner, "Release health")
	ids := dashboardIDs{f.appID.String(), dashboard.ID.String(), tile.ID.String()}

	// 20:00 UTC on 1 January is already 2 January in Asia/Kolkata.
	ts := time.Date(2024, 1, 1, 20, 0, 0, 0, time.UTC)
	var rows []testinfra.EventRow
	for _, version := range []string{"1.0", "1.0", "1.0", "2.0", "2.0"} {
		rows = append(rows, testinfra.EventRow{Timestamp: ts, AppVersion: version})
	}
	th.SeedEventRowList(ctx, t, f.teamID.String(), f.appID.String(), rows...)
	seedEventRows(ctx, t, f.teamID.String(), f.siblingAppID.String(), 7, testinfra.EventRow{Timestamp: ts, AppVersion: "1.0"})

	tileData := dashboardEndpointByName(t, "tile data")
	preview := dashboardEndpointByName(t, "preview")
	longRange := "from=2023-12-25T00:00:00Z&to=2024-01-04T00:00:00Z&timezone="
	day := `{"chart_type":"line_time","calculations":[{"name":"total","collection":"events","op":"count"}]}`

	count := func(t *testing.T, w *httptest.ResponseRecorder) float64 {
		t.Helper()
		expectStatus(t, w, http.StatusOK)
		result := decodeBody[measure.DashboardTileResult](t, w)
		if len(result.Columns) != 1 || result.Columns[0].Name != "total" || result.Columns[0].Kind != "value" || len(result.Rows) != 1 || len(result.Rows[0]) != 1 {
			t.Fatalf("result = %+v, want one value column and one row", result)
		}
		return result.Rows[0][0].(float64)
	}

	t.Run("counts the app's rows in the range", func(t *testing.T) {
		if got := count(t, tileData.serveQuery(owner, ids, dashboardRange)); got != 5 {
			t.Fatalf("count = %v, want 5", got)
		}
		w := tileData.serveQuery(owner, ids, "from=2024-01-01T00:00:00Z&to=2024-01-01T12:00:00Z&timezone=UTC")
		expectStatus(t, w, http.StatusOK)
		if rows := decodeBody[measure.DashboardTileResult](t, w).Rows; len(rows) != 1 || rows[0][0].(float64) != 0 {
			t.Fatalf("rows = %v, want a count of 0 outside the range", rows)
		}
	})

	t.Run("narrows the rows with the filter on a control", func(t *testing.T) {
		if got := count(t, tileData.serveQuery(owner, ids, dashboardRange+"&filter_expr=version_name:in:[1.0]")); got != 3 {
			t.Fatalf("count = %v, want 3", got)
		}
		filterExpr := url.QueryEscape("version_name:in:[1.1] OR version_name:starts_with:2")
		if got := count(t, preview.serveQuery(owner, ids, dashboardRange+"&filter_expr="+filterExpr)); got != 2 {
			t.Fatalf("preview count = %v, want 2", got)
		}
	})

	t.Run("preview buckets the unsaved spec's rows in the requested time zone", func(t *testing.T) {
		previewDay := preview
		previewDay.body = `{"spec":` + day + `}`
		for zone, wantDay := range map[string]string{"UTC": "2024-01-01", "Asia/Kolkata": "2024-01-02"} {
			w := previewDay.serveQuery(owner, ids, longRange+zone)
			expectStatus(t, w, http.StatusOK)
			result := expectKeys(t, w, "columns", "rows", "bucket")
			if bucket := result["bucket"].(map[string]any); bucket["unit"] != "second" || bucket["size"] != float64(86400) {
				t.Fatalf("bucket = %v, want day buckets", bucket)
			}
			var gotDay string
			for _, row := range decodeBody[measure.DashboardTileResult](t, w).Rows {
				if row[1].(float64) > 0 {
					gotDay = row[0].(string)
				}
			}
			if gotDay != wantDay {
				t.Errorf("zone %s: day of the events = %q, want %q", zone, gotDay, wantDay)
			}
		}
	})

	t.Run("preview rejects a spec that cannot run", func(t *testing.T) {
		for _, tc := range []struct{ name, body, wantError string }{
			{"malformed json", `{"spec":`, "invalid request payload"},
			{"missing spec", `{}`, "spec is empty; give the spec of the tile as JSON"},
			{"unknown chart type", `{"spec":{"chart_type":"radar","calculations":[{"name":"total","collection":"events","op":"count"}]}}`, "chart_type must be one of"},
			{"no calculations", `{"spec":{"chart_type":"stat","calculations":[]}}`, "calculations must have at least one calculation"},
			{"unknown collection", `{"spec":{"chart_type":"stat","calculations":[{"name":"total","collection":"nope","op":"count"}]}}`, `unknown collection "nope"`},
			{"unknown control", `{"spec":{"chart_type":"stat","controls":["nope"],"calculations":[{"name":"total","collection":"events","op":"count"}]}}`, `"nope"`},
		} {
			rejected := preview
			rejected.body = tc.body
			expectErrorContaining(t, rejected.serve(owner, ids), http.StatusBadRequest, tc.wantError)
		}
	})

	const (
		from = "from=2024-01-01T00:00:00Z"
		to   = "to=2024-01-02T00:00:00Z"
		zone = "timezone=UTC"
	)
	for _, tc := range []struct{ name, query, wantError string }{
		{"offsets in the times", "from=2024-01-01T00:00:00%2B05:30&to=2024-01-02T00:00:00%2B05:30&timezone=Asia/Kolkata", ""},
		{"from equal to to", from + "&to=2024-01-01T00:00:00Z&" + zone, ""},
		{"missing from", to + "&" + zone, "`from` and `to` must be ISO times"},
		{"date without a time", "from=2024-01-01&" + to + "&" + zone, "`from` and `to` must be ISO times"},
		{"from after to", "from=2024-01-03T00:00:00Z&" + to + "&" + zone, "`from` cannot be later than `to`"},
		{"missing time zone", from + "&" + to, "missing required field `timezone`"},
		{"unknown time zone", from + "&" + to + "&timezone=Mars/Olympus", "`timezone` must be a valid IANA time zone name, got \"Mars/Olympus\""},
		{"range error before filter error", "from=2024-01-03T00:00:00Z&" + to + "&" + zone + "&filter_expr=version_name:in:[1.0", "`from` cannot be later than `to`"},
		{"filter that cannot be parsed", dashboardRange + "&filter_expr=" + url.QueryEscape("version_name:in:[1.0"), "invalid_filter_expr"},
		{"filter on a field that is not a control", dashboardRange + "&filter_expr=" + url.QueryEscape("os_name:in:android"), "invalid_filter_expr"},
	} {
		for _, endpoint := range []dashboardEndpoint{tileData, preview} {
			t.Run(endpoint.name+" with "+tc.name, func(t *testing.T) {
				w := endpoint.serveQuery(owner, ids, tc.query)
				if tc.wantError == "" {
					expectStatus(t, w, http.StatusOK)
					return
				}
				expectError(t, w, http.StatusBadRequest, tc.wantError)
			})
		}
	}
}

func TestDashboardCollectionsAndFields(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)
	f := seedDashboardFixture(ctx, t)
	owner := f.userIDs["owner"]
	ids := dashboardIDs{app: f.appID.String()}
	fields := dashboardEndpointByName(t, "fields")
	values := dashboardEndpointByName(t, "field values")

	type field struct {
		Name       string `json:"name"`
		Group      string `json:"group"`
		NamePrefix string `json:"name_prefix"`
		Control    bool   `json:"control"`
	}
	type fieldsResponse struct {
		Fields     []field                           `json:"fields"`
		Groups     []string                          `json:"field_groups"`
		Truncated  bool                              `json:"custom_fields_truncated"`
		NameErrors []measure.DashboardFieldNameError `json:"name_errors"`
	}
	getFields := func(t *testing.T, query string) fieldsResponse {
		t.Helper()
		w := fields.serveQuery(owner, ids, query)
		expectStatus(t, w, http.StatusOK)
		expectKeys(t, w, "fields", "field_groups", "custom_fields_truncated", "name_errors")
		return decodeBody[fieldsResponse](t, w)
	}

	t.Run("lists the collections", func(t *testing.T) {
		w := dashboardEndpointByName(t, "collections").serve(owner, ids)
		expectStatus(t, w, http.StatusOK)
		expectKeys(t, w, "collections")
		collections := decodeBody[struct {
			Collections []map[string]string `json:"collections"`
		}](t, w).Collections
		seen := map[string]bool{}
		for _, collection := range collections {
			for _, key := range []string{"name", "label", "group", "description"} {
				if collection[key] == "" {
					t.Fatalf("collection %v has an empty %q", collection, key)
				}
			}
			seen[collection["name"]] = true
		}
		for _, name := range []string{"events", "errors", "http", "spans", "bug_reports"} {
			if !seen[name] {
				t.Errorf("collections have no %q", name)
			}
		}
		if len(seen) != len(collections) {
			t.Errorf("collection names repeat: %d names for %d collections", len(seen), len(collections))
		}
	})

	t.Run("lists the fields of a collection with an empty name_errors list", func(t *testing.T) {
		got := getFields(t, "collection=errors")
		if len(got.Fields) == 0 || len(got.Groups) == 0 || got.Truncated || got.NameErrors == nil || len(got.NameErrors) != 0 {
			t.Fatalf("response = %+v, want fields, groups, no truncation and an empty name_errors list", got)
		}
		var groups []string
		for _, field := range got.Fields {
			if !slices.Contains(groups, field.Group) {
				groups = append(groups, field.Group)
			}
		}
		if !slices.Equal(groups, got.Groups) {
			t.Fatalf("field_groups = %v, want %v in order of first use", got.Groups, groups)
		}
	})

	t.Run("lists only the fields that every collection has", func(t *testing.T) {
		names := func(response fieldsResponse) []string {
			var out []string
			for _, field := range response.Fields {
				out = append(out, field.Name)
			}
			return out
		}
		eventNames, errorNames, sharedNames := names(getFields(t, "collection=events")), names(getFields(t, "collection=errors")), names(getFields(t, "collection=events&collection=errors"))
		if len(sharedNames) == 0 || len(sharedNames) >= len(errorNames) {
			t.Fatalf("shared fields = %d, errors fields = %d, want fewer shared fields", len(sharedNames), len(errorNames))
		}
		for _, name := range sharedNames {
			if !slices.Contains(eventNames, name) || !slices.Contains(errorNames, name) {
				t.Errorf("shared field %q is not in both collections", name)
			}
		}
	})

	t.Run("reports header fields that a collection does not have", func(t *testing.T) {
		httpFields := getFields(t, "collection=http")
		if !slices.ContainsFunc(httpFields.Fields, func(f field) bool { return f.NamePrefix == "request_header." }) {
			t.Fatalf("http fields have no request_header. prefix field")
		}
		for _, tc := range []struct {
			query, wantName, wantMessage string
		}{
			{"collection=http&name=request_header.X-Region&name=response_header.Server", "", ""},
			{"collection=http&name=request_header.", "request_header.", "needs a header name"},
			{"collection=events&name=request_header.X-Region", "request_header.X-Region", `collection "events" has no field "request_header.X-Region"`},
		} {
			got := getFields(t, tc.query).NameErrors
			if tc.wantName == "" {
				if len(got) != 0 {
					t.Errorf("%s: name_errors = %v, want none", tc.query, got)
				}
				continue
			}
			if len(got) != 1 || got[0].Name != tc.wantName || !strings.Contains(got[0].Message, tc.wantMessage) {
				t.Errorf("%s: name_errors = %v, want one for %q containing %q", tc.query, got, tc.wantName, tc.wantMessage)
			}
		}
	})

	t.Run("rejects collections that are missing or unknown", func(t *testing.T) {
		for _, endpoint := range []dashboardEndpoint{fields, values} {
			expectError(t, endpoint.serveQuery(owner, ids, ""), http.StatusBadRequest, "give the collections of the tile as `collection` parameters")
			expectError(t, endpoint.serveQuery(owner, ids, "collection=events&collection=nope&field=version_name"), http.StatusBadRequest, `unknown collection "nope"`)
		}
	})

	t.Run("lists the values of an enum field", func(t *testing.T) {
		type valueList struct {
			Values []struct {
				Text string `json:"text"`
			} `json:"values"`
			Truncated bool `json:"truncated"`
		}
		get := func(query string) valueList {
			w := values.serveQuery(owner, ids, query)
			expectStatus(t, w, http.StatusOK)
			expectKeys(t, w, "values", "truncated")
			return decodeBody[valueList](t, w)
		}
		all := get("collection=errors&field=error_type")
		if len(all.Values) != 5 || all.Truncated || all.Values[0].Text != "Crash" {
			t.Fatalf("values = %+v, want the 5 error types", all)
		}
		if got := get("collection=errors&collection=errors&field=error_type"); len(got.Values) != 5 {
			t.Fatalf("values of a repeated collection = %d, want 5", len(got.Values))
		}
		if got := get("collection=errors&field=error_type&limit=2"); len(got.Values) != 2 || !got.Truncated {
			t.Fatalf("limited values = %+v, want 2 values and truncated", got)
		}
		if got := get("collection=errors&field=error_type&search=anr"); len(got.Values) != 1 || got.Values[0].Text != "ANR" {
			t.Fatalf("searched values = %+v, want ANR only", got)
		}
		for _, limit := range []string{"0", "-3"} {
			if got := get("collection=errors&field=error_type&limit=" + limit); len(got.Values) != 5 {
				t.Fatalf("limit %s: values = %d, want the default limit to apply", limit, len(got.Values))
			}
		}
	})

	t.Run("rejects a bad field or limit", func(t *testing.T) {
		var noControl string
		for _, field := range getFields(t, "collection=errors").Fields {
			if !field.Control && field.NamePrefix == "" {
				noControl = field.Name
				break
			}
		}
		if noControl == "" {
			t.Fatal("errors collection has no field without a control")
		}
		for _, tc := range []struct{ name, query, wantError string }{
			{"missing field", "collection=errors", "give the field as the `field` parameter"},
			{"unknown field", "collection=errors&field=nope", `collection "errors" has no field "nope"`},
			{"field without values to pick", "collection=errors&field=" + noControl, "has no values to pick from"},
			{"limit over the maximum", "collection=errors&field=error_type&limit=201", "`limit` cannot be more than 200"},
			{"limit that is not a number", "collection=errors&field=error_type&limit=many", "`limit` must be a whole number"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				expectErrorContaining(t, values.serveQuery(owner, ids, tc.query), http.StatusBadRequest, tc.wantError)
			})
		}
	})
}

func TestRespondDashboardError(t *testing.T) {
	for _, tc := range []struct {
		name       string
		err        error
		wantStatus int
		wantError  string
	}{
		{"dashboard not found", measure.ErrDashboardNotFound, 404, "Dashboard not found"},
		{"wrapped tile not found", fmt.Errorf("get tile: %w", measure.ErrDashboardTileNotFound), 404, "Tile not found"},
		{"tile limit", measure.ErrDashboardTileLimit, 409, "Up to 10 tiles can be added to a dashboard, please remove one to add another"},
		{"layout does not list every tile", measure.ErrDashboardLayoutTiles, 409, "Dashboard tiles have changed, please arrange the tiles again"},
		{"tile over another tile", measure.ErrDashboardTileOverlap, 409, "Dashboard has changed, please refresh the page"},
		{"pinned dashboards changed", measure.ErrPinnedDashboardsChanged, 409, "Pinned dashboards have changed, refresh the page to see the latest pins"},
		{"pinned dashboards full", measure.ErrPinnedDashboardsFull, 409, "Up to 10 dashboards can be pinned, unpin one to pin another"},
		{"spec that cannot run", fmt.Errorf("run: %w", &measure.DashboardTileSpecError{Message: "calculations must have at least one calculation"}), 400, "calculations must have at least one calculation"},
		{"query over the time limit", fmt.Errorf("run: %w", &clickhouse.Exception{Code: 159}), 422, queryLimitMessage},
		{"query over the memory limit", &clickhouse.Exception{Code: 241}, 422, queryLimitMessage},
		{"other error", errors.New("connection reset by peer"), 500, "error doing the thing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, w := newTestGinContext("GET", "/", nil)
			respondDashboardError(c, "error doing the thing", tc.err)
			expectError(t, w, tc.wantStatus, tc.wantError)
		})
	}

	t.Run("filter that is not valid lists its issues", func(t *testing.T) {
		c, w := newTestGinContext("GET", "/", nil)
		respondDashboardError(c, "error doing the thing", fmt.Errorf("run: %w", &dynamicquery.ValidationError{Issues: []dynamicquery.FilterExprIssue{{Message: "Field \"nope\" is not one of the tile's controls"}}}))
		expectError(t, w, http.StatusBadRequest, "invalid_filter_expr")
		issues, _ := decodeBody[map[string]any](t, w)["filter_expr_issues"].([]any)
		if len(issues) != 1 || issues[0].(map[string]any)["message"] != "Field \"nope\" is not one of the tile's controls" {
			t.Fatalf("filter_expr_issues = %v, want the issue", issues)
		}
	})
}
