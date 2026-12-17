package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"backend/libs/chquery"
	"backend/libs/dynamicquery"
	"backend/libs/filter"
	"backend/libs/measure"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// pathIDs parses the app id and the other ids of the path, writing a 400 and
// returning false when one is invalid.
func pathIDs(c *gin.Context, names ...string) (appID uuid.UUID, ids []uuid.UUID, ok bool) {
	appID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": `app id invalid or missing`})
		return uuid.Nil, nil, false
	}
	for _, name := range names {
		id, err := uuid.Parse(c.Param(name))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("%s id invalid or missing", strings.TrimSuffix(name, "Id"))})
			return uuid.Nil, nil, false
		}
		ids = append(ids, id)
	}
	return appID, ids, true
}

func bindJSON[T interface{ Validate() error }](c *gin.Context) (value T, ok bool) {
	if err := c.ShouldBindJSON(&value); err != nil {
		msg := `invalid request payload`
		fmt.Println(msg, err)
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return value, false
	}
	if err := value.Validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return value, false
	}
	return value, true
}

func respondDashboardError(c *gin.Context, msg string, err error) {
	var specErr *measure.DashboardTileSpecError
	var filterErr *dynamicquery.ValidationError
	switch {
	case errors.Is(err, measure.ErrDashboardNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "Dashboard not found"})
	case errors.Is(err, measure.ErrDashboardTileNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "Tile not found"})
	case errors.Is(err, measure.ErrDashboardTileOverlap):
		c.JSON(http.StatusConflict, gin.H{"error": "Dashboard has changed, please refresh the page"})
	case errors.Is(err, measure.ErrDashboardTileLimit):
		c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("Up to %d tiles can be added to a dashboard, please remove one to add another", measure.MaxDashboardTiles)})
	case errors.Is(err, measure.ErrDashboardLayoutTiles):
		c.JSON(http.StatusConflict, gin.H{"error": "Dashboard tiles have changed, please arrange the tiles again"})
	case errors.Is(err, measure.ErrPinnedDashboardsChanged):
		c.JSON(http.StatusConflict, gin.H{"error": "Pinned dashboards have changed, refresh the page to see the latest pins"})
	case errors.Is(err, measure.ErrPinnedDashboardsFull):
		c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("Up to %d dashboards can be pinned, unpin one to pin another", measure.MaxPinnedDashboards)})
	case errors.As(err, &filterErr):
		respondFilterError(c, err)
	case errors.As(err, &specErr):
		c.JSON(http.StatusBadRequest, gin.H{"error": specErr.Message})
	case chquery.IsLimitError(err):
		fmt.Println(msg, err)
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": queryLimitMessage})
	default:
		fmt.Println(msg, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": msg})
	}
}

// GetDashboards returns a page of an app's dashboards, most recently updated
// first.
func (h Handlers) GetDashboards(c *gin.Context) {
	appID, _, ok := pathIDs(c)
	if !ok {
		return
	}

	query := struct {
		Search string `form:"search"`
		Limit  int    `form:"limit"`
		Offset int    `form:"offset"`
	}{Limit: filter.DefaultPaginationLimit}
	if err := c.ShouldBindQuery(&query); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse query parameters", "details": err.Error()})
		return
	}
	if query.Limit < 1 || query.Limit > filter.MaxPaginationLimit {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("`limit` must be between 1 and %d", filter.MaxPaginationLimit)})
		return
	}
	if query.Offset < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "`offset` cannot be negative"})
		return
	}

	if _, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardRead); !ok {
		return
	}
	dashboards, next, previous, err := measure.GetDashboards(c.Request.Context(), h.Deps.PgPool, appID, query.Search, query.Limit, query.Offset)
	if err != nil {
		respondDashboardError(c, "error fetching dashboards", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"results": dashboards,
		"meta":    gin.H{"next": next, "previous": previous},
	})
}

func (h Handlers) GetPinnedDashboards(c *gin.Context) {
	appID, _, ok := pathIDs(c)
	if !ok {
		return
	}
	if _, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardRead); !ok {
		return
	}
	dashboards, err := measure.GetPinnedDashboards(c.Request.Context(), h.Deps.PgPool, appID)
	if err != nil {
		respondDashboardError(c, "error fetching pinned dashboards", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"results": dashboards})
}

type pinnedDashboardsOrder struct {
	DashboardIDs []uuid.UUID `json:"dashboard_ids" binding:"required"`
}

