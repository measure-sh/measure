import { beforeEach, describe, expect, it } from "@jest/globals";

// Mock posthog (imported transitively by api_client)
jest.mock("posthog-js", () => ({
  __esModule: true,
  default: { reset: jest.fn(), capture: jest.fn() },
}));

// Mock api_client.apiClient.fetch so api_calls functions don't touch the
// network. Each test stages its own response via `mockApiClientFetch`.
const mockApiClientFetch = jest.fn();
jest.mock("@/app/api/api_client", () => ({
  __esModule: true,
  apiClient: {
    fetch: (...args: any[]) => mockApiClientFetch(...args),
  },
  ApiClient: class {},
}));

// Full-page navigation goes through the navigation module because jsdom's
// window.location can't be stubbed; mock it to observe the download redirect.
jest.mock("@/app/utils/navigation", () => ({
  navigateTo: jest.fn(),
  reloadPage: jest.fn(),
}));

import {
  changeAppApiKeyFromServer,
  changeAppNameFromServer,
  changeRoleFromServer,
  changeTeamNameFromServer,
  createAppFromServer,
  createDashboardFromServer,
  createDashboardTileFromServer,
  createFunnelFromServer,
  createTeamFromServer,
  deleteDashboardFromServer,
  deleteDashboardTileFromServer,
  deleteFunnelFromServer,
  downgradeToFreeFromServer,
  downloadBuildFile,
  undoDowngradeFromServer,
  fetchAlertsOverviewFromServer,
  fetchAppRetentionFromServer,
  fetchAppsFromServer,
  fetchAppThresholdPrefsFromServer,
  fetchAuthzAndMembersFromServer,
  fetchBillingInfoFromServer,
  fetchBugReportFromServer,
  fetchBugReportsOverviewFromServer,
  fetchBugReportsOverviewPlotFromServer,
  fetchBuildsFromServer,
  fetchErrorGroupCommonPathFromServer,
  fetchErrorsDetailsFromServer,
  fetchErrorsDetailsPlotFromServer,
  fetchErrorsAttributeDistributionPlotFromServer,
  fetchErrorsDistributionPlotFromServer,
  fetchErrorsOverviewFromServer,
  fetchErrorsOverviewPlotFromServer,
  fetchCheckoutSessionFromServer,
  fetchCustomerPortalUrlFromServer,
  fetchDashboardFromServer,
  fetchDashboardsFromServer,
  fetchDashboardTileDataFromServer,
  fetchPinnedDashboardsFromServer,
  fetchTileCollectionsFromServer,
  fetchTileFieldsFromServer,
  fetchTileFieldValuesFromServer,
  fetchTileQueryPreviewFromServer,
  fetchFunnelConversionFromServer,
  fetchFilterKeys,
  fetchFunnelEventNamesFromServer,
  fetchFunnelFromServer,
  fetchFunnelsFromServer,
  fetchFunnelStepErrorsFromServer,
  fetchFunnelStepNetworkFromServer,
  fetchFunnelStepTracesFromServer,
  fetchFunnelTrendFromServer,
  fetchHighMemoryUsageSessionsFromServer,
  fetchJourneyFromServer,
  fetchJourneyErrorsFromServer,
  fetchJourneyNetworkFromServer,
  fetchJourneySessionsFromServer,
  fetchJourneyTracesFromServer,
  fetchJourneyPathUsersFromServer,
  fetchMemoryUsageBreakdownFromServer,
  fetchMemoryUsagePlotFromServer,
  fetchMetricsFromServer,
  fetchNetworkEndpointStatusCodesPlotFromServer,
  fetchNetworkLatencyPlotFromServer,
  fetchNetworkStatusCodesPlotFromServer,
  fetchNetworkEndpointsFromServer,
  fetchNetworkTimelinePlotFromServer,
  fetchNetworkTrendsFromServer,
  fetchNotifPrefsFromServer,
  fetchPendingInvitesFromServer,
  fetchPinnedFunnelsFromServer,
  fetchProfilesFromServer,
  fetchRootSpanNamesFromServer,
  fetchSdkConfigFromServer,
  fetchAppHealthPlotFromServer,
  fetchSessionReplayFromServer,
  fetchSessionReplayOverviewFromServer,
  fetchSessionReplayOverviewPlotFromServer,
  fetchSpanMetricsPlotFromServer,
  fetchSpansFromServer,
  fetchTeamsFromServer,
  fetchTeamSlackConnectUrlFromServer,
  fetchTeamSlackStatusFromServer,
  fetchTraceFromServer,
  fetchUsageFromServer,
  inviteMemberFromServer,
  removeMemberFromServer,
  removePendingInviteFromServer,
  reorderPinnedDashboardsFromServer,
  reorderPinnedFunnelsFromServer,
  saveDashboardLayoutFromServer,
  setDashboardPinnedFromServer,
  tileCollections,
  updateDashboardFromServer,
  updateDashboardTileFromServer,
  resendPendingInviteFromServer,
  SdkConfig,
  sendTestSlackAlertFromServer,
  setFunnelPinnedFromServer,
  updateAppRetentionFromServer,
  updateAppThresholdPrefsFromServer,
  updateBugReportStatusFromServer,
  updateFunnelFromServer,
  updateNotifPrefsFromServer,
  updateSdkConfigFromServer,
  updateTeamSlackStatusFromServer,
  validateInvitesFromServer,
} from "@/app/api/api_calls";
import { ApiError, RequestError } from "@/app/api/api_error";

jest.spyOn(console, "log").mockImplementation(() => {});
jest.spyOn(console, "error").mockImplementation(() => {});

// ---- Helpers ------------------------------------------------------------

function mockResponse(
  ok: boolean,
  status: number,
  body: any = {},
): { ok: boolean; status: number; json: () => Promise<any> } {
  return {
    ok,
    status,
    json: async () => body,
  };
}

function successResponse(body: any = {}) {
  return mockResponse(true, 200, body);
}

function errorResponse(status: number = 500, body: any = {}) {
  return mockResponse(false, status, body);
}

const isoFrom = "2026-04-01T00:00:00.000Z";
const isoTo = "2026-04-10T00:00:00.000Z";

// Resolve the most recent fetch call's URL as a string, regardless of
// whether apiClient.fetch was called with a string, URL, or Request.
function lastFetchUrl(): string {
  const call =
    mockApiClientFetch.mock.calls[mockApiClientFetch.mock.calls.length - 1];
  return String(call[0]);
}

function lastFetchOpts(): any {
  const call =
    mockApiClientFetch.mock.calls[mockApiClientFetch.mock.calls.length - 1];
  return call[1];
}

beforeEach(() => {
  mockApiClientFetch.mockReset();
});

// ========================================================================
// Simple GETs (no filters involved)
// ========================================================================
describe("simple GET helpers", () => {
  describe("fetchTeamsFromServer", () => {
    it("hits /api/teams and returns the body", async () => {
      const data = [{ id: "t1", name: "Team 1" }];
      mockApiClientFetch.mockResolvedValueOnce(successResponse(data));
      const result = await fetchTeamsFromServer();
      expect(lastFetchUrl()).toBe("/api/teams");
      expect(result).toEqual(data);
    });

    it("throws on non-ok response", async () => {
      mockApiClientFetch.mockResolvedValueOnce(errorResponse());
      await expect(fetchTeamsFromServer()).rejects.toThrow(ApiError);
    });

    it("throws on exception", async () => {
      mockApiClientFetch.mockRejectedValueOnce(new Error("boom"));
      await expect(fetchTeamsFromServer()).rejects.toThrow(RequestError);
    });
  });

  describe("fetchAppsFromServer", () => {
    it("returns the body on 200", async () => {
      mockApiClientFetch.mockResolvedValueOnce(successResponse([{ id: "a1" }]));
      const result = await fetchAppsFromServer("team-1");
      expect(lastFetchUrl()).toBe("/api/teams/team-1/apps");
      expect(result).toEqual([{ id: "a1" }]);
    });

    it("returns an empty list on 404", async () => {
      mockApiClientFetch.mockResolvedValueOnce(errorResponse(404));
      const result = await fetchAppsFromServer("team-1");
      expect(result).toEqual([]);
    });

    it("throws on other non-ok statuses", async () => {
      mockApiClientFetch.mockResolvedValueOnce(errorResponse(500));
      await expect(fetchAppsFromServer("team-1")).rejects.toThrow(ApiError);
    });

    it("throws on exception", async () => {
      mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
      await expect(fetchAppsFromServer("team-1")).rejects.toThrow(RequestError);
    });
  });

  describe("fetchRootSpanNamesFromServer", () => {
    const app = { id: "app-1" } as any;

    it("hits /spans/roots/names and returns the names", async () => {
      mockApiClientFetch.mockResolvedValueOnce(
        successResponse({ results: ["main", "db"] }),
      );
      const result = await fetchRootSpanNamesFromServer(app);
      expect(lastFetchUrl()).toBe("/api/apps/app-1/spans/roots/names");
      expect(result).toEqual(["main", "db"]);
    });

    it("returns null when the app has never reported a trace", async () => {
      mockApiClientFetch.mockResolvedValueOnce(
        successResponse({ results: null }),
      );
      const result = await fetchRootSpanNamesFromServer(app);
      expect(result).toBeNull();
    });

    it("keeps an empty results list distinct from a null one", async () => {
      mockApiClientFetch.mockResolvedValueOnce(
        successResponse({ results: [] }),
      );
      const result = await fetchRootSpanNamesFromServer(app);
      expect(result).toEqual([]);
    });

    it("throws on non-ok", async () => {
      mockApiClientFetch.mockResolvedValueOnce(errorResponse());
      await expect(fetchRootSpanNamesFromServer(app)).rejects.toThrow(ApiError);
    });

    it("throws a RequestError when the body is missing altogether", async () => {
      mockApiClientFetch.mockResolvedValueOnce(successResponse(null));
      const err = await fetchRootSpanNamesFromServer(app).catch((e) => e);
      expect(err).toBeInstanceOf(RequestError);
      expect(err.message).toBe("Failed to fetch root span names");
    });

    it("throws on exception", async () => {
      mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
      await expect(fetchRootSpanNamesFromServer(app)).rejects.toThrow(
        RequestError,
      );
    });
  });

  describe("fetchTraceFromServer", () => {
    it("hits /api/apps/{appId}/traces/{traceId}", async () => {
      mockApiClientFetch.mockResolvedValueOnce(
        successResponse({ trace_id: "t1" }),
      );
      const result = await fetchTraceFromServer("app-1", "t1");
      expect(lastFetchUrl()).toBe("/api/apps/app-1/traces/t1");
      expect(result).toEqual({ trace_id: "t1" });
    });

    it("throws on non-ok", async () => {
      mockApiClientFetch.mockResolvedValueOnce(errorResponse());
      await expect(fetchTraceFromServer("a", "t")).rejects.toThrow(ApiError);
    });

    it("throws on exception", async () => {
      mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
      await expect(fetchTraceFromServer("a", "t")).rejects.toThrow(
        RequestError,
      );
    });
  });
});

describe("fetchMetricsFromServer", () => {
  const call = (filterExpr: string | null = null) =>
    fetchMetricsFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      filterExpr,
    );

  it("sends the range and timezone in the URL", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ metric: 1 }));
    await call();
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/metrics");
    expect(url.searchParams.get("from")).toBe("2026-04-01T00:00:00.000Z");
    expect(url.searchParams.get("to")).toBe("2026-04-10T00:00:00.000Z");
    expect(url.searchParams.get("timezone")).toBeTruthy();
    expect(url.searchParams.has("filter_expr")).toBe(false);
  });

  it("sends the filter expression when one is given", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await call("version_name:in:[1.2.0]");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("filter_expr")).toBe("version_name:in:[1.2.0]");
  });

  it("returns data, throws on failure", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ a: 1 }));
    expect(await call()).toEqual({ a: 1 });

    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(call()).rejects.toThrow(ApiError);

    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(call()).rejects.toThrow(RequestError);
  });
});

describe("fetchSessionReplayOverviewFromServer", () => {
  const call = (filterExpr: string | null = null) =>
    fetchSessionReplayOverviewFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      filterExpr,
      5,
      10,
    );

  it("sends the range, timezone and page in the URL", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await call();
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/sessions");
    expect(url.searchParams.get("from")).toBe("2026-04-01T00:00:00.000Z");
    expect(url.searchParams.get("to")).toBe("2026-04-10T00:00:00.000Z");
    expect(url.searchParams.get("timezone")).toBeTruthy();
    expect(url.searchParams.get("limit")).toBe("5");
    expect(url.searchParams.get("offset")).toBe("10");
    expect(url.searchParams.has("filter_expr")).toBe(false);
    expect(url.searchParams.has("type")).toBe(false);
    expect(url.searchParams.has("free_text")).toBe(false);
  });

  it("sends the filter expression when one is given", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await call("session_events:in:fatal_error");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("filter_expr")).toBe(
      "session_events:in:fatal_error",
    );
  });

  it("returns data, throws on failure", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ a: 1 }));
    expect(await call()).toEqual({ a: 1 });

    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(call()).rejects.toThrow(ApiError);

    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(call()).rejects.toThrow(RequestError);
  });
});

