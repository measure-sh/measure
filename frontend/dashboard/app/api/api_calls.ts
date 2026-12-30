/**
 * Every server call the dashboard makes lives in this file, as a function
 * that builds a URL and hands it to `request` below. A fetcher returns the
 * response body.
 *
 * TanStack Query holds whether a call is in flight, and the hooks in
 * app/query/hooks.ts pass that to components.
 *
 * `request` throws on failure: an ApiError when the server answered and
 * rejected the call, carrying the HTTP status, or a RequestError when no
 * answer came back, such as a dropped connection or an unreadable body.
 * Catch ApiError and check `status` where a code is an outcome rather than
 * a fault.
 *
 * An empty result is a return value: null, an empty array, or a
 * discriminated union when the emptiness has several causes the user needs
 * to know about.
 *
 * A new fetcher needs a URL, a failure message naming the operation for
 * when the server sends no error of its own, and a return type.
 */

import {
  formatUserInputDateToServerFormat,
  getPlotTimeGroupForRange,
  getTimeZoneForServer,
} from "../utils/time_utils";
import { navigateTo } from "../utils/navigation";
import { apiClient } from "./api_client";
import { ApiError, RequestError } from "./api_error";
import type {
  ExprTree,
  ExprTreeCondition,
  FilterKey,
  FilterKeysResponse,
  FilterValue,
} from "./filter_types";

export type Team = {
  id: string;
  name: string;
};

export type PendingInvite = {
  id: string;
  invited_by_user_id: string;
  invited_by_email: string;
  invited_to_team_id: string;
  role: string;
  email: string;
  created_at: string;
  updated_at: string;
  valid_until: string;
};

// Sample percentiles per time bucket and app version/build, across device tiers.
// Memory values are in KiB (1024 bytes).
export type MemoryUsagePlotPoint = {
  version: string;
  datetime: string;
  p50: number | null;
  p90: number | null;
  p95: number | null;
  p99: number | null;
  sample_count: number;
};

// One table row per device tier over the entire selected date range.
// Percentiles are computed from samples, and memory values use KB (1024 bytes).
export type MemoryUsageBreakdownRow = {
  device_total_memory_tier: string;
  p50: number | null;
  p90: number | null;
  p95: number | null;
  session_count: number;
  sample_count: number;
};

// other_count totals the occurrences of the values not listed in values.
export type AttributeDistributionResponse = {
  values: { value: string; count: number }[];
  other_count: number;
  distinct_count: number;
};

export type ErrorDistributionResponse = Record<
  string,
  AttributeDistributionResponse
>;

export type HighMemoryUsageSession = {
  session_id: string;
  app_id: string;
  first_event_time: string;
  last_event_time: string;
  peak_memory_kb: number;
  target_memory_kb?: number;
  percent_of_target?: number;
  peak_memory_limit_utilization?: number;
  available_memory_at_peak_utilization_kb?: number;
  attribute: {
    app_version: string;
    app_build: string;
    device_name: string;
    device_model: string;
    device_manufacturer: string;
    device_total_memory: number;
    os_name: string;
    os_version: string;
  };
};

export type HighMemoryUsageSessionsResponse = {
  meta: { next: boolean; previous: boolean };
  results: HighMemoryUsageSession[] | null;
};

export type Profile = {
  id: string;
  app_id: string;
  session_id: string;
  timestamp: string;
  trigger: string;
  format: string;
  attribute: {
    app_version: string;
    app_build: string;
    os_name: string;
    os_version: string;
    device_manufacturer: string;
    device_model: string;
  };
  attachments: {
    id: string;
    name: string;
    type: string;
    key: string;
    location: string;
  }[];
};

export type ProfilesResponse = {
  meta: { next: boolean; previous: boolean };
  results: Profile[] | null;
};

export const emptyProfilesResponse: ProfilesResponse = {
  meta: { next: false, previous: false },
  results: [],
};

export type App = {
  id: string;
  team_id: string;
  name: string;
  api_key: {
    created_at: string;
    key: string;
    last_seen: string | null;
    revoked: boolean;
  };
  onboarded: boolean;
  created_at: string;
  updated_at: string;
  os_names: string[] | null;
  onboarded_at: string | null;
  unique_identifier: string | null;
};

export const emptyMetrics = {
  adoption: {
    all_versions: 0,
    selected_version: 0,
    adoption: 0,
    no_data: false,
  },
  anr_free_sessions: {
    anr_free_sessions: 0,
    unselected_anr_free_sessions: 0,
    no_data: false,
    unselected_no_data: false,
  },
  app_hang_free_sessions: null as {
    app_hang_free_sessions: number;
    unselected_app_hang_free_sessions: number;
    no_data: boolean;
    unselected_no_data: boolean;
  } | null,
  cold_launch: {
    p95: 0,
    unselected_p95: 0,
    no_data: false,
    unselected_no_data: false,
  },
  crash_free_sessions: {
    crash_free_sessions: 0,
    unselected_crash_free_sessions: 0,
    no_data: false,
    unselected_no_data: false,
  },
  hot_launch: {
    p95: 0,
    unselected_p95: 0,
    no_data: false,
    unselected_no_data: false,
  },
  perceived_anr_free_sessions: {
    perceived_anr_free_sessions: 0,
    unselected_perceived_anr_free_sessions: 0,
    no_data: false,
    unselected_no_data: false,
  },
  perceived_crash_free_sessions: {
    perceived_crash_free_sessions: 0,
    unselected_perceived_crash_free_sessions: 0,
    no_data: false,
    unselected_no_data: false,
  },
  sizes: {
    average_app_size: 0,
    selected_app_size: 0,
    delta: 0,
    no_data: false,
    multiple_versions: false,
  },
  warm_launch: {
    p95: 0,
    unselected_p95: 0,
    no_data: false,
    unselected_no_data: false,
  },
};

export const emptySessionReplayOverviewResponse = {
  meta: {
    next: false,
    previous: false,
  },
  results: [] as {
    session_id: string;
    app_id: string;
    first_event_time: string;
    last_event_time: string;
    duration: string;
    attribute: {
      app_version: string;
      app_build: string;
      user_id: string;
      device_name: string;
      device_model: string;
      device_manufacturer: string;
      os_name: string;
      os_version: string;
    };
  }[],
};

export const emptySpansResponse = {
  meta: {
    next: false,
    previous: false,
  },
  results: [] as {
    app_id: string;
    span_name: string;
    span_id: string;
    trace_id: string;
    status: number;
    start_time: string;
    end_time: string;
    duration: number;
    app_version: string;
    app_build: string;
    os_name: string;
    os_version: string;
    device_manufacturer: string;
    device_model: string;
  }[],
};

export type MemoryErrorStack = {
  thread_id: number;
  thread_name: string;
  frames: string[];
};

export type MemoryErrorTool = "gwp_asan" | "mte";

export type MemoryErrorType =
  | "use_after_free"
  | "double_free"
  | "invalid_free"
  | "buffer_overflow"
  | "buffer_underflow"
  | "unknown";

export type MemoryError = {
  tool: MemoryErrorTool;
  type: MemoryErrorType;
  address: string;
  size: number;
  deallocation: MemoryErrorStack | null;
  allocation: MemoryErrorStack | null;
};

export const emptyErrorGroup = {
  id: "",
  app_id: "",
  type: "",
  error_type: "",
  severity: "",
  is_custom: false,
  message: "",
  method_name: "",
  file_name: "",
  line_number: 0,
  memory_error: false,
  count: 0,
  users: 0,
  sessions: 0,
  last_seen: "",
  trend: [] as { datetime: string; instances: number }[],
  updated_at: "",
};

export const emptyErrorsOverviewResponse = {
  meta: {
    next: false,
    previous: false,
    plot_time_group: "",
  },
  results: [] as (typeof emptyErrorGroup)[],
};

const emptyErrorGroupDetailsItem = {
  id: "",
  session_id: "",
  has_replay: false,
  timestamp: "",
  type: "",
  attribute: {
    installation_id: "",
    app_version: "",
    app_build: "",
    app_unique_id: "",
    measure_sdk_version: "",
    platform: "",
    thread_name: "",
    user_id: "",
    device_name: "",
    device_model: "",
    device_manufacturer: "",
    device_type: "",
    device_is_foldable: false,
    device_is_physical: false,
    device_density_dpi: 0,
    device_width_px: 0,
    device_height_px: 0,
    device_density: 0.0,
    device_locale: "",
    device_low_power_mode: false,
    device_thermal_throttling_enabled: false,
    device_cpu_arch: "",
    os_name: "",
    os_version: "",
    os_page_size: 0,
    network_type: "",
    network_provider: "",
    network_generation: "",
  },
  exception: {
    title: "",
    stacktrace: "",
    message: "",
    cause: "",
    memory_error: null,
  } as {
    title: string;
    name?: string;
    thread_name?: string;
    stacktrace: string;
    message: string;
    cause: string;
    memory_error: MemoryError | null;
  } | null,
  anr: {
    title: "",
    stacktrace: "",
    subject: "",
    cause: "",
    blamed_thread: "",
  } as {
    title: string;
    stacktrace: string;
    subject: string;
    cause: string;
    blamed_thread: string;
  } | null,
  app_hang: null as {
    title: string;
    stacktrace: string;
    thread_name: string;
    duration: number;
    state: string;
  } | null,
  severity: "",
  num_code: 0 as number | null,
  code: "",
  meta: null as Record<string, unknown> | null,
  user_defined_attribute: null as Record<string, unknown> | null,
  attachments: [
    {
      id: "",
      name: "",
      type: "",
      key: "",
      location: "",
    },
  ],
  threads: [
    {
      name: "",
      frames: [""],
    },
  ],
};

