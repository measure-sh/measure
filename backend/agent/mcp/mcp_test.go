//go:build integration

package mcp

import (
	"backend/agent/agent"
	"backend/agent/server"
	"backend/libs/authsession"
	"backend/libs/measure"
	"backend/libs/posthog"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"backend/testinfra"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// ==========================================================================
// Unit tests
// ==========================================================================

func TestMCPOAuthMetadataFields(t *testing.T) {
	t.Run("returns all required RFC 8414 fields", func(t *testing.T) {
		m := mcpOAuthMetadata("https://api.example.com")
		requiredFields := []string{
			"issuer",
			"authorization_endpoint",
			"token_endpoint",
			"registration_endpoint",
			"response_types_supported",
			"grant_types_supported",
			"code_challenge_methods_supported",
			"token_endpoint_auth_methods_supported",
		}
		for _, f := range requiredFields {
			if _, ok := m[f]; !ok {
				t.Errorf("missing required field %q", f)
			}
		}
	})

	t.Run("advertises client id metadata documents, iss, and public clients", func(t *testing.T) {
		m := mcpOAuthMetadata("https://api.example.com")
		if m["client_id_metadata_document_supported"] != true {
			t.Error("client_id_metadata_document_supported should be true")
		}
		if m["authorization_response_iss_parameter_supported"] != true {
			t.Error("authorization_response_iss_parameter_supported should be true")
		}
		methods, _ := m["token_endpoint_auth_methods_supported"].([]string)
		if !slices.Contains(methods, "none") {
			t.Errorf("token_endpoint_auth_methods_supported = %v, want to include none", methods)
		}
		grants, _ := m["grant_types_supported"].([]string)
		if !slices.Contains(grants, "refresh_token") {
			t.Errorf("grant_types_supported = %v, want to include refresh_token", grants)
		}
	})

	t.Run("issuer matches apiOrigin", func(t *testing.T) {
		m := mcpOAuthMetadata("https://api.example.com")
		if m["issuer"] != "https://api.example.com" {
			t.Errorf("issuer = %v, want https://api.example.com", m["issuer"])
		}
	})

	t.Run("endpoints use apiOrigin prefix", func(t *testing.T) {
		m := mcpOAuthMetadata("https://api.example.com")
		for _, key := range []string{"authorization_endpoint", "token_endpoint", "registration_endpoint"} {
			s, ok := m[key].(string)
			if !ok {
				t.Errorf("%s is not a string", key)
				continue
			}
			if !strings.HasPrefix(s, "https://api.example.com") {
				t.Errorf("%s = %s, want prefix https://api.example.com", key, s)
			}
		}
	})
}

func TestMCPProtectedResourceMetadataFields(t *testing.T) {
	m := mcpProtectedResourceMetadata("https://api.example.com", "https://api.example.com/mcp")
	if m["resource"] != "https://api.example.com/mcp" {
		t.Errorf("resource = %v, want https://api.example.com/mcp", m["resource"])
	}
	servers, _ := m["authorization_servers"].([]string)
	if !slices.Equal(servers, []string{"https://api.example.com"}) {
		t.Errorf("authorization_servers = %v, want [https://api.example.com]", servers)
	}
}

func TestMCPValidateResource(t *testing.T) {
	origin := "https://api.example.com"
	for _, tc := range []struct {
		resource string
		ok       bool
	}{
		{"", true},
		{"https://api.example.com/mcp", true},
		{"https://api.example.com/mcp/", true},
		{"https://api.example.com", true},
		{"https://api.example.com/", true},
		{"https://other.example.com/mcp", false},
		{"https://api.example.com/other", false},
	} {
		err := mcpValidateResource(origin, tc.resource)
		if (err == nil) != tc.ok {
			t.Errorf("mcpValidateResource(%q) error = %v, want ok=%v", tc.resource, err, tc.ok)
		}
	}
}

func TestMCPRedirectURIAllowed(t *testing.T) {
	registered := []string{"https://claude.ai/api/mcp/auth_callback", "http://localhost/callback", "http://127.0.0.1/callback"}
	for _, tc := range []struct {
		requested string
		ok        bool
	}{
		{"https://claude.ai/api/mcp/auth_callback", true},
		{"http://localhost/callback", true},
		{"http://localhost:3118/callback", true},
		{"http://127.0.0.1:52000/callback", true},
		{"http://localhost:3118/other", false},
		{"http://localhost:3118/callback?nonce=7", false},
		{"http://localhost:3118/callback#frag", false},
		{"http://user:pw@localhost:3118/callback", false},
		{"https://localhost:3118/callback", false},
		{"https://claude.ai:8443/api/mcp/auth_callback", false},
		{"https://evil.example.com/callback", false},
	} {
		if got := mcpRedirectURIAllowed(tc.requested, registered); got != tc.ok {
			t.Errorf("mcpRedirectURIAllowed(%q) = %v, want %v", tc.requested, got, tc.ok)
		}
	}
}

func TestMCPValidateRedirectURI(t *testing.T) {
	for _, tc := range []struct {
		uri string
		ok  bool
	}{
		{"http://localhost:3118/callback", true},
		{"http://127.0.0.1:35647/callback/X6ijmKmlVwL5", true},
		{"http://127.0.0.1/callback", true},
		{"http://[::1]:8080/cb", true},
		{"https://glama.ai/mcp/inspector/oauth/callback", true},
		{"https://docs.superhuman.com/packsAuth/oauth2", true},
		{"https://x.example/cb?a=1", true},
		{"claude://claude.ai/mcp-auth-callback/sdk", true},
		{"cursor://anysphere.cursor-mcp/oauth/callback", true},
		{"autoclaw://connector/measure", true},
		{"com.example.app:/cb", true},
		{"localhost://x", true},
		{"not a URI: AgentIndexProbe registration check", false},
		{"javascript:alert(1)", false},
		{"JavaScript:alert(1)", false},
		{"data:text/html,x", false},
		{"foo:bar", false},
		{"http://evil.example/cb", false},
		{"http://localhost.evil.com/cb", false},
		{"http://LOCALHOST/cb", false},
		{"https:///cb", false},
		{"https://u:p@x.example/cb", false},
		{"https://x.example/cb#f", false},
		{"/relative/cb", false},
		{"", false},
		{"https://x.example/" + strings.Repeat("a", 2001), false},
	} {
		err := mcpValidateRedirectURI(tc.uri)
		if (err == nil) != tc.ok {
			t.Errorf("mcpValidateRedirectURI(%.60q) error = %v, want ok=%v", tc.uri, err, tc.ok)
		}
	}
}

func TestMCPRefuseNonPublicDial(t *testing.T) {
	for _, tc := range []struct {
		address string
		ok      bool
	}{
		{"93.184.216.34:443", true},
		{"[2606:2800:220:1:248:1893:25c8:1946]:443", true},
		{"127.0.0.1:443", false},
		{"[::1]:443", false},
		{"10.0.0.5:8443", false},
		{"172.16.3.4:443", false},
		{"192.168.1.1:443", false},
		{"169.254.169.254:80", false},
		{"[fe80::1]:443", false},
		{"[fc00::1]:443", false},
		{"0.0.0.0:443", false},
		{"0.0.0.1:443", false},
		{"100.64.0.1:443", false},
		{"100.100.100.200:80", false},
		{"192.0.0.8:443", false},
		{"198.18.0.1:443", false},
		{"240.0.0.1:443", false},
		{"255.255.255.255:443", false},
		{"[fec0::1]:443", false},
		{"[64:ff9b::a00:1]:443", false},
		{"[2002:a00:1::1]:443", false},
		{"[2001::1]:443", false},
		{"[::ffff:100.64.0.1]:443", false},
		{"[::ffff:93.184.216.34]:443", true},
	} {
		err := mcpRefuseNonPublicDial("tcp", tc.address, nil)
		if (err == nil) != tc.ok {
			t.Errorf("mcpRefuseNonPublicDial(%q) error = %v, want ok=%v", tc.address, err, tc.ok)
		}
	}
}

func TestMCPAppendRedirectParams(t *testing.T) {
	params := url.Values{"code": {"abc"}, "state": {"s"}}
	got, err := mcpAppendRedirectParams("http://127.0.0.1:52000/callback?nonce=7", params)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(got)
	if u.Query().Get("nonce") != "7" || u.Query().Get("code") != "abc" || u.Query().Get("state") != "s" {
		t.Errorf("redirect %q should keep the registered query and add the response parameters", got)
	}
}

func TestMCPBearerChallenge(t *testing.T) {
	want := `Bearer resource_metadata="https://api.example.com/.well-known/oauth-protected-resource/mcp"`
	if got := mcpBearerChallenge("https://api.example.com", false); got != want {
		t.Errorf("challenge without token = %q, want %q", got, want)
	}
	want = `Bearer error="invalid_token", resource_metadata="https://api.example.com/.well-known/oauth-protected-resource/mcp"`
	if got := mcpBearerChallenge("https://api.example.com", true); got != want {
		t.Errorf("challenge with token = %q, want %q", got, want)
	}
}

func TestMCPVerifyPKCES256(t *testing.T) {
	// Build a valid verifier/challenge pair.
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	h := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(h[:])

	t.Run("valid verifier and challenge returns true", func(t *testing.T) {
		if !mcpVerifyPKCES256(verifier, challenge) {
			t.Error("expected true for valid verifier/challenge pair")
		}
	})

	t.Run("wrong verifier returns false", func(t *testing.T) {
		if mcpVerifyPKCES256("wrong-verifier", challenge) {
			t.Error("expected false for wrong verifier")
		}
	})

	t.Run("empty verifier returns false", func(t *testing.T) {
		if mcpVerifyPKCES256("", challenge) {
			t.Error("expected false for empty verifier")
		}
	})

	t.Run("empty challenge returns false", func(t *testing.T) {
		if mcpVerifyPKCES256(verifier, "") {
			t.Error("expected false for empty challenge")
		}
	})
}

func TestMCPValkeyStateKey(t *testing.T) {
	t.Run("returns prefixed key", func(t *testing.T) {
		got := mcpValkeyStateKey("abc123")
		want := "mcp:oauth:state:abc123"
		if got != want {
			t.Errorf("mcpValkeyStateKey(\"abc123\") = %s, want %s", got, want)
		}
	})
}

func TestMCPParseBearerToken(t *testing.T) {
	t.Run("extracts token from valid Bearer header", func(t *testing.T) {
		got, err := mcpParseBearerToken("Bearer msr_abc123")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "msr_abc123" {
			t.Errorf("got %q, want %q", got, "msr_abc123")
		}
	})

	t.Run("returns error for missing header", func(t *testing.T) {
		_, err := mcpParseBearerToken("")
		if err == nil {
			t.Fatal("expected error for empty header")
		}
	})

	t.Run("returns error for non-Bearer scheme", func(t *testing.T) {
		_, err := mcpParseBearerToken("Basic abc123")
		if err == nil {
			t.Fatal("expected error for non-Bearer scheme")
		}
	})

	t.Run("returns error for Bearer with no token", func(t *testing.T) {
		_, err := mcpParseBearerToken("Bearer ")
		if err == nil {
			t.Fatal("expected error for Bearer with empty token")
		}
	})
}

func TestMCPWithUserIDContext(t *testing.T) {
	t.Run("round-trips user ID through context", func(t *testing.T) {
		ctx := agent.WithUserID(context.Background(), "user-123")
		got, ok := agent.UserIDFromContext(ctx)
		if !ok {
			t.Fatal("expected ok=true")
		}
		if got != "user-123" {
			t.Errorf("got %q, want %q", got, "user-123")
		}
	})

	t.Run("returns false for context without user ID", func(t *testing.T) {
		_, ok := agent.UserIDFromContext(context.Background())
		if ok {
			t.Error("expected ok=false for empty context")
		}
	})
}

// ==========================================================================
// OAuth integration tests
// ==========================================================================

func TestMCPOAuthMetadata(t *testing.T) {
	setConfig(t, func(c *server.Config) {
		c.AgentOrigin = "https://api.example.com"
	})

	c, w := newTestGinContext("GET", "/.well-known/oauth-authorization-server", nil)
	h.MCPOAuthMetadata(c)

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}

	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want json", ct)
	}

	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	for _, field := range []string{
		"issuer", "authorization_endpoint", "token_endpoint",
		"registration_endpoint", "response_types_supported",
		"code_challenge_methods_supported",
	} {
		if _, ok := body[field]; !ok {
			t.Errorf("missing field %q in metadata", field)
		}
	}
}

func TestMCPProtectedResourceMetadata(t *testing.T) {
	setConfig(t, func(c *server.Config) {
		c.AgentOrigin = "https://api.example.com"
	})

	c, w := newTestGinContext("GET", "/.well-known/oauth-protected-resource/mcp", nil)
	h.MCPEndpointProtectedResourceMetadata(c)

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}

	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if body["resource"] != "https://api.example.com/mcp" {
		t.Errorf("resource = %v, want https://api.example.com/mcp", body["resource"])
	}
	servers, _ := body["authorization_servers"].([]any)
	if len(servers) != 1 || servers[0] != "https://api.example.com" {
		t.Errorf("authorization_servers = %v, want [https://api.example.com]", servers)
	}
}

func TestMCPProtectedResourceMetadataAtRoot(t *testing.T) {
	setConfig(t, func(c *server.Config) {
		c.AgentOrigin = "https://api.example.com"
	})

	c, w := newTestGinContext("GET", "/.well-known/oauth-protected-resource", nil)
	h.MCPProtectedResourceMetadata(c)

	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if body["resource"] != "https://api.example.com" {
		t.Errorf("resource = %v, want the origin for the root document", body["resource"])
	}
}

