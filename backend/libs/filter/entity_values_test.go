//go:build integration

package filter

import (
	"context"
	"log"
	"os"
	"slices"
	"testing"
	"time"

	"backend/libs/dynamicquery"
	"backend/testinfra"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	pgPool *pgxpool.Pool
	chConn driver.Conn
	th     *testinfra.TestHelper
)

func TestMain(m *testing.M) {
	ctx := context.Background()

	stack := testinfra.Start(ctx, testinfra.Services{Postgres: true, ClickHouse: true})
	pgPool = stack.PgPool
	chConn = stack.ChConn
	th = testinfra.NewTestHelper(stack.PgPool, stack.ChConn, nil)

	code := m.Run()
	stack.Cleanup()
	os.Exit(code)
}

func seedBuilds(ctx context.Context, t *testing.T) (teamID, appID, otherAppID uuid.UUID, patchOne, patchTwo uuid.UUID) {
	t.Helper()

	teamID = uuid.New()
	appID = uuid.New()
	otherAppID = uuid.New()
	patchOne = uuid.New()
	patchTwo = uuid.New()

	th.SeedTeam(ctx, t, teamID.String(), "filter values team")
	th.SeedApp(ctx, t, appID.String(), teamID.String(), "filter values app", 90)
	th.SeedApp(ctx, t, otherAppID.String(), teamID.String(), "another app", 90)

	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond)
	noPatch := uuid.Nil.String()

	// Regular builds have version columns filled and no patch.
	th.SeedBuildMappingRow(ctx, t, uuid.NewString(), appID.String(), "1.1.0", "1100", "proguard", "k1", noPatch, "", base)
	th.SeedBuildMappingRow(ctx, t, uuid.NewString(), appID.String(), "1.2.0", "1200", "proguard", "k2", noPatch, "", base.Add(10*time.Minute))
	th.SeedBuildMappingRow(ctx, t, uuid.NewString(), appID.String(), "1.2.0", "1200", "dsym", "k3", noPatch, "", base.Add(20*time.Minute))

	// OTA patches have patch columns filled and no version. One named its
	// patch version, one did not.
	th.SeedBuildMappingRow(ctx, t, uuid.NewString(), appID.String(), "", "", "jsbundle", "k4", patchOne.String(), "1.2.0-patch.3", base.Add(30*time.Minute))
	th.SeedBuildMappingRow(ctx, t, uuid.NewString(), appID.String(), "", "", "jsbundle", "k5", patchTwo.String(), "", base.Add(40*time.Minute))

	// Another app's build, which must stay out of this app's lists.
	th.SeedBuildMappingRow(ctx, t, uuid.NewString(), otherAppID.String(), "9.9.9", "9999", "proguard", "k6", noPatch, "", base)

	return teamID, appID, otherAppID, patchOne, patchTwo
}

