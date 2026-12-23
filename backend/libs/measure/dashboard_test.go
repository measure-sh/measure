//go:build integration

package measure

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"backend/libs/dynamicquery"

	"github.com/google/uuid"
)

func tileSpec(t *testing.T, text string) DashboardTileSpec {
	t.Helper()
	spec, err := ParseDashboardTileSpec([]byte(text))
	if err != nil {
		t.Fatalf("parse spec: %v", err)
	}
	return spec
}

type clickHouseInsert struct {
	query string
	args  []any
}

// insertClickHouse runs the inserts at the same time, so a seed waits for its
// slowest insert and not for the sum of all of them.
func insertClickHouse(ctx context.Context, t *testing.T, inserts []clickHouseInsert) {
	t.Helper()
	errs := make([]error, len(inserts))
	var wg sync.WaitGroup
	for i, insert := range inserts {
		wg.Go(func() { errs[i] = th.ChConn.Exec(ctx, insert.query, insert.args...) })
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatalf("seed ClickHouse: %v", err)
	}
}

type dashboardQueryFixture struct {
	plotFixture
	// The gestures, the crash and the spans have times relative to day.
	day time.Time
	// recent is the time of the custom events. Value suggestions read only the
	// last 30 days.
	recent time.Time
}

func newDashboardQueryFixture(t *testing.T) dashboardQueryFixture {
	t.Helper()
	f := dashboardQueryFixture{
		plotFixture: newPlotFixture(t),
		day:         time.Date(2026, 1, 10, 22, 0, 0, 0, time.UTC),
		recent:      time.Now().UTC().Add(-time.Hour).Truncate(time.Second),
	}
	s1, s2, s3 := uuid.New(), uuid.New(), uuid.New()
	events := []struct {
		appID                                     uuid.UUID
		eventType                                 string
		sessionID                                 uuid.UUID
		timestamp                                 time.Time
		version, severity, customName, attributes string
	}{
		{f.appID, "gesture_click", s1, f.day, "2.4.0", "", "", "map()"},
		{f.appID, "gesture_click", s1, f.day, "2.4.0", "", "", "map()"},
		{f.appID, "gesture_click", s2, f.day.Add(time.Hour), "2.3.1", "", "", "map()"},
		{f.appID, "gesture_click", s3, f.day.Add(3 * time.Hour), "2.4.0", "", "", "map()"},
		{f.appID, "exception", uuid.New(), f.day.Add(time.Hour), "2.4.0", "fatal", "", "map()"},
		{f.appID, "gesture_click", uuid.New(), f.day.AddDate(0, -7, 0), "2.4.0", "", "", "map()"},
		{uuid.New(), "gesture_click", uuid.New(), f.day, "9.9.9", "", "", "map()"},
		{f.appID, "custom", uuid.New(), f.recent, "2.4.0", "", "checkout", "map('plan', ('string', 'pro'))"},
		{f.appID, "custom", uuid.New(), f.recent, "2.4.0", "", "checkout", "map('plan', ('string', 'pro'))"},
		{f.appID, "custom", uuid.New(), f.recent, "2.3.1", "", "checkout", "map('plan', ('string', 'free'))"},
		{f.appID, "custom", uuid.New(), f.recent, "2.4.0", "", "", "map('seats', ('int64', '3'))"},
	}
	// app_filters includes only events with all device attributes, so every
	// event has them.
	eventRows := []string{}
	eventArgs := []any{}
	for _, event := range events {
		eventRows = append(eventRows, "(generateUUIDv4(), ?, ?, ?, ?, ?, ?, ?, ?, "+event.attributes+", 'android', '14', 'IN', 'airtel', 'cellular', '4g', 'en-IN', 'Google', 'Pixel 8')")
		eventArgs = append(eventArgs, event.eventType, event.sessionID, event.appID, f.teamID, event.timestamp, event.version, event.severity, event.customName)
	}

	spans := []struct {
		name, version string
		start         time.Time
		duration      time.Duration
		checkpoints   string
	}{
		{"checkout", "2.4.0", f.day, 100 * time.Millisecond, "[]"},
		{"checkout", "2.4.0", f.day, 300 * time.Millisecond, "[]"},
		{"login", "2.3.1", f.day, time.Second, "[]"},
		{"load", "2.4.0", f.day.Add(-12 * time.Hour), 3 * time.Second, "[('drawn', ?), (?, ?)]"},
		{"load", "2.4.0", f.day.Add(-12 * time.Hour), 3 * time.Second, "[]"},
	}
	const milliseconds = "2006-01-02 15:04:05.000"
	spanRows := []string{}
	spanArgs := []any{}
	for _, span := range spans {
		spanRows = append(spanRows, "(?, ?, ?, substring(replaceAll(toString(generateUUIDv4()), '-', ''), 1, 16), generateUUIDv4(), toDateTime64(?, 3, 'UTC'), toDateTime64(?, 3, 'UTC'), (?, '1'), ('android', '14'), "+
			"'IN', 'airtel', 'cellular', '4g', 'en-IN', 'Google', 'Pixel 8', "+span.checkpoints+")")
		// A time.Time argument binds to whole seconds, so the times are text
		// with milliseconds.
		spanArgs = append(spanArgs, f.teamID, f.appID, span.name, span.start.Format(milliseconds), span.start.Add(span.duration).Format(milliseconds), span.version)
		if span.checkpoints != "[]" {
			spanArgs = append(spanArgs, span.start.Add(2*time.Second), `it's a\b`, span.start.Add(time.Second))
		}
	}

	insertClickHouse(f.ctx, t, []clickHouseInsert{
		{"insert into measure.events (id, type, session_id, app_id, team_id, timestamp, `attribute.app_version`, `exception.severity`, `custom.name`, user_defined_attribute, " +
			"`attribute.os_name`, `attribute.os_version`, `inet.country_code`, `attribute.network_provider`, `attribute.network_type`, " +
			"`attribute.network_generation`, `attribute.device_locale`, `attribute.device_manufacturer`, `attribute.device_name`) values " + strings.Join(eventRows, ", "), eventArgs},
		{"insert into measure.spans (team_id, app_id, span_name, span_id, session_id, start_time, end_time, `attribute.app_version`, `attribute.os_version`, " +
			"`attribute.country_code`, `attribute.network_provider`, `attribute.network_type`, `attribute.network_generation`, " +
			"`attribute.device_locale`, `attribute.device_manufacturer`, `attribute.device_name`, checkpoints) values " + strings.Join(spanRows, ", "), spanArgs},
		// The spans store plan as an integer, and the custom events store it as
		// text.
		{"insert into measure.span_user_def_attrs (team_id, app_id, span_id, session_id, app_version, os_version, `key`, type, value, timestamp) " +
			"values (?, ?, 'span000000000001', generateUUIDv4(), ('2.4.0', '240'), ('android', '14'), 'plan', 'int64', '1', ?)", []any{f.teamID, f.appID, f.recent}},
	})
	return f
}

