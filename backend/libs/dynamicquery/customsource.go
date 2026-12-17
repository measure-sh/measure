package dynamicquery

import (
	"context"
	"fmt"
	"strings"

	"backend/libs/chquery"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"
	"github.com/leporo/sqlf"
	"go.opentelemetry.io/otel/attribute"
)

// CustomKeySource says where a subject's user-defined attributes are read
// from: a ClickHouse table holding one row per subject row, attribute and
// value, with the value of every type stored in one String column.
type CustomKeySource struct {
	Table string

	// IDColumn identifies the subject row an attribute row belongs to, and is
	// what membership subqueries select.
	IDColumn string

	// EntityColumn is the subject table's column a membership subquery
	// compares IDColumn against, when the two are named differently: the
	// events table calls event_id id. Empty means the same name as IDColumn.
	EntityColumn string

	// ExtraScope is an extra boolean SQL clause for tables shared by more than
	// one subject, such as the bug_report flag of user_def_attrs; empty when
	// the table holds one subject's rows only.
	ExtraScope string
}

func (s CustomKeySource) matchColumn() string {
	if s.EntityColumn != "" {
		return s.EntityColumn
	}
	return s.IDColumn
}

// keyQuery reads an app's user-defined attribute keys with their types. An
// attribute rewritten under a new type keeps one row per type, so the type
// written last is the one its key offers.
//
// The scan is on the full table without a time bound. If needed in future:
// time bound it so only keys in time range show up or add a rollup of
// distinct keys and values like the span_filters rollup that fixed keys read.
func (s CustomKeySource) keyQuery(teamID, appID uuid.UUID) *sqlf.Stmt {
	stmt := sqlf.
		From(s.Table).
		Select("key").
		Select("argMax(type, timestamp) as type").
		Where("team_id = toUUID(?)", teamID).
		Where("app_id = toUUID(?)", appID)

	if s.ExtraScope != "" {
		stmt.Where(s.ExtraScope)
	}

	return stmt.
		GroupBy("key").
		OrderBy("key")
}

func (s CustomKeySource) FetchFields(ctx context.Context, chPool driver.Conn, teamID, appID uuid.UUID, search string, limit int) (keys []Field, truncated bool, err error) {
	ctx, span := startReadSpan(ctx, "filter.custom_keys", s.Table, teamID, appID,
		attribute.Int("filter.limit", limit),
		attribute.Bool("filter.search", search != ""))
	defer func() {
		endReadSpan(span, err,
			attribute.Int("filter.keys", len(keys)),
			attribute.Bool("filter.truncated", truncated))
	}()

	stmt := s.keyQuery(teamID, appID)

	defer stmt.Close()

	if search != "" {
		stmt.Where("key ilike ?", "%"+EscapeLikeWildcards(search)+"%")
	}

	stmt.
		Limit(limit + 1).
		// Most granules hold rows of this team and app anyway, so skip
		// indexes cost analysis without pruning reads.
		Clause("settings use_skip_indexes = 0")

	keys, err = readCustomKeys(ctx, chPool, teamID, stmt)
	if err != nil {
		return nil, false, err
	}

	if len(keys) > limit {
		return keys[:limit], true, nil
	}
	return keys, false, nil
}

func (s CustomKeySource) FetchFieldsByName(ctx context.Context, chPool driver.Conn, teamID, appID uuid.UUID, rawNames []string) (keys []Field, err error) {
	if len(rawNames) == 0 {
		return nil, nil
	}

	ctx, span := startReadSpan(ctx, "filter.custom_keys_by_name", s.Table, teamID, appID,
		attribute.Int("filter.names", len(rawNames)))
	defer func() {
		endReadSpan(span, err, attribute.Int("filter.keys", len(keys)))
	}()

	stmt := s.keyQuery(teamID, appID).
		Where("key in ?", rawNames)

	defer stmt.Close()

	return readCustomKeys(ctx, chPool, teamID, stmt)
}

// suggestValues lists what one user-defined attribute has been set to, most
// recently written first, leaving empty values out.
//
// The scan reads the raw attribute table within the suggestion window. If
// it gets slow, add a rollup of distinct keys and values like the
// span_filters rollup that fixed keys read.
func (s CustomKeySource) SuggestValues(ctx context.Context, chPool driver.Conn, teamID, appID uuid.UUID, key Field, valueRequest ValueRequest) (valueList ValueList, err error) {
	limit := valueRequest.effectiveLimit()

	ctx, span := startReadSpan(ctx, "filter.custom_values", s.Table, teamID, appID,
		attribute.String("filter.key", key.Name),
		attribute.Int("filter.limit", limit),
		attribute.Bool("filter.search", valueRequest.Search != ""))
	defer func() {
		endReadSpan(span, err,
			attribute.Int("filter.values", len(valueList.Values)),
			attribute.Bool("filter.truncated", valueList.Truncated))
	}()

	ctx = chquery.WithTeamScope(ctx, teamID)

	stmt := sqlf.
		From(s.Table).
		Select("value").
		Select("max(timestamp) as recency").
		Where("team_id = toUUID(?)", teamID).
		Where("app_id = toUUID(?)", appID).
		Where("timestamp >= ?", suggestionWindowStart())

	if s.ExtraScope != "" {
		stmt.Where(s.ExtraScope)
	}

	stmt.
		Where("key = ?", strings.TrimPrefix(key.Name, CustomKeyPrefix)).
		Where("type = ?", string(key.ValueType)).
		Where("value <> ''").
		GroupBy("value").
		OrderBy("recency desc, value").
		Limit(limit + 1)

	defer stmt.Close()

	if valueRequest.Search != "" {
		stmt.Where("value ilike ?", "%"+EscapeLikeWildcards(valueRequest.Search)+"%")
	}

	rows, err := chPool.Query(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		return ValueList{}, fmt.Errorf("Failed to read the values of key %q: %w", key.Name, err)
	}
	defer rows.Close()
	return readSuggestedValues(rows, key, limit)
}

func readCustomKeys(ctx context.Context, ch driver.Conn, teamID uuid.UUID, stmt *sqlf.Stmt) ([]Field, error) {
	ctx = chquery.WithTeamScope(ctx, teamID)

	rows, err := ch.Query(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		return nil, fmt.Errorf("Failed to read the user-defined attribute keys: %w", err)
	}
	defer rows.Close()

	keys := []Field{}
	for rows.Next() {
		var rawName, storedType string
		if err := rows.Scan(&rawName, &storedType); err != nil {
			return nil, fmt.Errorf("Failed to read the user-defined attribute keys: %w", err)
		}
		valueType, ok := customValueTypes[storedType]
		if !ok {
			return nil, fmt.Errorf("Attribute %q stores values of unknown type %q", rawName, storedType)
		}
		keys = append(keys, CustomField(rawName, valueType))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("Failed to read the user-defined attribute keys: %w", err)
	}

	return keys, nil
}
