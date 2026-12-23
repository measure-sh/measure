package filter

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"backend/libs/dynamicquery"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"
	"github.com/leporo/sqlf"
)

func TestCustomKeyMapping(t *testing.T) {
	tests := []struct {
		valueType      dynamicquery.ValueType
		suggestionMode dynamicquery.ValueSuggestionMode
		enumValues     []string
	}{
		{dynamicquery.ValueTypeString, dynamicquery.ValueSuggestionModeSample, nil},
		{dynamicquery.ValueTypeInt64, dynamicquery.ValueSuggestionModeNone, nil},
		{dynamicquery.ValueTypeFloat64, dynamicquery.ValueSuggestionModeNone, nil},
		{dynamicquery.ValueTypeBool, dynamicquery.ValueSuggestionModeFullList, []string{"true", "false"}},
	}

	for _, test := range tests {
		t.Run(string(test.valueType), func(t *testing.T) {
			key := CustomKey("is_premium", test.valueType)

			if key.Name != "custom.is_premium" {
				t.Errorf("want the name prefixed, got %q", key.Name)
			}
			if key.Label != "is_premium" {
				t.Errorf("want the label unprefixed, got %q", key.Label)
			}
			if key.Description == "" {
				t.Error("want a description for the picker to draw")
			}
			if key.KeyGroup != KeyGroupCustom {
				t.Errorf("want the Custom Attributes group, got %q", key.KeyGroup)
			}
			if key.ValueType != test.valueType {
				t.Errorf("want value type %q, got %q", test.valueType, key.ValueType)
			}
			for _, operator := range dynamicquery.AllowedOperatorsFor(test.valueType) {
				if !slices.Contains(key.Operators, operator) {
					t.Errorf("want the full operator set of %q, missing %q", test.valueType, operator)
				}
			}
			for _, operator := range []dynamicquery.Operator{dynamicquery.OperatorIsSet, dynamicquery.OperatorIsNotSet} {
				if !slices.Contains(key.Operators, operator) {
					t.Errorf("want the presence operator %q on every custom key", operator)
				}
			}
			seen := map[dynamicquery.Operator]int{}
			for _, operator := range key.Operators {
				seen[operator]++
			}
			for operator, count := range seen {
				if count > 1 {
					t.Errorf("want operator %q offered once, got %d times", operator, count)
				}
			}
			if key.ValueSuggestionMode != test.suggestionMode {
				t.Errorf("want suggestion mode %q, got %q", test.suggestionMode, key.ValueSuggestionMode)
			}
			if !slices.Equal(key.EnumValues, test.enumValues) {
				t.Errorf("want enum values %v, got %v", test.enumValues, key.EnumValues)
			}
		})
	}
}

func TestCustomKeyGroupIsInTheOrderTheFilterBarShows(t *testing.T) {
	if !slices.Contains(keyGroupOrder, KeyGroupCustom) {
		t.Error("want the Custom Attributes group in keyGroupOrder")
	}
}

// customKeyRowsStub feeds readCustomKeys the (name, stored type) rows a key
// query would return; the embedded driver.Rows covers methods never called.
type customKeyRowsStub struct {
	driver.Rows
	rows [][2]string
	read int
}

func (r *customKeyRowsStub) Next() bool {
	r.read++
	return r.read <= len(r.rows)
}

func (r *customKeyRowsStub) Scan(dest ...any) error {
	row := r.rows[r.read-1]
	*(dest[0].(*string)) = row[0]
	*(dest[1].(*string)) = row[1]
	return nil
}

func (r *customKeyRowsStub) Err() error   { return nil }
func (r *customKeyRowsStub) Close() error { return nil }

// customKeyConnStub answers every query with the configured key rows,
// recording the arguments so a test can assert which names were fetched.
type customKeyConnStub struct {
	driver.Conn
	rows [][2]string
	args []any
}

func (c *customKeyConnStub) Query(ctx context.Context, query string, args ...any) (driver.Rows, error) {
	c.args = slices.Clone(args)
	return &customKeyRowsStub{rows: c.rows}, nil
}

