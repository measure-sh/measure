//go:build integration

package measure

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"backend/libs/dynamicquery"
	"backend/libs/filter"
	"backend/libs/span"
	"backend/testinfra"

	"github.com/google/uuid"
)

type spanFixture struct {
	ctx    context.Context
	teamID uuid.UUID
	appID  uuid.UUID
	app    App
}

// newSpanFixture seeds two http_request spans for one app: version v1 on
// an Android Google Pixel with an ok status, and ten minutes later version v2
// on an iOS Apple iPhone with an error status. A span of another name and a
// span of another app are seeded too, which every query must leave out.
func newSpanFixture(t *testing.T) (spanFixture, time.Time) {
	t.Helper()

	ctx := context.Background()
	cleanupAll(ctx, t)

	teamID := uuid.New()
	appID := uuid.New()
	otherAppID := uuid.New()
	base := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)

	th.SeedSpanRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.SpanRow{
		SpanName:           "http_request",
		Status:             1,
		StartTime:          base,
		AppVersion:         "v1",
		AppBuild:           "1",
		OSName:             "Android",
		OSVersion:          "14",
		CountryCode:        "US",
		NetworkType:        "wifi",
		DeviceManufacturer: "Google",
		DeviceName:         "pixel 4a",
	})
	th.SeedSpanRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.SpanRow{
		SpanName:           "http_request",
		Status:             2,
		StartTime:          base.Add(10 * time.Minute),
		AppVersion:         "v2",
		AppBuild:           "2",
		OSName:             "iOS",
		OSVersion:          "17.4",
		CountryCode:        "IN",
		NetworkType:        "cellular",
		DeviceManufacturer: "Apple",
		DeviceName:         "iPhone 15",
	})
	th.SeedSpanRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.SpanRow{
		SpanName:  "db_query",
		Status:    1,
		StartTime: base,
	})
	th.SeedSpanRows(ctx, t, teamID.String(), otherAppID.String(), 1, testinfra.SpanRow{
		SpanName:  "http_request",
		Status:    1,
		StartTime: base,
	})

	return spanFixture{
		ctx:    ctx,
		teamID: teamID,
		appID:  appID,
		app:    App{ID: &appID, TeamId: teamID},
	}, base
}

func (f spanFixture) newFilter(from, to time.Time, exprTree *dynamicquery.ExprTree) *filter.Filter {
	return &filter.Filter{
		AppID:    f.appID,
		TeamID:   f.teamID,
		Entity:   filter.SpansEntity,
		From:     from,
		To:       to,
		Timezone: "UTC",
		Limit:    10,
		ExprTree: exprTree,
	}
}

func spanVersions(t *testing.T, flt *filter.Filter, f spanFixture) []string {
	t.Helper()
	spans, _, _, err := f.app.GetSpansForSpanNameWithFilter(f.ctx, deps.RchPool, "http_request", flt)
	if err != nil {
		t.Fatalf("GetSpansForSpanNameWithFilter: %v", err)
	}
	versions := make([]string, len(spans))
	for i, s := range spans {
		versions[i] = s.AppVersion
	}
	return versions
}

