//go:build integration

package filter

import (
	"context"
	"testing"
	"time"

	"backend/libs/dynamicquery"
	"backend/testinfra"

	"github.com/google/uuid"
)

func seedSpanUDAttrs(ctx context.Context, t *testing.T) (teamID, appID, otherAppID uuid.UUID) {
	t.Helper()

	teamID = uuid.New()
	appID = uuid.New()
	otherAppID = uuid.New()

	th.SeedTeam(ctx, t, teamID.String(), "custom keys team")
	th.SeedApp(ctx, t, appID.String(), teamID.String(), "custom keys app", 90)
	th.SeedApp(ctx, t, otherAppID.String(), teamID.String(), "another app", 90)

	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond)

	th.SeedSpanUDAttrRow(ctx, t, teamID.String(), appID.String(), testinfra.SpanUDAttrRow{Key: "plan", Value: "free", Timestamp: base})
	th.SeedSpanUDAttrRow(ctx, t, teamID.String(), appID.String(), testinfra.SpanUDAttrRow{Key: "plan", Value: "pro", Timestamp: base.Add(10 * time.Minute)})
	th.SeedSpanUDAttrRow(ctx, t, teamID.String(), appID.String(), testinfra.SpanUDAttrRow{Key: "plan", Value: "", Timestamp: base.Add(20 * time.Minute)})
	th.SeedSpanUDAttrRow(ctx, t, teamID.String(), appID.String(), testinfra.SpanUDAttrRow{Key: "plan", Value: "legacy", Timestamp: base.Add(-40 * 24 * time.Hour)})
	th.SeedSpanUDAttrRow(ctx, t, teamID.String(), appID.String(), testinfra.SpanUDAttrRow{Key: "is_premium", Type: "bool", Value: "true", Timestamp: base})
	th.SeedSpanUDAttrRow(ctx, t, teamID.String(), appID.String(), testinfra.SpanUDAttrRow{Key: "retries", Type: "int64", Value: "3", Timestamp: base})
	th.SeedSpanUDAttrRow(ctx, t, teamID.String(), appID.String(), testinfra.SpanUDAttrRow{Key: "ratio", Type: "float64", Value: "0.5", Timestamp: base})

	// One key written under two types, the bool row last.
	th.SeedSpanUDAttrRow(ctx, t, teamID.String(), appID.String(), testinfra.SpanUDAttrRow{Key: "flag", Type: "string", Value: "yes", Timestamp: base})
	th.SeedSpanUDAttrRow(ctx, t, teamID.String(), appID.String(), testinfra.SpanUDAttrRow{Key: "flag", Type: "bool", Value: "true", Timestamp: base.Add(10 * time.Minute)})

	th.SeedSpanUDAttrRow(ctx, t, teamID.String(), otherAppID.String(), testinfra.SpanUDAttrRow{Key: "plan", Value: "enterprise", Timestamp: base})

	return teamID, appID, otherAppID
}

func fieldNames(fields []dynamicquery.Field) []string {
	names := make([]string, len(fields))
	for i, field := range fields {
		names[i] = field.Name
	}
	return names
}

