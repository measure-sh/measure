import type { ExprTree, FilterOperator } from "../api/filter_types";
import type {
  TileCalculation,
  TileResult,
  TileResultColumn,
  TileSpec,
} from "../api/api_calls";
import type { AppBundle } from "./catalog";
import type { DashboardSeed, TileContext, TileSeed } from "./dashboards";
import { rangeDays, sessionsPerUser } from "./funnels";
import { SANDBOX_ADMIN, SANDBOX_OWNER } from "./team";

type Row = unknown[];

// Time charts in the sandbox use hour buckets, the bucket of the endpoints
// that the results read.
const HOUR_BUCKET = { unit: "second", size: 3600 } as const;

function result(
  columns: TileResultColumn[],
  rows: Row[],
  extra: Pick<TileResult, "total" | "bucket"> = {},
): TileResult {
  return { columns, rows, ...extra };
}

function timeColumn(): TileResultColumn {
  return { name: "time", kind: "time" };
}

function breakdown(name: string): TileResultColumn {
  return { name, kind: "breakdown" };
}

function value(
  name: string,
  format: Partial<TileResultColumn> = {},
): TileResultColumn {
  return { name, kind: "value", ...format };
}

const MS = { unit: "milliseconds" } as const;

function percent(decimals: number) {
  return { label: { text: "%", position: "after" }, decimals } as const;
}

const DOLLARS = {
  label: { text: "$", position: "before" },
  decimals: 2,
} as const;

function condition(
  key: string,
  operator: FilterOperator,
  values: (string | number)[] = [],
): ExprTree {
  return {
    condition: {
      key_name: key,
      operator,
      values: values.map((text) => ({ text: String(text) })),
    },
  };
}

function errorsOf(
  errorType: string,
  name: string,
  op = "count",
): TileCalculation {
  return {
    name,
    collection: "errors",
    op,
    ...(op === "count" ? {} : { field: "session_id" }),
    where: condition("error_type", "in", [errorType]),
  };
}

function byTime(a: Row, b: Row): number {
  return String(a[0]).localeCompare(String(b[0]));
}

// Rows contain time, version, and value. Versions are ordered newest first
// within each hour, keeping their line colors consistent across tiles.
function versionRows<Point extends { datetime: string }>(
  series: { id: string; data: Point[] }[],
  valueOf: (point: Point) => number,
): Row[] {
  return series
    .flatMap(({ id, data }) =>
      data.map((point) => [point.datetime, versionName(id), valueOf(point)]),
    )
    .sort((a, b) => byTime(a, b) || String(b[1]).localeCompare(String(a[1])));
}

function round2(value: number): number {
  return Math.round(value * 100) / 100;
}

function sum(values: number[]): number {
  return values.reduce((total, value) => total + value, 0);
}

const HOURS = { plot_time_group: "hours" };
const DAYS = { plot_time_group: "days" };

// ─── Sandbox endpoint shapes ─────────────────────────────────────────────

type InstanceSeries = {
  id: string;
  data: { datetime: string; instances: number }[];
}[];

type Metrics = {
  crash_free_sessions: { crash_free_sessions: number };
  anr_free_sessions: { anr_free_sessions: number } | null;
  app_hang_free_sessions: { app_hang_free_sessions: number } | null;
  cold_launch: { p95: number };
  warm_launch: { p95: number };
  hot_launch: { p95: number };
};

type ErrorGroupRow = {
  type: string;
  message: string;
  count: number;
  users: number;
};

type DeviceRow = {
  device_manufacturer: string;
  device_model: string;
};

type SpanSeries = {
  id: string;
  data: { datetime: string; p95: number }[];
}[];

type EndpointTrend = {
  domain: string;
  path_pattern: string;
  p95_latency: number;
  error_rate: number;
  frequency: number;
};

type StatusCodePoint = {
  datetime: string;
  total_count: number;
  count_2xx: number;
  count_3xx: number;
  count_4xx: number;
  count_5xx: number;
};

type FunnelStep = { event_name: string; users: number };

// ─── App facts ───────────────────────────────────────────────────────────

// Android apps report ANRs; iOS apps report app hangs.
function hang(bundle: AppBundle) {
  return bundle.scenario.app.os === "ios"
    ? {
        errorType: "App Hang",
        column: "app_hangs",
        freeColumn: "app_hang_free_sessions",
        label: "app hangs",
      }
    : {
        errorType: "ANR",
        column: "anrs",
        freeColumn: "anr_free_sessions",
        label: "ANRs",
      };
}

function hangFree(metrics: Metrics): number {
  return (
    metrics.anr_free_sessions?.anr_free_sessions ??
    metrics.app_hang_free_sessions?.app_hang_free_sessions ??
    100
  );
}

function versionsOf(bundle: AppBundle): string[] {
  return bundle.scenario.app.versions.map((v) => v.name);
}

// Plot endpoints label series as "3.2.1 (3210)", but tiles group by
// version_name, which holds the version name only.
function versionName(label: string): string {
  return label.replace(/ \(.*\)$/, "");
}

function endpointPath(bundle: AppBundle, pattern: RegExp): string {
  return [...bundle.networkEndpoints.values()].find((endpoint) =>
    pattern.test(endpoint.path),
  )!.path;
}

function checkoutPath(bundle: AppBundle): string {
  return endpointPath(bundle, /\/checkout(\/orders)?$/);
}

function paymentPath(bundle: AppBundle): string {
  return endpointPath(bundle, /\/payments?(\/charge)?$/);
}

const API_HOST = "api.acme.shop";

// Each sandbox user has one device, so its sessions share the device's OS
// version, network, and form factor.
function deviceSpec(bundle: AppBundle, row: DeviceRow) {
  return bundle.scenario.devices.find(
    (device) =>
      device.device_model === row.device_model &&
      device.device_manufacturer === row.device_manufacturer,
  )!;
}