func TestGetSpansForSpanNameWithFilter(t *testing.T) {
	f, base := newSpanFixture(t)
	from, to := base.Add(-time.Hour), base.Add(time.Hour)

	t.Run("no filter returns the named spans newest first", func(t *testing.T) {
		flt := f.newFilter(from, to, nil)
		got := spanVersions(t, flt, f)
		if len(got) != 2 || got[0] != "v2" || got[1] != "v1" {
			t.Fatalf("want [v2 v1], got %v", got)
		}
	})

	t.Run("version filter", func(t *testing.T) {
		exprTree := leaf("version_name", dynamicquery.OperatorIn, "v1")
		got := spanVersions(t, f.newFilter(from, to, &exprTree), f)
		if len(got) != 1 || got[0] != "v1" {
			t.Fatalf("want [v1], got %v", got)
		}
	})

	t.Run("status filter translates names to codes", func(t *testing.T) {
		exprTree := leaf("span_status", dynamicquery.OperatorIn, "error")
		got := spanVersions(t, f.newFilter(from, to, &exprTree), f)
		if len(got) != 1 || got[0] != "v2" {
			t.Fatalf("want [v2], got %v", got)
		}
	})

	t.Run("os name filter reads the version tuple", func(t *testing.T) {
		exprTree := leaf("os_name", dynamicquery.OperatorIn, "iOS")
		got := spanVersions(t, f.newFilter(from, to, &exprTree), f)
		if len(got) != 1 || got[0] != "v2" {
			t.Fatalf("want [v2], got %v", got)
		}
	})

	t.Run("device name substring match", func(t *testing.T) {
		exprTree := leaf("device_name", dynamicquery.OperatorContains, "phone")
		got := spanVersions(t, f.newFilter(from, to, &exprTree), f)
		if len(got) != 1 || got[0] != "v2" {
			t.Fatalf("want [v2], got %v", got)
		}
	})

	t.Run("or group matches either side", func(t *testing.T) {
		exprTree := dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalOr, Children: []dynamicquery.ExprTree{
			leaf("version_name", dynamicquery.OperatorIn, "v1"),
			leaf("span_status", dynamicquery.OperatorIn, "error"),
		}}
		got := spanVersions(t, f.newFilter(from, to, &exprTree), f)
		if len(got) != 2 {
			t.Fatalf("want both spans, got %v", got)
		}
	})

	t.Run("a filter matching nothing", func(t *testing.T) {
		exprTree := leaf("network_type", dynamicquery.OperatorIn, "vpn")
		got := spanVersions(t, f.newFilter(from, to, &exprTree), f)
		if len(got) != 0 {
			t.Fatalf("want no spans, got %v", got)
		}
	})

	t.Run("pagination flags", func(t *testing.T) {
		flt := f.newFilter(from, to, nil)
		flt.Limit = 1

		spans, next, previous, err := f.app.GetSpansForSpanNameWithFilter(f.ctx, deps.RchPool, "http_request", flt)
		if err != nil {
			t.Fatalf("GetSpansForSpanNameWithFilter: %v", err)
		}
		if len(spans) != 1 || !next || previous {
			t.Fatalf("want the first page with more to come, got %d spans next=%v previous=%v", len(spans), next, previous)
		}

		flt.Offset = 1
		spans, next, previous, err = f.app.GetSpansForSpanNameWithFilter(f.ctx, deps.RchPool, "http_request", flt)
		if err != nil {
			t.Fatalf("GetSpansForSpanNameWithFilter: %v", err)
		}
		if len(spans) != 1 || next || !previous {
			t.Fatalf("want the last page with one before it, got %d spans next=%v previous=%v", len(spans), next, previous)
		}
	})
}

func TestFetchSpanNames(t *testing.T) {
	f, base := newSpanFixture(t)
	parentID := "00000000000000aa"
	for _, row := range []testinfra.SpanRow{
		{SpanName: "child_only", ParentID: parentID, StartTime: base.Add(time.Hour)},
		{SpanName: "db_query", ParentID: parentID, StartTime: base.Add(time.Minute)},
	} {
		th.SeedSpanRows(f.ctx, t, f.teamID.String(), f.appID.String(), 1, row)
	}

	roots := []span.PickerSpanName{
		{SpanName: "http_request", IsRoot: true},
		{SpanName: "db_query", IsRoot: true},
	}
	for spanType, want := range map[string][]span.PickerSpanName{
		SpanTypeAll:  append(slices.Clone(roots), span.PickerSpanName{SpanName: "child_only"}),
		SpanTypeRoot: roots,
	} {
		got, err := f.app.FetchSpanNames(f.ctx, deps.RchPool, spanType)
		if err != nil {
			t.Fatalf("FetchSpanNames(%s): %v", spanType, err)
		}
		if !slices.Equal(got, want) {
			t.Errorf("FetchSpanNames(%s): want root names first, then newest first: %v, got %v", spanType, want, got)
		}
	}
}

func metricsVersions(t *testing.T, flt *filter.Filter, f spanFixture, plotTimeGroup string) map[string]bool {
	t.Helper()
	flt.PlotTimeGroup = plotTimeGroup
	items, err := f.app.GetMetricsPlotForSpanNameWithFilter(f.ctx, deps.RchPool, "http_request", flt)
	if err != nil {
		t.Fatalf("GetMetricsPlotForSpanNameWithFilter: %v", err)
	}
	versions := map[string]bool{}
	for _, item := range items {
		versions[item.Version] = true
	}
	return versions
}

