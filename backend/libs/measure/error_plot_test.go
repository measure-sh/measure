//go:build integration

package measure

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"backend/libs/dynamicquery"
	"backend/libs/event"
	"backend/libs/filter"
	"backend/testinfra"
)

// sumIssueInstances totals the .Instances pointer values across rows.
func sumIssueInstances(items []event.IssueInstance) uint64 {
	var total uint64
	for _, it := range items {
		if it.Instances != nil {
			total += *it.Instances
		}
	}
	return total
}

// issueBucketCounts maps each row's DateTime bucket to its instance count.
func issueBucketCounts(items []event.IssueInstance) map[string]uint64 {
	got := map[string]uint64{}
	for _, item := range items {
		got[item.DateTime] += *item.Instances
	}
	return got
}

// --------------------------------------------------------------------------
// GetErrorPlotInstances: overview plot
// --------------------------------------------------------------------------

func TestGetErrorPlotInstancesCountsEveryErrorKind(t *testing.T) {
	f := newErrorKindsFixture(t)

	total := func(t *testing.T, exprTree *dynamicquery.ExprTree) uint64 {
		t.Helper()
		items, err := f.app.GetErrorPlotInstances(f.ctx, deps.RchPool, f.newFilter(exprTree))
		if err != nil {
			t.Fatalf("GetErrorPlotInstances: %v", err)
		}
		return sumIssueInstances(items)
	}

	t.Run("no filter counts every error of the app", func(t *testing.T) {
		if got := total(t, nil); got != 9 {
			t.Fatalf("instances = %d, want 9", got)
		}
	})

	tests := []struct {
		name      string
		exprTree  dynamicquery.ExprTree
		wantTotal uint64
	}{
		{"a crash covers the severity and the legacy unhandled row", leaf("error_type", dynamicquery.OperatorIn, filter.ErrorTypeCrash), 3},
		{"an anr", leaf("error_type", dynamicquery.OperatorIn, filter.ErrorTypeANR), 1},
		{"a handled error covers the legacy handled row", leaf("error_type", dynamicquery.OperatorIn, filter.ErrorTypeHandledError), 2},
		{"an unhandled error needs a named severity", leaf("error_type", dynamicquery.OperatorIn, filter.ErrorTypeUnhandledError), 1},
		{"an app hang covers both states", leaf("error_type", dynamicquery.OperatorIn, filter.ErrorTypeAppHang), 2},
		{"not an anr", leaf("error_type", dynamicquery.OperatorNotIn, filter.ErrorTypeANR), 8},
		{"one version", leaf("version_name", dynamicquery.OperatorIn, "1.2.0"), 1},
		{"one user", leaf("user_id", dynamicquery.OperatorIn, "ana"), 2},
		{"one patch", leaf("patch_version", dynamicquery.OperatorIn, "1.2.0-patch.3"), 1},
		{"one os", leaf("os_name", dynamicquery.OperatorIn, "android"), 6},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			exprTree := test.exprTree
			if got := total(t, &exprTree); got != test.wantTotal {
				t.Fatalf("instances = %d, want %d", got, test.wantTotal)
			}
		})
	}

	t.Run("an error kind and an os name together", func(t *testing.T) {
		exprTree := dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
			leaf("error_type", dynamicquery.OperatorIn, filter.ErrorTypeCrash),
			leaf("os_name", dynamicquery.OperatorIn, "android"),
		}}
		if got := total(t, &exprTree); got != 2 {
			t.Fatalf("instances = %d, want 2", got)
		}
	})
}

func TestGetErrorPlotInstancesMissingTimezone(t *testing.T) {
	f := newPlotFixture(t)
	now := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	flt := f.errorFilter(now.Add(-time.Hour), now.Add(time.Hour), "", filter.PlotTimeGroupDays)
	if _, err := f.app.GetErrorPlotInstances(f.ctx, deps.RchPool, flt); err == nil {
		t.Fatal("expected error for missing timezone")
	}
}