function hasFailingEndpoints(bundle: AppBundle): boolean {
  return [...bundle.networkEndpoints.values()].some((endpoint) =>
    endpoint.outcomes.some(
      (outcome) => outcome.code >= 400 && outcome.weight > 0,
    ),
  );
}

function groupRows(
  rows: { label: string; value: number }[],
): { label: string; value: number }[] {
  const totals = new Map<string, number>();
  for (const row of rows) {
    totals.set(row.label, (totals.get(row.label) ?? 0) + row.value);
  }
  return [...totals]
    .map(([label, value]) => ({ label, value }))
    .sort((a, b) => b.value - a.value);
}

function versionFilter(version: string): string {
  return `version_name:in:${version}`;
}

function totalsByVersion(series: InstanceSeries): Map<string, number> {
  return new Map(
    series.map(({ id, data }) => [
      versionName(id),
      sum(data.map((point) => point.instances)),
    ]),
  );
}

async function sessionsByVersion(
  ctx: TileContext,
): Promise<Map<string, number>> {
  return totalsByVersion(
    await ctx.get<InstanceSeries>("sessions/plots/instances", DAYS),
  );
}

async function crashesByVersion(
  ctx: TileContext,
): Promise<Map<string, number>> {
  return totalsByVersion(
    (await ctx.get<InstanceSeries | null>(
      "errorGroups/plots/instances",
      DAYS,
      "error_type:in:Crash",
    )) ?? [],
  );
}

async function sessionsPerHour(ctx: TileContext): Promise<Map<string, number>> {
  const series = await ctx.get<InstanceSeries>(
    "sessions/plots/instances",
    HOURS,
  );
  const hours = new Map<string, number>();
  for (const { data } of series) {
    for (const point of data) {
      hours.set(
        point.datetime,
        (hours.get(point.datetime) ?? 0) + point.instances,
      );
    }
  }
  return hours;
}

async function totalSessions(ctx: TileContext): Promise<number> {
  return sum([...(await sessionsByVersion(ctx)).values()]);
}

function usersOf(ctx: TileContext, sessions: number): number {
  return Math.round(sessions / sessionsPerUser(rangeDays(ctx.from, ctx.to)));
}

async function errorGroups(
  ctx: TileContext,
  errorTypes: string[],
  filter?: string,
): Promise<ErrorGroupRow[]> {
  const types = `error_type:in:[${errorTypes.map((t) => `"${t}"`).join(",")}]`;
  const page = await ctx.get<{ results: ErrorGroupRow[] }>(
    "errorGroups",
    { limit: "50" },
    filter === undefined ? types : `${types} AND ${filter}`,
  );
  return page.results;
}

// Reads the Checkout funnel's conversion from the sandbox funnels endpoints.
// Its steps and one-day window match checkoutFunnelTile, so the tile can use
// its numbers.
async function checkoutFunnel(
  ctx: TileContext,
  filter?: string,
): Promise<FunnelStep[]> {
  const funnels = await ctx.get<{ results: { id: string; name: string }[] }>(
    "funnels",
    { limit: "100" },
  );
  const id = funnels.results.find((f) => f.name === "Checkout")!.id;
  const conversion = await ctx.get<{ steps: FunnelStep[] }>(
    `funnels/${id}/conversion`,
    {},
    filter,
  );
  return conversion.steps;
}

function averageOrderValue(bundle: AppBundle): number {
  const totals = bundle.sessions
    .flatMap((s) => Object.values(s.detail.threads).flat())
    .filter(
      (event) => event.event_type === "custom" && event.name === "order_placed",
    )
    .map((event) =>
      Number((event.user_defined_attribute as { total: string }).total),
    );
  return round2(sum(totals) / totals.length);
}

async function orders(ctx: TileContext): Promise<number> {
  const steps = await checkoutFunnel(ctx);
  return steps[steps.length - 1].users;
}

// ─── Release health ──────────────────────────────────────────────────────

const sessionsByVersionTile: TileSeed = {
  key: "sessions-by-version",
  name: "Sessions by version",
  description: "Sessions per hour for each app version.",
  layout: { x: 0, y: 0, w: 8, h: 6 },
  spec: () => ({
    chart_type: "line_time",
    calculations: [
      {
        name: "sessions",
        collection: "events",
        op: "count_distinct",
        field: "session_id",
      },
    ],
    breakdowns: ["version_name"],
    granularity: 3600,
    orders: [{ by: "version_name", direction: "desc" }],
  }),
  result: async (ctx) => {
    const series = await ctx.get<InstanceSeries>(
      "sessions/plots/instances",
      HOURS,
    );
    return result(
      [timeColumn(), breakdown("version_name"), value("sessions")],
      versionRows(series, (point) => point.instances),
      { bucket: HOUR_BUCKET },
    );
  },
};

function crashFreeSpec(field: string): TileSpec {
  return {
    chart_type: "stat",
    calculations: [
      { name: "all", collection: "events", op: "count_distinct", field },
      {
        name: "crashed",
        collection: "errors",
        op: "count_distinct",
        field,
        where: condition("error_type", "in", ["Crash"]),
      },
    ],
    formulas: [
      {
        name: "crash_free",
        expression: "100 * (1 - $crashed / $all)",
        ...percent(1),
      },
    ],
  };
}

const crashFreeSessionsTile: TileSeed = {
  key: "crash-free-sessions",
  name: "Crash-free sessions",
  description: "Percentage of sessions without a crash.",
  layout: { x: 8, y: 0, w: 4, h: 3 },
  spec: () => crashFreeSpec("session_id"),
  result: async (ctx) => {
    const metrics = await ctx.get<Metrics>("metrics");
    return result(
      [value("crash_free", percent(1))],
      [[metrics.crash_free_sessions.crash_free_sessions]],
    );
  },
};

