package dynamicquery

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/leporo/sqlf"
)

// fakeCustomBinder records each call and returns a marker fragment naming the
// conditions it received.
type fakeCustomBinder struct {
	calls []string
}

func (b *fakeCustomBinder) Bind(operator LogicalOperator, conditions []Condition) (*sqlf.Stmt, error) {
	keyNames := make([]string, len(conditions))
	for i, condition := range conditions {
		keyNames[i] = condition.KeyName
	}
	b.calls = append(b.calls, fmt.Sprintf("%s %v", operator, keyNames))
	return sqlf.New("custom ?", strings.Join(keyNames, ",")), nil
}

func TestBindTree(t *testing.T) {
	columns := &Columns{Dialect: DialectClickHouse, ByKey: map[string]Column{
		"version_name": {Expr: "version_name"},
		"os_name":      {Expr: "os_name"},
	}}

	tests := []struct {
		name     string
		exprTree *ExprTree
		wantSQL  string
		wantArgs string
		// wantCalls lists the calls to the custom binder, each as the group's
		// operator and its key names.
		wantCalls string
	}{
		{
			name: "groups and children are parenthesized",
			exprTree: &ExprTree{LogicalOperator: LogicalOr, Children: []ExprTree{
				*leafExprTree("version_name", OperatorIn, "1.0", "1.1"),
				{LogicalOperator: LogicalAnd, Children: []ExprTree{
					*leafExprTree("os_name", OperatorIn, "android"),
					*leafExprTree("version_name", OperatorContains, "2"),
				}},
			}},
			wantSQL:   "((version_name in ?) or (((os_name in ?) and (version_name ilike ?))))",
			wantArgs:  "[[1.0 1.1] [android] %2%]",
			wantCalls: "[]",
		},
		{
			name:      "a leaf condition is not wrapped",
			exprTree:  leafExprTree("os_name", OperatorIn, "ios"),
			wantSQL:   "os_name in ?",
			wantArgs:  "[[ios]]",
			wantCalls: "[]",
		},
		{
			name: "a mixed group appends the batch of custom conditions after the other children",
			exprTree: &ExprTree{LogicalOperator: LogicalAnd, Children: []ExprTree{
				*leafExprTree("custom.plan", OperatorIn, "pro"),
				*leafExprTree("version_name", OperatorIn, "1.2.0"),
				*leafExprTree("custom.retries", OperatorGt, "9"),
			}},
			wantSQL:   "((version_name in ?) and (custom ?))",
			wantArgs:  "[[1.2.0] custom.plan,custom.retries]",
			wantCalls: "[and [custom.plan custom.retries]]",
		},
		{
			name: "a nested group gets its own binder call",
			exprTree: &ExprTree{LogicalOperator: LogicalAnd, Children: []ExprTree{
				*leafExprTree("custom.plan", OperatorIn, "pro"),
				{LogicalOperator: LogicalOr, Children: []ExprTree{
					*leafExprTree("custom.coupon", OperatorIsSet),
					*leafExprTree("custom.retries", OperatorGt, "9"),
				}},
			}},
			wantSQL:   "((((custom ?))) and (custom ?))",
			wantArgs:  "[custom.coupon,custom.retries custom.plan]",
			wantCalls: "[or [custom.coupon custom.retries] and [custom.plan]]",
		},
		{
			name: "a group of custom conditions is the batch alone",
			exprTree: &ExprTree{LogicalOperator: LogicalOr, Children: []ExprTree{
				*leafExprTree("custom.plan", OperatorIn, "pro"),
				*leafExprTree("custom.retries", OperatorGt, "9"),
			}},
			wantSQL:   "((custom ?))",
			wantArgs:  "[custom.plan,custom.retries]",
			wantCalls: "[or [custom.plan custom.retries]]",
		},
		{
			name:      "a custom leaf at the root is a binder call with one condition",
			exprTree:  leafExprTree("custom.plan", OperatorIn, "pro"),
			wantSQL:   "custom ?",
			wantArgs:  "[custom.plan]",
			wantCalls: "[and [custom.plan]]",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			binder := &fakeCustomBinder{}
			stmt, err := BindTree(test.exprTree, columns, binder)
			if err != nil {
				t.Fatalf("bind tree: %v", err)
			}
			defer stmt.Close()
			mustEqual(t, "sql", stmt.String(), test.wantSQL)
			mustEqual(t, "args", stmt.Args(), test.wantArgs)
			mustEqual(t, "binder calls", binder.calls, test.wantCalls)
		})
	}

	refused := []struct {
		name     string
		exprTree *ExprTree
		binder   CustomGroupBinder
	}{
		{"custom keys require a custom binder", &ExprTree{LogicalOperator: LogicalAnd, Children: []ExprTree{*leafExprTree("custom.plan", OperatorIn, "pro")}}, nil},
		{"a refused child fails the group", &ExprTree{LogicalOperator: LogicalAnd, Children: []ExprTree{
			*leafExprTree("os_name", OperatorIn, "ios"),
			*leafExprTree("missing", OperatorIn, "x"),
		}}, nil},
		{"a custom binder error fails the group", &ExprTree{LogicalOperator: LogicalAnd, Children: []ExprTree{*leafExprTree("custom.missing", OperatorIn, "x")}}, testBinder()},
	}
	for _, test := range refused {
		t.Run(test.name, func(t *testing.T) {
			if _, err := BindTree(test.exprTree, columns, test.binder); !errors.Is(err, ErrKeyNotSupported) {
				t.Errorf("want ErrKeyNotSupported, got %v", err)
			}
		})
	}
}

func TestEscapeLikeWildcards(t *testing.T) {
	if got := EscapeLikeWildcards(`100% _sure\`); got != `100\% \_sure\\` {
		t.Errorf("want the wildcards turned off, got %q", got)
	}
}