describe("fetchSessionReplayOverviewPlotFromServer", () => {
  const call = (filterExpr: string | null = null) =>
    fetchSessionReplayOverviewPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      filterExpr,
    );

  it("sends the range, timezone and time group in the URL", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse([]));
    await call();
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/sessions/plots/instances");
    expect(url.searchParams.get("from")).toBe("2026-04-01T00:00:00.000Z");
    expect(url.searchParams.get("to")).toBe("2026-04-10T00:00:00.000Z");
    expect(url.searchParams.get("timezone")).toBeTruthy();
    // A nine day range buckets by day.
    expect(url.searchParams.get("plot_time_group")).toBe("days");
    expect(url.searchParams.has("filter_expr")).toBe(false);
  });

  it("sends the filter expression when one is given", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse([]));
    await call("session_events:in:fatal_error");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("filter_expr")).toBe(
      "session_events:in:fatal_error",
    );
  });

  it("returns null when response data is null", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(null));
    expect(await call()).toBeNull();
  });

  it("returns data, throws on failure", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse([{ id: "v1" }]));
    expect(await call()).toEqual([{ id: "v1" }]);

    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(call()).rejects.toThrow(ApiError);

    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(call()).rejects.toThrow(RequestError);
  });
});

// ========================================================================
// fetchJourneyFromServer
// ========================================================================
describe("fetchJourneyFromServer", () => {
  const call = (filterExpr: string | null = null) =>
    fetchJourneyFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      filterExpr,
    );

  it("sends the range and timezone in the URL", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await call();
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/journey");
    expect(url.searchParams.get("from")).toBe("2026-04-01T00:00:00.000Z");
    expect(url.searchParams.get("to")).toBe("2026-04-10T00:00:00.000Z");
    expect(url.searchParams.get("timezone")).toBeTruthy();
    expect(url.searchParams.has("filter_expr")).toBe(false);
  });

  it("sends the filter expression when one is given", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await call("version_name:in:1.2.0");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("filter_expr")).toBe("version_name:in:1.2.0");
  });

  it("throws on non-ok", async () => {
    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(call()).rejects.toThrow(ApiError);
  });

  it("throws on exception", async () => {
    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(call()).rejects.toThrow(RequestError);
  });
});

// ========================================================================
// fetchJourneyErrorsFromServer, fetchJourneyTracesFromServer,
// fetchJourneyNetworkFromServer, fetchJourneySessionsFromServer
// ========================================================================
describe("journey list fetchers", () => {
  const call = (
    list: "errors" | "traces" | "network" | "sessions",
    selection:
      | { node: string }
      | { source: string; target: string }
      | { path: string[] },
    quantile = "p50",
    filterExpr: string | null = null,
    samplePercent: number | null = null,
  ) => {
    const range = [
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      filterExpr,
      samplePercent,
      selection,
    ] as const;
    switch (list) {
      case "errors":
        return fetchJourneyErrorsFromServer(...range, 5, 10);
      case "traces":
        return fetchJourneyTracesFromServer(...range, quantile, 5, 10);
      case "network":
        return fetchJourneyNetworkFromServer(...range, quantile, 5, 10);
      case "sessions":
        return fetchJourneySessionsFromServer(...range, 5, 10);
    }
  };

  it("sends a node selection, the range and the page in the URL", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await call("errors", { node: "CartActivity" });
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/journey/errors");
    expect(url.searchParams.get("node")).toBe("CartActivity");
    expect(url.searchParams.has("source")).toBe(false);
    expect(url.searchParams.has("target")).toBe(false);
    expect(url.searchParams.get("from")).toBe("2026-04-01T00:00:00.000Z");
    expect(url.searchParams.get("to")).toBe("2026-04-10T00:00:00.000Z");
    expect(url.searchParams.get("timezone")).toBeTruthy();
    expect(url.searchParams.get("limit")).toBe("5");
    expect(url.searchParams.get("offset")).toBe("10");
    expect(url.searchParams.has("quantile")).toBe(false);
    expect(url.searchParams.has("filter_expr")).toBe(false);
    expect(url.searchParams.has("sample_percent")).toBe(false);
  });

  it("sends the sample percent of the journey at full precision", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await call(
      "sessions",
      { node: "CartActivity" },
      "p50",
      null,
      12.345678901234567,
    );
    expect(
      new URL(lastFetchUrl(), "http://localhost").searchParams.get(
        "sample_percent",
      ),
    ).toBe("12.345678901234567");
  });

  it("sends a link selection as its source and target", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await call("sessions", { source: "CartActivity", target: "checkout" });
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/journey/sessions");
    expect(url.searchParams.get("source")).toBe("CartActivity");
    expect(url.searchParams.get("target")).toBe("checkout");
    expect(url.searchParams.has("node")).toBe(false);
  });

  it("sends a path selection as its nodes in order", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await call("traces", { path: ["Home", "Cart", "Home"] }, "p50");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.getAll("path")).toEqual(["Home", "Cart", "Home"]);
    expect(url.searchParams.has("node")).toBe(false);
    expect(url.searchParams.has("source")).toBe(false);
  });

  it.each(["traces", "network"] as const)(
    "sends the quantile and filter expression for %s and returns the body",
    async (list) => {
      const body = { meta: { next: true, previous: false }, results: [] };
      mockApiClientFetch.mockResolvedValueOnce(successResponse(body));
      const result = await call(
        list,
        { node: "CartActivity" },
        "p95",
        "version_name:in:1.2.0",
      );
      const url = new URL(lastFetchUrl(), "http://localhost");
      expect(url.pathname).toBe(`/api/apps/app-a/journey/${list}`);
      expect(url.searchParams.get("quantile")).toBe("p95");
      expect(url.searchParams.get("filter_expr")).toBe("version_name:in:1.2.0");
      expect(result).toEqual(body);
    },
  );

  it("throws on non-ok", async () => {
    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(call("errors", { node: "CartActivity" })).rejects.toThrow(
      ApiError,
    );
  });

  it("throws on exception", async () => {
    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(call("errors", { node: "CartActivity" })).rejects.toThrow(
      RequestError,
    );
  });
});

// ========================================================================
// fetchJourneyPathUsersFromServer
// ========================================================================
describe("fetchJourneyPathUsersFromServer", () => {
  const call = (
    filterExpr: string | null = null,
    samplePercent: number | null = null,
  ) =>
    fetchJourneyPathUsersFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      filterExpr,
      samplePercent,
      ["Home", "Cart"],
    );

  it("sends the path, the range and the filter expression and returns the body", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ users: 42 }));
    const result = await call("version_name:in:1.2.0");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/journey/path");
    expect(url.searchParams.getAll("path")).toEqual(["Home", "Cart"]);
    expect(url.searchParams.get("from")).toBe("2026-04-01T00:00:00.000Z");
    expect(url.searchParams.get("to")).toBe("2026-04-10T00:00:00.000Z");
    expect(url.searchParams.get("filter_expr")).toBe("version_name:in:1.2.0");
    expect(result).toEqual({ users: 42 });
  });

  it("throws on non-ok", async () => {
    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(call()).rejects.toThrow(ApiError);
  });
});

// ========================================================================
// fetchAppHealthPlotFromServer — single /health/plots/instances fetch
// ========================================================================
describe("fetchAppHealthPlotFromServer", () => {
  it("maps the three server series to display series", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse([
        { id: "sessions", data: [{ datetime: "2026-01-01", instances: 100 }] },
        { id: "crashes", data: [{ datetime: "2026-01-01", instances: 10 }] },
        { id: "anrs", data: [{ datetime: "2026-01-01", instances: 1 }] },
      ]),
    );

    const r = await fetchAppHealthPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      null,
    );
    expect(r?.map((s: any) => s.id)).toEqual(["Sessions", "Crashes", "ANRs"]);
  });

  it("sends the range, timezone and time group in the URL", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(null));
    await fetchAppHealthPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      null,
    );
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/health/plots/instances");
    expect(url.searchParams.get("from")).toBe("2026-04-01T00:00:00.000Z");
    expect(url.searchParams.get("to")).toBe("2026-04-10T00:00:00.000Z");
    expect(url.searchParams.get("timezone")).toBeTruthy();
    expect(url.searchParams.get("plot_time_group")).toBe("days");
    expect(url.searchParams.has("filter_expr")).toBe(false);
  });

  it("sends the filter expression when one is given", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(null));
    await fetchAppHealthPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      "version_name:in:[1.2.0]",
    );
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("filter_expr")).toBe("version_name:in:[1.2.0]");
  });

  it("throws when the fetch returns a non-ok response", async () => {
    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(
      fetchAppHealthPlotFromServer(
        "app-a",
        "2026-04-01T00:00:00.000Z",
        "2026-04-10T00:00:00.000Z",
        null,
      ),
    ).rejects.toThrow(ApiError);
  });

  it("returns null when the response body is null", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(null));
    const r = await fetchAppHealthPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      null,
    );
    expect(r).toBeNull();
  });

  it("returns null when every series value is zero", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse([
        { id: "sessions", data: [{ datetime: "2026-01-01", instances: 0 }] },
        { id: "crashes", data: [{ datetime: "2026-01-01", instances: 0 }] },
        { id: "anrs", data: [{ datetime: "2026-01-01", instances: 0 }] },
      ]),
    );
    const r = await fetchAppHealthPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      null,
    );
    expect(r).toBeNull();
  });

  it("drops the ANRs series when all ANR values are zero", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse([
        { id: "sessions", data: [{ datetime: "2026-01-01", instances: 100 }] },
        { id: "crashes", data: [{ datetime: "2026-01-01", instances: 10 }] },
        { id: "anrs", data: [{ datetime: "2026-01-01", instances: 0 }] },
      ]),
    );
    const r = await fetchAppHealthPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      null,
    );
    expect(r?.map((s: any) => s.id)).toEqual(["Sessions", "Crashes"]);
  });

  it("maps the app hangs series to App Hangs and drops the empty ANRs", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse([
        { id: "sessions", data: [{ datetime: "2026-01-01", instances: 100 }] },
        { id: "crashes", data: [{ datetime: "2026-01-01", instances: 10 }] },
        { id: "anrs", data: [] },
        { id: "app_hangs", data: [{ datetime: "2026-01-01", instances: 3 }] },
      ]),
    );
    const r = await fetchAppHealthPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      null,
    );
    expect(r?.map((s: any) => s.id)).toEqual([
      "Sessions",
      "Crashes",
      "App Hangs",
    ]);
    const appHangs = r!.find((s: any) => s.id === "App Hangs");
    expect(appHangs!.data.map((p: any) => p.y)).toEqual([3]);
  });

  it("drops the App Hangs series when all app hang values are zero", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse([
        { id: "sessions", data: [{ datetime: "2026-01-01", instances: 100 }] },
        { id: "crashes", data: [{ datetime: "2026-01-01", instances: 10 }] },
        { id: "anrs", data: [] },
        { id: "app_hangs", data: [{ datetime: "2026-01-01", instances: 0 }] },
      ]),
    );
    const r = await fetchAppHealthPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      null,
    );
    expect(r?.map((s: any) => s.id)).toEqual(["Sessions", "Crashes"]);
  });

  it("treats null instances as zero", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse([
        {
          id: "sessions",
          data: [
            { datetime: "2026-01-01", instances: null },
            { datetime: "2026-01-02", instances: 100 },
          ],
        },
        { id: "crashes", data: [] },
        { id: "anrs", data: [] },
      ]),
    );
    const r = await fetchAppHealthPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      null,
    );
    const sessions = r?.find((s: any) => s.id === "Sessions");
    expect(sessions?.data.map((p: any) => p.y)).toEqual([0, 100]);
  });

  it("keeps a series with a single data point", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse([
        { id: "sessions", data: [{ datetime: "2026-01-01", instances: 500 }] },
        { id: "crashes", data: [{ datetime: "2026-01-01", instances: 5 }] },
        { id: "anrs", data: [{ datetime: "2026-01-01", instances: 1 }] },
      ]),
    );
    const r = await fetchAppHealthPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      null,
    );
    expect(r).toHaveLength(3);
    for (const series of r!) {
      expect(series.data).toHaveLength(1);
    }
    expect(r![0].data[0]).toMatchObject({ x: "2026-01-01", y: 500 });
  });

  it("aligns all series on the sorted union of dates, zero-filling gaps", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse([
        {
          id: "sessions",
          data: [
            { datetime: "2026-01-01", instances: 100 },
            { datetime: "2026-01-02", instances: 200 },
          ],
        },
        {
          id: "crashes",
          data: [
            { datetime: "2026-01-01", instances: 5 },
            { datetime: "2026-01-02", instances: 7 },
            { datetime: "2026-01-03", instances: 3 },
          ],
        },
        { id: "anrs", data: [{ datetime: "2026-01-02", instances: 1 }] },
      ]),
    );
    const r = await fetchAppHealthPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      null,
    );
    // Three unique dates exist across the series, so every series is padded
    // to three points with zeroes where it had no data.
    for (const series of r!) {
      expect(series.data.map((p: any) => p.x)).toEqual([
        "2026-01-01",
        "2026-01-02",
        "2026-01-03",
      ]);
    }
    const sessions = r!.find((s: any) => s.id === "Sessions");
    const anrs = r!.find((s: any) => s.id === "ANRs");
    expect(sessions!.data.map((p: any) => p.y)).toEqual([100, 200, 0]);
    expect(anrs!.data.map((p: any) => p.y)).toEqual([0, 1, 0]);
  });
});