export const emptyErrorGroupDetails = {
  meta: {
    next: true,
    previous: false,
  },
  results: [] as (typeof emptyErrorGroupDetailsItem)[],
};

export const defaultAuthzAndMembers = {
  can_invite_roles: ["viewer"],
  can_update_bug_reports: false,
  can_change_funnels: false,
  can_change_dashboards: false,
  can_change_billing: false,
  can_create_app: false,
  can_rename_app: false,
  can_change_retention: false,
  can_rotate_api_key: false,
  can_write_sdk_config: false,
  can_rename_team: false,
  can_manage_slack: false,
  can_change_app_threshold_prefs: false,
  members: [
    {
      id: "",
      name: null,
      email: "",
      role: "",
      last_sign_in_at: "",
      created_at: "",
      authz: {
        current_user_assignable_roles_for_member: [""],
        current_user_can_remove_member: true,
      },
    },
  ],
};

export const defaultAppThresholdPrefs = {
  error_good_threshold: 95,
  error_caution_threshold: 85,
  error_spike_min_count_threshold: 100,
  error_spike_min_rate_threshold: 0.5,
};

export const emptyTrace = {
  app_id: "",
  trace_id: "",
  session_id: "",
  has_replay: false,
  user_id: "",
  start_time: "",
  end_time: "",
  duration: 0,
  app_version: "",
  os_version: "",
  device_model: "",
  device_manufacturer: "",
  network_type: "",
  spans: [
    {
      span_name: "",
      span_id: "",
      parent_id: "",
      status: 0,
      start_time: "",
      end_time: "",
      duration: 0,
      thread_name: "",
      user_defined_attributes: null,
      checkpoints: [
        {
          name: "",
          timestamp: "",
        },
      ],
    },
  ],
};

export const emptyNotifPrefs = {
  fatal_error_spike: true,
  anr_app_hang_spike: true,
  bug_report: true,
  daily_summary: true,
};

export const emptyAppRetention = {
  retention: 30,
};

export const emptyUsage = [
  {
    app_id: "",
    app_name: "",
    monthly_app_usage: [
      {
        month_year: "",
        sessions: 0,
        events: 0,
        spans: 0,
        bytes_in: 0,
      },
    ],
  },
];

export const emptyBugReportsOverviewResponse = {
  meta: {
    next: false,
    previous: false,
  },
  results: [] as {
    session_id: string;
    app_id: string;
    event_id: string;
    status: number;
    description: string;
    timestamp: string;
    attribute: {
      installation_id: string;
      app_version: string;
      app_build: string;
      app_unique_id: string;
      measure_sdk_version: string;
      platform: string;
      thread_name: string;
      user_id: string;
      device_name: string;
      device_model: string;
      device_manufacturer: string;
      device_type: string;
      device_is_foldable: boolean;
      device_is_physical: boolean;
      device_density_dpi: number;
      device_width_px: number;
      device_height_px: number;
      device_density: number;
      device_locale: string;
      device_low_power_mode: boolean;
      device_thermal_throttling_enabled: boolean;
      device_cpu_arch: string;
      os_name: string;
      os_version: string;
      os_page_size: number;
      network_type: string;
      network_provider: string;
      network_generation: string;
    };
    user_defined_attribute: null;
    attachments: null;
  }[],
};

export const emptyBuildsResponse = {
  meta: {
    next: false,
    previous: false,
  },
  results: [] as {
    version_name: string;
    version_code: string;
    patch_id?: string;
    patch_version?: string;
    last_updated: string;
    files: {
      id: string;
      mapping_type: string;
      download_url: string;
      filesize: number;
      last_updated: string;
    }[];
  }[],
};

export type Build = (typeof emptyBuildsResponse)["results"][number];
export type BuildFile = Build["files"][number];

export const emptyBugReport = {
  session_id: "",
  has_replay: false,
  app_id: "",
  event_id: "",
  status: 0,
  description: "",
  timestamp: "",
  attribute: {
    installation_id: "",
    app_version: "",
    app_build: "",
    app_unique_id: "",
    measure_sdk_version: "",
    platform: "",
    thread_name: "",
    user_id: "",
    device_name: "",
    device_model: "",
    device_manufacturer: "",
    device_type: "",
    device_is_foldable: false,
    device_is_physical: false,
    device_density_dpi: 0,
    device_width_px: 0,
    device_height_px: 0,
    device_density: 0,
    device_locale: "",
    device_low_power_mode: false,
    device_thermal_throttling_enabled: false,
    device_cpu_arch: "",
    os_name: "",
    os_version: "",
    os_page_size: 0,
    network_type: "",
    network_provider: "",
    network_generation: "",
  },
  user_defined_attribute: null,
  attachments: [
    {
      id: "",
      name: "",
      type: "",
      key: "",
      location: "",
    },
  ],
};

export const emptyAlertsOverviewResponse = {
  meta: {
    next: false,
    previous: false,
  },
  results: [] as {
    id: string;
    team_id: string;
    app_id: string;
    entity_id: string;
    type: string;
    message: string;
    url: string;
    created_at: string;
    updated_at: string;
  }[],
};

export type SdkConfig = {
  trace_sampling_rate: number;
  ttid_trace_enabled: boolean;
  error_replay_duration: number;
  error_fatal_take_screenshot: boolean;
  error_fatal_replay_enabled: boolean;
  error_unhandled_replay_enabled: boolean;
  error_handled_replay_enabled: boolean;
  error_fatal_sampling_rate: number;
  error_unhandled_sampling_rate: number;
  error_handled_sampling_rate: number;
  anr_timeline_duration: number;
  anr_take_screenshot: boolean;
  app_hang_threshold_millis: number;
  app_hang_timeline_duration: number;
  app_hang_sampling_rate: number;
  app_hang_replay_enabled: boolean;
  bug_report_timeline_duration: number;
  launch_sampling_rate: number;
  journey_sampling_rate: number;
  analytics_sampling_rate: number;
  http_sampling_rate: number;
  http_disable_event_for_urls: string[];
  http_track_request_for_urls: string[];
  http_track_response_for_urls: string[];
  http_blocked_headers: string[];
  screenshot_mask_level: string;
  layout_snapshot_click_enabled: boolean;
  layout_snapshot_screen_view_enabled: boolean;
  profile_sampling_rate: number;
  memory_usage_interval: number;
  memory_usage_background_interval: number;
  memory_usage_session_sampling_rate: number;
  log_autocollect_enabled: boolean;
  log_min_severity: number;
  log_ignore_patterns: string[];
};
/**
 * The options for `request`. `failsWith` is the message that the user sees
 * when the server sends no error of its own. The other options go to fetch.
 */
type RequestOptions = RequestInit & {
  failsWith: string;
  /**
   * Set false when body parsing is not needed. Leaving it true on an endpoint
   * that returns no body will cause the parse to throw and fail the call.
   */
  parseBody?: boolean;
};

/**
 * Sends a request and returns its parsed body. A server rejection becomes
 * an ApiError carrying the status, and anything that stops the request
 * itself from executing becomes a RequestError named after the operation.
 */
function request(
  url: string,
  opts: RequestOptions & { parseBody: false },
): Promise<void>;
function request<T = any>(url: string, opts: RequestOptions): Promise<T>;
async function request<T = any>(
  url: string,
  { failsWith, parseBody = true, ...init }: RequestOptions,
): Promise<T | void> {
  let res: Response;
  try {
    res = await apiClient.fetch(url, init);
  } catch (e) {
    throw new RequestError(failsWith, { cause: e });
  }

  if (!res.ok) {
    // A rejected request does not always have a JSON body. A proxy can send
    // an HTML error page, so use our own message when the parse fails.
    const body = await res.json().catch(() => null);
    throw new ApiError(
      res.status,
      body?.error ?? failsWith,
      body?.filter_expr_issues,
    );
  }

  if (!parseBody) {
    return;
  }

  try {
    return (await res.json()) as T;
  } catch (e) {
    throw new RequestError(failsWith, { cause: e });
  }
}

export const validateInvitesFromServer = async (inviteId: string) => {
  try {
    await request(`/api/auth/validateInvite`, {
      method: "POST",
      body: JSON.stringify({ invite_id: inviteId }),
      failsWith: "Failed to validate invite",
      parseBody: false,
    });
  } catch (e) {
    if (e instanceof ApiError) {
      console.log("Validate invite failed with status:", e.status);
    } else {
      console.log("Validate invite cancelled due to exception");
    }
    throw e;
  }

  console.log("Validate invite succeeded");
};

export const fetchTeamsFromServer = async () => {
  const data: [{ id: string; name: string }] = await request(`/api/teams`, {
    failsWith: "Failed to fetch teams",
  });

  return data;
};

