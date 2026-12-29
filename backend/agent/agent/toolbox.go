package agent

import (
	"backend/agent/server"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"backend/libs/ambient"
	"backend/libs/chquery"
	"backend/libs/codec"
	"backend/libs/dynamicquery"
	"backend/libs/event"
	"backend/libs/filter"
	"backend/libs/group"
	"backend/libs/measure"
	"backend/libs/network"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/gin-gonic/gin"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	"github.com/leporo/sqlf"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/codes"
)

const (
	// maxResultRows is where ClickHouse stops returning rows (it truncates
	// rather than erroring, via result_overflow_mode=break).
	maxResultRows = 500
	// maxFormattedRows is the most rows we render into the tool result.
	maxFormattedRows = 200
	// maxResultChars is the most characters of result text the LLM gets back.
	maxResultChars = 16000
	// maxQuerySeconds is the most seconds one query may run.
	maxQuerySeconds = 30
	// maxQueryMemoryBytes is the most server memory one query may use.
	maxQueryMemoryBytes = 500 << 20
)

// agentTables are the tables the agent may query via {{table}} placeholders,
// each with the time column the run_sql from/to range is enforced on.
// events and spans are the immutable source tables everything else in
// ClickHouse derives from; the derived tables back the purpose-built tools
// and would only duplicate them here.
var agentTables = map[string]string{"events": "timestamp", "spans": "start_time"}

// tableSets lists the ClickHouse tables the agent may query. scoped holds the
// queryable tables (agentTables keys). all holds every table in the database
// and is used to spot raw table names written without a placeholder.
type tableSets struct {
	scoped map[string]bool
	all    map[string]bool
}

var (
	tableSetsMu     sync.Mutex
	cachedTableSets *tableSets
)

// loadTableSets reads the table lists from ClickHouse once and caches them
// for the life of the process. Tables only change via migrations, and
// migrations come with a redeploy.
func (c *Config) loadTableSets(ctx context.Context) (*tableSets, error) {
	deps := c.Deps
	tableSetsMu.Lock()
	defer tableSetsMu.Unlock()
	if cachedTableSets != nil {
		return cachedTableSets, nil
	}

	sets := &tableSets{scoped: map[string]bool{}, all: map[string]bool{}}
	for t := range agentTables {
		sets.scoped[t] = true
	}

	stmt := sqlf.
		Select("name").
		From("system.tables").
		Where("database = currentDatabase()")
	defer stmt.Close()

	// system.* introspection carries no team scope; use the operator pool
	// so it is not subject to the reader team_isolation guard.
	allRows, err := deps.ChPool.Query(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		return nil, fmt.Errorf("schema introspection failed: %w", err)
	}
	defer allRows.Close()
	for allRows.Next() {
		var t string
		if err := allRows.Scan(&t); err != nil {
			return nil, err
		}
		sets.all[t] = true
	}
	if err := allRows.Err(); err != nil {
		return nil, err
	}

	cachedTableSets = sets
	return sets, nil
}

// schemaPrimer tells the LLM how the raw tables are organized before it
// writes SQL against them.
const schemaPrimer = `events and spans are the raw source tables; everything else derives from them.
- events: one row per SDK event. The type column says which kind (exception, anr, http, cold_launch, gesture_click, screen_view, ...); each kind fills its own prefixed columns (exception.*, http.*, ...) and leaves the rest at defaults. attribute.* columns (app version, os, device, country) are on every row.
- sessions: count distinct session_id on events; attribute.session_start_time is on every event of the session.
- crashes: ` + filter.CrashSQL + `. ANRs: type = 'anr'.
- handled errors: ` + filter.HandledErrorSQL + `. Unhandled errors: type = 'exception' and exception.severity = 'unhandled'. Each exception is exactly one of a crash, a handled error, or an unhandled error. exception.severity determines the category; exception.handled is used only for legacy rows with an empty severity.
- launch performance: cold_launch.duration, warm_launch.duration and hot_launch.duration on their event types.
- network: type = 'http' with the http.* columns.
- spans: one row per trace span; trace_id and parent_id link a trace, a root span has an empty parent_id.
- bug report status is not in these tables; use the bug report tools.
- SQL rules:
  - session_id & attribute.installation_id are UUIDs, never ''. Compare with toUUID('...'). After a LEFT JOIN an unmatched UUID is toUUID('00000000-0000-0000-0000-000000000000'), not ''.
  - never alias an expression with an existing column name (toString(session_id) AS session_id); later references resolve to the alias. Pick a new name.
  - dotted columns keep their full name: http.url, http.failure_reason, attribute.installation_id, attribute.user_id. There is no bare url, installation_id or user_id.
  - spans attribute.* columns differ from events: spans have no attribute.os_name; attribute.os_version is a (name, version) tuple.
  - time literals are 'YYYY-MM-DD hh:mm:ss', not ISO 'T...Z'. The {{table}} placeholder already applies the from/to range; filter with WHERE, not PREWHERE.
  - no correlated subqueries: a subquery can't reference outer columns (x IN (select ... where e.timestamp < outer.timestamp) fails). Use a JOIN with GROUP BY or a window function.

`