// ========================================================================
// Network endpoint fetches
// ========================================================================
describe("network endpoint fetches", () => {
  const from = isoFrom;
  const to = isoTo;
  const scoped = ["example.com", "/api/users"] as const;

  it("fetchNetworkEndpointsFromServer hits /networkRequests/endpoints and returns them", async () => {
    const results = [{ domain: "example.com", path_pattern: "/v1/users/*" }];
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results }));
    const r = await fetchNetworkEndpointsFromServer(
      "app-a",
      from,
      to,
      null,
      "users",
    );
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/networkRequests/endpoints");
    expect(url.searchParams.get("from")).toBe(from);
    expect(url.searchParams.get("to")).toBe(to);
    expect(url.searchParams.get("timezone")).toBeTruthy();
    expect(url.searchParams.get("query")).toBe("users");
    expect(url.searchParams.has("filter_expr")).toBe(false);
    expect(r).toEqual(results);
  });

  it("fetchNetworkEndpointsFromServer forwards a cancellation signal", async () => {
    const controller = new AbortController();
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));

    await fetchNetworkEndpointsFromServer(
      "app-a",
      from,
      to,
      null,
      "users",
      controller.signal,
    );

    expect(mockApiClientFetch.mock.calls[0][1]).toMatchObject({
      signal: controller.signal,
    });
  });

  it("fetchNetworkEndpointsFromServer sends the filter expression when one is given", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await fetchNetworkEndpointsFromServer(
      "app-a",
      from,
      to,
      "http_method:in:get",
      "users",
    );

    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("filter_expr")).toBe("http_method:in:get");
  });

  it("fetchNetworkEndpointsFromServer omits an empty query and tolerates no results", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({ results: null }),
    );
    const r = await fetchNetworkEndpointsFromServer(
      "app-a",
      from,
      to,
      null,
      "",
    );
    expect(lastFetchUrl()).not.toContain("query=");
    expect(r).toEqual([]);
  });

  it("fetchNetworkLatencyPlotFromServer uses the latency path and sends the scope", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ points: [1] }));
    const r = await fetchNetworkLatencyPlotFromServer(
      "app-a",
      from,
      to,
      "http_method:in:post",
      ...scoped,
    );
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/networkRequests/plots/latency");
    expect(url.searchParams.get("domain")).toBe("example.com");
    expect(url.searchParams.get("path")).toBe("/api/users");
    expect(url.searchParams.get("filter_expr")).toBe("http_method:in:post");
    expect(url.searchParams.get("plot_time_group")).toBe("days");
    expect(r).toEqual({ points: [1] });
  });

  it("fetchNetworkEndpointStatusCodesPlotFromServer uses the endpointStatusCodes path and returns the body", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({ status_codes: [200], data_points: [{ count_200: 1 }] }),
    );
    const r = await fetchNetworkEndpointStatusCodesPlotFromServer(
      "app-a",
      from,
      to,
      null,
      ...scoped,
    );
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe(
      "/api/apps/app-a/networkRequests/plots/endpointStatusCodes",
    );
    expect(url.searchParams.get("domain")).toBe("example.com");
    expect(url.searchParams.get("path")).toBe("/api/users");
    expect(url.searchParams.get("plot_time_group")).toBe("days");
    expect(r).toEqual({ status_codes: [200], data_points: [{ count_200: 1 }] });
  });

  it("fetchNetworkStatusCodesPlotFromServer sends an empty scope for every endpoint", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse([{ code: 200 }]));
    await fetchNetworkStatusCodesPlotFromServer(
      "app-a",
      from,
      to,
      null,
      "",
      "",
    );
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe(
      "/api/apps/app-a/networkRequests/plots/statusCodes",
    );
    expect(url.searchParams.get("domain")).toBe("");
    expect(url.searchParams.get("path")).toBe("");
    expect(url.searchParams.get("plot_time_group")).toBe("days");
  });

  it("fetchNetworkTimelinePlotFromServer uses the timeline path and returns the points", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({ points: [{ t: 1 }] }),
    );
    const r = await fetchNetworkTimelinePlotFromServer(
      "app-a",
      from,
      to,
      null,
      ...scoped,
    );
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/networkRequests/plots/timeline");
    expect(url.searchParams.has("plot_time_group")).toBe(false);
    expect(r).toEqual({ points: [{ t: 1 }] });
  });

  it("fetchNetworkTrendsFromServer uses /networkRequests/trends with trends_limit and throws on failure", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await fetchNetworkTrendsFromServer("app-a", from, to, null, 15);
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/networkRequests/trends");
    expect(url.searchParams.get("trends_limit")).toBe("15");

    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(
      fetchNetworkTrendsFromServer("app-a", from, to, null, 10),
    ).rejects.toThrow(ApiError);

    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(
      fetchNetworkTrendsFromServer("app-a", from, to, null, 10),
    ).rejects.toThrow(RequestError);
  });
});

// ========================================================================
// Memory fetches
// ========================================================================
describe("memory fetches", () => {
  const filterExpr = "version_name:in:1.2.3 AND device_total_memory:in:5-6gb";

  it("fetchMemoryUsagePlotFromServer sends the filters and time group and returns the points", async () => {
    const data = [
      { version: "1.2.3 (42)", datetime: "2026-04-01", p90: 204800 },
    ];
    mockApiClientFetch.mockResolvedValueOnce(successResponse(data));

    const result = await fetchMemoryUsagePlotFromServer(
      "app-a",
      isoFrom,
      isoTo,
      filterExpr,
    );

    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/memory/plots/usage");
    expect(url.searchParams.get("from")).toBe(isoFrom);
    expect(url.searchParams.get("to")).toBe(isoTo);
    expect(url.searchParams.get("timezone")).toBeTruthy();
    expect(url.searchParams.get("plot_time_group")).toBe("days");
    expect(url.searchParams.get("filter_expr")).toBe(filterExpr);
    expect(result).toEqual(data);
  });

  it("fetchMemoryUsageBreakdownFromServer sends the filters and returns the tiers", async () => {
    const data = [
      { device_total_memory_tier: "5-6gb", p90: 204800, session_count: 30 },
    ];
    mockApiClientFetch.mockResolvedValueOnce(successResponse(data));

    const result = await fetchMemoryUsageBreakdownFromServer(
      "app-a",
      isoFrom,
      isoTo,
      filterExpr,
    );

    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/memory/plots/breakdown");
    expect(url.searchParams.get("from")).toBe(isoFrom);
    expect(url.searchParams.get("to")).toBe(isoTo);
    expect(url.searchParams.has("timezone")).toBe(false);
    expect(url.searchParams.has("plot_time_group")).toBe(false);
    expect(url.searchParams.get("filter_expr")).toBe(filterExpr);
    expect(result).toEqual(data);
  });

  const plots: Array<[string, () => Promise<unknown>]> = [
    [
      "fetchMemoryUsagePlotFromServer",
      () => fetchMemoryUsagePlotFromServer("app-a", isoFrom, isoTo, null),
    ],
    [
      "fetchMemoryUsageBreakdownFromServer",
      () => fetchMemoryUsageBreakdownFromServer("app-a", isoFrom, isoTo, null),
    ],
  ];

  it.each(plots)(
    "%s omits optional filters and preserves null responses",
    async (_name, fetchPlot) => {
      mockApiClientFetch.mockResolvedValueOnce(successResponse(null));

      const result = await fetchPlot();

      const url = new URL(lastFetchUrl(), "http://localhost");
      expect(url.searchParams.has("filter_expr")).toBe(false);
      expect(result).toBeNull();
    },
  );

  it.each(plots)("%s preserves empty responses", async (_name, fetchPlot) => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse([]));

    expect(await fetchPlot()).toEqual([]);
  });

  it("fetchHighMemoryUsageSessionsFromServer sends the filters and pagination", async () => {
    const data = {
      results: [{ session_id: "session-a", peak_memory_kb: 1769472 }],
      meta: { next: true, previous: true },
    };
    mockApiClientFetch.mockResolvedValueOnce(successResponse(data));

    const result = await fetchHighMemoryUsageSessionsFromServer(
      "app-a",
      isoFrom,
      isoTo,
      filterExpr,
      5,
      10,
    );

    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/memory/sessions/highUsage");
    expect(url.searchParams.get("from")).toBe(isoFrom);
    expect(url.searchParams.get("to")).toBe(isoTo);
    expect(url.searchParams.get("filter_expr")).toBe(filterExpr);
    expect(url.searchParams.get("limit")).toBe("5");
    expect(url.searchParams.get("offset")).toBe("10");
    expect(url.searchParams.has("plot_time_group")).toBe(false);
    expect(result).toEqual(data);
  });
});

// ========================================================================
// Profiles
// ========================================================================
describe("fetchProfilesFromServer", () => {
  const filterExpr = "profile_trigger:in:anr";

  it("sends the filters and pagination", async () => {
    const data = {
      results: [{ id: "profile-a", trigger: "anr" }],
      meta: { next: true, previous: true },
    };
    mockApiClientFetch.mockResolvedValueOnce(successResponse(data));

    const result = await fetchProfilesFromServer(
      "app-a",
      isoFrom,
      isoTo,
      filterExpr,
      15,
      30,
    );

    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/profiles");
    expect(url.searchParams.get("from")).toBe(isoFrom);
    expect(url.searchParams.get("to")).toBe(isoTo);
    expect(url.searchParams.get("filter_expr")).toBe(filterExpr);
    expect(url.searchParams.get("limit")).toBe("15");
    expect(url.searchParams.get("offset")).toBe("30");
    expect(result).toEqual(data);
  });
});

// ========================================================================
// Sessions / bug reports / alerts
// ========================================================================
describe("sessions, bug reports, alerts", () => {
  it("fetchSessionReplayFromServer hits /sessions/{sessionId}", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ session: {} }));
    await fetchSessionReplayFromServer("app-1", "sess-1");
    expect(lastFetchUrl()).toBe("/api/apps/app-1/sessions/sess-1");
  });

  it("fetchBugReportFromServer returns the body on 200", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ bug: {} }));
    const r = await fetchBugReportFromServer("app-1", "bug-1");
    expect(lastFetchUrl()).toContain("/api/apps/app-1/bugReports/bug-1");
    expect(r).toEqual({ bug: {} });
  });

  it("updateBugReportStatusFromServer PATCHes with new status", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await updateBugReportStatusFromServer("app-1", "bug-1", 1);
    expect(lastFetchUrl()).toContain("/api/apps/app-1/bugReports/bug-1");
    expect(lastFetchOpts().method).toBe("PATCH");
  });

  it("fetchAlertsOverviewFromServer hits /alerts with the range and pagination", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await fetchAlertsOverviewFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      20,
      0,
    );
    const url = lastFetchUrl();
    expect(url).toContain("/api/apps/app-a/alerts");
    expect(url).toContain("from=");
    expect(url).toContain("to=");
    expect(url).toContain("limit=20");
    expect(url).toContain("offset=0");
  });

  it("fetchBuildsFromServer hits /builds with the range, expression and pagination", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await fetchBuildsFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      "version_name:in:v1",
      10,
      20,
    );
    const url = lastFetchUrl();
    expect(url).toContain("/api/apps/app-a/builds");
    expect(url).toContain("from=");
    expect(url).toContain("to=");
    expect(url).toContain(
      `filter_expr=${encodeURIComponent("version_name:in:v1")}`,
    );
    expect(url).toContain("limit=10");
    expect(url).toContain("offset=20");
  });

  it("fetchBuildsFromServer omits filter_expr when there is none", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await fetchBuildsFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      null,
      10,
      0,
    );
    expect(lastFetchUrl()).not.toContain("filter_expr");
  });

  it("fetchBuildsFromServer throws on a non-ok response", async () => {
    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(
      fetchBuildsFromServer(
        "app-a",
        "2026-04-01T00:00:00.000Z",
        "2026-04-10T00:00:00.000Z",
        null,
        10,
        0,
      ),
    ).rejects.toThrow(ApiError);
  });

  it("fetchBuildsFromServer throws when the request throws", async () => {
    mockApiClientFetch.mockRejectedValueOnce(new Error("boom"));
    await expect(
      fetchBuildsFromServer(
        "app-a",
        "2026-04-01T00:00:00.000Z",
        "2026-04-10T00:00:00.000Z",
        null,
        10,
        0,
      ),
    ).rejects.toThrow(RequestError);
  });
});

// ========================================================================
// downloadBuildFile
// ========================================================================
describe("downloadBuildFile", () => {
  const assignMock = jest.requireMock<typeof import("@/app/utils/navigation")>(
    "@/app/utils/navigation",
  ).navigateTo as jest.Mock;

  it("refreshes the session through apiClient before navigating", async () => {
    assignMock.mockClear();
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await downloadBuildFile("/api/apps/app-a/builds/b-1/download");
    expect(lastFetchUrl()).toBe("/api/auth/session");
    expect(assignMock).toHaveBeenCalledWith(
      "/api/apps/app-a/builds/b-1/download",
    );
  });

  it("navigates even when the session touch fails", async () => {
    // A thrown probe is a network failure, not an auth failure: the
    // session state is unknown rather than known-dead, so the download
    // is still attempted; the worst case is a retryable failure.
    assignMock.mockClear();
    mockApiClientFetch.mockRejectedValueOnce(new Error("offline"));
    await downloadBuildFile("/api/apps/app-a/builds/b-1/download");
    expect(assignMock).toHaveBeenCalledWith(
      "/api/apps/app-a/builds/b-1/download",
    );
  });

  it("does not navigate when the session is dead", async () => {
    // A non-ok probe means the refresh failed too: apiClient has already
    // started the redirect to login, and a hard navigation would override
    // it and land the browser on the api's raw 401 body.
    assignMock.mockClear();
    mockApiClientFetch.mockResolvedValueOnce(errorResponse(401));
    await downloadBuildFile("/api/apps/app-a/builds/b-1/download");
    expect(assignMock).not.toHaveBeenCalled();
  });
});