func TestGetErrorPlotInstancesEmptyWhenNoMatchingData(t *testing.T) {
	f := newPlotFixture(t)
	now := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)

	flt := f.errorFilter(now.Add(-time.Hour), now.Add(time.Hour), "UTC", filter.PlotTimeGroupDays)
	items, err := f.app.GetErrorPlotInstances(f.ctx, deps.RchPool, flt)
	if err != nil {
		t.Fatalf("GetErrorPlotInstances: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("expected empty result, got %d rows", len(items))
	}
}

// --------------------------------------------------------------------------
// GetErrorGroupPlotInstances: detail plot, fingerprint-scoped
// --------------------------------------------------------------------------

func TestGetErrorGroupPlotInstancesScopesToTheFingerprint(t *testing.T) {
	f := newErrorKindsFixture(t)

	total := func(t *testing.T, fingerprint string, exprTree *dynamicquery.ExprTree) uint64 {
		t.Helper()
		items, err := f.app.GetErrorGroupPlotInstances(f.ctx, deps.RchPool, fingerprint, f.newFilter(exprTree))
		if err != nil {
			t.Fatalf("GetErrorGroupPlotInstances: %v", err)
		}
		return sumIssueInstances(items)
	}

	crash := leaf("error_type", dynamicquery.OperatorIn, filter.ErrorTypeCrash)
	anr := leaf("error_type", dynamicquery.OperatorIn, filter.ErrorTypeANR)
	appHang := leaf("error_type", dynamicquery.OperatorIn, filter.ErrorTypeAppHang)
	killed := leaf("app_hang_state", dynamicquery.OperatorIn, filter.AppHangStateKilled)
	recovered := leaf("app_hang_state", dynamicquery.OperatorIn, filter.AppHangStateRecovered)

	tests := []struct {
		name        string
		fingerprint string
		exprTree    *dynamicquery.ExprTree
		wantTotal   uint64
	}{
		{"an exception fingerprint with no filter", fpCrash, nil, 1},
		{"an anr fingerprint with no filter", fpANR, nil, 1},
		{"a crash filter on a crash fingerprint", fpCrash, &crash, 1},
		{"a crash filter on a handled fingerprint", fpHandled, &crash, 0},
		{"an anr filter on an exception fingerprint", fpCrash, &anr, 0},
		{"an anr filter on an anr fingerprint", fpANR, &anr, 1},
		{"an app hang fingerprint with no filter", fpAppHang, nil, 2},
		{"an app hang filter on an app hang fingerprint", fpAppHang, &appHang, 2},
		{"an app hang filter on an exception fingerprint", fpCrash, &appHang, 0},
		{"a killed filter on an app hang fingerprint", fpAppHang, &killed, 1},
		{"a recovered filter on an app hang fingerprint", fpAppHang, &recovered, 1},
		{"a killed filter on an exception fingerprint", fpCrash, &killed, 0},
		{"an unknown fingerprint", "ffffffffffffffffffffffffffffffff", nil, 0},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := total(t, test.fingerprint, test.exprTree); got != test.wantTotal {
				t.Fatalf("instances = %d, want %d", got, test.wantTotal)
			}
		})
	}
}

func TestGetErrorGroupPlotInstancesMissingTimezone(t *testing.T) {
	f := newPlotFixture(t)
	now := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	flt := f.errorFilter(now.Add(-time.Hour), now.Add(time.Hour), "", filter.PlotTimeGroupDays)
	if _, err := f.app.GetErrorGroupPlotInstances(f.ctx, deps.RchPool, fpCrash, flt); err == nil {
		t.Fatal("expected error for missing timezone")
	}
}

// --------------------------------------------------------------------------
// GetErrorPlotInstances & GetErrorGroupPlotInstances: bucketing & defaults
// --------------------------------------------------------------------------