// getSchema returns each queryable table and its columns with their comments,
// formatted for the LLM.
func (c *Config) getSchema(ctx context.Context) (string, error) {
	deps := c.Deps
	sets, err := c.loadTableSets(ctx)
	if err != nil {
		return "", err
	}
	if len(sets.scoped) == 0 {
		return "", fmt.Errorf("no queryable tables found")
	}

	names := make([]string, 0, len(sets.scoped))
	for t := range sets.scoped {
		names = append(names, fmt.Sprintf("'%s'", t))
	}
	sort.Strings(names)

	stmt := sqlf.
		Select("table, name, type, comment").
		From("system.columns").
		Where("database = currentDatabase()").
		Where(fmt.Sprintf("table in (%s)", strings.Join(names, ","))).
		OrderBy("table, position")
	defer stmt.Close()

	// system.* introspection carries no team scope; use the operator pool
	// so it is not subject to the reader team_isolation guard.
	rows, err := deps.ChPool.Query(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	var b strings.Builder
	b.WriteString(schemaPrimer)
	current := ""
	for rows.Next() {
		var table, name, typ, comment string
		if err := rows.Scan(&table, &name, &typ, &comment); err != nil {
			return "", err
		}
		if table != current {
			if current != "" {
				b.WriteString("\n")
			}
			fmt.Fprintf(&b, "table {{%s}}:\n", table)
			current = table
		}
		if comment != "" {
			fmt.Fprintf(&b, "  %s %s -- %s\n", name, typ, comment)
		} else {
			fmt.Fprintf(&b, "  %s %s\n", name, typ)
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	return b.String(), nil
}

// runSQL validates the query, scopes it to the team, the given apps and the
// time range, runs it read-only and renders the rows as text for the LLM.
// Callers validate appIDs against the team's apps.
func (c *Config) runSQL(ctx context.Context, query string, teamID uuid.UUID, appIDs []uuid.UUID, from, to time.Time) (string, error) {
	// Fail closed on an incomplete scope: a nil team or empty app set would
	// expand into a wider subquery than any caller may run. Upstream derives
	// both from access checks and the team's app list; this guards a future caller
	// that forgets to.
	if teamID == uuid.Nil || len(appIDs) == 0 {
		log.Printf("ERROR agent: run_sql refused, incomplete scope (team=%s apps=%d)", teamID, len(appIDs))
		return "", fmt.Errorf("internal error: query scope is incomplete")
	}

	deps := c.Deps
	start := time.Now()
	sets, err := c.loadTableSets(ctx)
	if err != nil {
		return "", err
	}
	subst, refs, err := validateAgentSQL(query, sets)
	if err != nil {
		return "", err
	}

	expanded := expandPlaceholders(subst, refs, teamID, appIDs, from, to)

	chCtx := chquery.WithSettings(ctx, clickhouse.Settings{
		"readonly":             1,
		chquery.AgentScopeKey:  clickhouse.CustomSetting{Value: teamID.String()},
		"max_execution_time":   maxQuerySeconds,
		"max_memory_usage":     maxQueryMemoryBytes,
		"max_result_rows":      maxResultRows,
		"result_overflow_mode": "break",
	})

	rows, err := deps.RAChPool.Query(chCtx, expanded)
	if err != nil {
		return "", fmt.Errorf("query failed: %v", err)
	}
	defer rows.Close()

	cols := rows.Columns()
	colTypes := rows.ColumnTypes()

	var b strings.Builder
	b.WriteString(strings.Join(cols, "\t"))
	b.WriteString("\n")

	count := 0
	truncated := false
	for rows.Next() {
		if count >= maxFormattedRows || b.Len() > maxResultChars {
			truncated = true
			break
		}
		vals := make([]any, len(colTypes))
		for i, ct := range colTypes {
			vals[i] = reflect.New(ct.ScanType()).Interface()
		}
		if err := rows.Scan(vals...); err != nil {
			return "", fmt.Errorf("scan failed: %v", err)
		}
		parts := make([]string, len(vals))
		for i, v := range vals {
			parts[i] = fmt.Sprintf("%v", reflect.ValueOf(v).Elem().Interface())
		}
		b.WriteString(strings.Join(parts, "\t"))
		b.WriteString("\n")
		count++
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("query failed: %v", err)
	}

	if count == 0 {
		b.WriteString("(no rows)\n")
	}
	if truncated {
		fmt.Fprintf(&b, "(truncated at %d rows)\n", count)
	}

	log.Printf("agent: run_sql rows=%d duration=%s from=%s to=%s query=%q",
		count, time.Since(start).Round(time.Millisecond),
		from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339), query)
	return b.String(), nil
}

// --------------------------------------------------------------------------
// Tool catalog
// --------------------------------------------------------------------------

// Tool is one capability of the agent service, in the two forms it is
// consumed in: typed registration on the MCP server and an erased JSON-in,
// text-out call for the agent's LLM loop.
type Tool struct {
	def      *mcpsdk.Tool
	params   json.RawMessage
	register func(s *mcpsdk.Server, obs ToolObserver)
	call     func(ctx context.Context, args json.RawMessage) (string, error)
}

// ToolObserver is called after every tool invocation made through the MCP
// server, with success reporting whether the handler returned without error;
// the transport uses it to instrument usage.
type ToolObserver func(ctx context.Context, toolName string, duration time.Duration, success bool)

// Register adds the tool to an MCP server. obs may be nil.
func (t Tool) Register(s *mcpsdk.Server, obs ToolObserver) {
	t.register(s, obs)
}

// newTool builds a Tool from an MCP tool definition and its typed handler.
func newTool[I, O any](
	def *mcpsdk.Tool,
	handler func(context.Context, *mcpsdk.CallToolRequest, I) (*mcpsdk.CallToolResult, O, error),
) Tool {
	params, err := json.Marshal(def.InputSchema)
	if def.InputSchema == nil || err != nil {
		params = json.RawMessage(`{"type":"object","properties":{}}`)
	}

	register := func(s *mcpsdk.Server, obs ToolObserver) {
		wrapped := func(ctx context.Context, req *mcpsdk.CallToolRequest, in I) (*mcpsdk.CallToolResult, O, error) {
			ctx, span := tracer.Start(ctx, "mcp.tool "+def.Name)
			defer span.End()
			start := time.Now()
			result, out, err := handler(ctx, req, in)
			if err != nil {
				span.SetStatus(codes.Error, err.Error())
			}
			log.Printf("mcp: tool %s duration=%s err=%v",
				def.Name, time.Since(start).Round(time.Millisecond), err)
			if obs != nil {
				obs(ctx, def.Name, time.Since(start), err == nil)
			}
			return result, out, err
		}
		mcpsdk.AddTool(s, def, wrapped)
	}

	call := func(ctx context.Context, args json.RawMessage) (string, error) {
		var in I
		if len(args) > 0 {
			if err := json.Unmarshal(args, &in); err != nil {
				return "", fmt.Errorf("invalid arguments: %v", err)
			}
		}
		// Tool handlers ignore the request parameter, so a zero one is fine.
		result, out, err := handler(ctx, &mcpsdk.CallToolRequest{}, in)
		if err != nil {
			return "", err
		}
		// Prefer explicit text content (it also carries handler-reported
		// errors); otherwise return the structured output as JSON.
		if result != nil && len(result.Content) > 0 {
			parts := make([]string, 0, len(result.Content))
			for _, c := range result.Content {
				if t, ok := c.(*mcpsdk.TextContent); ok {
					parts = append(parts, t.Text)
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, "\n"), nil
			}
		}
		data, err := codec.MarshalJSONUnescaped(out)
		if err != nil {
			return "", fmt.Errorf("failed to encode result: %v", err)
		}
		return string(data), nil
	}

	return Tool{def: def, params: params, register: register, call: call}
}

// MCPTools returns all tools served by the agent service over MCP: the common
// tools and those offered only to MCP clients.
func MCPTools(cfg *Config) []Tool {
	return append(commonTools(cfg), bugReportTool(cfg), profileDownloadURLTool(cfg), askQuestionTool(cfg))
}

// agentTools returns the tools offered to the agent's own loop, including its
// version of get_bug_report.
func agentTools(cfg *Config) []Tool {
	return append(commonTools(cfg), agentBugReportTool(cfg))
}

// bugReportTool gives MCP clients bug report details and signed attachment
// URLs.
func bugReportTool(cfg *Config) Tool {
	return newTool(&mcpsdk.Tool{
		Name: "get_bug_report",
		Description: "Get a bug report with full details, including whether a session replay is available. " +
			"Each attachment's location is a signed download URL. dashboard_url opens the report in the dashboard.",
		InputSchema: mcpMustInferSchema[mcpGetBugReportInput](),
		Annotations: readOnlyTool,
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetBugReportInput) (*mcpsdk.CallToolResult, any, error) {
		return cfg.mcpGetBugReport(ctx, in)
	})
}

// agentBugReportTool gives the agent bug report details without attachment
// URLs. The agent links to the report in the dashboard, where users can view
// attachments.
func agentBugReportTool(cfg *Config) Tool {
	return newTool(&mcpsdk.Tool{
		Name: "get_bug_report",
		Description: "Get a bug report with full details, including whether a session replay is available. " +
			"Attachments, such as screenshots, can't be viewed or downloaded with this tool. Use dashboard_url to open the report and view them.",
		InputSchema: mcpMustInferSchema[mcpGetBugReportInput](),
		Annotations: readOnlyTool,
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetBugReportInput) (*mcpsdk.CallToolResult, any, error) {
		return cfg.agentGetBugReport(ctx, in)
	})
}

// profileDownloadURLTool gives MCP clients a signed URL to download a profile
// file. It is excluded from commonTools so it is not shared by the agent. The agent
// links to the dashboard, where users can download the file.
func profileDownloadURLTool(cfg *Config) Tool {
	return newTool(&mcpsdk.Tool{
		Name: "get_profile_download_url",
		Description: "Get a download URL for a profile file, such as a Perfetto trace. Call get_profiles first, " +
			"then provide the profile id and timestamp. The presigned URL works until expires_at.",
		InputSchema: mcpMustInferSchema[mcpGetProfileDownloadURLInput](),
		Annotations: readOnlyTool,
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetProfileDownloadURLInput) (*mcpsdk.CallToolResult, any, error) {
		return cfg.mcpGetProfileDownloadURL(ctx, in)
	})
}

// askQuestionTool wraps the brain as an MCP tool. It is deliberately not in
// commonTools: the agent's loop must not call itself.
func askQuestionTool(cfg *Config) Tool {
	return newTool(&mcpsdk.Tool{
		Name: "ask_question",
		Description: "Ask a natural-language question about the telemetry of one or more apps (crashes, ANRs, errors, " +
			"sessions, spans, network) that the other Measure tools don't cover. The agent picks the right tool or explores " +
			"the raw data with read-only SQL and answers with concrete numbers, including comparisons across apps. " +
			"Pass the app_ids the question is about - all must belong to one team. Use list_apps to discover app ids " +
			"and each app's team. " +
			"Each call is independent: make the question self-contained, and when asking a follow-up include the " +
			"relevant findings and numbers from earlier answers in the question, along with the answer's Method " +
			"line so the recomputation stays consistent. " +
			"The agent only reads data; use the other Measure tools to change funnels, dashboards or bug reports.",
		InputSchema: mcpMustInferSchema[askQuestionInput](),
		Annotations: readOnlyTool,
	}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in askQuestionInput) (*mcpsdk.CallToolResult, any, error) {
		// The one agent-backed tool: while the agent is disabled it returns
		// the unavailability notice. The plain data tools are not
		// agent-dependent and keep working.
		if !cfg.Deps.Config.IsAgentEnabled() {
			return mcpTextResult(UnavailableReply), nil, nil
		}
		out, err := cfg.askQuestion(ctx, in)
		if err != nil {
			return nil, nil, err
		}
		return mcpJSONResult(out), out, nil
	})
}

// readOnlyTool marks a tool that changes no data, so an MCP client can run it
// without asking its user.
var readOnlyTool = &mcpsdk.ToolAnnotations{ReadOnlyHint: true}

// commonTools returns the tools served on both surfaces: to MCP clients and
// to the agent's own loop. Purpose-built, one per dashboard question. The
// render_chart tool is not one of them: it produces an artifact for the turn
// rather than a result for the model, and only Slack can deliver it, so it
// lives in graph.go and the turn loop offers and dispatches it itself.
func commonTools(cfg *Config) []Tool {
	return []Tool{
		// list_apps
		newTool(&mcpsdk.Tool{
			Name:        "list_apps",
			Description: "List all apps the authenticated user has access to, each with the team it belongs to",
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpListAppsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpListApps(ctx, in)
		}),

		// get_filter_keys
		newTool(&mcpsdk.Tool{
			Name:        "get_filter_keys",
			Description: "List the filter keys of an entity (spans, bug_reports, sessions, errors, error_group_events, journeys, network, app_health, memory, devices, funnels, builds or profiles), the vocabulary a filter_expr is written with: each key's name, label, description, key_group, value_type, operators and value_suggestion_mode, plus the key groups present. Custom keys are the app's custom attributes. When custom_keys_truncated is true in the result, more custom keys matched than the list contains. Call the tool again with a search string to find a custom key that is not in the list. Call this before writing a filter_expr; get_filter_values lists a key's suggested values.",
			InputSchema: mcpMustInferSchema[mcpGetFilterKeysInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetFilterKeysInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetFilterKeys(ctx, in)
		}),

		// get_filter_values
		newTool(&mcpsdk.Tool{
			Name:        "get_filter_values",
			Description: "List the values a filter key can be set to for an app, for use in a filter_expr, optionally narrowed by a search string. When truncated is true in the result, more values matched than the list has. Call the tool again with a search string to find a value that is not in the list. get_filter_keys lists the keys; a key whose value_suggestion_mode is none takes typed values and has no list.",
			InputSchema: mcpMustInferSchema[mcpGetFilterValuesInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetFilterValuesInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetFilterValues(ctx, in)
		}),

		// get_metrics
		newTool(&mcpsdk.Tool{
			Name:        "get_metrics",
			Description: "Get app metrics including adoption, crash-free/ANR-free/app-hang-free sessions, launch performance (cold/warm/hot p95) and app size. Covers every app version unless filter_expr narrows it; each metric is reported for the selected versions and for the rest, and adoption is only meaningful against a specific version, so narrow to one with its version_code when reading it. App size is reported only when the versions with data in the range share a single version name, as the size of that version's most recent build; otherwise sizes has multiple_versions or no_data set. " + mcpFilterExprToolsHint(filter.AppHealthEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetMetricsInput](mcpAppHealthFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetMetricsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetMetrics(ctx, in)
		}),

		// get_app_health_over_time
		newTool(&mcpsdk.Tool{
			Name:        "get_app_health_over_time",
			Description: "Get the app health timeline: sessions, crashes (fatal exceptions), ANRs and app hangs bucketed over time. This is the overview health plot. Covers every app version unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.AppHealthEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetAppHealthOverTimeInput](mcpAppHealthFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetAppHealthOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetAppHealthOverTime(ctx, in)
		}),

		// get_errors
		newTool(&mcpsdk.Tool{
			Name:        "get_errors",
			Description: "Get error groups (crashes, non-fatal errors and ANRs) for an app, sorted by instance count. Each group has its instance count, unique users and sessions affected and the time it was last seen, all within the requested time range and filter. include_trend adds each group's instances per time bucket. Covers every error unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.ErrorsEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetErrorsInput](mcpErrorsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetErrorsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetErrors(ctx, in)
		}),

		// get_error
		newTool(&mcpsdk.Tool{
			Name:        "get_error",
			Description: "Get individual error events (exception or ANR) for a specific error group. Covers every event of the group unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.ErrorGroupEventsEntity) + ". Each event includes has_replay, indicating whether a session replay is available for its session.",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetErrorInput](mcpErrorGroupEventsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetErrorInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetError(ctx, in)
		}),

		// get_errors_over_time
		newTool(&mcpsdk.Tool{
			Name:        "get_errors_over_time",
			Description: "Get time-series of error occurrences across all error groups. Covers every error unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.ErrorsEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetErrorsOverTimeInput](mcpErrorsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetErrorsOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetErrorsOverTime(ctx, in)
		}),

		// get_error_over_time
		newTool(&mcpsdk.Tool{
			Name:        "get_error_over_time",
			Description: "Get time-series of occurrences for a specific error group. Covers every event of the group unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.ErrorGroupEventsEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetErrorOverTimeInput](mcpErrorGroupEventsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetErrorOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetErrorOverTime(ctx, in)
		}),

		// get_error_distribution
		newTool(&mcpsdk.Tool{
			Name:        "get_error_distribution",
			Description: "Get attribute distribution (app version, OS, country, network type, locale, device) for a specific error group: the 5 most frequent values of each attribute, the count of instances with any other value, and the number of distinct values. Pass attribute to list up to 25 values of one attribute. Covers every event of the group unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.ErrorGroupEventsEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetErrorDistributionInput](mcpErrorGroupEventsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetErrorDistributionInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetErrorDistribution(ctx, in)
		}),

		// get_error_common_path
		newTool(&mcpsdk.Tool{
			Name:        "get_error_common_path",
			Description: "Get the most common user navigation path leading to a specific error group (crash, exception or ANR)",
			InputSchema: mcpMustInferSchema[mcpGetErrorCommonPathInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetErrorCommonPathInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetErrorCommonPath(ctx, in)
		}),

		// get_sessions
		newTool(&mcpsdk.Tool{
			Name:        "get_sessions",
			Description: "Get sessions for an app, ordered by most recent first. Covers every session unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.SessionsEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetSessionsInput](mcpSessionsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetSessionsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetSessions(ctx, in)
		}),

		// get_sessions_over_time
		newTool(&mcpsdk.Tool{
			Name:        "get_sessions_over_time",
			Description: "Get time-series of session counts. Covers every session unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.SessionsEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetSessionsOverTimeInput](mcpSessionsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetSessionsOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetSessionsOverTime(ctx, in)
		}),

		// get_session
		newTool(&mcpsdk.Tool{
			Name:        "get_session",
			Description: "Get full session with all events",
			InputSchema: mcpMustInferSchema[mcpGetSessionInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetSessionInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetSession(ctx, in)
		}),

		// get_memory_usage_over_time
		newTool(&mcpsdk.Tool{
			Name:        "get_memory_usage_over_time",
			Description: "Get aggregate memory usage over time. Use it to compare shifts in app's memory profile. Returns p50/p90/p95/p99 in KiB by app version/build and time bucket. " + mcpFilterExprToolsHint(filter.MemoryEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetMemoryUsageOverTimeInput](mcpMemoryFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetMemoryUsageOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetMemoryUsageOverTime(ctx, in)
		}),

		// get_memory_usage_by_device_tier
		newTool(&mcpsdk.Tool{
			Name:        "get_memory_usage_by_device_tier",
			Description: "Get a breakdown of memory usage by different device memory tiers. Returns p50/p90/p95 in KiB along with sampled-session and sample counts. " + mcpFilterExprToolsHint(filter.MemoryEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetMemoryUsageByDeviceTierInput](mcpMemoryFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetMemoryUsageByDeviceTierInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetMemoryUsageByDeviceTier(ctx, in)
		}),

		// get_high_memory_sessions
		newTool(&mcpsdk.Tool{
			Name:        "get_high_memory_sessions",
			Description: "Get a paginated list of sessions with high memory usage. Use get_session to connect a returned session_id to user actions, screens, and errors. " + mcpFilterExprToolsHint(filter.MemoryEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetHighMemorySessionsInput](mcpMemoryFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetHighMemorySessionsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetHighMemorySessions(ctx, in)
		}),

		// get_device_sessions_over_time
		newTool(&mcpsdk.Tool{
			Name:        "get_device_sessions_over_time",
			Description: "Get session counts over time for the five device models with the most sessions. A device is a manufacturer and model pair. Each session is counted once, in the bucket where it started or, if it started before from, in the first bucket. The points for each device add up to its session_count in get_devices_by_sessions. " + mcpFilterExprToolsHint(filter.DevicesEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetDeviceSessionsOverTimeInput](mcpDevicesFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetDeviceSessionsOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetDeviceSessionsOverTime(ctx, in)
		}),

		// get_devices_by_sessions
		newTool(&mcpsdk.Tool{
			Name:        "get_devices_by_sessions",
			Description: "Get a paginated list of device models ranked by sessions that overlap the time range. percent_of_sessions is each device's share of all matching sessions. Sessions without a device model are excluded. " + mcpFilterExprToolsHint(filter.DevicesEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetDevicesBySessionsInput](mcpDevicesFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetDevicesBySessionsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetDevicesBySessions(ctx, in)
		}),

		// get_devices_by_errors
		newTool(&mcpsdk.Tool{
			Name:        "get_devices_by_errors",
			Description: "Get a paginated list of device models ranked by errors: crashes, ANRs, app hangs, and non-fatal exceptions. Results include counts for each error type and the number of sessions with an error. " + mcpFilterExprToolsHint(filter.DevicesEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetDevicesByErrorsInput](mcpDevicesFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetDevicesByErrorsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetDevicesByErrors(ctx, in)
		}),

		// get_devices_by_launch_time
		newTool(&mcpsdk.Tool{
			Name:        "get_devices_by_launch_time",
			Description: "Get a paginated list of device models ranked by app launch time for one launch type. Results include p50, p90, and p95 in milliseconds and the number of launches. " + mcpFilterExprToolsHint(filter.DevicesEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetDevicesByLaunchTimeInput](mcpDevicesFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetDevicesByLaunchTimeInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetDevicesByLaunchTime(ctx, in)
		}),

		// get_devices_by_span_duration
		newTool(&mcpsdk.Tool{
			Name:        "get_devices_by_span_duration",
			Description: "Get a paginated list of device models ranked by the duration of a span. Results include p50, p90, and p95 in milliseconds and the number of spans. Spans recorded before span metrics included the device model are excluded. Use get_span_names to list span names. " + mcpFilterExprToolsHint(filter.DevicesEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetDevicesBySpanDurationInput](mcpDevicesFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetDevicesBySpanDurationInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetDevicesBySpanDuration(ctx, in)
		}),

		// get_devices_by_memory_usage
		newTool(&mcpsdk.Tool{
			Name:        "get_devices_by_memory_usage",
			Description: "Get a paginated list of device models ranked by memory usage, using samples from every app state. Results include p50, p90, and p95 in KiB, along with session and sample counts. " + mcpFilterExprToolsHint(filter.DevicesEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetDevicesByMemoryUsageInput](mcpDevicesFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetDevicesByMemoryUsageInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetDevicesByMemoryUsage(ctx, in)
		}),

		// get_bug_reports
		newTool(&mcpsdk.Tool{
			Name:        "get_bug_reports",
			Description: "Get bug reports for an app, ordered by most recent first. Covers every bug report unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.BugReportsEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetBugReportsInput](mcpBugReportsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetBugReportsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetBugReports(ctx, in)
		}),

		// get_bug_reports_over_time
		newTool(&mcpsdk.Tool{
			Name:        "get_bug_reports_over_time",
			Description: "Get time-series of bug report counts. Covers every bug report unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.BugReportsEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetBugReportsOverTimeInput](mcpBugReportsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetBugReportsOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetBugReportsOverTime(ctx, in)
		}),

		// update_bug_report_status
		newTool(&mcpsdk.Tool{
			Name:        "update_bug_report_status",
			Description: "Update the status of a bug report (open or closed)",
			InputSchema: mcpMustInferSchema[mcpUpdateBugReportStatusInput](),
			Annotations: &mcpsdk.ToolAnnotations{DestructiveHint: new(false), IdempotentHint: true},
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpUpdateBugReportStatusInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpUpdateBugReportStatus(ctx, in)
		}),

		// get_builds
		newTool(&mcpsdk.Tool{
			Name:        "get_builds",
			Description: "Get an app's builds, newest first by upload time. Each build includes its version_name, version_code, patch_id, and the latest uploaded mapping file of each type, such as a ProGuard mapping or dSYM. from and to filter by mapping file upload time. Files can't be downloaded with this tool; dashboard_url opens the Builds page filtered to that build, where users can download its files. Lists all builds unless filter_expr narrows the results; " + mcpFilterExprToolsHint(filter.BuildsEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetBuildsInput](mcpBuildsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetBuildsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetBuilds(ctx, in)
		}),

		// get_profiles
		newTool(&mcpsdk.Tool{
			Name:        "get_profiles",
			Description: "Get an app's captured profiles, newest first. Profiles are available on Android 16 and later. Each profile includes its trigger (such as an ANR or app fully drawn), format, session_id, version_name, version_code, OS, and device. Profile files can't be downloaded or opened with this tool. Use dashboard_url to open the Profiles page filtered to the profile, where users can download it or open it in Perfetto. Lists all profiles unless filter_expr narrows the results; " + mcpFilterExprToolsHint(filter.ProfilesEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetProfilesInput](mcpProfilesFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetProfilesInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetProfiles(ctx, in)
		}),

		// get_span_names
		newTool(&mcpsdk.Tool{
			Name:        "get_span_names",
			Description: "Get an app's span names, either all names or only root span names. is_root is true when at least one span with that name is a root span. Root span names come first.",
			InputSchema: mcpMustInferSchema[mcpGetSpanNamesInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetSpanNamesInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetSpanNames(ctx, in)
		}),

		// get_span_instances
		newTool(&mcpsdk.Tool{
			Name:        "get_span_instances",
			Description: "Get instances of a root or child span. Use get_span_names to list span names. Covers every span unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.SpansEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetSpanInstancesInput](mcpSpansFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetSpanInstancesInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetSpanInstances(ctx, in)
		}),

		// get_span_metrics_over_time
		newTool(&mcpsdk.Tool{
			Name:        "get_span_metrics_over_time",
			Description: "Get p50/p90/p95/p99 duration metrics over time for a root or child span. Use get_span_names to list span names. Covers every span unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.SpansEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetSpanMetricsOverTimeInput](mcpSpansFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetSpanMetricsOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetSpanMetricsOverTime(ctx, in)
		}),

		// get_trace
		newTool(&mcpsdk.Tool{
			Name:        "get_trace",
			Description: "Get a full trace with all child spans, including whether a session replay is available for its session",
			InputSchema: mcpMustInferSchema[mcpGetTraceInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetTraceInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetTrace(ctx, in)
		}),

		// get_alerts
		newTool(&mcpsdk.Tool{
			Name:        "get_alerts",
			Description: "Get alerts for an app, ordered by most recent first",
			InputSchema: mcpMustInferSchema[mcpGetAlertsInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetAlertsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetAlerts(ctx, in)
		}),

		// get_journey
		newTool(&mcpsdk.Tool{
			Name:        "get_journey",
			Description: "Get an app's journey. The journey is a graph of the screens and custom events that users went through. A node id is its kind, a colon and its name, such as screen:MainActivity or event:add_to_cart. A fatal crash, ANR or killed app hang ends a session in the node with id fatal. Users are app installations. Each node has the number of users that reached it and the number of users that went on to a different step. It also has the median step where users reached it first, and the median time from the previous step. Each link has the number of users that went from its source to its target in the same session. " + fmt.Sprintf("The graph has the %d screens and custom events with the most users, or the ones in node_ids, which get_journey_nodes lists. It has the max_links links with the most users between these nodes, and their links to the fatal node.", mcpJourneyNodes) + " " + mcpSampledWithPercent + " filter_expr narrows the sessions it covers; " + mcpFilterExprToolsHint(filter.JourneysEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetJourneyInput](mcpJourneysFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetJourneyInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetJourney(ctx, in)
		}),

		// get_journey_nodes
		newTool(&mcpsdk.Tool{
			Name:        "get_journey_nodes",
			Description: "List the screens and custom events of an app's journey, the most users first, with the id and the number of users of each. Users are app installations. Use it to find the node_ids to give get_journey. " + mcpSampledJourneyNode + " filter_expr narrows the sessions it covers; " + mcpFilterExprToolsHint(filter.JourneysEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetJourneyNodesInput](mcpJourneysFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetJourneyNodesInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetJourneyNodes(ctx, in)
		}),

		// get_journey_path_users
		newTool(&mcpsdk.Tool{
			Name:        "get_journey_path_users",
			Description: "Count the users that went along a path of an app's journey in one or more sessions. The path is two or more node ids from get_journey or get_journey_nodes, in the order a session went through them one right after the other. Users are app installations. get_journey has the users of each link, so use this for a path of three or more nodes. " + mcpSampledWithPercent + " " + mcpJourneyListSample + " filter_expr narrows the sessions it covers; " + mcpFilterExprToolsHint(filter.JourneysEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetJourneyPathUsersInput](mcpJourneysFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetJourneyPathUsersInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetJourneyPathUsers(ctx, in)
		}),

		// get_journey_errors
		newTool(&mcpsdk.Tool{
			Name:        "get_journey_errors",
			Description: "List the error groups (crashes, ANRs, app hangs and handled errors) that users hit at a node or along a path of an app's journey. " + mcpJourneySelection + " Each group has its error count and the users that hit it; the groups with the most users come first. get_error takes a group's id to show its events. " + mcpSampledWithPercent + " " + mcpJourneyListSample + " filter_expr narrows the sessions it covers; " + mcpFilterExprToolsHint(filter.JourneysEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetJourneyErrorsInput](mcpJourneysFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetJourneyErrorsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetJourneyErrors(ctx, in)
		}),

		// get_journey_traces
		newTool(&mcpsdk.Tool{
			Name:        "get_journey_traces",
			Description: "List the root spans that started at a node or along a path of an app's journey. " + mcpJourneySelection + " Each span name has its span count, the users that recorded it, and the quantile of its duration in milliseconds; the span names with the most users come first. " + mcpSampledWithPercent + " " + mcpJourneyListSample + " filter_expr narrows the sessions it covers; " + mcpFilterExprToolsHint(filter.JourneysEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetJourneyTracesInput](mcpJourneysFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetJourneyTracesInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetJourneyTraces(ctx, in)
		}),

		// get_journey_network
		newTool(&mcpsdk.Tool{
			Name:        "get_journey_network",
			Description: "List the URL patterns of the network requests that users made at a node or along a path of an app's journey. " + mcpJourneySelection + " Each pattern has its request count, the users that requested it, and the quantile of its latency in milliseconds; the patterns with the most users come first. " + mcpSampledWithPercent + " " + mcpJourneyListSample + " filter_expr narrows the sessions it covers; " + mcpFilterExprToolsHint(filter.JourneysEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetJourneyNetworkInput](mcpJourneysFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetJourneyNetworkInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetJourneyNetwork(ctx, in)
		}),

		// get_journey_sessions
		newTool(&mcpsdk.Tool{
			Name:        "get_journey_sessions",
			Description: "List the sessions that reached a node or went along a path of an app's journey. " + mcpJourneySelection + " installation_id identifies the user; user_id is the id the app set on the session, empty when none was set. The sessions that reached the node or started the path most recently come first. get_session takes a session's id to show what happened in it. " + mcpSampledSessions + " " + mcpJourneyListSample + " filter_expr narrows the sessions it covers; " + mcpFilterExprToolsHint(filter.JourneysEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetJourneySessionsInput](mcpJourneysFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetJourneySessionsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetJourneySessions(ctx, in)
		}),

		// get_network_metrics_trends
		newTool(&mcpsdk.Tool{
			Name:        "get_network_metrics_trends",
			Description: "Get top network endpoints by latency, error rate, and frequency for domain and path pattern. Covers every request unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.NetworkEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetNetworkTrendsInput](mcpNetworkFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetNetworkTrendsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetNetworkTrends(ctx, in)
		}),

		// get_network_status_codes_over_time
		newTool(&mcpsdk.Tool{
			Name:        "get_network_status_codes_over_time",
			Description: "Get HTTP status-class counts over time for the whole app or a selected endpoint. Covers every request unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.NetworkEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetAppHttpStatusCodesOverTimeInput](mcpNetworkFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetAppHttpStatusCodesOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetAppStatusCodesOverTime(ctx, in)
		}),

		// get_network_endpoint_status_codes_over_time
		newTool(&mcpsdk.Tool{
			Name:        "get_network_endpoint_status_codes_over_time",
			Description: "Get exact HTTP status-code counts over time for a selected endpoint. Covers every request unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.NetworkEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetHttpEndpointStatusCodesOverTimeInput](mcpNetworkFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetHttpEndpointStatusCodesOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetHttpEndpointStatusCodesOverTime(ctx, in)
		}),

		// get_network_latency_over_time
		newTool(&mcpsdk.Tool{
			Name:        "get_network_latency_over_time",
			Description: "Get latency percentiles over time for the whole app or a selected endpoint. Covers every request unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.NetworkEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetNetworkLatencyOverTimeInput](mcpNetworkFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetNetworkLatencyOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetNetworkLatencyOverTime(ctx, in)
		}),

		// get_network_timeline
		newTool(&mcpsdk.Tool{
			Name:        "get_network_timeline",
			Description: "Get the per-session HTTP request timeline for the whole app or a selected endpoint. Covers every request unless filter_expr narrows it; " + mcpFilterExprToolsHint(filter.NetworkEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetNetworkTimelineInput](mcpNetworkFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetNetworkTimelineInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetNetworkTimeline(ctx, in)
		}),

		// get_funnels
		newTool(&mcpsdk.Tool{
			Name:        "get_funnels",
			Description: "List an app's funnels, most recently updated first, each with its name, steps, conversion window and pin. A funnel is an ordered list of custom event names, its steps, with a conversion window: a user enters the funnel by sending the first step's event, and reaches each later step by sending that step's event, in order, within the conversion window measured from the first step. get_pinned_funnels lists the pinned funnels in their pinned order.",
			InputSchema: mcpMustInferSchema[mcpGetFunnelsInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetFunnelsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetFunnels(ctx, in)
		}),

		// get_pinned_funnels
		newTool(&mcpsdk.Tool{
			Name:        "get_pinned_funnels",
			Description: "List an app's pinned funnels in their pinned order, which is the order the funnels page shows them in.",
			InputSchema: mcpMustInferSchema[mcpGetPinnedFunnelsInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetPinnedFunnelsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetPinnedFunnels(ctx, in)
		}),

		// get_funnel
		newTool(&mcpsdk.Tool{
			Name:        "get_funnel",
			Description: "Get one funnel: its name, steps, conversion window, pin and who created it.",
			InputSchema: mcpMustInferSchema[mcpGetFunnelInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetFunnelInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetFunnel(ctx, in)
		}),

		// get_funnel_event_names
		newTool(&mcpsdk.Tool{
			Name:        "get_funnel_event_names",
			Description: fmt.Sprintf("List the custom event names an app's sessions sent in the last 30 days, most recently seen first, at most %d, optionally narrowed by a search string. When truncated is true in the result, more names matched than the list has. Call the tool again with a search string to find a name that is not in the list. A funnel's steps are custom event names, so use this to find them before create_funnel or update_funnel.", measure.MaxSuggestFunnelEventNames),
			InputSchema: mcpMustInferSchema[mcpGetFunnelEventNamesInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetFunnelEventNamesInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetFunnelEventNames(ctx, in)
		}),

		// get_funnel_conversion
		newTool(&mcpsdk.Tool{
			Name:        "get_funnel_conversion",
			Description: "Get a funnel's conversion over a time range: for each step, the users that reached it and the median seconds they took to get there from the previous step. A user is counted when they did the first step within the range; their later steps can come after the range ends, within the conversion window. " + mcpFunnelRange + " " + mcpFunnelUsers + " " + mcpSampledWithPercent + " filter_expr narrows the users it covers; " + mcpFilterExprToolsHint(filter.FunnelsEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetFunnelConversionInput](mcpFunnelsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetFunnelConversionInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetFunnelConversion(ctx, in)
		}),

		// get_funnel_trend
		newTool(&mcpsdk.Tool{
			Name:        "get_funnel_trend",
			Description: "Get a funnel's conversion in each of the last 30 days, 12 weeks or 12 months, ending with the current one, in the given timezone; weeks start on Monday. Each point has the users that reached each step, the median seconds to convert, and complete, which is false while users that entered the funnel in that period can still convert. include_builds adds the builds and patches first uploaded during the trend, to line changes in conversion up with releases. " + mcpFunnelUsers + " " + mcpSampledWithPercent + " filter_expr narrows the users it covers; " + mcpFilterExprToolsHint(filter.FunnelsEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetFunnelTrendInput](mcpFunnelsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetFunnelTrendInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetFunnelTrend(ctx, in)
		}),

		// get_funnel_cadence
		newTool(&mcpsdk.Tool{
			Name:        "get_funnel_cadence",
			Description: "Get when users enter a funnel and how well they convert by hour of the week: for each weekday (1 for Monday to 7 for Sunday) and hour in the given timezone, the users that entered the funnel in it and how many of them converted. The weeks end at the latest week whose users have all had a full conversion window, and the result's from and to give the span they cover. " + mcpFunnelUsers + " " + mcpSampledWithPercent + " filter_expr narrows the users it covers; " + mcpFilterExprToolsHint(filter.FunnelsEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetFunnelCadenceInput](mcpFunnelsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetFunnelCadenceInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetFunnelCadence(ctx, in)
		}),

		// get_funnel_step_errors
		newTool(&mcpsdk.Tool{
			Name:        "get_funnel_step_errors",
			Description: "List the error groups (crashes, ANRs, app hangs and handled errors) that users hit while trying to get from one funnel step to the next, or through the whole funnel when step is omitted. " + mcpFunnelAttempt + " " + mcpFunnelRange + " " + mcpFunnelUsers + " Each group has its error count, the users that hit it, and how many of them converted and how many dropped off; the groups with the most drop-offs come first. get_error takes a group's id to show its events. " + mcpSampledWithPercent + " " + mcpFunnelStepSample + " filter_expr narrows the users it covers; " + mcpFilterExprToolsHint(filter.FunnelsEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetFunnelStepErrorsInput](mcpFunnelsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetFunnelStepErrorsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetFunnelStepErrors(ctx, in)
		}),

		// get_funnel_step_traces
		newTool(&mcpsdk.Tool{
			Name:        "get_funnel_step_traces",
			Description: "List the root spans that started while users were trying to get from one funnel step to the next, or through the whole funnel when step is omitted. " + mcpFunnelAttempt + " " + mcpFunnelRange + " " + mcpFunnelUsers + " Each span name has its span count, how many of the users that recorded it converted and how many dropped off, and the quantile of its duration in milliseconds for each of the two groups, null when no user of the group recorded it. The span names recorded by the most users that dropped off come first. " + mcpSampledWithPercent + " " + mcpFunnelStepSample + " filter_expr narrows the users it covers; " + mcpFilterExprToolsHint(filter.FunnelsEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetFunnelStepTracesInput](mcpFunnelsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetFunnelStepTracesInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetFunnelStepTraces(ctx, in)
		}),

		// get_funnel_step_network
		newTool(&mcpsdk.Tool{
			Name:        "get_funnel_step_network",
			Description: "List the URL patterns of the network requests that users made while trying to get from one funnel step to the next, or through the whole funnel when step is omitted. " + mcpFunnelAttempt + " " + mcpFunnelRange + " " + mcpFunnelUsers + " Each pattern has its request count, how many of the users that requested it converted and how many dropped off, and the quantile of its latency in milliseconds for each of the two groups, null when no user of the group requested it. The patterns requested by the most users that dropped off come first. " + mcpSampledWithPercent + " " + mcpFunnelStepSample + " filter_expr narrows the users it covers; " + mcpFilterExprToolsHint(filter.FunnelsEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetFunnelStepNetworkInput](mcpFunnelsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetFunnelStepNetworkInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetFunnelStepNetwork(ctx, in)
		}),

		// get_funnel_step_sessions
		newTool(&mcpsdk.Tool{
			Name:        "get_funnel_step_sessions",
			Description: "List the sessions of the users that converted, or of those that dropped off, while trying to get from one funnel step to the next, or through the whole funnel when step is omitted. " + mcpFunnelAttempt + " " + mcpFunnelRange + " " + mcpFunnelUsers + " A session is listed when it has a screen, custom event, tap or scroll, app launch, move to the foreground or background, error, network request or root span during its user's attempt. installation_id identifies the user the funnel counted; user_id is the id the app set on the session, empty when none was set. The users that started their attempt most recently come first, each with their sessions from oldest to newest. get_session takes a session's id to show what happened in it. " + mcpSampledSessions + " " + mcpFunnelStepSample + " filter_expr narrows the users it covers; " + mcpFilterExprToolsHint(filter.FunnelsEntity) + ".",
			InputSchema: mcpMustInferFilterExprSchema[mcpGetFunnelStepSessionsInput](mcpFunnelsFilterExprGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetFunnelStepSessionsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetFunnelStepSessions(ctx, in)
		}),

		// create_funnel
		newTool(&mcpsdk.Tool{
			Name:        "create_funnel",
			Description: "Create a funnel for an app and return it. " + mcpFunnelDraftRules,
			InputSchema: mcpMustInferSchema[mcpCreateFunnelInput](),
			Annotations: &mcpsdk.ToolAnnotations{DestructiveHint: new(false)},
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpCreateFunnelInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpCreateFunnel(ctx, in)
		}),

		// update_funnel
		newTool(&mcpsdk.Tool{
			Name:        "update_funnel",
			Description: "Change a funnel's name, steps or conversion window and return it. Whatever is not given keeps its current value. " + mcpFunnelDraftRules,
			InputSchema: mcpMustInferSchema[mcpUpdateFunnelInput](),
			Annotations: &mcpsdk.ToolAnnotations{DestructiveHint: new(true), IdempotentHint: true},
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpUpdateFunnelInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpUpdateFunnel(ctx, in)
		}),

		// delete_funnel
		newTool(&mcpsdk.Tool{
			Name:        "delete_funnel",
			Description: "Delete a funnel. A deleted funnel cannot be restored.",
			InputSchema: mcpMustInferSchema[mcpDeleteFunnelInput](),
			Annotations: &mcpsdk.ToolAnnotations{DestructiveHint: new(true), IdempotentHint: true},
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpDeleteFunnelInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpDeleteFunnel(ctx, in)
		}),

		// set_funnel_pinned
		newTool(&mcpsdk.Tool{
			Name:        "set_funnel_pinned",
			Description: fmt.Sprintf("Pin a funnel after the app's other pinned funnels, or unpin it, and return it. Pinned funnels are shown first on the funnels page. An app can have at most %d pinned funnels.", measure.MaxPinnedFunnels),
			InputSchema: mcpMustInferSchema[mcpSetFunnelPinnedInput](),
			Annotations: &mcpsdk.ToolAnnotations{DestructiveHint: new(false), IdempotentHint: true},
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpSetFunnelPinnedInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpSetFunnelPinned(ctx, in)
		}),

		// reorder_pinned_funnels
		newTool(&mcpsdk.Tool{
			Name:        "reorder_pinned_funnels",
			Description: "Put an app's pinned funnels in a new order and return them in it. funnel_ids must hold every pinned funnel of the app once; get_pinned_funnels lists them.",
			InputSchema: mcpMustInferSchema[mcpReorderPinnedFunnelsInput](),
			Annotations: &mcpsdk.ToolAnnotations{DestructiveHint: new(false), IdempotentHint: true},
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpReorderPinnedFunnelsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpReorderPinnedFunnels(ctx, in)
		}),

		// get_dashboards
		newTool(&mcpsdk.Tool{
			Name:        "get_dashboards",
			Description: "List an app's dashboards, ordered by most recently updated. Each result includes its name, description, and pin status. A dashboard is a grid of tiles; each tile runs a query over the app's data and displays the result as a chart. Use get_dashboard to view a dashboard's tiles. Use get_pinned_dashboards to list pinned dashboards in pin order.",
			InputSchema: mcpMustInferSchema[mcpGetDashboardsInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetDashboardsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetDashboards(ctx, in)
		}),

		// get_pinned_dashboards
		newTool(&mcpsdk.Tool{
			Name:        "get_pinned_dashboards",
			Description: "List an app's pinned dashboards in pin order, matching the order shown on the dashboards page.",
			InputSchema: mcpMustInferSchema[mcpGetPinnedDashboardsInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetPinnedDashboardsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetPinnedDashboards(ctx, in)
		}),

		// get_dashboard
		newTool(&mcpsdk.Tool{
			Name:        "get_dashboard",
			Description: "Get a dashboard's name, description, pin status, creator and tiles. Each tile includes its name, description, spec and layout. get_dashboard_tile_data runs a tile's spec.",
			InputSchema: mcpMustInferSchema[mcpGetDashboardInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetDashboardInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetDashboard(ctx, in)
		}),

		// get_dashboard_collections
		newTool(&mcpsdk.Tool{
			Name:        "get_dashboard_collections",
			Description: "List the collections available to a tile spec's calculations. Each result includes the collection's name, label, group and description. A collection is a kind of row, such as a session or network request.",
			InputSchema: mcpMustInferSchema[mcpGetDashboardCollectionsInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetDashboardCollectionsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetDashboardCollections(ctx, in)
		}),

		// get_dashboard_fields
		newTool(&mcpsdk.Tool{
			Name:        "get_dashboard_fields",
			Description: "List the fields shared by every given collection, with each field's value_type and operators. In a tile spec, use a field for breakdowns with breakdown; for sum, avg, min, max or percentile with calculate; for count_distinct with count_distinct; and for controls with control. Every field can be used in filters and where. A field with a name_prefix represents multiple fields: its full name is the prefix followed by a name, such as a header name. Custom fields are the app's custom attributes. If custom_fields_truncated is true in the result, more custom fields matched than are listed; call the tool again with a search string to find one. name_errors lists the given names with a name_prefix that a collection cannot use.",
			InputSchema: mcpMustInferSchema[mcpGetDashboardFieldsInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetDashboardFieldsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetDashboardFields(ctx, in)
		}),

		// get_dashboard_field_values
		newTool(&mcpsdk.Tool{
			Name:        "get_dashboard_field_values",
			Description: "List suggested values for a field in the given collections. You can narrow the results with a search string. Use these values in tile spec conditions and in the filter_expr of its controls. If truncated is true in the result, more values matched than are listed.",
			InputSchema: mcpMustInferSchema[mcpGetDashboardFieldValuesInput](),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetDashboardFieldValuesInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetDashboardFieldValues(ctx, in)
		}),

		// get_dashboard_tile_data
		newTool(&mcpsdk.Tool{
			Name:        "get_dashboard_tile_data",
			Description: "Run a tile's spec over a time range and return the result. " + mcpDashboardTileResult,
			InputSchema: mcpMustInferFilterExprSchema[mcpGetDashboardTileDataInput](mcpDashboardControlsGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpGetDashboardTileDataInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpGetDashboardTileData(ctx, in)
		}),

		// preview_dashboard_query
		newTool(&mcpsdk.Tool{
			Name:        "preview_dashboard_query",
			Description: "Run a tile spec over a time range without saving it, and return the result. Use this to check a spec before create_dashboard_tile or update_dashboard_tile. " + mcpDashboardTileResult + " " + mcpDashboardTileSpecRules,
			InputSchema: mcpMustInferFilterExprSchema[mcpPreviewDashboardQueryInput](mcpDashboardControlsGrammar),
			Annotations: readOnlyTool,
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpPreviewDashboardQueryInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpPreviewDashboardQuery(ctx, in)
		}),

		// create_dashboard
		newTool(&mcpsdk.Tool{
			Name:        "create_dashboard",
			Description: "Create and return an empty dashboard for an app. " + mcpDashboardDraftRules + " Use create_dashboard_tile to add tiles.",
			InputSchema: mcpMustInferSchema[mcpCreateDashboardInput](),
			Annotations: &mcpsdk.ToolAnnotations{DestructiveHint: new(false)},
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpCreateDashboardInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpCreateDashboard(ctx, in)
		}),

		// update_dashboard
		newTool(&mcpsdk.Tool{
			Name:        "update_dashboard",
			Description: "Change a dashboard's name or description and return it. Any value you omit stays the same. " + mcpDashboardDraftRules,
			InputSchema: mcpMustInferSchema[mcpUpdateDashboardInput](),
			Annotations: &mcpsdk.ToolAnnotations{DestructiveHint: new(true), IdempotentHint: true},
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpUpdateDashboardInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpUpdateDashboard(ctx, in)
		}),

		// delete_dashboard
		newTool(&mcpsdk.Tool{
			Name:        "delete_dashboard",
			Description: "Delete a dashboard and its tiles. You cannot restore a deleted dashboard.",
			InputSchema: mcpMustInferSchema[mcpDeleteDashboardInput](),
			Annotations: &mcpsdk.ToolAnnotations{DestructiveHint: new(true), IdempotentHint: true},
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpDeleteDashboardInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpDeleteDashboard(ctx, in)
		}),

		// set_dashboard_pinned
		newTool(&mcpsdk.Tool{
			Name:        "set_dashboard_pinned",
			Description: fmt.Sprintf("Pin a dashboard after the app's other pinned dashboards, or unpin it, and return it. Pinned dashboards appear first on the dashboards page. An app can have at most %d pinned dashboards.", measure.MaxPinnedDashboards),
			InputSchema: mcpMustInferSchema[mcpSetDashboardPinnedInput](),
			Annotations: &mcpsdk.ToolAnnotations{DestructiveHint: new(false), IdempotentHint: true},
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpSetDashboardPinnedInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpSetDashboardPinned(ctx, in)
		}),

		// reorder_pinned_dashboards
		newTool(&mcpsdk.Tool{
			Name:        "reorder_pinned_dashboards",
			Description: "Reorder an app's pinned dashboards and return them in the new order. dashboard_ids must include every pinned dashboard of the app exactly once; get_pinned_dashboards lists them.",
			InputSchema: mcpMustInferSchema[mcpReorderPinnedDashboardsInput](),
			Annotations: &mcpsdk.ToolAnnotations{DestructiveHint: new(false), IdempotentHint: true},
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpReorderPinnedDashboardsInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpReorderPinnedDashboards(ctx, in)
		}),

		// create_dashboard_tile
		newTool(&mcpsdk.Tool{
			Name:        "create_dashboard_tile",
			Description: fmt.Sprintf("Add a tile to a dashboard and return it. A dashboard can have at most %d tiles. If you omit the layout, the tile is placed below the lowest tile. ", measure.MaxDashboardTiles) + mcpDashboardTileDraftRules + " " + mcpDashboardTileLayoutRules + " " + mcpDashboardTilePreviewRule + " " + mcpDashboardTileSpecRules,
			InputSchema: mcpMustInferSchema[mcpCreateDashboardTileInput](),
			Annotations: &mcpsdk.ToolAnnotations{DestructiveHint: new(false)},
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpCreateDashboardTileInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpCreateDashboardTile(ctx, in)
		}),

		// update_dashboard_tile
		newTool(&mcpsdk.Tool{
			Name:        "update_dashboard_tile",
			Description: "Change a tile's name, description or spec and return it. Any value you omit stays the same; use set_dashboard_layout to move or resize tiles. " + mcpDashboardTileDraftRules + " " + mcpDashboardTilePreviewRule + " " + mcpDashboardTileSpecRules,
			InputSchema: mcpMustInferSchema[mcpUpdateDashboardTileInput](),
			Annotations: &mcpsdk.ToolAnnotations{DestructiveHint: new(true), IdempotentHint: true},
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpUpdateDashboardTileInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpUpdateDashboardTile(ctx, in)
		}),

		// delete_dashboard_tile
		newTool(&mcpsdk.Tool{
			Name:        "delete_dashboard_tile",
			Description: "Delete a tile from a dashboard. You cannot restore a deleted tile.",
			InputSchema: mcpMustInferSchema[mcpDeleteDashboardTileInput](),
			Annotations: &mcpsdk.ToolAnnotations{DestructiveHint: new(true), IdempotentHint: true},
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpDeleteDashboardTileInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpDeleteDashboardTile(ctx, in)
		}),

		// set_dashboard_layout
		newTool(&mcpsdk.Tool{
			Name:        "set_dashboard_layout",
			Description: "Set the position and size of every tile on a dashboard, and return the dashboard. tiles must include every tile of the dashboard exactly once; get_dashboard lists them. " + mcpDashboardTileLayoutRules,
			InputSchema: mcpMustInferSchema[mcpSetDashboardLayoutInput](),
			Annotations: &mcpsdk.ToolAnnotations{DestructiveHint: new(false), IdempotentHint: true},
		}, func(ctx context.Context, req *mcpsdk.CallToolRequest, in mcpSetDashboardLayoutInput) (*mcpsdk.CallToolResult, any, error) {
			return cfg.mcpSetDashboardLayout(ctx, in)
		}),
	}
}

// mcpFilterExprToolsHint tells the client where the vocabulary of a
// filter_expr comes from, naming the entity whose keys get_filter_keys is
// called with. It is shared by every tool that takes a filter_expr.
func mcpFilterExprToolsHint(entity filter.Entity) string {
	return "get_filter_keys with entity " + entity.Name + " lists the keys and operators a filter_expr may use, get_filter_values lists a key's suggested values"
}

// mcpFilterExprSyntax summarizes the filter_expr syntax in
// backend/libs/filter/parse.go.
const mcpFilterExprSyntax = "A condition is key:operator:value or key:operator:[v1,v2]; a no-value operator like is_set is written key:operator. Conditions join with AND / OR, parentheses group, and AND binds tighter than OR. Quote a key or value containing a space, comma, bracket, colon, or quote with double quotes."

// mcpFilterExprGrammar is the filter_expr grammar, shared as the filter_expr
// property's schema description by every tool that takes one. The prose names the
// entity being narrowed and the example is written in that entity's keys.
// Custom keys are mentioned only for an entity that stores custom
// attributes, since any other entity rejects the custom. prefix as unknown.
func mcpFilterExprGrammar(entity filter.Entity, example string) string {
	noun := strings.ReplaceAll(entity.Name, "_", " ")
	grammar := "Filter expression narrowing the " + noun + ". " + mcpFilterExprSyntax + " Example: " + example + ". "
	if entity.CustomKeySource != nil {
		grammar += "Custom attribute keys appear in the Custom Attributes key group and use the custom. prefix, as in custom.is_premium:eq:true. "
	}
	return grammar + mcpFilterExprToolsHint(entity)
}

// The grammar text each entity's tools advertise, built from the shared
// template with an example in that entity's keys.
var (
	mcpSpansFilterExprGrammar            = mcpFilterExprGrammar(filter.SpansEntity, "version_name:in:[1.2.0,1.1.9] AND span_status:in:error")
	mcpBugReportsFilterExprGrammar       = mcpFilterExprGrammar(filter.BugReportsEntity, "version_name:in:[1.2.0] AND bug_report_status:in:open")
	mcpJourneysFilterExprGrammar         = mcpFilterExprGrammar(filter.JourneysEntity, "version_name:in:[1.2.0] AND version_code:in:[120]")
	mcpNetworkFilterExprGrammar          = mcpFilterExprGrammar(filter.NetworkEntity, "version_name:in:[1.2.0] AND http_method:in:get")
	mcpSessionsFilterExprGrammar         = mcpFilterExprGrammar(filter.SessionsEntity, "session_events:in:[fatal_error, anr] AND session_foreground_background:in:[foreground]")
	mcpErrorsFilterExprGrammar           = mcpFilterExprGrammar(filter.ErrorsEntity, `error_type:in:[Crash, ANR] AND os_name:in:[android]`)
	mcpErrorGroupEventsFilterExprGrammar = mcpFilterExprGrammar(filter.ErrorGroupEventsEntity, "version_name:in:[1.2.0] AND os_name:in:[android]")
	mcpAppHealthFilterExprGrammar        = mcpFilterExprGrammar(filter.AppHealthEntity, "version_name:in:[1.2.0] AND version_code:in:[120]")
	mcpMemoryFilterExprGrammar           = mcpFilterExprGrammar(filter.MemoryEntity, "version_name:in:[1.2.0] AND app_state:eq:foreground")
	mcpDevicesFilterExprGrammar          = mcpFilterExprGrammar(filter.DevicesEntity, "os_name:in:[android] AND device_manufacturer:in:[Samsung]")
	mcpFunnelsFilterExprGrammar          = mcpFilterExprGrammar(filter.FunnelsEntity, "version_name:in:[1.2.0] AND country:in:[US]")
	mcpBuildsFilterExprGrammar           = mcpFilterExprGrammar(filter.BuildsEntity, "version_name:in:[1.2.0] AND mapping_type:in:[proguard]")
	mcpProfilesFilterExprGrammar         = mcpFilterExprGrammar(filter.ProfilesEntity, "version_name:in:[1.2.0] AND profile_trigger:in:[anr]")
)

const mcpFunnelUsers = "Users are counted by installation id: each install of the app is one user, whatever user id the app has set."

// The journey and funnel tools read a sample of the app's installations,
// which is a smaller share the more events the time range has.
const (
	mcpSampled            = "Counts come from a sample of users and are scaled up to all users, so they are estimates unless the sample has every user. The more events the time range has, the smaller the share of users sampled."
	mcpSamplePercent      = "sample_percent is the percent of users in the sample, or null when the sample found no users, since a small sample can miss users that exist; 100 means the counts are exact."
	mcpSampledWithPercent = mcpSampled + " " + mcpSamplePercent
	mcpSampledSessions    = "The list has only the sessions of a sample of users. The more events the time range has, the smaller the share of users sampled. " + mcpSamplePercent
	mcpSampledJourneyNode = mcpSampled + " get_journey with the same range and filter_expr gives the sample_percent."
	mcpJourneyListSample  = "Pass the sample_percent of get_journey for the same range and filter_expr as sample_percent, so that the result covers the same users as the graph."
	mcpFunnelStepSample   = "Pass the sample_percent of get_funnel_conversion for the same range and filter_expr as sample_percent, so that the result covers the same users as the conversion."
)

const mcpJourneySelection = "Give node_id for one screen or custom event, or path for two or more node ids that a session went through one right after the other, such as the source and target of a link; get_journey and get_journey_nodes give the node ids. For a node, the list covers each time a session was at the node, from reaching it to the session's next step, or to the session's end after its last step. For a path, it covers each time a session went along the path, from its first node to its last. Users are app installations."

const mcpFunnelRange = "A from or to with seconds is rounded down to the minute, or to ten minutes when the range is a day or more; a from or to on a whole minute is used as sent."

const mcpFunnelAttempt = "A user's attempt starts when they reach the earlier step and ends when they reach the next one or, if they never do, when their conversion window runs out. The result names the two steps as from_step and to_step."

const mcpFunnelDraftRules = "The name is required and at most 256 characters. The steps are 2 to 30 custom event names in the order users do them, which get_funnel_event_names lists; a name can appear in more than one step. The conversion window is how long a user has from the first step to reach the last one, given in seconds: a whole number of minutes from 1 minute to 30 days."

const mcpDashboardDraftRules = "The name is required and can have at most 256 characters. The description is optional and can have at most 256 characters."

const mcpDashboardTileDraftRules = "The name is required and can have at most 256 characters. The description is optional and can have at most 256 characters."

const mcpDashboardTilePreviewRule = "Before saving a new or changed spec, run it with preview_dashboard_query and confirm that the result matches what the user asked for. A valid spec can still count the wrong data, so preview it before saving."

const mcpDashboardTileLayoutRules = "The dashboard has a 12-column grid. A tile's x is the column of its left edge, from 0 to 11; w is its width in columns, from 4 to 12, and x plus w must be at most 12. y is the row of its top edge, starting at 0, and h is its height in rows, from 3 to 20; y plus h must be at most 200. Tiles cannot overlap; place each tile in free space. Each tile is saved moved up until it touches a tile above it or the top row, so its saved y may be smaller than the y provided. The result shows the saved layout."

const mcpDashboardTileResult = "The result has columns and rows. Each column has a name, a kind (time, breakdown or value), and the unit, label and decimals used to format its values on the dashboard. Each row has one value for each column. A row represents a group, or a group in a time bucket for the _time charts and stat_sparkline. stat_sparkline also has total, its values over the whole range. The _time charts and stat_sparkline include bucket, the unit and size of each time bucket. Time buckets start in the given timezone."

// mcpDashboardTileSpecRules summarizes the tile spec format in
// DashboardTileSpec in backend/libs/measure/dashboard.go for tools that take
// a spec.
const mcpDashboardTileSpecRules = `The spec is a JSON object that defines the tile's query and chart. Any key the spec does not define is an error.
- chart_type: line_time, bar_clustered_time and bar_stacked_time group rows by time bucket and breakdowns. bar_clustered_categorical, bar_stacked_categorical, pie_categorical and table_categorical group rows by breakdowns only. stat shows one value for the range; stat_sparkline also shows that value over time. stat, stat_sparkline and pie_categorical show one value: one calculation or one formula. stat and stat_sparkline take no breakdowns; pie_categorical requires at least one.
- calculations, required: each calculation has a name, a collection from get_dashboard_collections, an op, and a field for every op except count. count counts rows; count_distinct counts distinct values of a field marked count_distinct; sum, avg, min, max, p50, p75, p90, p95 and p99 take a field marked calculate. Optional keys: where, a condition tree that calculation's rows must match; label, {"text", "position": "before" or "after"}, shown with the number, such as %; decimals, from 0 to 6; used for values with a label or with no unit; a value with a unit and no label uses the unit's format.
- formulas: each formula has a name and an expression using numbers, calculations written as $name, + - * / and parentheses, such as $crashes / $sessions * 100. Division by zero gives null. Optional keys: unit, milliseconds or kibibytes; label; decimals. If the spec has formulas, the chart shows the formulas instead of the calculations.
- filters: a condition tree that every row of every collection must match. A condition tree is {"condition": {"key_name": field, "operator": operator, "values": [{"text": value}]}}, or a group {"logical_operator": "and" or "or", "children": [condition trees]}. A field takes the operators in its operators list.
- breakdowns: the fields marked breakdown that rows are grouped by.
- granularity: the size of a time bucket in seconds, a multiple of 60, for the _time charts and stat_sparkline. If omitted, the size depends on the range: a minute up to a day, an hour up to 7 days, a day up to 90 days and a month for longer ranges.
- orders: [{"by": a calculation, formula or breakdown name, "direction": "asc" or "desc"}]. Rows tied on the orders are sorted by their breakdowns; the _time charts sort by time first.
- limit: the maximum number of groups to show, selected in the order of orders. The _time charts show at most 50 series and the bar charts at most 25 bars, one for each group and value; pie_categorical shows at most 25 slices, and table_categorical at most 1000 rows, 100 by default.
- havings: [{"by": a calculation or formula name, "operator": eq, neq, gt, gte, lt or lte, "value": number}]. A group that does not match the value is left out.
- controls: the fields marked control that a viewer can use to narrow the tile, each once. get_dashboard_tile_data takes the values to narrow with as filter_expr.
Calculation and formula names start with a lowercase letter, followed by up to 63 lowercase letters, digits or underscores. Each calculation, formula and breakdown in a spec must have a different name. get_dashboard_fields lists the fields in each collection and where each can be used; get_dashboard_field_values lists a field's values.`

// mcpDashboardControlsGrammar describes filter_expr for tools that run a tile
// spec. The filter can use only the fields in the spec's controls.
var mcpDashboardControlsGrammar = "Filter expression for narrowing a tile with its controls. It can use only the fields in the spec's controls. " + mcpFilterExprSyntax + " Example: version_name:in:[1.2.0,1.1.9] AND os_name:in:[android]. get_dashboard_field_values lists a field's values."

// mcpMustInferFilterExprSchema infers a JSON schema from a Go type and sets
// the given entity grammar text as the description of its "filter_expr"
// property. A struct tag cannot hold the entity-specific text, so the
// description is set here. Used by tools whose input carries a filter_expr
// field.
func mcpMustInferFilterExprSchema[T any](grammar string) json.RawMessage {
	schema, err := jsonschema.For[T](nil)
	if err != nil {
		panic("mcp: failed to infer schema: " + err.Error())
	}
	p, ok := schema.Properties["filter_expr"]
	if !ok {
		panic("mcp: schema has no filter_expr property")
	}
	p.Description = grammar
	data, err := schema.MarshalJSON()
	if err != nil {
		panic("mcp: failed to marshal schema: " + err.Error())
	}
	return json.RawMessage(data)
}

// mcpMustInferSchema infers a JSON schema from a Go type.
func mcpMustInferSchema[T any]() json.RawMessage {
	schema, err := jsonschema.For[T](nil)
	if err != nil {
		panic("mcp: failed to infer schema: " + err.Error())
	}
	data, err := schema.MarshalJSON()
	if err != nil {
		panic("mcp: failed to marshal schema: " + err.Error())
	}
	return json.RawMessage(data)
}

// --------------------------------------------------------------------------
// Tool input structs
// --------------------------------------------------------------------------

type mcpListAppsInput struct{}
type mcpGetFilterKeysInput struct {
	AppID  string   `json:"app_id" jsonschema:"UUID of the app to query"`
	Entity string   `json:"entity" jsonschema:"The entity the filter is written against: spans, bug_reports, sessions, errors, error_group_events, journeys, network, app_health, memory, devices, funnels, builds or profiles"`
	Keys   []string `json:"keys,omitempty" jsonschema:"Include custom key names you know exactly, with the custom. prefix (for example custom.plan). These names are included even if they do not match search or the custom key list is truncated. Names the app has not reported are ignored"`
	Search string   `json:"search,omitempty" jsonschema:"Use when you do not know the exact name. Returns only custom keys whose attribute name contains this text. The attribute name is the key name without the custom. prefix, and matching ignores case. Fixed keys are always returned"`
}
type mcpGetFilterValuesInput struct {
	AppID   string `json:"app_id" jsonschema:"UUID of the app to query"`
	Entity  string `json:"entity" jsonschema:"The entity the filter is written against: spans, bug_reports, sessions, errors, error_group_events, journeys, network, app_health, memory, devices, funnels, builds or profiles"`
	KeyName string `json:"key_name" jsonschema:"Name of the filter key to list values for, as get_filter_keys returns it"`
	Search  string `json:"search,omitempty" jsonschema:"Return only values containing this text"`
	Limit   int    `json:"limit,omitempty" jsonschema:"Maximum number of values to return (default: 50, max: 200)"`
}
type mcpGetMetricsInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
}
type mcpGetAppHealthOverTimeInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Timezone   string `json:"timezone" jsonschema:"Timezone for time bucketing (e.g. America/New_York)"`
}
type mcpGetErrorsInput struct {
	AppID        string `json:"app_id" jsonschema:"UUID of the app to query"`
	From         string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To           string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr   string `json:"filter_expr,omitempty"`
	Limit        int    `json:"limit,omitempty" jsonschema:"Maximum number of groups to return (default: 10, max: 30)"`
	Offset       int    `json:"offset,omitempty" jsonschema:"Number of groups to skip for pagination (default: 0)"`
	IncludeTrend bool   `json:"include_trend,omitempty" jsonschema:"Add each group's instances per time bucket (default: false). Use it to compare how several groups change over time, such as spotting new or rising errors. The bucket size follows the time range: hourly up to 48 hours, daily up to 180 days and monthly beyond that, so a group can carry up to 181 points. Set limit to 5 or fewer with it, and use get_error_over_time to look at one group's trend"`
}
type mcpGetErrorInput struct {
	AppID        string `json:"app_id" jsonschema:"UUID of the app to query"`
	From         string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To           string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr   string `json:"filter_expr,omitempty"`
	ErrorGroupID string `json:"error_group_id" jsonschema:"Fingerprint/ID of the error group"`
	Limit        int    `json:"limit,omitempty" jsonschema:"Maximum number of events to return (default: 1, max: 5)"`
	Offset       int    `json:"offset,omitempty" jsonschema:"Number of events to skip for pagination (default: 0)"`
}
type mcpGetErrorsOverTimeInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Timezone   string `json:"timezone" jsonschema:"Timezone for time bucketing (e.g. America/New_York)"`
}
type mcpGetErrorOverTimeInput struct {
	AppID        string `json:"app_id" jsonschema:"UUID of the app to query"`
	From         string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To           string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr   string `json:"filter_expr,omitempty"`
	ErrorGroupID string `json:"error_group_id" jsonschema:"Fingerprint/ID of the error group"`
	Timezone     string `json:"timezone" jsonschema:"Timezone for time bucketing (e.g. America/New_York)"`
}
type mcpGetErrorDistributionInput struct {
	AppID        string `json:"app_id" jsonschema:"UUID of the app to query"`
	From         string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To           string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr   string `json:"filter_expr,omitempty"`
	ErrorGroupID string `json:"error_group_id" jsonschema:"Fingerprint/ID of the error group"`
	Attribute    string `json:"attribute,omitempty" jsonschema:"Attribute to list up to 25 values of: app_version, os_version, country, network_type, locale or device (default: the 5 most frequent values of every attribute)"`
}
type mcpGetSessionsInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum number of sessions to return (default: 10)"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Number of sessions to skip for pagination (default: 0)"`
}
type mcpGetSessionsOverTimeInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Timezone   string `json:"timezone" jsonschema:"Timezone for time bucketing (e.g. America/New_York)"`
}
type mcpGetSessionInput struct {
	AppID     string `json:"app_id" jsonschema:"UUID of the app"`
	SessionID string `json:"session_id" jsonschema:"UUID of the session"`
}
type mcpGetMemoryUsageOverTimeInput struct {
	AppID         string `json:"app_id" jsonschema:"UUID of the app to query"`
	From          string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To            string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr    string `json:"filter_expr,omitempty"`
	Timezone      string `json:"timezone" jsonschema:"Timezone for time bucketing (e.g. America/New_York)"`
	PlotTimeGroup string `json:"plot_time_group,omitempty" jsonschema:"Time bucket: minutes, hours, days or months (default: days)"`
}
type mcpGetMemoryUsageByDeviceTierInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
}
type mcpGetHighMemorySessionsInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum sessions to return (default: 10, max: 30)"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Number of sessions to skip for pagination (default: 0)"`
}
type mcpGetDeviceSessionsOverTimeInput struct {
	AppID         string `json:"app_id" jsonschema:"UUID of the app to query"`
	From          string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To            string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr    string `json:"filter_expr,omitempty"`
	Timezone      string `json:"timezone" jsonschema:"Timezone for time bucketing (e.g. America/New_York)"`
	PlotTimeGroup string `json:"plot_time_group,omitempty" jsonschema:"Time bucket: minutes, hours, days or months (default: days)"`
}
type mcpGetDevicesBySessionsInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Order      string `json:"order,omitempty" jsonschema:"desc lists the device with the highest value first; asc lists the device with the lowest value first (default: desc)"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum number of devices to return (default: 10, max: 30)"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Number of devices to skip when paginating (default: 0)"`
}
type mcpGetDevicesByErrorsInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Order      string `json:"order,omitempty" jsonschema:"desc lists the device with the highest value first; asc lists the device with the lowest value first (default: desc)"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum number of devices to return (default: 10, max: 30)"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Number of devices to skip when paginating (default: 0)"`
}
type mcpGetDevicesByLaunchTimeInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	LaunchType string `json:"launch_type,omitempty" jsonschema:"Launch type: cold_launch, warm_launch, or hot_launch (default: cold_launch)"`
	Percentile string `json:"percentile,omitempty" jsonschema:"Percentile to rank by: p50, p90, or p95 (default: p95). Each device has all three percentiles"`
	Order      string `json:"order,omitempty" jsonschema:"desc lists the device with the highest value first; asc lists the device with the lowest value first (default: desc)"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum number of devices to return (default: 10, max: 30)"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Number of devices to skip when paginating (default: 0)"`
}
type mcpGetDevicesBySpanDurationInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	SpanName   string `json:"span_name" jsonschema:"Name of the root or child span to query"`
	Percentile string `json:"percentile,omitempty" jsonschema:"Percentile to rank by: p50, p90, or p95 (default: p95). Each device has all three percentiles"`
	Order      string `json:"order,omitempty" jsonschema:"desc lists the device with the highest value first; asc lists the device with the lowest value first (default: desc)"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum number of devices to return (default: 10, max: 30)"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Number of devices to skip when paginating (default: 0)"`
}
type mcpGetDevicesByMemoryUsageInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Percentile string `json:"percentile,omitempty" jsonschema:"Percentile to rank by: p50, p90, or p95 (default: p95). Each device has all three percentiles"`
	Order      string `json:"order,omitempty" jsonschema:"desc lists the device with the highest value first; asc lists the device with the lowest value first (default: desc)"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum number of devices to return (default: 10, max: 30)"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Number of devices to skip when paginating (default: 0)"`
}
type mcpGetBugReportsInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum number of bug reports to return (default: 10)"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Number of bug reports to skip for pagination (default: 0)"`
}
type mcpGetBugReportsOverTimeInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Timezone   string `json:"timezone" jsonschema:"Timezone for time bucketing (e.g. America/New_York)"`
}
type mcpGetBugReportInput struct {
	AppID       string `json:"app_id" jsonschema:"UUID of the app"`
	BugReportID string `json:"bug_report_id" jsonschema:"ID of the bug report"`
}
type mcpGetSpanNamesInput struct {
	AppID    string `json:"app_id" jsonschema:"UUID of the app"`
	SpanType string `json:"span_type,omitempty" jsonschema:"Span names to return: all, or root for root span names only (default: all)"`
}
type mcpGetSpanInstancesInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	SpanName   string `json:"span_name" jsonschema:"Name of the root or child span to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum number of spans to return (default: 10)"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Number of spans to skip for pagination (default: 0)"`
}
type mcpGetSpanMetricsOverTimeInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	SpanName   string `json:"span_name" jsonschema:"Name of the root or child span to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Timezone   string `json:"timezone" jsonschema:"Timezone for time bucketing (e.g. America/New_York)"`
}
type mcpGetTraceInput struct {
	AppID   string `json:"app_id" jsonschema:"UUID of the app"`
	TraceID string `json:"trace_id" jsonschema:"ID of the trace"`
}
type mcpGetAlertsInput struct {
	AppID  string `json:"app_id" jsonschema:"UUID of the app to query"`
	From   string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To     string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Maximum number of alerts to return (default: 10)"`
	Offset int    `json:"offset,omitempty" jsonschema:"Number of alerts to skip for pagination (default: 0)"`
}
type mcpGetJourneyInput struct {
	AppID      string   `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string   `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string   `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string   `json:"filter_expr,omitempty"`
	NodeIDs    []string `json:"node_ids,omitempty" jsonschema:"Ids of the screens and custom events the graph has, from get_journey_nodes (default: the ones with the most users)"`
	MaxLinks   int      `json:"max_links,omitempty" jsonschema:"Number of links to return, the ones with the most users, from 1 to 5000 (default: 200)"`
}
type mcpGetJourneyNodesInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
}
type mcpGetJourneyPathUsersInput struct {
	AppID         string   `json:"app_id" jsonschema:"UUID of the app to query"`
	Path          []string `json:"path" jsonschema:"Two or more node ids, in the order sessions went through them"`
	From          string   `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To            string   `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr    string   `json:"filter_expr,omitempty"`
	SamplePercent float64  `json:"sample_percent,omitempty" jsonschema:"The sample_percent of get_journey for the same range and filter_expr, so that the result covers the same users as the graph (default: a sample of its own)"`
}
type mcpGetJourneyErrorsInput struct {
	AppID         string   `json:"app_id" jsonschema:"UUID of the app to query"`
	NodeID        string   `json:"node_id,omitempty" jsonschema:"Id of the node to look at; give this or path"`
	Path          []string `json:"path,omitempty" jsonschema:"Two or more node ids, in the order sessions went through them; give this or node_id"`
	From          string   `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To            string   `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr    string   `json:"filter_expr,omitempty"`
	SamplePercent float64  `json:"sample_percent,omitempty" jsonschema:"The sample_percent of get_journey for the same range and filter_expr, so that the result covers the same users as the graph (default: a sample of its own)"`
	Limit         int      `json:"limit,omitempty" jsonschema:"Maximum number of error groups to return (default: 10, max: 30)"`
	Offset        int      `json:"offset,omitempty" jsonschema:"Number of error groups to skip for pagination (default: 0)"`
}
type mcpGetJourneyTracesInput struct {
	AppID         string   `json:"app_id" jsonschema:"UUID of the app to query"`
	NodeID        string   `json:"node_id,omitempty" jsonschema:"Id of the node to look at; give this or path"`
	Path          []string `json:"path,omitempty" jsonschema:"Two or more node ids, in the order sessions went through them; give this or node_id"`
	Quantile      string   `json:"quantile,omitempty" jsonschema:"Quantile of the durations: p50, p90, p95 or p99 (default: p50)"`
	From          string   `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To            string   `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr    string   `json:"filter_expr,omitempty"`
	SamplePercent float64  `json:"sample_percent,omitempty" jsonschema:"The sample_percent of get_journey for the same range and filter_expr, so that the result covers the same users as the graph (default: a sample of its own)"`
	Limit         int      `json:"limit,omitempty" jsonschema:"Maximum number of span names to return (default: 10, max: 30)"`
	Offset        int      `json:"offset,omitempty" jsonschema:"Number of span names to skip for pagination (default: 0)"`
}
type mcpGetJourneyNetworkInput struct {
	AppID         string   `json:"app_id" jsonschema:"UUID of the app to query"`
	NodeID        string   `json:"node_id,omitempty" jsonschema:"Id of the node to look at; give this or path"`
	Path          []string `json:"path,omitempty" jsonschema:"Two or more node ids, in the order sessions went through them; give this or node_id"`
	Quantile      string   `json:"quantile,omitempty" jsonschema:"Quantile of the latencies: p50, p90, p95 or p99 (default: p50)"`
	From          string   `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To            string   `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr    string   `json:"filter_expr,omitempty"`
	SamplePercent float64  `json:"sample_percent,omitempty" jsonschema:"The sample_percent of get_journey for the same range and filter_expr, so that the result covers the same users as the graph (default: a sample of its own)"`
	Limit         int      `json:"limit,omitempty" jsonschema:"Maximum number of URL patterns to return (default: 10, max: 30)"`
	Offset        int      `json:"offset,omitempty" jsonschema:"Number of URL patterns to skip for pagination (default: 0)"`
}
type mcpGetJourneySessionsInput struct {
	AppID         string   `json:"app_id" jsonschema:"UUID of the app to query"`
	NodeID        string   `json:"node_id,omitempty" jsonschema:"Id of the node to look at; give this or path"`
	Path          []string `json:"path,omitempty" jsonschema:"Two or more node ids, in the order sessions went through them; give this or node_id"`
	From          string   `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To            string   `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr    string   `json:"filter_expr,omitempty"`
	SamplePercent float64  `json:"sample_percent,omitempty" jsonschema:"The sample_percent of get_journey for the same range and filter_expr, so that the result covers the same users as the graph (default: a sample of its own)"`
	Limit         int      `json:"limit,omitempty" jsonschema:"Maximum number of sessions to return (default: 10, max: 30)"`
	Offset        int      `json:"offset,omitempty" jsonschema:"Number of sessions to skip for pagination (default: 0)"`
}
type mcpGetErrorCommonPathInput struct {
	AppID        string `json:"app_id" jsonschema:"UUID of the app to query"`
	ErrorGroupID string `json:"error_group_id" jsonschema:"Fingerprint/ID of the error group"`
}
type mcpGetBuildsInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of the upload time range (RFC3339; defaults to 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of the upload time range (RFC3339; defaults to now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum number of builds to return (defaults to 10; maximum 30)"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Number of builds to skip for pagination (defaults to 0)"`
}
type mcpGetProfilesInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of the capture time range (RFC3339; defaults to 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of the capture time range (RFC3339; defaults to now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum number of profiles to return (defaults to 10; maximum 30)"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Number of profiles to skip for pagination (defaults to 0)"`
}
type mcpGetProfileDownloadURLInput struct {
	AppID     string `json:"app_id" jsonschema:"UUID of the app"`
	ProfileID string `json:"profile_id" jsonschema:"ID of the profile returned by get_profiles"`
	Timestamp string `json:"timestamp" jsonschema:"Timestamp of the profile returned by get_profiles in RFC3339 format"`
}
type mcpUpdateBugReportStatusInput struct {
	AppID       string `json:"app_id" jsonschema:"UUID of the app"`
	BugReportID string `json:"bug_report_id" jsonschema:"ID of the bug report"`
	Status      *int   `json:"status" jsonschema:"New status: 0 (open) or 1 (closed)"`
}

// Network tool input structs.
type mcpGetNetworkTrendsInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum number of endpoints to return per category (1-50, default 10)"`
}
type mcpGetAppHttpStatusCodesOverTimeInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Domain     string `json:"domain,omitempty" jsonschema:"Restrict to an exact domain or * wildcard pattern (e.g. api.example.com or *.example.com)"`
	Path       string `json:"path,omitempty" jsonschema:"Restrict to an exact, * or ** path pattern across all domains when domain is omitted (e.g. /v1/users or /v1/*)"`
	Timezone   string `json:"timezone" jsonschema:"Timezone for time bucketing (e.g. America/New_York)"`
}
type mcpGetNetworkLatencyOverTimeInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Domain     string `json:"domain,omitempty" jsonschema:"Restrict to an exact domain or * wildcard pattern (e.g. api.example.com or *.example.com)"`
	Path       string `json:"path,omitempty" jsonschema:"Restrict to an exact, * or ** path pattern across all domains when domain is omitted (e.g. /v1/users or /v1/*)"`
	Timezone   string `json:"timezone" jsonschema:"Timezone for time bucketing (e.g. America/New_York)"`
}
type mcpGetHttpEndpointStatusCodesOverTimeInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Domain     string `json:"domain,omitempty" jsonschema:"Restrict to a domain (e.g. api.example.com)"`
	Path       string `json:"path,omitempty" jsonschema:"Restrict to a path across all domains when domain is omitted (e.g. /v1/users)"`
	Timezone   string `json:"timezone" jsonschema:"Timezone for time bucketing (e.g. America/New_York)"`
}
type mcpGetNetworkTimelineInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
	Domain     string `json:"domain,omitempty" jsonschema:"Restrict to an exact domain or * wildcard pattern (e.g. api.example.com or *.example.com)"`
	Path       string `json:"path,omitempty" jsonschema:"Restrict to an exact, * or ** path pattern across all domains when domain is omitted (e.g. /v1/users or /v1/*)"`
}

// Funnel tool input structs.
type mcpGetFunnelsInput struct {
	AppID  string `json:"app_id" jsonschema:"UUID of the app to query"`
	Search string `json:"search,omitempty" jsonschema:"Return only funnels whose name contains this text"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Maximum number of funnels to return (default: 10, max: 30)"`
	Offset int    `json:"offset,omitempty" jsonschema:"Number of funnels to skip for pagination (default: 0)"`
}
type mcpGetPinnedFunnelsInput struct {
	AppID string `json:"app_id" jsonschema:"UUID of the app to query"`
}
type mcpGetFunnelInput struct {
	AppID    string `json:"app_id" jsonschema:"UUID of the app"`
	FunnelID string `json:"funnel_id" jsonschema:"UUID of the funnel"`
}
type mcpGetFunnelEventNamesInput struct {
	AppID  string `json:"app_id" jsonschema:"UUID of the app to query"`
	Search string `json:"search,omitempty" jsonschema:"Return only event names containing this text"`
}
type mcpGetFunnelConversionInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	FunnelID   string `json:"funnel_id" jsonschema:"UUID of the funnel"`
	From       string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr string `json:"filter_expr,omitempty"`
}
type mcpGetFunnelTrendInput struct {
	AppID         string `json:"app_id" jsonschema:"UUID of the app to query"`
	FunnelID      string `json:"funnel_id" jsonschema:"UUID of the funnel"`
	Period        string `json:"period" jsonschema:"Length of each point: day, week or month"`
	Timezone      string `json:"timezone" jsonschema:"Timezone the periods start in (e.g. America/New_York)"`
	FilterExpr    string `json:"filter_expr,omitempty"`
	IncludeBuilds bool   `json:"include_builds,omitempty" jsonschema:"Add the builds and patches first uploaded during the trend (default: false)"`
}
type mcpGetFunnelCadenceInput struct {
	AppID      string `json:"app_id" jsonschema:"UUID of the app to query"`
	FunnelID   string `json:"funnel_id" jsonschema:"UUID of the funnel"`
	Weeks      int    `json:"weeks" jsonschema:"Number of weeks to count, from 1 to 12"`
	Timezone   string `json:"timezone" jsonschema:"Timezone of the weekdays and hours (e.g. America/New_York)"`
	FilterExpr string `json:"filter_expr,omitempty"`
}
type mcpGetFunnelStepErrorsInput struct {
	AppID         string  `json:"app_id" jsonschema:"UUID of the app to query"`
	FunnelID      string  `json:"funnel_id" jsonschema:"UUID of the funnel"`
	Step          *int    `json:"step,omitempty" jsonschema:"Index of the later of the two steps, the one users try to reach, counting the first step as 0: for a funnel with steps A, B and C, 1 looks at users getting from A to B, and 2 at users getting from B to C. From 1 to the number of steps minus 1 (default: the whole funnel)"`
	From          string  `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To            string  `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr    string  `json:"filter_expr,omitempty"`
	SamplePercent float64 `json:"sample_percent,omitempty" jsonschema:"The sample_percent of get_funnel_conversion for the same range and filter_expr, so that the result covers the same users as the conversion (default: a sample of its own)"`
	Limit         int     `json:"limit,omitempty" jsonschema:"Maximum number of error groups to return (default: 10, max: 30)"`
	Offset        int     `json:"offset,omitempty" jsonschema:"Number of error groups to skip for pagination (default: 0)"`
}
type mcpGetFunnelStepTracesInput struct {
	AppID         string  `json:"app_id" jsonschema:"UUID of the app to query"`
	FunnelID      string  `json:"funnel_id" jsonschema:"UUID of the funnel"`
	Step          *int    `json:"step,omitempty" jsonschema:"Index of the later of the two steps, the one users try to reach, counting the first step as 0: for a funnel with steps A, B and C, 1 looks at users getting from A to B, and 2 at users getting from B to C. From 1 to the number of steps minus 1 (default: the whole funnel)"`
	Quantile      string  `json:"quantile,omitempty" jsonschema:"Quantile of the durations: p50, p90, p95 or p99 (default: p50)"`
	From          string  `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To            string  `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr    string  `json:"filter_expr,omitempty"`
	SamplePercent float64 `json:"sample_percent,omitempty" jsonschema:"The sample_percent of get_funnel_conversion for the same range and filter_expr, so that the result covers the same users as the conversion (default: a sample of its own)"`
	Limit         int     `json:"limit,omitempty" jsonschema:"Maximum number of span names to return (default: 10, max: 30)"`
	Offset        int     `json:"offset,omitempty" jsonschema:"Number of span names to skip for pagination (default: 0)"`
}
type mcpGetFunnelStepNetworkInput struct {
	AppID         string  `json:"app_id" jsonschema:"UUID of the app to query"`
	FunnelID      string  `json:"funnel_id" jsonschema:"UUID of the funnel"`
	Step          *int    `json:"step,omitempty" jsonschema:"Index of the later of the two steps, the one users try to reach, counting the first step as 0: for a funnel with steps A, B and C, 1 looks at users getting from A to B, and 2 at users getting from B to C. From 1 to the number of steps minus 1 (default: the whole funnel)"`
	Quantile      string  `json:"quantile,omitempty" jsonschema:"Quantile of the latencies: p50, p90, p95 or p99 (default: p50)"`
	From          string  `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To            string  `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr    string  `json:"filter_expr,omitempty"`
	SamplePercent float64 `json:"sample_percent,omitempty" jsonschema:"The sample_percent of get_funnel_conversion for the same range and filter_expr, so that the result covers the same users as the conversion (default: a sample of its own)"`
	Limit         int     `json:"limit,omitempty" jsonschema:"Maximum number of URL patterns to return (default: 10, max: 30)"`
	Offset        int     `json:"offset,omitempty" jsonschema:"Number of URL patterns to skip for pagination (default: 0)"`
}
type mcpGetFunnelStepSessionsInput struct {
	AppID         string  `json:"app_id" jsonschema:"UUID of the app to query"`
	FunnelID      string  `json:"funnel_id" jsonschema:"UUID of the funnel"`
	Step          *int    `json:"step,omitempty" jsonschema:"Index of the later of the two steps, the one users try to reach, counting the first step as 0: for a funnel with steps A, B and C, 1 looks at users getting from A to B, and 2 at users getting from B to C. From 1 to the number of steps minus 1 (default: the whole funnel)"`
	Outcome       string  `json:"outcome" jsonschema:"Whose sessions to list: dropped or converted"`
	From          string  `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To            string  `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	FilterExpr    string  `json:"filter_expr,omitempty"`
	SamplePercent float64 `json:"sample_percent,omitempty" jsonschema:"The sample_percent of get_funnel_conversion for the same range and filter_expr, so that the result covers the same users as the conversion (default: a sample of its own)"`
	Limit         int     `json:"limit,omitempty" jsonschema:"Maximum number of sessions to return (default: 10, max: 30)"`
	Offset        int     `json:"offset,omitempty" jsonschema:"Number of sessions to skip for pagination (default: 0)"`
}
type mcpCreateFunnelInput struct {
	AppID                   string   `json:"app_id" jsonschema:"UUID of the app"`
	Name                    string   `json:"name" jsonschema:"Name of the funnel"`
	Steps                   []string `json:"steps" jsonschema:"Custom event names of the steps, in order"`
	ConversionWindowSeconds int      `json:"conversion_window_seconds" jsonschema:"Conversion window in seconds, a whole number of minutes from 60 to 2592000"`
}
type mcpUpdateFunnelInput struct {
	AppID                   string   `json:"app_id" jsonschema:"UUID of the app"`
	FunnelID                string   `json:"funnel_id" jsonschema:"UUID of the funnel"`
	Name                    *string  `json:"name,omitempty" jsonschema:"New name of the funnel"`
	Steps                   []string `json:"steps,omitempty" jsonschema:"New custom event names of the steps, in order, replacing every current step"`
	ConversionWindowSeconds *int     `json:"conversion_window_seconds,omitempty" jsonschema:"New conversion window in seconds, a whole number of minutes from 60 to 2592000"`
}
type mcpDeleteFunnelInput struct {
	AppID    string `json:"app_id" jsonschema:"UUID of the app"`
	FunnelID string `json:"funnel_id" jsonschema:"UUID of the funnel"`
}
type mcpSetFunnelPinnedInput struct {
	AppID    string `json:"app_id" jsonschema:"UUID of the app"`
	FunnelID string `json:"funnel_id" jsonschema:"UUID of the funnel"`
	Pinned   *bool  `json:"pinned" jsonschema:"true to pin the funnel, false to unpin it"`
}
type mcpReorderPinnedFunnelsInput struct {
	AppID     string   `json:"app_id" jsonschema:"UUID of the app"`
	FunnelIDs []string `json:"funnel_ids" jsonschema:"UUIDs of every pinned funnel of the app, in the new order"`
}

// Dashboard tool input structs.
type mcpGetDashboardsInput struct {
	AppID  string `json:"app_id" jsonschema:"UUID of the app to query"`
	Search string `json:"search,omitempty" jsonschema:"Return only dashboards whose name contains this text"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Maximum number of dashboards to return (default: 10, max: 30)"`
	Offset int    `json:"offset,omitempty" jsonschema:"Number of dashboards to skip for pagination (default: 0)"`
}
type mcpGetPinnedDashboardsInput struct {
	AppID string `json:"app_id" jsonschema:"UUID of the app to query"`
}
type mcpGetDashboardInput struct {
	AppID       string `json:"app_id" jsonschema:"UUID of the app"`
	DashboardID string `json:"dashboard_id" jsonschema:"UUID of the dashboard"`
}
type mcpGetDashboardCollectionsInput struct {
	AppID string `json:"app_id" jsonschema:"UUID of the app to query"`
}
type mcpGetDashboardFieldsInput struct {
	AppID       string   `json:"app_id" jsonschema:"UUID of the app to query"`
	Collections []string `json:"collections" jsonschema:"Names of the collections of the tile's calculations"`
	Names       []string `json:"names,omitempty" jsonschema:"Field names to include even when they are not in the list of custom fields"`
	Search      string   `json:"search,omitempty" jsonschema:"Return only custom fields whose name contains this text"`
}
type mcpGetDashboardFieldValuesInput struct {
	AppID       string   `json:"app_id" jsonschema:"UUID of the app to query"`
	Collections []string `json:"collections" jsonschema:"Names of the collections of the tile's calculations"`
	Field       string   `json:"field" jsonschema:"Name of the field"`
	Search      string   `json:"search,omitempty" jsonschema:"Return only values containing this text"`
	Limit       int      `json:"limit,omitempty" jsonschema:"Maximum number of values to return (default: 50, max: 200)"`
}
type mcpGetDashboardTileDataInput struct {
	AppID       string `json:"app_id" jsonschema:"UUID of the app to query"`
	DashboardID string `json:"dashboard_id" jsonschema:"UUID of the dashboard"`
	TileID      string `json:"tile_id" jsonschema:"UUID of the tile"`
	From        string `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To          string `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	Timezone    string `json:"timezone" jsonschema:"Timezone the time buckets start in (e.g. America/New_York)"`
	FilterExpr  string `json:"filter_expr,omitempty"`
}
type mcpPreviewDashboardQueryInput struct {
	AppID      string         `json:"app_id" jsonschema:"UUID of the app to query"`
	Spec       map[string]any `json:"spec" jsonschema:"The tile spec to run"`
	From       string         `json:"from,omitempty" jsonschema:"Start of time range (RFC3339, default: 7 days ago)"`
	To         string         `json:"to,omitempty" jsonschema:"End of time range (RFC3339, default: now)"`
	Timezone   string         `json:"timezone" jsonschema:"Timezone the time buckets start in (e.g. America/New_York)"`
	FilterExpr string         `json:"filter_expr,omitempty"`
}
type mcpCreateDashboardInput struct {
	AppID       string `json:"app_id" jsonschema:"UUID of the app"`
	Name        string `json:"name" jsonschema:"Name of the dashboard"`
	Description string `json:"description,omitempty" jsonschema:"Description of the dashboard"`
}
type mcpUpdateDashboardInput struct {
	AppID       string  `json:"app_id" jsonschema:"UUID of the app"`
	DashboardID string  `json:"dashboard_id" jsonschema:"UUID of the dashboard"`
	Name        *string `json:"name,omitempty" jsonschema:"New name of the dashboard"`
	Description *string `json:"description,omitempty" jsonschema:"New description of the dashboard"`
}
type mcpDeleteDashboardInput struct {
	AppID       string `json:"app_id" jsonschema:"UUID of the app"`
	DashboardID string `json:"dashboard_id" jsonschema:"UUID of the dashboard"`
}
type mcpSetDashboardPinnedInput struct {
	AppID       string `json:"app_id" jsonschema:"UUID of the app"`
	DashboardID string `json:"dashboard_id" jsonschema:"UUID of the dashboard"`
	Pinned      *bool  `json:"pinned" jsonschema:"true to pin the dashboard, false to unpin it"`
}
type mcpReorderPinnedDashboardsInput struct {
	AppID        string   `json:"app_id" jsonschema:"UUID of the app"`
	DashboardIDs []string `json:"dashboard_ids" jsonschema:"UUIDs of every pinned dashboard of the app, in the new order"`
}
type mcpDashboardTileLayout struct {
	X int `json:"x" jsonschema:"Column of the tile's left edge, from 0 to 11"`
	Y int `json:"y" jsonschema:"Row of the tile's top edge, starting at 0; y plus h must be at most 200"`
	W int `json:"w" jsonschema:"Width of the tile in columns, from 4 to 12"`
	H int `json:"h" jsonschema:"Height of the tile in rows, from 3 to 20"`
}
type mcpCreateDashboardTileInput struct {
	AppID       string                  `json:"app_id" jsonschema:"UUID of the app"`
	DashboardID string                  `json:"dashboard_id" jsonschema:"UUID of the dashboard"`
	Name        string                  `json:"name" jsonschema:"Name of the tile"`
	Description string                  `json:"description,omitempty" jsonschema:"Description of the tile"`
	Spec        map[string]any          `json:"spec" jsonschema:"The tile spec"`
	Layout      *mcpDashboardTileLayout `json:"layout,omitempty" jsonschema:"Position and size of the tile (default: below the lowest tile, 6 columns wide and 4 rows high)"`
}
type mcpUpdateDashboardTileInput struct {
	AppID       string         `json:"app_id" jsonschema:"UUID of the app"`
	DashboardID string         `json:"dashboard_id" jsonschema:"UUID of the dashboard"`
	TileID      string         `json:"tile_id" jsonschema:"UUID of the tile"`
	Name        *string        `json:"name,omitempty" jsonschema:"New name of the tile"`
	Description *string        `json:"description,omitempty" jsonschema:"New description of the tile"`
	Spec        map[string]any `json:"spec,omitempty" jsonschema:"New tile spec, replacing the current one"`
}
type mcpDeleteDashboardTileInput struct {
	AppID       string `json:"app_id" jsonschema:"UUID of the app"`
	DashboardID string `json:"dashboard_id" jsonschema:"UUID of the dashboard"`
	TileID      string `json:"tile_id" jsonschema:"UUID of the tile"`
}
type mcpDashboardTilePosition struct {
	TileID string `json:"tile_id" jsonschema:"UUID of the tile"`
	mcpDashboardTileLayout
}
type mcpSetDashboardLayoutInput struct {
	AppID       string                     `json:"app_id" jsonschema:"UUID of the app"`
	DashboardID string                     `json:"dashboard_id" jsonschema:"UUID of the dashboard"`
	Tiles       []mcpDashboardTilePosition `json:"tiles" jsonschema:"Position and size of every tile of the dashboard"`
}

// --------------------------------------------------------------------------
// Tool helpers
// --------------------------------------------------------------------------

func mcpTextResult(text string) *mcpsdk.CallToolResult {
	return &mcpsdk.CallToolResult{
		Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: text}},
	}
}

// mcpJSONResult keeps URLs readable in text sent to the model.
func mcpJSONResult(v any) *mcpsdk.CallToolResult {
	data, _ := codec.MarshalJSONUnescaped(v)
	return mcpTextResult(string(data))
}

// mcpListLimit caps the number of rows a list tool returns, keeping each
// result small enough for the model to read.
func mcpListLimit(limit int) int {
	if limit <= 0 {
		return 10
	}
	return min(limit, 30)
}

func mcpParseID(raw, name string) (uuid.UUID, error) {
	if raw == "" {
		return uuid.UUID{}, fmt.Errorf("%s is required", name)
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("%s is not a valid UUID", name)
	}
	return id, nil
}

// mcpResolveWriteAccess checks whether the caller can change data covered by
// the scope. Every member of an app's team can read its funnels and dashboards,
// but only some roles can change them. things is the term used in the error
// message for the data covered by the scope.
func (c *Config) mcpResolveWriteAccess(ctx context.Context, rawAppID string, scope measure.Scope, things string) (appID, teamID uuid.UUID, err error) {
	appID, teamID, err = c.mcpResolveAppAccess(ctx, rawAppID)
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, err
	}
	userID, _ := UserIDFromContext(ctx)
	allowed, err := measure.PerformAuthz(c.Deps.PgPool, userID, teamID.String(), scope)
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, fmt.Errorf("failed to perform authorization: %v", err)
	}
	if !allowed {
		return uuid.UUID{}, uuid.UUID{}, fmt.Errorf("you are not authorized to change %s; ask a team admin for access", things)
	}
	return appID, teamID, nil
}

// mcpResolveAppAccess validates app_id, checks user access, and returns appID + teamID.
func (c *Config) mcpResolveAppAccess(ctx context.Context, rawAppID string) (uuid.UUID, uuid.UUID, error) {
	deps := c.Deps
	userID, ok := UserIDFromContext(ctx)
	if !ok {
		return uuid.UUID{}, uuid.UUID{}, fmt.Errorf("unauthorized: no user in context")
	}

	if rawAppID == "" {
		return uuid.UUID{}, uuid.UUID{}, fmt.Errorf("app_id is required")
	}

	appID, err := uuid.Parse(rawAppID)
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, fmt.Errorf("app_id is not a valid UUID")
	}

	pgPool := deps.PgPool
	stmt := sqlf.PostgreSQL.
		Select("count(*)").
		From("apps a").
		Join("team_membership tm", "a.team_id = tm.team_id").
		Where("a.id = ?", appID).
		Where("tm.user_id = ?", userID)
	defer stmt.Close()

	var count int
	err = pgPool.QueryRow(ctx, stmt.String(), stmt.Args()...).Scan(&count)
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, fmt.Errorf("failed to check app access: %w", err)
	}
	if count == 0 {
		return uuid.UUID{}, uuid.UUID{}, fmt.Errorf("app not found or access denied")
	}

	app := &measure.App{ID: &appID}
	team, err := app.GetTeam(ctx, deps.PgPool)
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, fmt.Errorf("failed to get app team: %v", err)
	}
	if team == nil {
		return uuid.UUID{}, uuid.UUID{}, fmt.Errorf("no team exists for app %s", appID)
	}

	// A team-scoped turn may only touch the scoped team's apps, even when
	// the asker belongs to the app's team: the reply is read by the scoped
	// team's channel.
	if scopeTeamID, ok := teamScopeFromContext(ctx); ok && *team.ID != scopeTeamID {
		return uuid.UUID{}, uuid.UUID{}, fmt.Errorf("app not found or access denied")
	}

	return appID, *team.ID, nil
}

// mcpFilter builds the filter.Filter a query tool passes to the
// given entity's queries, parsing the tool's filter_expr input into the
// filter tree. The caller still sets Limit, Offset and Timezone, then runs
// Validate.
func mcpFilter(entity filter.Entity, appID, teamID uuid.UUID, fromStr, toStr, filterExpr string) (*filter.Filter, error) {
	from, to, err := mcpParseTimeRangeStrings(fromStr, toStr)
	if err != nil {
		return nil, err
	}

	flt := &filter.Filter{
		AppID:      appID,
		TeamID:     teamID,
		Entity:     entity,
		From:       from,
		To:         to,
		Limit:      filter.DefaultPaginationLimit,
		FilterExpr: filterExpr,
	}

	if err := flt.BuildExprTree(); err != nil {
		return nil, mcpFilterExprError(err)
	}

	return flt, nil
}

// mcpPrepareFilter runs the request prologue shared by the tools that
// query with a filter.Filter: it resolves the caller's access to the
// app, builds the filter from the tool's time range and filter_expr inputs,
// lets the tool set its pagination and timezone fields through apply, then
// resolves the filter's custom keys and validates it.
func (c *Config) mcpPrepareFilter(ctx context.Context, entity filter.Entity, rawAppID, from, to, filterExpr string, apply func(*filter.Filter)) (appID, teamID uuid.UUID, flt *filter.Filter, err error) {
	appID, teamID, err = c.mcpResolveAppAccess(ctx, rawAppID)
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, nil, err
	}

	flt, err = mcpFilter(entity, appID, teamID, from, to, filterExpr)
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, nil, err
	}

	if apply != nil {
		apply(flt)
	}

	if err := flt.ResolveCustomKeys(ctx, c.Deps.RchPool); err != nil {
		return uuid.UUID{}, uuid.UUID{}, nil, fmt.Errorf("failed to read the filter's custom keys: %v", err)
	}

	if err := flt.Validate(); err != nil {
		return uuid.UUID{}, uuid.UUID{}, nil, mcpFilterExprError(err)
	}

	return appID, teamID, flt, nil
}

// mcpFilterExprError renders a filter_expr parse or validation failure as one
// error whose text names each problem and where in the expression it is, so
// the model can correct the expression and call again. Other errors pass
// through unchanged.
func mcpFilterExprError(err error) error {
	var parseErr *filter.ParseError
	var invalid *dynamicquery.ValidationError
	switch {
	case errors.As(err, &parseErr):
		return fmt.Errorf("filter_expr could not be parsed: %s at position %d", parseErr.Message, parseErr.Position)
	case errors.As(err, &invalid):
		messages := make([]string, len(invalid.Issues))
		for i, issue := range invalid.Issues {
			if issue.Span != nil {
				messages[i] = fmt.Sprintf("%s (characters %d-%d)", issue.Message, issue.Span.Start, issue.Span.End)
			} else {
				messages[i] = issue.Message
			}
		}
		return fmt.Errorf("filter_expr is invalid: %s", strings.Join(messages, "; "))
	}
	return err
}

// mcpParseTimeRangeStrings parses optional RFC3339 from/to strings.
// Defaults: from = 7 days ago, to = now.
func mcpParseTimeRangeStrings(fromStr, toStr string) (from, to time.Time, err error) {
	now := time.Now().UTC()
	from = now.AddDate(0, 0, -7)
	to = now

	if fromStr != "" {
		t, parseErr := time.Parse(time.RFC3339, fromStr)
		if parseErr != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("from is not a valid RFC3339 time: %v", parseErr)
		}
		from = t
	}
	if toStr != "" {
		t, parseErr := time.Parse(time.RFC3339, toStr)
		if parseErr != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("to is not a valid RFC3339 time: %v", parseErr)
		}
		to = t
	}
	return
}

// --------------------------------------------------------------------------
// Tool handlers
// --------------------------------------------------------------------------

func (c *Config) mcpListApps(ctx context.Context, _ mcpListAppsInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	userID, ok := UserIDFromContext(ctx)
	if !ok {
		return nil, nil, fmt.Errorf("unauthorized: no user in context")
	}

	pgPool := deps.PgPool
	// The team fields let a caller spanning several teams tell which apps
	// share one, which ask_question requires of its app_ids.
	type appRow struct {
		ID               string   `json:"id"`
		Name             string   `json:"name"`
		OsNames          []string `json:"os_names"`
		UniqueIdentifier string   `json:"unique_identifier"`
		TeamID           string   `json:"team_id"`
		TeamName         string   `json:"team_name"`
	}
	stmt := sqlf.PostgreSQL.
		Select("a.id, coalesce(a.app_name, ''), a.os_names, coalesce(a.unique_identifier, ''), a.team_id, coalesce(t.name, '')").
		From("apps a").
		Join("teams t", "a.team_id = t.id").
		Join("team_membership tm", "a.team_id = tm.team_id").
		Where("tm.user_id = ?", userID).
		OrderBy("t.name, a.created_at desc")
	defer stmt.Close()
	// A team-scoped turn (Slack) lists only that team's apps; without a
	// scope (MCP) the user sees apps of every team they are a member of.
	if teamID, ok := teamScopeFromContext(ctx); ok {
		stmt.Where("a.team_id = ?", teamID)
	}
	rows, err := pgPool.Query(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to query apps: %v", err)
	}
	defer rows.Close()

	var apps []appRow
	for rows.Next() {
		var row appRow
		if err := rows.Scan(&row.ID, &row.Name, &row.OsNames, &row.UniqueIdentifier, &row.TeamID, &row.TeamName); err != nil {
			return nil, nil, fmt.Errorf("failed to query apps: %w", err)
		}
		apps = append(apps, row)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if apps == nil {
		apps = []appRow{}
	}
	return mcpJSONResult(apps), nil, nil
}

func (c *Config) mcpGetFilterKeys(ctx context.Context, in mcpGetFilterKeysInput) (*mcpsdk.CallToolResult, any, error) {
	entity, err := filter.FindByName(in.Entity)
	if err != nil {
		return nil, nil, err
	}

	appID, teamID, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}

	ctx = filter.WithFilterQuerySettings(ctx, gin.Mode() == gin.ReleaseMode, gin.Mode() == gin.DebugMode, "filter_keys")
	keys, customKeysTruncated, err := entity.ListKeys(ctx, c.Deps.RchPool, teamID, appID, in.Keys, in.Search)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get filter keys: %v", err)
	}

	result := map[string]any{
		"keys":                  keys,
		"key_groups":            filter.ListKeyGroups(keys),
		"custom_keys_truncated": customKeysTruncated,
	}
	return mcpJSONResult(result), nil, nil
}

func (c *Config) mcpGetFilterValues(ctx context.Context, in mcpGetFilterValuesInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	entity, err := filter.FindByName(in.Entity)
	if err != nil {
		return nil, nil, err
	}
	if in.KeyName == "" {
		return nil, nil, fmt.Errorf("key_name is required")
	}

	limit := in.Limit
	if limit <= 0 {
		limit = dynamicquery.DefaultValueLimit
	}
	if limit > dynamicquery.MaxValueLimit {
		return nil, nil, fmt.Errorf("limit cannot be more than %d", dynamicquery.MaxValueLimit)
	}

	appID, teamID, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}

	ctx = filter.WithFilterQuerySettings(ctx, gin.Mode() == gin.ReleaseMode, gin.Mode() == gin.DebugMode, "filter_values")
	key, found, err := entity.FindKey(ctx, deps.RchPool, teamID, appID, in.KeyName)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get filter values: %v", err)
	}
	if !found {
		return nil, nil, fmt.Errorf("entity %q has no key %q", entity.Name, in.KeyName)
	}
	if key.ValueSuggestionMode == dynamicquery.ValueSuggestionModeNone {
		return nil, nil, fmt.Errorf("key %q takes typed values only and has no value list", key.Name)
	}

	valueList, err := entity.SuggestValues(ctx, deps.PgPool, deps.RchPool, teamID, appID, key.Field, dynamicquery.ValueRequest{
		Search: in.Search,
		Limit:  limit,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get filter values: %v", err)
	}

	result := map[string]any{
		"values":    valueList.Values,
		"truncated": valueList.Truncated,
	}
	return mcpJSONResult(result), nil, nil
}

func (c *Config) mcpGetMetrics(ctx context.Context, in mcpGetMetricsInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.AppHealthEntity, in.AppID, in.From, in.To, in.FilterExpr, nil)
	if err != nil {
		return nil, nil, err
	}

	// Which metrics are read depends on the app's OS family and onboarded
	// state, which only the app row carries.
	app := &measure.App{ID: &appID, TeamId: teamID}
	if err := app.Populate(ctx, deps.PgPool); err != nil {
		return nil, nil, err
	}

	adoption, err := app.GetAdoptionMetrics(ctx, deps.RchPool, flt)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch adoption metrics: %w", err)
	}

	crashFree, perceivedCrashFree, anrFree, perceivedANRFree, appHangFree, err := app.GetIssueFreeMetrics(ctx, deps.RchPool, flt)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch issue free metrics: %w", err)
	}

	launch, err := app.GetLaunchMetrics(ctx, deps.RchPool, flt)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch launch metrics: %w", err)
	}

	adoptionResult := map[string]any{"no_data": true}
	if !adoption.NoData {
		adoptionResult = map[string]any{
			"all_versions":     adoption.AllVersions,
			"selected_version": adoption.SelectedVersion,
			"adoption":         adoption.Adoption,
		}
	}
	result := map[string]any{
		"adoption": adoptionResult,
		"crash_free_sessions": metricResult("crash_free_sessions", crashFree.CrashFreeSessions, crashFree.NoData,
			crashFree.UnselectedCrashFreeSessions, crashFree.UnselectedNoData),
		"perceived_crash_free_sessions": metricResult("perceived_crash_free_sessions", perceivedCrashFree.CrashFreeSessions, perceivedCrashFree.NoData,
			perceivedCrashFree.UnselectedCrashFreeSessions, perceivedCrashFree.UnselectedNoData),
		"cold_launch": metricResult("p95", launch.ColdLaunchP95, launch.ColdNoData, launch.UnselectedColdLaunchP95, launch.UnselectedColdNoData),
		"warm_launch": metricResult("p95", launch.WarmLaunchP95, launch.WarmNoData, launch.UnselectedWarmLaunchP95, launch.UnselectedWarmNoData),
		"hot_launch":  metricResult("p95", launch.HotLaunchP95, launch.HotNoData, launch.UnselectedHotLaunchP95, launch.UnselectedHotNoData),
	}
	// Apps that do not run on Android have no ANR metrics.
	if anrFree != nil {
		result["anr_free_sessions"] = metricResult("anr_free_sessions", anrFree.ANRFreeSessions, anrFree.NoData,
			anrFree.UnselectedANRFreeSessions, anrFree.UnselectedNoData)
		result["perceived_anr_free_sessions"] = metricResult("perceived_anr_free_sessions", perceivedANRFree.ANRFreeSessions, perceivedANRFree.NoData,
			perceivedANRFree.UnselectedANRFreeSessions, perceivedANRFree.UnselectedNoData)
	}
	if appHangFree != nil {
		result["app_hang_free_sessions"] = metricResult("app_hang_free_sessions", appHangFree.AppHangFreeSessions, appHangFree.NoData,
			appHangFree.UnselectedAppHangFreeSessions, appHangFree.UnselectedNoData)
	}

	sizes, err := app.GetSizeMetrics(ctx, deps.PgPool, deps.RchPool, flt)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch size metrics: %w", err)
	}
	switch {
	case sizes.NoData:
		result["sizes"] = map[string]any{"no_data": true}
	case sizes.MultipleVersions:
		result["sizes"] = map[string]any{"multiple_versions": true}
	default:
		result["sizes"] = sizes
	}

	return mcpJSONResult(result), nil, nil
}

// metricResult leaves out a value with no data behind it, which is a
// placeholder zero the model would otherwise report as a real value. The
// unselected value is the metric for the app versions the filter leaves out.
func metricResult(name string, value float64, noData bool, unselectedValue float64, unselectedNoData bool) map[string]any {
	if noData {
		return map[string]any{"no_data": true}
	}
	result := map[string]any{name: value}
	if unselectedNoData {
		result["unselected_no_data"] = true
	} else {
		result["unselected_"+name] = unselectedValue
	}
	return result
}

func (c *Config) mcpGetAppHealthOverTime(ctx context.Context, in mcpGetAppHealthOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	if in.Timezone == "" {
		return nil, nil, fmt.Errorf("timezone is required for over time tools")
	}

	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.AppHealthEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		flt.Timezone = in.Timezone
	})
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	sessions, crashes, anrs, appHangs, plotErr := app.GetHealthPlotInstances(ctx, deps.RchPool, flt)
	if plotErr != nil {
		return nil, nil, fmt.Errorf("failed to get app health plot: %v", plotErr)
	}

	build := func(points []measure.HealthInstance) []map[string]any {
		series := make([]map[string]any, 0, len(points))
		for i := range points {
			series = append(series, map[string]any{
				"datetime":  points[i].DateTime,
				"instances": points[i].Instances,
			})
		}
		return series
	}

	result := map[string]any{
		"sessions":  build(sessions),
		"crashes":   build(crashes),
		"anrs":      build(anrs),
		"app_hangs": build(appHangs),
	}

	return mcpJSONResult(result), nil, nil
}

func (c *Config) mcpGetErrors(ctx context.Context, in mcpGetErrorsInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.ErrorsEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		limit := in.Limit
		if limit <= 0 {
			limit = 10
		}
		if limit > 30 {
			limit = 30
		}
		flt.Limit = limit
		flt.Offset = in.Offset
	})
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	groups, _, _, groupErr := app.GetErrorGroupsWithFilter(ctx, deps.RchPool, flt)
	if groupErr != nil {
		return nil, nil, fmt.Errorf("failed to get error groups: %v", groupErr)
	}
	if in.IncludeTrend {
		if err := app.FillErrorGroupTrends(ctx, deps.RchPool, flt, groups); err != nil {
			return nil, nil, fmt.Errorf("failed to get error group trends: %v", err)
		}
	}
	return mcpJSONResult(groups), nil, nil
}

func (c *Config) mcpGetError(ctx context.Context, in mcpGetErrorInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	if in.ErrorGroupID == "" {
		return nil, nil, fmt.Errorf("error_group_id is required")
	}

	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.ErrorGroupEventsEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		limit := in.Limit
		if limit <= 0 {
			limit = 1
		}
		if limit > 5 {
			limit = 5
		}
		flt.Limit = limit
		flt.Offset = in.Offset
	})
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	events, _, _, evErr := app.GetErrorsWithFilter(ctx, deps.RchPool, in.ErrorGroupID, flt)
	if evErr != nil {
		return nil, nil, fmt.Errorf("failed to get error details: %v", evErr)
	}
	return mcpJSONResult(events), nil, nil
}

func (c *Config) mcpGetErrorsOverTime(ctx context.Context, in mcpGetErrorsOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	if in.Timezone == "" {
		return nil, nil, fmt.Errorf("timezone is required for over time tools")
	}

	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.ErrorsEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		flt.Timezone = in.Timezone
	})
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	plotCtx := ambient.WithTeamId(ctx, teamID)
	instances, plotErr := app.GetErrorPlotInstances(plotCtx, deps.RchPool, flt)
	if plotErr != nil {
		return nil, nil, fmt.Errorf("failed to get error overview plot: %v", plotErr)
	}
	return mcpJSONResult(instances), nil, nil
}

func (c *Config) mcpGetErrorOverTime(ctx context.Context, in mcpGetErrorOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	if in.ErrorGroupID == "" {
		return nil, nil, fmt.Errorf("error_group_id is required")
	}
	if in.Timezone == "" {
		return nil, nil, fmt.Errorf("timezone is required for over time tools")
	}

	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.ErrorGroupEventsEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		flt.Timezone = in.Timezone
	})
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	plotCtx := ambient.WithTeamId(ctx, teamID)
	instances, plotErr := app.GetErrorGroupPlotInstances(plotCtx, deps.RchPool, in.ErrorGroupID, flt)
	if plotErr != nil {
		return nil, nil, fmt.Errorf("failed to get error detail plot: %v", plotErr)
	}
	return mcpJSONResult(instances), nil, nil
}

func (c *Config) mcpGetErrorDistribution(ctx context.Context, in mcpGetErrorDistributionInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	if in.ErrorGroupID == "" {
		return nil, nil, fmt.Errorf("error_group_id is required")
	}

	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.ErrorGroupEventsEntity, in.AppID, in.From, in.To, in.FilterExpr, nil)
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	distCtx := ambient.WithTeamId(ctx, teamID)

	if in.Attribute != "" {
		if !measure.IsErrorDistributionAttribute(in.Attribute) {
			return nil, nil, fmt.Errorf("attribute must be one of app_version, os_version, country, network_type, locale or device")
		}
		distribution, distErr := app.GetErrorGroupSingleAttributeDistribution(distCtx, deps.RchPool, in.ErrorGroupID, in.Attribute, flt)
		if distErr != nil {
			return nil, nil, fmt.Errorf("failed to get error distribution: %v", distErr)
		}
		return mcpJSONResult(distribution), nil, nil
	}

	distribution, distErr := app.GetErrorGroupAttributesDistribution(distCtx, deps.RchPool, in.ErrorGroupID, flt)
	if distErr != nil {
		return nil, nil, fmt.Errorf("failed to get error distribution: %v", distErr)
	}
	return mcpJSONResult(distribution), nil, nil
}

func (c *Config) mcpGetSessions(ctx context.Context, in mcpGetSessionsInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.SessionsEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		limit := in.Limit
		if limit <= 0 {
			limit = 10
		}
		if limit > 30 {
			limit = 30
		}
		flt.Limit = limit
		flt.Offset = in.Offset
	})
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	sessCtx := ambient.WithTeamId(ctx, teamID)
	sessions, _, _, sessErr := app.GetSessionsWithFilter(sessCtx, deps.RchPool, flt)
	if sessErr != nil {
		return nil, nil, fmt.Errorf("failed to get session timelines: %v", sessErr)
	}
	return mcpJSONResult(sessions), nil, nil
}