func TestResolveCustomKeysBindsEveryMentionedKey(t *testing.T) {
	conn := &customKeyConnStub{rows: [][2]string{{"plan", "string"}, {"retries", "int64"}}}

	flt := &Filter{
		AppID:  uuid.New(),
		TeamID: uuid.New(),
		Entity: SpansEntity,
		ExprTree: &dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			*leafExprTree("custom.plan", dynamicquery.OperatorIn, "pro"),
			*leafExprTree("custom.retries", dynamicquery.OperatorGt, "9"),
		}},
	}

	if err := flt.ResolveCustomKeys(context.Background(), conn); err != nil {
		t.Fatalf("ResolveCustomKeys: %v", err)
	}

	if rawNames, ok := conn.args[len(conn.args)-1].([]string); !ok || !slices.Equal(rawNames, []string{"plan", "retries"}) {
		t.Errorf("want the mentioned names fetched, got %v", conn.args)
	}
	byName := IndexKeysByName(flt.Entity.Keys)
	for _, name := range []string{"custom.plan", "custom.retries"} {
		if _, found := byName[name]; !found {
			t.Errorf("want %q added to the request's key set", name)
		}
	}

	predicate, err := flt.Predicate(nil)
	if err != nil {
		t.Fatalf("Predicate: %v", err)
	}
	defer predicate.Close()
	// Both conditions inside one membership scan proves a single binder call.
	want := "((span_id in (" + customGroupedScope +
		"countIf(key = ? and type = ? and value in ?) > 0 and countIf(key = ? and type = ? and toInt64OrNull(value) > ?) > 0)))"
	if got := predicate.String(); got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
}

func TestResolveCustomKeysWithoutCustomKeysResolvesNothing(t *testing.T) {
	exprTree := leafExprTree("custom.plan", dynamicquery.OperatorIn, "pro")
	flt := &Filter{AppID: uuid.New(), TeamID: uuid.New(), Entity: BuildsEntity, ExprTree: exprTree}

	// A nil connection proves nothing is read: a query would panic on it.
	if err := flt.ResolveCustomKeys(context.Background(), nil); err != nil {
		t.Fatalf("ResolveCustomKeys: %v", err)
	}
	if _, err := flt.Entity.Columns.Bind(dynamicquery.Condition{KeyName: "custom.plan", Operator: dynamicquery.OperatorIn, Values: []dynamicquery.Value{{Text: "pro"}}}); err == nil {
		t.Error("want the entity's binding unchanged, still refusing the custom key")
	}
}

func TestFindKeyWithoutCustomKeysReportsACustomKeyNotFound(t *testing.T) {
	// A nil connection proves the lookup reads nothing: a query would panic
	// on it.
	key, found, err := BuildsEntity.FindKey(context.Background(), nil, uuid.New(), uuid.New(), "custom.plan")
	if err != nil {
		t.Fatalf("FindKey: %v", err)
	}
	if found {
		t.Errorf("want the key reported not found, got %+v", key)
	}
}

func leafExprTree(keyName string, operator dynamicquery.Operator, texts ...string) *dynamicquery.ExprTree {
	condition := customCondition(keyName, operator, texts...)
	return &dynamicquery.ExprTree{Condition: &condition}
}

func customCondition(keyName string, operator dynamicquery.Operator, texts ...string) dynamicquery.Condition {
	values := make([]dynamicquery.Value, len(texts))
	for i, text := range texts {
		values[i] = dynamicquery.Value{Text: text}
	}
	return dynamicquery.Condition{KeyName: keyName, Operator: operator, Values: values}
}

func testCustomKeyScope() dynamicquery.CustomKeyScope {
	return dynamicquery.CustomKeyScope{
		TeamID: uuid.New(),
		AppID:  uuid.New(),
		From:   time.Now().UTC().Add(-time.Hour),
		To:     time.Now().UTC(),
	}
}

func bindCustomKeys(entity Entity, scope dynamicquery.CustomKeyScope, keys []Key) func(dynamicquery.LogicalOperator, []dynamicquery.Condition) (*sqlf.Stmt, error) {
	return (&dynamicquery.CustomBinder{Source: *entity.CustomKeySource, Scope: scope, FieldsByName: keyFields(keys)}).Bind
}

// bindCustomGroup writes the SQL for one batch of custom-key conditions,
// failing the test on a binding error.
func bindCustomGroup(t *testing.T, keys []Key, operator dynamicquery.LogicalOperator, conditions []dynamicquery.Condition) (string, []any) {
	t.Helper()
	return bindCustomGroupInScope(t, testCustomKeyScope(), keys, operator, conditions)
}

func bindCustomGroupInScope(t *testing.T, scope dynamicquery.CustomKeyScope, keys []Key, operator dynamicquery.LogicalOperator, conditions []dynamicquery.Condition) (string, []any) {
	t.Helper()

	binding := bindCustomKeys(SpansEntity, scope, keys)

	stmt, err := binding(operator, conditions)
	if err != nil {
		t.Fatalf("bind %v: %v", conditions, err)
	}
	defer stmt.Close()

	// Close recycles the statement's argument slice, so the caller gets a copy.
	return stmt.String(), slices.Clone(stmt.Args())
}

