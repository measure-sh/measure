package dynamicquery

import (
	"strings"

	"github.com/leporo/sqlf"
)

// CustomGroupBinder binds the custom-field conditions of one filter group at
// once, so sibling conditions share one scan of the attribute table.
type CustomGroupBinder interface {
	Bind(operator LogicalOperator, conditions []Condition) (*sqlf.Stmt, error)
}

// BindTree turns a filter tree into a boolean SQL expression and its bind
// values. Conditions on fixed fields bind against columns. Conditions on
// custom fields bind through customBinder; a nil customBinder binds them
// against columns, which reports them as not supported.
//
// Custom-field children are bound after the other children; position inside
// an and/or group carries no meaning.
func BindTree(node *ExprTree, columns *Columns, customBinder CustomGroupBinder) (*sqlf.Stmt, error) {
	isCustom := func(condition *Condition) bool {
		return customBinder != nil && condition != nil && strings.HasPrefix(condition.KeyName, CustomKeyPrefix)
	}

	if !node.IsGroup() {
		if isCustom(node.Condition) {
			return customBinder.Bind(LogicalAnd, []Condition{*node.Condition})
		}
		return columns.Bind(*node.Condition)
	}

	children := make([]*sqlf.Stmt, 0, len(node.Children))
	customBatch := []Condition{}
	for i := range node.Children {
		child := &node.Children[i]
		if isCustom(child.Condition) {
			customBatch = append(customBatch, *child.Condition)
			continue
		}
		converted, err := BindTree(child, columns, customBinder)
		if err != nil {
			return nil, err
		}
		children = append(children, converted)
	}
	if len(customBatch) > 0 {
		converted, err := customBinder.Bind(node.LogicalOperator, customBatch)
		if err != nil {
			return nil, err
		}
		children = append(children, converted)
	}

	return joinGroup(node.LogicalOperator, children), nil
}

// Each child and the group itself are wrapped in parentheses so the group
// stays intact when joined to the surrounding query. Without the outer pair,
// "app_id = ? and a or b" becomes "(app_id = ? and a) or b", which can match
// another app's rows.
func joinGroup(operator LogicalOperator, children []*sqlf.Stmt) *sqlf.Stmt {
	var text strings.Builder
	args := []any{}

	text.WriteString("(")
	for i, child := range children {
		if i > 0 {
			text.WriteString(" ")
			text.WriteString(operator.String())
			text.WriteString(" ")
		}
		text.WriteString("(")
		text.WriteString(child.String())
		text.WriteString(")")
		args = append(args, child.Args()...)
	}
	text.WriteString(")")

	return sqlf.New(text.String(), args...)
}

// EscapeLikeWildcards escapes the wildcards of a LIKE pattern, so a search for
// a percent sign matches a percent sign and not every row.
func EscapeLikeWildcards(text string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(text)
}