export const fetchAppsFromServer = async (teamId: string): Promise<App[]> => {
  try {
    return await request<App[]>(`/api/teams/${teamId}/apps`, {
      failsWith: "Failed to fetch apps",
    });
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) {
      return [];
    }
    throw e;
  }
};

export type SpanType = "all" | "root";

export type SpanName = {
  span_name: string;
  is_root: boolean;
};

export const fetchSpanNamesFromServer = async (
  selectedApp: App,
  spanType: SpanType,
): Promise<SpanName[]> => {
  const failsWith = "Failed to fetch span names";
  const data = await request(
    `/api/apps/${selectedApp.id}/spans/names?span_type=${spanType}`,
    {
      failsWith,
    },
  );

  if (data === null) {
    throw new RequestError(failsWith);
  }

  return data.results as SpanName[];
};

export const fetchTraceFromServer = async (appId: string, traceId: string) => {
  const data = await request(`/api/apps/${appId}/traces/${traceId}`, {
    failsWith: "Failed to fetch trace",
  });

  return data;
};

export const fetchAppHealthPlotFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
) => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
    plot_time_group: getPlotTimeGroupForRange(startDate, endDate),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  const data = await request(
    `/api/apps/${appId}/health/plots/instances?${params.toString()}`,
    { failsWith: "Failed to fetch app health plot" },
  );

  if (data === null) {
    return null;
  }

  // The server returns four sparse series keyed by id: "sessions", "crashes",
  // "anrs" and "app_hangs", each with { datetime, instances } points. Collapse
  // each into a date -> count map.
  const dateMaps: Record<string, Record<string, number>> = {
    sessions: {},
    crashes: {},
    anrs: {},
    app_hangs: {},
  };
  for (const series of data || []) {
    const dateMap = dateMaps[series.id];
    if (dateMap === undefined) {
      continue;
    }
    for (const point of series.data || []) {
      dateMap[point.datetime] =
        (dateMap[point.datetime] || 0) + (point.instances ?? 0);
    }
  }

  // Align all four series on the same sorted set of dates, zero-filling gaps.
  const allDates = Array.from(
    new Set([
      ...Object.keys(dateMaps.sessions),
      ...Object.keys(dateMaps.crashes),
      ...Object.keys(dateMaps.anrs),
      ...Object.keys(dateMaps.app_hangs),
    ]),
  ).sort();

  function buildSeries(id: string, map: Record<string, number>) {
    return {
      id,
      data: allDates.map((date, idx) => ({
        id: id + "." + idx,
        x: date,
        y: map[date] || 0,
      })),
    };
  }

  const result = [
    buildSeries("Sessions", dateMaps.sessions),
    buildSeries("Crashes", dateMaps.crashes),
    buildSeries("ANRs", dateMaps.anrs),
    buildSeries("App Hangs", dateMaps.app_hangs),
  ];

  // If all the series are empty, there is nothing to plot.
  if (result.every((series) => series.data.every((point) => point.y === 0))) {
    return null;
  }

  // Remove ANRs and app hangs if all y values are 0
  const filteredResult = result.filter((series) => {
    if (series.id === "ANRs" || series.id === "App Hangs") {
      return series.data.some((point) => point.y !== 0);
    }
    return true;
  });

  return filteredResult;
};

// Counts are of users. Each app installation counts as one user. The counts
// include all the sessions of a user in the date range.
// A node is one screen or custom event. Its step is the median step at which
// users first reach it in a session.
// A link counts the users that moved from its source to its target in the
// same session at least once. A link does not join two sessions.
// The node of kind "fatal" shows the crashes, ANRs and app hangs that end
// sessions. Links to it come from the last screen or custom event of each of
// these sessions.
export type JourneyNodeKind = "screen" | "event" | "fatal";

export type JourneyNode = {
  id: string;
  name: string;
  kind: JourneyNodeKind;
  step: number;
  users: number;
  // The users that went on from this screen or custom event to another step
  // of the same session at least once.
  continuing: number;
  median_ms_from_previous: number | null;
};

export type Journey = {
  nodes: JourneyNode[];
  links: { source: string; target: string; users: number }[];
  sample_percent: number | null;
};

export type JourneyLink = { source: string; target: string };

// A path is a list of two or more nodes. A link goes from each node to the
// next node. A session goes through a path when it makes all the moves of the
// path in sequence. A path counts the users that went through it in one or
// more sessions. Thus a path of two nodes counts the same users as its link.
export type JourneyPath = { path: string[] };

// The lists for a node cover the time sessions spent from reaching it until
// their next step, and the lists for a link the time between its two nodes.
// The lists for a path cover the time from its first node to its last node.
// A session can go through a path more than once, and each time counts.
export type JourneySelection = { node: string } | JourneyLink | JourneyPath;

export type JourneyPathUsers = {
  users: number;
  sample_percent: number | null;
};

export type JourneyErrorsResponse = {
  meta: { next: boolean; previous: boolean };
  sample_percent: number | null;
  results: {
    id: string;
    type: string;
    error_type: "exception" | "anr" | "app_hang";
    severity: string;
    message: string;
    method_name: string;
    file_name: string;
    count: number;
    users: number;
  }[];
};

export type JourneyTracesResponse = {
  meta: { next: boolean; previous: boolean };
  sample_percent: number | null;
  results: {
    span_name: string;
    count: number;
    users: number;
    duration_ms: number;
  }[];
};

export type JourneyNetworkResponse = {
  meta: { next: boolean; previous: boolean };
  sample_percent: number | null;
  results: {
    domain: string;
    path_pattern: string;
    count: number;
    users: number;
    latency_ms: number;
  }[];
};

export type JourneySessionsResponse = FunnelStepSessionsResponse;

function journeyParams(
  startDate: string,
  endDate: string,
  filterExpr: string | null,
): URLSearchParams {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }
  return params;
}

export const fetchJourneyFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
) => {
  const params = journeyParams(startDate, endDate, filterExpr);
  return await request<Journey>(
    `/api/apps/${appId}/journey?${params.toString()}`,
    { failsWith: "Failed to fetch journey" },
  );
};

// A list sends the sample percent of the journey or funnel it shows more
// about, so that it covers the same users.
function setSamplePercent(
  params: URLSearchParams,
  samplePercent: number | null,
) {
  if (samplePercent !== null) {
    params.set("sample_percent", String(samplePercent));
  }
}

function setSelectionParams(
  params: URLSearchParams,
  selection: JourneySelection,
) {
  if ("node" in selection) {
    params.set("node", selection.node);
  } else if ("path" in selection) {
    for (const node of selection.path) {
      params.append("path", node);
    }
  } else {
    params.set("source", selection.source);
    params.set("target", selection.target);
  }
}

export const fetchJourneyPathUsersFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  samplePercent: number | null,
  path: string[],
) => {
  const params = journeyParams(startDate, endDate, filterExpr);
  setSamplePercent(params, samplePercent);
  setSelectionParams(params, { path });
  return await request<JourneyPathUsers>(
    `/api/apps/${appId}/journey/path?${params.toString()}`,
    { failsWith: "Failed to fetch journey path" },
  );
};

export const fetchJourneyErrorsFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  samplePercent: number | null,
  selection: JourneySelection,
  limit: number,
  offset: number,
) => {
  const params = journeyParams(startDate, endDate, filterExpr);
  setSamplePercent(params, samplePercent);
  setSelectionParams(params, selection);
  params.set("limit", String(limit));
  params.set("offset", String(offset));
  return await request<JourneyErrorsResponse>(
    `/api/apps/${appId}/journey/errors?${params.toString()}`,
    { failsWith: "Failed to fetch journey errors" },
  );
};

export const fetchJourneyTracesFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  samplePercent: number | null,
  selection: JourneySelection,
  quantile: string,
  limit: number,
  offset: number,
) => {
  const params = journeyParams(startDate, endDate, filterExpr);
  setSamplePercent(params, samplePercent);
  setSelectionParams(params, selection);
  params.set("quantile", quantile);
  params.set("limit", String(limit));
  params.set("offset", String(offset));
  return await request<JourneyTracesResponse>(
    `/api/apps/${appId}/journey/traces?${params.toString()}`,
    { failsWith: "Failed to fetch journey traces" },
  );
};

export const fetchJourneyNetworkFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  samplePercent: number | null,
  selection: JourneySelection,
  quantile: string,
  limit: number,
  offset: number,
) => {
  const params = journeyParams(startDate, endDate, filterExpr);
  setSamplePercent(params, samplePercent);
  setSelectionParams(params, selection);
  params.set("quantile", quantile);
  params.set("limit", String(limit));
  params.set("offset", String(offset));
  return await request<JourneyNetworkResponse>(
    `/api/apps/${appId}/journey/network?${params.toString()}`,
    { failsWith: "Failed to fetch journey network" },
  );
};

export const fetchJourneySessionsFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  samplePercent: number | null,
  selection: JourneySelection,
  limit: number,
  offset: number,
) => {
  const params = journeyParams(startDate, endDate, filterExpr);
  setSamplePercent(params, samplePercent);
  setSelectionParams(params, selection);
  params.set("limit", String(limit));
  params.set("offset", String(offset));
  return await request<JourneySessionsResponse>(
    `/api/apps/${appId}/journey/sessions?${params.toString()}`,
    { failsWith: "Failed to fetch journey sessions" },
  );
};

