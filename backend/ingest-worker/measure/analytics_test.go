//go:build integration

package measure

import (
	"context"
	"testing"

	"backend/libs/posthog"
	"backend/testinfra"

	"github.com/google/uuid"
)

func TestFireFirstIngestionEvents(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)

	stub := testinfra.StartPostHogStub(t)
	posthog.Init("phc_test_key", stub.URL)
	t.Cleanup(posthog.Close)

	teamID := uuid.New()
	appID := uuid.New()
	ownerID := uuid.New().String()
	seedTeam(ctx, t, teamID, "test-team")
	th.SeedUser(ctx, t, ownerID, "owner@example.com")
	th.SeedTeamMembership(ctx, t, teamID.String(), ownerID, "owner")

	fireFirstIngestionEvents(ctx, appID, teamID, "android")
	posthog.Close()

	evt, found := stub.FindEvent("first_event_ingested")
	if !found {
		t.Fatal("first_event_ingested event not captured")
	}
	if evt["distinct_id"] != ownerID {
		t.Errorf("distinct_id = %v, want %s", evt["distinct_id"], ownerID)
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
	if props["app_platform"] != "android" {
		t.Errorf("app_platform = %v, want android", props["app_platform"])
	}
	if v, ok := props["time_since_signup_minutes"].(float64); !ok || v < 0 {
		t.Errorf("time_since_signup_minutes = %v, want a non-negative number", props["time_since_signup_minutes"])
	}
	testinfra.ExpectPostHogTeamGroup(t, props, teamID)
}
