package dynamicquery

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestNarrowEnumValues(t *testing.T) {
	field := Field{Name: "kind", EnumValues: []string{"ProGuard", "dsym", "r8", "proto"}}

	tests := []struct {
		name          string
		request       ValueRequest
		want          []string
		wantTruncated bool
	}{
		{"all values", ValueRequest{}, []string{"ProGuard", "dsym", "r8", "proto"}, false},
		{"a search ignores case", ValueRequest{Search: "PRO"}, []string{"ProGuard", "proto"}, false},
		{"a search matching nothing", ValueRequest{Search: "zzz"}, []string{}, false},
		{"a limit cuts the list", ValueRequest{Limit: 2}, []string{"ProGuard", "dsym"}, true},
		{"a limit equal to the count keeps the list whole", ValueRequest{Limit: 4}, []string{"ProGuard", "dsym", "r8", "proto"}, false},
		{"a search is cut by the limit too", ValueRequest{Search: "pro", Limit: 1}, []string{"ProGuard"}, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			list := narrowEnumValues(field, test.request)
			texts := []string{}
			for _, value := range list.Values {
				texts = append(texts, value.Text)
			}
			mustEqual(t, "values", texts, test.want)
			if list.Truncated != test.wantTruncated {
				t.Errorf("want truncated %v, got %v", test.wantTruncated, list.Truncated)
			}
		})
	}

	t.Run("a limit of zero or less means the default", func(t *testing.T) {
		many := Field{EnumValues: make([]string, DefaultValueLimit+1)}
		for _, limit := range []int{0, -1} {
			list := narrowEnumValues(many, ValueRequest{Limit: limit})
			if len(list.Values) != DefaultValueLimit || !list.Truncated {
				t.Errorf("limit %d: want %d values and a cut, got %d %v", limit, DefaultValueLimit, len(list.Values), list.Truncated)
			}
		}
	})
}