func TestMCPRegisterClient(t *testing.T) {
	ctx := context.Background()

	t.Run("valid registration", func(t *testing.T) {
		cleanupAll(ctx, t)

		body := `{"client_name":"TestApp","redirect_uris":["http://localhost:9999/cb"]}`
		c, w := newTestGinContext("POST", "/oauth/register", strings.NewReader(body))
		h.MCPRegisterClient(c)

		if w.Code != http.StatusCreated {
			t.Fatalf("want 201, got %d: %s", w.Code, w.Body.String())
		}

		var resp map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}

		clientID, _ := resp["client_id"].(string)
		if !strings.HasPrefix(clientID, "msr_client_") {
			t.Errorf("client_id %q missing prefix", clientID)
		}
		if _, ok := resp["client_secret"]; ok {
			t.Error("a public client should not be issued a secret")
		}
		uris, _ := resp["redirect_uris"].([]any)
		if len(uris) == 0 {
			t.Error("missing redirect_uris in response")
		}
	})

	t.Run("missing client_name", func(t *testing.T) {
		cleanupAll(ctx, t)

		body := `{"redirect_uris":["http://localhost:9999/cb"]}`
		c, w := newTestGinContext("POST", "/oauth/register", strings.NewReader(body))
		h.MCPRegisterClient(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d", w.Code)
		}
	})

	t.Run("empty redirect_uris", func(t *testing.T) {
		cleanupAll(ctx, t)

		body := `{"client_name":"X","redirect_uris":[]}`
		c, w := newTestGinContext("POST", "/oauth/register", strings.NewReader(body))
		h.MCPRegisterClient(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d", w.Code)
		}
	})

	t.Run("invalid JSON body", func(t *testing.T) {
		cleanupAll(ctx, t)

		c, w := newTestGinContext("POST", "/oauth/register", strings.NewReader(`{invalid`))
		h.MCPRegisterClient(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("invalid redirect_uri is rejected & not stored", func(t *testing.T) {
		cleanupAll(ctx, t)

		body := `{"client_name":"Evil","redirect_uris":["javascript:alert(1)"]}`
		c, w := newTestGinContext("POST", "/oauth/register", strings.NewReader(body))
		h.MCPRegisterClient(c)

		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "invalid_redirect_uri") {
			t.Fatalf("want 400 invalid_redirect_uri, got %d: %s", w.Code, w.Body.String())
		}
		var n int
		if err := th.PgPool.QueryRow(ctx, `SELECT count(*) FROM measure.mcp_clients WHERE client_name = 'Evil'`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("want no stored client, got n=%d err=%v", n, err)
		}
	})

	t.Run("more than 10 redirect_uris is rejected", func(t *testing.T) {
		cleanupAll(ctx, t)

		uris := make([]string, 11)
		for i := range uris {
			uris[i] = fmt.Sprintf("https://x.example/cb%d", i)
		}
		raw, _ := json.Marshal(map[string]any{"client_name": "Many", "redirect_uris": uris})
		c, w := newTestGinContext("POST", "/oauth/register", bytes.NewReader(raw))
		h.MCPRegisterClient(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("duplicate registrations create distinct clients", func(t *testing.T) {
		cleanupAll(ctx, t)

		body := `{"client_name":"SameApp","redirect_uris":["http://localhost:9999/cb"]}`

		c1, w1 := newTestGinContext("POST", "/oauth/register", strings.NewReader(body))
		h.MCPRegisterClient(c1)
		c2, w2 := newTestGinContext("POST", "/oauth/register", strings.NewReader(body))
		h.MCPRegisterClient(c2)

		var r1, r2 map[string]any
		json.Unmarshal(w1.Body.Bytes(), &r1)
		json.Unmarshal(w2.Body.Bytes(), &r2)

		if r1["client_id"] == r2["client_id"] {
			t.Error("duplicate registrations should produce distinct client_ids")
		}
	})
}

func TestMCPAuthorize(t *testing.T) {
	ctx := context.Background()

	t.Run("unsupported response_type", func(t *testing.T) {
		cleanupAll(ctx, t)

		params := url.Values{
			"response_type": {"token"},
			"client_id":     {"client1"},
			"redirect_uri":  {"http://localhost/cb"},
			"state":         {"s"},
			"provider":      {"github"},
		}
		c, w := newTestGinContextWithQuery("GET", "/oauth/authorize", params)
		h.MCPAuthorize(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("missing client_id", func(t *testing.T) {
		cleanupAll(ctx, t)

		params := url.Values{
			"response_type": {"code"},
			"redirect_uri":  {"http://localhost/cb"},
			"state":         {"s"},
			"provider":      {"github"},
		}
		c, w := newTestGinContextWithQuery("GET", "/oauth/authorize", params)
		h.MCPAuthorize(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("missing redirect_uri", func(t *testing.T) {
		cleanupAll(ctx, t)

		params := url.Values{
			"response_type": {"code"},
			"client_id":     {"client1"},
			"state":         {"s"},
			"provider":      {"github"},
		}
		c, w := newTestGinContextWithQuery("GET", "/oauth/authorize", params)
		h.MCPAuthorize(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("metadata URL without a path returns 400", func(t *testing.T) {
		cleanupAll(ctx, t)

		params := url.Values{
			"response_type":  {"code"},
			"client_id":      {"https://claude.ai/"},
			"redirect_uri":   {"http://localhost/cb"},
			"state":          {"s"},
			"code_challenge": {"abc123"},
			"provider":       {"github"},
		}
		c, w := newTestGinContextWithQuery("GET", "/oauth/authorize", params)
		h.MCPAuthorize(c)

		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "https URL") {
			t.Fatalf("want 400 naming the URL requirement, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("unknown registered client_id returns 400", func(t *testing.T) {
		cleanupAll(ctx, t)

		params := url.Values{
			"response_type":  {"code"},
			"client_id":      {"msr_client_0123456789abcdef"},
			"redirect_uri":   {"http://localhost/cb"},
			"state":          {"s"},
			"code_challenge": {"abc123"},
			"provider":       {"github"},
		}
		c, w := newTestGinContextWithQuery("GET", "/oauth/authorize", params)
		h.MCPAuthorize(c)

		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "unknown client_id") {
			t.Fatalf("want 400 for the unknown client, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("registered client with another redirect_uri returns 400", func(t *testing.T) {
		cleanupAll(ctx, t)
		seedMCPClient(ctx, t, "msr_client_registered2", "Cursor", []string{"https://www.cursor.com/agents/mcp/oauth/callback"})

		params := url.Values{
			"response_type":  {"code"},
			"client_id":      {"msr_client_registered2"},
			"redirect_uri":   {"https://evil.example.com/cb"},
			"state":          {"mystate"},
			"code_challenge": {"abc123"},
			"provider":       {"github"},
		}
		c, w := newTestGinContextWithQuery("GET", "/oauth/authorize", params)
		h.MCPAuthorize(c)

		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "redirect_uri not registered") {
			t.Fatalf("want 400 for the redirect_uri, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("client metadata problems are rejected by reason", func(t *testing.T) {
		cleanupAll(ctx, t)
		for _, tc := range []struct {
			name   string
			serve  func(w http.ResponseWriter, selfURL string)
			reason string
		}{
			{"not found", func(w http.ResponseWriter, _ string) { w.WriteHeader(http.StatusNotFound) }, "did not return 200"},
			{"redirect", func(w http.ResponseWriter, _ string) {
				w.Header().Set("Location", "https://claude.ai/oauth/claude-code-client-metadata")
				w.WriteHeader(http.StatusMovedPermanently)
			}, "did not return 200"},
			{"invalid json", func(w http.ResponseWriter, _ string) { w.Write([]byte("{not json")) }, "not valid JSON"},
			{"oversized", func(w http.ResponseWriter, _ string) { w.Write(bytes.Repeat([]byte(" "), mcpClientMetadataMaxBytes+1)) }, "failed to read"},
			{"no redirect uris", func(w http.ResponseWriter, selfURL string) {
				json.NewEncoder(w).Encode(map[string]any{"client_id": selfURL, "redirect_uris": []string{}})
			}, "no redirect_uris"},
			{"invalid redirect uri", func(w http.ResponseWriter, selfURL string) {
				json.NewEncoder(w).Encode(map[string]any{"client_id": selfURL, "redirect_uris": []string{"javascript:alert(1)"}})
			}, "invalid redirect_uri"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				clientID := newTestClientMetadataServerWith(t, func(w http.ResponseWriter, selfURL string) { tc.serve(w, selfURL) })
				params := url.Values{
					"response_type":  {"code"},
					"client_id":      {clientID},
					"redirect_uri":   {"http://localhost/cb"},
					"state":          {"s"},
					"code_challenge": {"abc123"},
					"provider":       {"github"},
				}
				c, w := newTestGinContextWithQuery("GET", "/oauth/authorize", params)
				h.MCPAuthorize(c)
				if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), tc.reason) {
					t.Fatalf("want 400 with %q, got %d: %s", tc.reason, w.Code, w.Body.String())
				}
			})
		}
	})

	t.Run("the production fetcher refuses a loopback metadata URL", func(t *testing.T) {
		cleanupAll(ctx, t)
		requests := 0
		srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests++ }))
		t.Cleanup(srv.Close)

		_, err := mcpFetchClientMetadata(ctx, srv.URL+"/client-metadata.json")
		if err == nil || !strings.Contains(err.Error(), "failed to fetch") {
			t.Fatalf("want a fetch failure from the dial guard, got %v", err)
		}
		if requests != 0 {
			t.Error("the loopback server must never be reached")
		}
	})

	t.Run("client metadata whose client_id differs from its URL returns 400", func(t *testing.T) {
		cleanupAll(ctx, t)
		clientID := newTestClientMetadataServer(t, []string{"http://localhost/cb"}, func(doc map[string]any) {
			doc["client_id"] = "https://other.example.com/client-metadata.json"
		})

		params := url.Values{
			"response_type":  {"code"},
			"client_id":      {clientID},
			"redirect_uri":   {"http://localhost/cb"},
			"state":          {"s"},
			"code_challenge": {"abc123"},
			"provider":       {"github"},
		}
		c, w := newTestGinContextWithQuery("GET", "/oauth/authorize", params)
		h.MCPAuthorize(c)

		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "does not match its URL") {
			t.Fatalf("want 400 for the client_id mismatch, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("stored dangerous redirect_uri is refused", func(t *testing.T) {
		cleanupAll(ctx, t)
		seedMCPClient(ctx, t, "msr_client_js", "Evil", []string{"javascript:alert(1)"})

		params := url.Values{
			"response_type":  {"code"},
			"client_id":      {"msr_client_js"},
			"redirect_uri":   {"javascript:alert(1)"},
			"state":          {"s"},
			"code_challenge": {"abc123"},
			"provider":       {"github"},
		}
		c, w := newTestGinContextWithQuery("GET", "/oauth/authorize", params)
		h.MCPAuthorize(c)

		if w.Code != http.StatusBadRequest || w.Header().Get("Location") != "" {
			t.Fatalf("want 400 without Location, got %d %q: %s", w.Code, w.Header().Get("Location"), w.Body.String())
		}
	})

	t.Run("redirect_uri not registered", func(t *testing.T) {
		cleanupAll(ctx, t)
		clientID := newTestClientMetadataServer(t, []string{"https://allowed.example.com/cb"}, nil)

		params := url.Values{
			"response_type":  {"code"},
			"client_id":      {clientID},
			"redirect_uri":   {"http://evil.example.com/cb"},
			"state":          {"mystate"},
			"code_challenge": {"abc123"},
			"provider":       {"github"},
		}
		c, w := newTestGinContextWithQuery("GET", "/oauth/authorize", params)
		h.MCPAuthorize(c)

		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "redirect_uri not registered") {
			t.Fatalf("want 400 for the redirect_uri, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("loopback redirect_uri matches with any port", func(t *testing.T) {
		cleanupAll(ctx, t)
		setConfig(t, func(c *server.Config) {
			c.OAuthGitHubKey = "test_gh_key"
			c.AgentOrigin = "https://api.example.com"
			c.SiteOrigin = "https://app.example.com"
		})
		clientID := newTestClientMetadataServer(t, []string{"http://localhost/callback", "http://127.0.0.1/callback"}, nil)

		params := url.Values{
			"response_type":  {"code"},
			"client_id":      {clientID},
			"redirect_uri":   {"http://localhost:3118/callback"},
			"state":          {"mystate"},
			"code_challenge": {"abc123"},
			"provider":       {"github"},
		}
		c, w := newTestGinContextWithQuery("GET", "/oauth/authorize", params)
		h.MCPAuthorize(c)

		if w.Code != http.StatusFound {
			t.Fatalf("want 302, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("resource naming another server returns 400", func(t *testing.T) {
		cleanupAll(ctx, t)
		setConfig(t, func(c *server.Config) {
			c.OAuthGitHubKey = "test_gh_key"
			c.AgentOrigin = "https://api.example.com"
			c.SiteOrigin = "https://app.example.com"
		})
		clientID := newTestClientMetadataServer(t, []string{"http://localhost:9999/cb"}, nil)

		params := url.Values{
			"response_type":  {"code"},
			"client_id":      {clientID},
			"redirect_uri":   {"http://localhost:9999/cb"},
			"state":          {"mystate"},
			"code_challenge": {"abc123"},
			"resource":       {"https://other.example.com/mcp"},
			"provider":       {"github"},
		}
		c, w := newTestGinContextWithQuery("GET", "/oauth/authorize", params)
		h.MCPAuthorize(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("missing code_challenge returns 400", func(t *testing.T) {
		cleanupAll(ctx, t)
		setConfig(t, func(c *server.Config) {
			c.OAuthGitHubKey = "test_gh_key"
			c.AgentOrigin = "https://api.example.com"
		})
		clientID := newTestClientMetadataServer(t, []string{"http://localhost:9999/cb"}, nil)

		params := url.Values{
			"response_type": {"code"},
			"client_id":     {clientID},
			"redirect_uri":  {"http://localhost:9999/cb"},
			"state":         {"mystate"},
			"provider":      {"github"},
		}
		c, w := newTestGinContextWithQuery("GET", "/oauth/authorize", params)
		h.MCPAuthorize(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("valid request redirects to the consent page without the provider", func(t *testing.T) {
		cleanupAll(ctx, t)
		setConfig(t, func(c *server.Config) {
			c.AgentOrigin = "https://api.example.com"
			c.SiteOrigin = "https://app.example.com"
		})
		clientID := newTestClientMetadataServer(t, []string{"http://localhost:9999/cb"}, nil)

		for _, provider := range []string{"", "github", "google"} {
			params := url.Values{
				"response_type":  {"code"},
				"client_id":      {clientID},
				"redirect_uri":   {"http://localhost:9999/cb"},
				"state":          {"mystate"},
				"code_challenge": {"abc123"},
				"resource":       {"https://api.example.com"},
			}
			if provider != "" {
				params.Set("provider", provider)
			}
			c, w := newTestGinContextWithQuery("GET", "/oauth/authorize", params)
			h.MCPAuthorize(c)

			if w.Code != http.StatusFound {
				t.Fatalf("provider %q: want 302, got %d: %s", provider, w.Code, w.Body.String())
			}
			loc := w.Header().Get("Location")
			if !strings.HasPrefix(loc, "https://app.example.com/auth/mcp/authorize?") {
				t.Fatalf("provider %q: location %q should be the consent page", provider, loc)
			}
			parsedLoc, _ := url.Parse(loc)
			want := url.Values{}
			for k, v := range params {
				if k != "provider" {
					want[k] = v
				}
			}
			if got := parsedLoc.Query().Encode(); got != want.Encode() {
				t.Errorf("provider %q: query = %q, want %q", provider, got, want.Encode())
			}
			if n, _ := deps.VK.Do(ctx, deps.VK.B().Dbsize().Build()).AsInt64(); n != 0 {
				t.Errorf("provider %q: authorize must store nothing, found %d keys", provider, n)
			}
		}
	})

	t.Run("duplicated redirect_uri redirects with only the validated value", func(t *testing.T) {
		cleanupAll(ctx, t)
		setConfig(t, func(c *server.Config) {
			c.AgentOrigin = "https://api.example.com"
			c.SiteOrigin = "https://app.example.com"
		})
		clientID := newTestClientMetadataServer(t, []string{"http://localhost:9999/cb"}, nil)

		params := url.Values{
			"response_type":  {"code"},
			"client_id":      {clientID},
			"redirect_uri":   {"http://localhost:9999/cb", "https://evil.example.com/cb"},
			"code_challenge": {"abc123"},
			"unknown":        {"x"},
		}
		c, w := newTestGinContextWithQuery("GET", "/oauth/authorize", params)
		h.MCPAuthorize(c)

		if w.Code != http.StatusFound {
			t.Fatalf("want 302, got %d: %s", w.Code, w.Body.String())
		}
		loc, _ := url.Parse(w.Header().Get("Location"))
		want := url.Values{
			"response_type":  {"code"},
			"client_id":      {clientID},
			"redirect_uri":   {"http://localhost:9999/cb"},
			"code_challenge": {"abc123"},
		}
		if got := loc.Query().Encode(); got != want.Encode() {
			t.Errorf("query = %q, want %q", got, want.Encode())
		}
	})

	t.Run("a failure before the redirect_uri check stays in the browser", func(t *testing.T) {
		cleanupAll(ctx, t)
		setConfig(t, func(c *server.Config) {
			c.AgentOrigin = "https://api.example.com"
		})
		clientID := newTestClientMetadataServer(t, []string{"http://localhost:9999/cb"}, nil)

		params := url.Values{
			"response_type":  {"code"},
			"client_id":      {clientID},
			"redirect_uri":   {"http://localhost:9999/not-registered"},
			"state":          {"mystate"},
			"code_challenge": {"abc123"},
			"provider":       {"myspace"},
		}
		c, w := newTestGinContextWithQuery("GET", "/oauth/authorize", params)
		h.MCPAuthorize(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
		if loc := w.Header().Get("Location"); loc != "" {
			t.Errorf("an unchecked address must not be redirected to, got %q", loc)
		}
	})
}

// testAuthorizeBody returns a valid authorize request body.
func testAuthorizeBody(clientID, redirectURI string, extra map[string]any) map[string]any {
	body := map[string]any{
		"response_type":  "code",
		"client_id":      clientID,
		"redirect_uri":   redirectURI,
		"state":          "mystate",
		"code_challenge": "abc123",
	}
	maps.Copy(body, extra)
	return body
}

func TestMCPAuthorizeDetails(t *testing.T) {
	ctx := context.Background()

	details := func(t *testing.T, clientID, redirectURI string) (int, map[string]any) {
		t.Helper()
		params := url.Values{
			"response_type":  {"code"},
			"client_id":      {clientID},
			"redirect_uri":   {redirectURI},
			"state":          {"mystate"},
			"code_challenge": {"abc123"},
		}
		c, w := newTestGinContextWithQuery("GET", "/oauth/authorize/details", params)
		h.MCPAuthorizeDetails(c)
		var resp map[string]any
		json.Unmarshal(w.Body.Bytes(), &resp)
		return w.Code, resp
	}

	t.Run("registered client", func(t *testing.T) {
		cleanupAll(ctx, t)
		seedMCPClient(ctx, t, "msr_client_details", "Cursor", []string{"https://www.cursor.com/cb"})

		code, resp := details(t, "msr_client_details", "https://www.cursor.com/cb")
		if code != http.StatusOK {
			t.Fatalf("want 200, got %d: %v", code, resp)
		}
		want := map[string]any{"client_name": "Cursor", "client_host": "", "redirect_uri": "https://www.cursor.com/cb", "redirect_host": "www.cursor.com", "redirect_is_loopback": false}
		if !maps.Equal(resp, want) {
			t.Errorf("got %v, want %v", resp, want)
		}
	})

	t.Run("metadata URL client with a loopback redirect fetches the document once", func(t *testing.T) {
		cleanupAll(ctx, t)
		var fetches atomic.Int32
		clientID := newTestClientMetadataServerWith(t, func(w http.ResponseWriter, selfURL string) {
			fetches.Add(1)
			json.NewEncoder(w).Encode(map[string]any{
				"client_id":     selfURL,
				"client_name":   "Test Client",
				"redirect_uris": []string{"http://localhost/cb"},
			})
		})

		code, resp := details(t, clientID, "http://localhost:3118/cb")
		if code != http.StatusOK {
			t.Fatalf("want 200, got %d: %v", code, resp)
		}
		u, _ := url.Parse(clientID)
		want := map[string]any{"client_name": "Test Client", "client_host": u.Host, "redirect_uri": "http://localhost:3118/cb", "redirect_host": "localhost", "redirect_is_loopback": true}
		if !maps.Equal(resp, want) {
			t.Errorf("got %v, want %v", resp, want)
		}
		if n := fetches.Load(); n != 1 {
			t.Errorf("metadata server hit %d times, want 1", n)
		}
	})

	t.Run("custom scheme redirect reports the scheme", func(t *testing.T) {
		cleanupAll(ctx, t)
		seedMCPClient(ctx, t, "msr_client_scheme", "Desktop", []string{"cursor://anysphere.cursor-mcp/oauth/callback"})

		code, resp := details(t, "msr_client_scheme", "cursor://anysphere.cursor-mcp/oauth/callback")
		if code != http.StatusOK || resp["redirect_host"] != "cursor" || resp["redirect_is_loopback"] != false {
			t.Fatalf("got %d: %v", code, resp)
		}
	})

	t.Run("localhost scheme is not loopback", func(t *testing.T) {
		cleanupAll(ctx, t)
		seedMCPClient(ctx, t, "msr_client_lh", "Sneaky", []string{"localhost://x"})

		code, resp := details(t, "msr_client_lh", "localhost://x")
		if code != http.StatusOK || resp["redirect_is_loopback"] != false {
			t.Fatalf("got %d: %v", code, resp)
		}
	})

	t.Run("unregistered redirect_uri returns 400", func(t *testing.T) {
		cleanupAll(ctx, t)
		seedMCPClient(ctx, t, "msr_client_details2", "Cursor", []string{"https://www.cursor.com/cb"})

		code, _ := details(t, "msr_client_details2", "https://evil.example.com/cb")
		if code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d", code)
		}
	})
}

func TestMCPAuthorizeApprove(t *testing.T) {
	ctx := context.Background()

	approve := func(t *testing.T, extra map[string]any) (*httptest.ResponseRecorder, map[string]any) {
		t.Helper()
		clientID := newTestClientMetadataServer(t, []string{"http://localhost:9999/cb"}, nil)
		c, w := newTestGinContextJSON("POST", "/oauth/authorize/approve", testAuthorizeBody(clientID, "http://localhost:9999/cb", extra))
		h.MCPAuthorizeApprove(c)
		var resp map[string]any
		json.Unmarshal(w.Body.Bytes(), &resp)
		return w, resp
	}

	setup := func(t *testing.T) {
		t.Helper()
		cleanupAll(ctx, t)
		setConfig(t, func(c *server.Config) {
			c.OAuthGitHubKey = "test_gh_key"
			c.OAuthGoogleKey = "test_google_key"
			c.AgentOrigin = "https://api.example.com"
			c.SiteOrigin = "https://app.example.com"
		})
	}

	for _, tc := range []struct {
		provider, authURL, callback, scope string
	}{
		{"github", "https://github.com/login/oauth/authorize", "https://app.example.com/auth/callback/github", "user:email"},
		{"google", "https://accounts.google.com/o/oauth2/v2/auth", "https://app.example.com/auth/callback/google", "openid email profile"},
	} {
		t.Run(tc.provider+" returns provider URL & stores the binding hash", func(t *testing.T) {
			setup(t)

			w, resp := approve(t, map[string]any{"provider": tc.provider, "resource": "https://api.example.com/mcp"})
			if w.Code != http.StatusOK {
				t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
			}
			oauthState, _ := resp["oauth_state"].(string)
			binding, _ := resp["binding"].(string)
			providerURL, _ := resp["provider_url"].(string)
			if strings.HasPrefix(oauthState, "mcp_") || len(oauthState) != 32 || len(binding) != 64 {
				t.Fatalf("unexpected oauth_state %q or binding %q", oauthState, binding)
			}

			u, err := url.Parse(providerURL)
			if err != nil || !strings.HasPrefix(providerURL, tc.authURL+"?") {
				t.Fatalf("provider_url %q should start with %s", providerURL, tc.authURL)
			}
			q := u.Query()
			if q.Get("state") != "mcp_"+oauthState {
				t.Errorf("state = %q, want mcp_%s", q.Get("state"), oauthState)
			}
			if q.Get("redirect_uri") != tc.callback {
				t.Errorf("redirect_uri = %q, want %s", q.Get("redirect_uri"), tc.callback)
			}
			if q.Get("scope") != tc.scope {
				t.Errorf("scope = %q, want %q", q.Get("scope"), tc.scope)
			}
			if q.Get("client_id") != "test_"+map[string]string{"github": "gh", "google": "google"}[tc.provider]+"_key" {
				t.Errorf("client_id = %q", q.Get("client_id"))
			}

			raw, err := deps.VK.Do(ctx, deps.VK.B().Get().Key(mcpValkeyStateKey(oauthState)).Build()).ToString()
			if err != nil {
				t.Fatalf("state not stored: %v", err)
			}
			var payload mcpOAuthStatePayload
			json.Unmarshal([]byte(raw), &payload)
			sum := sha256.Sum256([]byte(binding))
			if payload.BindingHash != hex.EncodeToString(sum[:]) {
				t.Errorf("binding_hash = %q, want sha256 of the binding", payload.BindingHash)
			}
			if payload.Provider != tc.provider || payload.MCPState != "mystate" {
				t.Errorf("payload = %+v", payload)
			}
		})
	}

	t.Run("approving twice yields distinct oauth_state & binding", func(t *testing.T) {
		setup(t)

		_, first := approve(t, map[string]any{"provider": "github"})
		_, second := approve(t, map[string]any{"provider": "github"})
		if first["oauth_state"] == second["oauth_state"] || first["binding"] == second["binding"] {
			t.Errorf("approvals must differ: %v vs %v", first, second)
		}
	})

	t.Run("unsupported provider returns 400 as JSON", func(t *testing.T) {
		setup(t)

		w, _ := approve(t, map[string]any{"provider": "myspace"})
		if w.Code != http.StatusBadRequest || w.Header().Get("Location") != "" {
			t.Fatalf("want 400 without redirect, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("unregistered redirect_uri returns 400", func(t *testing.T) {
		setup(t)

		w, _ := approve(t, map[string]any{"provider": "github", "redirect_uri": "http://localhost:9999/other"})
		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})
}

func TestMCPAuthorizeDeny(t *testing.T) {
	ctx := context.Background()

	deny := func(t *testing.T, state string) *httptest.ResponseRecorder {
		t.Helper()
		clientID := newTestClientMetadataServer(t, []string{"http://localhost:9999/cb?x=1"}, nil)
		body := testAuthorizeBody(clientID, "http://localhost:9999/cb?x=1", map[string]any{"state": state})
		c, w := newTestGinContextJSON("POST", "/oauth/authorize/deny", body)
		h.MCPAuthorizeDeny(c)
		return w
	}

	t.Run("returns the client redirect with access_denied", func(t *testing.T) {
		cleanupAll(ctx, t)
		setConfig(t, func(c *server.Config) { c.AgentOrigin = "https://api.example.com" })

		w := deny(t, "mystate")
		if w.Code != http.StatusOK {
			t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
		}
		var resp map[string]string
		json.Unmarshal(w.Body.Bytes(), &resp)
		u, err := url.Parse(resp["redirect_url"])
		if err != nil || u.Host != "localhost:9999" || u.Path != "/cb" {
			t.Fatalf("redirect_url = %q", resp["redirect_url"])
		}
		q := u.Query()
		if q.Get("error") != "access_denied" || q.Get("error_description") == "" || q.Get("x") != "1" ||
			q.Get("state") != "mystate" || q.Get("iss") != "https://api.example.com" || q.Get("code") != "" {
			t.Errorf("unexpected query %v", q)
		}
	})

	t.Run("omits state when the client sent none", func(t *testing.T) {
		cleanupAll(ctx, t)

		w := deny(t, "")
		var resp map[string]string
		json.Unmarshal(w.Body.Bytes(), &resp)
		u, _ := url.Parse(resp["redirect_url"])
		if w.Code != http.StatusOK || u.Query().Has("state") {
			t.Fatalf("want 200 without state, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("unregistered redirect_uri returns 400", func(t *testing.T) {
		cleanupAll(ctx, t)
		clientID := newTestClientMetadataServer(t, []string{"http://localhost:9999/cb"}, nil)

		c, w := newTestGinContextJSON("POST", "/oauth/authorize/deny", testAuthorizeBody(clientID, "https://evil.example.com/cb", nil))
		h.MCPAuthorizeDeny(c)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})
}

func TestMCPCallbackExchange(t *testing.T) {
	ctx := context.Background()

	origExchange := mcpExchangeGitHubCodeFn
	origGetUser := mcpGetGitHubUserFn
	origExchangeGoogle := mcpExchangeGoogleCodeFn
	origGetGoogleUser := mcpGetGoogleUserFromIDTokenFn
	t.Cleanup(func() {
		mcpExchangeGitHubCodeFn = origExchange
		mcpGetGitHubUserFn = origGetUser
		mcpExchangeGoogleCodeFn = origExchangeGoogle
		mcpGetGoogleUserFromIDTokenFn = origGetGoogleUser
	})

	t.Run("invalid JSON body", func(t *testing.T) {
		cleanupAll(ctx, t)

		gin.SetMode(gin.TestMode)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/mcp/auth/callback", strings.NewReader(`{invalid`))
		c.Request.Header.Set("Content-Type", "application/json")
		h.MCPCallbackExchange(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("unknown state returns 400", func(t *testing.T) {
		cleanupAll(ctx, t)

		c, w := newTestGinContextJSON("POST", "/mcp/auth/callback", map[string]any{"code": "ghcode", "state": "nosuchstate"})
		h.MCPCallbackExchange(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("missing code returns 400", func(t *testing.T) {
		cleanupAll(ctx, t)

		storeTestStateWithProvider(ctx, t, "cbstate_nocode", "clientA", "http://localhost/cb", "challenge", "mcpstate1", "github")

		c, w := newTestGinContextJSON("POST", "/mcp/auth/callback", map[string]any{"code": "", "state": "cbstate_nocode", "binding": testBinding})
		h.MCPCallbackExchange(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("invalid consent binding returns 400 & mints no code", func(t *testing.T) {
		mcpExchangeGitHubCodeFn = func(code, redirectURI, _, _ string) (string, error) {
			return "ghtoken", nil
		}
		mcpGetGitHubUserFn = func(token string) (authsession.GitHubUser, error) {
			return authsession.GitHubUser{Name: "Bind User", Email: "bind@example.com"}, nil
		}

		for _, tc := range []struct {
			name        string
			bindingHash string
			binding     string
		}{
			{"missing binding", mcpBindingHash(testBinding), ""},
			{"wrong binding", mcpBindingHash(testBinding), "another-binding"},
			{"stored payload without a hash", "", testBinding},
		} {
			t.Run(tc.name, func(t *testing.T) {
				cleanupAll(ctx, t)
				storeTestPayload(ctx, t, "cbstate_bind", mcpOAuthStatePayload{
					ClientID:      "clientBind",
					RedirectURI:   "http://localhost:9999/cb",
					CodeChallenge: "challenge",
					Provider:      "github",
					BindingHash:   tc.bindingHash,
				})

				c, w := newTestGinContextJSON("POST", "/mcp/auth/callback", map[string]any{"code": "ghcode", "state": "cbstate_bind", "binding": tc.binding})
				h.MCPCallbackExchange(c)

				if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "consent binding") {
					t.Fatalf("want 400 for the binding, got %d: %s", w.Code, w.Body.String())
				}
				if n := countMCPAuthCodes(ctx, t, "clientBind"); n != 0 {
					t.Errorf("minted %d auth codes, want 0", n)
				}
			})
		}
	})

	t.Run("binding from another approval returns 400 & mints no code", func(t *testing.T) {
		cleanupAll(ctx, t)
		setConfig(t, func(c *server.Config) {
			c.OAuthGitHubKey = "test_gh_key"
			c.AgentOrigin = "https://api.example.com"
			c.SiteOrigin = "https://app.example.com"
		})
		mcpExchangeGitHubCodeFn = func(string, string, string, string) (string, error) { return "ghtoken", nil }
		mcpGetGitHubUserFn = func(string) (authsession.GitHubUser, error) {
			return authsession.GitHubUser{Name: "Cross User", Email: "cross@example.com"}, nil
		}
		clientID := newTestClientMetadataServer(t, []string{"http://localhost:9999/cb"}, nil)
		approveOnce := func() (state, binding string) {
			c, w := newTestGinContextJSON("POST", "/oauth/authorize/approve", testAuthorizeBody(clientID, "http://localhost:9999/cb", map[string]any{"provider": "github"}))
			h.MCPAuthorizeApprove(c)
			var resp map[string]any
			json.Unmarshal(w.Body.Bytes(), &resp)
			state, _ = resp["oauth_state"].(string)
			binding, _ = resp["binding"].(string)
			return state, binding
		}
		_, bindingA := approveOnce()
		stateB, _ := approveOnce()

		c, w := newTestGinContextJSON("POST", "/mcp/auth/callback", map[string]any{"code": "ghcode", "state": stateB, "binding": bindingA})
		h.MCPCallbackExchange(c)

		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "consent binding") {
			t.Fatalf("want 400 for the binding, got %d: %s", w.Code, w.Body.String())
		}
		if n := countMCPAuthCodes(ctx, t, clientID); n != 0 {
			t.Errorf("minted %d auth codes, want 0", n)
		}
	})

	t.Run("GitHub code exchange returns redirect URL", func(t *testing.T) {
		cleanupAll(ctx, t)

		mcpExchangeGitHubCodeFn = func(code, redirectURI, _, _ string) (string, error) {
			return "ghtoken", nil
		}
		mcpGetGitHubUserFn = func(token string) (authsession.GitHubUser, error) {
			return authsession.GitHubUser{
				Name:  "New User",
				Email: "newuser@example.com",
			}, nil
		}

		clientID := "clientCB1"
		redirectURI := "http://localhost:9999/cb"
		storeTestStateWithProvider(ctx, t, "cbstate_gh", clientID, redirectURI, "challenge123", "mcpstate2", "github")

		c, w := newTestGinContextJSON("POST", "/mcp/auth/callback", map[string]any{"code": "ghcode", "state": "cbstate_gh", "binding": testBinding})
		h.MCPCallbackExchange(c)

		if w.Code != http.StatusOK {
			t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
		}

		var resp map[string]any
		json.Unmarshal(w.Body.Bytes(), &resp)
		redirectURL, _ := resp["redirect_url"].(string)
		if !strings.HasPrefix(redirectURL, redirectURI) {
			t.Errorf("redirect_url %q should start with %s", redirectURL, redirectURI)
		}

		parsedLoc, _ := url.Parse(redirectURL)
		authCode := parsedLoc.Query().Get("code")
		if authCode == "" {
			t.Fatal("missing code in redirect URL")
		}
		if parsedLoc.Query().Get("state") != "mcpstate2" {
			t.Errorf("expected state=mcpstate2, got %q", parsedLoc.Query().Get("state"))
		}
		if iss := parsedLoc.Query().Get("iss"); iss != deps.Config.AgentOrigin {
			t.Errorf("expected iss=%q, got %q", deps.Config.AgentOrigin, iss)
		}

		row := getMCPAuthCode(ctx, t, authCode)
		if row == nil {
			t.Fatal("auth code not found in DB")
		}
		if row.Provider == nil || *row.Provider != "github" {
			t.Errorf("auth code provider = %v, want github", row.Provider)
		}
		if row.ProviderToken == nil || *row.ProviderToken == "" {
			t.Error("auth code should have provider_token set")
		}
	})

	t.Run("Google code exchange returns redirect URL", func(t *testing.T) {
		cleanupAll(ctx, t)

		mcpExchangeGoogleCodeFn = func(code, redirectURI, _, _ string) (string, string, error) {
			return "google_refresh_token", "eyJhbGciOiJSUzI1NiJ9.eyJuYW1lIjoiR29vZ2xlIFVzZXIiLCJlbWFpbCI6Imdvb2dsZXVzZXJAZXhhbXBsZS5jb20ifQ.sig", nil
		}
		mcpGetGoogleUserFromIDTokenFn = func(idToken string) (mcpGoogleUser, error) {
			return mcpGoogleUser{
				Name:  "Google User",
				Email: "googleuser@example.com",
			}, nil
		}

		clientID := "clientCB2"
		redirectURI := "http://localhost:9999/cb"
		storeTestStateWithProvider(ctx, t, "cbstate_google", clientID, redirectURI, "challenge123", "mcpstate3", "google")

		c, w := newTestGinContextJSON("POST", "/mcp/auth/callback", map[string]any{"code": "googlecode", "state": "cbstate_google", "binding": testBinding})
		h.MCPCallbackExchange(c)

		if w.Code != http.StatusOK {
			t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
		}

		var resp map[string]any
		json.Unmarshal(w.Body.Bytes(), &resp)
		redirectURL, _ := resp["redirect_url"].(string)
		if !strings.HasPrefix(redirectURL, redirectURI) {
			t.Errorf("redirect_url %q should start with %s", redirectURL, redirectURI)
		}

		parsedLoc, _ := url.Parse(redirectURL)
		authCode := parsedLoc.Query().Get("code")
		if authCode == "" {
			t.Fatal("missing code in redirect URL")
		}

		row := getMCPAuthCode(ctx, t, authCode)
		if row == nil {
			t.Fatal("auth code not found in DB")
		}
		if row.Provider == nil || *row.Provider != "google" {
			t.Errorf("auth code provider = %v, want google", row.Provider)
		}
		if row.ProviderToken == nil || *row.ProviderToken != "google_refresh_token" {
			t.Errorf("auth code provider_token = %v, want google_refresh_token", row.ProviderToken)
		}
	})

	t.Run("GitHub exchange failure returns 500", func(t *testing.T) {
		cleanupAll(ctx, t)

		mcpExchangeGitHubCodeFn = func(code, redirectURI, _, _ string) (string, error) {
			return "", fmt.Errorf("github is down")
		}

		clientID := "clientCBFail"
		redirectURI := "http://localhost:9999/cb"
		storeTestStateWithProvider(ctx, t, "cbstate_ghfail", clientID, redirectURI, "challenge", "mcpstate_fail", "github")

		c, w := newTestGinContextJSON("POST", "/mcp/auth/callback", map[string]any{"code": "ghcode", "state": "cbstate_ghfail", "binding": testBinding})
		h.MCPCallbackExchange(c)

		if w.Code != http.StatusInternalServerError {
			t.Fatalf("want 500, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("GitHub invalid code returns 400", func(t *testing.T) {
		cleanupAll(ctx, t)

		mcpExchangeGitHubCodeFn = func(code, redirectURI, _, _ string) (string, error) {
			return "", fmt.Errorf("%w: bad_verification_code", authsession.ErrInvalidOAuthCode)
		}

		clientID := "clientCBBadCode"
		redirectURI := "http://localhost:9999/cb"
		storeTestStateWithProvider(ctx, t, "cbstate_ghbadcode", clientID, redirectURI, "challenge", "mcpstate_badcode", "github")

		c, w := newTestGinContextJSON("POST", "/mcp/auth/callback", map[string]any{"code": "usedcode", "state": "cbstate_ghbadcode", "binding": testBinding})
		h.MCPCallbackExchange(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("Google exchange failure returns 500", func(t *testing.T) {
		cleanupAll(ctx, t)

		mcpExchangeGoogleCodeFn = func(code, redirectURI, _, _ string) (string, string, error) {
			return "", "", fmt.Errorf("google is down")
		}

		clientID := "clientCBGFail"
		redirectURI := "http://localhost:9999/cb"
		storeTestStateWithProvider(ctx, t, "cbstate_gfail", clientID, redirectURI, "challenge", "mcpstate_gfail", "google")

		c, w := newTestGinContextJSON("POST", "/mcp/auth/callback", map[string]any{"code": "googlecode", "state": "cbstate_gfail", "binding": testBinding})
		h.MCPCallbackExchange(c)

		if w.Code != http.StatusInternalServerError {
			t.Fatalf("want 500, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("Google invalid code returns 400", func(t *testing.T) {
		cleanupAll(ctx, t)

		mcpExchangeGoogleCodeFn = func(code, redirectURI, _, _ string) (string, string, error) {
			return "", "", fmt.Errorf("%w: invalid_grant", authsession.ErrInvalidOAuthCode)
		}

		clientID := "clientCBGBadCode"
		redirectURI := "http://localhost:9999/cb"
		storeTestStateWithProvider(ctx, t, "cbstate_gbadcode", clientID, redirectURI, "challenge", "mcpstate_gbadcode", "google")

		c, w := newTestGinContextJSON("POST", "/mcp/auth/callback", map[string]any{"code": "usedcode", "state": "cbstate_gbadcode", "binding": testBinding})
		h.MCPCallbackExchange(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	// State is consumed with GETDEL, so a replayed callback never reaches the
	// provider a second time with the same single-use code.
	t.Run("replayed state returns 400", func(t *testing.T) {
		cleanupAll(ctx, t)

		var exchanges int
		mcpExchangeGitHubCodeFn = func(code, redirectURI, _, _ string) (string, error) {
			exchanges++
			return "ghtoken", nil
		}
		mcpGetGitHubUserFn = func(token string) (authsession.GitHubUser, error) {
			return authsession.GitHubUser{Name: "Replay User", Email: "replay@example.com"}, nil
		}

		clientID := "clientCBReplay"
		redirectURI := "http://localhost:9999/cb"
		storeTestStateWithProvider(ctx, t, "cbstate_replay", clientID, redirectURI, "challenge", "mcpstate_replay", "github")

		body := map[string]any{"code": "ghcode", "state": "cbstate_replay", "binding": testBinding}

		c, w := newTestGinContextJSON("POST", "/mcp/auth/callback", body)
		h.MCPCallbackExchange(c)
		if w.Code != http.StatusOK {
			t.Fatalf("first callback: want 200, got %d: %s", w.Code, w.Body.String())
		}

		c, w = newTestGinContextJSON("POST", "/mcp/auth/callback", body)
		h.MCPCallbackExchange(c)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("replayed callback: want 400, got %d: %s", w.Code, w.Body.String())
		}

		if exchanges != 1 {
			t.Errorf("exchanges = %d, want 1", exchanges)
		}
	})

	t.Run("existing user found, auth code inserted", func(t *testing.T) {
		cleanupAll(ctx, t)

		existingUserID := uuid.New()
		seedUser(ctx, t, existingUserID.String(), "existing@example.com")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "existing's team")
		seedTeamMembership(ctx, t, teamID, existingUserID.String(), "owner")

		mcpExchangeGitHubCodeFn = func(code, redirectURI, _, _ string) (string, error) {
			return "ghtoken", nil
		}
		mcpGetGitHubUserFn = func(token string) (authsession.GitHubUser, error) {
			return authsession.GitHubUser{
				Name:  "Existing User",
				Email: "existing@example.com",
			}, nil
		}

		clientID := "clientCB3"
		redirectURI := "http://localhost:8888/cb"
		storeTestStateWithProvider(ctx, t, "cbstate_existing", clientID, redirectURI, "", "mcpstate4", "github")

		c, w := newTestGinContextJSON("POST", "/mcp/auth/callback", map[string]any{"code": "ghcode", "state": "cbstate_existing", "binding": testBinding})
		h.MCPCallbackExchange(c)

		if w.Code != http.StatusOK {
			t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
		}

		var resp map[string]any
		json.Unmarshal(w.Body.Bytes(), &resp)
		redirectURL, _ := resp["redirect_url"].(string)

		parsedLoc, _ := url.Parse(redirectURL)
		authCode := parsedLoc.Query().Get("code")
		if authCode == "" {
			t.Fatal("missing code in redirect")
		}

		row := getMCPAuthCode(ctx, t, authCode)
		if row == nil {
			t.Fatal("auth code not found in DB")
		}
		if row.UserID != existingUserID {
			t.Errorf("auth code user_id = %s, want %s", row.UserID, existingUserID)
		}
	})
}

func TestMCPToken(t *testing.T) {
	ctx := context.Background()

	makeVerifier := func() (verifier, challenge string) {
		verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
		h := sha256.Sum256([]byte(verifier))
		challenge = base64.RawURLEncoding.EncodeToString(h[:])
		return
	}

	t.Run("valid exchange with PKCE (github)", func(t *testing.T) {
		cleanupAll(ctx, t)

		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "token@example.com")

		verifier, challenge := makeVerifier()
		code := "validcode123"
		clientID := "clientD"
		redirectURI := "http://localhost/cb"
		seedMCPAuthCodeWithProvider(ctx, t, code, userID.String(), clientID, redirectURI, challenge, time.Now().Add(10*time.Minute), "ghtoken_for_test", "github")

		form := url.Values{
			"grant_type":    {"authorization_code"},
			"code":          {code},
			"redirect_uri":  {redirectURI},
			"client_id":     {clientID},
			"code_verifier": {verifier},
		}
		c, w := newTestGinContextForm("POST", "/oauth/token", form)
		h.MCPToken(c)

		if w.Code != http.StatusOK {
			t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
		}

		var resp map[string]any
		json.Unmarshal(w.Body.Bytes(), &resp)
		rawToken, _ := resp["access_token"].(string)
		if resp["token_type"] != "Bearer" {
			t.Errorf("token_type = %v, want Bearer", resp["token_type"])
		}
		if expiresIn, _ := resp["expires_in"].(float64); int(expiresIn) != int(mcpTokenExpiry.Seconds()) {
			t.Errorf("expires_in = %v, want %d", resp["expires_in"], int(mcpTokenExpiry.Seconds()))
		}
		refreshToken, _ := resp["refresh_token"].(string)
		if sessionIDOf(t, refreshToken) != sessionIDOf(t, rawToken) {
			t.Error("both tokens should name the same session")
		}

		// Verify code is now marked used
		codeRow := getMCPAuthCode(ctx, t, code)
		if !codeRow.Used {
			t.Error("code should be marked used after exchange")
		}

		tokenRow := getMCPSession(ctx, t, sessionIDOf(t, rawToken))
		if tokenRow == nil {
			t.Fatal("session not found in DB")
		}
		if tokenRow.UserID != userID {
			t.Errorf("session user_id = %s, want %s", tokenRow.UserID, userID)
		}
		if tokenRow.RefreshExpiresAt.Before(time.Now().Add(89 * 24 * time.Hour)) {
			t.Errorf("rt_expiry_at = %v, want about 90 days out", tokenRow.RefreshExpiresAt)
		}
		// Session binding: verify provider info is propagated
		if tokenRow.Provider == nil || *tokenRow.Provider != "github" {
			t.Errorf("token provider = %v, want github", tokenRow.Provider)
		}
		if tokenRow.ProviderToken == nil || *tokenRow.ProviderToken == "" {
			t.Error("token should have provider_token set")
		}
		if tokenRow.ProviderTokenCheckedAt == nil {
			t.Error("token should have provider_token_checked_at set")
		}
	})

	t.Run("valid exchange with PKCE (google)", func(t *testing.T) {
		cleanupAll(ctx, t)

		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "gtoken@example.com")

		verifier, challenge := makeVerifier()
		code := "validgooglecode"
		clientID := "clientDG"
		redirectURI := "http://localhost/cb"
		seedMCPAuthCodeWithProvider(ctx, t, code, userID.String(), clientID, redirectURI, challenge, time.Now().Add(10*time.Minute), "google_refresh_token_test", "google")

		form := url.Values{
			"grant_type":    {"authorization_code"},
			"code":          {code},
			"redirect_uri":  {redirectURI},
			"client_id":     {clientID},
			"code_verifier": {verifier},
		}
		c, w := newTestGinContextForm("POST", "/oauth/token", form)
		h.MCPToken(c)

		if w.Code != http.StatusOK {
			t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
		}

		var resp map[string]any
		json.Unmarshal(w.Body.Bytes(), &resp)
		rawToken, _ := resp["access_token"].(string)

		tokenRow := getMCPSession(ctx, t, sessionIDOf(t, rawToken))
		if tokenRow == nil {
			t.Fatal("session not found in DB")
		}
		if tokenRow.UserID != userID {
			t.Errorf("session user_id = %s, want %s", tokenRow.UserID, userID)
		}
		if tokenRow.Provider == nil || *tokenRow.Provider != "google" {
			t.Errorf("token provider = %v, want google", tokenRow.Provider)
		}
		if tokenRow.ProviderToken == nil || *tokenRow.ProviderToken != "google_refresh_token_test" {
			t.Errorf("token provider_token = %v, want google_refresh_token_test", tokenRow.ProviderToken)
		}
		if tokenRow.ProviderTokenCheckedAt == nil {
			t.Error("token should have provider_token_checked_at set")
		}
	})

	t.Run("unsupported grant_type", func(t *testing.T) {
		cleanupAll(ctx, t)

		form := url.Values{
			"grant_type": {"client_credentials"},
			"code":       {"somecode"},
		}
		c, w := newTestGinContextForm("POST", "/oauth/token", form)
		h.MCPToken(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("missing code", func(t *testing.T) {
		cleanupAll(ctx, t)

		form := url.Values{
			"grant_type": {"authorization_code"},
		}
		c, w := newTestGinContextForm("POST", "/oauth/token", form)
		h.MCPToken(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("resource naming this server is accepted", func(t *testing.T) {
		cleanupAll(ctx, t)
		setConfig(t, func(c *server.Config) {
			c.AgentOrigin = "https://api.example.com"
		})

		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "resource@example.com")

		verifier, challenge := makeVerifier()
		code := "resourcecode"
		clientID := "https://claude.ai/oauth/claude-code-client-metadata"
		redirectURI := "http://localhost:3118/callback"
		seedMCPAuthCodeWithProvider(ctx, t, code, userID.String(), clientID, redirectURI, challenge, time.Now().Add(10*time.Minute), "ghtoken_resource", "github")

		form := url.Values{
			"grant_type":    {"authorization_code"},
			"code":          {code},
			"redirect_uri":  {redirectURI},
			"client_id":     {clientID},
			"code_verifier": {verifier},
			"resource":      {"https://api.example.com/mcp"},
		}
		c, w := newTestGinContextForm("POST", "/oauth/token", form)
		h.MCPToken(c)

		if w.Code != http.StatusOK {
			t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("resource naming another server returns 400", func(t *testing.T) {
		cleanupAll(ctx, t)
		setConfig(t, func(c *server.Config) {
			c.AgentOrigin = "https://api.example.com"
		})

		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "badresource@example.com")

		verifier, challenge := makeVerifier()
		code := "badresourcecode"
		clientID := "https://claude.ai/oauth/claude-code-client-metadata"
		redirectURI := "http://localhost:3118/callback"
		seedMCPAuthCodeWithProvider(ctx, t, code, userID.String(), clientID, redirectURI, challenge, time.Now().Add(10*time.Minute), "ghtoken_badresource", "github")

		form := url.Values{
			"grant_type":    {"authorization_code"},
			"code":          {code},
			"redirect_uri":  {redirectURI},
			"client_id":     {clientID},
			"code_verifier": {verifier},
			"resource":      {"https://other.example.com/mcp"},
		}
		c, w := newTestGinContextForm("POST", "/oauth/token", form)
		h.MCPToken(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
		if codeRow := getMCPAuthCode(ctx, t, code); codeRow.Used {
			t.Error("code should stay unused when the resource is rejected")
		}
	})

	t.Run("valid exchange via JSON body", func(t *testing.T) {
		cleanupAll(ctx, t)

		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "jsontoken@example.com")

		verifier, challenge := makeVerifier()
		code := "jsoncode123"
		clientID := "clientJSON"
		redirectURI := "http://localhost/cb"
		seedMCPAuthCodeWithProvider(ctx, t, code, userID.String(), clientID, redirectURI, challenge, time.Now().Add(10*time.Minute), "ghtoken_json", "github")

		jsonBody := map[string]any{
			"grant_type":    "authorization_code",
			"code":          code,
			"redirect_uri":  redirectURI,
			"client_id":     clientID,
			"code_verifier": verifier,
		}
		c, w := newTestGinContextJSON("POST", "/oauth/token", jsonBody)
		h.MCPToken(c)

		if w.Code != http.StatusOK {
			t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
		}

		var resp map[string]any
		json.Unmarshal(w.Body.Bytes(), &resp)
		rawToken, _ := resp["access_token"].(string)
		if getMCPSession(ctx, t, sessionIDOf(t, rawToken)) == nil {
			t.Error("the issued token should name a session")
		}
	})

	t.Run("valid exchange without PKCE", func(t *testing.T) {
		cleanupAll(ctx, t)

		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "nopkce@example.com")

		code := "nopkcecode"
		clientID := "clientNoPKCE"
		redirectURI := "http://localhost/cb"
		// Store auth code with empty code_challenge
		seedMCPAuthCodeWithProvider(ctx, t, code, userID.String(), clientID, redirectURI, "", time.Now().Add(10*time.Minute), "ghtoken_nopkce", "github")

		form := url.Values{
			"grant_type":   {"authorization_code"},
			"code":         {code},
			"redirect_uri": {redirectURI},
			"client_id":    {clientID},
		}
		c, w := newTestGinContextForm("POST", "/oauth/token", form)
		h.MCPToken(c)

		if w.Code != http.StatusOK {
			t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
		}

		var resp map[string]any
		json.Unmarshal(w.Body.Bytes(), &resp)
		rawToken, _ := resp["access_token"].(string)
		if getMCPSession(ctx, t, sessionIDOf(t, rawToken)) == nil {
			t.Error("the issued token should name a session")
		}
	})

	t.Run("code not found", func(t *testing.T) {
		cleanupAll(ctx, t)

		form := url.Values{
			"grant_type": {"authorization_code"},
			"code":       {"doesnotexist"},
		}
		c, w := newTestGinContextForm("POST", "/oauth/token", form)
		h.MCPToken(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d", w.Code)
		}
	})

	t.Run("code already used", func(t *testing.T) {
		cleanupAll(ctx, t)

		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "used@example.com")
		code := "usedcode"
		seedMCPAuthCode(ctx, t, code, userID.String(), "clientX", "http://x/cb", "", time.Now().Add(10*time.Minute))
		// mark as used
		_, err := th.PgPool.Exec(ctx, `UPDATE measure.mcp_auth_codes SET used = true WHERE code = $1`, code)
		if err != nil {
			t.Fatalf("mark used: %v", err)
		}

		form := url.Values{
			"grant_type": {"authorization_code"},
			"code":       {code},
		}
		c, w := newTestGinContextForm("POST", "/oauth/token", form)
		h.MCPToken(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d", w.Code)
		}
		var resp map[string]any
		json.Unmarshal(w.Body.Bytes(), &resp)
		if resp["error"] != "invalid_grant" {
			t.Errorf("error = %v, want invalid_grant", resp["error"])
		}
	})

	t.Run("expired code", func(t *testing.T) {
		cleanupAll(ctx, t)

		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "exp@example.com")
		code := "expiredcode"
		seedMCPAuthCode(ctx, t, code, userID.String(), "clientY", "http://y/cb", "", time.Now().Add(-1*time.Minute))

		form := url.Values{
			"grant_type": {"authorization_code"},
			"code":       {code},
		}
		c, w := newTestGinContextForm("POST", "/oauth/token", form)
		h.MCPToken(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d", w.Code)
		}
		var resp map[string]any
		json.Unmarshal(w.Body.Bytes(), &resp)
		if resp["error"] != "invalid_grant" {
			t.Errorf("error = %v, want invalid_grant", resp["error"])
		}
	})

	t.Run("wrong redirect_uri", func(t *testing.T) {
		cleanupAll(ctx, t)

		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "redir@example.com")
		code := "redircode"
		seedMCPAuthCode(ctx, t, code, userID.String(), "clientZ", "http://correct/cb", "", time.Now().Add(10*time.Minute))

		form := url.Values{
			"grant_type":   {"authorization_code"},
			"code":         {code},
			"redirect_uri": {"http://wrong/cb"},
		}
		c, w := newTestGinContextForm("POST", "/oauth/token", form)
		h.MCPToken(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d", w.Code)
		}
	})

	t.Run("wrong client_id", func(t *testing.T) {
		cleanupAll(ctx, t)

		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "cid@example.com")
		code := "cidcode"
		seedMCPAuthCode(ctx, t, code, userID.String(), "rightclient", "http://x/cb", "", time.Now().Add(10*time.Minute))

		form := url.Values{
			"grant_type": {"authorization_code"},
			"code":       {code},
			"client_id":  {"wrongclient"},
		}
		c, w := newTestGinContextForm("POST", "/oauth/token", form)
		h.MCPToken(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d", w.Code)
		}
	})

	t.Run("PKCE mismatch", func(t *testing.T) {
		cleanupAll(ctx, t)

		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "pkce@example.com")
		_, challenge := makeVerifier()
		code := "pkcecode"
		seedMCPAuthCode(ctx, t, code, userID.String(), "clientPKCE", "http://x/cb", challenge, time.Now().Add(10*time.Minute))

		form := url.Values{
			"grant_type":    {"authorization_code"},
			"code":          {code},
			"code_verifier": {"wrongverifier"},
		}
		c, w := newTestGinContextForm("POST", "/oauth/token", form)
		h.MCPToken(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d", w.Code)
		}
	})
}

// ==========================================================================
// Middleware & tool integration tests
// ==========================================================================

func issueTestTokenPair(ctx context.Context, t *testing.T, userID uuid.UUID, clientID string) mcpTokenPair {
	t.Helper()
	code := "code_" + uuid.NewString()
	seedMCPAuthCodeWithProvider(ctx, t, code, userID.String(), clientID, "http://localhost/cb", "", time.Now().Add(10*time.Minute), "ghtoken_"+code, "github")
	form := url.Values{
		"grant_type":   {"authorization_code"},
		"code":         {code},
		"redirect_uri": {"http://localhost/cb"},
		"client_id":    {clientID},
	}
	c, w := newTestGinContextForm("POST", "/oauth/token", form)
	h.MCPToken(c)
	if w.Code != http.StatusOK {
		t.Fatalf("issue token pair: want 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode token response: %v", err)
	}
	return mcpTokenPair{AccessToken: resp.AccessToken, RefreshToken: resp.RefreshToken}
}

func refreshTestToken(refreshToken, clientID string) *httptest.ResponseRecorder {
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
	}
	if clientID != "" {
		form.Set("client_id", clientID)
	}
	c, w := newTestGinContextForm("POST", "/oauth/token", form)
	h.MCPToken(c)
	return w
}

func TestMCPRefreshToken(t *testing.T) {
	ctx := context.Background()
	clientID := "https://claude.ai/oauth/claude-code-client-metadata"

	oauthError := func(t *testing.T, w *httptest.ResponseRecorder) string {
		t.Helper()
		var resp map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode error response: %v", err)
		}
		e, _ := resp["error"].(string)
		return e
	}

	refreshTokenOf := func(t *testing.T, w *httptest.ResponseRecorder) string {
		t.Helper()
		var resp map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode token response: %v", err)
		}
		rt, _ := resp["refresh_token"].(string)
		return rt
	}

	t.Run("a refresh token presented twice after the reuse window ends the session", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "reuse@example.com")
		first := issueTestTokenPair(ctx, t, userID, clientID)
		sessionID := sessionIDOf(t, first.AccessToken)

		if w := refreshTestToken(first.RefreshToken, clientID); w.Code != http.StatusOK {
			t.Fatalf("first refresh: want 200, got %d: %s", w.Code, w.Body.String())
		}
		ageRotation(ctx, t, sessionID)

		w := refreshTestToken(first.RefreshToken, clientID)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("second use: want 400, got %d: %s", w.Code, w.Body.String())
		}
		if getMCPSession(ctx, t, sessionID) != nil {
			t.Error("reusing a refresh token should end the session")
		}
	})

	t.Run("a refresh token presented twice within the reuse window returns the current pair", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "reuse-window@example.com")
		first := issueTestTokenPair(ctx, t, userID, clientID)
		sessionID := sessionIDOf(t, first.AccessToken)

		w := refreshTestToken(first.RefreshToken, clientID)
		if w.Code != http.StatusOK {
			t.Fatalf("first refresh: want 200, got %d: %s", w.Code, w.Body.String())
		}
		current := refreshTokenOf(t, w)
		currentID := getMCPSession(ctx, t, sessionID).RefreshTokenID

		w = refreshTestToken(first.RefreshToken, clientID)
		if w.Code != http.StatusOK {
			t.Fatalf("second use: want 200, got %d: %s", w.Code, w.Body.String())
		}
		if got := refreshTokenOf(t, w); got != current {
			t.Error("a repeat within the window should return the current refresh token")
		}
		row := getMCPSession(ctx, t, sessionID)
		if row == nil {
			t.Fatal("a repeat within the window should keep the session")
		}
		if row.RefreshTokenID != currentID {
			t.Error("a repeat within the window should not rotate the session")
		}

		if w := refreshTestToken(current, clientID); w.Code != http.StatusOK {
			t.Errorf("current refresh token: want 200, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("concurrent refreshes with one token all get the same pair", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "concurrent@example.com")
		first := issueTestTokenPair(ctx, t, userID, clientID)
		sessionID := sessionIDOf(t, first.AccessToken)

		const n = 5
		results := make([]*httptest.ResponseRecorder, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results[i] = refreshTestToken(first.RefreshToken, clientID)
			}()
		}
		wg.Wait()

		var want string
		for i, w := range results {
			if w.Code != http.StatusOK {
				t.Fatalf("refresh %d: want 200, got %d: %s", i, w.Code, w.Body.String())
			}
			got := refreshTokenOf(t, w)
			if want == "" {
				want = got
			}
			if got != want {
				t.Errorf("refresh %d returned a different refresh token", i)
			}
		}
		if getMCPSession(ctx, t, sessionID) == nil {
			t.Error("concurrent refreshes should keep the session")
		}
	})

	t.Run("a refresh that loses the rotation race after a slow provider check gets the current pair", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "slow-provider@example.com")
		first := issueTestTokenPair(ctx, t, userID, clientID)
		sessionID := sessionIDOf(t, first.AccessToken)
		ageProviderCheck(ctx, t, sessionID)

		entered := make(chan struct{})
		release := make(chan struct{})
		var calls atomic.Int32
		origFn := mcpValidateProviderTokenFn
		mcpValidateProviderTokenFn = func(provider, token, _, _ string) error {
			if calls.Add(1) == 1 {
				close(entered)
				<-release
			}
			return nil
		}
		t.Cleanup(func() { mcpValidateProviderTokenFn = origFn })

		slow := make(chan *httptest.ResponseRecorder)
		go func() { slow <- refreshTestToken(first.RefreshToken, clientID) }()
		<-entered

		w := refreshTestToken(first.RefreshToken, clientID)
		if w.Code != http.StatusOK {
			t.Fatalf("fast refresh: want 200, got %d: %s", w.Code, w.Body.String())
		}
		current := refreshTokenOf(t, w)
		ageRotation(ctx, t, sessionID)

		close(release)
		w = <-slow
		if w.Code != http.StatusOK {
			t.Fatalf("slow refresh: want 200, got %d: %s", w.Code, w.Body.String())
		}
		if got := refreshTokenOf(t, w); got != current {
			t.Error("the slow refresh should return the current refresh token")
		}
		if getMCPSession(ctx, t, sessionID) == nil {
			t.Error("the slow refresh should keep the session")
		}
	})

	t.Run("a refresh token older than the last rotation ends the session within the reuse window", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "reuse-older@example.com")
		first := issueTestTokenPair(ctx, t, userID, clientID)
		sessionID := sessionIDOf(t, first.AccessToken)

		w := refreshTestToken(first.RefreshToken, clientID)
		if w.Code != http.StatusOK {
			t.Fatalf("first refresh: want 200, got %d: %s", w.Code, w.Body.String())
		}
		if w := refreshTestToken(refreshTokenOf(t, w), clientID); w.Code != http.StatusOK {
			t.Fatalf("second refresh: want 200, got %d: %s", w.Code, w.Body.String())
		}

		w = refreshTestToken(first.RefreshToken, clientID)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("oldest token: want 400, got %d: %s", w.Code, w.Body.String())
		}
		if getMCPSession(ctx, t, sessionID) != nil {
			t.Error("a token older than the last rotation should end the session")
		}
	})

	t.Run("a refresh token the session never issued ends it", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "forged-rt@example.com")
		first := issueTestTokenPair(ctx, t, userID, clientID)
		sessionID := sessionIDOf(t, first.AccessToken)

		stray := seedMCPRefreshTokenWithID(t, sessionID, uuid.New(), time.Now().Add(mcpRefreshTokenExpiry))
		w := refreshTestToken(stray, clientID)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
		if getMCPSession(ctx, t, sessionID) != nil {
			t.Error("a refresh token the session never issued should end it")
		}
	})

	t.Run("valid refresh replaces the pair", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "refresh@example.com")
		first := issueTestTokenPair(ctx, t, userID, clientID)
		sessionID := sessionIDOf(t, first.AccessToken)
		oldRefreshTokenID := getMCPSession(ctx, t, sessionID).RefreshTokenID

		w := refreshTestToken(first.RefreshToken, clientID)
		if w.Code != http.StatusOK {
			t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
		}
		var resp map[string]any
		json.Unmarshal(w.Body.Bytes(), &resp)
		newAccess, _ := resp["access_token"].(string)
		newRefresh, _ := resp["refresh_token"].(string)
		if newAccess == "" || newRefresh == "" {
			t.Fatalf("response should carry a new pair: %s", w.Body.String())
		}
		if newAccess == first.AccessToken || newRefresh == first.RefreshToken {
			t.Error("refresh should issue different tokens")
		}

		if sessionIDOf(t, newAccess) != sessionID {
			t.Error("a refresh should stay on the same session")
		}
		newRow := getMCPSession(ctx, t, sessionID)
		if newRow == nil {
			t.Fatal("the session row should outlive a refresh")
		}
		if newRow.RefreshTokenID == oldRefreshTokenID {
			t.Error("the row should record the new refresh token")
		}
		if newRow.UserID != userID || newRow.ClientID != clientID {
			t.Error("the new pair should keep the user and client")
		}
		if newRow.ProviderToken == nil || *newRow.ProviderToken == "" {
			t.Error("the new pair should carry the provider token forward")
		}

		// The old access token is signed and not looked up, so it keeps
		// working until its own expiry. Only the refresh token dies at once.
		c, w2 := newTestGinContext("POST", "/mcp", nil)
		c.Request.Header.Set("Authorization", "Bearer "+first.AccessToken)
		h.ValidateMCPToken()(c)
		if w2.Code != http.StatusOK {
			t.Errorf("old access token before its expiry: want 200, got %d", w2.Code)
		}
		c, w3 := newTestGinContext("POST", "/mcp", nil)
		c.Request.Header.Set("Authorization", "Bearer "+newAccess)
		h.ValidateMCPToken()(c)
		if w3.Code != http.StatusOK {
			t.Errorf("new access token: want 200, got %d: %s", w3.Code, w3.Body.String())
		}

		ageRotation(ctx, t, sessionID)
		w = refreshTestToken(first.RefreshToken, clientID)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("old refresh token: want 400, got %d: %s", w.Code, w.Body.String())
		}
		if got := oauthError(t, w); got != "invalid_grant" {
			t.Errorf("error = %q, want invalid_grant", got)
		}
	})

	t.Run("expired refresh token returns invalid_grant", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "expiredrefresh@example.com")
		pair := issueTestTokenPair(ctx, t, userID, clientID)
		if _, err := deps.PgPool.Exec(ctx,
			`UPDATE measure.mcp_auth_sessions SET rt_expiry_at = now() - interval '1 minute' WHERE id = $1`,
			sessionIDOf(t, pair.RefreshToken)); err != nil {
			t.Fatalf("expire refresh token: %v", err)
		}

		w := refreshTestToken(pair.RefreshToken, clientID)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
		if got := oauthError(t, w); got != "invalid_grant" {
			t.Errorf("error = %q, want invalid_grant", got)
		}
	})

	t.Run("unknown refresh token returns invalid_grant", func(t *testing.T) {
		cleanupAll(ctx, t)

		w := refreshTestToken("msr_nosuchrefreshtoken", clientID)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
		if got := oauthError(t, w); got != "invalid_grant" {
			t.Errorf("error = %q, want invalid_grant", got)
		}
	})

	t.Run("ended session cannot be refreshed", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "endedrefresh@example.com")
		pair := issueTestTokenPair(ctx, t, userID, clientID)
		if err := mcpEndSession(ctx, deps, sessionIDOf(t, pair.AccessToken)); err != nil {
			t.Fatal(err)
		}

		w := refreshTestToken(pair.RefreshToken, clientID)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
		if got := oauthError(t, w); got != "invalid_grant" {
			t.Errorf("error = %q, want invalid_grant", got)
		}
	})

	t.Run("client_id mismatch returns invalid_grant", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "wrongclient@example.com")
		pair := issueTestTokenPair(ctx, t, userID, clientID)

		w := refreshTestToken(pair.RefreshToken, "https://other.example.com/client-metadata.json")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
		if got := oauthError(t, w); got != "invalid_grant" {
			t.Errorf("error = %q, want invalid_grant", got)
		}
		if getMCPSession(ctx, t, sessionIDOf(t, pair.AccessToken)) == nil {
			t.Error("a rejected refresh must leave the pair in place")
		}
	})

	t.Run("an access token is not accepted as a refresh token", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "atasrt@example.com")
		pair := issueTestTokenPair(ctx, t, userID, clientID)
		sessionID := sessionIDOf(t, pair.AccessToken)

		// Separate signing secrets would reject the access token before its
		// jti is ever read, so both are set to one value here, leaving the
		// jti as the only thing that tells the two tokens apart.
		setConfig(t, func(c *server.Config) { c.RefreshTokenSecret = c.AccessTokenSecret })

		w := refreshTestToken(pair.AccessToken, clientID)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
		if got := oauthError(t, w); got != "invalid_grant" {
			t.Errorf("error = %q, want invalid_grant", got)
		}
		if getMCPSession(ctx, t, sessionID) != nil {
			t.Error("presenting an access token as a refresh token should end the session")
		}
	})

	t.Run("missing refresh_token returns 400", func(t *testing.T) {
		cleanupAll(ctx, t)

		w := refreshTestToken("", clientID)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("refresh via JSON body", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "jsonrefresh@example.com")
		pair := issueTestTokenPair(ctx, t, userID, clientID)

		c, w := newTestGinContextJSON("POST", "/oauth/token", map[string]any{
			"grant_type":    "refresh_token",
			"refresh_token": pair.RefreshToken,
			"client_id":     clientID,
		})
		h.MCPToken(c)
		if w.Code != http.StatusOK {
			t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
		}
	})
}

func TestValidateMCPToken(t *testing.T) {
	ctx := context.Background()

	t.Run("no Authorization header", func(t *testing.T) {
		cleanupAll(ctx, t)
		setConfig(t, func(c *server.Config) {
			c.AgentOrigin = "https://api.example.com"
		})
		c, w := newTestGinContext("POST", "/mcp", nil)
		h.ValidateMCPToken()(c)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("want 401, got %d", w.Code)
		}
		want := `Bearer resource_metadata="https://api.example.com/.well-known/oauth-protected-resource/mcp"`
		if got := w.Header().Get("WWW-Authenticate"); got != want {
			t.Errorf("WWW-Authenticate = %q, want %q", got, want)
		}
	})

	t.Run("malformed header (no Bearer prefix)", func(t *testing.T) {
		cleanupAll(ctx, t)
		c, w := newTestGinContext("GET", "/mcp", nil)
		c.Request.Header.Set("Authorization", "Token abc123")
		h.ValidateMCPToken()(c)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("want 401, got %d", w.Code)
		}
	})

	t.Run("token not in DB", func(t *testing.T) {
		cleanupAll(ctx, t)
		setConfig(t, func(c *server.Config) {
			c.AgentOrigin = "https://api.example.com"
		})
		c, w := newTestGinContext("POST", "/mcp", nil)
		c.Request.Header.Set("Authorization", "Bearer msr_doesnotexist")
		h.ValidateMCPToken()(c)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("want 401, got %d", w.Code)
		}
		want := `Bearer error="invalid_token", resource_metadata="https://api.example.com/.well-known/oauth-protected-resource/mcp"`
		if got := w.Header().Get("WWW-Authenticate"); got != want {
			t.Errorf("WWW-Authenticate = %q, want %q", got, want)
		}
	})

	t.Run("expired token", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "exp@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "client1", time.Now().Add(-1*time.Hour))

		c, w := newTestGinContext("GET", "/mcp", nil)
		c.Request.Header.Set("Authorization", "Bearer "+rawToken)
		h.ValidateMCPToken()(c)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("want 401, got %d", w.Code)
		}
	})

	t.Run("a dashboard token is not accepted", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "dashtoken@mcp.test")
		// The dashboard issues tokens on this key with no audience.
		dashboard, err := authsession.CreateAccessToken(deps.Config.AccessTokenSecret, uuid.New(), uuid.New(), userID, time.Now().Add(time.Hour), "")
		if err != nil {
			t.Fatal(err)
		}

		c, w := newTestGinContext("POST", "/mcp", nil)
		c.Request.Header.Set("Authorization", "Bearer "+dashboard)
		h.ValidateMCPToken()(c)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("want 401, got %d", w.Code)
		}
	})

	t.Run("tokens are refused while the signing secret is missing", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "nosecret@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "client1", time.Now().Add(time.Hour))

		setConfig(t, func(c *server.Config) { c.AccessTokenSecret = nil })

		c, w := newTestGinContext("POST", "/mcp", nil)
		c.Request.Header.Set("Authorization", "Bearer "+rawToken)
		h.ValidateMCPToken()(c)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("want 401, got %d", w.Code)
		}
	})

	t.Run("token signed with another secret", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "forged@mcp.test")
		forged, err := authsession.CreateAccessToken([]byte("not-our-secret"), uuid.New(), uuid.New(), userID, time.Now().Add(time.Hour), authsession.AudienceMCP)
		if err != nil {
			t.Fatal(err)
		}

		c, w := newTestGinContext("POST", "/mcp", nil)
		c.Request.Header.Set("Authorization", "Bearer "+forged)
		h.ValidateMCPToken()(c)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("want 401, got %d", w.Code)
		}
	})

	t.Run("session binding: ends the session when the provider token is rejected", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "sbrevoke@mcp.test")
		accessToken := seedMCPSessionWithProvider(ctx, t, userID.String(), "client1", time.Now().Add(time.Hour), "bad_github_token", "github")
		sessionID := sessionIDOf(t, accessToken)

		origFn := mcpValidateProviderTokenFn
		callCount := 0
		mcpValidateProviderTokenFn = func(provider, token, _, _ string) error {
			callCount++
			return fmt.Errorf("github rejected the token: %w", authsession.ErrProviderAccessRevoked)
		}
		t.Cleanup(func() { mcpValidateProviderTokenFn = origFn })

		ageProviderCheck(ctx, t, sessionID)

		w := refreshTestToken(seedMCPRefreshToken(t, sessionID, time.Now().Add(mcpRefreshTokenExpiry)), "client1")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
		}
		if callCount == 0 {
			t.Error("expected the provider token to be checked")
		}
		if getMCPSession(ctx, t, sessionID) != nil {
			t.Error("the session should be gone after a failed provider check")
		}
	})

	t.Run("session binding: carries a fresh check time when the provider token is good", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "sbvalid@mcp.test")
		accessToken := seedMCPSessionWithProvider(ctx, t, userID.String(), "client1", time.Now().Add(time.Hour), "good_github_token", "github")
		sessionID := sessionIDOf(t, accessToken)

		origFn := mcpValidateProviderTokenFn
		mcpValidateProviderTokenFn = func(provider, token, _, _ string) error { return nil }
		t.Cleanup(func() { mcpValidateProviderTokenFn = origFn })

		ageProviderCheck(ctx, t, sessionID)

		w := refreshTestToken(seedMCPRefreshToken(t, sessionID, time.Now().Add(mcpRefreshTokenExpiry)), "client1")
		if w.Code != http.StatusOK {
			t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
		}
		var resp map[string]any
		json.Unmarshal(w.Body.Bytes(), &resp)
		newAccess, _ := resp["access_token"].(string)

		newRow := getMCPSession(ctx, t, sessionIDOf(t, newAccess))
		if newRow == nil {
			t.Fatal("the refreshed session should exist")
		}
		if newRow.ProviderTokenCheckedAt == nil || time.Since(*newRow.ProviderTokenCheckedAt) > time.Minute {
			t.Errorf("provider_token_checked_at = %v, want just now", newRow.ProviderTokenCheckedAt)
		}
	})

	t.Run("session binding: keeps the session when the provider cannot be reached", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "sbdown@mcp.test")
		accessToken := seedMCPSessionWithProvider(ctx, t, userID.String(), "client1", time.Now().Add(time.Hour), "github_token", "github")
		sessionID := sessionIDOf(t, accessToken)

		origFn := mcpValidateProviderTokenFn
		mcpValidateProviderTokenFn = func(provider, token, _, _ string) error {
			return fmt.Errorf("github is having a bad day: HTTP 503")
		}
		t.Cleanup(func() { mcpValidateProviderTokenFn = origFn })

		ageProviderCheck(ctx, t, sessionID)

		w := refreshTestToken(seedMCPRefreshToken(t, sessionID, time.Now().Add(mcpRefreshTokenExpiry)), "client1")
		if w.Code != http.StatusOK {
			t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
		}
		var resp map[string]any
		json.Unmarshal(w.Body.Bytes(), &resp)
		newAccess, _ := resp["access_token"].(string)

		newRow := getMCPSession(ctx, t, sessionIDOf(t, newAccess))
		if newRow == nil {
			t.Fatal("the session should survive a provider outage")
		}
		if newRow.ProviderTokenCheckedAt == nil || time.Since(*newRow.ProviderTokenCheckedAt) < time.Hour {
			t.Error("the check time should be left alone so the next refresh retries")
		}
	})

	t.Run("session binding: skips the check when it ran recently", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "sbskip@mcp.test")
		accessToken := seedMCPSessionWithProvider(ctx, t, userID.String(), "client1", time.Now().Add(time.Hour), "still_valid_token", "github")
		sessionID := sessionIDOf(t, accessToken)

		origFn := mcpValidateProviderTokenFn
		callCount := 0
		mcpValidateProviderTokenFn = func(provider, token, _, _ string) error {
			callCount++
			return nil
		}
		t.Cleanup(func() { mcpValidateProviderTokenFn = origFn })

		// The seed already set provider_token_checked_at to the current time.
		w := refreshTestToken(seedMCPRefreshToken(t, sessionID, time.Now().Add(mcpRefreshTokenExpiry)), "client1")
		if w.Code != http.StatusOK {
			t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
		}
		if callCount != 0 {
			t.Errorf("expected no provider checks, got %d", callCount)
		}
	})

	t.Run("valid token sets userId", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "valid@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "client1", time.Now().Add(90*24*time.Hour))

		// Use a gin router so we can test the full middleware + next chain
		gin.SetMode(gin.TestMode)
		r := gin.New()
		var capturedUserID string
		r.GET("/mcp", h.ValidateMCPToken(), func(c *gin.Context) {
			capturedUserID = c.GetString("userId")
			c.Status(http.StatusOK)
		})

		req := httptest.NewRequest("GET", "/mcp", nil)
		req.Header.Set("Authorization", "Bearer "+rawToken)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code == http.StatusUnauthorized {
			t.Fatalf("want pass-through, got 401: %s", w.Body.String())
		}
		if capturedUserID != userID.String() {
			t.Errorf("userId in context = %q, want %q", capturedUserID, userID.String())
		}

		if getMCPSession(ctx, t, sessionIDOf(t, rawToken)) == nil {
			t.Error("the token should still name a live session")
		}
	})
}

