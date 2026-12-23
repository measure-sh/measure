package measure

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"backend/libs/chquery"
	"backend/libs/devicememory"
	"backend/libs/dynamicquery"
	"backend/libs/event"
	"backend/libs/filter"
	"backend/libs/logcomment"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/leporo/sqlf"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// MaxDashboardTiles bounds the queries that one dashboard view runs.
const MaxDashboardTiles = 10

const (
	maxDashboardNameLength        = 256
	maxDashboardDescriptionLength = 256
	maxTileNameLength             = 256
	maxTileDescriptionLength      = 256
)

var (
	ErrDashboardNotFound     = errors.New("dashboard not found")
	ErrDashboardTileNotFound = errors.New("dashboard tile not found")
	ErrDashboardTileLimit    = fmt.Errorf("a dashboard can have at most %d tiles", MaxDashboardTiles)
	ErrDashboardLayoutTiles  = errors.New("the layout must list every tile of the dashboard once")
	ErrDashboardTileOverlap  = errors.New("tile overlaps an existing tile; choose a free space or omit the layout")

	ErrPinnedDashboardsChanged = errors.New("pinned dashboards have changed")
	ErrPinnedDashboardsFull    = fmt.Errorf("an app can have at most %d pinned dashboards", MaxPinnedDashboards)
)

const MaxPinnedDashboards = 10

const (
	dashboardGridColumns = 12
	minTileWidth         = 4
	minTileHeight        = 3
	maxTileHeight        = 20
	newTileWidth         = 6
	newTileHeight        = 4
	// The grid ends at this row when the maximum number of tallest tiles are stacked in one column.
	dashboardGridRows = MaxDashboardTiles * maxTileHeight
)

// DashboardInfo contains dashboard details, excluding its tiles.
type DashboardInfo struct {
	ID             uuid.UUID  `json:"id"`
	AppID          uuid.UUID  `json:"app_id"`
	Name           string     `json:"name"`
	Description    string     `json:"description"`
	Pinned         bool       `json:"pinned"`
	PinOrder       *int       `json:"pin_order"`
	CreatedBy      *uuid.UUID `json:"created_by"`
	CreatedByEmail *string    `json:"created_by_email"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// Dashboard contains dashboard details and all its tiles.
type Dashboard struct {
	DashboardInfo
	Tiles []DashboardTile `json:"tiles"`
}

// DashboardListItem contains dashboard details and a preview tile. PreviewTile
// is the tile with the lowest y coordinate, breaking ties by the lowest x
// coordinate. It is nil if the dashboard has no tiles.
type DashboardListItem struct {
	DashboardInfo
	PreviewTile *DashboardTile `json:"preview_tile"`
}

// DashboardTileLayout is the position and size of a tile on the dashboard grid.
type DashboardTileLayout struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

func (layout DashboardTileLayout) validate() error {
	if layout.X < 0 || layout.X >= dashboardGridColumns {
		return fmt.Errorf("tile x must be between 0 and %d", dashboardGridColumns-1)
	}
	if layout.W < minTileWidth || layout.W > dashboardGridColumns-layout.X {
		return fmt.Errorf("tile width must be between %d and %d and end inside the grid", minTileWidth, dashboardGridColumns)
	}
	if layout.Y < 0 {
		return errors.New("tile y cannot be negative")
	}
	if layout.H < minTileHeight || layout.H > maxTileHeight {
		return fmt.Errorf("tile height must be between %d and %d", minTileHeight, maxTileHeight)
	}
	if layout.Y > dashboardGridRows-layout.H {
		return fmt.Errorf("tile y plus h must be at most %d", dashboardGridRows)
	}
	return nil
}

func (layout DashboardTileLayout) overlaps(other DashboardTileLayout) bool {
	return layout.X < other.X+other.W && other.X < layout.X+layout.W &&
		layout.Y < other.Y+other.H && other.Y < layout.Y+layout.H
}

// compactDashboardLayout moves each tile up until it touches a tile above it
// or the top row, processing tiles by y and then x. This matches the
// dashboard grid's vertical compaction, so stored layouts match what is
// displayed and a tile added below the lowest tile stays within the grid.
func compactDashboardLayout(tiles []DashboardTilePosition) {
	slices.SortStableFunc(tiles, func(a, b DashboardTilePosition) int {
		return cmp.Or(cmp.Compare(a.Y, b.Y), cmp.Compare(a.X, b.X))
	})
	for i := range tiles {
		tile := &tiles[i].DashboardTileLayout
		for tile.Y > 0 {
			up := *tile
			up.Y--
			if slices.ContainsFunc(tiles[:i], func(placed DashboardTilePosition) bool {
				return up.overlaps(placed.DashboardTileLayout)
			}) {
				break
			}
			*tile = up
		}
	}
}

type DashboardTile struct {
	ID          uuid.UUID           `json:"id"`
	DashboardID uuid.UUID           `json:"dashboard_id"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Spec        DashboardTileSpec   `json:"spec"`
	Layout      DashboardTileLayout `json:"layout"`
	UpdatedAt   time.Time           `json:"updated_at"`
}

type DashboardDraft struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (draft DashboardDraft) Validate() error {
	name := strings.TrimSpace(draft.Name)
	if name == "" {
		return errors.New("dashboard name is required")
	}
	if utf8.RuneCountInString(name) > maxDashboardNameLength {
		return fmt.Errorf("dashboard name must be at most %d characters", maxDashboardNameLength)
	}
	if utf8.RuneCountInString(strings.TrimSpace(draft.Description)) > maxDashboardDescriptionLength {
		return fmt.Errorf("dashboard description must be at most %d characters", maxDashboardDescriptionLength)
	}
	return nil
}

// DashboardTileDraft holds the content of a new or updated tile.
type DashboardTileDraft struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Spec        json.RawMessage `json:"spec"`
}

func (draft DashboardTileDraft) Validate() error {
	name := strings.TrimSpace(draft.Name)
	if name == "" {
		return errors.New("tile name is required")
	}
	if utf8.RuneCountInString(name) > maxTileNameLength {
		return fmt.Errorf("tile name must be at most %d characters", maxTileNameLength)
	}
	if utf8.RuneCountInString(strings.TrimSpace(draft.Description)) > maxTileDescriptionLength {
		return fmt.Errorf("tile description must be at most %d characters", maxTileDescriptionLength)
	}
	_, err := ParseDashboardTileSpec(draft.Spec)
	return err
}

func (draft DashboardTileDraft) specJSON() (string, error) {
	spec, err := ParseDashboardTileSpec(draft.Spec)
	if err != nil {
		return "", err
	}
	text, err := json.Marshal(spec)
	if err != nil {
		return "", err
	}
	return string(text), nil
}

// NewDashboardTile holds a tile to add. Layout sets its position; without one,
// the tile is placed below the lowest tile.
type NewDashboardTile struct {
	DashboardTileDraft
	Layout *DashboardTileLayout `json:"layout"`
}

func (tile NewDashboardTile) Validate() error {
	if err := tile.DashboardTileDraft.Validate(); err != nil {
		return err
	}
	if tile.Layout != nil {
		return tile.Layout.validate()
	}
	return nil
}

// DashboardTilePosition is the new layout of one tile.
type DashboardTilePosition struct {
	ID uuid.UUID `json:"id"`
	DashboardTileLayout
}

// DashboardLayout positions every tile of a dashboard.
type DashboardLayout struct {
	Tiles []DashboardTilePosition `json:"tiles"`
}

func (layout DashboardLayout) Validate() error {
	if len(layout.Tiles) > MaxDashboardTiles {
		return ErrDashboardTileLimit
	}
	for i, tile := range layout.Tiles {
		if err := tile.validate(); err != nil {
			return err
		}
		for _, other := range layout.Tiles[:i] {
			if tile.overlaps(other.DashboardTileLayout) {
				return fmt.Errorf("tiles %s and %s overlap; move one to a free space", other.ID, tile.ID)
			}
		}
	}
	return nil
}

func selectDashboardTiles() *sqlf.Stmt {
	return sqlf.PostgreSQL.
		From("measure.dashboard_tiles").
		Select("dashboard_tiles.id").
		Select("dashboard_tiles.dashboard_id").
		Select("dashboard_tiles.name").
		Select("dashboard_tiles.description").
		Select("dashboard_tiles.spec").
		Select("dashboard_tiles.layout").
		Select("dashboard_tiles.updated_at")
}

func orderDashboardTiles(stmt *sqlf.Stmt) *sqlf.Stmt {
	return stmt.OrderBy("(dashboard_tiles.layout->>'y')::int", "(dashboard_tiles.layout->>'x')::int", "dashboard_tiles.created_at")
}

func scanDashboardTile(row pgx.Row) (DashboardTile, error) {
	var tile DashboardTile
	var spec, layout []byte
	if err := row.Scan(&tile.ID, &tile.DashboardID, &tile.Name, &tile.Description, &spec, &layout, &tile.UpdatedAt); err != nil {
		return DashboardTile{}, err
	}
	if err := json.Unmarshal(spec, &tile.Spec); err != nil {
		return DashboardTile{}, fmt.Errorf("failed to read tile spec: %w", err)
	}
	if err := json.Unmarshal(layout, &tile.Layout); err != nil {
		return DashboardTile{}, fmt.Errorf("failed to read tile layout: %w", err)
	}
	return tile, nil
}

func selectDashboards() *sqlf.Stmt {
	return sqlf.PostgreSQL.
		From("measure.dashboards").
		LeftJoin("measure.users", "users.id = dashboards.created_by").
		Select("dashboards.id").
		Select("dashboards.app_id").
		Select("dashboards.name").
		Select("dashboards.description").
		Select("dashboards.pin_order").
		Select("dashboards.created_by").
		Select("users.email").
		Select("dashboards.created_at").
		Select("dashboards.updated_at")
}

func scanDashboard(row pgx.Row) (DashboardInfo, error) {
	var dashboard DashboardInfo
	if err := row.Scan(&dashboard.ID, &dashboard.AppID, &dashboard.Name, &dashboard.Description,
		&dashboard.PinOrder, &dashboard.CreatedBy, &dashboard.CreatedByEmail, &dashboard.CreatedAt, &dashboard.UpdatedAt); err != nil {
		return DashboardInfo{}, err
	}
	dashboard.Pinned = dashboard.PinOrder != nil
	return dashboard, nil
}

