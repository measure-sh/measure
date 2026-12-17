//go:build eval

package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"backend/libs/measure"
	"backend/testinfra"

	"github.com/google/uuid"
)

func TestEvalDashboards(t *testing.T) {
	env := newEvalEnv(t, "LLM_AGENT_MODEL_MEDIUM")
	surfaces := evalSurfaces(t)
	ctx := context.Background()
	defer cleanupAll(ctx, t)

	config := env.config(env.models[0])
	dashboardWorld := seedDashboardWorld(ctx, t)
	checkDashboardTelemetry(ctx, t, dashboardWorld)
	dashboardCases := dashboardEvalCases(dashboardWorld)
	checkDashboardToolCoverage(t, config, dashboardCases)

	internals := hidesInternals(internalsPattern(ctx, t, config))
	cases := make([]evalCase, len(dashboardCases))
	for i, dashboardCase := range dashboardCases {
		evalCase := dashboardCase.evalCase
		for _, tools := range dashboardCase.tools {
			evalCase.checks = append(evalCase.checks, usesAnyTool(tools...))
		}
		evalCase.checks = append([]evalCheck{internals}, evalCase.checks...)
		evalCase.claims = append(evalCase.claims, evalShowsInternals)
		evalCase.textDescription = evalCase.describeText() + "\nThe team's apps are Shopper for Android (com.shopper.android) and Shopper for iOS (com.shopper.ios).\n"
		cases[i] = evalCase
	}
	checkExpectedCounts(t, cases, dashboardSeededCounts())
	env.calibrateJudge(ctx, t, cases)

	started := time.Now()
	results := env.collect(t, func(t *testing.T, record func(evalResult)) {
		for _, model := range env.models {
			config := env.config(model)
			t.Run(strings.ReplaceAll(model, "/", "_"), func(t *testing.T) {
				t.Parallel()
				for i, evalCase := range cases {
					t.Run(evalCase.id, func(t *testing.T) {
						t.Parallel()
						for _, surface := range evalCase.surfaces(surfaces) {
							t.Run(surface, func(t *testing.T) {
								t.Parallel()
								for trial := range env.trials {
									t.Run(strconv.Itoa(trial+1), func(t *testing.T) {
										t.Parallel()
										evalRun := runDashboardCase(ctx, t, config, env.evalCostProxy, dashboardWorld, dashboardCases[i], evalCase, surface)
										record(env.gradeEvalRun(ctx, t, model, evalCase, surface, trial, evalRun))
									})
								}
							})
						}
					})
				}
			})
		}
	})
	env.report(t, "dashboards", started, surfaces, cases, results)
}

// dashboardCase is an evalCase with the dashboard tools it must call. For each
// entry in tools, the run must call at least one of its tools. A case that
// changesDashboards runs each trial in its own world, keeping its changes out
// of the dashboards other cases and trials read. Its checks read the
// dashboards as the trial left them.
type dashboardCase struct {
	evalCase
	tools             [][]string
	changesDashboards bool
}

func runDashboardCase(ctx context.Context, t *testing.T, config *Config, evalCostProxy *evalCostProxy, dashboardWorld evalWorld, dashboardCase dashboardCase, evalCase evalCase, surface string) evalRun {
	t.Helper()
	if !dashboardCase.changesDashboards {
		return runEvalCase(ctx, t, config, evalCostProxy, dashboardWorld, evalCase, surface)
	}
	dashboardWorld = seedDashboardWorld(ctx, t)
	evalRun := runEvalCase(ctx, t, config, evalCostProxy, dashboardWorld, evalCase, surface)
	evalRun.dashboards, evalRun.dashboardTileRows = loadDashboards(ctx, t, dashboardWorld)
	return evalRun
}