func (c *Config) mcpGetSessionsOverTime(ctx context.Context, in mcpGetSessionsOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	if in.Timezone == "" {
		return nil, nil, fmt.Errorf("timezone is required for over time tools")
	}

	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.SessionsEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		flt.Timezone = in.Timezone
	})
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	plotCtx := ambient.WithTeamId(ctx, teamID)
	instances, plotErr := app.GetSessionsInstancesPlot(plotCtx, deps.RchPool, flt)
	if plotErr != nil {
		return nil, nil, fmt.Errorf("failed to get session timelines plot: %v", plotErr)
	}
	return mcpJSONResult(instances), nil, nil
}

func (c *Config) mcpGetSession(ctx context.Context, in mcpGetSessionInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	if in.SessionID == "" {
		return nil, nil, fmt.Errorf("session_id is required")
	}

	appID, teamID, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}

	sessionUUID, parseErr := uuid.Parse(in.SessionID)
	if parseErr != nil {
		return nil, nil, fmt.Errorf("session_id is not a valid UUID")
	}
	app := &measure.App{ID: &appID, TeamId: teamID}
	session, sessErr := app.GetSessionEvents(ctx, deps.RchPool, sessionUUID)
	if sessErr != nil {
		return nil, nil, fmt.Errorf("failed to get session details: %v", sessErr)
	}
	return mcpJSONResult(session), nil, nil
}

