//go:build integration

package agent

import (
	"testing"
	"time"

	"backend/libs/posthog"
	"backend/testinfra"
)

func TestFireAgentQueryEvent(t *testing.T) {
	stub := testinfra.StartPostHogStub(t)
	posthog.Init("phc_test_key", stub.URL)
	t.Cleanup(posthog.Close)

	fireAgentQueryEvent("user-1", agentQueryEvent{
		appIDs:                "app-1,app-2",
		teamID:                "team-1",
		conversationID:        "conv-1",
		continued:             true,
		entryPoint:            "slack",
		llmCalls:              3,
		promptTokens:          100,
		completionTokens:      20,
		reasoningTokens:       5,
		cacheReadTokens:       40,
		cacheWriteTokens:      10,
		budgetExhaustedAnswer: true,
		duration:              1500 * time.Millisecond,
		success:               true,
	})
	posthog.Close()

	evt, found := stub.FindEvent("agent_query_made")
	if !found {
		t.Fatal("agent_query_made event not captured")
	}
	if evt["distinct_id"] != "user-1" {
		t.Errorf("distinct_id = %v, want user-1", evt["distinct_id"])
	}
	props, _ := evt["properties"].(map[string]any)
	want := map[string]any{
		"schema_version":          "v1",
		"app_ids":                 "app-1,app-2",
		"team_id":                 "team-1",
		"conversation_id":         "conv-1",
		"conversation_continued":  true,
		"llm_calls":               float64(3),
		"prompt_tokens":           float64(100),
		"completion_tokens":       float64(20),
		"reasoning_tokens":        float64(5),
		"cache_read_tokens":       float64(40),
		"cache_write_tokens":      float64(10),
		"budget_exhausted_answer": true,
		"duration_ms":             float64(1500),
		"success":                 true,
		"feature_area":            "agent",
		"entry_point":             "slack",
	}
	for k, v := range want {
		if props[k] != v {
			t.Errorf("%s = %v, want %v", k, props[k], v)
		}
	}
}
