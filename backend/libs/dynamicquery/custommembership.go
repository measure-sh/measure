package dynamicquery

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/leporo/sqlf"
)

var comparisonSQL = map[Operator]string{
	OperatorEq:  "=",
	OperatorNeq: "!=",
	OperatorGt:  ">",
	OperatorGte: ">=",
	OperatorLt:  "<",
	OperatorLte: "<=",
}

// customConditionMatch describes which attribute rows satisfy a condition.
// For negated conditions, sql matches the offending rows and negated tells
// the caller to exclude their IDs.
type customConditionMatch struct {
	rawName string
	sql     string
	args    []any
	negated bool
}

// Values are stored as text, so numeric comparisons cast them to the key's
// type.
func matchCustomCondition(key Field, condition Condition) (customConditionMatch, error) {
	rawName := strings.TrimPrefix(key.Name, CustomKeyPrefix)
	storedType := string(key.ValueType)

	// An attribute rewritten under a new type keeps its old rows, so the
	// presence test matches on the key alone and ignores the type.
	presence := func(negated bool) (customConditionMatch, error) {
		return customConditionMatch{rawName: rawName, sql: "key = ?", args: []any{rawName}, negated: negated}, nil
	}
	// A value comparison only applies to rows of the key's current type.
	typed := func(negated bool, valueComparison string, valueArgs ...any) (customConditionMatch, error) {
		return customConditionMatch{
			rawName: rawName,
			sql:     "key = ? and type = ?" + valueComparison,
			args:    append([]any{rawName, storedType}, valueArgs...),
			negated: negated,
		}, nil
	}

	switch condition.Operator {
	case OperatorIsSet:
		return presence(false)
	case OperatorIsNotSet:
		return presence(true)
	}

	switch key.ValueType {
	case ValueTypeString:
		switch condition.Operator {
		case OperatorIn:
			return typed(false, " and value in ?", condition.TextValues())
		case OperatorNotIn:
			return typed(true, " and value in ?", condition.TextValues())
		case OperatorContains:
			return typed(false, " and value ilike ?", "%"+EscapeLikeWildcards(condition.TextValue())+"%")
		case OperatorNotContains:
			return typed(true, " and value ilike ?", "%"+EscapeLikeWildcards(condition.TextValue())+"%")
		case OperatorStartsWith:
			return typed(false, " and value ilike ?", EscapeLikeWildcards(condition.TextValue())+"%")
		case OperatorEndsWith:
			return typed(false, " and value ilike ?", "%"+EscapeLikeWildcards(condition.TextValue()))
		}

	case ValueTypeInt64:
		if condition.Operator == OperatorNeq {
			number, err := condition.IntegerValue()
			if err != nil {
				return customConditionMatch{}, err
			}
			return typed(true, " and toInt64OrNull(value) = ?", number)
		}
		if comparison, ok := comparisonSQL[condition.Operator]; ok {
			number, err := condition.IntegerValue()
			if err != nil {
				return customConditionMatch{}, err
			}
			return typed(false, " and toInt64OrNull(value) "+comparison+" ?", number)
		}

	case ValueTypeFloat64:
		if condition.Operator == OperatorNeq {
			number, err := condition.FloatValue()
			if err != nil {
				return customConditionMatch{}, err
			}
			return typed(true, " and toFloat64OrNull(value) = ?", number)
		}
		if comparison, ok := comparisonSQL[condition.Operator]; ok {
			number, err := condition.FloatValue()
			if err != nil {
				return customConditionMatch{}, err
			}
			return typed(false, " and toFloat64OrNull(value) "+comparison+" ?", number)
		}

	case ValueTypeBool:
		if condition.Operator == OperatorEq {
			yes, err := condition.BoolValue()
			if err != nil {
				return customConditionMatch{}, err
			}
			text := "false"
			if yes {
				text = "true"
			}
			return typed(false, " and value = ?", text)
		}
	}

	return customConditionMatch{}, fmt.Errorf("Key %q cannot be filtered with %q", condition.KeyName, condition.Operator)
}

// CustomKeyScope is the request context a custom-field binding queries with.
// The version lists mirror app version conditions already present in the
// filter. A custom field binding may use it to reduce scans.
type CustomKeyScope struct {
	TeamID       uuid.UUID
	AppID        uuid.UUID
	From         time.Time
	To           time.Time
	VersionNames [][]string
	VersionCodes [][]string
}

// CustomBinder binds the conditions on the custom fields of Source.
type CustomBinder struct {
	Source       CustomKeySource
	Scope        CustomKeyScope
	FieldsByName map[string]Field
}

const customAttrScope = " where team_id = toUUID(?) and app_id = toUUID(?)" +
	" and timestamp >= ? and timestamp <= ?"

// Every membership subquery scans only the rows its subject owns.
func (b *CustomBinder) scopeSQL() string {
	if b.Source.ExtraScope == "" {
		return customAttrScope
	}
	return customAttrScope + " and " + b.Source.ExtraScope
}

// Bind turns one group's conditions on the source's custom keys into a
// membership subquery. Multiple conditions are evaluated with countIf over
// one grouped query, so the attribute table is scanned once for the group.
func (b *CustomBinder) Bind(operator LogicalOperator, conditions []Condition) (*sqlf.Stmt, error) {
	matches := make([]customConditionMatch, len(conditions))
	for i, condition := range conditions {
		key, found := b.FieldsByName[condition.KeyName]
		if !found {
			return nil, fmt.Errorf("%w: %q", ErrKeyNotSupported, condition.KeyName)
		}
		match, err := matchCustomCondition(key, condition)
		if err != nil {
			return nil, err
		}
		matches[i] = match
	}

	if len(matches) == 1 {
		text, args := b.single(matches[0])
		return sqlf.New(text, args...), nil
	}
	if operator == LogicalAnd {
		return b.allOf(matches), nil
	}
	return b.anyOf(matches), nil
}