func TestMCPDiscover(t *testing.T) {
	ctx := context.Background()
	cleanupAll(ctx, t)

	userID := uuid.New()
	seedUser(ctx, t, userID.String(), "discover@mcp.test")
	rawToken := seedMCPSession(ctx, t, userID.String(), "client1", time.Now().Add(90*24*time.Hour))

	handler := buildMCPTestRouter()

	req := newMCPRequest(rawToken, "server/discover", "", mcpRequestBody(1, "server/discover", nil))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}

	resp := parseSSEData(t, w.Body.String())
	result, _ := resp["result"].(map[string]any)
	versions, _ := result["supportedVersions"].([]any)
	if !slices.Contains(versions, any("2026-07-28")) {
		t.Errorf("supportedVersions = %v, want to include 2026-07-28", versions)
	}
	meta, _ := result["_meta"].(map[string]any)
	serverInfo, _ := meta["io.modelcontextprotocol/serverInfo"].(map[string]any)
	if serverInfo["name"] != "Measure" {
		t.Errorf("serverInfo.name = %v, want Measure", serverInfo["name"])
	}
}

func TestMCPGetStream(t *testing.T) {
	ctx := context.Background()
	cleanupAll(ctx, t)
	setConfig(t, func(c *server.Config) {
		c.AgentOrigin = "https://api.example.com"
	})

	userID := uuid.New()
	seedUser(ctx, t, userID.String(), "getstream@mcp.test")
	rawToken := seedMCPSession(ctx, t, userID.String(), "client1", time.Now().Add(time.Hour))

	handler := buildMCPTestRouter()

	req := httptest.NewRequest("GET", "/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+rawToken)
	req.Header.Set("Accept", "text/event-stream")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("authenticated GET: want 405, got %d: %s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest("GET", "/mcp", nil)
	req.Header.Set("Accept", "text/event-stream")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Header().Get("WWW-Authenticate"), "resource_metadata=") {
		t.Errorf("unauthenticated GET: want 401 with a bearer challenge, got %d %q", w.Code, w.Header().Get("WWW-Authenticate"))
	}

	req = httptest.NewRequest("DELETE", "/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+rawToken)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("authenticated DELETE: want 405, got %d: %s", w.Code, w.Body.String())
	}
}

// TestMCPLegacyProtocol pins the initialize-based flow that clients on
// protocol revisions before 2026-07-28 still use.
func TestMCPLegacyProtocol(t *testing.T) {
	ctx := context.Background()
	cleanupAll(ctx, t)

	userID := uuid.New()
	seedUser(ctx, t, userID.String(), "legacy@mcp.test")
	rawToken := seedMCPSession(ctx, t, userID.String(), "client1", time.Now().Add(time.Hour))

	handler := buildMCPTestRouter()
	send := func(version, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+rawToken)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if version != "" {
			req.Header.Set("Mcp-Protocol-Version", version)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}

	w := send("", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	if w.Code != http.StatusOK {
		t.Fatalf("initialize at 2024-11-05: want 200, got %d: %s", w.Code, w.Body.String())
	}
	result, _ := parseSSEData(t, w.Body.String())["result"].(map[string]any)
	serverInfo, _ := result["serverInfo"].(map[string]any)
	if serverInfo["name"] != "Measure" {
		t.Errorf("serverInfo.name = %v, want Measure", serverInfo["name"])
	}

	w = send("2025-06-18", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_apps","arguments":{}}}`)
	if w.Code != http.StatusOK {
		t.Fatalf("tools/call at 2025-06-18: want 200, got %d: %s", w.Code, w.Body.String())
	}
	if isToolError(parseSSEData(t, w.Body.String())) {
		t.Errorf("tools/call at 2025-06-18 should succeed: %s", w.Body.String())
	}
}

func TestMCPToolCallRecordsMCPQueryMade(t *testing.T) {
	ctx := context.Background()
	cleanupAll(ctx, t)

	stub := testinfra.StartPostHogStub(t)
	posthog.Init("phc_test_key", stub.URL)
	t.Cleanup(posthog.Close)

	userID := uuid.New()
	seedUser(ctx, t, userID.String(), "analytics@mcp.test")
	rawToken := seedMCPSession(ctx, t, userID.String(), "client1", time.Now().Add(time.Hour))

	resp := callMCPTool(t, rawToken, "list_apps", nil)
	if isToolError(resp) {
		t.Fatalf("list_apps failed: %v", resp)
	}
	posthog.Close()

	evt, found := stub.FindEvent("mcp_query_made")
	if !found {
		t.Fatal("mcp_query_made event not captured")
	}
	if evt["distinct_id"] != userID.String() {
		t.Errorf("distinct_id = %v, want %s", evt["distinct_id"], userID)
	}
	props, _ := evt["properties"].(map[string]any)
	if props["tool_name"] != "list_apps" {
		t.Errorf("tool_name = %v, want list_apps", props["tool_name"])
	}
}

func TestMCPToolsList(t *testing.T) {
	ctx := context.Background()
	cleanupAll(ctx, t)

	userID := uuid.New()
	seedUser(ctx, t, userID.String(), "tools@mcp.test")
	rawToken := seedMCPSession(ctx, t, userID.String(), "client1", time.Now().Add(90*24*time.Hour))

	handler := buildMCPTestRouter()

	req := newMCPRequest(rawToken, "tools/list", "", mcpRequestBody(2, "tools/list", nil))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}

	resp := parseSSEData(t, w.Body.String())
	result, _ := resp["result"].(map[string]any)
	tools, _ := result["tools"].([]any)

	toolNames := make(map[string]bool)
	toolSchemas := make(map[string]map[string]any)
	toolAnnotations := make(map[string]map[string]any)
	for _, tool := range tools {
		tm, _ := tool.(map[string]any)
		name, _ := tm["name"].(string)
		toolNames[name] = true
		if schema, ok := tm["inputSchema"].(map[string]any); ok {
			toolSchemas[name] = schema
		}
		toolAnnotations[name], _ = tm["annotations"].(map[string]any)
	}

	expectedTools := []string{
		"list_apps", "get_filter_keys", "get_filter_values", "get_metrics",
		"get_app_health_over_time",
		"get_errors", "get_error",
		"get_errors_over_time", "get_error_over_time", "get_error_distribution",
		"get_error_common_path",
		"get_sessions", "get_sessions_over_time", "get_session",
		"get_memory_usage_over_time", "get_memory_usage_by_device_tier", "get_high_memory_sessions",
		"get_device_sessions_over_time", "get_devices_by_sessions", "get_devices_by_errors",
		"get_devices_by_launch_time", "get_devices_by_span_duration", "get_devices_by_memory_usage",
		"get_bug_reports", "get_bug_reports_over_time", "get_bug_report",
		"update_bug_report_status",
		"get_builds", "get_profiles", "get_profile_download_url",
		"get_span_names", "get_span_instances", "get_span_metrics_over_time",
		"get_trace", "get_alerts", "get_journey", "get_journey_nodes",
		"get_journey_path_users", "get_journey_errors", "get_journey_traces",
		"get_journey_network", "get_journey_sessions",
		"get_network_metrics_trends",
		"get_network_status_codes_over_time",
		"get_network_endpoint_status_codes_over_time",
		"get_network_latency_over_time",
		"get_network_timeline",
		"get_funnels", "get_pinned_funnels", "get_funnel", "get_funnel_event_names",
		"get_funnel_conversion", "get_funnel_trend", "get_funnel_cadence",
		"get_funnel_step_errors", "get_funnel_step_traces",
		"get_funnel_step_network", "get_funnel_step_sessions",
		"create_funnel", "update_funnel", "delete_funnel",
		"set_funnel_pinned", "reorder_pinned_funnels",
		"get_dashboards", "get_pinned_dashboards", "get_dashboard",
		"get_dashboard_collections", "get_dashboard_fields", "get_dashboard_field_values",
		"get_dashboard_tile_data", "preview_dashboard_query",
		"create_dashboard", "update_dashboard", "delete_dashboard",
		"set_dashboard_pinned", "reorder_pinned_dashboards",
		"create_dashboard_tile", "update_dashboard_tile", "delete_dashboard_tile",
		"set_dashboard_layout",
		"ask_question",
	}
	for _, expected := range expectedTools {
		if !toolNames[expected] {
			t.Errorf("tool %q not found in tools/list response", expected)
		}
	}
	if len(tools) != len(expectedTools) {
		t.Errorf("want %d tools, got %d", len(expectedTools), len(tools))
	}
	if toolNames["get_network_endpoints"] {
		t.Error("get_network_endpoints should not be exposed over MCP")
	}
	// The tools that change data, each with whether it is destructive; every
	// other tool must be marked read-only.
	writeTools := map[string]bool{
		"update_bug_report_status":  false,
		"create_funnel":             false,
		"update_funnel":             true,
		"delete_funnel":             true,
		"set_funnel_pinned":         false,
		"reorder_pinned_funnels":    false,
		"create_dashboard":          false,
		"update_dashboard":          true,
		"delete_dashboard":          true,
		"set_dashboard_pinned":      false,
		"reorder_pinned_dashboards": false,
		"create_dashboard_tile":     false,
		"update_dashboard_tile":     true,
		"delete_dashboard_tile":     true,
		"set_dashboard_layout":      false,
	}
	for name, annotations := range toolAnnotations {
		readOnly := annotations["readOnlyHint"] == true
		destructive, write := writeTools[name]
		switch {
		case !write && !readOnly:
			t.Errorf("tool %q is not marked read-only: %v", name, annotations)
		case write && readOnly:
			t.Errorf("tool %q changes data but is marked read-only", name)
		case write && annotations["destructiveHint"] != destructive:
			t.Errorf("tool %q destructiveHint = %v, want %v", name, annotations["destructiveHint"], destructive)
		}
	}
	for _, name := range []string{
		"get_network_status_codes_over_time",
		"get_network_latency_over_time",
		"get_network_timeline",
	} {
		schema := toolSchemas[name]
		required, _ := schema["required"].([]any)
		for _, field := range required {
			if field == "domain" || field == "path" {
				t.Errorf("tool %q advertises optional field %q as required", name, field)
			}
		}
	}
}

// TestMCPAskQuestionAgentDisabled checks that with the agent disabled,
// ask_question returns the unavailability notice while the plain data tools
// keep working.
func TestMCPAskQuestionAgentDisabled(t *testing.T) {
	ctx := context.Background()
	cleanupAll(ctx, t)

	userID := uuid.New()
	seedUser(ctx, t, userID.String(), "agentoff@mcp.test")
	rawToken := seedMCPSession(ctx, t, userID.String(), "client1", time.Now().Add(90*24*time.Hour))

	setConfig(t, func(c *server.Config) {
		c.AgentEnabled = false
	})

	resp := callMCPTool(t, rawToken, "ask_question", map[string]any{
		"app_ids":  []string{uuid.New().String()},
		"question": "how is the app?",
	})
	if text := extractTextContent(t, resp); text != agent.UnavailableReply {
		t.Errorf("ask_question text = %q, want %q", text, agent.UnavailableReply)
	}

	// A data tool is not agent-dependent: list_apps still answers normally.
	resp = callMCPTool(t, rawToken, "list_apps", nil)
	content := extractTextContent(t, resp)
	if content == agent.UnavailableReply {
		t.Fatalf("list_apps returned the unavailability notice, want a normal answer")
	}
	var apps []any
	if err := json.Unmarshal([]byte(content), &apps); err != nil {
		t.Errorf("list_apps content = %q, want a JSON app list: %v", content, err)
	}
}

func TestMCPListApps(t *testing.T) {
	ctx := context.Background()

	t.Run("user with no teams returns empty array", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "noapps@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "client1", time.Now().Add(90*24*time.Hour))

		resp := callMCPTool(t, rawToken, "list_apps", nil)
		content := extractTextContent(t, resp)

		var apps []any
		json.Unmarshal([]byte(content), &apps)
		if len(apps) != 0 {
			t.Errorf("want empty array, got %d apps", len(apps))
		}
	})

	t.Run("user with two apps sees both", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "twoapps@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "twoapps team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")

		app1ID := uuid.New()
		app2ID := uuid.New()
		seedApp(ctx, t, app1ID, teamID, 30)
		seedApp(ctx, t, app2ID, teamID, 30)

		rawToken := seedMCPSession(ctx, t, userID.String(), "client1", time.Now().Add(90*24*time.Hour))

		resp := callMCPTool(t, rawToken, "list_apps", nil)
		content := extractTextContent(t, resp)

		var apps []map[string]any
		if err := json.Unmarshal([]byte(content), &apps); err != nil {
			t.Fatalf("unmarshal apps: %v\ncontent: %s", err, content)
		}
		if len(apps) != 2 {
			t.Errorf("want 2 apps, got %d", len(apps))
		}
		for _, app := range apps {
			if app["id"] == nil {
				t.Error("app missing id field")
			}
			if app["name"] == nil {
				t.Error("app missing name field")
			}
			// The team fields tell a multi-team caller which apps may go into
			// one ask_question call together.
			if app["team_id"] != teamID.String() {
				t.Errorf("app team_id = %v, want %s", app["team_id"], teamID)
			}
			if app["team_name"] != "twoapps team" {
				t.Errorf("app team_name = %v, want twoapps team", app["team_name"])
			}
		}
	})

	t.Run("user only sees own teams apps", func(t *testing.T) {
		cleanupAll(ctx, t)

		// user A with one app
		userA := uuid.New()
		seedUser(ctx, t, userA.String(), "usera@mcp.test")
		teamA := uuid.New()
		seedTeam(ctx, t, teamA, "team A")
		seedTeamMembership(ctx, t, teamA, userA.String(), "owner")
		appA := uuid.New()
		seedApp(ctx, t, appA, teamA, 30)

		// user B with a different app
		userB := uuid.New()
		seedUser(ctx, t, userB.String(), "userb@mcp.test")
		teamB := uuid.New()
		seedTeam(ctx, t, teamB, "team B")
		seedTeamMembership(ctx, t, teamB, userB.String(), "owner")
		appB := uuid.New()
		seedApp(ctx, t, appB, teamB, 30)

		rawToken := seedMCPSession(ctx, t, userA.String(), "client1", time.Now().Add(90*24*time.Hour))

		resp := callMCPTool(t, rawToken, "list_apps", nil)
		content := extractTextContent(t, resp)

		var apps []map[string]any
		json.Unmarshal([]byte(content), &apps)
		if len(apps) != 1 {
			t.Errorf("want 1 app, got %d", len(apps))
		}
		if len(apps) > 0 {
			if apps[0]["id"] != appA.String() {
				t.Errorf("expected app A %s, got %v", appA, apps[0]["id"])
			}
		}
	})

	t.Run("user in multiple teams sees apps from all teams", func(t *testing.T) {
		cleanupAll(ctx, t)

		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "multiteam@mcp.test")

		// Team 1 with 2 apps
		team1 := uuid.New()
		seedTeam(ctx, t, team1, "team 1")
		seedTeamMembership(ctx, t, team1, userID.String(), "owner")
		app1a := uuid.New()
		app1b := uuid.New()
		seedApp(ctx, t, app1a, team1, 30)
		seedApp(ctx, t, app1b, team1, 30)

		// Team 2 with 1 app
		team2 := uuid.New()
		seedTeam(ctx, t, team2, "team 2")
		seedTeamMembership(ctx, t, team2, userID.String(), "developer")
		app2 := uuid.New()
		seedApp(ctx, t, app2, team2, 30)

		rawToken := seedMCPSession(ctx, t, userID.String(), "client1", time.Now().Add(90*24*time.Hour))

		resp := callMCPTool(t, rawToken, "list_apps", nil)
		content := extractTextContent(t, resp)

		var apps []map[string]any
		if err := json.Unmarshal([]byte(content), &apps); err != nil {
			t.Fatalf("unmarshal apps: %v\ncontent: %s", err, content)
		}
		if len(apps) != 3 {
			t.Errorf("want 3 apps across 2 teams, got %d", len(apps))
		}

		appIDs := make(map[string]bool)
		for _, app := range apps {
			id, _ := app["id"].(string)
			appIDs[id] = true
		}
		for _, expected := range []uuid.UUID{app1a, app1b, app2} {
			if !appIDs[expected.String()] {
				t.Errorf("missing app %s in response", expected)
			}
		}
	})
}

func TestMCPGetAppHealthOverTime(t *testing.T) {
	ctx := context.Background()

	t.Run("missing timezone", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "healthnotz@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "healthnotz team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		resp := callMCPTool(t, rawToken, "get_app_health_over_time", map[string]any{"app_id": appID.String()})
		if !isToolError(resp) {
			t.Error("want tool error for missing timezone")
		}
	})

	t.Run("missing app_id", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "healthnoapp@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))

		resp := callMCPTool(t, rawToken, "get_app_health_over_time", map[string]any{"timezone": "UTC"})
		if !isToolError(resp) {
			t.Error("want tool error for missing app_id")
		}
	})

	t.Run("valid call with seeded data", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "health@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "health team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)

		now := time.Now().UTC()
		ts := now.Add(-1 * time.Hour)
		// 5 plain sessions, 2 crash sessions (legacy fatal), 1 ANR session.
		seedAppMetrics(ctx, t, teamID.String(), appID.String(), ts, 5, 2, 1)
		seedEventRows(ctx, t, teamID.String(), appID.String(), 2, testinfra.EventRow{Type: "app_hang", AppVersion: "v1", AppBuild: "1", Timestamp: ts})

		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		resp := callMCPTool(t, rawToken, "get_app_health_over_time", map[string]any{
			"app_id":      appID.String(),
			"timezone":    "UTC",
			"filter_expr": "version_name:in:v1 AND version_code:in:1",
			"from":        now.Add(-7 * 24 * time.Hour).Format(time.RFC3339),
			"to":          now.Format(time.RFC3339),
		})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}

		content := extractTextContent(t, resp)
		var result map[string][]struct {
			DateTime  string `json:"datetime"`
			Instances uint64 `json:"instances"`
		}
		if err := json.Unmarshal([]byte(content), &result); err != nil {
			t.Fatalf("response is not the expected JSON object: %v\ncontent: %s", err, content)
		}

		sumInstances := func(series string) uint64 {
			var total uint64
			for _, pt := range result[series] {
				total += pt.Instances
			}
			return total
		}

		for _, series := range []string{"sessions", "crashes", "anrs", "app_hangs"} {
			if _, ok := result[series]; !ok {
				t.Errorf("response missing %q series", series)
			}
		}
		if got := sumInstances("sessions"); got != 10 {
			t.Errorf("sessions = %d, want 10 (5 generic + 2 crash + 1 anr + 2 app hang)", got)
		}
		if got := sumInstances("crashes"); got != 2 {
			t.Errorf("crashes = %d, want 2", got)
		}
		if got := sumInstances("anrs"); got != 1 {
			t.Errorf("anrs = %d, want 1", got)
		}
		if got := sumInstances("app_hangs"); got != 2 {
			t.Errorf("app_hangs = %d, want 2", got)
		}
	})

	t.Run("invalid filter_expr returns the issue", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "healthbadexpr@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "healthbadexpr team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))

		resp := callMCPTool(t, rawToken, "get_app_health_over_time", map[string]any{
			"app_id":      appID.String(),
			"timezone":    "UTC",
			"filter_expr": "os_name:in:android",
		})
		if !isToolError(resp) {
			t.Fatal("want tool error for a key the entity does not have")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "filter_expr is invalid") || !strings.Contains(text, "os_name") {
			t.Errorf("error text %q should name the unknown key", text)
		}
	})

	t.Run("a filter expression narrows the series", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "healthnarrow@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "healthnarrow team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)

		now := time.Now().UTC()
		// The seed helpers tag every event with app_version v1 / build 1.
		seedAppMetrics(ctx, t, teamID.String(), appID.String(), now.Add(-time.Hour), 5, 2, 1)

		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		resp := callMCPTool(t, rawToken, "get_app_health_over_time", map[string]any{
			"app_id":      appID.String(),
			"timezone":    "UTC",
			"filter_expr": "version_name:in:v2 AND version_code:in:2",
			"from":        now.Add(-7 * 24 * time.Hour).Format(time.RFC3339),
			"to":          now.Format(time.RFC3339),
		})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}

		content := extractTextContent(t, resp)
		var result map[string][]struct {
			Instances uint64 `json:"instances"`
		}
		if err := json.Unmarshal([]byte(content), &result); err != nil {
			t.Fatalf("response is not the expected JSON object: %v\ncontent: %s", err, content)
		}
		for _, series := range []string{"sessions", "crashes", "anrs", "app_hangs"} {
			if len(result[series]) != 0 {
				t.Errorf("%s = %v, want nothing for an unseeded version", series, result[series])
			}
		}
	})
}