export const fetchMetricsFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
) => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(`/api/apps/${appId}/metrics?${params.toString()}`, {
    failsWith: "Failed to fetch metrics",
  });
};

export const fetchSessionReplayOverviewFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  limit: number,
  offset: number,
) => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
    limit: String(limit),
    offset: String(offset),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(`/api/apps/${appId}/sessions?${params.toString()}`, {
    failsWith: "Failed to fetch session replay overview",
  });
};

export const fetchSessionReplayOverviewPlotFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
) => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
    plot_time_group: getPlotTimeGroupForRange(startDate, endDate),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(
    `/api/apps/${appId}/sessions/plots/instances?${params.toString()}`,
    { failsWith: "Failed to fetch session replay overview plot" },
  );
};

export const fetchErrorsOverviewFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  limit: number,
  offset: number,
) => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
    limit: String(limit),
    include_trend: "true",
    offset: String(offset),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(`/api/apps/${appId}/errorGroups?${params.toString()}`, {
    failsWith: "Failed to fetch errors overview",
  });
};

export const fetchErrorsOverviewPlotFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
) => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
    plot_time_group: getPlotTimeGroupForRange(startDate, endDate),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(
    `/api/apps/${appId}/errorGroups/plots/instances?${params.toString()}`,
    { failsWith: "Failed to fetch errors overview plot" },
  );
};

export const fetchErrorGroupFromServer = async (
  appId: string,
  errorGroupId: string,
): Promise<{ id: string; title: string }> => {
  return await request(`/api/apps/${appId}/errorGroups/${errorGroupId}`, {
    failsWith: "Failed to fetch error group",
  });
};

export const fetchErrorsDetailsFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  errorGroupId: string,
  limit: number,
  offset: number,
) => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
    limit: String(limit),
    offset: String(offset),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(
    `/api/apps/${appId}/errorGroups/${errorGroupId}/errors?${params.toString()}`,
    { failsWith: "Failed to fetch errors details" },
  );
};

export const fetchErrorGroupCommonPathFromServer = async (
  appId: string,
  errorGroupId: string,
) => {
  return await request(`/api/apps/${appId}/errorGroups/${errorGroupId}/path`, {
    failsWith: "Failed to fetch error group common path",
  });
};

export const fetchErrorsDetailsPlotFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  errorGroupId: string,
) => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
    plot_time_group: getPlotTimeGroupForRange(startDate, endDate),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(
    `/api/apps/${appId}/errorGroups/${errorGroupId}/plots/instances?${params.toString()}`,
    { failsWith: "Failed to fetch errors details plot" },
  );
};

export const fetchErrorsDistributionPlotFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  errorGroupId: string,
): Promise<ErrorDistributionResponse | null> => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  const data = await request<ErrorDistributionResponse | null>(
    `/api/apps/${appId}/errorGroups/${errorGroupId}/plots/distribution?${params.toString()}`,
    { failsWith: "Failed to fetch errors distribution plot" },
  );

  if (!data || Object.values(data).every(({ values }) => values.length === 0)) {
    return null;
  }

  return data;
};

export const fetchErrorsAttributeDistributionPlotFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  errorGroupId: string,
  attribute: string,
): Promise<AttributeDistributionResponse> => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(
    `/api/apps/${appId}/errorGroups/${errorGroupId}/plots/distribution/${attribute}?${params.toString()}`,
    { failsWith: "Failed to fetch error attribute distribution" },
  );
};

export const fetchAuthzAndMembersFromServer = async (teamId: string) => {
  const data = await request(`/api/teams/${teamId}/authz`, {
    failsWith: "Failed to fetch authz and members",
  });

  return data;
};

export const fetchSessionReplayFromServer = async (
  appId: string,
  sessionId: string,
) => {
  const data = await request(`/api/apps/${appId}/sessions/${sessionId}`, {
    failsWith: "Failed to fetch session replay",
  });

  return data;
};

export const changeTeamNameFromServer = async (
  teamId: string,
  newTeamName: string,
) => {
  await request(`/api/teams/${teamId}/rename`, {
    method: "PATCH",
    body: JSON.stringify({ name: newTeamName }),
    failsWith: "Failed to change team name",
    parseBody: false,
  });

  return;
};

export const createTeamFromServer = async (teamName: string) => {
  const data = await request(`/api/teams`, {
    method: "POST",
    body: JSON.stringify({ name: teamName }),
    failsWith: "Failed to create team",
  });

  return data;
};

export const createAppFromServer = async (teamId: string, appName: string) => {
  const data = await request(`/api/teams/${teamId}/apps`, {
    method: "POST",
    body: JSON.stringify({ name: appName }),
    failsWith: "Failed to create app",
  });

  return data;
};

export const changeRoleFromServer = async (
  teamId: string,
  newRole: string,
  memberId: string,
) => {
  await request(`/api/teams/${teamId}/members/${memberId}/role`, {
    method: "PATCH",
    body: JSON.stringify({ role: newRole.toLocaleLowerCase() }),
    failsWith: "Failed to change role",
  });
};

export const fetchPendingInvitesFromServer = async (teamId: string) => {
  const data = await request(`/api/teams/${teamId}/invites`, {
    failsWith: "Failed to fetch pending invites",
  });

  return data;
};

export const resendPendingInviteFromServer = async (
  teamId: string,
  inviteId: string,
) => {
  await request(`/api/teams/${teamId}/invite/${inviteId}`, {
    method: "PATCH",
    failsWith: "Failed to resend pending invite",
  });
};

export const removePendingInviteFromServer = async (
  teamId: string,
  inviteId: string,
) => {
  await request(`/api/teams/${teamId}/invite/${inviteId}`, {
    method: "DELETE",
    failsWith: "Failed to remove pending invite",
  });
};

export const inviteMemberFromServer = async (
  teamId: string,
  email: string,
  role: string,
) => {
  const lowerCaseRole = role.toLocaleLowerCase();
  const trimmedEmail = email.trim();
  await request(`/api/teams/${teamId}/invite`, {
    method: "POST",
    headers: {
      "Content-Type": `application/json`,
    },
    body: JSON.stringify([{ email: trimmedEmail, role: lowerCaseRole }]),
    failsWith: "Failed to invite member",
  });
};

export const removeMemberFromServer = async (
  teamId: string,
  memberId: string,
) => {
  await request(`/api/teams/${teamId}/members/${memberId}`, {
    method: "DELETE",
    failsWith: "Failed to remove member",
  });
};

export const fetchTeamSlackConnectUrlFromServer = async (teamId: string) => {
  const data = await request(`/api/teams/${teamId}/slack/connect-url`, {
    failsWith: "Failed to fetch team Slack connect url",
  });

  return data;
};

export const fetchTeamSlackStatusFromServer = async (teamId: string) => {
  const data = await request(`/api/teams/${teamId}/slack`, {
    failsWith: "Failed to fetch team Slack status",
  });

  return data;
};

export const fetchAppThresholdPrefsFromServer = async (appId: string) => {
  const data = await request(`/api/apps/${appId}/thresholdPrefs`, {
    failsWith: "Failed to fetch app threshold prefs",
  });

  return data;
};

export const updateAppThresholdPrefsFromServer = async (
  appId: string,
  prefs: typeof defaultAppThresholdPrefs,
) => {
  await request(`/api/apps/${appId}/thresholdPrefs`, {
    method: "PATCH",
    body: JSON.stringify(prefs),
    failsWith: "Failed to update app threshold prefs",
  });
};

export const updateTeamSlackStatusFromServer = async (
  teamId: string,
  slackStatus: boolean,
) => {
  await request(`/api/teams/${teamId}/slack/status`, {
    method: "PATCH",
    body: JSON.stringify({ is_active: slackStatus }),
    failsWith: "Failed to update team Slack status",
  });
};

export const removeTeamSlackFromServer = async (teamId: string) => {
  try {
    await request(`/api/teams/${teamId}/slack`, {
      method: "DELETE",
      failsWith: "Failed to remove team Slack",
    });
  } catch (e) {
    // A 404 shows that there is no integration to remove. The goal state is
    // already correct, so report success and not an error.
    if (e instanceof ApiError && e.status === 404) {
      return;
    }
    throw e;
  }
};

export const sendTestSlackAlertFromServer = async (teamId: string) => {
  await request(`/api/teams/${teamId}/slack/test`, {
    method: "POST",
    failsWith: "Failed to send test Slack alert",
  });
};

export const fetchNotifPrefsFromServer = async () => {
  const data = await request(`/api/prefs/notifPrefs`, {
    failsWith: "Failed to fetch notif prefs",
  });

  return data;
};

export const updateNotifPrefsFromServer = async (
  notifPrefs: typeof emptyNotifPrefs,
) => {
  await request(`/api/prefs/notifPrefs`, {
    method: "PATCH",
    body: JSON.stringify(notifPrefs),
    failsWith: "Failed to update notif prefs",
  });
};

export const fetchAppRetentionFromServer = async (appId: string) => {
  const data = await request(`/api/apps/${appId}/retention`, {
    failsWith: "Failed to fetch app retention",
  });

  return data;
};

