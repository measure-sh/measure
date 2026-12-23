package filter

import (
	"slices"
	"strings"

	"backend/libs/devicememory"
	"backend/libs/dynamicquery"
)

var SessionsEntity = Entity{
	Source: dynamicquery.Source{
		Columns:         sessionsTableColumns,
		ValueSources:    []dynamicquery.ValueSource{sessionsAppFiltersValues, sessionsTableValues},
		CustomKeySource: &sessionCustomKeySource,
	},
	Name: "sessions",
	Keys: sessionsKeys,
}

var sessionsKeys = []Key{
	sessionEvents,
	sessionForegroundBackground,
	sessionDurationMinutes,
	deviceTotalMemory,
	sessionCustomEvent,
	sessionLog,
	sessionScreen,
	sessionErrorText,
	sessionID,
	versionName,
	versionCode,
	patchVersion,
	patchID,
	userID,
	osName,
	osVersion,
	deviceModel,
	deviceManufacturer,
	deviceName,
	locale,
	networkType,
	networkGeneration,
	networkProvider,
	country,
}

var sessionsAppFiltersValues = dynamicquery.ValueSource{
	Table:       "app_filters",
	Columns:     dynamicquery.AppFiltersColumns,
	RecencyExpr: "max(end_of_month)",
}

// app_filters does not keep these, so they are read from the session's own arrays.
var sessionsTableValues = dynamicquery.ValueSource{
	Table: "sessions",
	Columns: &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
		userID.Name:             sessionsTableColumns.ByKey[userID.Name],
		sessionCustomEvent.Name: sessionsTableColumns.ByKey[sessionCustomEvent.Name],
		sessionScreen.Name:      sessionsTableColumns.ByKey[sessionScreen.Name],
	}},
	RecencyExpr: "max(first_event_timestamp)",
	TimeColumn:  "first_event_timestamp",
}

// Every attribute written in the session counts, whichever event or bug report
// carried it.
var sessionCustomKeySource = dynamicquery.CustomKeySource{
	Table:    "user_def_attrs",
	IDColumn: "session_id",
}

var (
	sessionsTableColumns      = sessionsColumnsWith(func(_, column string) string { return column })
	SessionsAggregatedColumns = sessionsColumnsWith(func(aggregate, column string) string { return aggregate + "(" + column + ")" })
)

