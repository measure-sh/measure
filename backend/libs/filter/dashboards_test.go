package filter

import (
	"encoding/json"
	"errors"
	"testing"

	"backend/libs/dynamicquery"
)

func TestDashboardsEntityOffersNoKeys(t *testing.T) {
	entity, err := FindByName("dashboards")
	if err != nil {
		t.Fatalf("find: %v", err)
	}

	if entity.Keys == nil || len(entity.Keys) != 0 {
		t.Fatalf("want an empty, non-nil key list, got %#v", entity.Keys)
	}
	if encoded, _ := json.Marshal(entity.Keys); string(encoded) != "[]" {
		t.Errorf("want the key list encoded as an empty array, got %s", encoded)
	}
	if groups := ListKeyGroups(entity.Keys); len(groups) != 0 {
		t.Errorf("want no key groups, got %v", groups)
	}

	_, err = entity.Columns.Bind(dynamicquery.Condition{
		KeyName:  "version_name",
		Operator: dynamicquery.OperatorIn,
		Values:   []dynamicquery.Value{{Text: "1.0"}},
	})
	if !errors.Is(err, dynamicquery.ErrKeyNotSupported) {
		t.Errorf("want every key unsupported, got %v", err)
	}
}
