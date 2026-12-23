package dynamicquery

import (
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/leporo/sqlf"
)

var ErrKeyNotSupported = errors.New("Key not supported by this query")

type ColumnKind int

const (
	ColumnText ColumnKind = iota // zero value, so a literal {Expr: "x"} is a text column
	ColumnUUID
	ColumnTextArray
	ColumnUUIDArray
	ColumnEnumCodes
	ColumnPredicates
	ColumnNumber
	ColumnBool
)

// Column says how one field reads on one table.
type Column struct {
	Expr string
	Kind ColumnKind

	// The integer the column stores each value name as.
	Codes map[string]int

	// The boolean SQL each value name stands for, when the key has no column
	// of its own.
	Predicates map[string]string

	// PredicatesScope is the SQL scope for Predicates on this key. Rows outside
	// the scope match every condition, including in and not_in.
	PredicatesScope string

	// SpansRows indicates that the column's value is computed across multiple rows
	// in a group.
	SpansRows bool
}

// The zero value is no dialect, so every column set names the one it is
// written for.
type Dialect int

const (
	_ Dialect = iota
	DialectClickHouse
	DialectPostgres
)

var listSyntax = map[Dialect]struct{ in, notIn string }{
	DialectClickHouse: {in: " in ?", notIn: " not in ?"},
	DialectPostgres:   {in: " = any(?)", notIn: " <> all(?)"},
}

// Casts a uuid column to text; the column expression replaces %s.
var uuidAsText = map[Dialect]string{
	DialectClickHouse: "toString(%s)",
	DialectPostgres:   "%s::text",
}

// Columns is how the fields of one subject read on one table.
type Columns struct {
	Dialect Dialect
	ByKey   map[string]Column
}

// With returns a copy of the column set with the added columns replacing any
// existing columns with the same keys.
func (columns *Columns) With(added map[string]Column) *Columns {
	byKey := maps.Clone(columns.ByKey)
	maps.Copy(byKey, added)
	return &Columns{Dialect: columns.Dialect, ByKey: byKey}
}

// Bind turns one condition into a boolean SQL expression with the values to
// bind.
func (columns *Columns) Bind(condition Condition) (*sqlf.Stmt, error) {
	col, ok := columns.ByKey[condition.KeyName]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrKeyNotSupported, condition.KeyName)
	}

	switch col.Kind {
	case ColumnText:
		return bindTextColumn(columns.Dialect, col, condition)
	case ColumnUUID:
		switch columns.Dialect {
		case DialectClickHouse:
			return bindClickHouseUUIDColumn(col, condition)
		case DialectPostgres:
			return bindPostgresUUIDColumn(col, condition)
		}
	case ColumnTextArray:
		return bindTextArrayColumn(col, condition)
	case ColumnUUIDArray:
		return bindUUIDArrayColumn(col, condition)
	case ColumnEnumCodes:
		return bindEnumCodesColumn(columns.Dialect, col, condition)
	case ColumnPredicates:
		return bindPredicatesColumn(col, condition)
	case ColumnNumber:
		return bindNumberColumn(columns.Dialect, col, condition)
	case ColumnBool:
		return bindBoolColumn(col, condition)
	}

	return nil, fmt.Errorf("Key %q cannot be filtered with %q", condition.KeyName, condition.Operator)
}

// A number value is bound as an integer when it is one, so a large integer
// keeps its exact value.
func parseNumber(keyName, text string) (any, error) {
	if number, err := strconv.ParseInt(text, 10, 64); err == nil {
		return number, nil
	}
	if number, err := strconv.ParseUint(text, 10, 64); err == nil {
		return number, nil
	}
	if number, err := strconv.ParseFloat(text, 64); err == nil {
		return number, nil
	}
	return nil, fmt.Errorf("Key %q takes a number, got %q", keyName, text)
}

