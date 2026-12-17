//go:build integration

package measure

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"backend/ingest-worker/server"
	"backend/libs/artdump"
	"backend/libs/event"
	"backend/libs/inet"
	"backend/libs/posthog"
	"backend/libs/span"
	"backend/testinfra"

	"github.com/google/uuid"
)

func TestEventReqOnboardable(t *testing.T) {
	// Not onboardable when no events or spans
	{
		eventReq := &eventreq{}

		if eventReq.onboardable() {
			t.Errorf("Expected eventReq to be not onboardable")
		}
	}

	// Onboardable when at least 1 event
	{
		eventReq := &eventreq{
			events: []event.EventField{
				{
					Type: event.TypeLog,
				},
			},
		}

		if !eventReq.onboardable() {
			t.Errorf("Expected eventReq to be onboardable")
		}
	}

	// Onboardable when at least 1 span
	{
		eventReq := &eventreq{
			spans: []span.SpanField{
				{
					SpanName: "some-span",
				},
			},
		}

		if !eventReq.onboardable() {
			t.Errorf("Expected eventReq to be onboardable")
		}
	}
}

func TestEventReqGetOSName(t *testing.T) {
	// Can extract os name from ingest batch containing
	// only events.
	{
		eventReq := &eventreq{
			events: []event.EventField{
				{
					Type: event.TypeLog,
					Attribute: event.Attribute{
						OSName: "Android",
					},
				},
			},
		}

		osName := eventReq.getOSName()
		if osName != "android" {
			t.Errorf("Expected OS name to be 'android', got '%s'", osName)
		}
	}

	// Can extract os version from ingest batch containing
	// only events.
	{
		eventReq := &eventreq{
			events: []event.EventField{
				{
					Type: event.TypeLog,
					Attribute: event.Attribute{
						OSVersion: "33",
					},
				},
			},
		}

		osVersion := eventReq.getOSVersion()
		if osVersion != "33" {
			t.Errorf("Expected OS version to be '33', got '%s'", osVersion)
		}
	}

	// Can extract app unique id from ingest batch
	// containing only events.
	{
		eventReq := &eventreq{
			events: []event.EventField{
				{
					Type: event.TypeLog,
					Attribute: event.Attribute{
						AppUniqueID: "sh.measure.test",
					},
				},
			},
		}

		appUniqueID := eventReq.getAppUniqueID()
		if appUniqueID != "sh.measure.test" {
			t.Errorf("Expected app unique id to be 'sh.measure.test', got '%s'", appUniqueID)
		}
	}

	// Can extract os name from ingest batch containing
	// only spans.
	{
		eventReq := &eventreq{
			spans: []span.SpanField{
				{
					Attributes: span.SpanAttributes{
						OSName: "Android",
					},
				},
			},
		}

		osName := eventReq.getOSName()
		if osName != "android" {
			t.Errorf("Expected OS Name to be 'android', got '%s'", osName)
		}
	}

	// Can extract os version from ingest batch containing
	// only spans.
	{
		eventReq := &eventreq{
			spans: []span.SpanField{
				{
					Attributes: span.SpanAttributes{
						OSVersion: "33",
					},
				},
			},
		}

		osVersion := eventReq.getOSVersion()
		if osVersion != "33" {
			t.Errorf("Expected OS version to be '33', got '%s'", osVersion)
		}
	}

	// Can extract app unique id from ingest batch
	// containing only spans.
	{
		eventReq := &eventreq{
			spans: []span.SpanField{
				{
					Attributes: span.SpanAttributes{
						AppUniqueID: "sh.measure.test",
					},
				},
			},
		}

		appUniqueID := eventReq.getAppUniqueID()
		if appUniqueID != "sh.measure.test" {
			t.Errorf("Expected app unique id to be 'sh.measure.test', got '%s'", appUniqueID)
		}
	}
}

// artDumpFixture is the parser package's real API 36 capture, trimmed
// to the thread section exactly as the SDK trims it.
const artDumpFixture = "../../libs/artdump/testdata/api36_deadlock.txt"

func makeANRThreadDumpRequest(t *testing.T, appID, teamID uuid.UUID) (eventreq, uuid.UUID, string) {
	t.Helper()

	raw, err := os.ReadFile(artDumpFixture)
	if err != nil {
		t.Fatalf("read art dump fixture: %v", err)
	}
	dump := string(raw)

	eventID := uuid.New()
	ev := event.EventField{
		ID:        eventID,
		AppID:     appID,
		SessionID: uuid.New(),
		Timestamp: time.Now(),
		Type:      event.TypeANR,
		Attribute: event.Attribute{
			InstallationID:    uuid.New(),
			AppVersion:        "0.0.1",
			AppBuild:          "1",
			AppUniqueID:       "sh.measure.android.flutter",
			MeasureSDKVersion: "0.1.0",
			OSName:            "android",
			ThreadName:        "main",
		},
		ANR: &event.ANR{
			Subject:       "user request after error: Input dispatching timed out",
			RawThreadDump: dump,
			Foreground:    true,
		},
	}

	return eventreq{
		id:     uuid.New(),
		appId:  appID,
		teamId: teamID,
		osName: "android",
		events: []event.EventField{ev},
		anrIds: []int{0},
	}, eventID, dump
}

