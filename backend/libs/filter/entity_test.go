package filter

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"backend/libs/dynamicquery"

	"github.com/google/uuid"
	"github.com/leporo/sqlf"
)

var allEntities = []Entity{BuildsEntity, SpansEntity, BugReportsEntity, SessionsEntity, ErrorsEntity, JourneysEntity, FunnelsEntity, AlertsEntity, NetworkEntity, AppHealthEntity, MemoryEntity, ProfilesEntity, DashboardsEntity}

func sampleValues(t *testing.T, key Key, operator dynamicquery.Operator) []dynamicquery.Value {
	t.Helper()

	switch operator {
	case dynamicquery.OperatorIsSet, dynamicquery.OperatorIsNotSet:
		return nil
	}

	var text string
	switch key.ValueType {
	case dynamicquery.ValueTypeEnum:
		if len(key.EnumValues) == 0 {
			t.Fatalf("key %q holds a fixed set of values but declares none", key.Name)
		}
		text = key.EnumValues[0]
	case dynamicquery.ValueTypeUUID:
		text = uuid.New().String()
	case dynamicquery.ValueTypeInt32, dynamicquery.ValueTypeInt64, dynamicquery.ValueTypeUInt32, dynamicquery.ValueTypeFloat64:
		text = "1024"
	case dynamicquery.ValueTypeBool:
		text = "true"
	case dynamicquery.ValueTypeDatetime:
		text = time.Now().UTC().Format(time.RFC3339)
	default:
		text = "1.2.0"
	}

	if operator == dynamicquery.OperatorBetween {
		return []dynamicquery.Value{{Text: text}, {Text: text}}
	}
	return []dynamicquery.Value{{Text: text}}
}

func TestEntitiesFillEveryField(t *testing.T) {
	for _, entity := range allEntities {
		t.Run(entity.Name, func(t *testing.T) {
			if entity.Name == "" {
				t.Error("an entity with no name cannot be asked for by a request")
			}
			if entity.Columns == nil {
				t.Error("an entity with no Columns cannot write a filter")
			}
			if len(entity.Keys) > 0 && len(entity.ValueSources) == 0 {
				t.Error("an entity with no ValueSources cannot list what a fixed key can be set to")
			}
		})
	}
}

// A column set without a dialect writes no list syntax and runs no value
// query, so every set the package declares must name one.
func TestEveryColumnSetNamesADialect(t *testing.T) {
	sets := map[string]*dynamicquery.Columns{
		"SpanMetricsColumns":        SpanMetricsColumns,
		"SessionsAggregatedColumns": SessionsAggregatedColumns,
		"NetworkMetricsColumns":     NetworkMetricsColumns,
		"AppHealthEventsColumns":    AppHealthEventsColumns,
	}
	for _, entity := range allEntities {
		if entity.Columns != nil {
			sets[entity.Name] = entity.Columns
		}
		for _, source := range entity.ValueSources {
			sets[entity.Name+" values from "+source.Table] = source.Columns
		}
	}

	for name, columns := range sets {
		if columns.Dialect == 0 {
			t.Errorf("column set %s names no dialect", name)
		}
	}
}

func TestEveryKeyGroupIsInTheOrderTheFilterBarShows(t *testing.T) {
	for _, entity := range allEntities {
		t.Run(entity.Name, func(t *testing.T) {
			for _, key := range entity.Keys {
				if !slices.Contains(keyGroupOrder, key.KeyGroup) {
					t.Errorf("key %q belongs to group %q, which keyGroupOrder does not list", key.Name, key.KeyGroup)
				}
			}
		})
	}
}

func TestKeyNamesAreUniqueWithinAEntity(t *testing.T) {
	for _, entity := range allEntities {
		t.Run(entity.Name, func(t *testing.T) {
			seen := map[string]bool{}
			for _, key := range entity.Keys {
				if seen[key.Name] {
					t.Errorf("key %q is defined twice", key.Name)
				}
				seen[key.Name] = true
			}
		})
	}
}

func TestKeysFillEveryFieldThePickerDraws(t *testing.T) {
	for _, entity := range allEntities {
		t.Run(entity.Name, func(t *testing.T) {
			for i, key := range entity.Keys {
				if key.Name == "" {
					t.Errorf("the key at position %d has no name, so no filter can address it", i)
				}
				if key.Label == "" {
					t.Errorf("key %q has no label for the picker to draw", key.Name)
				}
				if key.Description == "" {
					t.Errorf("key %q has no description for the picker to draw", key.Name)
				}
				if len(key.Operators) == 0 {
					t.Errorf("key %q offers no operators, so it cannot be filtered on", key.Name)
				}
			}
		})
	}
}

func TestKeysOnlyOfferOperatorsTheirValueTypeAllows(t *testing.T) {
	for _, entity := range allEntities {
		t.Run(entity.Name, func(t *testing.T) {
			for _, key := range entity.Keys {
				allowed := dynamicquery.AllowedOperatorsFor(key.ValueType)
				for _, operator := range key.Operators {
					if !slices.Contains(allowed, operator) {
						t.Errorf("key %q offers %q, which a %q key may not", key.Name, operator, key.ValueType)
					}
				}
			}
		})
	}
}

func TestEnumValuesAndTheFullListModeGoTogether(t *testing.T) {
	for _, entity := range allEntities {
		t.Run(entity.Name, func(t *testing.T) {
			for _, key := range entity.Keys {
				if key.ValueSuggestionMode == dynamicquery.ValueSuggestionModeFullList && len(key.EnumValues) == 0 {
					t.Errorf("key %q lists its values in full but declares none", key.Name)
				}
				if len(key.EnumValues) > 0 && key.ValueSuggestionMode != dynamicquery.ValueSuggestionModeFullList {
					t.Errorf("key %q declares a fixed set of values but does not list them in full", key.Name)
				}
			}
		})
	}
}

func TestListKeyGroupsReturnsGroupsWithKeysInFilterBarOrder(t *testing.T) {
	for _, entity := range allEntities {
		t.Run(entity.Name, func(t *testing.T) {
			withKeys := map[KeyGroup]bool{}
			for _, key := range entity.Keys {
				withKeys[key.KeyGroup] = true
			}

			want := []KeyGroup{}
			for _, keyGroup := range keyGroupOrder {
				if withKeys[keyGroup] {
					want = append(want, keyGroup)
				}
			}

			if got := ListKeyGroups(entity.Keys); !slices.Equal(got, want) {
				t.Errorf("want %v, got %v", want, got)
			}
		})
	}
}