func TestGetErrorPlotInstancesDefaultsToDaysWhenPlotTimeGroupMissing(t *testing.T) {
	f := newPlotFixture(t)

	t1 := time.Date(2026, 1, 5, 10, 15, 0, 0, time.UTC)
	t2 := time.Date(2026, 1, 5, 22, 15, 0, 0, time.UTC)
	t3 := time.Date(2026, 1, 6, 1, 15, 0, 0, time.UTC)
	for _, ts := range []time.Time{t1, t2, t3} {
		seedIssueEvent(f.ctx, t, f.teamIDStr(), f.appIDStr(), "exception", "", false, ts)
	}

	flt := f.errorFilter(t1.Add(-time.Hour), t3.Add(time.Hour), "UTC", "")

	items, err := f.app.GetErrorPlotInstances(f.ctx, deps.RchPool, flt)
	if err != nil {
		t.Fatalf("GetErrorPlotInstances: %v", err)
	}
	assertBucketCounts(t, issueBucketCounts(items), expectedCounts([]time.Time{t1, t2, t3}, filter.PlotTimeGroupDays, false))
}

func TestGetErrorGroupPlotInstancesDefaultsToDaysWhenPlotTimeGroupMissing(t *testing.T) {
	f := newPlotFixture(t)

	fp := "12345678901234567890123456789012"
	t1 := time.Date(2026, 1, 5, 10, 15, 0, 0, time.UTC)
	t2 := time.Date(2026, 1, 6, 1, 15, 0, 0, time.UTC)
	seedIssueEvent(f.ctx, t, f.teamIDStr(), f.appIDStr(), "exception", fp, false, t1)
	seedIssueEvent(f.ctx, t, f.teamIDStr(), f.appIDStr(), "exception", fp, false, t2)

	flt := f.errorFilter(t1.Add(-time.Hour), t2.Add(time.Hour), "UTC", "")

	items, err := f.app.GetErrorGroupPlotInstances(f.ctx, deps.RchPool, fp, flt)
	if err != nil {
		t.Fatalf("GetErrorGroupPlotInstances: %v", err)
	}
	assertBucketCounts(t, issueBucketCounts(items), expectedCounts([]time.Time{t1, t2}, filter.PlotTimeGroupDays, false))
}

func TestGetErrorPlotInstancesRespectsTimezoneBucketing(t *testing.T) {
	f := newPlotFixture(t)

	// 2026-01-05T23:30Z becomes 2026-01-06 in Asia/Kolkata (+05:30).
	ts := time.Date(2026, 1, 5, 23, 30, 0, 0, time.UTC)
	seedIssueEvent(f.ctx, t, f.teamIDStr(), f.appIDStr(), "exception", "", false, ts)

	flt := f.errorFilter(ts.Add(-time.Hour), ts.Add(time.Hour), "Asia/Kolkata", filter.PlotTimeGroupDays)
	items, err := f.app.GetErrorPlotInstances(f.ctx, deps.RchPool, flt)
	if err != nil {
		t.Fatalf("GetErrorPlotInstances: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 day bucket, got %d", len(items))
	}
	if items[0].DateTime != "2026-01-06" {
		t.Fatalf("expected timezone-shifted day bucket 2026-01-06, got %q", items[0].DateTime)
	}
}

func TestGetErrorPlotInstancesGroupsByVersion(t *testing.T) {
	f := newPlotFixture(t)
	ts := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)

	seedEventRows(f.ctx, t, f.teamIDStr(), f.appIDStr(), 1, testinfra.EventRow{
		Type: "exception", Timestamp: ts, AppVersion: "v1", AppBuild: "1",
	})
	seedEventRows(f.ctx, t, f.teamIDStr(), f.appIDStr(), 1, testinfra.EventRow{
		Type: "exception", Timestamp: ts, AppVersion: "v2", AppBuild: "2",
	})

	flt := f.errorFilter(ts.Add(-time.Hour), ts.Add(time.Hour), "UTC", filter.PlotTimeGroupDays)
	exprTree := leaf("version_name", dynamicquery.OperatorIn, "v1")
	flt.ExprTree = &exprTree

	items, err := f.app.GetErrorPlotInstances(f.ctx, deps.RchPool, flt)
	if err != nil {
		t.Fatalf("GetErrorPlotInstances: %v", err)
	}
	if got := sumIssueInstances(items); got != 1 {
		t.Fatalf("instances = %d, want 1, items=%+v", got, items)
	}
	for _, it := range items {
		if it.Version != "v1 (1)" {
			t.Fatalf("expected only v1 (1) version bucket, got %q", it.Version)
		}
	}
}