// ========================================================================
// Team management POSTs/PATCHes/DELETEs
// ========================================================================
describe("team management mutations", () => {
  describe("changeTeamNameFromServer", () => {
    it("returns the body on 200", async () => {
      mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
      const r = await changeTeamNameFromServer("t1", "New");
      expect(lastFetchOpts().method).toBe("PATCH");
      expect(JSON.parse(lastFetchOpts().body).name).toBe("New");
      expect(r).toBeUndefined();
    });

    it("throws on non-ok", async () => {
      mockApiClientFetch.mockResolvedValueOnce(errorResponse());
      await expect(changeTeamNameFromServer("t", "x")).rejects.toThrow(
        ApiError,
      );
    });

    it("throws on exception", async () => {
      mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
      await expect(changeTeamNameFromServer("t", "x")).rejects.toThrow(
        RequestError,
      );
    });
  });

  it("createTeamFromServer POSTs with name", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ id: "t1" }));
    await createTeamFromServer("Team 1");
    expect(lastFetchOpts().method).toBe("POST");
    expect(JSON.parse(lastFetchOpts().body).name).toBe("Team 1");
  });

  it("createAppFromServer POSTs with name", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ id: "a1" }));
    await createAppFromServer("team-1", "My App");
    expect(lastFetchUrl()).toContain("/api/teams/team-1/apps");
    expect(JSON.parse(lastFetchOpts().body).name).toBe("My App");
  });

  it("changeRoleFromServer PATCHes with role", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await changeRoleFromServer("t1", "admin", "m1");
    expect(lastFetchUrl()).toContain("/api/teams/t1/members/m1/role");
    expect(lastFetchOpts().method).toBe("PATCH");
  });

  it("inviteMemberFromServer POSTs invite array", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await inviteMemberFromServer("t1", "bob@example.com", "Admin");
    expect(lastFetchOpts().method).toBe("POST");
    const body = JSON.parse(lastFetchOpts().body);
    expect(body[0].email).toBe("bob@example.com");
    expect(body[0].role).toBe("admin"); // lowercased
  });

  it("inviteMemberFromServer trims the email", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await inviteMemberFromServer("t1", "  bob@example.com  ", "Admin");
    const body = JSON.parse(lastFetchOpts().body);
    expect(body[0].email).toBe("bob@example.com");
  });

  it("inviteMemberFromServer throws the server error message", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      mockResponse(false, 400, { error: "bad" }),
    );
    await expect(
      inviteMemberFromServer("t1", "x@y.z", "admin"),
    ).rejects.toThrow("bad");
  });

  it("removeMemberFromServer DELETEs", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await removeMemberFromServer("t1", "m1");
    expect(lastFetchUrl()).toContain("/api/teams/t1/members/m1");
    expect(lastFetchOpts().method).toBe("DELETE");
  });

  it("resendPendingInviteFromServer PATCHes the invite resource", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await resendPendingInviteFromServer("t1", "invite-1");
    expect(lastFetchUrl()).toContain("/api/teams/t1/invite/invite-1");
    expect(lastFetchOpts().method).toBe("PATCH");
  });

  it("removePendingInviteFromServer DELETEs", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await removePendingInviteFromServer("t1", "invite-1");
    expect(lastFetchOpts().method).toBe("DELETE");
  });

  it("fetchPendingInvitesFromServer returns the body", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse([{ id: "i1" }]));
    const r = await fetchPendingInvitesFromServer("t1");
    expect(lastFetchUrl()).toContain("/api/teams/t1/invites");
    expect(r).toEqual([{ id: "i1" }]);
  });

  it("fetchAuthzAndMembersFromServer returns the body", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ members: [] }));
    const r = await fetchAuthzAndMembersFromServer("t1");
    expect(lastFetchUrl()).toContain("/api/teams/t1/authz");
    expect(r).toEqual({ members: [] });
  });
});

// ========================================================================
// Slack / notifications
// ========================================================================
describe("slack and notifications", () => {
  it("fetchTeamSlackConnectUrlFromServer GETs the team's connect-url endpoint", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({ url: "https://slack/oauth" }),
    );
    const r = await fetchTeamSlackConnectUrlFromServer("t1");
    expect(lastFetchUrl()).toBe("/api/teams/t1/slack/connect-url");
    expect(r).toEqual({ url: "https://slack/oauth" });
  });

  it("fetchTeamSlackStatusFromServer returns the status body", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ active: true }));
    const r = await fetchTeamSlackStatusFromServer("t1");
    expect(r).toEqual({ active: true });
  });

  it("updateTeamSlackStatusFromServer PATCHes with active flag", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await updateTeamSlackStatusFromServer("t1", true);
    expect(lastFetchOpts().method).toBe("PATCH");
  });

  it("sendTestSlackAlertFromServer POSTs", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await sendTestSlackAlertFromServer("t1");
    expect(lastFetchOpts().method).toBe("POST");
  });

  it("fetchNotifPrefsFromServer hits /prefs/notifPrefs", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ prefs: {} }));
    await fetchNotifPrefsFromServer();
    expect(lastFetchUrl()).toContain("/api/prefs/notifPrefs");
  });

  it("updateNotifPrefsFromServer PATCHes", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await updateNotifPrefsFromServer({} as any);
    expect(lastFetchOpts().method).toBe("PATCH");
  });
});

// ========================================================================
// App-level settings
// ========================================================================
describe("app settings", () => {
  it("fetchAppThresholdPrefsFromServer hits /thresholdPrefs", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await fetchAppThresholdPrefsFromServer("app-1");
    expect(lastFetchUrl()).toContain("/api/apps/app-1/thresholdPrefs");
  });

  it("updateAppThresholdPrefsFromServer PATCHes with body", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await updateAppThresholdPrefsFromServer("app-1", {
      error_good_threshold: 1,
    } as any);
    expect(lastFetchOpts().method).toBe("PATCH");
  });

  it("fetchAppRetentionFromServer hits /retention", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await fetchAppRetentionFromServer("app-1");
    expect(lastFetchUrl()).toContain("/api/apps/app-1/retention");
  });

  it("updateAppRetentionFromServer PATCHes", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await updateAppRetentionFromServer("app-1", { retention: 90 } as any);
    expect(lastFetchOpts().method).toBe("PATCH");
  });

  it("changeAppNameFromServer PATCHes with name", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await changeAppNameFromServer("app-1", "New Name");
    expect(lastFetchOpts().method).toBe("PATCH");
    expect(JSON.parse(lastFetchOpts().body).name).toBe("New Name");
  });

  it("changeAppApiKeyFromServer PATCHes /apiKey", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await changeAppApiKeyFromServer("app-1");
    expect(lastFetchUrl()).toContain("/api/apps/app-1/apiKey");
    expect(lastFetchOpts().method).toBe("PATCH");
  });

  it("fetchSdkConfigFromServer hits /config", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await fetchSdkConfigFromServer("app-1");
    expect(lastFetchUrl()).toContain("/api/apps/app-1/config");
  });

  it("updateSdkConfigFromServer PATCHes with partial body", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    await updateSdkConfigFromServer("app-1", {
      crash_take_screenshot: true,
    } as Partial<SdkConfig>);
    expect(lastFetchOpts().method).toBe("PATCH");
  });
});

// ========================================================================
// Billing
// ========================================================================
describe("billing endpoints", () => {
  it("fetchBillingInfoFromServer hits /billing", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ plan: "free" }));
    await fetchBillingInfoFromServer("t1");
    expect(lastFetchUrl()).toContain("/api/teams/t1/billing");
  });

  it("fetchUsageFromServer hits /usage", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse([]));
    await fetchUsageFromServer("t1");
    expect(lastFetchUrl()).toContain("/api/teams/t1/usage");
  });

  it("fetchCheckoutSessionFromServer PATCHes with success URL", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({ checkout_url: "https://stripe/checkout" }),
    );
    await fetchCheckoutSessionFromServer("t1", "https://ok");
    expect(lastFetchUrl()).toContain("/api/teams/t1/billing/checkout");
    expect(lastFetchOpts().method).toBe("PATCH");
    const body = JSON.parse(lastFetchOpts().body);
    expect(body.success_url).toBe("https://ok");
  });

  it("downgradeToFreeFromServer POSTs", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    const r = await downgradeToFreeFromServer("t1");
    expect(lastFetchUrl()).toContain("/api/teams/t1/billing/downgrade");
    expect(lastFetchOpts().method).toBe("PATCH");
    expect(r).toEqual({});
  });

  it("undoDowngradeFromServer PATCHes the undo-downgrade endpoint", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({ status: "cancellation_reverted" }),
    );
    const r = await undoDowngradeFromServer("t1");
    expect(lastFetchUrl()).toContain("/api/teams/t1/billing/undo-downgrade");
    expect(lastFetchOpts().method).toBe("PATCH");
    expect(r).toEqual({ status: "cancellation_reverted" });
  });

  it("fetchCustomerPortalUrlFromServer POSTs with return url", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({ url: "https://portal" }),
    );
    const r = await fetchCustomerPortalUrlFromServer("t1", "https://back");
    expect(lastFetchOpts().method).toBe("POST");
    const body = JSON.parse(lastFetchOpts().body);
    expect(body.return_url).toBe("https://back");
    expect(r).toEqual({ url: "https://portal" });
  });
});

// ========================================================================
// Expression-filter span fetchers
// ========================================================================
describe("fetchSpansFromServer", () => {
  const call = (filterExpr: string | null = null, spanName = "root.a") =>
    fetchSpansFromServer(
      "app-a",
      spanName,
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      filterExpr,
      5,
      10,
    );

  it("sends the span, range, timezone and page in the URL", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await call();
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/spans");
    expect(url.searchParams.get("span_name")).toBe("root.a");
    expect(url.searchParams.get("from")).toBe("2026-04-01T00:00:00.000Z");
    expect(url.searchParams.get("to")).toBe("2026-04-10T00:00:00.000Z");
    expect(url.searchParams.get("timezone")).toBeTruthy();
    expect(url.searchParams.get("limit")).toBe("5");
    expect(url.searchParams.get("offset")).toBe("10");
    expect(url.searchParams.has("filter_expr")).toBe(false);
  });

  it("carries a span name with reserved characters intact", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await call(null, "load & render 100%");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("span_name")).toBe("load & render 100%");
  });

  it("sends the filter expression when one is given", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await call("span_status:in:error");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("filter_expr")).toBe("span_status:in:error");
  });

  it("returns data, throws on failure", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ a: 1 }));
    expect(await call()).toEqual({ a: 1 });

    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(call()).rejects.toThrow(ApiError);

    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(call()).rejects.toThrow(RequestError);
  });
});

describe("fetchSpanMetricsPlotFromServer", () => {
  const call = (filterExpr: string | null = null) =>
    fetchSpanMetricsPlotFromServer(
      "app-a",
      "root.a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      filterExpr,
    );

  it("sends the span, range, timezone and time group in the URL", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse([]));
    await call();
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/spans/plots/metrics");
    expect(url.searchParams.get("span_name")).toBe("root.a");
    expect(url.searchParams.get("from")).toBe("2026-04-01T00:00:00.000Z");
    expect(url.searchParams.get("to")).toBe("2026-04-10T00:00:00.000Z");
    expect(url.searchParams.get("timezone")).toBeTruthy();
    // A nine day range buckets by day.
    expect(url.searchParams.get("plot_time_group")).toBe("days");
    expect(url.searchParams.has("filter_expr")).toBe(false);
  });

  it("sends the filter expression when one is given", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse([]));
    await call("span_status:in:ok");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("filter_expr")).toBe("span_status:in:ok");
  });

  it("returns null when response data is null", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(null));
    expect(await call()).toBeNull();
  });

  it("returns data, throws on failure", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse([{ id: "v1" }]));
    expect(await call()).toEqual([{ id: "v1" }]);

    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(call()).rejects.toThrow(ApiError);

    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(call()).rejects.toThrow(RequestError);
  });
});

describe("fetchBugReportsOverviewFromServer", () => {
  const call = (filterExpr: string | null = null) =>
    fetchBugReportsOverviewFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      filterExpr,
      5,
      10,
    );

  it("sends the range, timezone and page in the URL", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await call();
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/bugReports");
    expect(url.searchParams.get("from")).toBe("2026-04-01T00:00:00.000Z");
    expect(url.searchParams.get("to")).toBe("2026-04-10T00:00:00.000Z");
    expect(url.searchParams.get("timezone")).toBeTruthy();
    expect(url.searchParams.get("limit")).toBe("5");
    expect(url.searchParams.get("offset")).toBe("10");
    expect(url.searchParams.has("filter_expr")).toBe(false);
    expect(url.searchParams.has("bug_report_statuses")).toBe(false);
    expect(url.searchParams.has("free_text")).toBe(false);
  });

  it("sends the filter expression when one is given", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await call("bug_report_status:in:open");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("filter_expr")).toBe(
      "bug_report_status:in:open",
    );
  });

  it("returns data, throws on failure", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ a: 1 }));
    expect(await call()).toEqual({ a: 1 });

    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(call()).rejects.toThrow(ApiError);

    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(call()).rejects.toThrow(RequestError);
  });
});