const crashFreeUsersTile: TileSeed = {
  key: "crash-free-users",
  name: "Crash-free users",
  description: "Percentage of users who did not experience a crash.",
  layout: { x: 8, y: 3, w: 4, h: 3 },
  spec: () => crashFreeSpec("user_id"),
  result: async (ctx) => {
    const crashed = sum(
      (await errorGroups(ctx, ["Crash"])).map((group) => group.users),
    );
    const users = usersOf(ctx, await totalSessions(ctx));
    return result(
      [value("crash_free", percent(1))],
      [[users === 0 ? null : 100 * (1 - crashed / users)]],
    );
  },
};

function crashesAndHangsTile(bundle: AppBundle): TileSeed {
  const { errorType, column: hangs, label } = hang(bundle);
  return {
    key: "crashes-and-hangs",
    name: `Crashes and ${label}`,
    description: `Crashes and ${label} per hour.`,
    layout: { x: 0, y: 10, w: 12, h: 4 },
    spec: () => ({
      chart_type: "line_time",
      calculations: [errorsOf("Crash", "crashes"), errorsOf(errorType, hangs)],
      granularity: 3600,
    }),
    result: async (ctx) => {
      const series = await ctx.get<InstanceSeries>(
        "health/plots/instances",
        HOURS,
      );
      const crashes = series.find((s) => s.id === "crashes")!.data;
      const hangSeries = series.find((s) => s.id === hangs)!.data;
      return result(
        [timeColumn(), value("crashes"), value(hangs)],
        crashes.map((point, i) => [
          point.datetime,
          point.instances,
          hangSeries[i].instances,
        ]),
        { bucket: HOUR_BUCKET },
      );
    },
  };
}

function releasesTile(bundle: AppBundle): TileSeed {
  const { errorType, freeColumn } = hang(bundle);
  return {
    key: "releases",
    name: "Releases",
    description: "Sessions, crashes, and stability by version.",
    layout: { x: 0, y: 6, w: 12, h: 4 },
    spec: () => ({
      chart_type: "table_categorical",
      calculations: [
        {
          name: "all_sessions",
          collection: "events",
          op: "count_distinct",
          field: "session_id",
        },
        errorsOf("Crash", "crash_count"),
        errorsOf("Crash", "crashed_sessions", "count_distinct"),
        errorsOf(errorType, "hung_sessions", "count_distinct"),
      ],
      formulas: [
        { name: "sessions", expression: "$all_sessions" },
        { name: "crashes", expression: "$crash_count" },
        {
          name: "crash_free_sessions",
          expression: "100 * (1 - $crashed_sessions / $all_sessions)",
          ...percent(1),
        },
        {
          name: freeColumn,
          expression: "100 * (1 - $hung_sessions / $all_sessions)",
          ...percent(1),
        },
      ],
      breakdowns: ["version_name"],
      orders: [{ by: "version_name", direction: "desc" }],
    }),
    result: async (ctx) => {
      const sessions = await sessionsByVersion(ctx);
      const crashes = await crashesByVersion(ctx);
      const rows: Row[] = [];
      for (const version of versionsOf(bundle)) {
        const count = sessions.get(version) ?? 0;
        if (count === 0) {
          continue;
        }
        const metrics = await ctx.get<Metrics>(
          "metrics",
          {},
          versionFilter(version),
        );
        rows.push([
          version,
          count,
          crashes.get(version) ?? 0,
          metrics.crash_free_sessions.crash_free_sessions,
          hangFree(metrics),
        ]);
      }
      return result(
        [
          breakdown("version_name"),
          value("sessions"),
          value("crashes"),
          value("crash_free_sessions", percent(1)),
          value(freeColumn, percent(1)),
        ],
        rows,
      );
    },
  };
}

// ─── Crash analytics ─────────────────────────────────────────────────────

const VERSION_CONTROL = ["version_name"];

const crashesByVersionTile: TileSeed = {
  key: "crashes-by-version",
  name: "Crashes by version",
  description: "Crashes per hour for each app version.",
  layout: { x: 0, y: 0, w: 8, h: 4 },
  spec: () => ({
    chart_type: "line_time",
    calculations: [errorsOf("Crash", "crashes")],
    breakdowns: ["version_name"],
    granularity: 3600,
    orders: [{ by: "version_name", direction: "desc" }],
    controls: VERSION_CONTROL,
  }),
  result: async (ctx) => {
    const series =
      (await ctx.get<InstanceSeries | null>(
        "errorGroups/plots/instances",
        HOURS,
        "error_type:in:Crash",
      )) ?? [];
    return result(
      [timeColumn(), breakdown("version_name"), value("crashes")],
      versionRows(series, (point) => point.instances),
      { bucket: HOUR_BUCKET },
    );
  },
};

const crashedUsersTile: TileSeed = {
  key: "crashed-users",
  name: "Users with a crash",
  description: "Users who experienced at least one crash.",
  layout: { x: 8, y: 0, w: 4, h: 4 },
  spec: () => ({
    chart_type: "stat",
    calculations: [
      {
        name: "users",
        collection: "errors",
        op: "count_distinct",
        field: "user_id",
        where: condition("error_type", "in", ["Crash"]),
      },
    ],
    controls: VERSION_CONTROL,
  }),
  result: async (ctx) =>
    result(
      [value("users")],
      [[sum((await errorGroups(ctx, ["Crash"])).map((group) => group.users))]],
    ),
};

const ERROR_TYPES = ["Crash", "Unhandled Error", "Handled Error"];

const errorsByTypeTile: TileSeed = {
  key: "errors-by-type",
  name: "Errors by type",
  description: "Events and users for each type of error.",
  layout: { x: 0, y: 4, w: 12, h: 4 },
  spec: () => ({
    chart_type: "table_categorical",
    calculations: [
      { name: "errors", collection: "errors", op: "count" },
      {
        name: "users",
        collection: "errors",
        op: "count_distinct",
        field: "user_id",
      },
    ],
    filters: condition("error_type", "in", ERROR_TYPES),
    breakdowns: ["error_type"],
    orders: [{ by: "errors", direction: "desc" }],
    controls: VERSION_CONTROL,
  }),
  result: async (ctx) => {
    const rows: Row[] = [];
    for (const errorType of ERROR_TYPES) {
      const groups = await errorGroups(ctx, [errorType]);
      if (groups.length > 0) {
        rows.push([
          errorType,
          sum(groups.map((group) => group.count)),
          sum(groups.map((group) => group.users)),
        ]);
      }
    }
    return result(
      [breakdown("error_type"), value("errors"), value("users")],
      rows.sort((a, b) => (b[1] as number) - (a[1] as number)),
    );
  },
};

