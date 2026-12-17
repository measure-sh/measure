package filter

import (
	"strings"
	"testing"

	"backend/libs/dynamicquery"

	"github.com/google/uuid"
	"github.com/leporo/sqlf"
)

var testColumns = &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
	"version_name": {Expr: "version_name"},
	"patch_id":     {Expr: "patch_id", Kind: dynamicquery.ColumnUUID},
}}

var testEntity = Entity{
	Source: dynamicquery.Source{
		Columns: testColumns,
	},
	Name: "test",
	Keys: []Key{
		{Field: dynamicquery.Field{Name: "version_name", ValueType: dynamicquery.ValueTypeString, Operators: dynamicquery.AllowedOperatorsFor(dynamicquery.ValueTypeString), ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample}},
		{Field: dynamicquery.Field{Name: "patch_id", ValueType: dynamicquery.ValueTypeUUID, Operators: dynamicquery.AllowedOperatorsFor(dynamicquery.ValueTypeUUID), ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample}},
	},
}

// testFilters is a request already parsed and validated, the state
// Predicate expects.
func testFilters(exprTree *dynamicquery.ExprTree) *Filter {
	return &Filter{
		AppID:    uuid.New(),
		Entity:   testEntity,
		ExprTree: exprTree,
	}
}

func TestPredicate(t *testing.T) {
	tests := []struct {
		name     string
		exprTree *dynamicquery.ExprTree
		want     string
		wantArgs int
	}{
		{
			name:     "one condition is what its entity wrote",
			exprTree: leafExprTree("version_name", dynamicquery.OperatorIn, "1.2.0"),
			want:     "version_name in ?",
			wantArgs: 1,
		},
		{
			name:     "a list is one bound argument rather than one each",
			exprTree: leafExprTree("version_name", dynamicquery.OperatorIn, "1.2.0", "1.1.9"),
			want:     "version_name in ?",
			wantArgs: 1,
		},
		{
			name:     "matching a fragment",
			exprTree: leafExprTree("version_name", dynamicquery.OperatorContains, "beta"),
			want:     "version_name ilike ?",
			wantArgs: 1,
		},
		{
			name:     "an operator with no condition values still binds the presence sentinel",
			exprTree: leafExprTree("patch_id", dynamicquery.OperatorIsSet),
			want:     "patch_id <> ?",
			wantArgs: 1,
		},
		{
			name: "a group joins its children with its own operator",
			exprTree: &dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
				*leafExprTree("patch_id", dynamicquery.OperatorIsSet),
				*leafExprTree("version_name", dynamicquery.OperatorIn, "1.2.0"),
			}},
			want:     "((patch_id <> ?) and (version_name in ?))",
			wantArgs: 2,
		},
		{
			name: "a group inside a group keeps its own meaning",
			exprTree: &dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
				*leafExprTree("version_name", dynamicquery.OperatorIn, "1.2.0"),
				{LogicalOperator: dynamicquery.LogicalOr, Children: []dynamicquery.ExprTree{
					*leafExprTree("patch_id", dynamicquery.OperatorIsSet),
					*leafExprTree("version_name", dynamicquery.OperatorIn, "9.9.9"),
				}},
			}},
			want: "((version_name in ?) and (((patch_id <> ?) or (version_name in ?))))",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			predicate, err := testFilters(test.exprTree).Predicate(nil)
			if err != nil {
				t.Fatalf("Predicate failed: %v", err)
			}
			defer predicate.Close()

			if got := predicate.String(); got != test.want {
				t.Errorf("\n got %s\nwant %s", got, test.want)
			}
			if test.wantArgs > 0 && len(predicate.Args()) != test.wantArgs {
				t.Errorf("want %d arguments, got %d: %v", test.wantArgs, len(predicate.Args()), predicate.Args())
			}
		})
	}
}

// The predicate is joined with AND, so without grouping this becomes
// "app_id = ? AND a OR b" and matches rows outside the requested app.
func TestPredicateWrapsAGroupAgainstWhatItIsJoinedTo(t *testing.T) {
	exprTree := &dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalOr, Children: []dynamicquery.ExprTree{
		*leafExprTree("version_name", dynamicquery.OperatorIn, "1.2.0"),
		*leafExprTree("patch_id", dynamicquery.OperatorIsSet),
	}}

	predicate, err := testFilters(exprTree).Predicate(nil)
	if err != nil {
		t.Fatalf("Predicate failed: %v", err)
	}
	defer predicate.Close()

	written := predicate.String()
	if !strings.HasPrefix(written, "(") || !strings.HasSuffix(written, ")") {
		t.Errorf("want the whole group wrapped, got %s", written)
	}

	query := sqlf.PostgreSQL.From("rows").Select("*").Where("app_id = ?", "an-app")
	defer query.Close()
	query.Where(written, predicate.Args()...)

	if !strings.Contains(query.String(), "WHERE app_id = $1 AND ((") {
		t.Errorf("want the group joined whole, got %s", query.String())
	}
}

func TestPredicateRefusesAKeyTheEntityDoesNotHave(t *testing.T) {
	_, err := testFilters(leafExprTree("mapping_type", dynamicquery.OperatorIn, "dsym")).Predicate(nil)
	if err == nil {
		t.Fatal("expected a key the entity does not have to be refused")
	}
	if !strings.Contains(err.Error(), "mapping_type") {
		t.Errorf("expected the key to be named, got %q", err.Error())
	}
}

func TestPredicateOnAnotherColumns(t *testing.T) {
	exprTree := &dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
		*leafExprTree("version_name", dynamicquery.OperatorIn, "1.2.0"),
		*leafExprTree("patch_id", dynamicquery.OperatorIsSet),
	}}

	rollupColumns := &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
		"version_name": {Expr: "b.version_name"},
		"patch_id":     {Expr: "patch_id", Kind: dynamicquery.ColumnUUID},
	}}

	predicate, err := testFilters(exprTree).Predicate(rollupColumns)
	if err != nil {
		t.Fatalf("Predicate failed: %v", err)
	}
	defer predicate.Close()

	written := predicate.String()
	if !strings.Contains(written, "b.version_name in ?") {
		t.Errorf("want the passed columns' SQL for the key it names, got %s", written)
	}
	if !strings.Contains(written, "patch_id <>") {
		t.Errorf("want the other key still written, got %s", written)
	}
}
