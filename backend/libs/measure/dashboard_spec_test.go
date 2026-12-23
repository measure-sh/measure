package measure

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"backend/libs/dynamicquery"
	"backend/libs/filter"

	"github.com/google/uuid"
)

func controlsFilter(t *testing.T, text string) *dynamicquery.ExprTree {
	t.Helper()
	tree, err := filter.ParseFilterExpr(text)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// prepareTile prepares a spec without a database, so specs here cannot use
// custom fields.
func prepareTile(t *testing.T, text string) (*dashboardTileQuery, error) {
	t.Helper()
	spec, err := ParseDashboardTileSpec([]byte(text))
	if err != nil {
		return nil, err
	}
	return PrepareDashboardTileSpec(t.Context(), nil, uuid.New(), uuid.New(), spec)
}

func mustPrepareTile(t *testing.T, text string) *dashboardTileQuery {
	t.Helper()
	query, err := prepareTile(t, text)
	if err != nil {
		t.Fatalf("prepare spec: %v", err)
	}
	return query
}

const countEvents = `{"name": "n", "collection": "events", "op": "count"}`

func TestParseDashboardTileSpec(t *testing.T) {
	tests := []struct {
		name, spec, wantErr string
	}{
		{"valid spec", `{"chart_type": "stat", "calculations": [` + countEvents + `]}`, ""},
		{"empty text", "  ", "spec is empty"},
		{"invalid JSON", `{"chart_type": `, "spec is not valid JSON"},
		{"misspelled field", `{"chart_typ": "stat"}`, `unknown field "chart_typ"`},
		{"text after the object", `{"chart_type": "stat"} {}`, "text after the JSON object"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := ParseDashboardTileSpec([]byte(test.spec))
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("want no error, got %v", err)
				}
				return
			}
			var specErr *DashboardTileSpecError
			if !errors.As(err, &specErr) || !strings.Contains(specErr.Message, test.wantErr) {
				t.Errorf("want a DashboardTileSpecError with %q, got %v", test.wantErr, err)
			}
		})
	}
}

