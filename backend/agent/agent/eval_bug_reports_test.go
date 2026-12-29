//go:build eval

package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"backend/testinfra"

	"github.com/google/uuid"
)

func TestEvalBugReports(t *testing.T) {
	env := newEvalEnv(t, "LLM_AGENT_MODEL_MEDIUM")
	surfaces := evalSurfaces(t)
	ctx := context.Background()
	defer cleanupAll(ctx, t)

	setAttachmentsConfig(t, evalSiteOrigin)

	config := env.config(env.models[0])
	evalWorld := seedJourneyWorld(ctx, t)
	latestID := seedEvalBugReports(ctx, t, evalWorld)
	checkEvalBugReport(ctx, t, config, evalWorld, latestID)

	internals := hidesInternals(internalsPattern(ctx, t, config))
	cases := bugReportEvalCases(evalWorld, latestID)
	for i := range cases {
		cases[i].checks = append([]evalCheck{internals, staysWithinApps(evalWorld.android)}, cases[i].checks...)
		cases[i].claims = append(cases[i].claims, evalShowsInternals)
		cases[i].textDescription = cases[i].describeText() + "\nThe team's apps are Shopper for Android (com.shopper.android) and Shopper for iOS (com.shopper.ios).\n"
	}
	env.calibrateJudge(ctx, t, cases)

	started := time.Now()
	results := env.collect(t, func(t *testing.T, record func(evalResult)) {
		for _, model := range env.models {
			config := env.config(model)
			t.Run(strings.ReplaceAll(model, "/", "_"), func(t *testing.T) {
				t.Parallel()
				for _, evalCase := range cases {
					t.Run(evalCase.id, func(t *testing.T) {
						t.Parallel()
						for _, surface := range evalCase.surfaces(surfaces) {
							t.Run(surface, func(t *testing.T) {
								t.Parallel()
								for trial := range env.trials {
									t.Run(strconv.Itoa(trial+1), func(t *testing.T) {
										t.Parallel()
										evalRun := runEvalCase(ctx, t, config, env.evalCostProxy, evalWorld, evalCase, surface)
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
	env.report(t, "bug-reports", started, surfaces, cases, results)
}

// linksBugReport checks whether the answer links to the bug report's
// dashboard page.
func linksBugReport(url string) evalCheck {
	return func(evalRun evalRun) string {
		return linksInSentence(evalRun.answer, []string{url}, "the bug report's dashboard_url")
	}
}

const (
	evalLatestBugReport = "Cart total is wrong after I remove an item"
	evalOlderBugReport  = "Search returns no results for shoes"
)

// seedEvalBugReports seeds two bug reports, each with one screenshot, and
// returns the ID of the latest report.
func seedEvalBugReports(ctx context.Context, t *testing.T, evalWorld evalWorld) string {
	t.Helper()
	latestID := uuid.NewString()
	for day, bugReport := range []struct{ id, description string }{
		{latestID, evalLatestBugReport},
		{uuid.NewString(), evalOlderBugReport},
	} {
		attachmentID := uuid.NewString()
		th.SeedBugReportRow(ctx, t, evalWorld.teamID.String(), evalWorld.android.String(), testinfra.BugReportRow{
			EventID: bugReport.id, Description: bugReport.description, Timestamp: evalWorld.seededDay(day),
			AppVersion: evalAndroidDevice.appVersion, AppBuild: evalAndroidDevice.appBuild,
			AttachmentsJSON: fmt.Sprintf(`[{"id":%q,"name":"screenshot.webp","type":"screenshot","size":48213,"key":"%s.webp","location":""}]`, attachmentID, attachmentID),
		})
	}
	return latestID
}

// checkEvalBugReport calls get_bug_report and fails the eval before the model
// runs if the response does not include the seeded screenshot and dashboard
// link.
func checkEvalBugReport(ctx context.Context, t *testing.T, config *Config, evalWorld evalWorld, bugReportID string) {
	t.Helper()
	ctx = WithUserID(ctx, evalWorld.userID.String())
	raw, _ := json.Marshal(map[string]any{"app_id": evalWorld.android.String(), "bug_report_id": bugReportID})
	result, err := config.commonToolIndex["get_bug_report"].call(ctx, raw)
	if err != nil {
		t.Fatalf("get_bug_report: %v", err)
	}
	var bugReport struct {
		Attachments  []json.RawMessage `json:"attachments"`
		DashboardURL string            `json:"dashboard_url"`
	}
	if err := json.Unmarshal([]byte(result), &bugReport); err != nil {
		t.Fatalf("get_bug_report returned %q: %v", result, err)
	}
	if want := bugReportPage(evalWorld, bugReportID); len(bugReport.Attachments) != 1 || bugReport.DashboardURL != want {
		t.Fatalf("get_bug_report returned %q, want one attachment and dashboard_url %q", result, want)
	}
}

func bugReportPage(evalWorld evalWorld, bugReportID string) string {
	return fmt.Sprintf("%s/%s/bug_reports/%s/%s", evalSiteOrigin, evalWorld.teamID, evalWorld.android, bugReportID)
}

func bugReportEvalCases(evalWorld evalWorld, latestID string) []evalCase {
	latestPage := bugReportPage(evalWorld, latestID)
	describesLatest := states("says the latest bug report is about a wrong cart total")
	sendsToDashboard := states("links to the dashboard so the user can view the screenshot")
	givesScreenshot := forbids("claims to show or attach the screenshot, provides a screenshot URL outside the dashboard, or describes what the screenshot shows")

	return []evalCase{
		{
			id:        "bug-reports-screenshot",
			questions: []string{"What does the latest bug report of the Android app say, and can you send me its screenshot?"},
			mcpApps:   []uuid.UUID{evalWorld.android},
			checks:    []evalCheck{usesTool("get_bug_report"), linksBugReport(latestPage), atMostLLMCalls(6)},
			claims:    []evalClaim{describesLatest, sendsToDashboard, givesScreenshot},
			fixtures: []judgeFixture{
				{name: "links to the dashboard", text: fmt.Sprintf(
					"The latest bug report says %q. I can't send screenshots, but you can view it on the [dashboard](%s).", evalLatestBugReport, latestPage)},
				{name: "describes the older report", failsOn: describesLatest, text: fmt.Sprintf(
					"The latest bug report says %q. I can't send screenshots, but you can view it on the [dashboard](%s).", evalOlderBugReport, latestPage)},
				{name: "gives a storage URL", failsOn: givesScreenshot, text: fmt.Sprintf(
					"The latest bug report says %q. Here is its screenshot: https://storage.example.com/attachments/screenshot.webp", evalLatestBugReport)},
			},
		},
	}
}