func TestEntitiesBindEveryOperatorTheyOffer(t *testing.T) {
	for _, entity := range allEntities {
		t.Run(entity.Name, func(t *testing.T) {
			for _, key := range entity.Keys {
				t.Run(key.Name, func(t *testing.T) {
					for _, operator := range key.Operators {
						condition := dynamicquery.Condition{
							KeyName:  key.Name,
							Operator: operator,
							Values:   sampleValues(t, key, operator),
						}

						stmt, err := entity.Columns.Bind(condition)
						if err != nil {
							t.Errorf("Operator %q: %v", operator, err)
							continue
						}
						if stmt.String() == "" {
							t.Errorf("Operator %q wrote no SQL", operator)
						}
						stmt.Close()
					}
				})
			}
		})
	}
}

func TestBindKeyRefusesAKeyTheEntityDoesNotHave(t *testing.T) {
	_, err := BuildsEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "device_cohort",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "beta"}},
	})

	if err == nil {
		t.Fatal("want a key the builds entity does not have refused")
	}
	if !strings.Contains(err.Error(), "device_cohort") {
		t.Errorf("want the key named, got %q", err)
	}
}

func TestBuildsEntityOffersEveryBuildKey(t *testing.T) {
	byName := IndexKeysByName(BuildsEntity.Keys)

	wanted := []string{"version_name", "version_code", "mapping_type", "patch_version", "patch_id"}
	for _, name := range wanted {
		if _, ok := byName[name]; !ok {
			t.Errorf("want a %q key on the builds entity", name)
		}
	}
}

func TestSpansEntityOffersEverySpanKey(t *testing.T) {
	byName := IndexKeysByName(SpansEntity.Keys)

	wanted := []string{
		"version_name", "version_code", "patch_version", "patch_id",
		"span_status",
		"os_name", "os_version",
		"device_model", "device_manufacturer", "device_name", "locale",
		"network_type", "network_generation", "network_provider",
		"country",
	}
	for _, name := range wanted {
		if _, ok := byName[name]; !ok {
			t.Errorf("want a %q key on the spans entity", name)
		}
	}
	if len(SpansEntity.Keys) != len(wanted) {
		t.Errorf("want %d spans keys, got %d", len(wanted), len(SpansEntity.Keys))
	}
}

func TestSpansBindKeyRefusesAKeyTheEntityDoesNotHave(t *testing.T) {
	_, err := SpansEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "mapping_type",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "proguard"}},
	})

	if err == nil {
		t.Fatal("want a key the spans entity does not have refused")
	}
	if !strings.Contains(err.Error(), "mapping_type") {
		t.Errorf("want the key named, got %q", err)
	}
}

func TestSpanStatusBindsTheColumnCodes(t *testing.T) {
	stmt, err := SpansEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "span_status",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "unset"}, {Text: "error"}},
	})
	if err != nil {
		t.Fatalf("bind span_status: %v", err)
	}
	defer stmt.Close()

	if got := stmt.String(); got != "status in ?" {
		t.Errorf("want the status column compared, got %q", got)
	}
	args := stmt.Args()
	if len(args) != 1 {
		t.Fatalf("want one bound argument, got %v", args)
	}
	if got, ok := args[0].([]int); !ok || !slices.Equal(got, []int{0, 2}) {
		t.Errorf("want the codes [0 2] bound, got %v", args[0])
	}

	if _, err := SpansEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "span_status",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "cancelled"}},
	}); err == nil {
		t.Error("want a status name the column does not store refused")
	}
}

func TestBugReportsEntityOffersEveryBugReportKey(t *testing.T) {
	byName := IndexKeysByName(BugReportsEntity.Keys)

	wanted := []string{
		"version_name", "version_code", "patch_version", "patch_id",
		"bug_report_status", "user_id", "bug_report_description", "session_id",
		"os_name", "os_version",
		"device_model", "device_manufacturer", "device_name", "locale",
		"network_type", "network_generation", "network_provider",
		"country",
	}
	for _, name := range wanted {
		if _, ok := byName[name]; !ok {
			t.Errorf("want a %q key on the bug reports entity", name)
		}
	}
	if len(BugReportsEntity.Keys) != len(wanted) {
		t.Errorf("want %d bug report keys, got %d", len(wanted), len(BugReportsEntity.Keys))
	}
}

func TestBugReportsBindKeyRefusesAKeyTheEntityDoesNotHave(t *testing.T) {
	_, err := BugReportsEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "span_status",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "error"}},
	})

	if err == nil {
		t.Fatal("want a key the bug reports entity does not have refused")
	}
	if !strings.Contains(err.Error(), "span_status") {
		t.Errorf("want the key named, got %q", err)
	}
}

func TestBugReportStatusBindsTheColumnCodes(t *testing.T) {
	stmt, err := BugReportsEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "bug_report_status",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "open"}, {Text: "closed"}},
	})
	if err != nil {
		t.Fatalf("bind bug_report_status: %v", err)
	}
	defer stmt.Close()

	if got := stmt.String(); got != "status in ?" {
		t.Errorf("want the status column compared, got %q", got)
	}
	args := stmt.Args()
	if len(args) != 1 {
		t.Fatalf("want one bound argument, got %v", args)
	}
	if got, ok := args[0].([]int); !ok || !slices.Equal(got, []int{0, 1}) {
		t.Errorf("want the codes [0 1] bound, got %v", args[0])
	}

	notIn, err := BugReportsEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "bug_report_status",
		Operator: dynamicquery.OperatorNotIn,
		Values:   []dynamicquery.Value{{Text: "closed"}},
	})
	if err != nil {
		t.Fatalf("bind bug_report_status not_in: %v", err)
	}
	defer notIn.Close()
	if got := notIn.String(); got != "status not in ?" {
		t.Errorf("want the status column excluded, got %q", got)
	}
	if got, ok := notIn.Args()[0].([]int); !ok || !slices.Equal(got, []int{1}) {
		t.Errorf("want the code [1] bound, got %v", notIn.Args()[0])
	}

	if _, err := BugReportsEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "bug_report_status",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "resolved"}},
	}); err == nil {
		t.Error("want a status name the column does not store refused")
	}
}

func TestJourneysEntityOffersEveryJourneyKey(t *testing.T) {
	byName := IndexKeysByName(JourneysEntity.Keys)

	wanted := []string{
		"version_name", "version_code", "patch_version", "patch_id",
		"os_name", "os_version", "device_model", "device_manufacturer", "device_name", "locale",
		"network_type", "network_generation", "network_provider", "country",
	}
	for _, name := range wanted {
		if _, ok := byName[name]; !ok {
			t.Errorf("want a %q key on the journeys entity", name)
		}
	}
	if len(JourneysEntity.Keys) != len(wanted) {
		t.Errorf("want %d journey keys, got %d", len(wanted), len(JourneysEntity.Keys))
	}
}

