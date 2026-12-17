package filter

import "backend/libs/dynamicquery"

// BuildsEntity is an app's uploaded builds. Both its filtering and its
// value lists read the build_mappings rows in Postgres.
var BuildsEntity = Entity{
	Source: dynamicquery.Source{
		Columns:      buildsColumns,
		ValueSources: []dynamicquery.ValueSource{buildsValues},
	},
	Name: "builds",
	Keys: buildsKeys,
}

var buildsKeys = []Key{
	mappingType,
	versionName,
	versionCode,
	patchVersion,
	patchID,
}

// build_mappings is in Postgres and names its columns after the keys.
var buildsColumns = &dynamicquery.Columns{
	Dialect: dynamicquery.DialectPostgres,
	ByKey: map[string]dynamicquery.Column{
		versionName.Name:  {Expr: "version_name"},
		versionCode.Name:  {Expr: "version_code"},
		mappingType.Name:  {Expr: "mapping_type"},
		patchVersion.Name: {Expr: "patch_version"},
		// A regular build carries the nil uuid, so that value is what "not set"
		// compares against.
		patchID.Name: {Expr: "patch_id", Kind: dynamicquery.ColumnUUID},
	},
}

var buildsValues = dynamicquery.ValueSource{
	Table:       "build_mappings",
	Columns:     buildsColumns,
	RecencyExpr: "max(last_updated)",
}