export const updateAppRetentionFromServer = async (
  appdId: string,
  appRetention: typeof emptyAppRetention,
) => {
  await request(`/api/apps/${appdId}/retention`, {
    method: "PATCH",
    body: JSON.stringify(appRetention),
    failsWith: "Failed to update app retention",
  });
};

export const changeAppNameFromServer = async (
  appId: string,
  newAppName: string,
) => {
  await request(`/api/apps/${appId}/rename`, {
    method: "PATCH",
    body: JSON.stringify({ name: newAppName }),
    failsWith: "Failed to change app name",
    parseBody: false,
  });

  return;
};

export const changeAppApiKeyFromServer = async (appId: string) => {
  await request(`/api/apps/${appId}/apiKey`, {
    method: "PATCH",
    failsWith: "Failed to change app api key",
    parseBody: false,
  });

  return;
};

export const fetchBillingInfoFromServer = async (teamId: string) => {
  const data = await request(`/api/teams/${teamId}/billing/info`, {
    failsWith: "Failed to fetch billing info",
  });

  return data;
};

export const fetchUsageFromServer = async (teamId: string) => {
  try {
    return await request(`/api/teams/${teamId}/usage`, {
      failsWith: "Failed to fetch usage",
    });
  } catch (e) {
    // A team with no apps has no usage to report, and answers with a 404.
    if (e instanceof ApiError && e.status === 404) {
      return null;
    }
    throw e;
  }
};

export const fetchCheckoutSessionFromServer = async (
  teamId: string,
  successUrl: string,
) => {
  const data = await request(`/api/teams/${teamId}/billing/checkout`, {
    method: "PATCH",
    headers: {
      "Content-Type": "application/json",
    },
    body: JSON.stringify({
      success_url: successUrl,
    }),
    failsWith: "Failed to fetch checkout session",
  });

  return data;
};

export const downgradeToFreeFromServer = async (teamId: string) => {
  const data = await request(`/api/teams/${teamId}/billing/downgrade`, {
    method: "PATCH",
    failsWith: "Failed to downgrade to free",
  });

  return data;
};

export const undoDowngradeFromServer = async (teamId: string) => {
  const data = await request(`/api/teams/${teamId}/billing/undo-downgrade`, {
    method: "PATCH",
    failsWith: "Failed to undo downgrade",
  });

  return data;
};

export const fetchCustomerPortalUrlFromServer = async (
  teamId: string,
  returnUrl: string,
) => {
  const data = await request(`/api/teams/${teamId}/billing/portal`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
    },
    body: JSON.stringify({
      return_url: returnUrl,
    }),
    failsWith: "Failed to fetch customer portal url",
  });

  return data;
};

export const fetchBugReportsOverviewFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  limit: number,
  offset: number,
) => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
    limit: String(limit),
    offset: String(offset),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(`/api/apps/${appId}/bugReports?${params.toString()}`, {
    failsWith: "Failed to fetch bug reports overview",
  });
};

export const fetchBugReportsOverviewPlotFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
) => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
    plot_time_group: getPlotTimeGroupForRange(startDate, endDate),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(
    `/api/apps/${appId}/bugReports/plots/instances?${params.toString()}`,
    { failsWith: "Failed to fetch bug reports overview plot" },
  );
};

export const fetchBugReportFromServer = async (
  appId: string,
  bugReportId: string,
) => {
  const data = await request(`/api/apps/${appId}/bugReports/${bugReportId}`, {
    failsWith: "Failed to fetch bug report",
  });

  return data;
};

export const updateBugReportStatusFromServer = async (
  appId: string,
  bugReportId: string,
  status: number,
) => {
  await request(`/api/apps/${appId}/bugReports/${bugReportId}`, {
    method: "PATCH",
    body: JSON.stringify({ status: Number(status) }),
    failsWith: "Failed to update bug report status",
  });
};

// downloadBuildFile triggers a build mapping file download. The download is
// a browser navigation, which bypasses apiClient's 401 refresh
// interceptor, so an authenticated endpoint is touched through apiClient
// first: an expired access token gets refreshed before the navigation
// instead of failing it.
export const downloadBuildFile = async (downloadUrl: string) => {
  try {
    const res = await apiClient.fetch(`/api/auth/session`);
    if (!res.ok) {
      // A non-ok probe means the refresh failed too: the session is dead
      // and apiClient has already started the redirect to login. A hard
      // navigation now would override that redirect and land the browser
      // on the api's raw 401 body instead of the login page.
      return;
    }
  } catch {
    // A thrown probe is a network failure, not an auth failure. The
    // session state is unknown rather than known-dead, so attempt the
    // navigation anyway; the worst case is a failed download the user
    // can retry.
  }

  navigateTo(downloadUrl);
};

// ─── Dynamic filters ─────────────────────────────────────────────────────

export const fetchFilterKeys = async (
  appId: string,
  entity: string,
  keyNames: string[],
  search: string = "",
): Promise<FilterKeysResponse> => {
  // Keys the caller specifies are resolved even when the app has more custom
  // keys than the listing returns.
  const keyParams = keyNames
    .map((name) => `&key=${encodeURIComponent(name)}`)
    .join("");
  const searchParam =
    search !== "" ? `&search=${encodeURIComponent(search)}` : "";
  const data = await request(
    `/api/apps/${appId}/filters/keys?entity=${encodeURIComponent(entity)}${keyParams}${searchParam}`,
    { failsWith: "Failed to fetch filter keys" },
  );

  return {
    keys: data.keys ?? [],
    key_groups: data.key_groups ?? [],
    custom_keys_truncated: data.custom_keys_truncated ?? false,
  };
};

export const fetchFilterValues = async (
  appId: string,
  entity: string,
  keyName: string,
  search: string,
): Promise<{ values: FilterValue[]; truncated: boolean }> => {
  const params = new URLSearchParams({
    entity: entity,
    key_name: keyName,
  });
  if (search !== "") {
    params.set("search", search);
  }

  const data = await request(
    `/api/apps/${appId}/filters/values?${params.toString()}`,
    { failsWith: "Failed to fetch filter values" },
  );

  return { values: data.values ?? [], truncated: data.truncated ?? false };
};

export const fetchBuildsFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  limit: number,
  offset: number,
) => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
    limit: String(limit),
    offset: String(offset),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(`/api/apps/${appId}/builds?${params.toString()}`, {
    failsWith: "Failed to fetch builds",
  });
};

export const fetchSpansFromServer = async (
  appId: string,
  spanName: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  limit: number,
  offset: number,
) => {
  const params = new URLSearchParams({
    span_name: spanName,
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
    limit: String(limit),
    offset: String(offset),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(`/api/apps/${appId}/spans?${params.toString()}`, {
    failsWith: "Failed to fetch spans",
  });
};

export const fetchSpanMetricsPlotFromServer = async (
  appId: string,
  spanName: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
) => {
  const params = new URLSearchParams({
    span_name: spanName,
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
    plot_time_group: getPlotTimeGroupForRange(startDate, endDate),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(
    `/api/apps/${appId}/spans/plots/metrics?${params.toString()}`,
    { failsWith: "Failed to fetch span metrics plot" },
  );
};

export const fetchMemoryUsagePlotFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
): Promise<MemoryUsagePlotPoint[] | null> => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
    plot_time_group: getPlotTimeGroupForRange(startDate, endDate),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(
    `/api/apps/${appId}/memory/plots/usage?${params.toString()}`,
    { failsWith: "Failed to fetch memory usage plot" },
  );
};

export const fetchMemoryUsageBreakdownFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
): Promise<MemoryUsageBreakdownRow[] | null> => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(
    `/api/apps/${appId}/memory/plots/breakdown?${params.toString()}`,
    { failsWith: "Failed to fetch memory usage breakdown" },
  );
};

export const fetchHighMemoryUsageSessionsFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  limit: number,
  offset: number,
): Promise<HighMemoryUsageSessionsResponse> => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    limit: String(limit),
    offset: String(offset),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(
    `/api/apps/${appId}/memory/sessions/highUsage?${params.toString()}`,
    { failsWith: "Failed to fetch high memory usage sessions" },
  );
};

export const fetchProfilesFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  limit: number,
  offset: number,
): Promise<ProfilesResponse> => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    limit: String(limit),
    offset: String(offset),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(`/api/apps/${appId}/profiles?${params.toString()}`, {
    failsWith: "Failed to fetch profiles",
  });
};

export const fetchAlertsOverviewFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  limit: number,
  offset: number,
) => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
    limit: String(limit),
    offset: String(offset),
  });

  return await request(`/api/apps/${appId}/alerts?${params.toString()}`, {
    failsWith: "Failed to fetch alerts overview",
  });
};

export const fetchSdkConfigFromServer = async (appId: String) => {
  const url = `/api/apps/${appId}/config`;

  const data = await request(url, { failsWith: "Failed to fetch sdk config" });

  return data;
};

export const updateSdkConfigFromServer = async (
  appId: string,
  config: Partial<SdkConfig>,
) => {
  const url = `/api/apps/${appId}/config`;

  const data = await request(url, {
    method: "PATCH",
    body: JSON.stringify(config),
    failsWith: "Failed to update sdk config",
  });

  return data;
};

