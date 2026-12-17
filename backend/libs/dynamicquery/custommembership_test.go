package dynamicquery

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const (
	testScope  = " where team_id = toUUID(?) and app_id = toUUID(?) and timestamp >= ? and timestamp <= ?"
	planIn     = "key = ? and type = ? and value in ?"
	retriesGt  = "key = ? and type = ? and toInt64OrNull(value) > ?"
	couponKey  = "key = ?"
	retriesNeq = "key = ? and type = ? and toInt64OrNull(value) = ?"
)

var (
	testFrom = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	testTo   = time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)

	testCustomFields = map[string]Field{
		"custom.plan":    CustomField("plan", ValueTypeString),
		"custom.retries": CustomField("retries", ValueTypeInt64),
		"custom.ratio":   CustomField("ratio", ValueTypeFloat64),
		"custom.premium": CustomField("premium", ValueTypeBool),
		"custom.coupon":  CustomField("coupon", ValueTypeString),
	}
)

func testBinder() *CustomBinder {
	return &CustomBinder{
		Source:       CustomKeySource{Table: "attrs", IDColumn: "span_id"},
		Scope:        CustomKeyScope{TeamID: testTeamID, AppID: testAppID, From: testFrom, To: testTo},
		FieldsByName: testCustomFields,
	}
}

func subquery(operator, conditions string) string {
	return "span_id " + operator + " (select span_id from attrs" + testScope + conditions + ")"
}

func scopeArgs() []any {
	return []any{testTeamID, testAppID, testFrom, testTo}
}

func condition(keyName string, operator Operator, texts ...string) Condition {
	return Condition{KeyName: keyName, Operator: operator, Values: values(texts...)}
}

func TestCustomBinderBindsOneCondition(t *testing.T) {
	tests := []struct {
		name      string
		condition Condition
		wantSQL   string
		wantArgs  []any
	}{
		{"string in", condition("custom.plan", OperatorIn, "pro", "team"), subquery("in", " and "+planIn), []any{"plan", "string", []string{"pro", "team"}}},
		{"string not in matches the ids without the value", condition("custom.plan", OperatorNotIn, "free"), subquery("not in", " and "+planIn), []any{"plan", "string", []string{"free"}}},
		{"string contains escapes wildcards", condition("custom.plan", OperatorContains, "5%"), subquery("in", " and key = ? and type = ? and value ilike ?"), []any{"plan", "string", `%5\%%`}},
		{"string not contains", condition("custom.plan", OperatorNotContains, "a"), subquery("not in", " and key = ? and type = ? and value ilike ?"), []any{"plan", "string", "%a%"}},
		{"string starts with", condition("custom.plan", OperatorStartsWith, "a_"), subquery("in", " and key = ? and type = ? and value ilike ?"), []any{"plan", "string", `a\_%`}},
		{"string ends with", condition("custom.plan", OperatorEndsWith, "a"), subquery("in", " and key = ? and type = ? and value ilike ?"), []any{"plan", "string", "%a"}},
		{"is set matches the key in any type", condition("custom.retries", OperatorIsSet), subquery("in", " and "+couponKey), []any{"retries"}},
		{"is not set excludes the key in any type", condition("custom.retries", OperatorIsNotSet), subquery("not in", " and "+couponKey), []any{"retries"}},
		{"integer comparison", condition("custom.retries", OperatorGt, "3"), subquery("in", " and "+retriesGt), []any{"retries", "int64", int64(3)}},
		{"integer not equal excludes the equal rows", condition("custom.retries", OperatorNeq, "3"), subquery("not in", " and "+retriesNeq), []any{"retries", "int64", int64(3)}},
		{"float comparison", condition("custom.ratio", OperatorLte, "0.5"), subquery("in", " and key = ? and type = ? and toFloat64OrNull(value) <= ?"), []any{"ratio", "float64", 0.5}},
		{"float not equal", condition("custom.ratio", OperatorNeq, "0.5"), subquery("not in", " and key = ? and type = ? and toFloat64OrNull(value) = ?"), []any{"ratio", "float64", 0.5}},
		{"bool eq stores canonical text", condition("custom.premium", OperatorEq, "TRUE"), subquery("in", " and key = ? and type = ? and value = ?"), []any{"premium", "bool", "true"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stmt, err := testBinder().Bind(LogicalAnd, []Condition{test.condition})
			if err != nil {
				t.Fatalf("bind: %v", err)
			}
			defer stmt.Close()

			if got := stmt.String(); got != test.wantSQL {
				t.Errorf("\n got %s\nwant %s", got, test.wantSQL)
			}
			mustEqual(t, "args", stmt.Args(), append(scopeArgs(), test.wantArgs...))
		})
	}
}