func TestSourceSuggestValues(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	events := ValueSource{
		Table:       "events",
		Columns:     &Columns{Dialect: DialectClickHouse, ByKey: map[string]Column{"user_id": {Expr: "uid"}, "session_id": {Expr: "sid", Kind: ColumnUUID}, "tags": {Expr: "tags", Kind: ColumnTextArray}, "ids": {Expr: "ids", Kind: ColumnUUIDArray}}},
		RecencyExpr: "max(timestamp)",
		TimeColumn:  "timestamp",
		ExtraScope:  "type in ('exception')",
	}
	rollup := ValueSource{
		Table:       "app_filters",
		Columns:     &Columns{Dialect: DialectClickHouse, ByKey: map[string]Column{"os_name": {Expr: "os_name"}, "user_id": {Expr: "rollup_uid"}}},
		RecencyExpr: "max(end_of_month)",
	}
	source := Source{
		ValueSources:    []ValueSource{rollup, events},
		CustomKeySource: &CustomKeySource{Table: "attrs", IDColumn: "id"},
	}
	sample := func(name string) Field {
		return Field{Name: name, ValueType: ValueTypeString, ValueSuggestionMode: ValueSuggestionModeSample}
	}

	t.Run("an enum field lists its own values without a read", func(t *testing.T) {
		field := Field{Name: "kind", ValueType: ValueTypeEnum, ValueSuggestionMode: ValueSuggestionModeFullList, EnumValues: []string{"a", "b"}}
		list, err := source.SuggestValues(ctx, nil, nil, testTeamID, testAppID, field, ValueRequest{Search: "b"})
		if err != nil {
			t.Fatalf("suggest: %v", err)
		}
		mustEqual(t, "values", list.Values, []Value{{Text: "b"}})
	})

	t.Run("a typed-in field is refused with a message naming the key", func(t *testing.T) {
		field := Field{Name: "file_size", ValueSuggestionMode: ValueSuggestionModeNone}
		_, err := source.SuggestValues(ctx, nil, nil, testTeamID, testAppID, field, ValueRequest{})
		if err == nil || !strings.Contains(err.Error(), `Key "file_size" takes typed-in values only`) {
			t.Errorf("want the typed-in refusal, got %v", err)
		}
	})

	t.Run("a custom field reads through the custom key source", func(t *testing.T) {
		conn := &fakeConn{replies: []fakeReply{{rows: [][]any{{"pro", now}}}}}
		list, err := source.SuggestValues(ctx, nil, conn, testTeamID, testAppID, CustomField("plan", ValueTypeString), ValueRequest{})
		if err != nil {
			t.Fatalf("suggest: %v", err)
		}
		mustEqual(t, "values", list.Values, []Value{{Text: "pro"}})
		if !strings.Contains(conn.queries[0].query, "FROM attrs") {
			t.Errorf("want the attribute table read, got %s", conn.queries[0].query)
		}
	})

	t.Run("a key with no source is not supported", func(t *testing.T) {
		for _, name := range []string{"missing", "custom.plan"} {
			src := Source{ValueSources: source.ValueSources}
			_, err := src.SuggestValues(ctx, nil, &fakeConn{}, testTeamID, testAppID, sample(name), ValueRequest{})
			if !errors.Is(err, ErrKeyNotSupported) {
				t.Errorf("%s: want ErrKeyNotSupported, got %v", name, err)
			}
		}
	})

	t.Run("a rollup source without a time column reads the whole table", func(t *testing.T) {
		conn := &fakeConn{}
		if _, err := source.SuggestValues(ctx, nil, conn, testTeamID, testAppID, sample("os_name"), ValueRequest{Search: "a_"}); err != nil {
			t.Fatalf("suggest: %v", err)
		}
		want := "SELECT os_name as suggested_value, max(end_of_month) as recency FROM app_filters" +
			" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND os_name <> '' AND os_name ilike ?" +
			" GROUP BY suggested_value ORDER BY recency desc, suggested_value LIMIT ?"
		if got := conn.queries[0].query; got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
		mustEqual(t, "args", conn.queries[0].args, []any{testTeamID, testAppID, `%a\_%`, DefaultValueLimit + 1})
	})

	t.Run("the first source with the key answers it", func(t *testing.T) {
		conn := &fakeConn{}
		if _, err := source.SuggestValues(ctx, nil, conn, testTeamID, testAppID, sample("user_id"), ValueRequest{}); err != nil {
			t.Fatalf("suggest: %v", err)
		}
		if !strings.Contains(conn.queries[0].query, "rollup_uid") {
			t.Errorf("want the rollup to answer, got %s", conn.queries[0].query)
		}
	})

	t.Run("a raw table is windowed and scoped", func(t *testing.T) {
		conn := &fakeConn{}
		if _, err := source.SuggestValues(ctx, nil, conn, testTeamID, testAppID, sample("session_id"), ValueRequest{}); err != nil {
			t.Fatalf("suggest: %v", err)
		}
		want := "SELECT toString(sid) as suggested_value, max(timestamp) as recency FROM events" +
			" WHERE team_id = toUUID(?) AND app_id = toUUID(?) AND timestamp >= ? AND type in ('exception')" +
			" AND toString(sid) <> ? GROUP BY suggested_value ORDER BY recency desc, suggested_value LIMIT ?"
		if got := conn.queries[0].query; got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
		args := conn.queries[0].args
		if start, ok := args[2].(time.Time); !ok || start.UTC().Minute() != 0 || time.Since(start) < 30*24*time.Hour {
			t.Errorf("want the window start on the hour, at least 30 days back, got %v", args[2])
		}
		if args[3] != uuid.Nil.String() {
			t.Errorf("want the nil uuid left out, got %v", args[3])
		}
	})

	t.Run("array columns suggest each element", func(t *testing.T) {
		tests := []struct {
			key      string
			wantFrom string
			wantTest string
		}{
			{"tags", "events ARRAY JOIN tags AS array_value", "array_value <> ''"},
			{"ids", "events ARRAY JOIN ids AS array_value", "toString(array_value) <> ?"},
		}
		for _, test := range tests {
			conn := &fakeConn{}
			if _, err := source.SuggestValues(ctx, nil, conn, testTeamID, testAppID, sample(test.key), ValueRequest{}); err != nil {
				t.Fatalf("%s: suggest: %v", test.key, err)
			}
			query := conn.queries[0].query
			if !strings.Contains(query, "FROM "+test.wantFrom) || !strings.Contains(query, test.wantTest) {
				t.Errorf("%s: want %q and %q in %s", test.key, test.wantFrom, test.wantTest, query)
			}
		}
	})

	t.Run("a failed read wraps the cause", func(t *testing.T) {
		conn := &fakeConn{replies: []fakeReply{{err: errFakeQuery}}}
		_, err := source.SuggestValues(ctx, nil, conn, testTeamID, testAppID, sample("os_name"), ValueRequest{})
		if !errors.Is(err, errFakeQuery) || !strings.Contains(err.Error(), `Failed to read the values of key "os_name"`) {
			t.Errorf("want the key and the cause, got %v", err)
		}
	})

	t.Run("version suggestions put the latest release first after applying the limit", func(t *testing.T) {
		versions := ValueSource{
			Table:       "app_filters",
			Columns:     &Columns{Dialect: DialectClickHouse, ByKey: map[string]Column{"version_name": {Expr: "v"}}},
			RecencyExpr: "max(end_of_month)",
		}
		conn := &fakeConn{replies: []fakeReply{{rows: [][]any{{"1.2.0", now}, {"1.10.0", now}, {"9.9.9", now}}}}}
		list, err := Source{ValueSources: []ValueSource{versions}}.SuggestValues(ctx, nil, conn, testTeamID, testAppID, sample("version_name"), ValueRequest{Limit: 2})
		if err != nil {
			t.Fatalf("suggest: %v", err)
		}
		mustEqual(t, "values", list.Values, []Value{{Text: "1.10.0"}, {Text: "1.2.0"}})
		if !list.Truncated {
			t.Error("want the list truncated")
		}
	})
}

func TestReadSuggestedValuesReportsReadErrors(t *testing.T) {
	key := Field{Name: "os_name"}
	t.Run("a row that cannot be read", func(t *testing.T) {
		rows := &fakeRows{rows: [][]any{{"a", "not a time"}}}
		_, err := readSuggestedValues(rows, key, 5)
		if err == nil || !strings.Contains(err.Error(), "into a time") {
			t.Errorf("want the scan error, got %v", err)
		}
	})
	t.Run("a cursor that fails", func(t *testing.T) {
		rows := &fakeRows{err: errFakeQuery}
		_, err := readSuggestedValues(rows, key, 5)
		if !errors.Is(err, errFakeQuery) {
			t.Errorf("want the cause, got %v", err)
		}
	})
}
