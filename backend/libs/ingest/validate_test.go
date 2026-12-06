package ingest

import (
	"errors"
	"testing"
	"time"
)

func TestValidateTimeWindow(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	day := 24 * time.Hour

	tests := []struct {
		name string
		ts   time.Time
		want error
	}{
		{"179d in past", now.Add(-179 * day), nil},
		{"179d in future", now.Add(179 * day), nil},
		{"181d in past", now.Add(-181 * day), ErrTooFarInPast},
		{"181d in future", now.Add(181 * day), ErrTooFarInFuture},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ValidateTimeWindow(tt.ts, now); !errors.Is(err, tt.want) {
				t.Errorf("got %v, want %v", err, tt.want)
			}
		})
	}
}
