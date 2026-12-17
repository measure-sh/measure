//go:build integration

package measure

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"backend/libs/dynamicquery"
)

// TestDashboardFieldBreakdownFiltersMatchRows seeds rows for every collection,
// then checks each field's filters against its breakdown groups: in and eq
// match the group, not_in matches the rest, and is_not_set matches the null
// group. Empty groups are skipped because filters reject empty values. The
// final check verifies that app state filters keep the iOS sample for both in
// and not_in.
func TestDashboardFieldBreakdownFiltersMatchRows(t *testing.T) {
	f := newPlotFixture(t)
	at := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	from, to := at.Add(-time.Hour), at.Add(time.Hour)

	platforms := map[string]map[string]string{
		"android": {
			"`attribute.os_name`": "'android'", "`attribute.os_version`": "'14'", "`attribute.app_version`": "'2.4.0'", "`attribute.app_build`": "'240'",
			"`attribute.device_manufacturer`": "'Google'", "`attribute.device_name`": "'shiba'", "`attribute.device_model`": "'Pixel 8'",
			"`attribute.device_locale`": "'en-IN'", "`attribute.network_type`": "'cellular'", "`attribute.network_generation`": "'4g'",
			"`attribute.network_provider`": "'airtel'", "`inet.country_code`": "'IN'", "`attribute.user_id`": "'u1'",
			"`attribute.device_low_power_mode`": "true", "`attribute.device_total_memory`": "8000000",
		},
		"ios": {
			"`attribute.os_name`": "'ios'", "`attribute.os_version`": "'17.2'", "`attribute.app_version`": "'2.3.1'", "`attribute.app_build`": "'231'",
			"`attribute.device_manufacturer`": "'Apple'", "`attribute.device_name`": "'iPhone15,2'", "`attribute.device_model`": "'iPhone 14 Pro'",
			"`attribute.device_locale`": "'en-US'", "`attribute.network_type`": "'wifi'", "`attribute.network_generation`": "'unknown'",
			"`attribute.network_provider`": "'unknown'", "`inet.country_code`": "'US'",
		},
	}
	inserts := []clickHouseInsert{}
	insertEvent := func(platform, eventType string, columns map[string]string) {
		values := map[string]string{
			"id": "generateUUIDv4()", "type": "'" + eventType + "'", "session_id": "generateUUIDv4()",
			"app_id": "'" + f.appID.String() + "'", "team_id": "'" + f.teamID.String() + "'",
			"timestamp": "toDateTime64('" + at.Format("2006-01-02 15:04:05") + "', 3, 'UTC')",
		}
		maps.Copy(values, platforms[platform])
		maps.Copy(values, columns)
		names := slices.Sorted(maps.Keys(values))
		exprs := make([]string, len(names))
		for i, name := range names {
			exprs[i] = values[name]
		}
		inserts = append(inserts, clickHouseInsert{query: "insert into measure.events (" + strings.Join(names, ", ") + ") select " + strings.Join(exprs, ", ")})
	}
	attributes := func(pairs ...string) map[string]string {
		entries := []string{}
		for i := 0; i < len(pairs); i += 3 {
			entries = append(entries, fmt.Sprintf("'%s', ('%s', '%s')", pairs[i], pairs[i+1], pairs[i+2]))
		}
		return map[string]string{"user_defined_attribute": "map(" + strings.Join(entries, ", ") + ")"}
	}
	with := func(columns ...map[string]string) map[string]string {
		merged := map[string]string{}
		for _, c := range columns {
			maps.Copy(merged, c)
		}
		return merged
	}

	insertEvent("android", "exception", map[string]string{"`exception.handled`": "false", "`exception.foreground`": "true", "`exception.code`": "'E1'"})
	insertEvent("android", "exception", map[string]string{"`exception.handled`": "true", "`exception.memory_error`": "'{\"tool\":\"gwp_asan\"}'"})
	insertEvent("ios", "exception", map[string]string{"`exception.handled`": "true", "`exception.has_num_code`": "true", "`exception.num_code`": "42"})
	insertEvent("android", "anr", map[string]string{"`anr.foreground`": "true"})
	insertEvent("ios", "app_hang", map[string]string{"`app_hang.state`": "'killed'", "`app_hang.duration`": "2500"})

	insertEvent("android", "custom", with(map[string]string{"`custom.name`": "'checkout'"}, attributes("plan", "string", "pro", "premium", "bool", "true", "seats", "int64", "3")))
	insertEvent("ios", "custom", with(map[string]string{"`custom.name`": "'checkout'"}, attributes("plan", "string", "free", "premium", "bool", "false")))
	insertEvent("android", "custom", map[string]string{"`custom.name`": "'search'"})
	insertEvent("android", "bug_report", with(map[string]string{"`bug_report.description`": "'button broken'", "attachments": "'[]'"}, attributes("plan", "string", "pro")))
	insertEvent("ios", "screen_view", map[string]string{"`screen_view.name`": "'Home'"})

	insertEvent("android", "cold_launch", map[string]string{"`cold_launch.duration`": "900", "`cold_launch.launched_activity`": "'Main'", "`cold_launch.has_saved_state`": "true"})
	insertEvent("android", "warm_launch", map[string]string{"`warm_launch.duration`": "300", "`warm_launch.is_lukewarm`": "true"})
	insertEvent("android", "warm_launch", map[string]string{"`warm_launch.duration`": "200", "`warm_launch.is_lukewarm`": "false"})
	insertEvent("ios", "hot_launch", map[string]string{"`hot_launch.duration`": "100"})

	insertEvent("android", "memory_usage", map[string]string{"`memory_usage.app_importance`": "'foreground'", "`memory_usage.anon_rss`": "1000", "`memory_usage.java_max_heap`": "4000"})
	insertEvent("android", "memory_usage", map[string]string{"`memory_usage.app_importance`": "'background'", "`memory_usage.anon_rss`": "500"})
	insertEvent("ios", "memory_usage_absolute", map[string]string{"`memory_usage_absolute.used_memory`": "2000", "`memory_usage_absolute.max_memory`": "3000000", "`memory_usage_absolute.available_memory`": "900"})

	insertEvent("android", "http", map[string]string{"`http.url`": "'https://api.example.com:8443/v1/items'", "`http.method`": "'get'", "`http.status_code`": "200", "`http.start_time`": "100", "`http.end_time`": "350"})
	insertEvent("ios", "http", map[string]string{"`http.url`": "'http://cdn.example.com/a.png'", "`http.method`": "'post'", "`http.status_code`": "503", "`http.start_time`": "100", "`http.end_time`": "900"})

	insertEvent("android", "gesture_click", map[string]string{"`gesture_click.target`": "'Button'", "`gesture_click.target_id`": "'buy'", "`gesture_click.label`": "'Buy'"})
	insertEvent("ios", "gesture_scroll", map[string]string{"`gesture_scroll.target`": "'List'", "`gesture_scroll.direction`": "'down'"})
	insertEvent("android", "lifecycle_activity", map[string]string{"`lifecycle_activity.type`": "'resumed'", "`lifecycle_activity.class_name`": "'MainActivity'"})
	insertEvent("ios", "lifecycle_app", map[string]string{"`lifecycle_app.type`": "'background'"})
	insertEvent("android", "log", map[string]string{"`log.severity_number`": "17", "`log.body`": "'failed'"})
	insertEvent("ios", "log", map[string]string{"`log.severity_number`": "9", "`log.body`": "'started'"})
	insertEvent("android", "cpu_usage", map[string]string{"`cpu_usage.percentage_usage`": "12.5", "`cpu_usage.num_cores`": "8"})

	for _, span := range []struct{ id, parent, os, version, attrs string }{
		{"span000000000001", "", "android", "14", "map('plan', ('string', 'pro'))"},
		{"span000000000002", "span000000000001", "ios", "17.2", "map()"},
	} {
		inserts = append(inserts, clickHouseInsert{"insert into measure.spans (team_id, app_id, span_name, span_id, parent_id, trace_id, session_id, status, start_time, end_time, " +
			"`attribute.app_version`, `attribute.os_version`, `attribute.device_manufacturer`, user_defined_attribute) " +
			"select ?, ?, 'load', ?, ?, 'trace00000000000000000000000001', generateUUIDv4(), 1, ?, ?, ('2.4.0', '240'), (?, ?), 'Google', " + span.attrs,
			[]any{f.teamID, f.appID, span.id, span.parent, at, at.Add(time.Second), span.os, span.version}})
	}
	insertClickHouse(f.ctx, t, inserts)

	count := func(t *testing.T, collection, filters string) (int, error) {
		spec := `{"chart_type": "stat", "calculations": [{"name": "n", "collection": "` + collection + `", "op": "count"}]`
		if filters != "" {
			spec += `, "filters": ` + filters
		}
		result, err := RunDashboardTileQuery(f.ctx, th.ChConn, f.teamID, f.appID, tileSpec(t, spec+"}"), nil, from, to, "UTC")
		if err != nil {
			return 0, err
		}
		var n int
		_, err = fmt.Sscan(fmt.Sprint(result.Rows[0][0]), &n)
		return n, err
	}
	condition := func(field string, operator dynamicquery.Operator, value string) string {
		values := ""
		if value != "" || operator == dynamicquery.OperatorIn || operator == dynamicquery.OperatorNotIn {
			values = fmt.Sprintf(`, "values": [{"text": %q}]`, value)
		}
		return fmt.Sprintf(`{"condition": {"key_name": %q, "operator": %q%s}}`, field, operator, values)
	}

	checkField := func(t *testing.T, collection string, total int, field DashboardTileField) {
		name := field.Name
		offers := func(operator dynamicquery.Operator) bool { return slices.Contains(field.Operators, operator) }
		check := func(label, filters string, want int) {
			t.Helper()
			got, err := count(t, collection, filters)
			var specErr *DashboardTileSpecError
			var validationErr *dynamicquery.ValidationError
			if errors.As(err, &specErr) || errors.As(err, &validationErr) {
				t.Errorf("%s: the filter is rejected: %v", label, err)
				return
			}
			if err != nil {
				t.Fatalf("%s: %v", label, err)
			}
			if got != want {
				t.Errorf("%s: count = %d, want %d", label, got, want)
			}
		}

		if offers(dynamicquery.OperatorIsSet) && offers(dynamicquery.OperatorIsNotSet) {
			set, _ := count(t, collection, condition(name, dynamicquery.OperatorIsSet, ""))
			check("is_not_set", condition(name, dynamicquery.OperatorIsNotSet, ""), total-set)
		}
		if !field.Breakdown {
			return
		}
		result, err := RunDashboardTileQuery(f.ctx, th.ChConn, f.teamID, f.appID, tileSpec(t, `{"chart_type": "table_categorical", "breakdowns": [`+fmt.Sprintf("%q", name)+`], "limit": 1000,
			"calculations": [{"name": "n", "collection": "`+collection+`", "op": "count"}]}`), nil, from, to, "UTC")
		if err != nil {
			t.Fatalf("breakdown: %v", err)
		}
		unset := 0
		for _, row := range result.Rows {
			var n int
			fmt.Sscan(fmt.Sprint(row[1]), &n)
			if row[0] == nil {
				unset = n
				continue
			}
			value := fmt.Sprint(row[0])
			// Filters reject empty values, so skip the empty breakdown
			// group.
			if value == "" {
				continue
			}
			switch {
			case offers(dynamicquery.OperatorIn):
				check("in ["+value+"]", condition(name, dynamicquery.OperatorIn, value), n)
				if offers(dynamicquery.OperatorNotIn) {
					check("not_in ["+value+"]", condition(name, dynamicquery.OperatorNotIn, value), total-n)
				}
			case offers(dynamicquery.OperatorEq):
				check("eq "+value, condition(name, dynamicquery.OperatorEq, value), n)
			}
		}
		if offers(dynamicquery.OperatorIsNotSet) {
			check("is_not_set (the null group)", condition(name, dynamicquery.OperatorIsNotSet, ""), unset)
		}
	}

	// The subtests only read the seeded rows, so they run in parallel.
	t.Run("fields", func(t *testing.T) {
		for _, collection := range dashboardCollections {
			t.Run(collection.Name, func(t *testing.T) {
				t.Parallel()
				total, err := count(t, collection.Name, "")
				if err != nil || total == 0 {
					t.Fatalf("total = %d, err = %v; the fixture needs rows in every collection", total, err)
				}
				fields, _, err := GetDashboardTileFields(f.ctx, th.ChConn, f.teamID, f.appID, []*DashboardCollection{collection}, nil, "", false, true)
				if err != nil {
					t.Fatalf("fields: %v", err)
				}
				for _, field := range fields {
					if field.NamePrefix != "" {
						continue
					}
					t.Run(field.Name, func(t *testing.T) {
						t.Parallel()
						checkField(t, collection.Name, total, field)
					})
				}
			})
		}
	})

	// App state filters keep the iOS sample for both in and not_in.
	for _, operator := range []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn} {
		if got, err := count(t, "memory_usage", condition("app_state", operator, "background")); err != nil || got != 2 {
			t.Errorf("memory_usage app_state %s [background]: count = %d, err = %v; want 2 with the iOS sample", operator, got, err)
		}
	}
}
