//go:build integration

package measure

import (
	"slices"
	"testing"
	"time"

	"backend/libs/dynamicquery"
	"backend/libs/event"
	"backend/libs/filter"
	"backend/libs/group"
	"backend/testinfra"

	"github.com/google/uuid"
)

// 32-char fingerprints (events.exception.fingerprint and anr.fingerprint are
// FixedString(32)).
const (
	fpCrash         = "0000000000000000000000000000c001"
	fpANR           = "0000000000000000000000000000c002"
	fpHandled       = "0000000000000000000000000000c003"
	fpUnhandled     = "0000000000000000000000000000c004"
	fpLegacyCrash   = "0000000000000000000000000000c005"
	fpLegacyHandled = "0000000000000000000000000000c006"
	fpPatched       = "0000000000000000000000000000c007"
	fpAppHang       = "0000000000000000000000000000c008"
)

// appHangDurations are the durations the fixture's app hangs blocked the
// main thread for, in milliseconds.
var appHangDurations = map[string]uint32{
	event.AppHangStateKilled:    8000,
	event.AppHangStateRecovered: 2500,
}

type errorKindsFixture struct {
	plotFixture
	ts         time.Time
	patchID    uuid.UUID
	crashEvent uuid.UUID
}

// newErrorKindsFixture seeds one event and its group row for every error
// kind: crash, ANR, handled, unhandled, the two legacy shapes with no
// severity, a crash on a later version with an OTA patch, and an app hang
// that was killed once and recovered once, which share one group.
func newErrorKindsFixture(t *testing.T) errorKindsFixture {
	t.Helper()

	f := errorKindsFixture{
		plotFixture: newPlotFixture(t),
		ts:          time.Now().UTC(),
		patchID:     uuid.New(),
		crashEvent:  uuid.New(),
	}
	teamID, appID := f.teamIDStr(), f.appIDStr()

	// Readers index into the exceptions list, so it must not be empty.
	const exceptionsJSON = `[{"type":"java.lang.RuntimeException","message":"Test error","frames":[]}]`

	android := func(row testinfra.EventRow) testinfra.EventRow {
		row.Timestamp = f.ts
		row.ExceptionsJSON = exceptionsJSON
		row.AppVersion = "1.1.0"
		row.AppBuild = "110"
		row.OSName = "android"
		row.OSVersion = "14"
		row.CountryCode = "US"
		row.NetworkProvider = "carrier"
		row.NetworkType = "wifi"
		row.NetworkGeneration = "4g"
		row.DeviceLocale = "en-US"
		row.DeviceManufacturer = "TestCo"
		row.DeviceName = "pixel"
		return row
	}

	seedGroup := func(table, fingerprint string, handled bool) {
		th.SeedGroupRow(f.ctx, t, teamID, appID, testinfra.GroupRow{
			Table: table, Fingerprint: fingerprint, AppVersion: "1.1.0", AppBuild: "110", Handled: handled,
		})
	}

	seedGroup("fatal_exception_groups", fpCrash, false)
	seedEventRows(f.ctx, t, teamID, appID, 1, android(testinfra.EventRow{
		Type: "exception", EventID: f.crashEvent.String(), Fingerprint: fpCrash,
		Severity: "fatal", UserID: "ana",
	}))

	seedGroup("anr_groups", fpANR, false)
	seedEventRows(f.ctx, t, teamID, appID, 1, android(testinfra.EventRow{
		Type: "anr", Fingerprint: fpANR, UserID: "zoe",
	}))

	seedGroup("nonfatal_exception_groups", fpHandled, true)
	seedEventRows(f.ctx, t, teamID, appID, 1, android(testinfra.EventRow{
		Type: "exception", Fingerprint: fpHandled, Severity: "handled",
	}))

	seedGroup("nonfatal_exception_groups", fpUnhandled, false)
	seedEventRows(f.ctx, t, teamID, appID, 1, android(testinfra.EventRow{
		Type: "exception", Fingerprint: fpUnhandled, Severity: "unhandled",
	}))

	seedGroup("fatal_exception_groups", fpLegacyCrash, false)
	seedEventRows(f.ctx, t, teamID, appID, 1, android(testinfra.EventRow{
		Type: "exception", Fingerprint: fpLegacyCrash, Handled: false,
	}))

	seedGroup("nonfatal_exception_groups", fpLegacyHandled, true)
	seedEventRows(f.ctx, t, teamID, appID, 1, android(testinfra.EventRow{
		Type: "exception", Fingerprint: fpLegacyHandled, Handled: true,
	}))

	th.SeedGroupRow(f.ctx, t, teamID, appID, testinfra.GroupRow{
		Table: "fatal_exception_groups", Fingerprint: fpPatched, AppVersion: "1.2.0", AppBuild: "120",
	})
	seedEventRows(f.ctx, t, teamID, appID, 1, testinfra.EventRow{
		Type: "exception", Fingerprint: fpPatched, Severity: "fatal",
		ExceptionsJSON: exceptionsJSON,
		Timestamp:      f.ts, AppVersion: "1.2.0", AppBuild: "120", UserID: "ana",
		OSName: "ios", OSVersion: "18", CountryCode: "IN",
		NetworkProvider: "carrier", NetworkType: "wifi", NetworkGeneration: "5g",
		DeviceLocale: "en-IN", DeviceManufacturer: "Apple", DeviceName: "iphone",
		PatchID: f.patchID, PatchVersion: "1.2.0-patch.3",
	})

	const appHangExceptionsJSON = `[{"thread_name":"main","frames":[{"method_name":"blockMainThread()","file_name":"ViewController.swift","line_num":319,"in_app":true,"frame_index":3,"binary_name":"DemoApp","binary_address":"0x104a10000","symbol_address":"0x104a3f5c0","offset":192}]}]`

	ios := func(row testinfra.EventRow) testinfra.EventRow {
		row.Type = "app_hang"
		row.Fingerprint = fpAppHang
		row.ExceptionsJSON = appHangExceptionsJSON
		row.Timestamp = f.ts
		row.AppVersion = "1.1.0"
		row.AppBuild = "110"
		row.OSName = "ios"
		row.OSVersion = "18"
		row.CountryCode = "IN"
		row.NetworkProvider = "carrier"
		row.NetworkType = "wifi"
		row.NetworkGeneration = "5g"
		row.DeviceLocale = "en-IN"
		row.DeviceManufacturer = "Apple"
		row.DeviceName = "iphone"
		return row
	}

	th.SeedGroupRow(f.ctx, t, teamID, appID, testinfra.GroupRow{
		Table: "app_hang_groups", Fingerprint: fpAppHang, AppVersion: "1.1.0", AppBuild: "110",
		MethodName: "blockMainThread()", FileName: "ViewController.swift",
	})
	for _, state := range []string{event.AppHangStateKilled, event.AppHangStateRecovered} {
		seedEventRows(f.ctx, t, teamID, appID, 1, ios(testinfra.EventRow{
			AppHangState: state, AppHangDuration: appHangDurations[state], UserID: "kai",
		}))
	}

	return f
}