describe("fetchBugReportsOverviewPlotFromServer", () => {
  const call = (filterExpr: string | null = null) =>
    fetchBugReportsOverviewPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      filterExpr,
    );

  it("sends the range, timezone and time group in the URL", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse([]));
    await call();
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/bugReports/plots/instances");
    expect(url.searchParams.get("from")).toBe("2026-04-01T00:00:00.000Z");
    expect(url.searchParams.get("to")).toBe("2026-04-10T00:00:00.000Z");
    expect(url.searchParams.get("timezone")).toBeTruthy();
    // A nine day range buckets by day.
    expect(url.searchParams.get("plot_time_group")).toBe("days");
    expect(url.searchParams.has("filter_expr")).toBe(false);
  });

  it("sends the filter expression when one is given", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse([]));
    await call("bug_report_status:in:open");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("filter_expr")).toBe(
      "bug_report_status:in:open",
    );
  });

  it("returns null when response data is null", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(null));
    expect(await call()).toBeNull();
  });

  it("returns data, throws on failure", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse([{ id: "v1" }]));
    expect(await call()).toEqual([{ id: "v1" }]);

    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(call()).rejects.toThrow(ApiError);

    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(call()).rejects.toThrow(RequestError);
  });
});

// ========================================================================
// Failure paths for the fetch functions that didn't get them in the
// happy-path tests above. Parameterized to keep it compact.
// ========================================================================
describe("fetch functions: failure paths", () => {
  const cases: Array<[string, () => Promise<unknown>]> = [
    [
      "fetchMemoryUsagePlotFromServer",
      () => fetchMemoryUsagePlotFromServer("a", isoFrom, isoTo, null),
    ],
    [
      "fetchMemoryUsageBreakdownFromServer",
      () => fetchMemoryUsageBreakdownFromServer("a", isoFrom, isoTo, null),
    ],
    [
      "fetchHighMemoryUsageSessionsFromServer",
      () =>
        fetchHighMemoryUsageSessionsFromServer("a", isoFrom, isoTo, null, 5, 0),
    ],
    [
      "fetchJourneyFromServer",
      () =>
        fetchJourneyFromServer(
          "app-a",
          "2026-04-01T00:00:00.000Z",
          "2026-04-10T00:00:00.000Z",
          null,
        ),
    ],
    [
      "fetchMetricsFromServer",
      () =>
        fetchMetricsFromServer(
          "app-a",
          "2026-04-01T00:00:00.000Z",
          "2026-04-10T00:00:00.000Z",
          null,
        ),
    ],
    [
      "fetchSessionReplayOverviewFromServer",
      () =>
        fetchSessionReplayOverviewFromServer(
          "app-a",
          "2026-04-01T00:00:00.000Z",
          "2026-04-10T00:00:00.000Z",
          null,
          10,
          0,
        ),
    ],
    [
      "fetchAuthzAndMembersFromServer",
      () => fetchAuthzAndMembersFromServer("t1"),
    ],
    [
      "fetchSessionReplayFromServer",
      () => fetchSessionReplayFromServer("a", "s"),
    ],
    [
      "fetchBugReportsOverviewFromServer",
      () =>
        fetchBugReportsOverviewFromServer(
          "app-a",
          "2026-04-01T00:00:00.000Z",
          "2026-04-10T00:00:00.000Z",
          null,
          5,
          0,
        ),
    ],
    [
      "fetchBugReportsOverviewPlotFromServer",
      () =>
        fetchBugReportsOverviewPlotFromServer(
          "app-a",
          "2026-04-01T00:00:00.000Z",
          "2026-04-10T00:00:00.000Z",
          null,
        ),
    ],
    ["fetchBugReportFromServer", () => fetchBugReportFromServer("a", "b")],
    [
      "fetchAlertsOverviewFromServer",
      () =>
        fetchAlertsOverviewFromServer(
          "app-a",
          "2026-04-01T00:00:00.000Z",
          "2026-04-10T00:00:00.000Z",
          20,
          0,
        ),
    ],
    [
      "fetchPendingInvitesFromServer",
      () => fetchPendingInvitesFromServer("t1"),
    ],
    [
      "fetchTeamSlackConnectUrlFromServer",
      () => fetchTeamSlackConnectUrlFromServer("t"),
    ],
    [
      "fetchTeamSlackStatusFromServer",
      () => fetchTeamSlackStatusFromServer("t1"),
    ],
    [
      "fetchAppThresholdPrefsFromServer",
      () => fetchAppThresholdPrefsFromServer("a"),
    ],
    ["fetchAppRetentionFromServer", () => fetchAppRetentionFromServer("a")],
    ["fetchSdkConfigFromServer", () => fetchSdkConfigFromServer("a")],
    ["fetchBillingInfoFromServer", () => fetchBillingInfoFromServer("t")],
    ["fetchUsageFromServer", () => fetchUsageFromServer("t")],
    [
      "fetchCheckoutSessionFromServer",
      () => fetchCheckoutSessionFromServer("t", "o"),
    ],
    ["fetchNotifPrefsFromServer", () => fetchNotifPrefsFromServer()],
    [
      "fetchNetworkEndpointsFromServer",
      () => fetchNetworkEndpointsFromServer("a", isoFrom, isoTo, null, "q"),
    ],
    [
      "fetchNetworkLatencyPlotFromServer",
      () =>
        fetchNetworkLatencyPlotFromServer("a", isoFrom, isoTo, null, "d", "p"),
    ],
    [
      "fetchNetworkTimelinePlotFromServer",
      () =>
        fetchNetworkTimelinePlotFromServer("a", isoFrom, isoTo, null, "d", "p"),
    ],
    [
      "fetchNetworkStatusCodesPlotFromServer",
      () =>
        fetchNetworkStatusCodesPlotFromServer(
          "a",
          isoFrom,
          isoTo,
          null,
          "",
          "",
        ),
    ],
    [
      "fetchNetworkEndpointStatusCodesPlotFromServer",
      () =>
        fetchNetworkEndpointStatusCodesPlotFromServer(
          "a",
          isoFrom,
          isoTo,
          null,
          "example.com",
          "/api/users",
        ),
    ],
  ];

  it.each(cases)("%s throws on non-ok", async (_name, fn) => {
    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(fn()).rejects.toThrow(ApiError);
  });

  it.each(cases)("%s throws on exception", async (_name, fn) => {
    mockApiClientFetch.mockRejectedValueOnce(new Error("boom"));
    await expect(fn()).rejects.toThrow(RequestError);
  });
});

// ========================================================================
// Mutation failure paths
// ========================================================================
describe("mutation functions: failure paths", () => {
  const mutations: Array<[string, () => Promise<unknown>]> = [
    ["createTeamFromServer", () => createTeamFromServer("x") as any],
    ["createAppFromServer", () => createAppFromServer("t", "a") as any],
    ["changeTeamNameFromServer", () => changeTeamNameFromServer("t", "x")],
    ["changeRoleFromServer", () => changeRoleFromServer("t", "admin", "m")],
    [
      "inviteMemberFromServer",
      () => inviteMemberFromServer("t", "x@y.z", "admin"),
    ],
    ["removeMemberFromServer", () => removeMemberFromServer("t", "m")],
    [
      "resendPendingInviteFromServer",
      () => resendPendingInviteFromServer("t", "i"),
    ],
    [
      "removePendingInviteFromServer",
      () => removePendingInviteFromServer("t", "i"),
    ],
    [
      "updateTeamSlackStatusFromServer",
      () => updateTeamSlackStatusFromServer("t", true),
    ],
    ["sendTestSlackAlertFromServer", () => sendTestSlackAlertFromServer("t")],
    [
      "updateAppThresholdPrefsFromServer",
      () => updateAppThresholdPrefsFromServer("a", {} as any),
    ],
    [
      "updateAppRetentionFromServer",
      () => updateAppRetentionFromServer("a", {} as any),
    ],
    ["changeAppNameFromServer", () => changeAppNameFromServer("a", "n")],
    ["changeAppApiKeyFromServer", () => changeAppApiKeyFromServer("a")],
    ["updateNotifPrefsFromServer", () => updateNotifPrefsFromServer({} as any)],
    ["updateSdkConfigFromServer", () => updateSdkConfigFromServer("a", {})],
    [
      "updateBugReportStatusFromServer",
      () => updateBugReportStatusFromServer("a", "b", 1),
    ],
    ["downgradeToFreeFromServer", () => downgradeToFreeFromServer("t")],
    ["undoDowngradeFromServer", () => undoDowngradeFromServer("t")],
    [
      "fetchCustomerPortalUrlFromServer",
      () => fetchCustomerPortalUrlFromServer("t", "url"),
    ],
  ];

  it.each(mutations)("%s throws on non-ok", async (_name, fn) => {
    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(fn()).rejects.toThrow(ApiError);
  });

  it.each(mutations)("%s throws on exception", async (_name, fn) => {
    mockApiClientFetch.mockRejectedValueOnce(new Error("boom"));
    await expect(fn()).rejects.toThrow(RequestError);
  });
});

// ========================================================================
// Additional branch coverage — NoData paths and the remaining failure
// branches.
// ========================================================================
describe("additional branch coverage", () => {
  it("fetchAppHealthPlotFromServer throws when the fetch throws", async () => {
    mockApiClientFetch.mockRejectedValueOnce(new Error("network down"));
    await expect(
      fetchAppHealthPlotFromServer(
        "app-a",
        "2026-04-01T00:00:00.000Z",
        "2026-04-10T00:00:00.000Z",
        null,
      ),
    ).rejects.toThrow(RequestError);
  });

  it("fetchUsageFromServer returns null on 404", async () => {
    mockApiClientFetch.mockResolvedValueOnce(errorResponse(404));
    const r = await fetchUsageFromServer("t1");
    expect(r).toBeNull();
  });

  it("fetchNetworkTimelinePlotFromServer returns null on a null body", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(null));
    const r = await fetchNetworkTimelinePlotFromServer(
      "a",
      isoFrom,
      isoTo,
      null,
      "",
      "",
    );
    expect(r).toBeNull();
  });

  it("fetchNetworkTrendsFromServer returns null on a null body", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(null));
    const r = await fetchNetworkTrendsFromServer("a", isoFrom, isoTo, null, 10);
    expect(r).toBeNull();
  });

  it("createTeamFromServer throws the server message on non-ok", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      mockResponse(false, 400, { error: "name taken" }),
    );
    await expect(createTeamFromServer("x")).rejects.toThrow("name taken");
  });

  it("reports a dropped connection as a RequestError naming the operation", async () => {
    mockApiClientFetch.mockRejectedValueOnce(new TypeError("Failed to fetch"));
    const err = await createTeamFromServer("x").catch((e) => e);
    expect(err).toBeInstanceOf(RequestError);
    expect(err.message).toBe("Failed to create team");
    expect(err.cause).toBeInstanceOf(TypeError);
  });

  it("reports an unreadable success body as a RequestError", async () => {
    mockApiClientFetch.mockResolvedValueOnce({
      ok: true,
      status: 200,
      json: async () => {
        throw new SyntaxError("Unexpected end of JSON input");
      },
    });
    const err = await createTeamFromServer("x").catch((e) => e);
    expect(err).toBeInstanceOf(RequestError);
    expect(err.message).toBe("Failed to create team");
  });

  it("createTeamFromServer falls back when the error body is not JSON", async () => {
    // A proxy that answers 502 with an HTML page makes res.json() throw.
    // The message that the user sees must still name the operation.
    mockApiClientFetch.mockResolvedValueOnce({
      ok: false,
      status: 502,
      json: async () => {
        throw new SyntaxError("Unexpected token '<'");
      },
    });
    const err = await createTeamFromServer("x").catch((e) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err.status).toBe(502);
    expect(err.message).toBe("Failed to create team");
  });

  it("createTeamFromServer throws on exception", async () => {
    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(createTeamFromServer("x")).rejects.toThrow(RequestError);
  });

  it("createAppFromServer throws the server message on non-ok", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      mockResponse(false, 400, { error: "oops" }),
    );
    await expect(createAppFromServer("t", "a")).rejects.toThrow("oops");
  });

  it("createAppFromServer throws on exception", async () => {
    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(createAppFromServer("t", "a")).rejects.toThrow(RequestError);
  });
});

// ========================================================================
// Errors (unified Crashes + ANRs)
// ========================================================================

describe("fetchErrorsOverviewFromServer", () => {
  const call = (filterExpr: string | null = null) =>
    fetchErrorsOverviewFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      filterExpr,
      5,
      0,
    );

  it("sends the range, timezone and page in the URL", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await call();
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/errorGroups");
    expect(url.searchParams.get("from")).toBe("2026-04-01T00:00:00.000Z");
    expect(url.searchParams.get("to")).toBe("2026-04-10T00:00:00.000Z");
    expect(url.searchParams.get("timezone")).toBeTruthy();
    expect(url.searchParams.get("limit")).toBe("5");
    expect(url.searchParams.get("offset")).toBe("0");
    expect(url.searchParams.get("include_trend")).toBe("true");
    expect(url.searchParams.has("filter_expr")).toBe(false);
  });

  it("appends limit/offset", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await fetchErrorsOverviewFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      null,
      25,
      100,
    );
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("limit")).toBe("25");
    expect(url.searchParams.get("offset")).toBe("100");
  });

  it("sends the filter expression when one is given", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await call("error_type:in:[Crash]");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("filter_expr")).toBe("error_type:in:[Crash]");
  });

  it("returns the body on 200", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({ results: [{ id: "g1" }] }),
    );
    expect(await call()).toEqual({ results: [{ id: "g1" }] });
  });

  it("throws on non-ok", async () => {
    mockApiClientFetch.mockResolvedValueOnce(errorResponse(500));
    await expect(call()).rejects.toThrow(ApiError);
  });

  it("throws on exception", async () => {
    mockApiClientFetch.mockRejectedValueOnce(new Error("boom"));
    await expect(call()).rejects.toThrow(RequestError);
  });
});