func TestGetMetricsPlotForSpanNameWithFilter(t *testing.T) {
	f, base := newSpanFixture(t)
	from, to := base.Add(-time.Hour), base.Add(time.Hour)

	t.Run("no filter returns one row per version", func(t *testing.T) {
		got := metricsVersions(t, f.newFilter(from, to, nil), f, filter.PlotTimeGroupDays)
		if len(got) != 2 || !got["v1 (1)"] || !got["v2 (2)"] {
			t.Fatalf("want v1 (1) and v2 (2), got %v", got)
		}
	})

	t.Run("device name filter binds the rollup's flat column", func(t *testing.T) {
		exprTree := leaf("device_name", dynamicquery.OperatorIn, "pixel 4a")
		got := metricsVersions(t, f.newFilter(from, to, &exprTree), f, filter.PlotTimeGroupDays)
		if len(got) != 1 || !got["v1 (1)"] {
			t.Fatalf("want only v1 (1), got %v", got)
		}
	})

	t.Run("os name filter reads the rollup's version tuple", func(t *testing.T) {
		exprTree := leaf("os_name", dynamicquery.OperatorIn, "iOS")
		got := metricsVersions(t, f.newFilter(from, to, &exprTree), f, filter.PlotTimeGroupDays)
		if len(got) != 1 || !got["v2 (2)"] {
			t.Fatalf("want only v2 (2), got %v", got)
		}
	})

	t.Run("status filter translates names to codes", func(t *testing.T) {
		exprTree := leaf("span_status", dynamicquery.OperatorIn, "error")
		got := metricsVersions(t, f.newFilter(from, to, &exprTree), f, filter.PlotTimeGroupDays)
		if len(got) != 1 || !got["v2 (2)"] {
			t.Fatalf("want only v2 (2), got %v", got)
		}
	})

	t.Run("an empty plot time group defaults to days", func(t *testing.T) {
		got := metricsVersions(t, f.newFilter(from, to, nil), f, "")
		if len(got) != 2 {
			t.Fatalf("want both versions, got %v", got)
		}
	})

	t.Run("missing timezone returns an error", func(t *testing.T) {
		flt := f.newFilter(from, to, nil)
		flt.Timezone = ""
		flt.PlotTimeGroup = filter.PlotTimeGroupDays
		if _, err := f.app.GetMetricsPlotForSpanNameWithFilter(f.ctx, deps.RchPool, "http_request", flt); err == nil {
			t.Fatal("want an error for a missing timezone")
		}
	})

	t.Run("unsupported plot time group returns an error", func(t *testing.T) {
		flt := f.newFilter(from, to, nil)
		flt.PlotTimeGroup = "weeks"
		if _, err := f.app.GetMetricsPlotForSpanNameWithFilter(f.ctx, deps.RchPool, "http_request", flt); err == nil {
			t.Fatal("want an error for an unsupported plot time group")
		}
	})
}