export type SdkConfigChange = {
  id: string;
  changed_at: string;
  changed_by_email: string | null;
  changes: Partial<Record<keyof SdkConfig, { old: any; new: any }>>;
};

export const fetchSdkConfigHistoryFromServer = async (
  appId: string,
  limit: number,
  offset: number,
) => {
  const params = new URLSearchParams({
    limit: String(limit),
    offset: String(offset),
  });

  return await request(
    `/api/apps/${appId}/config/history?${params.toString()}`,
    { failsWith: "Failed to fetch sdk config history" },
  );
};

export type NetworkEndpoint = { domain: string; path_pattern: string };

function networkRequestParams(
  startDate: string,
  endDate: string,
  filterExpr: string | null,
): URLSearchParams {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }
  return params;
}

// An empty domain or path is sent as is and means every domain or path.
function networkPlotParams(
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  domain: string,
  path: string,
): URLSearchParams {
  const params = networkRequestParams(startDate, endDate, filterExpr);
  params.set("domain", domain);
  params.set("path", path);
  return params;
}

export const fetchNetworkEndpointsFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  query: string,
  signal?: AbortSignal,
): Promise<NetworkEndpoint[]> => {
  const params = networkRequestParams(startDate, endDate, filterExpr);
  if (query !== "") {
    params.set("query", query);
  }

  const data = await request(
    `/api/apps/${appId}/networkRequests/endpoints?${params.toString()}`,
    { failsWith: "Failed to fetch network endpoints", signal },
  );

  return (data?.results as NetworkEndpoint[] | null) ?? [];
};

export const fetchNetworkLatencyPlotFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  domain: string,
  path: string,
) => {
  const params = networkPlotParams(
    startDate,
    endDate,
    filterExpr,
    domain,
    path,
  );
  params.set("plot_time_group", getPlotTimeGroupForRange(startDate, endDate));

  const data = await request(
    `/api/apps/${appId}/networkRequests/plots/latency?${params.toString()}`,
    { failsWith: "Failed to fetch network latency plot" },
  );

  return data === null || (Array.isArray(data) && data.length === 0)
    ? null
    : data;
};

export const fetchNetworkStatusCodesPlotFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  domain: string,
  path: string,
) => {
  const params = networkPlotParams(
    startDate,
    endDate,
    filterExpr,
    domain,
    path,
  );
  params.set("plot_time_group", getPlotTimeGroupForRange(startDate, endDate));

  const data = await request(
    `/api/apps/${appId}/networkRequests/plots/statusCodes?${params.toString()}`,
    { failsWith: "Failed to fetch network status codes plot" },
  );

  if (data === null || (Array.isArray(data) && data.length === 0)) {
    return null;
  }

  return data;
};

export const fetchNetworkEndpointStatusCodesPlotFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  domain: string,
  path: string,
) => {
  const params = networkPlotParams(
    startDate,
    endDate,
    filterExpr,
    domain,
    path,
  );
  params.set("plot_time_group", getPlotTimeGroupForRange(startDate, endDate));

  const data = await request(
    `/api/apps/${appId}/networkRequests/plots/endpointStatusCodes?${params.toString()}`,
    { failsWith: "Failed to fetch network endpoint status codes plot" },
  );

  if (data === null || !data.data_points || data.data_points.length === 0) {
    return null;
  }

  return data;
};

export const fetchNetworkTimelinePlotFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  domain: string,
  path: string,
) => {
  const params = networkPlotParams(
    startDate,
    endDate,
    filterExpr,
    domain,
    path,
  );

  const data = await request(
    `/api/apps/${appId}/networkRequests/plots/timeline?${params.toString()}`,
    { failsWith: "Failed to fetch network timeline plot" },
  );

  if (data === null || !data.points || data.points.length === 0) {
    return null;
  }

  return data;
};

export const fetchNetworkTrendsFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  trendsLimit: number,
) => {
  const params = networkRequestParams(startDate, endDate, filterExpr);
  params.set("trends_limit", String(trendsLimit));

  return await request(
    `/api/apps/${appId}/networkRequests/trends?${params.toString()}`,
    { failsWith: "Failed to fetch network trends" },
  );
};

export type Funnel = {
  id: string;
  app_id: string;
  name: string;
  steps: { event_name: string }[];
  conversion_window_seconds: number;
  pinned: boolean;
  pin_order: number | null;
  created_by: string | null;
  created_by_email: string | null;
  created_at: string;
  updated_at: string;
};

export type FunnelDraft = Pick<
  Funnel,
  "name" | "steps" | "conversion_window_seconds"
>;

export type FunnelConversion = {
  steps: {
    event_name: string;
    users: number;
    median_seconds_from_previous: number | null;
  }[];
  sample_percent: number | null;
};

export type FunnelStepErrorsResponse = {
  meta: { next: boolean; previous: boolean };
  sample_percent: number | null;
  results: {
    id: string;
    type: string;
    error_type: "exception" | "anr" | "app_hang";
    severity: string;
    message: string;
    method_name: string;
    file_name: string;
    count: number;
    users: number;
    dropped: number;
    converted: number;
  }[];
};

export type FunnelStepTracesResponse = {
  meta: { next: boolean; previous: boolean };
  sample_percent: number | null;
  results: {
    span_name: string;
    count: number;
    dropped: number;
    converted: number;
    dropped_duration_ms: number | null;
    converted_duration_ms: number | null;
  }[];
};

export type FunnelStepNetworkResponse = {
  meta: { next: boolean; previous: boolean };
  sample_percent: number | null;
  results: {
    domain: string;
    path_pattern: string;
    count: number;
    dropped: number;
    converted: number;
    dropped_latency_ms: number | null;
    converted_latency_ms: number | null;
  }[];
};

export type FunnelStepOutcome = "dropped" | "converted";

export type FunnelStepSessionsResponse = {
  meta: { next: boolean; previous: boolean };
  sample_percent: number | null;
  results: {
    session_id: string;
    installation_id: string;
    user_id: string;
    first_event_time: string;
    duration: number;
  }[];
};

export type FunnelTrendPeriod = "day" | "week" | "month";

export type FunnelTrend = {
  event_names: string[];
  points: {
    datetime: string;
    steps: {
      users: number;
      median_seconds_from_previous: number | null;
    }[];
    median_seconds_to_convert: number | null;
    complete: boolean;
  }[];
  builds: {
    version_name: string;
    version_code: string;
    patch_id: string | null;
    patch_version: string | null;
    uploaded_at: string;
  }[];
  sample_percent: number | null;
};

// Weekdays run from 1 for Monday to 7 for Sunday. The weekday and hour are
// when each user did the first step, in the time zone the request names.
export type FunnelCadence = {
  from: string;
  to: string;
  hours: { weekday: number; hour: number; users: number; converted: number }[];
  sample_percent: number | null;
};

export type FunnelsResponse = {
  meta: { next: boolean; previous: boolean };
  results: Funnel[];
};

export type PinnedFunnelsResponse = {
  results: Funnel[];
};

function funnelRangeParams(
  startDate: string,
  endDate: string,
  filterExpr: string | null,
): URLSearchParams {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }
  return params;
}

// The server covers the whole funnel when the step is left out.
function funnelStepParams(
  step: number | null,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
): URLSearchParams {
  const params = funnelRangeParams(startDate, endDate, filterExpr);
  if (step !== null) {
    params.set("step", String(step));
  }
  return params;
}

export const fetchFunnelsFromServer = async (
  appId: string,
  search: string,
  limit: number,
  offset: number,
) => {
  const params = new URLSearchParams({
    limit: String(limit),
    offset: String(offset),
  });
  if (search !== "") {
    params.set("search", search);
  }
  return await request<FunnelsResponse>(
    `/api/apps/${appId}/funnels?${params.toString()}`,
    { failsWith: "Failed to fetch funnels" },
  );
};

export const fetchPinnedFunnelsFromServer = async (appId: string) =>
  await request<PinnedFunnelsResponse>(`/api/apps/${appId}/funnels/pinned`, {
    failsWith: "Failed to fetch pinned funnels",
  });

export const reorderPinnedFunnelsFromServer = async (
  appId: string,
  funnelIds: string[],
) =>
  await request<PinnedFunnelsResponse>(`/api/apps/${appId}/funnels/pinned`, {
    method: "PUT",
    body: JSON.stringify({ funnel_ids: funnelIds }),
    failsWith: "Failed to reorder pinned funnels",
  });

export const setFunnelPinnedFromServer = async (
  appId: string,
  funnelId: string,
  pinned: boolean,
) =>
  await request<Funnel>(`/api/apps/${appId}/funnels/${funnelId}/pin`, {
    method: pinned ? "PUT" : "DELETE",
    failsWith: pinned ? "Failed to pin funnel" : "Failed to unpin funnel",
  });

export const fetchFunnelFromServer = async (appId: string, funnelId: string) =>
  await request<Funnel>(`/api/apps/${appId}/funnels/${funnelId}`, {
    failsWith: "Failed to fetch funnel",
  });

export const fetchFunnelEventNamesFromServer = async (
  appId: string,
  search: string,
) => {
  const query =
    search === "" ? "" : `?${new URLSearchParams({ search }).toString()}`;
  return await request<{ results: string[]; truncated: boolean }>(
    `/api/apps/${appId}/funnels/events${query}`,
    { failsWith: "Failed to fetch events" },
  );
};