func (c *Config) mcpGetMemoryUsageOverTime(ctx context.Context, in mcpGetMemoryUsageOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
	if in.Timezone == "" {
		return nil, nil, fmt.Errorf("timezone is required for over time tools")
	}

	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.MemoryEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		flt.Timezone = in.Timezone
		flt.PlotTimeGroup = in.PlotTimeGroup
	})
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	if err := app.Populate(ctx, c.Deps.PgPool); err != nil {
		return nil, nil, fmt.Errorf("failed to populate app: %w", err)
	}
	points, err := app.GetMemoryUsagePlot(ctx, c.Deps.RchPool, flt)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch memory usage over time: %w", err)
	}
	return mcpJSONResult(points), nil, nil
}

func (c *Config) mcpGetMemoryUsageByDeviceTier(ctx context.Context, in mcpGetMemoryUsageByDeviceTierInput) (*mcpsdk.CallToolResult, any, error) {
	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.MemoryEntity, in.AppID, in.From, in.To, in.FilterExpr, nil)
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	if err := app.Populate(ctx, c.Deps.PgPool); err != nil {
		return nil, nil, fmt.Errorf("failed to populate app: %w", err)
	}
	breakdown, err := app.GetMemoryUsageBreakdown(ctx, c.Deps.RchPool, flt)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch memory usage by device tier: %w", err)
	}
	return mcpJSONResult(breakdown), nil, nil
}

