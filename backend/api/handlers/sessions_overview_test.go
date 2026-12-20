//go:build integration

package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// seedNormalSession seeds a session with a session_start event plus a
// screen view event, so it survives the "session_start-only" Having filter
// on the sessions CTE.
func seedNormalSession(ctx context.Context, t *testing.T, teamID, appID, sessionID, userID string, ts time.Time) {
	t.Helper()
	seedSessionStartEvent(ctx, t, teamID, appID, sessionID, userID, ts)
	seedScreenViewInSession(ctx, t, teamID, appID, sessionID, "home", ts.Add(time.Second))
}

func newSessionsOverviewContext(callerID string, appID uuid.UUID, rawQuery string) (*gin.Context, *httptest.ResponseRecorder) {
	path := "/apps/" + appID.String() + "/sessions"
	if rawQuery != "" {
		path += "?" + rawQuery
	}
	c, w := newTestGinContext("GET", path, nil)
	c.Set("userId", callerID)
	c.Params = gin.Params{{Key: "id", Value: appID.String()}}
	return c, w
}

func newSessionsPlotInstancesContext(callerID string, appID uuid.UUID, rawQuery string) (*gin.Context, *httptest.ResponseRecorder) {
	path := "/apps/" + appID.String() + "/sessions/plots/instances"
	if rawQuery != "" {
		path += "?" + rawQuery
	}
	c, w := newTestGinContext("GET", path, nil)
	c.Set("userId", callerID)
	c.Params = gin.Params{{Key: "id", Value: appID.String()}}
	return c, w
}

// fixed reference instant for seeded session timestamps, matched by an
// explicit from/to query range rather than relying on real wall-clock "now"
// & the handler's default lookback window.
var sessionsOverviewTestTime = time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)

func sessionsOverviewTimeRangeQuery() string {
	from := sessionsOverviewTestTime.Add(-time.Hour).Format("2006-01-02T15:04:05.000Z")
	to := sessionsOverviewTestTime.Add(time.Hour).Format("2006-01-02T15:04:05.000Z")
	return "from=" + from + "&to=" + to
}

func TestGetSessionsOverview(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)

	ownerID, teamID := seedTeamAndMemberWithRole(t, ctx, "owner")
	appID := uuid.New()
	seedApp(ctx, t, appID, teamID, 90)

	now := sessionsOverviewTestTime
	sessionStartOnlyID := uuid.New()
	normalSessionID := uuid.New()
	seedSessionStartEvent(ctx, t, teamID.String(), appID.String(), sessionStartOnlyID.String(), "user-a", now)
	seedNormalSession(ctx, t, teamID.String(), appID.String(), normalSessionID.String(), "user-b", now)
	c, w := newSessionsOverviewContext(ownerID, appID, sessionsOverviewTimeRangeQuery())
	h.GetSessionsOverview(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body: %s", w.Code, w.Body.String())
	}

	var body struct {
		Results []struct {
			SessionID string `json:"session_id"`
		} `json:"results"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}

	var gotIDs []string
	for _, r := range body.Results {
		gotIDs = append(gotIDs, r.SessionID)
	}

	foundNormal := false
	for _, id := range gotIDs {
		if id == normalSessionID.String() {
			foundNormal = true
		}
		if id == sessionStartOnlyID.String() {
			t.Errorf("results contains session_start-only session %q, want it filtered out", id)
		}
	}
	if !foundNormal {
		t.Errorf("results = %v, want to contain normal session %q", gotIDs, normalSessionID.String())
	}

	t.Run("a filter expression narrows the results", func(t *testing.T) {
		crashSessionID := uuid.New()
		seedIssueEventInSession(ctx, t, teamID.String(), appID.String(), crashSessionID.String(), "exception", "sessions-overview-fp", false, now)

		c, w := newSessionsOverviewContext(ownerID, appID, sessionsOverviewTimeRangeQuery()+"&filter_expr=session_events:in:[fatal_error]")
		h.GetSessionsOverview(c)

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body: %s", w.Code, w.Body.String())
		}

		var body struct {
			Results []struct {
				SessionID string `json:"session_id"`
			} `json:"results"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if len(body.Results) != 1 || body.Results[0].SessionID != crashSessionID.String() {
			t.Errorf("results = %v, want only the crash session %q", body.Results, crashSessionID.String())
		}
	})

	t.Run("a duration filter measures the session across its rows", func(t *testing.T) {
		longSessionID := uuid.New()
		seedSessionStartEvent(ctx, t, teamID.String(), appID.String(), longSessionID.String(), "user-c", now)
		seedScreenViewInSession(ctx, t, teamID.String(), appID.String(), longSessionID.String(), "home", now.Add(7*time.Minute))

		c, w := newSessionsOverviewContext(ownerID, appID, sessionsOverviewTimeRangeQuery()+"&filter_expr="+url.QueryEscape("session_duration_minutes:gt:5 AND session_duration_minutes:lt:10"))
		h.GetSessionsOverview(c)

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body: %s", w.Code, w.Body.String())
		}

		var body struct {
			Results []struct {
				SessionID string `json:"session_id"`
			} `json:"results"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if len(body.Results) != 1 || body.Results[0].SessionID != longSessionID.String() {
			t.Errorf("results = %v, want only the long session %q", body.Results, longSessionID.String())
		}
	})

	t.Run("a filter expression on a key the entity does not have is refused", func(t *testing.T) {
		c, w := newSessionsOverviewContext(ownerID, appID, sessionsOverviewTimeRangeQuery()+"&filter_expr=span_status:in:error")
		h.GetSessionsOverview(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400, body: %s", w.Code, w.Body.String())
		}

		var body struct {
			Error  string `json:"error"`
			Issues []struct {
				Message string `json:"message"`
			} `json:"filter_expr_issues"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if body.Error != "invalid_filter_expr" || len(body.Issues) != 1 {
			t.Fatalf("want one filter expression issue, got %s", w.Body.String())
		}
		if !strings.Contains(body.Issues[0].Message, "span_status") {
			t.Errorf("want the unknown key named, got %q", body.Issues[0].Message)
		}
	})
}