func TestBuildsValues(t *testing.T) {
	ctx := context.Background()
	teamID, appID, otherAppID, patchOne, patchTwo := seedBuilds(ctx, t)

	byName := IndexKeysByName(BuildsEntity.Keys)

	list := func(t *testing.T, keyName string, valueRequest dynamicquery.ValueRequest) ([]dynamicquery.Value, bool) {
		t.Helper()
		valueList, err := BuildsEntity.SuggestValues(ctx, pgPool, nil, teamID, appID, byName[keyName].Field, valueRequest)
		if err != nil {
			t.Fatalf("fetch values: %v", err)
		}
		return valueList.Values, valueList.Truncated
	}

	texts := func(values []dynamicquery.Value) []string {
		out := make([]string, len(values))
		for i, value := range values {
			out[i] = value.Text
		}
		return out
	}

	t.Run("versions come back newest upload first", func(t *testing.T) {
		values, truncated := list(t, "version_name", dynamicquery.ValueRequest{})
		if truncated {
			t.Error("want the whole list for five rows")
		}
		got := texts(values)
		if len(got) != 2 || got[0] != "1.2.0" || got[1] != "1.1.0" {
			t.Errorf("want [1.2.0 1.1.0], got %v", got)
		}
	})

	t.Run("a patch upload contributes no version", func(t *testing.T) {
		values, _ := list(t, "version_code", dynamicquery.ValueRequest{})
		for _, value := range texts(values) {
			if value == "" {
				t.Error("want empty version columns left out of the list")
			}
		}
	})

	t.Run("another app's builds stay out", func(t *testing.T) {
		values, _ := list(t, "version_name", dynamicquery.ValueRequest{})
		for _, value := range texts(values) {
			if value == "9.9.9" {
				t.Error("want another app's version out of this app's list")
			}
		}

		otherApp, err := BuildsEntity.SuggestValues(ctx, pgPool, nil, teamID, otherAppID, byName["version_name"].Field, dynamicquery.ValueRequest{})
		if err != nil {
			t.Fatalf("fetch values: %v", err)
		}
		if got := texts(otherApp.Values); len(got) != 1 || got[0] != "9.9.9" {
			t.Errorf("want the other app to see only its own build, got %v", got)
		}
	})

	t.Run("typing narrows the list", func(t *testing.T) {
		values, _ := list(t, "version_name", dynamicquery.ValueRequest{Search: "1.2"})
		if got := texts(values); len(got) != 1 || got[0] != "1.2.0" {
			t.Errorf("want only 1.2.0, got %v", got)
		}
	})

	t.Run("a search matching nothing", func(t *testing.T) {
		values, _ := list(t, "version_name", dynamicquery.ValueRequest{Search: "7.0"})
		if len(values) != 0 {
			t.Errorf("want no values, got %v", texts(values))
		}
	})

	t.Run("a wildcard is searched for rather than obeyed", func(t *testing.T) {
		values, _ := list(t, "version_name", dynamicquery.ValueRequest{Search: "%"})
		if len(values) != 0 {
			t.Errorf("want a literal percent sign to match nothing, got %v", texts(values))
		}
	})

	t.Run("a limit reports that more matched", func(t *testing.T) {
		values, truncated := list(t, "version_name", dynamicquery.ValueRequest{Limit: 1})
		if len(values) != 1 {
			t.Errorf("want one value, got %v", texts(values))
		}
		if !truncated {
			t.Error("want the picker told the list is partial")
		}
	})

	t.Run("patch ids leave out regular builds", func(t *testing.T) {
		values, _ := list(t, "patch_id", dynamicquery.ValueRequest{})

		got := texts(values)
		if len(got) != 2 {
			t.Fatalf("want the two patches, got %v", got)
		}
		if got[0] != patchTwo.String() || got[1] != patchOne.String() {
			t.Errorf("want the newest patch first, got %v", got)
		}
		for _, value := range got {
			if value == uuid.Nil.String() {
				t.Error("want the nil patch id of regular builds left out")
			}
		}
	})

	t.Run("patch versions leave out the patch that named none", func(t *testing.T) {
		values, _ := list(t, "patch_version", dynamicquery.ValueRequest{})
		if got := texts(values); len(got) != 1 || got[0] != "1.2.0-patch.3" {
			t.Errorf("want only the named patch version, got %v", got)
		}
	})

	t.Run("mapping types are the platform's fixed set", func(t *testing.T) {
		values, truncated := list(t, "mapping_type", dynamicquery.ValueRequest{})
		if truncated {
			t.Error("want a fixed list reported whole")
		}
		if got := texts(values); len(got) != 4 {
			t.Errorf("want the four mapping types, got %v", got)
		}

		narrowed, _ := list(t, "mapping_type", dynamicquery.ValueRequest{Search: "gu"})
		if got := texts(narrowed); len(got) != 1 || got[0] != "proguard" {
			t.Errorf("want proguard, got %v", got)
		}
	})

	t.Run("an app with no builds has no values", func(t *testing.T) {
		emptyApp, err := BuildsEntity.SuggestValues(ctx, pgPool, nil, teamID, uuid.New(), byName["version_name"].Field, dynamicquery.ValueRequest{})
		if err != nil {
			t.Fatalf("fetch values: %v", err)
		}
		if len(emptyApp.Values) != 0 {
			t.Errorf("want no values, got %v", texts(emptyApp.Values))
		}
	})
}