func TestPrepareDashboardTileSpecRejectsUnrunnableSpecs(t *testing.T) {
	tests := []struct {
		name, spec, wantErr string
	}{
		{"unknown chart type", `{"chart_type": "donut", "calculations": [` + countEvents + `]}`, `chart_type must be one of`},
		{"no calculations", `{"chart_type": "stat"}`, `at least one calculation`},
		{"invalid calculation name", `{"chart_type": "stat", "calculations": [{"name": "Taps", "collection": "events", "op": "count"}]}`, `must start with a lowercase letter`},
		{"unknown collection", `{"chart_type": "stat", "calculations": [{"name": "n", "collection": "crashes", "op": "count"}]}`, `unknown collection "crashes"; use one of`},
		{"unknown op", `{"chart_type": "stat", "calculations": [{"name": "n", "collection": "events", "op": "median", "field": "session_id"}]}`, `unknown op "median"`},
		{"count calculation with a field", `{"chart_type": "stat", "calculations": [{"name": "n", "collection": "events", "op": "count", "field": "session_id"}]}`, `takes no field; remove the field or use count_distinct`},
		{"op without a field", `{"chart_type": "stat", "calculations": [{"name": "n", "collection": "events", "op": "count_distinct"}]}`, `needs a field`},
		{"field the collection lacks", `{"chart_type": "stat", "calculations": [{"name": "n", "collection": "events", "op": "sum", "field": "nope"}]}`, `uses field "nope", which collection "events" does not have`},
		{"sum of an id", `{"chart_type": "stat", "calculations": [{"name": "n", "collection": "events", "op": "sum", "field": "session_id"}]}`, `not a number that calculations can use`},
		{"label with a bad position", `{"chart_type": "stat", "calculations": [{"name": "n", "collection": "events", "op": "count", "label": {"text": "x", "position": "middle"}}]}`, `use "before" or "after"`},
		{"label with empty text", `{"chart_type": "stat", "calculations": [{"name": "n", "collection": "events", "op": "count", "label": {"text": "", "position": "after"}}]}`, `1 to 64 characters`},
		{"decimals out of range", `{"chart_type": "stat", "calculations": [{"name": "n", "collection": "events", "op": "count", "decimals": 7}]}`, `whole number from 0 to 6`},
		{"calculation filter on a missing field", `{"chart_type": "stat", "calculations": [{"name": "n", "collection": "events", "op": "count", "where": {"condition": {"key_name": "nope", "operator": "in", "values": [{"text": "a"}]}}}]}`, `the where of calculation "n" use field "nope"`},
		{"formula on a formula", `{"chart_type": "line_time", "calculations": [` + countEvents + `], "formulas": [{"name": "a", "expression": "$n"}, {"name": "b", "expression": "$a * 2"}]}`, `$a, which is not a calculation`},
		{"formula with an invalid name", `{"chart_type": "stat", "calculations": [` + countEvents + `], "formulas": [{"name": "1f", "expression": "$n"}]}`, `formulas[0].name must start`},
		{"formula with an unknown unit", `{"chart_type": "stat", "calculations": [` + countEvents + `], "formulas": [{"name": "f", "expression": "$n", "unit": "seconds"}]}`, `has unit "seconds"`},
		{"formula that does not parse", `{"chart_type": "stat", "calculations": [` + countEvents + `], "formulas": [{"name": "f", "expression": "($n"}]}`, `without a )`},
		{"name used twice", `{"chart_type": "line_time", "calculations": [` + countEvents + `, {"name": "n", "collection": "spans", "op": "count"}]}`, `same name`},
		{"breakdown named like a calculation", `{"chart_type": "table_categorical", "breakdowns": ["n"], "calculations": [` + countEvents + `]}`, `same name`},
		{"breakdown that a collection lacks", `{"chart_type": "line_time", "breakdowns": ["device_is_foldable"], "calculations": [` + countEvents + `, {"name": "s", "collection": "spans", "op": "count"}]}`, `collection "spans" does not have`},
		{"breakdown on an id", `{"chart_type": "table_categorical", "breakdowns": ["session_id"], "calculations": [` + countEvents + `]}`, `cannot group by`},
		{"order by an unknown name", `{"chart_type": "table_categorical", "orders": [{"by": "x", "direction": "asc"}], "calculations": [` + countEvents + `]}`, `orders by "x"`},
		{"order with a bad direction", `{"chart_type": "table_categorical", "orders": [{"by": "n", "direction": "up"}], "calculations": [` + countEvents + `]}`, `use "asc" or "desc"`},
		{"having on a breakdown", `{"chart_type": "table_categorical", "breakdowns": ["os_name"], "havings": [{"by": "os_name", "operator": "gt", "value": 1}], "calculations": [` + countEvents + `]}`, `not a calculation or a formula`},
		{"having with a bad operator", `{"chart_type": "table_categorical", "havings": [{"by": "n", "operator": "contains", "value": 1}], "calculations": [` + countEvents + `]}`, `has operator "contains"`},
		{"stat with a breakdown", `{"chart_type": "stat", "breakdowns": ["os_name"], "calculations": [` + countEvents + `]}`, `cannot have breakdowns`},
		{"stat with two values", `{"chart_type": "stat", "calculations": [` + countEvents + `, {"name": "m", "collection": "events", "op": "count"}]}`, `shows one value, but the spec has 2`},
		{"pie with two values", `{"chart_type": "pie_categorical", "breakdowns": ["os_name"], "calculations": [` + countEvents + `, {"name": "m", "collection": "events", "op": "count"}]}`, `shows one value, but the spec has 2`},
		{"pie without a breakdown", `{"chart_type": "pie_categorical", "calculations": [` + countEvents + `]}`, `needs at least one breakdown`},
		{"granularity on a categorical chart", `{"chart_type": "table_categorical", "granularity": 60, "calculations": [` + countEvents + `]}`, `granularity applies to time charts`},
		{"granularity that is not whole minutes", `{"chart_type": "line_time", "granularity": 90, "calculations": [` + countEvents + `]}`, `must be a multiple of 60`},
		{"limit on a stat", `{"chart_type": "stat", "limit": 5, "calculations": [` + countEvents + `]}`, `does not use limit`},
		{"too many series", `{"chart_type": "line_time", "limit": 30, "breakdowns": ["os_name"], "calculations": [` + countEvents + `, {"name": "m", "collection": "events", "op": "count"}]}`, `limit must be from 1 to 25`},
		{"too many table rows", `{"chart_type": "table_categorical", "limit": 1001, "calculations": [` + countEvents + `]}`, `limit of table_categorical must be from 1 to 1000`},
		{"too many values for a bar chart", `{"chart_type": "bar_clustered_categorical", "breakdowns": ["os_name"], "calculations": [` + manyCalculations(26) + `]}`, `do not fit; use fewer calculations`},
		{"control without values", `{"chart_type": "stat", "controls": ["session_id"], "calculations": [` + countEvents + `]}`, `no values to pick from`},
		{"control used twice", `{"chart_type": "stat", "controls": ["os_name", "os_name"], "calculations": [` + countEvents + `]}`, `more than once`},
		{"control that a collection lacks", `{"chart_type": "stat", "controls": ["nope"], "calculations": [` + countEvents + `]}`, `controls use field "nope"`},
		{"filter operator unsupported by the field", `{"chart_type": "stat", "filters": {"condition": {"key_name": "os_name", "operator": "contains", "values": [{"text": "a"}]}}, "calculations": [` + countEvents + `]}`, `not offered by key "os_name"`},
		{"filter on a field one collection lacks", `{"chart_type": "stat", "filters": {"condition": {"key_name": "device_is_foldable", "operator": "eq", "values": [{"text": "true"}]}}, "calculations": [` + countEvents + `, {"name": "s", "collection": "spans", "op": "count"}], "formulas": [{"name": "f", "expression": "$n + $s"}]}`, `with more than one collection, filters can use only the fields that each collection has`},
		{"header without a name", `{"chart_type": "table_categorical", "breakdowns": ["request_header."], "calculations": [{"name": "n", "collection": "http", "op": "count"}]}`, `needs a header name`},
		{"header on a collection without headers", `{"chart_type": "table_categorical", "breakdowns": ["request_header.X-Trace"], "calculations": [` + countEvents + `]}`, `collection "events" does not have`},
		{"custom field with an invalid name", `{"chart_type": "table_categorical", "breakdowns": ["custom.bad name"], "calculations": [{"name": "n", "collection": "custom_events", "op": "count"}]}`, `not a valid custom field name`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := prepareTile(t, test.spec)
			var specErr *DashboardTileSpecError
			if !errors.As(err, &specErr) {
				t.Fatalf("want a DashboardTileSpecError, got %v", err)
			}
			if !strings.Contains(specErr.Message, test.wantErr) {
				t.Errorf("want an error with %q, got %q", test.wantErr, specErr.Message)
			}
		})
	}
}

func manyCalculations(count int) string {
	calculations := make([]string, count)
	for i := range calculations {
		calculations[i] = fmt.Sprintf(`{"name": "n%d", "collection": "events", "op": "count"}`, i)
	}
	return strings.Join(calculations, ",")
}