// bindCustom writes the SQL for one condition on a custom key of the given
// value type, failing the test on a binding error.
func bindCustom(t *testing.T, valueType dynamicquery.ValueType, operator dynamicquery.Operator, texts ...string) (string, []any) {
	t.Helper()

	key := CustomKey("plan", valueType)
	return bindCustomGroup(t, []Key{key}, dynamicquery.LogicalAnd, []dynamicquery.Condition{customCondition(key.Name, operator, texts...)})
}

const customSubqueryScope = "select span_id from span_user_def_attrs where team_id = toUUID(?) and app_id = toUUID(?) and timestamp >= ? and timestamp <= ? and key = ? and type = ?"

const customPresenceScope = "select span_id from span_user_def_attrs where team_id = toUUID(?) and app_id = toUUID(?) and timestamp >= ? and timestamp <= ? and key = ?"

const customGroupedScope = "select span_id from span_user_def_attrs where team_id = toUUID(?) and app_id = toUUID(?) and timestamp >= ? and timestamp <= ? and key in ? group by span_id having "

func TestBindSpanCustomKeyWritesAMembershipSubquery(t *testing.T) {
	tests := []struct {
		name      string
		valueType dynamicquery.ValueType
		operator  dynamicquery.Operator
		texts     []string
		want      string
		wantArgs  int
	}{
		{
			name: "string in", valueType: dynamicquery.ValueTypeString, operator: dynamicquery.OperatorIn, texts: []string{"pro", "free"},
			want:     "span_id in (" + customSubqueryScope + " and value in ?)",
			wantArgs: 7,
		},
		{
			name: "string not_in negates the membership", valueType: dynamicquery.ValueTypeString, operator: dynamicquery.OperatorNotIn, texts: []string{"pro"},
			want:     "span_id not in (" + customSubqueryScope + " and value in ?)",
			wantArgs: 7,
		},
		{
			name: "string contains", valueType: dynamicquery.ValueTypeString, operator: dynamicquery.OperatorContains, texts: []string{"pro"},
			want:     "span_id in (" + customSubqueryScope + " and value ilike ?)",
			wantArgs: 7,
		},
		{
			name: "string not_contains negates the membership", valueType: dynamicquery.ValueTypeString, operator: dynamicquery.OperatorNotContains, texts: []string{"pro"},
			want:     "span_id not in (" + customSubqueryScope + " and value ilike ?)",
			wantArgs: 7,
		},
		{
			name: "string starts_with", valueType: dynamicquery.ValueTypeString, operator: dynamicquery.OperatorStartsWith, texts: []string{"pro"},
			want:     "span_id in (" + customSubqueryScope + " and value ilike ?)",
			wantArgs: 7,
		},
		{
			name: "string ends_with", valueType: dynamicquery.ValueTypeString, operator: dynamicquery.OperatorEndsWith, texts: []string{"pro"},
			want:     "span_id in (" + customSubqueryScope + " and value ilike ?)",
			wantArgs: 7,
		},
		{
			name: "string is_set", valueType: dynamicquery.ValueTypeString, operator: dynamicquery.OperatorIsSet,
			want:     "span_id in (" + customPresenceScope + ")",
			wantArgs: 5,
		},
		{
			name: "string is_not_set", valueType: dynamicquery.ValueTypeString, operator: dynamicquery.OperatorIsNotSet,
			want:     "span_id not in (" + customPresenceScope + ")",
			wantArgs: 5,
		},
		{
			name: "int64 gt casts the value", valueType: dynamicquery.ValueTypeInt64, operator: dynamicquery.OperatorGt, texts: []string{"9"},
			want:     "span_id in (" + customSubqueryScope + " and toInt64OrNull(value) > ?)",
			wantArgs: 7,
		},
		{
			name: "int64 neq negates the membership", valueType: dynamicquery.ValueTypeInt64, operator: dynamicquery.OperatorNeq, texts: []string{"9"},
			want:     "span_id not in (" + customSubqueryScope + " and toInt64OrNull(value) = ?)",
			wantArgs: 7,
		},
		{
			name: "int64 is_not_set", valueType: dynamicquery.ValueTypeInt64, operator: dynamicquery.OperatorIsNotSet,
			want:     "span_id not in (" + customPresenceScope + ")",
			wantArgs: 5,
		},
		{
			name: "float64 lte casts the value", valueType: dynamicquery.ValueTypeFloat64, operator: dynamicquery.OperatorLte, texts: []string{"1.5"},
			want:     "span_id in (" + customSubqueryScope + " and toFloat64OrNull(value) <= ?)",
			wantArgs: 7,
		},
		{
			name: "bool eq", valueType: dynamicquery.ValueTypeBool, operator: dynamicquery.OperatorEq, texts: []string{"true"},
			want:     "span_id in (" + customSubqueryScope + " and value = ?)",
			wantArgs: 7,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, args := bindCustom(t, test.valueType, test.operator, test.texts...)
			if got != test.want {
				t.Errorf("\n got %s\nwant %s", got, test.want)
			}
			if len(args) != test.wantArgs {
				t.Errorf("want %d bound arguments, got %d: %v", test.wantArgs, len(args), args)
			}
		})
	}
}