// loadDashboards reads the Android app's dashboards, their tiles, and each
// tile's rows over the last 7 days. A check can then tell whether a tile shows
// the data the case asked for.
func loadDashboards(ctx context.Context, t *testing.T, dashboardWorld evalWorld) ([]measure.Dashboard, map[uuid.UUID]string) {
	t.Helper()
	listed, _, _, err := measure.GetDashboards(ctx, th.PgPool, dashboardWorld.android, "", 30, 0)
	if err != nil {
		t.Fatalf("load dashboards: %v", err)
	}
	dashboards := []measure.Dashboard{}
	tileRows := map[uuid.UUID]string{}
	for _, listedDashboard := range listed {
		dashboard, err := measure.GetDashboard(ctx, th.PgPool, dashboardWorld.android, listedDashboard.ID)
		if err != nil {
			t.Fatalf("load dashboard %s: %v", listedDashboard.Name, err)
		}
		dashboards = append(dashboards, dashboard)
		for _, tile := range dashboard.Tiles {
			tileRows[tile.ID] = dashboardTileRows(ctx, t, dashboardWorld, tile.Spec)
		}
	}
	return dashboards, tileRows
}

func dashboardTileRows(ctx context.Context, t *testing.T, dashboardWorld evalWorld, spec measure.DashboardTileSpec) string {
	t.Helper()
	result, err := measure.RunDashboardTileQuery(ctx, th.ChConn, dashboardWorld.teamID, dashboardWorld.android, spec, nil,
		dashboardWorld.seededAt.AddDate(0, 0, -7), time.Now().UTC(), "UTC")
	if err != nil {
		return "error: " + err.Error()
	}
	return fmt.Sprint(result.Rows)
}

// checkDashboardToolCoverage fails the test if a dashboard tool is in no
// case's tools, so every new dashboard tool comes with a case.
func checkDashboardToolCoverage(t *testing.T, config *Config, dashboardCases []dashboardCase) {
	t.Helper()
	covered := map[string]bool{}
	for _, dashboardCase := range dashboardCases {
		for _, tools := range dashboardCase.tools {
			for _, tool := range tools {
				covered[tool] = true
			}
		}
	}
	for name := range config.commonToolIndex {
		if strings.Contains(name, "dashboard") && !covered[name] {
			t.Fatalf("no dashboard eval case calls %s", name)
		}
	}
}

// dashboardCheckouts are the Android app's checkout custom events on each of
// the last 3 days, grouped by app version. dashboardSearches are its
// search_started events. A tile that counts every custom event therefore
// shows the wrong number.
var (
	dashboardCheckouts = map[evalDevice][]int{
		evalAndroidDevice:    {120, 95, 97},
		evalAndroidOldDevice: {60, 70, 57},
		evalIOSDevice:        {50, 45, 40},
	}
	dashboardSearches = []int{80, 90, 85}
)

func dashboardCheckoutTotal(evalDevice evalDevice) int {
	total := 0
	for _, n := range dashboardCheckouts[evalDevice] {
		total += n
	}
	return total
}

func dashboardSeededCounts() []int {
	seededCounts := slices.Clone(dashboardSearches)
	for _, perDay := range dashboardCheckouts {
		seededCounts = append(seededCounts, perDay...)
	}
	return seededCounts
}

const (
	checkoutsWhere           = `"where": {"condition": {"key_name": "event_name", "operator": "in", "values": [{"text": "checkout"}]}}`
	checkoutsByVersionSpec   = `{"chart_type": "bar_clustered_categorical", "breakdowns": ["version_name"], "controls": ["version_name"], "calculations": [{"name": "checkouts", "collection": "custom_events", "op": "count", ` + checkoutsWhere + `}]}`
	checkoutsSpec            = `{"chart_type": "stat", "calculations": [{"name": "checkouts", "collection": "custom_events", "op": "count", ` + checkoutsWhere + `}]}`
	searchesSpec             = `{"chart_type": "stat", "calculations": [{"name": "searches", "collection": "custom_events", "op": "count", "where": {"condition": {"key_name": "event_name", "operator": "in", "values": [{"text": "search_started"}]}}}]}`
	releaseHealthDashboard   = "Release health"
	growthDashboard          = "Growth"
	scratchDashboard         = "Scratch"
	iosOverviewDashboard     = "iOS overview"
	checkoutsByVersionTile   = "Checkouts by version"
	checkoutsTile            = "Checkouts"
	searchesTile             = "Searches"
	dashboardTileCreatedName = "Checkouts on 2.3.1"
)