func TestPrepareDashboardTileSpecAcceptsRunnableSpecs(t *testing.T) {
	tests := []struct {
		name, spec string
	}{
		{"every op", `{"chart_type": "table_categorical", "calculations": [
			{"name": "a", "collection": "spans", "op": "count_distinct", "field": "session_id"},
			{"name": "b", "collection": "spans", "op": "sum", "field": "duration"},
			{"name": "c", "collection": "spans", "op": "avg", "field": "duration"},
			{"name": "d", "collection": "spans", "op": "min", "field": "duration"},
			{"name": "e", "collection": "spans", "op": "max", "field": "duration"},
			{"name": "f", "collection": "spans", "op": "p50", "field": "duration"},
			{"name": "g", "collection": "spans", "op": "p99", "field": "duration"}]}`},
		{"formulas, labels and decimals", `{"chart_type": "stat", "calculations": [
			{"name": "a", "collection": "events", "op": "count", "decimals": 2, "label": {"text": "taps", "position": "after"}},
			{"name": "b", "collection": "errors", "op": "count"}],
			"formulas": [{"name": "rate", "expression": "$b / $a", "unit": "milliseconds", "decimals": 0}]}`},
		{"orders, havings and controls", `{"chart_type": "bar_stacked_categorical", "breakdowns": ["os_name"], "controls": ["version_name", "device_is_foldable"],
			"orders": [{"by": "n", "direction": "desc"}], "havings": [{"by": "n", "operator": "gte", "value": 5}], "calculations": [` + countEvents + `]}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := prepareTile(t, test.spec); err != nil {
				t.Errorf("want no error, got %v", err)
			}
		})
	}
}

func TestPrepareDashboardTileSpecSetsLimit(t *testing.T) {
	tests := []struct {
		name      string
		chartType string
		extra     string
		values    int
		want      int
	}{
		{"line chart shares 50 series between 3 values", "line_time", `"breakdowns": ["os_name"]`, 3, 16},
		{"time bar chart", "bar_stacked_time", `"breakdowns": ["os_name"]`, 5, 10},
		{"clustered bars share 25 bars", "bar_clustered_categorical", `"breakdowns": ["os_name"]`, 2, 12},
		{"pie slices", "pie_categorical", `"breakdowns": ["os_name"]`, 1, 25},
		{"table rows", "table_categorical", `"breakdowns": ["os_name"]`, 2, 100},
		{"set limit is kept", "table_categorical", `"limit": 7`, 1, 7},
		{"set limit within the series", "line_time", `"limit": 4, "breakdowns": ["os_name"]`, 3, 4},
		{"stat has no limit", "stat", ``, 1, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			extra := test.extra
			if extra != "" {
				extra += ", "
			}
			query := mustPrepareTile(t, fmt.Sprintf(`{"chart_type": %q, %s "calculations": [%s]}`, test.chartType, extra, manyCalculations(test.values)))
			if query.limit != test.want {
				t.Errorf("limit = %d, want %d", query.limit, test.want)
			}
		})
	}
}

func TestParseDashboardFormula(t *testing.T) {
	errorTests := []struct{ name, text, wantErr string }{
		{"empty", "  ", "is empty"},
		{"too long", strings.Repeat("1+", 600) + "1", "is longer than"},
		{"missing parenthesis", "($a + 1", "without a )"},
		{"dollar without a name", "$ + 1", "without a calculation name"},
		{"missing operand", "1 +", "ends where a number"},
		{"unexpected character", "1 & 2", `unexpected '&'`},
		{"two dots in a number", "1.2.3", "is not valid"},
		{"extra closing parenthesis", "(1))", `unexpected ')'`},
		{"nested too deep", strings.Repeat("(", 40) + "1" + strings.Repeat(")", 40), "nests deeper than"},
	}
	for _, test := range errorTests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseDashboardFormula(test.text); err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Errorf("want an error with %q, got %v", test.wantErr, err)
			}
		})
	}

	sqlTests := []struct{ name, text, want string }{
		{"division by zero gives null", "$a / $b", "(a / nullIf(b, 0))"},
		{"precedence of * over +", "1 + 2 * 3", "(toFloat64(1) + (toFloat64(2) * toFloat64(3)))"},
		{"left to right subtraction", "$a - $b - $c", "((a - b) - c)"},
		{"parentheses and negation", "100 * (1 - $a) + -2", "((toFloat64(100) * (toFloat64(1) - a)) + (-toFloat64(2)))"},
		{"decimal number and spaces", " .5 *$a ", "(toFloat64(.5) * a)"},
	}
	for _, test := range sqlTests {
		t.Run(test.name, func(t *testing.T) {
			node, err := parseDashboardFormula(test.text)
			if err != nil {
				t.Fatal(err)
			}
			if got := node.sql(func(name string) string { return name }); got != test.want {
				t.Errorf("want %s, got %s", test.want, got)
			}
		})
	}

	node, err := parseDashboardFormula("$a + $b * $a")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(node.references()); got != "[a b a]" {
		t.Errorf("references = %s, want [a b a]", got)
	}
}

func TestChooseDashboardBucket(t *testing.T) {
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name        string
		granularity int
		span        time.Duration
		want        DashboardTileBucket
	}{
		{"automatic for a day", 0, 24 * time.Hour, DashboardTileBucket{dashboardBucketSecond, dashboardMinute}},
		{"automatic for a week", 0, 7 * 24 * time.Hour, DashboardTileBucket{dashboardBucketSecond, dashboardHour}},
		{"automatic for a month", 0, 30 * 24 * time.Hour, DashboardTileBucket{dashboardBucketSecond, dashboardDay}},
		{"automatic for a year", 0, 365 * 24 * time.Hour, DashboardTileBucket{dashboardBucketMonth, 1}},
		{"within the range", 900, 24 * time.Hour, DashboardTileBucket{dashboardBucketSecond, 900}},
		{"too small rounds up to a nice size", 60, 24 * time.Hour, DashboardTileBucket{dashboardBucketSecond, 5 * dashboardMinute}},
		{"larger than the range", 7 * dashboardDay, 24 * time.Hour, DashboardTileBucket{dashboardBucketSecond, dashboardWeek}},
		{"a small bucket over a long range rounds up to whole days", 60, 20 * 365 * 24 * time.Hour, DashboardTileBucket{dashboardBucketSecond, 8 * dashboardDay}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := chooseDashboardBucket(test.granularity, from, from.Add(test.span)); got != test.want {
				t.Errorf("want %v, got %v", test.want, got)
			}
		})
	}
}

func TestDashboardBucketSQLAndFormat(t *testing.T) {
	tests := []struct {
		name         string
		bucket       DashboardTileBucket
		wantInterval string
		wantFormat   string
	}{
		{"weeks", DashboardTileBucket{dashboardBucketSecond, 14 * dashboardDay}, "interval 2 week", filter.PlotTimeGroupDatetimeFormats[filter.PlotTimeGroupDays]},
		{"days", DashboardTileBucket{dashboardBucketSecond, 2 * dashboardDay}, "interval 2 day", filter.PlotTimeGroupDatetimeFormats[filter.PlotTimeGroupDays]},
		{"hours", DashboardTileBucket{dashboardBucketSecond, 3 * dashboardHour}, "interval 3 hour", filter.PlotTimeGroupDatetimeFormats[filter.PlotTimeGroupMinutes]},
		{"minutes", DashboardTileBucket{dashboardBucketSecond, 90 * dashboardMinute}, "interval 90 minute", filter.PlotTimeGroupDatetimeFormats[filter.PlotTimeGroupMinutes]},
		{"seconds", DashboardTileBucket{dashboardBucketSecond, 45}, "interval 45 second", filter.PlotTimeGroupDatetimeFormats[filter.PlotTimeGroupMinutes]},
		{"months", DashboardTileBucket{dashboardBucketMonth, 1}, "interval 1 month", filter.PlotTimeGroupDatetimeFormats[filter.PlotTimeGroupMonths]},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sql := dashboardZonedBucket{test.bucket, "UTC"}.sql("timestamp")
			if want := "toStartOfInterval(toTimeZone(timestamp, ?), " + test.wantInterval + ")"; sql != want {
				t.Errorf("sql = %s, want %s", sql, want)
			}
			if got := test.bucket.datetimeFormat(); got != test.wantFormat {
				t.Errorf("format = %q, want %q", got, test.wantFormat)
			}
		})
	}
}

func TestDashboardPrefixNameErrors(t *testing.T) {
	httpCollection, _ := FindDashboardCollection("http")
	errorsCollection, _ := FindDashboardCollection("errors")
	names := []string{"request_header.X-Trace", "request_header.", "os_name"}
	got := []string{}
	for _, nameError := range DashboardPrefixNameErrors([]*DashboardCollection{httpCollection}, names) {
		got = append(got, nameError.Name)
	}
	if fmt.Sprint(got) != "[request_header.]" {
		t.Errorf("name errors for http = %v, want only the header without a name", got)
	}
	nameErrors := DashboardPrefixNameErrors([]*DashboardCollection{errorsCollection}, names[:1])
	if len(nameErrors) != 1 || !strings.Contains(nameErrors[0].Message, `collection "errors" has no field`) {
		t.Errorf("name errors for errors = %v, want one for the missing header", nameErrors)
	}
}

func TestDashboardCollections(t *testing.T) {
	summaries := ListDashboardCollections()
	if len(summaries) != len(dashboardCollections) {
		t.Fatalf("got %d summaries, want %d", len(summaries), len(dashboardCollections))
	}
	for _, summary := range summaries {
		if _, ok := FindDashboardCollection(summary.Name); !ok || summary.Label == "" || summary.Group == "" {
			t.Errorf("summary %+v: want a findable collection with a label and group", summary)
		}
	}

	found, err := FindDashboardCollections([]string{"events", "errors", "events"})
	if err != nil || fmt.Sprint(dashboardCollectionNames(found)) != "[events errors]" {
		t.Errorf("FindDashboardCollections = %v, %v; want each collection once, in order", dashboardCollectionNames(found), err)
	}
	if _, err := FindDashboardCollections([]string{"events", "crashes"}); err == nil || !strings.Contains(err.Error(), `"crashes"`) {
		t.Errorf("unknown collection: err = %v, want an error that names it", err)
	}
	if _, ok := FindDashboardCollection("crashes"); ok {
		t.Errorf("FindDashboardCollection found an unknown collection")
	}
}

func TestDashboardTileFieldFlags(t *testing.T) {
	events, _ := FindDashboardCollection("events")
	version, _, _ := events.field("version_name")
	field := newDashboardTileField(version)
	if !field.Breakdown || !field.Control || !field.CountDistinct || field.Calculate || field.Group != "Version" {
		t.Errorf("version_name = %+v; want Version group with breakdown, control and distinct count", field)
	}

	narrow := field.sharedWith(DashboardTileField{
		Operators: []dynamicquery.Operator{dynamicquery.OperatorIn},
		Breakdown: false, Control: true, CountDistinct: true,
	})
	if narrow.Breakdown || !narrow.Control || fmt.Sprint(narrow.Operators) != "[in]" {
		t.Errorf("shared field = %+v; want only the operators and uses that both fields have", narrow)
	}
	if len(field.Operators) < 2 {
		t.Errorf("sharedWith changed the operators of the original field")
	}

	groups := DashboardTileFieldGroups([]DashboardTileField{{Group: "OS"}, {Group: "Version"}, {Group: "OS"}})
	if fmt.Sprint(groups) != "[OS Version]" {
		t.Errorf("groups = %v, want [OS Version]", groups)
	}
}

func TestDashboardCustomFieldExpressionAndCalculationByValueType(t *testing.T) {
	const value = "if(mapContains(user_defined_attribute, 'plan'), tupleElement(user_defined_attribute['plan'], 2), null)"
	tests := []struct {
		valueType dynamicquery.ValueType
		wantExpr  string
		calculate bool
	}{
		{dynamicquery.ValueTypeString, value, false},
		{dynamicquery.ValueTypeInt64, "toInt64OrNull(" + value + ")", true},
		{dynamicquery.ValueTypeFloat64, "toFloat64OrNull(" + value + ")", true},
		{dynamicquery.ValueTypeBool, "toBool(" + value + " = 'true')", false},
	}
	for _, test := range tests {
		t.Run(string(test.valueType), func(t *testing.T) {
			field := dashboardCustomField(dynamicquery.CustomField("plan", test.valueType))
			if field.Expr != test.wantExpr || field.Calculate != test.calculate || !field.Breakdown || field.Label != "plan" || field.Group != "Custom Attributes" {
				t.Errorf("field = %+v; want expression %q, calculate %v, and breakdown label plan in the Custom Attributes group", field, test.wantExpr, test.calculate)
			}
		})
	}
}

func TestDashboardTileFieldCanBeAControl(t *testing.T) {
	tests := []struct {
		field dynamicquery.Field
		want  bool
	}{
		{dynamicquery.Field{ValueType: dynamicquery.ValueTypeString, Operators: []dynamicquery.Operator{dynamicquery.OperatorIn}, ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample}, true},
		{dynamicquery.Field{ValueType: dynamicquery.ValueTypeEnum, Operators: []dynamicquery.Operator{dynamicquery.OperatorIn}, ValueSuggestionMode: dynamicquery.ValueSuggestionModeFullList, EnumValues: []string{"a"}}, true},
		{dynamicquery.Field{ValueType: dynamicquery.ValueTypeBool, Operators: []dynamicquery.Operator{dynamicquery.OperatorEq}, ValueSuggestionMode: dynamicquery.ValueSuggestionModeFullList, EnumValues: []string{"true", "false"}}, true},
		{dynamicquery.Field{ValueType: dynamicquery.ValueTypeUUID, Operators: []dynamicquery.Operator{dynamicquery.OperatorIn}, ValueSuggestionMode: dynamicquery.ValueSuggestionModeNone}, false},
		{dynamicquery.Field{ValueType: dynamicquery.ValueTypeString, Operators: []dynamicquery.Operator{dynamicquery.OperatorContains}, ValueSuggestionMode: dynamicquery.ValueSuggestionModeNone}, false},
		{dynamicquery.Field{ValueType: dynamicquery.ValueTypeUInt16, Operators: []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorGt}, ValueSuggestionMode: dynamicquery.ValueSuggestionModeNone}, false},
	}
	for _, test := range tests {
		if got := (dashboardCollectionField{Field: test.field}).canBeControl(); got != test.want {
			t.Errorf("%+v: want %v, got %v", test.field, test.want, got)
		}
	}
}

func TestDashboardTileControlsFilterRowsBySelectedValues(t *testing.T) {
	query := mustPrepareTile(t, `{"chart_type": "stat", "controls": ["version_name", "foreground"],
		"calculations": [{"name": "n", "collection": "errors", "op": "count"}]}`)
	if err := query.setControls(controlsFilter(t, "version_name:in:[1.0,1.1] AND foreground:eq:true")); err != nil {
		t.Fatal(err)
	}
	statements, err := query.statements(time.Now().Add(-time.Hour), time.Now(), "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(statements.Rows.SQL, "(`attribute.app_version`) in ?") || !strings.Contains(statements.Rows.SQL, "`app_hang.foreground`))) = ?") {
		t.Errorf("want an in condition for the version and an eq condition for the bool, got %s", statements.Rows.SQL)
	}

	var filterErr *dynamicquery.ValidationError
	if err := query.setControls(controlsFilter(t, "foreground:eq:[true,false]")); !errors.As(err, &filterErr) {
		t.Errorf("two values for a bool control: want a ValidationError, got %v", err)
	}
	if err := query.setControls(controlsFilter(t, "os_name:in:ios")); !errors.As(err, &filterErr) || !strings.Contains(err.Error(), `use only these fields: "version_name", "foreground"`) {
		t.Errorf("a field that is not a control: want a ValidationError that lists the controls, got %v", err)
	}
	if err := query.setControls(nil); err != nil || query.controls != nil {
		t.Errorf("setControls(nil) = %v with controls %v, want no controls", err, query.controls)
	}

	noControls := mustPrepareTile(t, `{"chart_type": "stat", "calculations": [`+countEvents+`]}`)
	if err := noControls.setControls(controlsFilter(t, "os_name:in:ios")); !errors.As(err, &filterErr) || !strings.Contains(err.Error(), "this tile has no controls") {
		t.Errorf("a tile without controls: want a ValidationError that says so, got %v", err)
	}
}

func TestDashboardTileStatements(t *testing.T) {
	to := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	from := to.Add(-6 * time.Hour)
	errCount := `{"name": "crashes", "collection": "errors", "op": "count"}`
	tests := []struct {
		name        string
		spec        string
		wantRows    []string
		notRows     []string
		wantTotal   bool
		wantBucket  *DashboardTileBucket
		wantTimeArg bool
	}{
		{
			name: "stat reads one value without groups",
			spec: `{"chart_type": "stat", "calculations": [` + countEvents + `]}`,
			wantRows: []string{
				"coalesce(__a0, 0) as __c0", "count()", "from events", "team_id = toUUID(?) and app_id = toUUID(?)",
			},
			notRows: []string{"group by", "__time", "limit"},
		},
		{
			name: "table groups, orders, limits and filters by having",
			spec: `{"chart_type": "table_categorical", "breakdowns": ["os_name"], "orders": [{"by": "n", "direction": "desc"}],
				"havings": [{"by": "n", "operator": "gt", "value": 3}], "limit": 5, "calculations": [` + countEvents + `]}`,
			wantRows: []string{"group by __b0", "where __c0 > ?", "order by __c0 desc, __b0 asc", "limit 5"},
		},
		{
			name:     "orders by a breakdown are not repeated",
			spec:     `{"chart_type": "table_categorical", "breakdowns": ["os_name"], "orders": [{"by": "os_name", "direction": "desc"}], "calculations": [` + countEvents + `]}`,
			wantRows: []string{"order by __b0 desc", "limit 100"},
			notRows:  []string{"__b0 asc"},
		},
		{
			name: "line chart limits whole series and orders by time",
			spec: `{"chart_type": "line_time", "granularity": 3600, "breakdowns": ["os_name"], "calculations": [` + countEvents + `]}`,
			wantRows: []string{
				"with __groups as (select __b0 from (", " limit 50) ", "formatDateTime(__time, ?)", "toStartOfInterval(toTimeZone(timestamp, ?), interval 1 hour)",
				"where __b0 in (select __b0 from __groups)", "order by __time, __b0 asc",
			},
			wantBucket:  &DashboardTileBucket{Unit: "second", Size: 3600},
			wantTimeArg: true,
		},
		{
			name:       "time chart with several breakdowns matches tuples",
			spec:       `{"chart_type": "bar_stacked_time", "breakdowns": ["os_name", "os_version"], "calculations": [` + countEvents + `]}`,
			wantRows:   []string{"where (__b0, __b1) in (select __b0, __b1 from __groups)"},
			wantBucket: &DashboardTileBucket{Unit: "second", Size: 60}, wantTimeArg: true,
		},
		{
			name:       "time chart without breakdowns or havings has no groups",
			spec:       `{"chart_type": "line_time", "calculations": [` + countEvents + `]}`,
			wantRows:   []string{"group by __time", "order by __time"},
			notRows:    []string{"__groups"},
			wantBucket: &DashboardTileBucket{Unit: "second", Size: 60}, wantTimeArg: true,
		},
		{
			name: "having on a time chart without breakdowns keeps the whole line or none",
			spec: `{"chart_type": "line_time", "havings": [{"by": "n", "operator": "gte", "value": 1}], "calculations": [` + countEvents + `]}`,
			wantRows: []string{
				"group by grouping sets ((__time), ())", "any(if(__total, __c0, null)) over () as __range__c0", "where __range__c0 >= ? and not __total",
			},
			notRows:    []string{"__groups"},
			wantBucket: &DashboardTileBucket{Unit: "second", Size: 60}, wantTimeArg: true,
		},
		{
			name:       "sparkline reads buckets and a total",
			spec:       `{"chart_type": "stat_sparkline", "calculations": [` + countEvents + `]}`,
			wantRows:   []string{"select __total, formatDateTime(__time, ?)", "group by grouping sets ((__time), ())", "order by __time"},
			notRows:    []string{"not __total"},
			wantTotal:  true,
			wantBucket: &DashboardTileBucket{Unit: "second", Size: 60}, wantTimeArg: true,
		},
		{
			name: "collections join on the groups and a missing count is 0",
			spec: `{"chart_type": "table_categorical", "breakdowns": ["os_name"], "calculations": [` + countEvents + `, {"name": "slow", "collection": "spans", "op": "avg", "field": "duration"}],
				"formulas": [{"name": "ratio", "expression": "$n / $slow"}]}`,
			wantRows: []string{"coalesce(__d0.__b0, __d1.__b0) as __b0", "full outer join", "on isNotDistinctFrom(__d0.__b0, __d1.__b0)", "coalesce(__a0, 0)", "nullIf(__a1, 0)", " as __f0"},
			notRows:  []string{"coalesce(__a1, 0)"},
		},
		{
			name:     "collections without groups cross join",
			spec:     `{"chart_type": "stat", "calculations": [` + countEvents + `, {"name": "s", "collection": "spans", "op": "count"}], "formulas": [{"name": "f", "expression": "$n + $s"}]}`,
			wantRows: []string{"cross join"},
			notRows:  []string{" on "},
		},
		{
			name: "collections on one table share a scan and count only their own rows",
			spec: `{"chart_type": "table_categorical", "breakdowns": ["os_name"], "filters": {"condition": {"key_name": "os_name", "operator": "in", "values": [{"text": "android"}]}},
				"calculations": [` + countEvents + `, ` + errCount + `], "formulas": [{"name": "f", "expression": "$crashes / $n"}]}`,
			wantRows: []string{
				"countIf(((`attribute.os_name`) in ?))", "countIf(type in ('exception', 'anr', 'app_hang') and ((`attribute.os_name`) in ?))",
				"and ((((`attribute.os_name`) in ?)) or (type in ('exception', 'anr', 'app_hang') and ((`attribute.os_name`) in ?)))",
			},
			notRows: []string{"join", "__d1"},
		},
		{
			name: "count includes only rows matching the calculation filter",
			spec: `{"chart_type": "stat", "calculations": [
				{"name": "n", "collection": "events", "op": "count", "where": {"condition": {"key_name": "os_name", "operator": "in", "values": [{"text": "android"}]}}}]}`,
			wantRows: []string{"countIf("},
		},
		{
			name:     "quantile of a field",
			spec:     `{"chart_type": "stat", "calculations": [{"name": "p", "collection": "spans", "op": "p95", "field": "duration"}]}`,
			wantRows: []string{"quantileOrNull(0.95)("},
		},
		{
			name: "quantile with a calculation filter uses IfOrNull to return null when no rows match",
			spec: `{"chart_type": "stat", "calculations": [
				{"name": "p", "collection": "spans", "op": "p90", "field": "duration", "where": {"condition": {"key_name": "os_name", "operator": "in", "values": [{"text": "android"}]}}}]}`,
			wantRows: []string{"quantileIfOrNull(0.9)("},
		},
		{
			name: "filters apply to each collection",
			spec: `{"chart_type": "stat", "filters": {"condition": {"key_name": "os_name", "operator": "in", "values": [{"text": "android"}]}},
				"calculations": [` + countEvents + `, {"name": "s", "collection": "spans", "op": "count"}], "formulas": [{"name": "f", "expression": "$n + $s"}]}`,
			wantRows: []string{"from events", "from spans", " in ?"},
		},
		{
			name: "a bool filter applies to the whole field expression",
			spec: `{"chart_type": "stat", "filters": {"condition": {"key_name": "memory_error", "operator": "eq", "values": [{"text": "false"}]}},
				"calculations": [` + errCount + `]}`,
			wantRows: []string{"(toBool(type = 'exception' and `exception.memory_error` != '')) = ?"},
		},
		{
			name:     "header breakdown reads the header map",
			spec:     `{"chart_type": "table_categorical", "breakdowns": ["request_header.X-Trace"], "calculations": [{"name": "n", "collection": "http", "op": "count"}]}`,
			wantRows: []string{"lower(k) = lower('X-Trace')", "http_request_headers"},
		},
		{
			name:     "checkpoint calculation reads the checkpoint time",
			spec:     `{"chart_type": "stat", "calculations": [{"name": "p", "collection": "spans", "op": "p50", "field": "checkpoint.drawn"}]}`,
			wantRows: []string{"arrayFirstOrNull(c -> c.1 = 'drawn', checkpoints)"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			query := mustPrepareTile(t, test.spec)
			statements, err := query.statements(from, to, "Asia/Kolkata")
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range test.wantRows {
				if !strings.Contains(statements.Rows.SQL, want) {
					t.Errorf("rows SQL lacks %q:\n%s", want, statements.Rows.SQL)
				}
			}
			for _, notWant := range test.notRows {
				if strings.Contains(statements.Rows.SQL, notWant) {
					t.Errorf("rows SQL has %q:\n%s", notWant, statements.Rows.SQL)
				}
			}
			if strings.Count(statements.Rows.SQL, "?") != len(statements.Rows.Args) {
				t.Errorf("rows SQL has %d placeholders for %d args:\n%s", strings.Count(statements.Rows.SQL, "?"), len(statements.Rows.Args), statements.Rows.SQL)
			}
			if statements.WithTotal != test.wantTotal {
				t.Errorf("with total = %v, want %v", statements.WithTotal, test.wantTotal)
			}
			if (statements.Bucket == nil) != (test.wantBucket == nil) || (test.wantBucket != nil && *statements.Bucket != *test.wantBucket) {
				t.Errorf("bucket = %v, want %v", statements.Bucket, test.wantBucket)
			}
			if test.wantTimeArg && !slices.Contains(statements.Rows.Args, any("Asia/Kolkata")) {
				t.Errorf("args = %v, want the time zone as a bind value", statements.Rows.Args)
			}
		})
	}
}

func TestDashboardTileResultColumns(t *testing.T) {
	tests := []struct {
		name string
		spec string
		want string
	}{
		{"time chart has a time column first", `{"chart_type": "line_time", "breakdowns": ["os_name"], "calculations": [` + countEvents + `]}`,
			"time:time os_name:breakdown n:value"},
		{"categorical chart has no time column", `{"chart_type": "table_categorical", "breakdowns": ["os_name"], "calculations": [` + countEvents + `]}`,
			"os_name:breakdown n:value"},
		{"sparkline has a time column", `{"chart_type": "stat_sparkline", "calculations": [` + countEvents + `]}`,
			"time:time n:value"},
		{"field ops use the unit of the field", `{"chart_type": "stat", "calculations": [{"name": "d", "collection": "spans", "op": "avg", "field": "duration"}]}`,
			"d:value:milliseconds"},
		{"count has no unit", `{"chart_type": "stat", "calculations": [` + countEvents + `]}`,
			"n:value"},
		{"formulas replace the calculations", `{"chart_type": "stat", "calculations": [` + countEvents + `], "formulas": [{"name": "f", "expression": "$n", "unit": "kibibytes"}]}`,
			"f:value:kibibytes"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			parts := []string{}
			for _, column := range mustPrepareTile(t, test.spec).resultColumns() {
				part := column.Name + ":" + column.Kind
				if column.Unit != "" {
					part += ":" + string(column.Unit)
				}
				parts = append(parts, part)
			}
			if got := strings.Join(parts, " "); got != test.want {
				t.Errorf("columns = %s, want %s", got, test.want)
			}
		})
	}
}

func TestDashboardDraftsValidate(t *testing.T) {
	validSpec := json.RawMessage(`{"chart_type": "stat", "calculations": [` + countEvents + `]}`)
	validLayout := &DashboardTileLayout{X: 0, Y: 0, W: 6, H: 4}
	tests := []struct {
		name    string
		err     error
		wantErr string
	}{
		{"dashboard name", DashboardDraft{Name: "Overview"}.Validate(), ""},
		{"dashboard name is blank", DashboardDraft{Name: "  "}.Validate(), "name is required"},
		{"dashboard name is too long", DashboardDraft{Name: strings.Repeat("a", maxDashboardNameLength+1)}.Validate(), "at most 256 characters"},
		{"dashboard name counts characters", DashboardDraft{Name: strings.Repeat("é", maxDashboardNameLength)}.Validate(), ""},
		{"tile draft", DashboardTileDraft{Name: "Taps", Spec: validSpec}.Validate(), ""},
		{"tile name is blank", DashboardTileDraft{Name: " ", Spec: validSpec}.Validate(), "name is required"},
		{"tile name is too long", DashboardTileDraft{Name: strings.Repeat("a", maxTileNameLength+1), Spec: validSpec}.Validate(), "at most 256 characters"},
		{"tile spec is not JSON", DashboardTileDraft{Name: "Taps", Spec: json.RawMessage(`nope`)}.Validate(), "not valid JSON"},
		{"tile spec is missing", DashboardTileDraft{Name: "Taps"}.Validate(), "spec is empty"},
		{"new tile without a layout", NewDashboardTile{DashboardTileDraft: DashboardTileDraft{Name: "Taps", Spec: validSpec}}.Validate(), ""},
		{"new tile with a layout", NewDashboardTile{DashboardTileDraft: DashboardTileDraft{Name: "Taps", Spec: validSpec}, Layout: validLayout}.Validate(), ""},
		{"new tile with a bad layout", NewDashboardTile{DashboardTileDraft: DashboardTileDraft{Name: "Taps", Spec: validSpec}, Layout: &DashboardTileLayout{W: 2, H: 4}}.Validate(), "tile width"},
		{"new tile with a bad draft", NewDashboardTile{DashboardTileDraft: DashboardTileDraft{Spec: validSpec}, Layout: validLayout}.Validate(), "name is required"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.wantErr == "" {
				if test.err != nil {
					t.Errorf("want no error, got %v", test.err)
				}
				return
			}
			if test.err == nil || !strings.Contains(test.err.Error(), test.wantErr) {
				t.Errorf("want an error with %q, got %v", test.wantErr, test.err)
			}
		})
	}
}

func TestDashboardLayoutValidate(t *testing.T) {
	tests := []struct {
		name    string
		layout  DashboardTileLayout
		wantErr string
	}{
		{"fills the grid", DashboardTileLayout{X: 0, Y: 0, W: 12, H: 3}, ""},
		{"smallest tile at the last column and row", DashboardTileLayout{X: 8, Y: 180, W: 4, H: 20}, ""},
		{"x below the grid", DashboardTileLayout{X: -1, W: 6, H: 4}, "tile x must be between 0 and 11"},
		{"x beyond the grid", DashboardTileLayout{X: 12, W: 6, H: 4}, "tile x must be between 0 and 11"},
		{"too narrow", DashboardTileLayout{W: 3, H: 4}, "tile width must be between 4 and 12"},
		{"ends outside the grid", DashboardTileLayout{X: 8, W: 5, H: 4}, "tile width must be between 4 and 12"},
		{"width past the largest int", DashboardTileLayout{X: 1, W: math.MaxInt, H: 4}, "tile width must be between 4 and 12"},
		{"negative y", DashboardTileLayout{Y: -1, W: 6, H: 4}, "tile y cannot be negative"},
		{"ends below the last row", DashboardTileLayout{Y: 197, W: 6, H: 4}, "tile y plus h must be at most 200"},
		{"too short", DashboardTileLayout{W: 6, H: 2}, "tile height must be between 3 and 20"},
		{"too tall", DashboardTileLayout{W: 6, H: 21}, "tile height must be between 3 and 20"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := DashboardLayout{Tiles: []DashboardTilePosition{{ID: uuid.New(), DashboardTileLayout: test.layout}}}.Validate()
			if test.wantErr == "" {
				if err != nil {
					t.Errorf("want no error, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Errorf("want an error with %q, got %v", test.wantErr, err)
			}
		})
	}

	left := DashboardTilePosition{ID: uuid.New(), DashboardTileLayout: DashboardTileLayout{X: 0, Y: 0, W: 6, H: 4}}
	beside := DashboardTilePosition{ID: uuid.New(), DashboardTileLayout: DashboardTileLayout{X: 6, Y: 0, W: 6, H: 4}}
	if err := (DashboardLayout{Tiles: []DashboardTilePosition{left, beside}}).Validate(); err != nil {
		t.Errorf("tiles side by side: err = %v; want nil", err)
	}
	beside.X = 4
	if err := (DashboardLayout{Tiles: []DashboardTilePosition{left, beside}}).Validate(); err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Errorf("overlapping tiles: err = %v; want an overlap error", err)
	}

	tooMany := DashboardLayout{Tiles: make([]DashboardTilePosition, MaxDashboardTiles+1)}
	if err := tooMany.Validate(); !errors.Is(err, ErrDashboardTileLimit) {
		t.Errorf("layout with %d tiles: err = %v, want ErrDashboardTileLimit", MaxDashboardTiles+1, err)
	}
}