func seedSpans(ctx context.Context, t *testing.T) (teamID, appID, otherAppID uuid.UUID, patchOne, patchTwo uuid.UUID) {
	t.Helper()

	teamID = uuid.New()
	appID = uuid.New()
	otherAppID = uuid.New()
	patchOne = uuid.New()
	patchTwo = uuid.New()

	th.SeedTeam(ctx, t, teamID.String(), "span values team")
	th.SeedApp(ctx, t, appID.String(), teamID.String(), "span values app", 90)
	th.SeedApp(ctx, t, otherAppID.String(), teamID.String(), "another span app", 90)

	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond)

	// The span_filters rollup keeps only spans carrying every attribute, so the
	// fixtures include all of them. Two spans ran OTA patches; only one has a
	// patch version.
	th.SeedSpanRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.SpanRow{
		StartTime:          base,
		OSName:             "Android",
		OSVersion:          "14",
		CountryCode:        "US",
		NetworkProvider:    "T-Mobile",
		NetworkType:        "cellular",
		NetworkGeneration:  "5g",
		DeviceLocale:       "en-US",
		DeviceManufacturer: "Google",
		DeviceName:         "pixel 4a",
		DeviceModel:        "Pixel 4a",
		PatchID:            patchOne,
		PatchVersion:       "1.2.0-patch.3",
	})
	th.SeedSpanRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.SpanRow{
		StartTime:          base.Add(10 * time.Minute),
		OSName:             "iOS",
		OSVersion:          "17.4",
		CountryCode:        "US",
		NetworkProvider:    "Verizon",
		NetworkType:        "wifi",
		NetworkGeneration:  "5g",
		DeviceLocale:       "en-US",
		DeviceManufacturer: "Apple",
		DeviceName:         "iPhone 15",
		PatchID:            patchTwo,
	})
	// A fully attributed span not running any patch.
	th.SeedSpanRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.SpanRow{
		StartTime:          base.Add(15 * time.Minute),
		OSName:             "Android",
		OSVersion:          "14",
		CountryCode:        "US",
		NetworkProvider:    "T-Mobile",
		NetworkType:        "cellular",
		NetworkGeneration:  "5g",
		DeviceLocale:       "en-US",
		DeviceManufacturer: "Google",
		DeviceName:         "pixel 4a",
	})
	// A span whose SDK reported no device or country attributes.
	th.SeedSpanRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.SpanRow{
		StartTime: base.Add(20 * time.Minute),
	})

	// Another app's span, which must stay out of this app's lists.
	th.SeedSpanRows(ctx, t, teamID.String(), otherAppID.String(), 1, testinfra.SpanRow{
		StartTime:          base,
		OSName:             "Android",
		OSVersion:          "14",
		CountryCode:        "US",
		NetworkProvider:    "T-Mobile",
		NetworkType:        "cellular",
		NetworkGeneration:  "5g",
		DeviceLocale:       "en-US",
		DeviceManufacturer: "Samsung",
		DeviceName:         "galaxy s24",
	})

	return teamID, appID, otherAppID, patchOne, patchTwo
}

