package filter

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"backend/libs/dynamicquery"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"
)

var errQueryRecorded = errors.New("query recorded")

// windowStart stands in an expected argument list for the bound start of the
// suggestion window, whose actual value depends on when the test runs.
type windowStart struct{}

// sqlRecorder satisfies driver.Conn through the embedded interface and
// records the one query a fetch function issues before failing it, so a test
// can assert the SQL an entity sends to ClickHouse without a database.
type sqlRecorder struct {
	driver.Conn
	query string
	args  []any
}

func (r *sqlRecorder) Query(ctx context.Context, query string, args ...any) (driver.Rows, error) {
	r.query = query
	// The fetch functions close their statement on return, which recycles the
	// argument slice, so the recorder copies it while the values are intact.
	r.args = slices.Clone(args)
	return nil, errQueryRecorded
}

// The suggestion and key-listing statements below are pinned verbatim: the
// key listing carries `settings use_skip_indexes = 0` and no final, value
// reads carry neither, values order by recency desc then value, and listings
// order by key. The bug reports statements keep the bug_report flag between
// the app scope and the key conditions.
func TestSuggestionSQL(t *testing.T) {
	teamID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	appID := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	ctx := context.Background()

	tests := []struct {
		name     string
		run      func(recorder *sqlRecorder)
		wantSQL  string
		wantArgs []any
	}{
		{
			name: "spans fixed key values read the span_filters rollup by month",
			run: func(recorder *sqlRecorder) {
				byName := IndexKeysByName(SpansEntity.Keys)
				_, _ = SpansEntity.SuggestValues(ctx, nil, recorder, teamID, appID, byName["device_name"].Field, dynamicquery.ValueRequest{Search: "Ph%one_x"})
			},
			wantSQL: "SELECT device_name as suggested_value, max(end_of_month) as recency" +
				" FROM span_filters" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND device_name <> '' AND device_name ilike ?" +
				" GROUP BY suggested_value ORDER BY recency desc, suggested_value LIMIT ?",
			wantArgs: []any{teamID, appID, `%Ph\%one\_x%`, dynamicquery.DefaultValueLimit + 1},
		},
		{
			name: "spans patch id values read the column as text and leave out the nil uuid",
			run: func(recorder *sqlRecorder) {
				byName := IndexKeysByName(SpansEntity.Keys)
				_, _ = SpansEntity.SuggestValues(ctx, nil, recorder, teamID, appID, byName["patch_id"].Field, dynamicquery.ValueRequest{})
			},
			wantSQL: "SELECT toString(patch_id) as suggested_value, max(end_of_month) as recency" +
				" FROM span_filters" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND toString(patch_id) <> ?" +
				" GROUP BY suggested_value ORDER BY recency desc, suggested_value LIMIT ?",
			wantArgs: []any{teamID, appID, uuid.Nil.String(), dynamicquery.DefaultValueLimit + 1},
		},
		{
			name: "bug report fixed key values read the bug_reports table by timestamp",
			run: func(recorder *sqlRecorder) {
				byName := IndexKeysByName(BugReportsEntity.Keys)
				_, _ = BugReportsEntity.SuggestValues(ctx, nil, recorder, teamID, appID, byName["device_name"].Field, dynamicquery.ValueRequest{})
			},
			wantSQL: "SELECT device_name as suggested_value, max(timestamp) as recency" +
				" FROM bug_reports" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND timestamp >= ? AND device_name <> ''" +
				" GROUP BY suggested_value ORDER BY recency desc, suggested_value LIMIT ?",
			wantArgs: []any{teamID, appID, windowStart{}, dynamicquery.DefaultValueLimit + 1},
		},
		{
			name: "bug report patch id values read the column as text and leave out the nil uuid",
			run: func(recorder *sqlRecorder) {
				byName := IndexKeysByName(BugReportsEntity.Keys)
				_, _ = BugReportsEntity.SuggestValues(ctx, nil, recorder, teamID, appID, byName["patch_id"].Field, dynamicquery.ValueRequest{})
			},
			wantSQL: "SELECT toString(patch_id) as suggested_value, max(timestamp) as recency" +
				" FROM bug_reports" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND timestamp >= ? AND toString(patch_id) <> ?" +
				" GROUP BY suggested_value ORDER BY recency desc, suggested_value LIMIT ?",
			wantArgs: []any{teamID, appID, windowStart{}, uuid.Nil.String(), dynamicquery.DefaultValueLimit + 1},
		},
		{
			name: "journey fixed key values read the app_filters rollup by month",
			run: func(recorder *sqlRecorder) {
				byName := IndexKeysByName(JourneysEntity.Keys)
				_, _ = JourneysEntity.SuggestValues(ctx, nil, recorder, teamID, appID, byName["version_name"].Field, dynamicquery.ValueRequest{Search: "1.2"})
			},
			wantSQL: "SELECT tupleElement(app_version, 1) as suggested_value, max(end_of_month) as recency" +
				" FROM app_filters" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND tupleElement(app_version, 1) <> '' AND tupleElement(app_version, 1) ilike ?" +
				" GROUP BY suggested_value ORDER BY recency desc, suggested_value LIMIT ?",
			wantArgs: []any{teamID, appID, "%1.2%", dynamicquery.DefaultValueLimit + 1},
		},
		{
			name: "journey version code values read the second tuple element",
			run: func(recorder *sqlRecorder) {
				byName := IndexKeysByName(JourneysEntity.Keys)
				_, _ = JourneysEntity.SuggestValues(ctx, nil, recorder, teamID, appID, byName["version_code"].Field, dynamicquery.ValueRequest{})
			},
			wantSQL: "SELECT tupleElement(app_version, 2) as suggested_value, max(end_of_month) as recency" +
				" FROM app_filters" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND tupleElement(app_version, 2) <> ''" +
				" GROUP BY suggested_value ORDER BY recency desc, suggested_value LIMIT ?",
			wantArgs: []any{teamID, appID, dynamicquery.DefaultValueLimit + 1},
		},
		{
			name: "session fixed key values read the app_filters rollup by month",
			run: func(recorder *sqlRecorder) {
				byName := IndexKeysByName(SessionsEntity.Keys)
				_, _ = SessionsEntity.SuggestValues(ctx, nil, recorder, teamID, appID, byName["device_name"].Field, dynamicquery.ValueRequest{})
			},
			wantSQL: "SELECT device_name as suggested_value, max(end_of_month) as recency" +
				" FROM app_filters" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND device_name <> ''" +
				" GROUP BY suggested_value ORDER BY recency desc, suggested_value LIMIT ?",
			wantArgs: []any{teamID, appID, dynamicquery.DefaultValueLimit + 1},
		},
		{
			name: "session user id values read the sessions table, one row per id",
			run: func(recorder *sqlRecorder) {
				byName := IndexKeysByName(SessionsEntity.Keys)
				_, _ = SessionsEntity.SuggestValues(ctx, nil, recorder, teamID, appID, byName["user_id"].Field, dynamicquery.ValueRequest{Search: "ana"})
			},
			wantSQL: "SELECT array_value as suggested_value, max(first_event_timestamp) as recency" +
				" FROM sessions ARRAY JOIN user_ids AS array_value" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND first_event_timestamp >= ? AND array_value <> '' AND array_value ilike ?" +
				" GROUP BY suggested_value ORDER BY recency desc, suggested_value LIMIT ?",
			wantArgs: []any{teamID, appID, windowStart{}, "%ana%", dynamicquery.DefaultValueLimit + 1},
		},
		{
			name: "error user id values read the error events only",
			run: func(recorder *sqlRecorder) {
				byName := IndexKeysByName(ErrorsEntity.Keys)
				_, _ = ErrorsEntity.SuggestValues(ctx, nil, recorder, teamID, appID, byName["user_id"].Field, dynamicquery.ValueRequest{})
			},
			wantSQL: "SELECT `attribute.user_id` as suggested_value, max(timestamp) as recency" +
				" FROM events" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND timestamp >= ? AND type in ('exception', 'anr', 'app_hang') AND `attribute.user_id` <> ''" +
				" GROUP BY suggested_value ORDER BY recency desc, suggested_value LIMIT ?",
			wantArgs: []any{teamID, appID, windowStart{}, dynamicquery.DefaultValueLimit + 1},
		},
		{
			name: "error fixed key values read the app_filters rollup by month",
			run: func(recorder *sqlRecorder) {
				byName := IndexKeysByName(ErrorsEntity.Keys)
				_, _ = ErrorsEntity.SuggestValues(ctx, nil, recorder, teamID, appID, byName["device_name"].Field, dynamicquery.ValueRequest{})
			},
			wantSQL: "SELECT device_name as suggested_value, max(end_of_month) as recency" +
				" FROM app_filters" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND device_name <> ''" +
				" GROUP BY suggested_value ORDER BY recency desc, suggested_value LIMIT ?",
			wantArgs: []any{teamID, appID, dynamicquery.DefaultValueLimit + 1},
		},
		{
			name: "error custom key values leave out the bug report rows",
			run: func(recorder *sqlRecorder) {
				_, _ = ErrorsEntity.SuggestValues(ctx, nil, recorder, teamID, appID, CustomKey("plan", dynamicquery.ValueTypeString).Field, dynamicquery.ValueRequest{})
			},
			wantSQL: "SELECT value, max(timestamp) as recency" +
				" FROM user_def_attrs" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND timestamp >= ? AND bug_report = false AND key = ? AND type = ? AND value <> ''" +
				" GROUP BY value ORDER BY recency desc, value LIMIT ?",
			wantArgs: []any{teamID, appID, windowStart{}, "plan", "string", dynamicquery.DefaultValueLimit + 1},
		},
		{
			name: "span custom key values read span_user_def_attrs by key and type",
			run: func(recorder *sqlRecorder) {
				_, _ = SpansEntity.SuggestValues(ctx, nil, recorder, teamID, appID, CustomKey("plan", dynamicquery.ValueTypeString).Field, dynamicquery.ValueRequest{})
			},
			wantSQL: "SELECT value, max(timestamp) as recency" +
				" FROM span_user_def_attrs" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND timestamp >= ? AND key = ? AND type = ? AND value <> ''" +
				" GROUP BY value ORDER BY recency desc, value LIMIT ?",
			wantArgs: []any{teamID, appID, windowStart{}, "plan", "string", dynamicquery.DefaultValueLimit + 1},
		},
		{
			name: "bug report custom key values keep to the rows flagged bug_report",
			run: func(recorder *sqlRecorder) {
				_, _ = BugReportsEntity.SuggestValues(ctx, nil, recorder, teamID, appID, CustomKey("plan", dynamicquery.ValueTypeString).Field, dynamicquery.ValueRequest{Search: "fr", Limit: 3})
			},
			wantSQL: "SELECT value, max(timestamp) as recency" +
				" FROM user_def_attrs" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND timestamp >= ? AND bug_report = true AND key = ? AND type = ? AND value <> '' AND value ilike ?" +
				" GROUP BY value ORDER BY recency desc, value LIMIT ?",
			wantArgs: []any{teamID, appID, windowStart{}, "plan", "string", "%fr%", 4},
		},
		{
			name: "the span custom key listing skips the skip indexes",
			run: func(recorder *sqlRecorder) {
				_, _, _ = SpansEntity.CustomKeySource.FetchFields(ctx, recorder, teamID, appID, "", dynamicquery.CustomKeyLimit)
			},
			wantSQL: "SELECT key, argMax(type, timestamp) as type" +
				" FROM span_user_def_attrs" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?)" +
				" GROUP BY key ORDER BY key LIMIT ? settings use_skip_indexes = 0",
			wantArgs: []any{teamID, appID, dynamicquery.CustomKeyLimit + 1},
		},
		{
			name: "custom key search filters attribute names before applying the limit",
			run: func(recorder *sqlRecorder) {
				_, _, _ = SpansEntity.CustomKeySource.FetchFields(ctx, recorder, teamID, appID, "pl", dynamicquery.CustomKeyLimit)
			},
			wantSQL: "SELECT key, argMax(type, timestamp) as type" +
				" FROM span_user_def_attrs" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND key ilike ?" +
				" GROUP BY key ORDER BY key LIMIT ? settings use_skip_indexes = 0",
			wantArgs: []any{teamID, appID, "%pl%", dynamicquery.CustomKeyLimit + 1},
		},
		{
			name: "the bug report custom key listing keeps to the rows flagged bug_report",
			run: func(recorder *sqlRecorder) {
				_, _, _ = BugReportsEntity.CustomKeySource.FetchFields(ctx, recorder, teamID, appID, "", dynamicquery.CustomKeyLimit)
			},
			wantSQL: "SELECT key, argMax(type, timestamp) as type" +
				" FROM user_def_attrs" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND bug_report = true" +
				" GROUP BY key ORDER BY key LIMIT ? settings use_skip_indexes = 0",
			wantArgs: []any{teamID, appID, dynamicquery.CustomKeyLimit + 1},
		},
		{
			name: "span custom keys resolve by name without a limit or settings",
			run: func(recorder *sqlRecorder) {
				_, _ = SpansEntity.CustomKeySource.FetchFieldsByName(ctx, recorder, teamID, appID, []string{"plan", "retries"})
			},
			wantSQL: "SELECT key, argMax(type, timestamp) as type" +
				" FROM span_user_def_attrs" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND key in ?" +
				" GROUP BY key ORDER BY key",
			wantArgs: []any{teamID, appID, []string{"plan", "retries"}},
		},
		{
			name: "bug report custom keys resolve by name behind the bug_report flag",
			run: func(recorder *sqlRecorder) {
				_, _ = BugReportsEntity.CustomKeySource.FetchFieldsByName(ctx, recorder, teamID, appID, []string{"plan"})
			},
			wantSQL: "SELECT key, argMax(type, timestamp) as type" +
				" FROM user_def_attrs" +
				" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND bug_report = true AND key in ?" +
				" GROUP BY key ORDER BY key",
			wantArgs: []any{teamID, appID, []string{"plan"}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := &sqlRecorder{}
			test.run(recorder)

			if recorder.query != test.wantSQL {
				t.Errorf("\n got %s\nwant %s", recorder.query, test.wantSQL)
			}
			gotArgs := slices.Clone(recorder.args)
			for i, arg := range gotArgs {
				if bound, ok := arg.(time.Time); ok {
					if !bound.Equal(bound.Truncate(time.Hour)) {
						t.Errorf("window start %v is not on the hour", bound)
					}
					if drift := time.Since(bound) - 30*24*time.Hour; drift < 0 || drift > time.Hour+time.Minute {
						t.Errorf("window start %v is not 30 days ago", bound)
					}
					gotArgs[i] = windowStart{}
				}
			}
			if !reflect.DeepEqual(gotArgs, test.wantArgs) {
				t.Errorf("\n got args %#v\nwant args %#v", gotArgs, test.wantArgs)
			}
		})
	}
}
