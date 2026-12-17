// A filter has two forms. The filter expression is the text carried by a link
// or request, such as `mapping_type:in:proguard`. The expression tree is the
// same filter represented as groups and conditions, which the filter bar uses
// to draw its rows. The server parses one form into the other.

export type FilterOperator =
  | "in"
  | "not_in"
  | "contains"
  | "not_contains"
  | "starts_with"
  | "ends_with"
  | "eq"
  | "neq"
  | "gt"
  | "gte"
  | "lt"
  | "lte"
  | "is_set"
  | "is_not_set"
  | "before"
  | "after"
  | "between";

// Controls which values the filter bar offers for a key. `full_list` contains
// a platform-defined set that the bar lists in full. `sample` contains values
// reported by the app, too many to list, so the bar shows the most recently
// seen ones and accepts anything else the user types. `none` provides no
// suggestions; values are entered directly. A key that takes no values at all
// indicates that through its operators.
export type ValueSuggestionMode = "full_list" | "sample" | "none";

export type FilterKey = {
  name: string;
  label: string;
  description: string;
  key_group: string;
  value_type: string;
  operators: FilterOperator[];
  value_suggestion_mode: ValueSuggestionMode;
  // Marks a key that stands for multiple keys, such as request headers. The
  // user adds a name after the prefix to form the full key name.
  name_prefix?: string;
};

// The keys available for an entity's filters. `key_groups` gives the order
// in which to show the groups. `custom_keys_truncated` is true when the app has
// more custom keys than this response contains.
export type FilterKeysResponse = {
  keys: FilterKey[];
  key_groups: string[];
  custom_keys_truncated: boolean;
};

export type FilterValue = {
  text: string;
  label?: string;
};

export type ExprTreeCondition = {
  key_name: string;
  operator: FilterOperator;
  values?: FilterValue[];
};

// Each ExprTree is either a group joining its children with and/or, or a
// single condition.
export type ExprTree = {
  logical_operator?: "and" | "or";
  children?: ExprTree[];
  condition?: ExprTreeCondition;
};