func TestFetchSpanCustomKeys(t *testing.T) {
	ctx := context.Background()
	teamID, appID, _ := seedSpanUDAttrs(ctx, t)

	t.Run("every key comes back ordered by name", func(t *testing.T) {
		keys, truncated, err := SpansEntity.CustomKeySource.FetchFields(ctx, chConn, teamID, appID, "", dynamicquery.CustomKeyLimit)
		if err != nil {
			t.Fatalf("fetch custom keys: %v", err)
		}
		if truncated {
			t.Error("want the whole list for five keys")
		}

		want := []string{"custom.flag", "custom.is_premium", "custom.plan", "custom.ratio", "custom.retries"}
		got := fieldNames(keys)
		if len(got) != len(want) {
			t.Fatalf("want %v, got %v", want, got)
		}
		for i, name := range want {
			if got[i] != name {
				t.Fatalf("want %v, got %v", want, got)
			}
		}
	})

	t.Run("a listing past the limit reports truncation", func(t *testing.T) {
		keys, truncated, err := SpansEntity.CustomKeySource.FetchFields(ctx, chConn, teamID, appID, "", 2)
		if err != nil {
			t.Fatalf("fetch custom keys: %v", err)
		}
		if !truncated {
			t.Error("want the listing marked truncated")
		}
		got := fieldNames(keys)
		if len(got) != 2 || got[0] != "custom.flag" || got[1] != "custom.is_premium" {
			t.Errorf("want the first two keys by name, got %v", got)
		}
	})

	t.Run("search matches attribute names regardless of case", func(t *testing.T) {
		keys, truncated, err := SpansEntity.CustomKeySource.FetchFields(ctx, chConn, teamID, appID, "RE", dynamicquery.CustomKeyLimit)
		if err != nil {
			t.Fatalf("fetch custom keys: %v", err)
		}
		if truncated {
			t.Error("want both matching keys in the list")
		}
		got := fieldNames(keys)
		if len(got) != 2 || got[0] != "custom.is_premium" || got[1] != "custom.retries" {
			t.Errorf("want is_premium and retries, got %v", got)
		}
	})

	t.Run("search filters keys before applying the limit", func(t *testing.T) {
		keys, truncated, err := SpansEntity.CustomKeySource.FetchFields(ctx, chConn, teamID, appID, "r", 2)
		if err != nil {
			t.Fatalf("fetch custom keys: %v", err)
		}
		if !truncated {
			t.Error("want the list truncated after three matches")
		}
		got := fieldNames(keys)
		if len(got) != 2 || got[0] != "custom.is_premium" || got[1] != "custom.ratio" {
			t.Errorf("want the first two matching keys by name, got %v", got)
		}
	})

	t.Run("search treats wildcard characters as plain text", func(t *testing.T) {
		keys, _, err := SpansEntity.CustomKeySource.FetchFields(ctx, chConn, teamID, appID, "_", dynamicquery.CustomKeyLimit)
		if err != nil {
			t.Fatalf("fetch custom keys: %v", err)
		}
		got := fieldNames(keys)
		if len(got) != 1 || got[0] != "custom.is_premium" {
			t.Errorf("want only the key whose name contains an underscore, got %v", got)
		}
	})

	t.Run("each key carries its stored type", func(t *testing.T) {
		keys, _, err := SpansEntity.CustomKeySource.FetchFields(ctx, chConn, teamID, appID, "", dynamicquery.CustomKeyLimit)
		if err != nil {
			t.Fatalf("fetch custom keys: %v", err)
		}

		byName := dynamicquery.IndexFieldsByName(keys)
		wantTypes := map[string]dynamicquery.ValueType{
			"custom.plan":       dynamicquery.ValueTypeString,
			"custom.is_premium": dynamicquery.ValueTypeBool,
			"custom.retries":    dynamicquery.ValueTypeInt64,
			"custom.ratio":      dynamicquery.ValueTypeFloat64,
		}
		for name, want := range wantTypes {
			if got := byName[name].ValueType; got != want {
				t.Errorf("key %q: want type %q, got %q", name, want, got)
			}
		}
	})
}

func TestListKeysResolvesRequestedNames(t *testing.T) {
	ctx := context.Background()
	teamID, appID, _ := seedSpanUDAttrs(ctx, t)

	// The listing is capped at the first two custom keys by name, flag and
	// is_premium, so the other seeded keys stand in for keys past
	// CustomKeyLimit.
	listKeys := func(names []string) ([]Key, bool, error) {
		return SpansEntity.listKeys(ctx, chConn, teamID, appID, names, "", 2)
	}

	baseKeys, _, err := listKeys(nil)
	if err != nil {
		t.Fatalf("list keys: %v", err)
	}
	if _, listed := IndexKeysByName(baseKeys)["custom.retries"]; listed {
		t.Fatal("want custom.retries beyond the truncated listing")
	}

	t.Run("a requested name beyond the listing is appended with its type", func(t *testing.T) {
		keys, truncated, err := listKeys([]string{"custom.retries"})
		if err != nil {
			t.Fatalf("list keys: %v", err)
		}
		if !truncated {
			t.Error("want the listing still marked truncated")
		}
		key, found := IndexKeysByName(keys)["custom.retries"]
		if !found {
			t.Fatal("want the requested key appended")
		}
		if key.ValueType != dynamicquery.ValueTypeInt64 {
			t.Errorf("want type %q, got %q", dynamicquery.ValueTypeInt64, key.ValueType)
		}
	})

	t.Run("a requested name the app never reported is ignored", func(t *testing.T) {
		keys, _, err := listKeys([]string{"custom.nope"})
		if err != nil {
			t.Fatalf("list keys: %v", err)
		}
		if len(keys) != len(baseKeys) {
			t.Errorf("want %d keys, got %d", len(baseKeys), len(keys))
		}
	})

	t.Run("a requested name already listed is not duplicated", func(t *testing.T) {
		keys, _, err := listKeys([]string{"custom.flag"})
		if err != nil {
			t.Fatalf("list keys: %v", err)
		}
		count := 0
		for _, key := range keys {
			if key.Name == "custom.flag" {
				count++
			}
		}
		if count != 1 {
			t.Errorf("want custom.flag once, got it %d times", count)
		}
		if len(keys) != len(baseKeys) {
			t.Errorf("want %d keys, got %d", len(baseKeys), len(keys))
		}
	})

	t.Run("a name without the custom prefix is ignored", func(t *testing.T) {
		keys, _, err := listKeys([]string{"retries"})
		if err != nil {
			t.Fatalf("list keys: %v", err)
		}
		if len(keys) != len(baseKeys) {
			t.Errorf("want %d keys, got %d", len(baseKeys), len(keys))
		}
	})
}