func TestBindSpanCustomKeyBindsTheRawNameAndStoredType(t *testing.T) {
	_, args := bindCustom(t, dynamicquery.ValueTypeInt64, dynamicquery.OperatorGt, "9")

	if got := args[4]; got != "plan" {
		t.Errorf("want the attribute name bound without its prefix, got %v", got)
	}
	if got := args[5]; got != "int64" {
		t.Errorf("want the stored type name bound, got %v", got)
	}
	if got := args[6]; got != int64(9) {
		t.Errorf("want the value bound as a number, got %v (%T)", got, got)
	}
}

func TestBindSpanCustomKeyNormalizesABoolValue(t *testing.T) {
	_, args := bindCustom(t, dynamicquery.ValueTypeBool, dynamicquery.OperatorEq, "1")
	if got := args[6]; got != "true" {
		t.Errorf("want the stored spelling bound, got %v", got)
	}
}

func TestBindSpanCustomKeyEscapesLikeWildcards(t *testing.T) {
	_, args := bindCustom(t, dynamicquery.ValueTypeString, dynamicquery.OperatorContains, "100%_a")
	if got := args[6]; got != `%100\%\_a%` {
		t.Errorf("want the wildcards turned off, got %v", got)
	}
}

func TestBindSpanCustomKeyRefusesAnOperatorTheTypeDoesNotOffer(t *testing.T) {
	key := CustomKey("retries", dynamicquery.ValueTypeInt64)
	binding := bindCustomKeys(SpansEntity, testCustomKeyScope(), []Key{key})

	_, err := binding(dynamicquery.LogicalAnd, []dynamicquery.Condition{customCondition(key.Name, dynamicquery.OperatorContains, "9")})
	if err == nil {
		t.Fatal("want a text operator on a number key refused")
	}
	if !strings.Contains(err.Error(), "custom.retries") {
		t.Errorf("want the key named, got %q", err)
	}
}

