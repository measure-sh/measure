package measure

import (
	"testing"
	"time"

	"backend/libs/event"
	"backend/libs/ingest"

	"github.com/google/uuid"
)

func TestEventreqValidateForwardsOptions(t *testing.T) {
	req := eventreq{events: []event.EventField{{
		ID:        uuid.New(),
		AppID:     uuid.New(),
		Type:      event.TypeLog,
		Timestamp: time.Now().Add(-200 * 24 * time.Hour),
		Attribute: event.Attribute{
			OSName:            "android",
			InstallationID:    uuid.New(),
			MeasureSDKVersion: "1.0.0",
			AppVersion:        "1.0.0",
			AppBuild:          "1",
			AppUniqueID:       "sh.measure.test",
			NetworkType:       event.NetworkTypeUnknown,
			NetworkGeneration: event.NetworkGenerationUnknown,
		},
		Log: &event.Log{Body: "log line", SeverityText: "info", SeverityNumber: 12},
	}}}

	if err := req.validate(); err != nil {
		t.Fatalf("expected no error with gate off, got %v", err)
	}
	if err := req.validate(ingest.WithEnforceTimeWindow(true)); err == nil {
		t.Error("expected error with gate on, got nil")
	}
}