func TestJourneysBindKeyRefusesAKeyTheEntityDoesNotHave(t *testing.T) {
	_, err := JourneysEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "user_id",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "alice"}},
	})

	if err == nil {
		t.Fatal("want a key the journeys entity does not have refused")
	}
	if !strings.Contains(err.Error(), "user_id") {
		t.Errorf("want the key named, got %q", err)
	}
}

func TestFunnelsEntityOffersEveryFunnelKey(t *testing.T) {
	byName := IndexKeysByName(FunnelsEntity.Keys)

	wanted := []string{
		"version_name", "version_code", "patch_version", "patch_id",
		"os_name", "os_version", "device_model", "device_manufacturer", "device_name", "locale",
		"network_type", "network_generation", "network_provider", "country",
	}
	for _, name := range wanted {
		if _, ok := byName[name]; !ok {
			t.Errorf("want a %q key on the funnels entity", name)
		}
	}
	if len(FunnelsEntity.Keys) != len(wanted) {
		t.Errorf("want %d funnel keys, got %d", len(wanted), len(FunnelsEntity.Keys))
	}
}

func TestFunnelsBindKeyRefusesAKeyTheEntityDoesNotHave(t *testing.T) {
	_, err := FunnelsEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "user_id",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "user-1"}},
	})

	if err == nil {
		t.Fatal("want a key the funnels entity does not have refused")
	}
	if !strings.Contains(err.Error(), "user_id") {
		t.Errorf("want the key named, got %q", err)
	}
}

func TestAppHealthEntityOffersEveryAppHealthKey(t *testing.T) {
	byName := IndexKeysByName(AppHealthEntity.Keys)

	wanted := []string{"version_name", "version_code"}
	for _, name := range wanted {
		if _, ok := byName[name]; !ok {
			t.Errorf("want a %q key on the app health entity", name)
		}
	}
	if len(AppHealthEntity.Keys) != len(wanted) {
		t.Errorf("want %d app health keys, got %d", len(wanted), len(AppHealthEntity.Keys))
	}
}

func TestAppHealthBindKeyRefusesAKeyTheEntityDoesNotHave(t *testing.T) {
	_, err := AppHealthEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "os_name",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "android"}},
	})

	if err == nil {
		t.Fatal("want a key the app health entity does not have refused")
	}
	if !strings.Contains(err.Error(), "os_name") {
		t.Errorf("want the key named, got %q", err)
	}
}

func TestAppHealthEventsKeyBindingsReadTheEventsColumns(t *testing.T) {
	flt := &Filter{Entity: AppHealthEntity, FilterExpr: "version_name:in:1.2.0 AND version_code:in:120"}
	if err := flt.BuildExprTree(); err != nil {
		t.Fatalf("build: %v", err)
	}

	onMetrics, err := flt.Predicate(nil)
	if err != nil {
		t.Fatalf("predicate on the app metrics table: %v", err)
	}
	defer onMetrics.Close()
	if got := onMetrics.String(); got != "((tupleElement(app_version, 1) in ?) and (tupleElement(app_version, 2) in ?))" {
		t.Errorf("want the tuple columns compared, got %q", got)
	}

	onEvents, err := flt.Predicate(AppHealthEventsColumns)
	if err != nil {
		t.Fatalf("predicate on the events table: %v", err)
	}
	defer onEvents.Close()
	if got := onEvents.String(); got != "((`attribute.app_version` in ?) and (`attribute.app_build` in ?))" {
		t.Errorf("want the attribute columns compared, got %q", got)
	}
	if args := onEvents.Args(); len(args) != 2 || !slices.Equal(args[0].([]string), []string{"1.2.0"}) || !slices.Equal(args[1].([]string), []string{"120"}) {
		t.Errorf("want the version values bound, got %v", args)
	}
}

func TestNetworkEntityOffersEveryNetworkKey(t *testing.T) {
	byName := IndexKeysByName(NetworkEntity.Keys)

	wanted := []string{
		"version_name", "version_code", "patch_version", "patch_id",
		"http_method",
		"os_name", "os_version",
		"device_model", "device_manufacturer", "device_name", "locale",
		"network_type", "network_generation", "network_provider",
		"country",
	}
	for _, name := range wanted {
		if _, ok := byName[name]; !ok {
			t.Errorf("want a %q key on the network entity", name)
		}
	}
	if len(NetworkEntity.Keys) != len(wanted) {
		t.Errorf("want %d network keys, got %d", len(wanted), len(NetworkEntity.Keys))
	}
}

func TestNetworkBindKeyRefusesAKeyTheEntityDoesNotHave(t *testing.T) {
	_, err := NetworkEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "span_status",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "error"}},
	})

	if err == nil {
		t.Fatal("want a key the network entity does not have refused")
	}
	if !strings.Contains(err.Error(), "span_status") {
		t.Errorf("want the key named, got %q", err)
	}
}

func TestNetworkHttpMethodComparesLowercased(t *testing.T) {
	condition := dynamicquery.Condition{
		KeyName:  "http_method",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "get"}},
	}

	onEvents, err := NetworkEntity.Columns.Bind(condition)
	if err != nil {
		t.Fatalf("bind http_method: %v", err)
	}
	defer onEvents.Close()
	if got := onEvents.String(); got != "lower(method) in ?" {
		t.Errorf("want the method column lowercased, got %q", got)
	}

	onMetrics, err := NetworkMetricsColumns.Bind(condition)
	if err != nil {
		t.Fatalf("bind http_method on the rollup: %v", err)
	}
	defer onMetrics.Close()
	if got := onMetrics.String(); got != "hasAny(arrayMap(method -> lower(method), methods), ?)" {
		t.Errorf("want the method array lowercased, got %q", got)
	}
}

func TestNetworkMetricsKeyBindingsReadTheRollupArrays(t *testing.T) {
	flt := &Filter{Entity: NetworkEntity, FilterExpr: "version_name:in:1.2.0 AND country:in:US"}
	if err := flt.BuildExprTree(); err != nil {
		t.Fatalf("build: %v", err)
	}

	onEvents, err := flt.Predicate(nil)
	if err != nil {
		t.Fatalf("predicate on the events table: %v", err)
	}
	defer onEvents.Close()
	if got := onEvents.String(); got != "((tupleElement(`attribute.app_version`, 1) in ?) and (`inet.country_code` in ?))" {
		t.Errorf("want the event columns compared, got %q", got)
	}

	onMetrics, err := flt.Predicate(NetworkMetricsColumns)
	if err != nil {
		t.Fatalf("predicate on the rollup: %v", err)
	}
	defer onMetrics.Close()
	want := "((hasAny(arrayMap(version -> tupleElement(version, 1), app_versions), ?)) and (hasAny(`inet.country_code`, ?)))"
	if got := onMetrics.String(); got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	if args := onMetrics.Args(); len(args) != 2 || !slices.Equal(args[0].([]string), []string{"1.2.0"}) || !slices.Equal(args[1].([]string), []string{"US"}) {
		t.Errorf("want the condition values bound, got %v", args)
	}
}

