package filter

import "backend/libs/dynamicquery"

var FunnelsEntity = Entity{
	Source: dynamicquery.Source{
		Columns:         dynamicquery.EventsColumns,
		ValueSources:    []dynamicquery.ValueSource{funnelFixedKeyValues},
		CustomKeySource: &funnelCustomKeySource,
	},
	Name: "funnels",
	Keys: funnelsKeys,
}

var funnelsKeys = []Key{
	versionName,
	versionCode,
	patchVersion,
	patchID,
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

var funnelFixedKeyValues = dynamicquery.ValueSource{
	Table:       "app_filters",
	Columns:     dynamicquery.AppFiltersColumns,
	RecencyExpr: "max(end_of_month)",
}

// A funnel event matches on the attributes written anywhere in its session.
var funnelCustomKeySource = dynamicquery.CustomKeySource{
	Table:    "user_def_attrs",
	IDColumn: "session_id",
}