// An unset number column holds null.
func bindNumberColumn(dialect Dialect, col Column, condition Condition) (*sqlf.Stmt, error) {
	switch condition.Operator {
	case OperatorIsSet:
		return sqlf.New(col.Expr + " is not null"), nil
	case OperatorIsNotSet:
		return sqlf.New(col.Expr + " is null"), nil
	}

	numbers := make([]any, len(condition.Values))
	for i, text := range condition.TextValues() {
		number, err := parseNumber(condition.KeyName, text)
		if err != nil {
			return nil, err
		}
		numbers[i] = number
	}

	switch condition.Operator {
	case OperatorIn:
		return sqlf.New(col.Expr+listSyntax[dialect].in, numbers), nil
	case OperatorNotIn:
		return sqlf.New(col.Expr+listSyntax[dialect].notIn, numbers), nil
	}
	if comparison, ok := comparisonSQL[condition.Operator]; ok {
		return sqlf.New(col.Expr+" "+comparison+" ?", numbers[0]), nil
	}

	return nil, fmt.Errorf("Key %q cannot be filtered with %q", condition.KeyName, condition.Operator)
}

func bindBoolColumn(col Column, condition Condition) (*sqlf.Stmt, error) {
	if condition.Operator != OperatorEq {
		return nil, fmt.Errorf("Key %q cannot be filtered with %q", condition.KeyName, condition.Operator)
	}
	yes, err := condition.BoolValue()
	if err != nil {
		return nil, err
	}
	return sqlf.New(col.Expr+" = ?", yes), nil
}

// Every text operator is answered here; which of them a key offers was
// checked during validation.
func bindTextColumn(dialect Dialect, col Column, condition Condition) (*sqlf.Stmt, error) {
	switch condition.Operator {
	case OperatorIn:
		return sqlf.New(col.Expr+listSyntax[dialect].in, condition.TextValues()), nil
	case OperatorNotIn:
		return sqlf.New(col.Expr+listSyntax[dialect].notIn, condition.TextValues()), nil
	case OperatorContains:
		return sqlf.New(col.Expr+" ilike ?", "%"+EscapeLikeWildcards(condition.TextValue())+"%"), nil
	case OperatorNotContains:
		return sqlf.New(col.Expr+" not ilike ?", "%"+EscapeLikeWildcards(condition.TextValue())+"%"), nil
	case OperatorStartsWith:
		return sqlf.New(col.Expr+" ilike ?", EscapeLikeWildcards(condition.TextValue())+"%"), nil
	case OperatorEndsWith:
		return sqlf.New(col.Expr+" ilike ?", "%"+EscapeLikeWildcards(condition.TextValue())), nil
	}

	return nil, fmt.Errorf("Key %q cannot be filtered with %q", condition.KeyName, condition.Operator)
}