func (f errorKindsFixture) newFilter(exprTree *dynamicquery.ExprTree) *filter.Filter {
	flt := f.errorFilter(f.ts.Add(-time.Hour), f.ts.Add(time.Hour), "UTC", filter.PlotTimeGroupDays)
	flt.ExprTree = exprTree
	return flt
}

// groupIDs returns the listed fingerprints, sorted.
func groupIDs(t *testing.T, f errorKindsFixture, flt *filter.Filter) []string {
	t.Helper()
	groups, _, _, err := f.app.GetErrorGroupsWithFilter(f.ctx, deps.RchPool, flt)
	if err != nil {
		t.Fatalf("GetErrorGroupsWithFilter: %v", err)
	}
	ids := make([]string, len(groups))
	for i, g := range groups {
		ids[i] = g.ID
	}
	slices.Sort(ids)
	return ids
}

func findErrorGroup(groups []group.ErrorGroup, id string) *group.ErrorGroup {
	for i := range groups {
		if groups[i].ID == id {
			return &groups[i]
		}
	}
	return nil
}

func findErrorGroupBySeverity(groups []group.ErrorGroup, id string, severity event.Severity) *group.ErrorGroup {
	for i := range groups {
		if groups[i].ID == id && groups[i].Severity == severity {
			return &groups[i]
		}
	}
	return nil
}