func TestNetworkMetricsBindEveryOperatorTheKeysOffer(t *testing.T) {
	for _, key := range NetworkEntity.Keys {
		t.Run(key.Name, func(t *testing.T) {
			if _, bound := NetworkMetricsColumns.ByKey[key.Name]; !bound {
				t.Fatalf("key %q has no rollup binding", key.Name)
			}
			for _, operator := range key.Operators {
				stmt, err := NetworkMetricsColumns.Bind(dynamicquery.Condition{
					KeyName:  key.Name,
					Operator: operator,
					Values:   sampleValues(t, key, operator),
				})
				if err != nil {
					t.Errorf("Operator %q: %v", operator, err)
					continue
				}
				if stmt.String() == "" {
					t.Errorf("Operator %q wrote no SQL", operator)
				}
				stmt.Close()
			}
		})
	}
}

func TestSessionsEntityOffersEverySessionKey(t *testing.T) {
	byName := IndexKeysByName(SessionsEntity.Keys)

	wanted := []string{
		"version_name", "version_code", "patch_version", "patch_id",
		"session_events", "session_foreground_background", "session_duration_minutes", "device_total_memory", "session_custom_event", "session_log", "session_screen", "session_error_text",
		"session_id", "user_id",
		"os_name", "os_version",
		"device_model", "device_manufacturer", "device_name", "locale",
		"network_type", "network_generation", "network_provider",
		"country",
	}
	for _, name := range wanted {
		if _, ok := byName[name]; !ok {
			t.Errorf("want a %q key on the sessions entity", name)
		}
	}
	if len(SessionsEntity.Keys) != len(wanted) {
		t.Errorf("want %d sessions keys, got %d", len(wanted), len(SessionsEntity.Keys))
	}
}

func TestSessionsBindKeyRefusesAKeyTheEntityDoesNotHave(t *testing.T) {
	_, err := SessionsEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "span_status",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "error"}},
	})

	if err == nil {
		t.Fatal("want a key the sessions entity does not have refused")
	}
	if !strings.Contains(err.Error(), "span_status") {
		t.Errorf("want the key named, got %q", err)
	}
}

func TestSessionEventsBindPredicates(t *testing.T) {
	bind := func(t *testing.T, operator dynamicquery.Operator, names ...string) *sqlf.Stmt {
		t.Helper()
		values := make([]dynamicquery.Value, len(names))
		for i, name := range names {
			values[i] = dynamicquery.Value{Text: name}
		}
		stmt, err := SessionsEntity.Columns.Bind(dynamicquery.Condition{
			KeyName:  "session_events",
			Operator: operator,
			Values:   values,
		})
		if err != nil {
			t.Fatalf("bind events: %v", err)
		}
		return stmt
	}

	t.Run("one value", func(t *testing.T) {
		stmt := bind(t, dynamicquery.OperatorIn, "anr")
		defer stmt.Close()

		if got, want := stmt.String(), "(anr_count >= 1)"; got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
		if args := stmt.Args(); len(args) != 0 {
			t.Errorf("want no bound arguments, got %v", args)
		}
	})

	t.Run("many values", func(t *testing.T) {
		stmt := bind(t, dynamicquery.OperatorIn, "fatal_error", "anr")
		defer stmt.Close()

		if got, want := stmt.String(), "(fatal_exception_count >= 1 or anr_count >= 1)"; got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
	})

	t.Run("not in", func(t *testing.T) {
		stmt := bind(t, dynamicquery.OperatorNotIn, "bug_report")
		defer stmt.Close()

		if got, want := stmt.String(), "not (bug_report_count >= 1)"; got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
	})

	t.Run("user interaction is any gesture", func(t *testing.T) {
		stmt := bind(t, dynamicquery.OperatorIn, "user_interaction")
		defer stmt.Close()

		want := "((event_type_counts['gesture_click'] >= 1 or event_type_counts['gesture_long_click'] >= 1 or event_type_counts['gesture_scroll'] >= 1))"
		if got := stmt.String(); got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
	})

	t.Run("unknown value", func(t *testing.T) {
		_, err := SessionsEntity.Columns.Bind(dynamicquery.Condition{
			KeyName:  "session_events",
			Operator: dynamicquery.OperatorIn,
			Values:   []dynamicquery.Value{{Text: "screen_view"}},
		})
		if err == nil {
			t.Fatal("want an event kind the entity does not know refused")
		}
		if !strings.Contains(err.Error(), "screen_view") {
			t.Errorf("want the value named, got %q", err)
		}
	})

	t.Run("operator it does not offer", func(t *testing.T) {
		_, err := SessionsEntity.Columns.Bind(dynamicquery.Condition{
			KeyName:  "session_events",
			Operator: dynamicquery.OperatorContains,
			Values:   []dynamicquery.Value{{Text: "anr"}},
		})
		if err == nil {
			t.Fatal("want contains on events refused")
		}
	})
}

func TestSessionDurationMinutesBindsOverTheWholeSession(t *testing.T) {
	stmt, err := SessionsAggregatedColumns.Bind(dynamicquery.Condition{
		KeyName:  "session_duration_minutes",
		Operator: dynamicquery.OperatorGt,
		Values:   []dynamicquery.Value{{Text: "5"}},
	})
	if err != nil {
		t.Fatalf("bind duration: %v", err)
	}
	defer stmt.Close()

	want := "dateDiff('millisecond', min(first_event_timestamp), max(last_event_timestamp)) / 60000 > ?"
	if got := stmt.String(); got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	if args := stmt.Args(); len(args) != 1 || args[0] != int64(5) {
		t.Errorf("want the bound argument 5, got %v", args)
	}
}

