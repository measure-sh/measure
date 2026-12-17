package filter

import "backend/libs/dynamicquery"

// DashboardsEntity is the app selection of the dashboard pages. The tiles
// filter with their own specs and controls, so the entity offers no keys.
// Keys is an empty slice so a key listing encodes as an empty array.
var DashboardsEntity = Entity{
	Source: dynamicquery.Source{
		Columns: &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse},
	},
	Name: "dashboards",
	Keys: []Key{},
}
