package dynamicquery

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCustomKeySourceFetchFields(t *testing.T) {
	source := CustomKeySource{Table: "attrs", IDColumn: "id", ExtraScope: "bug_report = true"}
	ctx := context.Background()

	t.Run("keys use the type from their latest write", func(t *testing.T) {
		conn := &fakeConn{replies: []fakeReply{{rows: [][]any{{"plan", "string"}, {"retries", "int64"}, {"ratio", "float64"}, {"premium", "bool"}}}}}

		fields, truncated, err := source.FetchFields(ctx, conn, testTeamID, testAppID, "", 10)
		if err != nil {
			t.Fatalf("fetch fields: %v", err)
		}
		if truncated {
			t.Error("want the list complete")
		}
		mustEqual(t, "names", fieldNames(fields), []string{"custom.plan", "custom.retries", "custom.ratio", "custom.premium"})
		mustEqual(t, "types", []ValueType{fields[0].ValueType, fields[1].ValueType, fields[2].ValueType, fields[3].ValueType},
			[]ValueType{ValueTypeString, ValueTypeInt64, ValueTypeFloat64, ValueTypeBool})

		want := "SELECT key, argMax(type, timestamp) as type FROM attrs" +
			" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND bug_report = true" +
			" GROUP BY key ORDER BY key LIMIT ? settings use_skip_indexes = 0"
		if got := conn.queries[0].query; got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
		mustEqual(t, "args", conn.queries[0].args, []any{testTeamID, testAppID, 11})
	})

	t.Run("search escapes wildcards and matches attribute names", func(t *testing.T) {
		conn := &fakeConn{}
		if _, _, err := source.FetchFields(ctx, conn, testTeamID, testAppID, "p_%", 10); err != nil {
			t.Fatalf("fetch fields: %v", err)
		}
		if !strings.Contains(conn.queries[0].query, "AND key ilike ? GROUP BY") {
			t.Errorf("want the search applied before grouping, got %s", conn.queries[0].query)
		}
		mustEqual(t, "args", conn.queries[0].args, []any{testTeamID, testAppID, `%p\_\%%`, 11})
	})

	t.Run("a list over the limit is truncated and reported", func(t *testing.T) {
		conn := &fakeConn{replies: []fakeReply{{rows: [][]any{{"a", "string"}, {"b", "string"}, {"c", "string"}}}}}
		fields, truncated, err := source.FetchFields(ctx, conn, testTeamID, testAppID, "", 2)
		if err != nil {
			t.Fatalf("fetch fields: %v", err)
		}
		mustEqual(t, "names", fieldNames(fields), []string{"custom.a", "custom.b"})
		if !truncated {
			t.Error("want the cut reported")
		}
	})

	t.Run("an unknown stored type is an error", func(t *testing.T) {
		conn := &fakeConn{replies: []fakeReply{{rows: [][]any{{"plan", "decimal"}}}}}
		_, _, err := source.FetchFields(ctx, conn, testTeamID, testAppID, "", 10)
		if err == nil || !strings.Contains(err.Error(), `Attribute "plan" stores values of unknown type "decimal"`) {
			t.Errorf("want the attribute and its type in the error, got %v", err)
		}
	})

	t.Run("a failed query wraps the cause", func(t *testing.T) {
		conn := &fakeConn{replies: []fakeReply{{err: errFakeQuery}}}
		_, _, err := source.FetchFields(ctx, conn, testTeamID, testAppID, "", 10)
		if !errors.Is(err, errFakeQuery) || !strings.Contains(err.Error(), "Failed to read the user-defined attribute keys") {
			t.Errorf("want the wrapped cause, got %v", err)
		}
	})
}

func TestCustomKeySourceFetchFieldsByName(t *testing.T) {
	source := CustomKeySource{Table: "attrs", IDColumn: "id"}
	ctx := context.Background()

	t.Run("no names reads nothing", func(t *testing.T) {
		conn := &fakeConn{}
		fields, err := source.FetchFieldsByName(ctx, conn, testTeamID, testAppID, nil)
		if err != nil || fields != nil || len(conn.queries) != 0 {
			t.Errorf("want no fields and no query, got %v %v %d", fields, err, len(conn.queries))
		}
	})

	t.Run("names are read in one query", func(t *testing.T) {
		conn := &fakeConn{replies: []fakeReply{{rows: [][]any{{"plan", "string"}}}}}
		fields, err := source.FetchFieldsByName(ctx, conn, testTeamID, testAppID, []string{"plan", "gone"})
		if err != nil {
			t.Fatalf("fetch by name: %v", err)
		}
		mustEqual(t, "names", fieldNames(fields), []string{"custom.plan"})
		want := "SELECT key, argMax(type, timestamp) as type FROM attrs" +
			" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND key in ? GROUP BY key ORDER BY key"
		if got := conn.queries[0].query; got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
		mustEqual(t, "args", conn.queries[0].args, []any{testTeamID, testAppID, []string{"plan", "gone"}})
	})
}

func TestCustomKeySourceSuggestValues(t *testing.T) {
	source := CustomKeySource{Table: "attrs", IDColumn: "id", ExtraScope: "bug_report = true"}
	ctx := context.Background()
	key := CustomField("plan", ValueTypeString)
	now := time.Now()

	t.Run("value suggestions use the key's current type and time window", func(t *testing.T) {
		conn := &fakeConn{replies: []fakeReply{{rows: [][]any{{"pro", now}, {"free", now}}}}}

		list, err := source.SuggestValues(ctx, conn, testTeamID, testAppID, key, ValueRequest{Search: "5%"})
		if err != nil {
			t.Fatalf("suggest values: %v", err)
		}
		mustEqual(t, "values", list.Values, []Value{{Text: "pro"}, {Text: "free"}})
		if list.Truncated {
			t.Error("want the list complete")
		}

		want := "SELECT value, max(timestamp) as recency FROM attrs" +
			" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND timestamp >= ? AND bug_report = true" +
			" AND key = ? AND type = ? AND value <> '' AND value ilike ?" +
			" GROUP BY value ORDER BY recency desc, value LIMIT ?"
		if got := conn.queries[0].query; got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
		args := conn.queries[0].args
		start, ok := args[2].(time.Time)
		if !ok || time.Since(start) < 30*24*time.Hour || time.Since(start) > 30*24*time.Hour+2*time.Hour {
			t.Errorf("want the window to start about 30 days back on the hour, got %v", args[2])
		}
		mustEqual(t, "args", append(args[:2:2], args[3:]...), []any{testTeamID, testAppID, "plan", "string", `%5\%%`, DefaultValueLimit + 1})
	})

	t.Run("one value past the limit marks the list truncated", func(t *testing.T) {
		conn := &fakeConn{replies: []fakeReply{{rows: [][]any{{"a", now}, {"b", now}}}}}
		list, err := source.SuggestValues(ctx, conn, testTeamID, testAppID, key, ValueRequest{Limit: 1})
		if err != nil {
			t.Fatalf("suggest values: %v", err)
		}
		mustEqual(t, "values", list.Values, []Value{{Text: "a"}})
		if !list.Truncated {
			t.Error("want the list truncated")
		}
	})

	t.Run("a failed query wraps the cause", func(t *testing.T) {
		conn := &fakeConn{replies: []fakeReply{{err: errFakeQuery}}}
		_, err := source.SuggestValues(ctx, conn, testTeamID, testAppID, key, ValueRequest{})
		if !errors.Is(err, errFakeQuery) || !strings.Contains(err.Error(), `Failed to read the values of key "custom.plan"`) {
			t.Errorf("want the key and the cause, got %v", err)
		}
	})
}