// TestDashboardTileQueriesAndFields runs tiles, field lists and value
// suggestions against one app's seeded rows. The queries leave out another
// app's gesture and a gesture older than every range.
func TestDashboardTileQueriesAndFields(t *testing.T) {
	f := newDashboardQueryFixture(t)
	taps := `{"name": "taps", "collection": "gestures", "op": "count"}`
	sessions := `{"name": "sessions", "collection": "gestures", "op": "count_distinct", "field": "session_id"}`
	hourly := &DashboardTileBucket{Unit: "second", Size: 3600}
	versionTaps := `{"chart_type": "stat_sparkline", "granularity": 3600, "controls": ["version_name"], "calculations": [` + taps + `]}`

	tests := []struct {
		name, spec, controls string
		// from and to default to the hours around day, and timezone defaults
		// to Asia/Kolkata.
		from, to   time.Time
		timezone   string
		wantRows   string
		wantTotal  string
		wantBucket *DashboardTileBucket
	}{
		{
			name:       "line over time",
			spec:       `{"chart_type": "line_time", "granularity": 3600, "calculations": [` + taps + `]}`,
			wantRows:   "[[2026-01-11T03:00:00 2] [2026-01-11T04:00:00 1] [2026-01-11T06:00:00 1]]",
			wantBucket: hourly,
		},
		{
			name:       "clustered bars over time by breakdown",
			spec:       `{"chart_type": "bar_clustered_time", "granularity": 3600, "breakdowns": ["version_name"], "calculations": [` + taps + `]}`,
			wantRows:   "[[2026-01-11T03:00:00 2.4.0 2] [2026-01-11T04:00:00 2.3.1 1] [2026-01-11T06:00:00 2.4.0 1]]",
			wantBucket: hourly,
		},
		{
			name:       "stacked bars over time with two values",
			spec:       `{"chart_type": "bar_stacked_time", "granularity": 7200, "calculations": [` + taps + `,` + sessions + `]}`,
			wantRows:   "[[2026-01-11T02:00:00 2 1] [2026-01-11T04:00:00 1 1] [2026-01-11T06:00:00 1 1]]",
			wantBucket: &DashboardTileBucket{Unit: "second", Size: 7200},
		},
		{
			name:     "clustered bars by breakdown",
			spec:     `{"chart_type": "bar_clustered_categorical", "breakdowns": ["version_name"], "calculations": [` + taps + `]}`,
			wantRows: "[[2.3.1 1] [2.4.0 3]]",
		},
		{
			name:     "stacked bars by breakdown",
			spec:     `{"chart_type": "bar_stacked_categorical", "breakdowns": ["version_name"], "calculations": [` + taps + `,` + sessions + `]}`,
			wantRows: "[[2.3.1 1 1] [2.4.0 3 2]]",
		},
		{
			name:     "pie slices ordered by value with a limit",
			spec:     `{"chart_type": "pie_categorical", "breakdowns": ["version_name"], "orders": [{"by": "taps", "direction": "desc"}], "limit": 1, "calculations": [` + taps + `]}`,
			wantRows: "[[2.4.0 3]]",
		},
		{
			name:     "table filtered by a having",
			spec:     `{"chart_type": "table_categorical", "breakdowns": ["version_name"], "havings": [{"by": "taps", "operator": "gt", "value": 1}], "calculations": [` + taps + `]}`,
			wantRows: "[[2.4.0 3]]",
		},
		{
			name:     "table by a boolean breakdown",
			spec:     `{"chart_type": "table_categorical", "breakdowns": ["is_root"], "calculations": [{"name": "spans", "collection": "spans", "op": "count"}]}`,
			wantRows: "[[true 3]]",
		},
		{
			name:     "stat with a filter",
			spec:     `{"chart_type": "stat", "filters": {"condition": {"key_name": "version_name", "operator": "in", "values": [{"text": "2.3.1"}]}}, "calculations": [` + taps + `]}`,
			wantRows: "[[1]]",
		},
		{
			name:     "stat with a formula",
			spec:     `{"chart_type": "stat", "calculations": [` + taps + `,` + sessions + `], "formulas": [{"name": "per_session", "expression": "$taps / $sessions"}]}`,
			wantRows: "[[1.3333333333333333]]",
		},
		{
			name:       "stat with a sparkline reads the total over the whole range",
			spec:       `{"chart_type": "stat_sparkline", "granularity": 3600, "calculations": [` + sessions + `]}`,
			wantRows:   "[[2026-01-11T03:00:00 1] [2026-01-11T04:00:00 1] [2026-01-11T06:00:00 1]]",
			wantTotal:  "[3]",
			wantBucket: hourly,
		},
		{
			name:       "stat with a sparkline whose having clause matches no groups has no buckets and no total",
			spec:       `{"chart_type": "stat_sparkline", "granularity": 3600, "havings": [{"by": "sessions", "operator": "gt", "value": 3}], "calculations": [` + sessions + `]}`,
			wantRows:   "[]",
			wantBucket: hourly,
		},
		{
			name: "collections join on the breakdown",
			spec: `{"chart_type": "table_categorical", "breakdowns": ["version_name"], "calculations": [` + taps + `,
				{"name": "spans", "collection": "spans", "op": "count"},
				{"name": "average_duration", "collection": "spans", "op": "avg", "field": "duration"}]}`,
			wantRows: "[[2.3.1 1 1 1000] [2.4.0 3 2 200]]",
		},
		{
			name:     "spans by name",
			spec:     `{"chart_type": "table_categorical", "breakdowns": ["span_name"], "calculations": [{"name": "spans", "collection": "spans", "op": "count"}]}`,
			wantRows: "[[checkout 2] [login 1]]",
		},
		{
			name: "calculation filters leave groups without matches at 0 or null",
			spec: `{"chart_type": "table_categorical", "breakdowns": ["version_name"], "calculations": [` + taps + `,
				{"name": "logins", "collection": "spans", "op": "count",
				 "where": {"condition": {"key_name": "span_name", "operator": "in", "values": [{"text": "login"}]}}},
				{"name": "longest_login", "collection": "spans", "op": "max", "field": "duration",
				 "where": {"condition": {"key_name": "span_name", "operator": "in", "values": [{"text": "login"}]}}},
				{"name": "p95_login", "collection": "spans", "op": "p95", "field": "duration",
				 "where": {"condition": {"key_name": "span_name", "operator": "in", "values": [{"text": "login"}]}}}]}`,
			wantRows: "[[2.3.1 1 1 1000 1000] [2.4.0 3 0 <nil> <nil>]]",
		},
		{
			name: "a formula over two collections with a calculation filter",
			spec: `{"chart_type": "line_time", "granularity": 3600, "calculations": [
				{"name": "sessions", "collection": "events", "op": "count_distinct", "field": "session_id"},
				{"name": "crashed", "collection": "errors", "op": "count_distinct", "field": "session_id",
				 "where": {"condition": {"key_name": "error_type", "operator": "in", "values": [{"text": "Crash"}]}}}],
				"formulas": [{"name": "crash_free", "expression": "100 * (1 - $crashed / $sessions)"}]}`,
			wantRows:   "[[2026-01-11T03:00:00 100] [2026-01-11T04:00:00 50] [2026-01-11T06:00:00 100]]",
			wantBucket: hourly,
		},
		// 22:00 UTC on 10 January is 03:30 on 11 January in Kolkata.
		{
			name:       "daily buckets in UTC",
			spec:       `{"chart_type": "line_time", "granularity": 86400, "calculations": [` + taps + `]}`,
			from:       f.day.Add(-24 * time.Hour),
			to:         f.day.Add(48 * time.Hour),
			timezone:   "UTC",
			wantRows:   "[[2026-01-10 3] [2026-01-11 1]]",
			wantBucket: &DashboardTileBucket{Unit: "second", Size: 86400},
		},
		{
			name:       "daily buckets in Kolkata",
			spec:       `{"chart_type": "line_time", "granularity": 86400, "calculations": [` + taps + `]}`,
			from:       f.day.Add(-24 * time.Hour),
			to:         f.day.Add(48 * time.Hour),
			wantRows:   "[[2026-01-11 4]]",
			wantBucket: &DashboardTileBucket{Unit: "second", Size: 86400},
		},
		{
			name:       "a range over 90 days uses monthly buckets",
			spec:       `{"chart_type": "line_time", "calculations": [` + taps + `]}`,
			from:       f.day.AddDate(0, -6, 0),
			to:         f.day.AddDate(0, 0, 1),
			timezone:   "UTC",
			wantRows:   "[[2026-01-01 4]]",
			wantBucket: &DashboardTileBucket{Unit: "month", Size: 1},
		},
		{
			name:       "a control value picks its rows",
			spec:       versionTaps,
			controls:   "version_name:in:2.3.1",
			wantRows:   "[[2026-01-11T04:00:00 1]]",
			wantTotal:  "[1]",
			wantBucket: hourly,
		},
		{
			name:       "control conditions combine with or",
			spec:       versionTaps,
			controls:   "version_name:in:2.3.1 OR version_name:starts_with:2.4",
			wantRows:   "[[2026-01-11T03:00:00 2] [2026-01-11T04:00:00 1] [2026-01-11T06:00:00 1]]",
			wantTotal:  "[4]",
			wantBucket: hourly,
		},
		{
			name:     "a checkpoint field reads the time from the span start",
			spec:     `{"chart_type": "stat", "calculations": [{"name": "drawn", "collection": "spans", "op": "avg", "field": "checkpoint.drawn"}]}`,
			from:     f.day.Add(-13 * time.Hour),
			to:       f.day.Add(-11 * time.Hour),
			wantRows: "[[2000]]",
		},
		{
			name:     "a checkpoint name with a quote and a backslash",
			spec:     `{"chart_type": "stat", "calculations": [{"name": "quoted", "collection": "spans", "op": "avg", "field": "checkpoint.it's a\\b"}]}`,
			from:     f.day.Add(-13 * time.Hour),
			to:       f.day.Add(-11 * time.Hour),
			wantRows: "[[1000]]",
		},
		{
			name:     "a field op over no rows is null",
			spec:     `{"chart_type": "stat", "calculations": [{"name": "slowest", "collection": "http", "op": "max", "field": "duration"}]}`,
			wantRows: "[[<nil>]]",
		},
		{
			name: "a custom field as a breakdown and a filter",
			spec: `{"chart_type": "table_categorical", "breakdowns": ["custom.plan"],
				"filters": {"condition": {"key_name": "custom.plan", "operator": "in", "values": [{"text": "pro"}]}},
				"calculations": [{"name": "checkouts", "collection": "custom_events", "op": "count"}]}`,
			from:     f.recent.Add(-time.Hour),
			to:       f.recent.Add(time.Hour),
			wantRows: "[[pro 2]]",
		},
		{
			name: "a custom breakdown over two collections has one row for rows without the field",
			spec: `{"chart_type": "table_categorical", "breakdowns": ["custom.seats"],
				"calculations": [{"name": "checkouts", "collection": "custom_events", "op": "count"}, {"name": "events", "collection": "events", "op": "count"}]}`,
			from:     f.recent.Add(-time.Hour),
			to:       f.recent.Add(time.Hour),
			wantRows: "[[3 1 1] [<nil> 3 3]]",
		},
	}
	// The subtests only read the seeded rows, so they run in parallel.
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			from, to, timezone := f.day.Add(-time.Hour), f.day.Add(5*time.Hour), "Asia/Kolkata"
			if !test.from.IsZero() {
				from, to = test.from, test.to
			}
			if test.timezone != "" {
				timezone = test.timezone
			}
			var controls *dynamicquery.ExprTree
			if test.controls != "" {
				controls = controlsFilter(t, test.controls)
			}
			result, err := RunDashboardTileQuery(f.ctx, th.ChConn, f.teamID, f.appID, tileSpec(t, test.spec), controls, from, to, timezone)
			if err != nil {
				t.Fatalf("RunDashboardTileQuery: %v", err)
			}
			if got := fmt.Sprint(result.Rows); got != test.wantRows {
				t.Errorf("rows = %s, want %s", got, test.wantRows)
			}
			if test.wantTotal != "" && fmt.Sprint(result.Total) != test.wantTotal {
				t.Errorf("total = %v, want %s", result.Total, test.wantTotal)
			}
			if test.wantTotal == "" && result.Total != nil {
				t.Errorf("total = %v, want none", result.Total)
			}
			if (test.wantBucket == nil) != (result.Bucket == nil) || (test.wantBucket != nil && *test.wantBucket != *result.Bucket) {
				t.Errorf("bucket = %v, want %v", result.Bucket, test.wantBucket)
			}
		})
	}

	t.Run("a control on a field that is not a control", func(t *testing.T) {
		t.Parallel()
		_, err := RunDashboardTileQuery(f.ctx, th.ChConn, f.teamID, f.appID, tileSpec(t, versionTaps), controlsFilter(t, "os_name:in:android"), f.day, f.day.Add(time.Hour), "UTC")
		var filterErr *dynamicquery.ValidationError
		if !errors.As(err, &filterErr) {
			t.Errorf("err = %v, want a ValidationError", err)
		}
	})

	t.Run("a breakdown on a field with different types across collections", func(t *testing.T) {
		t.Parallel()
		_, err := RunDashboardTileQuery(f.ctx, th.ChConn, f.teamID, f.appID, tileSpec(t, `{"chart_type": "table_categorical", "breakdowns": ["custom.plan"],
			"calculations": [{"name": "checkouts", "collection": "custom_events", "op": "count"}, {"name": "spans", "collection": "spans", "op": "count"}]}`),
			nil, f.recent.Add(-time.Hour), f.recent.Add(time.Hour), "UTC")
		var specErr *DashboardTileSpecError
		if !errors.As(err, &specErr) || !strings.Contains(specErr.Message, `which has a different type in collection "spans"`) {
			t.Errorf("err = %v, want a spec error", err)
		}
	})

	collection := func(name string) *DashboardCollection {
		collection, _ := FindDashboardCollection(name)
		return collection
	}

	t.Run("fields shared by collections", func(t *testing.T) {
		t.Parallel()
		collections := []*DashboardCollection{collection("custom_events"), collection("errors")}
		fields, truncated, err := GetDashboardTileFields(f.ctx, th.ChConn, f.teamID, f.appID, collections, nil, "", false, true)
		if err != nil {
			t.Fatalf("GetDashboardTileFields: %v", err)
		}
		byName := map[string]DashboardTileField{}
		for _, field := range fields {
			byName[field.Name] = field
			if field.NamePrefix != "" {
				t.Errorf("field %s has name prefix %q, want none for collections without prefix fields", field.Name, field.NamePrefix)
			}
		}
		if _, ok := byName["event_name"]; ok || truncated {
			t.Errorf("fields = %v, truncated = %v; want shared fields only and no truncation", fields, truncated)
		}
		if field := byName["custom.plan"]; !field.Breakdown || !field.Control || field.Group != "Custom Attributes" {
			t.Errorf("custom.plan = %+v; want Custom Attributes group, breakdown and control enabled", field)
		}
		if groups := DashboardTileFieldGroups(fields); groups[len(groups)-1] != "Custom Attributes" {
			t.Errorf("field groups = %v, want Custom last", groups)
		}

		searched, _, err := GetDashboardTileFields(f.ctx, th.ChConn, f.teamID, f.appID, collections, nil, "nothing-matches", false, true)
		if err != nil || slices.ContainsFunc(searched, func(field DashboardTileField) bool { return field.Name == "custom.plan" }) {
			t.Errorf("fields for a search with no matches = %v, %v; want no custom fields", searched, err)
		}
		if _, _, err := GetDashboardTileFields(f.ctx, th.ChConn, f.teamID, f.appID, nil, nil, "", false, true); err == nil {
			t.Errorf("GetDashboardTileFields without collections: err = nil, want an error")
		}
	})

	t.Run("fields with a name prefix", func(t *testing.T) {
		t.Parallel()
		for name, want := range map[string]string{
			"http":  "[request_header=request_header. response_header=response_header.]",
			"spans": "[checkpoint=checkpoint.]",
		} {
			fields, _, err := GetDashboardTileFields(f.ctx, th.ChConn, f.teamID, f.appID, []*DashboardCollection{collection(name)}, nil, "", false, true)
			if err != nil {
				t.Fatalf("GetDashboardTileFields for %s: %v", name, err)
			}
			prefixed := []string{}
			for _, field := range fields {
				if field.NamePrefix != "" {
					prefixed = append(prefixed, field.Name+"="+field.NamePrefix)
				}
			}
			if fmt.Sprint(prefixed) != want {
				t.Errorf("%s fields with a name prefix = %v, want %s", name, prefixed, want)
			}
		}
	})

	t.Run("field values", func(t *testing.T) {
		t.Parallel()
		gestures, spans := collection("gestures"), collection("spans")
		suggest := func(collections []*DashboardCollection, field string, limit int) (string, bool, error) {
			values, err := SuggestDashboardTileFieldValues(f.ctx, th.ChConn, f.teamID, f.appID, collections, field, dynamicquery.ValueRequest{Limit: limit}, false, true)
			texts := []string{}
			for _, value := range values.Values {
				texts = append(texts, value.Text)
			}
			return strings.Join(texts, " "), values.Truncated, err
		}

		if got, truncated, err := suggest([]*DashboardCollection{gestures}, "version_name", 1); err != nil || strings.Contains(got, " ") || !truncated {
			t.Errorf("values with a limit of 1 = %s, truncated %v, %v; want one value and truncated", got, truncated, err)
		}
		if got, _, err := suggest([]*DashboardCollection{gestures, spans}, "version_name", 0); err != nil || got != "2.4.0 2.3.1" {
			t.Errorf("values over two collections = %s, %v; want the app's versions once each and not 9.9.9", got, err)
		}
		if got, _, err := suggest([]*DashboardCollection{collection("custom_events"), collection("errors")}, "custom.plan", 0); err != nil || got != "free pro" {
			t.Errorf("custom.plan values = %s, %v; want free and pro", got, err)
		}

		for _, test := range []struct {
			name        string
			collections []*DashboardCollection
			field       string
		}{
			{"no collection", nil, "version_name"},
			{"field missing from a collection", []*DashboardCollection{gestures, spans}, "event_name"},
			{"field without values to pick", []*DashboardCollection{gestures}, "session_id"},
		} {
			_, _, err := suggest(test.collections, test.field, 0)
			var specErr *DashboardTileSpecError
			if !errors.As(err, &specErr) {
				t.Errorf("%s: err = %v, want a DashboardTileSpecError", test.name, err)
			}
		}
	})
}