func newCustomKeySpanFixture(t *testing.T) (spanFixture, time.Time) {
	t.Helper()

	f, base := newSpanFixture(t)
	spanOne, spanTwo := "1111111111111111", "2222222222222222"

	th.SeedSpanRows(f.ctx, t, f.teamID.String(), f.appID.String(), 1, testinfra.SpanRow{
		SpanName:   "http_request",
		SpanID:     spanOne,
		StartTime:  base,
		AppVersion: "v1",
		AppBuild:   "1",
	})
	th.SeedSpanRows(f.ctx, t, f.teamID.String(), f.appID.String(), 1, testinfra.SpanRow{
		SpanName:   "http_request",
		SpanID:     spanTwo,
		StartTime:  base.Add(10 * time.Minute),
		AppVersion: "v2",
		AppBuild:   "2",
	})

	th.SeedSpanUDAttrRow(f.ctx, t, f.teamID.String(), f.appID.String(), testinfra.SpanUDAttrRow{SpanID: spanOne, Key: "plan", Value: "pro", Timestamp: base})
	th.SeedSpanUDAttrRow(f.ctx, t, f.teamID.String(), f.appID.String(), testinfra.SpanUDAttrRow{SpanID: spanOne, Key: "retries", Type: "int64", Value: "9", Timestamp: base})
	th.SeedSpanUDAttrRow(f.ctx, t, f.teamID.String(), f.appID.String(), testinfra.SpanUDAttrRow{SpanID: spanOne, Key: "is_premium", Type: "bool", Value: "true", Timestamp: base})
	th.SeedSpanUDAttrRow(f.ctx, t, f.teamID.String(), f.appID.String(), testinfra.SpanUDAttrRow{SpanID: spanOne, Key: "coupon", Value: "WELCOME", Timestamp: base})
	th.SeedSpanUDAttrRow(f.ctx, t, f.teamID.String(), f.appID.String(), testinfra.SpanUDAttrRow{SpanID: spanTwo, Key: "plan", Value: "free", AppVersion: "v2", AppBuild: "2", Timestamp: base.Add(10 * time.Minute)})
	th.SeedSpanUDAttrRow(f.ctx, t, f.teamID.String(), f.appID.String(), testinfra.SpanUDAttrRow{SpanID: spanTwo, Key: "retries", Type: "int64", Value: "10", AppVersion: "v2", AppBuild: "2", Timestamp: base.Add(10 * time.Minute)})
	// The badge attribute changes type over time: the older row is a string,
	// the newer a bool, so the key resolves as bool.
	th.SeedSpanUDAttrRow(f.ctx, t, f.teamID.String(), f.appID.String(), testinfra.SpanUDAttrRow{SpanID: spanOne, Key: "badge", Value: "gold", Timestamp: base})
	th.SeedSpanUDAttrRow(f.ctx, t, f.teamID.String(), f.appID.String(), testinfra.SpanUDAttrRow{SpanID: spanTwo, Key: "badge", Type: "bool", Value: "true", AppVersion: "v2", AppBuild: "2", Timestamp: base.Add(10 * time.Minute)})

	return f, base
}