func readANRColumns(ctx context.Context, t *testing.T, eventID uuid.UUID) (subject, threadDump, exceptions, fingerprint string) {
	t.Helper()

	stmt := "select `anr.subject`, `anr.thread_dump`, `anr.exceptions`, `anr.fingerprint` from events where id = ?"
	if err := server.Server.ChPool.QueryRow(ctx, stmt, eventID).Scan(&subject, &threadDump, &exceptions, &fingerprint); err != nil {
		t.Fatalf("read back the anr row: %v", err)
	}
	return
}

func TestParseANRThreadDumpsDropsTheKillReason(t *testing.T) {
	tests := []struct {
		name    string
		subject string
		want    string
	}{
		{
			"Drops the reason AOSP puts before the subject",
			"user request after error: Input dispatching timed out (Application does not have a focused window)",
			"Input dispatching timed out (Application does not have a focused window)",
		},
		{
			"Drops the reason ColorOS joins without a space",
			"user request after error:Broadcast of Intent { flg=0x10080010 cmp=sh.foo/.Receiver }",
			"Broadcast of Intent { flg=0x10080010 cmp=sh.foo/.Receiver }",
		},
		{"Drops the reason for a background ANR", "bg anr: No response to onStartJob", "No response to onStartJob"},
		// AOSP 11 and 12 describe the kill by its reason alone.
		{"Leaves no subject for a bare reason", "user request after error", ""},
		{"Keeps a subject read from the trace", "executing service sh.foo/.SyncService", "executing service sh.foo/.SyncService"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := eventreq{
				events: []event.EventField{{Type: event.TypeANR, ANR: &event.ANR{Subject: tt.subject}}},
				anrIds: []int{0},
			}
			e.parseANRThreadDumps()

			if got := e.events[0].ANR.Subject; got != tt.want {
				t.Errorf("Expected subject %q, but got %q", tt.want, got)
			}
		})
	}
}

func TestIngestANRThreadDump(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)

	teamID := uuid.New()
	appID := uuid.New()
	seedTeam(ctx, t, teamID, "art-dump-team")
	seedApp(ctx, t, appID, teamID, 30)

	eventReq, eventID, dump := makeANRThreadDumpRequest(t, appID, teamID)
	eventReq.parseANRThreadDumps()

	if err := eventReq.ingestEvents(ctx); err != nil {
		t.Fatalf("ingestEvents failed: %v", err)
	}

	subject, threadDump, exceptions, fingerprint := readANRColumns(ctx, t, eventID)

	t.Run("Stores the subject without the kill reason", func(t *testing.T) {
		if want := "Input dispatching timed out"; subject != want {
			t.Errorf("Expected subject %q, but got %q", want, subject)
		}
	})

	t.Run("Leaves the exception columns as an empty array", func(t *testing.T) {
		if exceptions != "[]" {
			t.Errorf("Expected empty exceptions, but got %q", exceptions)
		}

		var threads string
		stmt := "select `anr.threads` from events where id = ?"
		if err := server.Server.ChPool.QueryRow(ctx, stmt, eventID).Scan(&threads); err != nil {
			t.Fatalf("read back anr.threads: %v", err)
		}
		if threads != "[]" {
			t.Errorf("Expected empty threads, but got %q", threads)
		}
	})

	t.Run("Stores the populated dump", func(t *testing.T) {
		var stored artdump.Dump
		if err := json.Unmarshal([]byte(threadDump), &stored); err != nil {
			t.Fatalf("stored thread dump is not valid json: %v", err)
		}
		want := artdump.Parse(dump)
		want.Populate()
		if !reflect.DeepEqual(&stored, want) {
			t.Error("the stored dump is not what ingest populated")
		}
	})

	t.Run("Fingerprints on the grouping frame", func(t *testing.T) {
		if fingerprint == "" {
			t.Fatal("Expected a fingerprint, but got none")
		}

		var stored artdump.Dump
		if err := json.Unmarshal([]byte(threadDump), &stored); err != nil {
			t.Fatalf("stored thread dump is not valid json: %v", err)
		}
		expected := event.ANR{
			Subject:    "Input dispatching timed out",
			ThreadDump: &stored,
		}
		if err := expected.ComputeFingerprint(); err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}
		if fingerprint != expected.Fingerprint {
			t.Errorf("Expected fingerprint %q, but got %q", expected.Fingerprint, fingerprint)
		}
	})
}

