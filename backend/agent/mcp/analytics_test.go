//go:build integration

package mcp

import (
	"testing"
	"time"

	"backend/libs/posthog"
	"backend/testinfra"
)

func TestFireMCPQueryEvent(t *testing.T) {
	stub := testinfra.StartPostHogStub(t)
	posthog.Init("phc_test_key", stub.URL)
	t.Cleanup(posthog.Close)

	fireMCPQueryEvent("user-1", "get_crashes", 1500*time.Millisecond, false)
	posthog.Close()

	evt, found := stub.FindEvent("mcp_query_made")
	if !found {
		t.Fatal("mcp_query_made event not captured")
	}
	if evt["distinct_id"] != "user-1" {
		t.Errorf("distinct_id = %v, want user-1", evt["distinct_id"])
	}
	props, _ := evt["properties"].(map[string]any)
	want := map[string]any{
		"schema_version": "v1",
		"tool_name":      "get_crashes",
		"duration_ms":    float64(1500),
		"success":        false,
		"feature_area":   "mcp",
		"entry_point":    "mcp",
	}
	for k, v := range want {
		if props[k] != v {
			t.Errorf("%s = %v, want %v", k, props[k], v)
		}
	}
}
