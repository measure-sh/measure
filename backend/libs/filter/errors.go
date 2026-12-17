package filter

import (
	"slices"

	"backend/libs/dynamicquery"
)

// The values the error_type key takes.
const (
	ErrorTypeCrash          = dynamicquery.ErrorTypeCrash
	ErrorTypeANR            = dynamicquery.ErrorTypeANR
	ErrorTypeHandledError   = dynamicquery.ErrorTypeHandledError
	ErrorTypeUnhandledError = dynamicquery.ErrorTypeUnhandledError
	ErrorTypeAppHang        = dynamicquery.ErrorTypeAppHang
)

// The values the app_hang_state key takes.
const (
	AppHangStateKilled    = dynamicquery.AppHangStateKilled
	AppHangStateRecovered = dynamicquery.AppHangStateRecovered
)

// ErrorsEntity filters an app's error groups. ErrorGroupEventsEntity filters
// the events of one group and has no error_type or memory_error key: a
// group holds one kind of error.
var (
	ErrorsEntity = Entity{
		Source: dynamicquery.Source{
			Columns:         errorEventsColumns,
			ValueSources:    []dynamicquery.ValueSource{errorsAppFiltersValues, errorEventsValues},
			CustomKeySource: &errorCustomKeySource,
		},
		Name: "errors",
		Keys: errorsKeys,
	}

	ErrorGroupEventsEntity = Entity{
		Source: dynamicquery.Source{
			Columns:         errorEventsColumns,
			ValueSources:    []dynamicquery.ValueSource{errorsAppFiltersValues, errorEventsValues},
			CustomKeySource: &errorCustomKeySource,
		},
		Name: "error_group_events",
		Keys: errorGroupEventsKeys,
	}
)

var errorsKeys = slices.Concat([]Key{errorType, memoryError}, errorEventsKeys)

var errorGroupEventsKeys = slices.Concat(errorEventsKeys, []Key{appHangState})

var errorEventsKeys = []Key{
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

const (
	CrashSQL        = dynamicquery.CrashSQL
	HandledErrorSQL = dynamicquery.HandledErrorSQL
)

var appHangStatePredicates = map[string]string{
	AppHangStateKilled:    "(type = 'app_hang' and `app_hang.state` = 'killed')",
	AppHangStateRecovered: "(type = 'app_hang' and `app_hang.state` = 'recovered')",
}

var memoryErrorPredicates = map[string]string{
	"true":  "(type = 'exception' and `exception.memory_error` != '')",
	"false": "not (type = 'exception' and `exception.memory_error` != '')",
}

var errorEventsColumns = &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
	errorType.Name:          {Kind: dynamicquery.ColumnPredicates, Predicates: dynamicquery.ErrorTypePredicates},
	appHangState.Name:       {Kind: dynamicquery.ColumnPredicates, Predicates: appHangStatePredicates},
	memoryError.Name:        {Kind: dynamicquery.ColumnPredicates, Predicates: memoryErrorPredicates},
	versionName.Name:        {Expr: "`attribute.app_version`"},
	versionCode.Name:        {Expr: "`attribute.app_build`"},
	patchVersion.Name:       {Expr: "`attribute.patch_version`"},
	patchID.Name:            {Expr: "`attribute.patch_id`", Kind: dynamicquery.ColumnUUID},
	userID.Name:             {Expr: "`attribute.user_id`"},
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

var errorsAppFiltersValues = dynamicquery.ValueSource{
	Table:       "app_filters",
	Columns:     appFiltersColumns,
	RecencyExpr: "max(end_of_month)",
}

// app_filters has no user id column, so it is read from events.
var errorEventsValues = dynamicquery.ValueSource{
	Table: "events",
	Columns: &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
		userID.Name: {Expr: "`attribute.user_id`"},
	}},
	RecencyExpr: "max(timestamp)",
	TimeColumn:  "timestamp",
	ExtraScope:  "type in ('exception', 'anr', 'app_hang')",
}

// Custom keys are the user-defined attributes of the error event itself.
// Bug report rows share the table and are excluded. The events table names
// its id column id, not event_id.
var errorCustomKeySource = dynamicquery.CustomKeySource{
	Table:        "user_def_attrs",
	IDColumn:     "event_id",
	EntityColumn: "id",
	ExtraScope:   "bug_report = false",
}