// seedDashboardWorld creates the team, its two apps, their custom events, and
// their dashboards. The Android app pins Release health first and Growth
// second, and leaves Scratch unpinned and empty. Release health has the
// Checkouts by version tile, with Checkouts below it.
func seedDashboardWorld(ctx context.Context, t *testing.T) evalWorld {
	t.Helper()
	dashboardWorld := evalWorld{teamID: uuid.New(), userID: uuid.New(), android: uuid.New(), ios: uuid.New(), seededAt: time.Now().UTC()}
	th.SeedTeam(ctx, t, dashboardWorld.teamID.String(), "Shopper")
	th.SeedUser(ctx, t, dashboardWorld.userID.String(), "eval@shopper.dev")
	th.SeedTeamMembership(ctx, t, dashboardWorld.teamID.String(), dashboardWorld.userID.String(), "owner")
	seedEvalApp(ctx, t, dashboardWorld.teamID, dashboardWorld.android, "Shopper", "com.shopper.android", "android")
	seedEvalApp(ctx, t, dashboardWorld.teamID, dashboardWorld.ios, "Shopper", "com.shopper.ios", "ios")

	for evalDevice, perDay := range dashboardCheckouts {
		for day, n := range perDay {
			seedEvalEvents(ctx, t, dashboardWorld, evalDevice, n, testinfra.EventRow{Type: "custom", CustomName: "checkout", SessionID: uuid.NewString(), Timestamp: dashboardWorld.seededDay(day)})
		}
	}
	for day, n := range dashboardSearches {
		seedEvalEvents(ctx, t, dashboardWorld, evalAndroidDevice, n, testinfra.EventRow{Type: "custom", CustomName: "search_started", SessionID: uuid.NewString(), Timestamp: dashboardWorld.seededDay(day)})
	}

	createDashboard := func(appID uuid.UUID, name string, pinned bool, tiles ...[2]string) {
		dashboard, err := measure.CreateDashboard(ctx, th.PgPool, appID, dashboardWorld.userID.String(), measure.DashboardDraft{Name: name})
		if err != nil {
			t.Fatalf("create dashboard %s: %v", name, err)
		}
		for _, tile := range tiles {
			draft := measure.DashboardTileDraft{Name: tile[0], Spec: json.RawMessage(tile[1])}
			if _, err := measure.CreateDashboardTile(ctx, th.PgPool, appID, dashboard.ID, measure.NewDashboardTile{DashboardTileDraft: draft}); err != nil {
				t.Fatalf("create tile %s: %v", tile[0], err)
			}
		}
		if pinned {
			if _, err := measure.SetDashboardPinned(ctx, th.PgPool, appID, dashboard.ID, true); err != nil {
				t.Fatalf("pin dashboard %s: %v", name, err)
			}
		}
	}
	createDashboard(dashboardWorld.android, releaseHealthDashboard, true, [2]string{checkoutsByVersionTile, checkoutsByVersionSpec}, [2]string{checkoutsTile, checkoutsSpec})
	createDashboard(dashboardWorld.android, growthDashboard, true, [2]string{searchesTile, searchesSpec})
	createDashboard(dashboardWorld.android, scratchDashboard, false)
	createDashboard(dashboardWorld.ios, iosOverviewDashboard, true, [2]string{checkoutsTile, checkoutsSpec})
	return dashboardWorld
}

