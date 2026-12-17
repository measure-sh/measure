package dynamicquery

import (
	"context"
	"slices"
	"strings"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"
)

// A custom field is a user-defined attribute the app reported, offered as a
// field.

// CustomKeyPrefix marks a field as a user-defined attribute. The part after
// the prefix is the attribute name as the app reported it.
const CustomKeyPrefix = "custom."

const CustomKeyLimit = 50

var customValueTypes = map[string]ValueType{
	string(ValueTypeString):  ValueTypeString,
	string(ValueTypeInt64):   ValueTypeInt64,
	string(ValueTypeFloat64): ValueTypeFloat64,
	string(ValueTypeBool):    ValueTypeBool,
}

func CustomField(rawName string, valueType ValueType) Field {
	// Presence does not depend on the attribute's value type. Each custom field
	// therefore supports the presence operators as well as its type's operators.
	operators := slices.Clone(AllowedOperatorsFor(valueType))
	for _, operator := range []Operator{OperatorIsSet, OperatorIsNotSet} {
		if !slices.Contains(operators, operator) {
			operators = append(operators, operator)
		}
	}

	field := Field{
		Name:                CustomKeyPrefix + rawName,
		ValueType:           valueType,
		Operators:           operators,
		ValueSuggestionMode: ValueSuggestionModeNone,
	}

	switch valueType {
	case ValueTypeString:
		field.ValueSuggestionMode = ValueSuggestionModeSample
	case ValueTypeBool:
		field.ValueSuggestionMode = ValueSuggestionModeFullList
		field.EnumValues = []string{"true", "false"}
	}

	return field
}

// ListCustomFields returns the app's custom fields and reports whether they
// were cut off at limit. A search matches custom fields by attribute name.
// Requested custom fields missing from the list are resolved by name and
// appended.
func (s Source) ListCustomFields(ctx context.Context, chPool driver.Conn, teamID, appID uuid.UUID, names []string, search string, limit int) ([]Field, bool, error) {
	if s.CustomKeySource == nil {
		return nil, false, nil
	}

	fields, truncated, err := s.CustomKeySource.FetchFields(ctx, chPool, teamID, appID, search, limit)
	if err != nil {
		return nil, false, err
	}

	listed := IndexFieldsByName(fields)
	missingRawNames := []string{}
	for _, name := range names {
		rawName, isCustom := strings.CutPrefix(name, CustomKeyPrefix)
		if !isCustom {
			continue
		}
		if _, found := listed[name]; found {
			continue
		}
		if !slices.Contains(missingRawNames, rawName) {
			missingRawNames = append(missingRawNames, rawName)
		}
	}
	if len(missingRawNames) > 0 {
		namedFields, err := s.CustomKeySource.FetchFieldsByName(ctx, chPool, teamID, appID, missingRawNames)
		if err != nil {
			return nil, false, err
		}
		fields = append(fields, namedFields...)
	}

	return fields, truncated, nil
}

// FindCustomField looks up one custom field by its full name.
func (s Source) FindCustomField(ctx context.Context, ch driver.Conn, teamID, appID uuid.UUID, name string) (Field, bool, error) {
	rawName, isCustom := strings.CutPrefix(name, CustomKeyPrefix)
	if !isCustom || s.CustomKeySource == nil {
		return Field{}, false, nil
	}

	fields, err := s.CustomKeySource.FetchFieldsByName(ctx, ch, teamID, appID, []string{rawName})
	if err != nil {
		return Field{}, false, err
	}
	if len(fields) != 1 {
		return Field{}, false, nil
	}
	return fields[0], true, nil
}

// CustomFieldNames returns the attribute names of the custom fields that the
// tree's conditions test, each once.
func CustomFieldNames(exprTree *ExprTree) []string {
	if exprTree == nil {
		return nil
	}

	seen := map[string]bool{}
	rawNames := []string{}

	var walk func(node *ExprTree)
	walk = func(node *ExprTree) {
		if node.Condition != nil {
			rawName, isCustom := strings.CutPrefix(node.Condition.KeyName, CustomKeyPrefix)
			if isCustom && rawName != "" && !seen[rawName] {
				seen[rawName] = true
				rawNames = append(rawNames, rawName)
			}
			return
		}
		for i := range node.Children {
			walk(&node.Children[i])
		}
	}
	walk(exprTree)

	return rawNames
}