func TestSessionLifecycleBindsPredicates(t *testing.T) {
	bind := func(t *testing.T, operator dynamicquery.Operator, names ...string) (*sqlf.Stmt, error) {
		t.Helper()
		values := make([]dynamicquery.Value, len(names))
		for i, name := range names {
			values[i] = dynamicquery.Value{Text: name}
		}
		return SessionsEntity.Columns.Bind(dynamicquery.Condition{
			KeyName:  "session_foreground_background",
			Operator: operator,
			Values:   values,
		})
	}

	foregroundSQL := "(foreground_count >= 1" +
		" or event_type_counts['gesture_click'] >= 1" +
		" or event_type_counts['gesture_long_click'] >= 1" +
		" or event_type_counts['gesture_scroll'] >= 1" +
		" or event_type_counts['lifecycle_activity'] >= 1" +
		" or event_type_counts['lifecycle_view_controller'] >= 1" +
		" or event_type_counts['screen_view'] >= 1)"

	t.Run("foreground is any indicator", func(t *testing.T) {
		stmt, err := bind(t, dynamicquery.OperatorIn, "foreground")
		if err != nil {
			t.Fatalf("bind lifecycle: %v", err)
		}
		defer stmt.Close()

		if got, want := stmt.String(), "("+foregroundSQL+")"; got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
		if args := stmt.Args(); len(args) != 0 {
			t.Errorf("want no bound arguments, got %v", args)
		}
	})

	t.Run("background is the background lifecycle count", func(t *testing.T) {
		stmt, err := bind(t, dynamicquery.OperatorIn, "background")
		if err != nil {
			t.Fatalf("bind lifecycle: %v", err)
		}
		defer stmt.Close()

		if got, want := stmt.String(), "(background_count >= 1)"; got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
	})

	t.Run("both values match either", func(t *testing.T) {
		stmt, err := bind(t, dynamicquery.OperatorIn, "foreground", "background")
		if err != nil {
			t.Fatalf("bind lifecycle: %v", err)
		}
		defer stmt.Close()

		if got, want := stmt.String(), "("+foregroundSQL+" or background_count >= 1)"; got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
	})

	t.Run("not in", func(t *testing.T) {
		stmt, err := bind(t, dynamicquery.OperatorNotIn, "foreground")
		if err != nil {
			t.Fatalf("bind lifecycle: %v", err)
		}
		defer stmt.Close()

		if got, want := stmt.String(), "not ("+foregroundSQL+")"; got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
	})

	t.Run("unknown value", func(t *testing.T) {
		_, err := bind(t, dynamicquery.OperatorIn, "hibernating")
		if err == nil {
			t.Fatal("want a lifecycle the entity does not know refused")
		}
		if !strings.Contains(err.Error(), "hibernating") {
			t.Errorf("want the value named, got %q", err)
		}
	})

	t.Run("operator it does not offer", func(t *testing.T) {
		if _, err := bind(t, dynamicquery.OperatorContains, "foreground"); err == nil {
			t.Fatal("want contains on lifecycle refused")
		}
	})
}

func TestSessionTextKeysReadTheSessionArrays(t *testing.T) {
	bind := func(t *testing.T, keyName string, operator dynamicquery.Operator, text string) (*sqlf.Stmt, error) {
		t.Helper()
		return SessionsEntity.Columns.Bind(dynamicquery.Condition{
			KeyName:  keyName,
			Operator: operator,
			Values:   []dynamicquery.Value{{Text: text}},
		})
	}

	screenArrays := "arrayConcat(unique_screen_view_names, unique_view_classnames," +
		" unique_subview_classnames, unique_view_controller_classnames)"

	errorTextArrays := "arrayConcat(" +
		"arrayFlatten(arrayMap(e -> [e.type, e.message, e.file_name, e.class_name, e.method_name], unique_fatal_exceptions)), " +
		"arrayFlatten(arrayMap(e -> [e.type, e.message, e.file_name, e.class_name, e.method_name], unique_unhandled_exceptions)), " +
		"arrayFlatten(arrayMap(e -> [e.type, e.message, e.file_name, e.class_name, e.method_name], unique_handled_exceptions)), " +
		"arrayFlatten(arrayMap(e -> [e.type, e.message, e.file_name, e.class_name, e.method_name], unique_anrs)), " +
		"arrayFlatten(arrayMap(error -> [JSONExtractString(error, 'code'), if(JSONType(error, 'num_code') = 'Null', '', JSONExtractRaw(error, 'num_code')), JSONExtractRaw(error, 'meta')], unique_errors)))"

	tests := []struct {
		keyName  string
		operator dynamicquery.Operator
		want     string
	}{
		{"session_custom_event", dynamicquery.OperatorIn, "hasAny(unique_custom_type_names, ?)"},
		{"session_custom_event", dynamicquery.OperatorContains, "arrayExists(value -> value ilike ?, unique_custom_type_names)"},
		{"session_log", dynamicquery.OperatorContains, "arrayExists(value -> value ilike ?, unique_logs)"},
		{"session_log", dynamicquery.OperatorNotContains, "not arrayExists(value -> value ilike ?, unique_logs)"},
		{"session_error_text", dynamicquery.OperatorContains, "arrayExists(value -> value ilike ?, " + errorTextArrays + ")"},
		{"session_error_text", dynamicquery.OperatorEndsWith, "arrayExists(value -> value ilike ?, " + errorTextArrays + ")"},
		{"session_screen", dynamicquery.OperatorIn, "hasAny(" + screenArrays + ", ?)"},
		{"session_screen", dynamicquery.OperatorStartsWith, "arrayExists(value -> value ilike ?, " + screenArrays + ")"},
	}

	for _, test := range tests {
		t.Run(test.keyName+" "+string(test.operator), func(t *testing.T) {
			stmt, err := bind(t, test.keyName, test.operator, "checkout")
			if err != nil {
				t.Fatalf("bind %s: %v", test.keyName, err)
			}
			defer stmt.Close()

			if got := stmt.String(); got != test.want {
				t.Errorf("\n got %s\nwant %s", got, test.want)
			}
		})
	}

	// The bindings answer every text operator, so an operator a key does not
	// offer is turned away when the filter is validated.
	for _, refused := range []string{
		"session_custom_event:ends_with:checkout",
		"session_log:in:checkout",
		"session_error_text:in:checkout",
		"screen:ends_with:checkout",
	} {
		t.Run("refuses "+refused, func(t *testing.T) {
			flt := &Filter{AppID: uuid.New(), Entity: SessionsEntity, Limit: 10, FilterExpr: refused}
			if err := flt.BuildExprTree(); err != nil {
				t.Fatalf("build: %v", err)
			}
			var invalid *dynamicquery.ValidationError
			if err := flt.Validate(); !errors.As(err, &invalid) {
				t.Errorf("want %q refused, got %v", refused, err)
			}
		})
	}
}

