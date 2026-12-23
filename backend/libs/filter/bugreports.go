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

var bugReportsTableColumns = dynamicquery.BugReportsColumns.With(map[string]dynamicquery.Column{
	bugReportStatus.Name:      {Expr: "status", Kind: dynamicquery.ColumnEnumCodes, Codes: bugReportStatusCodes},
	bugReportDescription.Name: {Expr: "description"},
})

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