// The sessions table holds several rows per session, so a per-session
// column reads differently in a WHERE over raw rows and in a HAVING after
// grouping by session. wrap picks the form, so every key's expression is
// written once for both.
func sessionsColumnsWith(wrap func(aggregate, column string) string) *dynamicquery.Columns {
	eventTypeCount := func(eventType string) string {
		return wrap("sumMap", "event_type_counts") + "['" + eventType + "']"
	}
	uniqueArray := func(column string) string {
		return wrap("groupUniqArrayArray", column)
	}

	gestureEventCounts := []string{
		eventTypeCount("gesture_click"),
		eventTypeCount("gesture_long_click"),
		eventTypeCount("gesture_scroll"),
	}
	foregroundEventCounts := slices.Concat(
		[]string{wrap("sum", "foreground_count")},
		gestureEventCounts,
		[]string{
			eventTypeCount("lifecycle_activity"),
			eventTypeCount("lifecycle_view_controller"),
			eventTypeCount("screen_view"),
		},
	)

	return &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
		versionName.Name:  {Expr: "tupleElement(app_version, 1)"},
		versionCode.Name:  {Expr: "tupleElement(app_version, 2)"},
		patchVersion.Name: {Expr: wrap("max", "patch_version")},
		patchID.Name:      {Expr: wrap("max", "patch_id"), Kind: dynamicquery.ColumnUUID},
		sessionEvents.Name: {Kind: dynamicquery.ColumnPredicates, Predicates: map[string]string{
			"fatal_error":        wrap("sum", "fatal_exception_count") + " >= 1",
			"unhandled_error":    wrap("sum", "unhandled_exception_count") + " >= 1",
			"handled_error":      wrap("sum", "handled_exception_count") + " >= 1",
			"anr":                wrap("sum", "anr_count") + " >= 1",
			"recovered_app_hang": wrap("sum", "app_hang_recovered_count") + " >= 1",
			"killed_app_hang":    wrap("sum", "app_hang_killed_count") + " >= 1",
			"bug_report":         wrap("sum", "bug_report_count") + " >= 1",
			"user_interaction":   anyCountPresent(gestureEventCounts),
		}},
		sessionForegroundBackground.Name: {Kind: dynamicquery.ColumnPredicates, Predicates: map[string]string{
			"foreground": anyCountPresent(foregroundEventCounts),
			"background": wrap("sum", "background_count") + " >= 1",
		}},
		sessionDurationMinutes.Name: {
			Expr:      "dateDiff('millisecond', " + wrap("min", "first_event_timestamp") + ", " + wrap("max", "last_event_timestamp") + ") / 60000",
			Kind:      dynamicquery.ColumnNumber,
			SpansRows: true,
		},
		deviceTotalMemory.Name:  {Kind: dynamicquery.ColumnPredicates, Predicates: devicememory.Predicates(wrap("max", "device_total_memory"))},
		sessionCustomEvent.Name: {Expr: uniqueArray("unique_custom_type_names"), Kind: dynamicquery.ColumnTextArray},
		sessionLog.Name:         {Expr: uniqueArray("unique_logs"), Kind: dynamicquery.ColumnTextArray},
		sessionErrorText.Name: {Expr: arrayConcat(
			flattenExceptionText(uniqueArray("unique_fatal_exceptions")),
			flattenExceptionText(uniqueArray("unique_unhandled_exceptions")),
			flattenExceptionText(uniqueArray("unique_handled_exceptions")),
			flattenExceptionText(uniqueArray("unique_anrs")),
			errorCodeText(uniqueArray("unique_errors")),
		), Kind: dynamicquery.ColumnTextArray},
		sessionScreen.Name: {Expr: arrayConcat(
			uniqueArray("unique_screen_view_names"),
			uniqueArray("unique_view_classnames"),
			uniqueArray("unique_subview_classnames"),
			uniqueArray("unique_view_controller_classnames"),
		), Kind: dynamicquery.ColumnTextArray},
		sessionID.Name:          {Expr: "session_id"},
		userID.Name:             {Expr: uniqueArray("user_ids"), Kind: dynamicquery.ColumnTextArray},
		osName.Name:             {Expr: "tupleElement(os_version, 1)"},
		osVersion.Name:          {Expr: "tupleElement(os_version, 2)"},
		deviceName.Name:         {Expr: "device_name"},
		deviceModel.Name:        {Expr: "device_model"},
		deviceManufacturer.Name: {Expr: "device_manufacturer"},
		locale.Name:             {Expr: uniqueArray("device_locales"), Kind: dynamicquery.ColumnTextArray},
		networkType.Name:        {Expr: uniqueArray("network_types"), Kind: dynamicquery.ColumnTextArray},
		networkGeneration.Name:  {Expr: uniqueArray("network_generations"), Kind: dynamicquery.ColumnTextArray},
		networkProvider.Name:    {Expr: uniqueArray("network_providers"), Kind: dynamicquery.ColumnTextArray},
		country.Name:            {Expr: uniqueArray("country_codes"), Kind: dynamicquery.ColumnTextArray},
	}}
}

func arrayConcat(arrays ...string) string {
	return "arrayConcat(" + strings.Join(arrays, ", ") + ")"
}

// unique_errors holds one JSON object per error. Searching that text as it is
// would match the JSON's own keys and quotes, so a search for "code" would hit
// every error; only the values are searched.
func errorCodeText(column string) string {
	return "arrayFlatten(arrayMap(error -> [JSONExtractString(error, 'code'), if(JSONType(error, 'num_code') = 'Null', '', JSONExtractRaw(error, 'num_code')), JSONExtractRaw(error, 'meta')], " + column + "))"
}

func flattenExceptionText(column string) string {
	fields := []string{"type", "message", "file_name", "class_name", "method_name"}
	elements := make([]string, len(fields))
	for i, field := range fields {
		elements[i] = "e." + field
	}
	return "arrayFlatten(arrayMap(e -> [" + strings.Join(elements, ", ") + "], " + column + "))"
}

func anyCountPresent(counts []string) string {
	exprs := make([]string, len(counts))
	for i, count := range counts {
		exprs[i] = count + " >= 1"
	}
	return "(" + strings.Join(exprs, " or ") + ")"
}