func TestBindCustomGroupCollapsesSiblingsIntoOneScan(t *testing.T) {
	keys := []Key{
		CustomKey("plan", dynamicquery.ValueTypeString),
		CustomKey("retries", dynamicquery.ValueTypeInt64),
		CustomKey("coupon", dynamicquery.ValueTypeString),
	}

	tests := []struct {
		name       string
		operator   dynamicquery.LogicalOperator
		conditions []dynamicquery.Condition
		want       string
		wantArgs   int
	}{
		{
			name:     "and of two positives",
			operator: dynamicquery.LogicalAnd,
			conditions: []dynamicquery.Condition{
				customCondition("custom.plan", dynamicquery.OperatorIn, "pro"),
				customCondition("custom.retries", dynamicquery.OperatorGt, "9"),
			},
			want:     "span_id in (" + customGroupedScope + "countIf(key = ? and type = ? and value in ?) > 0 and countIf(key = ? and type = ? and toInt64OrNull(value) > ?) > 0)",
			wantArgs: 11,
		},
		{
			name:     "and of a positive and a negative",
			operator: dynamicquery.LogicalAnd,
			conditions: []dynamicquery.Condition{
				customCondition("custom.plan", dynamicquery.OperatorIn, "pro"),
				customCondition("custom.coupon", dynamicquery.OperatorNotIn, "WELCOME"),
			},
			want:     "span_id in (" + customGroupedScope + "countIf(key = ? and type = ? and value in ?) > 0 and countIf(key = ? and type = ? and value in ?) = 0)",
			wantArgs: 11,
		},
		{
			name:     "and of a positive and is_not_set drops the type from the presence term",
			operator: dynamicquery.LogicalAnd,
			conditions: []dynamicquery.Condition{
				customCondition("custom.plan", dynamicquery.OperatorIn, "pro"),
				customCondition("custom.coupon", dynamicquery.OperatorIsNotSet),
			},
			want:     "span_id in (" + customGroupedScope + "countIf(key = ? and type = ? and value in ?) > 0 and countIf(key = ?) = 0)",
			wantArgs: 9,
		},
		{
			name:     "and of negatives only excludes the ids with an offending row",
			operator: dynamicquery.LogicalAnd,
			conditions: []dynamicquery.Condition{
				customCondition("custom.plan", dynamicquery.OperatorNotIn, "pro"),
				customCondition("custom.coupon", dynamicquery.OperatorIsNotSet),
			},
			want:     "span_id not in (" + customGroupedScope + "countIf(key = ? and type = ? and value in ?) > 0 or countIf(key = ?) > 0)",
			wantArgs: 9,
		},
		{
			name:     "or of two positives",
			operator: dynamicquery.LogicalOr,
			conditions: []dynamicquery.Condition{
				customCondition("custom.plan", dynamicquery.OperatorIn, "pro"),
				customCondition("custom.retries", dynamicquery.OperatorGt, "9"),
			},
			want:     "span_id in (" + customGroupedScope + "countIf(key = ? and type = ? and value in ?) > 0 or countIf(key = ? and type = ? and toInt64OrNull(value) > ?) > 0)",
			wantArgs: 11,
		},
		{
			name:     "or with a negative keeps the negative's own subquery",
			operator: dynamicquery.LogicalOr,
			conditions: []dynamicquery.Condition{
				customCondition("custom.plan", dynamicquery.OperatorIn, "pro"),
				customCondition("custom.coupon", dynamicquery.OperatorIsNotSet),
			},
			want:     "span_id in (" + customSubqueryScope + " and value in ?) or span_id not in (" + customPresenceScope + ")",
			wantArgs: 12,
		},
		{
			name:     "or of two positives and a negative joins the shared scan to the negative's subquery",
			operator: dynamicquery.LogicalOr,
			conditions: []dynamicquery.Condition{
				customCondition("custom.plan", dynamicquery.OperatorIn, "pro"),
				customCondition("custom.retries", dynamicquery.OperatorGt, "9"),
				customCondition("custom.coupon", dynamicquery.OperatorIsNotSet),
			},
			want:     "span_id in (" + customGroupedScope + "countIf(key = ? and type = ? and value in ?) > 0 or countIf(key = ? and type = ? and toInt64OrNull(value) > ?) > 0) or span_id not in (" + customPresenceScope + ")",
			wantArgs: 16,
		},
		{
			name:     "the same key twice makes two independent terms",
			operator: dynamicquery.LogicalAnd,
			conditions: []dynamicquery.Condition{
				customCondition("custom.retries", dynamicquery.OperatorGt, "5"),
				customCondition("custom.retries", dynamicquery.OperatorLt, "10"),
			},
			want:     "span_id in (" + customGroupedScope + "countIf(key = ? and type = ? and toInt64OrNull(value) > ?) > 0 and countIf(key = ? and type = ? and toInt64OrNull(value) < ?) > 0)",
			wantArgs: 11,
		},
		{
			name:       "a lone condition compares its rows directly",
			operator:   dynamicquery.LogicalAnd,
			conditions: []dynamicquery.Condition{customCondition("custom.plan", dynamicquery.OperatorIn, "pro")},
			want:       "span_id in (" + customSubqueryScope + " and value in ?)",
			wantArgs:   7,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, args := bindCustomGroup(t, keys, test.operator, test.conditions)
			if got != test.want {
				t.Errorf("\n got %s\nwant %s", got, test.want)
			}
			if len(args) != test.wantArgs {
				t.Errorf("want %d bound arguments, got %d: %v", test.wantArgs, len(args), args)
			}
		})
	}
}

func TestBindCustomGroupBindsScopeThenKeysThenTerms(t *testing.T) {
	keys := []Key{CustomKey("plan", dynamicquery.ValueTypeString), CustomKey("retries", dynamicquery.ValueTypeInt64)}
	_, args := bindCustomGroup(t, keys, dynamicquery.LogicalAnd, []dynamicquery.Condition{
		customCondition("custom.plan", dynamicquery.OperatorIn, "pro"),
		customCondition("custom.retries", dynamicquery.OperatorGt, "9"),
	})

	rawNames, ok := args[4].([]string)
	if !ok || !slices.Equal(rawNames, []string{"plan", "retries"}) {
		t.Errorf("want the raw key names bound after the scope, got %v", args[4])
	}
	if args[5] != "plan" || args[6] != "string" {
		t.Errorf("want the first term's key and type next, got %v %v", args[5], args[6])
	}
	if values, ok := args[7].([]string); !ok || !slices.Equal(values, []string{"pro"}) {
		t.Errorf("want the first term's values next, got %v", args[7])
	}
	if args[8] != "retries" || args[9] != "int64" || args[10] != int64(9) {
		t.Errorf("want the second term's arguments last, got %v %v %v", args[8], args[9], args[10])
	}
}