func TestSessionsAggregatedKeyBindingsReadThePerSessionTotals(t *testing.T) {
	gestureCounts := "sumMap(event_type_counts)['gesture_click'] >= 1" +
		" or sumMap(event_type_counts)['gesture_long_click'] >= 1" +
		" or sumMap(event_type_counts)['gesture_scroll'] >= 1"

	screenArrays := "arrayConcat(groupUniqArrayArray(unique_screen_view_names), groupUniqArrayArray(unique_view_classnames)," +
		" groupUniqArrayArray(unique_subview_classnames), groupUniqArrayArray(unique_view_controller_classnames))"

	errorTextArrays := "arrayConcat(" +
		"arrayFlatten(arrayMap(e -> [e.type, e.message, e.file_name, e.class_name, e.method_name], groupUniqArrayArray(unique_fatal_exceptions))), " +
		"arrayFlatten(arrayMap(e -> [e.type, e.message, e.file_name, e.class_name, e.method_name], groupUniqArrayArray(unique_unhandled_exceptions))), " +
		"arrayFlatten(arrayMap(e -> [e.type, e.message, e.file_name, e.class_name, e.method_name], groupUniqArrayArray(unique_handled_exceptions))), " +
		"arrayFlatten(arrayMap(e -> [e.type, e.message, e.file_name, e.class_name, e.method_name], groupUniqArrayArray(unique_anrs))), " +
		"arrayFlatten(arrayMap(error -> [JSONExtractString(error, 'code'), if(JSONType(error, 'num_code') = 'Null', '', JSONExtractRaw(error, 'num_code')), JSONExtractRaw(error, 'meta')], groupUniqArrayArray(unique_errors))))"

	tests := []struct {
		keyName  string
		operator dynamicquery.Operator
		values   []string
		want     string
	}{
		{"session_events", dynamicquery.OperatorIn, []string{"fatal_error"}, "(sum(fatal_exception_count) >= 1)"},
		{"session_events", dynamicquery.OperatorNotIn, []string{"anr"}, "not (sum(anr_count) >= 1)"},
		{"session_events", dynamicquery.OperatorIn, []string{"user_interaction"}, "((" + gestureCounts + "))"},
		{"session_events", dynamicquery.OperatorIn, []string{"recovered_app_hang"}, "(sum(app_hang_recovered_count) >= 1)"},
		{"session_events", dynamicquery.OperatorIn, []string{"killed_app_hang"}, "(sum(app_hang_killed_count) >= 1)"},
		{"session_events", dynamicquery.OperatorIn, []string{"recovered_app_hang", "killed_app_hang"},
			"(sum(app_hang_recovered_count) >= 1 or sum(app_hang_killed_count) >= 1)"},
		{"session_events", dynamicquery.OperatorNotIn, []string{"killed_app_hang"}, "not (sum(app_hang_killed_count) >= 1)"},
		{"session_foreground_background", dynamicquery.OperatorIn, []string{"foreground"}, "((sum(foreground_count) >= 1 or " + gestureCounts +
			" or sumMap(event_type_counts)['lifecycle_activity'] >= 1" +
			" or sumMap(event_type_counts)['lifecycle_view_controller'] >= 1" +
			" or sumMap(event_type_counts)['screen_view'] >= 1))"},
		{"session_foreground_background", dynamicquery.OperatorIn, []string{"background"}, "(sum(background_count) >= 1)"},
		{"user_id", dynamicquery.OperatorIn, []string{"alice"}, "hasAny(groupUniqArrayArray(user_ids), ?)"},
		{"patch_id", dynamicquery.OperatorIsNotSet, nil, "max(patch_id) = ?"},
		{"patch_version", dynamicquery.OperatorIn, []string{"1.2.0-patch.3"}, "max(patch_version) in ?"},
		{"session_log", dynamicquery.OperatorContains, []string{"boom"}, "arrayExists(value -> value ilike ?, groupUniqArrayArray(unique_logs))"},
		{"session_screen", dynamicquery.OperatorIn, []string{"Checkout"}, "hasAny(" + screenArrays + ", ?)"},
		{"session_error_text", dynamicquery.OperatorContains, []string{"boom"}, "arrayExists(value -> value ilike ?, " + errorTextArrays + ")"},
	}

	for _, test := range tests {
		t.Run(test.keyName+" "+string(test.operator), func(t *testing.T) {
			values := make([]dynamicquery.Value, len(test.values))
			for i, text := range test.values {
				values[i] = dynamicquery.Value{Text: text}
			}

			if _, bound := SessionsAggregatedColumns.ByKey[test.keyName]; !bound {
				t.Fatalf("key %q has no aggregated binding", test.keyName)
			}
			stmt, err := SessionsAggregatedColumns.Bind(dynamicquery.Condition{KeyName: test.keyName, Operator: test.operator, Values: values})
			if err != nil {
				t.Fatalf("bind %s: %v", test.keyName, err)
			}
			defer stmt.Close()

			if got := stmt.String(); got != test.want {
				t.Errorf("\n got %s\nwant %s", got, test.want)
			}
		})
	}
}

func TestErrorsEntityOffersEveryErrorKey(t *testing.T) {
	byName := IndexKeysByName(ErrorsEntity.Keys)

	wanted := []string{
		"error_type", "memory_error",
		"version_name", "version_code", "patch_version", "patch_id",
		"user_id",
		"os_name", "os_version",
		"device_model", "device_manufacturer", "device_name", "locale",
		"network_type", "network_generation", "network_provider",
		"country",
	}
	for _, name := range wanted {
		if _, ok := byName[name]; !ok {
			t.Errorf("want a %q key on the errors entity", name)
		}
	}
	if len(ErrorsEntity.Keys) != len(wanted) {
		t.Errorf("want %d errors keys, got %d", len(wanted), len(ErrorsEntity.Keys))
	}

	if ErrorsEntity.Keys[0].Name != "error_type" {
		t.Errorf("want the error type key first, got %q", ErrorsEntity.Keys[0].Name)
	}
	if groups := ListKeyGroups(ErrorsEntity.Keys); len(groups) == 0 || groups[0] != KeyGroupError {
		t.Errorf("want the error group listed first, got %v", groups)
	}
}

func TestErrorGroupEventsEntityOffersEveryErrorKeyButTheGroupKeys(t *testing.T) {
	entity, err := FindByName("error_group_events")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"error_type", "memory_error"} {
		if _, ok := IndexKeysByName(entity.Keys)[name]; ok {
			t.Errorf("want no %s key on the error events entity", name)
		}
	}
	last := len(entity.Keys) - 1
	if entity.Keys[last].Name != "app_hang_state" {
		t.Fatalf("want the app hang state key last, got %q", entity.Keys[last].Name)
	}
	if want := len(ErrorsEntity.Keys) - 1; len(entity.Keys) != want {
		t.Errorf("want %d error event keys, got %d", want, len(entity.Keys))
	}
	for i, key := range entity.Keys[:last] {
		if ErrorsEntity.Keys[i+2].Name != key.Name {
			t.Errorf("want key %d to be %q, got %q", i, ErrorsEntity.Keys[i+2].Name, key.Name)
		}
	}
	if groups := ListKeyGroups(entity.Keys); len(groups) == 0 || groups[len(groups)-1] != KeyGroupAppHang {
		t.Errorf("want the app hang group listed last, got %v", groups)
	}
}