func parseUUIDValues(condition Condition) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(condition.Values))
	for _, text := range condition.TextValues() {
		id, err := uuid.Parse(text)
		if err != nil {
			return nil, fmt.Errorf("Key %q takes uuid values, got %q", condition.KeyName, text)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// An unset uuid column holds the nil uuid.
func bindClickHouseUUIDColumn(col Column, condition Condition) (*sqlf.Stmt, error) {
	switch condition.Operator {
	case OperatorIn:
		ids, err := parseUUIDValues(condition)
		if err != nil {
			return nil, err
		}
		return sqlf.New(col.Expr+listSyntax[DialectClickHouse].in, ids), nil
	case OperatorNotIn:
		ids, err := parseUUIDValues(condition)
		if err != nil {
			return nil, err
		}
		return sqlf.New(col.Expr+listSyntax[DialectClickHouse].notIn, ids), nil
	case OperatorIsSet:
		return sqlf.New(col.Expr+" <> ?", uuid.Nil), nil
	case OperatorIsNotSet:
		return sqlf.New(col.Expr+" = ?", uuid.Nil), nil
	}

	return nil, fmt.Errorf("Key %q cannot be filtered with %q", condition.KeyName, condition.Operator)
}

// The Postgres driver runs in the simple protocol and cannot bind a slice of
// uuids, so the column is compared as text against the uuids in canonical
// form. An unset uuid column holds the nil uuid.
func bindPostgresUUIDColumn(col Column, condition Condition) (*sqlf.Stmt, error) {
	expr := fmt.Sprintf(uuidAsText[DialectPostgres], col.Expr)
	switch condition.Operator {
	case OperatorIn, OperatorNotIn:
		ids, err := parseUUIDValues(condition)
		if err != nil {
			return nil, err
		}
		texts := make([]string, len(ids))
		for i, id := range ids {
			texts[i] = id.String()
		}
		if condition.Operator == OperatorNotIn {
			return sqlf.New(expr+listSyntax[DialectPostgres].notIn, texts), nil
		}
		return sqlf.New(expr+listSyntax[DialectPostgres].in, texts), nil
	case OperatorIsSet:
		return sqlf.New(expr+" <> ?", uuid.Nil.String()), nil
	case OperatorIsNotSet:
		return sqlf.New(expr+" = ?", uuid.Nil.String()), nil
	}

	return nil, fmt.Errorf("Key %q cannot be filtered with %q", condition.KeyName, condition.Operator)
}

func bindTextArrayColumn(col Column, condition Condition) (*sqlf.Stmt, error) {
	switch condition.Operator {
	case OperatorIn:
		return sqlf.New("hasAny("+col.Expr+", ?)", condition.TextValues()), nil
	case OperatorNotIn:
		return sqlf.New("not hasAny("+col.Expr+", ?)", condition.TextValues()), nil
	}

	text := EscapeLikeWildcards(condition.TextValue())
	var pattern string
	switch condition.Operator {
	case OperatorContains, OperatorNotContains:
		pattern = "%" + text + "%"
	case OperatorStartsWith:
		pattern = text + "%"
	case OperatorEndsWith:
		pattern = "%" + text
	default:
		return nil, fmt.Errorf("Key %q cannot be filtered with %q", condition.KeyName, condition.Operator)
	}

	anyMatch := "arrayExists(value -> value ilike ?, " + col.Expr + ")"
	if condition.Operator == OperatorNotContains {
		return sqlf.New("not "+anyMatch, pattern), nil
	}
	return sqlf.New(anyMatch, pattern), nil
}

// Bound uuids arrive as text, so they are cast before the array functions
// compare them.
func bindUUIDArrayColumn(col Column, condition Condition) (*sqlf.Stmt, error) {
	switch condition.Operator {
	case OperatorIn, OperatorNotIn:
		ids, err := parseUUIDValues(condition)
		if err != nil {
			return nil, err
		}
		if condition.Operator == OperatorNotIn {
			return sqlf.New("not hasAny("+col.Expr+", cast(?, 'Array(UUID)'))", ids), nil
		}
		return sqlf.New("hasAny("+col.Expr+", cast(?, 'Array(UUID)'))", ids), nil
	case OperatorIsSet:
		return sqlf.New("arrayExists(value -> value <> toUUID(?), "+col.Expr+")", uuid.Nil), nil
	case OperatorIsNotSet:
		return sqlf.New("has("+col.Expr+", toUUID(?))", uuid.Nil), nil
	}

	return nil, fmt.Errorf("Key %q cannot be filtered with %q", condition.KeyName, condition.Operator)
}

func bindEnumCodesColumn(dialect Dialect, col Column, condition Condition) (*sqlf.Stmt, error) {
	bound := make([]int, 0, len(condition.Values))
	for _, name := range condition.TextValues() {
		code, ok := col.Codes[name]
		if !ok {
			return nil, fmt.Errorf("Key %q has no value %q", condition.KeyName, name)
		}
		bound = append(bound, code)
	}

	switch condition.Operator {
	case OperatorIn:
		return sqlf.New(col.Expr+listSyntax[dialect].in, bound), nil
	case OperatorNotIn:
		return sqlf.New(col.Expr+listSyntax[dialect].notIn, bound), nil
	}

	return nil, fmt.Errorf("Key %q cannot be filtered with %q", condition.KeyName, condition.Operator)
}

func bindPredicatesColumn(col Column, condition Condition) (*sqlf.Stmt, error) {
	names := condition.TextValues()
	exprs := make([]string, 0, len(names))
	for _, name := range names {
		predicate, ok := col.Predicates[name]
		if !ok {
			return nil, fmt.Errorf("Key %q has no value %q", condition.KeyName, name)
		}
		exprs = append(exprs, predicate)
	}

	match := "(" + strings.Join(exprs, " or ") + ")"
	switch condition.Operator {
	case OperatorIn, OperatorEq:
	case OperatorNotIn:
		match = "not " + match
	default:
		return nil, fmt.Errorf("Key %q cannot be filtered with %q", condition.KeyName, condition.Operator)
	}
	if col.PredicatesScope != "" {
		match = "(not (" + col.PredicatesScope + ") or " + match + ")"
	}
	return sqlf.New(match), nil
}