func (c *Config) mcpGetHighMemorySessions(ctx context.Context, in mcpGetHighMemorySessionsInput) (*mcpsdk.CallToolResult, any, error) {
	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.MemoryEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		limit := in.Limit
		if limit <= 0 {
			limit = 10
		}
		if limit > 30 {
			limit = 30
		}
		flt.Limit = limit
		flt.Offset = in.Offset
	})
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	if err := app.Populate(ctx, c.Deps.PgPool); err != nil {
		return nil, nil, fmt.Errorf("failed to populate app: %w", err)
	}
	sessions, next, previous, err := app.GetHighMemoryUsageSessions(ctx, c.Deps.RchPool, flt)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch high memory sessions: %w", err)
	}
	result := map[string]any{
		"results": sessions,
		"meta": map[string]bool{
			"next":     next,
			"previous": previous,
		},
	}
	return mcpJSONResult(result), nil, nil
}

func (c *Config) mcpGetDeviceSessionsOverTime(ctx context.Context, in mcpGetDeviceSessionsOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
	if in.Timezone == "" {
		return nil, nil, fmt.Errorf("timezone is required for over time tools")
	}
	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.DevicesEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		flt.Timezone = in.Timezone
		flt.PlotTimeGroup = in.PlotTimeGroup
	})
	if err != nil {
		return nil, nil, err
	}
	app := measure.App{ID: &appID, TeamId: teamID}
	points, err := app.GetDevicesSessionsPlot(ctx, c.Deps.RchPool, flt)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch device sessions over time: %w", err)
	}
	return mcpJSONResult(points), nil, nil
}