// allOf builds the membership query for AND conditions.
// Positive conditions require a matching row; negated conditions require
// zero matching (offending) rows.
func (b *CustomBinder) allOf(matches []customConditionMatch) *sqlf.Stmt {
	anyPositive := slices.ContainsFunc(matches, func(match customConditionMatch) bool {
		return !match.negated
	})

	if anyPositive {
		// With at least one positive condition, every matching ID must appear in the
		// grouped result. Negated conditions can therefore be expressed as zero
		// offending rows.
		having, havingArgs := countIfHaving(matches, " and ", func(match customConditionMatch) string {
			if match.negated {
				return " = 0"
			}
			return " > 0"
		})
		text, args := b.grouped("in", matches, having, havingArgs)
		return sqlf.New(text, args...)
	}

	// When every condition is negated, find IDs that violate any condition and
	// exclude them. IDs with no attribute rows never enter the subquery and
	// therefore remain matched.
	having, havingArgs := countIfHaving(matches, " or ", func(customConditionMatch) string {
		return " > 0"
	})
	text, args := b.grouped("not in", matches, having, havingArgs)
	return sqlf.New(text, args...)
}

// anyOf builds the membership query for OR conditions.
// Positive conditions can share a grouped query; negated conditions stay
// as separate NOT IN branches.
func (b *CustomBinder) anyOf(matches []customConditionMatch) *sqlf.Stmt {
	// Separate positive and negated conditions because they have different
	// membership semantics when combined with OR.
	positives := []customConditionMatch{}
	for _, match := range matches {
		if !match.negated {
			positives = append(positives, match)
		}
	}

	var text strings.Builder
	args := []any{}
	appendPart := func(partText string, partArgs []any) {
		if text.Len() > 0 {
			text.WriteString(" or ")
		}
		text.WriteString(partText)
		args = append(args, partArgs...)
	}

	// Multiple positive conditions can share one grouped query.
	if len(positives) >= 2 {
		having, havingArgs := countIfHaving(positives, " or ", func(customConditionMatch) string {
			return " > 0"
		})
		appendPart(b.grouped("in", positives, having, havingArgs))
	} else if len(positives) == 1 {
		// A single positive condition does not need GROUP BY/HAVING.
		appendPart(b.single(positives[0]))
	}

	// Keep negated conditions as NOT IN branches. A grouped attribute query
	// cannot represent IDs with no attribute rows, which must still satisfy
	// a negated condition.
	for _, match := range matches {
		if match.negated {
			appendPart(b.single(match))
		}
	}

	return sqlf.New(text.String(), args...)
}

// versionConditions writes the scope's version lists as subquery conditions to
// reduce the rows scanned.
func (b *CustomBinder) versionConditions() (string, []any) {
	var text strings.Builder
	args := []any{}
	for _, names := range b.Scope.VersionNames {
		text.WriteString(" and tupleElement(app_version, 1) in ?")
		args = append(args, names)
	}
	for _, codes := range b.Scope.VersionCodes {
		text.WriteString(" and tupleElement(app_version, 2) in ?")
		args = append(args, codes)
	}
	return text.String(), args
}

// A negated condition uses NOT IN so IDs without the attribute also match.
func (b *CustomBinder) single(match customConditionMatch) (string, []any) {
	operator := "in"
	if match.negated {
		operator = "not in"
	}
	versionSQL, versionArgs := b.versionConditions()
	text := b.Source.matchColumn() + " " + operator + " (" +
		"select " + b.Source.IDColumn + " from " + b.Source.Table +
		b.scopeSQL() +
		versionSQL +
		" and " + match.sql +
		")"
	args := []any{b.Scope.TeamID, b.Scope.AppID, b.Scope.From, b.Scope.To}
	args = append(args, versionArgs...)
	args = append(args, match.args...)
	return text, args
}

// grouped evaluates several conditions in one scan; the caller supplies the
// HAVING expression.
func (b *CustomBinder) grouped(operator string, matches []customConditionMatch, having string, havingArgs []any) (string, []any) {
	rawNames := []string{}
	for _, match := range matches {
		if !slices.Contains(rawNames, match.rawName) {
			rawNames = append(rawNames, match.rawName)
		}
	}

	versionSQL, versionArgs := b.versionConditions()
	text := b.Source.matchColumn() + " " + operator + " (" +
		"select " + b.Source.IDColumn + " from " + b.Source.Table +
		b.scopeSQL() +
		versionSQL +
		" and key in ?" +
		" group by " + b.Source.IDColumn +
		" having " + having +
		")"
	args := []any{b.Scope.TeamID, b.Scope.AppID, b.Scope.From, b.Scope.To}
	args = append(args, versionArgs...)
	args = append(args, rawNames)
	args = append(args, havingArgs...)
	return text, args
}

// The suffix says whether a condition requires matches (> 0) or no
// offending matches (= 0).
func countIfHaving(matches []customConditionMatch, joiner string, suffix func(customConditionMatch) string) (string, []any) {
	var having strings.Builder
	args := []any{}
	for i, match := range matches {
		if i > 0 {
			having.WriteString(joiner)
		}
		having.WriteString("countIf(")
		having.WriteString(match.sql)
		having.WriteString(")")
		having.WriteString(suffix(match))
		args = append(args, match.args...)
	}
	return having.String(), args
}
