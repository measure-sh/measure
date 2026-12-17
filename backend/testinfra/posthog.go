package testinfra

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// PostHogStub is an HTTP server that records events from PostHog batch requests.
// Tests can point the PostHog client at its URL.
type PostHogStub struct {
	URL string

	mu     sync.Mutex
	events []map[string]any
}

// StartPostHogStub starts a PostHogStub and closes it when the test ends.
func StartPostHogStub(t *testing.T) *PostHogStub {
	t.Helper()
	stub := &PostHogStub{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		batch, _ := body["batch"].([]any)
		stub.mu.Lock()
		for _, m := range batch {
			if evt, ok := m.(map[string]any); ok {
				stub.events = append(stub.events, evt)
			}
		}
		stub.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	stub.URL = server.URL
	return stub
}

// FindEvent returns the first recorded event with the given name, if any.
func (s *PostHogStub) FindEvent(name string) (map[string]any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.events {
		if e["event"] == name {
			return e, true
		}
	}
	return nil, false
}

// HasEvent reports whether an event with the given name was recorded.
func (s *PostHogStub) HasEvent(name string) bool {
	_, ok := s.FindEvent(name)
	return ok
}

// ExpectPostHogTeamGroup fails the test if the properties do not associate the
// event with the given team in PostHog.
func ExpectPostHogTeamGroup(t *testing.T, props map[string]any, teamID uuid.UUID) {
	t.Helper()
	groups, _ := props["$groups"].(map[string]any)
	if groups["team"] != teamID.String() {
		t.Errorf("$groups.team = %v, want %s", groups["team"], teamID.String())
	}
}