func TestCustomBinderRefusesWhatItCannotBind(t *testing.T) {
	tests := []struct {
		name      string
		condition Condition
		wantError string
	}{
		{"an unknown field", condition("custom.missing", OperatorIn, "a"), `"custom.missing"`},
		{"an operator the type lacks", condition("custom.plan", OperatorGt, "a"), `cannot be filtered with "gt"`},
		{"a non-integer on an integer field", condition("custom.retries", OperatorGt, "x"), `takes an integer, got "x"`},
		{"a non-integer on an integer not-equal", condition("custom.retries", OperatorNeq, "x"), `takes an integer`},
		{"a non-number on a float field", condition("custom.ratio", OperatorGt, "x"), `takes a number, got "x"`},
		{"a non-number on a float not-equal", condition("custom.ratio", OperatorNeq, "x"), `takes a number`},
		{"a non-boolean on a bool field", condition("custom.premium", OperatorEq, "x"), `takes true or false, got "x"`},
		{"a bool operator other than eq", condition("custom.premium", OperatorNeq, "true"), `cannot be filtered with "neq"`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := testBinder().Bind(LogicalAnd, []Condition{test.condition})
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Errorf("want error containing %q, got %v", test.wantError, err)
			}
			if _, known := testCustomFields[test.condition.KeyName]; !known && !errors.Is(err, ErrKeyNotSupported) {
				t.Errorf("want ErrKeyNotSupported for an unknown field, got %v", err)
			}
		})
	}
}

func TestCustomBinderBindsSourceAndScope(t *testing.T) {
	t.Run("extra scope follows the time range", func(t *testing.T) {
		binder := testBinder()
		binder.Source.ExtraScope = "bug_report = true"

		stmt, err := binder.Bind(LogicalAnd, []Condition{condition("custom.coupon", OperatorIsSet)})
		if err != nil {
			t.Fatalf("bind: %v", err)
		}
		defer stmt.Close()

		want := "span_id in (select span_id from attrs" + testScope + " and bug_report = true and key = ?)"
		if got := stmt.String(); got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
	})

	t.Run("the entity column is compared against the id column", func(t *testing.T) {
		binder := testBinder()
		binder.Source = CustomKeySource{Table: "attrs", IDColumn: "event_id", EntityColumn: "id"}

		stmt, err := binder.Bind(LogicalAnd, []Condition{condition("custom.coupon", OperatorIsSet)})
		if err != nil {
			t.Fatalf("bind: %v", err)
		}
		defer stmt.Close()

		want := "id in (select event_id from attrs" + testScope + " and key = ?)"
		if got := stmt.String(); got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
	})

	t.Run("version lists narrow the scan before the key conditions", func(t *testing.T) {
		binder := testBinder()
		binder.Scope.VersionNames = [][]string{{"1.0", "1.1"}, {"2.0"}}
		binder.Scope.VersionCodes = [][]string{{"10"}}

		stmt, err := binder.Bind(LogicalAnd, []Condition{condition("custom.plan", OperatorIn, "pro")})
		if err != nil {
			t.Fatalf("bind: %v", err)
		}
		defer stmt.Close()

		versions := " and tupleElement(app_version, 1) in ? and tupleElement(app_version, 1) in ? and tupleElement(app_version, 2) in ?"
		if got, want := stmt.String(), subquery("in", versions+" and "+planIn); got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
		want := append(scopeArgs(), []string{"1.0", "1.1"}, []string{"2.0"}, []string{"10"}, "plan", "string", []string{"pro"})
		mustEqual(t, "args", stmt.Args(), want)
	})
}