func (pinnedDashboardsOrder) Validate() error { return nil }

func (h Handlers) ReorderPinnedDashboards(c *gin.Context) {
	appID, _, ok := pathIDs(c)
	if !ok {
		return
	}
	if _, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardAll); !ok {
		return
	}
	order, ok := bindJSON[pinnedDashboardsOrder](c)
	if !ok {
		return
	}
	dashboards, err := measure.ReorderPinnedDashboards(c.Request.Context(), h.Deps.PgPool, appID, order.DashboardIDs)
	if err != nil {
		respondDashboardError(c, "error reordering pinned dashboards", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"results": dashboards})
}

func (h Handlers) PinDashboard(c *gin.Context) {
	h.setDashboardPinned(c, true)
}

func (h Handlers) UnpinDashboard(c *gin.Context) {
	h.setDashboardPinned(c, false)
}

func (h Handlers) setDashboardPinned(c *gin.Context, pinned bool) {
	appID, ids, ok := pathIDs(c, "dashboardId")
	if !ok {
		return
	}
	if _, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardAll); !ok {
		return
	}
	dashboard, err := measure.SetDashboardPinned(c.Request.Context(), h.Deps.PgPool, appID, ids[0], pinned)
	if err != nil {
		respondDashboardError(c, "error changing dashboard pin", err)
		return
	}
	c.JSON(http.StatusOK, dashboard)
}

func (h Handlers) CreateDashboard(c *gin.Context) {
	appID, _, ok := pathIDs(c)
	if !ok {
		return
	}
	if _, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardAll); !ok {
		return
	}
	draft, ok := bindJSON[measure.DashboardDraft](c)
	if !ok {
		return
	}
	dashboard, err := measure.CreateDashboard(c.Request.Context(), h.Deps.PgPool, appID, c.GetString("userId"), draft)
	if err != nil {
		respondDashboardError(c, "error creating dashboard", err)
		return
	}
	c.JSON(http.StatusCreated, dashboard)
}

func (h Handlers) GetDashboard(c *gin.Context) {
	appID, ids, ok := pathIDs(c, "dashboardId")
	if !ok {
		return
	}
	if _, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardRead); !ok {
		return
	}
	dashboard, err := measure.GetDashboard(c.Request.Context(), h.Deps.PgPool, appID, ids[0])
	if err != nil {
		respondDashboardError(c, "error fetching dashboard", err)
		return
	}
	c.JSON(http.StatusOK, dashboard)
}

func (h Handlers) UpdateDashboard(c *gin.Context) {
	appID, ids, ok := pathIDs(c, "dashboardId")
	if !ok {
		return
	}
	if _, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardAll); !ok {
		return
	}
	draft, ok := bindJSON[measure.DashboardDraft](c)
	if !ok {
		return
	}
	dashboard, err := measure.UpdateDashboard(c.Request.Context(), h.Deps.PgPool, appID, ids[0], draft)
	if err != nil {
		respondDashboardError(c, "error updating dashboard", err)
		return
	}
	c.JSON(http.StatusOK, dashboard)
}

func (h Handlers) DeleteDashboard(c *gin.Context) {
	appID, ids, ok := pathIDs(c, "dashboardId")
	if !ok {
		return
	}
	if _, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardAll); !ok {
		return
	}
	if err := measure.DeleteDashboard(c.Request.Context(), h.Deps.PgPool, appID, ids[0]); err != nil {
		respondDashboardError(c, "error deleting dashboard", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": "done"})
}

func (h Handlers) CreateDashboardTile(c *gin.Context) {
	appID, ids, ok := pathIDs(c, "dashboardId")
	if !ok {
		return
	}
	teamID, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardAll)
	if !ok {
		return
	}
	newTile, ok := bindJSON[measure.NewDashboardTile](c)
	if !ok {
		return
	}
	if !h.checkTileSpec(c, teamID, appID, newTile.DashboardTileDraft) {
		return
	}
	tile, err := measure.CreateDashboardTile(c.Request.Context(), h.Deps.PgPool, appID, ids[0], newTile)
	if err != nil {
		respondDashboardError(c, "error creating tile", err)
		return
	}
	c.JSON(http.StatusCreated, tile)
}