const NON_FATAL_TYPES = ["Handled Error", "Unhandled Error"];

const nonFatalByVersionTile: TileSeed = {
  key: "non-fatal-by-version",
  name: "Non-fatal errors by version",
  description:
    "Handled and unhandled errors that did not crash the app, for each version.",
  layout: { x: 0, y: 12, w: 12, h: 4 },
  spec: () => ({
    chart_type: "table_categorical",
    calculations: [
      { name: "errors", collection: "errors", op: "count" },
      {
        name: "users",
        collection: "errors",
        op: "count_distinct",
        field: "user_id",
      },
    ],
    filters: condition("error_type", "in", NON_FATAL_TYPES),
    breakdowns: ["version_name"],
    orders: [{ by: "version_name", direction: "desc" }],
    controls: VERSION_CONTROL,
  }),
  result: async (ctx) => {
    const rows: Row[] = [];
    for (const version of versionsOf(ctx.bundle)) {
      const groups = await errorGroups(
        ctx,
        NON_FATAL_TYPES,
        versionFilter(version),
      );
      if (groups.length > 0) {
        rows.push([
          version,
          sum(groups.map((group) => group.count)),
          sum(groups.map((group) => group.users)),
        ]);
      }
    }
    return result(
      [breakdown("version_name"), value("errors"), value("users")],
      rows,
    );
  },
};

type DeviceErrorRow = DeviceRow & {
  crash_count: number;
  anr_count: number;
  app_hang_count: number;
};

async function deviceErrors(ctx: TileContext): Promise<DeviceErrorRow[]> {
  const page = await ctx.get<{ results: DeviceErrorRow[] }>("devices/errors", {
    limit: "100",
  });
  return page.results;
}

function hangCount(bundle: AppBundle, row: DeviceErrorRow): number {
  return bundle.scenario.app.os === "ios" ? row.app_hang_count : row.anr_count;
}

function crashesByDeviceTile(bundle: AppBundle): TileSeed {
  const { errorType, column: hangs, label } = hang(bundle);
  return {
    key: "crashes-by-device",
    name: "Crashes by device",
    description: `Devices with the most crashes and ${label}.`,
    layout: { x: 0, y: 8, w: 7, h: 4 },
    spec: () => ({
      chart_type: "bar_clustered_categorical",
      calculations: [errorsOf("Crash", "crashes"), errorsOf(errorType, hangs)],
      breakdowns: ["device_model"],
      orders: [{ by: "crashes", direction: "desc" }],
      limit: 10,
      controls: VERSION_CONTROL,
    }),
    result: async (ctx) => {
      const rows = (await deviceErrors(ctx))
        .map((row) => [
          row.device_model,
          row.crash_count,
          hangCount(bundle, row),
        ])
        .filter((row) => (row[1] as number) + (row[2] as number) > 0)
        .sort((a, b) => (b[1] as number) - (a[1] as number))
        .slice(0, 10);
      return result(
        [breakdown("device_model"), value("crashes"), value(hangs)],
        rows,
      );
    },
  };
}

const crashesByOsTile: TileSeed = {
  key: "crashes-by-os",
  name: "Crashes by OS version",
  description: "Crashes by operating system version.",
  layout: { x: 7, y: 8, w: 5, h: 4 },
  spec: () => ({
    chart_type: "pie_categorical",
    calculations: [errorsOf("Crash", "crashes")],
    breakdowns: ["os_version"],
    orders: [{ by: "crashes", direction: "desc" }],
    controls: VERSION_CONTROL,
  }),
  result: async (ctx) => {
    const rows = groupRows(
      (await deviceErrors(ctx)).map((row) => ({
        label: deviceSpec(ctx.bundle, row).os_version,
        value: row.crash_count,
      })),
    ).filter((row) => row.value > 0);
    return result(
      [breakdown("os_version"), value("crashes")],
      rows.map((row) => [row.label, row.value]),
    );
  },
};

// ─── App performance ─────────────────────────────────────────────────────

const LAUNCH_TYPES = ["cold", "warm", "hot"] as const;

const p95Duration = (collection: string): TileCalculation => ({
  name: "p95",
  collection,
  op: "p95",
  field: "duration",
});

const launchByTypeTile: TileSeed = {
  key: "launch-by-type",
  name: "App start time",
  description: "p95 time to first frame for cold, warm, and hot launches.",
  layout: { x: 0, y: 0, w: 6, h: 4 },
  spec: () => ({
    chart_type: "bar_clustered_categorical",
    calculations: [p95Duration("app_launches")],
    breakdowns: ["launch_type"],
    orders: [{ by: "p95", direction: "desc" }],
  }),
  result: async (ctx) => {
    const metrics = await ctx.get<Metrics>("metrics");
    return result(
      [breakdown("launch_type"), value("p95", MS)],
      LAUNCH_TYPES.map((launch) => [launch, metrics[`${launch}_launch`].p95]),
    );
  },
};

const coldLaunchByDeviceTile: TileSeed = {
  key: "cold-launch-by-device",
  name: "Cold launch by device",
  description: "p95 cold launch time for each device model.",
  layout: { x: 6, y: 0, w: 6, h: 4 },
  spec: () => ({
    chart_type: "bar_clustered_categorical",
    calculations: [p95Duration("app_launches")],
    filters: condition("launch_type", "in", ["cold"]),
    breakdowns: ["device_model"],
    orders: [{ by: "p95", direction: "desc" }],
    limit: 10,
  }),
  result: async (ctx) => {
    const page = await ctx.get<{ results: (DeviceRow & { p95: number })[] }>(
      "devices/launches",
      { launch_type: "cold_launch", limit: "10" },
    );
    return result(
      [breakdown("device_model"), value("p95", MS)],
      page.results.map((row) => [row.device_model, row.p95]),
    );
  },
};

