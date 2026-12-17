package dynamicquery

import (
	"context"
	"errors"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestReadSpans(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))

	conn := &fakeConn{replies: []fakeReply{{rows: [][]any{{"plan", "string"}}}, {err: errFakeQuery}}}
	source := CustomKeySource{Table: "attrs", IDColumn: "id"}
	ctx := context.Background()

	if _, _, err := source.FetchFields(ctx, conn, testTeamID, testAppID, "", 5); err != nil {
		t.Fatalf("fetch fields: %v", err)
	}
	if _, _, err := source.FetchFields(ctx, conn, testTeamID, testAppID, "", 5); !errors.Is(err, errFakeQuery) {
		t.Fatalf("want the cause, got %v", err)
	}

	spans := recorder.Ended()
	if len(spans) != 2 {
		t.Fatalf("want a span per read, got %d", len(spans))
	}

	attrs := map[string]any{}
	for _, attr := range spans[0].Attributes() {
		attrs[string(attr.Key)] = attr.Value.AsInterface()
	}
	want := map[string]any{
		"filter.table":     "attrs",
		"filter.team_id":   testTeamID.String(),
		"filter.app_id":    testAppID.String(),
		"filter.limit":     int64(5),
		"filter.search":    false,
		"filter.keys":      int64(1),
		"filter.truncated": false,
	}
	mustEqual(t, "attributes", len(attrs), len(want))
	for key, value := range want {
		if attrs[key] != value {
			t.Errorf("%s: want %v, got %v", key, value, attrs[key])
		}
	}
	if spans[0].Name() != "filter.custom_keys" || spans[0].Status().Code.String() != "Unset" {
		t.Errorf("want a named span without an error status, got %s %v", spans[0].Name(), spans[0].Status())
	}

	if spans[1].Status().Code.String() != "Error" {
		t.Errorf("want the failed read marked as an error, got %v", spans[1].Status())
	}
	for _, attr := range spans[1].Attributes() {
		if attr.Key == "filter.keys" {
			t.Error("want no result attributes on a failed read")
		}
	}
}