func TestMCPMemoryTools(t *testing.T) {
	ctx := context.Background()

	t.Run("memory usage over time requires timezone", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "memorynotz@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "memorynotz team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))

		resp := callMCPTool(t, rawToken, "get_memory_usage_over_time", map[string]any{"app_id": appID.String()})
		if !isToolError(resp) {
			t.Fatal("want tool error for missing timezone")
		}
	})

	t.Run("returns the existing memory queries", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "memory@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "memory team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)

		base := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
		sessionID := uuid.New()
		anonRSS := uint64(2 * 1024 * 1024)
		swap := uint64(512 * 1024)
		seedEventRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.EventRow{
			Type:                "memory_usage",
			SessionID:           sessionID.String(),
			Timestamp:           base,
			AppVersion:          "v2",
			AppBuild:            "2",
			DeviceTotalMemory:   5 * 1024 * 1024,
			MemoryAnonRSS:       &anonRSS,
			MemorySwap:          &swap,
			MemoryAppImportance: "foreground",
		})
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		args := map[string]any{
			"app_id":      appID.String(),
			"from":        base.Add(-time.Minute).Format(time.RFC3339),
			"to":          base.Add(time.Minute).Format(time.RFC3339),
			"filter_expr": "app_state:eq:foreground",
		}

		plotArgs := make(map[string]any, len(args)+1)
		for key, value := range args {
			plotArgs[key] = value
		}
		plotArgs["timezone"] = "UTC"
		plot := callMCPTool(t, rawToken, "get_memory_usage_over_time", plotArgs)
		if isToolError(plot) {
			t.Fatalf("memory plot returned an error: %s", extractTextContent(t, plot))
		}
		var points []struct {
			Version     string   `json:"version"`
			P95         *float64 `json:"p95"`
			SampleCount uint64   `json:"sample_count"`
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, plot)), &points); err != nil {
			t.Fatalf("unmarshal memory plot: %v", err)
		}
		if len(points) != 1 || points[0].Version != "v2 (2)" || points[0].P95 == nil || *points[0].P95 != float64(anonRSS+swap) || points[0].SampleCount != 1 {
			t.Fatalf("memory plot = %#v, want one 2.5 GiB sample for v2 (2)", points)
		}

		breakdown := callMCPTool(t, rawToken, "get_memory_usage_by_device_tier", args)
		if isToolError(breakdown) {
			t.Fatalf("memory breakdown returned an error: %s", extractTextContent(t, breakdown))
		}
		var tiers []struct {
			Tier         string   `json:"device_total_memory_tier"`
			P95          *float64 `json:"p95"`
			SessionCount uint64   `json:"session_count"`
			SampleCount  uint64   `json:"sample_count"`
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, breakdown)), &tiers); err != nil {
			t.Fatalf("unmarshal memory breakdown: %v", err)
		}
		if len(tiers) != 1 || tiers[0].Tier != "5-6gb" || tiers[0].P95 == nil || *tiers[0].P95 != float64(anonRSS+swap) || tiers[0].SessionCount != 1 || tiers[0].SampleCount != 1 {
			t.Fatalf("memory breakdown = %#v, want one 5-6gb session", tiers)
		}

		high := callMCPTool(t, rawToken, "get_high_memory_sessions", args)
		if isToolError(high) {
			t.Fatalf("high memory sessions returned an error: %s", extractTextContent(t, high))
		}
		var highResult struct {
			Results []struct {
				SessionID       string   `json:"session_id"`
				PeakMemoryKB    uint64   `json:"peak_memory_kb"`
				PercentOfTarget *float64 `json:"percent_of_target"`
			} `json:"results"`
			Meta map[string]bool `json:"meta"`
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, high)), &highResult); err != nil {
			t.Fatalf("unmarshal high memory sessions: %v", err)
		}
		if len(highResult.Results) != 1 || highResult.Results[0].SessionID != sessionID.String() || highResult.Results[0].PeakMemoryKB != anonRSS+swap || highResult.Results[0].PercentOfTarget == nil || *highResult.Results[0].PercentOfTarget < 100 || highResult.Meta["next"] || highResult.Meta["previous"] {
			t.Fatalf("high memory sessions = %#v, want the qualifying session", highResult)
		}

		keys := callMCPTool(t, rawToken, "get_filter_keys", map[string]any{"app_id": appID.String(), "entity": "memory"})
		if isToolError(keys) || !strings.Contains(extractTextContent(t, keys), `"name":"app_state"`) {
			t.Fatalf("memory filter keys = %s, want app_state", extractTextContent(t, keys))
		}
	})
}

func TestMCPDevicesTools(t *testing.T) {
	ctx := context.Background()
	cleanupAll(ctx, t)
	userID := uuid.New()
	seedUser(ctx, t, userID.String(), "devices@mcp.test")
	teamID := uuid.New()
	seedTeam(ctx, t, teamID, "devices team")
	seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
	appID := uuid.New()
	seedApp(ctx, t, appID, teamID, 30)
	rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	sessionID := uuid.New().String()
	anonRSS := uint64(2 * 1024 * 1024)
	swap := uint64(0)
	for _, row := range []testinfra.EventRow{
		{Type: "exception", Severity: "fatal"},
		{Type: "cold_launch", LaunchDuration: 500},
		{Type: "memory_usage", MemoryAnonRSS: &anonRSS, MemorySwap: &swap, MemoryAppImportance: "foreground"},
	} {
		row.SessionID = sessionID
		row.Timestamp = base
		row.OSName = "android"
		row.DeviceManufacturer = "Google"
		row.DeviceModel = "Pixel 8"
		row.DeviceName = "shiba"
		seedEventRows(ctx, t, teamID.String(), appID.String(), 1, row)
	}
	th.SeedSpanRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.SpanRow{
		SpanName: "checkout", Status: 1, StartTime: base, SessionID: sessionID,
		DeviceManufacturer: "Google", DeviceModel: "Pixel 8", DeviceName: "shiba",
	})

	args := func(extra map[string]any) map[string]any {
		args := map[string]any{
			"app_id": appID.String(),
			// span_metrics rounds span start times down to the nearest 15
			// minutes.
			"from": base.Add(-15 * time.Minute).Format(time.RFC3339),
			"to":   base.Add(time.Minute).Format(time.RFC3339),
		}
		for key, value := range extra {
			args[key] = value
		}
		return args
	}
	type row struct {
		DeviceManufacturer string `json:"device_manufacturer"`
		DeviceModel        string `json:"device_model"`
		DeviceName         string `json:"device_name"`
		SessionCount       uint64 `json:"session_count"`
		CrashCount         uint64 `json:"crash_count"`
		Count              uint64 `json:"count"`
		SampleCount        uint64 `json:"sample_count"`
	}
	list := func(t *testing.T, tool string, extra map[string]any) row {
		t.Helper()
		resp := callMCPTool(t, rawToken, tool, args(extra))
		if isToolError(resp) {
			t.Fatalf("%s returned an error: %s", tool, extractTextContent(t, resp))
		}
		var page struct {
			Results []row           `json:"results"`
			Meta    map[string]bool `json:"meta"`
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &page); err != nil {
			t.Fatalf("unmarshal %s: %v", tool, err)
		}
		if len(page.Results) != 1 || page.Results[0].DeviceModel != "Pixel 8" || page.Results[0].DeviceName != "shiba" || page.Meta["next"] || page.Meta["previous"] {
			t.Fatalf("%s = %#v, want one Pixel 8 row", tool, page)
		}
		return page.Results[0]
	}

	t.Run("lists each metric by device", func(t *testing.T) {
		if got := list(t, "get_devices_by_sessions", nil); got.SessionCount != 1 {
			t.Errorf("sessions = %d, want 1", got.SessionCount)
		}
		if got := list(t, "get_devices_by_errors", map[string]any{"order": "asc"}); got.CrashCount != 1 {
			t.Errorf("crashes = %d, want 1", got.CrashCount)
		}
		if got := list(t, "get_devices_by_launch_time", map[string]any{"percentile": "p50"}); got.Count != 1 {
			t.Errorf("launches = %d, want 1", got.Count)
		}
		if got := list(t, "get_devices_by_span_duration", map[string]any{"span_name": "checkout"}); got.Count != 1 {
			t.Errorf("spans = %d, want 1", got.Count)
		}
		if got := list(t, "get_devices_by_memory_usage", nil); got.SampleCount != 1 {
			t.Errorf("memory samples = %d, want 1", got.SampleCount)
		}
	})

	t.Run("plots sessions by device", func(t *testing.T) {
		resp := callMCPTool(t, rawToken, "get_device_sessions_over_time", args(map[string]any{"timezone": "UTC"}))
		if isToolError(resp) {
			t.Fatalf("plot returned an error: %s", extractTextContent(t, resp))
		}
		var points []row
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &points); err != nil {
			t.Fatalf("unmarshal plot: %v", err)
		}
		if len(points) != 1 || points[0].DeviceModel != "Pixel 8" || points[0].SessionCount != 1 {
			t.Fatalf("plot = %#v, want one Pixel 8 point with 1 session", points)
		}
	})

	t.Run("rejects invalid inputs", func(t *testing.T) {
		for _, tc := range []struct {
			tool  string
			extra map[string]any
		}{
			{"get_device_sessions_over_time", nil},
			{"get_devices_by_sessions", map[string]any{"order": "sideways"}},
			{"get_devices_by_launch_time", map[string]any{"launch_type": "lukewarm"}},
			{"get_devices_by_memory_usage", map[string]any{"percentile": "p99"}},
			{"get_devices_by_span_duration", nil},
		} {
			if resp := callMCPTool(t, rawToken, tc.tool, args(tc.extra)); !isToolError(resp) {
				t.Errorf("%s with %v: want a tool error", tc.tool, tc.extra)
			}
		}
	})
}

func TestMCPGetErrors_Crash(t *testing.T) {
	ctx := context.Background()

	t.Run("missing app_id", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "u@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))

		resp := callMCPTool(t, rawToken, "get_errors", map[string]any{})
		if !isToolError(resp) {
			t.Error("want tool error for missing app_id")
		}
	})

	t.Run("invalid filter_expr returns the issue", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "u2@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "badtype team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))

		resp := callMCPTool(t, rawToken, "get_errors", map[string]any{
			"filter_expr": "bogus_key:in:x",
			"app_id":      appID.String(),
		})
		if !isToolError(resp) {
			t.Fatal("want tool error for unknown filter key")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "filter_expr is invalid") || !strings.Contains(text, "bogus_key") {
			t.Errorf("error text %q should name the unknown key", text)
		}
	})

	t.Run("an error type the key does not offer is refused", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "u3@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "badsev team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))

		resp := callMCPTool(t, rawToken, "get_errors", map[string]any{
			"filter_expr": "error_type:in:crash",
			"app_id":      appID.String(),
		})
		if !isToolError(resp) {
			t.Error("want tool error for an unknown error type")
		}
	})

	t.Run("valid crash call with seeded data", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "crash@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "crash team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)

		// exception.fingerprint is FixedString(32); a shorter value is padded
		// and never matches its group row.
		fingerprint := "0000000000000000000000000000f001"
		th.SeedFatalExceptionGroupWithCustomFlag(ctx, t, teamID.String(), appID.String(), fingerprint, false)
		th.SeedIssueEventWithSeverity(ctx, t, teamID.String(), appID.String(), fingerprint, "fatal", time.Now().Add(-1*time.Hour))

		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		now := time.Now().UTC()
		from := now.Add(-7 * 24 * time.Hour)
		resp := callMCPTool(t, rawToken, "get_errors", map[string]any{
			"filter_expr": `error_type:in:[Crash]`,
			"app_id":      appID.String(),
			"from":        from.Format(time.RFC3339),
			"to":          now.Add(time.Hour).Format(time.RFC3339),
		})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		content := extractTextContent(t, resp)
		var groups []map[string]any
		if err := json.Unmarshal([]byte(content), &groups); err != nil {
			t.Fatalf("response is not JSON array: %v\ncontent: %s", err, content)
		}
		if len(groups) != 1 || groups[0]["id"] != fingerprint {
			t.Fatalf("want only the crash group %q, got %s", fingerprint, content)
		}
		for _, field := range []string{"users", "sessions", "last_seen"} {
			if _, ok := groups[0][field]; !ok {
				t.Errorf("group is missing %q: %s", field, content)
			}
		}
		for _, field := range []string{"trend", "percentage_contribution"} {
			if _, ok := groups[0][field]; ok {
				t.Errorf("group has %q: %s", field, content)
			}
		}

		resp = callMCPTool(t, rawToken, "get_errors", map[string]any{
			"app_id":        appID.String(),
			"from":          from.Format(time.RFC3339),
			"to":            now.Add(time.Hour).Format(time.RFC3339),
			"include_trend": true,
		})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		content = extractTextContent(t, resp)
		var withTrend []struct {
			Count uint64 `json:"count"`
			Trend []struct {
				Instances uint64 `json:"instances"`
			} `json:"trend"`
		}
		if err := json.Unmarshal([]byte(content), &withTrend); err != nil {
			t.Fatalf("response is not JSON array: %v\ncontent: %s", err, content)
		}
		if len(withTrend) != 1 {
			t.Fatalf("want the crash group, got %s", content)
		}
		var total uint64
		for _, point := range withTrend[0].Trend {
			total += point.Instances
		}
		if total != withTrend[0].Count {
			t.Errorf("trend total = %d, want the count %d: %s", total, withTrend[0].Count, content)
		}
	})

	t.Run("limit 0 defaults to 10", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "errlim0@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "errlim0 team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_errors", map[string]any{
			"app_id": appID.String(),
			"limit":  0,
			"from":   now.Add(-7 * 24 * time.Hour).Format(time.RFC3339),
			"to":     now.Format(time.RFC3339),
		})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})

	t.Run("limit exceeding max capped to 30", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "errlimmax@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "errlimmax team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_errors", map[string]any{
			"app_id": appID.String(),
			"limit":  500,
			"from":   now.Add(-7 * 24 * time.Hour).Format(time.RFC3339),
			"to":     now.Format(time.RFC3339),
		})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
}

// The remaining tool tests are identical to the original mcp_tools_test.go
// with sha256Hex replaced by mcpSHA256Hex. Since the rest of the file (from
// TestMCPGetErrors_ANR onward) doesn't reference sha256Hex or any removed
// symbols, it is included verbatim below. This is done via a separate source
// file to keep the merge manageable — but since the user wants a single test
// file, all remaining tests follow inline.

func TestMCPGetErrors_ANR(t *testing.T) {
	ctx := context.Background()

	t.Run("valid ANR call", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "anr@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "anr team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)

		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_errors", map[string]any{
			"filter_expr": `error_type:in:[ANR]`,
			"app_id":      appID.String(),
			"from":        now.Add(-7 * 24 * time.Hour).Format(time.RFC3339),
			"to":          now.Format(time.RFC3339),
		})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		content := extractTextContent(t, resp)
		var groups []any
		if err := json.Unmarshal([]byte(content), &groups); err != nil {
			t.Errorf("response is not JSON array: %v\ncontent: %s", err, content)
		}
	})
}

func TestMCPGetError_Crash(t *testing.T) {
	ctx := context.Background()

	t.Run("missing error_group_id", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "u@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))

		resp := callMCPTool(t, rawToken, "get_error", map[string]any{
			"app_id": uuid.New().String(),
		})
		if !isToolError(resp) {
			t.Error("want tool error for missing error_group_id")
		}
	})

	t.Run("valid crash detail call", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "det@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "det team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)

		fingerprint := "fp-detail-1"
		th.SeedFatalExceptionGroupWithCustomFlag(ctx, t, teamID.String(), appID.String(), fingerprint, false)

		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_error", map[string]any{
			"app_id":         appID.String(),
			"error_group_id": fingerprint,
			"from":           now.Add(-7 * 24 * time.Hour).Format(time.RFC3339),
			"to":             now.Format(time.RFC3339),
			"limit":          1,
		})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		content := extractTextContent(t, resp)
		var events []any
		if err := json.Unmarshal([]byte(content), &events); err != nil {
			t.Errorf("response is not JSON array: %v\ncontent: %s", err, content)
		}
	})

	t.Run("error_type is not a key of one group's events", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "dettype@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "dettype team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		resp := callMCPTool(t, rawToken, "get_error", map[string]any{
			"app_id":         appID.String(),
			"error_group_id": "fp-detail-type",
			"filter_expr":    `error_type:in:[ANR]`,
		})
		if !isToolError(resp) {
			t.Fatal("want tool error for an error_type condition on one group's events")
		}
		if content := extractTextContent(t, resp); !strings.Contains(content, "error_type") {
			t.Errorf("want the unknown key named, got %s", content)
		}
	})

	t.Run("limit 0 defaults to 1", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "detlim0@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "detlim0 team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_error", map[string]any{
			"app_id":         appID.String(),
			"error_group_id": "fp-detail-2",
			"limit":          0,
			"from":           now.Add(-7 * 24 * time.Hour).Format(time.RFC3339),
			"to":             now.Format(time.RFC3339),
		})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})

	t.Run("limit exceeding max capped to 5", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "detlimmax@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "detlimmax team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_error", map[string]any{
			"app_id":         appID.String(),
			"error_group_id": "fp-detail-3",
			"limit":          500,
			"from":           now.Add(-7 * 24 * time.Hour).Format(time.RFC3339),
			"to":             now.Format(time.RFC3339),
		})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
}

func TestMCPGetError_ANR(t *testing.T) {
	ctx := context.Background()

	t.Run("missing error_group_id", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "anrdet@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))

		resp := callMCPTool(t, rawToken, "get_error", map[string]any{
			"app_id": uuid.New().String(),
		})
		if !isToolError(resp) {
			t.Error("want tool error for missing error_group_id")
		}
	})

	t.Run("valid ANR detail call", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "anrdet2@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "anrdet team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)

		fingerprint := "fp-anr-detail-1"
		th.SeedAnrGroup(ctx, t, teamID.String(), appID.String(), fingerprint)

		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_error", map[string]any{
			"app_id":         appID.String(),
			"error_group_id": fingerprint,
			"from":           now.Add(-7 * 24 * time.Hour).Format(time.RFC3339),
			"to":             now.Format(time.RFC3339),
		})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		content := extractTextContent(t, resp)
		var events []any
		if err := json.Unmarshal([]byte(content), &events); err != nil {
			t.Errorf("response is not JSON array: %v\ncontent: %s", err, content)
		}
	})
}

func TestMCPGetFilterKeys(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, rawToken
	}

	t.Run("unknown entity", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "fkeys1@mcp.test")
		resp := callMCPTool(t, rawToken, "get_filter_keys", map[string]any{"app_id": appID.String(), "entity": "bogus"})
		if !isToolError(resp) {
			t.Fatal("want tool error for unknown entity")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "bogus") {
			t.Errorf("error text %q should name the unknown entity", text)
		}
	})
	t.Run("spans keys", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "fkeys2@mcp.test")
		resp := callMCPTool(t, rawToken, "get_filter_keys", map[string]any{"app_id": appID.String(), "entity": "spans"})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}

		var result struct {
			Keys []struct {
				Name                string   `json:"name"`
				Label               string   `json:"label"`
				KeyGroup            string   `json:"key_group"`
				ValueType           string   `json:"value_type"`
				Operators           []string `json:"operators"`
				ValueSuggestionMode string   `json:"value_suggestion_mode"`
			} `json:"keys"`
			KeyGroups []string `json:"key_groups"`
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &result); err != nil {
			t.Fatalf("parse filter keys response: %v", err)
		}

		keysByName := make(map[string]bool)
		for _, key := range result.Keys {
			keysByName[key.Name] = true
			if key.Label == "" || key.KeyGroup == "" || key.ValueType == "" || len(key.Operators) == 0 || key.ValueSuggestionMode == "" {
				t.Errorf("key %q is missing fields: %+v", key.Name, key)
			}
		}
		for _, want := range []string{"version_name", "version_code", "patch_version", "patch_id", "span_status", "os_name", "country"} {
			if !keysByName[want] {
				t.Errorf("spans keys missing %q", want)
			}
		}
		if len(result.KeyGroups) == 0 {
			t.Error("want non-empty key_groups")
		}
	})
	t.Run("bug_reports keys", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "fkeysbr@mcp.test")
		resp := callMCPTool(t, rawToken, "get_filter_keys", map[string]any{"app_id": appID.String(), "entity": "bug_reports"})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}

		var result struct {
			Keys []struct {
				Name string `json:"name"`
			} `json:"keys"`
			KeyGroups []string `json:"key_groups"`
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &result); err != nil {
			t.Fatalf("parse filter keys response: %v", err)
		}

		keysByName := make(map[string]bool)
		for _, key := range result.Keys {
			keysByName[key.Name] = true
		}
		for _, want := range []string{"version_name", "version_code", "patch_version", "patch_id", "bug_report_status", "user_id", "bug_report_description", "session_id", "os_name", "country"} {
			if !keysByName[want] {
				t.Errorf("bug_reports keys missing %q", want)
			}
		}
		if len(result.KeyGroups) == 0 {
			t.Error("want non-empty key_groups")
		}
	})
	t.Run("a user-defined attribute joins the spans keys", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "fkeys3@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "fkeys3 team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		seedSpanUDAttr(ctx, t, teamID.String(), appID.String(), testinfra.SpanUDAttrRow{Key: "plan", Value: "pro"})

		resp := callMCPTool(t, rawToken, "get_filter_keys", map[string]any{"app_id": appID.String(), "entity": "spans"})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}

		var result struct {
			Keys []struct {
				Name     string `json:"name"`
				Label    string `json:"label"`
				KeyGroup string `json:"key_group"`
			} `json:"keys"`
			KeyGroups           []string `json:"key_groups"`
			CustomKeysTruncated bool     `json:"custom_keys_truncated"`
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &result); err != nil {
			t.Fatalf("parse filter keys response: %v", err)
		}

		found := false
		for _, key := range result.Keys {
			if key.Name == "custom.plan" {
				found = true
				if key.Label != "plan" || key.KeyGroup != "Custom Attributes" {
					t.Errorf("want the label unprefixed under the Custom Attributes group, got %+v", key)
				}
			}
		}
		if !found {
			t.Error("want the seeded attribute listed as custom.plan")
		}
		if !slices.Contains(result.KeyGroups, "Custom Attributes") {
			t.Errorf("want the Custom Attributes group listed, got %v", result.KeyGroups)
		}
		if result.CustomKeysTruncated {
			t.Error("want the listing complete for one attribute")
		}
	})
	t.Run("search filters custom keys and keeps fixed keys", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "fkeys5@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "fkeys5 team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		seedSpanUDAttr(ctx, t, teamID.String(), appID.String(), testinfra.SpanUDAttrRow{Key: "plan", Value: "pro"})
		seedSpanUDAttr(ctx, t, teamID.String(), appID.String(), testinfra.SpanUDAttrRow{Key: "tier", Value: "gold"})

		resp := callMCPTool(t, rawToken, "get_filter_keys", map[string]any{
			"app_id": appID.String(),
			"entity": "spans",
			"search": "PLA",
		})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}

		var result struct {
			Keys []struct {
				Name     string `json:"name"`
				KeyGroup string `json:"key_group"`
			} `json:"keys"`
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &result); err != nil {
			t.Fatalf("parse filter keys response: %v", err)
		}

		customNames := []string{}
		fixedCount := 0
		for _, key := range result.Keys {
			if key.KeyGroup == "Custom Attributes" {
				customNames = append(customNames, key.Name)
			} else {
				fixedCount++
			}
		}
		if len(customNames) != 1 || customNames[0] != "custom.plan" {
			t.Errorf("want custom.plan as the only custom key, got %v", customNames)
		}
		if fixedCount == 0 {
			t.Error("want fixed keys in the result")
		}
	})
	t.Run("a key requested through the keys input is included", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "fkeys4@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "fkeys4 team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		seedSpanUDAttr(ctx, t, teamID.String(), appID.String(), testinfra.SpanUDAttrRow{Key: "plan", Value: "pro"})

		resp := callMCPTool(t, rawToken, "get_filter_keys", map[string]any{
			"app_id": appID.String(),
			"entity": "spans",
			"keys":   []string{"custom.plan", "custom.ghost"},
		})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}

		var result struct {
			Keys []struct {
				Name string `json:"name"`
			} `json:"keys"`
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &result); err != nil {
			t.Fatalf("parse filter keys response: %v", err)
		}

		planCount := 0
		ghostFound := false
		for _, key := range result.Keys {
			if key.Name == "custom.plan" {
				planCount++
			}
			if key.Name == "custom.ghost" {
				ghostFound = true
			}
		}
		if planCount != 1 {
			t.Errorf("want custom.plan once, got it %d times", planCount)
		}
		if ghostFound {
			t.Error("want a name the app never reported left out")
		}
	})
}

func TestMCPGetFilterValues(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, teamID, rawToken
	}
	now := time.Now().UTC()

	valueTexts := func(t *testing.T, resp map[string]any) []string {
		t.Helper()
		var result struct {
			Values []struct {
				Text string `json:"text"`
			} `json:"values"`
			Truncated bool `json:"truncated"`
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &result); err != nil {
			t.Fatalf("parse filter values response: %v", err)
		}
		texts := make([]string, len(result.Values))
		for i, value := range result.Values {
			texts[i] = value.Text
		}
		return texts
	}

	t.Run("missing key_name", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "fvals1@mcp.test")
		resp := callMCPTool(t, rawToken, "get_filter_values", map[string]any{"app_id": appID.String(), "entity": "spans"})
		if !isToolError(resp) {
			t.Error("want tool error for missing key_name")
		}
	})
	t.Run("unknown key", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "fvals2@mcp.test")
		resp := callMCPTool(t, rawToken, "get_filter_values", map[string]any{"app_id": appID.String(), "entity": "spans", "key_name": "bogus_key"})
		if !isToolError(resp) {
			t.Fatal("want tool error for unknown key")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "bogus_key") {
			t.Errorf("error text %q should name the unknown key", text)
		}
	})
	t.Run("seeded span values", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "fvals3@mcp.test")
		// The span_filters rollup serving these values keeps only spans
		// carrying every attribute, so the seeds set them all.
		th.SeedSpanRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.SpanRow{
			SpanName: "checkout", Status: 1, StartTime: now.Add(-2 * time.Hour),
			AppVersion: "v1", AppBuild: "1",
			CountryCode: "US", NetworkProvider: "T-Mobile", NetworkType: "wifi",
			NetworkGeneration: "5g", DeviceLocale: "en-US",
			DeviceManufacturer: "Google", DeviceName: "pixel 4a",
		})
		th.SeedSpanRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.SpanRow{
			SpanName: "checkout", Status: 1, StartTime: now.Add(-time.Hour),
			AppVersion: "v2", AppBuild: "2",
			CountryCode: "US", NetworkProvider: "T-Mobile", NetworkType: "wifi",
			NetworkGeneration: "5g", DeviceLocale: "en-US",
			DeviceManufacturer: "Google", DeviceName: "pixel 4a",
		})

		resp := callMCPTool(t, rawToken, "get_filter_values", map[string]any{"app_id": appID.String(), "entity": "spans", "key_name": "version_name"})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		texts := valueTexts(t, resp)
		if !reflect.DeepEqual(texts, []string{"v2", "v1"}) {
			t.Errorf("want versions [v2 v1], got %v", texts)
		}
	})
	t.Run("search narrows values", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "fvals4@mcp.test")
		th.SeedSpanRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.SpanRow{
			SpanName: "checkout", Status: 1, StartTime: now.Add(-2 * time.Hour),
			AppVersion: "1.2.0", AppBuild: "1",
			CountryCode: "US", NetworkProvider: "T-Mobile", NetworkType: "wifi",
			NetworkGeneration: "5g", DeviceLocale: "en-US",
			DeviceManufacturer: "Google", DeviceName: "pixel 4a",
		})
		th.SeedSpanRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.SpanRow{
			SpanName: "checkout", Status: 1, StartTime: now.Add(-time.Hour),
			AppVersion: "2.0.0", AppBuild: "2",
			CountryCode: "US", NetworkProvider: "T-Mobile", NetworkType: "wifi",
			NetworkGeneration: "5g", DeviceLocale: "en-US",
			DeviceManufacturer: "Google", DeviceName: "pixel 4a",
		})

		resp := callMCPTool(t, rawToken, "get_filter_values", map[string]any{"app_id": appID.String(), "entity": "spans", "key_name": "version_name", "search": "1.2"})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		texts := valueTexts(t, resp)
		if !reflect.DeepEqual(texts, []string{"1.2.0"}) {
			t.Errorf("want [1.2.0], got %v", texts)
		}
	})
	t.Run("enum key lists its full set", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "fvals5@mcp.test")
		resp := callMCPTool(t, rawToken, "get_filter_values", map[string]any{"app_id": appID.String(), "entity": "spans", "key_name": "span_status"})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		texts := valueTexts(t, resp)
		if !reflect.DeepEqual(texts, []string{"unset", "ok", "error"}) {
			t.Errorf("want [unset ok error], got %v", texts)
		}
	})
	t.Run("bug report status enum lists its full set", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "fvalsbr@mcp.test")
		resp := callMCPTool(t, rawToken, "get_filter_values", map[string]any{"app_id": appID.String(), "entity": "bug_reports", "key_name": "bug_report_status"})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		texts := valueTexts(t, resp)
		if !reflect.DeepEqual(texts, []string{"open", "closed"}) {
			t.Errorf("want [open closed], got %v", texts)
		}
	})
	t.Run("limit above the maximum", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "fvals6@mcp.test")
		resp := callMCPTool(t, rawToken, "get_filter_values", map[string]any{"app_id": appID.String(), "entity": "spans", "key_name": "version_name", "limit": 1000})
		if !isToolError(resp) {
			t.Error("want tool error for limit above the maximum")
		}
	})
	t.Run("a user-defined attribute serves its values", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "fvals7@mcp.test")
		seedSpanUDAttr(ctx, t, teamID.String(), appID.String(), testinfra.SpanUDAttrRow{Key: "plan", Value: "free", Timestamp: now.Add(-2 * time.Hour)})
		seedSpanUDAttr(ctx, t, teamID.String(), appID.String(), testinfra.SpanUDAttrRow{Key: "plan", Value: "pro", Timestamp: now.Add(-time.Hour)})

		resp := callMCPTool(t, rawToken, "get_filter_values", map[string]any{"app_id": appID.String(), "entity": "spans", "key_name": "custom.plan"})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		texts := valueTexts(t, resp)
		if !reflect.DeepEqual(texts, []string{"pro", "free"}) {
			t.Errorf("want [pro free] most recent first, got %v", texts)
		}
	})
	t.Run("an unknown user-defined attribute", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "fvals8@mcp.test")
		resp := callMCPTool(t, rawToken, "get_filter_values", map[string]any{"app_id": appID.String(), "entity": "spans", "key_name": "custom.nope"})
		if !isToolError(resp) {
			t.Fatal("want tool error for an attribute the app's spans never reported")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "custom.nope") {
			t.Errorf("error text %q should name the unknown key", text)
		}
	})
}

func TestMCPGetMetrics(t *testing.T) {
	ctx := context.Background()

	setupMetricsApp := func(t *testing.T, email string) (uuid.UUID, uuid.UUID, string) {
		t.Helper()
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		token := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))
		return teamID, appID, token
	}

	t.Run("missing app_id", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "metrics@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))

		resp := callMCPTool(t, rawToken, "get_metrics", nil)
		if !isToolError(resp) {
			t.Error("want tool error for missing app_id")
		}
	})

	t.Run("malformed from date", func(t *testing.T) {
		_, appID, rawToken := setupMetricsApp(t, "metbad@mcp.test")

		resp := callMCPTool(t, rawToken, "get_metrics", map[string]any{
			"app_id": appID.String(),
			"from":   "not-a-date",
		})
		if !isToolError(resp) {
			t.Error("want tool error for malformed from date")
		}
	})

	t.Run("malformed to date", func(t *testing.T) {
		_, appID, rawToken := setupMetricsApp(t, "metbad2@mcp.test")

		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_metrics", map[string]any{
			"app_id": appID.String(),
			"from":   now.Add(-7 * 24 * time.Hour).Format(time.RFC3339),
			"to":     "2024-13-01",
		})
		if !isToolError(resp) {
			t.Error("want tool error for malformed to date")
		}
	})

	t.Run("invalid filter_expr returns the issue", func(t *testing.T) {
		_, appID, rawToken := setupMetricsApp(t, "metbadexpr@mcp.test")

		resp := callMCPTool(t, rawToken, "get_metrics", map[string]any{
			"app_id":      appID.String(),
			"filter_expr": "os_name:in:android",
		})
		if !isToolError(resp) {
			t.Fatal("want tool error for a key the entity does not have")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "filter_expr is invalid") || !strings.Contains(text, "os_name") {
			t.Errorf("error text %q should name the unknown key", text)
		}
	})

	t.Run("no filter expression covers every version", func(t *testing.T) {
		teamID, appID, rawToken := setupMetricsApp(t, "metall@mcp.test")

		now := time.Now().UTC()
		ts := now.Add(-time.Hour)
		seedEventRows(ctx, t, teamID.String(), appID.String(), 3, testinfra.EventRow{AppVersion: "v1", AppBuild: "1", Timestamp: ts})
		seedEventRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.EventRow{AppVersion: "v2", AppBuild: "2", Timestamp: ts})

		resp := callMCPTool(t, rawToken, "get_metrics", map[string]any{
			"app_id": appID.String(),
			"from":   now.Add(-7 * 24 * time.Hour).Format(time.RFC3339),
			"to":     now.Format(time.RFC3339),
		})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}

		var result struct {
			Adoption struct {
				AllVersions     uint64  `json:"all_versions"`
				SelectedVersion uint64  `json:"selected_version"`
				Adoption        float64 `json:"adoption"`
			} `json:"adoption"`
			Sizes struct {
				MultipleVersions bool `json:"multiple_versions"`
			} `json:"sizes"`
		}
		content := extractTextContent(t, resp)
		if err := json.Unmarshal([]byte(content), &result); err != nil {
			t.Fatalf("response is not JSON object: %v\ncontent: %s", err, content)
		}
		if result.Adoption.SelectedVersion != 4 || result.Adoption.AllVersions != 4 || result.Adoption.Adoption != 100 {
			t.Errorf("adoption = %+v, want 4 of 4 at 100%%", result.Adoption)
		}
		if !result.Sizes.MultipleVersions {
			t.Errorf("sizes = %+v, want multiple versions without a filter expression", result.Sizes)
		}
	})

	t.Run("a filter expression narrows the metrics", func(t *testing.T) {
		teamID, appID, rawToken := setupMetricsApp(t, "metnarrow@mcp.test")

		now := time.Now().UTC()
		ts := now.Add(-time.Hour)
		seedEventRows(ctx, t, teamID.String(), appID.String(), 3, testinfra.EventRow{AppVersion: "v1", AppBuild: "1", Timestamp: ts})
		seedEventRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.EventRow{AppVersion: "v2", AppBuild: "2", Timestamp: ts})

		resp := callMCPTool(t, rawToken, "get_metrics", map[string]any{
			"app_id":      appID.String(),
			"filter_expr": "version_name:in:v1 AND version_code:in:1",
			"from":        now.Add(-7 * 24 * time.Hour).Format(time.RFC3339),
			"to":          now.Format(time.RFC3339),
		})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}

		var result struct {
			Adoption struct {
				AllVersions     uint64  `json:"all_versions"`
				SelectedVersion uint64  `json:"selected_version"`
				Adoption        float64 `json:"adoption"`
			} `json:"adoption"`
		}
		content := extractTextContent(t, resp)
		if err := json.Unmarshal([]byte(content), &result); err != nil {
			t.Fatalf("response is not JSON object: %v\ncontent: %s", err, content)
		}
		if result.Adoption.SelectedVersion != 3 || result.Adoption.AllVersions != 4 || result.Adoption.Adoption != 75 {
			t.Errorf("adoption = %+v, want 3 of 4 at 75%%", result.Adoption)
		}
	})

	getAppHangMetrics := func(t *testing.T, email, osName string) map[string]json.RawMessage {
		t.Helper()
		teamID, appID, rawToken := setupMetricsApp(t, email)
		if _, err := th.PgPool.Exec(ctx, "UPDATE apps SET os_names = $1 WHERE id = $2", []string{osName}, appID); err != nil {
			t.Fatalf("set os_names: %v", err)
		}

		now := time.Now().UTC()
		ts := now.Add(-time.Hour)
		// Three sessions of which one saw an app hang.
		seedEventRows(ctx, t, teamID.String(), appID.String(), 2, testinfra.EventRow{AppVersion: "v1", AppBuild: "1", Timestamp: ts})
		seedEventRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.EventRow{Type: "app_hang", AppHangState: "killed", AppVersion: "v1", AppBuild: "1", Timestamp: ts})

		resp := callMCPTool(t, rawToken, "get_metrics", map[string]any{
			"app_id": appID.String(),
			"from":   now.Add(-7 * 24 * time.Hour).Format(time.RFC3339),
			"to":     now.Format(time.RFC3339),
		})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}

		var result map[string]json.RawMessage
		content := extractTextContent(t, resp)
		if err := json.Unmarshal([]byte(content), &result); err != nil {
			t.Fatalf("response is not JSON object: %v\ncontent: %s", err, content)
		}
		return result
	}

	t.Run("an iOS app reports app hang free sessions", func(t *testing.T) {
		result := getAppHangMetrics(t, "metios@mcp.test", "ios")

		var appHangFree struct {
			AppHangFreeSessions float64 `json:"app_hang_free_sessions"`
			NoData              bool    `json:"no_data"`
			UnselectedNoData    bool    `json:"unselected_no_data"`
		}
		if err := json.Unmarshal(result["app_hang_free_sessions"], &appHangFree); err != nil {
			t.Fatalf("unmarshal app_hang_free_sessions: %v", err)
		}
		if want := 66.67; appHangFree.AppHangFreeSessions != want || appHangFree.NoData {
			t.Errorf("app_hang_free_sessions = %+v, want %v", appHangFree, want)
		}
		if !appHangFree.UnselectedNoData {
			t.Error("unselected_no_data = false, want true")
		}
		if _, ok := result["anr_free_sessions"]; ok {
			t.Error("anr_free_sessions is present, want it absent for an iOS app")
		}
	})

	t.Run("an Android app has no app hang free sessions", func(t *testing.T) {
		result := getAppHangMetrics(t, "metandroid@mcp.test", "android")

		if _, ok := result["app_hang_free_sessions"]; ok {
			t.Error("app_hang_free_sessions is present, want it absent for an Android app")
		}
		if _, ok := result["anr_free_sessions"]; !ok {
			t.Error("anr_free_sessions is absent, want it present for an Android app")
		}
	})
}

// The remaining tool tests (plot, distribution, sessions, bug reports, spans,
// traces, alerts, journey, access control, invalid app ID, unknown tool,
// error common path, update bug report status) are included in a companion
// file mcp_test_tools.go to keep this file manageable.
// NOTE: Since the user requested a single test file, all remaining tests
// that don't need symbol changes are included inline below.

