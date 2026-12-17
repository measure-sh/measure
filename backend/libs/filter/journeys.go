package filter

import "backend/libs/dynamicquery"

var JourneysEntity = Entity{
	Source: dynamicquery.Source{
		Columns:         journeyEventsColumns,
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

var journeyEventsColumns = &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
	versionName.Name:        {Expr: "`attribute.app_version`"},
	versionCode.Name:        {Expr: "`attribute.app_build`"},
	patchVersion.Name:       {Expr: "`attribute.patch_version`"},
	patchID.Name:            {Expr: "`attribute.patch_id`", Kind: dynamicquery.ColumnUUID},
	osName.Name:             {Expr: "`attribute.os_name`"},
	osVersion.Name:          {Expr: "`attribute.os_version`"},
	deviceName.Name:         {Expr: "`attribute.device_name`"},
	deviceModel.Name:        {Expr: "`attribute.device_model`"},
	deviceManufacturer.Name: {Expr: "`attribute.device_manufacturer`"},
	locale.Name:             {Expr: "`attribute.device_locale`"},
	networkType.Name:        {Expr: "`attribute.network_type`"},
	networkGeneration.Name:  {Expr: "`attribute.network_generation`"},
	networkProvider.Name:    {Expr: "`attribute.network_provider`"},
	country.Name:            {Expr: "`inet.country_code`"},
}}

var journeyFixedKeyValues = dynamicquery.ValueSource{
	Table:       "app_filters",
	Columns:     appFiltersColumns,
	RecencyExpr: "max(end_of_month)",
}

// A journey row matches on the attributes written anywhere in its session.
var journeyCustomKeySource = dynamicquery.CustomKeySource{
	Table:    "user_def_attrs",
	IDColumn: "session_id",
}
