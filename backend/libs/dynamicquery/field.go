package dynamicquery

import "strings"

// ValueSuggestionMode says which values the filter bar offers for a key
type ValueSuggestionMode string

const (
	// ValueSuggestionModeFullList means the key's values are a fixed set the
	// filter bar lists in full. Nothing outside the set is accepted.
	ValueSuggestionModeFullList ValueSuggestionMode = "full_list"

	// ValueSuggestionModeSample means the key's values too many to list.
	// The bar shows the most recent ones and accepts anything else that is typed.
	ValueSuggestionModeSample ValueSuggestionMode = "sample"

	// ValueSuggestionModeNone means there is nothing to suggest and the value is
	// typed, as for a size or a substring match.
	ValueSuggestionModeNone ValueSuggestionMode = "none"
)

// Field is one thing a condition can test. Name is the stable identifier a
// filter expression carries.
type Field struct {
	Name                string              `json:"name"`
	ValueType           ValueType           `json:"value_type"`
	Operators           []Operator          `json:"operators"`
	ValueSuggestionMode ValueSuggestionMode `json:"value_suggestion_mode"`

	// EnumValues is the fixed set of values a ValueTypeEnum key accepts.
	EnumValues []string `json:"-"`
}

type ValueRequest struct {
	Search string
	Limit  int
}

func (r ValueRequest) effectiveLimit() int {
	if r.Limit <= 0 {
		return DefaultValueLimit
	}
	return r.Limit
}

// Truncated says more values matched than the list holds.
type ValueList struct {
	Values    []Value
	Truncated bool
}

const DefaultValueLimit = 50

const MaxValueLimit = 200

func IndexFieldsByName(fields []Field) map[string]Field {
	byName := make(map[string]Field, len(fields))
	for _, field := range fields {
		byName[field.Name] = field
	}
	return byName
}

// An enum field carries its values itself, so no table is read.
func narrowEnumValues(field Field, valueRequest ValueRequest) ValueList {
	values := []Value{}
	for _, text := range field.EnumValues {
		if valueRequest.Search != "" && !strings.Contains(strings.ToLower(text), strings.ToLower(valueRequest.Search)) {
			continue
		}
		values = append(values, Value{Text: text})
	}

	limit := valueRequest.effectiveLimit()
	if len(values) > limit {
		return ValueList{Values: values[:limit], Truncated: true}
	}
	return ValueList{Values: values}
}