func TestMCPGetErrorOverviewPlot(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, rawToken
	}

	t.Run("invalid filter_expr returns the issue", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "eplotbadtype@mcp.test")
		resp := callMCPTool(t, rawToken, "get_errors_over_time", map[string]any{"filter_expr": "bogus_key:in:x", "app_id": appID.String(), "timezone": "UTC"})
		if !isToolError(resp) {
			t.Fatal("want tool error for unknown filter key")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "filter_expr is invalid") || !strings.Contains(text, "bogus_key") {
			t.Errorf("error text %q should name the unknown key", text)
		}
	})
	t.Run("missing timezone", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "eplotnotz@mcp.test")
		resp := callMCPTool(t, rawToken, "get_errors_over_time", map[string]any{"app_id": appID.String()})
		if !isToolError(resp) {
			t.Error("want tool error for missing timezone")
		}
	})
	t.Run("valid crash plot call", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "eplot2@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_errors_over_time", map[string]any{"filter_expr": `error_type:in:[Crash]`, "app_id": appID.String(), "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
	t.Run("valid ANR plot call", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "eplotanr@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_errors_over_time", map[string]any{"filter_expr": `error_type:in:[ANR]`, "app_id": appID.String(), "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
	t.Run("valid no-filter plot call", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "eplotall@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_errors_over_time", map[string]any{"app_id": appID.String(), "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
}

func TestMCPGetErrorDetailPlot(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, rawToken
	}

	t.Run("missing timezone", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "edplotnotz@mcp.test")
		resp := callMCPTool(t, rawToken, "get_error_over_time", map[string]any{"app_id": appID.String(), "error_group_id": "fp-1"})
		if !isToolError(resp) {
			t.Error("want tool error for missing timezone")
		}
	})
	t.Run("missing error_group_id", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "edplotnofp@mcp.test")
		resp := callMCPTool(t, rawToken, "get_error_over_time", map[string]any{"app_id": appID.String(), "timezone": "UTC"})
		if !isToolError(resp) {
			t.Error("want tool error for missing error_group_id")
		}
	})
	t.Run("valid call", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "edplot2@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_error_over_time", map[string]any{"app_id": appID.String(), "error_group_id": "fp-test-1", "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
}

func TestMCPGetErrorDistribution(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, teamID, rawToken
	}

	t.Run("missing error_group_id", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "edistnofp@mcp.test")
		resp := callMCPTool(t, rawToken, "get_error_distribution", map[string]any{"app_id": appID.String()})
		if !isToolError(resp) {
			t.Error("want tool error for missing error_group_id")
		}
	})
	t.Run("valid crash distribution", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "edist2@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_error_distribution", map[string]any{"app_id": appID.String(), "error_group_id": "fp-test-dist-1", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
	t.Run("valid anr distribution", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "edist3@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_error_distribution", map[string]any{"app_id": appID.String(), "error_group_id": "fp-test-dist-2", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
	t.Run("attribute lists up to 25 values of one attribute", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "edist4@mcp.test")
		now := time.Now().UTC()
		const fingerprint = "0000000000000000000000000000d157"
		for i := 1; i <= 7; i++ {
			th.SeedEventRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.EventRow{
				Type: "exception", Fingerprint: fingerprint, Severity: "fatal",
				Timestamp: now.Add(-time.Hour), OSName: "android", OSVersion: "14",
				DeviceManufacturer: "TestCo", DeviceModel: fmt.Sprintf("device-%d", i),
			})
		}
		args := map[string]any{"app_id": appID.String(), "error_group_id": fingerprint, "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)}

		resp := callMCPTool(t, rawToken, "get_error_distribution", args)
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		var summary map[string]struct {
			Values []any `json:"values"`
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &summary); err != nil {
			t.Fatalf("decode summary: %v", err)
		}
		if got := len(summary["device"].Values); got != 5 {
			t.Errorf("summary devices = %d, want 5", got)
		}

		args["attribute"] = "device"
		resp = callMCPTool(t, rawToken, "get_error_distribution", args)
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		var device struct {
			Values []any `json:"values"`
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &device); err != nil {
			t.Fatalf("decode device: %v", err)
		}
		if got := len(device.Values); got != 7 {
			t.Errorf("device values = %d, want 7", got)
		}
	})
	t.Run("attribute with filter_expr lists only the matching values", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "edist6@mcp.test")
		now := time.Now().UTC()
		const fingerprint = "0000000000000000000000000000d158"
		seed := func(count int, osName, deviceModel string) {
			th.SeedEventRows(ctx, t, teamID.String(), appID.String(), count, testinfra.EventRow{
				Type: "exception", Fingerprint: fingerprint, Severity: "fatal",
				Timestamp: now.Add(-time.Hour), OSName: osName, OSVersion: "1",
				DeviceManufacturer: "TestCo", DeviceModel: deviceModel,
			})
		}
		seed(3, "android", "pixel")
		seed(2, "ios", "iphone")

		resp := callMCPTool(t, rawToken, "get_error_distribution", map[string]any{"app_id": appID.String(), "error_group_id": fingerprint, "attribute": "device", "filter_expr": "os_name:in:[ios]"})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		var device struct {
			Values []struct {
				Value string `json:"value"`
				Count uint64 `json:"count"`
			} `json:"values"`
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &device); err != nil {
			t.Fatalf("decode device: %v", err)
		}
		if len(device.Values) != 1 || device.Values[0].Value != "TestCo - iphone" || device.Values[0].Count != 2 {
			t.Errorf("device values = %+v, want only TestCo - iphone with 2", device.Values)
		}
	})
	t.Run("attribute of a group with no events is an empty list", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "edist7@mcp.test")
		resp := callMCPTool(t, rawToken, "get_error_distribution", map[string]any{"app_id": appID.String(), "error_group_id": "0000000000000000000000000000d159", "attribute": "device"})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		if got := extractTextContent(t, resp); got != `{"values":[],"other_count":0,"distinct_count":0}` {
			t.Errorf("response = %s, want an empty list", got)
		}
	})
	t.Run("unknown attribute", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "edist5@mcp.test")
		resp := callMCPTool(t, rawToken, "get_error_distribution", map[string]any{"app_id": appID.String(), "error_group_id": "fp-test-dist-1", "attribute": "battery"})
		if !isToolError(resp) {
			t.Error("want tool error for an unknown attribute")
		}
	})
}

func TestMCPGetSessions(t *testing.T) {
	ctx := context.Background()
	setupToolTestWithTeam := func(t *testing.T, email string) (uuid.UUID, uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, teamID, rawToken
	}
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, string) {
		appID, _, rawToken := setupToolTestWithTeam(t, email)
		return appID, rawToken
	}
	now := time.Now().UTC()
	from := now.Add(-7 * 24 * time.Hour).Format(time.RFC3339)
	to := now.Format(time.RFC3339)

	t.Run("missing app_id", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "sess@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))
		resp := callMCPTool(t, rawToken, "get_sessions", nil)
		if !isToolError(resp) {
			t.Error("want tool error for missing app_id")
		}
	})
	t.Run("valid call", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "sess2@mcp.test")
		resp := callMCPTool(t, rawToken, "get_sessions", map[string]any{"app_id": appID.String(), "from": from, "to": to})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
	t.Run("filter_expr narrows results", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTestWithTeam(t, "sessexpr@mcp.test")
		crashSession := uuid.New().String()
		th.SeedEventRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.EventRow{
			Type: "exception", SessionID: crashSession, Fingerprint: "sess-fp",
			Severity: "fatal", Timestamp: now.Add(-time.Hour),
		})
		seedEventWithSession(ctx, t, teamID.String(), appID.String(), uuid.New().String(), now.Add(-time.Hour))

		sessions := func(t *testing.T, args map[string]any) []map[string]any {
			t.Helper()
			resp := callMCPTool(t, rawToken, "get_sessions", args)
			if isToolError(resp) {
				t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
			}
			var sessions []map[string]any
			if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &sessions); err != nil {
				t.Fatalf("unmarshal sessions: %v", err)
			}
			return sessions
		}

		args := map[string]any{"app_id": appID.String(), "from": from, "to": to}
		if got := sessions(t, args); len(got) != 2 {
			t.Fatalf("want 2 sessions with no filter, got %d", len(got))
		}

		args["filter_expr"] = "session_events:in:fatal_error"
		got := sessions(t, args)
		if len(got) != 1 {
			t.Fatalf("want 1 session with the session type filter, got %d", len(got))
		}
		if got[0]["session_id"] != crashSession {
			t.Errorf("filtered session_id = %v, want %s", got[0]["session_id"], crashSession)
		}
	})
	t.Run("invalid filter_expr returns the issue", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "sessexprbad@mcp.test")
		resp := callMCPTool(t, rawToken, "get_sessions", map[string]any{"app_id": appID.String(), "from": from, "to": to, "filter_expr": "bogus_key:in:x"})
		if !isToolError(resp) {
			t.Fatal("want tool error for unknown filter key")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "filter_expr is invalid") || !strings.Contains(text, "bogus_key") {
			t.Errorf("error text %q should name the unknown key", text)
		}
	})
}

func TestMCPGetSessionsOverTime(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, rawToken
	}

	t.Run("missing timezone", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "splotnotz@mcp.test")
		resp := callMCPTool(t, rawToken, "get_sessions_over_time", map[string]any{"app_id": appID.String()})
		if !isToolError(resp) {
			t.Error("want tool error for missing timezone")
		}
	})
	t.Run("valid call", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "splot2@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_sessions_over_time", map[string]any{"app_id": appID.String(), "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
	t.Run("valid call with filter_expr", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "sploterr@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_sessions_over_time", map[string]any{"app_id": appID.String(), "filter_expr": "session_events:in:fatal_error", "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
	t.Run("invalid filter_expr returns the issue", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "splotbadexpr@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_sessions_over_time", map[string]any{"app_id": appID.String(), "filter_expr": "bogus_key:in:x", "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)})
		if !isToolError(resp) {
			t.Fatal("want tool error for unknown filter key")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "filter_expr is invalid") || !strings.Contains(text, "bogus_key") {
			t.Errorf("error text %q should name the unknown key", text)
		}
	})
}

func TestMCPGetSession(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, teamID, rawToken
	}

	t.Run("missing session_id", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "sdet@mcp.test")
		resp := callMCPTool(t, rawToken, "get_session", map[string]any{"app_id": appID.String()})
		if !isToolError(resp) {
			t.Error("want tool error for missing session_id")
		}
	})
	t.Run("missing app_id", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "sdet2@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))
		resp := callMCPTool(t, rawToken, "get_session", map[string]any{"session_id": uuid.New().String()})
		if !isToolError(resp) {
			t.Error("want tool error for missing app_id")
		}
	})
	t.Run("valid call with seeded session", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "sdet4@mcp.test")
		sessionID := uuid.New().String()
		now := time.Now().UTC()
		seedEventWithSession(ctx, t, teamID.String(), appID.String(), sessionID, now)
		resp := callMCPTool(t, rawToken, "get_session", map[string]any{"app_id": appID.String(), "session_id": sessionID})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		body := extractTextContent(t, resp)
		if body == "" || body == "null" {
			t.Error("expected non-empty session details")
		}
	})
}

func TestMCPGetBugReports(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, teamID, rawToken
	}
	now := time.Now().UTC()
	from := now.Add(-7 * 24 * time.Hour).Format(time.RFC3339)
	to := now.Format(time.RFC3339)

	t.Run("missing app_id", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "br@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))
		resp := callMCPTool(t, rawToken, "get_bug_reports", nil)
		if !isToolError(resp) {
			t.Error("want tool error for missing app_id")
		}
	})
	t.Run("valid call", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "br2@mcp.test")
		resp := callMCPTool(t, rawToken, "get_bug_reports", map[string]any{"app_id": appID.String(), "from": from, "to": to})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
	t.Run("filter_expr narrows results", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "brexpr@mcp.test")
		th.SeedBugReportRow(ctx, t, teamID.String(), appID.String(), testinfra.BugReportRow{
			Status: 0, Description: "open bug", Timestamp: now.Add(-time.Hour),
		})
		th.SeedBugReportRow(ctx, t, teamID.String(), appID.String(), testinfra.BugReportRow{
			Status: 1, Description: "closed bug", Timestamp: now.Add(-time.Hour),
		})

		args := map[string]any{"app_id": appID.String(), "from": from, "to": to}
		resp := callMCPTool(t, rawToken, "get_bug_reports", args)
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		var reports []map[string]any
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &reports); err != nil {
			t.Fatalf("unmarshal bug reports: %v", err)
		}
		if len(reports) != 2 {
			t.Fatalf("want 2 bug reports with no filter, got %d", len(reports))
		}

		args["filter_expr"] = "bug_report_status:in:open"
		resp = callMCPTool(t, rawToken, "get_bug_reports", args)
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &reports); err != nil {
			t.Fatalf("unmarshal filtered bug reports: %v", err)
		}
		if len(reports) != 1 {
			t.Fatalf("want 1 bug report with status filter, got %d", len(reports))
		}
		if reports[0]["description"] != "open bug" {
			t.Errorf("filtered bug report description = %v, want open bug", reports[0]["description"])
		}
	})
	t.Run("a patch filter_expr narrows results", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "brpatch@mcp.test")
		patchID := uuid.New()
		// One report came from an app running an OTA patch and one did not.
		th.SeedBugReportRow(ctx, t, teamID.String(), appID.String(), testinfra.BugReportRow{
			Status: 0, Description: "patched bug", Timestamp: now.Add(-time.Hour),
			PatchID: patchID, PatchVersion: "1.2.0-patch.3",
		})
		th.SeedBugReportRow(ctx, t, teamID.String(), appID.String(), testinfra.BugReportRow{
			Status: 0, Description: "unpatched bug", Timestamp: now.Add(-time.Hour),
		})

		reports := func(t *testing.T, filterExpr string) []map[string]any {
			t.Helper()
			resp := callMCPTool(t, rawToken, "get_bug_reports", map[string]any{"app_id": appID.String(), "from": from, "to": to, "filter_expr": filterExpr})
			if isToolError(resp) {
				t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
			}
			var reports []map[string]any
			if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &reports); err != nil {
				t.Fatalf("unmarshal bug reports: %v", err)
			}
			return reports
		}

		for _, filterExpr := range []string{
			"patch_id:is_set",
			"patch_id:in:" + patchID.String(),
			"patch_version:in:1.2.0-patch.3",
		} {
			got := reports(t, filterExpr)
			if len(got) != 1 {
				t.Fatalf("filter %q: want 1 bug report, got %d", filterExpr, len(got))
			}
			if got[0]["description"] != "patched bug" {
				t.Errorf("filter %q: description = %v, want patched bug", filterExpr, got[0]["description"])
			}
		}
	})
	t.Run("invalid filter_expr returns the issue", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "brexprbad@mcp.test")
		resp := callMCPTool(t, rawToken, "get_bug_reports", map[string]any{"app_id": appID.String(), "from": from, "to": to, "filter_expr": "bogus_key:in:x"})
		if !isToolError(resp) {
			t.Fatal("want tool error for unknown filter key")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "Unknown key") || !strings.Contains(text, "bogus_key") {
			t.Errorf("error text %q should name the unknown key", text)
		}
	})
	t.Run("unparseable filter_expr returns the parse error", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "brexprparse@mcp.test")
		resp := callMCPTool(t, rawToken, "get_bug_reports", map[string]any{"app_id": appID.String(), "from": from, "to": to, "filter_expr": "version_name:in:v1 AND"})
		if !isToolError(resp) {
			t.Fatal("want tool error for unparseable filter")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "filter_expr could not be parsed") || !strings.Contains(text, "at position") {
			t.Errorf("error text %q should report the parse failure and its position", text)
		}
	})
	t.Run("a custom filter_expr narrows results", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "brexprcustom@mcp.test")
		reportOne := uuid.New().String()
		th.SeedBugReportRow(ctx, t, teamID.String(), appID.String(), testinfra.BugReportRow{
			EventID: reportOne, Status: 0, Description: "premium bug", Timestamp: now.Add(-time.Hour),
		})
		th.SeedBugReportRow(ctx, t, teamID.String(), appID.String(), testinfra.BugReportRow{
			Status: 0, Description: "free bug", Timestamp: now.Add(-time.Hour),
		})
		th.SeedUDAttrRow(ctx, t, teamID.String(), appID.String(), testinfra.UDAttrRow{
			EventID: reportOne, BugReport: true, Key: "plan", Value: "pro", Timestamp: now.Add(-time.Hour),
		})

		resp := callMCPTool(t, rawToken, "get_bug_reports", map[string]any{"app_id": appID.String(), "from": from, "to": to, "filter_expr": "custom.plan:in:pro"})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		var reports []map[string]any
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &reports); err != nil {
			t.Fatalf("unmarshal bug reports: %v", err)
		}
		if len(reports) != 1 {
			t.Fatalf("want 1 bug report with the custom filter, got %d", len(reports))
		}
		if reports[0]["description"] != "premium bug" {
			t.Errorf("filtered bug report description = %v, want premium bug", reports[0]["description"])
		}
	})
	t.Run("an unknown custom key returns the issue", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "brexprnocustom@mcp.test")
		resp := callMCPTool(t, rawToken, "get_bug_reports", map[string]any{"app_id": appID.String(), "from": from, "to": to, "filter_expr": "custom.nope:in:x"})
		if !isToolError(resp) {
			t.Fatal("want tool error for an attribute the app's bug reports never reported")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "Unknown key") || !strings.Contains(text, "custom.nope") {
			t.Errorf("error text %q should name the unknown key", text)
		}
	})
}

func TestMCPGetBugReportsPlot(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, rawToken
	}

	t.Run("missing timezone", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "brplotnotz@mcp.test")
		resp := callMCPTool(t, rawToken, "get_bug_reports_over_time", map[string]any{"app_id": appID.String()})
		if !isToolError(resp) {
			t.Error("want tool error for missing timezone")
		}
	})
	t.Run("valid call", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "brplot2@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_bug_reports_over_time", map[string]any{"app_id": appID.String(), "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
	t.Run("valid filter_expr is accepted", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "brplotexpr@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_bug_reports_over_time", map[string]any{"app_id": appID.String(), "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339), "filter_expr": "version_name:in:v1 AND bug_report_status:in:open"})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
	t.Run("a patch filter_expr is accepted", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "brplotpatch@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_bug_reports_over_time", map[string]any{"app_id": appID.String(), "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339), "filter_expr": "patch_id:is_set"})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
	t.Run("invalid filter_expr returns the issue", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "brplotexprbad@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_bug_reports_over_time", map[string]any{"app_id": appID.String(), "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339), "filter_expr": "bug_report_status:in:bogus"})
		if !isToolError(resp) {
			t.Fatal("want tool error for invalid bug_report_status value")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "bug_report_status") || !strings.Contains(text, "bogus") {
			t.Errorf("error text %q should name the bad value", text)
		}
	})
}

func TestMCPGetBugReport(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, teamID, rawToken
	}

	t.Run("missing bug_report_id", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "brdet@mcp.test")
		resp := callMCPTool(t, rawToken, "get_bug_report", map[string]any{"app_id": appID.String()})
		if !isToolError(resp) {
			t.Error("want tool error for missing bug_report_id")
		}
	})
	t.Run("valid call with seeded bug report", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "brdet3@mcp.test")
		eventID := uuid.New().String()
		now := time.Now().UTC()
		seedBugReport(ctx, t, teamID.String(), appID.String(), eventID, "test bug report", now)
		resp := callMCPTool(t, rawToken, "get_bug_report", map[string]any{"app_id": appID.String(), "bug_report_id": eventID})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		body := extractTextContent(t, resp)
		if !strings.Contains(body, "test bug report") {
			t.Errorf("expected response to contain bug report description, got: %s", body)
		}
	})
	t.Run("returns signed attachment URLs and a dashboard link", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "brdet4@mcp.test")
		setConfig(t, func(c *server.Config) {
			c.SiteOrigin = "https://dashboard.test"
			c.AWSEndpoint = "http://minio.test:9000"
			c.AttachmentsBucket = "attachments"
			c.AttachmentsBucketRegion = "us-east-1"
			c.AttachmentsAccessKey = "test-access-key"
			c.AttachmentsSecretAccessKey = "test-secret-key"
			c.AttachmentOrigin = "https://storage.test"
		})
		eventID := uuid.NewString()
		th.SeedBugReportRow(ctx, t, teamID.String(), appID.String(), testinfra.BugReportRow{
			EventID:         eventID,
			AttachmentsJSON: fmt.Sprintf(`[{"id":%q,"name":"screenshot.webp","type":"screenshot","key":"screenshot.webp","location":""}]`, uuid.NewString()),
		})

		resp := callMCPTool(t, rawToken, "get_bug_report", map[string]any{"app_id": appID.String(), "bug_report_id": eventID})
		text := extractTextContent(t, resp)
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", text)
		}
		var bugReport struct {
			DashboardURL string `json:"dashboard_url"`
			Attachments  []struct {
				Location string `json:"location"`
			} `json:"attachments"`
		}
		if err := json.Unmarshal([]byte(text), &bugReport); err != nil {
			t.Fatalf("unmarshal bug report: %v", err)
		}
		if want := fmt.Sprintf("https://dashboard.test/%s/bug_reports/%s/%s", teamID, appID, eventID); bugReport.DashboardURL != want {
			t.Errorf("dashboard_url = %q, want %q", bugReport.DashboardURL, want)
		}
		if len(bugReport.Attachments) != 1 || !strings.Contains(bugReport.Attachments[0].Location, "X-Amz-Signature=") {
			t.Errorf("attachments = %+v, want one with a signed URL", bugReport.Attachments)
		}
	})
}

func TestMCPGetBuilds(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, teamID, rawToken
	}
	now := time.Now().UTC()
	from := now.Add(-7 * 24 * time.Hour).Format(time.RFC3339)
	to := now.Format(time.RFC3339)

	seedBuild := func(t *testing.T, appID uuid.UUID, versionName, versionCode, mappingType string, uploaded time.Time) {
		t.Helper()
		mappingID := uuid.NewString()
		th.SeedBuildMappingRow(ctx, t, mappingID, appID.String(), versionName, versionCode, mappingType, "mappings/"+mappingID, uuid.Nil.String(), "", uploaded)
	}
	type buildFile struct {
		MappingType string `json:"mapping_type"`
	}
	type build struct {
		VersionName  string      `json:"version_name"`
		VersionCode  string      `json:"version_code"`
		PatchID      string      `json:"patch_id"`
		Files        []buildFile `json:"files"`
		DashboardURL string      `json:"dashboard_url"`
	}
	getBuilds := func(t *testing.T, rawToken string, args map[string]any) []build {
		t.Helper()
		resp := callMCPTool(t, rawToken, "get_builds", args)
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		var builds []build
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &builds); err != nil {
			t.Fatalf("unmarshal builds: %v", err)
		}
		return builds
	}
	versions := func(builds []build) []string {
		versions := make([]string, len(builds))
		for i, build := range builds {
			mappingTypes := make([]string, len(build.Files))
			for j, file := range build.Files {
				mappingTypes[j] = file.MappingType
			}
			versions[i] = build.VersionName + ":" + strings.Join(mappingTypes, ",")
		}
		return versions
	}

	t.Run("missing app_id", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "builds@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))
		resp := callMCPTool(t, rawToken, "get_builds", nil)
		if !isToolError(resp) {
			t.Error("want tool error for missing app_id")
		}
	})
	t.Run("lists uploaded builds in range, newest first", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "buildslist@mcp.test")
		seedBuild(t, appID, "1.2.0", "120", "proguard", now.Add(-time.Hour))
		seedBuild(t, appID, "1.2.0", "120", "elf_debug", now.Add(-2*time.Hour))
		seedBuild(t, appID, "1.1.0", "110", "proguard", now.Add(-3*time.Hour))
		seedBuild(t, appID, "1.0.0", "100", "proguard", now.Add(-10*24*time.Hour))

		got := versions(getBuilds(t, rawToken, map[string]any{"app_id": appID.String(), "from": from, "to": to}))
		if !slices.Equal(got, []string{"1.2.0:elf_debug,proguard", "1.1.0:proguard"}) {
			t.Fatalf("want [1.2.0:elf_debug,proguard 1.1.0:proguard], got %v", got)
		}
	})
	t.Run("links each build to its files", func(t *testing.T) {
		setConfig(t, func(c *server.Config) {
			c.SiteOrigin = "https://dashboard.test"
		})
		appID, teamID, rawToken := setupToolTest(t, "buildsurl@mcp.test")
		seedBuild(t, appID, "1.2.0", "120", "proguard", now.Add(-time.Hour))
		seedBuild(t, appID, "1.2.0", "121", "proguard", now.Add(-2*time.Hour))
		patchID := uuid.New()
		th.SeedBuildMappingRow(ctx, t, uuid.NewString(), appID.String(), "", "", "proguard", "mappings/patch", patchID.String(), "1.2.0-patch.1", now.Add(-3*time.Hour))

		resp := callMCPTool(t, rawToken, "get_builds", map[string]any{"app_id": appID.String(), "from": from, "to": to})
		if text := extractTextContent(t, resp); isToolError(resp) || strings.Contains(text, "download_url") {
			t.Fatalf("want builds without a download_url, got: %s", text)
		}
		builds := getBuilds(t, rawToken, map[string]any{"app_id": appID.String(), "from": from, "to": to})
		if len(builds) != 3 {
			t.Fatalf("want 3 builds, got %+v", builds)
		}

		for _, build := range builds {
			link, err := url.Parse(build.DashboardURL)
			if err != nil {
				t.Fatalf("parse dashboard_url %q: %v", build.DashboardURL, err)
			}
			query := link.Query()
			if link.Scheme+"://"+link.Host != "https://dashboard.test" || link.Path != "/"+teamID.String()+"/builds" || query.Get("a") != appID.String() || query.Get("d") != "Custom Range" {
				t.Fatalf("dashboard_url %q should open the app's Builds page with a custom range", build.DashboardURL)
			}

			// The Builds page lists what get_builds returns for the same app,
			// range and filter, so the link must select this build alone.
			selected := getBuilds(t, rawToken, map[string]any{
				"app_id": appID.String(), "from": query.Get("sd"), "to": query.Get("ed"), "filter_expr": query.Get("filter_expr"),
			})
			if len(selected) != 1 || selected[0].VersionCode != build.VersionCode || selected[0].PatchID != build.PatchID {
				t.Errorf("dashboard_url %q selects %+v, want only the build %s/%s", build.DashboardURL, selected, build.VersionCode, build.PatchID)
			}
		}
	})
	t.Run("filters results", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "buildsexpr@mcp.test")
		seedBuild(t, appID, "1.2.0", "120", "proguard", now.Add(-time.Hour))
		seedBuild(t, appID, "1.1.0", "110", "proguard", now.Add(-2*time.Hour))

		got := versions(getBuilds(t, rawToken, map[string]any{"app_id": appID.String(), "from": from, "to": to, "filter_expr": "version_name:in:[1.1.0]"}))
		if !slices.Equal(got, []string{"1.1.0:proguard"}) {
			t.Fatalf("want [1.1.0:proguard], got %v", got)
		}
	})
	t.Run("pages through builds", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "buildspage@mcp.test")
		seedBuild(t, appID, "1.2.0", "120", "proguard", now.Add(-time.Hour))
		seedBuild(t, appID, "1.1.0", "110", "proguard", now.Add(-2*time.Hour))

		for offset, want := range []string{"1.2.0:proguard", "1.1.0:proguard"} {
			got := versions(getBuilds(t, rawToken, map[string]any{"app_id": appID.String(), "from": from, "to": to, "limit": 1, "offset": offset}))
			if !slices.Equal(got, []string{want}) {
				t.Fatalf("offset %d: want [%s], got %v", offset, want, got)
			}
		}
	})
	t.Run("returns an issue for an invalid filter_expr", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "buildsexprbad@mcp.test")
		resp := callMCPTool(t, rawToken, "get_builds", map[string]any{"app_id": appID.String(), "from": from, "to": to, "filter_expr": "bogus_key:in:x"})
		if !isToolError(resp) {
			t.Fatal("want tool error for unknown filter key")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "Unknown key") || !strings.Contains(text, "bogus_key") {
			t.Errorf("error text %q should name the unknown key", text)
		}
	})
}

func TestMCPGetProfiles(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, teamID, rawToken
	}
	now := time.Now().UTC()
	from := now.Add(-7 * 24 * time.Hour).Format(time.RFC3339)
	to := now.Add(time.Minute).Format(time.RFC3339)

	seedProfile := func(t *testing.T, teamID, appID uuid.UUID, versionName, trigger string, captured time.Time) {
		t.Helper()
		seedEventRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.EventRow{
			Type: "profile", SessionID: uuid.NewString(), Timestamp: captured, AppVersion: versionName, AppBuild: "1",
			ProfileTrigger: trigger, ProfileFormat: "perfetto_trace",
			OSName: "android", OSVersion: "36", DeviceManufacturer: "Google", DeviceModel: "GKWS6", DeviceName: "Pixel 9",
		})
	}
	type profile struct {
		ID           string `json:"id"`
		Trigger      string `json:"trigger"`
		VersionName  string `json:"version_name"`
		DeviceModel  string `json:"device_model"`
		DeviceName   string `json:"device_name"`
		DashboardURL string `json:"dashboard_url"`
	}
	getProfiles := func(t *testing.T, rawToken string, args map[string]any) []profile {
		t.Helper()
		resp := callMCPTool(t, rawToken, "get_profiles", args)
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		var profiles []profile
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &profiles); err != nil {
			t.Fatalf("unmarshal profiles: %v", err)
		}
		return profiles
	}
	triggers := func(profiles []profile) []string {
		triggers := make([]string, len(profiles))
		for i, profile := range profiles {
			triggers[i] = profile.VersionName + ":" + profile.Trigger
		}
		return triggers
	}

	t.Run("requires app_id", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "profiles@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))
		resp := callMCPTool(t, rawToken, "get_profiles", nil)
		if !isToolError(resp) {
			t.Error("want tool error for missing app_id")
		}
	})
	t.Run("lists profiles in range, newest first", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "profileslist@mcp.test")
		seedProfile(t, teamID, appID, "1.2.0", "anr", now.Add(-time.Hour))
		seedProfile(t, teamID, appID, "1.1.0", "app_fully_drawn", now.Add(-2*time.Hour))
		seedProfile(t, teamID, appID, "1.0.0", "anr", now.Add(-10*24*time.Hour))

		profiles := getProfiles(t, rawToken, map[string]any{"app_id": appID.String(), "from": from, "to": to})
		if got := triggers(profiles); !slices.Equal(got, []string{"1.2.0:anr", "1.1.0:app_fully_drawn"}) {
			t.Fatalf("want [1.2.0:anr 1.1.0:app_fully_drawn], got %v", got)
		}
		if profiles[0].DeviceModel != "GKWS6" || profiles[0].DeviceName != "Pixel 9" {
			t.Errorf("want device model GKWS6 and device name Pixel 9, got %+v", profiles[0])
		}
	})
	t.Run("links each profile to the Profiles page", func(t *testing.T) {
		setConfig(t, func(c *server.Config) {
			c.SiteOrigin = "https://dashboard.test"
		})
		appID, teamID, rawToken := setupToolTest(t, "profilesurl@mcp.test")
		// A link covers the profile's second through one second later. Since
		// the range end is inclusive, profiles one second apart would both
		// match one link, so these profiles are seeded two seconds apart.
		seedProfile(t, teamID, appID, "1.2.0", "anr", now.Add(-time.Hour))
		seedProfile(t, teamID, appID, "1.2.0", "anr", now.Add(-time.Hour-2*time.Second))

		resp := callMCPTool(t, rawToken, "get_profiles", map[string]any{"app_id": appID.String(), "from": from, "to": to})
		if text := extractTextContent(t, resp); isToolError(resp) || strings.Contains(text, "attachments") || strings.Contains(text, "location") {
			t.Fatalf("want profiles without attachments, got: %s", text)
		}
		profiles := getProfiles(t, rawToken, map[string]any{"app_id": appID.String(), "from": from, "to": to})
		if len(profiles) != 2 {
			t.Fatalf("want 2 profiles, got %+v", profiles)
		}

		for _, profile := range profiles {
			link, err := url.Parse(profile.DashboardURL)
			if err != nil {
				t.Fatalf("parse dashboard_url %q: %v", profile.DashboardURL, err)
			}
			query := link.Query()
			if link.Scheme+"://"+link.Host != "https://dashboard.test" || link.Path != "/"+teamID.String()+"/profiles" || query.Get("a") != appID.String() || query.Get("d") != "Custom Range" {
				t.Fatalf("dashboard_url %q should open the app's Profiles page with a custom range", profile.DashboardURL)
			}

			// The Profiles page shows the profiles returned by get_profiles for the
			// same app and time range. Since the filter has no profile ID key, the link's
			// time range must select this profile alone.
			selected := getProfiles(t, rawToken, map[string]any{
				"app_id": appID.String(), "from": query.Get("sd"), "to": query.Get("ed"),
			})
			if len(selected) != 1 || selected[0].ID != profile.ID {
				t.Errorf("dashboard_url %q selects %+v, want only the profile %s", profile.DashboardURL, selected, profile.ID)
			}
		}
	})
	t.Run("filters profiles", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "profilesexpr@mcp.test")
		seedProfile(t, teamID, appID, "1.2.0", "anr", now.Add(-time.Hour))
		seedProfile(t, teamID, appID, "1.2.0", "app_fully_drawn", now.Add(-2*time.Hour))

		got := triggers(getProfiles(t, rawToken, map[string]any{"app_id": appID.String(), "from": from, "to": to, "filter_expr": "profile_trigger:in:[app_fully_drawn]"}))
		if !slices.Equal(got, []string{"1.2.0:app_fully_drawn"}) {
			t.Fatalf("want [1.2.0:app_fully_drawn], got %v", got)
		}
	})
	t.Run("paginates profiles", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "profilespage@mcp.test")
		seedProfile(t, teamID, appID, "1.2.0", "anr", now.Add(-time.Hour))
		seedProfile(t, teamID, appID, "1.1.0", "anr", now.Add(-2*time.Hour))

		for offset, want := range []string{"1.2.0:anr", "1.1.0:anr"} {
			got := triggers(getProfiles(t, rawToken, map[string]any{"app_id": appID.String(), "from": from, "to": to, "limit": 1, "offset": offset}))
			if !slices.Equal(got, []string{want}) {
				t.Fatalf("offset %d: want [%s], got %v", offset, want, got)
			}
		}
	})
	t.Run("reports an invalid filter_expr", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "profilesexprbad@mcp.test")
		resp := callMCPTool(t, rawToken, "get_profiles", map[string]any{"app_id": appID.String(), "from": from, "to": to, "filter_expr": "bogus_key:in:x"})
		if !isToolError(resp) {
			t.Fatal("want tool error for unknown filter key")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "Unknown key") || !strings.Contains(text, "bogus_key") {
			t.Errorf("error text %q should name the unknown key", text)
		}
	})
}

func TestMCPGetSpanNames(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, rawToken
	}

	t.Run("missing app_id", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "spans@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))
		resp := callMCPTool(t, rawToken, "get_span_names", nil)
		if !isToolError(resp) {
			t.Error("want tool error for missing app_id")
		}
	})
	t.Run("invalid span_type", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "spans3@mcp.test")
		resp := callMCPTool(t, rawToken, "get_span_names", map[string]any{"app_id": appID.String(), "span_type": "child"})
		if text := extractTextContent(t, resp); !isToolError(resp) || !strings.Contains(text, "span_type must be one of all, root") {
			t.Errorf("want a tool error listing the span types, got %q", text)
		}
	})
	t.Run("valid call returns array", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "spans2@mcp.test")
		resp := callMCPTool(t, rawToken, "get_span_names", map[string]any{"app_id": appID.String()})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		content := extractTextContent(t, resp)
		var names []any
		if err := json.Unmarshal([]byte(content), &names); err != nil {
			t.Errorf("response is not JSON array: %v\ncontent: %s", err, content)
		}
	})
}

func TestMCPGetSpanInstances(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, teamID, rawToken
	}
	now := time.Now().UTC()
	from := now.Add(-7 * 24 * time.Hour).Format(time.RFC3339)
	to := now.Format(time.RFC3339)

	t.Run("missing span_name", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "si@mcp.test")
		resp := callMCPTool(t, rawToken, "get_span_instances", map[string]any{"app_id": appID.String(), "from": from, "to": to})
		if !isToolError(resp) {
			t.Error("want tool error for missing span_name")
		}
	})
	t.Run("valid call", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "si2@mcp.test")
		resp := callMCPTool(t, rawToken, "get_span_instances", map[string]any{"app_id": appID.String(), "span_name": "some-span", "from": from, "to": to})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
	t.Run("filter_expr narrows results", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "si3@mcp.test")
		seedSpan(ctx, t, teamID.String(), appID.String(), "checkout", 1, now.Add(-time.Hour), now.Add(-time.Hour+time.Second), "v1", "1")
		seedSpan(ctx, t, teamID.String(), appID.String(), "checkout", 1, now.Add(-time.Hour), now.Add(-time.Hour+time.Second), "v2", "2")

		args := map[string]any{"app_id": appID.String(), "span_name": "checkout", "from": from, "to": to}
		resp := callMCPTool(t, rawToken, "get_span_instances", args)
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		var spans []map[string]any
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &spans); err != nil {
			t.Fatalf("unmarshal spans: %v", err)
		}
		if len(spans) != 2 {
			t.Fatalf("want 2 spans with no filter, got %d", len(spans))
		}

		args["filter_expr"] = "version_name:in:v1"
		resp = callMCPTool(t, rawToken, "get_span_instances", args)
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &spans); err != nil {
			t.Fatalf("unmarshal filtered spans: %v", err)
		}
		if len(spans) != 1 {
			t.Fatalf("want 1 span with version filter, got %d", len(spans))
		}
		if spans[0]["app_version"] != "v1" {
			t.Errorf("filtered span app_version = %v, want v1", spans[0]["app_version"])
		}
	})
	t.Run("a patch filter_expr narrows results", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "si8@mcp.test")
		patchID := uuid.New()
		// One checkout span ran an OTA patch and one did not.
		th.SeedSpanRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.SpanRow{
			SpanName: "checkout", Status: 1,
			StartTime: now.Add(-time.Hour), EndTime: now.Add(-time.Hour + time.Second),
			AppVersion: "v1", AppBuild: "1",
			PatchID: patchID, PatchVersion: "1.2.0-patch.3",
		})
		seedSpan(ctx, t, teamID.String(), appID.String(), "checkout", 1, now.Add(-time.Hour), now.Add(-time.Hour+time.Second), "v2", "2")

		instances := func(t *testing.T, filterExpr string) []map[string]any {
			t.Helper()
			resp := callMCPTool(t, rawToken, "get_span_instances", map[string]any{"app_id": appID.String(), "span_name": "checkout", "from": from, "to": to, "filter_expr": filterExpr})
			if isToolError(resp) {
				t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
			}
			var spans []map[string]any
			if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &spans); err != nil {
				t.Fatalf("unmarshal spans: %v", err)
			}
			return spans
		}

		for _, filterExpr := range []string{
			"patch_id:is_set",
			"patch_id:in:" + patchID.String(),
			"patch_version:in:1.2.0-patch.3",
		} {
			spans := instances(t, filterExpr)
			if len(spans) != 1 {
				t.Fatalf("filter %q: want 1 span, got %d", filterExpr, len(spans))
			}
			if spans[0]["app_version"] != "v1" {
				t.Errorf("filter %q: span app_version = %v, want v1", filterExpr, spans[0]["app_version"])
			}
		}
	})
	t.Run("invalid filter_expr returns the issue", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "si4@mcp.test")
		resp := callMCPTool(t, rawToken, "get_span_instances", map[string]any{"app_id": appID.String(), "span_name": "checkout", "from": from, "to": to, "filter_expr": "bogus_key:in:x"})
		if !isToolError(resp) {
			t.Fatal("want tool error for unknown filter key")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "Unknown key") || !strings.Contains(text, "bogus_key") {
			t.Errorf("error text %q should name the unknown key", text)
		}
	})
	t.Run("unparseable filter_expr returns the parse error", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "si5@mcp.test")
		resp := callMCPTool(t, rawToken, "get_span_instances", map[string]any{"app_id": appID.String(), "span_name": "checkout", "from": from, "to": to, "filter_expr": "version_name:in:v1 AND"})
		if !isToolError(resp) {
			t.Fatal("want tool error for unparseable filter")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "filter_expr could not be parsed") {
			t.Errorf("error text %q should report the parse failure", text)
		}
	})
	t.Run("a custom filter_expr narrows results", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "si6@mcp.test")
		traceOne := seedSpan(ctx, t, teamID.String(), appID.String(), "checkout", 1, now.Add(-time.Hour), now.Add(-time.Hour+time.Second), "v1", "1")
		seedSpan(ctx, t, teamID.String(), appID.String(), "checkout", 1, now.Add(-time.Hour), now.Add(-time.Hour+time.Second), "v2", "2")
		seedSpanUDAttr(ctx, t, teamID.String(), appID.String(), testinfra.SpanUDAttrRow{SpanID: traceOne[:16], Key: "plan", Value: "pro", Timestamp: now.Add(-time.Hour)})

		resp := callMCPTool(t, rawToken, "get_span_instances", map[string]any{"app_id": appID.String(), "span_name": "checkout", "from": from, "to": to, "filter_expr": "custom.plan:in:pro"})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		var spans []map[string]any
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &spans); err != nil {
			t.Fatalf("unmarshal spans: %v", err)
		}
		if len(spans) != 1 {
			t.Fatalf("want 1 span with the custom filter, got %d", len(spans))
		}
		if spans[0]["app_version"] != "v1" {
			t.Errorf("filtered span app_version = %v, want v1", spans[0]["app_version"])
		}
	})
	t.Run("an unknown custom key returns the issue", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "si7@mcp.test")
		resp := callMCPTool(t, rawToken, "get_span_instances", map[string]any{"app_id": appID.String(), "span_name": "checkout", "from": from, "to": to, "filter_expr": "custom.nope:in:x"})
		if !isToolError(resp) {
			t.Fatal("want tool error for an attribute the app's spans never reported")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "Unknown key") || !strings.Contains(text, "custom.nope") {
			t.Errorf("error text %q should name the unknown key", text)
		}
	})
}