function spanByVersionTile(
  key: string,
  span: string,
  name: string,
  description: string,
  layout: TileSeed["layout"],
): TileSeed {
  return {
    key,
    name,
    description,
    layout,
    spec: () => ({
      chart_type: "line_time",
      calculations: [p95Duration("spans")],
      filters: condition("span_name", "in", [span]),
      breakdowns: ["version_name"],
      granularity: 3600,
      orders: [{ by: "version_name", direction: "desc" }],
    }),
    result: async (ctx) => {
      const series = await ctx.get<SpanSeries>("spans/plots/metrics", {
        ...HOURS,
        span_name: span,
      });
      return result(
        [timeColumn(), breakdown("version_name"), value("p95", MS)],
        versionRows(series, (point) => point.p95),
        { bucket: HOUR_BUCKET },
      );
    },
  };
}

function traceDurationsTile(bundle: AppBundle): TileSeed {
  const names = bundle.rootSpanNames;
  return {
    key: "trace-durations",
    name: "Trace durations",
    description: "p95 duration for each root span.",
    layout: { x: 0, y: 8, w: 12, h: 4 },
    spec: () => ({
      chart_type: "bar_clustered_categorical",
      calculations: [p95Duration("spans")],
      filters: condition("is_root", "eq", ["true"]),
      breakdowns: ["span_name"],
      orders: [{ by: "p95", direction: "desc" }],
    }),
    // The spans endpoint returns a p95 for each day and version, so the
    // sandbox averages those values across the range.
    result: async (ctx) => {
      const rows: Row[] = [];
      for (const span of names) {
        const series = await ctx.get<SpanSeries>("spans/plots/metrics", {
          ...DAYS,
          span_name: span,
        });
        const points = series.flatMap((s) => s.data);
        if (points.length > 0) {
          rows.push([
            span,
            Math.round(sum(points.map((p) => p.p95)) / points.length),
          ]);
        }
      }
      return result(
        [breakdown("span_name"), value("p95", MS)],
        rows.sort((a, b) => (b[1] as number) - (a[1] as number)),
      );
    },
  };
}

// ─── Network ─────────────────────────────────────────────────────────────

const NETWORK_CONTROL = ["network_type"];
const FAILED = condition("status_code", "gte", [400]);

const errorResponsesTile: TileSeed = {
  key: "error-responses",
  name: "Error responses",
  description: "4xx and 5xx responses per hour.",
  layout: { x: 0, y: 0, w: 8, h: 4 },
  spec: () => ({
    chart_type: "line_time",
    calculations: [{ name: "responses", collection: "http", op: "count" }],
    filters: FAILED,
    breakdowns: ["status_code_bucket"],
    granularity: 3600,
    controls: NETWORK_CONTROL,
  }),
  result: async (ctx) => {
    const points = await ctx.get<StatusCodePoint[]>(
      "networkRequests/plots/statusCodes",
      HOURS,
    );
    const classes = ["4xx", "5xx"] as const;
    const present = classes.filter((c) =>
      points.some((point) => point[`count_${c}`] > 0),
    );
    return result(
      [timeColumn(), breakdown("status_code_bucket"), value("responses")],
      points.flatMap((point) =>
        present.map((c) => [point.datetime, c, point[`count_${c}`]]),
      ),
      { bucket: HOUR_BUCKET },
    );
  },
};

const httpErrorRateTile: TileSeed = {
  key: "http-error-rate",
  name: "HTTP error rate",
  description: "Percentage of responses with a 4xx or 5xx status.",
  layout: { x: 8, y: 0, w: 4, h: 4 },
  spec: () => ({
    chart_type: "stat",
    calculations: [
      { name: "failed", collection: "http", op: "count", where: FAILED },
      {
        name: "responses",
        collection: "http",
        op: "count",
        where: condition("status_code", "gt", [0]),
      },
    ],
    formulas: [
      {
        name: "error_rate",
        expression: "100 * $failed / $responses",
        ...percent(2),
      },
    ],
    controls: NETWORK_CONTROL,
  }),
  result: async (ctx) => {
    const points = await ctx.get<StatusCodePoint[]>(
      "networkRequests/plots/statusCodes",
      DAYS,
    );
    const total = sum(points.map((p) => p.total_count));
    const failed = sum(points.map((p) => p.count_4xx + p.count_5xx));
    return result(
      [value("error_rate", percent(2))],
      [[total === 0 ? null : (100 * failed) / total]],
    );
  },
};

async function endpointTrends(ctx: TileContext): Promise<EndpointTrend[]> {
  const trends = await ctx.get<{ trends_latency: EndpointTrend[] }>(
    "networkRequests/trends",
    { limit: "50" },
  );
  return trends.trends_latency;
}

function failedCount(trend: EndpointTrend): number {
  return Math.round((trend.frequency * trend.error_rate) / 100);
}

