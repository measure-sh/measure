package filter

import "backend/libs/dynamicquery"

var BugReportsEntity = Entity{
	Source: dynamicquery.Source{
		Columns:         bugReportsTableColumns,
		ValueSources:    []dynamicquery.ValueSource{bugReportFixedKeyValues},
		CustomKeySource: &bugReportCustomKeySource,
	},
	Name: "bug_reports",
	Keys: bugReportsKeys,
}

var bugReportsKeys = []Key{
	bugReportStatus,
	bugReportDescription,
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

var bugReportStatusCodes = map[string]int{
	"open":   0,
	"closed": 1,
}

var bugReportsTableColumns = &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
	versionName.Name:          {Expr: "tupleElement(app_version, 1)"},
	versionCode.Name:          {Expr: "tupleElement(app_version, 2)"},
	patchVersion.Name:         {Expr: "patch_version"},
	patchID.Name:              {Expr: "patch_id", Kind: dynamicquery.ColumnUUID},
	bugReportStatus.Name:      {Expr: "status", Kind: dynamicquery.ColumnEnumCodes, Codes: bugReportStatusCodes},
	userID.Name:               {Expr: "user_id"},
	bugReportDescription.Name: {Expr: "description"},
	sessionID.Name:            {Expr: "session_id"},
	osName.Name:               {Expr: "tupleElement(os_version, 1)"},
	osVersion.Name:            {Expr: "tupleElement(os_version, 2)"},
	deviceName.Name:           {Expr: "device_name"},
	deviceModel.Name:          {Expr: "device_model"},
	deviceManufacturer.Name:   {Expr: "device_manufacturer"},
	locale.Name:               {Expr: "device_locale"},
	networkType.Name:          {Expr: "network_type"},
	networkGeneration.Name:    {Expr: "network_generation"},
	networkProvider.Name:      {Expr: "network_provider"},
	country.Name:              {Expr: "country_code"},
}}

var bugReportFixedKeyValues = dynamicquery.ValueSource{
	Table:       "bug_reports",
	Columns:     bugReportsTableColumns,
	RecencyExpr: "max(timestamp)",
	TimeColumn:  "timestamp",
}

// The custom keys are the user-defined attributes set on the session a
// report was filed in.
var bugReportCustomKeySource = dynamicquery.CustomKeySource{
	Table:      "user_def_attrs",
	IDColumn:   "event_id",
	ExtraScope: "bug_report = true",
}