func TestGetErrorGroupsWithFilterCoversEverySource(t *testing.T) {
	f := newErrorKindsFixture(t)

	groups, _, _, err := f.app.GetErrorGroupsWithFilter(f.ctx, deps.RchPool, f.newFilter(nil))
	if err != nil {
		t.Fatalf("GetErrorGroupsWithFilter: %v", err)
	}
	if len(groups) != 8 {
		t.Fatalf("want one row per seeded group, got %d: %+v", len(groups), groups)
	}

	cases := []struct {
		id           string
		wantType     string
		wantSeverity event.Severity
	}{
		{fpCrash, "exception", event.SeverityFatal},
		{fpANR, "anr", event.SeverityFatal},
		{fpHandled, "exception", event.SeverityHandled},
		{fpUnhandled, "exception", event.SeverityUnhandled},
		{fpLegacyCrash, "exception", event.SeverityFatal},
		{fpLegacyHandled, "exception", event.SeverityHandled},
		{fpPatched, "exception", event.SeverityFatal},
	}

	for _, c := range cases {
		g := findErrorGroup(groups, c.id)
		if g == nil {
			t.Errorf("missing row for fingerprint %s", c.id)
			continue
		}
		if g.ErrorType != c.wantType {
			t.Errorf("fingerprint %s: error_type = %q, want %q", c.id, g.ErrorType, c.wantType)
		}
		if g.Severity != c.wantSeverity {
			t.Errorf("fingerprint %s: severity = %q, want %q", c.id, g.Severity, c.wantSeverity)
		}
	}

	g := findErrorGroup(groups, fpAppHang)
	if g == nil {
		t.Fatalf("missing app hang row")
	}
	if g.ErrorType != event.TypeAppHang {
		t.Errorf("app hang: error_type = %q, want %q", g.ErrorType, event.TypeAppHang)
	}
	if g.Severity != "" || g.Type != "" || g.Message != "" {
		t.Errorf("app hang: want no severity, type or message, got %q, %q, %q", g.Severity, g.Type, g.Message)
	}
	if g.MethodName != "blockMainThread()" || g.FileName != "ViewController.swift" {
		t.Errorf("app hang: frame = %s: %s, want ViewController.swift: blockMainThread()", g.FileName, g.MethodName)
	}
	if g.Count != 2 || g.Users != 2 || g.Sessions != 2 {
		t.Errorf("app hang: count, users, sessions = %d, %d, %d, want 2 each", g.Count, g.Users, g.Sessions)
	}
}

func TestGetErrorGroupsWithFilterByErrorType(t *testing.T) {
	f := newErrorKindsFixture(t)

	tests := []struct {
		name     string
		operator dynamicquery.Operator
		values   []string
		want     []string
	}{
		{
			name:   "a crash covers the severity and the legacy unhandled row",
			values: []string{filter.ErrorTypeCrash},
			want:   []string{fpCrash, fpLegacyCrash, fpPatched},
		},
		{
			name:   "an anr",
			values: []string{filter.ErrorTypeANR},
			want:   []string{fpANR},
		},
		{
			name:   "a handled error covers the legacy handled row",
			values: []string{filter.ErrorTypeHandledError},
			want:   []string{fpHandled, fpLegacyHandled},
		},
		{
			name:   "an unhandled error needs a named severity",
			values: []string{filter.ErrorTypeUnhandledError},
			want:   []string{fpUnhandled},
		},
		{
			name:   "an app hang covers both states",
			values: []string{filter.ErrorTypeAppHang},
			want:   []string{fpAppHang},
		},
		{
			name:   "many kinds match either",
			values: []string{filter.ErrorTypeCrash, filter.ErrorTypeANR},
			want:   []string{fpANR, fpCrash, fpLegacyCrash, fpPatched},
		},
		{
			name:     "not in leaves a kind out",
			operator: dynamicquery.OperatorNotIn,
			values:   []string{filter.ErrorTypeCrash},
			want:     []string{fpANR, fpHandled, fpLegacyHandled, fpUnhandled, fpAppHang},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			operator := test.operator
			if operator == "" {
				operator = dynamicquery.OperatorIn
			}
			exprTree := leaf("error_type", operator, test.values...)
			want := slices.Clone(test.want)
			slices.Sort(want)
			if got := groupIDs(t, f, f.newFilter(&exprTree)); !slices.Equal(got, want) {
				t.Fatalf("want %v, got %v", want, got)
			}
		})
	}
}