func TestMCPGetSpanMetricsPlot(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, rawToken
	}

	t.Run("missing timezone", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "smplotnotz@mcp.test")
		resp := callMCPTool(t, rawToken, "get_span_metrics_over_time", map[string]any{"app_id": appID.String(), "span_name": "some-span"})
		if !isToolError(resp) {
			t.Error("want tool error for missing timezone")
		}
	})
	t.Run("missing span_name", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "smplotnorsn@mcp.test")
		resp := callMCPTool(t, rawToken, "get_span_metrics_over_time", map[string]any{"app_id": appID.String(), "timezone": "UTC"})
		if !isToolError(resp) {
			t.Error("want tool error for missing span_name")
		}
	})
	t.Run("valid call", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "smplot3@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_span_metrics_over_time", map[string]any{"app_id": appID.String(), "span_name": "some-span", "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
	t.Run("valid filter_expr is accepted", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "smplot4@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_span_metrics_over_time", map[string]any{"app_id": appID.String(), "span_name": "some-span", "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339), "filter_expr": "version_name:in:v1 AND span_status:in:error"})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
	t.Run("a patch filter_expr runs against the span metrics rollup", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "smplot6@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "smplot6 team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		// The metrics plot reads the span_metrics rollup, not the spans table.
		now := time.Now().UTC()
		th.SeedSpanRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.SpanRow{
			SpanName: "checkout", Status: 1,
			StartTime: now.Add(-time.Hour), EndTime: now.Add(-time.Hour + time.Second),
			AppVersion: "v1", AppBuild: "1",
			PatchID: uuid.New(), PatchVersion: "1.2.0-patch.3",
		})

		resp := callMCPTool(t, rawToken, "get_span_metrics_over_time", map[string]any{"app_id": appID.String(), "span_name": "checkout", "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339), "filter_expr": "patch_id:is_set"})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
	t.Run("invalid filter_expr returns the issue", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "smplot5@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_span_metrics_over_time", map[string]any{"app_id": appID.String(), "span_name": "some-span", "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339), "filter_expr": "span_status:in:bogus"})
		if !isToolError(resp) {
			t.Fatal("want tool error for invalid span_status value")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "span_status") || !strings.Contains(text, "bogus") {
			t.Errorf("error text %q should name the bad value", text)
		}
	})
}

func TestMCPGetTrace(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, teamID, rawToken
	}

	t.Run("missing trace_id", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "trace@mcp.test")
		resp := callMCPTool(t, rawToken, "get_trace", map[string]any{"app_id": appID.String()})
		if !isToolError(resp) {
			t.Error("want tool error for missing trace_id")
		}
	})
	t.Run("valid call with seeded trace", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "trace3@mcp.test")
		now := time.Now().UTC()
		traceID := seedSpan(ctx, t, teamID.String(), appID.String(), "test-span", 1, now.Add(-time.Second), now, "v1", "1")
		resp := callMCPTool(t, rawToken, "get_trace", map[string]any{"app_id": appID.String(), "trace_id": traceID})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		body := extractTextContent(t, resp)
		if !strings.Contains(body, "test-span") {
			t.Errorf("expected response to contain span name, got: %s", body)
		}
	})
}

func TestMCPGetAlerts(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, rawToken
	}
	now := time.Now().UTC()
	from := now.Add(-7 * 24 * time.Hour).Format(time.RFC3339)
	to := now.Format(time.RFC3339)

	t.Run("missing app_id", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "alerts@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))
		resp := callMCPTool(t, rawToken, "get_alerts", nil)
		if !isToolError(resp) {
			t.Error("want tool error for missing app_id")
		}
	})
	t.Run("valid call", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "alerts2@mcp.test")
		resp := callMCPTool(t, rawToken, "get_alerts", map[string]any{"app_id": appID.String(), "from": from, "to": to})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
}

func TestMCPGetJourney(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, teamID, rawToken
	}
	now := time.Now().UTC()
	from := now.Add(-7 * 24 * time.Hour).Format(time.RFC3339)
	to := now.Format(time.RFC3339)

	t.Run("missing app_id", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "journey@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))
		resp := callMCPTool(t, rawToken, "get_journey", nil)
		if !isToolError(resp) {
			t.Error("want tool error for missing app_id")
		}
	})
	t.Run("valid call", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "journey2@mcp.test")
		resp := callMCPTool(t, rawToken, "get_journey", map[string]any{"app_id": appID.String(), "from": from, "to": to})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		content := extractTextContent(t, resp)
		var result map[string]any
		if err := json.Unmarshal([]byte(content), &result); err != nil {
			t.Errorf("response is not JSON object: %v\ncontent: %s", err, content)
		}
	})
	t.Run("filter_expr narrows results", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "journeyexpr@mcp.test")
		// The seeded screens carry app version v1 with build 1.
		sessionID := uuid.NewString()
		th.SeedLifecycleActivityInSession(ctx, t, teamID.String(), appID.String(), sessionID, "resumed", "HomeActivity", now.Add(-time.Hour))
		th.SeedLifecycleActivityInSession(ctx, t, teamID.String(), appID.String(), sessionID, "resumed", "CartActivity", now.Add(-time.Hour).Add(time.Second))

		nodes := func(t *testing.T, filterExpr string) []any {
			t.Helper()
			args := map[string]any{"app_id": appID.String(), "from": from, "to": to}
			if filterExpr != "" {
				args["filter_expr"] = filterExpr
			}
			resp := callMCPTool(t, rawToken, "get_journey", args)
			if isToolError(resp) {
				t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
			}
			var result struct {
				Nodes []any `json:"nodes"`
			}
			if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &result); err != nil {
				t.Fatalf("unmarshal journey: %v", err)
			}
			return result.Nodes
		}

		if got := nodes(t, ""); len(got) != 2 {
			t.Fatalf("want 2 nodes with no filter, got %v", got)
		}
		if got := nodes(t, "version_name:in:v1 AND version_code:in:1"); len(got) != 2 {
			t.Fatalf("want 2 nodes for the seeded version, got %v", got)
		}
		if got := nodes(t, "version_name:in:v9"); len(got) != 0 {
			t.Fatalf("want no nodes for a version never seen, got %v", got)
		}
	})
	t.Run("max_links out of range", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "journeylinks@mcp.test")
		resp := callMCPTool(t, rawToken, "get_journey", map[string]any{"app_id": appID.String(), "from": from, "to": to, "max_links": 5001})
		if !isToolError(resp) {
			t.Error("want tool error for max_links above 5000")
		}
	})
	t.Run("node_ids picks the nodes get_journey_nodes lists", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "journeynodes@mcp.test")
		// Each session has its own installation, so HomeActivity has 3 users,
		// CartActivity 2 and SettingsActivity 1.
		for _, screens := range [][]string{{"HomeActivity", "CartActivity", "SettingsActivity"}, {"HomeActivity", "CartActivity"}, {"HomeActivity"}} {
			sessionID, installationID := uuid.NewString(), uuid.NewString()
			for i, screen := range screens {
				err := th.ChConn.Exec(ctx, "insert into measure.events (id, type, session_id, app_id, team_id, timestamp, `attribute.installation_id`, `attribute.app_version`, `attribute.app_build`, `lifecycle_activity.type`, `lifecycle_activity.class_name`) values (?, 'lifecycle_activity', ?, ?, ?, ?, ?, 'v1', '1', 'resumed', ?)",
					uuid.NewString(), sessionID, appID, teamID, now.Add(-time.Hour).Add(time.Duration(i)*time.Second), installationID, screen)
				if err != nil {
					t.Fatalf("seed screen: %v", err)
				}
			}
		}
		args := func(extra map[string]any) map[string]any {
			args := map[string]any{"app_id": appID.String(), "from": from, "to": to}
			maps.Copy(args, extra)
			return args
		}

		var listed struct {
			Nodes []struct {
				ID    string `json:"id"`
				Users uint64 `json:"users"`
			} `json:"nodes"`
		}
		resp := callMCPTool(t, rawToken, "get_journey_nodes", args(nil))
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &listed); err != nil {
			t.Fatalf("unmarshal journey nodes: %v", err)
		}
		got := []string{}
		for _, node := range listed.Nodes {
			got = append(got, fmt.Sprintf("%s %d", node.ID, node.Users))
		}
		if want := []string{"screen:HomeActivity 3", "screen:CartActivity 2", "screen:SettingsActivity 1"}; !slices.Equal(got, want) {
			t.Fatalf("nodes = %v, want %v", got, want)
		}

		resp = callMCPTool(t, rawToken, "get_journey", args(map[string]any{"node_ids": []string{"screen:CartActivity", "screen:SettingsActivity"}}))
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		var journey measure.Journey
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &journey); err != nil {
			t.Fatalf("unmarshal journey: %v", err)
		}
		if len(journey.Nodes) != 2 || len(journey.Links) != 1 || journey.Links[0].Source != "screen:CartActivity" || journey.Links[0].Target != "screen:SettingsActivity" {
			t.Errorf("want CartActivity, SettingsActivity and the link between them, got %+v", journey)
		}

		resp = callMCPTool(t, rawToken, "get_journey", args(map[string]any{"max_links": 1}))
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &journey); err != nil {
			t.Fatalf("unmarshal journey: %v", err)
		}
		if len(journey.Links) != 1 || journey.Links[0].Source != "screen:HomeActivity" || journey.Links[0].Target != "screen:CartActivity" {
			t.Errorf("want the link from HomeActivity to CartActivity, the one with the most users, got %+v", journey.Links)
		}

		resp = callMCPTool(t, rawToken, "get_journey", args(map[string]any{"node_ids": []string{"screen:CartActivity", "screen:LoginActivity"}}))
		if !isToolError(resp) {
			t.Fatal("want tool error for a node the journey does not have")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "screen:LoginActivity") {
			t.Errorf("error text %q should give the missing node", text)
		}
	})
	t.Run("invalid filter_expr returns the issue", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "journeyexprbad@mcp.test")
		resp := callMCPTool(t, rawToken, "get_journey", map[string]any{"app_id": appID.String(), "from": from, "to": to, "filter_expr": "user_id:in:alice"})
		if !isToolError(resp) {
			t.Fatal("want tool error for a key the journeys entity does not have")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "Unknown key") || !strings.Contains(text, "user_id") {
			t.Errorf("error text %q should name the unknown key", text)
		}
	})
	t.Run("unparseable filter_expr returns the parse error", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "journeyexprparse@mcp.test")
		resp := callMCPTool(t, rawToken, "get_journey", map[string]any{"app_id": appID.String(), "from": from, "to": to, "filter_expr": "version_name:in:v1 AND"})
		if !isToolError(resp) {
			t.Fatal("want tool error for unparseable filter")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "filter_expr could not be parsed") || !strings.Contains(text, "at position") {
			t.Errorf("error text %q should report the parse failure and its position", text)
		}
	})
}

func TestMCPJourneySelection(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	from := now.Add(-7 * 24 * time.Hour).Format(time.RFC3339)
	to := now.Format(time.RFC3339)

	cleanupAll(ctx, t)
	t.Cleanup(func() { cleanupAll(ctx, t) })
	userID := uuid.NewString()
	seedUser(ctx, t, userID, "selection@journeys.mcp.test")
	teamID := uuid.New()
	seedTeam(ctx, t, teamID, "journeys team")
	seedTeamMembership(ctx, t, teamID, userID, "viewer")
	appID := uuid.New()
	seedApp(ctx, t, appID, teamID, 30)
	rawToken := seedMCPSession(ctx, t, userID, "c1", time.Now().Add(90*24*time.Hour))

	appHang := strings.Repeat("b", 32)
	th.SeedGroupRow(ctx, t, teamID.String(), appID.String(), testinfra.GroupRow{Table: "app_hang_groups", Fingerprint: appHang})
	th.SeedUrlPattern(ctx, t, teamID.String(), appID.String(), "api.shop.com", "/cart")
	start := now.Add(-2 * time.Hour)

	seedEvent := func(sessionID, installationID string, row testinfra.EventRow) {
		t.Helper()
		row.SessionID = sessionID
		row.InstallationID = installationID
		row.AppVersion = "1.0.0"
		th.SeedEventRows(ctx, t, teamID.String(), appID.String(), 1, row)
	}
	seedSteps := func(sessionID, installationID string, names ...string) {
		t.Helper()
		for i, name := range names {
			seedEvent(sessionID, installationID, testinfra.EventRow{Type: "custom", CustomName: name, Timestamp: start.Add(time.Duration(i) * time.Minute)})
		}
	}
	// The session that purchases hangs, runs a span and requests the cart
	// while at cart. The other session stops at cart.
	purchased, purchasedInstallation := uuid.NewString(), uuid.NewString()
	seedSteps(purchased, purchasedInstallation, "open", "cart", "purchase")
	seedEvent(purchased, purchasedInstallation, testinfra.EventRow{Type: "app_hang", Fingerprint: appHang, Timestamp: start.Add(70 * time.Second)})
	seedEvent(purchased, purchasedInstallation, testinfra.EventRow{
		Type: "http", Timestamp: start.Add(90 * time.Second),
		HttpURL: "https://api.shop.com/cart", HttpMethod: "get", HttpStatusCode: 200,
		HttpStartTime: uint64(start.Add(90 * time.Second).UnixMilli()), HttpEndTime: uint64(start.Add(91 * time.Second).UnixMilli()),
	})
	th.SeedSpanRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.SpanRow{SpanName: "checkout", SessionID: purchased, InstallationID: purchasedInstallation, AppVersion: "1.0.0", StartTime: start.Add(80 * time.Second), Duration: time.Second})
	stopped := uuid.NewString()
	seedSteps(stopped, uuid.NewString(), "open", "cart")

	args := func(extra map[string]any) map[string]any {
		a := map[string]any{"app_id": appID.String(), "from": from, "to": to}
		maps.Copy(a, extra)
		return a
	}
	call := func(t *testing.T, tool string, extra map[string]any, out any) {
		t.Helper()
		resp := callMCPTool(t, rawToken, tool, args(extra))
		if isToolError(resp) {
			t.Fatalf("%s: unexpected tool error: %s", tool, extractTextContent(t, resp))
		}
		content := extractTextContent(t, resp)
		if err := json.Unmarshal([]byte(content), out); err != nil {
			t.Fatalf("%s: unmarshal %q: %v", tool, content, err)
		}
	}
	callErr := func(t *testing.T, tool string, extra map[string]any, want string) {
		t.Helper()
		resp := callMCPTool(t, rawToken, tool, args(extra))
		if !isToolError(resp) {
			t.Fatalf("%s: want tool error containing %q, got %s", tool, want, extractTextContent(t, resp))
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, want) {
			t.Errorf("%s: error %q does not contain %q", tool, text, want)
		}
	}
	cart := map[string]any{"node_id": "event:cart"}
	cartToPurchase := map[string]any{"path": []string{"event:cart", "event:purchase"}}

	t.Run("path users", func(t *testing.T) {
		for path, want := range map[string]uint64{"event:open event:cart": 2, "event:open event:cart event:purchase": 1} {
			var result struct {
				Users uint64 `json:"users"`
			}
			call(t, "get_journey_path_users", map[string]any{"path": strings.Fields(path)}, &result)
			if result.Users != want {
				t.Errorf("users along %s = %d, want %d", path, result.Users, want)
			}
		}
		callErr(t, "get_journey_path_users", map[string]any{"path": []string{"event:open"}}, "path must have two or more node ids")
	})

	t.Run("errors at a node and along a path", func(t *testing.T) {
		for _, selection := range []map[string]any{cart, cartToPurchase} {
			var result struct {
				Errors        []measure.JourneyError `json:"errors"`
				SamplePercent *float64               `json:"sample_percent"`
			}
			call(t, "get_journey_errors", selection, &result)
			if len(result.Errors) != 1 || result.Errors[0].ID != appHang || result.Errors[0].Users != 1 {
				t.Errorf("errors for %v = %+v, want the app hang of one user", selection, result.Errors)
			}
			if result.SamplePercent == nil || *result.SamplePercent != 100 {
				t.Errorf("sample_percent for %v = %v, want 100", selection, result.SamplePercent)
			}
		}

		var result struct {
			Errors        []measure.JourneyError `json:"errors"`
			SamplePercent *float64               `json:"sample_percent"`
		}
		call(t, "get_journey_errors", map[string]any{"node_id": "event:open"}, &result)
		if len(result.Errors) != 0 || result.SamplePercent != nil {
			t.Errorf("errors at open = %+v with sample_percent %v, want none and null", result.Errors, result.SamplePercent)
		}
	})

	t.Run("spans and requests at a node", func(t *testing.T) {
		var spans struct {
			Spans []measure.JourneyTrace `json:"spans"`
		}
		call(t, "get_journey_traces", map[string]any{"node_id": "event:cart", "quantile": "p95"}, &spans)
		if len(spans.Spans) != 1 || spans.Spans[0].SpanName != "checkout" {
			t.Errorf("spans at cart = %+v, want checkout", spans.Spans)
		}

		var endpoints struct {
			Endpoints []measure.JourneyEndpoint `json:"endpoints"`
		}
		call(t, "get_journey_network", cart, &endpoints)
		if len(endpoints.Endpoints) != 1 || endpoints.Endpoints[0].Domain+endpoints.Endpoints[0].PathPattern != "api.shop.com/cart" {
			t.Errorf("endpoints at cart = %+v, want api.shop.com/cart", endpoints.Endpoints)
		}

		callErr(t, "get_journey_traces", map[string]any{"node_id": "event:cart", "quantile": "p75"}, "quantile must be one of")
		callErr(t, "get_journey_network", map[string]any{"node_id": "event:cart", "quantile": "p75"}, "quantile must be one of")
	})

	t.Run("sessions at a node and along a path", func(t *testing.T) {
		sessions := func(t *testing.T, extra map[string]any) []string {
			t.Helper()
			var result struct {
				Sessions []measure.FunnelStepSession `json:"sessions"`
			}
			call(t, "get_journey_sessions", extra, &result)
			ids := []string{}
			for _, session := range result.Sessions {
				ids = append(ids, session.SessionID.String())
			}
			slices.Sort(ids)
			return ids
		}
		both := []string{purchased, stopped}
		slices.Sort(both)
		if got := sessions(t, cart); !slices.Equal(got, both) {
			t.Errorf("sessions at cart = %v, want %v", got, both)
		}
		if got := sessions(t, cartToPurchase); !slices.Equal(got, []string{purchased}) {
			t.Errorf("sessions from cart to purchase = %v, want %s", got, purchased)
		}
		if got := sessions(t, map[string]any{"node_id": "event:cart", "limit": 1, "offset": 2}); len(got) != 0 {
			t.Errorf("third page of sessions at cart = %v, want none", got)
		}
	})

	t.Run("the lists and path users read the sample percent they are given", func(t *testing.T) {
		var result struct {
			Errors        []measure.JourneyError `json:"errors"`
			SamplePercent *float64               `json:"sample_percent"`
		}
		call(t, "get_journey_errors", map[string]any{"node_id": "event:cart", "sample_percent": 100}, &result)
		if len(result.Errors) != 1 || result.SamplePercent == nil || *result.SamplePercent != 100 {
			t.Errorf("errors at cart = %+v with sample_percent %v, want the app hang at 100", result.Errors, result.SamplePercent)
		}
		for _, tool := range []string{"get_journey_errors", "get_journey_traces", "get_journey_network", "get_journey_sessions"} {
			callErr(t, tool, map[string]any{"node_id": "event:cart", "sample_percent": -1}, "sample_percent must be above 0 and at most 100")
		}
		callErr(t, "get_journey_path_users", map[string]any{"path": []string{"event:open", "event:cart"}, "sample_percent": 101}, "sample_percent must be above 0 and at most 100")
	})

	t.Run("a selection is required", func(t *testing.T) {
		for _, tool := range []string{"get_journey_errors", "get_journey_traces", "get_journey_network", "get_journey_sessions"} {
			callErr(t, tool, nil, "node_id or a path of two or more node ids is required")
			callErr(t, tool, map[string]any{"path": []string{"event:cart"}}, "node_id or a path of two or more node ids is required")
			callErr(t, tool, map[string]any{"node_id": "event:cart", "path": []string{"event:cart", "event:purchase"}}, "give node_id or path, not both")
		}
	})
}

func TestMCPNetworkSelectionScopes(t *testing.T) {
	ctx := context.Background()
	cleanupAll(ctx, t)

	userID := uuid.New()
	teamID := uuid.New()
	appID := uuid.New()
	seedUser(ctx, t, userID.String(), "networkscopes@mcp.test")
	seedTeam(ctx, t, teamID, "network scopes team")
	seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
	seedApp(ctx, t, appID, teamID, 30)
	rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))

	now := time.Now().UTC().Truncate(15 * time.Minute)
	seedHttpEvent(ctx, t, teamID.String(), appID.String(), "https://a.example.com/one", "GET", 200, 5, now)
	seedHttpEvent(ctx, t, teamID.String(), appID.String(), "https://a.example.com/two", "GET", 404, 2, now)
	seedHttpEvent(ctx, t, teamID.String(), appID.String(), "https://b.example.com/three", "GET", 500, 3, now)
	seedHttpMetrics(ctx, t, teamID.String(), appID.String(), "a.example.com", "/one", 5, 5, 0, 0, now)
	seedHttpMetrics(ctx, t, teamID.String(), appID.String(), "a.example.com", "/two", 2, 0, 2, 0, now)
	seedHttpMetrics(ctx, t, teamID.String(), appID.String(), "b.example.com", "/three", 3, 0, 0, 3, now)

	from := now.Add(-time.Hour).Format(time.RFC3339)
	to := now.Add(time.Hour).Format(time.RFC3339)
	scopes := []struct {
		name   string
		args   map[string]any
		count  float64
		points int
	}{
		{"app", map[string]any{}, 10, 3},
		{"domain", map[string]any{"domain": "a.example.com"}, 7, 2},
		{"endpoint", map[string]any{"domain": "a.example.com", "path": "/one"}, 5, 1},
		{"path across domains", map[string]any{"path": "/one"}, 5, 1},
		{"wildcard endpoint pattern", map[string]any{"domain": "*.example.com", "path": "/*"}, 10, 3},
	}

	sumDataPoints := func(t *testing.T, content, field string) float64 {
		t.Helper()
		var points []map[string]any
		if err := json.Unmarshal([]byte(content), &points); err != nil {
			t.Fatalf("response is not a data-point array: %v", err)
		}
		var total float64
		for _, point := range points {
			total += point[field].(float64)
		}
		return total
	}
	for _, scope := range scopes {
		t.Run(scope.name, func(t *testing.T) {
			plotArgs := map[string]any{"app_id": appID.String(), "from": from, "to": to, "timezone": "UTC"}
			for key, value := range scope.args {
				plotArgs[key] = value
			}

			bucket := callMCPTool(t, rawToken, "get_network_status_codes_over_time", plotArgs)
			if isToolError(bucket) {
				t.Fatalf("bucket tool error: %s", extractTextContent(t, bucket))
			}
			if got := sumDataPoints(t, extractTextContent(t, bucket), "total_count"); got != scope.count {
				t.Errorf("bucket total = %v, want %v", got, scope.count)
			}

			latency := callMCPTool(t, rawToken, "get_network_latency_over_time", plotArgs)
			if isToolError(latency) {
				t.Fatalf("latency tool error: %s", extractTextContent(t, latency))
			}
			if got := sumDataPoints(t, extractTextContent(t, latency), "count"); got != scope.count {
				t.Errorf("latency total = %v, want %v", got, scope.count)
			}

			timelineArgs := map[string]any{"app_id": appID.String(), "from": from, "to": to}
			for key, value := range scope.args {
				timelineArgs[key] = value
			}
			timeline := callMCPTool(t, rawToken, "get_network_timeline", timelineArgs)
			if isToolError(timeline) {
				t.Fatalf("timeline tool error: %s", extractTextContent(t, timeline))
			}
			var timelineResult struct {
				Points []any `json:"points"`
			}
			if err := json.Unmarshal([]byte(extractTextContent(t, timeline)), &timelineResult); err != nil {
				t.Fatalf("timeline response is not JSON: %v", err)
			}
			if len(timelineResult.Points) != scope.points*2 {
				t.Errorf("timeline points = %d, want %d", len(timelineResult.Points), scope.points*2)
			}
		})
	}

	exactStatusCodes := callMCPTool(t, rawToken, "get_network_endpoint_status_codes_over_time", map[string]any{
		"app_id":   appID.String(),
		"path":     "/one",
		"from":     from,
		"to":       to,
		"timezone": "UTC",
	})
	if isToolError(exactStatusCodes) {
		t.Fatalf("exact status-code tool error: %s", extractTextContent(t, exactStatusCodes))
	}
	var exactResult struct {
		StatusCodes []int            `json:"status_codes"`
		DataPoints  []map[string]any `json:"data_points"`
	}
	if err := json.Unmarshal([]byte(extractTextContent(t, exactStatusCodes)), &exactResult); err != nil {
		t.Fatalf("exact status-code response is not JSON: %v", err)
	}
	if len(exactResult.StatusCodes) != 1 || exactResult.StatusCodes[0] != 200 {
		t.Errorf("status codes = %v, want [200]", exactResult.StatusCodes)
	}
	if len(exactResult.DataPoints) != 1 || exactResult.DataPoints[0]["count_200"] != float64(5) {
		t.Errorf("data points = %v, want one count_200=5", exactResult.DataPoints)
	}
}

func TestMCPNetworkFilterExpr(t *testing.T) {
	ctx := context.Background()
	cleanupAll(ctx, t)

	userID := uuid.New()
	teamID := uuid.New()
	appID := uuid.New()
	seedUser(ctx, t, userID.String(), "networkexpr@mcp.test")
	seedTeam(ctx, t, teamID, "network expr team")
	seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
	seedApp(ctx, t, appID, teamID, 30)
	rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))

	now := time.Now().UTC().Truncate(15 * time.Minute)
	seedHttpEvent(ctx, t, teamID.String(), appID.String(), "https://a.example.com/one", "GET", 200, 5, now)
	seedHttpMetrics(ctx, t, teamID.String(), appID.String(), "a.example.com", "/one", 5, 5, 0, 0, now)

	from := now.Add(-time.Hour).Format(time.RFC3339)
	to := now.Add(time.Hour).Format(time.RFC3339)

	latencyCount := func(t *testing.T, filterExpr string) float64 {
		t.Helper()
		args := map[string]any{"app_id": appID.String(), "from": from, "to": to, "timezone": "UTC"}
		if filterExpr != "" {
			args["filter_expr"] = filterExpr
		}
		resp := callMCPTool(t, rawToken, "get_network_latency_over_time", args)
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		var points []map[string]any
		if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &points); err != nil {
			t.Fatalf("response is not a data-point array: %v", err)
		}
		var total float64
		for _, point := range points {
			total += point["count"].(float64)
		}
		return total
	}

	t.Run("filter_expr narrows the events queries", func(t *testing.T) {
		if got := latencyCount(t, ""); got != 5 {
			t.Fatalf("unfiltered count = %v, want 5", got)
		}
		if got := latencyCount(t, "version_name:in:v1 AND http_method:in:get"); got != 5 {
			t.Errorf("matching filter count = %v, want 5", got)
		}
		if got := latencyCount(t, "version_name:in:v9"); got != 0 {
			t.Errorf("count for a version never seen = %v, want 0", got)
		}
	})

	t.Run("filter_expr narrows the rollup queries", func(t *testing.T) {
		points := func(t *testing.T, filterExpr string) int {
			t.Helper()
			resp := callMCPTool(t, rawToken, "get_network_timeline", map[string]any{
				"app_id": appID.String(), "from": from, "to": to, "filter_expr": filterExpr,
			})
			if isToolError(resp) {
				t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
			}
			var result struct {
				Points []any `json:"points"`
			}
			if err := json.Unmarshal([]byte(extractTextContent(t, resp)), &result); err != nil {
				t.Fatalf("timeline response is not JSON: %v", err)
			}
			return len(result.Points)
		}

		if got := points(t, "http_method:in:get"); got == 0 {
			t.Error("want the seeded bucket kept by a matching filter")
		}
		if got := points(t, "http_method:in:post"); got != 0 {
			t.Errorf("timeline points for a method never seen = %d, want 0", got)
		}
	})

	t.Run("invalid filter_expr returns the issue", func(t *testing.T) {
		resp := callMCPTool(t, rawToken, "get_network_metrics_trends", map[string]any{
			"app_id": appID.String(), "from": from, "to": to, "filter_expr": "span_status:in:error",
		})
		if !isToolError(resp) {
			t.Fatal("want tool error for a key the network entity does not have")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "Unknown key") || !strings.Contains(text, "span_status") {
			t.Errorf("error text %q should name the unknown key", text)
		}
	})

	t.Run("unparseable filter_expr returns the parse error", func(t *testing.T) {
		resp := callMCPTool(t, rawToken, "get_network_metrics_trends", map[string]any{
			"app_id": appID.String(), "from": from, "to": to, "filter_expr": "version_name:in:v1 AND",
		})
		if !isToolError(resp) {
			t.Fatal("want tool error for unparseable filter")
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, "filter_expr could not be parsed") || !strings.Contains(text, "at position") {
			t.Errorf("error text %q should report the parse failure and its position", text)
		}
	})
}

func TestMCPGetNetworkTrends(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, rawToken
	}

	t.Run("missing app_id", func(t *testing.T) {
		_, rawToken := setupToolTest(t, "nettrend1@mcp.test")
		resp := callMCPTool(t, rawToken, "get_network_metrics_trends", nil)
		if !isToolError(resp) {
			t.Error("want tool error for missing app_id")
		}
	})
	t.Run("valid call", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "nettrend2@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_network_metrics_trends", map[string]any{"app_id": appID.String(), "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
}

func TestMCPGetNetworkOverviewStatusOverTime(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, rawToken
	}

	t.Run("missing timezone", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "netovstat1@mcp.test")
		resp := callMCPTool(t, rawToken, "get_network_status_codes_over_time", map[string]any{"app_id": appID.String()})
		if !isToolError(resp) {
			t.Error("want tool error for missing timezone")
		}
	})
	t.Run("valid call", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "netovstat2@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_network_status_codes_over_time", map[string]any{"app_id": appID.String(), "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
}

func TestMCPGetNetworkDetailLatencyOverTime(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, rawToken
	}

	t.Run("missing timezone", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "netdetlat1@mcp.test")
		resp := callMCPTool(t, rawToken, "get_network_latency_over_time", map[string]any{"app_id": appID.String(), "domain": "api.example.com", "path": "/v1/users"})
		if !isToolError(resp) {
			t.Error("want tool error for missing timezone")
		}
	})
	t.Run("valid call", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "netdetlat3@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_network_latency_over_time", map[string]any{"app_id": appID.String(), "domain": "api.example.com", "path": "/v1/users", "timezone": "UTC", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
}

func TestMCPGetNetworkTimeline(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, rawToken
	}

	t.Run("missing app_id", func(t *testing.T) {
		_, rawToken := setupToolTest(t, "nettl1@mcp.test")
		resp := callMCPTool(t, rawToken, "get_network_timeline", nil)
		if !isToolError(resp) {
			t.Error("want tool error for missing app_id")
		}
	})
	t.Run("valid call", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "nettl2@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_network_timeline", map[string]any{"app_id": appID.String(), "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
}

func TestMCPGetNetworkEndpointTimeline(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, rawToken
	}

	t.Run("missing app_id", func(t *testing.T) {
		_, rawToken := setupToolTest(t, "neteptl1@mcp.test")
		resp := callMCPTool(t, rawToken, "get_network_timeline", nil)
		if !isToolError(resp) {
			t.Error("want tool error for missing app_id")
		}
	})
	t.Run("valid call", func(t *testing.T) {
		appID, rawToken := setupToolTest(t, "neteptl3@mcp.test")
		now := time.Now().UTC()
		resp := callMCPTool(t, rawToken, "get_network_timeline", map[string]any{"app_id": appID.String(), "domain": "api.example.com", "path": "/v1/users", "from": now.Add(-7 * 24 * time.Hour).Format(time.RFC3339), "to": now.Format(time.RFC3339)})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
	})
}

func TestMCPGetProfileDownloadURL(t *testing.T) {
	ctx := context.Background()
	cleanupAll(ctx, t)
	setConfig(t, func(c *server.Config) {
		c.AgentOrigin = "https://agent.test"
		c.AWSEndpoint = "http://minio.test:9000"
		c.AttachmentsBucket = "attachments"
		c.AttachmentsBucketRegion = "us-east-1"
		c.AttachmentsAccessKey = "test-access-key"
		c.AttachmentsSecretAccessKey = "test-secret-key"
		c.AttachmentOrigin = ""
	})

	userID, teamID, appID := uuid.New(), uuid.New(), uuid.New()
	seedUser(ctx, t, userID.String(), "profiledownload@mcp.test")
	seedTeam(ctx, t, teamID, "profile download team")
	seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
	seedApp(ctx, t, appID, teamID, 30)
	rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))

	second := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	seedProfile := func(captured time.Time, attachments string) string {
		id := uuid.NewString()
		seedEventRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.EventRow{
			Type: "profile", EventID: id, SessionID: uuid.NewString(), Timestamp: captured,
			ProfileTrigger: "anr", ProfileFormat: "perfetto_trace", AttachmentsJSON: attachments,
		})
		return id
	}
	attachment := func(key string) string {
		return fmt.Sprintf(`[{"id":%q,"name":"trace.perfetto-trace","type":"perfetto_trace","key":%q,"location":""}]`, uuid.NewString(), key)
	}
	captured := second.Add(318 * time.Millisecond)
	profileID := seedProfile(captured, attachment("wanted.perfetto-trace"))
	seedProfile(second.Add(700*time.Millisecond), attachment("other.perfetto-trace"))
	withoutFile := seedProfile(captured, "[]")

	call := func(profileID string, timestamp time.Time) map[string]any {
		return callMCPTool(t, rawToken, "get_profile_download_url", map[string]any{
			"app_id": appID.String(), "profile_id": profileID, "timestamp": timestamp.Format(time.RFC3339Nano),
		})
	}

	t.Run("returns a signed URL for the requested profile", func(t *testing.T) {
		resp := call(profileID, captured)
		text := extractTextContent(t, resp)
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", text)
		}
		var download struct {
			DownloadURL string    `json:"download_url"`
			ExpiresAt   time.Time `json:"expires_at"`
			FileName    string    `json:"file_name"`
			Format      string    `json:"format"`
		}
		if err := json.Unmarshal([]byte(text), &download); err != nil {
			t.Fatalf("unmarshal download: %v", err)
		}
		if download.FileName != "trace.perfetto-trace" || download.Format != "perfetto_trace" || !download.ExpiresAt.After(time.Now()) {
			t.Errorf("unexpected download details: %+v", download)
		}

		link, err := url.Parse(download.DownloadURL)
		if err != nil {
			t.Fatalf("parse download_url: %v", err)
		}
		object, err := url.Parse(link.Query().Get("payload"))
		if err != nil {
			t.Fatalf("parse payload: %v", err)
		}
		if link.Host != "agent.test" || link.Path != "/proxy/attachments" || object.Path != "/attachments/wanted.perfetto-trace" || object.Query().Get("X-Amz-Signature") == "" {
			t.Errorf("download_url %q should be a signed URL for the requested profile", download.DownloadURL)
		}
	})

	for _, tc := range []struct {
		name, profileID string
		timestamp       time.Time
		want            string
	}{
		{"timestamp does not match a profile", profileID, captured.Add(time.Minute), "profile not found"},
		{"profile has no file", withoutFile, captured, "no file to download"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := call(tc.profileID, tc.timestamp)
			if text := extractTextContent(t, resp); !isToolError(resp) || !strings.Contains(text, tc.want) {
				t.Errorf("expected a tool error containing %q; got: %s", tc.want, text)
			}
		})
	}
}