// resolveCustomKeys runs the same steps a handler does for a filter that may
// mention user-defined attribute keys: read the mentioned keys, then validate
// against the widened key set.
func resolveCustomKeys(t *testing.T, flt *filter.Filter) {
	t.Helper()
	if err := flt.ResolveCustomKeys(context.Background(), deps.RchPool); err != nil {
		t.Fatalf("ResolveCustomKeys: %v", err)
	}
	if err := flt.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestGetSpansForSpanNameWithCustomKeys(t *testing.T) {
	f, base := newCustomKeySpanFixture(t)
	from, to := base.Add(-time.Hour), base.Add(time.Hour)

	// The unpinned spans of newSpanFixture carry no attributes, so a custom
	// condition matching both attributed spans still returns two of the four.
	listVersions := func(t *testing.T, exprTree dynamicquery.ExprTree) []string {
		t.Helper()
		flt := f.newFilter(from, to, &exprTree)
		resolveCustomKeys(t, flt)
		spans, _, _, err := f.app.GetSpansForSpanNameWithFilter(f.ctx, deps.RchPool, "http_request", flt)
		if err != nil {
			t.Fatalf("GetSpansForSpanNameWithFilter: %v", err)
		}
		versions := make([]string, len(spans))
		for i, s := range spans {
			versions[i] = s.AppVersion
		}
		return versions
	}

	t.Run("string value narrows to its span", func(t *testing.T) {
		got := listVersions(t, leaf("custom.plan", dynamicquery.OperatorIn, "pro"))
		if len(got) != 1 || got[0] != "v1" {
			t.Fatalf("want [v1], got %v", got)
		}
	})

	t.Run("a list of string values matches each", func(t *testing.T) {
		got := listVersions(t, leaf("custom.plan", dynamicquery.OperatorIn, "pro", "free"))
		if len(got) != 2 {
			t.Fatalf("want both attributed spans, got %v", got)
		}
	})

	t.Run("numbers compare as numbers", func(t *testing.T) {
		// As text, "10" orders before "9"; the cast compares them as numbers.
		got := listVersions(t, leaf("custom.retries", dynamicquery.OperatorGt, "9"))
		if len(got) != 1 || got[0] != "v2" {
			t.Fatalf("want [v2], got %v", got)
		}

		got = listVersions(t, leaf("custom.retries", dynamicquery.OperatorGt, "5"))
		if len(got) != 2 {
			t.Fatalf("want both attributed spans, got %v", got)
		}
	})

	t.Run("bool value narrows to its span", func(t *testing.T) {
		got := listVersions(t, leaf("custom.is_premium", dynamicquery.OperatorEq, "true"))
		if len(got) != 1 || got[0] != "v1" {
			t.Fatalf("want [v1], got %v", got)
		}
	})

	t.Run("is_set matches spans carrying the attribute", func(t *testing.T) {
		got := listVersions(t, leaf("custom.coupon", dynamicquery.OperatorIsSet))
		if len(got) != 1 || got[0] != "v1" {
			t.Fatalf("want [v1], got %v", got)
		}
	})

	t.Run("is_not_set matches spans without the attribute", func(t *testing.T) {
		// Of the four http_request spans, only the attributed v1 span carries
		// the coupon attribute, so the other three remain: the attributed v2
		// span and the two unattributed spans of the base fixture.
		got := listVersions(t, leaf("custom.coupon", dynamicquery.OperatorIsNotSet))
		if len(got) != 3 {
			t.Fatalf("want the three spans without the attribute, got %v", got)
		}
	})

	t.Run("not_in also matches spans without the attribute", func(t *testing.T) {
		// Of the four http_request spans, only the pro span is excluded: the
		// free span and the two unattributed spans of the base fixture stay,
		// like a fixed key's empty column value would.
		got := listVersions(t, leaf("custom.plan", dynamicquery.OperatorNotIn, "pro"))
		if len(got) != 3 {
			t.Fatalf("want the three spans without plan pro, got %v", got)
		}
	})

	t.Run("is_set matches every type the attribute was written under", func(t *testing.T) {
		got := listVersions(t, leaf("custom.badge", dynamicquery.OperatorIsSet))
		if len(got) != 2 {
			t.Fatalf("want the string-typed and bool-typed spans, got %v", got)
		}
	})

	t.Run("a custom key beside a built-in key", func(t *testing.T) {
		got := listVersions(t, dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			leaf("custom.plan", dynamicquery.OperatorIn, "pro"),
			leaf("version_name", dynamicquery.OperatorIn, "v1"),
		}})
		if len(got) != 1 || got[0] != "v1" {
			t.Fatalf("want [v1], got %v", got)
		}

		got = listVersions(t, dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			leaf("custom.plan", dynamicquery.OperatorIn, "pro"),
			leaf("version_name", dynamicquery.OperatorIn, "v2"),
		}})
		if len(got) != 0 {
			t.Fatalf("want no spans, got %v", got)
		}
	})

	t.Run("a custom key inside an or group", func(t *testing.T) {
		got := listVersions(t, dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalOr, Children: []dynamicquery.ExprTree{
			leaf("custom.plan", dynamicquery.OperatorIn, "free"),
			leaf("version_name", dynamicquery.OperatorIn, "v1"),
		}})
		if len(got) != 3 {
			t.Fatalf("want the free span and both v1 spans, got %v", got)
		}
	})

	t.Run("two custom conditions under and share one scan", func(t *testing.T) {
		got := listVersions(t, dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			leaf("custom.plan", dynamicquery.OperatorIn, "pro"),
			leaf("custom.retries", dynamicquery.OperatorGt, "5"),
		}})
		if len(got) != 1 || got[0] != "v1" {
			t.Fatalf("want [v1], got %v", got)
		}
	})

	t.Run("a positive and a negative under and", func(t *testing.T) {
		got := listVersions(t, dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			leaf("custom.retries", dynamicquery.OperatorGt, "5"),
			leaf("custom.plan", dynamicquery.OperatorNotIn, "pro"),
		}})
		if len(got) != 1 || got[0] != "v2" {
			t.Fatalf("want [v2], got %v", got)
		}
	})

	t.Run("a positive and is_not_set under and", func(t *testing.T) {
		got := listVersions(t, dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			leaf("custom.plan", dynamicquery.OperatorIn, "pro", "free"),
			leaf("custom.coupon", dynamicquery.OperatorIsNotSet),
		}})
		if len(got) != 1 || got[0] != "v2" {
			t.Fatalf("want [v2], got %v", got)
		}
	})

	t.Run("negatives only under and keep spans without the attributes", func(t *testing.T) {
		// Only the pro span carries an offending row for either condition.
		got := listVersions(t, dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			leaf("custom.plan", dynamicquery.OperatorNotIn, "pro"),
			leaf("custom.coupon", dynamicquery.OperatorIsNotSet),
		}})
		if len(got) != 3 {
			t.Fatalf("want the three spans without plan pro or a coupon, got %v", got)
		}
	})

	t.Run("or of two positive custom conditions", func(t *testing.T) {
		got := listVersions(t, dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalOr, Children: []dynamicquery.ExprTree{
			leaf("custom.plan", dynamicquery.OperatorIn, "pro"),
			leaf("custom.retries", dynamicquery.OperatorGt, "9"),
		}})
		if len(got) != 2 {
			t.Fatalf("want both attributed spans, got %v", got)
		}
	})

	t.Run("or with a negative keeps spans without the attribute", func(t *testing.T) {
		// Only the pro span is excluded: it carries the coupon and its retries
		// value of 9 is not above 9.
		got := listVersions(t, dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalOr, Children: []dynamicquery.ExprTree{
			leaf("custom.retries", dynamicquery.OperatorGt, "9"),
			leaf("custom.coupon", dynamicquery.OperatorIsNotSet),
		}})
		if len(got) != 3 {
			t.Fatalf("want every span but the couponed one, got %v", got)
		}
	})

	t.Run("a numeric comparison inside a shared scan", func(t *testing.T) {
		// The scan also reads the plan rows, whose text is not numeric, so the
		// numeric term evaluates over rows that cast to null.
		got := listVersions(t, dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			leaf("custom.plan", dynamicquery.OperatorIn, "free"),
			leaf("custom.retries", dynamicquery.OperatorGt, "9"),
		}})
		if len(got) != 1 || got[0] != "v2" {
			t.Fatalf("want [v2], got %v", got)
		}
	})

	t.Run("a root version condition narrows the attribute scan without changing results", func(t *testing.T) {
		customOnly := dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			leaf("custom.plan", dynamicquery.OperatorIn, "pro"),
			leaf("custom.retries", dynamicquery.OperatorGt, "5"),
		}}
		withVersion := dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			leaf("version_name", dynamicquery.OperatorIn, "v1"),
			leaf("custom.plan", dynamicquery.OperatorIn, "pro"),
			leaf("custom.retries", dynamicquery.OperatorGt, "5"),
		}}

		got, want := listVersions(t, withVersion), listVersions(t, customOnly)
		if !slices.Equal(got, want) {
			t.Fatalf("want the version condition to leave the result unchanged, got %v want %v", got, want)
		}
		if len(got) != 1 || got[0] != "v1" {
			t.Fatalf("want [v1], got %v", got)
		}
	})

	t.Run("a root version condition matching no attributed span returns nothing", func(t *testing.T) {
		got := listVersions(t, dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			leaf("version_name", dynamicquery.OperatorIn, "v2"),
			leaf("custom.plan", dynamicquery.OperatorIn, "pro"),
			leaf("custom.retries", dynamicquery.OperatorGt, "5"),
		}})
		if len(got) != 0 {
			t.Fatalf("want no spans, got %v", got)
		}
	})

	t.Run("an unknown custom key fails validation", func(t *testing.T) {
		exprTree := leaf("custom.nope", dynamicquery.OperatorIn, "x")
		flt := f.newFilter(from, to, &exprTree)
		if err := flt.ResolveCustomKeys(context.Background(), deps.RchPool); err != nil {
			t.Fatalf("ResolveCustomKeys: %v", err)
		}
		err := flt.Validate()
		if err == nil {
			t.Fatal("want validation to refuse a key the app's spans never reported")
		}
		if !strings.Contains(err.Error(), "custom.nope") {
			t.Errorf("want the key named, got %q", err)
		}
	})
}

