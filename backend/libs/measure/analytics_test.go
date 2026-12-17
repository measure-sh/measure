//go:build integration

package measure

import (
	"context"
	"testing"

	"backend/libs/autumn"
	"backend/libs/posthog"
	"backend/testinfra"

	"github.com/google/uuid"
)

func newTestSub(planID string, startedAt int64) autumn.Subscription {
	return autumn.Subscription{PlanID: planID, StartedAt: startedAt}
}

func TestFireTeamCreatedEvent(t *testing.T) {
	stub := testinfra.StartPostHogStub(t)
	posthog.Init("phc_test_key", stub.URL)
	t.Cleanup(posthog.Close)

	userID := uuid.New().String()
	teamID := uuid.New()
	teamName := "Acme"

	FireTeamCreatedEvent(context.Background(), &User{ID: &userID}, &Team{ID: &teamID, Name: &teamName}, true)
	posthog.Close()

	evt, found := stub.FindEvent("team_created")
	if !found {
		t.Fatal("team_created event not captured")
	}
	if evt["distinct_id"] != userID {
		t.Errorf("distinct_id = %v, want %s", evt["distinct_id"], userID)
	}
	props, _ := evt["properties"].(map[string]any)
	if props["schema_version"] != "v2" {
		t.Errorf("schema_version = %v, want v2", props["schema_version"])
	}
	if props["team_id"] != teamID.String() {
		t.Errorf("team_id = %v, want %s", props["team_id"], teamID)
	}
	if props["team_name"] != teamName {
		t.Errorf("team_name = %v, want %s", props["team_name"], teamName)
	}
	if props["is_default_team"] != true {
		t.Errorf("is_default_team = %v, want true", props["is_default_team"])
	}
	testinfra.ExpectPostHogTeamGroup(t, props, teamID)
}