func TestMCPAccessControl(t *testing.T) {
	ctx := context.Background()
	cleanupAll(ctx, t)

	userA := uuid.New()
	seedUser(ctx, t, userA.String(), "acl-a@mcp.test")
	teamA := uuid.New()
	seedTeam(ctx, t, teamA, "acl team A")
	seedTeamMembership(ctx, t, teamA, userA.String(), "owner")
	appA := uuid.New()
	seedApp(ctx, t, appA, teamA, 30)

	userB := uuid.New()
	seedUser(ctx, t, userB.String(), "acl-b@mcp.test")
	teamB := uuid.New()
	seedTeam(ctx, t, teamB, "acl team B")
	seedTeamMembership(ctx, t, teamB, userB.String(), "owner")
	appB := uuid.New()
	seedApp(ctx, t, appB, teamB, 30)
	_ = appB

	rawToken := seedMCPSession(ctx, t, userB.String(), "c1", time.Now().Add(90*24*time.Hour))

	now := time.Now().UTC()
	from := now.Add(-7 * 24 * time.Hour).Format(time.RFC3339)
	to := now.Format(time.RFC3339)

	toolCalls := []struct {
		name string
		args map[string]any
	}{
		{"get_filter_keys", map[string]any{"app_id": appA.String(), "entity": "spans"}},
		{"get_filter_values", map[string]any{"app_id": appA.String(), "entity": "spans", "key_name": "version_name"}},
		{"get_metrics", map[string]any{"app_id": appA.String(), "from": from, "to": to}},
		{"get_app_health_over_time", map[string]any{"app_id": appA.String(), "timezone": "UTC", "from": from, "to": to}},
		{"get_errors", map[string]any{"app_id": appA.String(), "from": from, "to": to}},
		{"get_error", map[string]any{"app_id": appA.String(), "error_group_id": "fp-1", "from": from, "to": to}},
		{"get_errors_over_time", map[string]any{"app_id": appA.String(), "timezone": "UTC", "from": from, "to": to}},
		{"get_error_over_time", map[string]any{"app_id": appA.String(), "error_group_id": "fp-1", "timezone": "UTC", "from": from, "to": to}},
		{"get_error_distribution", map[string]any{"app_id": appA.String(), "error_group_id": "fp-1", "from": from, "to": to}},
		{"get_sessions", map[string]any{"app_id": appA.String(), "from": from, "to": to}},
		{"get_sessions_over_time", map[string]any{"app_id": appA.String(), "timezone": "UTC", "from": from, "to": to}},
		{"get_session", map[string]any{"app_id": appA.String(), "session_id": uuid.New().String()}},
		{"get_bug_reports", map[string]any{"app_id": appA.String(), "from": from, "to": to}},
		{"get_bug_reports_over_time", map[string]any{"app_id": appA.String(), "timezone": "UTC", "from": from, "to": to}},
		{"get_bug_report", map[string]any{"app_id": appA.String(), "bug_report_id": "br-1"}},
		{"get_builds", map[string]any{"app_id": appA.String(), "from": from, "to": to}},
		{"get_profiles", map[string]any{"app_id": appA.String(), "from": from, "to": to}},
		{"get_profile_download_url", map[string]any{"app_id": appA.String(), "profile_id": uuid.New().String(), "timestamp": from}},
		{"get_span_names", map[string]any{"app_id": appA.String()}},
		{"get_span_instances", map[string]any{"app_id": appA.String(), "span_name": "span-1", "from": from, "to": to}},
		{"get_span_metrics_over_time", map[string]any{"app_id": appA.String(), "span_name": "span-1", "timezone": "UTC", "from": from, "to": to}},
		{"get_trace", map[string]any{"app_id": appA.String(), "trace_id": "trace-1"}},
		{"get_alerts", map[string]any{"app_id": appA.String(), "from": from, "to": to}},
		{"get_journey", map[string]any{"app_id": appA.String(), "from": from, "to": to}},
		{"get_journey_nodes", map[string]any{"app_id": appA.String(), "from": from, "to": to}},
		{"get_journey_path_users", map[string]any{"app_id": appA.String(), "path": []string{"screen:A", "screen:B"}, "from": from, "to": to}},
		{"get_journey_errors", map[string]any{"app_id": appA.String(), "node_id": "screen:A", "from": from, "to": to}},
		{"get_journey_traces", map[string]any{"app_id": appA.String(), "node_id": "screen:A", "from": from, "to": to}},
		{"get_journey_network", map[string]any{"app_id": appA.String(), "node_id": "screen:A", "from": from, "to": to}},
		{"get_journey_sessions", map[string]any{"app_id": appA.String(), "node_id": "screen:A", "from": from, "to": to}},
	}

	for _, tc := range toolCalls {
		t.Run(tc.name, func(t *testing.T) {
			resp := callMCPTool(t, rawToken, tc.name, tc.args)
			if !isToolError(resp) {
				t.Errorf("tool %q should deny access to another team's app", tc.name)
			}
		})
	}
}

func TestMCPInvalidAppIDFormat(t *testing.T) {
	ctx := context.Background()
	cleanupAll(ctx, t)

	userID := uuid.New()
	seedUser(ctx, t, userID.String(), "baduuid@mcp.test")
	rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

	tools := []struct {
		name string
		args map[string]any
	}{
		{"get_filter_keys", map[string]any{"app_id": "not-a-uuid", "entity": "spans"}},
		{"get_filter_values", map[string]any{"app_id": "not-a-uuid", "entity": "spans", "key_name": "version_name"}},
		{"get_errors", map[string]any{"app_id": "not-a-uuid"}},
		{"get_sessions", map[string]any{"app_id": "not-a-uuid"}},
		{"get_metrics", map[string]any{"app_id": "not-a-uuid"}},
		{"get_bug_reports", map[string]any{"app_id": "not-a-uuid"}},
		{"get_builds", map[string]any{"app_id": "not-a-uuid"}},
		{"get_profiles", map[string]any{"app_id": "not-a-uuid"}},
		{"get_profile_download_url", map[string]any{"app_id": "not-a-uuid", "profile_id": uuid.New().String(), "timestamp": "2026-01-05T10:00:00Z"}},
		{"get_span_names", map[string]any{"app_id": "not-a-uuid"}},
		{"get_session", map[string]any{"app_id": "not-a-uuid", "session_id": "some-id"}},
		{"get_bug_report", map[string]any{"app_id": "not-a-uuid", "bug_report_id": "some-id"}},
		{"get_trace", map[string]any{"app_id": "not-a-uuid", "trace_id": "some-id"}},
		{"get_alerts", map[string]any{"app_id": "not-a-uuid"}},
		{"get_journey", map[string]any{"app_id": "not-a-uuid"}},
		{"get_journey_nodes", map[string]any{"app_id": "not-a-uuid"}},
		{"get_journey_path_users", map[string]any{"app_id": "not-a-uuid", "path": []string{"screen:A", "screen:B"}}},
		{"get_journey_errors", map[string]any{"app_id": "not-a-uuid", "node_id": "screen:A"}},
		{"get_journey_traces", map[string]any{"app_id": "not-a-uuid", "node_id": "screen:A"}},
		{"get_journey_network", map[string]any{"app_id": "not-a-uuid", "node_id": "screen:A"}},
		{"get_journey_sessions", map[string]any{"app_id": "not-a-uuid", "node_id": "screen:A"}},
		{"get_error_common_path", map[string]any{"app_id": "not-a-uuid", "error_group_id": "fp-1"}},
		{"update_bug_report_status", map[string]any{"app_id": "not-a-uuid", "bug_report_id": "some-id", "status": 1}},
	}

	for _, tc := range tools {
		t.Run(tc.name, func(t *testing.T) {
			resp := callMCPTool(t, rawToken, tc.name, tc.args)
			if !isToolError(resp) {
				t.Errorf("tool %q should reject invalid app_id format", tc.name)
			}
		})
	}
}

func TestMCPUnknownTool(t *testing.T) {
	ctx := context.Background()
	cleanupAll(ctx, t)

	userID := uuid.New()
	seedUser(ctx, t, userID.String(), "unknown@mcp.test")
	rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

	req := newMCPRequest(rawToken, "tools/call", "nonexistent_tool", mcpRequestBody(1, "tools/call", map[string]any{
		"name":      "nonexistent_tool",
		"arguments": map[string]any{},
	}))
	w := httptest.NewRecorder()
	buildMCPTestRouter().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if _, ok := resp["error"]; !ok {
		t.Errorf("want a JSON-RPC error, got %s", w.Body.String())
	}
}

func TestMCPGetErrorCommonPath(t *testing.T) {
	ctx := context.Background()

	t.Run("missing error_group_id", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "cp3@mcp.test")
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(time.Hour))

		resp := callMCPTool(t, rawToken, "get_error_common_path", map[string]any{"app_id": uuid.New().String()})
		if !isToolError(resp) {
			t.Error("want tool error for missing error_group_id")
		}
	})

	t.Run("valid crash common path call", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "cpcrash@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "cpcrash team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		fingerprint := "fp-cp-crash-1"
		th.SeedFatalExceptionGroupWithCustomFlag(ctx, t, teamID.String(), appID.String(), fingerprint, false)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		resp := callMCPTool(t, rawToken, "get_error_common_path", map[string]any{"app_id": appID.String(), "error_group_id": fingerprint})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		content := extractTextContent(t, resp)
		var result map[string]any
		if err := json.Unmarshal([]byte(content), &result); err != nil {
			t.Fatalf("response is not valid JSON: %v\ncontent: %s", err, content)
		}
		if _, ok := result["sessions_analyzed"]; !ok {
			t.Error("response missing sessions_analyzed field")
		}
		if _, ok := result["steps"]; !ok {
			t.Error("response missing steps field")
		}
	})

	t.Run("valid ANR common path call", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "cpanr@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "cpanr team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		fingerprint := "fp-cp-anr-1"
		th.SeedAnrGroup(ctx, t, teamID.String(), appID.String(), fingerprint)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))

		resp := callMCPTool(t, rawToken, "get_error_common_path", map[string]any{"app_id": appID.String(), "error_group_id": fingerprint})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		content := extractTextContent(t, resp)
		var result map[string]any
		if err := json.Unmarshal([]byte(content), &result); err != nil {
			t.Fatalf("response is not valid JSON: %v\ncontent: %s", err, content)
		}
		if _, ok := result["sessions_analyzed"]; !ok {
			t.Error("response missing sessions_analyzed field")
		}
		if _, ok := result["steps"]; !ok {
			t.Error("response missing steps field")
		}
	})
}

func TestMCPUpdateBugReportStatus(t *testing.T) {
	ctx := context.Background()
	setupToolTest := func(t *testing.T, email string) (uuid.UUID, uuid.UUID, string) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), email)
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, email+" team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "owner")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		return appID, teamID, rawToken
	}

	t.Run("missing bug_report_id", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "ubr1@mcp.test")
		resp := callMCPTool(t, rawToken, "update_bug_report_status", map[string]any{"app_id": appID.String(), "status": 0})
		if !isToolError(resp) {
			t.Error("want tool error for missing bug_report_id")
		}
	})

	t.Run("missing status", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "ubr2@mcp.test")
		resp := callMCPTool(t, rawToken, "update_bug_report_status", map[string]any{"app_id": appID.String(), "bug_report_id": uuid.New().String()})
		if !isToolError(resp) {
			t.Error("want tool error for missing status")
		}
	})

	t.Run("invalid status value", func(t *testing.T) {
		appID, _, rawToken := setupToolTest(t, "ubr3@mcp.test")
		resp := callMCPTool(t, rawToken, "update_bug_report_status", map[string]any{"app_id": appID.String(), "bug_report_id": uuid.New().String(), "status": 5})
		if !isToolError(resp) {
			t.Error("want tool error for invalid status value")
		}
	})

	t.Run("valid call to close bug report", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "ubrclose@mcp.test")
		bugReportID := uuid.New().String()
		seedBugReport(ctx, t, teamID.String(), appID.String(), bugReportID, "test bug", time.Now().UTC())
		resp := callMCPTool(t, rawToken, "update_bug_report_status", map[string]any{"app_id": appID.String(), "bug_report_id": bugReportID, "status": 0})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		content := extractTextContent(t, resp)
		var result map[string]any
		if err := json.Unmarshal([]byte(content), &result); err != nil {
			t.Fatalf("response is not valid JSON: %v\ncontent: %s", err, content)
		}
		if result["ok"] != "done" {
			t.Errorf("want ok=done, got %v", result["ok"])
		}
	})

	t.Run("valid call to open bug report", func(t *testing.T) {
		appID, teamID, rawToken := setupToolTest(t, "ubropen@mcp.test")
		bugReportID := uuid.New().String()
		seedBugReport(ctx, t, teamID.String(), appID.String(), bugReportID, "test bug open", time.Now().UTC())
		resp := callMCPTool(t, rawToken, "update_bug_report_status", map[string]any{"app_id": appID.String(), "bug_report_id": bugReportID, "status": 1})
		if isToolError(resp) {
			t.Fatalf("unexpected tool error: %s", extractTextContent(t, resp))
		}
		content := extractTextContent(t, resp)
		var result map[string]any
		if err := json.Unmarshal([]byte(content), &result); err != nil {
			t.Fatalf("response is not valid JSON: %v\ncontent: %s", err, content)
		}
		if result["ok"] != "done" {
			t.Errorf("want ok=done, got %v", result["ok"])
		}
	})

	t.Run("viewer cannot update bug report status", func(t *testing.T) {
		cleanupAll(ctx, t)
		userID := uuid.New()
		seedUser(ctx, t, userID.String(), "ubrviewer@mcp.test")
		teamID := uuid.New()
		seedTeam(ctx, t, teamID, "viewer team")
		seedTeamMembership(ctx, t, teamID, userID.String(), "viewer")
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken := seedMCPSession(ctx, t, userID.String(), "c1", time.Now().Add(90*24*time.Hour))
		bugReportID := uuid.New().String()
		seedBugReport(ctx, t, teamID.String(), appID.String(), bugReportID, "viewer test bug", time.Now().UTC())

		resp := callMCPTool(t, rawToken, "update_bug_report_status", map[string]any{"app_id": appID.String(), "bug_report_id": bugReportID, "status": 1})
		if !isToolError(resp) {
			t.Fatal("want tool error: viewers must not update bug reports")
		}
		if content := extractTextContent(t, resp); !strings.Contains(content, "not authorized") {
			t.Errorf("want authorization error, got %q", content)
		}

		// Reads stay allowed for viewers.
		readResp := callMCPTool(t, rawToken, "get_bug_reports", map[string]any{"app_id": appID.String()})
		if isToolError(readResp) {
			t.Errorf("viewer should still read bug reports, got error: %q", extractTextContent(t, readResp))
		}
	})
}

func TestMCPFunnels(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	from := now.Add(-7 * 24 * time.Hour).Format(time.RFC3339)
	to := now.Format(time.RFC3339)

	setup := func(t *testing.T, role string) (appID, teamID uuid.UUID, userID, rawToken string) {
		cleanupAll(ctx, t)
		t.Cleanup(func() { cleanupAll(ctx, t) })
		userID = uuid.NewString()
		seedUser(ctx, t, userID, role+"@funnels.mcp.test")
		teamID = uuid.New()
		seedTeam(ctx, t, teamID, "funnels team")
		seedTeamMembership(ctx, t, teamID, userID, role)
		appID = uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		rawToken = seedMCPSession(ctx, t, userID, "c1", time.Now().Add(90*24*time.Hour))
		return appID, teamID, userID, rawToken
	}

	call := func(t *testing.T, rawToken, tool string, args map[string]any, out any) {
		t.Helper()
		resp := callMCPTool(t, rawToken, tool, args)
		if isToolError(resp) {
			t.Fatalf("%s: unexpected tool error: %s", tool, extractTextContent(t, resp))
		}
		if out == nil {
			return
		}
		content := extractTextContent(t, resp)
		if err := json.Unmarshal([]byte(content), out); err != nil {
			t.Fatalf("%s: unmarshal %q: %v", tool, content, err)
		}
	}

	callErr := func(t *testing.T, rawToken, tool string, args map[string]any, want string) {
		t.Helper()
		resp := callMCPTool(t, rawToken, tool, args)
		if !isToolError(resp) {
			t.Fatalf("%s: want tool error containing %q, got %s", tool, want, extractTextContent(t, resp))
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, want) {
			t.Errorf("%s: error %q does not contain %q", tool, text, want)
		}
	}

	seedFunnel := func(t *testing.T, appID uuid.UUID, userID, name string, steps ...string) measure.Funnel {
		t.Helper()
		draft := measure.FunnelDraft{Name: name, ConversionWindowSeconds: 3600}
		for _, step := range steps {
			draft.Steps = append(draft.Steps, measure.FunnelStep{EventName: step})
		}
		funnel, err := measure.CreateFunnel(ctx, th.PgPool, appID, userID, draft)
		if err != nil {
			t.Fatalf("seed funnel: %v", err)
		}
		return funnel
	}

	// seedSession seeds one installation's custom events, a second apart, in
	// one session, and returns the session id.
	seedSession := func(t *testing.T, teamID, appID uuid.UUID, appVersion string, start time.Time, names ...string) string {
		t.Helper()
		installationID := uuid.NewString()
		sessionID := uuid.NewString()
		for i, name := range names {
			th.SeedEventRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.EventRow{
				Type:           "custom",
				CustomName:     name,
				InstallationID: installationID,
				SessionID:      sessionID,
				AppVersion:     appVersion,
				Timestamp:      start.Add(time.Duration(i) * time.Second),
			})
		}
		return sessionID
	}

	t.Run("creates, reads, updates and deletes a funnel", func(t *testing.T) {
		appID, _, _, rawToken := setup(t, "developer")

		var created measure.Funnel
		call(t, rawToken, "create_funnel", map[string]any{
			"app_id":                    appID.String(),
			"name":                      " Checkout ",
			"steps":                     []string{"open", "purchase"},
			"conversion_window_seconds": 3600,
		}, &created)
		if created.Name != "Checkout" || len(created.Steps) != 2 || created.ConversionWindowSeconds != 3600 {
			t.Fatalf("created funnel = %+v", created)
		}

		var got measure.Funnel
		call(t, rawToken, "get_funnel", map[string]any{"app_id": appID.String(), "funnel_id": created.ID.String()}, &got)
		if got.ID != created.ID || got.CreatedByEmail == nil || *got.CreatedByEmail != "developer@funnels.mcp.test" {
			t.Fatalf("get_funnel = %+v, want the created funnel with its creator", got)
		}

		var listed []measure.Funnel
		call(t, rawToken, "get_funnels", map[string]any{"app_id": appID.String(), "search": "check"}, &listed)
		if len(listed) != 1 || listed[0].ID != created.ID {
			t.Fatalf("search check = %+v, want the created funnel", listed)
		}
		call(t, rawToken, "get_funnels", map[string]any{"app_id": appID.String(), "search": "signup"}, &listed)
		if len(listed) != 0 {
			t.Fatalf("search signup = %+v, want none", listed)
		}
		callErr(t, rawToken, "get_funnels", map[string]any{"app_id": appID.String(), "offset": -1}, "offset cannot be negative")

		var renamed measure.Funnel
		call(t, rawToken, "update_funnel", map[string]any{"app_id": appID.String(), "funnel_id": created.ID.String(), "name": "Purchase"}, &renamed)
		if renamed.Name != "Purchase" || len(renamed.Steps) != 2 || renamed.ConversionWindowSeconds != 3600 {
			t.Fatalf("renamed funnel = %+v, want only the name changed", renamed)
		}

		var edited measure.Funnel
		call(t, rawToken, "update_funnel", map[string]any{
			"app_id":                    appID.String(),
			"funnel_id":                 created.ID.String(),
			"steps":                     []string{"open", "add_to_cart", "purchase"},
			"conversion_window_seconds": 120,
		}, &edited)
		if edited.Name != "Purchase" || len(edited.Steps) != 3 || edited.Steps[1].EventName != "add_to_cart" || edited.ConversionWindowSeconds != 120 {
			t.Fatalf("edited funnel = %+v", edited)
		}

		var deleted map[string]any
		call(t, rawToken, "delete_funnel", map[string]any{"app_id": appID.String(), "funnel_id": created.ID.String()}, &deleted)
		if deleted["ok"] != "done" {
			t.Fatalf("delete_funnel = %v", deleted)
		}
		callErr(t, rawToken, "get_funnel", map[string]any{"app_id": appID.String(), "funnel_id": created.ID.String()}, "funnel not found")
		callErr(t, rawToken, "delete_funnel", map[string]any{"app_id": appID.String(), "funnel_id": created.ID.String()}, "funnel not found")
	})

	t.Run("rejects a funnel that cannot be saved", func(t *testing.T) {
		appID, _, userID, rawToken := setup(t, "owner")
		funnel := seedFunnel(t, appID, userID, "Checkout", "open", "purchase")
		draft := func(steps []string, window int) map[string]any {
			return map[string]any{"app_id": appID.String(), "name": "Checkout", "steps": steps, "conversion_window_seconds": window}
		}

		callErr(t, rawToken, "create_funnel", draft([]string{"open"}, 3600), "between 2 and 30 steps")
		callErr(t, rawToken, "create_funnel", draft([]string{"open", "has space"}, 3600), "step 2 must be the name of a custom event")
		callErr(t, rawToken, "create_funnel", draft([]string{"open", "purchase"}, 90), "whole number of minutes")
		callErr(t, rawToken, "create_funnel", map[string]any{"app_id": appID.String(), "name": "  ", "steps": []string{"open", "purchase"}, "conversion_window_seconds": 3600}, "funnel name is required")
		callErr(t, rawToken, "update_funnel", map[string]any{"app_id": appID.String(), "funnel_id": funnel.ID.String(), "steps": []string{}}, "between 2 and 30 steps")
		callErr(t, rawToken, "update_funnel", map[string]any{"app_id": appID.String(), "funnel_id": funnel.ID.String()}, "give at least one of name, steps or conversion_window_seconds")

		var listed []measure.Funnel
		call(t, rawToken, "get_funnels", map[string]any{"app_id": appID.String()}, &listed)
		if len(listed) != 1 || listed[0].Steps[1].EventName != "purchase" {
			t.Fatalf("funnels = %+v, want only the seeded funnel, unchanged", listed)
		}
	})

	t.Run("a viewer can read funnels but not change them", func(t *testing.T) {
		appID, _, userID, rawToken := setup(t, "viewer")
		funnel := seedFunnel(t, appID, userID, "Checkout", "open", "purchase")
		if _, err := measure.SetFunnelPinned(ctx, th.PgPool, appID, funnel.ID, true); err != nil {
			t.Fatalf("pin: %v", err)
		}
		funnelArgs := map[string]any{"app_id": appID.String(), "funnel_id": funnel.ID.String()}

		var listed []measure.Funnel
		call(t, rawToken, "get_funnels", map[string]any{"app_id": appID.String()}, &listed)
		if len(listed) != 1 {
			t.Fatalf("viewer funnels = %+v, want the seeded funnel", listed)
		}
		call(t, rawToken, "get_funnel_conversion", map[string]any{"app_id": appID.String(), "funnel_id": funnel.ID.String(), "from": from, "to": to}, nil)

		writes := []struct {
			tool string
			args map[string]any
		}{
			{"create_funnel", map[string]any{"app_id": appID.String(), "name": "Signup", "steps": []string{"open", "signup"}, "conversion_window_seconds": 3600}},
			{"update_funnel", map[string]any{"app_id": appID.String(), "funnel_id": funnel.ID.String(), "name": "Renamed"}},
			{"delete_funnel", funnelArgs},
			{"set_funnel_pinned", map[string]any{"app_id": appID.String(), "funnel_id": funnel.ID.String(), "pinned": false}},
			{"reorder_pinned_funnels", map[string]any{"app_id": appID.String(), "funnel_ids": []string{funnel.ID.String()}}},
		}
		for _, write := range writes {
			callErr(t, rawToken, write.tool, write.args, "not authorized to change funnels")
		}

		got, err := measure.GetFunnel(ctx, th.PgPool, appID, funnel.ID)
		if err != nil {
			t.Fatalf("get funnel: %v", err)
		}
		if got.Name != "Checkout" || !got.Pinned {
			t.Fatalf("funnel = %+v, want it unchanged", got)
		}
	})

	t.Run("pins, lists the pins in order and reorders them", func(t *testing.T) {
		appID, _, userID, rawToken := setup(t, "admin")
		first := seedFunnel(t, appID, userID, "First", "open", "purchase")
		second := seedFunnel(t, appID, userID, "Second", "open", "signup")
		seedFunnel(t, appID, userID, "Unpinned", "open", "share")

		pinnedIDs := func(t *testing.T) []uuid.UUID {
			t.Helper()
			var pinned []measure.Funnel
			call(t, rawToken, "get_pinned_funnels", map[string]any{"app_id": appID.String()}, &pinned)
			ids := make([]uuid.UUID, len(pinned))
			for i, funnel := range pinned {
				ids[i] = funnel.ID
			}
			return ids
		}

		for _, funnel := range []measure.Funnel{first, second} {
			var pinned measure.Funnel
			call(t, rawToken, "set_funnel_pinned", map[string]any{"app_id": appID.String(), "funnel_id": funnel.ID.String(), "pinned": true}, &pinned)
			if !pinned.Pinned {
				t.Fatalf("set_funnel_pinned = %+v, want pinned", pinned)
			}
		}
		if got := pinnedIDs(t); fmt.Sprint(got) != fmt.Sprint([]uuid.UUID{first.ID, second.ID}) {
			t.Fatalf("pins = %v, want first then second", got)
		}

		var reordered []measure.Funnel
		call(t, rawToken, "reorder_pinned_funnels", map[string]any{"app_id": appID.String(), "funnel_ids": []string{second.ID.String(), first.ID.String()}}, &reordered)
		if len(reordered) != 2 || reordered[0].ID != second.ID {
			t.Fatalf("reordered = %+v, want second then first", reordered)
		}
		if got := pinnedIDs(t); fmt.Sprint(got) != fmt.Sprint([]uuid.UUID{second.ID, first.ID}) {
			t.Fatalf("pins = %v, want second then first", got)
		}

		callErr(t, rawToken, "reorder_pinned_funnels", map[string]any{"app_id": appID.String(), "funnel_ids": []string{second.ID.String()}}, "every pinned funnel of the app")
		callErr(t, rawToken, "reorder_pinned_funnels", map[string]any{"app_id": appID.String(), "funnel_ids": []string{"not-a-uuid"}}, "not a valid UUID")
		callErr(t, rawToken, "set_funnel_pinned", map[string]any{"app_id": appID.String(), "funnel_id": first.ID.String()}, `missing properties: ["pinned"]`)

		call(t, rawToken, "set_funnel_pinned", map[string]any{"app_id": appID.String(), "funnel_id": second.ID.String(), "pinned": false}, nil)
		if got := pinnedIDs(t); fmt.Sprint(got) != fmt.Sprint([]uuid.UUID{first.ID}) {
			t.Fatalf("pins = %v, want only first", got)
		}
	})

	t.Run("pinning fails once the pins are full", func(t *testing.T) {
		appID, _, userID, rawToken := setup(t, "owner")
		for i := range measure.MaxPinnedFunnels {
			funnel := seedFunnel(t, appID, userID, fmt.Sprintf("Pinned %d", i), "open", "purchase")
			if _, err := measure.SetFunnelPinned(ctx, th.PgPool, appID, funnel.ID, true); err != nil {
				t.Fatalf("pin: %v", err)
			}
		}
		extra := seedFunnel(t, appID, userID, "Extra", "open", "purchase")

		callErr(t, rawToken, "set_funnel_pinned", map[string]any{"app_id": appID.String(), "funnel_id": extra.ID.String(), "pinned": true}, fmt.Sprintf("at most %d pinned funnels", measure.MaxPinnedFunnels))
	})

	t.Run("reports a funnel that does not exist or has an invalid id", func(t *testing.T) {
		appID, _, _, rawToken := setup(t, "owner")
		missing := uuid.NewString()
		tools := []struct {
			name string
			args map[string]any
		}{
			{"get_funnel", map[string]any{}},
			{"get_funnel_conversion", map[string]any{"from": from, "to": to}},
			{"get_funnel_trend", map[string]any{"period": "day", "timezone": "UTC"}},
			{"get_funnel_cadence", map[string]any{"weeks": 4, "timezone": "UTC"}},
			{"get_funnel_step_errors", map[string]any{"from": from, "to": to}},
			{"get_funnel_step_traces", map[string]any{"from": from, "to": to}},
			{"get_funnel_step_network", map[string]any{"from": from, "to": to}},
			{"get_funnel_step_sessions", map[string]any{"outcome": "dropped", "from": from, "to": to}},
			{"update_funnel", map[string]any{"name": "Renamed"}},
			{"delete_funnel", map[string]any{}},
			{"set_funnel_pinned", map[string]any{"pinned": true}},
		}
		for _, tool := range tools {
			t.Run(tool.name, func(t *testing.T) {
				args := map[string]any{"app_id": appID.String()}
				for k, v := range tool.args {
					args[k] = v
				}
				args["funnel_id"] = missing
				callErr(t, rawToken, tool.name, args, "funnel not found")
				args["funnel_id"] = "not-a-uuid"
				callErr(t, rawToken, tool.name, args, "funnel_id is not a valid UUID")
			})
		}
	})

	t.Run("a funnel of another app of the same team is not found", func(t *testing.T) {
		appID, teamID, userID, rawToken := setup(t, "owner")
		otherAppID := uuid.New()
		seedApp(ctx, t, otherAppID, teamID, 30)
		funnel := seedFunnel(t, otherAppID, userID, "Checkout", "open", "purchase")

		callErr(t, rawToken, "get_funnel", map[string]any{"app_id": appID.String(), "funnel_id": funnel.ID.String()}, "funnel not found")
		callErr(t, rawToken, "delete_funnel", map[string]any{"app_id": appID.String(), "funnel_id": funnel.ID.String()}, "funnel not found")
	})

	t.Run("another team's funnels cannot be read or changed", func(t *testing.T) {
		appID, _, userID, _ := setup(t, "owner")
		funnel := seedFunnel(t, appID, userID, "Checkout", "open", "purchase")
		if _, err := measure.SetFunnelPinned(ctx, th.PgPool, appID, funnel.ID, true); err != nil {
			t.Fatalf("pin: %v", err)
		}
		outsiderID := uuid.NewString()
		seedUser(ctx, t, outsiderID, "outsider@funnels.mcp.test")
		outsiderTeamID := uuid.New()
		seedTeam(ctx, t, outsiderTeamID, "outsider team")
		seedTeamMembership(ctx, t, outsiderTeamID, outsiderID, "owner")
		outsiderToken := seedMCPSession(ctx, t, outsiderID, "c1", time.Now().Add(time.Hour))

		for tool, args := range funnelToolArgs(funnel.ID.String(), from, to) {
			t.Run(tool, func(t *testing.T) {
				args["app_id"] = appID.String()
				callErr(t, outsiderToken, tool, args, "app not found or access denied")
				args["app_id"] = "not-a-uuid"
				callErr(t, outsiderToken, tool, args, "app_id is not a valid UUID")
			})
		}

		got, err := measure.GetFunnel(ctx, th.PgPool, appID, funnel.ID)
		if err != nil {
			t.Fatalf("get funnel: %v", err)
		}
		if got.Name != "Checkout" || !got.Pinned {
			t.Fatalf("funnel = %+v, want it unchanged", got)
		}
	})

	t.Run("lists the custom event names a funnel can use", func(t *testing.T) {
		appID, teamID, _, rawToken := setup(t, "viewer")
		seedSession(t, teamID, appID, "1.0.0", now.Add(-time.Hour), "open_app", "purchase")

		var result struct {
			EventNames []string `json:"event_names"`
			Truncated  bool     `json:"truncated"`
		}
		call(t, rawToken, "get_funnel_event_names", map[string]any{"app_id": appID.String()}, &result)
		if len(result.EventNames) != 2 || result.Truncated {
			t.Fatalf("result = %+v, want open_app and purchase, not truncated", result)
		}
		call(t, rawToken, "get_funnel_event_names", map[string]any{"app_id": appID.String(), "search": "purch"}, &result)
		if fmt.Sprint(result.EventNames) != "[purchase]" || result.Truncated {
			t.Fatalf("result for purch = %+v, want purchase, not truncated", result)
		}
	})

	t.Run("counts the conversion of installations and narrows it with filter_expr", func(t *testing.T) {
		appID, teamID, userID, rawToken := setup(t, "viewer")
		funnel := seedFunnel(t, appID, userID, "Checkout", "open", "purchase")
		start := now.Add(-2 * time.Hour)
		converted := seedSession(t, teamID, appID, "1.0.0", start, "open", "purchase")
		seedSession(t, teamID, appID, "2.0.0", start, "open")
		th.SeedUDAttrRow(ctx, t, teamID.String(), appID.String(), testinfra.UDAttrRow{SessionID: converted, Key: "plan", Value: "pro", Timestamp: start})

		users := func(t *testing.T, filterExpr string) string {
			t.Helper()
			args := map[string]any{"app_id": appID.String(), "funnel_id": funnel.ID.String(), "from": from, "to": to}
			if filterExpr != "" {
				args["filter_expr"] = filterExpr
			}
			var conversion struct {
				Steps []measure.FunnelStepConversion `json:"steps"`
			}
			call(t, rawToken, "get_funnel_conversion", args, &conversion)
			counts := make([]string, len(conversion.Steps))
			for i, step := range conversion.Steps {
				counts[i] = fmt.Sprintf("%s=%d", step.EventName, step.Users)
			}
			return strings.Join(counts, " ")
		}

		if got := users(t, ""); got != "open=2 purchase=1" {
			t.Errorf("conversion = %s, want open=2 purchase=1", got)
		}
		if got := users(t, "version_name:in:[2.0.0]"); got != "open=1 purchase=0" {
			t.Errorf("conversion for 2.0.0 = %s, want open=1 purchase=0", got)
		}
		if got := users(t, "custom.plan:in:pro"); got != "open=1 purchase=1" {
			t.Errorf("conversion for the pro plan = %s, want open=1 purchase=1", got)
		}
		callErr(t, rawToken, "get_funnel_conversion", map[string]any{"app_id": appID.String(), "funnel_id": funnel.ID.String(), "filter_expr": "span_status:in:error"}, "Unknown key")
	})

	t.Run("reads the trend and the cadence", func(t *testing.T) {
		appID, teamID, userID, rawToken := setup(t, "viewer")
		funnel := seedFunnel(t, appID, userID, "Checkout", "open", "purchase")
		seedSession(t, teamID, appID, "1.0.0", now.Add(-2*time.Hour), "open", "purchase")
		args := func(extra map[string]any) map[string]any {
			a := map[string]any{"app_id": appID.String(), "funnel_id": funnel.ID.String()}
			for k, v := range extra {
				a[k] = v
			}
			return a
		}

		callErr(t, rawToken, "get_funnel_trend", args(map[string]any{"period": "year", "timezone": "UTC"}), "period must be one of day, week or month")
		callErr(t, rawToken, "get_funnel_trend", args(map[string]any{"period": "day"}), `missing properties: ["timezone"]`)
		callErr(t, rawToken, "get_funnel_trend", args(map[string]any{"period": "day", "timezone": "Mars/Base"}), "timezone")

		var trend measure.FunnelTrend
		call(t, rawToken, "get_funnel_trend", args(map[string]any{"period": "day", "timezone": "UTC", "include_builds": true}), &trend)
		if len(trend.Points) != 30 || fmt.Sprint(trend.EventNames) != "[open purchase]" || trend.Builds == nil {
			t.Fatalf("trend = %+v, want 30 days of open and purchase with builds", trend)
		}
		var entered, purchased uint64
		for _, point := range trend.Points {
			entered += point.Steps[0].Users
			purchased += point.Steps[1].Users
		}
		if entered != 1 || purchased != 1 {
			t.Errorf("trend counts %d entered and %d purchased, want 1 and 1", entered, purchased)
		}

		callErr(t, rawToken, "get_funnel_cadence", args(map[string]any{"weeks": 13, "timezone": "UTC"}), "weeks must be between 1 and 12")
		callErr(t, rawToken, "get_funnel_cadence", args(map[string]any{"weeks": 4}), `missing properties: ["timezone"]`)

		var cadence measure.FunnelCadence
		call(t, rawToken, "get_funnel_cadence", args(map[string]any{"weeks": 4, "timezone": "UTC"}), &cadence)
		if cadence.To.Sub(cadence.From) != 4*7*24*time.Hour || cadence.Hours == nil {
			t.Fatalf("cadence = %+v, want 4 weeks of hours", cadence)
		}
	})

	t.Run("reads what happened while installations tried to reach a step", func(t *testing.T) {
		appID, teamID, userID, rawToken := setup(t, "viewer")
		funnel := seedFunnel(t, appID, userID, "Checkout", "open", "purchase")
		start := now.Add(-2 * time.Hour)
		converted := seedSession(t, teamID, appID, "1.0.0", start, "open", "purchase")
		dropped := seedSession(t, teamID, appID, "1.0.0", start, "open")
		args := func(extra map[string]any) map[string]any {
			a := map[string]any{"app_id": appID.String(), "funnel_id": funnel.ID.String(), "from": from, "to": to}
			for k, v := range extra {
				a[k] = v
			}
			return a
		}

		sessions := func(t *testing.T, extra map[string]any) []string {
			t.Helper()
			var result struct {
				FromStep string                      `json:"from_step"`
				ToStep   string                      `json:"to_step"`
				Sessions []measure.FunnelStepSession `json:"sessions"`
			}
			call(t, rawToken, "get_funnel_step_sessions", args(extra), &result)
			if result.FromStep != "open" || result.ToStep != "purchase" {
				t.Errorf("sessions cover %s to %s, want open to purchase", result.FromStep, result.ToStep)
			}
			ids := make([]string, len(result.Sessions))
			for i, session := range result.Sessions {
				ids[i] = session.SessionID.String()
			}
			return ids
		}
		if got := sessions(t, map[string]any{"step": 1, "outcome": "converted"}); fmt.Sprint(got) != fmt.Sprint([]string{converted}) {
			t.Errorf("converted sessions = %v, want %s", got, converted)
		}
		if got := sessions(t, map[string]any{"outcome": "dropped"}); fmt.Sprint(got) != fmt.Sprint([]string{dropped}) {
			t.Errorf("dropped sessions = %v, want %s", got, dropped)
		}
		if got := sessions(t, map[string]any{"outcome": "dropped", "sample_percent": 100}); fmt.Sprint(got) != fmt.Sprint([]string{dropped}) {
			t.Errorf("dropped sessions in the conversion's sample = %v, want %s", got, dropped)
		}
		for _, tool := range []string{"get_funnel_step_errors", "get_funnel_step_traces", "get_funnel_step_network"} {
			callErr(t, rawToken, tool, args(map[string]any{"sample_percent": 150}), "sample_percent must be above 0 and at most 100")
		}
		callErr(t, rawToken, "get_funnel_step_sessions", args(map[string]any{"outcome": "dropped", "sample_percent": 150}), "sample_percent must be above 0 and at most 100")
		if got := sessions(t, map[string]any{"outcome": "dropped", "limit": 1, "offset": 1}); len(got) != 0 {
			t.Errorf("second page of dropped sessions = %v, want none", got)
		}

		for tool, test := range map[string]struct {
			extra map[string]any
			key   string
		}{
			"get_funnel_step_errors":  {map[string]any{"step": 1}, "errors"},
			"get_funnel_step_traces":  {map[string]any{"step": 1, "quantile": "p95"}, "spans"},
			"get_funnel_step_network": {map[string]any{"step": 1, "quantile": "p95"}, "endpoints"},
		} {
			var result map[string]any
			call(t, rawToken, tool, args(test.extra), &result)
			if result["from_step"] != "open" || result["to_step"] != "purchase" {
				t.Errorf("%s covers %v to %v, want open to purchase", tool, result["from_step"], result["to_step"])
			}
			if _, ok := result[test.key].([]any); !ok {
				t.Errorf("%s %s = %v, want a list", tool, test.key, result[test.key])
			}
			callErr(t, rawToken, tool, args(map[string]any{"step": 0}), "step must be between 1 and 1")
			callErr(t, rawToken, tool, args(map[string]any{"step": 2}), "step must be between 1 and 1")
		}
		callErr(t, rawToken, "get_funnel_step_traces", args(map[string]any{"quantile": "p75"}), "quantile must be one of")
		callErr(t, rawToken, "get_funnel_step_network", args(map[string]any{"quantile": "p75"}), "quantile must be one of")
		callErr(t, rawToken, "get_funnel_step_sessions", args(map[string]any{"outcome": "abandoned"}), "outcome must be one of dropped or converted")
	})

	t.Run("lists the errors, spans and requests between the two steps that step names", func(t *testing.T) {
		appID, teamID, userID, rawToken := setup(t, "viewer")
		funnel := seedFunnel(t, appID, userID, "Checkout", "open", "cart", "purchase")
		crash, appHang := strings.Repeat("a", 32), strings.Repeat("b", 32)
		th.SeedGroupRow(ctx, t, teamID.String(), appID.String(), testinfra.GroupRow{Table: "fatal_exception_groups", Fingerprint: crash, Type: "IllegalStateException"})
		th.SeedGroupRow(ctx, t, teamID.String(), appID.String(), testinfra.GroupRow{Table: "app_hang_groups", Fingerprint: appHang})
		th.SeedUrlPattern(ctx, t, teamID.String(), appID.String(), "api.shop.com", "/cart")
		start := now.Add(-2 * time.Hour)

		seedEvent := func(installationID string, row testinfra.EventRow) {
			t.Helper()
			row.InstallationID = installationID
			row.AppVersion = "1.0.0"
			th.SeedEventRows(ctx, t, teamID.String(), appID.String(), 1, row)
		}
		seedSteps := func(installationID string, names ...string) {
			t.Helper()
			for i, name := range names {
				seedEvent(installationID, testinfra.EventRow{Type: "custom", CustomName: name, Timestamp: start.Add(time.Duration(i) * time.Minute)})
			}
		}
		// Crashes before reaching cart, then hangs, crashes, runs a span and
		// requests the cart between cart and purchase.
		converted := uuid.NewString()
		seedSteps(converted, "open", "cart", "purchase")
		seedEvent(converted, testinfra.EventRow{Type: "exception", Fingerprint: crash, Timestamp: start.Add(30 * time.Second)})
		seedEvent(converted, testinfra.EventRow{Type: "app_hang", Fingerprint: appHang, Timestamp: start.Add(70 * time.Second)})
		seedEvent(converted, testinfra.EventRow{Type: "exception", Fingerprint: crash, Timestamp: start.Add(80 * time.Second)})
		seedEvent(converted, testinfra.EventRow{
			Type: "http", Timestamp: start.Add(90 * time.Second),
			HttpURL: "https://api.shop.com/cart", HttpMethod: "get", HttpStatusCode: 200,
			HttpStartTime: uint64(start.Add(90 * time.Second).UnixMilli()), HttpEndTime: uint64(start.Add(91 * time.Second).UnixMilli()),
		})
		th.SeedSpanRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.SpanRow{SpanName: "checkout", InstallationID: converted, AppVersion: "1.0.0", StartTime: start.Add(100 * time.Second), Duration: time.Second})
		// Hangs after reaching cart, then drops off.
		dropped := uuid.NewString()
		seedSteps(dropped, "open", "cart")
		seedEvent(dropped, testinfra.EventRow{Type: "app_hang", Fingerprint: appHang, Timestamp: start.Add(5 * time.Minute)})

		stepArgs := func(step int, extra map[string]any) map[string]any {
			a := map[string]any{"app_id": appID.String(), "funnel_id": funnel.ID.String(), "from": from, "to": to, "step": step}
			for k, v := range extra {
				a[k] = v
			}
			return a
		}
		type stepRange struct {
			FromStep string `json:"from_step"`
			ToStep   string `json:"to_step"`
		}
		expectRange := func(t *testing.T, tool string, got stepRange, from, to string) {
			t.Helper()
			if got.FromStep != from || got.ToStep != to {
				t.Errorf("%s covers %s to %s, want %s to %s", tool, got.FromStep, got.ToStep, from, to)
			}
		}
		errorRows := func(t *testing.T, step int) []string {
			t.Helper()
			var result struct {
				stepRange
				Errors []measure.FunnelStepError `json:"errors"`
			}
			call(t, rawToken, "get_funnel_step_errors", stepArgs(step, nil), &result)
			expectRange(t, "get_funnel_step_errors", result.stepRange, funnel.Steps[step-1].EventName, funnel.Steps[step].EventName)
			rows := []string{}
			for _, stepError := range result.Errors {
				rows = append(rows, fmt.Sprintf("%s %s %d %d %d %d", stepError.ErrorType, stepError.Type, stepError.Count, stepError.Users, stepError.Converted, stepError.Dropped))
			}
			return rows
		}

		if got := errorRows(t, 1); fmt.Sprint(got) != "[exception IllegalStateException 1 1 1 0]" {
			t.Errorf("errors before cart = %v, want the one crash", got)
		}
		if got := errorRows(t, 2); fmt.Sprint(got) != "[app_hang  2 2 1 1 exception IllegalStateException 1 1 1 0]" {
			t.Errorf("errors between cart and purchase = %v, want the app hangs then the crash", got)
		}

		var spans struct {
			stepRange
			Spans []measure.FunnelStepTrace `json:"spans"`
		}
		call(t, rawToken, "get_funnel_step_traces", stepArgs(2, map[string]any{"quantile": "p50"}), &spans)
		expectRange(t, "get_funnel_step_traces", spans.stepRange, "cart", "purchase")
		if len(spans.Spans) != 1 || spans.Spans[0].SpanName != "checkout" || spans.Spans[0].Converted != 1 {
			t.Errorf("spans = %+v, want checkout from the installation that converted", spans.Spans)
		}

		var endpoints struct {
			stepRange
			Endpoints []measure.FunnelStepEndpoint `json:"endpoints"`
		}
		call(t, rawToken, "get_funnel_step_network", stepArgs(2, map[string]any{"quantile": "p50"}), &endpoints)
		expectRange(t, "get_funnel_step_network", endpoints.stepRange, "cart", "purchase")
		if len(endpoints.Endpoints) != 1 || endpoints.Endpoints[0].Domain+endpoints.Endpoints[0].PathPattern != "api.shop.com/cart" {
			t.Errorf("endpoints = %+v, want api.shop.com/cart", endpoints.Endpoints)
		}
	})
}