// --------------------------------------------------------------------------
// GetErrorGroupAttributesDistribution
// --------------------------------------------------------------------------

func TestGetErrorGroupAttributesDistribution(t *testing.T) {
	f := newErrorKindsFixture(t)

	t.Run("an anr fingerprint reads the anr's attributes", func(t *testing.T) {
		distribution, err := f.app.GetErrorGroupAttributesDistribution(f.ctx, deps.RchPool, fpANR, f.newFilter(nil))
		if err != nil {
			t.Fatalf("GetErrorGroupAttributesDistribution: %v", err)
		}
		want := []event.AttributeValueCount{{Value: "US", Count: 1}}
		if got := distribution["country"].Values; !slices.Equal(got, want) {
			t.Errorf("country = %v, want %v", got, want)
		}
		want = []event.AttributeValueCount{{Value: "1.1.0 (110)", Count: 1}}
		if got := distribution["app_version"].Values; !slices.Equal(got, want) {
			t.Errorf("app version = %v, want %v", got, want)
		}
	})

	t.Run("an app hang fingerprint reads the attributes of both states", func(t *testing.T) {
		distribution, err := f.app.GetErrorGroupAttributesDistribution(f.ctx, deps.RchPool, fpAppHang, f.newFilter(nil))
		if err != nil {
			t.Fatalf("GetErrorGroupAttributesDistribution: %v", err)
		}
		want := []event.AttributeValueCount{{Value: "IN", Count: 2}}
		if got := distribution["country"].Values; !slices.Equal(got, want) {
			t.Errorf("country = %v, want %v", got, want)
		}
	})

	t.Run("an app hang state filter reads the attributes of that state", func(t *testing.T) {
		exprTree := leaf("app_hang_state", dynamicquery.OperatorIn, filter.AppHangStateRecovered)
		distribution, err := f.app.GetErrorGroupAttributesDistribution(f.ctx, deps.RchPool, fpAppHang, f.newFilter(&exprTree))
		if err != nil {
			t.Fatalf("GetErrorGroupAttributesDistribution: %v", err)
		}
		want := []event.AttributeValueCount{{Value: "IN", Count: 1}}
		if got := distribution["country"].Values; !slices.Equal(got, want) {
			t.Errorf("country = %v, want %v", got, want)
		}
	})

	t.Run("a filter the error does not match empties every attribute", func(t *testing.T) {
		exprTree := leaf("os_name", dynamicquery.OperatorIn, "ios")
		distribution, err := f.app.GetErrorGroupAttributesDistribution(f.ctx, deps.RchPool, fpANR, f.newFilter(&exprTree))
		if err != nil {
			t.Fatalf("GetErrorGroupAttributesDistribution: %v", err)
		}
		if len(distribution) != 6 {
			t.Fatalf("want 6 attributes, got %v", distribution)
		}
		for attribute, attributeDistribution := range distribution {
			if len(attributeDistribution.Values) != 0 || attributeDistribution.OtherCount != 0 || attributeDistribution.DistinctCount != 0 {
				t.Errorf("%s = %+v, want empty", attribute, attributeDistribution)
			}
		}
	})
}

