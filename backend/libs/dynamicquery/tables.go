package dynamicquery

// clickHouse maps each shared public column name to its expression on the
// table, so the column reads the same on every page and tile that uses it.
func clickHouse(byKey map[string]Column) *Columns {
	return &Columns{Dialect: DialectClickHouse, ByKey: byKey}
}

// EventsColumns maps shared public column names to SQL expressions on the
// events table.
var EventsColumns = clickHouse(map[string]Column{
	"session_id":                {Expr: "session_id", Kind: ColumnUUID},
	"user_id":                   {Expr: "`attribute.user_id`"},
	"installation_id":           {Expr: "`attribute.installation_id`", Kind: ColumnUUID},
	"version_name":              {Expr: "`attribute.app_version`"},
	"version_code":              {Expr: "`attribute.app_build`"},
	"patch_version":             {Expr: "`attribute.patch_version`"},
	"patch_id":                  {Expr: "`attribute.patch_id`", Kind: ColumnUUID},
	"os_name":                   {Expr: "`attribute.os_name`"},
	"os_version":                {Expr: "`attribute.os_version`"},
	"device_manufacturer":       {Expr: "`attribute.device_manufacturer`"},
	"device_model":              {Expr: "`attribute.device_model`"},
	"device_name":               {Expr: "`attribute.device_name`"},
	"locale":                    {Expr: "`attribute.device_locale`"},
	"network_type":              {Expr: "`attribute.network_type`"},
	"network_generation":        {Expr: "`attribute.network_generation`"},
	"network_provider":          {Expr: "`attribute.network_provider`"},
	"country":                   {Expr: "`inet.country_code`"},
	"device_low_power_mode":     {Expr: "`attribute.device_low_power_mode`", Kind: ColumnBool},
	"device_thermal_throttling": {Expr: "`attribute.device_thermal_throttling_enabled`", Kind: ColumnBool},
	"device_is_foldable":        {Expr: "`attribute.device_is_foldable`", Kind: ColumnBool},
})

// SpansColumns maps shared public column names to SQL expressions on the spans
// table. App and OS versions are stored as tuples.
var SpansColumns = clickHouse(map[string]Column{
	"session_id":                {Expr: "session_id", Kind: ColumnUUID},
	"user_id":                   {Expr: "attribute.user_id"},
	"installation_id":           {Expr: "attribute.installation_id", Kind: ColumnUUID},
	"version_name":              {Expr: "tupleElement(attribute.app_version, 1)"},
	"version_code":              {Expr: "tupleElement(attribute.app_version, 2)"},
	"patch_version":             {Expr: "attribute.patch_version"},
	"patch_id":                  {Expr: "attribute.patch_id", Kind: ColumnUUID},
	"os_name":                   {Expr: "tupleElement(attribute.os_version, 1)"},
	"os_version":                {Expr: "tupleElement(attribute.os_version, 2)"},
	"device_manufacturer":       {Expr: "attribute.device_manufacturer"},
	"device_model":              {Expr: "attribute.device_model"},
	"device_name":               {Expr: "attribute.device_name"},
	"locale":                    {Expr: "attribute.device_locale"},
	"network_type":              {Expr: "attribute.network_type"},
	"network_generation":        {Expr: "attribute.network_generation"},
	"network_provider":          {Expr: "attribute.network_provider"},
	"country":                   {Expr: "attribute.country_code"},
	"device_low_power_mode":     {Expr: "attribute.device_low_power_mode", Kind: ColumnBool},
	"device_thermal_throttling": {Expr: "attribute.device_thermal_throttling_enabled", Kind: ColumnBool},
})

// BugReportsColumns maps shared public column names to SQL expressions on the
// bug_reports table.
var BugReportsColumns = clickHouse(map[string]Column{
	"session_id":                {Expr: "session_id", Kind: ColumnUUID},
	"user_id":                   {Expr: "user_id"},
	"version_name":              {Expr: "tupleElement(app_version, 1)"},
	"version_code":              {Expr: "tupleElement(app_version, 2)"},
	"patch_version":             {Expr: "patch_version"},
	"patch_id":                  {Expr: "patch_id", Kind: ColumnUUID},
	"os_name":                   {Expr: "tupleElement(os_version, 1)"},
	"os_version":                {Expr: "tupleElement(os_version, 2)"},
	"device_manufacturer":       {Expr: "device_manufacturer"},
	"device_model":              {Expr: "device_model"},
	"device_name":               {Expr: "device_name"},
	"locale":                    {Expr: "device_locale"},
	"network_type":              {Expr: "network_type"},
	"network_generation":        {Expr: "network_generation"},
	"network_provider":          {Expr: "network_provider"},
	"country":                   {Expr: "country_code"},
	"device_low_power_mode":     {Expr: "device_low_power_mode", Kind: ColumnBool},
	"device_thermal_throttling": {Expr: "device_thermal_throttling_enabled", Kind: ColumnBool},
})

// rollupColumns are the shared columns on a rollup that keeps one row for
// each combination of the attributes, such as app_filters and span_filters.
func rollupColumns() *Columns {
	return clickHouse(map[string]Column{
		"version_name":        {Expr: "tupleElement(app_version, 1)"},
		"version_code":        {Expr: "tupleElement(app_version, 2)"},
		"patch_version":       {Expr: "patch_version"},
		"patch_id":            {Expr: "patch_id", Kind: ColumnUUID},
		"os_name":             {Expr: "tupleElement(os_version, 1)"},
		"os_version":          {Expr: "tupleElement(os_version, 2)"},
		"device_name":         {Expr: "device_name"},
		"device_model":        {Expr: "device_model"},
		"device_manufacturer": {Expr: "device_manufacturer"},
		"locale":              {Expr: "device_locale"},
		"network_type":        {Expr: "network_type"},
		"network_generation":  {Expr: "network_generation"},
		"network_provider":    {Expr: "network_provider"},
		"country":             {Expr: "country_code"},
	})
}

// AppFiltersColumns maps shared public column names to SQL expressions on the
// app_filters rollup of the events table. Value suggestions use these columns.
var AppFiltersColumns = rollupColumns()

// SpanFiltersColumns maps shared public column names to SQL expressions on the
// span_filters rollup of the spans table. Value suggestions use these columns.
var SpanFiltersColumns = rollupColumns()