func TestGetErrorGroupsWithFilterByAttributes(t *testing.T) {
	f := newErrorKindsFixture(t)

	tests := []struct {
		name     string
		exprTree dynamicquery.ExprTree
		want     []string
	}{
		{
			name:     "version name",
			exprTree: leaf("version_name", dynamicquery.OperatorIn, "1.2.0"),
			want:     []string{fpPatched},
		},
		{
			name:     "version code",
			exprTree: leaf("version_code", dynamicquery.OperatorIn, "120"),
			want:     []string{fpPatched},
		},
		{
			name:     "patch id",
			exprTree: leaf("patch_id", dynamicquery.OperatorIn, f.patchID.String()),
			want:     []string{fpPatched},
		},
		{
			name:     "patch version",
			exprTree: leaf("patch_version", dynamicquery.OperatorIn, "1.2.0-patch.3"),
			want:     []string{fpPatched},
		},
		{
			name:     "no patch",
			exprTree: leaf("patch_id", dynamicquery.OperatorIsNotSet),
			want:     []string{fpCrash, fpANR, fpHandled, fpUnhandled, fpLegacyCrash, fpLegacyHandled, fpAppHang},
		},
		{
			name:     "user id",
			exprTree: leaf("user_id", dynamicquery.OperatorIn, "ana"),
			want:     []string{fpCrash, fpPatched},
		},
		{
			name:     "os name",
			exprTree: leaf("os_name", dynamicquery.OperatorIn, "ios"),
			want:     []string{fpPatched, fpAppHang},
		},
		{
			name:     "country",
			exprTree: leaf("country", dynamicquery.OperatorIn, "IN"),
			want:     []string{fpPatched, fpAppHang},
		},
		{
			name: "an error kind and an os name together",
			exprTree: dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
				leaf("error_type", dynamicquery.OperatorIn, filter.ErrorTypeCrash),
				leaf("os_name", dynamicquery.OperatorIn, "android"),
			}},
			want: []string{fpCrash, fpLegacyCrash},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			want := slices.Clone(test.want)
			slices.Sort(want)
			exprTree := test.exprTree
			if got := groupIDs(t, f, f.newFilter(&exprTree)); !slices.Equal(got, want) {
				t.Fatalf("want %v, got %v", want, got)
			}
		})
	}
}

func TestGetErrorGroupsWithFilterByCustomAttribute(t *testing.T) {
	f := newErrorKindsFixture(t)

	th.SeedUDAttrRow(f.ctx, t, f.teamIDStr(), f.appIDStr(), testinfra.UDAttrRow{
		EventID: f.crashEvent.String(), Key: "plan", Value: "pro", Timestamp: f.ts,
	})

	list := func(t *testing.T, exprTree dynamicquery.ExprTree) []string {
		t.Helper()
		flt := f.newFilter(&exprTree)
		resolveCustomKeys(t, flt)
		return groupIDs(t, f, flt)
	}

	t.Run("a value narrows to the error carrying it", func(t *testing.T) {
		if got := list(t, leaf("custom.plan", dynamicquery.OperatorIn, "pro")); !slices.Equal(got, []string{fpCrash}) {
			t.Fatalf("want the crash group, got %v", got)
		}
	})

	t.Run("a custom key beside a built-in key", func(t *testing.T) {
		got := list(t, dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			leaf("custom.plan", dynamicquery.OperatorIn, "pro"),
			leaf("error_type", dynamicquery.OperatorIn, filter.ErrorTypeCrash),
		}})
		if !slices.Equal(got, []string{fpCrash}) {
			t.Fatalf("want the crash group, got %v", got)
		}
	})

	t.Run("an attribute no error carries matches nothing", func(t *testing.T) {
		if got := list(t, leaf("custom.plan", dynamicquery.OperatorIn, "free")); len(got) != 0 {
			t.Fatalf("want no groups, got %v", got)
		}
	})
}

func TestGetErrorGroupsWithFilterPaginates(t *testing.T) {
	f := newErrorKindsFixture(t)

	flt := f.newFilter(nil)
	flt.Limit = 3

	groups, next, previous, err := f.app.GetErrorGroupsWithFilter(f.ctx, deps.RchPool, flt)
	if err != nil {
		t.Fatalf("GetErrorGroupsWithFilter: %v", err)
	}
	if len(groups) != 3 || !next || previous {
		t.Fatalf("want the first page with more to come, got %d groups next=%v previous=%v", len(groups), next, previous)
	}

	flt.Offset = 7
	groups, next, previous, err = f.app.GetErrorGroupsWithFilter(f.ctx, deps.RchPool, flt)
	if err != nil {
		t.Fatalf("GetErrorGroupsWithFilter: %v", err)
	}
	if len(groups) != 1 || next || !previous {
		t.Fatalf("want the last page with pages before it, got %d groups next=%v previous=%v", len(groups), next, previous)
	}
}

// A fingerprint present in both the fatal and nonfatal group tables.
const fpSharedFatalHandled = "0000000000000000000000000000c020"

