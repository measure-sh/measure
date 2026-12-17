package filter

import "backend/libs/dynamicquery"

var NetworkEntity = Entity{
	Source: dynamicquery.Source{
		Columns:      httpEventsColumns,
		ValueSources: []dynamicquery.ValueSource{networkFixedKeyValues},
	},
	Name: "network",
	Keys: networkKeys,
}

var networkKeys = []Key{
	httpMethod,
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

var httpEventsColumns = &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
	versionName.Name:        {Expr: "tupleElement(`attribute.app_version`, 1)"},
	versionCode.Name:        {Expr: "tupleElement(`attribute.app_version`, 2)"},
	patchVersion.Name:       {Expr: "`attribute.patch_version`"},
	patchID.Name:            {Expr: "`attribute.patch_id`", Kind: dynamicquery.ColumnUUID},
	httpMethod.Name:         {Expr: "lower(method)"},
	osName.Name:             {Expr: "tupleElement(`attribute.os_version`, 1)"},
	osVersion.Name:          {Expr: "tupleElement(`attribute.os_version`, 2)"},
	deviceName.Name:         {Expr: "`attribute.device_name`"},
	deviceModel.Name:        {Expr: "`attribute.device_model`"},
	deviceManufacturer.Name: {Expr: "`attribute.device_manufacturer`"},
	locale.Name:             {Expr: "`attribute.device_locale`"},
	networkType.Name:        {Expr: "`attribute.network_type`"},
	networkGeneration.Name:  {Expr: "`attribute.network_generation`"},
	networkProvider.Name:    {Expr: "`attribute.network_provider`"},
	country.Name:            {Expr: "`inet.country_code`"},
}}

var appFiltersColumns = &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
	versionName.Name:        {Expr: "tupleElement(app_version, 1)"},
	versionCode.Name:        {Expr: "tupleElement(app_version, 2)"},
	patchVersion.Name:       {Expr: "patch_version"},
	patchID.Name:            {Expr: "patch_id", Kind: dynamicquery.ColumnUUID},
	osName.Name:             {Expr: "tupleElement(os_version, 1)"},
	osVersion.Name:          {Expr: "tupleElement(os_version, 2)"},
	deviceName.Name:         {Expr: "device_name"},
	deviceModel.Name:        {Expr: "device_model"},
	deviceManufacturer.Name: {Expr: "device_manufacturer"},
	locale.Name:             {Expr: "device_locale"},
	networkType.Name:        {Expr: "network_type"},
	networkGeneration.Name:  {Expr: "network_generation"},
	networkProvider.Name:    {Expr: "network_provider"},
	country.Name:            {Expr: "country_code"},
}}

// app_filters keeps one row per attribute combination per month, so values
// seen in the same month order alphabetically.
var networkFixedKeyValues = dynamicquery.ValueSource{
	Table:       "app_filters",
	Columns:     appFiltersColumns,
	RecencyExpr: "max(end_of_month)",
}

// NetworkMetricsColumns rebinds the network keys onto the http_metrics
// rollup, where a bucket matches when any request in it did.
var NetworkMetricsColumns = &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
	versionName.Name:        {Expr: "arrayMap(version -> tupleElement(version, 1), app_versions)", Kind: dynamicquery.ColumnTextArray},
	versionCode.Name:        {Expr: "arrayMap(version -> tupleElement(version, 2), app_versions)", Kind: dynamicquery.ColumnTextArray},
	patchVersion.Name:       {Expr: "patch_versions", Kind: dynamicquery.ColumnTextArray},
	patchID.Name:            {Expr: "patch_ids", Kind: dynamicquery.ColumnUUIDArray},
	httpMethod.Name:         {Expr: "arrayMap(method -> lower(method), methods)", Kind: dynamicquery.ColumnTextArray},
	osName.Name:             {Expr: "arrayMap(version -> tupleElement(version, 1), os_versions)", Kind: dynamicquery.ColumnTextArray},
	osVersion.Name:          {Expr: "arrayMap(version -> tupleElement(version, 2), os_versions)", Kind: dynamicquery.ColumnTextArray},
	deviceName.Name:         {Expr: "device_names", Kind: dynamicquery.ColumnTextArray},
	deviceModel.Name:        {Expr: "device_models", Kind: dynamicquery.ColumnTextArray},
	deviceManufacturer.Name: {Expr: "device_manufacturers", Kind: dynamicquery.ColumnTextArray},
	locale.Name:             {Expr: "device_locales", Kind: dynamicquery.ColumnTextArray},
	networkType.Name:        {Expr: "network_types", Kind: dynamicquery.ColumnTextArray},
	networkGeneration.Name:  {Expr: "network_generations", Kind: dynamicquery.ColumnTextArray},
	networkProvider.Name:    {Expr: "network_providers", Kind: dynamicquery.ColumnTextArray},
	country.Name:            {Expr: "`inet.country_code`", Kind: dynamicquery.ColumnTextArray},
}}
