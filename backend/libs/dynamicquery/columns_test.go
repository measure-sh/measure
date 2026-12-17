package dynamicquery

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func values(texts ...string) []Value {
	out := make([]Value, len(texts))
	for i, text := range texts {
		out[i] = Value{Text: text}
	}
	return out
}

func TestColumnsBind(t *testing.T) {
	clickHouse := &Columns{Dialect: DialectClickHouse, ByKey: map[string]Column{
		"text":       {Expr: "t"},
		"uuid":       {Expr: "u", Kind: ColumnUUID},
		"texts":      {Expr: "ts", Kind: ColumnTextArray},
		"uuids":      {Expr: "us", Kind: ColumnUUIDArray},
		"enum":       {Expr: "e", Kind: ColumnEnumCodes, Codes: map[string]int{"low": 1, "high": 2}},
		"predicates": {Expr: "", Kind: ColumnPredicates, Predicates: map[string]string{"a": "p1", "b": "p2"}},
		"number":     {Expr: "n", Kind: ColumnNumber},
		"bool":       {Expr: "b", Kind: ColumnBool},
	}}
	postgres := &Columns{Dialect: DialectPostgres, ByKey: map[string]Column{
		"text":   {Expr: "t"},
		"uuid":   {Expr: "u", Kind: ColumnUUID},
		"enum":   {Expr: "e", Kind: ColumnEnumCodes, Codes: map[string]int{"low": 1}},
		"number": {Expr: "n", Kind: ColumnNumber},
	}}
	noDialect := &Columns{ByKey: map[string]Column{"uuid": {Expr: "u", Kind: ColumnUUID}}}

	id := "3f2b8c1e-0000-4000-8000-00000000000a"
	upperID := strings.ToUpper(id)
	nilID := uuid.Nil.String()
	idValue := uuid.MustParse(id)

	tests := []struct {
		name      string
		columns   *Columns
		key       string
		operator  Operator
		texts     []string
		wantSQL   string
		wantArgs  string
		wantError string
	}{
		{name: "text in", columns: clickHouse, key: "text", operator: OperatorIn, texts: []string{"a", "b"}, wantSQL: "t in ?", wantArgs: "[[a b]]"},
		{name: "text not in", columns: clickHouse, key: "text", operator: OperatorNotIn, texts: []string{"a"}, wantSQL: "t not in ?", wantArgs: "[[a]]"},
		{name: "text contains escapes wildcards", columns: clickHouse, key: "text", operator: OperatorContains, texts: []string{"5%_"}, wantSQL: "t ilike ?", wantArgs: `[%5\%\_%]`},
		{name: "text not contains", columns: clickHouse, key: "text", operator: OperatorNotContains, texts: []string{"a"}, wantSQL: "t not ilike ?", wantArgs: "[%a%]"},
		{name: "text starts with", columns: clickHouse, key: "text", operator: OperatorStartsWith, texts: []string{"a"}, wantSQL: "t ilike ?", wantArgs: "[a%]"},
		{name: "text ends with", columns: clickHouse, key: "text", operator: OperatorEndsWith, texts: []string{"a"}, wantSQL: "t ilike ?", wantArgs: "[%a]"},
		{name: "text refuses a comparison", columns: clickHouse, key: "text", operator: OperatorGt, texts: []string{"a"}, wantError: `Key "text" cannot be filtered with "gt"`},
		{name: "postgres text in", columns: postgres, key: "text", operator: OperatorIn, texts: []string{"a"}, wantSQL: "t = any(?)", wantArgs: "[[a]]"},
		{name: "postgres text not in", columns: postgres, key: "text", operator: OperatorNotIn, texts: []string{"a"}, wantSQL: "t <> all(?)", wantArgs: "[[a]]"},

		{name: "clickhouse uuid in", columns: clickHouse, key: "uuid", operator: OperatorIn, texts: []string{id}, wantSQL: "u in ?", wantArgs: fmt.Sprint([]any{[]uuid.UUID{idValue}})},
		{name: "clickhouse uuid not in", columns: clickHouse, key: "uuid", operator: OperatorNotIn, texts: []string{id}, wantSQL: "u not in ?", wantArgs: fmt.Sprint([]any{[]uuid.UUID{idValue}})},
		{name: "clickhouse uuid is set compares to the nil uuid", columns: clickHouse, key: "uuid", operator: OperatorIsSet, wantSQL: "u <> ?", wantArgs: "[" + nilID + "]"},
		{name: "clickhouse uuid is not set", columns: clickHouse, key: "uuid", operator: OperatorIsNotSet, wantSQL: "u = ?", wantArgs: "[" + nilID + "]"},
		{name: "uuid refuses text", columns: clickHouse, key: "uuid", operator: OperatorIn, texts: []string{"nope"}, wantError: `Key "uuid" takes uuid values, got "nope"`},
		{name: "uuid refuses a text operator", columns: clickHouse, key: "uuid", operator: OperatorContains, texts: []string{id}, wantError: `cannot be filtered with "contains"`},
		{name: "postgres uuid compares as canonical text", columns: postgres, key: "uuid", operator: OperatorIn, texts: []string{upperID}, wantSQL: "u::text = any(?)", wantArgs: "[[" + id + "]]"},
		{name: "postgres uuid not in", columns: postgres, key: "uuid", operator: OperatorNotIn, texts: []string{id}, wantSQL: "u::text <> all(?)", wantArgs: "[[" + id + "]]"},
		{name: "postgres uuid is set", columns: postgres, key: "uuid", operator: OperatorIsSet, wantSQL: "u::text <> ?", wantArgs: "[" + nilID + "]"},
		{name: "postgres uuid is not set", columns: postgres, key: "uuid", operator: OperatorIsNotSet, wantSQL: "u::text = ?", wantArgs: "[" + nilID + "]"},
		{name: "postgres uuid refuses text", columns: postgres, key: "uuid", operator: OperatorIn, texts: []string{"nope"}, wantError: `takes uuid values`},
		{name: "postgres uuid refuses a text operator", columns: postgres, key: "uuid", operator: OperatorContains, texts: []string{id}, wantError: `cannot be filtered with "contains"`},
		{name: "a uuid column needs a dialect", columns: noDialect, key: "uuid", operator: OperatorIn, texts: []string{id}, wantError: `cannot be filtered with "in"`},

		{name: "text array in", columns: clickHouse, key: "texts", operator: OperatorIn, texts: []string{"a", "b"}, wantSQL: "hasAny(ts, ?)", wantArgs: "[[a b]]"},
		{name: "text array not in", columns: clickHouse, key: "texts", operator: OperatorNotIn, texts: []string{"a"}, wantSQL: "not hasAny(ts, ?)", wantArgs: "[[a]]"},
		{name: "text array contains", columns: clickHouse, key: "texts", operator: OperatorContains, texts: []string{"a_"}, wantSQL: "arrayExists(value -> value ilike ?, ts)", wantArgs: `[%a\_%]`},
		{name: "text array not contains", columns: clickHouse, key: "texts", operator: OperatorNotContains, texts: []string{"a"}, wantSQL: "not arrayExists(value -> value ilike ?, ts)", wantArgs: "[%a%]"},
		{name: "text array starts with", columns: clickHouse, key: "texts", operator: OperatorStartsWith, texts: []string{"a"}, wantSQL: "arrayExists(value -> value ilike ?, ts)", wantArgs: "[a%]"},
		{name: "text array ends with", columns: clickHouse, key: "texts", operator: OperatorEndsWith, texts: []string{"a"}, wantSQL: "arrayExists(value -> value ilike ?, ts)", wantArgs: "[%a]"},
		{name: "text array refuses a comparison", columns: clickHouse, key: "texts", operator: OperatorEq, texts: []string{"a"}, wantError: `cannot be filtered with "eq"`},

		{name: "uuid array in casts the bound ids", columns: clickHouse, key: "uuids", operator: OperatorIn, texts: []string{id}, wantSQL: "hasAny(us, cast(?, 'Array(UUID)'))", wantArgs: fmt.Sprint([]any{[]uuid.UUID{idValue}})},
		{name: "uuid array not in", columns: clickHouse, key: "uuids", operator: OperatorNotIn, texts: []string{id}, wantSQL: "not hasAny(us, cast(?, 'Array(UUID)'))", wantArgs: fmt.Sprint([]any{[]uuid.UUID{idValue}})},
		{name: "uuid array is set", columns: clickHouse, key: "uuids", operator: OperatorIsSet, wantSQL: "arrayExists(value -> value <> toUUID(?), us)", wantArgs: "[" + nilID + "]"},
		{name: "uuid array is not set", columns: clickHouse, key: "uuids", operator: OperatorIsNotSet, wantSQL: "has(us, toUUID(?))", wantArgs: "[" + nilID + "]"},
		{name: "uuid array refuses text", columns: clickHouse, key: "uuids", operator: OperatorIn, texts: []string{"nope"}, wantError: `takes uuid values`},
		{name: "uuid array refuses a text operator", columns: clickHouse, key: "uuids", operator: OperatorContains, texts: []string{id}, wantError: `cannot be filtered with "contains"`},

		{name: "enum in binds the codes", columns: clickHouse, key: "enum", operator: OperatorIn, texts: []string{"high", "low"}, wantSQL: "e in ?", wantArgs: "[[2 1]]"},
		{name: "enum not in", columns: clickHouse, key: "enum", operator: OperatorNotIn, texts: []string{"low"}, wantSQL: "e not in ?", wantArgs: "[[1]]"},
		{name: "postgres enum in", columns: postgres, key: "enum", operator: OperatorIn, texts: []string{"low"}, wantSQL: "e = any(?)", wantArgs: "[[1]]"},
		{name: "enum refuses an unknown value", columns: clickHouse, key: "enum", operator: OperatorIn, texts: []string{"mid"}, wantError: `Key "enum" has no value "mid"`},
		{name: "enum refuses a text operator", columns: clickHouse, key: "enum", operator: OperatorContains, texts: []string{"low"}, wantError: `cannot be filtered with "contains"`},

		{name: "predicates in", columns: clickHouse, key: "predicates", operator: OperatorIn, texts: []string{"a", "b"}, wantSQL: "(p1 or p2)", wantArgs: "[]"},
		{name: "predicates eq", columns: clickHouse, key: "predicates", operator: OperatorEq, texts: []string{"a"}, wantSQL: "(p1)", wantArgs: "[]"},
		{name: "predicates not in", columns: clickHouse, key: "predicates", operator: OperatorNotIn, texts: []string{"a", "b"}, wantSQL: "not (p1 or p2)", wantArgs: "[]"},
		{name: "predicates refuse an unknown value", columns: clickHouse, key: "predicates", operator: OperatorIn, texts: []string{"c"}, wantError: `Key "predicates" has no value "c"`},
		{name: "predicates refuse a presence operator", columns: clickHouse, key: "predicates", operator: OperatorIsSet, wantError: `cannot be filtered with "is_set"`},

		{name: "number comparison", columns: clickHouse, key: "number", operator: OperatorGte, texts: []string{"500"}, wantSQL: "n >= ?", wantArgs: "[500]"},
		{name: "number not equal", columns: clickHouse, key: "number", operator: OperatorNeq, texts: []string{"1.5"}, wantSQL: "n != ?", wantArgs: "[1.5]"},
		{name: "number in", columns: clickHouse, key: "number", operator: OperatorIn, texts: []string{"200", "204"}, wantSQL: "n in ?", wantArgs: "[[200 204]]"},
		{name: "number not in", columns: clickHouse, key: "number", operator: OperatorNotIn, texts: []string{"200"}, wantSQL: "n not in ?", wantArgs: "[[200]]"},
		{name: "postgres number in", columns: postgres, key: "number", operator: OperatorIn, texts: []string{"200"}, wantSQL: "n = any(?)", wantArgs: "[[200]]"},
		{name: "number is set", columns: clickHouse, key: "number", operator: OperatorIsSet, wantSQL: "n is not null", wantArgs: "[]"},
		{name: "number is not set", columns: clickHouse, key: "number", operator: OperatorIsNotSet, wantSQL: "n is null", wantArgs: "[]"},
		{name: "number keeps a large unsigned integer exact", columns: clickHouse, key: "number", operator: OperatorEq, texts: []string{"18446744073709551615"}, wantSQL: "n = ?", wantArgs: "[18446744073709551615]"},
		{name: "number refuses words", columns: clickHouse, key: "number", operator: OperatorEq, texts: []string{"abc"}, wantError: `Key "number" takes a number, got "abc"`},
		{name: "number refuses a text operator", columns: clickHouse, key: "number", operator: OperatorContains, texts: []string{"1"}, wantError: `cannot be filtered with "contains"`},

		{name: "bool eq", columns: clickHouse, key: "bool", operator: OperatorEq, texts: []string{"true"}, wantSQL: "b = ?", wantArgs: "[true]"},
		{name: "bool eq false", columns: clickHouse, key: "bool", operator: OperatorEq, texts: []string{"false"}, wantSQL: "b = ?", wantArgs: "[false]"},
		{name: "bool refuses words", columns: clickHouse, key: "bool", operator: OperatorEq, texts: []string{"maybe"}, wantError: `takes true or false, got "maybe"`},
		{name: "bool refuses other operators", columns: clickHouse, key: "bool", operator: OperatorNeq, texts: []string{"true"}, wantError: `cannot be filtered with "neq"`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stmt, err := test.columns.Bind(Condition{KeyName: test.key, Operator: test.operator, Values: values(test.texts...)})
			if test.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantError) {
					t.Fatalf("want error containing %q, got %v", test.wantError, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("bind: %v", err)
			}
			defer stmt.Close()

			if got := stmt.String(); got != test.wantSQL {
				t.Errorf("\n got %s\nwant %s", got, test.wantSQL)
			}
			if got := fmt.Sprint(stmt.Args()); got != test.wantArgs {
				t.Errorf("\n got %s\nwant %s", got, test.wantArgs)
			}
		})
	}

	t.Run("a key the columns do not have is not supported", func(t *testing.T) {
		_, err := clickHouse.Bind(Condition{KeyName: "missing", Operator: OperatorIn, Values: values("a")})
		if !errors.Is(err, ErrKeyNotSupported) || !strings.Contains(err.Error(), `"missing"`) {
			t.Errorf("want ErrKeyNotSupported naming the key, got %v", err)
		}
	})
}

func TestSharedTablesBindTheirKinds(t *testing.T) {
	tests := []struct {
		name    string
		columns *Columns
		key     string
		kind    ColumnKind
	}{
		{"events session id", EventsColumns, "session_id", ColumnUUID},
		{"events user id", EventsColumns, "user_id", ColumnText},
		{"events foldable flag", EventsColumns, "device_is_foldable", ColumnBool},
		{"spans version name", SpansColumns, "version_name", ColumnText},
		{"bug reports patch id", BugReportsColumns, "patch_id", ColumnUUID},
		{"app filters country", AppFiltersColumns, "country", ColumnText},
		{"span filters patch id", SpanFiltersColumns, "patch_id", ColumnUUID},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			column, ok := test.columns.ByKey[test.key]
			if !ok || column.Kind != test.kind || column.Expr == "" {
				t.Errorf("want a %v column with an expression, got %+v (found %v)", test.kind, column, ok)
			}
			if test.columns.Dialect != DialectClickHouse {
				t.Errorf("want the ClickHouse dialect, got %v", test.columns.Dialect)
			}
		})
	}
}