func (h Handlers) UpdateDashboardTile(c *gin.Context) {
	appID, ids, ok := pathIDs(c, "dashboardId", "tileId")
	if !ok {
		return
	}
	teamID, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardAll)
	if !ok {
		return
	}
	draft, ok := bindJSON[measure.DashboardTileDraft](c)
	if !ok {
		return
	}
	if !h.checkTileSpec(c, teamID, appID, draft) {
		return
	}
	tile, err := measure.UpdateDashboardTile(c.Request.Context(), h.Deps.PgPool, appID, ids[0], ids[1], draft)
	if err != nil {
		respondDashboardError(c, "error updating tile", err)
		return
	}
	c.JSON(http.StatusOK, tile)
}

// checkTileSpec checks the spec of a tile before it is saved, writing a 400
// and returning false when the spec cannot run.
func (h Handlers) checkTileSpec(c *gin.Context, teamID, appID uuid.UUID, draft measure.DashboardTileDraft) bool {
	spec, err := measure.ParseDashboardTileSpec(draft.Spec)
	if err == nil {
		_, err = measure.PrepareDashboardTileSpec(c.Request.Context(), h.Deps.RchPool, teamID, appID, spec)
	}
	if err != nil {
		respondDashboardError(c, "error checking tile spec", err)
		return false
	}
	return true
}

func (h Handlers) DeleteDashboardTile(c *gin.Context) {
	appID, ids, ok := pathIDs(c, "dashboardId", "tileId")
	if !ok {
		return
	}
	if _, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardAll); !ok {
		return
	}
	if err := measure.DeleteDashboardTile(c.Request.Context(), h.Deps.PgPool, appID, ids[0], ids[1]); err != nil {
		respondDashboardError(c, "error deleting tile", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": "done"})
}

func (h Handlers) SetDashboardLayout(c *gin.Context) {
	appID, ids, ok := pathIDs(c, "dashboardId")
	if !ok {
		return
	}
	if _, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardAll); !ok {
		return
	}
	layout, ok := bindJSON[measure.DashboardLayout](c)
	if !ok {
		return
	}
	dashboard, err := measure.SetDashboardLayout(c.Request.Context(), h.Deps.PgPool, appID, ids[0], layout)
	if err != nil {
		respondDashboardError(c, "error saving dashboard layout", err)
		return
	}
	c.JSON(http.StatusOK, dashboard)
}

func tileRange(c *gin.Context) (from, to time.Time, timezone string, ok bool) {
	var query struct {
		From     time.Time `form:"from" time_format:"2006-01-02T15:04:05Z07:00" binding:"required"`
		To       time.Time `form:"to" time_format:"2006-01-02T15:04:05Z07:00" binding:"required"`
		Timezone string    `form:"timezone"`
	}
	if err := c.ShouldBindQuery(&query); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "`from` and `to` must be ISO times", "details": err.Error()})
		return from, to, timezone, false
	}
	if query.To.Before(query.From) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "`from` cannot be later than `to`"})
		return from, to, timezone, false
	}
	if query.Timezone == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing required field `timezone`"})
		return from, to, timezone, false
	}
	if _, err := time.LoadLocation(query.Timezone); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("`timezone` must be a valid IANA time zone name, got %q", query.Timezone)})
		return from, to, timezone, false
	}
	return query.From, query.To, query.Timezone, true
}

// tileControls reads the selected filter from the `filter_expr` parameter.
// It writes a 400 response and returns false if the filter cannot be parsed.
func tileControls(c *gin.Context) (*dynamicquery.ExprTree, bool) {
	text := c.Query("filter_expr")
	if text == "" {
		return nil, true
	}
	tree, err := filter.ParseFilterExpr(text)
	if err != nil {
		respondFilterError(c, err)
		return nil, false
	}
	return tree, true
}

func (h Handlers) GetDashboardTileData(c *gin.Context) {
	appID, ids, ok := pathIDs(c, "dashboardId", "tileId")
	if !ok {
		return
	}
	from, to, timezone, ok := tileRange(c)
	if !ok {
		return
	}
	controls, ok := tileControls(c)
	if !ok {
		return
	}
	teamID, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardRead)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	tile, err := measure.GetDashboardTile(ctx, h.Deps.PgPool, appID, ids[0], ids[1])
	if err != nil {
		respondDashboardError(c, "error fetching tile", err)
		return
	}
	result, err := measure.RunDashboardTileQuery(ctx, h.Deps.RchPool, teamID, appID, tile.Spec, controls, from, to, timezone)
	if err != nil {
		respondDashboardError(c, "error running tile query", err)
		return
	}
	c.JSON(http.StatusOK, result)
}