func TestGetMetricsPlotForSpanNameWithCustomKeys(t *testing.T) {
	f, base := newCustomKeySpanFixture(t)
	from, to := base.Add(-time.Hour), base.Add(time.Hour)

	plotVersions := func(t *testing.T, exprTree dynamicquery.ExprTree) map[string]bool {
		t.Helper()
		flt := f.newFilter(from, to, &exprTree)
		flt.PlotTimeGroup = filter.PlotTimeGroupDays
		resolveCustomKeys(t, flt)
		items, err := f.app.GetMetricsPlotForSpanNameWithFilter(f.ctx, deps.RchPool, "http_request", flt)
		if err != nil {
			t.Fatalf("GetMetricsPlotForSpanNameWithFilter: %v", err)
		}
		versions := map[string]bool{}
		for _, item := range items {
			versions[item.Version] = true
		}
		return versions
	}

	t.Run("an edge span keeps its attributes visible", func(t *testing.T) {
		// v2 starts 10 minutes after base, so it belongs to the 10:00 bucket.
		// The query ends 5 minutes after base, before v2's attributes end.
		// The v2 series should still be included because its bucket overlaps
		// the plot range.
		exprTree := leaf("custom.plan", dynamicquery.OperatorIn, "free")
		flt := f.newFilter(from, base.Add(5*time.Minute), &exprTree)
		flt.PlotTimeGroup = filter.PlotTimeGroupDays
		resolveCustomKeys(t, flt)
		items, err := f.app.GetMetricsPlotForSpanNameWithFilter(f.ctx, deps.RchPool, "http_request", flt)
		if err != nil {
			t.Fatalf("GetMetricsPlotForSpanNameWithFilter: %v", err)
		}
		if len(items) != 1 || items[0].Version != "v2 (2)" {
			t.Fatalf("want the edge span's v2 (2) series, got %v", items)
		}
	})

	t.Run("string value narrows the rollup by span id", func(t *testing.T) {
		got := plotVersions(t, leaf("custom.plan", dynamicquery.OperatorIn, "pro"))
		if len(got) != 1 || !got["v1 (1)"] {
			t.Fatalf("want only v1 (1), got %v", got)
		}
	})

	t.Run("numbers compare as numbers", func(t *testing.T) {
		got := plotVersions(t, leaf("custom.retries", dynamicquery.OperatorGt, "9"))
		if len(got) != 1 || !got["v2 (2)"] {
			t.Fatalf("want only v2 (2), got %v", got)
		}
	})

	t.Run("a custom key beside a built-in key", func(t *testing.T) {
		got := plotVersions(t, dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			leaf("custom.plan", dynamicquery.OperatorIn, "free"),
			leaf("os_name", dynamicquery.OperatorIn, "Android"),
		}})
		if len(got) != 1 || !got["v2 (2)"] {
			t.Fatalf("want only v2 (2), got %v", got)
		}
	})

	t.Run("two custom conditions under and share one scan", func(t *testing.T) {
		got := plotVersions(t, dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			leaf("custom.plan", dynamicquery.OperatorIn, "pro"),
			leaf("custom.retries", dynamicquery.OperatorGt, "5"),
		}})
		if len(got) != 1 || !got["v1 (1)"] {
			t.Fatalf("want only v1 (1), got %v", got)
		}
	})

	t.Run("or with a negative beside a built-in key", func(t *testing.T) {
		// The only iOS span carries no attributes at all, so it can match only
		// through the negative side.
		got := plotVersions(t, dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			leaf("os_name", dynamicquery.OperatorIn, "iOS"),
			{LogicalOperator: dynamicquery.LogicalOr, Children: []dynamicquery.ExprTree{
				leaf("custom.plan", dynamicquery.OperatorIn, "pro"),
				leaf("custom.coupon", dynamicquery.OperatorIsNotSet),
			}},
		}})
		if len(got) != 1 || !got["v2 (2)"] {
			t.Fatalf("want only v2 (2), got %v", got)
		}
	})

	t.Run("a root version condition narrows the rollup's attribute scan", func(t *testing.T) {
		got := plotVersions(t, dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			leaf("version_name", dynamicquery.OperatorIn, "v1"),
			leaf("custom.plan", dynamicquery.OperatorIn, "pro"),
			leaf("custom.retries", dynamicquery.OperatorGt, "5"),
		}})
		if len(got) != 1 || !got["v1 (1)"] {
			t.Fatalf("want only v1 (1), got %v", got)
		}
	})
}
