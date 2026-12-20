package filter

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"backend/libs/chquery"
	"backend/libs/dynamicquery"
	"backend/libs/logcomment"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/google/uuid"
)

const DefaultDuration = time.Hour * 24 * 7

const DefaultPaginationLimit = 10

const MaxPaginationLimit = 1000

// The granularities a plot endpoint can bucket its time axis by.
const (
	PlotTimeGroupMinutes = "minutes"
	PlotTimeGroupHours   = "hours"
	PlotTimeGroupDays    = "days"
	PlotTimeGroupMonths  = "months"
)

var plotTimeGroups = []string{
	PlotTimeGroupMinutes,
	PlotTimeGroupHours,
	PlotTimeGroupDays,
	PlotTimeGroupMonths,
}

// PlotTimeGroupDatetimeFormats maps each plot time group to the ClickHouse
// format used for bucket times returned by a plot endpoint. Dashboard charts
// parse the times using the same formats.
var PlotTimeGroupDatetimeFormats = map[string]string{
	PlotTimeGroupMinutes: "%Y-%m-%dT%H:%i:%S",
	PlotTimeGroupHours:   "%Y-%m-%dT%H:%i:%S",
	PlotTimeGroupDays:    "%Y-%m-%d",
	PlotTimeGroupMonths:  "%Y-%m-01",
}

// Filter is one filter a query applies: the app and time window it covers,
// paging and plot bucketing, and the filter expression that narrows the rows,
// held both as the text a request carries and as the tree parsed from it.
type Filter struct {
	AppID  uuid.UUID
	TeamID uuid.UUID

	// Entity must be set before Validate.
	Entity Entity

	From     time.Time `form:"from" time_format:"2006-01-02T15:04:05.000Z" time_utc:"1"`
	To       time.Time `form:"to" time_format:"2006-01-02T15:04:05.000Z" time_utc:"1"`
	Timezone string    `form:"timezone"`

	Limit  int `form:"limit"`
	Offset int `form:"offset"`

	// PlotTimeGroup is the time bucketing a plot endpoint groups by. Endpoints
	// that do not plot leave it empty.
	PlotTimeGroup string `form:"plot_time_group"`

	// FilterExpr is the filter expression as a link or an API request carries
	// it. ExprTree is the same expression parsed.
	FilterExpr string `form:"filter_expr"`

	ExprTree *dynamicquery.ExprTree

	// SamplePercent is the percent of the app's installations that a sampled
	// query reads. Zero lets the query select its own sample. A query that
	// shows more data about the result of a previous query uses the sample
	// percent of that query, so that the two queries read the same
	// installations.
	SamplePercent float64 `form:"-"`
}

var ErrInvalidSamplePercent = errors.New("sample_percent must be above 0 and at most 100")

// SetSamplePercent sets the sample that a sampled query reads to the sample
// percent of an earlier query.
func (flt *Filter) SetSamplePercent(percent float64) error {
	// ClickHouse reads a sample of 0 as all the rows. The check is on the
	// share, so a percent so small that its share rounds to 0 is rejected.
	if share := percent / 100; !(share > 0 && share <= 1) {
		return ErrInvalidSamplePercent
	}
	flt.SamplePercent = percent
	return nil
}

func (flt *Filter) HasFilterExpr() bool {
	return flt.ExprTree != nil
}

// RootVersionConditions returns the version names and codes of the in
// conditions at the root of the expression or directly under a root AND.
// Every matching row carries one of them, so a query on a table sorted by
// version can prune with them before the full predicate.
func (flt *Filter) RootVersionConditions() (versionNames, versionCodes [][]string) {
	return collectRootVersionConditions(flt.ExprTree)
}

// NeedsWholeGroup reports whether a filter must be evaluated after grouping.
// This is needed for negations, conjunctions whose parts can match different
// rows, and conditions on columns marked SpansRows.
func (flt *Filter) NeedsWholeGroup() bool {
	if flt.ExprTree == nil {
		return false
	}

	return needsWholeGroup(flt.ExprTree, flt.Entity.Columns)
}