// queryDashboards runs a dashboards select and fills the preview tile of each
// dashboard.
func queryDashboards(ctx context.Context, pg *pgxpool.Pool, stmt *sqlf.Stmt) ([]DashboardListItem, error) {
	rows, err := pg.Query(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	dashboards := []DashboardListItem{}
	ids := []string{}
	for rows.Next() {
		dashboard, err := scanDashboard(rows)
		if err != nil {
			return nil, err
		}
		dashboards = append(dashboards, DashboardListItem{DashboardInfo: dashboard})
		ids = append(ids, dashboard.ID.String())
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if len(dashboards) == 0 {
		return dashboards, nil
	}

	// pgx has no encode plan for []uuid.UUID, so the ids go as strings and
	// the query casts them.
	tilesStmt := selectDashboardTiles().
		Where("dashboard_tiles.dashboard_id = any(?::uuid[])", ids).
		OrderBy("dashboard_tiles.dashboard_id")
	defer tilesStmt.Close()
	orderDashboardTiles(tilesStmt)

	tileRows, err := pg.Query(ctx, tilesStmt.String(), tilesStmt.Args()...)
	if err != nil {
		return nil, err
	}
	defer tileRows.Close()

	previews := map[uuid.UUID]DashboardTile{}
	for tileRows.Next() {
		tile, err := scanDashboardTile(tileRows)
		if err != nil {
			return nil, err
		}
		if _, ok := previews[tile.DashboardID]; !ok {
			previews[tile.DashboardID] = tile
		}
	}
	if err := tileRows.Err(); err != nil {
		return nil, err
	}
	for i := range dashboards {
		if tile, ok := previews[dashboards[i].ID]; ok {
			dashboards[i].PreviewTile = &tile
		}
	}
	return dashboards, nil
}

func startDashboardSpan(ctx context.Context, name string, appID uuid.UUID, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	ctx, span := tracer.Start(ctx, name)
	span.SetAttributes(attribute.String("dashboard.app_id", appID.String()))
	span.SetAttributes(attrs...)
	return ctx, span
}

func dashboardSpecAttributes(teamID uuid.UUID, spec DashboardTileSpec) []attribute.KeyValue {
	collections := []string{}
	for _, calc := range spec.Calculations {
		if !slices.Contains(collections, calc.Collection) {
			collections = append(collections, calc.Collection)
		}
	}
	return []attribute.KeyValue{
		attribute.String("dashboard.team_id", teamID.String()),
		attribute.String("dashboard.chart_type", string(spec.ChartType)),
		attribute.StringSlice("dashboard.collections", collections),
		attribute.Int("dashboard.calculations", len(spec.Calculations)),
		attribute.Int("dashboard.formulas", len(spec.Formulas)),
		attribute.Int("dashboard.breakdowns", len(spec.Breakdowns)),
		attribute.Int("dashboard.controls", len(spec.Controls)),
		attribute.Bool("dashboard.filters", spec.Filters != nil),
		attribute.Int("dashboard.granularity", spec.Granularity),
		attribute.Int("dashboard.limit", spec.Limit),
	}
}

func endDashboardSpan(span trace.Span, err error, results ...attribute.KeyValue) {
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
	} else {
		span.SetAttributes(results...)
	}
	span.End()
}

// GetDashboards returns a page of an app's dashboards whose name contains
// search, most recently updated first.
func GetDashboards(ctx context.Context, pg *pgxpool.Pool, appID uuid.UUID, search string, limit, offset int) (dashboards []DashboardListItem, next, previous bool, err error) {
	ctx, span := startDashboardSpan(ctx, "dashboard.list", appID,
		attribute.Bool("dashboard.search", search != ""),
		attribute.Int("dashboard.limit", limit),
		attribute.Int("dashboard.offset", offset))
	defer func() {
		endDashboardSpan(span, err,
			attribute.Int("dashboard.dashboards", len(dashboards)),
			attribute.Bool("dashboard.next", next))
	}()

	stmt := selectDashboards().Where("dashboards.app_id = ?", appID)
	defer stmt.Close()
	if search != "" {
		stmt.Where("dashboards.name ilike ?", "%"+dynamicquery.EscapeLikeWildcards(search)+"%")
	}
	stmt.OrderBy("dashboards.updated_at desc", "dashboards.id").
		// one extra row tells whether another page exists
		Limit(uint64(limit) + 1).
		Offset(uint64(offset))

	dashboards, err = queryDashboards(ctx, pg, stmt)
	if err != nil {
		return nil, false, false, fmt.Errorf("failed to get dashboards: %w", err)
	}
	if len(dashboards) > limit {
		dashboards = dashboards[:limit]
		next = true
	}
	return dashboards, next, offset > 0, nil
}

// GetPinnedDashboards returns an app's pinned dashboards in their pinned
// order.
func GetPinnedDashboards(ctx context.Context, pg *pgxpool.Pool, appID uuid.UUID) (dashboards []DashboardListItem, err error) {
	ctx, span := startDashboardSpan(ctx, "dashboard.pinned", appID)
	defer func() {
		endDashboardSpan(span, err, attribute.Int("dashboard.dashboards", len(dashboards)))
	}()

	stmt := selectDashboards().
		Where("dashboards.app_id = ?", appID).
		Where("dashboards.pin_order is not null").
		OrderBy("dashboards.pin_order")
	defer stmt.Close()

	dashboards, err = queryDashboards(ctx, pg, stmt)
	if err != nil {
		return nil, fmt.Errorf("failed to get pinned dashboards: %w", err)
	}
	return dashboards, nil
}

func GetDashboard(ctx context.Context, pg *pgxpool.Pool, appID, dashboardID uuid.UUID) (dashboard Dashboard, err error) {
	ctx, span := startDashboardSpan(ctx, "dashboard.get", appID, attribute.String("dashboard.id", dashboardID.String()))
	defer func() {
		endDashboardSpan(span, err, attribute.Int("dashboard.tiles", len(dashboard.Tiles)))
	}()

	stmt := selectDashboards().
		Where("dashboards.app_id = ?", appID).
		Where("dashboards.id = ?", dashboardID)
	defer stmt.Close()

	info, err := scanDashboard(pg.QueryRow(ctx, stmt.String(), stmt.Args()...))
	if errors.Is(err, pgx.ErrNoRows) {
		return Dashboard{}, ErrDashboardNotFound
	}
	if err != nil {
		return Dashboard{}, fmt.Errorf("failed to get dashboard: %w", err)
	}
	dashboard = Dashboard{DashboardInfo: info, Tiles: []DashboardTile{}}

	tilesStmt := orderDashboardTiles(selectDashboardTiles().Where("dashboard_tiles.dashboard_id = ?", dashboardID))
	defer tilesStmt.Close()

	rows, err := pg.Query(ctx, tilesStmt.String(), tilesStmt.Args()...)
	if err != nil {
		return Dashboard{}, fmt.Errorf("failed to get dashboard tiles: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		tile, err := scanDashboardTile(rows)
		if err != nil {
			return Dashboard{}, fmt.Errorf("failed to get dashboard tiles: %w", err)
		}
		dashboard.Tiles = append(dashboard.Tiles, tile)
	}
	if err := rows.Err(); err != nil {
		return Dashboard{}, fmt.Errorf("failed to get dashboard tiles: %w", err)
	}
	return dashboard, nil
}

func CreateDashboard(ctx context.Context, pg *pgxpool.Pool, appID uuid.UUID, userID string, draft DashboardDraft) (dashboard Dashboard, err error) {
	ctx, span := startDashboardSpan(ctx, "dashboard.create", appID)
	defer func() {
		endDashboardSpan(span, err, attribute.String("dashboard.id", dashboard.ID.String()))
	}()

	stmt := sqlf.PostgreSQL.
		InsertInto("measure.dashboards").
		Set("app_id", appID).
		Set("name", strings.TrimSpace(draft.Name)).
		Set("description", strings.TrimSpace(draft.Description)).
		Set("created_by", userID).
		Returning("id")
	defer stmt.Close()

	var dashboardID uuid.UUID
	if err := pg.QueryRow(ctx, stmt.String(), stmt.Args()...).Scan(&dashboardID); err != nil {
		return Dashboard{}, fmt.Errorf("failed to create dashboard: %w", err)
	}
	return GetDashboard(ctx, pg, appID, dashboardID)
}

func UpdateDashboard(ctx context.Context, pg *pgxpool.Pool, appID, dashboardID uuid.UUID, draft DashboardDraft) (dashboard Dashboard, err error) {
	ctx, span := startDashboardSpan(ctx, "dashboard.update", appID, attribute.String("dashboard.id", dashboardID.String()))
	defer func() {
		endDashboardSpan(span, err)
	}()

	stmt := sqlf.PostgreSQL.
		Update("measure.dashboards").
		Set("name", strings.TrimSpace(draft.Name)).
		Set("description", strings.TrimSpace(draft.Description)).
		SetExpr("updated_at", "now()").
		Where("app_id = ?", appID).
		Where("id = ?", dashboardID)
	defer stmt.Close()

	tag, err := pg.Exec(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		return Dashboard{}, fmt.Errorf("failed to update dashboard: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return Dashboard{}, ErrDashboardNotFound
	}
	return GetDashboard(ctx, pg, appID, dashboardID)
}

func DeleteDashboard(ctx context.Context, pg *pgxpool.Pool, appID, dashboardID uuid.UUID) (err error) {
	ctx, span := startDashboardSpan(ctx, "dashboard.delete", appID, attribute.String("dashboard.id", dashboardID.String()))
	defer func() {
		endDashboardSpan(span, err)
	}()

	stmt := sqlf.PostgreSQL.
		DeleteFrom("measure.dashboards").
		Where("app_id = ?", appID).
		Where("id = ?", dashboardID)
	defer stmt.Close()

	tag, err := pg.Exec(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		return fmt.Errorf("failed to delete dashboard: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrDashboardNotFound
	}
	return nil
}

// touchDashboard sets updated_at to now(), moving the dashboard to the top
// of the list, which is ordered by updated_at descending.
func touchDashboard(ctx context.Context, tx pgx.Tx, dashboardID uuid.UUID) error {
	stmt := sqlf.PostgreSQL.
		Update("measure.dashboards").
		SetExpr("updated_at", "now()").
		Where("id = ?", dashboardID)
	defer stmt.Close()

	_, err := tx.Exec(ctx, stmt.String(), stmt.Args()...)
	return err
}

// lockDashboard locks the dashboard row so requests that change tiles on the
// same dashboard wait for each other and each request reads every tile.
func lockDashboard(ctx context.Context, tx pgx.Tx, appID, dashboardID uuid.UUID) error {
	stmt := sqlf.PostgreSQL.
		From("measure.dashboards").
		Select("id").
		Where("app_id = ?", appID).
		Where("id = ?", dashboardID).
		Clause("for update")
	defer stmt.Close()

	var lockedID uuid.UUID
	err := tx.QueryRow(ctx, stmt.String(), stmt.Args()...).Scan(&lockedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrDashboardNotFound
	}
	if err != nil {
		return fmt.Errorf("failed to read dashboard: %w", err)
	}
	return nil
}

func compactDashboardTiles(ctx context.Context, tx pgx.Tx, dashboardID uuid.UUID) error {
	stmt := sqlf.PostgreSQL.
		From("measure.dashboard_tiles").
		Select("id").
		Select("layout").
		Where("dashboard_id = ?", dashboardID)
	defer stmt.Close()

	rows, err := tx.Query(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		return fmt.Errorf("failed to read dashboard tiles: %w", err)
	}
	positions, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (DashboardTilePosition, error) {
		var position DashboardTilePosition
		err := row.Scan(&position.ID, &position.DashboardTileLayout)
		return position, err
	})
	if err != nil {
		return fmt.Errorf("failed to read dashboard tiles: %w", err)
	}
	stored := make(map[uuid.UUID]int, len(positions))
	for _, position := range positions {
		stored[position.ID] = position.Y
	}
	compactDashboardLayout(positions)
	for _, position := range positions {
		if position.Y == stored[position.ID] {
			continue
		}
		encoded, err := json.Marshal(position.DashboardTileLayout)
		if err != nil {
			return err
		}
		updateStmt := sqlf.PostgreSQL.
			Update("measure.dashboard_tiles").
			Set("layout", string(encoded)).
			Where("id = ?", position.ID)
		_, err = tx.Exec(ctx, updateStmt.String(), updateStmt.Args()...)
		updateStmt.Close()
		if err != nil {
			return fmt.Errorf("failed to save dashboard layout: %w", err)
		}
	}
	return nil
}

func CreateDashboardTile(ctx context.Context, pg *pgxpool.Pool, appID, dashboardID uuid.UUID, tile NewDashboardTile) (created DashboardTile, err error) {
	ctx, span := startDashboardSpan(ctx, "dashboard.tile_create", appID, attribute.String("dashboard.id", dashboardID.String()))
	defer func() {
		endDashboardSpan(span, err, attribute.String("dashboard.tile_id", created.ID.String()))
	}()

	tx, err := pg.Begin(ctx)
	if err != nil {
		return DashboardTile{}, err
	}
	defer tx.Rollback(ctx)

	// Locking the dashboard row makes two tiles added at once count each
	// other against the tile limit.
	countStmt := sqlf.PostgreSQL.
		From("measure.dashboards").
		Select("(select count(*) from measure.dashboard_tiles where dashboard_id = dashboards.id)").
		Select("(select coalesce(max((layout->>'y')::int + (layout->>'h')::int), 0) from measure.dashboard_tiles where dashboard_id = dashboards.id)").
		Where("app_id = ?", appID).
		Where("id = ?", dashboardID).
		Clause("for update")
	defer countStmt.Close()

	var tileCount, nextY int
	err = tx.QueryRow(ctx, countStmt.String(), countStmt.Args()...).Scan(&tileCount, &nextY)
	if errors.Is(err, pgx.ErrNoRows) {
		return DashboardTile{}, ErrDashboardNotFound
	}
	if err != nil {
		return DashboardTile{}, fmt.Errorf("failed to read dashboard tiles: %w", err)
	}
	if tileCount >= MaxDashboardTiles {
		return DashboardTile{}, ErrDashboardTileLimit
	}

	position := DashboardTileLayout{X: 0, Y: nextY, W: newTileWidth, H: newTileHeight}
	if tile.Layout != nil {
		position = *tile.Layout
		layoutsStmt := sqlf.PostgreSQL.
			From("measure.dashboard_tiles").
			Select("layout").
			Where("dashboard_id = ?", dashboardID)
		defer layoutsStmt.Close()
		rows, err := tx.Query(ctx, layoutsStmt.String(), layoutsStmt.Args()...)
		if err != nil {
			return DashboardTile{}, fmt.Errorf("failed to read dashboard tiles: %w", err)
		}
		layouts, err := pgx.CollectRows(rows, pgx.RowTo[DashboardTileLayout])
		if err != nil {
			return DashboardTile{}, fmt.Errorf("failed to read dashboard tiles: %w", err)
		}
		if slices.ContainsFunc(layouts, position.overlaps) {
			return DashboardTile{}, ErrDashboardTileOverlap
		}
	}
	layout, err := json.Marshal(position)
	if err != nil {
		return DashboardTile{}, err
	}
	spec, err := tile.specJSON()
	if err != nil {
		return DashboardTile{}, err
	}
	insertStmt := sqlf.PostgreSQL.
		InsertInto("measure.dashboard_tiles").
		Set("dashboard_id", dashboardID).
		Set("name", strings.TrimSpace(tile.Name)).
		Set("description", strings.TrimSpace(tile.Description)).
		Set("spec", spec).
		Set("schema_version", dashboardTileSchemaVersion).
		Set("layout", string(layout)).
		Returning("id")
	defer insertStmt.Close()

	var tileID uuid.UUID
	if err := tx.QueryRow(ctx, insertStmt.String(), insertStmt.Args()...).Scan(&tileID); err != nil {
		return DashboardTile{}, fmt.Errorf("failed to create dashboard tile: %w", err)
	}
	if err := compactDashboardTiles(ctx, tx, dashboardID); err != nil {
		return DashboardTile{}, err
	}
	if err := touchDashboard(ctx, tx, dashboardID); err != nil {
		return DashboardTile{}, fmt.Errorf("failed to update dashboard: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return DashboardTile{}, err
	}

	return GetDashboardTile(ctx, pg, appID, dashboardID, tileID)
}

func GetDashboardTile(ctx context.Context, pg *pgxpool.Pool, appID, dashboardID, tileID uuid.UUID) (tile DashboardTile, err error) {
	ctx, span := startDashboardSpan(ctx, "dashboard.tile_get", appID,
		attribute.String("dashboard.id", dashboardID.String()),
		attribute.String("dashboard.tile_id", tileID.String()))
	defer func() {
		endDashboardSpan(span, err)
	}()

	stmt := selectDashboardTiles().
		Join("measure.dashboards", "dashboards.id = dashboard_tiles.dashboard_id").
		Where("dashboards.app_id = ?", appID).
		Where("dashboard_tiles.dashboard_id = ?", dashboardID).
		Where("dashboard_tiles.id = ?", tileID)
	defer stmt.Close()

	tile, err = scanDashboardTile(pg.QueryRow(ctx, stmt.String(), stmt.Args()...))
	if errors.Is(err, pgx.ErrNoRows) {
		return DashboardTile{}, ErrDashboardTileNotFound
	}
	if err != nil {
		return DashboardTile{}, fmt.Errorf("failed to get dashboard tile: %w", err)
	}
	return tile, nil
}

func UpdateDashboardTile(ctx context.Context, pg *pgxpool.Pool, appID, dashboardID, tileID uuid.UUID, draft DashboardTileDraft) (tile DashboardTile, err error) {
	ctx, span := startDashboardSpan(ctx, "dashboard.tile_update", appID,
		attribute.String("dashboard.id", dashboardID.String()),
		attribute.String("dashboard.tile_id", tileID.String()))
	defer func() {
		endDashboardSpan(span, err)
	}()

	spec, err := draft.specJSON()
	if err != nil {
		return DashboardTile{}, err
	}
	stmt := sqlf.PostgreSQL.
		Update("measure.dashboard_tiles").
		Set("name", strings.TrimSpace(draft.Name)).
		Set("description", strings.TrimSpace(draft.Description)).
		Set("spec", spec).
		Set("schema_version", dashboardTileSchemaVersion).
		SetExpr("updated_at", "now()").
		From("measure.dashboards").
		Where("dashboards.id = dashboard_tiles.dashboard_id").
		Where("dashboards.app_id = ?", appID).
		Where("dashboard_tiles.dashboard_id = ?", dashboardID).
		Where("dashboard_tiles.id = ?", tileID)
	defer stmt.Close()

	tx, err := pg.Begin(ctx)
	if err != nil {
		return DashboardTile{}, err
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		return DashboardTile{}, fmt.Errorf("failed to update dashboard tile: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return DashboardTile{}, ErrDashboardTileNotFound
	}
	if err := touchDashboard(ctx, tx, dashboardID); err != nil {
		return DashboardTile{}, fmt.Errorf("failed to update dashboard: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return DashboardTile{}, err
	}
	return GetDashboardTile(ctx, pg, appID, dashboardID, tileID)
}

func DeleteDashboardTile(ctx context.Context, pg *pgxpool.Pool, appID, dashboardID, tileID uuid.UUID) (err error) {
	ctx, span := startDashboardSpan(ctx, "dashboard.tile_delete", appID,
		attribute.String("dashboard.id", dashboardID.String()),
		attribute.String("dashboard.tile_id", tileID.String()))
	defer func() {
		endDashboardSpan(span, err)
	}()

	stmt := sqlf.PostgreSQL.
		DeleteFrom("measure.dashboard_tiles").
		Clause("using measure.dashboards").
		Where("dashboards.id = dashboard_tiles.dashboard_id").
		Where("dashboards.app_id = ?", appID).
		Where("dashboard_tiles.dashboard_id = ?", dashboardID).
		Where("dashboard_tiles.id = ?", tileID)
	defer stmt.Close()

	tx, err := pg.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	err = lockDashboard(ctx, tx, appID, dashboardID)
	if errors.Is(err, ErrDashboardNotFound) {
		return ErrDashboardTileNotFound
	}
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		return fmt.Errorf("failed to delete dashboard tile: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrDashboardTileNotFound
	}
	if err := compactDashboardTiles(ctx, tx, dashboardID); err != nil {
		return err
	}
	if err := touchDashboard(ctx, tx, dashboardID); err != nil {
		return fmt.Errorf("failed to update dashboard: %w", err)
	}
	return tx.Commit(ctx)
}

// SetDashboardLayout saves the position of every tile of a dashboard. It
// returns ErrDashboardLayoutTiles when the layout does not list each tile of
// the dashboard once, so a layout arranged before a teammate added or removed
// a tile does not drop that change.
func SetDashboardLayout(ctx context.Context, pg *pgxpool.Pool, appID, dashboardID uuid.UUID, layout DashboardLayout) (dashboard Dashboard, err error) {
	ctx, span := startDashboardSpan(ctx, "dashboard.set_layout", appID,
		attribute.String("dashboard.id", dashboardID.String()),
		attribute.Int("dashboard.tiles", len(layout.Tiles)))
	defer func() {
		endDashboardSpan(span, err)
	}()

	tx, err := pg.Begin(ctx)
	if err != nil {
		return Dashboard{}, err
	}
	defer tx.Rollback(ctx)

	if err := lockDashboard(ctx, tx, appID, dashboardID); err != nil {
		return Dashboard{}, err
	}

	tileIDsStmt := sqlf.PostgreSQL.
		From("measure.dashboard_tiles").
		Select("id").
		Where("dashboard_id = ?", dashboardID)
	defer tileIDsStmt.Close()

	rows, err := tx.Query(ctx, tileIDsStmt.String(), tileIDsStmt.Args()...)
	if err != nil {
		return Dashboard{}, fmt.Errorf("failed to read dashboard tiles: %w", err)
	}
	tileIDs, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return Dashboard{}, fmt.Errorf("failed to read dashboard tiles: %w", err)
	}
	positionIDs := make([]uuid.UUID, len(layout.Tiles))
	for i, position := range layout.Tiles {
		positionIDs[i] = position.ID
	}
	if !sameIDs(tileIDs, positionIDs) {
		return Dashboard{}, ErrDashboardLayoutTiles
	}

	positions := slices.Clone(layout.Tiles)
	compactDashboardLayout(positions)
	for _, position := range positions {
		encoded, err := json.Marshal(position.DashboardTileLayout)
		if err != nil {
			return Dashboard{}, err
		}
		stmt := sqlf.PostgreSQL.
			Update("measure.dashboard_tiles").
			Set("layout", string(encoded)).
			Where("id = ?", position.ID)
		_, err = tx.Exec(ctx, stmt.String(), stmt.Args()...)
		stmt.Close()
		if err != nil {
			return Dashboard{}, fmt.Errorf("failed to save dashboard layout: %w", err)
		}
	}
	if err := touchDashboard(ctx, tx, dashboardID); err != nil {
		return Dashboard{}, fmt.Errorf("failed to update dashboard: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Dashboard{}, err
	}
	return GetDashboard(ctx, pg, appID, dashboardID)
}

// SetDashboardPinned pins a dashboard after the app's other pinned
// dashboards, or unpins it. Pinning and unpinning are idempotent. Pinning
// returns ErrPinnedDashboardsFull when MaxPinnedDashboards other dashboards
// are pinned.
func SetDashboardPinned(ctx context.Context, pg *pgxpool.Pool, appID, dashboardID uuid.UUID, pinned bool) (dashboard Dashboard, err error) {
	ctx, span := startDashboardSpan(ctx, "dashboard.set_pinned", appID,
		attribute.String("dashboard.id", dashboardID.String()),
		attribute.Bool("dashboard.pinned", pinned))
	defer func() {
		endDashboardSpan(span, err)
	}()

	pinOrderStmt := sqlf.PostgreSQL.
		From("measure.dashboards").
		Select("pin_order").
		Where("app_id = ?", appID).
		Where("id = ?", dashboardID)
	defer pinOrderStmt.Close()

	countStmt := sqlf.PostgreSQL.
		From("measure.dashboards").
		Select("count(*)").
		Where("app_id = ?", appID).
		Where("pin_order is not null")
	defer countStmt.Close()

	stmt := sqlf.PostgreSQL.
		Update("measure.dashboards").
		Where("app_id = ?", appID).
		Where("id = ?", dashboardID)
	if pinned {
		stmt.SetExpr("pin_order", "(select coalesce(max(pin_order) + 1, 0) from measure.dashboards where app_id = ?)", appID)
	} else {
		stmt.SetExpr("pin_order", "null")
	}
	defer stmt.Close()

	err = withPinsLock(ctx, pg, dashboardPinsLockClass, "dashboard", appID, func(tx pgx.Tx) error {
		var pinOrder *int
		err := tx.QueryRow(ctx, pinOrderStmt.String(), pinOrderStmt.Args()...).Scan(&pinOrder)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrDashboardNotFound
		}
		if err != nil {
			return err
		}
		if pinned == (pinOrder != nil) {
			return nil
		}
		if pinned {
			var pins int
			if err := tx.QueryRow(ctx, countStmt.String(), countStmt.Args()...).Scan(&pins); err != nil {
				return err
			}
			if pins >= MaxPinnedDashboards {
				return ErrPinnedDashboardsFull
			}
		}
		_, err = tx.Exec(ctx, stmt.String(), stmt.Args()...)
		return err
	})
	if errors.Is(err, ErrPinnedDashboardsFull) || errors.Is(err, ErrDashboardNotFound) {
		return Dashboard{}, err
	}
	if err != nil {
		return Dashboard{}, fmt.Errorf("failed to set dashboard pinned: %w", err)
	}
	return GetDashboard(ctx, pg, appID, dashboardID)
}

// ReorderPinnedDashboards puts the app's pinned dashboards in the order of
// dashboardIDs. It returns ErrPinnedDashboardsChanged when dashboardIDs is not
// the app's current pinned set, so an order arranged before a teammate pinned
// or unpinned a dashboard does not undo that change.
func ReorderPinnedDashboards(ctx context.Context, pg *pgxpool.Pool, appID uuid.UUID, dashboardIDs []uuid.UUID) (dashboards []DashboardListItem, err error) {
	ctx, span := startDashboardSpan(ctx, "dashboard.reorder_pinned", appID, attribute.Int("dashboard.dashboards", len(dashboardIDs)))
	defer func() {
		endDashboardSpan(span, err)
	}()

	pinnedStmt := sqlf.PostgreSQL.
		From("measure.dashboards").
		Select("id").
		Where("app_id = ?", appID).
		Where("pin_order is not null")
	defer pinnedStmt.Close()

	// The ids go as strings and the query casts them, because pgx has no
	// encode plan for []uuid.UUID.
	reorderStmt := sqlf.PostgreSQL.
		Update("measure.dashboards").
		SetExpr("pin_order", "array_position(?::uuid[], id) - 1", uuid.UUIDs(dashboardIDs).Strings()).
		Where("app_id = ?", appID).
		Where("pin_order is not null")
	defer reorderStmt.Close()

	if err := withPinsLock(ctx, pg, dashboardPinsLockClass, "dashboard", appID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, pinnedStmt.String(), pinnedStmt.Args()...)
		if err != nil {
			return err
		}
		pinnedIDs, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		if !sameIDs(pinnedIDs, dashboardIDs) {
			return ErrPinnedDashboardsChanged
		}
		_, err = tx.Exec(ctx, reorderStmt.String(), reorderStmt.Args()...)
		return err
	}); err != nil {
		if errors.Is(err, ErrPinnedDashboardsChanged) {
			return nil, err
		}
		return nil, fmt.Errorf("failed to reorder pinned dashboards: %w", err)
	}
	return GetPinnedDashboards(ctx, pg, appID)
}

// dashboardTileMaxSeconds and dashboardTileMaxMemoryBytes set the maximum
// execution time and memory usage for each tile query. Queries that exceed
// either limit fail.
const (
	dashboardTileMaxSeconds     = 30
	dashboardTileMaxMemoryBytes = 1 << 30
)

// RunDashboardTileQuery runs a tile spec for an app and date range, applying
// the filter selected by the tile's controls. It returns a
// *DashboardTileSpecError if the spec cannot run, or a
// *dynamicquery.ValidationError if the filter is invalid.
func RunDashboardTileQuery(ctx context.Context, rch driver.Conn, teamID, appID uuid.UUID, spec DashboardTileSpec, controls *dynamicquery.ExprTree, from, to time.Time, timezone string) (result DashboardTileResult, err error) {
	ctx, span := startDashboardSpan(ctx, "dashboard.tile_query", appID, append(dashboardSpecAttributes(teamID, spec),
		attribute.Bool("dashboard.controls_filter", controls != nil),
		attribute.String("dashboard.from", from.Format(time.RFC3339)),
		attribute.String("dashboard.to", to.Format(time.RFC3339)),
		attribute.String("dashboard.timezone", timezone))...)
	defer func() {
		results := []attribute.KeyValue{attribute.Int("dashboard.rows", len(result.Rows))}
		if result.Bucket != nil {
			results = append(results,
				attribute.String("dashboard.bucket_unit", result.Bucket.Unit),
				attribute.Int("dashboard.bucket_size", result.Bucket.Size))
		}
		endDashboardSpan(span, err, results...)
	}()

	query, err := PrepareDashboardTileSpec(ctx, rch, teamID, appID, spec)
	if err != nil {
		return DashboardTileResult{}, err
	}
	if err := query.setControls(controls); err != nil {
		return DashboardTileResult{}, err
	}
	statements, err := query.statements(from, to, timezone)
	if err != nil {
		return DashboardTileResult{}, err
	}

	ctx = chquery.WithSettings(chquery.WithTeamScope(ctx, teamID), clickhouse.Settings{
		"max_execution_time": dashboardTileMaxSeconds,
		"max_memory_usage":   dashboardTileMaxMemoryBytes,
		// A group missing from one collection gets null for that collection's
		// values, preserving missing averages as null. transform_null_in lets
		// a null breakdown match its group in the groups filter.
		"join_use_nulls":    1,
		"transform_null_in": 1,
	})

	result = DashboardTileResult{Columns: query.resultColumns(), Bucket: statements.Bucket}
	rows, err := readDashboardTileRows(ctx, rch, "dashboard.tile_rows", statements.Rows)
	if err != nil {
		return DashboardTileResult{}, err
	}
	if !statements.WithTotal {
		result.Rows = rows
		return result, nil
	}
	result.Rows = [][]any{}
	for _, row := range rows {
		if row[0] == true {
			result.Total = row[2:]
			continue
		}
		result.Rows = append(result.Rows, row[1:])
	}
	return result, nil
}

func readDashboardTileRows(ctx context.Context, rch driver.Conn, spanName string, statement dashboardTileStatement) (result [][]any, err error) {
	ctx, span := tracer.Start(ctx, spanName)
	defer func() {
		endDashboardSpan(span, err, attribute.Int("dashboard.rows", len(result)))
	}()

	rows, err := rch.Query(ctx, statement.SQL, statement.Args...)
	if err != nil {
		return nil, fmt.Errorf("failed to run tile query: %w", err)
	}
	defer rows.Close()

	colTypes := rows.ColumnTypes()
	result = [][]any{}
	for rows.Next() {
		values := make([]any, len(colTypes))
		for i, colType := range colTypes {
			values[i] = reflect.New(colType.ScanType()).Interface()
		}
		if err := rows.Scan(values...); err != nil {
			return nil, fmt.Errorf("failed to scan tile query row: %w", err)
		}
		row := make([]any, len(values))
		for i, value := range values {
			row[i] = jsonValue(reflect.ValueOf(value).Elem())
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to run tile query: %w", err)
	}
	return result, nil
}

// jsonValue converts a scanned value to a form accepted by encoding/json.
// NaN and infinite floats become null so they do not invalidate the response.
func jsonValue(value reflect.Value) any {
	for value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}
	switch value.Kind() {
	case reflect.Float32, reflect.Float64:
		number := value.Float()
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return nil
		}
		return number
	}
	return value.Interface()
}

// fieldQueryCtx sets ClickHouse options for dashboard field and value queries.
// Release mode caches results for 5 minutes. Debug mode rejects queries that
// cannot use the table's primary key index. The log_comment identifies the
// query as a dashboard query and includes its name. Cached results can delay
// new fields and values by up to 5 minutes.
func fieldQueryCtx(ctx context.Context, teamID uuid.UUID, releaseMode, debugMode bool, queryName string) context.Context {
	lc := logcomment.New(2)
	settings := clickhouse.Settings{
		"log_comment":       lc.MustPut(logcomment.Root, logcomment.Dashboards).String(),
		"use_query_cache":   releaseMode,
		"query_cache_ttl":   int((5 * time.Minute).Seconds()),
		"force_primary_key": debugMode,
	}
	return chquery.WithSettings(chquery.WithTeamScope(ctx, teamID), logcomment.Put(settings, lc, logcomment.Name, queryName))
}

// DashboardTileChartType is the chart that a tile draws. The suffix specifies
// the grouping: _time groups by the time bucket and the breakdowns, and
// _categorical groups by the breakdowns only.
type DashboardTileChartType string

const (
	dashboardChartLineTime                DashboardTileChartType = "line_time"
	dashboardChartBarClusteredTime        DashboardTileChartType = "bar_clustered_time"
	dashboardChartBarStackedTime          DashboardTileChartType = "bar_stacked_time"
	dashboardChartBarClusteredCategorical DashboardTileChartType = "bar_clustered_categorical"
	dashboardChartBarStackedCategorical   DashboardTileChartType = "bar_stacked_categorical"
	dashboardChartPieCategorical          DashboardTileChartType = "pie_categorical"
	dashboardChartTableCategorical        DashboardTileChartType = "table_categorical"
	dashboardChartStat                    DashboardTileChartType = "stat"
	dashboardChartStatSparkline           DashboardTileChartType = "stat_sparkline"
)

var dashboardChartTypes = []DashboardTileChartType{
	dashboardChartLineTime, dashboardChartBarClusteredTime, dashboardChartBarStackedTime,
	dashboardChartBarClusteredCategorical, dashboardChartBarStackedCategorical, dashboardChartPieCategorical, dashboardChartTableCategorical,
	dashboardChartStat, dashboardChartStatSparkline,
}

// groupsByTime reports whether the chart's rows are time buckets.
func (chartType DashboardTileChartType) groupsByTime() bool {
	switch chartType {
	case dashboardChartLineTime, dashboardChartBarClusteredTime, dashboardChartBarStackedTime:
		return true
	}
	return false
}

// dashboardTileSchemaVersion identifies the spec format stored with each tile.
// Increment it when an incompatible format change requires older specs to be
// converted when read.
const dashboardTileSchemaVersion = 1

// DashboardTileSpec is the query of a dashboard tile. The spec uses public
// collection and field names, so a change to the stored columns does not break
// saved tiles.
type DashboardTileSpec struct {
	ChartType    DashboardTileChartType     `json:"chart_type"`
	Calculations []DashboardTileCalculation `json:"calculations"`
	Formulas     []DashboardTileFormula     `json:"formulas,omitempty"`
	Filters      *dynamicquery.ExprTree     `json:"filters,omitempty"`
	Breakdowns   []string                   `json:"breakdowns,omitempty"`
	Granularity  int                        `json:"granularity,omitempty"`
	Orders       []DashboardTileOrder       `json:"orders,omitempty"`
	Limit        int                        `json:"limit,omitempty"`
	Havings      []DashboardTileHaving      `json:"havings,omitempty"`
	Controls     []string                   `json:"controls,omitempty"`
}

// ParseDashboardTileSpec reads a spec from JSON. A field that the spec does not
// have is an error, so a misspelled field does not go unseen.
func ParseDashboardTileSpec(text []byte) (DashboardTileSpec, error) {
	if len(bytes.TrimSpace(text)) == 0 {
		return DashboardTileSpec{}, dashboardTileSpecErrorf("spec is empty; give the spec of the tile as JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(text))
	decoder.DisallowUnknownFields()
	var spec DashboardTileSpec
	if err := decoder.Decode(&spec); err != nil {
		if field, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
			return DashboardTileSpec{}, dashboardTileSpecErrorf("spec has an unknown field %s", field)
		}
		return DashboardTileSpec{}, dashboardTileSpecErrorf("spec is not valid JSON: %s", strings.TrimPrefix(err.Error(), "json: "))
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return DashboardTileSpec{}, dashboardTileSpecErrorf("spec has text after the JSON object")
	}
	return spec, nil
}

// DashboardTileCalculation is one aggregate over one collection.
type DashboardTileCalculation struct {
	Name       string                 `json:"name"`
	Collection string                 `json:"collection"`
	Op         DashboardTileOp        `json:"op"`
	Field      string                 `json:"field,omitempty"`
	Where      *dynamicquery.ExprTree `json:"where,omitempty"`
	Label      *DashboardTileLabel    `json:"label,omitempty"`
	Decimals   *int                   `json:"decimals,omitempty"`
}

// DashboardTileFormula combines calculations with arithmetic.
type DashboardTileFormula struct {
	Name       string              `json:"name"`
	Expression string              `json:"expression"`
	Unit       DashboardUnit       `json:"unit,omitempty"`
	Label      *DashboardTileLabel `json:"label,omitempty"`
	Decimals   *int                `json:"decimals,omitempty"`
}

// DashboardTileLabel is text that the dashboard shows before or after a number.
type DashboardTileLabel struct {
	Text     string `json:"text"`
	Position string `json:"position"`
}

type DashboardTileOrder struct {
	By        string `json:"by"`
	Direction string `json:"direction"`
}

type DashboardTileHaving struct {
	By       string                `json:"by"`
	Operator dynamicquery.Operator `json:"operator"`
	Value    float64               `json:"value"`
}

// DashboardTileOp is the aggregate of a calculation.
type DashboardTileOp string

const (
	dashboardOpCount         DashboardTileOp = "count"
	dashboardOpCountDistinct DashboardTileOp = "count_distinct"
	dashboardOpSum           DashboardTileOp = "sum"
	dashboardOpAvg           DashboardTileOp = "avg"
	dashboardOpMin           DashboardTileOp = "min"
	dashboardOpMax           DashboardTileOp = "max"
	dashboardOpP50           DashboardTileOp = "p50"
	dashboardOpP75           DashboardTileOp = "p75"
	dashboardOpP90           DashboardTileOp = "p90"
	dashboardOpP95           DashboardTileOp = "p95"
	dashboardOpP99           DashboardTileOp = "p99"
)

var dashboardTileOps = []DashboardTileOp{dashboardOpCount, dashboardOpCountDistinct, dashboardOpSum, dashboardOpAvg, dashboardOpMin, dashboardOpMax, dashboardOpP50, dashboardOpP75, dashboardOpP90, dashboardOpP95, dashboardOpP99}

var dashboardQuantiles = map[DashboardTileOp]string{
	dashboardOpP50: "0.5",
	dashboardOpP75: "0.75",
	dashboardOpP90: "0.9",
	dashboardOpP95: "0.95",
	dashboardOpP99: "0.99",
}

// usesUnit reports whether the op's result is in the unit of its field. A
// count counts rows or values, so it has no unit.
func (op DashboardTileOp) usesUnit() bool {
	return op != dashboardOpCount && op != dashboardOpCountDistinct
}

// zeroWhenMissing reports whether a group that has no rows in the collection
// gets 0 for the op. The other ops get null.
func (op DashboardTileOp) zeroWhenMissing() bool {
	return op == dashboardOpCount || op == dashboardOpCountDistinct || op == dashboardOpSum
}

// DashboardTileSpecError is a spec that cannot run. Its message tells the
// author what to change.
type DashboardTileSpecError struct {
	Message string
}

func (e *DashboardTileSpecError) Error() string {
	return e.Message
}

func dashboardTileSpecErrorf(format string, args ...any) error {
	return &DashboardTileSpecError{Message: fmt.Sprintf(format, args...)}
}

var dashboardNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// The attribute names that the SDKs accept. A custom field name goes into
// the field SQL as text, so other names are refused.
var dashboardCustomNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,256}$`)

const maxDashboardDecimals = 6

// The series limits of the charts. A time chart draws one series for each
// group and value, and a bar chart one bar.
const (
	maxDashboardTimeSeries = 50
	maxDashboardBars       = 25
	maxDashboardSlices     = 25
	defaultDashboardRows   = 100
	maxDashboardRows       = 1000
)

var dashboardHavingOperators = []dynamicquery.Operator{
	dynamicquery.OperatorEq, dynamicquery.OperatorNeq, dynamicquery.OperatorGt,
	dynamicquery.OperatorGte, dynamicquery.OperatorLt, dynamicquery.OperatorLte,
}

// dashboardTileQuery is a spec that passed validation, with the custom fields
// of the app that it uses.
type dashboardTileQuery struct {
	spec        DashboardTileSpec
	teamID      uuid.UUID
	appID       uuid.UUID
	collections []*DashboardCollection
	formulas    []*dashboardFormulaNode
	limit       int

	// custom holds the resolved custom fields of each collection, by name.
	custom map[string]map[string]dashboardCollectionField

	// controls is the condition of the picked control values. Nil when no
	// values are picked.
	controls *dynamicquery.ExprTree
}

// PrepareDashboardTileSpec validates a tile spec for an app. It reads the app's
// user-defined attributes to determine the types of custom fields used by
// the spec. It returns a *DashboardTileSpecError if the spec cannot run.
func PrepareDashboardTileSpec(ctx context.Context, rch driver.Conn, teamID, appID uuid.UUID, spec DashboardTileSpec) (query *dashboardTileQuery, err error) {
	ctx, span := startDashboardSpan(ctx, "dashboard.tile_prepare", appID, dashboardSpecAttributes(teamID, spec)...)
	defer func() {
		endDashboardSpan(span, err)
	}()

	query = &dashboardTileQuery{spec: spec, teamID: teamID, appID: appID, custom: map[string]map[string]dashboardCollectionField{}}
	if err := query.checkStructure(); err != nil {
		return nil, err
	}
	if err := query.resolveCustomFields(chquery.WithTeamScope(ctx, teamID), rch); err != nil {
		return nil, err
	}
	if err := query.checkFields(); err != nil {
		return nil, err
	}
	return query, nil
}

// valueCount is the number of values that the chart shows: the formulas, or
// the calculations when there are no formulas.
func (q *dashboardTileQuery) valueCount() int {
	if len(q.spec.Formulas) > 0 {
		return len(q.spec.Formulas)
	}
	return len(q.spec.Calculations)
}

// checkStructure checks the parts of the spec that do not depend on the
// app's data.
func (q *dashboardTileQuery) checkStructure() error {
	spec := q.spec
	if !slices.Contains(dashboardChartTypes, spec.ChartType) {
		return dashboardTileSpecErrorf("chart_type must be one of %s, got %q", joinQuoted(dashboardChartTypes), spec.ChartType)
	}
	if len(spec.Calculations) == 0 {
		return dashboardTileSpecErrorf("calculations must have at least one calculation")
	}

	names := map[string]string{}
	addName := func(name, kind string) error {
		if other, taken := names[name]; taken {
			return dashboardTileSpecErrorf("%s %q has the same name as a %s; each calculation, formula and breakdown needs its own name", kind, name, other)
		}
		names[name] = kind
		return nil
	}

	for i, calc := range spec.Calculations {
		if !dashboardNamePattern.MatchString(calc.Name) {
			return dashboardTileSpecErrorf("calculations[%d].name must start with a lowercase letter and have only lowercase letters, digits and _, up to 64 characters, got %q", i, calc.Name)
		}
		if err := addName(calc.Name, "calculation"); err != nil {
			return err
		}
		collection, ok := FindDashboardCollection(calc.Collection)
		if !ok {
			return dashboardTileSpecErrorf("calculation %q has an unknown collection %q; use one of %s", calc.Name, calc.Collection, strings.Join(dashboardCollectionNames(dashboardCollections), ", "))
		}
		if !slices.Contains(q.collections, collection) {
			q.collections = append(q.collections, collection)
		}
		if !slices.Contains(dashboardTileOps, calc.Op) {
			return dashboardTileSpecErrorf("calculation %q has an unknown op %q; use one of %s", calc.Name, calc.Op, joinQuoted(dashboardTileOps))
		}
		if calc.Op == dashboardOpCount && calc.Field != "" {
			return dashboardTileSpecErrorf("calculation %q uses count, which counts rows and takes no field; remove the field or use count_distinct", calc.Name)
		}
		if calc.Op != dashboardOpCount && calc.Field == "" {
			return dashboardTileSpecErrorf("calculation %q uses %s, which needs a field", calc.Name, calc.Op)
		}
		if err := checkDashboardFormat(fmt.Sprintf("calculation %q", calc.Name), calc.Label, calc.Decimals); err != nil {
			return err
		}
	}

	for i, formula := range spec.Formulas {
		if !dashboardNamePattern.MatchString(formula.Name) {
			return dashboardTileSpecErrorf("formulas[%d].name must start with a lowercase letter and have only lowercase letters, digits and _, up to 64 characters, got %q", i, formula.Name)
		}
		if err := addName(formula.Name, "formula"); err != nil {
			return err
		}
		node, err := parseDashboardFormula(formula.Expression)
		if err != nil {
			return dashboardTileSpecErrorf("formula %q %s", formula.Name, err)
		}
		for _, reference := range node.references() {
			if !slices.ContainsFunc(spec.Calculations, func(calc DashboardTileCalculation) bool { return calc.Name == reference }) {
				return dashboardTileSpecErrorf("formula %q uses $%s, which is not a calculation; a formula can use calculations only", formula.Name, reference)
			}
		}
		q.formulas = append(q.formulas, node)
		if formula.Unit != "" && !slices.Contains(dashboardUnits, formula.Unit) {
			return dashboardTileSpecErrorf("formula %q has unit %q; use one of %s, or a label for another unit", formula.Name, formula.Unit, joinQuoted(dashboardUnits))
		}
		if err := checkDashboardFormat(fmt.Sprintf("formula %q", formula.Name), formula.Label, formula.Decimals); err != nil {
			return err
		}
	}

	for _, breakdown := range spec.Breakdowns {
		if err := addName(breakdown, "breakdown"); err != nil {
			return err
		}
	}

	valueNames := func() []string {
		valueNames := []string{}
		for _, calc := range spec.Calculations {
			valueNames = append(valueNames, calc.Name)
		}
		for _, formula := range spec.Formulas {
			valueNames = append(valueNames, formula.Name)
		}
		return valueNames
	}()

	for _, order := range spec.Orders {
		if _, ok := names[order.By]; !ok {
			return dashboardTileSpecErrorf("orders by %q, which is not a calculation, a formula or a breakdown", order.By)
		}
		if order.Direction != "asc" && order.Direction != "desc" {
			return dashboardTileSpecErrorf("the order by %q has direction %q; use \"asc\" or \"desc\"", order.By, order.Direction)
		}
	}
	for _, having := range spec.Havings {
		if !slices.Contains(valueNames, having.By) {
			return dashboardTileSpecErrorf("havings by %q, which is not a calculation or a formula", having.By)
		}
		if !slices.Contains(dashboardHavingOperators, having.Operator) {
			return dashboardTileSpecErrorf("the having on %q has operator %q; use one of %s", having.By, having.Operator, joinQuoted(dashboardHavingOperators))
		}
	}

	if err := q.checkShape(); err != nil {
		return err
	}
	return q.checkLimit()
}

func checkDashboardFormat(owner string, label *DashboardTileLabel, decimals *int) error {
	if label != nil {
		if label.Position != "before" && label.Position != "after" {
			return dashboardTileSpecErrorf("%s has a label with position %q; use \"before\" or \"after\"", owner, label.Position)
		}
		if label.Text == "" || utf8.RuneCountInString(label.Text) > 64 {
			return dashboardTileSpecErrorf("%s has a label text that must have 1 to 64 characters", owner)
		}
	}
	if decimals != nil && (*decimals < 0 || *decimals > maxDashboardDecimals) {
		return dashboardTileSpecErrorf("%s has decimals %d; use a whole number from 0 to %d", owner, *decimals, maxDashboardDecimals)
	}
	return nil
}

// checkShape checks the number of values and breakdowns that the chart type
// can show.
func (q *dashboardTileQuery) checkShape() error {
	spec := q.spec
	values := q.valueCount()
	breakdowns := len(spec.Breakdowns)
	switch spec.ChartType {
	case dashboardChartStat, dashboardChartStatSparkline:
		if values != 1 {
			return dashboardTileSpecErrorf("%s shows one value, but the spec has %d; use one calculation, or one formula", spec.ChartType, values)
		}
		if breakdowns > 0 {
			return dashboardTileSpecErrorf("%s shows one number for the date range and cannot have breakdowns", spec.ChartType)
		}
	case dashboardChartPieCategorical:
		if values != 1 {
			return dashboardTileSpecErrorf("pie_categorical shows one value, but the spec has %d; use one calculation, or one formula", values)
		}
		if breakdowns == 0 {
			return dashboardTileSpecErrorf("pie_categorical needs at least one breakdown, so each group is a slice")
		}
	}
	if spec.Granularity != 0 {
		if !spec.ChartType.groupsByTime() && spec.ChartType != dashboardChartStatSparkline {
			return dashboardTileSpecErrorf("granularity applies to time charts and stat_sparkline only; remove it from the %s spec", spec.ChartType)
		}
		if spec.Granularity < dashboardMinute || spec.Granularity%dashboardMinute != 0 {
			return dashboardTileSpecErrorf("granularity is the bucket size in seconds and must be a multiple of 60")
		}
	}
	return nil
}

// checkLimit checks limit against the series that the chart can draw and
// sets the limit that the query uses.
func (q *dashboardTileQuery) checkLimit() error {
	spec := q.spec
	values := q.valueCount()
	maxGroups := 0
	unit := ""
	switch spec.ChartType {
	case dashboardChartStat, dashboardChartStatSparkline:
		if spec.Limit != 0 {
			return dashboardTileSpecErrorf("%s shows one value and does not use limit; remove it", spec.ChartType)
		}
		return nil
	case dashboardChartLineTime, dashboardChartBarClusteredTime, dashboardChartBarStackedTime:
		maxGroups, unit = maxDashboardTimeSeries/values, fmt.Sprintf("%d series", maxDashboardTimeSeries)
	case dashboardChartBarClusteredCategorical, dashboardChartBarStackedCategorical:
		maxGroups, unit = maxDashboardBars/values, fmt.Sprintf("%d bars", maxDashboardBars)
	case dashboardChartPieCategorical:
		maxGroups, unit = maxDashboardSlices, fmt.Sprintf("%d slices", maxDashboardSlices)
	case dashboardChartTableCategorical:
		if spec.Limit < 0 || spec.Limit > maxDashboardRows {
			return dashboardTileSpecErrorf("limit of table_categorical must be from 1 to %d", maxDashboardRows)
		}
		q.limit = spec.Limit
		if q.limit == 0 {
			q.limit = defaultDashboardRows
		}
		return nil
	}
	if maxGroups == 0 {
		return dashboardTileSpecErrorf("%s can draw %s, and %d values do not fit; use fewer calculations or formulas", spec.ChartType, unit, values)
	}
	if spec.Limit < 0 || spec.Limit > maxGroups {
		return dashboardTileSpecErrorf("%s can draw %s; with %d values, limit must be from 1 to %d", spec.ChartType, unit, values, maxGroups)
	}
	q.limit = spec.Limit
	if q.limit == 0 {
		q.limit = maxGroups
	}
	return nil
}

// customNames lists the custom field names that the spec uses with each
// collection.
func (q *dashboardTileQuery) customNames() map[*DashboardCollection][]string {
	byCollection := map[*DashboardCollection][]string{}
	add := func(collection *DashboardCollection, name string) {
		if strings.HasPrefix(name, dynamicquery.CustomKeyPrefix) && !slices.Contains(byCollection[collection], name) {
			byCollection[collection] = append(byCollection[collection], name)
		}
	}
	shared := slices.Concat(q.spec.Breakdowns, q.spec.Controls, dashboardTreeKeys(q.spec.Filters))
	for _, collection := range q.collections {
		for _, name := range shared {
			add(collection, name)
		}
	}
	for _, calc := range q.spec.Calculations {
		collection, _ := FindDashboardCollection(calc.Collection)
		add(collection, calc.Field)
		for _, name := range dashboardTreeKeys(calc.Where) {
			add(collection, name)
		}
	}
	return byCollection
}

// resolveCustomFields reads the types of the custom fields that the spec
// uses. A name that the app did not report stays unresolved, and the field
// checks report it as unknown.
func (q *dashboardTileQuery) resolveCustomFields(ctx context.Context, rch driver.Conn) error {
	byCollection := q.customNames()
	cache := map[*dynamicquery.CustomKeySource][]dynamicquery.Field{}
	for collection, names := range byCollection {
		resolved := map[string]dashboardCollectionField{}
		q.custom[collection.Name] = resolved
		if !collection.hasCustomFields() {
			continue
		}
		for _, name := range names {
			if !dashboardCustomNamePattern.MatchString(strings.TrimPrefix(name, dynamicquery.CustomKeyPrefix)) {
				return dashboardTileSpecErrorf("field %q is not a valid custom field name; attribute names have letters, digits, - and _", name)
			}
		}
		fields, cached := cache[collection.CustomKeySource]
		if !cached {
			var err error
			fields, err = collection.CustomKeySource.FetchFieldsByName(ctx, rch, q.teamID, q.appID, dashboardCustomRawNames(byCollection))
			if err != nil {
				return err
			}
			cache[collection.CustomKeySource] = fields
		}
		for _, field := range fields {
			if slices.Contains(names, field.Name) {
				resolved[field.Name] = dashboardCustomField(field)
			}
		}
	}
	return nil
}

func dashboardCustomRawNames(byCollection map[*DashboardCollection][]string) []string {
	rawNames := []string{}
	for _, names := range byCollection {
		for _, name := range names {
			rawName := strings.TrimPrefix(name, dynamicquery.CustomKeyPrefix)
			if !slices.Contains(rawNames, rawName) {
				rawNames = append(rawNames, rawName)
			}
		}
	}
	return rawNames
}

// field finds a field of the collection, custom fields included.
func (q *dashboardTileQuery) field(collection *DashboardCollection, name string) (dashboardCollectionField, bool, error) {
	if field, ok := q.custom[collection.Name][name]; ok {
		return field, true, nil
	}
	return collection.field(name)
}

// sharedField finds a field that each collection of the query has.
func (q *dashboardTileQuery) sharedField(use, name string) (dashboardCollectionField, error) {
	var found dashboardCollectionField
	for i, collection := range q.collections {
		field, ok, err := q.field(collection, name)
		if err != nil {
			return dashboardCollectionField{}, err
		}
		if !ok {
			if len(q.collections) > 1 {
				return dashboardCollectionField{}, dashboardTileSpecErrorf("%s use field %q, which collection %q does not have; with more than one collection, %s can use only the fields that each collection has", use, name, collection.Name, use)
			}
			return dashboardCollectionField{}, dashboardTileSpecErrorf("%s use field %q, which collection %q does not have", use, name, collection.Name)
		}
		if i == 0 {
			found = field
		} else if field.ValueType != found.ValueType {
			return dashboardCollectionField{}, dashboardTileSpecErrorf("%s use field %q, which has a different type in collection %q; with more than one collection, %s can use only fields that have the same type in every collection", use, name, collection.Name, use)
		}
	}
	return found, nil
}

// checkFields checks each use of a field against the collections.
func (q *dashboardTileQuery) checkFields() error {
	spec := q.spec
	for _, calc := range spec.Calculations {
		collection, _ := FindDashboardCollection(calc.Collection)
		if calc.Field != "" {
			field, ok, err := q.field(collection, calc.Field)
			if err != nil {
				return err
			}
			if !ok {
				return dashboardTileSpecErrorf("calculation %q uses field %q, which collection %q does not have", calc.Name, calc.Field, collection.Name)
			}
			switch {
			case calc.Op == dashboardOpCountDistinct:
				if field.Expr == "" {
					return dashboardTileSpecErrorf("calculation %q cannot count the values of field %q, which only filters can use", calc.Name, calc.Field)
				}
			case !field.Calculate:
				return dashboardTileSpecErrorf("calculation %q uses %s on field %q, which is not a number that calculations can use; use count_distinct, or a number field", calc.Name, calc.Op, calc.Field)
			}
		}
		if calc.Where != nil {
			if err := q.checkTree(fmt.Sprintf("the where of calculation %q", calc.Name), calc.Where, []*DashboardCollection{collection}); err != nil {
				return err
			}
		}
	}

	for _, breakdown := range spec.Breakdowns {
		field, err := q.sharedField("breakdowns", breakdown)
		if err != nil {
			return err
		}
		if !field.Breakdown {
			return dashboardTileSpecErrorf("breakdowns use field %q, which breakdowns cannot group by", breakdown)
		}
	}

	if spec.Filters != nil {
		if err := q.checkTree("filters", spec.Filters, q.collections); err != nil {
			return err
		}
	}

	seen := map[string]bool{}
	for _, name := range spec.Controls {
		if seen[name] {
			return dashboardTileSpecErrorf("controls list %q more than once", name)
		}
		seen[name] = true
		for _, collection := range q.collections {
			field, ok, err := q.field(collection, name)
			if err != nil {
				return err
			}
			if !ok {
				return dashboardTileSpecErrorf("controls use field %q, which collection %q does not have", name, collection.Name)
			}
			if !field.canBeControl() {
				return dashboardTileSpecErrorf("controls use field %q, which has no values to pick from; a control needs fixed values or suggestions", name)
			}
		}
	}
	return nil
}

// checkTree checks a filter tree against each of the collections.
func (q *dashboardTileQuery) checkTree(use string, tree *dynamicquery.ExprTree, collections []*DashboardCollection) error {
	keys := dashboardTreeKeys(tree)
	for _, collection := range collections {
		fields := map[string]dynamicquery.Field{}
		for _, key := range keys {
			field, ok, err := q.field(collection, key)
			if err != nil {
				return err
			}
			if !ok {
				if len(collections) > 1 {
					return dashboardTileSpecErrorf("%s use field %q, which collection %q does not have; with more than one collection, %s can use only the fields that each collection has", use, key, collection.Name, use)
				}
				return dashboardTileSpecErrorf("%s use field %q, which collection %q does not have", use, key, collection.Name)
			}
			fields[key] = field.Field
		}
		if err := dynamicquery.ValidateFilterExpr(tree, fields); err != nil {
			return dashboardTileSpecErrorf("%s: %s", use, err)
		}
	}
	return nil
}

// dashboardTreeKeys lists the field names of a filter tree's conditions.
func dashboardTreeKeys(tree *dynamicquery.ExprTree) []string {
	if tree == nil {
		return nil
	}
	if tree.Condition != nil {
		return []string{tree.Condition.KeyName}
	}
	keys := []string{}
	for i := range tree.Children {
		for _, key := range dashboardTreeKeys(&tree.Children[i]) {
			if !slices.Contains(keys, key) {
				keys = append(keys, key)
			}
		}
	}
	return keys
}

// setControls sets the filter selected by the tile's controls. The filter can
// use only fields listed in the spec's controls.
func (q *dashboardTileQuery) setControls(tree *dynamicquery.ExprTree) error {
	q.controls = nil
	if tree == nil {
		return nil
	}
	if issues := q.controlIssues(tree); len(issues) > 0 {
		return &dynamicquery.ValidationError{Issues: issues}
	}
	for _, collection := range q.collections {
		fields := map[string]dynamicquery.Field{}
		for _, name := range q.spec.Controls {
			field, ok, err := q.field(collection, name)
			if err != nil {
				return err
			}
			if ok {
				fields[name] = field.Field
			}
		}
		if err := dynamicquery.ValidateFilterExpr(tree, fields); err != nil {
			return err
		}
	}
	q.controls = tree
	return nil
}

func (q *dashboardTileQuery) controlIssues(tree *dynamicquery.ExprTree) []dynamicquery.FilterExprIssue {
	if tree.Condition == nil {
		var issues []dynamicquery.FilterExprIssue
		for i := range tree.Children {
			issues = append(issues, q.controlIssues(&tree.Children[i])...)
		}
		return issues
	}
	name := tree.Condition.KeyName
	if slices.Contains(q.spec.Controls, name) {
		return nil
	}
	message := fmt.Sprintf("Field %q is not one of the tile's controls; this tile has no controls, so it cannot be narrowed", name)
	if len(q.spec.Controls) > 0 {
		message = fmt.Sprintf("Field %q is not one of the tile's controls; use only these fields: %s", name, joinQuoted(q.spec.Controls))
	}
	return []dynamicquery.FilterExprIssue{{
		Message: message,
		Span:    &dynamicquery.TextSpan{Start: tree.Condition.TextPosition, End: tree.Condition.TextEnd},
	}}
}

func joinQuoted[T ~string](values []T) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = fmt.Sprintf("%q", value)
	}
	return strings.Join(quoted, ", ")
}

// dashboardFormulaNode is one node of a parsed formula: a number, a reference
// to a calculation, a negation or a binary operation.
type dashboardFormulaNode struct {
	number      string
	reference   string
	operator    byte
	left, right *dashboardFormulaNode
}

const maxDashboardFormulaLength = 1000

// parseDashboardFormula reads an expression of numbers, $name references, + - *
// / and parentheses.
//
//	expression = term { ("+" | "-") term }
//	term       = factor { ("*" | "/") factor }
//	factor     = "-" factor | "(" expression ")" | number | "$" name
func parseDashboardFormula(text string) (*dashboardFormulaNode, error) {
	if len(text) > maxDashboardFormulaLength {
		return nil, fmt.Errorf("is longer than %d characters", maxDashboardFormulaLength)
	}
	p := &dashboardFormulaParser{text: text}
	p.skipSpace()
	if p.done() {
		return nil, fmt.Errorf("is empty")
	}
	node, err := p.expression(0)
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	if !p.done() {
		return nil, fmt.Errorf("has an unexpected %q at position %d", p.text[p.pos], p.pos)
	}
	return node, nil
}

type dashboardFormulaParser struct {
	text string
	pos  int
}

// maxDashboardFormulaDepth limits the nesting of parentheses and negations.
const maxDashboardFormulaDepth = 32

func (p *dashboardFormulaParser) done() bool { return p.pos >= len(p.text) }

func (p *dashboardFormulaParser) skipSpace() {
	for !p.done() && unicode.IsSpace(rune(p.text[p.pos])) {
		p.pos++
	}
}

func (p *dashboardFormulaParser) expression(depth int) (*dashboardFormulaNode, error) {
	left, err := p.term(depth)
	if err != nil {
		return nil, err
	}
	for {
		p.skipSpace()
		if p.done() || (p.text[p.pos] != '+' && p.text[p.pos] != '-') {
			return left, nil
		}
		operator := p.text[p.pos]
		p.pos++
		right, err := p.term(depth)
		if err != nil {
			return nil, err
		}
		left = &dashboardFormulaNode{operator: operator, left: left, right: right}
	}
}

func (p *dashboardFormulaParser) term(depth int) (*dashboardFormulaNode, error) {
	left, err := p.factor(depth)
	if err != nil {
		return nil, err
	}
	for {
		p.skipSpace()
		if p.done() || (p.text[p.pos] != '*' && p.text[p.pos] != '/') {
			return left, nil
		}
		operator := p.text[p.pos]
		p.pos++
		right, err := p.factor(depth)
		if err != nil {
			return nil, err
		}
		left = &dashboardFormulaNode{operator: operator, left: left, right: right}
	}
}

func (p *dashboardFormulaParser) factor(depth int) (*dashboardFormulaNode, error) {
	if depth > maxDashboardFormulaDepth {
		return nil, fmt.Errorf("nests deeper than %d levels", maxDashboardFormulaDepth)
	}
	p.skipSpace()
	if p.done() {
		return nil, fmt.Errorf("ends where a number, a $name or ( is expected")
	}
	switch c := p.text[p.pos]; {
	case c == '-':
		p.pos++
		operand, err := p.factor(depth + 1)
		if err != nil {
			return nil, err
		}
		return &dashboardFormulaNode{operator: 'n', left: operand}, nil
	case c == '(':
		p.pos++
		node, err := p.expression(depth + 1)
		if err != nil {
			return nil, err
		}
		p.skipSpace()
		if p.done() || p.text[p.pos] != ')' {
			return nil, fmt.Errorf("has a ( at position %d without a )", p.pos)
		}
		p.pos++
		return node, nil
	case c == '$':
		p.pos++
		start := p.pos
		for !p.done() && isDashboardFormulaNameChar(p.text[p.pos]) {
			p.pos++
		}
		if p.pos == start {
			return nil, fmt.Errorf("has a $ at position %d without a calculation name", start-1)
		}
		return &dashboardFormulaNode{reference: p.text[start:p.pos]}, nil
	case c >= '0' && c <= '9' || c == '.':
		start := p.pos
		for !p.done() && (p.text[p.pos] >= '0' && p.text[p.pos] <= '9' || p.text[p.pos] == '.') {
			p.pos++
		}
		number := p.text[start:p.pos]
		if _, err := strconv.ParseFloat(number, 64); err != nil {
			return nil, fmt.Errorf("has a number %q that is not valid", number)
		}
		return &dashboardFormulaNode{number: number}, nil
	default:
		return nil, fmt.Errorf("has an unexpected %q at position %d", c, p.pos)
	}
}

func isDashboardFormulaNameChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_'
}

// references lists the calculation names that the formula uses.
func (node *dashboardFormulaNode) references() []string {
	if node == nil {
		return nil
	}
	if node.reference != "" {
		return []string{node.reference}
	}
	return append(node.left.references(), node.right.references()...)
}

// sql writes the formula with each reference replaced by column(name). A
// division by zero gives null, so the chart shows a gap.
func (node *dashboardFormulaNode) sql(column func(name string) string) string {
	switch {
	case node.number != "":
		return "toFloat64(" + node.number + ")"
	case node.reference != "":
		return column(node.reference)
	case node.operator == 'n':
		return "(-" + node.left.sql(column) + ")"
	case node.operator == '/':
		return "(" + node.left.sql(column) + " / nullIf(" + node.right.sql(column) + ", 0))"
	}
	return "(" + node.left.sql(column) + " " + string(node.operator) + " " + node.right.sql(column) + ")"
}

// DashboardUnit is the unit of a field's values. The dashboard formats the
// values of a field with a unit.
type DashboardUnit string

const (
	dashboardUnitMilliseconds DashboardUnit = "milliseconds"
	dashboardUnitKibibytes    DashboardUnit = "kibibytes"
)

var dashboardUnits = []DashboardUnit{dashboardUnitMilliseconds, dashboardUnitKibibytes}

// dashboardCollectionField is one field that a query can use.
type dashboardCollectionField struct {
	dynamicquery.Field
	Label       string
	Description string
	Unit        DashboardUnit

	// Group names the section that contains this field in the field list.
	Group string

	// Breakdown says whether breakdowns can group by the field. Calculate
	// says whether the number ops can aggregate it.
	Breakdown bool
	Calculate bool

	// Expr is the field's SQL on the collection's table. A field that only
	// filters through Predicates has no Expr.
	Expr            string
	Predicates      map[string]string
	PredicatesScope string
}

// DashboardCollection is a public name for a set of rows and the fields that a
// query can use on them.
type DashboardCollection struct {
	dynamicquery.Source
	Name        string
	Label       string
	Group       string
	Description string

	// fieldGroup names the section for fields unique to this collection.
	fieldGroup string

	// The FROM clause, the time column and the condition that select the
	// collection's rows.
	table      string
	timeColumn string
	condition  string

	fields []dashboardCollectionField
	byName map[string]dashboardCollectionField
}

// hasCustomFields reports whether the collection has the custom.<name>
// fields of the app's user-defined attributes.
func (collection *DashboardCollection) hasCustomFields() bool {
	return collection.CustomKeySource != nil
}

// dashboardPrefixKind represents a group of fields in one collection. Each field
// uses the prefix followed by a name, such as `request_header.X-Region`.
type dashboardPrefixKind struct {
	collection, prefix, noun, label, description string
	field                                        func(name, rawName string) dashboardCollectionField
}

var dashboardPrefixKinds = []dashboardPrefixKind{
	{collection: "http", prefix: "request_header.", noun: "header", label: "Request header", description: "Header sent with the request.", field: dashboardHeaderField("http_request_headers")},
	{collection: "http", prefix: "response_header.", noun: "header", label: "Response header", description: "Header sent with the response.", field: dashboardHeaderField("http_response_headers")},
	{collection: "spans", prefix: "checkpoint.", noun: "checkpoint", label: "Checkpoint", description: "The time from the start of the span to the checkpoint.", field: dashboardCheckpointField},
}

// dashboardStringLiteral quotes text as a ClickHouse string literal. Header and
// checkpoint names can contain any character, so it escapes backslashes and
// quotes to keep the name inside the literal.
func dashboardStringLiteral(text string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(text) + "'"
}

// field finds a fixed or prefix field. Custom fields require the app's
// attributes and are found through a resolved query.
func (collection *DashboardCollection) field(name string) (dashboardCollectionField, bool, error) {
	if field, ok := collection.byName[name]; ok {
		return field, true, nil
	}
	for _, kind := range dashboardPrefixKinds {
		if kind.collection != collection.Name {
			continue
		}
		rawName, ok := strings.CutPrefix(name, kind.prefix)
		if !ok {
			continue
		}
		if rawName == "" {
			return dashboardCollectionField{}, false, dashboardTileSpecErrorf("field %q needs a %s name after %q", name, kind.noun, kind.prefix)
		}
		return kind.field(name, rawName), true, nil
	}
	return dashboardCollectionField{}, false, nil
}

// Clients send header names in different cases, so the name matches without
// case.
func dashboardHeaderField(mapColumn string) func(name, headerName string) dashboardCollectionField {
	return func(name, headerName string) dashboardCollectionField {
		return dashboardCollectionField{
			Field: dynamicquery.Field{
				Name:      name,
				ValueType: dynamicquery.ValueTypeString,
				Operators: []dynamicquery.Operator{
					dynamicquery.OperatorIn, dynamicquery.OperatorNotIn,
					dynamicquery.OperatorContains, dynamicquery.OperatorNotContains, dynamicquery.OperatorStartsWith, dynamicquery.OperatorEndsWith,
				},
				ValueSuggestionMode: dynamicquery.ValueSuggestionModeNone,
			},
			Label:     headerName,
			Group:     "Request",
			Breakdown: true,
			Expr:      fmt.Sprintf("mapValues(mapFilter((k, v) -> lower(k) = lower(%s), %s))[1]", dashboardStringLiteral(headerName), mapColumn),
		}
	}
}

// A span without a checkpoint of the given name has a null value, so
// calculations skip that span.
func dashboardCheckpointField(name, checkpointName string) dashboardCollectionField {
	expr := fmt.Sprintf("dateDiff('millisecond', start_time, arrayFirstOrNull(c -> c.1 = %s, checkpoints).2)", dashboardStringLiteral(checkpointName))
	field := dashboardMeasureField(name, checkpointName, "", expr, dynamicquery.ValueTypeInt64, dashboardUnitMilliseconds)
	field.Group = "Span"
	return field
}

// dashboardCustomField is the field of a user-defined attribute. The map stores
// each value as text with its type, so the value is converted to the type.
func dashboardCustomField(attribute dynamicquery.Field) dashboardCollectionField {
	rawName := strings.TrimPrefix(attribute.Name, dynamicquery.CustomKeyPrefix)
	text := fmt.Sprintf("if(mapContains(user_defined_attribute, '%[1]s'), tupleElement(user_defined_attribute['%[1]s'], 2), null)", rawName)
	field := dashboardCollectionField{Field: attribute, Label: rawName, Group: "Custom Attributes", Breakdown: true, Expr: text}
	switch attribute.ValueType {
	case dynamicquery.ValueTypeInt64:
		field.Expr = "toInt64OrNull(" + text + ")"
		field.Calculate = true
	case dynamicquery.ValueTypeFloat64:
		field.Expr = "toFloat64OrNull(" + text + ")"
		field.Calculate = true
	case dynamicquery.ValueTypeBool:
		field.Expr = "toBool(" + text + " = 'true')"
	}
	return field
}

// dashboardFilterColumn is how the filter logic binds a condition on the field.
func dashboardFilterColumn(field dashboardCollectionField) dynamicquery.Column {
	if field.Predicates != nil {
		return dynamicquery.Column{Kind: dynamicquery.ColumnPredicates, Predicates: field.Predicates, PredicatesScope: field.PredicatesScope}
	}
	// Field Exprs can contain "and" or "or", and filters append an operator.
	// Without parentheses, it applies only to the last part of the Expr.
	expr := "(" + field.Expr + ")"
	switch {
	case field.ValueType == dynamicquery.ValueTypeUUID:
		return dynamicquery.Column{Expr: expr, Kind: dynamicquery.ColumnUUID}
	case field.ValueType == dynamicquery.ValueTypeBool:
		return dynamicquery.Column{Expr: expr, Kind: dynamicquery.ColumnBool}
	case field.ValueType.IsNumber():
		return dynamicquery.Column{Expr: expr, Kind: dynamicquery.ColumnNumber}
	}
	return dynamicquery.Column{Expr: expr}
}

func newDashboardCollection(collection DashboardCollection, fields ...[]dashboardCollectionField) *DashboardCollection {
	collection.fields = slices.Concat(fields...)
	collection.byName = make(map[string]dashboardCollectionField, len(collection.fields))
	byKey := make(map[string]dynamicquery.Column, len(collection.fields))
	for i, field := range collection.fields {
		if field.Group == "" {
			field.Group = collection.fieldGroup
			collection.fields[i] = field
		}
		collection.byName[field.Name] = field
		byKey[field.Name] = dashboardFilterColumn(field)
	}
	collection.Source.Columns = &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: byKey}
	return &collection
}

// dashboardCollectionCondition joins the conditions that select the rows of a
// collection on a table.
func dashboardCollectionCondition(types ...string) string {
	if len(types) == 1 {
		return fmt.Sprintf("type = '%s'", types[0])
	}
	quoted := make([]string, len(types))
	for i, eventType := range types {
		quoted[i] = "'" + eventType + "'"
	}
	return "type in (" + strings.Join(quoted, ", ") + ")"
}

func FindDashboardCollection(name string) (*DashboardCollection, bool) {
	for _, collection := range dashboardCollections {
		if collection.Name == name {
			return collection, true
		}
	}
	return nil, false
}

// FindDashboardCollections finds each collection with a given name, returning
// each collection only once. It returns an error for the first name that is
// not a collection.
func FindDashboardCollections(names []string) ([]*DashboardCollection, error) {
	collections := []*DashboardCollection{}
	for _, name := range names {
		collection, ok := FindDashboardCollection(name)
		if !ok {
			return nil, fmt.Errorf("unknown collection %q", name)
		}
		if !slices.Contains(collections, collection) {
			collections = append(collections, collection)
		}
	}
	return collections, nil
}

func dashboardCollectionNames(collections []*DashboardCollection) []string {
	names := make([]string, len(collections))
	for i, collection := range collections {
		names[i] = collection.Name
	}
	return names
}

var (
	dashboardOpsIn          = []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn}
	dashboardOpsInSet       = []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn, dynamicquery.OperatorIsSet, dynamicquery.OperatorIsNotSet}
	dashboardOpsInContains  = []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn, dynamicquery.OperatorContains}
	dashboardOpsInStartWith = []dynamicquery.Operator{dynamicquery.OperatorIn, dynamicquery.OperatorNotIn, dynamicquery.OperatorContains, dynamicquery.OperatorStartsWith}
	dashboardOpsMatch       = []dynamicquery.Operator{dynamicquery.OperatorContains, dynamicquery.OperatorNotContains, dynamicquery.OperatorStartsWith, dynamicquery.OperatorEndsWith}
	dashboardOpsText        = slices.Concat(dashboardOpsIn, dashboardOpsMatch)
	dashboardOpsNumber      = []dynamicquery.Operator{dynamicquery.OperatorEq, dynamicquery.OperatorNeq, dynamicquery.OperatorGt, dynamicquery.OperatorGte, dynamicquery.OperatorLt, dynamicquery.OperatorLte}
	dashboardOpsNumberIn    = slices.Concat(dashboardOpsNumber, dashboardOpsIn)
)

// dashboardTextField is a string field that breakdowns can use, with
// suggestions.
func dashboardTextField(name, label, description, expr string, operators []dynamicquery.Operator) dashboardCollectionField {
	return dashboardCollectionField{
		Field:       dynamicquery.Field{Name: name, ValueType: dynamicquery.ValueTypeString, Operators: operators, ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample},
		Label:       label,
		Description: description,
		Breakdown:   true,
		Expr:        expr,
	}
}

// dashboardFreeTextField is a string field that only filters can use.
func dashboardFreeTextField(name, label, description, expr string, operators []dynamicquery.Operator) dashboardCollectionField {
	return dashboardCollectionField{
		Field:       dynamicquery.Field{Name: name, ValueType: dynamicquery.ValueTypeString, Operators: operators, ValueSuggestionMode: dynamicquery.ValueSuggestionModeNone},
		Label:       label,
		Description: description,
		Expr:        expr,
	}
}

// dashboardIDField creates a field for distinct counts and filters, such as
// session IDs.
func dashboardIDField(name, label, description, expr string, valueType dynamicquery.ValueType, operators []dynamicquery.Operator, mode dynamicquery.ValueSuggestionMode) dashboardCollectionField {
	return dashboardCollectionField{
		Field:       dynamicquery.Field{Name: name, ValueType: valueType, Operators: operators, ValueSuggestionMode: mode},
		Label:       label,
		Description: description,
		Expr:        expr,
	}
}

func dashboardEnumField(name, label, description, expr string, values []string) dashboardCollectionField {
	return dashboardCollectionField{
		Field:       dynamicquery.Field{Name: name, ValueType: dynamicquery.ValueTypeEnum, Operators: dashboardOpsIn, ValueSuggestionMode: dynamicquery.ValueSuggestionModeFullList, EnumValues: values},
		Label:       label,
		Description: description,
		Breakdown:   true,
		Expr:        expr,
	}
}

func dashboardBoolField(name, label, description, expr string) dashboardCollectionField {
	return dashboardCollectionField{
		Field:       dynamicquery.Field{Name: name, ValueType: dynamicquery.ValueTypeBool, Operators: []dynamicquery.Operator{dynamicquery.OperatorEq}, ValueSuggestionMode: dynamicquery.ValueSuggestionModeFullList, EnumValues: []string{"true", "false"}},
		Label:       label,
		Description: description,
		Breakdown:   true,
		Expr:        "toBool(" + expr + ")",
	}
}

// dashboardMeasureField is a number field that calculations aggregate.
func dashboardMeasureField(name, label, description, expr string, valueType dynamicquery.ValueType, unit DashboardUnit) dashboardCollectionField {
	return dashboardCollectionField{
		Field:       dynamicquery.Field{Name: name, ValueType: valueType, Operators: dashboardOpsNumber, ValueSuggestionMode: dynamicquery.ValueSuggestionModeNone},
		Label:       label,
		Description: description,
		Unit:        unit,
		Calculate:   true,
		Expr:        expr,
	}
}

// dashboardCodeField creates a numeric field that breakdowns can group by,
// such as an HTTP status code.
func dashboardCodeField(name, label, description, expr string, valueType dynamicquery.ValueType) dashboardCollectionField {
	return dashboardCollectionField{
		Field:       dynamicquery.Field{Name: name, ValueType: valueType, Operators: dashboardOpsNumberIn, ValueSuggestionMode: dynamicquery.ValueSuggestionModeNone},
		Label:       label,
		Description: description,
		Breakdown:   true,
		Expr:        expr,
	}
}

// dashboardCommonFields are the fields that each collection has, in the order
// that the lists show them. The expression comes from the collection's table.
var dashboardCommonFields = slices.Concat(
	dashboardFieldGroup("Session",
		dashboardIDField("session_id", "Session ID", "The id of the session.", "", dynamicquery.ValueTypeUUID, dashboardOpsIn, dynamicquery.ValueSuggestionModeNone)),
	dashboardFieldGroup("User",
		dashboardIDField("user_id", "User ID", "The user id of the session.", "", dynamicquery.ValueTypeString, dashboardOpsInStartWith, dynamicquery.ValueSuggestionModeSample)),
	dashboardFieldGroup("Session",
		dashboardIDField("installation_id", "Installation ID", "The id of the app installation.", "", dynamicquery.ValueTypeUUID, dashboardOpsIn, dynamicquery.ValueSuggestionModeNone)),
	dashboardFieldGroup("Version",
		dashboardTextField("version_name", "App version", "The version of the app.", "", dashboardOpsInStartWith),
		dashboardTextField("version_code", "Build number", "The build number (Version Code on Android, Bundle Version on iOS).", "", dashboardOpsIn),
		dashboardTextField("patch_version", "Patch version", "The version of an Over-The-Air patch.", "", dashboardOpsInContains),
		dashboardCollectionField{
			Field:       dynamicquery.Field{Name: "patch_id", ValueType: dynamicquery.ValueTypeUUID, Operators: dashboardOpsInSet, ValueSuggestionMode: dynamicquery.ValueSuggestionModeSample},
			Label:       "Patch id",
			Description: "The id of an Over-The-Air patch.",
			Breakdown:   true,
		}),
	dashboardFieldGroup("OS",
		dashboardTextField("os_name", "OS name", "The name of the operating system.", "", dashboardOpsIn),
		dashboardTextField("os_version", "OS version", "The version of the operating system.", "", dashboardOpsInStartWith)),
	dashboardFieldGroup("Device",
		dashboardTextField("device_manufacturer", "Device manufacturer", "The manufacturer of the device.", "", dashboardOpsIn),
		dashboardTextField("device_model", "Device model", "The model of the device, such as Pixel 8 or iPhone 15.", "", dashboardOpsInStartWith),
		dashboardTextField("device_name", "Device name", "The name of the device.", "", dashboardOpsInStartWith),
		dashboardTextField("locale", "Locale", "The device locale.", "", dashboardOpsIn)),
	dashboardFieldGroup("Network",
		dashboardTextField("network_type", "Network type", "The kind of network connection: wifi, cellular and so on.", "", dashboardOpsIn),
		dashboardTextField("network_generation", "Network generation", "The cellular network generation: 2g, 3g, 4g and so on.", "", dashboardOpsIn),
		dashboardTextField("network_provider", "Network provider", "The name of the network service provider.", "", dashboardOpsIn)),
	dashboardFieldGroup("Location",
		dashboardTextField("country", "Country", "The country the device was in, as a country code.", "", dashboardOpsIn)),
	dashboardFieldGroup("Device",
		dashboardBoolField("device_low_power_mode", "Low power mode", "Whether the device was in low power mode.", ""),
		dashboardBoolField("device_thermal_throttling", "Thermal throttling", "Whether the device limited its performance because of heat.", ""),
		dashboardBoolField("device_is_foldable", "Foldable device", "Whether the device is foldable.", "")),
)

func dashboardFieldGroup(group string, fields ...dashboardCollectionField) []dashboardCollectionField {
	for i := range fields {
		fields[i].Group = group
	}
	return fields
}

// dashboardCommonFieldsOn returns the common fields available on a table,
// with SQL expressions for that table.
func dashboardCommonFieldsOn(table *dynamicquery.Columns) []dashboardCollectionField {
	fields := []dashboardCollectionField{}
	for _, field := range dashboardCommonFields {
		tableColumn, ok := table.ByKey[field.Name]
		if !ok {
			continue
		}
		field.Expr = tableColumn.Expr
		fields = append(fields, field)
	}
	return fields
}

var (
	dashboardAllEventCustomKeys = &dynamicquery.CustomKeySource{
		Table:        "user_def_attrs",
		IDColumn:     "event_id",
		EntityColumn: "id",
	}

	dashboardEventCustomKeys = &dynamicquery.CustomKeySource{
		Table:        "user_def_attrs",
		IDColumn:     "event_id",
		EntityColumn: "id",
		ExtraScope:   "bug_report = false",
	}

	dashboardBugReportCustomKeys = &dynamicquery.CustomKeySource{
		Table:      "user_def_attrs",
		IDColumn:   "event_id",
		ExtraScope: "bug_report = true",
	}

	dashboardSpanCustomKeys = &dynamicquery.CustomKeySource{
		Table:    "span_user_def_attrs",
		IDColumn: "span_id",
	}
)

// app_filters and span_filters keep one row for each attribute combination
// each month, so values seen in the same month order alphabetically.
var (
	dashboardAppFiltersValues = dynamicquery.ValueSource{
		Table:       "app_filters",
		Columns:     dynamicquery.AppFiltersColumns,
		RecencyExpr: "max(end_of_month)",
	}

	dashboardSpanFiltersValues = dynamicquery.ValueSource{
		Table:       "span_filters",
		Columns:     dynamicquery.SpanFiltersColumns,
		RecencyExpr: "max(end_of_month)",
	}
)

// dashboardTableValues reads the suggestions of the fields that the rollups do
// not have from the collection's own rows.
func dashboardTableValues(table, timeColumn, condition string, fields []dashboardCollectionField) dynamicquery.ValueSource {
	byKey := map[string]dynamicquery.Column{}
	for _, field := range fields {
		if field.ValueSuggestionMode != dynamicquery.ValueSuggestionModeSample || field.Expr == "" {
			continue
		}
		if _, inRollup := dynamicquery.AppFiltersColumns.ByKey[field.Name]; inRollup {
			continue
		}
		byKey[field.Name] = dashboardFilterColumn(field)
	}
	return dynamicquery.ValueSource{
		Table:       table,
		Columns:     &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: byKey},
		RecencyExpr: "max(" + timeColumn + ")",
		TimeColumn:  timeColumn,
		ExtraScope:  condition,
	}
}

// dashboardEventCollection is a collection of rows of the events table.
func dashboardEventCollection(collection DashboardCollection, customKeys *dynamicquery.CustomKeySource, types []string, own []dashboardCollectionField) *DashboardCollection {
	condition := ""
	if len(types) > 0 {
		condition = dashboardCollectionCondition(types...)
	}
	fields := slices.Concat(own, dashboardCommonFieldsOn(dynamicquery.EventsColumns))
	collection.table = "events"
	collection.timeColumn = "timestamp"
	collection.condition = condition
	collection.ValueSources = []dynamicquery.ValueSource{dashboardAppFiltersValues, dashboardTableValues("events", "timestamp", condition, fields)}
	collection.CustomKeySource = customKeys
	return newDashboardCollection(collection, fields)
}

func dashboardErrorTypeExpr() string {
	return fmt.Sprintf("multiIf(%s, '%s', %s, '%s', %s, '%s', %s, '%s', %s, '%s', '')",
		dynamicquery.CrashSQL, dynamicquery.ErrorTypeCrash,
		dynamicquery.UnhandledErrorSQL, dynamicquery.ErrorTypeUnhandledError,
		dynamicquery.HandledErrorSQL, dynamicquery.ErrorTypeHandledError,
		dynamicquery.ANRSQL, dynamicquery.ErrorTypeANR,
		dynamicquery.AppHangSQL, dynamicquery.ErrorTypeAppHang)
}

// dashboardDeviceMemoryTierExpr returns the memory tier of a sample's
// device. iOS reports the memory available to the app; Android reports the
// device's memory.
func dashboardDeviceMemoryTierExpr() string {
	predicates := devicememory.Predicates("if(type = 'memory_usage_absolute', `memory_usage_absolute.max_memory`, `attribute.device_total_memory`)")
	parts := []string{predicates[devicememory.Unknown], "'" + devicememory.Unknown + "'"}
	for _, tier := range devicememory.Tiers {
		parts = append(parts, predicates[tier.Name], "'"+tier.Name+"'")
	}
	return "multiIf(" + strings.Join(parts, ", ") + ", '" + devicememory.Unknown + "')"
}

// App state predicates test Android memory_usage importance. The memory_usage
// collection also includes iOS memory_usage_absolute samples, which match every
// app state condition, as on the memory page.
var dashboardAppStatePredicates = map[string]string{
	"foreground":   "`memory_usage.app_importance` = 'foreground'",
	"user_service": "`memory_usage.app_importance` = 'user_service'",
	"background":   "`memory_usage.app_importance` = 'background'",
}

func dashboardLifecycleTypes() []string {
	values := []string{
		event.LifecycleActivityTypeCreated, event.LifecycleActivityTypeResumed, event.LifecycleActivityTypePaused, event.LifecycleActivityTypeDestroyed,
		event.LifecycleFragmentTypeAttached, event.LifecycleFragmentTypeResumed, event.LifecycleFragmentTypePaused, event.LifecycleFragmentTypeDetached,
		event.LifecycleViewControllerTypeLoadView, event.LifecycleViewControllerTypeViewDidLoad, event.LifecycleViewControllerTypeViewWillAppear,
		event.LifecycleViewControllerTypeViewDidAppear, event.LifecycleViewControllerTypeViewWillDisappear, event.LifecycleViewControllerTypeViewDidDisappear,
		event.LifecycleViewControllerTypeDidReceiveMemoryWarning, event.LifecycleViewControllerTypeInitWithNibName, event.LifecycleViewControllerTypeInitWithCoder,
		event.LifecycleViewControllerTypeVCDeinit,
		event.LifecycleSwiftUITypeOnAppear, event.LifecycleSwiftUITypeOnDisappear,
		event.LifecycleAppTypeBackground, event.LifecycleAppTypeForeground, event.LifecycleAppTypeTerminated,
	}
	unique := []string{}
	for _, value := range values {
		if !slices.Contains(unique, value) {
			unique = append(unique, value)
		}
	}
	return unique
}

// The launch duration limits are the same as in app_metrics_mv, so a tile and
// the overview page give the same percentiles.
const dashboardLaunchDurationExpr = "multiIf(" +
	"type = 'cold_launch' and `cold_launch.duration` > 0 and `cold_launch.duration` <= 30000, `cold_launch.duration`, " +
	"type = 'warm_launch' and `warm_launch.duration` > 0 and `warm_launch.duration` <= 10000, `warm_launch.duration`, " +
	"type = 'hot_launch' and `hot_launch.duration` > 0 and `hot_launch.duration` <= 10000, `hot_launch.duration`, null)"

// The usage values are the same as on the memory page.
const dashboardMemoryUsageExpr = "multiIf(" +
	"type = 'memory_usage' and `memory_usage.anon_rss` >= 0 and `memory_usage.swap` >= 0, toUInt64(`memory_usage.anon_rss` + `memory_usage.swap`), " +
	"type = 'memory_usage_absolute', `memory_usage_absolute.used_memory`, null)"

func dashboardGestureField(field string, scroll bool) string {
	last := "''"
	if scroll {
		last = "`gesture_scroll." + field + "`"
	}
	return fmt.Sprintf("multiIf(type = 'gesture_click', `gesture_click.%s`, type = 'gesture_long_click', `gesture_long_click.%s`, %s)", field, field, last)
}

// dashboardCollections lists the collections available to a query, in the
// order shown in the collection lists.
var dashboardCollections = []*DashboardCollection{
	dashboardEventCollection(DashboardCollection{Name: "events", Label: "All events", Group: "General",
		Description: "All events, with the fields of each event."},
		dashboardAllEventCustomKeys, nil, nil),

	dashboardEventCollection(DashboardCollection{Name: "errors", Label: "Errors", Group: "Errors",
		Description: "Crashes, ANRs, handled and unhandled errors, and app hangs.", fieldGroup: "Error"},
		dashboardEventCustomKeys, []string{"exception", "anr", "app_hang"},
		[]dashboardCollectionField{
			dashboardEnumField("error_type", "Error type", "Crash, ANR, handled error, unhandled error or app hang.", dashboardErrorTypeExpr(), dynamicquery.ErrorTypes),
			dashboardBoolField("foreground", "Foreground", "Whether the app was in the foreground.", "multiIf(type = 'exception', `exception.foreground`, type = 'anr', `anr.foreground`, `app_hang.foreground`)"),
			dashboardBoolField("memory_error", "Memory error", "Whether the error is a native Android memory error caught by GWP-ASan or MTE.", "type = 'exception' and `exception.memory_error` != ''"),
			dashboardEnumField("app_hang_state", "App hang state", "Whether the app was killed during the hang or recovered from it. Empty on exceptions and ANRs.",
				fmt.Sprintf("multiIf(type = 'app_hang' and `app_hang.state` = 'killed', '%s', type = 'app_hang' and `app_hang.state` = 'recovered', '%s', '')", dynamicquery.AppHangStateKilled, dynamicquery.AppHangStateRecovered),
				[]string{dynamicquery.AppHangStateKilled, dynamicquery.AppHangStateRecovered}),
			dashboardMeasureField("app_hang_duration", "App hang duration", "The duration of the app hang. Null on exceptions and ANRs.", "if(type = 'app_hang', `app_hang.duration`, null)", dynamicquery.ValueTypeUInt32, dashboardUnitMilliseconds),
			dashboardTextField("error_code", "Error code", "The error code sent by the SDK or the app. Empty on ANRs and app hangs.",
				"multiIf(`exception.code` != '', `exception.code`, `exception.has_num_code`, toString(`exception.num_code`), '')", dashboardOpsIn),
		}),

	dashboardEventCollection(DashboardCollection{Name: "http", Label: "HTTP requests", Group: "Network",
		Description: "HTTP requests made by the app.", fieldGroup: "Request"},
		nil, []string{"http"},
		[]dashboardCollectionField{
			dashboardMeasureField("duration", "Duration", "The time from the start of the request to the end of the response.", "`http.end_time` - `http.start_time`", dynamicquery.ValueTypeUInt64, dashboardUnitMilliseconds),
			dashboardCodeField("status_code", "Status code", "The HTTP status code. 0 when the request failed with no response.", "`http.status_code`", dynamicquery.ValueTypeUInt16),
			dashboardEnumField("status_code_bucket", "Status code class", "The class of the status code, such as 4xx.",
				"multiIf(`http.status_code` >= 500, '5xx', `http.status_code` >= 400, '4xx', `http.status_code` >= 300, '3xx', `http.status_code` >= 200, '2xx', `http.status_code` >= 100, '1xx', 'unknown')",
				[]string{"1xx", "2xx", "3xx", "4xx", "5xx", "unknown"}),
			dashboardEnumField("http_method", "HTTP method", "The HTTP method of the request.", "lower(`http.method`)", []string{"get", "post", "put", "patch", "delete"}),
			dashboardTextField("domain", "Domain", "The domain of the URL.", "domain(`http.url`)", dashboardOpsText),
			dashboardTextField("path", "Path", "The path of the URL, with its IDs.", "path(`http.url`)", dashboardOpsText),
			dashboardTextField("protocol", "Protocol", "The protocol of the URL, such as https.", "protocol(`http.url`)", dashboardOpsIn),
			dashboardCodeField("port", "Port", "The port of the URL.", "port(`http.url`)", dynamicquery.ValueTypeUInt16),
			dashboardFreeTextField("request_body", "Request body", "The body of the request.", "`http.request_body`", dashboardOpsMatch),
			dashboardFreeTextField("response_body", "Response body", "The body of the response.", "`http.response_body`", dashboardOpsMatch),
		}),

	dashboardSpansCollection(),

	dashboardEventCollection(DashboardCollection{Name: "custom_events", Label: "Custom events", Group: "Usage",
		Description: "The custom events tracked by the app.", fieldGroup: "Event"},
		dashboardEventCustomKeys, []string{"custom"},
		[]dashboardCollectionField{
			dashboardTextField("event_name", "Event name", "The name of the custom event.", "`custom.name`", dashboardOpsText),
		}),

	dashboardEventCollection(DashboardCollection{Name: "screen_views", Label: "Screen views", Group: "Usage",
		Description: "The screen views tracked by the app.", fieldGroup: "Screen"},
		dashboardEventCustomKeys, []string{"screen_view"},
		[]dashboardCollectionField{
			dashboardTextField("screen_name", "Screen name", "The name of the screen.", "`screen_view.name`", dashboardOpsText),
		}),

	dashboardEventCollection(DashboardCollection{Name: "app_launches", Label: "App launches", Group: "Performance",
		Description: "The cold, warm and hot app launches tracked by the SDK.", fieldGroup: "Launch"},
		nil, []string{"cold_launch", "warm_launch", "hot_launch"},
		[]dashboardCollectionField{
			dashboardEnumField("launch_type", "Launch type", "Cold, warm or hot launch.", "multiIf(type = 'cold_launch', 'cold', type = 'warm_launch', 'warm', 'hot')", []string{"cold", "warm", "hot"}),
			dashboardMeasureField("duration", "Duration", "The duration of the launch. Null outside the limits used by the overview page.", dashboardLaunchDurationExpr, dynamicquery.ValueTypeUInt32, dashboardUnitMilliseconds),
			dashboardTextField("launched_activity", "Launched activity", "The Android activity opened by the launch. Empty on iOS.",
				"multiIf(type = 'cold_launch', `cold_launch.launched_activity`, type = 'warm_launch', `warm_launch.launched_activity`, `hot_launch.launched_activity`)", dashboardOpsText),
			dashboardBoolField("has_saved_state", "Has saved state", "Whether Android restored the activity from a saved state. False on iOS.",
				"multiIf(type = 'cold_launch', `cold_launch.has_saved_state`, type = 'warm_launch', `warm_launch.has_saved_state`, `hot_launch.has_saved_state`)"),
			dashboardBoolField("is_lukewarm", "Lukewarm", "An Android warm launch where the process was running but the app had no activity.", "type = 'warm_launch' and `warm_launch.is_lukewarm`"),
		}),

	dashboardEventCollection(DashboardCollection{Name: "memory_usage", Label: "Memory usage", Group: "Performance",
		Description: "The memory samples taken by the SDK while the app runs.", fieldGroup: "Memory"},
		nil, []string{"memory_usage", "memory_usage_absolute"},
		[]dashboardCollectionField{
			dashboardMeasureField("usage", "Memory usage", "The memory used by the app, as on the memory page.", dashboardMemoryUsageExpr, dynamicquery.ValueTypeUInt64, dashboardUnitKibibytes),
			dashboardEnumField("device_memory_tier", "Device memory tier", "The memory tier of the device, as on the memory page.", dashboardDeviceMemoryTierExpr(), devicememory.Names()),
			{
				Field:           dynamicquery.Field{Name: "app_state", ValueType: dynamicquery.ValueTypeEnum, Operators: dashboardOpsIn, ValueSuggestionMode: dynamicquery.ValueSuggestionModeFullList, EnumValues: []string{"foreground", "user_service", "background"}},
				Label:           "App state",
				Description:     "Whether the app was in the foreground, running a user-perceived service, or in the background. Android only, ignored for iOS.",
				Predicates:      dashboardAppStatePredicates,
				PredicatesScope: "type = 'memory_usage'",
			},
			dashboardMeasureField("java_heap_used", "Java heap used", "The Android Java heap used by the app. Null on iOS.", "if(type = 'memory_usage', `memory_usage.java_total_heap` - `memory_usage.java_free_heap`, null)", dynamicquery.ValueTypeUInt64, dashboardUnitKibibytes),
			dashboardMeasureField("java_heap_max", "Java heap limit", "The Java heap limit of the Android process. Null on iOS.", "if(type = 'memory_usage', `memory_usage.java_max_heap`, null)", dynamicquery.ValueTypeUInt64, dashboardUnitKibibytes),
			dashboardMeasureField("native_heap_used", "Native heap used", "The Android native heap used by the app. Null on iOS.", "if(type = 'memory_usage', `memory_usage.native_total_heap` - `memory_usage.native_free_heap`, null)", dynamicquery.ValueTypeUInt64, dashboardUnitKibibytes),
			dashboardMeasureField("available_memory", "Available memory", "The memory available to the app before iOS ends it. Null on Android.", "if(type = 'memory_usage_absolute' and `memory_usage_absolute.available_memory` > 0, `memory_usage_absolute.available_memory`, null)", dynamicquery.ValueTypeInt64, dashboardUnitKibibytes),
		}),

	dashboardBugReportsCollection(),

	dashboardEventCollection(DashboardCollection{Name: "cpu_usage", Label: "CPU usage", Group: "Performance",
		Description: "The CPU samples taken by the SDK while the app runs.", fieldGroup: "CPU"},
		nil, []string{"cpu_usage"},
		[]dashboardCollectionField{
			dashboardMeasureField("usage", "CPU usage", "The percent of CPU used by the app in the interval. iOS values can go over 100.", "`cpu_usage.percentage_usage`", dynamicquery.ValueTypeFloat64, ""),
			dashboardCodeField("num_cores", "CPU cores", "The number of CPU cores of the device.", "`cpu_usage.num_cores`", dynamicquery.ValueTypeUInt8),
		}),

	dashboardEventCollection(DashboardCollection{Name: "gestures", Label: "Gestures", Group: "Usage",
		Description: "The taps, long presses and scrolls collected by the SDK.", fieldGroup: "Gesture"},
		nil, []string{"gesture_click", "gesture_long_click", "gesture_scroll"},
		[]dashboardCollectionField{
			dashboardEnumField("gesture_type", "Gesture type", "Click, long click or scroll.", "multiIf(type = 'gesture_click', 'click', type = 'gesture_long_click', 'long_click', 'scroll')", []string{"click", "long_click", "scroll"}),
			dashboardTextField("target", "Target", "The class of the view.", dashboardGestureField("target", true), dashboardOpsText),
			dashboardTextField("target_id", "Target ID", "The ID of the view. Empty when the view has no ID.", dashboardGestureField("target_id", true), dashboardOpsText),
			dashboardTextField("label", "Label", "The text of the view. Empty on scrolls.", dashboardGestureField("label", false), dashboardOpsText),
			dashboardTextField("semantic_label", "Semantic label", "The accessibility label of the view. Empty on scrolls.", dashboardGestureField("semantic_label", false), dashboardOpsText),
			dashboardEnumField("scroll_direction", "Scroll direction", "The direction of a scroll. Empty on taps and long presses.", "if(type = 'gesture_scroll', `gesture_scroll.direction`, '')", []string{"up", "down", "left", "right"}),
		}),

	dashboardEventCollection(DashboardCollection{Name: "lifecycle_events", Label: "Lifecycle events", Group: "Usage",
		Description: "The lifecycle changes of the app and its screens.", fieldGroup: "Lifecycle"},
		nil, []string{"lifecycle_activity", "lifecycle_fragment", "lifecycle_view_controller", "lifecycle_swift_ui", "lifecycle_app"},
		[]dashboardCollectionField{
			dashboardEnumField("component", "Component", "The part of the app that changed.",
				"multiIf(type = 'lifecycle_activity', 'activity', type = 'lifecycle_fragment', 'fragment', type = 'lifecycle_view_controller', 'view_controller', type = 'lifecycle_swift_ui', 'swift_ui', 'app')",
				[]string{"activity", "fragment", "view_controller", "swift_ui", "app"}),
			dashboardEnumField("lifecycle_type", "Lifecycle type", "The state change. The values depend on the component.",
				"multiIf(type = 'lifecycle_activity', `lifecycle_activity.type`, type = 'lifecycle_fragment', `lifecycle_fragment.type`, type = 'lifecycle_view_controller', `lifecycle_view_controller.type`, type = 'lifecycle_swift_ui', `lifecycle_swift_ui.type`, `lifecycle_app.type`)",
				dashboardLifecycleTypes()),
			dashboardTextField("class_name", "Class name", "The class of the screen. Empty for app changes.",
				"multiIf(type = 'lifecycle_activity', `lifecycle_activity.class_name`, type = 'lifecycle_fragment', `lifecycle_fragment.class_name`, type = 'lifecycle_view_controller', `lifecycle_view_controller.class_name`, type = 'lifecycle_swift_ui', `lifecycle_swift_ui.class_name`, '')", dashboardOpsText),
		}),

	dashboardEventCollection(DashboardCollection{Name: "logs", Label: "Logs", Group: "Logs",
		Description: "The log messages sent by the app with the SDK.", fieldGroup: "Log"},
		nil, []string{"log"},
		[]dashboardCollectionField{
			dashboardEnumField("severity", "Severity", "The severity band of the log message.",
				"multiIf(`log.severity_number` <= 8, 'debug', `log.severity_number` <= 12, 'info', `log.severity_number` <= 16, 'warning', `log.severity_number` <= 20, 'error', 'fatal')",
				[]string{"debug", "info", "warning", "error", "fatal"}),
			dashboardFreeTextField("message", "Message", "The text of the log message.", "`log.body`", dashboardOpsMatch),
		}),
}

func dashboardSpansCollection() *DashboardCollection {
	own := []dashboardCollectionField{
		dashboardTextField("span_name", "Span name", "The name of the span.", "span_name", dashboardOpsText),
		dashboardMeasureField("duration", "Duration", "The time from the start to the end of the span.", "dateDiff('millisecond', start_time, end_time)", dynamicquery.ValueTypeInt64, dashboardUnitMilliseconds),
		dashboardEnumField("span_status", "Span status", "Status of the span.", "multiIf(status = 1, 'ok', status = 2, 'error', 'unset')", []string{"unset", "ok", "error"}),
		// Root spans store 16 zero bytes, and a FixedString compares equal to
		// '' when all its bytes are zero.
		dashboardBoolField("is_root", "Root span", "Whether the span is the root span of a trace.", "parent_id = ''"),
		dashboardIDField("trace_id", "Trace ID", "The id of the trace.", "trace_id", dynamicquery.ValueTypeString, dashboardOpsIn, dynamicquery.ValueSuggestionModeNone),
	}
	fields := slices.Concat(own, dashboardCommonFieldsOn(dynamicquery.SpansColumns))
	collection := DashboardCollection{
		Name:        "spans",
		Label:       "Spans",
		Group:       "Performance",
		Description: "The spans traced by the app.",
		fieldGroup:  "Span",
		table:       "spans",
		timeColumn:  "start_time",
	}
	spanNameValues := dynamicquery.ValueSource{
		Table:       "span_metrics",
		Columns:     &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: map[string]dynamicquery.Column{"span_name": {Expr: "span_name"}}},
		RecencyExpr: "max(timestamp)",
		TimeColumn:  "timestamp",
	}
	spansValues := dashboardTableValues("spans", "start_time", "", fields)
	delete(spansValues.Columns.ByKey, "span_name")
	collection.ValueSources = []dynamicquery.ValueSource{dashboardSpanFiltersValues, spanNameValues, spansValues}
	collection.CustomKeySource = dashboardSpanCustomKeys
	return newDashboardCollection(collection, fields)
}

// The bug_reports table writes a new row when the status of a report
// changes, so the query reads it with final, as the bug reports page does.
func dashboardBugReportsCollection() *DashboardCollection {
	own := []dashboardCollectionField{
		dashboardEnumField("bug_report_status", "Status", "Whether the bug report is open or closed.", "if(status = 1, 'closed', 'open')", []string{"open", "closed"}),
		dashboardFreeTextField("bug_report_description", "Description", "The bug report description written by the reporter.", "description", dashboardOpsMatch),
	}
	fields := slices.Concat(own, dashboardCommonFieldsOn(dynamicquery.BugReportsColumns))
	collection := DashboardCollection{
		Name:        "bug_reports",
		Label:       "Bug reports",
		Group:       "Feedback",
		Description: "The bug reports sent by app users.",
		fieldGroup:  "Bug Report",
		table:       "bug_reports final",
		timeColumn:  "timestamp",
	}
	// app_filters has no user id, so it is read from the bug report events.
	collection.ValueSources = []dynamicquery.ValueSource{dashboardAppFiltersValues, dashboardTableValues("events", "timestamp", dashboardCollectionCondition("bug_report"), []dashboardCollectionField{
		dashboardIDField("user_id", "", "", dynamicquery.EventsColumns.ByKey["user_id"].Expr, dynamicquery.ValueTypeString, dashboardOpsInStartWith, dynamicquery.ValueSuggestionModeSample),
	})}
	collection.CustomKeySource = dashboardBugReportCustomKeys
	return newDashboardCollection(collection, fields)
}

// DashboardTileBucket is the size of the time buckets of a chart.
type DashboardTileBucket struct {
	Unit string `json:"unit"`
	Size int    `json:"size"`
}

const (
	dashboardBucketSecond = "second"
	dashboardBucketMonth  = "month"
)

const (
	dashboardMinute = 60
	dashboardHour   = 60 * dashboardMinute
	dashboardDay    = 24 * dashboardHour
	dashboardWeek   = 7 * dashboardDay
)

// dashboardZonedBucket represents a bucket in the user's time zone.
type dashboardZonedBucket struct {
	DashboardTileBucket
	timezone string
}

// sql groups the time column into buckets in the user's time zone.
// ClickHouse aligns second intervals to UTC and day intervals to
// 1970-01-01, a Thursday. Week intervals start on Monday, so the interval
// uses the largest unit that divides the bucket size.
func (bucket dashboardZonedBucket) sql(timeColumn string) string {
	interval := fmt.Sprintf("%d second", bucket.Size)
	switch {
	case bucket.Unit == dashboardBucketMonth:
		interval = fmt.Sprintf("%d month", bucket.Size)
	case bucket.Size%dashboardWeek == 0:
		interval = fmt.Sprintf("%d week", bucket.Size/dashboardWeek)
	case bucket.Size%dashboardDay == 0:
		interval = fmt.Sprintf("%d day", bucket.Size/dashboardDay)
	case bucket.Size%dashboardHour == 0:
		interval = fmt.Sprintf("%d hour", bucket.Size/dashboardHour)
	case bucket.Size%dashboardMinute == 0:
		interval = fmt.Sprintf("%d minute", bucket.Size/dashboardMinute)
	}
	return fmt.Sprintf("toStartOfInterval(toTimeZone(%s, ?), interval %s)", timeColumn, interval)
}

func (bucket DashboardTileBucket) datetimeFormat() string {
	switch {
	case bucket.Unit == dashboardBucketMonth:
		return filter.PlotTimeGroupDatetimeFormats[filter.PlotTimeGroupMonths]
	case bucket.Size%dashboardDay == 0:
		return filter.PlotTimeGroupDatetimeFormats[filter.PlotTimeGroupDays]
	}
	return filter.PlotTimeGroupDatetimeFormats[filter.PlotTimeGroupMinutes]
}

// maxDashboardBuckets bounds the buckets of a granularity that the spec sets.
const maxDashboardBuckets = 1000

// dashboardNiceBucketSeconds lists bucket sizes used to round up a
// granularity when it would produce more than maxDashboardBuckets buckets.
var dashboardNiceBucketSeconds = []int{
	dashboardMinute, 5 * dashboardMinute, 10 * dashboardMinute, 15 * dashboardMinute, 30 * dashboardMinute,
	dashboardHour, 3 * dashboardHour, 6 * dashboardHour, 12 * dashboardHour,
	dashboardDay, dashboardWeek,
}

// chooseDashboardBucket picks a bucket size for the date range. Without a
// granularity, it follows the rule used by other dashboard plots: a minute,
// an hour, a day, or a month, depending on the range. With a granularity, it
// uses that size unless it would produce more than maxDashboardBuckets buckets;
// then it rounds up to a nice size or a whole number of days. A granularity
// larger than the date range is used as is.
func chooseDashboardBucket(granularity int, from, to time.Time) DashboardTileBucket {
	span := to.Sub(from)
	if granularity == 0 {
		switch {
		case span <= 24*time.Hour:
			return DashboardTileBucket{Unit: dashboardBucketSecond, Size: dashboardMinute}
		case span <= 7*24*time.Hour:
			return DashboardTileBucket{Unit: dashboardBucketSecond, Size: dashboardHour}
		case span <= 90*24*time.Hour:
			return DashboardTileBucket{Unit: dashboardBucketSecond, Size: dashboardDay}
		default:
			return DashboardTileBucket{Unit: dashboardBucketMonth, Size: 1}
		}
	}

	rangeSeconds := max(int(span.Seconds()), 1)
	smallest := (rangeSeconds + maxDashboardBuckets - 1) / maxDashboardBuckets
	switch {
	case granularity >= smallest:
		return DashboardTileBucket{Unit: dashboardBucketSecond, Size: granularity}
	}
	for _, size := range dashboardNiceBucketSeconds {
		if size >= smallest {
			return DashboardTileBucket{Unit: dashboardBucketSecond, Size: size}
		}
	}
	days := (smallest + dashboardDay - 1) / dashboardDay
	return DashboardTileBucket{Unit: dashboardBucketSecond, Size: days * dashboardDay}
}

// dashboardTileStatement is one ClickHouse query of a tile and its bind values.
type dashboardTileStatement struct {
	SQL  string
	Args []any
}

// dashboardTileStatements contains a tile's queries for one date range. A
// whole range value may not be derivable from bucket values, as with a count
// of unique sessions. When WithTotal is set, the first column of each Rows row
// indicates whether the row holds the whole range value; it is read in the
// same scan as the buckets. RunDashboardTileQuery splits the rows using that
// column.
type dashboardTileStatements struct {
	Rows      dashboardTileStatement
	WithTotal bool
	Bucket    *DashboardTileBucket
}

// dashboardSQLBuilder writes SQL text and keeps the bind values in the order of
// their placeholders.
type dashboardSQLBuilder struct {
	text strings.Builder
	args []any
}

func (b *dashboardSQLBuilder) write(text string, args ...any) {
	b.text.WriteString(text)
	b.args = append(b.args, args...)
}

func (b *dashboardSQLBuilder) statement() dashboardTileStatement {
	return dashboardTileStatement{SQL: b.text.String(), Args: b.args}
}

// The aliases of the generated columns. Public names can hold characters
// that SQL identifiers cannot, so each column gets an alias from its
// position.
func dashboardBreakdownAlias(i int) string { return fmt.Sprintf("__b%d", i) }
func dashboardAggregateAlias(i int) string { return fmt.Sprintf("__a%d", i) }
func dashboardCalcAlias(i int) string      { return fmt.Sprintf("__c%d", i) }
func dashboardFormulaAlias(i int) string   { return fmt.Sprintf("__f%d", i) }

const dashboardTimeAlias = "__time"

// dashboardTotalAlias identifies the whole-range row added by grouping sets.
const dashboardTotalAlias = "__total"

// dashboardRangeAlias identifies the whole-range value repeated on each row.
func dashboardRangeAlias(alias string) string { return "__range" + alias }

func (q *dashboardTileQuery) statements(from, to time.Time, timezone string) (dashboardTileStatements, error) {
	spec := q.spec
	switch {
	case spec.ChartType.groupsByTime(), spec.ChartType == dashboardChartStatSparkline:
		bucket := chooseDashboardBucket(spec.Granularity, from, to)
		withTotal := spec.ChartType == dashboardChartStatSparkline
		rows, err := q.timeStatement(from, to, dashboardZonedBucket{bucket, timezone}, withTotal)
		if err != nil {
			return dashboardTileStatements{}, err
		}
		return dashboardTileStatements{Rows: rows, WithTotal: withTotal, Bucket: &bucket}, nil
	default:
		rows, err := q.categoricalStatement(from, to)
		if err != nil {
			return dashboardTileStatements{}, err
		}
		return dashboardTileStatements{Rows: rows}, nil
	}
}

// valueAliases are the aliases of the columns that the chart shows.
func (q *dashboardTileQuery) valueAliases() []string {
	aliases := []string{}
	if len(q.spec.Formulas) > 0 {
		for i := range q.spec.Formulas {
			aliases = append(aliases, dashboardFormulaAlias(i))
		}
		return aliases
	}
	for i := range q.spec.Calculations {
		aliases = append(aliases, dashboardCalcAlias(i))
	}
	return aliases
}

func (q *dashboardTileQuery) breakdownAliases() []string {
	aliases := make([]string, len(q.spec.Breakdowns))
	for i := range q.spec.Breakdowns {
		aliases[i] = dashboardBreakdownAlias(i)
	}
	return aliases
}

// alias is the column alias of a calculation, a formula or a breakdown name.
func (q *dashboardTileQuery) alias(name string) string {
	for i, calc := range q.spec.Calculations {
		if calc.Name == name {
			return dashboardCalcAlias(i)
		}
	}
	for i, formula := range q.spec.Formulas {
		if formula.Name == name {
			return dashboardFormulaAlias(i)
		}
	}
	for i, breakdown := range q.spec.Breakdowns {
		if breakdown == name {
			return dashboardBreakdownAlias(i)
		}
	}
	return ""
}

// categoricalStatement groups by the breakdowns only.
func (q *dashboardTileQuery) categoricalStatement(from, to time.Time) (dashboardTileStatement, error) {
	b := &dashboardSQLBuilder{}
	b.write("select " + strings.Join(append(q.breakdownAliases(), q.valueAliases()...), ", ") + " from (")
	if err := q.writeValues(b, from, to, nil, false); err != nil {
		return dashboardTileStatement{}, err
	}
	b.write(")")
	q.writeHavings(b, false)
	q.writeOrder(b, false)
	if q.limit > 0 {
		b.write(fmt.Sprintf(" limit %d", q.limit))
	}
	return b.statement(), nil
}

// A having filters on the whole-range value, keeping or removing the entire
// time series. The whole-range row is needed to evaluate it.
func (q *dashboardTileQuery) timeStatement(from, to time.Time, bucket dashboardZonedBucket, withTotal bool) (dashboardTileStatement, error) {
	if len(q.spec.Breakdowns) > 0 {
		return q.timeStatementWithGroups(from, to, bucket)
	}
	b := &dashboardSQLBuilder{}
	b.write("select ")
	if withTotal {
		b.write(dashboardTotalAlias + ", ")
	}
	b.write("formatDateTime("+dashboardTimeAlias+", ?), "+strings.Join(q.valueAliases(), ", ")+" from (", bucket.datetimeFormat())
	if !withTotal && len(q.spec.Havings) == 0 {
		if err := q.writeValues(b, from, to, &bucket, false); err != nil {
			return dashboardTileStatement{}, err
		}
		b.write(")")
		q.writeOrder(b, true)
		return b.statement(), nil
	}

	b.write("select *")
	used := map[string]bool{}
	for _, having := range q.spec.Havings {
		alias := q.alias(having.By)
		if !used[alias] {
			used[alias] = true
			b.write(fmt.Sprintf(", any(if(%s, %s, null)) over () as %s", dashboardTotalAlias, alias, dashboardRangeAlias(alias)))
		}
	}
	b.write(" from (")
	if err := q.writeValues(b, from, to, &bucket, true); err != nil {
		return dashboardTileStatement{}, err
	}
	b.write("))")
	q.writeHavings(b, true)
	if !withTotal {
		if len(q.spec.Havings) > 0 {
			b.write(" and not " + dashboardTotalAlias)
		} else {
			b.write(" where not " + dashboardTotalAlias)
		}
	}
	q.writeOrder(b, true)
	return b.statement(), nil
}

// Group selection uses whole-range values so the limit keeps complete lines.
func (q *dashboardTileQuery) timeStatementWithGroups(from, to time.Time, bucket dashboardZonedBucket) (dashboardTileStatement, error) {
	b := &dashboardSQLBuilder{}
	breakdowns := q.breakdownAliases()
	joined := strings.Join(breakdowns, ", ")
	b.write("with __groups as (select " + joined + " from (")
	if err := q.writeValues(b, from, to, nil, false); err != nil {
		return dashboardTileStatement{}, err
	}
	b.write(")")
	q.writeHavings(b, false)
	q.writeOrder(b, false)
	b.write(fmt.Sprintf(" limit %d", q.limit))
	b.write(") ")

	b.write("select formatDateTime("+dashboardTimeAlias+", ?), "+strings.Join(append(breakdowns, q.valueAliases()...), ", ")+" from (", bucket.datetimeFormat())
	if err := q.writeValues(b, from, to, &bucket, false); err != nil {
		return dashboardTileStatement{}, err
	}
	b.write(")")
	if len(breakdowns) == 1 {
		b.write(" where " + joined + " in (select " + joined + " from __groups)")
	} else {
		b.write(" where (" + joined + ") in (select " + joined + " from __groups)")
	}
	q.writeOrder(b, true)
	return b.statement(), nil
}

// A having compares against the whole-range value when inRange is true.
func (q *dashboardTileQuery) writeHavings(b *dashboardSQLBuilder, inRange bool) {
	for i, having := range q.spec.Havings {
		if i == 0 {
			b.write(" where ")
		} else {
			b.write(" and ")
		}
		column := q.alias(having.By)
		if inRange {
			column = dashboardRangeAlias(column)
		}
		b.write(column+" "+dashboardComparisonSQL[having.Operator]+" ?", having.Value)
	}
}

var dashboardComparisonSQL = map[dynamicquery.Operator]string{
	dynamicquery.OperatorEq:  "=",
	dynamicquery.OperatorNeq: "!=",
	dynamicquery.OperatorGt:  ">",
	dynamicquery.OperatorGte: ">=",
	dynamicquery.OperatorLt:  "<",
	dynamicquery.OperatorLte: "<=",
}

// writeOrder writes the orders, then the breakdowns ascending, so rows that
// are equal on the orders have a fixed order. A time chart orders by time
// first.
func (q *dashboardTileQuery) writeOrder(b *dashboardSQLBuilder, byTime bool) {
	terms := []string{}
	if byTime {
		terms = append(terms, dashboardTimeAlias)
	}
	used := map[string]bool{}
	for _, order := range q.spec.Orders {
		alias := q.alias(order.By)
		used[alias] = true
		terms = append(terms, alias+" "+order.Direction)
	}
	for _, alias := range q.breakdownAliases() {
		if !used[alias] {
			terms = append(terms, alias+" asc")
		}
	}
	if len(terms) > 0 {
		b.write(" order by " + strings.Join(terms, ", "))
	}
}

// Collections sharing a table and breakdown expressions can share a scan;
// each calculation must still use only its collection's rows.
type dashboardScan struct {
	collections []*DashboardCollection
	breakdowns  []string
}

func (q *dashboardTileQuery) scans() ([]*dashboardScan, error) {
	scans := []*dashboardScan{}
	for _, collection := range q.collections {
		breakdowns := make([]string, len(q.spec.Breakdowns))
		for i, name := range q.spec.Breakdowns {
			field, _, err := q.field(collection, name)
			if err != nil {
				return nil, err
			}
			breakdowns[i] = field.Expr
			// UUID columns store the nil UUID when unset. Convert it to null so the
			// breakdown shows (not set), consistent with the filters.
			if field.ValueType == dynamicquery.ValueTypeUUID {
				breakdowns[i] = "nullIf(" + field.Expr + ", toUUID('" + uuid.Nil.String() + "'))"
			}
		}
		index := slices.IndexFunc(scans, func(scan *dashboardScan) bool {
			first := scan.collections[0]
			return first.table == collection.table && first.timeColumn == collection.timeColumn && slices.Equal(scan.breakdowns, breakdowns)
		})
		if index < 0 {
			scans = append(scans, &dashboardScan{breakdowns: breakdowns})
			index = len(scans) - 1
		}
		scans[index].collections = append(scans[index].collections, collection)
	}
	return scans, nil
}

// Each scan produces an aggregate subquery joined by bucket and breakdowns.
// A nil bucket groups only by breakdowns; withTotal adds a whole-range row
// marked by the total column.
func (q *dashboardTileQuery) writeValues(b *dashboardSQLBuilder, from, to time.Time, bucket *dashboardZonedBucket, withTotal bool) error {
	scans, err := q.scans()
	if err != nil {
		return err
	}
	keys := q.breakdownAliases()
	if bucket != nil {
		keys = append([]string{dashboardTimeAlias}, keys...)
	}
	if withTotal {
		keys = append([]string{dashboardTotalAlias}, keys...)
	}

	selects := []string{}
	for _, key := range keys {
		if len(scans) == 1 {
			selects = append(selects, key)
		} else {
			selects = append(selects, dashboardJoinedKey(key, len(scans))+" as "+key)
		}
	}
	for i, calc := range q.spec.Calculations {
		selects = append(selects, q.calcValueSQL(calc.Name)+" as "+dashboardCalcAlias(i))
	}
	for i, node := range q.formulas {
		selects = append(selects, node.sql(q.calcValueSQL)+" as "+dashboardFormulaAlias(i))
	}
	b.write("select " + strings.Join(selects, ", ") + " from ")

	for i, scan := range scans {
		if i > 0 {
			if len(keys) == 0 {
				b.write(" cross join ")
			} else {
				b.write(" full outer join ")
			}
		}
		b.write("(")
		if err := q.writeScanAggregate(b, scan, from, to, bucket, withTotal); err != nil {
			return err
		}
		b.write(fmt.Sprintf(") as __d%d", i))
		if i > 0 && len(keys) > 0 {
			conditions := make([]string, len(keys))
			for k, key := range keys {
				conditions[k] = fmt.Sprintf("isNotDistinctFrom(%s, __d%d.%s)", dashboardJoinedKey(key, i), i, key)
			}
			b.write(" on " + strings.Join(conditions, " and "))
		}
	}
	return nil
}

// dashboardJoinedKey is a key from the first subquery with the group.
// Keys are matched with isNotDistinctFrom so null breakdowns from different
// collections join into one group.
func dashboardJoinedKey(key string, n int) string {
	if n == 1 {
		return "__d0." + key
	}
	parts := make([]string, n)
	for i := range parts {
		parts[i] = fmt.Sprintf("__d%d.%s", i, key)
	}
	return "coalesce(" + strings.Join(parts, ", ") + ")"
}

// calcValueSQL is the value of a calculation in the joined row, with 0 for a
// missing count or sum.
func (q *dashboardTileQuery) calcValueSQL(name string) string {
	for i, calc := range q.spec.Calculations {
		if calc.Name != name {
			continue
		}
		if calc.Op.zeroWhenMissing() {
			return fmt.Sprintf("coalesce(%s, 0)", dashboardAggregateAlias(i))
		}
		return dashboardAggregateAlias(i)
	}
	return "null"
}

// A collection's rows are defined by its condition, filters, and picked
// control values.
func (q *dashboardTileQuery) rowCondition(collection *DashboardCollection, from, to time.Time) (dashboardTileStatement, error) {
	b := &dashboardSQLBuilder{}
	separator := ""
	if collection.condition != "" {
		b.write(collection.condition)
		separator = " and "
	}
	for _, tree := range []*dynamicquery.ExprTree{q.spec.Filters, q.controls} {
		if tree == nil {
			continue
		}
		predicate, err := q.bind(collection, tree, from, to)
		if err != nil {
			return dashboardTileStatement{}, err
		}
		b.write(separator+"("+predicate.SQL+")", predicate.Args...)
		separator = " and "
	}
	return b.statement(), nil
}

// A shared scan reads rows from all its collections, so each calculation
// must filter for its own collection.
func (q *dashboardTileQuery) writeScanAggregate(b *dashboardSQLBuilder, scan *dashboardScan, from, to time.Time, bucket *dashboardZonedBucket, withTotal bool) error {
	conditions := make([]dashboardTileStatement, len(scan.collections))
	for i, collection := range scan.collections {
		condition, err := q.rowCondition(collection, from, to)
		if err != nil {
			return err
		}
		if condition.SQL == "" {
			condition.SQL = "true"
		}
		conditions[i] = condition
	}
	shared := len(scan.collections) > 1
	table := scan.collections[0].table
	timeColumn := scan.collections[0].timeColumn

	b.write("select ")
	separator := ""
	groupBy := []string{}
	if bucket != nil {
		b.write(bucket.sql(timeColumn)+" as "+dashboardTimeAlias, bucket.timezone)
		separator = ", "
		groupBy = append(groupBy, dashboardTimeAlias)
	}
	if withTotal {
		b.write(separator + "toBool(grouping(" + dashboardTimeAlias + ")) as " + dashboardTotalAlias)
		separator = ", "
	}
	for i, expr := range scan.breakdowns {
		b.write(separator + expr + " as " + dashboardBreakdownAlias(i))
		separator = ", "
		groupBy = append(groupBy, dashboardBreakdownAlias(i))
	}
	for i, calc := range q.spec.Calculations {
		c := slices.IndexFunc(scan.collections, func(collection *DashboardCollection) bool {
			return collection.Name == calc.Collection
		})
		if c < 0 {
			continue
		}
		var condition *dashboardTileStatement
		if shared {
			condition = &conditions[c]
		}
		b.write(separator)
		separator = ", "
		if err := q.writeAggregate(b, scan.collections[c], calc, condition, from, to); err != nil {
			return err
		}
		b.write(" as " + dashboardAggregateAlias(i))
	}

	b.write(" from " + table)
	b.write(" where team_id = toUUID(?) and app_id = toUUID(?)", q.teamID, q.appID)
	b.write(" and "+timeColumn+" >= ? and "+timeColumn+" <= ?", from, to)
	switch {
	case shared:
		for i, condition := range conditions {
			if i == 0 {
				b.write(" and (")
			} else {
				b.write(" or ")
			}
			b.write("("+condition.SQL+")", condition.Args...)
		}
		b.write(")")
	case conditions[0].SQL != "true":
		b.write(" and "+conditions[0].SQL, conditions[0].Args...)
	}
	switch {
	case withTotal:
		b.write(" group by grouping sets ((" + strings.Join(groupBy, ", ") + "), (" + strings.Join(groupBy[1:], ", ") + "))")
	case len(groupBy) > 0:
		b.write(" group by " + strings.Join(groupBy, ", "))
	}
	return nil
}

// The -If combinator limits a calculation to its collection and where clause.
// When no rows match, an aggregate returns 0 or NaN. Operations that return
// null for a missing group (zeroWhenMissing is false) use -OrNull to return
// null instead.
func (q *dashboardTileQuery) writeAggregate(b *dashboardSQLBuilder, collection *DashboardCollection, calc DashboardTileCalculation, condition *dashboardTileStatement, from, to time.Time) error {
	column := ""
	if calc.Field != "" {
		field, _, err := q.field(collection, calc.Field)
		if err != nil {
			return err
		}
		column = field.Expr
	}

	function := map[DashboardTileOp]string{
		dashboardOpCount:         "count",
		dashboardOpCountDistinct: "uniq",
		dashboardOpSum:           "sum",
		dashboardOpAvg:           "avg",
		dashboardOpMin:           "min",
		dashboardOpMax:           "max",
	}[calc.Op]
	parameters := ""
	if quantile, ok := dashboardQuantiles[calc.Op]; ok {
		function, parameters = "quantile", "("+quantile+")"
	}

	predicates := []dashboardTileStatement{}
	if condition != nil {
		predicates = append(predicates, *condition)
	}
	if calc.Where != nil {
		predicate, err := q.bind(collection, calc.Where, from, to)
		if err != nil {
			return err
		}
		predicates = append(predicates, predicate)
	}

	combinator := ""
	arguments := column
	args := []any{}
	if len(predicates) > 0 {
		combinator = "If"
		texts := make([]string, len(predicates))
		for i, predicate := range predicates {
			texts[i] = predicate.SQL
			if len(predicates) > 1 {
				texts[i] = "(" + predicate.SQL + ")"
			}
			args = append(args, predicate.Args...)
		}
		arguments = strings.TrimPrefix(column+", "+strings.Join(texts, " and "), ", ")
	}
	if !calc.Op.zeroWhenMissing() {
		combinator += "OrNull"
	}
	b.write(function+combinator+parameters+"("+arguments+")", args...)
	return nil
}

// bind writes a filter tree as SQL on the collection's table. Conditions on
// custom fields read the collection's attribute table for the date range.
func (q *dashboardTileQuery) bind(collection *DashboardCollection, tree *dynamicquery.ExprTree, from, to time.Time) (dashboardTileStatement, error) {
	byKey := maps.Clone(collection.Source.Columns.ByKey)
	customFields := map[string]dynamicquery.Field{}
	for _, key := range dashboardTreeKeys(tree) {
		if _, ok := byKey[key]; ok {
			continue
		}
		field, ok, err := q.field(collection, key)
		if err != nil || !ok {
			return dashboardTileStatement{}, fmt.Errorf("field %q of collection %q was not checked", key, collection.Name)
		}
		if strings.HasPrefix(key, dynamicquery.CustomKeyPrefix) {
			customFields[key] = field.Field
			continue
		}
		byKey[key] = dashboardFilterColumn(field)
	}
	columns := &dynamicquery.Columns{Dialect: dynamicquery.DialectClickHouse, ByKey: byKey}

	var customBinder dynamicquery.CustomGroupBinder
	if collection.CustomKeySource != nil {
		customBinder = &dynamicquery.CustomBinder{
			Source:       *collection.CustomKeySource,
			Scope:        dynamicquery.CustomKeyScope{TeamID: q.teamID, AppID: q.appID, From: from, To: to},
			FieldsByName: customFields,
		}
	}
	stmt, err := dynamicquery.BindTree(tree, columns, customBinder)
	if err != nil {
		return dashboardTileStatement{}, err
	}
	defer stmt.Close()
	return dashboardTileStatement{SQL: stmt.String(), Args: append([]any{}, stmt.Args()...)}, nil
}

// The kinds of the columns of a tile result.
const (
	dashboardColumnKindTime      = "time"
	dashboardColumnKindBreakdown = "breakdown"
	dashboardColumnKindValue     = "value"
)

// DashboardTileResultColumn says what one column of a tile result holds and how
// the dashboard formats its values.
type DashboardTileResultColumn struct {
	Name     string              `json:"name"`
	Kind     string              `json:"kind"`
	Unit     DashboardUnit       `json:"unit,omitempty"`
	Label    *DashboardTileLabel `json:"label,omitempty"`
	Decimals *int                `json:"decimals,omitempty"`
}

// DashboardTileResult is the data of a tile. Total is set for stat_sparkline
// only, with the value over the whole range; its rows are the buckets of the
// sparkline.
type DashboardTileResult struct {
	Columns []DashboardTileResultColumn `json:"columns"`
	Rows    [][]any                     `json:"rows"`
	Total   []any                       `json:"total,omitempty"`
	Bucket  *DashboardTileBucket        `json:"bucket,omitempty"`
}

// resultColumns lists the columns of the rows that statements read: the time
// bucket on charts with buckets, the breakdowns and the values.
func (q *dashboardTileQuery) resultColumns() []DashboardTileResultColumn {
	columns := []DashboardTileResultColumn{}
	if q.spec.ChartType.groupsByTime() || q.spec.ChartType == dashboardChartStatSparkline {
		columns = append(columns, DashboardTileResultColumn{Name: "time", Kind: dashboardColumnKindTime})
	}
	for _, name := range q.spec.Breakdowns {
		columns = append(columns, DashboardTileResultColumn{Name: name, Kind: dashboardColumnKindBreakdown})
	}
	if len(q.spec.Formulas) > 0 {
		for _, formula := range q.spec.Formulas {
			columns = append(columns, DashboardTileResultColumn{Name: formula.Name, Kind: dashboardColumnKindValue, Unit: formula.Unit, Label: formula.Label, Decimals: formula.Decimals})
		}
		return columns
	}
	for _, calc := range q.spec.Calculations {
		column := DashboardTileResultColumn{Name: calc.Name, Kind: dashboardColumnKindValue, Label: calc.Label, Decimals: calc.Decimals}
		if calc.Op.usesUnit() {
			collection, _ := FindDashboardCollection(calc.Collection)
			if field, ok, _ := q.field(collection, calc.Field); ok {
				column.Unit = field.Unit
			}
		}
		columns = append(columns, column)
	}
	return columns
}

// DashboardCollectionSummary describes a collection shown in the collection picker.
type DashboardCollectionSummary struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Group       string `json:"group"`
	Description string `json:"description"`
}

func ListDashboardCollections() []DashboardCollectionSummary {
	summaries := make([]DashboardCollectionSummary, len(dashboardCollections))
	for i, collection := range dashboardCollections {
		summaries[i] = DashboardCollectionSummary{Name: collection.Name, Label: collection.Label, Group: collection.Group, Description: collection.Description}
	}
	return summaries
}

// DashboardTileField describes a field available to a tile. Its flags show
// where the field can be used: Breakdown for breakdowns, Calculate for numeric
// calculations, CountDistinct for distinct counts, and Control for controls.
// Every field can be used in a filter. Values contains the fixed values for
// enum and bool fields.
type DashboardTileField struct {
	Name                string                           `json:"name"`
	Label               string                           `json:"label"`
	Description         string                           `json:"description"`
	Group               string                           `json:"group"`
	ValueType           dynamicquery.ValueType           `json:"value_type"`
	Operators           []dynamicquery.Operator          `json:"operators"`
	ValueSuggestionMode dynamicquery.ValueSuggestionMode `json:"value_suggestion_mode"`
	Values              []string                         `json:"values,omitempty"`
	Unit                DashboardUnit                    `json:"unit,omitempty"`
	Breakdown           bool                             `json:"breakdown"`
	Calculate           bool                             `json:"calculate"`
	CountDistinct       bool                             `json:"count_distinct"`
	Control             bool                             `json:"control"`
	// NamePrefix marks a field that stands for multiple fields, such as
	// request headers. The user adds a name after the prefix to form the
	// complete field name.
	NamePrefix string `json:"name_prefix,omitempty"`
}

func newDashboardTileField(field dashboardCollectionField) DashboardTileField {
	return DashboardTileField{
		Name:                field.Name,
		Label:               field.Label,
		Description:         field.Description,
		Group:               field.Group,
		ValueType:           field.ValueType,
		Operators:           field.Operators,
		ValueSuggestionMode: field.ValueSuggestionMode,
		Values:              field.EnumValues,
		Unit:                field.Unit,
		Breakdown:           field.Breakdown,
		Calculate:           field.Calculate,
		CountDistinct:       field.Expr != "",
		Control:             field.canBeControl(),
	}
}

// sharedWith limits the field to the uses and operators it shares with the
// same field in another collection. A tile spec checks filters, breakdowns,
// and controls against every collection in the tile.
func (field DashboardTileField) sharedWith(other DashboardTileField) DashboardTileField {
	field.Operators = slices.DeleteFunc(slices.Clone(field.Operators), func(operator dynamicquery.Operator) bool {
		return !slices.Contains(other.Operators, operator)
	})
	field.Breakdown = field.Breakdown && other.Breakdown
	field.Calculate = field.Calculate && other.Calculate
	field.CountDistinct = field.CountDistinct && other.CountDistinct
	field.Control = field.Control && other.Control
	return field
}

// canBeControl reports whether a picker can offer the field's values. The
// picked values become an in condition, or an eq condition for a bool field.
func (field dashboardCollectionField) canBeControl() bool {
	if field.ValueType == dynamicquery.ValueTypeBool {
		return slices.Contains(field.Operators, dynamicquery.OperatorEq)
	}
	if !slices.Contains(field.Operators, dynamicquery.OperatorIn) {
		return false
	}
	return len(field.EnumValues) > 0 || field.ValueSuggestionMode != dynamicquery.ValueSuggestionModeNone
}

// GetDashboardTileFields lists fields available in every collection, plus
// matching custom fields. It also includes the custom and header fields named
// in names, even if they are outside the list limit. truncated is true when
// the app has more custom fields than the list can show.
func GetDashboardTileFields(ctx context.Context, rch driver.Conn, teamID, appID uuid.UUID, collections []*DashboardCollection, names []string, search string, releaseMode, debugMode bool) (fields []DashboardTileField, truncated bool, err error) {
	ctx, span := startDashboardSpan(ctx, "dashboard.fields", appID,
		attribute.String("dashboard.team_id", teamID.String()),
		attribute.StringSlice("dashboard.collections", dashboardCollectionNames(collections)),
		attribute.Int("dashboard.names", len(names)),
		attribute.Bool("dashboard.search", search != ""))
	defer func() {
		endDashboardSpan(span, err,
			attribute.Int("dashboard.fields", len(fields)),
			attribute.Bool("dashboard.truncated", truncated))
	}()

	if len(collections) == 0 {
		return nil, false, dashboardTileSpecErrorf("give at least one collection")
	}
	ctx = fieldQueryCtx(ctx, teamID, releaseMode, debugMode, "dashboard_fields")
	fields = []DashboardTileField{}
	for _, field := range collections[0].fields {
		shared := newDashboardTileField(field)
		inEach := true
		for _, collection := range collections[1:] {
			other, ok := collection.byName[field.Name]
			if !ok || other.ValueType != field.ValueType {
				inEach = false
				break
			}
			shared = shared.sharedWith(newDashboardTileField(other))
		}
		if inEach {
			fields = append(fields, shared)
		}
	}
	fields = append(fields, dashboardPrefixKindFields(collections)...)

	var custom []dynamicquery.Field
	for i, collection := range collections {
		if !collection.hasCustomFields() {
			return fields, false, nil
		}
		collectionFields, collectionTruncated, err := collection.ListCustomFields(ctx, rch, teamID, appID, names, search, dynamicquery.CustomKeyLimit)
		if err != nil {
			return nil, false, err
		}
		truncated = truncated || collectionTruncated
		if i == 0 {
			custom = collectionFields
			continue
		}
		custom = slices.DeleteFunc(custom, func(field dynamicquery.Field) bool {
			return !slices.ContainsFunc(collectionFields, func(other dynamicquery.Field) bool {
				return other.Name == field.Name && other.ValueType == field.ValueType
			})
		})
	}
	for _, attribute := range custom {
		fields = append(fields, newDashboardTileField(dashboardCustomField(attribute)))
	}
	return fields, truncated, nil
}

func dashboardPrefixKindFields(collections []*DashboardCollection) []DashboardTileField {
	fields := []DashboardTileField{}
	for _, kind := range dashboardPrefixKinds {
		inEach := !slices.ContainsFunc(collections, func(collection *DashboardCollection) bool {
			return collection.Name != kind.collection
		})
		if !inEach {
			continue
		}
		field := newDashboardTileField(kind.field(kind.prefix, ""))
		field.Name = strings.TrimSuffix(kind.prefix, ".")
		field.Label = kind.label
		field.Description = kind.description
		field.NamePrefix = kind.prefix
		fields = append(fields, field)
	}
	return fields
}

// DashboardFieldNameError explains why a spec cannot use a field name.
type DashboardFieldNameError struct {
	Name    string `json:"name"`
	Message string `json:"message"`
}

// DashboardPrefixNameErrors reports requested prefix fields that are invalid
// or unavailable in a collection.
func DashboardPrefixNameErrors(collections []*DashboardCollection, names []string) []DashboardFieldNameError {
	nameErrors := []DashboardFieldNameError{}
	for _, name := range names {
		if !slices.ContainsFunc(dashboardPrefixKinds, func(kind dashboardPrefixKind) bool { return strings.HasPrefix(name, kind.prefix) }) {
			continue
		}
		for _, collection := range collections {
			_, ok, err := collection.field(name)
			if err != nil {
				nameErrors = append(nameErrors, DashboardFieldNameError{Name: name, Message: err.Error()})
				break
			}
			if !ok {
				nameErrors = append(nameErrors, DashboardFieldNameError{Name: name, Message: fmt.Sprintf("collection %q has no field %q", collection.Name, name)})
				break
			}
		}
	}
	return nameErrors
}

// DashboardTileFieldGroups returns field groups in the order they first appear.
func DashboardTileFieldGroups(fields []DashboardTileField) []string {
	groups := []string{}
	for _, field := range fields {
		if !slices.Contains(groups, field.Group) {
			groups = append(groups, field.Group)
		}
	}
	return groups
}

// SuggestDashboardTileFieldValues returns suggested values for a field in a
// control or filter. It combines suggestions from each collection without
// duplicates.
func SuggestDashboardTileFieldValues(ctx context.Context, rch driver.Conn, teamID, appID uuid.UUID, collections []*DashboardCollection, name string, valueRequest dynamicquery.ValueRequest, releaseMode, debugMode bool) (merged dynamicquery.ValueList, err error) {
	limit := valueRequest.Limit
	if limit <= 0 {
		limit = dynamicquery.DefaultValueLimit
	}
	ctx, span := startDashboardSpan(ctx, "dashboard.field_values", appID,
		attribute.String("dashboard.team_id", teamID.String()),
		attribute.StringSlice("dashboard.collections", dashboardCollectionNames(collections)),
		attribute.String("dashboard.field", name),
		attribute.Int("dashboard.limit", limit),
		attribute.Bool("dashboard.search", valueRequest.Search != ""))
	defer func() {
		endDashboardSpan(span, err,
			attribute.Int("dashboard.values", len(merged.Values)),
			attribute.Bool("dashboard.truncated", merged.Truncated))
	}()

	if len(collections) == 0 {
		return dynamicquery.ValueList{}, dashboardTileSpecErrorf("give at least one collection")
	}
	ctx = fieldQueryCtx(ctx, teamID, releaseMode, debugMode, "dashboard_field_values")
	merged = dynamicquery.ValueList{Values: []dynamicquery.Value{}}
	for _, collection := range collections {
		field, ok, err := collection.field(name)
		if err != nil {
			return dynamicquery.ValueList{}, err
		}
		if !ok && strings.HasPrefix(name, dynamicquery.CustomKeyPrefix) && collection.hasCustomFields() {
			var attribute dynamicquery.Field
			attribute, ok, err = collection.FindCustomField(ctx, rch, teamID, appID, name)
			if err != nil {
				return dynamicquery.ValueList{}, err
			}
			field = dashboardCustomField(attribute)
		}
		if !ok {
			return dynamicquery.ValueList{}, dashboardTileSpecErrorf("collection %q has no field %q", collection.Name, name)
		}
		if !field.canBeControl() {
			return dynamicquery.ValueList{}, dashboardTileSpecErrorf("field %q has no values to pick from", name)
		}
		valueList, err := collection.SuggestValues(ctx, nil, rch, teamID, appID, field.Field, valueRequest)
		if err != nil {
			return dynamicquery.ValueList{}, fmt.Errorf("suggest values of %q in collection %q: %w", name, collection.Name, err)
		}
		merged.Truncated = merged.Truncated || valueList.Truncated
		for _, value := range valueList.Values {
			if !slices.ContainsFunc(merged.Values, func(other dynamicquery.Value) bool { return other.Text == value.Text }) {
				merged.Values = append(merged.Values, value)
			}
		}
	}
	if len(merged.Values) > limit {
		merged.Values = merged.Values[:limit]
		merged.Truncated = true
	}
	return merged, nil
}
