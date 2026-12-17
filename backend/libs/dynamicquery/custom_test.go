package dynamicquery

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestCustomFieldNames(t *testing.T) {
	tests := []struct {
		name     string
		exprTree *ExprTree
		want     string
	}{
		{"an empty tree has no names", nil, "[]"},
		{"keys without the prefix are left out", leafExprTree("version_name", OperatorIn, "1.2.0"), "[]"},
		{"the prefix alone is not a name", leafExprTree("custom.", OperatorIsSet), "[]"},
		{"nested groups give each name once in the order of first use", &ExprTree{LogicalOperator: LogicalAnd, Children: []ExprTree{
			*leafExprTree("custom.plan", OperatorIn, "pro"),
			*leafExprTree("version_name", OperatorIn, "1.2.0"),
			{LogicalOperator: LogicalOr, Children: []ExprTree{
				*leafExprTree("custom.is_premium", OperatorEq, "true"),
				*leafExprTree("custom.plan", OperatorNotIn, "free"),
			}},
		}}, "[plan is_premium]"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mustEqual(t, "names", CustomFieldNames(test.exprTree), test.want)
		})
	}
}

func TestCustomField(t *testing.T) {
	tests := []struct {
		valueType     ValueType
		wantMode      ValueSuggestionMode
		wantOperators []Operator
		wantEnum      []string
	}{
		{ValueTypeString, ValueSuggestionModeSample, AllowedOperatorsFor(ValueTypeString), nil},
		{ValueTypeInt64, ValueSuggestionModeNone, AllowedOperatorsFor(ValueTypeInt64), nil},
		{ValueTypeFloat64, ValueSuggestionModeNone, AllowedOperatorsFor(ValueTypeFloat64), nil},
		{ValueTypeBool, ValueSuggestionModeFullList, []Operator{OperatorEq, OperatorIsSet, OperatorIsNotSet}, []string{"true", "false"}},
	}
	for _, test := range tests {
		t.Run(string(test.valueType), func(t *testing.T) {
			field := CustomField("plan", test.valueType)
			if field.Name != "custom.plan" || field.ValueType != test.valueType {
				t.Errorf("want the prefixed name and the type, got %+v", field)
			}
			if field.ValueSuggestionMode != test.wantMode {
				t.Errorf("want mode %q, got %q", test.wantMode, field.ValueSuggestionMode)
			}
			if !slices.Equal(field.Operators, test.wantOperators) {
				t.Errorf("want operators %v, got %v", test.wantOperators, field.Operators)
			}
			if !slices.Equal(field.EnumValues, test.wantEnum) {
				t.Errorf("want enum values %v, got %v", test.wantEnum, field.EnumValues)
			}
		})
	}

	t.Run("the shared operator table is not changed", func(t *testing.T) {
		CustomField("plan", ValueTypeBool)
		if want := []Operator{OperatorEq}; !slices.Equal(AllowedOperatorsFor(ValueTypeBool), want) {
			t.Errorf("want %v, got %v", want, AllowedOperatorsFor(ValueTypeBool))
		}
	})

	t.Run("every stored type has a field type", func(t *testing.T) {
		for stored, valueType := range customValueTypes {
			if string(valueType) != stored {
				t.Errorf("want stored type %q to read as the same value type, got %q", stored, valueType)
			}
		}
	})
}

