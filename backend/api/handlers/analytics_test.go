//go:build integration

package handlers

import (
	"context"
	"testing"

	"backend/libs/posthog"
	"backend/testinfra"

	"github.com/google/uuid"
)

func TestFireAppCreatedEvent(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)

	stub := testinfra.StartPostHogStub(t)
	posthog.Init("phc_test_key", stub.URL)
	t.Cleanup(posthog.Close)

	teamID := uuid.New()
	appID := uuid.New()
	userID := uuid.New().String()
	seedUser(ctx, t, userID, "creator@example.com")

	fireAppCreatedEvent(ctx, deps.PgPool, userID, teamID, appID)
	posthog.Close()

	evt, found := stub.FindEvent("app_created")
	if !found {
		t.Fatal("app_created event not captured")
	}
	if evt["distinct_id"] != userID {
		t.Errorf("distinct_id = %v, want %s", evt["distinct_id"], userID)
	}
	props, _ := evt["properties"].(map[string]any)
	if props["schema_version"] != "v1" {
		t.Errorf("schema_version = %v, want v1", props["schema_version"])
	}
	if props["team_id"] != teamID.String() {
		t.Errorf("team_id = %v, want %s", props["team_id"], teamID)
	}
	if props["app_id"] != appID.String() {
		t.Errorf("app_id = %v, want %s", props["app_id"], appID)
	}
	if v, ok := props["time_since_signup_minutes"].(float64); !ok || v < 0 {
		t.Errorf("time_since_signup_minutes = %v, want a non-negative number", props["time_since_signup_minutes"])
	}
	testinfra.ExpectPostHogTeamGroup(t, props, teamID)
}