type tileQueryPreview struct {
	Spec json.RawMessage `json:"spec"`
}

func (preview tileQueryPreview) Validate() error {
	_, err := measure.ParseDashboardTileSpec(preview.Spec)
	return err
}

// PreviewDashboardQuery runs an unsaved spec so the tile editor can show its
// result while the user edits it.
func (h Handlers) PreviewDashboardQuery(c *gin.Context) {
	appID, _, ok := pathIDs(c)
	if !ok {
		return
	}
	from, to, timezone, ok := tileRange(c)
	if !ok {
		return
	}
	controls, ok := tileControls(c)
	if !ok {
		return
	}
	teamID, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardRead)
	if !ok {
		return
	}
	preview, ok := bindJSON[tileQueryPreview](c)
	if !ok {
		return
	}
	spec, _ := measure.ParseDashboardTileSpec(preview.Spec)
	result, err := measure.RunDashboardTileQuery(c.Request.Context(), h.Deps.RchPool, teamID, appID, spec, controls, from, to, timezone)
	if err != nil {
		respondDashboardError(c, "error running query", err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h Handlers) GetDashboardCollections(c *gin.Context) {
	appID, _, ok := pathIDs(c)
	if !ok {
		return
	}
	if _, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardRead); !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{"collections": measure.ListDashboardCollections()})
}

// fieldCollections validates the collection names in a fields request.
// It writes a 400 response and returns false if any name is unknown.
func fieldCollections(c *gin.Context) ([]*measure.DashboardCollection, bool) {
	names := c.QueryArray("collection")
	if len(names) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "give the collections of the tile as `collection` parameters"})
		return nil, false
	}
	collections, err := measure.FindDashboardCollections(names)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return nil, false
	}
	return collections, true
}

// GetDashboardFields lists fields present in every given collection. The
// search parameter filters custom fields, and name parameters include custom
// fields beyond the truncated list. name_errors reports requested header
// fields that are invalid or missing from a collection.
func (h Handlers) GetDashboardFields(c *gin.Context) {
	appID, _, ok := pathIDs(c)
	if !ok {
		return
	}
	collections, ok := fieldCollections(c)
	if !ok {
		return
	}
	teamID, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardRead)
	if !ok {
		return
	}
	names := c.QueryArray("name")
	fields, truncated, err := measure.GetDashboardTileFields(c.Request.Context(), h.Deps.RchPool, teamID, appID, collections, names, c.Query("search"), gin.Mode() == gin.ReleaseMode, gin.Mode() == gin.DebugMode)
	if err != nil {
		respondDashboardError(c, "error listing fields", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"fields":                  fields,
		"field_groups":            measure.DashboardTileFieldGroups(fields),
		"custom_fields_truncated": truncated,
		"name_errors":             measure.DashboardPrefixNameErrors(collections, names),
	})
}

func (h Handlers) GetDashboardFieldValues(c *gin.Context) {
	appID, _, ok := pathIDs(c)
	if !ok {
		return
	}
	collections, ok := fieldCollections(c)
	if !ok {
		return
	}
	var query struct {
		Field  string `form:"field"`
		Search string `form:"search"`
		Limit  int    `form:"limit"`
	}
	if err := c.ShouldBindQuery(&query); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "`limit` must be a whole number", "details": err.Error()})
		return
	}
	if query.Field == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "give the field as the `field` parameter"})
		return
	}
	if query.Limit <= 0 {
		query.Limit = dynamicquery.DefaultValueLimit
	}
	if query.Limit > dynamicquery.MaxValueLimit {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("`limit` cannot be more than %d", dynamicquery.MaxValueLimit)})
		return
	}
	teamID, ok := h.authorizeApp(c, appID, *measure.ScopeDashboardRead)
	if !ok {
		return
	}
	valueList, err := measure.SuggestDashboardTileFieldValues(c.Request.Context(), h.Deps.RchPool, teamID, appID, collections, query.Field, dynamicquery.ValueRequest{Search: query.Search, Limit: query.Limit}, gin.Mode() == gin.ReleaseMode, gin.Mode() == gin.DebugMode)
	if err != nil {
		respondDashboardError(c, "error suggesting field values", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"values": valueList.Values, "truncated": valueList.Truncated})
}