func TestSpansValues(t *testing.T) {
	ctx := context.Background()
	teamID, appID, otherAppID, patchOne, patchTwo := seedSpans(ctx, t)

	byName := IndexKeysByName(SpansEntity.Keys)

	list := func(t *testing.T, keyName string, valueRequest dynamicquery.ValueRequest) ([]dynamicquery.Value, bool) {
		t.Helper()
		valueList, err := SpansEntity.SuggestValues(ctx, pgPool, chConn, teamID, appID, byName[keyName].Field, valueRequest)
		if err != nil {
			t.Fatalf("fetch values: %v", err)
		}
		return valueList.Values, valueList.Truncated
	}

	texts := func(values []dynamicquery.Value) []string {
		out := make([]string, len(values))
		for i, value := range values {
			out[i] = value.Text
		}
		return out
	}

	t.Run("device names order by month seen, then by name", func(t *testing.T) {
		// Both devices appear in the same month, so the alphabetical
		// tiebreak orders them.
		values, truncated := list(t, "device_name", dynamicquery.ValueRequest{})
		if truncated {
			t.Error("want the whole list for two device names")
		}
		got := texts(values)
		if len(got) != 2 || got[0] != "iPhone 15" || got[1] != "pixel 4a" {
			t.Errorf("want [iPhone 15, pixel 4a], got %v", got)
		}
	})

	t.Run("device models leave out spans without a model", func(t *testing.T) {
		values, _ := list(t, "device_model", dynamicquery.ValueRequest{})
		if got := texts(values); len(got) != 1 || got[0] != "Pixel 4a" {
			t.Errorf("want [Pixel 4a], got %v", got)
		}
	})

	t.Run("os names are read from the version tuple", func(t *testing.T) {
		values, _ := list(t, "os_name", dynamicquery.ValueRequest{})
		got := texts(values)
		if len(got) != 2 {
			t.Errorf("want [Android iOS] in some order, got %v", got)
		}
	})

	t.Run("a span without an attribute contributes no value", func(t *testing.T) {
		values, _ := list(t, "country", dynamicquery.ValueRequest{})
		if got := texts(values); len(got) != 1 || got[0] != "US" {
			t.Errorf("want only US, got %v", got)
		}
	})

	t.Run("another app's spans stay out", func(t *testing.T) {
		values, _ := list(t, "device_name", dynamicquery.ValueRequest{})
		for _, value := range texts(values) {
			if value == "galaxy s24" {
				t.Error("want another app's device out of this app's list")
			}
		}

		otherApp, err := SpansEntity.SuggestValues(ctx, pgPool, chConn, teamID, otherAppID, byName["device_name"].Field, dynamicquery.ValueRequest{})
		if err != nil {
			t.Fatalf("fetch values: %v", err)
		}
		if got := texts(otherApp.Values); len(got) != 1 || got[0] != "galaxy s24" {
			t.Errorf("want the other app to see only its own device, got %v", got)
		}
	})

	t.Run("typing narrows the list without regard to case", func(t *testing.T) {
		values, _ := list(t, "device_name", dynamicquery.ValueRequest{Search: "PIX"})
		if got := texts(values); len(got) != 1 || got[0] != "pixel 4a" {
			t.Errorf("want only pixel 4a, got %v", got)
		}
	})

	t.Run("a percent sign is matched as literal text", func(t *testing.T) {
		values, _ := list(t, "device_name", dynamicquery.ValueRequest{Search: "%"})
		if len(values) != 0 {
			t.Errorf("want a literal percent sign to match nothing, got %v", texts(values))
		}
	})

	t.Run("a limit reports that more matched", func(t *testing.T) {
		values, truncated := list(t, "device_name", dynamicquery.ValueRequest{Limit: 1})
		if len(values) != 1 {
			t.Errorf("want one value, got %v", texts(values))
		}
		if !truncated {
			t.Error("want the picker told the list is partial")
		}
	})

	t.Run("span statuses are the fixed set", func(t *testing.T) {
		values, truncated := list(t, "span_status", dynamicquery.ValueRequest{})
		if truncated {
			t.Error("want a fixed list reported whole")
		}
		if got := texts(values); len(got) != 3 || got[0] != "unset" || got[1] != "ok" || got[2] != "error" {
			t.Errorf("want [unset ok error], got %v", got)
		}

		narrowed, _ := list(t, "span_status", dynamicquery.ValueRequest{Search: "err"})
		if got := texts(narrowed); len(got) != 1 || got[0] != "error" {
			t.Errorf("want error, got %v", got)
		}
	})

	t.Run("patch ids leave out spans without a patch", func(t *testing.T) {
		values, _ := list(t, "patch_id", dynamicquery.ValueRequest{})

		got := texts(values)
		if len(got) != 2 {
			t.Fatalf("want the two patches, got %v", got)
		}
		// Both patches appear in the same month, so the alphabetical tiebreak
		// orders their uuid strings.
		want := []string{patchOne.String(), patchTwo.String()}
		slices.Sort(want)
		if got[0] != want[0] || got[1] != want[1] {
			t.Errorf("want %v, got %v", want, got)
		}
		for _, value := range got {
			if value == uuid.Nil.String() {
				t.Error("want the nil patch id of unpatched spans left out")
			}
		}
	})

	t.Run("patch versions leave out the patch that named none", func(t *testing.T) {
		values, _ := list(t, "patch_version", dynamicquery.ValueRequest{})
		if got := texts(values); len(got) != 1 || got[0] != "1.2.0-patch.3" {
			t.Errorf("want only the named patch version, got %v", got)
		}
	})

	t.Run("an app with no spans has no values", func(t *testing.T) {
		emptyApp, err := SpansEntity.SuggestValues(ctx, pgPool, chConn, teamID, uuid.New(), byName["device_name"].Field, dynamicquery.ValueRequest{})
		if err != nil {
			t.Fatalf("fetch values: %v", err)
		}
		if len(emptyApp.Values) != 0 {
			t.Errorf("want no values, got %v", texts(emptyApp.Values))
		}
	})
}

func init() {
	log.SetOutput(os.Stdout)
}

func TestDeviceModelValues(t *testing.T) {
	ctx := context.Background()
	teamID, appID := uuid.New(), uuid.New()
	th.SeedTeam(ctx, t, teamID.String(), "device model values team")
	th.SeedApp(ctx, t, appID.String(), teamID.String(), "device model values app", 90)
	for _, model := range []string{"Pixel 8", ""} {
		th.SeedEventRows(ctx, t, teamID.String(), appID.String(), 1, testinfra.EventRow{
			OSName: "android", OSVersion: "14", CountryCode: "US",
			NetworkProvider: "Verizon", NetworkType: "wifi", NetworkGeneration: "unknown", DeviceLocale: "en-US",
			DeviceManufacturer: "Google", DeviceName: "shiba", DeviceModel: model,
		})
	}

	for _, entity := range []Entity{DevicesEntity, ErrorsEntity, MemoryEntity, ProfilesEntity, JourneysEntity, FunnelsEntity, SessionsEntity, NetworkEntity} {
		valueList, err := entity.SuggestValues(ctx, pgPool, chConn, teamID, appID, IndexKeysByName(entity.Keys)["device_model"].Field, dynamicquery.ValueRequest{})
		if err != nil {
			t.Fatalf("%s: fetch values: %v", entity.Name, err)
		}
		if len(valueList.Values) != 1 || valueList.Values[0].Text != "Pixel 8" {
			t.Errorf("%s: values = %v, want only Pixel 8 from app_filters", entity.Name, valueList.Values)
		}
	}
}