// mcpPrepareDevicesPage reads inputs shared by device list tools. An empty
// percentile is valid for lists that do not rank by percentile.
func (c *Config) mcpPrepareDevicesPage(ctx context.Context, rawAppID, from, to, filterExpr, order, percentile string, limit, offset int) (measure.App, *filter.Filter, measure.DevicesPage, error) {
	var page measure.DevicesPage
	switch order {
	case "", "desc":
	case "asc":
		page.Ascending = true
	default:
		return measure.App{}, nil, page, fmt.Errorf("order must be desc or asc")
	}
	if percentile != "" && !slices.Contains(measure.DevicesPercentiles, percentile) {
		return measure.App{}, nil, page, fmt.Errorf("percentile must be one of %s", strings.Join(measure.DevicesPercentiles, ", "))
	}
	page.Percentile = percentile
	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.DevicesEntity, rawAppID, from, to, filterExpr, func(flt *filter.Filter) {
		if limit <= 0 {
			limit = 10
		}
		flt.Limit = min(limit, 30)
		flt.Offset = max(offset, 0)
	})
	if err != nil {
		return measure.App{}, nil, page, err
	}
	return measure.App{ID: &appID, TeamId: teamID}, flt, page, nil
}

func mcpDevicesPageResult[Row any](rows []Row, next, previous bool, err error, what string) (*mcpsdk.CallToolResult, any, error) {
	if err != nil {
		return nil, nil, fmt.Errorf("failed to fetch devices by %s: %w", what, err)
	}
	return mcpJSONResult(map[string]any{
		"results": rows,
		"meta": map[string]bool{
			"next":     next,
			"previous": previous,
		},
	}), nil, nil
}

func (c *Config) mcpGetDevicesBySessions(ctx context.Context, in mcpGetDevicesBySessionsInput) (*mcpsdk.CallToolResult, any, error) {
	app, flt, page, err := c.mcpPrepareDevicesPage(ctx, in.AppID, in.From, in.To, in.FilterExpr, in.Order, "", in.Limit, in.Offset)
	if err != nil {
		return nil, nil, err
	}
	rows, next, previous, err := app.GetDevicesSessions(ctx, c.Deps.RchPool, flt, page)
	return mcpDevicesPageResult(rows, next, previous, err, "sessions")
}

func (c *Config) mcpGetDevicesByErrors(ctx context.Context, in mcpGetDevicesByErrorsInput) (*mcpsdk.CallToolResult, any, error) {
	app, flt, page, err := c.mcpPrepareDevicesPage(ctx, in.AppID, in.From, in.To, in.FilterExpr, in.Order, "", in.Limit, in.Offset)
	if err != nil {
		return nil, nil, err
	}
	rows, next, previous, err := app.GetDevicesErrors(ctx, c.Deps.RchPool, flt, page)
	return mcpDevicesPageResult(rows, next, previous, err, "errors")
}

func (c *Config) mcpGetDevicesByLaunchTime(ctx context.Context, in mcpGetDevicesByLaunchTimeInput) (*mcpsdk.CallToolResult, any, error) {
	launchType := in.LaunchType
	if launchType == "" {
		launchType = measure.LaunchTypes[0]
	}
	if !slices.Contains(measure.LaunchTypes, launchType) {
		return nil, nil, fmt.Errorf("launch_type must be one of %s", strings.Join(measure.LaunchTypes, ", "))
	}
	app, flt, page, err := c.mcpPrepareDevicesPage(ctx, in.AppID, in.From, in.To, in.FilterExpr, in.Order, in.Percentile, in.Limit, in.Offset)
	if err != nil {
		return nil, nil, err
	}
	rows, next, previous, err := app.GetDevicesLaunches(ctx, c.Deps.RchPool, flt, page, launchType)
	return mcpDevicesPageResult(rows, next, previous, err, "launch time")
}

func (c *Config) mcpGetDevicesBySpanDuration(ctx context.Context, in mcpGetDevicesBySpanDurationInput) (*mcpsdk.CallToolResult, any, error) {
	if in.SpanName == "" {
		return nil, nil, fmt.Errorf("span_name is required")
	}
	app, flt, page, err := c.mcpPrepareDevicesPage(ctx, in.AppID, in.From, in.To, in.FilterExpr, in.Order, in.Percentile, in.Limit, in.Offset)
	if err != nil {
		return nil, nil, err
	}
	rows, next, previous, err := app.GetDevicesSpans(ctx, c.Deps.RchPool, flt, page, in.SpanName)
	return mcpDevicesPageResult(rows, next, previous, err, "span duration")
}

func (c *Config) mcpGetDevicesByMemoryUsage(ctx context.Context, in mcpGetDevicesByMemoryUsageInput) (*mcpsdk.CallToolResult, any, error) {
	app, flt, page, err := c.mcpPrepareDevicesPage(ctx, in.AppID, in.From, in.To, in.FilterExpr, in.Order, in.Percentile, in.Limit, in.Offset)
	if err != nil {
		return nil, nil, err
	}
	if err := app.Populate(ctx, c.Deps.PgPool); err != nil {
		return nil, nil, fmt.Errorf("failed to populate app: %w", err)
	}
	rows, next, previous, err := app.GetDevicesMemory(ctx, c.Deps.RchPool, flt, page)
	return mcpDevicesPageResult(rows, next, previous, err, "memory usage")
}

func (c *Config) mcpGetBugReports(ctx context.Context, in mcpGetBugReportsInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.BugReportsEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		limit := in.Limit
		if limit <= 0 {
			limit = 10
		}
		if limit > 30 {
			limit = 30
		}
		flt.Limit = limit
		flt.Offset = in.Offset
	})
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	bugCtx := ambient.WithTeamId(ctx, teamID)
	bugReports, _, _, bugErr := app.GetBugReportsWithFilter(bugCtx, deps.RchPool, flt)
	if bugErr != nil {
		return nil, nil, fmt.Errorf("failed to get bug reports: %v", bugErr)
	}
	return mcpJSONResult(bugReports), nil, nil
}

func (c *Config) mcpGetBugReportsOverTime(ctx context.Context, in mcpGetBugReportsOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	if in.Timezone == "" {
		return nil, nil, fmt.Errorf("timezone is required for over time tools")
	}

	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.BugReportsEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		flt.Timezone = in.Timezone
	})
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	plotCtx := ambient.WithTeamId(ctx, teamID)
	instances, plotErr := app.GetBugReportInstancesPlot(plotCtx, deps.RchPool, flt)
	if plotErr != nil {
		return nil, nil, fmt.Errorf("failed to get bug reports plot: %v", plotErr)
	}
	return mcpJSONResult(instances), nil, nil
}

func (c *Config) mcpGetBugReport(ctx context.Context, in mcpGetBugReportInput) (*mcpsdk.CallToolResult, any, error) {
	bugReport, err := c.linkedBugReport(ctx, in)
	if err != nil {
		return nil, nil, err
	}
	return mcpJSONResult(bugReport), nil, nil
}

func (c *Config) agentGetBugReport(ctx context.Context, in mcpGetBugReportInput) (*mcpsdk.CallToolResult, any, error) {
	bugReport, err := c.linkedBugReport(ctx, in)
	if err != nil {
		return nil, nil, err
	}
	attachments := make([]agentBugReportAttachment, len(bugReport.Attachments))
	for i, attachment := range bugReport.Attachments {
		attachments[i] = agentBugReportAttachment{
			ID:   attachment.ID,
			Name: attachment.Name,
			Type: attachment.Type,
			Size: attachment.Size,
		}
	}
	return mcpJSONResult(agentBugReport{mcpBugReport: bugReport, Attachments: attachments}), nil, nil
}

// linkedBugReport loads a bug report and adds its dashboard URL.
func (c *Config) linkedBugReport(ctx context.Context, in mcpGetBugReportInput) (mcpBugReport, error) {
	deps := c.Deps
	if in.BugReportID == "" {
		return mcpBugReport{}, fmt.Errorf("bug_report_id is required")
	}

	appID, teamID, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return mcpBugReport{}, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	detail, err := app.GetBugReportById(ctx, deps.RchPool, presignConfig(deps), in.BugReportID)
	if err != nil {
		return mcpBugReport{}, fmt.Errorf("failed to get bug report details: %v", err)
	}

	bugReport := mcpBugReport{BugReportDetail: detail}
	if origin := strings.TrimSuffix(deps.Config.SiteOrigin, "/"); origin != "" {
		bugReport.DashboardURL = fmt.Sprintf("%s/%s/bug_reports/%s/%s", origin, teamID, appID, detail.EventID)
	}
	return bugReport, nil
}

// mcpBugReport is the bug report returned to MCP clients by get_bug_report.
type mcpBugReport struct {
	measure.BugReportDetail
	DashboardURL string `json:"dashboard_url,omitempty"`
}

// agentBugReport is the bug report returned to the agent, with attachment
// metadata instead of signed URLs.
type agentBugReport struct {
	mcpBugReport
	Attachments []agentBugReportAttachment `json:"attachments"`
}

type agentBugReportAttachment struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Type string    `json:"type"`
	Size uint64    `json:"size"`
}

func (c *Config) mcpGetSpanNames(ctx context.Context, in mcpGetSpanNamesInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	spanType := in.SpanType
	if spanType == "" {
		spanType = measure.SpanTypeAll
	}
	if !slices.Contains(measure.SpanTypes, spanType) {
		return nil, nil, fmt.Errorf("span_type must be one of %s", strings.Join(measure.SpanTypes, ", "))
	}

	appID, teamID, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	names, spanErr := app.FetchSpanNames(ctx, deps.RchPool, spanType)
	if spanErr != nil {
		return nil, nil, fmt.Errorf("failed to get span names: %v", spanErr)
	}
	return mcpJSONResult(names), nil, nil
}

func (c *Config) mcpGetSpanInstances(ctx context.Context, in mcpGetSpanInstancesInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	if in.SpanName == "" {
		return nil, nil, fmt.Errorf("span_name is required")
	}

	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.SpansEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		limit := in.Limit
		if limit <= 0 {
			limit = 10
		}
		if limit > 30 {
			limit = 30
		}
		flt.Limit = limit
		flt.Offset = in.Offset
	})
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	spanCtx := ambient.WithTeamId(ctx, teamID)
	spans, _, _, spanErr := app.GetSpansForSpanNameWithFilter(spanCtx, deps.RchPool, in.SpanName, flt)
	if spanErr != nil {
		return nil, nil, fmt.Errorf("failed to get span instances: %v", spanErr)
	}
	return mcpJSONResult(spans), nil, nil
}

func (c *Config) mcpGetSpanMetricsOverTime(ctx context.Context, in mcpGetSpanMetricsOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	if in.SpanName == "" {
		return nil, nil, fmt.Errorf("span_name is required")
	}
	if in.Timezone == "" {
		return nil, nil, fmt.Errorf("timezone is required for over time tools")
	}

	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.SpansEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		flt.Timezone = in.Timezone
	})
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	plotCtx := ambient.WithTeamId(ctx, teamID)
	instances, plotErr := app.GetMetricsPlotForSpanNameWithFilter(plotCtx, deps.RchPool, in.SpanName, flt)
	if plotErr != nil {
		return nil, nil, fmt.Errorf("failed to get span metrics plot: %v", plotErr)
	}
	return mcpJSONResult(instances), nil, nil
}

func (c *Config) mcpGetTrace(ctx context.Context, in mcpGetTraceInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	if in.TraceID == "" {
		return nil, nil, fmt.Errorf("trace_id is required")
	}

	appID, teamID, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	trace, traceErr := app.GetTrace(ctx, deps.RchPool, in.TraceID)
	if traceErr != nil {
		return nil, nil, fmt.Errorf("failed to get trace details: %v", traceErr)
	}
	return mcpJSONResult(trace), nil, nil
}

func (c *Config) mcpGetAlerts(ctx context.Context, in mcpGetAlertsInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	_, _, flt, err := c.mcpPrepareFilter(ctx, filter.AlertsEntity, in.AppID, in.From, in.To, "", func(flt *filter.Filter) {
		limit := in.Limit
		if limit <= 0 {
			limit = 10
		}
		if limit > 30 {
			limit = 30
		}
		flt.Limit = limit
		flt.Offset = in.Offset
	})
	if err != nil {
		return nil, nil, err
	}

	alerts, _, _, alertErr := measure.GetAlertsWithFilter(ctx, deps.PgPool, flt)
	if alertErr != nil {
		return nil, nil, fmt.Errorf("failed to get alerts: %v", alertErr)
	}
	return mcpJSONResult(alerts), nil, nil
}

// get_journey gives this number of nodes, and this number of links when
// max_links is not set, so the result stays small enough for a model to read.
const (
	mcpJourneyNodes        = 50
	mcpJourneyDefaultLinks = 200
)

func (c *Config) mcpJourney(ctx context.Context, appID, from, to, filterExpr string) (measure.Journey, error) {
	_, _, flt, err := c.mcpPrepareFilter(ctx, filter.JourneysEntity, appID, from, to, filterExpr, nil)
	if err != nil {
		return measure.Journey{}, err
	}

	journey, err := measure.GetJourney(ctx, c.Deps.VK, c.Deps.RchPool, flt)
	if err != nil {
		return measure.Journey{}, fmt.Errorf("failed to get journey: %v", err)
	}
	return journey, nil
}

func (c *Config) mcpGetJourney(ctx context.Context, in mcpGetJourneyInput) (*mcpsdk.CallToolResult, any, error) {
	maxLinks := in.MaxLinks
	if maxLinks == 0 {
		maxLinks = mcpJourneyDefaultLinks
	}
	if maxLinks < 1 || maxLinks > measure.JourneyMaxLinks {
		return nil, nil, fmt.Errorf("max_links must be from 1 to %d", measure.JourneyMaxLinks)
	}

	journey, err := c.mcpJourney(ctx, in.AppID, in.From, in.To, in.FilterExpr)
	if err != nil {
		return nil, nil, err
	}

	if len(in.NodeIDs) == 0 {
		journey = journey.Top(mcpJourneyNodes, maxLinks)
	} else {
		ids := map[string]bool{}
		for _, node := range journey.Nodes {
			ids[node.ID] = true
		}
		missing := []string{}
		for _, id := range in.NodeIDs {
			if !ids[id] {
				missing = append(missing, id)
			}
		}
		if len(missing) > 0 {
			return nil, nil, fmt.Errorf("the journey has no nodes with the ids %s, get_journey_nodes lists its node ids", strings.Join(missing, ", "))
		}
		journey = journey.WithNodes(in.NodeIDs, maxLinks)
	}

	return mcpJSONResult(journey), nil, nil
}

func (c *Config) mcpGetJourneyNodes(ctx context.Context, in mcpGetJourneyNodesInput) (*mcpsdk.CallToolResult, any, error) {
	journey, err := c.mcpJourney(ctx, in.AppID, in.From, in.To, in.FilterExpr)
	if err != nil {
		return nil, nil, err
	}

	type node struct {
		ID    string `json:"id"`
		Users uint64 `json:"users"`
	}
	nodes := []node{}
	for _, journeyNode := range journey.Nodes {
		if journeyNode.Kind != "fatal" {
			nodes = append(nodes, node{ID: journeyNode.ID, Users: journeyNode.Users})
		}
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		return nodes[i].Users > nodes[j].Users
	})

	return mcpJSONResult(map[string]any{"nodes": nodes}), nil, nil
}

func (c *Config) mcpGetJourneyPathUsers(ctx context.Context, in mcpGetJourneyPathUsersInput) (*mcpsdk.CallToolResult, any, error) {
	if len(in.Path) < 2 {
		return nil, nil, fmt.Errorf("path must have two or more node ids")
	}
	_, _, flt, err := c.mcpPrepareFilter(ctx, filter.JourneysEntity, in.AppID, in.From, in.To, in.FilterExpr, nil)
	if err != nil {
		return nil, nil, err
	}
	if err := mcpSetSamplePercent(flt, in.SamplePercent); err != nil {
		return nil, nil, err
	}
	pathUsers, err := measure.GetJourneyPathUsers(ctx, c.Deps.VK, c.Deps.RchPool, flt, in.Path)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get journey path users: %v", err)
	}
	return mcpJSONResult(pathUsers), nil, nil
}

func (c *Config) mcpPrepareJourneySelection(ctx context.Context, rawAppID, nodeID string, path []string, from, to, filterExpr string, samplePercent float64, limit, offset int) (*filter.Filter, measure.JourneySelection, error) {
	var selection measure.JourneySelection
	switch {
	case nodeID != "" && len(path) > 0:
		return nil, selection, fmt.Errorf("give node_id or path, not both")
	case nodeID != "":
		selection.Node = nodeID
	case len(path) >= 2:
		selection.Path = path
	default:
		return nil, selection, fmt.Errorf("node_id or a path of two or more node ids is required")
	}
	_, _, flt, err := c.mcpPrepareFilter(ctx, filter.JourneysEntity, rawAppID, from, to, filterExpr, func(flt *filter.Filter) {
		flt.Limit = mcpListLimit(limit)
		flt.Offset = offset
	})
	if err != nil {
		return nil, selection, err
	}
	if err := mcpSetSamplePercent(flt, samplePercent); err != nil {
		return nil, selection, err
	}
	return flt, selection, nil
}

// mcpSetSamplePercent sets the sample of a list tool from its sample_percent
// input, which is zero when the caller leaves it out.
func mcpSetSamplePercent(flt *filter.Filter, percent float64) error {
	if percent == 0 {
		return nil
	}
	return flt.SetSamplePercent(percent)
}

func mcpJourneyListResult(key string, list any, samplePercent *float64) *mcpsdk.CallToolResult {
	return mcpJSONResult(map[string]any{
		key:              list,
		"sample_percent": samplePercent,
	})
}

func (c *Config) mcpGetJourneyErrors(ctx context.Context, in mcpGetJourneyErrorsInput) (*mcpsdk.CallToolResult, any, error) {
	flt, selection, err := c.mcpPrepareJourneySelection(ctx, in.AppID, in.NodeID, in.Path, in.From, in.To, in.FilterExpr, in.SamplePercent, in.Limit, in.Offset)
	if err != nil {
		return nil, nil, err
	}
	page, err := measure.GetJourneyErrors(ctx, c.Deps.VK, c.Deps.RchPool, flt, selection)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get journey errors: %v", err)
	}
	return mcpJourneyListResult("errors", page.Results, page.SamplePercent), nil, nil
}

func (c *Config) mcpGetJourneyTraces(ctx context.Context, in mcpGetJourneyTracesInput) (*mcpsdk.CallToolResult, any, error) {
	quantile, err := mcpFunnelQuantile(in.Quantile)
	if err != nil {
		return nil, nil, err
	}
	flt, selection, err := c.mcpPrepareJourneySelection(ctx, in.AppID, in.NodeID, in.Path, in.From, in.To, in.FilterExpr, in.SamplePercent, in.Limit, in.Offset)
	if err != nil {
		return nil, nil, err
	}
	page, err := measure.GetJourneyTraces(ctx, c.Deps.VK, c.Deps.RchPool, flt, selection, quantile)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get journey traces: %v", err)
	}
	return mcpJourneyListResult("spans", page.Results, page.SamplePercent), nil, nil
}

func (c *Config) mcpGetJourneyNetwork(ctx context.Context, in mcpGetJourneyNetworkInput) (*mcpsdk.CallToolResult, any, error) {
	quantile, err := mcpFunnelQuantile(in.Quantile)
	if err != nil {
		return nil, nil, err
	}
	flt, selection, err := c.mcpPrepareJourneySelection(ctx, in.AppID, in.NodeID, in.Path, in.From, in.To, in.FilterExpr, in.SamplePercent, in.Limit, in.Offset)
	if err != nil {
		return nil, nil, err
	}
	page, err := measure.GetJourneyNetwork(ctx, c.Deps.VK, c.Deps.RchPool, flt, selection, quantile)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get journey network requests: %v", err)
	}
	return mcpJourneyListResult("endpoints", page.Results, page.SamplePercent), nil, nil
}

func (c *Config) mcpGetJourneySessions(ctx context.Context, in mcpGetJourneySessionsInput) (*mcpsdk.CallToolResult, any, error) {
	flt, selection, err := c.mcpPrepareJourneySelection(ctx, in.AppID, in.NodeID, in.Path, in.From, in.To, in.FilterExpr, in.SamplePercent, in.Limit, in.Offset)
	if err != nil {
		return nil, nil, err
	}
	page, err := measure.GetJourneySessions(ctx, c.Deps.VK, c.Deps.RchPool, flt, selection)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get journey sessions: %v", err)
	}
	return mcpJourneyListResult("sessions", page.Results, page.SamplePercent), nil, nil
}

func (c *Config) mcpGetErrorCommonPath(ctx context.Context, in mcpGetErrorCommonPathInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	if in.ErrorGroupID == "" {
		return nil, nil, fmt.Errorf("error_group_id is required")
	}

	appID, teamID, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}

	commonPath, pathErr := measure.GetIssueGroupCommonPath(ctx, deps.RchPool, gin.Mode() == gin.ReleaseMode, teamID, appID, group.GroupTypeError, in.ErrorGroupID)
	if pathErr != nil {
		return nil, nil, fmt.Errorf("failed to get error common path: %v", pathErr)
	}

	return mcpJSONResult(commonPath), nil, nil
}

func (c *Config) mcpUpdateBugReportStatus(ctx context.Context, in mcpUpdateBugReportStatusInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	if in.BugReportID == "" {
		return nil, nil, fmt.Errorf("bug_report_id is required")
	}
	if in.Status == nil {
		return nil, nil, fmt.Errorf("status is required (0 for open, 1 for closed)")
	}
	status := *in.Status
	if status != 0 && status != 1 {
		return nil, nil, fmt.Errorf("status must be 0 (open) or 1 (closed)")
	}

	appID, teamID, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}

	// Updating a bug report is a write; membership alone is not enough.
	userID, _ := UserIDFromContext(ctx)
	allowed, err := measure.PerformAuthz(deps.PgPool, userID, teamID.String(), *measure.ScopeBugReportAll)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to perform authorization: %v", err)
	}
	if !allowed {
		return nil, nil, fmt.Errorf("you are not authorized to update bug reports; ask a team admin for access")
	}

	app := &measure.App{ID: &appID, TeamId: teamID}
	if err := app.UpdateBugReportStatusById(ctx, deps.ChPool, in.BugReportID, uint8(status)); err != nil {
		return nil, nil, fmt.Errorf("failed to update bug report status: %v", err)
	}

	return mcpTextResult(`{"ok":"done"}`), nil, nil
}