func TestGetErrorGroupDistributionKeepsMostFrequentValues(t *testing.T) {
	f := newErrorKindsFixture(t)

	// Device i carries i instances, so the five most frequent are 7 down to 3
	// and devices 1 and 2 add up to the 3 other instances.
	const fingerprint = "0000000000000000000000000000c0d1"
	for i := 1; i <= 7; i++ {
		seedEventRows(f.ctx, t, f.teamIDStr(), f.appIDStr(), i, testinfra.EventRow{
			Type: "exception", Fingerprint: fingerprint, Severity: "fatal",
			ExceptionsJSON: `[{"type":"java.lang.RuntimeException","message":"Test error","frames":[]}]`,
			Timestamp:      f.ts, AppVersion: "1.1.0", AppBuild: "110",
			OSName: "android", OSVersion: "14", CountryCode: "US", NetworkType: "wifi",
			DeviceLocale: "en-US", DeviceManufacturer: "TestCo", DeviceModel: fmt.Sprintf("device-%d", i),
		})
	}

	deviceCounts := func(from, to int) []event.AttributeValueCount {
		counts := []event.AttributeValueCount{}
		for i := from; i >= to; i-- {
			counts = append(counts, event.AttributeValueCount{Value: fmt.Sprintf("TestCo - device-%d", i), Count: uint64(i)})
		}
		return counts
	}

	t.Run("every attribute keeps its five most frequent values", func(t *testing.T) {
		distribution, err := f.app.GetErrorGroupAttributesDistribution(f.ctx, deps.RchPool, fingerprint, f.newFilter(nil))
		if err != nil {
			t.Fatalf("GetErrorGroupAttributesDistribution: %v", err)
		}
		device := distribution["device"]
		if want := deviceCounts(7, 3); !slices.Equal(device.Values, want) {
			t.Errorf("device values = %v, want %v", device.Values, want)
		}
		if device.OtherCount != 3 {
			t.Errorf("device other count = %d, want 3", device.OtherCount)
		}
		if device.DistinctCount != 7 {
			t.Errorf("device distinct count = %d, want 7", device.DistinctCount)
		}
		country := distribution["country"]
		want := []event.AttributeValueCount{{Value: "US", Count: 28}}
		if !slices.Equal(country.Values, want) || country.OtherCount != 0 || country.DistinctCount != 1 {
			t.Errorf("country = %+v, want only US with 28 instances", country)
		}
	})

	t.Run("one attribute keeps every value under its limit", func(t *testing.T) {
		device, err := f.app.GetErrorGroupSingleAttributeDistribution(f.ctx, deps.RchPool, fingerprint, "device", f.newFilter(nil))
		if err != nil {
			t.Fatalf("GetErrorGroupSingleAttributeDistribution: %v", err)
		}
		if want := deviceCounts(7, 1); !slices.Equal(device.Values, want) {
			t.Errorf("device values = %v, want %v", device.Values, want)
		}
		if device.OtherCount != 0 || device.DistinctCount != 7 {
			t.Errorf("device other count = %d, distinct count = %d, want 0 and 7", device.OtherCount, device.DistinctCount)
		}
	})

	t.Run("an unknown attribute is an error", func(t *testing.T) {
		if _, err := f.app.GetErrorGroupSingleAttributeDistribution(f.ctx, deps.RchPool, fingerprint, "battery", f.newFilter(nil)); err == nil {
			t.Fatal("want an error for an unknown attribute")
		}
	})
}

func TestGetErrorGroupSingleAttributeDistributionKeeps25Values(t *testing.T) {
	f := newErrorKindsFixture(t)

	// Device i carries i instances, so the 25 most frequent are 27 down to 3
	// and devices 1 and 2 add up to the 3 other instances.
	const fingerprint = "0000000000000000000000000000c0d2"
	for i := 1; i <= 27; i++ {
		seedEventRows(f.ctx, t, f.teamIDStr(), f.appIDStr(), i, testinfra.EventRow{
			Type: "exception", Fingerprint: fingerprint, Severity: "fatal",
			ExceptionsJSON: `[{"type":"java.lang.RuntimeException","message":"Test error","frames":[]}]`,
			Timestamp:      f.ts, OSName: "android", OSVersion: "14",
			DeviceManufacturer: "TestCo", DeviceModel: fmt.Sprintf("device-%02d", i),
		})
	}

	device, err := f.app.GetErrorGroupSingleAttributeDistribution(f.ctx, deps.RchPool, fingerprint, "device", f.newFilter(nil))
	if err != nil {
		t.Fatalf("GetErrorGroupSingleAttributeDistribution: %v", err)
	}

	want := []event.AttributeValueCount{}
	for i := 27; i >= 3; i-- {
		want = append(want, event.AttributeValueCount{Value: fmt.Sprintf("TestCo - device-%02d", i), Count: uint64(i)})
	}
	if !slices.Equal(device.Values, want) {
		t.Errorf("device values = %v, want %v", device.Values, want)
	}
	if device.OtherCount != 3 || device.DistinctCount != 27 {
		t.Errorf("device other count = %d, distinct count = %d, want 3 and 27", device.OtherCount, device.DistinctCount)
	}
}