// TestGetErrorGroupsWithFilterSharedFingerprintCounts guards against the
// count-duplication bug where a fingerprint present in both the fatal and
// nonfatal group tables had the combined event total reported on every
// per-severity row. Each row must carry only the count for its own severity.
func TestGetErrorGroupsWithFilterSharedFingerprintCounts(t *testing.T) {
	f := newPlotFixture(t)
	ts := time.Now().UTC()
	teamID, appID := f.teamIDStr(), f.appIDStr()

	seedExceptionGroup(f.ctx, t, teamID, appID, fpSharedFatalHandled)
	seedNonfatalExceptionGroup(f.ctx, t, teamID, appID, fpSharedFatalHandled, true, false)
	seedIssueEventWithSeverity(f.ctx, t, teamID, appID, fpSharedFatalHandled, "fatal", ts)
	for range 3 {
		seedIssueEventWithSeverity(f.ctx, t, teamID, appID, fpSharedFatalHandled, "handled", ts)
	}

	flt := f.errorFilter(ts.Add(-time.Hour), ts.Add(time.Hour), "UTC", filter.PlotTimeGroupDays)

	groups, _, _, err := f.app.GetErrorGroupsWithFilter(f.ctx, deps.RchPool, flt)
	if err != nil {
		t.Fatalf("GetErrorGroupsWithFilter: %v", err)
	}
	if err := f.app.FillErrorGroupTrends(f.ctx, deps.RchPool, flt, groups); err != nil {
		t.Fatalf("FillErrorGroupTrends: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("want one row per severity class, got %d: %+v", len(groups), groups)
	}

	wantCounts := map[event.Severity]uint64{
		event.SeverityFatal:   1,
		event.SeverityHandled: 3,
	}
	for severity, wantCount := range wantCounts {
		g := findErrorGroupBySeverity(groups, fpSharedFatalHandled, severity)
		if g == nil {
			t.Errorf("missing row for severity %s", severity)
			continue
		}
		if g.Count != wantCount {
			t.Errorf("severity %s: count = %d, want %d", severity, g.Count, wantCount)
		}
		if got := trendTotal(g.Trend); got != wantCount {
			t.Errorf("severity %s: trend total = %d, want %d", severity, got, wantCount)
		}
	}
}

// 32-char fingerprints for is_custom tests.
const (
	fpCustomFatal   = "0000000000000000000000000000c030"
	fpCustomHandled = "0000000000000000000000000000c031"
	fpNativeFatal   = "0000000000000000000000000000c032"
	fpCustomANRish  = "0000000000000000000000000000c033"
)

// TestGetErrorGroupsWithFilterIsCustomPopulated confirms is_custom is true for
// the custom-captured rows and false otherwise, ANRs included since an ANR is
// never custom-captured.
func TestGetErrorGroupsWithFilterIsCustomPopulated(t *testing.T) {
	f := newPlotFixture(t)
	ts := time.Now().UTC()
	teamID, appID := f.teamIDStr(), f.appIDStr()

	seedFatalExceptionGroupWithCustomFlag(f.ctx, t, teamID, appID, fpCustomFatal, true)
	seedIssueEventWithCustomFlag(f.ctx, t, teamID, appID, fpCustomFatal, false, true, ts)

	seedNonfatalExceptionGroup(f.ctx, t, teamID, appID, fpCustomHandled, true, true)
	seedIssueEventWithCustomFlag(f.ctx, t, teamID, appID, fpCustomHandled, true, true, ts)

	seedFatalExceptionGroupWithCustomFlag(f.ctx, t, teamID, appID, fpNativeFatal, false)
	seedIssueEventWithCustomFlag(f.ctx, t, teamID, appID, fpNativeFatal, false, false, ts)

	seedAnrGroup(f.ctx, t, teamID, appID, fpCustomANRish)
	seedIssueEvent(f.ctx, t, teamID, appID, "anr", fpCustomANRish, false, ts)

	flt := f.errorFilter(ts.Add(-time.Hour), ts.Add(time.Hour), "UTC", filter.PlotTimeGroupDays)

	groups, _, _, err := f.app.GetErrorGroupsWithFilter(f.ctx, deps.RchPool, flt)
	if err != nil {
		t.Fatalf("GetErrorGroupsWithFilter: %v", err)
	}
	if len(groups) != 4 {
		t.Fatalf("want 4 rows, got %d: %+v", len(groups), groups)
	}

	want := map[string]bool{
		fpCustomFatal:   true,
		fpCustomHandled: true,
		fpNativeFatal:   false,
		fpCustomANRish:  false,
	}
	for id, wantCustom := range want {
		g := findErrorGroup(groups, id)
		if g == nil {
			t.Errorf("missing row for %s", id)
			continue
		}
		if g.IsCustom != wantCustom {
			t.Errorf("row %s: is_custom = %t, want %t", id, g.IsCustom, wantCustom)
		}
	}
}

func trendTotal(trend []group.TrendPoint) uint64 {
	var total uint64
	for _, point := range trend {
		total += point.Instances
	}
	return total
}

const fpAggregates = "0000000000000000000000000000c040"

func TestGetErrorGroupsWithFilterLeavesOutTrend(t *testing.T) {
	f := newPlotFixture(t)
	teamID, appID := f.teamIDStr(), f.appIDStr()
	ts := time.Now().UTC()

	seedExceptionGroup(f.ctx, t, teamID, appID, fpAggregates)
	seedEventRows(f.ctx, t, teamID, appID, 1, testinfra.EventRow{
		Type: "exception", Fingerprint: fpAggregates, Severity: "fatal", Timestamp: ts,
	})

	flt := f.errorFilter(ts.Add(-time.Hour), ts.Add(time.Hour), "UTC", "")
	groups, _, _, err := f.app.GetErrorGroupsWithFilter(f.ctx, deps.RchPool, flt)
	if err != nil {
		t.Fatalf("GetErrorGroupsWithFilter: %v", err)
	}
	g := findErrorGroup(groups, fpAggregates)
	if g == nil {
		t.Fatalf("missing row for %s", fpAggregates)
	}
	if g.Trend != nil || flt.PlotTimeGroup != "" {
		t.Errorf("want no trend and no plot time group, got %+v and %q", g.Trend, flt.PlotTimeGroup)
	}
}

func TestGetErrorGroupsWithFilterAggregates(t *testing.T) {
	f := newPlotFixture(t)
	teamID, appID := f.teamIDStr(), f.appIDStr()
	ts := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)

	seedExceptionGroup(f.ctx, t, teamID, appID, fpAggregates)
	crash := func(row testinfra.EventRow) testinfra.EventRow {
		row.Type = "exception"
		row.Fingerprint = fpAggregates
		row.Severity = "fatal"
		return row
	}
	sessionID := uuid.NewString()
	seedEventRows(f.ctx, t, teamID, appID, 2, crash(testinfra.EventRow{Timestamp: ts, SessionID: sessionID, InstallationID: uuid.NewString()}))
	seedEventRows(f.ctx, t, teamID, appID, 1, crash(testinfra.EventRow{Timestamp: ts.Add(30 * time.Minute)}))
	lastSeen := ts.Add(90 * time.Minute)
	seedEventRows(f.ctx, t, teamID, appID, 1, crash(testinfra.EventRow{Timestamp: lastSeen}))

	flt := f.errorFilter(ts.Add(-time.Hour), ts.Add(3*time.Hour), "UTC", "")
	groups, _, _, err := f.app.GetErrorGroupsWithFilter(f.ctx, deps.RchPool, flt)
	if err != nil {
		t.Fatalf("GetErrorGroupsWithFilter: %v", err)
	}
	if err := f.app.FillErrorGroupTrends(f.ctx, deps.RchPool, flt, groups); err != nil {
		t.Fatalf("FillErrorGroupTrends: %v", err)
	}
	g := findErrorGroup(groups, fpAggregates)
	if g == nil {
		t.Fatalf("missing row for %s: %+v", fpAggregates, groups)
	}

	if g.Count != 4 {
		t.Errorf("count = %d, want 4", g.Count)
	}
	if g.Users != 3 {
		t.Errorf("users = %d, want 3", g.Users)
	}
	if g.Sessions != 3 {
		t.Errorf("sessions = %d, want 3", g.Sessions)
	}
	if !g.LastSeen.Equal(lastSeen) {
		t.Errorf("last_seen = %v, want %v", g.LastSeen, lastSeen)
	}

	if flt.PlotTimeGroup != filter.PlotTimeGroupHours {
		t.Errorf("plot time group = %q, want %q", flt.PlotTimeGroup, filter.PlotTimeGroupHours)
	}
	var want []group.TrendPoint
	for i, instances := range []uint64{0, 3, 1, 0, 0} {
		want = append(want, group.TrendPoint{
			DateTime:  ts.Add(time.Duration(i-1) * time.Hour).Format("2006-01-02T15:04:05"),
			Instances: instances,
		})
	}
	if !slices.Equal(g.Trend, want) {
		t.Errorf("trend = %+v, want %+v", g.Trend, want)
	}
}