func (c *Config) mcpGetBuilds(ctx context.Context, in mcpGetBuildsInput) (*mcpsdk.CallToolResult, any, error) {
	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.BuildsEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		limit := in.Limit
		if limit <= 0 {
			limit = 10
		}
		if limit > 30 {
			limit = 30
		}
		flt.Limit = limit
		flt.Offset = in.Offset
	})
	if err != nil {
		return nil, nil, err
	}

	builds, _, _, err := measure.GetBuildsWithFilter(ctx, c.Deps.PgPool, flt)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get builds: %v", err)
	}

	origin := strings.TrimSuffix(c.Deps.Config.SiteOrigin, "/")
	summaries := make([]mcpBuildSummary, len(builds))
	for i, build := range builds {
		summaries[i] = mcpBuildSummary{Build: build, Files: make([]mcpBuildFile, len(build.Files))}
		if origin != "" {
			summaries[i].DashboardURL = buildDashboardURL(origin, teamID, appID, flt.From, flt.To, build)
		}
		for j, file := range build.Files {
			summaries[i].Files[j] = mcpBuildFile{ID: file.ID, MappingType: file.MappingType, FileSize: file.FileSize, LastUpdated: file.LastUpdated}
		}
	}
	return mcpJSONResult(summaries), nil, nil
}

// buildDashboardURL links to the app's Builds page, filtered to this build
// and the time range of the get_builds call.
func buildDashboardURL(origin string, teamID, appID uuid.UUID, from, to time.Time, build measure.Build) string {
	condition := func(key, value string) dynamicquery.ExprTree {
		return dynamicquery.ExprTree{Condition: &dynamicquery.Condition{KeyName: key, Operator: dynamicquery.OperatorIn, Values: []dynamicquery.Value{{Text: value}}}}
	}
	exprTree := dynamicquery.ExprTree{LogicalOperator: dynamicquery.LogicalAnd, Children: []dynamicquery.ExprTree{
		condition("version_name", build.VersionName),
		condition("version_code", build.VersionCode),
	}}
	// Patch uploads have their own patch id and empty version columns.
	if build.PatchID != "" {
		exprTree = condition("patch_id", build.PatchID)
	}

	query := url.Values{}
	query.Set("a", appID.String())
	query.Set("d", "Custom Range")
	query.Set("sd", from.UTC().Format(time.RFC3339))
	query.Set("ed", to.UTC().Format(time.RFC3339))
	query.Set("filter_expr", filter.FormatFilterExpr(&exprTree))
	return fmt.Sprintf("%s/%s/builds?%s", origin, teamID, query.Encode())
}

// mcpBuildSummary is a build as listed by get_builds. Its files omit the
// dashboard download path, which requires sign-in. The build links to the
// dashboard's Builds page, where users can download the files.
type mcpBuildSummary struct {
	measure.Build
	Files        []mcpBuildFile `json:"files"`
	DashboardURL string         `json:"dashboard_url,omitempty"`
}

type mcpBuildFile struct {
	ID          uuid.UUID `json:"id"`
	MappingType string    `json:"mapping_type"`
	FileSize    int64     `json:"filesize"`
	LastUpdated time.Time `json:"last_updated"`
}

func (c *Config) mcpGetProfiles(ctx context.Context, in mcpGetProfilesInput) (*mcpsdk.CallToolResult, any, error) {
	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.ProfilesEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		limit := in.Limit
		if limit <= 0 {
			limit = 10
		}
		if limit > 30 {
			limit = 30
		}
		flt.Limit = limit
		flt.Offset = in.Offset
	})
	if err != nil {
		return nil, nil, err
	}

	app := measure.App{ID: &appID, TeamId: teamID}
	profiles, _, _, err := app.GetProfilesWithFilter(ctx, c.Deps.RchPool, flt)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get profiles: %v", err)
	}

	origin := strings.TrimSuffix(c.Deps.Config.SiteOrigin, "/")
	summaries := make([]mcpProfileSummary, len(profiles))
	for i, profile := range profiles {
		summaries[i] = mcpProfileSummary{
			ID:                 profile.ID,
			SessionID:          profile.SessionID,
			Timestamp:          profile.Timestamp,
			Trigger:            profile.Trigger,
			Format:             profile.Format,
			VersionName:        profile.Attribute.AppVersion,
			VersionCode:        profile.Attribute.AppBuild,
			OSName:             profile.Attribute.OSName,
			OSVersion:          profile.Attribute.OSVersion,
			DeviceManufacturer: profile.Attribute.DeviceManufacturer,
			DeviceModel:        profile.Attribute.DeviceModel,
			DeviceName:         profile.Attribute.DeviceName,
		}
		if origin != "" {
			summaries[i].DashboardURL = profileDashboardURL(origin, teamID, appID, profile.Timestamp)
		}
	}
	return mcpJSONResult(summaries), nil, nil
}

// profileDashboardURL links to the app's Profiles page with a time range
// from the second of the profile timestamp through one second later. The
// profiles filter has no profile ID key, so the time range selects the
// profile. clickhouse-go sends range bounds to ClickHouse as whole seconds;
// bounds at the millisecond timestamp therefore match no profile.
func profileDashboardURL(origin string, teamID, appID uuid.UUID, timestamp time.Time) string {
	start := timestamp.UTC().Truncate(time.Second)
	query := url.Values{}
	query.Set("a", appID.String())
	query.Set("d", "Custom Range")
	query.Set("sd", start.Format("2006-01-02T15:04:05.000Z"))
	query.Set("ed", start.Add(time.Second).Format("2006-01-02T15:04:05.000Z"))
	return fmt.Sprintf("%s/%s/profiles?%s", origin, teamID, query.Encode())
}

// mcpProfileSummary contains the fields returned for a profile by
// get_profiles. It omits attachments because their stored locations cannot be
// used to download files. The dashboard link opens the Profiles page, where
// users can download the profile or open it in Perfetto.
type mcpProfileSummary struct {
	ID                 uuid.UUID `json:"id"`
	SessionID          uuid.UUID `json:"session_id"`
	Timestamp          time.Time `json:"timestamp"`
	Trigger            string    `json:"trigger"`
	Format             string    `json:"format"`
	VersionName        string    `json:"version_name"`
	VersionCode        string    `json:"version_code"`
	OSName             string    `json:"os_name"`
	OSVersion          string    `json:"os_version"`
	DeviceManufacturer string    `json:"device_manufacturer"`
	DeviceModel        string    `json:"device_model"`
	DeviceName         string    `json:"device_name"`
	DashboardURL       string    `json:"dashboard_url,omitempty"`
}

func (c *Config) mcpGetProfileDownloadURL(ctx context.Context, in mcpGetProfileDownloadURLInput) (*mcpsdk.CallToolResult, any, error) {
	appID, teamID, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}

	profileID, err := uuid.Parse(in.ProfileID)
	if err != nil {
		return nil, nil, fmt.Errorf("profile_id is not a valid UUID")
	}
	timestamp, err := time.Parse(time.RFC3339, in.Timestamp)
	if err != nil {
		return nil, nil, fmt.Errorf("timestamp is not a valid RFC3339 time: %v", err)
	}

	app := measure.App{ID: &appID, TeamId: teamID}
	attachments, err := app.GetProfileAttachments(ctx, c.Deps.RchPool, profileID, timestamp)
	if errors.Is(err, measure.ErrProfileNotFound) {
		return nil, nil, fmt.Errorf("profile not found; use the id and timestamp returned by get_profiles")
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get profile: %v", err)
	}
	if len(attachments) == 0 {
		return nil, nil, fmt.Errorf("profile has no file to download; choose another profile from get_profiles")
	}

	attachment := attachments[0]
	expiresAt := time.Now().UTC().Add(event.AttachmentURLExpiry)
	if err := attachment.PreSignURL(ctx, presignConfig(c.Deps)); err != nil {
		return nil, nil, fmt.Errorf("failed to create the profile download URL: %v", err)
	}

	return mcpJSONResult(mcpProfileDownload{
		DownloadURL: attachment.Location,
		ExpiresAt:   expiresAt,
		FileName:    attachment.Name,
		Format:      attachment.Type,
	}), nil, nil
}

type mcpProfileDownload struct {
	DownloadURL string    `json:"download_url"`
	ExpiresAt   time.Time `json:"expires_at"`
	FileName    string    `json:"file_name"`
	Format      string    `json:"format"`
}

// --------------------------------------------------------------------------
// Network tool helpers & handlers
// --------------------------------------------------------------------------

func (c *Config) mcpGetNetworkTrends(ctx context.Context, in mcpGetNetworkTrendsInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	limit := in.Limit
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}

	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.NetworkEntity, in.AppID, in.From, in.To, in.FilterExpr, nil)
	if err != nil {
		return nil, nil, err
	}

	result, err := network.FetchTrends(ctx, deps.RchPool, appID, teamID, flt, limit)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get network trends: %v", err)
	}
	return mcpJSONResult(result), nil, nil
}

func (c *Config) mcpGetAppStatusCodesOverTime(ctx context.Context, in mcpGetAppHttpStatusCodesOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	if in.Timezone == "" {
		return nil, nil, fmt.Errorf("timezone is required for over time tools")
	}

	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.NetworkEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		flt.Timezone = in.Timezone
		flt.SetDefaultPlotTimeGroupIfUnset()
	})
	if err != nil {
		return nil, nil, err
	}

	groupExpr, err := measure.GetPlotTimeGroupExpr("timestamp", flt.PlotTimeGroup)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to compute time group expression: %v", err)
	}

	result, err := network.GetStatusCodesPlot(ctx, deps.RchPool, appID, teamID, in.Domain, in.Path, flt, groupExpr.BucketExpr, groupExpr.DatetimeFormat)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get network status overview over time: %v", err)
	}
	return mcpJSONResult(result), nil, nil
}

func (c *Config) mcpGetNetworkLatencyOverTime(ctx context.Context, in mcpGetNetworkLatencyOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	if in.Timezone == "" {
		return nil, nil, fmt.Errorf("timezone is required for over time tools")
	}

	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.NetworkEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		flt.Timezone = in.Timezone
		flt.SetDefaultPlotTimeGroupIfUnset()
	})
	if err != nil {
		return nil, nil, err
	}

	groupExpr, err := measure.GetPlotTimeGroupExpr("timestamp", flt.PlotTimeGroup)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to compute time group expression: %v", err)
	}

	result, err := network.GetLatencyPlot(ctx, deps.RchPool, appID, teamID, in.Domain, in.Path, flt, groupExpr.BucketExpr, groupExpr.DatetimeFormat)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get network latency over time: %v", err)
	}
	return mcpJSONResult(result), nil, nil
}

func (c *Config) mcpGetHttpEndpointStatusCodesOverTime(ctx context.Context, in mcpGetHttpEndpointStatusCodesOverTimeInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	if in.Domain == "" && in.Path == "" {
		return nil, nil, fmt.Errorf("domain or path is required")
	}
	if in.Timezone == "" {
		return nil, nil, fmt.Errorf("timezone is required for over time tools")
	}

	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.NetworkEntity, in.AppID, in.From, in.To, in.FilterExpr, func(flt *filter.Filter) {
		flt.Timezone = in.Timezone
		flt.SetDefaultPlotTimeGroupIfUnset()
	})
	if err != nil {
		return nil, nil, err
	}

	groupExpr, err := measure.GetPlotTimeGroupExpr("timestamp", flt.PlotTimeGroup)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to compute time group expression: %v", err)
	}

	result, err := network.GetEndpointStatusCodesPlot(ctx, deps.RchPool, appID, teamID, in.Domain, in.Path, flt, groupExpr.BucketExpr, groupExpr.DatetimeFormat)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get network endpoint status codes over time: %v", err)
	}
	return mcpJSONResult(result), nil, nil
}

func (c *Config) mcpGetNetworkTimeline(ctx context.Context, in mcpGetNetworkTimelineInput) (*mcpsdk.CallToolResult, any, error) {
	deps := c.Deps
	appID, teamID, flt, err := c.mcpPrepareFilter(ctx, filter.NetworkEntity, in.AppID, in.From, in.To, in.FilterExpr, nil)
	if err != nil {
		return nil, nil, err
	}

	result, err := network.FetchTimelinePlot(ctx, deps.RchPool, appID, teamID, in.Domain, in.Path, flt)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get network request timeline: %v", err)
	}
	return mcpJSONResult(result), nil, nil
}

// --------------------------------------------------------------------------
// Funnel tool helpers & handlers
// --------------------------------------------------------------------------

func (c *Config) mcpLoadFunnel(ctx context.Context, appID uuid.UUID, rawFunnelID string) (measure.Funnel, error) {
	funnelID, err := mcpParseID(rawFunnelID, "funnel_id")
	if err != nil {
		return measure.Funnel{}, err
	}
	funnel, err := measure.GetFunnel(ctx, c.Deps.PgPool, appID, funnelID)
	if errors.Is(err, measure.ErrFunnelNotFound) {
		return measure.Funnel{}, err
	}
	if err != nil {
		return measure.Funnel{}, fmt.Errorf("failed to get funnel: %v", err)
	}
	return funnel, nil
}

// mcpFunnelStepResult names the two steps a step tool covered next to its
// list, so a caller that passed the wrong step can tell from the result.
func mcpFunnelStepResult(funnel measure.Funnel, stepRange measure.FunnelStepRange, key string, list any, samplePercent *float64) *mcpsdk.CallToolResult {
	return mcpJSONResult(map[string]any{
		"from_step":      funnel.Steps[stepRange.From].EventName,
		"to_step":        funnel.Steps[stepRange.To].EventName,
		key:              list,
		"sample_percent": samplePercent,
	})
}

func (c *Config) mcpPrepareFunnelStep(ctx context.Context, rawAppID, rawFunnelID string, step *int, from, to, filterExpr string, samplePercent float64, limit, offset int) (measure.Funnel, *filter.Filter, measure.FunnelStepRange, error) {
	appID, _, flt, err := c.mcpPrepareFilter(ctx, filter.FunnelsEntity, rawAppID, from, to, filterExpr, func(flt *filter.Filter) {
		flt.Limit = mcpListLimit(limit)
		flt.Offset = offset
	})
	if err != nil {
		return measure.Funnel{}, nil, measure.FunnelStepRange{}, err
	}
	if err := mcpSetSamplePercent(flt, samplePercent); err != nil {
		return measure.Funnel{}, nil, measure.FunnelStepRange{}, err
	}
	funnel, err := c.mcpLoadFunnel(ctx, appID, rawFunnelID)
	if err != nil {
		return measure.Funnel{}, nil, measure.FunnelStepRange{}, err
	}
	if step == nil {
		return funnel, flt, measure.FunnelStepRange{From: 0, To: len(funnel.Steps) - 1}, nil
	}
	if *step < 1 || *step >= len(funnel.Steps) {
		return measure.Funnel{}, nil, measure.FunnelStepRange{}, fmt.Errorf("step must be between 1 and %d", len(funnel.Steps)-1)
	}
	return funnel, flt, measure.FunnelStepRange{From: *step - 1, To: *step}, nil
}

func mcpFunnelQuantile(quantile string) (float64, error) {
	if quantile == "" {
		quantile = "p50"
	}
	q, ok := measure.FunnelQuantiles[quantile]
	if !ok {
		return 0, fmt.Errorf("quantile must be one of p50, p90, p95 or p99")
	}
	return q, nil
}

func mcpFunnelSteps(eventNames []string) []measure.FunnelStep {
	steps := make([]measure.FunnelStep, len(eventNames))
	for i, name := range eventNames {
		steps[i] = measure.FunnelStep{EventName: name}
	}
	return steps
}

func (c *Config) mcpGetFunnels(ctx context.Context, in mcpGetFunnelsInput) (*mcpsdk.CallToolResult, any, error) {
	if in.Offset < 0 {
		return nil, nil, fmt.Errorf("offset cannot be negative")
	}
	appID, _, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}
	funnels, _, _, err := measure.GetFunnels(ctx, c.Deps.PgPool, appID, in.Search, mcpListLimit(in.Limit), in.Offset)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get funnels: %v", err)
	}
	return mcpJSONResult(funnels), nil, nil
}

func (c *Config) mcpGetPinnedFunnels(ctx context.Context, in mcpGetPinnedFunnelsInput) (*mcpsdk.CallToolResult, any, error) {
	appID, _, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}
	funnels, err := measure.GetPinnedFunnels(ctx, c.Deps.PgPool, appID)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get pinned funnels: %v", err)
	}
	return mcpJSONResult(funnels), nil, nil
}

func (c *Config) mcpGetFunnel(ctx context.Context, in mcpGetFunnelInput) (*mcpsdk.CallToolResult, any, error) {
	appID, _, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}
	funnel, err := c.mcpLoadFunnel(ctx, appID, in.FunnelID)
	if err != nil {
		return nil, nil, err
	}
	return mcpJSONResult(funnel), nil, nil
}

func (c *Config) mcpGetFunnelEventNames(ctx context.Context, in mcpGetFunnelEventNamesInput) (*mcpsdk.CallToolResult, any, error) {
	appID, teamID, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}
	names, truncated, err := measure.SuggestFunnelEventNames(ctx, c.Deps.RchPool, teamID, appID, in.Search)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get funnel event names: %v", err)
	}
	return mcpJSONResult(map[string]any{
		"event_names": names,
		"truncated":   truncated,
	}), nil, nil
}

func (c *Config) mcpGetFunnelConversion(ctx context.Context, in mcpGetFunnelConversionInput) (*mcpsdk.CallToolResult, any, error) {
	appID, _, flt, err := c.mcpPrepareFilter(ctx, filter.FunnelsEntity, in.AppID, in.From, in.To, in.FilterExpr, nil)
	if err != nil {
		return nil, nil, err
	}
	funnel, err := c.mcpLoadFunnel(ctx, appID, in.FunnelID)
	if err != nil {
		return nil, nil, err
	}
	conversion, err := measure.GetFunnelConversionCached(ctx, c.Deps.VK, c.Deps.RchPool, funnel, flt)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get funnel conversion: %v", err)
	}
	return mcpJSONResult(conversion), nil, nil
}

func (c *Config) mcpGetFunnelTrend(ctx context.Context, in mcpGetFunnelTrendInput) (*mcpsdk.CallToolResult, any, error) {
	if in.Timezone == "" {
		return nil, nil, fmt.Errorf("timezone is required")
	}
	period := measure.FunnelTrendPeriod(in.Period)
	if !period.Valid() {
		return nil, nil, fmt.Errorf("period must be one of day, week or month")
	}

	// The trend's periods end with the current one, so the tool takes no
	// time range.
	appID, _, flt, err := c.mcpPrepareFilter(ctx, filter.FunnelsEntity, in.AppID, "", "", in.FilterExpr, func(flt *filter.Filter) {
		flt.Timezone = in.Timezone
	})
	if err != nil {
		return nil, nil, err
	}
	funnel, err := c.mcpLoadFunnel(ctx, appID, in.FunnelID)
	if err != nil {
		return nil, nil, err
	}
	trend, err := measure.GetFunnelTrendCached(ctx, c.Deps.VK, c.Deps.PgPool, c.Deps.RchPool, funnel, flt, period, in.IncludeBuilds)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get funnel trend: %v", err)
	}
	return mcpJSONResult(trend), nil, nil
}

func (c *Config) mcpGetFunnelCadence(ctx context.Context, in mcpGetFunnelCadenceInput) (*mcpsdk.CallToolResult, any, error) {
	if in.Timezone == "" {
		return nil, nil, fmt.Errorf("timezone is required")
	}
	if in.Weeks < 1 || in.Weeks > measure.FunnelCadenceMaxWeeks {
		return nil, nil, fmt.Errorf("weeks must be between 1 and %d", measure.FunnelCadenceMaxWeeks)
	}

	// The weeks are counted back from the latest one with a full conversion
	// window, so the tool takes no time range.
	appID, _, flt, err := c.mcpPrepareFilter(ctx, filter.FunnelsEntity, in.AppID, "", "", in.FilterExpr, func(flt *filter.Filter) {
		flt.Timezone = in.Timezone
	})
	if err != nil {
		return nil, nil, err
	}
	funnel, err := c.mcpLoadFunnel(ctx, appID, in.FunnelID)
	if err != nil {
		return nil, nil, err
	}
	cadence, err := measure.GetFunnelCadenceCached(ctx, c.Deps.VK, c.Deps.RchPool, funnel, flt, in.Weeks)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get funnel cadence: %v", err)
	}
	return mcpJSONResult(cadence), nil, nil
}

func (c *Config) mcpGetFunnelStepErrors(ctx context.Context, in mcpGetFunnelStepErrorsInput) (*mcpsdk.CallToolResult, any, error) {
	funnel, flt, stepRange, err := c.mcpPrepareFunnelStep(ctx, in.AppID, in.FunnelID, in.Step, in.From, in.To, in.FilterExpr, in.SamplePercent, in.Limit, in.Offset)
	if err != nil {
		return nil, nil, err
	}
	page, err := measure.GetFunnelStepErrorsCached(ctx, c.Deps.VK, c.Deps.RchPool, funnel, flt, stepRange)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get funnel step errors: %v", err)
	}
	return mcpFunnelStepResult(funnel, stepRange, "errors", page.Results, page.SamplePercent), nil, nil
}

func (c *Config) mcpGetFunnelStepTraces(ctx context.Context, in mcpGetFunnelStepTracesInput) (*mcpsdk.CallToolResult, any, error) {
	quantile, err := mcpFunnelQuantile(in.Quantile)
	if err != nil {
		return nil, nil, err
	}
	funnel, flt, stepRange, err := c.mcpPrepareFunnelStep(ctx, in.AppID, in.FunnelID, in.Step, in.From, in.To, in.FilterExpr, in.SamplePercent, in.Limit, in.Offset)
	if err != nil {
		return nil, nil, err
	}
	page, err := measure.GetFunnelStepTracesCached(ctx, c.Deps.VK, c.Deps.RchPool, funnel, flt, stepRange, quantile)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get funnel step traces: %v", err)
	}
	return mcpFunnelStepResult(funnel, stepRange, "spans", page.Results, page.SamplePercent), nil, nil
}

func (c *Config) mcpGetFunnelStepNetwork(ctx context.Context, in mcpGetFunnelStepNetworkInput) (*mcpsdk.CallToolResult, any, error) {
	quantile, err := mcpFunnelQuantile(in.Quantile)
	if err != nil {
		return nil, nil, err
	}
	funnel, flt, stepRange, err := c.mcpPrepareFunnelStep(ctx, in.AppID, in.FunnelID, in.Step, in.From, in.To, in.FilterExpr, in.SamplePercent, in.Limit, in.Offset)
	if err != nil {
		return nil, nil, err
	}
	page, err := measure.GetFunnelStepNetworkCached(ctx, c.Deps.VK, c.Deps.RchPool, funnel, flt, stepRange, quantile)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get funnel step network requests: %v", err)
	}
	return mcpFunnelStepResult(funnel, stepRange, "endpoints", page.Results, page.SamplePercent), nil, nil
}

func (c *Config) mcpGetFunnelStepSessions(ctx context.Context, in mcpGetFunnelStepSessionsInput) (*mcpsdk.CallToolResult, any, error) {
	var converted bool
	switch in.Outcome {
	case "dropped":
	case "converted":
		converted = true
	default:
		return nil, nil, fmt.Errorf("outcome must be one of dropped or converted")
	}
	funnel, flt, stepRange, err := c.mcpPrepareFunnelStep(ctx, in.AppID, in.FunnelID, in.Step, in.From, in.To, in.FilterExpr, in.SamplePercent, in.Limit, in.Offset)
	if err != nil {
		return nil, nil, err
	}
	page, err := measure.GetFunnelStepSessionsCached(ctx, c.Deps.VK, c.Deps.RchPool, funnel, flt, stepRange, converted)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get funnel step sessions: %v", err)
	}
	return mcpFunnelStepResult(funnel, stepRange, "sessions", page.Results, page.SamplePercent), nil, nil
}

func (c *Config) mcpCreateFunnel(ctx context.Context, in mcpCreateFunnelInput) (*mcpsdk.CallToolResult, any, error) {
	appID, _, err := c.mcpResolveWriteAccess(ctx, in.AppID, *measure.ScopeFunnelAll, "funnels")
	if err != nil {
		return nil, nil, err
	}
	draft := measure.FunnelDraft{
		Name:                    in.Name,
		Steps:                   mcpFunnelSteps(in.Steps),
		ConversionWindowSeconds: in.ConversionWindowSeconds,
	}
	if err := draft.Validate(); err != nil {
		return nil, nil, err
	}
	userID, _ := UserIDFromContext(ctx)
	funnel, err := measure.CreateFunnel(ctx, c.Deps.PgPool, appID, userID, draft)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create funnel: %v", err)
	}
	return mcpJSONResult(funnel), nil, nil
}

