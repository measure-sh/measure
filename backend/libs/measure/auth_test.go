//go:build integration

package measure

import (
	"context"
	"testing"
	"time"

	"backend/libs/posthog"
	"backend/testinfra"

	"github.com/google/uuid"
)

func TestAddNewUserToInvitedTeamsRecordsNonDefaultTeamJoined(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)

	stub := testinfra.StartPostHogStub(t)
	posthog.Init("phc_test_key", stub.URL)
	t.Cleanup(posthog.Close)

	teamID := uuid.New()
	seedTeam(ctx, t, teamID, testTeamName)
	inviterID := uuid.New().String()
	seedUser(ctx, t, inviterID, "inviter@example.com")
	seedInviteAt(ctx, t, uuid.New(), teamID, inviterID, "developer", "invitee@example.com", time.Now())
	userID := uuid.New().String()
	seedUser(ctx, t, userID, "invitee@example.com")

	if err := AddNewUserToInvitedTeams(ctx, deps.PgPool, userID, "invitee@example.com"); err != nil {
		t.Fatalf("AddNewUserToInvitedTeams: %v", err)
	}
	posthog.Close()

	evt, found := stub.FindEvent("non_default_team_joined")
	if !found {
		t.Fatal("non_default_team_joined event not captured")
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
	set, _ := props["$set"].(map[string]any)
	if set["non_default_team_joined"] != true {
		t.Errorf("$set.non_default_team_joined = %v, want true", set["non_default_team_joined"])
	}
	testinfra.ExpectPostHogTeamGroup(t, props, teamID)
}