func TestBindCustomGroupDedupesTheKeyList(t *testing.T) {
	keys := []Key{CustomKey("retries", dynamicquery.ValueTypeInt64)}
	_, args := bindCustomGroup(t, keys, dynamicquery.LogicalAnd, []dynamicquery.Condition{
		customCondition("custom.retries", dynamicquery.OperatorGt, "5"),
		customCondition("custom.retries", dynamicquery.OperatorLt, "10"),
	})

	rawNames, ok := args[4].([]string)
	if !ok || !slices.Equal(rawNames, []string{"retries"}) {
		t.Errorf("want the key bound once, got %v", args[4])
	}
}

const bugReportCustomSubqueryScope = "select event_id from user_def_attrs where team_id = toUUID(?) and app_id = toUUID(?) and timestamp >= ? and timestamp <= ? and bug_report = true and key = ? and type = ?"

const bugReportCustomGroupedScope = "select event_id from user_def_attrs where team_id = toUUID(?) and app_id = toUUID(?) and timestamp >= ? and timestamp <= ? and bug_report = true and key in ? group by event_id having "

// TestBindBugReportCustomKeyScopesToBugReportRows checks that every
// membership subquery of the bug reports entity keeps to the user_def_attrs
// rows flagged bug_report, since the table also holds the attributes of other
// event kinds.
func TestBindBugReportCustomKeyScopesToBugReportRows(t *testing.T) {
	keys := []Key{
		CustomKey("plan", dynamicquery.ValueTypeString),
		CustomKey("retries", dynamicquery.ValueTypeInt64),
	}
	binding := bindCustomKeys(BugReportsEntity, testCustomKeyScope(), keys)

	bind := func(t *testing.T, operator dynamicquery.LogicalOperator, conditions []dynamicquery.Condition) string {
		t.Helper()
		stmt, err := binding(operator, conditions)
		if err != nil {
			t.Fatalf("bind %v: %v", conditions, err)
		}
		defer stmt.Close()
		return stmt.String()
	}

	t.Run("a lone condition", func(t *testing.T) {
		got := bind(t, dynamicquery.LogicalAnd, []dynamicquery.Condition{customCondition("custom.plan", dynamicquery.OperatorIn, "pro")})
		want := "event_id in (" + bugReportCustomSubqueryScope + " and value in ?)"
		if got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
	})

	t.Run("a grouped scan", func(t *testing.T) {
		got := bind(t, dynamicquery.LogicalAnd, []dynamicquery.Condition{
			customCondition("custom.plan", dynamicquery.OperatorIn, "pro"),
			customCondition("custom.retries", dynamicquery.OperatorGt, "9"),
		})
		want := "event_id in (" + bugReportCustomGroupedScope + "countIf(key = ? and type = ? and value in ?) > 0 and countIf(key = ? and type = ? and toInt64OrNull(value) > ?) > 0)"
		if got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
	})
}

const errorsCustomSubqueryScope = "select event_id from user_def_attrs where team_id = toUUID(?) and app_id = toUUID(?) and timestamp >= ? and timestamp <= ? and bug_report = false and key = ? and type = ?"

const errorsCustomGroupedScope = "select event_id from user_def_attrs where team_id = toUUID(?) and app_id = toUUID(?) and timestamp >= ? and timestamp <= ? and bug_report = false and key in ? group by event_id having "