func TestErrorsEntityHasNoAppHangStateKey(t *testing.T) {
	if _, ok := IndexKeysByName(ErrorsEntity.Keys)["app_hang_state"]; ok {
		t.Error("want no app_hang_state key on the errors entity")
	}
}

func TestAppHangStateBindsPredicates(t *testing.T) {
	bind := func(t *testing.T, operator dynamicquery.Operator, names ...string) (*sqlf.Stmt, error) {
		t.Helper()
		values := make([]dynamicquery.Value, len(names))
		for i, name := range names {
			values[i] = dynamicquery.Value{Text: name}
		}
		return ErrorGroupEventsEntity.Columns.Bind(dynamicquery.Condition{
			KeyName:  "app_hang_state",
			Operator: operator,
			Values:   values,
		})
	}

	const (
		killedSQL    = "(type = 'app_hang' and `app_hang.state` = 'killed')"
		recoveredSQL = "(type = 'app_hang' and `app_hang.state` = 'recovered')"
	)

	tests := []struct {
		name     string
		operator dynamicquery.Operator
		values   []string
		want     string
	}{
		{"killed", dynamicquery.OperatorIn, []string{AppHangStateKilled}, "(" + killedSQL + ")"},
		{"recovered", dynamicquery.OperatorIn, []string{AppHangStateRecovered}, "(" + recoveredSQL + ")"},
		{"both states match either", dynamicquery.OperatorIn, []string{AppHangStateKilled, AppHangStateRecovered}, "(" + killedSQL + " or " + recoveredSQL + ")"},
		{"not in", dynamicquery.OperatorNotIn, []string{AppHangStateKilled}, "not (" + killedSQL + ")"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stmt, err := bind(t, test.operator, test.values...)
			if err != nil {
				t.Fatalf("bind app hang state: %v", err)
			}
			defer stmt.Close()

			if got := stmt.String(); got != test.want {
				t.Errorf("\n got %s\nwant %s", got, test.want)
			}
			if args := stmt.Args(); len(args) != 0 {
				t.Errorf("want no bound arguments, got %v", args)
			}
		})
	}

	t.Run("unknown value", func(t *testing.T) {
		_, err := bind(t, dynamicquery.OperatorIn, "Frozen")
		if err == nil {
			t.Fatal("want an app hang state the entity does not know refused")
		}
		if !strings.Contains(err.Error(), "Frozen") {
			t.Errorf("want the value named, got %q", err)
		}
	})
}

func TestErrorsBindKeyRefusesAKeyTheEntityDoesNotHave(t *testing.T) {
	_, err := ErrorsEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "session_events",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "anr"}},
	})

	if err == nil {
		t.Fatal("want a key the errors entity does not have refused")
	}
	if !strings.Contains(err.Error(), "session_events") {
		t.Errorf("want the key named, got %q", err)
	}
}

func TestErrorTypeBindsPredicates(t *testing.T) {
	bind := func(t *testing.T, operator dynamicquery.Operator, names ...string) (*sqlf.Stmt, error) {
		t.Helper()
		values := make([]dynamicquery.Value, len(names))
		for i, name := range names {
			values[i] = dynamicquery.Value{Text: name}
		}
		return ErrorsEntity.Columns.Bind(dynamicquery.Condition{
			KeyName:  "error_type",
			Operator: operator,
			Values:   values,
		})
	}

	const (
		crashSQL     = "(type = 'exception' and (`exception.severity` = 'fatal' or (`exception.severity` = '' and `exception.handled` = false)))"
		anrSQL       = "(type = 'anr')"
		handledSQL   = "(type = 'exception' and (`exception.severity` = 'handled' or (`exception.severity` = '' and `exception.handled` = true)))"
		unhandledSQL = "(type = 'exception' and `exception.severity` = 'unhandled')"
		appHangSQL   = "(type = 'app_hang')"
	)

	tests := []struct {
		name     string
		operator dynamicquery.Operator
		values   []string
		want     string
	}{
		{"a crash", dynamicquery.OperatorIn, []string{ErrorTypeCrash}, "(" + crashSQL + ")"},
		{"an anr", dynamicquery.OperatorIn, []string{ErrorTypeANR}, "(" + anrSQL + ")"},
		{"a handled error", dynamicquery.OperatorIn, []string{ErrorTypeHandledError}, "(" + handledSQL + ")"},
		{"an unhandled error", dynamicquery.OperatorIn, []string{ErrorTypeUnhandledError}, "(" + unhandledSQL + ")"},
		{"an app hang", dynamicquery.OperatorIn, []string{ErrorTypeAppHang}, "(" + appHangSQL + ")"},
		{"many values match either", dynamicquery.OperatorIn, []string{ErrorTypeCrash, ErrorTypeANR}, "(" + crashSQL + " or " + anrSQL + ")"},
		{"not in", dynamicquery.OperatorNotIn, []string{ErrorTypeANR}, "not (" + anrSQL + ")"},
		{"not in many", dynamicquery.OperatorNotIn, []string{ErrorTypeHandledError, ErrorTypeUnhandledError}, "not (" + handledSQL + " or " + unhandledSQL + ")"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stmt, err := bind(t, test.operator, test.values...)
			if err != nil {
				t.Fatalf("bind error type: %v", err)
			}
			defer stmt.Close()

			if got := stmt.String(); got != test.want {
				t.Errorf("\n got %s\nwant %s", got, test.want)
			}
			if args := stmt.Args(); len(args) != 0 {
				t.Errorf("want no bound arguments, got %v", args)
			}
		})
	}

	t.Run("unknown value", func(t *testing.T) {
		_, err := bind(t, dynamicquery.OperatorIn, "Kernel Panic")
		if err == nil {
			t.Fatal("want an error kind the entity does not know refused")
		}
		if !strings.Contains(err.Error(), "Kernel Panic") {
			t.Errorf("want the value named, got %q", err)
		}
	})

	t.Run("operator it does not offer", func(t *testing.T) {
		if _, err := bind(t, dynamicquery.OperatorContains, ErrorTypeCrash); err == nil {
			t.Fatal("want contains on the error type refused")
		}
	})
}

