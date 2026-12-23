package filter

import (
	"backend/libs/devicememory"
	"backend/libs/dynamicquery"
)

var MemoryEntity = Entity{
	Source: dynamicquery.Source{
		Columns:      memoryEventsColumns,
		ValueSources: []dynamicquery.ValueSource{memoryFixedKeyValues},
	},
	Name: "memory",
	Keys: memoryKeys,
}

var memoryKeys = []Key{
	appState,
	versionName,
	versionCode,
	patchVersion,
	patchID,
	osName,
	osVersion,
	deviceModel,
	deviceManufacturer,
	deviceName,
	deviceTotalMemory,
}

var memoryEventsColumns = dynamicquery.EventsColumns.With(map[string]dynamicquery.Column{
	appState.Name:          {Kind: dynamicquery.ColumnPredicates, Predicates: appStatePredicates},
	deviceTotalMemory.Name: {Kind: dynamicquery.ColumnPredicates, Predicates: devicememory.Predicates("if(type = 'memory_usage_absolute', `memory_usage_absolute.max_memory`, `attribute.device_total_memory`)")},
})

var memoryFixedKeyValues = dynamicquery.ValueSource{
	Table:       "app_filters",
	Columns:     dynamicquery.AppFiltersColumns,
	RecencyExpr: "max(end_of_month)",
}

// App state filters Android readings only. iOS readings always pass.
var appStatePredicates = map[string]string{
	"foreground":   "(type = 'memory_usage_absolute' or `memory_usage.app_importance` = 'foreground')",
	"user_service": "(type = 'memory_usage_absolute' or `memory_usage.app_importance` = 'user_service')",
	"background":   "(type = 'memory_usage_absolute' or `memory_usage.app_importance` = 'background')",
}