func TestCustomBinderBindsAGroupInOneScan(t *testing.T) {
	plan := condition("custom.plan", OperatorIn, "pro")
	retries := condition("custom.retries", OperatorGt, "3")
	notFree := condition("custom.plan", OperatorNotIn, "free")
	noCoupon := condition("custom.coupon", OperatorIsNotSet)

	planMatch := []any{"plan", "string", []string{"pro"}}
	retriesMatch := []any{"retries", "int64", int64(3)}
	notFreeMatch := []any{"plan", "string", []string{"free"}}
	couponMatch := []any{"coupon"}

	cat := func(parts ...[]any) []any {
		out := scopeArgs()
		for _, part := range parts {
			out = append(out, part...)
		}
		return out
	}

	tests := []struct {
		name       string
		operator   LogicalOperator
		conditions []Condition
		wantSQL    string
		wantArgs   []any
	}{
		{
			name: "and of positives requires every count above zero", operator: LogicalAnd, conditions: []Condition{plan, retries},
			wantSQL:  subquery("in", " and key in ? group by span_id having countIf("+planIn+") > 0 and countIf("+retriesGt+") > 0"),
			wantArgs: cat([]any{[]string{"plan", "retries"}}, planMatch, retriesMatch),
		},
		{
			name: "and of a positive and a negated keeps ids with a positive match and no row matching the negated condition", operator: LogicalAnd, conditions: []Condition{plan, noCoupon},
			wantSQL:  subquery("in", " and key in ? group by span_id having countIf("+planIn+") > 0 and countIf("+couponKey+") = 0"),
			wantArgs: cat([]any{[]string{"plan", "coupon"}}, planMatch, couponMatch),
		},
		{
			name: "and of negated conditions excludes ids with any row matching either negated condition", operator: LogicalAnd, conditions: []Condition{notFree, noCoupon},
			wantSQL:  subquery("not in", " and key in ? group by span_id having countIf("+planIn+") > 0 or countIf("+couponKey+") > 0"),
			wantArgs: cat([]any{[]string{"plan", "coupon"}}, notFreeMatch, couponMatch),
		},
		{
			name: "and lists a repeated key once", operator: LogicalAnd, conditions: []Condition{plan, notFree},
			wantSQL:  subquery("in", " and key in ? group by span_id having countIf("+planIn+") > 0 and countIf("+planIn+") = 0"),
			wantArgs: cat([]any{[]string{"plan"}}, planMatch, notFreeMatch),
		},
		{
			name: "or of positives shares one scan", operator: LogicalOr, conditions: []Condition{plan, retries},
			wantSQL:  subquery("in", " and key in ? group by span_id having countIf("+planIn+") > 0 or countIf("+retriesGt+") > 0"),
			wantArgs: cat([]any{[]string{"plan", "retries"}}, planMatch, retriesMatch),
		},
		{
			name: "or of a positive and a negated condition uses two branches", operator: LogicalOr, conditions: []Condition{noCoupon, plan},
			wantSQL:  subquery("in", " and "+planIn) + " or " + subquery("not in", " and "+couponKey),
			wantArgs: append(cat(planMatch), cat(couponMatch)...),
		},
		{
			name: "or of positive conditions shares a scan and keeps a branch for the negated condition", operator: LogicalOr, conditions: []Condition{plan, noCoupon, retries},
			wantSQL: subquery("in", " and key in ? group by span_id having countIf("+planIn+") > 0 or countIf("+retriesGt+") > 0") +
				" or " + subquery("not in", " and "+couponKey),
			wantArgs: append(cat([]any{[]string{"plan", "retries"}}, planMatch, retriesMatch), cat(couponMatch)...),
		},
		{
			name: "or of negated conditions uses one branch per condition", operator: LogicalOr, conditions: []Condition{notFree, noCoupon},
			wantSQL:  subquery("not in", " and "+planIn) + " or " + subquery("not in", " and "+couponKey),
			wantArgs: append(cat(notFreeMatch), cat(couponMatch)...),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stmt, err := testBinder().Bind(test.operator, test.conditions)
			if err != nil {
				t.Fatalf("bind: %v", err)
			}
			defer stmt.Close()

			if got := stmt.String(); got != test.wantSQL {
				t.Errorf("\n got %s\nwant %s", got, test.wantSQL)
			}
			mustEqual(t, "args", stmt.Args(), test.wantArgs)
		})
	}

	t.Run("a refused condition in a group fails the group", func(t *testing.T) {
		_, err := testBinder().Bind(LogicalAnd, []Condition{plan, condition("custom.plan", OperatorGt, "a")})
		if err == nil || !strings.Contains(err.Error(), `cannot be filtered with "gt"`) {
			t.Errorf("want the refused operator in the error, got %v", err)
		}
	})
}