const endpointsTile: TileSeed = {
  key: "endpoints",
  name: "Endpoints",
  description: "Requests, p95 latency, and error rate by endpoint.",
  layout: { x: 0, y: 4, w: 12, h: 5 },
  spec: () => ({
    chart_type: "table_categorical",
    calculations: [
      { name: "request_count", collection: "http", op: "count" },
      { ...p95Duration("http"), name: "p95_duration" },
      { name: "failed", collection: "http", op: "count", where: FAILED },
    ],
    formulas: [
      { name: "requests", expression: "$request_count" },
      { name: "p95", expression: "$p95_duration", unit: "milliseconds" },
      {
        name: "error_rate",
        expression: "100 * $failed / $request_count",
        ...percent(2),
      },
    ],
    breakdowns: ["domain", "path"],
    orders: [{ by: "requests", direction: "desc" }],
    limit: 20,
    controls: NETWORK_CONTROL,
  }),
  result: async (ctx) =>
    result(
      [
        breakdown("domain"),
        breakdown("path"),
        value("requests"),
        value("p95", MS),
        value("error_rate", percent(2)),
      ],
      (await endpointTrends(ctx))
        .sort((a, b) => b.frequency - a.frequency)
        .slice(0, 20)
        .map((trend) => [
          trend.domain,
          trend.path_pattern,
          trend.frequency,
          trend.p95_latency,
          trend.error_rate,
        ]),
    ),
};

function checkoutLatencyTile(bundle: AppBundle): TileSeed {
  const paths = [checkoutPath(bundle), paymentPath(bundle)];
  return {
    key: "checkout-latency",
    name: "Checkout API latency",
    description: "p95 latency of checkout and payment requests per hour.",
    layout: { x: 0, y: 9, w: 12, h: 4 },
    spec: () => ({
      chart_type: "line_time",
      calculations: [p95Duration("http")],
      filters: condition("path", "in", paths),
      breakdowns: ["path"],
      granularity: 3600,
      controls: NETWORK_CONTROL,
    }),
    result: async (ctx) => {
      const rows: Row[] = [];
      for (const path of paths) {
        const points = await ctx.get<{ datetime: string; p95: number }[]>(
          "networkRequests/plots/latency",
          { ...HOURS, domain: API_HOST, path },
        );
        rows.push(...points.map((point) => [point.datetime, path, point.p95]));
      }
      return result(
        [timeColumn(), breakdown("path"), value("p95", MS)],
        rows.sort(byTime),
        { bucket: HOUR_BUCKET },
      );
    },
  };
}

const failedRequestsTile: TileSeed = {
  key: "failed-requests",
  name: "Failed requests by endpoint",
  description: "Endpoints with the most 4xx and 5xx responses.",
  layout: { x: 0, y: 13, w: 12, h: 4 },
  spec: () => ({
    chart_type: "bar_clustered_categorical",
    calculations: [{ name: "failed", collection: "http", op: "count" }],
    filters: FAILED,
    breakdowns: ["path"],
    orders: [{ by: "failed", direction: "desc" }],
    limit: 10,
    controls: NETWORK_CONTROL,
  }),
  result: async (ctx) =>
    result(
      [breakdown("path"), value("failed")],
      (await endpointTrends(ctx))
        .map((trend) => ({
          endpoint: trend.path_pattern,
          failed: failedCount(trend),
        }))
        .filter((row) => row.failed > 0)
        .sort((a, b) => b.failed - a.failed)
        .slice(0, 10)
        .map((row) => [row.endpoint, row.failed]),
    ),
};

const slowestEndpointsTile: TileSeed = {
  key: "slowest-endpoints",
  name: "Slowest endpoints",
  description: "Endpoints with the highest p95 latency.",
  layout: { x: 0, y: 13, w: 12, h: 4 },
  spec: () => ({
    chart_type: "bar_clustered_categorical",
    calculations: [p95Duration("http")],
    breakdowns: ["path"],
    orders: [{ by: "p95", direction: "desc" }],
    limit: 10,
    controls: NETWORK_CONTROL,
  }),
  result: async (ctx) =>
    result(
      [breakdown("path"), value("p95", MS)],
      (await endpointTrends(ctx))
        .sort((a, b) => b.p95_latency - a.p95_latency)
        .slice(0, 10)
        .map((trend) => [trend.path_pattern, trend.p95_latency]),
    ),
};

// ─── Checkout and revenue ────────────────────────────────────────────────

const ORDER_PLACED = condition("event_name", "in", ["order_placed"]);

function revenue(name: string, op = "sum"): TileCalculation {
  return {
    name,
    collection: "custom_events",
    op,
    field: "custom.total",
    ...DOLLARS,
  };
}

const revenuePerHourTile: TileSeed = {
  key: "revenue-per-hour",
  name: "Revenue",
  description: "Order revenue per hour, based on the order_placed event total.",
  layout: { x: 0, y: 0, w: 8, h: 6 },
  spec: () => ({
    chart_type: "line_time",
    calculations: [revenue("revenue")],
    filters: ORDER_PLACED,
    granularity: 3600,
    controls: VERSION_CONTROL,
  }),
  // Orders follow sessions through the day, so each hour receives a share
  // of the range's revenue proportional to its sessions.
  result: async (ctx) => {
    const total = (await orders(ctx)) * averageOrderValue(ctx.bundle);
    const hours = await sessionsPerHour(ctx);
    const sessions = sum([...hours.values()]);
    return result(
      [timeColumn(), value("revenue", DOLLARS)],
      [...hours]
        .map(([datetime, count]) => [
          datetime,
          sessions === 0 ? 0 : round2((total * count) / sessions),
        ])
        .sort(byTime),
      { bucket: HOUR_BUCKET },
    );
  },
};

const totalRevenueTile: TileSeed = {
  key: "total-revenue",
  name: "Total revenue",
  description: "Total order value in USD.",
  layout: { x: 8, y: 0, w: 4, h: 3 },
  spec: () => ({
    chart_type: "stat",
    calculations: [revenue("revenue")],
    filters: ORDER_PLACED,
    controls: VERSION_CONTROL,
  }),
  result: async (ctx) =>
    result(
      [value("revenue", DOLLARS)],
      [[round2((await orders(ctx)) * averageOrderValue(ctx.bundle))]],
    ),
};

const ordersTile: TileSeed = {
  key: "orders",
  name: "Orders",
  description: "Number of orders placed.",
  layout: { x: 8, y: 3, w: 4, h: 3 },
  spec: () => ({
    chart_type: "stat",
    calculations: [
      { name: "orders", collection: "custom_events", op: "count" },
    ],
    filters: ORDER_PLACED,
    controls: VERSION_CONTROL,
  }),
  result: async (ctx) => result([value("orders")], [[await orders(ctx)]]),
};