func (c *Config) mcpUpdateFunnel(ctx context.Context, in mcpUpdateFunnelInput) (*mcpsdk.CallToolResult, any, error) {
	if in.Name == nil && in.Steps == nil && in.ConversionWindowSeconds == nil {
		return nil, nil, fmt.Errorf("give at least one of name, steps or conversion_window_seconds to change")
	}
	appID, _, err := c.mcpResolveWriteAccess(ctx, in.AppID, *measure.ScopeFunnelAll, "funnels")
	if err != nil {
		return nil, nil, err
	}
	funnel, err := c.mcpLoadFunnel(ctx, appID, in.FunnelID)
	if err != nil {
		return nil, nil, err
	}

	draft := measure.FunnelDraft{
		Name:                    funnel.Name,
		Steps:                   funnel.Steps,
		ConversionWindowSeconds: funnel.ConversionWindowSeconds,
	}
	if in.Name != nil {
		draft.Name = *in.Name
	}
	if in.Steps != nil {
		draft.Steps = mcpFunnelSteps(in.Steps)
	}
	if in.ConversionWindowSeconds != nil {
		draft.ConversionWindowSeconds = *in.ConversionWindowSeconds
	}
	if err := draft.Validate(); err != nil {
		return nil, nil, err
	}

	funnel, err = measure.UpdateFunnel(ctx, c.Deps.PgPool, appID, funnel.ID, draft)
	if errors.Is(err, measure.ErrFunnelNotFound) {
		return nil, nil, err
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to update funnel: %v", err)
	}
	return mcpJSONResult(funnel), nil, nil
}

func (c *Config) mcpDeleteFunnel(ctx context.Context, in mcpDeleteFunnelInput) (*mcpsdk.CallToolResult, any, error) {
	funnelID, err := mcpParseID(in.FunnelID, "funnel_id")
	if err != nil {
		return nil, nil, err
	}
	appID, _, err := c.mcpResolveWriteAccess(ctx, in.AppID, *measure.ScopeFunnelAll, "funnels")
	if err != nil {
		return nil, nil, err
	}
	err = measure.DeleteFunnel(ctx, c.Deps.PgPool, appID, funnelID)
	if errors.Is(err, measure.ErrFunnelNotFound) {
		return nil, nil, err
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to delete funnel: %v", err)
	}
	return mcpTextResult(`{"ok":"done"}`), nil, nil
}

func (c *Config) mcpSetFunnelPinned(ctx context.Context, in mcpSetFunnelPinnedInput) (*mcpsdk.CallToolResult, any, error) {
	if in.Pinned == nil {
		return nil, nil, fmt.Errorf("pinned is required (true to pin, false to unpin)")
	}
	funnelID, err := mcpParseID(in.FunnelID, "funnel_id")
	if err != nil {
		return nil, nil, err
	}
	appID, _, err := c.mcpResolveWriteAccess(ctx, in.AppID, *measure.ScopeFunnelAll, "funnels")
	if err != nil {
		return nil, nil, err
	}
	funnel, err := measure.SetFunnelPinned(ctx, c.Deps.PgPool, appID, funnelID, *in.Pinned)
	switch {
	case errors.Is(err, measure.ErrPinnedFunnelsFull):
		return nil, nil, fmt.Errorf("an app can have at most %d pinned funnels, unpin one to pin another", measure.MaxPinnedFunnels)
	case errors.Is(err, measure.ErrFunnelNotFound):
		return nil, nil, err
	case err != nil:
		return nil, nil, fmt.Errorf("failed to change funnel pin: %v", err)
	}
	return mcpJSONResult(funnel), nil, nil
}

func (c *Config) mcpReorderPinnedFunnels(ctx context.Context, in mcpReorderPinnedFunnelsInput) (*mcpsdk.CallToolResult, any, error) {
	if in.FunnelIDs == nil {
		return nil, nil, fmt.Errorf("funnel_ids is required")
	}
	funnelIDs := make([]uuid.UUID, len(in.FunnelIDs))
	for i, raw := range in.FunnelIDs {
		id, err := uuid.Parse(raw)
		if err != nil {
			return nil, nil, fmt.Errorf("funnel_ids has %q, which is not a valid UUID", raw)
		}
		funnelIDs[i] = id
	}
	appID, _, err := c.mcpResolveWriteAccess(ctx, in.AppID, *measure.ScopeFunnelAll, "funnels")
	if err != nil {
		return nil, nil, err
	}
	funnels, err := measure.ReorderPinnedFunnels(ctx, c.Deps.PgPool, appID, funnelIDs)
	if errors.Is(err, measure.ErrPinnedFunnelsChanged) {
		return nil, nil, fmt.Errorf("funnel_ids must hold every pinned funnel of the app once; get_pinned_funnels lists them")
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to reorder pinned funnels: %v", err)
	}
	return mcpJSONResult(funnels), nil, nil
}

// --------------------------------------------------------------------------
// Dashboard tool helpers & handlers
// --------------------------------------------------------------------------

// mcpDashboardError passes through errors whose messages tell the caller what
// to change, and adds what failed to other errors.
func mcpDashboardError(action string, err error) error {
	var specErr *measure.DashboardTileSpecError
	var filterErr *dynamicquery.ValidationError
	switch {
	case errors.Is(err, measure.ErrDashboardNotFound),
		errors.Is(err, measure.ErrDashboardTileNotFound),
		errors.Is(err, measure.ErrDashboardTileLimit),
		errors.Is(err, measure.ErrDashboardTileOverlap),
		errors.As(err, &specErr):
		return err
	case errors.As(err, &filterErr):
		return mcpFilterExprError(err)
	}
	return fmt.Errorf("failed to %s: %v", action, err)
}

func mcpDashboardTileSpec(spec map[string]any) (json.RawMessage, error) {
	if spec == nil {
		return nil, fmt.Errorf("spec is required")
	}
	return json.Marshal(spec)
}

func (c *Config) mcpCheckDashboardTileSpec(ctx context.Context, teamID, appID uuid.UUID, draft measure.DashboardTileDraft) error {
	spec, err := measure.ParseDashboardTileSpec(draft.Spec)
	if err == nil {
		_, err = measure.PrepareDashboardTileSpec(ctx, c.Deps.RchPool, teamID, appID, spec)
	}
	if err != nil {
		return mcpDashboardError("check the tile spec", err)
	}
	return nil
}

func (c *Config) mcpRunDashboardTile(ctx context.Context, teamID, appID uuid.UUID, spec measure.DashboardTileSpec, rawFrom, rawTo, timezone, filterExpr string) (*mcpsdk.CallToolResult, any, error) {
	if timezone == "" {
		return nil, nil, fmt.Errorf("timezone is required")
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return nil, nil, fmt.Errorf("timezone must be a valid IANA time zone name, got %q", timezone)
	}
	from, to, err := mcpParseTimeRangeStrings(rawFrom, rawTo)
	if err != nil {
		return nil, nil, err
	}
	if to.Before(from) {
		return nil, nil, fmt.Errorf("from cannot be later than to")
	}
	var controls *dynamicquery.ExprTree
	if filterExpr != "" {
		controls, err = filter.ParseFilterExpr(filterExpr)
		if err != nil {
			return nil, nil, mcpFilterExprError(err)
		}
	}
	result, err := measure.RunDashboardTileQuery(ctx, c.Deps.RchPool, teamID, appID, spec, controls, from, to, timezone)
	if err != nil {
		return nil, nil, mcpDashboardError("run the tile query", err)
	}
	return mcpJSONResult(result), nil, nil
}

func mcpDashboardCollections(names []string) ([]*measure.DashboardCollection, error) {
	if len(names) == 0 {
		return nil, fmt.Errorf("give the collections used by the tile's calculations")
	}
	return measure.FindDashboardCollections(names)
}

// mcpDashboardInfos omits each dashboard's preview tile, shown on dashboard
// cards on the dashboards page. If included, models may mistake that tile for
// the dashboard's only tile.
func mcpDashboardInfos(dashboards []measure.DashboardListItem) []measure.DashboardInfo {
	infos := make([]measure.DashboardInfo, len(dashboards))
	for i, dashboard := range dashboards {
		infos[i] = dashboard.DashboardInfo
	}
	return infos
}

func (c *Config) mcpGetDashboards(ctx context.Context, in mcpGetDashboardsInput) (*mcpsdk.CallToolResult, any, error) {
	if in.Offset < 0 {
		return nil, nil, fmt.Errorf("offset cannot be negative")
	}
	appID, _, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}
	dashboards, _, _, err := measure.GetDashboards(ctx, c.Deps.PgPool, appID, in.Search, mcpListLimit(in.Limit), in.Offset)
	if err != nil {
		return nil, nil, mcpDashboardError("get dashboards", err)
	}
	return mcpJSONResult(mcpDashboardInfos(dashboards)), nil, nil
}

func (c *Config) mcpGetPinnedDashboards(ctx context.Context, in mcpGetPinnedDashboardsInput) (*mcpsdk.CallToolResult, any, error) {
	appID, _, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}
	dashboards, err := measure.GetPinnedDashboards(ctx, c.Deps.PgPool, appID)
	if err != nil {
		return nil, nil, mcpDashboardError("get pinned dashboards", err)
	}
	return mcpJSONResult(mcpDashboardInfos(dashboards)), nil, nil
}

func (c *Config) mcpGetDashboard(ctx context.Context, in mcpGetDashboardInput) (*mcpsdk.CallToolResult, any, error) {
	dashboardID, err := mcpParseID(in.DashboardID, "dashboard_id")
	if err != nil {
		return nil, nil, err
	}
	appID, _, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}
	dashboard, err := measure.GetDashboard(ctx, c.Deps.PgPool, appID, dashboardID)
	if err != nil {
		return nil, nil, mcpDashboardError("get dashboard", err)
	}
	return mcpJSONResult(dashboard), nil, nil
}

func (c *Config) mcpGetDashboardCollections(ctx context.Context, in mcpGetDashboardCollectionsInput) (*mcpsdk.CallToolResult, any, error) {
	if _, _, err := c.mcpResolveAppAccess(ctx, in.AppID); err != nil {
		return nil, nil, err
	}
	return mcpJSONResult(measure.ListDashboardCollections()), nil, nil
}

func (c *Config) mcpGetDashboardFields(ctx context.Context, in mcpGetDashboardFieldsInput) (*mcpsdk.CallToolResult, any, error) {
	collections, err := mcpDashboardCollections(in.Collections)
	if err != nil {
		return nil, nil, err
	}
	appID, teamID, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}
	fields, truncated, err := measure.GetDashboardTileFields(ctx, c.Deps.RchPool, teamID, appID, collections, in.Names, in.Search, gin.Mode() == gin.ReleaseMode, gin.Mode() == gin.DebugMode)
	if err != nil {
		return nil, nil, mcpDashboardError("get dashboard fields", err)
	}
	return mcpJSONResult(map[string]any{
		"fields":                  fields,
		"field_groups":            measure.DashboardTileFieldGroups(fields),
		"custom_fields_truncated": truncated,
		"name_errors":             measure.DashboardPrefixNameErrors(collections, in.Names),
	}), nil, nil
}

func (c *Config) mcpGetDashboardFieldValues(ctx context.Context, in mcpGetDashboardFieldValuesInput) (*mcpsdk.CallToolResult, any, error) {
	collections, err := mcpDashboardCollections(in.Collections)
	if err != nil {
		return nil, nil, err
	}
	if in.Field == "" {
		return nil, nil, fmt.Errorf("field is required")
	}
	limit := in.Limit
	if limit <= 0 {
		limit = dynamicquery.DefaultValueLimit
	}
	if limit > dynamicquery.MaxValueLimit {
		return nil, nil, fmt.Errorf("limit cannot be more than %d", dynamicquery.MaxValueLimit)
	}
	appID, teamID, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}
	valueList, err := measure.SuggestDashboardTileFieldValues(ctx, c.Deps.RchPool, teamID, appID, collections, in.Field, dynamicquery.ValueRequest{Search: in.Search, Limit: limit}, gin.Mode() == gin.ReleaseMode, gin.Mode() == gin.DebugMode)
	if err != nil {
		return nil, nil, mcpDashboardError("get dashboard field values", err)
	}
	return mcpJSONResult(map[string]any{
		"values":    valueList.Values,
		"truncated": valueList.Truncated,
	}), nil, nil
}

func (c *Config) mcpGetDashboardTileData(ctx context.Context, in mcpGetDashboardTileDataInput) (*mcpsdk.CallToolResult, any, error) {
	dashboardID, err := mcpParseID(in.DashboardID, "dashboard_id")
	if err != nil {
		return nil, nil, err
	}
	tileID, err := mcpParseID(in.TileID, "tile_id")
	if err != nil {
		return nil, nil, err
	}
	appID, teamID, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}
	tile, err := measure.GetDashboardTile(ctx, c.Deps.PgPool, appID, dashboardID, tileID)
	if err != nil {
		return nil, nil, mcpDashboardError("get tile", err)
	}
	return c.mcpRunDashboardTile(ctx, teamID, appID, tile.Spec, in.From, in.To, in.Timezone, in.FilterExpr)
}

func (c *Config) mcpPreviewDashboardQuery(ctx context.Context, in mcpPreviewDashboardQueryInput) (*mcpsdk.CallToolResult, any, error) {
	text, err := mcpDashboardTileSpec(in.Spec)
	if err != nil {
		return nil, nil, err
	}
	spec, err := measure.ParseDashboardTileSpec(text)
	if err != nil {
		return nil, nil, err
	}
	appID, teamID, err := c.mcpResolveAppAccess(ctx, in.AppID)
	if err != nil {
		return nil, nil, err
	}
	return c.mcpRunDashboardTile(ctx, teamID, appID, spec, in.From, in.To, in.Timezone, in.FilterExpr)
}

func (c *Config) mcpCreateDashboard(ctx context.Context, in mcpCreateDashboardInput) (*mcpsdk.CallToolResult, any, error) {
	appID, _, err := c.mcpResolveWriteAccess(ctx, in.AppID, *measure.ScopeDashboardAll, "dashboards")
	if err != nil {
		return nil, nil, err
	}
	draft := measure.DashboardDraft{Name: in.Name, Description: in.Description}
	if err := draft.Validate(); err != nil {
		return nil, nil, err
	}
	userID, _ := UserIDFromContext(ctx)
	dashboard, err := measure.CreateDashboard(ctx, c.Deps.PgPool, appID, userID, draft)
	if err != nil {
		return nil, nil, mcpDashboardError("create dashboard", err)
	}
	return mcpJSONResult(dashboard), nil, nil
}

func (c *Config) mcpUpdateDashboard(ctx context.Context, in mcpUpdateDashboardInput) (*mcpsdk.CallToolResult, any, error) {
	if in.Name == nil && in.Description == nil {
		return nil, nil, fmt.Errorf("give at least one of name or description")
	}
	dashboardID, err := mcpParseID(in.DashboardID, "dashboard_id")
	if err != nil {
		return nil, nil, err
	}
	appID, _, err := c.mcpResolveWriteAccess(ctx, in.AppID, *measure.ScopeDashboardAll, "dashboards")
	if err != nil {
		return nil, nil, err
	}
	dashboard, err := measure.GetDashboard(ctx, c.Deps.PgPool, appID, dashboardID)
	if err != nil {
		return nil, nil, mcpDashboardError("get dashboard", err)
	}

	draft := measure.DashboardDraft{Name: dashboard.Name, Description: dashboard.Description}
	if in.Name != nil {
		draft.Name = *in.Name
	}
	if in.Description != nil {
		draft.Description = *in.Description
	}
	if err := draft.Validate(); err != nil {
		return nil, nil, err
	}

	dashboard, err = measure.UpdateDashboard(ctx, c.Deps.PgPool, appID, dashboardID, draft)
	if err != nil {
		return nil, nil, mcpDashboardError("update dashboard", err)
	}
	return mcpJSONResult(dashboard), nil, nil
}

func (c *Config) mcpDeleteDashboard(ctx context.Context, in mcpDeleteDashboardInput) (*mcpsdk.CallToolResult, any, error) {
	dashboardID, err := mcpParseID(in.DashboardID, "dashboard_id")
	if err != nil {
		return nil, nil, err
	}
	appID, _, err := c.mcpResolveWriteAccess(ctx, in.AppID, *measure.ScopeDashboardAll, "dashboards")
	if err != nil {
		return nil, nil, err
	}
	if err := measure.DeleteDashboard(ctx, c.Deps.PgPool, appID, dashboardID); err != nil {
		return nil, nil, mcpDashboardError("delete dashboard", err)
	}
	return mcpTextResult(`{"ok":"done"}`), nil, nil
}

func (c *Config) mcpSetDashboardPinned(ctx context.Context, in mcpSetDashboardPinnedInput) (*mcpsdk.CallToolResult, any, error) {
	if in.Pinned == nil {
		return nil, nil, fmt.Errorf("pinned is required (true to pin, false to unpin)")
	}
	dashboardID, err := mcpParseID(in.DashboardID, "dashboard_id")
	if err != nil {
		return nil, nil, err
	}
	appID, _, err := c.mcpResolveWriteAccess(ctx, in.AppID, *measure.ScopeDashboardAll, "dashboards")
	if err != nil {
		return nil, nil, err
	}
	dashboard, err := measure.SetDashboardPinned(ctx, c.Deps.PgPool, appID, dashboardID, *in.Pinned)
	if errors.Is(err, measure.ErrPinnedDashboardsFull) {
		return nil, nil, fmt.Errorf("an app can have at most %d pinned dashboards, unpin one to pin another", measure.MaxPinnedDashboards)
	}
	if err != nil {
		return nil, nil, mcpDashboardError("change dashboard pin", err)
	}
	return mcpJSONResult(dashboard), nil, nil
}

func (c *Config) mcpReorderPinnedDashboards(ctx context.Context, in mcpReorderPinnedDashboardsInput) (*mcpsdk.CallToolResult, any, error) {
	if in.DashboardIDs == nil {
		return nil, nil, fmt.Errorf("dashboard_ids is required")
	}
	dashboardIDs := make([]uuid.UUID, len(in.DashboardIDs))
	for i, raw := range in.DashboardIDs {
		id, err := uuid.Parse(raw)
		if err != nil {
			return nil, nil, fmt.Errorf("dashboard_ids has %q, which is not a valid UUID", raw)
		}
		dashboardIDs[i] = id
	}
	appID, _, err := c.mcpResolveWriteAccess(ctx, in.AppID, *measure.ScopeDashboardAll, "dashboards")
	if err != nil {
		return nil, nil, err
	}
	dashboards, err := measure.ReorderPinnedDashboards(ctx, c.Deps.PgPool, appID, dashboardIDs)
	if errors.Is(err, measure.ErrPinnedDashboardsChanged) {
		return nil, nil, fmt.Errorf("dashboard_ids must hold every pinned dashboard of the app once; get_pinned_dashboards lists them")
	}
	if err != nil {
		return nil, nil, mcpDashboardError("reorder pinned dashboards", err)
	}
	return mcpJSONResult(mcpDashboardInfos(dashboards)), nil, nil
}

func (c *Config) mcpCreateDashboardTile(ctx context.Context, in mcpCreateDashboardTileInput) (*mcpsdk.CallToolResult, any, error) {
	dashboardID, err := mcpParseID(in.DashboardID, "dashboard_id")
	if err != nil {
		return nil, nil, err
	}
	spec, err := mcpDashboardTileSpec(in.Spec)
	if err != nil {
		return nil, nil, err
	}
	appID, teamID, err := c.mcpResolveWriteAccess(ctx, in.AppID, *measure.ScopeDashboardAll, "dashboards")
	if err != nil {
		return nil, nil, err
	}

	tile := measure.NewDashboardTile{
		DashboardTileDraft: measure.DashboardTileDraft{Name: in.Name, Description: in.Description, Spec: spec},
	}
	if in.Layout != nil {
		tile.Layout = &measure.DashboardTileLayout{X: in.Layout.X, Y: in.Layout.Y, W: in.Layout.W, H: in.Layout.H}
	}
	if err := tile.Validate(); err != nil {
		return nil, nil, err
	}
	if err := c.mcpCheckDashboardTileSpec(ctx, teamID, appID, tile.DashboardTileDraft); err != nil {
		return nil, nil, err
	}

	created, err := measure.CreateDashboardTile(ctx, c.Deps.PgPool, appID, dashboardID, tile)
	if err != nil {
		return nil, nil, mcpDashboardError("create tile", err)
	}
	return mcpJSONResult(created), nil, nil
}

func (c *Config) mcpUpdateDashboardTile(ctx context.Context, in mcpUpdateDashboardTileInput) (*mcpsdk.CallToolResult, any, error) {
	if in.Name == nil && in.Description == nil && in.Spec == nil {
		return nil, nil, fmt.Errorf("give at least one of name, description or spec")
	}
	dashboardID, err := mcpParseID(in.DashboardID, "dashboard_id")
	if err != nil {
		return nil, nil, err
	}
	tileID, err := mcpParseID(in.TileID, "tile_id")
	if err != nil {
		return nil, nil, err
	}
	appID, teamID, err := c.mcpResolveWriteAccess(ctx, in.AppID, *measure.ScopeDashboardAll, "dashboards")
	if err != nil {
		return nil, nil, err
	}
	tile, err := measure.GetDashboardTile(ctx, c.Deps.PgPool, appID, dashboardID, tileID)
	if err != nil {
		return nil, nil, mcpDashboardError("get tile", err)
	}

	currentSpec, err := json.Marshal(tile.Spec)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read the tile spec: %v", err)
	}
	draft := measure.DashboardTileDraft{Name: tile.Name, Description: tile.Description, Spec: currentSpec}
	if in.Name != nil {
		draft.Name = *in.Name
	}
	if in.Description != nil {
		draft.Description = *in.Description
	}
	if in.Spec != nil {
		if draft.Spec, err = mcpDashboardTileSpec(in.Spec); err != nil {
			return nil, nil, err
		}
	}
	if err := draft.Validate(); err != nil {
		return nil, nil, err
	}
	if err := c.mcpCheckDashboardTileSpec(ctx, teamID, appID, draft); err != nil {
		return nil, nil, err
	}

	tile, err = measure.UpdateDashboardTile(ctx, c.Deps.PgPool, appID, dashboardID, tileID, draft)
	if err != nil {
		return nil, nil, mcpDashboardError("update tile", err)
	}
	return mcpJSONResult(tile), nil, nil
}

func (c *Config) mcpDeleteDashboardTile(ctx context.Context, in mcpDeleteDashboardTileInput) (*mcpsdk.CallToolResult, any, error) {
	dashboardID, err := mcpParseID(in.DashboardID, "dashboard_id")
	if err != nil {
		return nil, nil, err
	}
	tileID, err := mcpParseID(in.TileID, "tile_id")
	if err != nil {
		return nil, nil, err
	}
	appID, _, err := c.mcpResolveWriteAccess(ctx, in.AppID, *measure.ScopeDashboardAll, "dashboards")
	if err != nil {
		return nil, nil, err
	}
	if err := measure.DeleteDashboardTile(ctx, c.Deps.PgPool, appID, dashboardID, tileID); err != nil {
		return nil, nil, mcpDashboardError("delete tile", err)
	}
	return mcpTextResult(`{"ok":"done"}`), nil, nil
}

func (c *Config) mcpSetDashboardLayout(ctx context.Context, in mcpSetDashboardLayoutInput) (*mcpsdk.CallToolResult, any, error) {
	if in.Tiles == nil {
		return nil, nil, fmt.Errorf("tiles is required")
	}
	dashboardID, err := mcpParseID(in.DashboardID, "dashboard_id")
	if err != nil {
		return nil, nil, err
	}
	layout := measure.DashboardLayout{Tiles: make([]measure.DashboardTilePosition, len(in.Tiles))}
	for i, tile := range in.Tiles {
		id, err := uuid.Parse(tile.TileID)
		if err != nil {
			return nil, nil, fmt.Errorf("tiles has the tile_id %q, which is not a valid UUID", tile.TileID)
		}
		layout.Tiles[i] = measure.DashboardTilePosition{
			ID:                  id,
			DashboardTileLayout: measure.DashboardTileLayout{X: tile.X, Y: tile.Y, W: tile.W, H: tile.H},
		}
	}
	if err := layout.Validate(); err != nil {
		return nil, nil, err
	}
	appID, _, err := c.mcpResolveWriteAccess(ctx, in.AppID, *measure.ScopeDashboardAll, "dashboards")
	if err != nil {
		return nil, nil, err
	}
	dashboard, err := measure.SetDashboardLayout(ctx, c.Deps.PgPool, appID, dashboardID, layout)
	if errors.Is(err, measure.ErrDashboardLayoutTiles) {
		return nil, nil, fmt.Errorf("tiles must include every tile of the dashboard exactly once; get_dashboard lists them")
	}
	if err != nil {
		return nil, nil, mcpDashboardError("save dashboard layout", err)
	}
	return mcpJSONResult(dashboard), nil, nil
}

// presignConfig builds the storage config event.PreSignURL needs from the
// process config.
func presignConfig(deps *server.Deps) event.PreSignConfig {
	return event.PreSignConfig{
		IsCloud:                    deps.Config.IsCloud(),
		AWSEndpoint:                deps.Config.AWSEndpoint,
		AttachmentsBucket:          deps.Config.AttachmentsBucket,
		AttachmentsBucketRegion:    deps.Config.AttachmentsBucketRegion,
		AttachmentsAccessKey:       deps.Config.AttachmentsAccessKey,
		AttachmentsSecretAccessKey: deps.Config.AttachmentsSecretAccessKey,
		AttachmentOrigin:           deps.Config.AttachmentOrigin,
		Origin:                     deps.Config.AgentOrigin,
	}
}