func TestListCustomFields(t *testing.T) {
	ctx := context.Background()
	source := Source{CustomKeySource: &CustomKeySource{Table: "attrs", IDColumn: "id"}}

	t.Run("a source without custom keys lists nothing", func(t *testing.T) {
		conn := &fakeConn{}
		fields, truncated, err := Source{}.ListCustomFields(ctx, conn, testTeamID, testAppID, []string{"custom.plan"}, "", 10)
		if fields != nil || truncated || err != nil || len(conn.queries) != 0 {
			t.Errorf("want nothing and no query, got %v %v %v", fields, truncated, err)
		}
	})

	t.Run("requested names missing from the list are resolved once and appended", func(t *testing.T) {
		conn := &fakeConn{replies: []fakeReply{
			{rows: [][]any{{"plan", "string"}}},
			{rows: [][]any{{"retries", "int64"}}},
		}}

		fields, truncated, err := source.ListCustomFields(ctx, conn, testTeamID, testAppID,
			[]string{"custom.plan", "custom.retries", "custom.retries", "version_name"}, "", 1)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		mustEqual(t, "names", fieldNames(fields), []string{"custom.plan", "custom.retries"})
		if truncated {
			t.Error("want the list complete")
		}
		if len(conn.queries) != 2 {
			t.Fatalf("want the listing and one lookup by name, got %d queries", len(conn.queries))
		}
		mustEqual(t, "looked up names", conn.queries[1].args[2], []string{"retries"})
	})

	t.Run("names already listed are not looked up", func(t *testing.T) {
		conn := &fakeConn{replies: []fakeReply{{rows: [][]any{{"plan", "string"}}}}}
		if _, _, err := source.ListCustomFields(ctx, conn, testTeamID, testAppID, []string{"custom.plan"}, "", 10); err != nil {
			t.Fatalf("list: %v", err)
		}
		if len(conn.queries) != 1 {
			t.Errorf("want one query, got %d", len(conn.queries))
		}
	})

	t.Run("truncation of the listing is reported", func(t *testing.T) {
		conn := &fakeConn{replies: []fakeReply{{rows: [][]any{{"a", "string"}, {"b", "string"}}}}}
		fields, truncated, err := source.ListCustomFields(ctx, conn, testTeamID, testAppID, nil, "", 1)
		if err != nil || !truncated || len(fields) != 1 {
			t.Errorf("want one field and a truncated list, got %v %v %v", fields, truncated, err)
		}
	})

	t.Run("a failed read is returned", func(t *testing.T) {
		for _, replies := range [][]fakeReply{{{err: errFakeQuery}}, {{}, {err: errFakeQuery}}} {
			conn := &fakeConn{replies: replies}
			if _, _, err := source.ListCustomFields(ctx, conn, testTeamID, testAppID, []string{"custom.gone"}, "", 10); !errors.Is(err, errFakeQuery) {
				t.Errorf("want the cause, got %v", err)
			}
		}
	})
}

func TestFindCustomField(t *testing.T) {
	ctx := context.Background()
	source := Source{CustomKeySource: &CustomKeySource{Table: "attrs", IDColumn: "id"}}

	t.Run("a stored key is found", func(t *testing.T) {
		conn := &fakeConn{replies: []fakeReply{{rows: [][]any{{"plan", "string"}}}}}
		field, found, err := source.FindCustomField(ctx, conn, testTeamID, testAppID, "custom.plan")
		if err != nil || !found || field.Name != "custom.plan" {
			t.Errorf("want custom.plan found, got %+v %v %v", field, found, err)
		}
	})

	t.Run("a key nobody reported is not found", func(t *testing.T) {
		_, found, err := source.FindCustomField(ctx, &fakeConn{}, testTeamID, testAppID, "custom.gone")
		if err != nil || found {
			t.Errorf("want not found, got %v %v", found, err)
		}
	})

	t.Run("a fixed key or a source without custom keys is not read", func(t *testing.T) {
		conn := &fakeConn{}
		_, fixed, _ := source.FindCustomField(ctx, conn, testTeamID, testAppID, "version_name")
		_, noSource, _ := Source{}.FindCustomField(ctx, conn, testTeamID, testAppID, "custom.plan")
		if fixed || noSource || len(conn.queries) != 0 {
			t.Errorf("want not found without a query, got %v %v %d", fixed, noSource, len(conn.queries))
		}
	})

	t.Run("a failed read is returned", func(t *testing.T) {
		conn := &fakeConn{replies: []fakeReply{{err: errFakeQuery}}}
		if _, _, err := source.FindCustomField(ctx, conn, testTeamID, testAppID, "custom.plan"); !errors.Is(err, errFakeQuery) {
			t.Errorf("want the cause, got %v", err)
		}
	})
}