const CHECKOUT_EVENTS = [
  "product_viewed",
  "added_to_cart",
  "checkout_started",
  "payment_submitted",
  "order_placed",
];

const checkoutStepsTile: TileSeed = {
  key: "checkout-steps",
  name: "Checkout steps",
  description: "Users who sent each checkout event.",
  layout: { x: 0, y: 6, w: 8, h: 6 },
  spec: () => ({
    chart_type: "bar_clustered_categorical",
    calculations: [
      {
        name: "users",
        collection: "custom_events",
        op: "count_distinct",
        field: "user_id",
      },
    ],
    filters: condition("event_name", "in", CHECKOUT_EVENTS),
    breakdowns: ["event_name"],
    orders: [{ by: "users", direction: "desc" }],
    controls: VERSION_CONTROL,
  }),
  result: async (ctx) => {
    const steps = await checkoutFunnel(ctx);
    return result(
      [breakdown("event_name"), value("users")],
      CHECKOUT_EVENTS.map((event, i) => [event, steps[i].users]),
    );
  },
};

const averageOrderValueTile: TileSeed = {
  key: "average-order-value",
  name: "Average order value",
  description: "Average order total in USD.",
  layout: { x: 8, y: 6, w: 4, h: 3 },
  spec: () => ({
    chart_type: "stat",
    calculations: [revenue("average_order_value", "avg")],
    filters: ORDER_PLACED,
    controls: VERSION_CONTROL,
  }),
  result: async (ctx) =>
    result(
      [value("average_order_value", DOLLARS)],
      [[(await orders(ctx)) === 0 ? null : averageOrderValue(ctx.bundle)]],
    ),
};

function usersWith(name: string, event: string): TileCalculation {
  return {
    name,
    collection: "custom_events",
    op: "count_distinct",
    field: "user_id",
    where: condition("event_name", "in", [event]),
  };
}

const cartAbandonmentTile: TileSeed = {
  key: "cart-abandonment",
  name: "Cart abandonment",
  description:
    "Percentage of users who add an item to their cart but do not place an order.",
  layout: { x: 8, y: 9, w: 4, h: 3 },
  spec: () => ({
    chart_type: "stat",
    calculations: [
      usersWith("ordered", "order_placed"),
      usersWith("carted", "added_to_cart"),
    ],
    formulas: [
      {
        name: "cart_abandonment",
        expression: "100 * (1 - $ordered / $carted)",
        ...percent(2),
      },
    ],
    controls: VERSION_CONTROL,
  }),
  result: async (ctx) => {
    const steps = await checkoutFunnel(ctx);
    const added = steps[1].users;
    return result(
      [value("cart_abandonment", percent(2))],
      [
        [
          added === 0
            ? null
            : 100 * (1 - steps[steps.length - 1].users / added),
        ],
      ],
    );
  },
};

const revenueByVersionTile: TileSeed = {
  key: "revenue-by-version",
  name: "Revenue by version",
  description: "Order revenue by app version.",
  layout: { x: 0, y: 12, w: 12, h: 4 },
  spec: () => ({
    chart_type: "pie_categorical",
    calculations: [revenue("revenue")],
    filters: ORDER_PLACED,
    breakdowns: ["version_name"],
    orders: [{ by: "revenue", direction: "desc" }],
  }),
  result: async (ctx) => {
    const orderValue = averageOrderValue(ctx.bundle);
    const rows: Row[] = [];
    for (const version of versionsOf(ctx.bundle)) {
      const steps = await checkoutFunnel(ctx, versionFilter(version));
      const placed = steps[steps.length - 1].users;
      if (placed > 0) {
        rows.push([version, round2(placed * orderValue)]);
      }
    }
    return result(
      [breakdown("version_name"), value("revenue", DOLLARS)],
      rows.sort((a, b) => (b[1] as number) - (a[1] as number)),
    );
  },
};

// ─── Devices and audience ────────────────────────────────────────────────

type DeviceSessionsRow = DeviceRow & { session_count: number };

async function deviceSessions(ctx: TileContext): Promise<DeviceSessionsRow[]> {
  const page = await ctx.get<{ results: DeviceSessionsRow[] }>(
    "devices/sessions",
    { limit: "100" },
  );
  return page.results;
}

const SESSIONS: TileCalculation = {
  name: "sessions",
  collection: "events",
  op: "count_distinct",
  field: "session_id",
};

const sessionsPerHourTile: TileSeed = {
  key: "sessions-per-hour",
  name: "Sessions",
  description: "Sessions per hour.",
  layout: { x: 0, y: 0, w: 8, h: 4 },
  spec: () => ({
    chart_type: "line_time",
    calculations: [SESSIONS],
    granularity: 3600,
    controls: VERSION_CONTROL,
  }),
  result: async (ctx) => {
    const hours = await sessionsPerHour(ctx);
    return result(
      [timeColumn(), value("sessions")],
      [...hours].map(([datetime, count]) => [datetime, count]).sort(byTime),
      { bucket: HOUR_BUCKET },
    );
  },
};

const activeUsersTile: TileSeed = {
  key: "active-users",
  name: "Active users",
  description: "Distinct users with a session.",
  layout: { x: 8, y: 0, w: 4, h: 4 },
  spec: () => ({
    chart_type: "stat",
    calculations: [
      {
        name: "users",
        collection: "events",
        op: "count_distinct",
        field: "user_id",
      },
    ],
    controls: VERSION_CONTROL,
  }),
  result: async (ctx) =>
    result([value("users")], [[usersOf(ctx, await totalSessions(ctx))]]),
};