const fpAppHangTrend = "0000000000000000000000000000c042"

// TestGetErrorGroupsWithFilterAppHangTrends checks that an app hang's group
// gets the trend of both its killed and its recovered events.
func TestGetErrorGroupsWithFilterAppHangTrends(t *testing.T) {
	f := newPlotFixture(t)
	teamID, appID := f.teamIDStr(), f.appIDStr()
	ts := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)

	th.SeedAppHangGroup(f.ctx, t, teamID, appID, fpAppHangTrend)
	hang := func(state string, ts time.Time) testinfra.EventRow {
		return testinfra.EventRow{Type: "app_hang", Fingerprint: fpAppHangTrend, AppHangState: state, Timestamp: ts}
	}
	seedEventRows(f.ctx, t, teamID, appID, 2, hang(event.AppHangStateKilled, ts))
	seedEventRows(f.ctx, t, teamID, appID, 1, hang(event.AppHangStateRecovered, ts.Add(time.Hour)))

	flt := f.errorFilter(ts.Add(-time.Hour), ts.Add(3*time.Hour), "UTC", "")
	groups, _, _, err := f.app.GetErrorGroupsWithFilter(f.ctx, deps.RchPool, flt)
	if err != nil {
		t.Fatalf("GetErrorGroupsWithFilter: %v", err)
	}
	if err := f.app.FillErrorGroupTrends(f.ctx, deps.RchPool, flt, groups); err != nil {
		t.Fatalf("FillErrorGroupTrends: %v", err)
	}

	g := findErrorGroup(groups, fpAppHangTrend)
	if g == nil {
		t.Fatalf("missing app hang row: %+v", groups)
	}
	if g.Count != 3 {
		t.Errorf("count = %d, want 3", g.Count)
	}
	var want []group.TrendPoint
	for i, instances := range []uint64{0, 2, 1, 0, 0} {
		want = append(want, group.TrendPoint{
			DateTime:  ts.Add(time.Duration(i-1) * time.Hour).Format("2006-01-02T15:04:05"),
			Instances: instances,
		})
	}
	if !slices.Equal(g.Trend, want) {
		t.Errorf("trend = %+v, want %+v", g.Trend, want)
	}
}

