//go:build integration

package handlers

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"backend/libs/posthog"
	"backend/testinfra"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func appNameInDB(ctx context.Context, t *testing.T, appID uuid.UUID) string {
	t.Helper()
	var name string
	if err := th.PgPool.QueryRow(ctx,
		`SELECT app_name FROM apps WHERE id = $1`, appID).Scan(&name); err != nil {
		t.Fatalf("read app name: %v", err)
	}
	return name
}

func newRenameAppContext(callerID string, appID uuid.UUID, body string) (*gin.Context, *httptest.ResponseRecorder) {
	c, w := newTestGinContext("PATCH", "/apps/"+appID.String()+"/rename", bytes.NewBufferString(body))
	c.Set("userId", callerID)
	c.Params = gin.Params{{Key: "id", Value: appID.String()}}
	return c, w
}

func TestRenameApp(t *testing.T) {
	ctx := context.Background()

	t.Run("owner can rename an app", func(t *testing.T) {
		defer cleanupAll(ctx, t)

		ownerID, teamID := seedTeamAndMemberWithRole(t, ctx, "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 90)
		seedAPIKey(ctx, t, appID, "msrsh", "key-value", "checksum", false, nil, time.Now())

		c, w := newRenameAppContext(ownerID, appID, `{"name":"renamed-app"}`)
		h.RenameApp(c)

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body: %s", w.Code, w.Body.String())
		}
		if got := appNameInDB(ctx, t, appID); got != "renamed-app" {
			t.Errorf("app name = %q, want renamed-app", got)
		}
	})

	t.Run("missing name gets 400", func(t *testing.T) {
		defer cleanupAll(ctx, t)

		ownerID, teamID := seedTeamAndMemberWithRole(t, ctx, "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 90)

		c, w := newRenameAppContext(ownerID, appID, `{}`)
		h.RenameApp(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400, body: %s", w.Code, w.Body.String())
		}
	})

	t.Run("name longer than 256 characters gets 400", func(t *testing.T) {
		defer cleanupAll(ctx, t)

		ownerID, teamID := seedTeamAndMemberWithRole(t, ctx, "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 90)

		body := fmt.Sprintf(`{"name":%q}`, strings.Repeat("a", 257))
		c, w := newRenameAppContext(ownerID, appID, body)
		h.RenameApp(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400, body: %s", w.Code, w.Body.String())
		}
	})

	t.Run("a body-supplied id cannot redirect the rename", func(t *testing.T) {
		defer cleanupAll(ctx, t)

		ownerID, teamID := seedTeamAndMemberWithRole(t, ctx, "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 90)

		// an app in a team the caller has nothing to do with
		otherTeamID := uuid.New()
		seedTeam(ctx, t, otherTeamID, "other-team")
		victimAppID := uuid.New()
		seedApp(ctx, t, victimAppID, otherTeamID, 90)

		body := fmt.Sprintf(`{"id":%q,"name":"hacked"}`, victimAppID)
		c, w := newRenameAppContext(ownerID, appID, body)
		h.RenameApp(c)

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body: %s", w.Code, w.Body.String())
		}
		if got := appNameInDB(ctx, t, appID); got != "hacked" {
			t.Errorf("url app name = %q, want hacked (url id wins)", got)
		}
		if got := appNameInDB(ctx, t, victimAppID); got == "hacked" {
			t.Errorf("victim app was renamed via body id, want untouched")
		}
	})
}

func TestCreateAppRejectsLongName(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)

	userID, teamID := seedTeamAndMemberWithRole(t, ctx, "owner")
	body := fmt.Sprintf(`{"name":%q}`, strings.Repeat("a", 257))
	c, w := newTestGinContext("POST", "/teams/"+teamID.String()+"/apps", bytes.NewBufferString(body))
	c.Set("userId", userID)
	c.Params = gin.Params{{Key: "id", Value: teamID.String()}}
	h.CreateApp(c)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body: %s", w.Code, w.Body.String())
	}
}

func TestCreateAppRecordsAppCreated(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)
	orig := deps.Config.BillingEnabled
	deps.Config.BillingEnabled = false
	t.Cleanup(func() { deps.Config.BillingEnabled = orig })

	stub := testinfra.StartPostHogStub(t)
	posthog.Init("phc_test_key", stub.URL)
	t.Cleanup(posthog.Close)

	userID, teamID := seedTeamAndMemberWithRole(t, ctx, "owner")
	c, w := newTestGinContext("POST", "/teams/"+teamID.String()+"/apps", bytes.NewReader([]byte(`{"name":"test-app","retention":365}`)))
	c.Set("userId", userID)
	c.Params = gin.Params{{Key: "id", Value: teamID.String()}}
	h.CreateApp(c)
	posthog.Close()

	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201, body: %s", w.Code, w.Body.String())
	}
	evt, found := stub.FindEvent("app_created")
	if !found {
		t.Fatal("app_created event not captured")
	}
	if evt["distinct_id"] != userID {
		t.Errorf("distinct_id = %v, want %s", evt["distinct_id"], userID)
	}
	props, _ := evt["properties"].(map[string]any)
	if appID := getFirstAppID(ctx, t, teamID); props["app_id"] != appID.String() {
		t.Errorf("app_id = %v, want %s", props["app_id"], appID)
	}
	testinfra.ExpectPostHogTeamGroup(t, props, teamID)
}