func TestBindErrorsCustomKeyMatchesTheEventIDColumn(t *testing.T) {
	keys := []Key{
		CustomKey("plan", dynamicquery.ValueTypeString),
		CustomKey("retries", dynamicquery.ValueTypeInt64),
	}
	binding := bindCustomKeys(ErrorsEntity, testCustomKeyScope(), keys)

	bind := func(t *testing.T, operator dynamicquery.LogicalOperator, conditions []dynamicquery.Condition) string {
		t.Helper()
		stmt, err := binding(operator, conditions)
		if err != nil {
			t.Fatalf("bind %v: %v", conditions, err)
		}
		defer stmt.Close()
		return stmt.String()
	}

	t.Run("a lone condition", func(t *testing.T) {
		got := bind(t, dynamicquery.LogicalAnd, []dynamicquery.Condition{customCondition("custom.plan", dynamicquery.OperatorIn, "pro")})
		want := "id in (" + errorsCustomSubqueryScope + " and value in ?)"
		if got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
	})

	t.Run("a grouped scan", func(t *testing.T) {
		got := bind(t, dynamicquery.LogicalAnd, []dynamicquery.Condition{
			customCondition("custom.plan", dynamicquery.OperatorIn, "pro"),
			customCondition("custom.retries", dynamicquery.OperatorGt, "9"),
		})
		want := "id in (" + errorsCustomGroupedScope + "countIf(key = ? and type = ? and value in ?) > 0 and countIf(key = ? and type = ? and toInt64OrNull(value) > ?) > 0)"
		if got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
	})

	t.Run("a negation excludes the ids it matches", func(t *testing.T) {
		got := bind(t, dynamicquery.LogicalAnd, []dynamicquery.Condition{customCondition("custom.plan", dynamicquery.OperatorNotIn, "pro")})
		want := "id not in (" + errorsCustomSubqueryScope + " and value in ?)"
		if got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
	})
}

func TestCollectRootVersionConditions(t *testing.T) {
	assertLists := func(t *testing.T, label string, got, want [][]string) {
		t.Helper()
		if !slices.EqualFunc(got, want, slices.Equal) {
			t.Errorf("want %s %v, got %v", label, want, got)
		}
	}

	t.Run("a root leaf's in-list", func(t *testing.T) {
		names, codes := collectRootVersionConditions(leafExprTree("version_name", dynamicquery.OperatorIn, "v1", "v2"))
		assertLists(t, "names", names, [][]string{{"v1", "v2"}})
		assertLists(t, "codes", codes, nil)
	})

	t.Run("direct children of a root and-group", func(t *testing.T) {
		names, codes := collectRootVersionConditions(&dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			*leafExprTree("version_name", dynamicquery.OperatorIn, "v1"),
			*leafExprTree("custom.plan", dynamicquery.OperatorIn, "pro"),
			*leafExprTree("version_code", dynamicquery.OperatorIn, "7"),
		}})
		assertLists(t, "names", names, [][]string{{"v1"}})
		assertLists(t, "codes", codes, [][]string{{"7"}})
	})

	t.Run("each condition keeps its own list", func(t *testing.T) {
		names, _ := collectRootVersionConditions(&dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			*leafExprTree("version_name", dynamicquery.OperatorIn, "v1"),
			*leafExprTree("version_name", dynamicquery.OperatorIn, "v2", "v3"),
		}})
		assertLists(t, "names", names, [][]string{{"v1"}, {"v2", "v3"}})
	})

	t.Run("an or root bounds nothing", func(t *testing.T) {
		names, codes := collectRootVersionConditions(&dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalOr, Children: []dynamicquery.ExprTree{
			*leafExprTree("version_name", dynamicquery.OperatorIn, "v1"),
			*leafExprTree("custom.plan", dynamicquery.OperatorIn, "pro"),
		}})
		assertLists(t, "names", names, nil)
		assertLists(t, "codes", codes, nil)
	})

	t.Run("not_in bounds nothing", func(t *testing.T) {
		names, _ := collectRootVersionConditions(leafExprTree("version_name", dynamicquery.OperatorNotIn, "v1"))
		assertLists(t, "names", names, nil)
	})

	t.Run("contains bounds nothing", func(t *testing.T) {
		names, _ := collectRootVersionConditions(leafExprTree("version_name", dynamicquery.OperatorContains, "v"))
		assertLists(t, "names", names, nil)
	})

	t.Run("a nested group's condition is not collected", func(t *testing.T) {
		names, _ := collectRootVersionConditions(&dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			*leafExprTree("custom.plan", dynamicquery.OperatorIn, "pro"),
			{LogicalOperator: dynamicquery.LogicalOr, Children: []dynamicquery.ExprTree{
				*leafExprTree("version_name", dynamicquery.OperatorIn, "v1"),
				*leafExprTree("custom.retries", dynamicquery.OperatorGt, "9"),
			}},
		}})
		assertLists(t, "names", names, nil)
	})

	t.Run("an empty tree", func(t *testing.T) {
		names, codes := collectRootVersionConditions(nil)
		assertLists(t, "names", names, nil)
		assertLists(t, "codes", codes, nil)
	})
}