describe("fetchErrorsOverviewPlotFromServer", () => {
  const call = (filterExpr: string | null = null) =>
    fetchErrorsOverviewPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      filterExpr,
    );

  it("sends the range, timezone and time group in the URL", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse([]));
    await call();
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/errorGroups/plots/instances");
    expect(url.searchParams.get("from")).toBe("2026-04-01T00:00:00.000Z");
    expect(url.searchParams.get("to")).toBe("2026-04-10T00:00:00.000Z");
    expect(url.searchParams.get("timezone")).toBeTruthy();
    expect(url.searchParams.get("plot_time_group")).toBe("days");
    expect(url.searchParams.has("filter_expr")).toBe(false);
  });

  it("sends the filter expression when one is given", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse([]));
    await call("os_name:in:[android]");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("filter_expr")).toBe("os_name:in:[android]");
  });

  it("returns null on a null body", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(null));
    expect(await call()).toBeNull();
  });

  it("returns data, throws on failure", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse([{ data: [{ datetime: "x", instances: 1 }] }]),
    );
    expect(await call()).toEqual([{ data: [{ datetime: "x", instances: 1 }] }]);

    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(call()).rejects.toThrow(ApiError);

    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(call()).rejects.toThrow(RequestError);
  });
});

describe("fetchErrorsDetailsFromServer", () => {
  const call = (filterExpr: string | null = null, offset = 0) =>
    fetchErrorsDetailsFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      filterExpr,
      "group-1",
      1,
      offset,
    );

  it("hits /apps/:id/errorGroups/:id/errors with the range, timezone and page", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await call(null, 10);
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/errorGroups/group-1/errors");
    expect(url.searchParams.get("from")).toBe("2026-04-01T00:00:00.000Z");
    expect(url.searchParams.get("to")).toBe("2026-04-10T00:00:00.000Z");
    expect(url.searchParams.get("timezone")).toBeTruthy();
    expect(url.searchParams.get("limit")).toBe("1");
    expect(url.searchParams.get("offset")).toBe("10");
    expect(url.searchParams.has("filter_expr")).toBe(false);
  });

  it("sends the filter expression when one is given", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({ results: [] }));
    await call("user_id:eq:demo-user-id");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("filter_expr")).toBe("user_id:eq:demo-user-id");
  });

  it("returns the body on 200", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({ results: [{ id: "e1" }] }),
    );
    expect(await call()).toEqual({ results: [{ id: "e1" }] });
  });

  it("throws on non-ok", async () => {
    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(call()).rejects.toThrow(ApiError);
  });

  it("throws on exception", async () => {
    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(call()).rejects.toThrow(RequestError);
  });
});

describe("fetchErrorGroupCommonPathFromServer", () => {
  const call = () => fetchErrorGroupCommonPathFromServer("app-a", "group-1");

  it("hits /apps/:id/errorGroups/:id/path with no query params", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({ sessions_analyzed: 0, steps: [] }),
    );
    await call();
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe("/api/apps/app-a/errorGroups/group-1/path");
    expect(url.search).toBe("");
  });

  it("returns the body on 200", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({ sessions_analyzed: 3, steps: [] }),
    );
    const r = await call();
    expect((r as any).sessions_analyzed).toBe(3);
  });

  it("throws on non-ok", async () => {
    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(call()).rejects.toThrow(ApiError);
  });

  it("throws on exception", async () => {
    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(call()).rejects.toThrow(RequestError);
  });
});

describe("fetchErrorsDetailsPlotFromServer", () => {
  const call = (filterExpr: string | null = null) =>
    fetchErrorsDetailsPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      filterExpr,
      "group-1",
    );

  it("hits /apps/:id/errorGroups/:id/plots/instances with the range and time group", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse([{ data: [{ datetime: "x", instances: 1 }] }]),
    );
    await call();
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe(
      "/api/apps/app-a/errorGroups/group-1/plots/instances",
    );
    expect(url.searchParams.get("plot_time_group")).toBe("days");
    expect(url.searchParams.has("filter_expr")).toBe(false);
  });

  it("sends the filter expression when one is given", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse([]));
    await call("device_manufacturer:eq:Google");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("filter_expr")).toBe(
      "device_manufacturer:eq:Google",
    );
  });

  it("returns the body on 200", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse([{ data: [{ datetime: "x", instances: 1 }] }]),
    );
    expect(await call()).toEqual([{ data: [{ datetime: "x", instances: 1 }] }]);
  });

  it("returns null on a null body", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(null));
    expect(await call()).toBeNull();
  });

  it("throws on non-ok", async () => {
    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(call()).rejects.toThrow(ApiError);
  });

  it("throws on exception", async () => {
    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(call()).rejects.toThrow(RequestError);
  });
});

describe("fetchErrorsDistributionPlotFromServer", () => {
  const call = (filterExpr: string | null = null) =>
    fetchErrorsDistributionPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      filterExpr,
      "group-1",
    );

  const distribution = {
    os_version: {
      values: [{ value: "android 13", count: 5 }],
      other_count: 0,
      distinct_count: 1,
    },
  };

  it("hits /apps/:id/errorGroups/:id/plots/distribution with the range and timezone, no time group", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(distribution));
    await call();
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe(
      "/api/apps/app-a/errorGroups/group-1/plots/distribution",
    );
    expect(url.searchParams.get("from")).toBe("2026-04-01T00:00:00.000Z");
    expect(url.searchParams.get("to")).toBe("2026-04-10T00:00:00.000Z");
    expect(url.searchParams.get("timezone")).toBeTruthy();
    expect(url.searchParams.has("plot_time_group")).toBe(false);
    expect(url.searchParams.has("filter_expr")).toBe(false);
  });

  it("sends the filter expression when one is given", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(distribution));
    await call("network_type:eq:wifi");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("filter_expr")).toBe("network_type:eq:wifi");
  });

  it("returns the body when it is non-empty", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(distribution));
    expect(await call()).toEqual(distribution);
  });

  it("returns null on a null body", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(null));
    expect(await call()).toBeNull();
  });

  it("returns null on a body where every attribute is empty", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({
        os_version: { values: [], other_count: 0, distinct_count: 0 },
        country: { values: [], other_count: 0, distinct_count: 0 },
      }),
    );
    expect(await call()).toBeNull();
  });

  it("throws on non-ok", async () => {
    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(call()).rejects.toThrow(ApiError);
  });

  it("throws on exception", async () => {
    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(call()).rejects.toThrow(RequestError);
  });
});

describe("fetchErrorsAttributeDistributionPlotFromServer", () => {
  const call = (filterExpr: string | null = null) =>
    fetchErrorsAttributeDistributionPlotFromServer(
      "app-a",
      "2026-04-01T00:00:00.000Z",
      "2026-04-10T00:00:00.000Z",
      filterExpr,
      "group-1",
      "device",
    );

  const distribution = {
    values: [{ value: "Google - Pixel 8", count: 5 }],
    other_count: 0,
    distinct_count: 1,
  };

  it("hits /apps/:id/errorGroups/:id/plots/distribution/:attribute with the range and timezone", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(distribution));
    await call();
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.pathname).toBe(
      "/api/apps/app-a/errorGroups/group-1/plots/distribution/device",
    );
    expect(url.searchParams.get("from")).toBe("2026-04-01T00:00:00.000Z");
    expect(url.searchParams.get("to")).toBe("2026-04-10T00:00:00.000Z");
    expect(url.searchParams.get("timezone")).toBeTruthy();
    expect(url.searchParams.has("filter_expr")).toBe(false);
  });

  it("sends the filter expression when one is given", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(distribution));
    await call("network_type:eq:wifi");
    const url = new URL(lastFetchUrl(), "http://localhost");
    expect(url.searchParams.get("filter_expr")).toBe("network_type:eq:wifi");
  });

  it("returns the body", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse(distribution));
    expect(await call()).toEqual(distribution);
  });

  it("throws on non-ok", async () => {
    mockApiClientFetch.mockResolvedValueOnce(errorResponse());
    await expect(call()).rejects.toThrow(ApiError);
  });
});

// ========================================================================
// validateInvitesFromServer
// ========================================================================
describe("validateInvitesFromServer", () => {
  it("returns the body on 200", async () => {
    mockApiClientFetch.mockResolvedValueOnce(successResponse({}));
    const r = await validateInvitesFromServer("invite-1");
    expect(lastFetchUrl()).toContain("/api/auth/validateInvite");
    expect(lastFetchOpts().method).toBe("POST");
    expect(r).toBeUndefined();
  });

  it("throws on non-ok", async () => {
    mockApiClientFetch.mockResolvedValueOnce(errorResponse(400));
    await expect(validateInvitesFromServer("invite-1")).rejects.toThrow(
      ApiError,
    );
  });

  it("throws on exception", async () => {
    mockApiClientFetch.mockRejectedValueOnce(new Error("x"));
    await expect(validateInvitesFromServer("invite-1")).rejects.toThrow(
      RequestError,
    );
  });
});

