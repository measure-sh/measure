package dynamicquery

import (
	"strings"
	"testing"
)

func TestCheckArity(t *testing.T) {
	tests := []struct {
		operator  Operator
		count     int
		wantError string
	}{
		{OperatorIn, 3, ""},
		{OperatorIn, 0, `operator "in" needs at least 1 value(s), got 0`},
		{OperatorEq, 1, ""},
		{OperatorEq, 2, `operator "eq" needs exactly 1 value(s), got 2`},
		{OperatorIsSet, 0, ""},
		{OperatorIsSet, 1, `operator "is_set" needs exactly 0 value(s), got 1`},
		{OperatorBetween, 2, ""},
		{OperatorBetween, 1, `operator "between" needs exactly 2 value(s), got 1`},
		{Operator("nope"), 1, `unknown operator "nope"`},
	}
	for _, test := range tests {
		t.Run(string(test.operator), func(t *testing.T) {
			err := checkArity(test.operator, test.count)
			if test.wantError == "" {
				if err != nil {
					t.Errorf("want no error, got %v", err)
				}
				return
			}
			if err == nil || err.Error() != test.wantError {
				t.Errorf("want %q, got %v", test.wantError, err)
			}
		})
	}
}

func TestOperatorTablesAgree(t *testing.T) {
	for valueType, operators := range operatorsByValueType {
		for _, operator := range operators {
			if !operator.Valid() {
				t.Errorf("value type %q offers %q, which has no arity", valueType, operator)
			}
		}
	}

	t.Run("text match operators are the ones taking a fragment", func(t *testing.T) {
		for _, operator := range []Operator{OperatorContains, OperatorNotContains, OperatorStartsWith, OperatorEndsWith} {
			if !isTextMatch(operator) {
				t.Errorf("want %q a text match", operator)
			}
		}
		for _, operator := range []Operator{OperatorIn, OperatorEq, OperatorBefore} {
			if isTextMatch(operator) {
				t.Errorf("want %q not a text match", operator)
			}
		}
	})

	t.Run("number types", func(t *testing.T) {
		for valueType := range operatorsByValueType {
			want := !strings.Contains("string enum uuid bool datetime", string(valueType))
			if valueType.IsNumber() != want {
				t.Errorf("%q: want IsNumber %v", valueType, want)
			}
		}
	})

	t.Run("logical operators", func(t *testing.T) {
		if !LogicalAnd.Valid() || !LogicalOr.Valid() || LogicalOperator("xor").Valid() || LogicalOperator("").Valid() {
			t.Error("want only and and or valid")
		}
		if LogicalOr.String() != "or" {
			t.Errorf("want or, got %q", LogicalOr.String())
		}
	})
}
