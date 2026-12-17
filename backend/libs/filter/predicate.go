package filter

import (
	"errors"

	"backend/libs/dynamicquery"

	"github.com/leporo/sqlf"
)

// Predicate turns the filter into a boolean SQL expression and its bind values.
// The caller can use it in a WHERE, HAVING, or any other SQL clause:
//
//	predicate, err := flt.Predicate(nil)
//	defer predicate.Close()
//	stmt.Where(predicate.String(), predicate.Args()...)
//
// A nil columns binds against the entity's own table; a query against a
// rollup or another table passes that table's Columns.
func (flt *Filter) Predicate(columns *dynamicquery.Columns) (*sqlf.Stmt, error) {
	if flt.ExprTree == nil {
		return nil, errors.New("Filter expression is empty")
	}
	if columns == nil {
		columns = flt.Entity.Columns
	}

	var customBinder dynamicquery.CustomGroupBinder
	if flt.Entity.CustomKeySource != nil {
		customBinder = &dynamicquery.CustomBinder{
			Source:       *flt.Entity.CustomKeySource,
			Scope:        flt.customKeyScope(),
			FieldsByName: keyFields(flt.Entity.Keys),
		}
	}

	return dynamicquery.BindTree(flt.ExprTree, columns, customBinder)
}
