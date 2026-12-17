package filter

import (
	"time"

	"backend/libs/dynamicquery"
)

var SpansEntity = Entity{
	Source: dynamicquery.Source{
		Columns:         spansTableColumns,
		ValueSources:    []dynamicquery.ValueSource{spanFixedKeyValues},
		CustomKeySource: &spanCustomKeySource,
	},
	Name: "spans",
	Keys: spansKeys,
	// span_metrics groups spans into 15-minute buckets by start time. A query
	// can therefore include spans whose bucket extends past the range end.
	MaxTimeBucketWidth: 15 * time.Minute,
}

var spansKeys = []Key{
	spanStatus,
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

var spanStatusCodes = map[string]int{
	"unset": 0,
	"ok":    1,
	"error": 2,
}

var spansTableColumns = &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
	versionName.Name:        {Expr: "tupleElement(attribute.app_version, 1)"},
	versionCode.Name:        {Expr: "tupleElement(attribute.app_version, 2)"},
	patchVersion.Name:       {Expr: "attribute.patch_version"},
	patchID.Name:            {Expr: "attribute.patch_id", Kind: dynamicquery.ColumnUUID},
	spanStatus.Name:         {Expr: "status", Kind: dynamicquery.ColumnEnumCodes, Codes: spanStatusCodes},
	osName.Name:             {Expr: "tupleElement(attribute.os_version, 1)"},
	osVersion.Name:          {Expr: "tupleElement(attribute.os_version, 2)"},
	deviceName.Name:         {Expr: "attribute.device_name"},
	deviceModel.Name:        {Expr: "attribute.device_model"},
	deviceManufacturer.Name: {Expr: "attribute.device_manufacturer"},
	locale.Name:             {Expr: "attribute.device_locale"},
	networkType.Name:        {Expr: "attribute.network_type"},
	networkGeneration.Name:  {Expr: "attribute.network_generation"},
	networkProvider.Name:    {Expr: "attribute.network_provider"},
	country.Name:            {Expr: "attribute.country_code"},
}}

var spanFilterColumns = &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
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

// span_filters keeps one row per attribute combination per month, so values
// seen in the same month order alphabetically.
var spanFixedKeyValues = dynamicquery.ValueSource{
	Table:       "span_filters",
	Columns:     spanFilterColumns,
	RecencyExpr: "max(end_of_month)",
}

var spanCustomKeySource = dynamicquery.CustomKeySource{
	Table:    "span_user_def_attrs",
	IDColumn: "span_id",
}

// SpanMetricsColumns rebinds the fixed spans keys onto the span_metrics
// rollup for the queries that aggregate over it.
var SpanMetricsColumns = &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
	versionName.Name:        {Expr: "tupleElement(app_version, 1)"},
	versionCode.Name:        {Expr: "tupleElement(app_version, 2)"},
	patchVersion.Name:       {Expr: "patch_version"},
	patchID.Name:            {Expr: "patch_id", Kind: dynamicquery.ColumnUUID},
	spanStatus.Name:         {Expr: "status", Kind: dynamicquery.ColumnEnumCodes, Codes: spanStatusCodes},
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