// ========================================================================
// Funnels
// ========================================================================
describe("funnels", () => {
  const draft = {
    name: "Checkout",
    steps: [{ event_name: "cart_viewed" }, { event_name: "order_placed" }],
    conversion_window_seconds: 3600,
  };

  // The same instants as isoFrom and isoTo, written with an IST offset.
  const offsetFrom = "2026-04-01T05:30:00.000+05:30";
  const offsetTo = "2026-04-10T05:30:00.000+05:30";

  function lastFetchParams(): URLSearchParams {
    return new URL(lastFetchUrl(), "http://localhost").searchParams;
  }

  describe("fetchFunnelsFromServer", () => {
    it("sends the page, omits an empty search and returns the body", async () => {
      const body = {
        meta: { next: true, previous: false },
        results: [{ id: "f1", name: "Checkout" }],
      };
      mockApiClientFetch.mockResolvedValueOnce(successResponse(body));
      const result = await fetchFunnelsFromServer("app-a", "", 5, 10);
      const url = new URL(lastFetchUrl(), "http://localhost");
      expect(url.pathname).toBe("/api/apps/app-a/funnels");
      expect(url.searchParams.get("limit")).toBe("5");
      expect(url.searchParams.get("offset")).toBe("10");
      expect(url.searchParams.has("search")).toBe(false);
      expect(lastFetchOpts().method).toBeUndefined();
      expect(result).toEqual(body);
    });

    it("sends a search with reserved characters intact", async () => {
      mockApiClientFetch.mockResolvedValueOnce(
        successResponse({ results: [] }),
      );
      await fetchFunnelsFromServer("app-a", "sign up & pay", 5, 0);
      expect(lastFetchParams().get("search")).toBe("sign up & pay");
    });
  });

  it("fetchPinnedFunnelsFromServer GETs the pinned list and returns it", async () => {
    const body = { results: [{ id: "f1" }, { id: "f2" }] };
    mockApiClientFetch.mockResolvedValueOnce(successResponse(body));
    const result = await fetchPinnedFunnelsFromServer("app-a");
    expect(lastFetchUrl()).toBe("/api/apps/app-a/funnels/pinned");
    expect(lastFetchOpts().method).toBeUndefined();
    expect(result).toEqual(body);
  });

  describe("reorderPinnedFunnelsFromServer", () => {
    it("PUTs the ids in order and returns the saved list", async () => {
      const body = { results: [{ id: "f2" }, { id: "f1" }] };
      mockApiClientFetch.mockResolvedValueOnce(successResponse(body));
      const result = await reorderPinnedFunnelsFromServer("app-a", [
        "f2",
        "f1",
      ]);
      expect(lastFetchUrl()).toBe("/api/apps/app-a/funnels/pinned");
      expect(lastFetchOpts().method).toBe("PUT");
      expect(JSON.parse(lastFetchOpts().body)).toEqual({
        funnel_ids: ["f2", "f1"],
      });
      expect(result).toEqual(body);
    });

    it("keeps the 409 status and server message when the pins changed", async () => {
      mockApiClientFetch.mockResolvedValueOnce(
        mockResponse(false, 409, { error: "Pinned funnels have changed" }),
      );
      const err = await reorderPinnedFunnelsFromServer("app-a", ["f1"]).catch(
        (e) => e,
      );
      expect(err).toBeInstanceOf(ApiError);
      expect(err.status).toBe(409);
      expect(err.message).toBe("Pinned funnels have changed");
    });
  });

  describe("setFunnelPinnedFromServer", () => {
    it("PUTs the pin resource to pin and returns the funnel", async () => {
      mockApiClientFetch.mockResolvedValueOnce(
        successResponse({ id: "f1", pinned: true }),
      );
      const result = await setFunnelPinnedFromServer("app-a", "f1", true);
      expect(lastFetchUrl()).toBe("/api/apps/app-a/funnels/f1/pin");
      expect(lastFetchOpts().method).toBe("PUT");
      expect(result).toEqual({ id: "f1", pinned: true });
    });

    it("DELETEs the pin resource to unpin", async () => {
      mockApiClientFetch.mockResolvedValueOnce(
        successResponse({ id: "f1", pinned: false }),
      );
      await setFunnelPinnedFromServer("app-a", "f1", false);
      expect(lastFetchUrl()).toBe("/api/apps/app-a/funnels/f1/pin");
      expect(lastFetchOpts().method).toBe("DELETE");
    });

    it("names the pin or unpin operation in its failure message", async () => {
      mockApiClientFetch.mockResolvedValueOnce(errorResponse(500));
      await expect(
        setFunnelPinnedFromServer("app-a", "f1", true),
      ).rejects.toThrow("Failed to pin funnel");

      mockApiClientFetch.mockResolvedValueOnce(errorResponse(500));
      await expect(
        setFunnelPinnedFromServer("app-a", "f1", false),
      ).rejects.toThrow("Failed to unpin funnel");
    });
  });

  it("fetchFunnelFromServer GETs the funnel by id and returns it", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({ id: "f1", name: "Checkout" }),
    );
    const result = await fetchFunnelFromServer("app-a", "f1");
    expect(lastFetchUrl()).toBe("/api/apps/app-a/funnels/f1");
    expect(result).toEqual({ id: "f1", name: "Checkout" });
  });

  it("fetchFunnelEventNamesFromServer returns the results and truncated flag from the events endpoint", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({ results: ["app_open", "checkout"], truncated: true }),
    );
    const result = await fetchFunnelEventNamesFromServer("app-a", "");
    expect(lastFetchUrl()).toBe("/api/apps/app-a/funnels/events");
    expect(result).toEqual({
      results: ["app_open", "checkout"],
      truncated: true,
    });
  });

  it("fetchFunnelEventNamesFromServer sends the search encoded", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({ results: [], truncated: false }),
    );
    await fetchFunnelEventNamesFromServer("app-a", "add to&cart");
    expect(lastFetchUrl()).toBe(
      "/api/apps/app-a/funnels/events?search=add+to%26cart",
    );
  });

  it("fetchFilterKeys returns keys, groups, and the truncation flag", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({
        keys: [{ name: "custom.plan" }],
        key_groups: ["Custom Attributes"],
        custom_keys_truncated: true,
      }),
    );
    const result = await fetchFilterKeys("app-a", "sessions", []);
    expect(lastFetchUrl()).toBe("/api/apps/app-a/filters/keys?entity=sessions");
    expect(result).toEqual({
      keys: [{ name: "custom.plan" }],
      key_groups: ["Custom Attributes"],
      custom_keys_truncated: true,
    });
  });

  it("fetchFilterKeys URL-encodes the search text", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({
        keys: [],
        key_groups: [],
        custom_keys_truncated: false,
      }),
    );
    await fetchFilterKeys("app-a", "sessions", [], "is premium&plan");
    expect(lastFetchUrl()).toBe(
      "/api/apps/app-a/filters/keys?entity=sessions&search=is%20premium%26plan",
    );
  });

  it("createFunnelFromServer POSTs the draft and returns the created funnel", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({ id: "f9", ...draft }),
    );
    const result = await createFunnelFromServer("app-a", draft);
    expect(lastFetchUrl()).toBe("/api/apps/app-a/funnels");
    expect(lastFetchOpts().method).toBe("POST");
    expect(JSON.parse(lastFetchOpts().body)).toEqual(draft);
    expect(result).toEqual({ id: "f9", ...draft });
  });

  it("updateFunnelFromServer PATCHes the draft to the funnel", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({ id: "f1", ...draft }),
    );
    const result = await updateFunnelFromServer("app-a", "f1", draft);
    expect(lastFetchUrl()).toBe("/api/apps/app-a/funnels/f1");
    expect(lastFetchOpts().method).toBe("PATCH");
    expect(JSON.parse(lastFetchOpts().body)).toEqual(draft);
    expect(result).toEqual({ id: "f1", ...draft });
  });

  it("deleteFunnelFromServer DELETEs the funnel without reading the body", async () => {
    // A delete answers with no content, which must still count as success.
    mockApiClientFetch.mockResolvedValueOnce({
      ok: true,
      status: 204,
      json: async () => {
        throw new SyntaxError("Unexpected end of JSON input");
      },
    });
    const result = await deleteFunnelFromServer("app-a", "f1");
    expect(lastFetchUrl()).toBe("/api/apps/app-a/funnels/f1");
    expect(lastFetchOpts().method).toBe("DELETE");
    expect(result).toBeUndefined();
  });

  describe("fetchFunnelConversionFromServer", () => {
    it("sends the range in UTC and the timezone in the URL", async () => {
      mockApiClientFetch.mockResolvedValueOnce(successResponse({ steps: [] }));
      await fetchFunnelConversionFromServer(
        "app-a",
        "f1",
        offsetFrom,
        offsetTo,
        null,
      );
      const url = new URL(lastFetchUrl(), "http://localhost");
      expect(url.pathname).toBe("/api/apps/app-a/funnels/f1/conversion");
      expect(url.searchParams.get("from")).toBe(isoFrom);
      expect(url.searchParams.get("to")).toBe(isoTo);
      expect(url.searchParams.get("timezone")).toBeTruthy();
      expect(url.searchParams.has("filter_expr")).toBe(false);
    });

    it("sends the filter expression when one is given and returns the body", async () => {
      const body = {
        steps: [
          {
            event_name: "cart_viewed",
            users: 10,
            median_seconds_from_previous: null,
          },
          {
            event_name: "order_placed",
            users: 4,
            median_seconds_from_previous: 30,
          },
        ],
      };
      mockApiClientFetch.mockResolvedValueOnce(successResponse(body));
      const result = await fetchFunnelConversionFromServer(
        "app-a",
        "f1",
        isoFrom,
        isoTo,
        "version_name:in:[1.2.0]",
      );
      expect(lastFetchParams().get("filter_expr")).toBe(
        "version_name:in:[1.2.0]",
      );
      expect(result).toEqual(body);
    });
  });

  describe("fetchFunnelStepErrorsFromServer", () => {
    it("sends the step, the range in UTC, the timezone and the page in the URL", async () => {
      mockApiClientFetch.mockResolvedValueOnce(
        successResponse({ results: [] }),
      );
      await fetchFunnelStepErrorsFromServer(
        "app-a",
        "f1",
        2,
        offsetFrom,
        offsetTo,
        null,
        null,
        5,
        10,
      );
      const url = new URL(lastFetchUrl(), "http://localhost");
      expect(url.pathname).toBe("/api/apps/app-a/funnels/f1/errors");
      expect(url.searchParams.get("step")).toBe("2");
      expect(url.searchParams.get("from")).toBe(isoFrom);
      expect(url.searchParams.get("to")).toBe(isoTo);
      expect(url.searchParams.get("timezone")).toBeTruthy();
      expect(url.searchParams.get("limit")).toBe("5");
      expect(url.searchParams.get("offset")).toBe("10");
      expect(url.searchParams.has("quantile")).toBe(false);
      expect(url.searchParams.has("filter_expr")).toBe(false);
      expect(url.searchParams.has("sample_percent")).toBe(false);
    });

    it("sends the sample percent of the conversion", async () => {
      mockApiClientFetch.mockResolvedValueOnce(
        successResponse({ results: [] }),
      );
      await fetchFunnelStepErrorsFromServer(
        "app-a",
        "f1",
        2,
        isoFrom,
        isoTo,
        null,
        33.5,
        5,
        0,
      );
      expect(lastFetchParams().get("sample_percent")).toBe("33.5");
    });

    it("sends the filter expression when one is given and returns the body", async () => {
      const body = { meta: { next: false, previous: true }, results: [] };
      mockApiClientFetch.mockResolvedValueOnce(successResponse(body));
      const result = await fetchFunnelStepErrorsFromServer(
        "app-a",
        "f1",
        2,
        isoFrom,
        isoTo,
        "os_name:in:[android]",
        null,
        5,
        10,
      );
      expect(lastFetchParams().get("filter_expr")).toBe("os_name:in:[android]");
      expect(result).toEqual(body);
    });
  });

  const quantileFetches: Array<
    [
      string,
      string,
      (
        ...args: Parameters<typeof fetchFunnelStepTracesFromServer>
      ) => Promise<unknown>,
    ]
  > = [
    [
      "fetchFunnelStepTracesFromServer",
      "traces",
      fetchFunnelStepTracesFromServer,
    ],
    [
      "fetchFunnelStepNetworkFromServer",
      "network",
      fetchFunnelStepNetworkFromServer,
    ],
  ];

  it.each(quantileFetches)(
    "%s sends the step, quantile, the range in UTC and the page in the URL",
    async (_name, segment, fetchStep) => {
      mockApiClientFetch.mockResolvedValueOnce(
        successResponse({ results: [] }),
      );
      await fetchStep(
        "app-a",
        "f1",
        1,
        "p95",
        offsetFrom,
        offsetTo,
        null,
        null,
        5,
        15,
      );
      const url = new URL(lastFetchUrl(), "http://localhost");
      expect(url.pathname).toBe(`/api/apps/app-a/funnels/f1/${segment}`);
      expect(url.searchParams.get("step")).toBe("1");
      expect(url.searchParams.get("quantile")).toBe("p95");
      expect(url.searchParams.get("from")).toBe(isoFrom);
      expect(url.searchParams.get("to")).toBe(isoTo);
      expect(url.searchParams.get("timezone")).toBeTruthy();
      expect(url.searchParams.get("limit")).toBe("5");
      expect(url.searchParams.get("offset")).toBe("15");
      expect(url.searchParams.has("filter_expr")).toBe(false);
    },
  );

  it.each(quantileFetches)(
    "%s sends the filter expression and returns the body",
    async (_name, _segment, fetchStep) => {
      const body = { meta: { next: true, previous: false }, results: [] };
      mockApiClientFetch.mockResolvedValueOnce(successResponse(body));
      const result = await fetchStep(
        "app-a",
        "f1",
        1,
        "p50",
        isoFrom,
        isoTo,
        "network_type:eq:wifi",
        null,
        5,
        0,
      );
      expect(lastFetchParams().get("filter_expr")).toBe("network_type:eq:wifi");
      expect(result).toEqual(body);
    },
  );

  describe("fetchFunnelTrendFromServer", () => {
    it("sends the period and timezone without a date range", async () => {
      mockApiClientFetch.mockResolvedValueOnce(
        successResponse({ event_names: [], points: [], builds: [] }),
      );
      await fetchFunnelTrendFromServer("app-a", "f1", "week", null, false);
      const url = new URL(lastFetchUrl(), "http://localhost");
      expect(url.pathname).toBe("/api/apps/app-a/funnels/f1/trend");
      expect(url.searchParams.get("period")).toBe("week");
      expect(url.searchParams.get("timezone")).toBeTruthy();
      expect(url.searchParams.has("from")).toBe(false);
      expect(url.searchParams.has("to")).toBe(false);
      expect(url.searchParams.has("filter_expr")).toBe(false);
      expect(url.searchParams.has("builds")).toBe(false);
    });

    it("asks for builds when they are wanted", async () => {
      mockApiClientFetch.mockResolvedValueOnce(
        successResponse({ event_names: [], points: [], builds: [] }),
      );
      await fetchFunnelTrendFromServer("app-a", "f1", "week", null, true);
      expect(lastFetchParams().get("builds")).toBe("true");
    });

    it("sends the filter expression when one is given and returns the body", async () => {
      const body = {
        event_names: ["app_open"],
        points: [
          {
            datetime: "2026-04-01",
            steps: [{ users: 3, median_seconds_from_previous: null }],
            median_seconds_to_convert: null,
            complete: false,
          },
        ],
        builds: [],
      };
      mockApiClientFetch.mockResolvedValueOnce(successResponse(body));
      const result = await fetchFunnelTrendFromServer(
        "app-a",
        "f1",
        "month",
        "version_name:in:[1.2.0]",
        false,
      );
      expect(lastFetchParams().get("period")).toBe("month");
      expect(lastFetchParams().get("filter_expr")).toBe(
        "version_name:in:[1.2.0]",
      );
      expect(result).toEqual(body);
    });
  });

  const failures: Array<[string, string, () => Promise<any>]> = [
    [
      "fetchFunnelsFromServer",
      "Failed to fetch funnels",
      () => fetchFunnelsFromServer("a", "", 5, 0),
    ],
    [
      "fetchPinnedFunnelsFromServer",
      "Failed to fetch pinned funnels",
      () => fetchPinnedFunnelsFromServer("a"),
    ],
    [
      "reorderPinnedFunnelsFromServer",
      "Failed to reorder pinned funnels",
      () => reorderPinnedFunnelsFromServer("a", ["f1"]),
    ],
    [
      "fetchFunnelFromServer",
      "Failed to fetch funnel",
      () => fetchFunnelFromServer("a", "f1"),
    ],
    [
      "fetchFunnelEventNamesFromServer",
      "Failed to fetch events",
      () => fetchFunnelEventNamesFromServer("a", ""),
    ],
    [
      "createFunnelFromServer",
      "Failed to create funnel",
      () => createFunnelFromServer("a", draft),
    ],
    [
      "updateFunnelFromServer",
      "Failed to update funnel",
      () => updateFunnelFromServer("a", "f1", draft),
    ],
    [
      "deleteFunnelFromServer",
      "Failed to delete funnel",
      () => deleteFunnelFromServer("a", "f1"),
    ],
    [
      "fetchFunnelConversionFromServer",
      "Failed to fetch funnel conversion",
      () => fetchFunnelConversionFromServer("a", "f1", isoFrom, isoTo, null),
    ],
    [
      "fetchFunnelStepErrorsFromServer",
      "Failed to fetch funnel step errors",
      () =>
        fetchFunnelStepErrorsFromServer(
          "a",
          "f1",
          0,
          isoFrom,
          isoTo,
          null,
          null,
          5,
          0,
        ),
    ],
    [
      "fetchFunnelStepTracesFromServer",
      "Failed to fetch funnel step traces",
      () =>
        fetchFunnelStepTracesFromServer(
          "a",
          "f1",
          0,
          "p95",
          isoFrom,
          isoTo,
          null,
          null,
          5,
          0,
        ),
    ],
    [
      "fetchFunnelStepNetworkFromServer",
      "Failed to fetch funnel step network requests",
      () =>
        fetchFunnelStepNetworkFromServer(
          "a",
          "f1",
          0,
          "p95",
          isoFrom,
          isoTo,
          null,
          null,
          5,
          0,
        ),
    ],
    [
      "fetchFunnelTrendFromServer",
      "Failed to fetch funnel trend",
      () => fetchFunnelTrendFromServer("a", "f1", "day", null, false),
    ],
  ];

  it.each(failures)(
    "%s throws an ApiError naming the operation on non-ok",
    async (_name, message, fn) => {
      mockApiClientFetch.mockResolvedValueOnce(errorResponse(500));
      const err = await fn().catch((e) => e);
      expect(err).toBeInstanceOf(ApiError);
      expect(err.status).toBe(500);
      expect(err.message).toBe(message);
    },
  );

  it.each(failures)(
    "%s throws a RequestError naming the operation on exception",
    async (_name, message, fn) => {
      mockApiClientFetch.mockRejectedValueOnce(new Error("boom"));
      const err = await fn().catch((e) => e);
      expect(err).toBeInstanceOf(RequestError);
      expect(err.message).toBe(message);
    },
  );
});