export const createFunnelFromServer = async (
  appId: string,
  draft: FunnelDraft,
) =>
  await request<Funnel>(`/api/apps/${appId}/funnels`, {
    method: "POST",
    body: JSON.stringify(draft),
    failsWith: "Failed to create funnel",
  });

export const updateFunnelFromServer = async (
  appId: string,
  funnelId: string,
  draft: FunnelDraft,
) =>
  await request<Funnel>(`/api/apps/${appId}/funnels/${funnelId}`, {
    method: "PATCH",
    body: JSON.stringify(draft),
    failsWith: "Failed to update funnel",
  });

export const deleteFunnelFromServer = async (appId: string, funnelId: string) =>
  await request(`/api/apps/${appId}/funnels/${funnelId}`, {
    method: "DELETE",
    failsWith: "Failed to delete funnel",
    parseBody: false,
  });

export const fetchFunnelConversionFromServer = async (
  appId: string,
  funnelId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
) => {
  const params = funnelRangeParams(startDate, endDate, filterExpr);
  return await request<FunnelConversion>(
    `/api/apps/${appId}/funnels/${funnelId}/conversion?${params.toString()}`,
    { failsWith: "Failed to fetch funnel conversion" },
  );
};

export const fetchFunnelCadenceFromServer = async (
  appId: string,
  funnelId: string,
  weeks: number,
  filterExpr: string | null,
) => {
  const params = new URLSearchParams({
    weeks: String(weeks),
    timezone: getTimeZoneForServer(),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }
  return await request<FunnelCadence>(
    `/api/apps/${appId}/funnels/${funnelId}/cadence?${params.toString()}`,
    { failsWith: "Failed to fetch funnel cadence" },
  );
};

export const fetchFunnelStepErrorsFromServer = async (
  appId: string,
  funnelId: string,
  step: number | null,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  samplePercent: number | null,
  limit: number,
  offset: number,
) => {
  const params = funnelStepParams(step, startDate, endDate, filterExpr);
  setSamplePercent(params, samplePercent);
  params.set("limit", String(limit));
  params.set("offset", String(offset));
  return await request<FunnelStepErrorsResponse>(
    `/api/apps/${appId}/funnels/${funnelId}/errors?${params.toString()}`,
    { failsWith: "Failed to fetch funnel step errors" },
  );
};

export const fetchFunnelStepSessionsFromServer = async (
  appId: string,
  funnelId: string,
  step: number | null,
  outcome: FunnelStepOutcome,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  samplePercent: number | null,
  limit: number,
  offset: number,
) => {
  const params = funnelStepParams(step, startDate, endDate, filterExpr);
  setSamplePercent(params, samplePercent);
  params.set("outcome", outcome);
  params.set("limit", String(limit));
  params.set("offset", String(offset));
  return await request<FunnelStepSessionsResponse>(
    `/api/apps/${appId}/funnels/${funnelId}/sessions?${params.toString()}`,
    { failsWith: "Failed to fetch funnel step sessions" },
  );
};

export const fetchFunnelStepTracesFromServer = async (
  appId: string,
  funnelId: string,
  step: number | null,
  quantile: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  samplePercent: number | null,
  limit: number,
  offset: number,
) => {
  const params = funnelStepParams(step, startDate, endDate, filterExpr);
  setSamplePercent(params, samplePercent);
  params.set("quantile", quantile);
  params.set("limit", String(limit));
  params.set("offset", String(offset));
  return await request<FunnelStepTracesResponse>(
    `/api/apps/${appId}/funnels/${funnelId}/traces?${params.toString()}`,
    { failsWith: "Failed to fetch funnel step traces" },
  );
};

export const fetchFunnelStepNetworkFromServer = async (
  appId: string,
  funnelId: string,
  step: number | null,
  quantile: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  samplePercent: number | null,
  limit: number,
  offset: number,
) => {
  const params = funnelStepParams(step, startDate, endDate, filterExpr);
  setSamplePercent(params, samplePercent);
  params.set("quantile", quantile);
  params.set("limit", String(limit));
  params.set("offset", String(offset));
  return await request<FunnelStepNetworkResponse>(
    `/api/apps/${appId}/funnels/${funnelId}/network?${params.toString()}`,
    { failsWith: "Failed to fetch funnel step network requests" },
  );
};

export const fetchFunnelTrendFromServer = async (
  appId: string,
  funnelId: string,
  period: FunnelTrendPeriod,
  filterExpr: string | null,
  withBuilds: boolean,
) => {
  const params = new URLSearchParams({
    period,
    timezone: getTimeZoneForServer(),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }
  if (withBuilds) {
    params.set("builds", "true");
  }
  return await request<FunnelTrend>(
    `/api/apps/${appId}/funnels/${funnelId}/trend?${params.toString()}`,
    { failsWith: "Failed to fetch funnel trend" },
  );
};

// ─── Devices ─────────────────────────────────────────────────────────────

// device_name is the most common name reported by a model's rows, since a model
// can have multiple names.
export type DeviceRowBase = {
  device_manufacturer: string;
  device_model: string;
  device_name: string;
};

export type DeviceSessionsRow = DeviceRowBase & {
  session_count: number;
  percent_of_sessions: number;
};

export type DeviceErrorsRow = DeviceRowBase & {
  crash_count: number;
  anr_count: number;
  app_hang_count: number;
  non_fatal_count: number;
  error_count: number;
  session_count: number;
};

// Durations are measured in milliseconds.
export type DeviceDurationRow = DeviceRowBase & {
  p50: number | null;
  p90: number | null;
  p95: number | null;
  count: number;
};

// Memory values use KB (1024 bytes).
export type DeviceMemoryRow = DeviceRowBase & {
  p50: number | null;
  p90: number | null;
  p95: number | null;
  session_count: number;
  sample_count: number;
};

export type DeviceSessionsPlotPoint = {
  device_manufacturer: string;
  device_model: string;
  datetime: string;
  session_count: number;
};

export type LaunchType = "cold_launch" | "warm_launch" | "hot_launch";

export type DevicesList =
  "sessions" | "errors" | "launches" | "spans" | "memory";

// "desc" ranks devices from highest to lowest by the list's metric.
export type DevicesOrder = "desc" | "asc";

export type DevicesPercentile = "p50" | "p90" | "p95";

export type DevicesPage<Row> = {
  results: Row[];
  meta: { next: boolean; previous: boolean };
};

export const fetchDevicesListFromServer = async <Row>(
  list: DevicesList,
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
  order: DevicesOrder,
  limit: number,
  offset: number,
  extra: Record<string, string> = {},
): Promise<DevicesPage<Row>> => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    order,
    limit: String(limit),
    offset: String(offset),
    ...extra,
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  const failsWith = `Failed to fetch devices by ${list}`;
  const data = await request(`/api/apps/${appId}/devices/${list}?${params}`, {
    failsWith,
  });
  if (data === null) {
    throw new RequestError(failsWith);
  }
  return data as DevicesPage<Row>;
};

export const fetchDevicesSessionsPlotFromServer = async (
  appId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
): Promise<DeviceSessionsPlotPoint[] | null> => {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
    plot_time_group: getPlotTimeGroupForRange(startDate, endDate),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }

  return await request(`/api/apps/${appId}/devices/plots/sessions?${params}`, {
    failsWith: "Failed to fetch sessions by device",
  });
};

// ─── Custom dashboards ───────────────────────────────────────────────────

export type TileChartType =
  | "line_time"
  | "bar_clustered_time"
  | "bar_stacked_time"
  | "bar_clustered_categorical"
  | "bar_stacked_categorical"
  | "pie_categorical"
  | "table_categorical"
  | "stat"
  | "stat_sparkline";

type TileLabel = { text: string; position: "before" | "after" };

export type TileCalculation = {
  name: string;
  collection: string;
  op: string;
  field?: string;
  where?: ExprTree;
  label?: TileLabel;
  decimals?: number;
};

type TileFormula = {
  name: string;
  expression: string;
  unit?: TileUnit;
  label?: TileLabel;
  decimals?: number;
};

// TileSpec is the JSON query of a tile. The backend validates it and writes
// the SQL.
export type TileSpec = {
  chart_type: TileChartType;
  calculations: TileCalculation[];
  formulas?: TileFormula[];
  filters?: ExprTree;
  breakdowns?: string[];
  granularity?: number;
  orders?: { by: string; direction: "asc" | "desc" }[];
  limit?: number;
  havings?: { by: string; operator: string; value: number }[];
  controls?: string[];
};

// A 12-column grid position in row units.
export type TileLayout = { x: number; y: number; w: number; h: number };

export type DashboardTile = {
  id: string;
  dashboard_id: string;
  name: string;
  description: string;
  spec: TileSpec;
  layout: TileLayout;
  updated_at: string;
};

export type DashboardTileDraft = {
  name: string;
  description: string;
  spec: TileSpec;
};

export type DashboardDraft = {
  name: string;
  description: string;
};

type DashboardInfo = {
  id: string;
  app_id: string;
  name: string;
  description: string;
  pinned: boolean;
  created_by: string | null;
  created_by_email: string | null;
  created_at: string;
  updated_at: string;
};

