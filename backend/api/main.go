package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"backend/api/handlers"
	"backend/api/server"
	"backend/api/slackwebhook"
	"backend/libs/concur"
	"backend/libs/healthcheck"
	"backend/libs/inet"
	"backend/libs/middleware"
	"backend/libs/posthog"

	"github.com/gin-gonic/gin"

	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
)

func main() {
	healthcheck.Run("8080")
	config := server.NewConfig()
	deps := server.Connect(config)
	producer := server.NewAgentEventsProducer(config)

	defer deps.PgPool.Close()
	if deps.VK != nil {
		defer deps.VK.Close()
	}
	if producer != nil {
		defer producer.Close()
	}

	// Close ClickHouse connection pool at shutdown
	defer func() {
		if err := deps.ChPool.Close(); err != nil {
			log.Fatalf("Unable to close clickhouse connection: %v", err)
		}

		if err := deps.RchPool.Close(); err != nil {
			log.Fatalf("Unable to close clickhouse readonly connection: %v", err)
		}
	}()

	// Close geo ip database at shutdown
	defer func() {
		if err := inet.Close(); err != nil {
			log.Fatalf("Unable to close geo ip db: %v", err)
		}
	}()

	r := gin.Default()

	// Handlers bound to the process infrastructure; their methods are the
	// HTTP route handlers and middleware registered below.
	hdl := handlers.New(deps)
	sh := slackwebhook.New(deps, producer)

	closeTracer := server.InitTracing(config)
	// Close OTel tracer
	defer func() {
		if err := closeTracer(context.Background()); err != nil {
			log.Fatalf("Unable to close OTel tracer: %v", err)
		}
	}()

	r.Use(otelgin.Middleware(config.OtelServiceName))
	r.Use(middleware.CaptureRequest())
	r.Use(middleware.CapturePanic())
	r.Use(middleware.CaptureErrorBody())

	// health check
	r.GET("/ping", func(c *gin.Context) {
		c.String(http.StatusOK, "pong")
	})

	// ask well-behaved crawlers not to fetch any route in this service
	r.GET("/robots.txt", func(c *gin.Context) {
		c.String(http.StatusOK, "User-agent: *\nDisallow: /\n")
	})

	// SDK routes
	r.PUT("/events", hdl.ValidateAPIKey(), hdl.PutEvents)
	r.PUT("/builds", hdl.ValidateAPIKey(), hdl.PutBuilds)
	r.GET("/config", hdl.ValidateAPIKey(), hdl.GetConfigForSdk)

	// Proxy routes
	r.GET("/proxy/attachments", hdl.ProxyAttachment)
	r.PUT("/proxy/attachments", hdl.ProxyAttachment)
	if !config.IsCloud() {
		r.PUT("/proxy/symbols", hdl.ProxySymbol)
	}

	// Auth routes
	auth := r.Group("/auth")
	{
		auth.POST("github", hdl.SigninGitHub)
		auth.POST("google", hdl.SigninGoogle)
		auth.POST("validateInvite", hdl.ValidateInvite)
		auth.POST("refresh", hdl.ValidateRefreshToken(), hdl.RefreshToken)
		auth.GET("session", hdl.ValidateAccessToken(), hdl.GetAuthSession)
		auth.DELETE("signout", hdl.ValidateRefreshToken(), hdl.Signout)
	}

	// Dashboard routes
	apps := r.Group("/apps", hdl.ValidateAccessToken())
	{
		apps.GET(":id/metrics", hdl.GetAppMetrics)
		apps.GET(":id/health/plots/instances", hdl.GetHealthOverviewPlotInstances)

		// errors
		apps.GET(":id/errorGroups", hdl.GetErrorOverview)
		apps.GET(":id/errorGroups/plots/instances", hdl.GetErrorOverviewPlotInstances)
		apps.GET(":id/errorGroups/:errorGroupId", hdl.GetErrorGroup)
		apps.GET(":id/errorGroups/:errorGroupId/errors", hdl.GetErrorDetailErrors)
		apps.GET(":id/errorGroups/:errorGroupId/path", hdl.GetErrorGroupCommonPath)
		apps.GET(":id/errorGroups/:errorGroupId/plots/instances", hdl.GetErrorDetailPlotInstances)
		apps.GET(":id/errorGroups/:errorGroupId/plots/distribution", hdl.GetErrorDetailAttributeDistribution)
		apps.GET(":id/errorGroups/:errorGroupId/plots/distribution/:attribute", hdl.GetErrorDetailSingleAttributeDistribution)

		// sessions
		apps.GET(":id/sessions", hdl.GetSessionsOverview)
		apps.GET(":id/sessions/:sessionId", hdl.GetSession)
		apps.GET(":id/sessions/plots/instances", hdl.GetSessionsOverviewPlotInstances)

		// memory
		apps.GET(":id/memory/plots/usage", hdl.GetMemoryUsagePlot)
		apps.GET(":id/memory/plots/breakdown", hdl.GetMemoryUsageBreakdown)
		apps.GET(":id/memory/sessions/highUsage", hdl.GetHighMemoryUsageSessions)

		// profiles
		apps.GET(":id/profiles", hdl.GetProfilesOverview)

		// devices
		apps.GET(":id/devices/sessions", hdl.GetDevicesSessions)
		apps.GET(":id/devices/plots/sessions", hdl.GetDevicesSessionsPlot)
		apps.GET(":id/devices/errors", hdl.GetDevicesErrors)
		apps.GET(":id/devices/launches", hdl.GetDevicesLaunches)
		apps.GET(":id/devices/spans", hdl.GetDevicesSpans)
		apps.GET(":id/devices/memory", hdl.GetDevicesMemory)

		// spans & traces
		apps.GET(":id/spans/names", hdl.GetSpanNames)
		apps.GET(":id/spans", hdl.GetSpansForSpanName)
		apps.GET(":id/spans/plots/metrics", hdl.GetMetricsPlotForSpanName)
		apps.GET(":id/traces/:traceId", hdl.GetTrace)

		// bug reports
		apps.GET(":id/bugReports", hdl.GetBugReportsOverview)
		apps.GET(":id/bugReports/plots/instances", hdl.GetBugReportsInstancesPlot)
		apps.GET(":id/bugReports/:bugReportId", hdl.GetBugReport)
		apps.PATCH(":id/bugReports/:bugReportId", hdl.UpdateBugReportStatus)

		// alerts
		apps.GET(":id/alerts", hdl.GetAlertsOverview)

		// funnels
		apps.GET(":id/funnels", hdl.GetFunnels)
		apps.POST(":id/funnels", hdl.CreateFunnel)
		apps.GET(":id/funnels/events", hdl.SuggestFunnelEventNames)
		apps.GET(":id/funnels/pinned", hdl.GetPinnedFunnels)
		apps.PUT(":id/funnels/pinned", hdl.ReorderPinnedFunnels)
		apps.GET(":id/funnels/:funnelId", hdl.GetFunnel)
		apps.PATCH(":id/funnels/:funnelId", hdl.UpdateFunnel)
		apps.DELETE(":id/funnels/:funnelId", hdl.DeleteFunnel)
		apps.GET(":id/funnels/:funnelId/conversion", hdl.GetFunnelConversion)
		apps.GET(":id/funnels/:funnelId/trend", hdl.GetFunnelTrend)
		apps.GET(":id/funnels/:funnelId/cadence", hdl.GetFunnelCadence)
		apps.GET(":id/funnels/:funnelId/errors", hdl.GetFunnelStepErrors)
		apps.GET(":id/funnels/:funnelId/traces", hdl.GetFunnelStepTraces)
		apps.GET(":id/funnels/:funnelId/network", hdl.GetFunnelStepNetwork)
		apps.GET(":id/funnels/:funnelId/sessions", hdl.GetFunnelStepSessions)
		apps.PUT(":id/funnels/:funnelId/pin", hdl.PinFunnel)
		apps.DELETE(":id/funnels/:funnelId/pin", hdl.UnpinFunnel)

		// dashboards
		apps.GET(":id/dashboards", hdl.GetDashboards)
		apps.POST(":id/dashboards", hdl.CreateDashboard)
		apps.GET(":id/dashboards/pinned", hdl.GetPinnedDashboards)
		apps.PUT(":id/dashboards/pinned", hdl.ReorderPinnedDashboards)
		apps.POST(":id/dashboards/query", hdl.PreviewDashboardQuery)
		apps.GET(":id/dashboards/collections", hdl.GetDashboardCollections)
		apps.GET(":id/dashboards/fields", hdl.GetDashboardFields)
		apps.GET(":id/dashboards/fields/values", hdl.GetDashboardFieldValues)
		apps.GET(":id/dashboards/:dashboardId", hdl.GetDashboard)
		apps.PATCH(":id/dashboards/:dashboardId", hdl.UpdateDashboard)
		apps.DELETE(":id/dashboards/:dashboardId", hdl.DeleteDashboard)
		apps.PUT(":id/dashboards/:dashboardId/pin", hdl.PinDashboard)
		apps.DELETE(":id/dashboards/:dashboardId/pin", hdl.UnpinDashboard)
		apps.PUT(":id/dashboards/:dashboardId/layout", hdl.SetDashboardLayout)
		apps.POST(":id/dashboards/:dashboardId/tiles", hdl.CreateDashboardTile)
		apps.PATCH(":id/dashboards/:dashboardId/tiles/:tileId", hdl.UpdateDashboardTile)
		apps.DELETE(":id/dashboards/:dashboardId/tiles/:tileId", hdl.DeleteDashboardTile)
		apps.GET(":id/dashboards/:dashboardId/tiles/:tileId/data", hdl.GetDashboardTileData)

		// journeys
		apps.GET(":id/journey", hdl.GetJourney)
		apps.GET(":id/journey/path", hdl.GetJourneyPathUsers)
		apps.GET(":id/journey/errors", hdl.GetJourneyErrors)
		apps.GET(":id/journey/traces", hdl.GetJourneyTraces)
		apps.GET(":id/journey/network", hdl.GetJourneyNetwork)
		apps.GET(":id/journey/sessions", hdl.GetJourneySessions)

		// threshold preferences
		apps.GET(":id/thresholdPrefs", hdl.GetAppThresholdPrefs)
		apps.PATCH(":id/thresholdPrefs", hdl.UpdateAppThresholdPrefs)

		// builds
		apps.GET(":id/builds", hdl.GetBuilds)
		apps.GET(":id/builds/:buildFileId/download", hdl.DownloadBuildFile)

		// filters
		apps.GET(":id/filters/keys", hdl.GetFilterKeys)
		apps.GET(":id/filters/values", hdl.GetFilterValues)

		// app management
		apps.GET(":id/config", hdl.GetConfig)
		apps.PATCH(":id/config", hdl.PatchConfig)
		apps.GET(":id/config/history", hdl.GetConfigHistory)
		apps.GET(":id/retention", hdl.GetAppRetention)
		apps.PATCH(":id/retention", hdl.UpdateAppRetention)

		// network requests
		apps.GET(":id/networkRequests/endpoints", hdl.GetNetworkRequestsEndpoints)
		apps.GET(":id/networkRequests/trends", hdl.GetNetworkRequestsTrends)
		apps.GET(":id/networkRequests/plots/statusCodes", hdl.GetNetworkStatusCodesPlot)
		apps.GET(":id/networkRequests/plots/endpointStatusCodes", hdl.GetNetworkEndpointStatusCodesPlot)
		apps.GET(":id/networkRequests/plots/latency", hdl.GetNetworkEndpointLatencyPlot)
		apps.GET(":id/networkRequests/plots/timeline", hdl.GetNetworkEndpointTimelinePlot)

		// misc
		apps.PATCH(":id/rename", hdl.RenameApp)
		apps.PATCH(":id/apiKey", hdl.RotateApiKey)
	}

	teams := r.Group("/teams", hdl.ValidateAccessToken())
	{
		teams.POST("", hdl.CreateTeam)
		teams.GET("", hdl.GetTeams)
		teams.GET(":id/apps", hdl.GetTeamApps)
		teams.GET(":id/apps/:appId", hdl.GetTeamApp)
		teams.POST(":id/apps", hdl.CreateApp)
		teams.GET(":id/invites", hdl.GetValidTeamInvites)
		teams.POST(":id/invite", hdl.InviteMembers)
		teams.PATCH(":id/invite/:inviteId", hdl.ResendInvite)
		teams.DELETE(":id/invite/:inviteId", hdl.RemoveInvite)
		teams.PATCH(":id/rename", hdl.RenameTeam)
		teams.PATCH(":id/members/:memberId/role", hdl.ChangeMemberRole)
		teams.GET(":id/authz", hdl.GetAuthzRoles)
		teams.GET(":id/members", hdl.GetTeamMembers)
		teams.DELETE(":id/members/:memberId", hdl.RemoveTeamMember)
		teams.GET(":id/usage", hdl.GetUsage)
		teams.GET(":id/slack", hdl.GetTeamSlack)
		teams.DELETE(":id/slack", hdl.DeleteTeamSlack)
		teams.GET(":id/slack/connect-url", hdl.CreateTeamSlackConnectURL)
		teams.PATCH(":id/slack/status", hdl.UpdateTeamSlackStatus)
		teams.POST(":id/slack/test", hdl.SendTestSlackAlert)
		teams.GET(":id/billing/info", hdl.GetTeamBilling)
		teams.PATCH(":id/billing/checkout", hdl.CreateCheckoutSession)
		teams.PATCH(":id/billing/downgrade", hdl.CancelAndDowngradeToFreePlan)
		teams.PATCH(":id/billing/undo-downgrade", hdl.UndoDowngradeToFreePlan)
		teams.POST(":id/billing/portal", hdl.CreateCustomerPortalSession)
	}

	// Preferences
	prefs := r.Group("/prefs", hdl.ValidateAccessToken())
	{
		prefs.GET("notifPrefs", hdl.GetNotifPrefs)
		prefs.PATCH("notifPrefs", hdl.UpdateNotifPrefs)
	}

	slack := r.Group("/slack")
	{
		slack.POST("/connect", hdl.ConnectTeamSlack)
		slack.POST("/events", sh.HandleSlackEvents)
	}

	autumn := r.Group("/autumn")
	{
		autumn.POST("/webhook", hdl.HandleAutumnWebhook)
	}

	// The MCP endpoints live in the agent service. Clients still pointing
	// here get an error that says where to go, instead of a plain 404.
	mcpMoved := func(c *gin.Context) {
		msg := "The Measure MCP server has moved"
		if config.AgentOrigin != "" {
			msg = fmt.Sprintf("%s to %s/mcp", msg, config.AgentOrigin)
		}
		msg += ". Update your MCP client's server URL and re-authenticate."
		c.JSON(http.StatusGone, gin.H{"error": msg})
	}
	r.GET("/.well-known/oauth-authorization-server", mcpMoved)
	r.POST("/oauth/register", mcpMoved)
	r.GET("/oauth/authorize", mcpMoved)
	r.POST("/mcp/auth/callback", mcpMoved)
	r.POST("/oauth/token", mcpMoved)
	r.POST("/mcp", mcpMoved)
	r.GET("/mcp", mcpMoved)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	srv := &http.Server{
		Addr:    ":" + port,
		Handler: r,
	}

	// Run server in a goroutine
	go func() {
		fmt.Printf("Listening and serving HTTP on %s\n", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Printf("Failed to listen and serve on %s\n", srv.Addr)
		}
	}()

	// Listen for shutdown signals
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	fmt.Println("Shutting down API service...")

	shutdownTimeout := 9 * time.Second
	if gin.Mode() == gin.DebugMode {
		shutdownTimeout = 0 * time.Second
	}

	// Graceful shutdown with timeout
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		fmt.Printf("Failed to gracefully shutdown server: %v\n", err)
	}

	// Wait for all background tasks
	fmt.Println("Waiting for background tasks...")
	concur.GlobalWg.Wait()

	// Flush PostHog after background tasks settle so any events they enqueue
	// during shutdown still get delivered.
	posthog.Close()
}