func TestGetErrorGroupDistributionMissingJoinedValues(t *testing.T) {
	f := newErrorKindsFixture(t)

	const fingerprint = "0000000000000000000000000000c0d3"
	seedEventRows(f.ctx, t, f.teamIDStr(), f.appIDStr(), 1, testinfra.EventRow{
		Type: "exception", Fingerprint: fingerprint, Severity: "fatal",
		ExceptionsJSON: `[{"type":"java.lang.RuntimeException","message":"Test error","frames":[]}]`,
		Timestamp:      f.ts,
	})

	distribution, err := f.app.GetErrorGroupAttributesDistribution(f.ctx, deps.RchPool, fingerprint, f.newFilter(nil))
	if err != nil {
		t.Fatalf("GetErrorGroupAttributesDistribution: %v", err)
	}
	for _, attribute := range []string{"os_version", "device"} {
		want := []event.AttributeValueCount{{Value: "", Count: 1}}
		if got := distribution[attribute].Values; !slices.Equal(got, want) {
			t.Errorf("%s = %v, want %v", attribute, got, want)
		}
	}
}

func TestTopAttributeValues(t *testing.T) {
	counts := map[string]uint64{"b": 5, "a": 5, "c": 9, "d": 1, "e": 2}

	tests := []struct {
		name  string
		limit int
		want  event.AttributeDistribution
	}{
		{
			name:  "keeps the most frequent values with ties in value order and totals the rest",
			limit: 3,
			want: event.AttributeDistribution{
				Values:        []event.AttributeValueCount{{Value: "c", Count: 9}, {Value: "a", Count: 5}, {Value: "b", Count: 5}},
				OtherCount:    3,
				DistinctCount: 5,
			},
		},
		{
			name:  "a limit above the value count keeps every value",
			limit: 100,
			want: event.AttributeDistribution{
				Values: []event.AttributeValueCount{
					{Value: "c", Count: 9}, {Value: "a", Count: 5}, {Value: "b", Count: 5}, {Value: "e", Count: 2}, {Value: "d", Count: 1},
				},
				OtherCount:    0,
				DistinctCount: 5,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := topAttributeValues(counts, test.limit); !reflect.DeepEqual(got, test.want) {
				t.Errorf("topAttributeValues = %+v, want %+v", got, test.want)
			}
		})
	}

	t.Run("no values gives an empty list", func(t *testing.T) {
		got := topAttributeValues(map[string]uint64{}, 5)
		if got.Values == nil || len(got.Values) != 0 || got.OtherCount != 0 || got.DistinctCount != 0 {
			t.Errorf("topAttributeValues = %+v, want an empty, non-nil list", got)
		}
	})
}

// --------------------------------------------------------------------------
// GetErrorsWithFilter
// --------------------------------------------------------------------------