// ========================================================================
// Custom dashboards
// ========================================================================
describe("dashboards", () => {
  const offsetFrom = "2026-04-01T05:30:00.000+05:30";
  const offsetTo = "2026-04-10T05:30:00.000+05:30";
  const spec = {
    chart_type: "stat" as const,
    calculations: [{ name: "n", collection: "events", op: "count" }],
  };
  const layout = { x: 0, y: 0, w: 6, h: 4 };
  const tileDraft = { name: "Events", description: "d", spec };
  const base = "/api/apps/app-a/dashboards";

  function sentUrl() {
    return new URL(lastFetchUrl(), "http://localhost");
  }

  type Case = {
    name: string;
    call: () => Promise<unknown>;
    path: string;
    method?: string;
    body?: unknown;
    noContent?: boolean;
    message: string;
  };

  const cases: Case[] = [
    {
      name: "fetchPinnedDashboardsFromServer",
      call: () => fetchPinnedDashboardsFromServer("app-a"),
      path: `${base}/pinned`,
      message: "Failed to fetch pinned dashboards",
    },
    {
      name: "reorderPinnedDashboardsFromServer",
      call: () => reorderPinnedDashboardsFromServer("app-a", ["d2", "d1"]),
      path: `${base}/pinned`,
      method: "PUT",
      body: { dashboard_ids: ["d2", "d1"] },
      message: "Failed to reorder pinned dashboards",
    },
    {
      name: "setDashboardPinnedFromServer pin",
      call: () => setDashboardPinnedFromServer("app-a", "d1", true),
      path: `${base}/d1/pin`,
      method: "PUT",
      message: "Failed to pin dashboard",
    },
    {
      name: "setDashboardPinnedFromServer unpin",
      call: () => setDashboardPinnedFromServer("app-a", "d1", false),
      path: `${base}/d1/pin`,
      method: "DELETE",
      message: "Failed to unpin dashboard",
    },
    {
      name: "fetchDashboardFromServer",
      call: () => fetchDashboardFromServer("app-a", "d1"),
      path: `${base}/d1`,
      message: "Failed to fetch dashboard",
    },
    {
      name: "createDashboardFromServer",
      call: () =>
        createDashboardFromServer("app-a", {
          name: "Health",
          description: "x",
        }),
      path: base,
      method: "POST",
      body: { name: "Health", description: "x" },
      message: "Failed to create dashboard",
    },
    {
      name: "updateDashboardFromServer",
      call: () =>
        updateDashboardFromServer("app-a", "d1", {
          name: "New",
          description: "x",
        }),
      path: `${base}/d1`,
      method: "PATCH",
      body: { name: "New", description: "x" },
      message: "Failed to update dashboard",
    },
    {
      name: "deleteDashboardFromServer",
      call: () => deleteDashboardFromServer("app-a", "d1"),
      path: `${base}/d1`,
      method: "DELETE",
      noContent: true,
      message: "Failed to delete dashboard",
    },
    {
      name: "createDashboardTileFromServer",
      call: () =>
        createDashboardTileFromServer("app-a", "d1", tileDraft, layout),
      path: `${base}/d1/tiles`,
      method: "POST",
      body: { ...tileDraft, layout },
      message: "Failed to add tile",
    },
    {
      name: "updateDashboardTileFromServer",
      call: () => updateDashboardTileFromServer("app-a", "d1", "t1", tileDraft),
      path: `${base}/d1/tiles/t1`,
      method: "PATCH",
      body: tileDraft,
      message: "Failed to update tile",
    },
    {
      name: "deleteDashboardTileFromServer",
      call: () => deleteDashboardTileFromServer("app-a", "d1", "t1"),
      path: `${base}/d1/tiles/t1`,
      method: "DELETE",
      noContent: true,
      message: "Failed to remove tile",
    },
    {
      name: "saveDashboardLayoutFromServer",
      call: () =>
        saveDashboardLayoutFromServer("app-a", "d1", [{ id: "t1", ...layout }]),
      path: `${base}/d1/layout`,
      method: "PUT",
      body: { tiles: [{ id: "t1", ...layout }] },
      message: "Failed to save the layout",
    },
    {
      name: "fetchTileCollectionsFromServer",
      call: () => fetchTileCollectionsFromServer("app-a"),
      path: `${base}/collections`,
      message: "Failed to fetch the collections",
    },
  ];

  it.each(cases)(
    "$name sends the expected request and returns its response",
    async ({ call, path, method, body, noContent }) => {
      mockApiClientFetch.mockResolvedValueOnce(
        noContent
          ? {
              ok: true,
              status: 204,
              json: async () => {
                throw new SyntaxError("Unexpected end of JSON input");
              },
            }
          : successResponse({ ok: 1 }),
      );
      expect(await call()).toEqual(noContent ? undefined : { ok: 1 });
      expect(sentUrl().pathname + sentUrl().search).toBe(path);
      expect(lastFetchOpts().method).toBe(method);
      if (body === undefined) {
        expect(lastFetchOpts().body).toBeUndefined();
      } else {
        expect(JSON.parse(lastFetchOpts().body)).toEqual(body);
      }
    },
  );

  const rangeCases: [
    string,
    (filter: string | null) => Promise<unknown>,
    string,
    string | undefined,
    string,
  ][] = [
    [
      "fetchDashboardTileDataFromServer",
      (filter) =>
        fetchDashboardTileDataFromServer(
          "app-a",
          "d1",
          "t1",
          offsetFrom,
          offsetTo,
          filter,
        ),
      `${base}/d1/tiles/t1/data`,
      undefined,
      "Failed to run the tile query",
    ],
    [
      "fetchTileQueryPreviewFromServer",
      (filter) =>
        fetchTileQueryPreviewFromServer(
          "app-a",
          spec,
          offsetFrom,
          offsetTo,
          filter,
        ),
      `${base}/query`,
      "POST",
      "Failed to run the query",
    ],
  ];

  it.each(rangeCases)(
    "%s sends the UTC range, timezone and filter, omitting an empty filter",
    async (_name, call, path, method) => {
      mockApiClientFetch.mockResolvedValue(successResponse({ rows: [] }));
      await call("version_name:in:1.0");
      expect(sentUrl().pathname).toBe(path);
      expect(Object.fromEntries(sentUrl().searchParams)).toEqual({
        from: isoFrom,
        to: isoTo,
        timezone: expect.stringMatching(/./),
        filter_expr: "version_name:in:1.0",
      });
      expect(lastFetchOpts().method).toBe(method);
      if (method === "POST") {
        expect(JSON.parse(lastFetchOpts().body)).toEqual({ spec });
      }
      await call(null);
      expect(sentUrl().searchParams.has("filter_expr")).toBe(false);
    },
  );

  it("fetchDashboardsFromServer sends pagination and preserves search characters", async () => {
    mockApiClientFetch.mockResolvedValue(successResponse({ results: [] }));
    await fetchDashboardsFromServer("app-a", "", 5, 10);
    expect(sentUrl().pathname).toBe(base);
    expect(sentUrl().searchParams.get("limit")).toBe("5");
    expect(sentUrl().searchParams.get("offset")).toBe("10");
    expect(sentUrl().searchParams.has("search")).toBe(false);
    expect(lastFetchOpts().method).toBeUndefined();
    await fetchDashboardsFromServer("app-a", "a & b", 5, 0);
    expect(sentUrl().searchParams.get("search")).toBe("a & b");
  });

  it("fetchTileFieldsFromServer sends collections, names and search, omitting empty ones, then maps the response to filter keys", async () => {
    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({
        fields: [
          { name: "version_name", label: "Version", group: "Version" },
          { name: "custom.total", label: "total", group: "Custom Attributes" },
        ],
        field_groups: ["Version", "Custom Attributes"],
        custom_fields_truncated: true,
        name_errors: [{ name: "custom.x", message: "unknown" }],
      }),
    );
    const result = await fetchTileFieldsFromServer(
      "app-a",
      ["events", "errors"],
      ["custom.total"],
      "ver sion",
    );
    expect(sentUrl().pathname).toBe(`${base}/fields`);
    expect(sentUrl().searchParams.getAll("collection")).toEqual([
      "events",
      "errors",
    ]);
    expect(sentUrl().searchParams.getAll("name")).toEqual(["custom.total"]);
    expect(sentUrl().searchParams.get("search")).toBe("ver sion");
    expect(result).toEqual({
      keys: [
        { name: "version_name", label: "Version", key_group: "Version" },
        {
          name: "custom.total",
          label: "total",
          key_group: "Custom Attributes",
        },
      ],
      key_groups: ["Version", "Custom Attributes"],
      custom_keys_truncated: true,
      name_errors: [{ name: "custom.x", message: "unknown" }],
    });

    mockApiClientFetch.mockResolvedValueOnce(
      successResponse({
        fields: [],
        field_groups: [],
        custom_fields_truncated: false,
        name_errors: [],
      }),
    );
    await fetchTileFieldsFromServer("app-a", ["events"], []);
    expect(sentUrl().searchParams.has("search")).toBe(false);
    expect(sentUrl().searchParams.has("name")).toBe(false);
  });

  it("fetchTileFieldValuesFromServer sends the field, collections and search", async () => {
    const body = { values: [{ text: "Crash" }], truncated: false };
    mockApiClientFetch.mockResolvedValueOnce(successResponse(body));
    const result = await fetchTileFieldValuesFromServer(
      "app-a",
      ["errors", "events"],
      "error_type",
      "cr&sh",
    );
    expect(sentUrl().pathname).toBe(`${base}/fields/values`);
    expect(sentUrl().searchParams.get("field")).toBe("error_type");
    expect(sentUrl().searchParams.getAll("collection")).toEqual([
      "errors",
      "events",
    ]);
    expect(sentUrl().searchParams.get("search")).toBe("cr&sh");
    expect(result).toEqual(body);
    mockApiClientFetch.mockResolvedValueOnce(successResponse(body));
    await fetchTileFieldValuesFromServer("app-a", ["errors"], "error_type", "");
    expect(sentUrl().searchParams.has("search")).toBe(false);
  });

  it("tileCollections lists each collection of a spec once", () => {
    expect(
      tileCollections({
        chart_type: "line_time",
        calculations: [
          { name: "a", collection: "errors", op: "count" },
          { name: "b", collection: "http", op: "count" },
          { name: "c", collection: "errors", op: "count" },
        ],
      }),
    ).toEqual(["errors", "http"]);
  });

  const allCalls: [string, string, () => Promise<any>][] = [
    ...cases.map((c): [string, string, () => Promise<any>] => [
      c.name,
      c.message,
      c.call,
    ]),
    ...rangeCases.map((r): [string, string, () => Promise<any>] => [
      r[0],
      r[4],
      () => r[1](null),
    ]),
    [
      "fetchDashboardsFromServer",
      "Failed to fetch dashboards",
      () => fetchDashboardsFromServer("a", "", 5, 0),
    ],
    [
      "fetchTileFieldsFromServer",
      "Failed to fetch the fields",
      () => fetchTileFieldsFromServer("a", ["events"], []),
    ],
    [
      "fetchTileFieldValuesFromServer",
      "Failed to fetch the field values",
      () => fetchTileFieldValuesFromServer("a", ["events"], "f", ""),
    ],
  ];

  it.each(allCalls)(
    "%s throws an ApiError with the server's message or its fallback message, and a RequestError when the request fails",
    async (_name, message, call) => {
      mockApiClientFetch.mockResolvedValueOnce(
        errorResponse(400, { error: "bad spec" }),
      );
      const withBody = await call().catch((e: any) => e);
      expect(withBody).toBeInstanceOf(ApiError);
      expect(withBody.status).toBe(400);
      expect(withBody.message).toBe("bad spec");

      mockApiClientFetch.mockResolvedValueOnce({
        ok: false,
        status: 502,
        json: async () => {
          throw new SyntaxError("not json");
        },
      });
      const noBody = await call().catch((e: any) => e);
      expect(noBody).toBeInstanceOf(ApiError);
      expect(noBody.status).toBe(502);
      expect(noBody.message).toBe(message);

      mockApiClientFetch.mockRejectedValueOnce(new Error("boom"));
      const failed = await call().catch((e: any) => e);
      expect(failed).toBeInstanceOf(RequestError);
      expect(failed.message).toBe(message);
    },
  );
});