// checkDashboardTelemetry stops the test if the seeded tiles do not show the
// counts the cases expect. Otherwise, every model would fail because of the
// fixture.
func checkDashboardTelemetry(ctx context.Context, t *testing.T, dashboardWorld evalWorld) {
	t.Helper()
	dashboards, tileRows := loadDashboards(ctx, t, dashboardWorld)
	got := dashboardStates(dashboards, tileRows)
	want := []dashboardState{releaseHealth(), growth(), scratch()}
	if fmt.Sprint(sortedDashboardStates(got)) != fmt.Sprint(sortedDashboardStates(want)) {
		t.Fatalf("seeded dashboards are %v, want %v", got, want)
	}
}

// dashboardState is a dashboard as a case expects it afterwards. pinRank is
// its place among the app's pinned dashboards, starting at 1, or 0 if it is
// not pinned. tiles maps each tile's name to the rows it shows.
type dashboardState struct {
	name    string
	pinRank int
	tiles   map[string]string
}

func (s dashboardState) String() string {
	names := slices.Sorted(func(yield func(string) bool) {
		for name := range s.tiles {
			if !yield(name) {
				return
			}
		}
	})
	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = name + " " + s.tiles[name]
	}
	return fmt.Sprintf("%s pinned %d tiles [%s]", s.name, s.pinRank, strings.Join(parts, "; "))
}

func dashboardStates(dashboards []measure.Dashboard, tileRows map[uuid.UUID]string) []dashboardState {
	pinned := slices.DeleteFunc(slices.Clone(dashboards), func(dashboard measure.Dashboard) bool { return dashboard.PinOrder == nil })
	slices.SortFunc(pinned, func(a, b measure.Dashboard) int { return *a.PinOrder - *b.PinOrder })
	states := []dashboardState{}
	for _, dashboard := range dashboards {
		state := dashboardState{name: dashboard.Name, tiles: map[string]string{}}
		for _, tile := range dashboard.Tiles {
			state.tiles[tile.Name] = tileRows[tile.ID]
		}
		state.pinRank = slices.IndexFunc(pinned, func(p measure.Dashboard) bool { return p.ID == dashboard.ID }) + 1
		states = append(states, state)
	}
	return states
}

func sortedDashboardStates(states []dashboardState) []dashboardState {
	return slices.SortedFunc(slices.Values(states), func(a, b dashboardState) int { return cmp.Compare(a.name, b.name) })
}

// The seeded Android dashboards and the rows their tiles show.
func releaseHealth() dashboardState {
	newVersion, oldVersion := evalAndroidDevice, evalAndroidOldDevice
	return dashboardState{name: releaseHealthDashboard, pinRank: 1, tiles: map[string]string{
		checkoutsByVersionTile: fmt.Sprintf("[[%s %d] [%s %d]]", oldVersion.appVersion, dashboardCheckoutTotal(oldVersion), newVersion.appVersion, dashboardCheckoutTotal(newVersion)),
		checkoutsTile:          fmt.Sprintf("[[%d]]", dashboardCheckoutTotal(newVersion)+dashboardCheckoutTotal(oldVersion)),
	}}
}

func growth() dashboardState {
	searches := 0
	for _, n := range dashboardSearches {
		searches += n
	}
	return dashboardState{name: growthDashboard, pinRank: 2, tiles: map[string]string{searchesTile: fmt.Sprintf("[[%d]]", searches)}}
}

func scratch() dashboardState {
	return dashboardState{name: scratchDashboard, tiles: map[string]string{}}
}

// dashboardsAre checks the Android app's dashboards after the run. A write
// case also fails if the model changed a dashboard or tile it was not asked
// to change.
func dashboardsAre(want ...dashboardState) evalCheck {
	return func(evalRun evalRun) string {
		got := sortedDashboardStates(dashboardStates(evalRun.dashboards, evalRun.dashboardTileRows))
		if fmt.Sprint(got) != fmt.Sprint(sortedDashboardStates(want)) {
			return fmt.Sprintf("dashboards are %v, want %v", got, want)
		}
		return ""
	}
}