const sessionsByDeviceTile: TileSeed = {
  key: "sessions-by-device",
  name: "Sessions by device",
  description: "Device models with the most sessions.",
  layout: { x: 0, y: 4, w: 7, h: 5 },
  spec: () => ({
    chart_type: "bar_clustered_categorical",
    calculations: [SESSIONS],
    breakdowns: ["device_model"],
    orders: [{ by: "sessions", direction: "desc" }],
    limit: 10,
    controls: VERSION_CONTROL,
  }),
  result: async (ctx) =>
    result(
      [breakdown("device_model"), value("sessions")],
      (await deviceSessions(ctx))
        .sort((a, b) => b.session_count - a.session_count)
        .slice(0, 10)
        .map((row) => [row.device_model, row.session_count]),
    ),
};

function sessionsByDeviceFieldTile({
  key,
  name,
  description,
  field,
  valueOf,
  layout,
}: Pick<TileSeed, "key" | "name" | "description" | "layout"> & {
  field: string;
  valueOf: (device: ReturnType<typeof deviceSpec>) => string;
}): TileSeed {
  return {
    key,
    name,
    description,
    layout,
    spec: () => ({
      chart_type: "pie_categorical",
      calculations: [SESSIONS],
      breakdowns: [field],
      orders: [{ by: "sessions", direction: "desc" }],
      controls: VERSION_CONTROL,
    }),
    result: async (ctx) => {
      const rows = groupRows(
        (await deviceSessions(ctx)).map((row) => ({
          label: valueOf(deviceSpec(ctx.bundle, row)),
          value: row.session_count,
        })),
      );
      return result(
        [breakdown(field), value("sessions")],
        rows.map((row) => [row.label, row.value]),
      );
    },
  };
}

// ─── Dashboards ──────────────────────────────────────────────────────────

// Pinned dashboards appear on the dashboards page in this order.
export const PINNED_DASHBOARD_KEYS = ["release-health", "checkout-revenue"];

export const DASHBOARD_SEEDS: DashboardSeed[] = [
  {
    key: "release-health",
    name: "Release health",
    description:
      "Adoption and stability by release to help guide rollout decisions.",
    createdDaysAgo: 40,
    updatedDaysAgo: 3,
    creator: SANDBOX_OWNER,
    tiles: (bundle) => [
      sessionsByVersionTile,
      crashFreeSessionsTile,
      crashFreeUsersTile,
      releasesTile(bundle),
      crashesAndHangsTile(bundle),
    ],
  },
  {
    key: "checkout-revenue",
    name: "Checkout and revenue",
    description: "Orders, revenue, and checkout events from custom events.",
    createdDaysAgo: 33,
    updatedDaysAgo: 1,
    creator: SANDBOX_ADMIN,
    tiles: () => [
      revenuePerHourTile,
      totalRevenueTile,
      ordersTile,
      checkoutStepsTile,
      averageOrderValueTile,
      cartAbandonmentTile,
      revenueByVersionTile,
    ],
  },
  {
    key: "crash-analytics",
    name: "Crash analytics",
    description: "Crashes by version, device, and operating system.",
    createdDaysAgo: 38,
    updatedDaysAgo: 5,
    creator: SANDBOX_OWNER,
    tiles: (bundle) => [
      crashesByVersionTile,
      crashedUsersTile,
      errorsByTypeTile,
      crashesByDeviceTile(bundle),
      crashesByOsTile,
      nonFatalByVersionTile,
    ],
  },
  {
    key: "app-performance",
    name: "App performance",
    description: "App start, screen load, and checkout times.",
    createdDaysAgo: 27,
    updatedDaysAgo: 8,
    creator: SANDBOX_ADMIN,
    tiles: (bundle) => [
      launchByTypeTile,
      coldLaunchByDeviceTile,
      spanByVersionTile(
        "product-load",
        "product_load",
        "Product screen load",
        "p95 duration of the product_load span for each version.",
        { x: 0, y: 4, w: 6, h: 4 },
      ),
      spanByVersionTile(
        "checkout-flow",
        "checkout_flow",
        "Checkout flow",
        "p95 duration of the checkout_flow span for each version.",
        { x: 6, y: 4, w: 6, h: 4 },
      ),
      traceDurationsTile(bundle),
    ],
  },
  {
    key: "network",
    name: "Network health",
    description: "API request status codes, latency, and failures.",
    createdDaysAgo: 21,
    updatedDaysAgo: 4,
    creator: SANDBOX_OWNER,
    tiles: (bundle) => [
      errorResponsesTile,
      httpErrorRateTile,
      endpointsTile,
      checkoutLatencyTile(bundle),
      // Apps with no failed requests show their slowest endpoints.
      hasFailingEndpoints(bundle) ? failedRequestsTile : slowestEndpointsTile,
    ],
  },
  {
    key: "devices-audience",
    name: "Devices and audience",
    description: "Users, sessions, and the devices they use.",
    createdDaysAgo: 18,
    updatedDaysAgo: 11,
    creator: SANDBOX_ADMIN,
    tiles: () => [
      sessionsPerHourTile,
      activeUsersTile,
      sessionsByDeviceTile,
      sessionsByDeviceFieldTile({
        key: "sessions-by-os",
        name: "Sessions by OS version",
        description: "Sessions by operating system version.",
        field: "os_version",
        valueOf: (device) => device.os_version,
        layout: { x: 7, y: 4, w: 5, h: 5 },
      }),
      sessionsByDeviceFieldTile({
        key: "sessions-by-network",
        name: "Sessions by network",
        description: "Sessions on Wi-Fi and cellular networks.",
        field: "network_type",
        valueOf: (device) => device.network_type,
        layout: { x: 0, y: 9, w: 6, h: 4 },
      }),
      sessionsByDeviceFieldTile({
        key: "sessions-by-manufacturer",
        name: "Sessions by manufacturer",
        description: "Sessions by device manufacturer.",
        field: "device_manufacturer",
        valueOf: (device) => device.device_manufacturer,
        layout: { x: 6, y: 9, w: 6, h: 4 },
      }),
    ],
  },
];