const fpTrend = "0000000000000000000000000000c041"

func TestGetErrorGroupsWithFilterTrendTimeGroup(t *testing.T) {
	f := newPlotFixture(t)
	teamID, appID := f.teamIDStr(), f.appIDStr()
	ts := time.Now().UTC().Add(-time.Hour)

	seedExceptionGroup(f.ctx, t, teamID, appID, fpTrend)
	seedEventRows(f.ctx, t, teamID, appID, 1, testinfra.EventRow{
		Type: "exception", Fingerprint: fpTrend, Severity: "fatal", Timestamp: ts,
	})

	tests := []struct {
		span        time.Duration
		want        string
		wantBuckets int
	}{
		{span: 48 * time.Hour, want: filter.PlotTimeGroupHours, wantBuckets: 49},
		{span: 30 * 24 * time.Hour, want: filter.PlotTimeGroupDays, wantBuckets: 31},
		{span: 180 * 24 * time.Hour, want: filter.PlotTimeGroupDays, wantBuckets: 181},
		{span: 365 * 24 * time.Hour, want: filter.PlotTimeGroupMonths, wantBuckets: 13},
	}

	for _, test := range tests {
		t.Run(test.span.String(), func(t *testing.T) {
			// The list drops a group whose group row timestamp is outside the
			// range, and seeding stamps the row with the current time, so the
			// range ends after now. It ends midway through an hour, so its
			// first and last buckets are both partial.
			to := time.Now().UTC().Truncate(time.Hour).Add(90 * time.Minute)
			flt := f.errorFilter(to.Add(-test.span), to, "UTC", "")
			groups, _, _, err := f.app.GetErrorGroupsWithFilter(f.ctx, deps.RchPool, flt)
			if err != nil {
				t.Fatalf("GetErrorGroupsWithFilter: %v", err)
			}
			if err := f.app.FillErrorGroupTrends(f.ctx, deps.RchPool, flt, groups); err != nil {
				t.Fatalf("FillErrorGroupTrends: %v", err)
			}
			g := findErrorGroup(groups, fpTrend)
			if g == nil {
				t.Fatalf("missing row for %s", fpTrend)
			}
			if flt.PlotTimeGroup != test.want {
				t.Errorf("plot time group = %q, want %q", flt.PlotTimeGroup, test.want)
			}
			if len(g.Trend) != test.wantBuckets {
				t.Errorf("trend has %d buckets, want %d", len(g.Trend), test.wantBuckets)
			}
			if got := trendTotal(g.Trend); got != 1 {
				t.Errorf("trend total = %d, want 1", got)
			}
		})
	}
}