func TestBindCustomGroupAppendsRootVersionConditionsToTheScan(t *testing.T) {
	keys := []Key{CustomKey("plan", dynamicquery.ValueTypeString), CustomKey("retries", dynamicquery.ValueTypeInt64)}
	twoConditions := []dynamicquery.Condition{
		customCondition("custom.plan", dynamicquery.OperatorIn, "pro"),
		customCondition("custom.retries", dynamicquery.OperatorGt, "9"),
	}

	const scan = "select span_id from span_user_def_attrs where team_id = toUUID(?) and app_id = toUUID(?) and timestamp >= ? and timestamp <= ?"
	const havingTwo = " group by span_id having countIf(key = ? and type = ? and value in ?) > 0 and countIf(key = ? and type = ? and toInt64OrNull(value) > ?) > 0"

	tests := []struct {
		name         string
		versionNames [][]string
		versionCodes [][]string
		conditions   []dynamicquery.Condition
		want         string
		wantArgs     int
	}{
		{
			name:         "version names narrow a grouped scan",
			versionNames: [][]string{{"v1"}},
			conditions:   twoConditions,
			want:         "span_id in (" + scan + " and tupleElement(app_version, 1) in ? and key in ?" + havingTwo + ")",
			wantArgs:     12,
		},
		{
			name:         "version names narrow a lone condition's scan",
			versionNames: [][]string{{"v1"}},
			conditions:   []dynamicquery.Condition{customCondition("custom.plan", dynamicquery.OperatorIn, "pro")},
			want:         "span_id in (" + scan + " and tupleElement(app_version, 1) in ? and key = ? and type = ? and value in ?)",
			wantArgs:     8,
		},
		{
			name:         "version codes push independently",
			versionCodes: [][]string{{"7"}},
			conditions:   twoConditions,
			want:         "span_id in (" + scan + " and tupleElement(app_version, 2) in ? and key in ?" + havingTwo + ")",
			wantArgs:     12,
		},
		{
			name:         "names and codes push together",
			versionNames: [][]string{{"v1"}},
			versionCodes: [][]string{{"7"}},
			conditions:   twoConditions,
			want:         "span_id in (" + scan + " and tupleElement(app_version, 1) in ? and tupleElement(app_version, 2) in ? and key in ?" + havingTwo + ")",
			wantArgs:     13,
		},
		{
			name:         "each condition keeps its own clause",
			versionNames: [][]string{{"v1"}, {"v2", "v3"}},
			conditions:   twoConditions,
			want:         "span_id in (" + scan + " and tupleElement(app_version, 1) in ? and tupleElement(app_version, 1) in ? and key in ?" + havingTwo + ")",
			wantArgs:     13,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			scope := testCustomKeyScope()
			scope.VersionNames = test.versionNames
			scope.VersionCodes = test.versionCodes

			got, args := bindCustomGroupInScope(t, scope, keys, dynamicquery.LogicalAnd, test.conditions)
			if got != test.want {
				t.Errorf("\n got %s\nwant %s", got, test.want)
			}
			if len(args) != test.wantArgs {
				t.Errorf("want %d bound arguments, got %d: %v", test.wantArgs, len(args), args)
			}
		})
	}
}

func TestBindCustomGroupBindsVersionArgsAfterTheTimeRange(t *testing.T) {
	scope := testCustomKeyScope()
	scope.VersionNames = [][]string{{"v1"}}
	scope.VersionCodes = [][]string{{"7"}}
	keys := []Key{CustomKey("plan", dynamicquery.ValueTypeString), CustomKey("retries", dynamicquery.ValueTypeInt64)}

	_, args := bindCustomGroupInScope(t, scope, keys, dynamicquery.LogicalAnd, []dynamicquery.Condition{
		customCondition("custom.plan", dynamicquery.OperatorIn, "pro"),
		customCondition("custom.retries", dynamicquery.OperatorGt, "9"),
	})

	if names, ok := args[4].([]string); !ok || !slices.Equal(names, []string{"v1"}) {
		t.Errorf("want the version names after the time range, got %v", args[4])
	}
	if codes, ok := args[5].([]string); !ok || !slices.Equal(codes, []string{"7"}) {
		t.Errorf("want the version codes next, got %v", args[5])
	}
	if rawNames, ok := args[6].([]string); !ok || !slices.Equal(rawNames, []string{"plan", "retries"}) {
		t.Errorf("want the key list after the version clauses, got %v", args[6])
	}
	if len(args) != 13 || args[7] != "plan" {
		t.Errorf("want the having terms last in %d arguments, got %v", 13, args)
	}
}