func TestIngestStacktraceANRStoresNoThreadDump(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)

	teamID := uuid.New()
	appID := uuid.New()
	seedTeam(ctx, t, teamID, "stacktrace-anr-team")
	seedApp(ctx, t, appID, teamID, 30)

	eventReq, eventID, _ := makeANRThreadDumpRequest(t, appID, teamID)
	eventReq.events[0].ANR = &event.ANR{
		Exceptions: event.ExceptionUnits{
			{
				Type:    "AppNotResponding",
				Message: "ANR detected",
				Frames:  event.Frames{{MethodName: "blockerMethod", FileName: "MainActivity.java", LineNum: 42}},
			},
		},
		Threads:    event.Threads{{Name: "main", Frames: event.Frames{{MethodName: "blockerMethod", FileName: "MainActivity.java"}}}},
		Foreground: true,
	}
	eventReq.parseANRThreadDumps()

	if err := eventReq.ingestEvents(ctx); err != nil {
		t.Fatalf("ingestEvents failed: %v", err)
	}

	subject, threadDump, exceptions, fingerprint := readANRColumns(ctx, t, eventID)

	if subject != "" {
		t.Errorf("Expected no subject, but got %q", subject)
	}
	if threadDump != "" {
		t.Errorf("Expected no thread dump, but got %q", threadDump)
	}
	if exceptions == "[]" {
		t.Error("Expected the exceptions to be stored")
	}
	if fingerprint == "" {
		t.Error("Expected a fingerprint")
	}
}

func TestProcessIngestBatchSyncRecordsFirstEventIngested(t *testing.T) {
	ctx := context.Background()
	defer cleanupAll(ctx, t)

	if err := inet.Init(); err != nil {
		t.Fatalf("inet.Init: %v", err)
	}
	stub := testinfra.StartPostHogStub(t)
	posthog.Init("phc_test_key", stub.URL)
	t.Cleanup(posthog.Close)

	teamID := uuid.New()
	appID := uuid.New()
	ownerID := uuid.New().String()
	seedTeam(ctx, t, teamID, "first-ingest-team")
	th.SeedUser(ctx, t, ownerID, "owner@example.com")
	th.SeedTeamMembership(ctx, t, teamID.String(), ownerID, "owner")
	seedApp(ctx, t, appID, teamID, 30)
	if _, err := th.PgPool.Exec(ctx, `UPDATE apps SET onboarded = false, onboarded_at = null WHERE id = $1`, appID); err != nil {
		t.Fatalf("mark app not onboarded: %v", err)
	}

	eventReq, _, _ := makeANRThreadDumpRequest(t, appID, teamID)
	eventReq.events[0].Attribute.NetworkType = event.NetworkTypeUnknown
	eventReq.events[0].Attribute.NetworkGeneration = event.NetworkGenerationUnknown
	batch := IngestBatch{
		BatchID:  uuid.New().String(),
		AppID:    appID.String(),
		TeamID:   teamID.String(),
		OsName:   "android",
		ClientIP: "127.0.0.1",
		Events:   eventReq.events,
	}
	if err := processIngestBatchSync(ctx, batch); err != nil {
		t.Fatalf("processIngestBatchSync: %v", err)
	}
	posthog.Close()

	evt, found := stub.FindEvent("first_event_ingested")
	if !found {
		t.Fatal("first_event_ingested event not captured")
	}
	if evt["distinct_id"] != ownerID {
		t.Errorf("distinct_id = %v, want %s", evt["distinct_id"], ownerID)
	}
	props, _ := evt["properties"].(map[string]any)
	testinfra.ExpectPostHogTeamGroup(t, props, teamID)
}

func TestEventReqTruncateMessages(t *testing.T) {
	long := strings.Repeat("a", 9000)
	req := eventreq{
		events: []event.EventField{
			{Exception: &event.Exception{Exceptions: event.ExceptionUnits{{Message: long}}}},
			{ANR: &event.ANR{Exceptions: event.ExceptionUnits{{Message: long}}}},
			{},
		},
		exceptionIds: []int{0, 2},
		anrIds:       []int{1, 2},
	}

	req.truncateMessages()

	t.Run("caps exception message", func(t *testing.T) {
		if got := len(req.events[0].Exception.Exceptions[0].Message); got != 8192 {
			t.Errorf("Expected 8192 bytes, but got %d", got)
		}
	})

	t.Run("caps ANR message", func(t *testing.T) {
		if got := len(req.events[1].ANR.Exceptions[0].Message); got != 8192 {
			t.Errorf("Expected 8192 bytes, but got %d", got)
		}
	})
}
