package filter

import "backend/libs/dynamicquery"

var JourneysEntity = Entity{
	Source: dynamicquery.Source{
		Columns:         dynamicquery.EventsColumns,
		ValueSources:    []dynamicquery.ValueSource{journeyFixedKeyValues},
		CustomKeySource: &journeyCustomKeySource,
	},
	Name: "journeys",
	Keys: journeysKeys,
}

var journeysKeys = []Key{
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

var journeyFixedKeyValues = dynamicquery.ValueSource{
	Table:       "app_filters",
	Columns:     dynamicquery.AppFiltersColumns,
	RecencyExpr: "max(end_of_month)",
}

// A journey row matches on the attributes written anywhere in its session.
var journeyCustomKeySource = dynamicquery.CustomKeySource{
	Table:    "user_def_attrs",
	IDColumn: "session_id",
}