func TestGetErrorGroupsWithFilterTrendTimezone(t *testing.T) {
	f := newPlotFixture(t)
	teamID, appID := f.teamIDStr(), f.appIDStr()
	// 20:00 UTC is 01:30 the next day in Asia/Kolkata.
	ts := time.Now().UTC().Truncate(24 * time.Hour).Add(-2*24*time.Hour + 20*time.Hour)

	seedExceptionGroup(f.ctx, t, teamID, appID, fpTrend)
	seedEventRows(f.ctx, t, teamID, appID, 1, testinfra.EventRow{
		Type: "exception", Fingerprint: fpTrend, Severity: "fatal", Timestamp: ts,
	})

	// The list drops a group whose group row timestamp is outside the range,
	// and seeding stamps the row with the current time, so the range ends
	// after now.
	flt := f.errorFilter(ts.Add(-3*24*time.Hour), time.Now().UTC().Add(time.Hour), "Asia/Kolkata", "")
	groups, _, _, err := f.app.GetErrorGroupsWithFilter(f.ctx, deps.RchPool, flt)
	if err != nil {
		t.Fatalf("GetErrorGroupsWithFilter: %v", err)
	}
	if err := f.app.FillErrorGroupTrends(f.ctx, deps.RchPool, flt, groups); err != nil {
		t.Fatalf("FillErrorGroupTrends: %v", err)
	}
	g := findErrorGroup(groups, fpTrend)
	if g == nil {
		t.Fatalf("missing row for %s", fpTrend)
	}

	wantDay := ts.AddDate(0, 0, 1).Format("2006-01-02")
	for _, point := range g.Trend {
		want := uint64(0)
		if point.DateTime == wantDay {
			want = 1
		}
		if point.Instances != want {
			t.Errorf("bucket %s: instances = %d, want %d", point.DateTime, point.Instances, want)
		}
	}
	if got := trendTotal(g.Trend); got != 1 {
		t.Errorf("trend total = %d, want 1: %+v", got, g.Trend)
	}
}

func TestGetErrorGroupsWithFilterByMemoryError(t *testing.T) {
	f := errorKindsFixture{plotFixture: newPlotFixture(t), ts: time.Now().UTC()}
	teamID, appID := f.teamIDStr(), f.appIDStr()

	const (
		fpMemoryError = "0000000000000000000000000000c008"
		fpCrash       = "0000000000000000000000000000c00a"
	)

	seed := func(fingerprint, memoryErrorJSON string) {
		th.SeedGroupRow(f.ctx, t, teamID, appID, testinfra.GroupRow{
			Table: "fatal_exception_groups", Fingerprint: fingerprint, AppVersion: "1.1.0", AppBuild: "110",
		})
		seedEventRows(f.ctx, t, teamID, appID, 1, testinfra.EventRow{
			Type: "exception", Fingerprint: fingerprint, Severity: "fatal",
			ExceptionsJSON:  `[{"type":"SIGSEGV","message":"","frames":[]}]`,
			MemoryErrorJSON: memoryErrorJSON,
			Timestamp:       f.ts, AppVersion: "1.1.0", AppBuild: "110", OSName: "android", OSVersion: "14",
		})
	}
	seed(fpMemoryError, `{"tool":"gwp_asan","type":"use_after_free"}`)
	seed(fpCrash, "")

	tests := []struct {
		name  string
		value string
		want  []string
	}{
		{"true matches only memory errors", "true", []string{fpMemoryError}},
		{"false keeps plain crashes", "false", []string{fpCrash}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			exprTree := leaf("memory_error", dynamicquery.OperatorEq, test.value)
			if got := groupIDs(t, f, f.newFilter(&exprTree)); !slices.Equal(got, test.want) {
				t.Fatalf("want %v, got %v", test.want, got)
			}
		})
	}
	t.Run("marks only memory error groups as a memory error", func(t *testing.T) {
		groups, _, _, err := f.app.GetErrorGroupsWithFilter(f.ctx, deps.RchPool, f.newFilter(nil))
		if err != nil {
			t.Fatalf("GetErrorGroupsWithFilter: %v", err)
		}
		for _, fp := range []string{fpMemoryError, fpCrash} {
			g := findErrorGroup(groups, fp)
			if g == nil {
				t.Fatalf("group %s not found", fp)
			}
			if want := fp == fpMemoryError; g.MemoryError != want {
				t.Errorf("group %s: want memory_error %v, got %v", fp, want, g.MemoryError)
			}
		}
	})
}