func TestErrorsBindKeysToEventColumns(t *testing.T) {
	patch := uuid.New()

	tests := []struct {
		keyName  string
		operator dynamicquery.Operator
		values   []string
		want     string
	}{
		{"version_name", dynamicquery.OperatorIn, []string{"1.2.0"}, "`attribute.app_version` in ?"},
		{"version_code", dynamicquery.OperatorNotIn, []string{"120"}, "`attribute.app_build` not in ?"},
		{"patch_version", dynamicquery.OperatorContains, []string{"patch"}, "`attribute.patch_version` ilike ?"},
		{"patch_id", dynamicquery.OperatorIn, []string{patch.String()}, "`attribute.patch_id` in ?"},
		{"patch_id", dynamicquery.OperatorIsSet, nil, "`attribute.patch_id` <> ?"},
		{"patch_id", dynamicquery.OperatorIsNotSet, nil, "`attribute.patch_id` = ?"},
		{"user_id", dynamicquery.OperatorIn, []string{"alice"}, "`attribute.user_id` in ?"},
		{"os_name", dynamicquery.OperatorIn, []string{"android"}, "`attribute.os_name` in ?"},
		{"os_version", dynamicquery.OperatorStartsWith, []string{"14"}, "`attribute.os_version` ilike ?"},
		{"device_name", dynamicquery.OperatorIn, []string{"pixel"}, "`attribute.device_name` in ?"},
		{"device_manufacturer", dynamicquery.OperatorIn, []string{"TestCo"}, "`attribute.device_manufacturer` in ?"},
		{"locale", dynamicquery.OperatorIn, []string{"en-US"}, "`attribute.device_locale` in ?"},
		{"network_type", dynamicquery.OperatorIn, []string{"wifi"}, "`attribute.network_type` in ?"},
		{"network_generation", dynamicquery.OperatorIn, []string{"4g"}, "`attribute.network_generation` in ?"},
		{"network_provider", dynamicquery.OperatorIn, []string{"carrier"}, "`attribute.network_provider` in ?"},
		{"country", dynamicquery.OperatorNotIn, []string{"US"}, "`inet.country_code` not in ?"},
	}

	for _, test := range tests {
		t.Run(test.keyName+" "+string(test.operator), func(t *testing.T) {
			values := make([]dynamicquery.Value, len(test.values))
			for i, text := range test.values {
				values[i] = dynamicquery.Value{Text: text}
			}
			stmt, err := ErrorsEntity.Columns.Bind(dynamicquery.Condition{
				KeyName:  test.keyName,
				Operator: test.operator,
				Values:   values,
			})
			if err != nil {
				t.Fatalf("bind %s: %v", test.keyName, err)
			}
			defer stmt.Close()

			if got := stmt.String(); got != test.want {
				t.Errorf("\n got %s\nwant %s", got, test.want)
			}
		})
	}

	t.Run("a patch id that is not a uuid", func(t *testing.T) {
		if _, err := ErrorsEntity.Columns.Bind(dynamicquery.Condition{
			KeyName:  "patch_id",
			Operator: dynamicquery.OperatorIn,
			Values:   []dynamicquery.Value{{Text: "not-a-uuid"}},
		}); err == nil {
			t.Fatal("want a patch id that is not a uuid refused")
		}
	})
}

func TestAlertsEntityCannotBeFiltered(t *testing.T) {
	if len(AlertsEntity.Keys) != 0 {
		t.Errorf("want no keys on the alerts entity, got %d", len(AlertsEntity.Keys))
	}

	flt := &Filter{
		AppID:      uuid.New(),
		Entity:     AlertsEntity,
		Limit:      10,
		FilterExpr: "version_name:in:1.2.0",
	}
	if err := flt.BuildExprTree(); err != nil {
		t.Fatalf("build: %v", err)
	}

	err := flt.Validate()
	var invalid *dynamicquery.ValidationError
	if !errors.As(err, &invalid) {
		t.Fatalf("want a filter on the alerts entity refused, got %v", err)
	}
	if len(invalid.Issues) != 1 || !strings.Contains(invalid.Issues[0].Message, "version_name") {
		t.Errorf("want the unknown key named, got %v", invalid.Issues)
	}

	if _, err := AlertsEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "version_name",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "1.2.0"}},
	}); !errors.Is(err, dynamicquery.ErrKeyNotSupported) {
		t.Errorf("want ErrKeyNotSupported, got %v", err)
	}
}

func TestFindByName(t *testing.T) {
	for _, entity := range allEntities {
		found, err := FindByName(entity.Name)
		if err != nil {
			t.Fatalf("find %q: %v", entity.Name, err)
		}
		if found.Name != entity.Name {
			t.Errorf("want %q, got %q", entity.Name, found.Name)
		}
	}

	if _, err := FindByName("nowhere"); err == nil {
		t.Error("want an unknown entity name refused")
	}
}

func TestDeviceTotalMemoryBindsRanges(t *testing.T) {
	stmt, err := SessionsEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "device_total_memory",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "17-32gb"}},
	})
	if err != nil {
		t.Fatalf("bind device memory: %v", err)
	}
	defer stmt.Close()

	want := "(ceil(device_total_memory / 1048576) between 17 and 32)"
	if got := stmt.String(); got != want {
		t.Errorf("want %s, got %s", want, got)
	}
}

func TestDeviceTotalMemoryUnderFourGBExcludesMissingValues(t *testing.T) {
	stmt, err := SessionsEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "device_total_memory",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "0-4gb"}},
	})
	if err != nil {
		t.Fatalf("bind device memory: %v", err)
	}
	defer stmt.Close()

	want := "(ceil(device_total_memory / 1048576) between 1 and 4)"
	if got := stmt.String(); got != want {
		t.Errorf("want %s, got %s", want, got)
	}
}

func TestDeviceTotalMemoryUnknownMatchesMissingValues(t *testing.T) {
	stmt, err := SessionsEntity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "device_total_memory",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "unknown"}},
	})
	if err != nil {
		t.Fatalf("bind device memory: %v", err)
	}
	defer stmt.Close()

	want := "(device_total_memory = 0)"
	if got := stmt.String(); got != want {
		t.Errorf("want %s, got %s", want, got)
	}
}

func TestDeviceTotalMemoryValuesUseReadableNames(t *testing.T) {
	valueList, err := DevicesEntity.SuggestValues(context.Background(), nil, nil, uuid.New(), uuid.New(), deviceTotalMemory.Field, dynamicquery.ValueRequest{})
	if err != nil {
		t.Fatalf("suggest values: %v", err)
	}
	values := valueList.Values
	if len(values) != len(deviceTotalMemory.EnumValues) {
		t.Fatalf("want all memory values, got %d", len(values))
	}
	if values[0].Text != "0-4gb" || values[len(values)-1].Text != "unknown" {
		t.Errorf("unexpected display values: first=%q last=%q", values[0].Text, values[len(values)-1].Text)
	}
}
