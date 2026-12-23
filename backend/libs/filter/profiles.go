package filter

import "backend/libs/dynamicquery"

var ProfilesEntity = Entity{
	Source: dynamicquery.Source{
		Columns:      profileEventsColumns,
		ValueSources: []dynamicquery.ValueSource{profilesAppFiltersValues, profileEventsValues},
	},
	Name: "profiles",
	Keys: profilesKeys,
}

var profilesKeys = []Key{
	profileTrigger,
	versionName,
	versionCode,
	patchVersion,
	patchID,
	userID,
	osVersion,
	deviceModel,
	deviceManufacturer,
	deviceName,
}

var profileEventsColumns = dynamicquery.EventsColumns.With(map[string]dynamicquery.Column{
	profileTrigger.Name: {Expr: "`profile.trigger`"},
})

var profilesAppFiltersValues = dynamicquery.ValueSource{
	Table:       "app_filters",
	Columns:     dynamicquery.AppFiltersColumns,
	RecencyExpr: "max(end_of_month)",
}

var profileEventsValues = dynamicquery.ValueSource{
	Table: "events",
	Columns: &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
		profileTrigger.Name: profileEventsColumns.ByKey[profileTrigger.Name],
		userID.Name:         profileEventsColumns.ByKey[userID.Name],
	}},
	RecencyExpr: "max(timestamp)",
	TimeColumn:  "timestamp",
	ExtraScope:  "type = 'profile'",
}