func needsWholeGroup(node *dynamicquery.ExprTree, columns *dynamicquery.Columns) bool {
	if !node.IsGroup() {
		if columns.ByKey[node.Condition.KeyName].SpansRows {
			return true
		}
		switch node.Condition.Operator {
		case dynamicquery.OperatorNotIn, dynamicquery.OperatorNotContains, dynamicquery.OperatorIsNotSet:
			return true
		}
		return false
	}

	if node.LogicalOperator == dynamicquery.LogicalAnd && len(node.Children) > 1 {
		return true
	}
	return slices.ContainsFunc(node.Children, func(child dynamicquery.ExprTree) bool {
		return needsWholeGroup(&child, columns)
	})
}

func (flt *Filter) HasTimeRange() bool {
	return !flt.From.IsZero() && !flt.To.IsZero()
}

// A request giving only one bound is left alone, so validation can reject it.
func (flt *Filter) SetDefaultTimeRangeIfUnset() {
	if !flt.From.IsZero() || !flt.To.IsZero() {
		return
	}
	to := time.Now().UTC()
	flt.From = to.Add(-DefaultDuration)
	flt.To = to
}

func (flt *Filter) SetDefaultPlotTimeGroupIfUnset() {
	if flt.PlotTimeGroup == "" {
		flt.PlotTimeGroup = PlotTimeGroupDays
	}
}

func (flt *Filter) BuildExprTree() error {
	if flt.FilterExpr == "" {
		flt.ExprTree = nil
		return nil
	}

	exprTree, err := ParseFilterExpr(flt.FilterExpr)
	if err != nil {
		return err
	}

	flt.ExprTree = exprTree
	return nil
}

func (flt *Filter) Validate() error {
	if flt.AppID == uuid.Nil {
		return errors.New("App id is invalid or empty")
	}

	if flt.From.IsZero() != flt.To.IsZero() {
		return errors.New("Both `from` and `to` time must be set")
	}
	if flt.To.Before(flt.From) {
		return errors.New("`to` must be later time than `from`")
	}
	if flt.From.After(time.Now().UTC()) {
		return errors.New("`from` cannot be later than now")
	}

	if flt.Limit < 1 {
		return errors.New("`limit` must be at least 1")
	}
	if flt.Limit > MaxPaginationLimit {
		return fmt.Errorf("`limit` cannot be more than %d", MaxPaginationLimit)
	}
	if flt.Offset < 0 {
		return errors.New("`offset` cannot be negative")
	}

	if flt.PlotTimeGroup != "" && !slices.Contains(plotTimeGroups, flt.PlotTimeGroup) {
		return fmt.Errorf("`plot_time_group` must be one of: %s", strings.Join(plotTimeGroups, ", "))
	}

	if flt.Timezone != "" {
		if _, err := time.LoadLocation(flt.Timezone); err != nil {
			return fmt.Errorf("`timezone` must be a valid IANA time zone name, got %q", flt.Timezone)
		}
	}

	if !flt.HasFilterExpr() {
		return nil
	}

	if flt.Entity.Name == "" {
		return errors.New("Filter entity is not set")
	}

	return dynamicquery.ValidateFilterExpr(flt.ExprTree, keyFields(flt.Entity.Keys))
}

// WithFilterQuerySettings tags each ClickHouse query with a name using the
// log_comment setting; it does not log the query. In release mode, it enables
// the query cache with a 5 minute TTL. Filter pages load the key list on each
// visit, and pickers often request the same value lists, so repeats are common.
// New keys and values appear within a few minutes. In debug mode, it sets
// force_primary_key.
func WithFilterQuerySettings(ctx context.Context, releaseMode, debugMode bool, queryName string) context.Context {
	lc := logcomment.New(2)
	settings := clickhouse.Settings{
		"log_comment":       lc.MustPut(logcomment.Root, logcomment.Filters).String(),
		"use_query_cache":   releaseMode,
		"query_cache_ttl":   int((5 * time.Minute).Seconds()),
		"force_primary_key": debugMode,
	}
	return chquery.WithSettings(ctx, logcomment.Put(settings, lc, logcomment.Name, queryName))
}
