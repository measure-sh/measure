package filter

import "backend/libs/dynamicquery"

// AppHealthEntity filters the app overview: the metric cards and the health
// plot. Its rows come from the app_metrics rollup, whose only dimension
// besides team, app and time is the app version, so the entity offers the
// version keys and nothing else.
var AppHealthEntity = Entity{
	Source: dynamicquery.Source{
		Columns:      appHealthMetricsColumns,
		ValueSources: []dynamicquery.ValueSource{appHealthAppFiltersValues},
	},
	Name: "app_health",
	Keys: appHealthKeys,
}

var appHealthKeys = []Key{
	versionName,
	versionCode,
}

var appHealthMetricsColumns = &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
	versionName.Name: {Expr: "tupleElement(app_version, 1)"},
	versionCode.Name: {Expr: "tupleElement(app_version, 2)"},
}}

// app_filters keeps one row per attribute combination per month, so values
// seen in the same month order alphabetically.
var appHealthAppFiltersValues = dynamicquery.ValueSource{
	Table:       "app_filters",
	Columns:     appHealthMetricsColumns,
	RecencyExpr: "max(end_of_month)",
}

// AppHealthEventsColumns rebinds the version keys onto the events table,
// which the crash and ANR counts of the health plot are read from.
var AppHealthEventsColumns = &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
	versionName.Name: {Expr: "`attribute.app_version`"},
	versionCode.Name: {Expr: "`attribute.app_build`"},
}}