func TestGetErrorsWithFilter(t *testing.T) {
	f := newErrorKindsFixture(t)

	count := func(t *testing.T, fingerprint string, exprTree *dynamicquery.ExprTree) int {
		t.Helper()
		events, _, _, err := f.app.GetErrorsWithFilter(f.ctx, deps.RchPool, fingerprint, f.newFilter(exprTree))
		if err != nil {
			t.Fatalf("GetErrorsWithFilter: %v", err)
		}
		return len(events)
	}

	t.Run("an exception fingerprint returns its event", func(t *testing.T) {
		if got := count(t, fpCrash, nil); got != 1 {
			t.Fatalf("want 1 event, got %d", got)
		}
	})

	t.Run("an anr fingerprint returns its event", func(t *testing.T) {
		if got := count(t, fpANR, nil); got != 1 {
			t.Fatalf("want 1 event, got %d", got)
		}
	})

	t.Run("a filter the event does not match returns nothing", func(t *testing.T) {
		exprTree := leaf("os_name", dynamicquery.OperatorIn, "ios")
		if got := count(t, fpCrash, &exprTree); got != 0 {
			t.Fatalf("want no events, got %d", got)
		}
	})

	t.Run("an error kind filter reaches the anr query too", func(t *testing.T) {
		exprTree := leaf("error_type", dynamicquery.OperatorIn, filter.ErrorTypeCrash)
		if got := count(t, fpANR, &exprTree); got != 0 {
			t.Fatalf("want no events, got %d", got)
		}
	})

	t.Run("an unknown fingerprint returns nothing", func(t *testing.T) {
		if got := count(t, "ffffffffffffffffffffffffffffffff", nil); got != 0 {
			t.Fatalf("want no events, got %d", got)
		}
	})

	t.Run("an app hang fingerprint returns its killed and recovered events", func(t *testing.T) {
		events, _, _, err := f.app.GetErrorsWithFilter(f.ctx, deps.RchPool, fpAppHang, f.newFilter(nil))
		if err != nil {
			t.Fatalf("GetErrorsWithFilter: %v", err)
		}
		if len(events) != 2 {
			t.Fatalf("want 2 events, got %d", len(events))
		}

		states := map[string]bool{}
		for _, e := range events {
			hang, ok := e.(*event.EventAppHang)
			if !ok {
				t.Fatalf("want an app hang event, got %T", e)
			}
			view := hang.AppHangView
			states[view.State] = true
			if view.Duration != appHangDurations[view.State] {
				t.Errorf("%s: duration = %d, want %d", view.State, view.Duration, appHangDurations[view.State])
			}
			if view.Title != "ViewController.swift: blockMainThread()" {
				t.Errorf("%s: title = %q", view.State, view.Title)
			}
			if view.ThreadName != "main" {
				t.Errorf("%s: thread name = %q, want main", view.State, view.ThreadName)
			}
			if !strings.Contains(view.Stacktrace, "blockMainThread()") {
				t.Errorf("%s: stacktrace = %q, want the blocked frame", view.State, view.Stacktrace)
			}
			if hang.Threads == nil || len(hang.Threads) != 0 {
				t.Errorf("%s: want an empty thread list, got %v", view.State, hang.Threads)
			}
		}
		if !states[event.AppHangStateKilled] || !states[event.AppHangStateRecovered] {
			t.Errorf("states = %v, want killed and recovered", states)
		}
	})

	t.Run("an app hang state filter returns only that state", func(t *testing.T) {
		exprTree := leaf("app_hang_state", dynamicquery.OperatorIn, filter.AppHangStateKilled)
		events, _, _, err := f.app.GetErrorsWithFilter(f.ctx, deps.RchPool, fpAppHang, f.newFilter(&exprTree))
		if err != nil {
			t.Fatalf("GetErrorsWithFilter: %v", err)
		}
		if len(events) != 1 {
			t.Fatalf("want 1 event, got %d", len(events))
		}
		hang, ok := events[0].(*event.EventAppHang)
		if !ok {
			t.Fatalf("want an app hang event, got %T", events[0])
		}
		if hang.AppHangView.State != event.AppHangStateKilled {
			t.Errorf("state = %q, want %q", hang.AppHangView.State, event.AppHangStateKilled)
		}
	})

	t.Run("an app hang state filter reaches the exception query too", func(t *testing.T) {
		exprTree := leaf("app_hang_state", dynamicquery.OperatorIn, filter.AppHangStateKilled)
		if got := count(t, fpCrash, &exprTree); got != 0 {
			t.Fatalf("want no events, got %d", got)
		}
	})

	t.Run("an error kind filter reaches the app hang query too", func(t *testing.T) {
		exprTree := leaf("error_type", dynamicquery.OperatorIn, filter.ErrorTypeCrash)
		if got := count(t, fpAppHang, &exprTree); got != 0 {
			t.Fatalf("want no events, got %d", got)
		}
	})
}
