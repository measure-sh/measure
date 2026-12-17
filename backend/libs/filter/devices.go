package filter

import "backend/libs/dynamicquery"

// DevicesEntity filters the devices page. Each list reads a different table, so
// the entity exposes only keys supported by all of them.
var DevicesEntity = Entity{
	Source: dynamicquery.Source{
		Columns:      DevicesEventsColumns,
		ValueSources: []dynamicquery.ValueSource{devicesAppFiltersValues},
	},
	Name: "devices",
	Keys: devicesKeys,
}

var devicesKeys = []Key{
	versionName,
	versionCode,
	osName,
	osVersion,
	deviceModel,
	deviceManufacturer,
	deviceName,
}

// DevicesEventsColumns maps device filter keys to events table columns.
var DevicesEventsColumns = &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
	versionName.Name:        {Expr: "`attribute.app_version`"},
	versionCode.Name:        {Expr: "`attribute.app_build`"},
	osName.Name:             {Expr: "`attribute.os_name`"},
	osVersion.Name:          {Expr: "`attribute.os_version`"},
	deviceName.Name:         {Expr: "`attribute.device_name`"},
	deviceManufacturer.Name: {Expr: "`attribute.device_manufacturer`"},
	deviceModel.Name:        {Expr: "`attribute.device_model`"},
}}

// DevicesSessionsColumns maps device filter keys to sessions table columns.
var DevicesSessionsColumns = &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
	versionName.Name:        {Expr: "tupleElement(app_version, 1)"},
	versionCode.Name:        {Expr: "tupleElement(app_version, 2)"},
	osName.Name:             {Expr: "tupleElement(os_version, 1)"},
	osVersion.Name:          {Expr: "tupleElement(os_version, 2)"},
	deviceName.Name:         {Expr: "device_name"},
	deviceManufacturer.Name: {Expr: "device_manufacturer"},
	deviceModel.Name:        {Expr: "device_model"},
}}

var devicesAppFiltersValues = dynamicquery.ValueSource{
	Table:       "app_filters",
	Columns:     appFiltersColumns,
	RecencyExpr: "max(end_of_month)",
}