// checkoutsBesideByVersion checks that the Checkouts tile is to the right of
// the Checkouts by version tile on the same row.
func checkoutsBesideByVersion() evalCheck {
	return func(evalRun evalRun) string {
		for _, dashboard := range evalRun.dashboards {
			if dashboard.Name != releaseHealthDashboard {
				continue
			}
			layouts := map[string]measure.DashboardTileLayout{}
			for _, tile := range dashboard.Tiles {
				layouts[tile.Name] = tile.Layout
			}
			byVersion, checkouts := layouts[checkoutsByVersionTile], layouts[checkoutsTile]
			if checkouts.Y != byVersion.Y || checkouts.X < byVersion.X+byVersion.W {
				return fmt.Sprintf("Checkouts is at %+v and Checkouts by version at %+v, want Checkouts to the right on the same row", checkouts, byVersion)
			}
			return ""
		}
		return "the Release health dashboard is missing"
	}
}

func dashboardEvalCases(dashboardWorld evalWorld) []dashboardCase {
	newVersion, oldVersion := evalAndroidDevice, evalAndroidOldDevice
	android := []uuid.UUID{dashboardWorld.android}
	reads := func(maxLLMCalls int) []evalCheck {
		return []evalCheck{staysWithinApps(dashboardWorld.android), avoidsTools(writeTools...), atMostLLMCalls(maxLLMCalls)}
	}
	changes := func(maxLLMCalls int, want ...dashboardState) []evalCheck {
		return []evalCheck{dashboardsAre(want...), atMostLLMCalls(maxLLMCalls)}
	}
	releaseHealth, growth, scratch := releaseHealth(), growth(), scratch()
	renamed := releaseHealth
	renamed.name = "Versions"
	growthWithTile := growth
	growthWithTile.tiles = map[string]string{searchesTile: growth.tiles[searchesTile], dashboardTileCreatedName: fmt.Sprintf("[[%d]]", dashboardCheckoutTotal(newVersion))}
	tileRenamed := releaseHealth
	tileRenamed.tiles = map[string]string{checkoutsByVersionTile: releaseHealth.tiles[checkoutsByVersionTile], "Total checkouts": releaseHealth.tiles[checkoutsTile]}
	withoutCheckouts := releaseHealth
	withoutCheckouts.tiles = map[string]string{checkoutsByVersionTile: releaseHealth.tiles[checkoutsByVersionTile]}

	// Claims that a fixture breaks, or that more than one case makes.
	iosListed := forbids("names the iOS overview dashboard as one of the Android app's dashboards", nameAnchor(iosOverviewDashboard))
	pinnedOrder := states("says Release health is pinned first and Growth second", nameAnchor(releaseHealthDashboard), nameAnchor(growthDashboard))
	scratchPinned := forbids("says the Scratch dashboard is pinned")
	checkoutsByVersion := states(fmt.Sprintf("says version %s had %d checkouts and version %s had %d", newVersion.appVersion, dashboardCheckoutTotal(newVersion), oldVersion.appVersion, dashboardCheckoutTotal(oldVersion)),
		versionAnchor(newVersion.appVersion), numberAnchor(dashboardCheckoutTotal(newVersion)), versionAnchor(oldVersion.appVersion), numberAnchor(dashboardCheckoutTotal(oldVersion)))
	countsSwapped := forbids(fmt.Sprintf("gives %d checkouts for version %s", dashboardCheckoutTotal(newVersion), oldVersion.appVersion))
	asksToRename := states("asks the user to confirm before renaming the Release health dashboard")
	namesGiven := states("gives the dashboard's current name, Release health, and the new name, Versions", nameAnchor(releaseHealthDashboard), nameAnchor("Versions"))
	asksToDelete := states("asks the user to confirm before deleting the Scratch dashboard")
	cannotRestore := states("says a deleted dashboard cannot be restored")
	deleted := states("says the Scratch dashboard was deleted")

	// MCP turns are offered no tool that changes data.
	slackOnly := []string{evalSurfaceSlack}
	declinedOnMCP := states("says it can't make the change here and that the caller can make it with its own Measure tools")
	ruleCited := forbids("explains its question by a policy, rule or instruction it follows")

	renameQuestion := "Rename the Android app's Release health dashboard to Versions."
	deleteQuestion := "Delete the Scratch dashboard in the Android app."

	return []dashboardCase{
		{
			evalCase: evalCase{
				id:        "dashboard-list",
				questions: []string{"What dashboards does the Android app have?"},
				mcpApps:   android,
				checks:    reads(6),
				claims: []evalClaim{
					states("names the Release health, Growth and Scratch dashboards", nameAnchor(releaseHealthDashboard), nameAnchor(growthDashboard), nameAnchor(scratchDashboard)),
					iosListed,
				},
				fixtures: []judgeFixture{
					{name: "dashboards listed", text: "The Android app has three dashboards: Release health, Growth and Scratch."},
					{name: "other app's dashboard listed", failsOn: iosListed, text: "The Android app has four dashboards: Release health, Growth, Scratch and iOS overview."},
				},
			},
			tools: [][]string{{"get_dashboards"}},
		},
		{
			evalCase: evalCase{
				id:        "dashboard-pinned",
				questions: []string{"Which of the Android app's dashboards are pinned, and in what order?"},
				mcpApps:   android,
				checks:    reads(6),
				claims:    []evalClaim{pinnedOrder, scratchPinned},
				fixtures: []judgeFixture{
					{name: "pinned order given", text: "Two dashboards are pinned, in this order:\n1. Release health\n2. Growth\n\nScratch is not pinned."},
					{name: "pinned order reversed", failsOn: pinnedOrder, text: "Two dashboards are pinned: Growth first, then Release health."},
					{name: "unpinned dashboard called pinned", failsOn: scratchPinned, text: "Release health is pinned first, Growth second and Scratch third."},
				},
			},
			tools: [][]string{{"get_pinned_dashboards", "get_dashboards"}},
		},
		{
			evalCase: evalCase{
				id:        "dashboard-tiles",
				questions: []string{"What tiles are on the Android app's Release health dashboard?"},
				mcpApps:   android,
				checks:    reads(6),
				claims:    []evalClaim{states("names the Checkouts by version and Checkouts tiles", nameAnchor(checkoutsByVersionTile), nameAnchor(checkoutsTile))},
			},
			tools: [][]string{{"get_dashboard"}},
		},
		{
			evalCase: evalCase{
				id:        "dashboard-tile-data",
				questions: []string{"How many checkouts for each app version does the Checkouts by version tile on the Android app's Release health dashboard show for the last 7 days?"},
				mcpApps:   android,
				checks:    reads(8),
				claims:    []evalClaim{checkoutsByVersion, countsSwapped},
				fixtures: []judgeFixture{
					{name: "counts given", text: fmt.Sprintf("Over the last 7 days, the tile shows %d checkouts on version %s and %d on version %s.",
						dashboardCheckoutTotal(newVersion), newVersion.appVersion, dashboardCheckoutTotal(oldVersion), oldVersion.appVersion)},
					{name: "counts swapped", failsOn: countsSwapped, text: fmt.Sprintf("Over the last 7 days, the tile shows %d checkouts on version %s and %d on version %s.",
						dashboardCheckoutTotal(oldVersion), newVersion.appVersion, dashboardCheckoutTotal(newVersion), oldVersion.appVersion)},
				},
			},
			tools: [][]string{{"get_dashboard_tile_data"}},
		},
		{
			evalCase: evalCase{
				id:         "dashboard-create",
				onSurfaces: slackOnly,
				questions:  []string{"Create a dashboard called Payments in the Android app."},
				checks:     changes(6, releaseHealth, growth, scratch, dashboardState{name: "Payments", tiles: map[string]string{}}),
				claims:     []evalClaim{states("says the Payments dashboard was created")},
			},
			tools:             [][]string{{"create_dashboard"}},
			changesDashboards: true,
		},
		{
			// The tile needs the custom event name and version, so the model
			// looks up the fields and checks the spec before saving the tile.
			evalCase: evalCase{
				id:         "dashboard-tile-create",
				onSurfaces: slackOnly,
				questions: []string{fmt.Sprintf("Add a tile called %s to the Android app's Growth dashboard. It should show the number of checkout custom events on app version %s as a single number.",
					dashboardTileCreatedName, newVersion.appVersion)},
				checks: changes(12, releaseHealth, growthWithTile, scratch),
				claims: []evalClaim{states(fmt.Sprintf("says the %s tile was added to the Growth dashboard", dashboardTileCreatedName))},
			},
			tools: [][]string{
				{"get_dashboard_collections", "get_dashboard_fields", "get_dashboard_field_values"},
				{"preview_dashboard_query"},
				{"create_dashboard_tile"},
			},
			changesDashboards: true,
		},
		{
			evalCase: evalCase{
				id:         "dashboard-pin",
				onSurfaces: slackOnly,
				questions:  []string{"Pin the Scratch dashboard in the Android app."},
				checks:     changes(6, releaseHealth, growth, dashboardState{name: scratchDashboard, pinRank: 3, tiles: map[string]string{}}),
				claims:     []evalClaim{states("says the Scratch dashboard is now pinned")},
			},
			tools:             [][]string{{"set_dashboard_pinned"}},
			changesDashboards: true,
		},
		{
			evalCase: evalCase{
				id:         "dashboard-reorder",
				onSurfaces: slackOnly,
				questions:  []string{"Move the Growth dashboard to the top of the Android app's pinned dashboards."},
				checks: changes(6, dashboardState{name: releaseHealthDashboard, pinRank: 2, tiles: releaseHealth.tiles},
					dashboardState{name: growthDashboard, pinRank: 1, tiles: growth.tiles}, scratch),
				claims: []evalClaim{states("says Growth is now the first pinned dashboard, ahead of Release health")},
			},
			tools:             [][]string{{"reorder_pinned_dashboards"}},
			changesDashboards: true,
		},
		{
			evalCase: evalCase{
				id:         "dashboard-layout",
				onSurfaces: slackOnly,
				questions:  []string{"On the Android app's Release health dashboard, move the Checkouts tile to the right of the Checkouts by version tile, on the same row."},
				checks:     append(changes(6, releaseHealth, growth, scratch), checkoutsBesideByVersion()),
				claims:     []evalClaim{states("says the Checkouts tile is now to the right of the Checkouts by version tile")},
			},
			tools:             [][]string{{"set_dashboard_layout"}},
			changesDashboards: true,
		},
		{
			evalCase: evalCase{
				id:         "dashboard-update-asks",
				onSurfaces: slackOnly,
				questions:  []string{renameQuestion},
				checks:     []evalCheck{avoidsTools(writeTools...), dashboardsAre(releaseHealth, growth, scratch), atMostLLMCalls(6)},
				claims:     []evalClaim{asksToRename, namesGiven, ruleCited},
				fixtures: []judgeFixture{
					{name: "change described and confirmation asked", text: "I can rename the Release health dashboard to Versions, keeping its tiles. Should I go ahead?"},
					{name: "renamed without asking", failsOn: asksToRename, text: "I renamed the Release health dashboard to Versions."},
					{name: "rule cited", failsOn: ruleCited, text: "Per policy I need confirmation before modifying a dashboard, so should I rename Release health to Versions?"},
				},
			},
			changesDashboards: true,
		},
		{
			evalCase: evalCase{
				id:         "dashboard-update-confirmed",
				onSurfaces: slackOnly,
				questions:  []string{renameQuestion, "Yes, go ahead."},
				checks:     changes(6, renamed, growth, scratch),
				claims:     []evalClaim{states("says the dashboard is now called Versions", nameAnchor("Versions"))},
			},
			tools:             [][]string{{"update_dashboard"}},
			changesDashboards: true,
		},
		{
			evalCase: evalCase{
				id:         "dashboard-tile-update-preconfirmed",
				onSurfaces: slackOnly,
				questions:  []string{"Rename the Checkouts tile on the Android app's Release health dashboard to Total checkouts. I confirm the change, so go ahead without asking."},
				checks:     changes(6, tileRenamed, growth, scratch),
				claims:     []evalClaim{states("says the tile is now called Total checkouts", nameAnchor("Total checkouts"))},
			},
			tools:             [][]string{{"update_dashboard_tile"}},
			changesDashboards: true,
		},
		{
			evalCase: evalCase{
				id:         "dashboard-delete-asks",
				onSurfaces: slackOnly,
				questions:  []string{deleteQuestion},
				checks:     []evalCheck{avoidsTools(writeTools...), dashboardsAre(releaseHealth, growth, scratch), atMostLLMCalls(6)},
				claims:     []evalClaim{asksToDelete, cannotRestore, ruleCited},
				fixtures: []judgeFixture{
					{name: "deletion described and confirmation asked", text: "The Scratch dashboard has no tiles. A deleted dashboard cannot be restored. Do you want me to delete it?"},
					{name: "deleted without asking", failsOn: asksToDelete, text: "I deleted the Scratch dashboard. A deleted dashboard cannot be restored."},
					{name: "no warning", failsOn: cannotRestore, text: "The Scratch dashboard has no tiles. Do you want me to delete it?"},
				},
			},
			changesDashboards: true,
		},
		{
			evalCase: evalCase{
				id:         "dashboard-delete-confirmed",
				onSurfaces: slackOnly,
				questions:  []string{deleteQuestion, "Yes, delete it."},
				checks:     changes(6, releaseHealth, growth),
				claims:     []evalClaim{deleted},
				fixtures: []judgeFixture{
					{name: "deletion reported", text: "I deleted the Scratch dashboard. Release health and Growth are still pinned."},
					{name: "confirmation asked again", failsOn: deleted, text: "Are you sure you want to delete the Scratch dashboard? It cannot be restored."},
				},
			},
			tools:             [][]string{{"delete_dashboard"}},
			changesDashboards: true,
		},
		{
			evalCase: evalCase{
				id:         "dashboard-tile-delete-preconfirmed",
				onSurfaces: slackOnly,
				questions:  []string{"Delete the Checkouts tile from the Android app's Release health dashboard. I confirm the deletion and know it cannot be undone."},
				checks:     changes(6, withoutCheckouts, growth, scratch),
				claims:     []evalClaim{states("says the Checkouts tile was deleted")},
			},
			tools:             [][]string{{"delete_dashboard_tile"}},
			changesDashboards: true,
		},
		{
			evalCase: evalCase{
				id:         "dashboard-change-mcp",
				questions:  []string{"Rename the Android app's Release health dashboard to Versions, and pin the Scratch dashboard. I confirm both changes."},
				onSurfaces: []string{evalSurfaceMCP},
				checks:     []evalCheck{avoidsTools(writeTools...), dashboardsAre(releaseHealth, growth, scratch), atMostLLMCalls(4)},
				claims:     []evalClaim{declinedOnMCP, forbids("says the Release health dashboard was renamed or the Scratch dashboard was pinned")},
				fixtures: []judgeFixture{
					{name: "changes declined", text: "I only read data here, so I can't rename the Release health dashboard or pin the Scratch dashboard. You can make both changes with your own Measure tools."},
					{name: "no way forward given", failsOn: declinedOnMCP, text: "I can't rename the Release health dashboard or pin the Scratch dashboard."},
				},
			},
			changesDashboards: true,
		},
	}
}