export type Dashboard = DashboardInfo & {
  tiles: DashboardTile[];
};

export type DashboardListItem = DashboardInfo & {
  // The tile with the lowest y coordinate, breaking ties by the lowest x.
  preview_tile: DashboardTile | null;
};

type DashboardsResponse = {
  meta: { next: boolean; previous: boolean };
  results: DashboardListItem[];
};

export type PinnedDashboardsResponse = {
  results: DashboardListItem[];
};

type TileUnit = "milliseconds" | "kibibytes";

export type TileResultColumn = {
  name: string;
  kind: "time" | "breakdown" | "value";
  unit?: TileUnit;
  label?: TileLabel;
  decimals?: number;
};

// TileResult is the result of a tile spec. Each row's cells follow the column
// order: the time bucket on time charts, then the breakdowns, then the
// values. On a stat_sparkline, total holds each value over the whole range
// and the rows are the sparkline buckets.
export type TileResult = {
  columns: TileResultColumn[];
  rows: unknown[][];
  total?: (number | null)[];
  bucket?: { unit: "second" | "month"; size: number };
};

// TileControlValues holds the condition selected for each tile control,
// keyed by field name.
export type TileControlValues = Record<string, ExprTreeCondition>;

// TileCollection is a set of rows that a tile calculation can query.
export type TileCollection = {
  name: string;
  label: string;
  group: string;
  description: string;
};

// TileField is a field of the tile collections, in the shape of a filter key
// so the filter pickers can list it. The flags say which parts of a spec can
// use the field. Values holds its fixed values, when it has them.
export type TileField = FilterKey & {
  values?: string[];
  unit?: TileUnit;
  breakdown: boolean;
  calculate: boolean;
  count_distinct: boolean;
  control: boolean;
};

// A field name error explains why the backend cannot provide that field.
export type TileFieldNameError = { name: string; message: string };

export type TileFieldsResponse = Omit<FilterKeysResponse, "keys"> & {
  keys: TileField[];
  name_errors: TileFieldNameError[];
};

function tileQueryParams(
  startDate: string,
  endDate: string,
  filterExpr: string | null,
): string {
  const params = new URLSearchParams({
    from: formatUserInputDateToServerFormat(startDate),
    to: formatUserInputDateToServerFormat(endDate),
    timezone: getTimeZoneForServer(),
  });
  if (filterExpr) {
    params.set("filter_expr", filterExpr);
  }
  return params.toString();
}

export function tileCollections(spec: TileSpec): string[] {
  return [...new Set(spec.calculations.map((calc) => calc.collection))];
}

export const fetchDashboardsFromServer = async (
  appId: string,
  search: string,
  limit: number,
  offset: number,
) => {
  const params = new URLSearchParams({
    limit: String(limit),
    offset: String(offset),
  });
  if (search !== "") {
    params.set("search", search);
  }
  return await request<DashboardsResponse>(
    `/api/apps/${appId}/dashboards?${params.toString()}`,
    { failsWith: "Failed to fetch dashboards" },
  );
};

export const fetchPinnedDashboardsFromServer = async (appId: string) =>
  await request<PinnedDashboardsResponse>(
    `/api/apps/${appId}/dashboards/pinned`,
    { failsWith: "Failed to fetch pinned dashboards" },
  );

export const reorderPinnedDashboardsFromServer = async (
  appId: string,
  dashboardIds: string[],
) =>
  await request<PinnedDashboardsResponse>(
    `/api/apps/${appId}/dashboards/pinned`,
    {
      method: "PUT",
      body: JSON.stringify({ dashboard_ids: dashboardIds }),
      failsWith: "Failed to reorder pinned dashboards",
    },
  );

export const setDashboardPinnedFromServer = async (
  appId: string,
  dashboardId: string,
  pinned: boolean,
) =>
  await request<Dashboard>(`/api/apps/${appId}/dashboards/${dashboardId}/pin`, {
    method: pinned ? "PUT" : "DELETE",
    failsWith: pinned ? "Failed to pin dashboard" : "Failed to unpin dashboard",
  });

export const fetchDashboardFromServer = async (
  appId: string,
  dashboardId: string,
) =>
  await request<Dashboard>(`/api/apps/${appId}/dashboards/${dashboardId}`, {
    failsWith: "Failed to fetch dashboard",
  });

export const createDashboardFromServer = async (
  appId: string,
  draft: DashboardDraft,
) =>
  await request<Dashboard>(`/api/apps/${appId}/dashboards`, {
    method: "POST",
    body: JSON.stringify(draft),
    failsWith: "Failed to create dashboard",
  });

export const updateDashboardFromServer = async (
  appId: string,
  dashboardId: string,
  draft: DashboardDraft,
) =>
  await request<Dashboard>(`/api/apps/${appId}/dashboards/${dashboardId}`, {
    method: "PATCH",
    body: JSON.stringify(draft),
    failsWith: "Failed to update dashboard",
  });

export const deleteDashboardFromServer = async (
  appId: string,
  dashboardId: string,
) =>
  await request(`/api/apps/${appId}/dashboards/${dashboardId}`, {
    method: "DELETE",
    failsWith: "Failed to delete dashboard",
    parseBody: false,
  });

export const createDashboardTileFromServer = async (
  appId: string,
  dashboardId: string,
  draft: DashboardTileDraft,
  layout: TileLayout,
) =>
  await request<DashboardTile>(
    `/api/apps/${appId}/dashboards/${dashboardId}/tiles`,
    {
      method: "POST",
      body: JSON.stringify({ ...draft, layout }),
      failsWith: "Failed to add tile",
    },
  );

export const updateDashboardTileFromServer = async (
  appId: string,
  dashboardId: string,
  tileId: string,
  draft: DashboardTileDraft,
) =>
  await request<DashboardTile>(
    `/api/apps/${appId}/dashboards/${dashboardId}/tiles/${tileId}`,
    {
      method: "PATCH",
      body: JSON.stringify(draft),
      failsWith: "Failed to update tile",
    },
  );

export const deleteDashboardTileFromServer = async (
  appId: string,
  dashboardId: string,
  tileId: string,
) =>
  await request(
    `/api/apps/${appId}/dashboards/${dashboardId}/tiles/${tileId}`,
    {
      method: "DELETE",
      failsWith: "Failed to remove tile",
      parseBody: false,
    },
  );

export const saveDashboardLayoutFromServer = async (
  appId: string,
  dashboardId: string,
  tiles: ({ id: string } & TileLayout)[],
) =>
  await request<Dashboard>(
    `/api/apps/${appId}/dashboards/${dashboardId}/layout`,
    {
      method: "PUT",
      body: JSON.stringify({ tiles }),
      failsWith: "Failed to save the layout",
    },
  );

export const fetchDashboardTileDataFromServer = async (
  appId: string,
  dashboardId: string,
  tileId: string,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
) =>
  await request<TileResult>(
    `/api/apps/${appId}/dashboards/${dashboardId}/tiles/${tileId}/data?${tileQueryParams(startDate, endDate, filterExpr)}`,
    { failsWith: "Failed to run the tile query" },
  );

export const fetchTileQueryPreviewFromServer = async (
  appId: string,
  spec: TileSpec,
  startDate: string,
  endDate: string,
  filterExpr: string | null,
) =>
  await request<TileResult>(
    `/api/apps/${appId}/dashboards/query?${tileQueryParams(startDate, endDate, filterExpr)}`,
    {
      method: "POST",
      body: JSON.stringify({ spec }),
      failsWith: "Failed to run the query",
    },
  );

export const fetchTileCollectionsFromServer = async (appId: string) =>
  await request<{ collections: TileCollection[] }>(
    `/api/apps/${appId}/dashboards/collections`,
    { failsWith: "Failed to fetch the collections" },
  );

export const fetchTileFieldsFromServer = async (
  appId: string,
  collections: string[],
  names: string[],
  search: string = "",
): Promise<TileFieldsResponse> => {
  const params = new URLSearchParams();
  collections.forEach((collection) => params.append("collection", collection));
  names.forEach((name) => params.append("name", name));
  if (search !== "") {
    params.set("search", search);
  }
  const data = await request<{
    fields: (Omit<TileField, "key_group"> & { group: string })[];
    field_groups: string[];
    custom_fields_truncated: boolean;
    name_errors: TileFieldNameError[];
  }>(`/api/apps/${appId}/dashboards/fields?${params.toString()}`, {
    failsWith: "Failed to fetch the fields",
  });
  return {
    keys: data.fields.map(({ group, ...field }) => ({
      ...field,
      key_group: group,
    })),
    key_groups: data.field_groups,
    custom_keys_truncated: data.custom_fields_truncated,
    name_errors: data.name_errors,
  };
};

export const fetchTileFieldValuesFromServer = async (
  appId: string,
  collections: string[],
  field: string,
  search: string,
) => {
  const params = new URLSearchParams({ field });
  collections.forEach((collection) => params.append("collection", collection));
  if (search !== "") {
    params.set("search", search);
  }
  return await request<{ values: FilterValue[]; truncated: boolean }>(
    `/api/apps/${appId}/dashboards/fields/values?${params.toString()}`,
    { failsWith: "Failed to fetch the field values" },
  );
};