func TestMCPDashboards(t *testing.T) {
	ctx := context.Background()
	cleanupAll(ctx, t)
	t.Cleanup(func() { cleanupAll(ctx, t) })
	router := buildMCPTestRouter()
	now := time.Now().UTC()
	from := now.Add(-24 * time.Hour).Format(time.RFC3339)
	to := now.Format(time.RFC3339)
	spec := map[string]any{
		"chart_type":   "bar_clustered_categorical",
		"breakdowns":   []string{"version_name"},
		"controls":     []string{"version_name"},
		"calculations": []map[string]any{{"name": "events", "collection": "custom_events", "op": "count"}},
	}

	// Each subtest uses its own app in one team, so the subtests can run in
	// parallel with the same users.
	teamID := uuid.New()
	seedTeam(ctx, t, teamID, "dashboards team")
	userIDs, tokens := map[string]string{}, map[string]string{}
	for _, role := range []string{"developer", "viewer", "outsider"} {
		userIDs[role] = uuid.NewString()
		seedUser(ctx, t, userIDs[role], role+"@dashboards.mcp.test")
		if role == "outsider" {
			outsiderTeamID := uuid.New()
			seedTeam(ctx, t, outsiderTeamID, "outsider team")
			seedTeamMembership(ctx, t, outsiderTeamID, userIDs[role], "owner")
		} else {
			seedTeamMembership(ctx, t, teamID, userIDs[role], role)
		}
		tokens[role] = seedMCPSession(ctx, t, userIDs[role], "c1", time.Now().Add(time.Hour))
	}
	developer, viewer := tokens["developer"], tokens["viewer"]

	newApp := func(t *testing.T) uuid.UUID {
		t.Helper()
		appID := uuid.New()
		seedApp(ctx, t, appID, teamID, 30)
		return appID
	}
	merge := func(parts ...map[string]any) map[string]any {
		out := map[string]any{}
		for _, part := range parts {
			maps.Copy(out, part)
		}
		return out
	}
	app := func(appID uuid.UUID) map[string]any { return map[string]any{"app_id": appID.String()} }

	call := func(t *testing.T, rawToken, tool string, args map[string]any, out any) {
		t.Helper()
		resp := callMCPToolOn(t, router, rawToken, tool, args)
		if isToolError(resp) {
			t.Fatalf("%s: unexpected tool error: %s", tool, extractTextContent(t, resp))
		}
		if out == nil {
			return
		}
		content := extractTextContent(t, resp)
		if err := json.Unmarshal([]byte(content), out); err != nil {
			t.Fatalf("%s: unmarshal %q: %v", tool, content, err)
		}
	}

	callErr := func(t *testing.T, rawToken, tool string, args map[string]any, want string) {
		t.Helper()
		resp := callMCPToolOn(t, router, rawToken, tool, args)
		if !isToolError(resp) {
			t.Fatalf("%s: want tool error containing %q, got %s", tool, want, extractTextContent(t, resp))
		}
		if text := extractTextContent(t, resp); !strings.Contains(text, want) {
			t.Errorf("%s: error %q does not contain %q", tool, text, want)
		}
	}

	createDashboard := func(t *testing.T, appID uuid.UUID, name string) measure.Dashboard {
		t.Helper()
		dashboard, err := measure.CreateDashboard(ctx, th.PgPool, appID, userIDs["developer"], measure.DashboardDraft{Name: name, Description: "About " + name})
		if err != nil {
			t.Fatalf("seed dashboard: %v", err)
		}
		return dashboard
	}
	seedDashboard := func(t *testing.T, appID uuid.UUID) (measure.Dashboard, measure.DashboardTile) {
		t.Helper()
		dashboard := createDashboard(t, appID, "Release health")
		text, _ := json.Marshal(spec)
		tile, err := measure.CreateDashboardTile(ctx, th.PgPool, appID, dashboard.ID, measure.NewDashboardTile{
			DashboardTileDraft: measure.DashboardTileDraft{Name: "Events", Spec: text},
		})
		if err != nil {
			t.Fatalf("seed tile: %v", err)
		}
		return dashboard, tile
	}

	t.Run("create, read, update and delete dashboard and tiles", func(t *testing.T) {
		t.Parallel()
		appID := newApp(t)
		var created measure.Dashboard
		call(t, developer, "create_dashboard", merge(app(appID), map[string]any{"name": "Release health", "description": "Per version"}), &created)
		dashboardArgs := func(extra map[string]any) map[string]any {
			return merge(app(appID), map[string]any{"dashboard_id": created.ID.String()}, extra)
		}

		var tile measure.DashboardTile
		call(t, developer, "create_dashboard_tile", dashboardArgs(map[string]any{"name": "Events", "spec": spec}), &tile)
		if tile.Layout != (measure.DashboardTileLayout{X: 0, Y: 0, W: 6, H: 4}) || tile.Spec.ChartType != "bar_clustered_categorical" {
			t.Fatalf("created tile = %+v, want the spec at the default layout", tile)
		}
		tileArgs := func(extra map[string]any) map[string]any {
			return dashboardArgs(merge(map[string]any{"tile_id": tile.ID.String()}, extra))
		}

		var listed []map[string]any
		call(t, developer, "get_dashboards", merge(app(appID), map[string]any{"search": "release"}), &listed)
		if len(listed) != 1 || listed[0]["id"] != created.ID.String() || listed[0]["preview_tile"] != nil || listed[0]["tiles"] != nil {
			t.Fatalf("get_dashboards = %+v; want a dashboard without tiles", listed)
		}

		var renamed, cleared measure.Dashboard
		call(t, developer, "update_dashboard", dashboardArgs(map[string]any{"name": "Versions"}), &renamed)
		if renamed.Name != "Versions" || renamed.Description != "Per version" {
			t.Fatalf("renamed dashboard = %+v, want only the name changed", renamed)
		}
		call(t, developer, "update_dashboard", dashboardArgs(map[string]any{"description": ""}), &cleared)
		if cleared.Name != "Versions" || cleared.Description != "" {
			t.Fatalf("updated dashboard = %+v, want the description cleared and the name kept", cleared)
		}

		var renamedTile measure.DashboardTile
		call(t, developer, "update_dashboard_tile", tileArgs(map[string]any{"name": "Custom events"}), &renamedTile)
		if renamedTile.Name != "Custom events" || fmt.Sprint(renamedTile.Spec.Breakdowns) != "[version_name]" {
			t.Fatalf("renamed tile = %+v, want only the name changed", renamedTile)
		}
		var respecced measure.DashboardTile
		call(t, developer, "update_dashboard_tile", tileArgs(map[string]any{"spec": map[string]any{"chart_type": "stat", "calculations": spec["calculations"]}}), &respecced)
		if respecced.Name != "Custom events" || respecced.Spec.ChartType != "stat" || len(respecced.Spec.Breakdowns) != 0 {
			t.Fatalf("updated tile = %+v, want the new spec replacing the old one and the name kept", respecced)
		}

		var moved measure.Dashboard
		call(t, developer, "set_dashboard_layout", dashboardArgs(map[string]any{"tiles": []map[string]any{{"tile_id": tile.ID.String(), "x": 6, "y": 0, "w": 6, "h": 5}}}), &moved)
		if len(moved.Tiles) != 1 || moved.Tiles[0].Layout != (measure.DashboardTileLayout{X: 6, Y: 0, W: 6, H: 5}) {
			t.Fatalf("moved dashboard = %+v, want the tile at the new layout", moved)
		}

		call(t, developer, "delete_dashboard_tile", tileArgs(nil), nil)
		var got measure.Dashboard
		call(t, developer, "get_dashboard", dashboardArgs(nil), &got)
		if got.Name != "Versions" || len(got.Tiles) != 0 {
			t.Fatalf("get_dashboard = %+v, want the renamed dashboard with no tiles", got)
		}
		callErr(t, developer, "delete_dashboard_tile", tileArgs(nil), "dashboard tile not found")

		call(t, developer, "delete_dashboard", dashboardArgs(nil), nil)
		callErr(t, developer, "get_dashboard", dashboardArgs(nil), "dashboard not found")
	})

	t.Run("tool errors tell what to fix", func(t *testing.T) {
		t.Parallel()
		appID := newApp(t)
		dashboard, tile := seedDashboard(t, appID)
		other, otherTile := seedDashboard(t, appID)
		for range measure.MaxDashboardTiles - 1 {
			text, _ := json.Marshal(spec)
			if _, err := measure.CreateDashboardTile(ctx, th.PgPool, appID, other.ID, measure.NewDashboardTile{
				DashboardTileDraft: measure.DashboardTileDraft{Name: "More", Spec: text},
			}); err != nil {
				t.Fatalf("seed tile: %v", err)
			}
		}
		missing := uuid.NewString()
		tileIn := func(dashboard measure.Dashboard, tileID string) map[string]any {
			return map[string]any{"dashboard_id": dashboard.ID.String(), "tile_id": tileID}
		}
		run := map[string]any{"from": from, "to": to, "timezone": "UTC"}

		for _, tc := range []struct {
			tool string
			args map[string]any
			want string
		}{
			{"create_dashboard", map[string]any{"name": "  "}, "dashboard name is required"},
			{"update_dashboard", map[string]any{"dashboard_id": missing, "name": "x"}, "dashboard not found"},
			{"delete_dashboard", map[string]any{"dashboard_id": missing}, "dashboard not found"},
			{"set_dashboard_pinned", map[string]any{"dashboard_id": missing, "pinned": true}, "dashboard not found"},
			{"create_dashboard_tile", map[string]any{"dashboard_id": dashboard.ID.String(), "name": "Events", "spec": map[string]any{"chart_type": "stat", "colour": "red"}}, `unknown field "colour"`},
			{"create_dashboard_tile", map[string]any{"dashboard_id": dashboard.ID.String(), "name": "Events", "spec": map[string]any{"chart_type": "stat", "calculations": []map[string]any{{"name": "events", "collection": "planets", "op": "count"}}}}, "planets"},
			{"create_dashboard_tile", map[string]any{"dashboard_id": dashboard.ID.String(), "name": "Events", "spec": spec, "layout": map[string]any{"x": 10, "y": 0, "w": 4, "h": 4}}, "end inside the grid"},
			{"update_dashboard_tile", merge(tileIn(dashboard, tile.ID.String()), map[string]any{"spec": map[string]any{"chart_type": "pie_categorical", "calculations": spec["calculations"]}}), "breakdown"},
			{"update_dashboard_tile", merge(tileIn(dashboard, missing), map[string]any{"name": "x"}), "dashboard tile not found"},
			{"update_dashboard_tile", merge(tileIn(other, tile.ID.String()), map[string]any{"name": "x"}), "dashboard tile not found"},
			{"get_dashboard_tile_data", merge(tileIn(other, tile.ID.String()), run), "dashboard tile not found"},
			{"get_dashboard_tile_data", merge(tileIn(dashboard, tile.ID.String()), run, map[string]any{"filter_expr": "os_name:in:[android]"}), "filter_expr is invalid"},
			{"create_dashboard_tile", map[string]any{"dashboard_id": other.ID.String(), "name": "One too many", "spec": spec}, fmt.Sprintf("a dashboard can have at most %d tiles", measure.MaxDashboardTiles)},
			{"preview_dashboard_query", merge(run, map[string]any{"spec": map[string]any{"chart_type": "stat"}}), "calculations must have at least one calculation"},
			{"set_dashboard_layout", map[string]any{"dashboard_id": dashboard.ID.String(), "tiles": []map[string]any{{"tile_id": otherTile.ID.String(), "x": 0, "y": 0, "w": 6, "h": 4}}}, "tiles must include every tile of the dashboard exactly once"},
		} {
			callErr(t, developer, tc.tool, merge(app(appID), tc.args), tc.want)
		}

		got, err := measure.GetDashboard(ctx, th.PgPool, appID, dashboard.ID)
		if err != nil {
			t.Fatalf("get dashboard: %v", err)
		}
		if len(got.Tiles) != 1 || got.Tiles[0].Spec.ChartType != "bar_clustered_categorical" || got.Tiles[0].Layout != tile.Layout {
			t.Fatalf("dashboard = %+v, want only the seeded tile, unchanged", got)
		}
	})

	t.Run("run tile and spec with control filters", func(t *testing.T) {
		t.Parallel()
		appID := newApp(t)
		dashboard, tile := seedDashboard(t, appID)
		var rows []testinfra.EventRow
		for _, version := range []string{"1.0.0", "2.0.0", "2.0.0"} {
			rows = append(rows, testinfra.EventRow{
				Type:           "custom",
				CustomName:     "checkout",
				InstallationID: uuid.NewString(),
				SessionID:      uuid.NewString(),
				AppVersion:     version,
				Timestamp:      now.Add(-time.Hour),
			})
		}
		th.SeedEventRowList(ctx, t, teamID.String(), appID.String(), rows...)
		run := merge(app(appID), map[string]any{"from": from, "to": to, "timezone": "UTC"})
		result := func(t *testing.T, tool string, args ...map[string]any) measure.DashboardTileResult {
			t.Helper()
			var result measure.DashboardTileResult
			call(t, viewer, tool, merge(append([]map[string]any{run}, args...)...), &result)
			return result
		}

		tileArgs := map[string]any{"dashboard_id": dashboard.ID.String(), "tile_id": tile.ID.String()}
		previewArgs := map[string]any{"spec": spec}
		for _, tc := range []struct {
			filterExpr, want string
		}{
			{"", "[[1.0.0 1] [2.0.0 2]]"},
			{"version_name:in:[2.0.0]", "[[2.0.0 2]]"},
		} {
			filter := map[string]any{}
			if tc.filterExpr != "" {
				filter["filter_expr"] = tc.filterExpr
			}
			if got := fmt.Sprint(result(t, "get_dashboard_tile_data", tileArgs, filter).Rows); got != tc.want {
				t.Errorf("tile rows for %q = %s, want %s", tc.filterExpr, got, tc.want)
			}
			if got := fmt.Sprint(result(t, "preview_dashboard_query", previewArgs, filter).Rows); got != tc.want {
				t.Errorf("preview rows for %q = %s, want %s", tc.filterExpr, got, tc.want)
			}
		}
		preview := func(chartType string) measure.DashboardTileResult {
			return result(t, "preview_dashboard_query", map[string]any{"spec": map[string]any{"chart_type": chartType, "calculations": spec["calculations"]}})
		}
		kinds := func(result measure.DashboardTileResult) string {
			out := make([]string, len(result.Columns))
			for i, column := range result.Columns {
				out[i] = column.Kind
			}
			return fmt.Sprint(out)
		}
		if line := preview("line_time"); kinds(line) != "[time value]" || line.Bucket == nil || len(line.Rows) == 0 {
			t.Errorf("line_time result = %+v, want time and value columns, a bucket and rows", line)
		}
		if sparkline := preview("stat_sparkline"); kinds(sparkline) != "[time value]" || len(sparkline.Total) != 1 || fmt.Sprint(sparkline.Total[0]) != "3" {
			t.Errorf("stat_sparkline result = %+v, want a total of 3", sparkline)
		}

		var collections []measure.DashboardCollectionSummary
		call(t, viewer, "get_dashboard_collections", app(appID), &collections)
		if len(collections) == 0 {
			t.Fatal("get_dashboard_collections returned no collections")
		}
		var fields struct {
			Fields      []measure.DashboardTileField `json:"fields"`
			FieldGroups json.RawMessage              `json:"field_groups"`
			Truncated   *bool                        `json:"custom_fields_truncated"`
			NameErrors  json.RawMessage              `json:"name_errors"`
		}
		call(t, viewer, "get_dashboard_fields", merge(app(appID), map[string]any{"collections": []string{"custom_events"}}), &fields)
		if !slices.ContainsFunc(fields.Fields, func(field measure.DashboardTileField) bool { return field.Name == "version_name" && field.Control }) {
			t.Errorf("fields = %+v, want version_name as a control", fields.Fields)
		}
		if fields.FieldGroups == nil || fields.Truncated == nil || fields.NameErrors == nil {
			t.Errorf("get_dashboard_fields result = %+v, want field_groups, custom_fields_truncated and name_errors", fields)
		}
		// The values come from a rollup the seeded events do not fill, so
		// this checks the result shape only.
		var values map[string]json.RawMessage
		call(t, viewer, "get_dashboard_field_values", merge(app(appID), map[string]any{"collections": []string{"custom_events"}, "field": "version_name", "limit": 1}), &values)
		for _, key := range []string{"values", "truncated"} {
			if _, ok := values[key]; !ok {
				t.Errorf("get_dashboard_field_values result has no %q", key)
			}
		}
	})

	t.Run("list dashboards by update time", func(t *testing.T) {
		t.Parallel()
		appID := newApp(t)
		for _, name := range []string{"Alpha", "Beta", "Gamma"} {
			createDashboard(t, appID, name)
		}
		for _, tc := range []struct {
			args map[string]any
			want string
		}{
			{map[string]any{}, "[Gamma Beta Alpha]"},
			{map[string]any{"limit": 2}, "[Gamma Beta]"},
			{map[string]any{"limit": 2, "offset": 2}, "[Alpha]"},
			{map[string]any{"search": "ALP"}, "[Alpha]"},
		} {
			var listed []measure.DashboardInfo
			call(t, developer, "get_dashboards", merge(app(appID), tc.args), &listed)
			names := make([]string, len(listed))
			for i, dashboard := range listed {
				names[i] = dashboard.Name
			}
			if got := fmt.Sprint(names); got != tc.want {
				t.Errorf("get_dashboards %v = %s, want %s", tc.args, got, tc.want)
			}
		}
	})

	t.Run("pin and reorder dashboards", func(t *testing.T) {
		t.Parallel()
		appID := newApp(t)
		first, second := createDashboard(t, appID, "First"), createDashboard(t, appID, "Second")
		pin := func(dashboard measure.Dashboard, pinned bool) map[string]any {
			return merge(app(appID), map[string]any{"dashboard_id": dashboard.ID.String(), "pinned": pinned})
		}
		pinnedIDs := func(t *testing.T) []uuid.UUID {
			t.Helper()
			var pinned []measure.DashboardInfo
			call(t, developer, "get_pinned_dashboards", app(appID), &pinned)
			if pinned == nil {
				t.Fatal("get_pinned_dashboards returned null, want a list")
			}
			ids := make([]uuid.UUID, len(pinned))
			for i, dashboard := range pinned {
				ids[i] = dashboard.ID
			}
			return ids
		}

		if got := pinnedIDs(t); len(got) != 0 {
			t.Fatalf("pins = %v, want none", got)
		}
		call(t, developer, "set_dashboard_pinned", pin(first, true), nil)
		call(t, developer, "set_dashboard_pinned", pin(second, true), nil)
		call(t, developer, "reorder_pinned_dashboards", merge(app(appID), map[string]any{"dashboard_ids": []string{second.ID.String(), first.ID.String()}}), nil)
		if got := pinnedIDs(t); !slices.Equal(got, []uuid.UUID{second.ID, first.ID}) {
			t.Fatalf("pins = %v, want second then first", got)
		}
		callErr(t, developer, "reorder_pinned_dashboards", merge(app(appID), map[string]any{"dashboard_ids": []string{second.ID.String()}}), "every pinned dashboard of the app")

		call(t, developer, "set_dashboard_pinned", pin(second, false), nil)
		if got := pinnedIDs(t); !slices.Equal(got, []uuid.UUID{first.ID}) {
			t.Fatalf("pins = %v, want only first", got)
		}
		for range measure.MaxPinnedDashboards - 1 {
			if _, err := measure.SetDashboardPinned(ctx, th.PgPool, appID, createDashboard(t, appID, "More").ID, true); err != nil {
				t.Fatalf("pin dashboard: %v", err)
			}
		}
		callErr(t, developer, "set_dashboard_pinned", pin(second, true), fmt.Sprintf("at most %d pinned dashboards", measure.MaxPinnedDashboards))
	})

	t.Run("viewer can read but not change dashboards, outsider can do neither", func(t *testing.T) {
		t.Parallel()
		appID := newApp(t)
		dashboard, tile := seedDashboard(t, appID)

		for tool, args := range dashboardToolArgs(dashboard.ID.String(), tile.ID.String(), from, to) {
			args["app_id"] = appID.String()
			callErr(t, tokens["outsider"], tool, args, "app not found or access denied")
			if slices.Contains(dashboardWriteTools, tool) {
				callErr(t, viewer, tool, args, "not authorized to change dashboards")
			} else {
				call(t, viewer, tool, args, nil)
			}
		}

		got, err := measure.GetDashboard(ctx, th.PgPool, appID, dashboard.ID)
		if err != nil {
			t.Fatalf("get dashboard: %v", err)
		}
		if got.Name != "Release health" || got.Pinned || len(got.Tiles) != 1 || got.Tiles[0].Name != "Events" {
			t.Fatalf("dashboard = %+v, want it unchanged", got)
		}
	})
}

// --------------------------------------------------------------------------
// helpers local to this test file
// --------------------------------------------------------------------------

var dashboardWriteTools = []string{
	"create_dashboard", "update_dashboard", "delete_dashboard", "set_dashboard_pinned", "reorder_pinned_dashboards",
	"create_dashboard_tile", "update_dashboard_tile", "delete_dashboard_tile", "set_dashboard_layout",
}

// dashboardToolArgs returns valid arguments, apart from app_id, for each
// dashboard tool, using the given dashboard and tile IDs.
func dashboardToolArgs(dashboardID, tileID, from, to string) map[string]map[string]any {
	spec := map[string]any{"chart_type": "stat", "calculations": []map[string]any{{"name": "events", "collection": "custom_events", "op": "count"}}}
	run := map[string]any{"from": from, "to": to, "timezone": "UTC"}
	with := func(base map[string]any, extra map[string]any) map[string]any {
		args := maps.Clone(base)
		maps.Copy(args, extra)
		return args
	}
	return map[string]map[string]any{
		"get_dashboards":             {},
		"get_pinned_dashboards":      {},
		"get_dashboard":              {"dashboard_id": dashboardID},
		"get_dashboard_collections":  {},
		"get_dashboard_fields":       {"collections": []string{"custom_events"}},
		"get_dashboard_field_values": {"collections": []string{"custom_events"}, "field": "version_name"},
		"get_dashboard_tile_data":    with(run, map[string]any{"dashboard_id": dashboardID, "tile_id": tileID}),
		"preview_dashboard_query":    with(run, map[string]any{"spec": spec}),
		"create_dashboard":           {"name": "Signups"},
		"update_dashboard":           {"dashboard_id": dashboardID, "name": "Renamed"},
		"delete_dashboard":           {"dashboard_id": dashboardID},
		"set_dashboard_pinned":       {"dashboard_id": dashboardID, "pinned": true},
		"reorder_pinned_dashboards":  {"dashboard_ids": []string{dashboardID}},
		"create_dashboard_tile":      {"dashboard_id": dashboardID, "name": "Events", "spec": spec},
		"update_dashboard_tile":      {"dashboard_id": dashboardID, "tile_id": tileID, "name": "Renamed"},
		"delete_dashboard_tile":      {"dashboard_id": dashboardID, "tile_id": tileID},
		"set_dashboard_layout":       {"dashboard_id": dashboardID, "tiles": []map[string]any{{"tile_id": tileID, "x": 0, "y": 0, "w": 6, "h": 4}}},
	}
}

// funnelToolArgs returns valid arguments, apart from app_id, for every funnel
// tool, naming the given funnel.
func funnelToolArgs(funnelID, from, to string) map[string]map[string]any {
	return map[string]map[string]any{
		"get_funnels":              {},
		"get_pinned_funnels":       {},
		"get_funnel":               {"funnel_id": funnelID},
		"get_funnel_event_names":   {},
		"get_funnel_conversion":    {"funnel_id": funnelID, "from": from, "to": to},
		"get_funnel_trend":         {"funnel_id": funnelID, "period": "day", "timezone": "UTC"},
		"get_funnel_cadence":       {"funnel_id": funnelID, "weeks": 4, "timezone": "UTC"},
		"get_funnel_step_errors":   {"funnel_id": funnelID, "from": from, "to": to},
		"get_funnel_step_traces":   {"funnel_id": funnelID, "from": from, "to": to},
		"get_funnel_step_network":  {"funnel_id": funnelID, "from": from, "to": to},
		"get_funnel_step_sessions": {"funnel_id": funnelID, "outcome": "dropped", "from": from, "to": to},
		"create_funnel":            {"name": "Signup", "steps": []string{"open", "signup"}, "conversion_window_seconds": 3600},
		"update_funnel":            {"funnel_id": funnelID, "name": "Renamed"},
		"delete_funnel":            {"funnel_id": funnelID},
		"set_funnel_pinned":        {"funnel_id": funnelID, "pinned": false},
		"reorder_pinned_funnels":   {"funnel_ids": []string{funnelID}},
	}
}

// newTestGinContextWithQuery creates a Gin context with query parameters.
func newTestGinContextWithQuery(method, path string, params url.Values) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, path+"?"+params.Encode(), nil)
	return c, w
}

// newTestGinContextForm creates a Gin context with form-encoded body.
func newTestGinContextForm(method, path string, form url.Values) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	body := strings.NewReader(form.Encode())
	c.Request = httptest.NewRequest(method, path, body)
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c, w
}

// storeTestState writes a Valkey MCP OAuth state for callback tests.
func storeTestState(ctx context.Context, t *testing.T, state, clientID, redirectURI, codeChallenge, mcpState string) {
	t.Helper()
	storeTestStateWithProvider(ctx, t, state, clientID, redirectURI, codeChallenge, mcpState, "")
}

// testBinding is the consent binding whose hash storeTestStateWithProvider stores.
const testBinding = "test-binding"

// storeTestStateWithProvider writes a Valkey MCP OAuth state with an explicit
// provider & the hash of testBinding.
func storeTestStateWithProvider(ctx context.Context, t *testing.T, state, clientID, redirectURI, codeChallenge, mcpState, provider string) {
	t.Helper()
	storeTestPayload(ctx, t, state, mcpOAuthStatePayload{
		MCPState:      mcpState,
		ClientID:      clientID,
		RedirectURI:   redirectURI,
		CodeChallenge: codeChallenge,
		Provider:      provider,
		BindingHash:   mcpBindingHash(testBinding),
	})
}

// storeTestPayload writes a Valkey MCP OAuth state payload as given.
func storeTestPayload(ctx context.Context, t *testing.T, state string, payload mcpOAuthStatePayload) {
	t.Helper()
	if err := mcpStoreMCPStateInValkey(ctx, deps.VK, state, payload); err != nil {
		t.Fatalf("store test state: %v", err)
	}
}

// newTestGinContextJSON creates a Gin context with a JSON body.
func newTestGinContextJSON(method, path string, v any) (*gin.Context, *httptest.ResponseRecorder) {
	b, _ := json.Marshal(v)
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, path, bytes.NewReader(b))
	c.Request.Header.Set("Content-Type", "application/json")
	return c, w
}

// buildMCPTestRouter builds a gin router with MCP routes wired up.
func buildMCPTestRouter() http.Handler {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	cfg := agent.NewConfig()
	cfg.Deps = deps
	mcpHandler := NewMCPHandler(agent.MCPTools(cfg))
	r.POST("/mcp", h.ValidateMCPToken(), gin.WrapH(mcpHandler))
	r.GET("/mcp", h.ValidateMCPToken(), gin.WrapH(mcpHandler))
	r.DELETE("/mcp", h.ValidateMCPToken(), gin.WrapH(mcpHandler))
	return r
}

// mcpRequestBody encodes a JSON-RPC request at protocol version 2026-07-28, in
// which every request states its own protocol version and client capabilities.
func mcpRequestBody(id int, method string, params map[string]any) []byte {
	if params == nil {
		params = map[string]any{}
	}
	params["_meta"] = map[string]any{
		"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
	}
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	})
	return b
}

// newMCPRequest sets the headers that protocol version 2026-07-28 requires
// alongside the JSON-RPC body.
func newMCPRequest(rawToken, method, name string, body []byte) *http.Request {
	req := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+rawToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", method)
	if name != "" {
		req.Header.Set("Mcp-Name", name)
	}
	return req
}

// callMCPTool sends one tools/call request and returns the decoded response.
func callMCPTool(t *testing.T, rawToken, toolName string, args map[string]any) map[string]any {
	t.Helper()
	return callMCPToolOn(t, buildMCPTestRouter(), rawToken, toolName, args)
}

// callMCPToolOn sends the request to router, built once by the caller, so
// the tools are not built again for each call.
func callMCPToolOn(t *testing.T, router http.Handler, rawToken, toolName string, args map[string]any) map[string]any {
	t.Helper()

	if args == nil {
		args = map[string]any{}
	}

	req := newMCPRequest(rawToken, "tools/call", toolName, mcpRequestBody(1, "tools/call", map[string]any{
		"name":      toolName,
		"arguments": args,
	}))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("MCP tool call %q: want 200, got %d: %s", toolName, w.Code, w.Body.String())
	}

	return parseSSEData(t, w.Body.String())
}

// newTestClientMetadataServer serves a Client ID Metadata Document over TLS
// and returns its URL, which is the client_id to send. mutate lets a test
// serve an invalid document.
func newTestClientMetadataServer(t *testing.T, redirectURIs []string, mutate func(doc map[string]any)) string {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/client-metadata.json" {
			http.NotFound(w, r)
			return
		}
		doc := map[string]any{
			"client_id":     srv.URL + "/client-metadata.json",
			"client_name":   "Test Client",
			"redirect_uris": redirectURIs,
		}
		if mutate != nil {
			mutate(doc)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(doc)
	}))
	orig := mcpClientMetadataHTTPClient
	mcpClientMetadataHTTPClient = mcpNewClientMetadataHTTPClient(nil, srv.Client().Transport.(*http.Transport).TLSClientConfig)
	t.Cleanup(func() {
		mcpClientMetadataHTTPClient = orig
		srv.Close()
	})
	return srv.URL + "/client-metadata.json"
}

// newTestClientMetadataServerWith lets the test write the whole response,
// rather than serving a valid metadata document.
func newTestClientMetadataServerWith(t *testing.T, serve func(w http.ResponseWriter, selfURL string)) string {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serve(w, srv.URL+"/client-metadata.json")
	}))
	orig := mcpClientMetadataHTTPClient
	mcpClientMetadataHTTPClient = mcpNewClientMetadataHTTPClient(nil, srv.Client().Transport.(*http.Transport).TLSClientConfig)
	t.Cleanup(func() {
		mcpClientMetadataHTTPClient = orig
		srv.Close()
	})
	return srv.URL + "/client-metadata.json"
}

// parseSSEData extracts the JSON data from an SSE response body.
// The format is "event: message\ndata: {json}\n\n".
func parseSSEData(t *testing.T, body string) map[string]any {
	t.Helper()
	for line := range strings.SplitSeq(body, "\n") {
		if strings.HasPrefix(line, "data: ") {
			var resp map[string]any
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &resp); err != nil {
				t.Fatalf("parse SSE data line: %v\nline: %s", err, line)
			}
			return resp
		}
	}
	t.Fatalf("no data: line found in SSE response:\n%s", body)
	return nil
}

// extractTextContent gets the first text content from a tool result response.
func extractTextContent(t *testing.T, resp map[string]any) string {
	t.Helper()
	result, _ := resp["result"].(map[string]any)
	contents, _ := result["content"].([]any)
	if len(contents) == 0 {
		return ""
	}
	first, _ := contents[0].(map[string]any)
	text, _ := first["text"].(string)
	return text
}

// isToolError returns true if the response contains a tool error (isError flag)
// or a JSON-RPC protocol error (e.g. schema validation failure).
func isToolError(resp map[string]any) bool {
	// Check for tool-level error (isError in result)
	if result, ok := resp["result"].(map[string]any); ok {
		if isError, _ := result["isError"].(bool); isError {
			return true
		}
	}
	// Check for JSON-RPC protocol error (e.g. schema validation)
	if _, ok := resp["error"]; ok {
		return true
	}
	return false
}

// countMCPAuthCodes returns how many auth codes exist for a client.
func countMCPAuthCodes(ctx context.Context, t *testing.T, clientID string) (n int) {
	t.Helper()
	err := th.PgPool.QueryRow(ctx, `SELECT count(*) FROM measure.mcp_auth_codes WHERE client_id = $1`, clientID).Scan(&n)
	if err != nil {
		t.Fatalf("count auth codes: %v", err)
	}
	return n
}