func TestFireNonDefaultTeamJoinedEvent(t *testing.T) {
	stub := testinfra.StartPostHogStub(t)
	posthog.Init("phc_test_key", stub.URL)
	t.Cleanup(posthog.Close)

	userID := uuid.New().String()
	teamID := uuid.New()

	FireNonDefaultTeamJoinedEvent(userID, teamID)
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

func TestFirePurchaseEvent(t *testing.T) {
	teamID := uuid.New()
	owner := TeamOwner{UserID: uuid.New().String(), Email: "owner@example.com"}
	const customerID = "cust-purchase"
	const startedAt = int64(1700000000000)

	t.Run("fires for Pro plan with full payload", func(t *testing.T) {
		stub := testinfra.StartPostHogStub(t)
		posthog.Init("phc_test_key", stub.URL)
		t.Cleanup(posthog.Close)

		firePurchaseEvent(teamID, owner, customerID, newTestSub(AutumnPlanPro, startedAt))
		posthog.Close()

		evt, found := stub.FindEvent("purchase")
		if !found {
			t.Fatal("purchase event not captured")
		}
		if evt["distinct_id"] != owner.UserID {
			t.Errorf("distinct_id = %v, want %s", evt["distinct_id"], owner.UserID)
		}
		props, _ := evt["properties"].(map[string]any)
		if v, _ := props["revenue"].(float64); v != 600 {
			t.Errorf("revenue = %v, want 600", props["revenue"])
		}
		if props["currency"] != "USD" {
			t.Errorf("currency = %v, want USD", props["currency"])
		}
		if props["product"] != AutumnPlanPro {
			t.Errorf("product = %v, want %s", props["product"], AutumnPlanPro)
		}
		if props["contract_length"] != "monthly" {
			t.Errorf("contract_length = %v, want monthly", props["contract_length"])
		}
		if props["schema_version"] != "v1" {
			t.Errorf("schema_version = %v, want v1", props["schema_version"])
		}
		wantSubID := customerID + ":" + AutumnPlanPro + ":1700000000000"
		if props["subscription_id"] != wantSubID {
			t.Errorf("subscription_id = %v, want %s", props["subscription_id"], wantSubID)
		}
		testinfra.ExpectPostHogTeamGroup(t, props, teamID)
	})

	t.Run("skips for Free plan", func(t *testing.T) {
		stub := testinfra.StartPostHogStub(t)
		posthog.Init("phc_test_key", stub.URL)
		t.Cleanup(posthog.Close)

		firePurchaseEvent(teamID, owner, customerID, newTestSub(AutumnPlanFree, startedAt))
		posthog.Close()

		if stub.HasEvent("purchase") {
			t.Error("purchase event should not fire for Free plan")
		}
	})

	t.Run("skips for plan with no price-map entry", func(t *testing.T) {
		stub := testinfra.StartPostHogStub(t)
		posthog.Init("phc_test_key", stub.URL)
		t.Cleanup(posthog.Close)

		firePurchaseEvent(teamID, owner, customerID, newTestSub("measure_enterprise_custom", startedAt))
		posthog.Close()

		if stub.HasEvent("purchase") {
			t.Error("purchase event should not fire when plan has no price-map entry")
		}
	})
}

func TestFireSubscriptionUpgradedEvent(t *testing.T) {
	teamID := uuid.New()
	owner := TeamOwner{UserID: uuid.New().String(), Email: "owner@example.com"}
	const customerID = "cust-upgrade"
	const startedAt = int64(1700000000000)

	t.Run("fires for Pro plan with full payload", func(t *testing.T) {
		stub := testinfra.StartPostHogStub(t)
		posthog.Init("phc_test_key", stub.URL)
		t.Cleanup(posthog.Close)

		fireSubscriptionUpgradedEvent(teamID, owner, customerID, newTestSub(AutumnPlanPro, startedAt))
		posthog.Close()

		evt, found := stub.FindEvent("subscription_upgraded")
		if !found {
			t.Fatal("subscription_upgraded event not captured")
		}
		if evt["distinct_id"] != owner.UserID {
			t.Errorf("distinct_id = %v, want %s", evt["distinct_id"], owner.UserID)
		}
		props, _ := evt["properties"].(map[string]any)
		if v, _ := props["revenue"].(float64); v != 600 {
			t.Errorf("revenue = %v, want 600", props["revenue"])
		}
		if props["currency"] != "USD" {
			t.Errorf("currency = %v, want USD", props["currency"])
		}
		if props["product"] != AutumnPlanPro {
			t.Errorf("product = %v, want %s", props["product"], AutumnPlanPro)
		}
		if props["schema_version"] != "v1" {
			t.Errorf("schema_version = %v, want v1", props["schema_version"])
		}
		wantSubID := customerID + ":" + AutumnPlanPro + ":1700000000000"
		if props["subscription_id"] != wantSubID {
			t.Errorf("subscription_id = %v, want %s", props["subscription_id"], wantSubID)
		}
		testinfra.ExpectPostHogTeamGroup(t, props, teamID)
	})

	t.Run("skips for Free plan", func(t *testing.T) {
		stub := testinfra.StartPostHogStub(t)
		posthog.Init("phc_test_key", stub.URL)
		t.Cleanup(posthog.Close)

		fireSubscriptionUpgradedEvent(teamID, owner, customerID, newTestSub(AutumnPlanFree, startedAt))
		posthog.Close()

		if stub.HasEvent("subscription_upgraded") {
			t.Error("subscription_upgraded should not fire for Free plan")
		}
	})
}

func TestFireSubscriptionDowngradedEvent(t *testing.T) {
	teamID := uuid.New()
	owner := TeamOwner{UserID: uuid.New().String(), Email: "owner@example.com"}
	const customerID = "cust-downgrade"
	const startedAt = int64(1700000000000)

	stub := testinfra.StartPostHogStub(t)
	posthog.Init("phc_test_key", stub.URL)
	t.Cleanup(posthog.Close)

	fireSubscriptionDowngradedEvent(teamID, owner, customerID, newTestSub(AutumnPlanFree, startedAt))
	posthog.Close()

	evt, found := stub.FindEvent("subscription_downgraded")
	if !found {
		t.Fatal("subscription_downgraded event not captured")
	}
	if evt["distinct_id"] != owner.UserID {
		t.Errorf("distinct_id = %v, want %s", evt["distinct_id"], owner.UserID)
	}
	props, _ := evt["properties"].(map[string]any)
	if props["product"] != AutumnPlanFree {
		t.Errorf("product = %v, want %s", props["product"], AutumnPlanFree)
	}
	if props["schema_version"] != "v1" {
		t.Errorf("schema_version = %v, want v1", props["schema_version"])
	}
	wantSubID := customerID + ":" + AutumnPlanFree + ":1700000000000"
	if props["subscription_id"] != wantSubID {
		t.Errorf("subscription_id = %v, want %s", props["subscription_id"], wantSubID)
	}
	testinfra.ExpectPostHogTeamGroup(t, props, teamID)
}