func TestFetchSpanCustomKeysByName(t *testing.T) {
	ctx := context.Background()
	teamID, appID, _ := seedSpanUDAttrs(ctx, t)

	t.Run("only the requested names come back", func(t *testing.T) {
		keys, err := SpansEntity.CustomKeySource.FetchFieldsByName(ctx, chConn, teamID, appID, []string{"plan", "retries", "nope"})
		if err != nil {
			t.Fatalf("fetch custom keys by name: %v", err)
		}
		got := fieldNames(keys)
		if len(got) != 2 || got[0] != "custom.plan" || got[1] != "custom.retries" {
			t.Errorf("want [custom.plan custom.retries], got %v", got)
		}
	})

	t.Run("no names read nothing", func(t *testing.T) {
		keys, err := SpansEntity.CustomKeySource.FetchFieldsByName(ctx, chConn, teamID, appID, nil)
		if err != nil {
			t.Fatalf("fetch custom keys by name: %v", err)
		}
		if len(keys) != 0 {
			t.Errorf("want no keys, got %v", fieldNames(keys))
		}
	})

	t.Run("a key written under two types offers the last one", func(t *testing.T) {
		keys, err := SpansEntity.CustomKeySource.FetchFieldsByName(ctx, chConn, teamID, appID, []string{"flag"})
		if err != nil {
			t.Fatalf("fetch custom keys by name: %v", err)
		}
		if len(keys) != 1 || keys[0].ValueType != dynamicquery.ValueTypeBool {
			t.Errorf("want one bool key, got %v", keys)
		}
	})
}

func TestCustomSpanKeyValues(t *testing.T) {
	ctx := context.Background()
	teamID, appID, otherAppID := seedSpanUDAttrs(ctx, t)

	list := func(t *testing.T, key Key, valueRequest dynamicquery.ValueRequest) ([]string, bool) {
		t.Helper()
		valueList, err := SpansEntity.SuggestValues(ctx, pgPool, chConn, teamID, appID, key.Field, valueRequest)
		if err != nil {
			t.Fatalf("fetch values: %v", err)
		}
		texts := make([]string, len(valueList.Values))
		for i, value := range valueList.Values {
			texts[i] = value.Text
		}
		return texts, valueList.Truncated
	}

	plan := CustomKey("plan", dynamicquery.ValueTypeString)

	t.Run("string values come back most recently written first", func(t *testing.T) {
		got, truncated := list(t, plan, dynamicquery.ValueRequest{})
		if truncated {
			t.Error("want the whole list for two values")
		}
		if len(got) != 2 || got[0] != "pro" || got[1] != "free" {
			t.Errorf("want [pro free], got %v", got)
		}
	})

	t.Run("a value last written more than 30 days ago stays out", func(t *testing.T) {
		got, _ := list(t, plan, dynamicquery.ValueRequest{Search: "legacy"})
		if len(got) != 0 {
			t.Errorf("want no values, got %v", got)
		}
	})

	t.Run("an empty stored value stays out", func(t *testing.T) {
		got, _ := list(t, plan, dynamicquery.ValueRequest{})
		for _, text := range got {
			if text == "" {
				t.Error("want empty values left out of the list")
			}
		}
	})

	t.Run("search narrows the list", func(t *testing.T) {
		got, _ := list(t, plan, dynamicquery.ValueRequest{Search: "fr"})
		if len(got) != 1 || got[0] != "free" {
			t.Errorf("want [free], got %v", got)
		}
	})

	t.Run("a list past the limit reports truncation", func(t *testing.T) {
		got, truncated := list(t, plan, dynamicquery.ValueRequest{Limit: 1})
		if !truncated {
			t.Error("want the list marked truncated")
		}
		if len(got) != 1 || got[0] != "pro" {
			t.Errorf("want [pro], got %v", got)
		}
	})

	t.Run("another app's values stay out", func(t *testing.T) {
		got, _ := list(t, plan, dynamicquery.ValueRequest{})
		for _, text := range got {
			if text == "enterprise" {
				t.Error("want another app's value out of this app's list")
			}
		}
		valueList, err := SpansEntity.SuggestValues(ctx, pgPool, chConn, teamID, otherAppID, plan.Field, dynamicquery.ValueRequest{})
		if err != nil {
			t.Fatalf("fetch values: %v", err)
		}
		if len(valueList.Values) != 1 || valueList.Values[0].Text != "enterprise" {
			t.Errorf("want [enterprise] for the other app, got %v", valueList.Values)
		}
	})

	t.Run("a bool key lists its fixed set", func(t *testing.T) {
		got, _ := list(t, CustomKey("is_premium", dynamicquery.ValueTypeBool), dynamicquery.ValueRequest{})
		if len(got) != 2 || got[0] != "true" || got[1] != "false" {
			t.Errorf("want [true false], got %v", got)
		}
	})

	t.Run("a number key takes typed-in values only", func(t *testing.T) {
		_, err := SpansEntity.SuggestValues(ctx, pgPool, chConn, teamID, appID, CustomKey("retries", dynamicquery.ValueTypeInt64).Field, dynamicquery.ValueRequest{})
		if err == nil {
			t.Error("want a number key's value list refused")
		}
	})
}
