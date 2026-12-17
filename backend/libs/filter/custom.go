package filter

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"backend/libs/dynamicquery"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"
)

// CustomKey is the filter key of a user-defined attribute the app reported.
func CustomKey(rawName string, valueType dynamicquery.ValueType) Key {
	return Key{
		Field:       dynamicquery.CustomField(rawName, valueType),
		Label:       rawName,
		Description: fmt.Sprintf("The user-defined attribute %q, set by the app.", rawName),
		KeyGroup:    KeyGroupCustom,
	}
}

// ListKeys returns the fixed keys and custom keys for an entity. A search
// narrows the custom keys only.
func (e Entity) ListKeys(ctx context.Context, chPool driver.Conn, teamID, appID uuid.UUID, names []string, search string) ([]Key, bool, error) {
	return e.listKeys(ctx, chPool, teamID, appID, names, search, dynamicquery.CustomKeyLimit)
}

func (e Entity) listKeys(ctx context.Context, chPool driver.Conn, teamID, appID uuid.UUID, names []string, search string, limit int) ([]Key, bool, error) {
	fields, truncated, err := e.ListCustomFields(ctx, chPool, teamID, appID, names, search, limit)
	if err != nil {
		return nil, false, err
	}
	return withCustomKeys(e.Keys, fields), truncated, nil
}

func (e Entity) FindKey(ctx context.Context, ch driver.Conn, teamID, appID uuid.UUID, name string) (Key, bool, error) {
	if key, found := IndexKeysByName(e.Keys)[name]; found {
		return key, true, nil
	}

	field, found, err := e.FindCustomField(ctx, ch, teamID, appID, name)
	if err != nil || !found {
		return Key{}, false, err
	}
	return customKeyOf(field), true, nil
}

func customKeyOf(field dynamicquery.Field) Key {
	return CustomKey(strings.TrimPrefix(field.Name, dynamicquery.CustomKeyPrefix), field.ValueType)
}

// withCustomKeys appends the custom field keys. The entity's Keys slice
// shares its array with a package-level variable, so append must not modify
// it.
func withCustomKeys(keys []Key, fields []dynamicquery.Field) []Key {
	keys = slices.Clip(keys)
	for _, field := range fields {
		keys = append(keys, customKeyOf(field))
	}
	return keys
}

// Only a condition at the root or a direct child of a root and-group bounds
// every matching row; or-groups, negation, and text matching do not.
func collectRootVersionConditions(exprTree *dynamicquery.ExprTree) (versionNames, versionCodes [][]string) {
	if exprTree == nil {
		return nil, nil
	}

	rootConditions := []*dynamicquery.Condition{}
	if exprTree.Condition != nil {
		rootConditions = append(rootConditions, exprTree.Condition)
	} else if exprTree.LogicalOperator == dynamicquery.LogicalAnd {
		for i := range exprTree.Children {
			if child := &exprTree.Children[i]; child.Condition != nil {
				rootConditions = append(rootConditions, child.Condition)
			}
		}
	}

	for _, condition := range rootConditions {
		if condition.Operator != dynamicquery.OperatorIn {
			continue
		}
		switch condition.KeyName {
		case versionName.Name:
			versionNames = append(versionNames, condition.TextValues())
		case versionCode.Name:
			versionCodes = append(versionCodes, condition.TextValues())
		}
	}

	return versionNames, versionCodes
}

// ResolveCustomKeys adds the custom keys the filter expression mentions to
// this request's copy of the entity. Keys the app never reported are left
// out so validation reports them as unknown.
func (flt *Filter) ResolveCustomKeys(ctx context.Context, chPool driver.Conn) error {
	rawNames := dynamicquery.CustomFieldNames(flt.ExprTree)
	if len(rawNames) == 0 {
		return nil
	}

	if flt.Entity.CustomKeySource == nil {
		return nil
	}

	fields, err := flt.Entity.CustomKeySource.FetchFieldsByName(ctx, chPool, flt.TeamID, flt.AppID, rawNames)
	if err != nil {
		return err
	}

	flt.Entity.Keys = withCustomKeys(flt.Entity.Keys, fields)
	return nil
}

// The time range is widened by the entity's bucket width so a bucketed query
// finds the attributes of every row it can include.
func (flt *Filter) customKeyScope() dynamicquery.CustomKeyScope {
	versionNames, versionCodes := flt.RootVersionConditions()
	return dynamicquery.CustomKeyScope{
		TeamID:       flt.TeamID,
		AppID:        flt.AppID,
		From:         flt.From,
		To:           flt.To.Add(flt.Entity.MaxTimeBucketWidth),
		VersionNames: versionNames,
		VersionCodes: versionCodes,
	}
}
