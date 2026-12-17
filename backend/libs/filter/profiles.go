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

var profileEventsColumns = &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
	profileTrigger.Name:     {Expr: "`profile.trigger`"},
	versionName.Name:        {Expr: "`attribute.app_version`"},
	versionCode.Name:        {Expr: "`attribute.app_build`"},
	patchVersion.Name:       {Expr: "`attribute.patch_version`"},
	patchID.Name:            {Expr: "`attribute.patch_id`", Kind: dynamicquery.ColumnUUID},
	userID.Name:             {Expr: "`attribute.user_id`"},
	osVersion.Name:          {Expr: "`attribute.os_version`"},
	deviceName.Name:         {Expr: "`attribute.device_name`"},
	deviceModel.Name:        {Expr: "`attribute.device_model`"},
	deviceManufacturer.Name: {Expr: "`attribute.device_manufacturer`"},
}}

var profilesAppFiltersValues = dynamicquery.ValueSource{
	Table:       "app_filters",
	Columns:     appFiltersColumns,
	RecencyExpr: "max(end_of_month)",
}

var profileEventsValues = dynamicquery.ValueSource{
	Table: "events",
	Columns: &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{
		profileTrigger.Name: {Expr: "`profile.trigger`"},
		userID.Name:         {Expr: "`attribute.user_id`"},
	}},
	RecencyExpr: "max(timestamp)",
	TimeColumn:  "timestamp",
	ExtraScope:  "type = 'profile'",
}