func TestGetSessionsOverviewPlotInstances(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)

	ownerID, teamID := seedTeamAndMemberWithRole(t, ctx, "owner")
	appID := uuid.New()
	seedApp(ctx, t, appID, teamID, 90)

	now := sessionsOverviewTestTime
	sessionStartOnlyID := uuid.New()
	normalSessionID := uuid.New()
	seedSessionStartEvent(ctx, t, teamID.String(), appID.String(), sessionStartOnlyID.String(), "user-a", now)
	seedNormalSession(ctx, t, teamID.String(), appID.String(), normalSessionID.String(), "user-b", now)
	c, w := newSessionsPlotInstancesContext(ownerID, appID, "timezone=Etc/UTC&"+sessionsOverviewTimeRangeQuery())
	h.GetSessionsOverviewPlotInstances(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body: %s", w.Code, w.Body.String())
	}

	var body []struct {
		ID   string `json:"id"`
		Data []struct {
			Datetime  string `json:"datetime"`
			Instances uint64 `json:"instances"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}

	var totalInstances uint64
	for _, entry := range body {
		for _, d := range entry.Data {
			totalInstances += d.Instances
		}
	}

	// only the normal session counts; the session_start-only session must
	// not inflate the instance count.
	if totalInstances != 1 {
		t.Errorf("total instances = %d, want 1", totalInstances)
	}
}

// seedEventOfType inserts one event of the given type with the minimal
// attributes the sessions MV needs.
func seedEventOfType(ctx context.Context, t *testing.T, teamID, appID, sessionID, eventType string, ts time.Time) {
	t.Helper()
	query := fmt.Sprintf(
		`INSERT INTO measure.events (id, type, session_id, app_id, team_id, timestamp, user_triggered, `+
			"`attribute.installation_id`, `attribute.app_version`, `attribute.app_build`, "+
			"`attribute.app_unique_id`, `attribute.measure_sdk_version`) "+
			`VALUES ('%s', '%s', '%s', '%s', '%s', '%s', false, '%s', 'v1', '1', 'com.test', '0.1')`,
		uuid.New().String(), eventType, sessionID, appID, teamID,
		ts.UTC().Format("2006-01-02 15:04:05"), uuid.New().String())
	if err := th.ChConn.Exec(ctx, query); err != nil {
		t.Fatalf("seed %s event: %v", eventType, err)
	}
}

// TestSessionsExcludeLaunchOnly covers the stop-gap filter hiding sessions
// with only launch & lifecycle events. Delete with the filter.
func TestSessionsExcludeLaunchOnly(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)

	ownerID, teamID := seedTeamAndMemberWithRole(t, ctx, "owner")
	appID := uuid.New()
	seedApp(ctx, t, appID, teamID, 90)

	now := sessionsOverviewTestTime
	launchOnlyID, launchPlusRealID, normalID := uuid.New(), uuid.New(), uuid.New()
	seed := func(sessionID uuid.UUID, types ...string) {
		for i, typ := range types {
			seedEventOfType(ctx, t, teamID.String(), appID.String(), sessionID.String(), typ, now.Add(time.Duration(i)*time.Second))
		}
	}
	seed(launchOnlyID, "session_start", "lifecycle_app", "cold_launch", "warm_launch", "hot_launch")
	seed(launchPlusRealID, "session_start", "cold_launch", "screen_view")
	seedNormalSession(ctx, t, teamID.String(), appID.String(), normalID.String(), "user-c", now)

	t.Run("list", func(t *testing.T) {
		c, w := newSessionsOverviewContext(ownerID, appID, sessionsOverviewTimeRangeQuery())
		h.GetSessionsOverview(c)
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body: %s", w.Code, w.Body.String())
		}
		var body struct {
			Results []struct {
				SessionID string `json:"session_id"`
			} `json:"results"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		got := map[string]bool{}
		for _, r := range body.Results {
			got[r.SessionID] = true
		}
		if len(got) != 2 || !got[launchPlusRealID.String()] || !got[normalID.String()] {
			t.Errorf("session ids = %v, want exactly {%s, %s}", got, launchPlusRealID, normalID)
		}
	})

	t.Run("plot", func(t *testing.T) {
		c, w := newSessionsPlotInstancesContext(ownerID, appID, "timezone=Etc/UTC&"+sessionsOverviewTimeRangeQuery())
		h.GetSessionsOverviewPlotInstances(c)
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body: %s", w.Code, w.Body.String())
		}
		var body []struct {
			Data []struct {
				Instances uint64 `json:"instances"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		var total uint64
		for _, e := range body {
			for _, d := range e.Data {
				total += d.Instances
			}
		}
		if total != 2 {
			t.Errorf("total instances = %d, want 2", total)
		}
	})
}
