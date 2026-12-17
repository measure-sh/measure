package filter

import "backend/libs/dynamicquery"

// Alerts are scoped by app and time only, so the entity offers no keys and
// any filter_expr fails validation. Keys is an empty slice so a key listing
// encodes as an empty array.
var AlertsEntity = Entity{
	Source: dynamicquery.Source{
		Columns: &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse},
	},
	Name: "alerts",
	Keys: []Key{},
}
