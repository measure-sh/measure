import { DateTime } from "luxon";
import type {
  Dashboard,
  DashboardListItem,
  DashboardTile,
  TileCollection,
  TileField,
  TileLayout,
  TileResult,
  TileSpec,
} from "../api/api_calls";
import type { FilterOperator, FilterValue } from "../api/filter_types";
import { catalog } from "./catalog";
import type { AppBundle } from "./catalog";
import { DASHBOARD_SEEDS, PINNED_DASHBOARD_KEYS } from "./dashboard_seeds";
import { appWideValues } from "./overview";
import { jsonResponse, notAvailable, pageResponse, stableUuid } from "./query";
import type { SandboxRoute } from "./query";

// TileContext gives a tile's result function access to the app, its time range,
// and the endpoints used by other pages. This keeps tile data consistent.
export type TileContext = {
  bundle: AppBundle;
  from: DateTime;
  to: DateTime;
  // Gets a sandbox endpoint under /api/apps/:appId for the tile's time range.
  // The page filter includes the selected control values and any extra filter.
  get: <T>(
    path: string,
    params?: Record<string, string>,
    filter?: string,
  ) => Promise<T>;
};

export type TileSeed = {
  key: string;
  name: string;
  description: string;
  layout: TileLayout;
  spec: (bundle: AppBundle) => TileSpec;
  result: (context: TileContext) => Promise<TileResult>;
};

export type DashboardSeed = {
  key: string;
  name: string;
  description: string;
  createdDaysAgo: number;
  updatedDaysAgo: number;
  creator: { id: string; email: string };
  tiles: (bundle: AppBundle) => TileSeed[];
};

const MAX_PINNED_DASHBOARDS = 10;

// Pins stay in memory so the demo's pin and reorder controls work. Reloading
// the page restores the seeded pins.
const pinnedIdsByApp = new Map<string, string[]>();

function dashboardId(bundle: AppBundle, key: string): string {
  return stableUuid(`dashboard:${bundle.app.id}:${key}`);
}

function tileId(bundle: AppBundle, seed: DashboardSeed, tile: TileSeed) {
  return stableUuid(`dashboard-tile:${bundle.app.id}:${seed.key}:${tile.key}`);
}

function pinnedIdsFor(bundle: AppBundle): string[] {
  let ids = pinnedIdsByApp.get(bundle.app.id);
  if (ids === undefined) {
    ids = PINNED_DASHBOARD_KEYS.map((key) => dashboardId(bundle, key));
    pinnedIdsByApp.set(bundle.app.id, ids);
  }
  return ids;
}

function toTile(
  bundle: AppBundle,
  seed: DashboardSeed,
  tile: TileSeed,
): DashboardTile {
  return {
    id: tileId(bundle, seed, tile),
    dashboard_id: dashboardId(bundle, seed.key),
    name: tile.name,
    description: tile.description,
    spec: tile.spec(bundle),
    layout: tile.layout,
    updated_at: catalog().builtAt.minus({ days: seed.updatedDaysAgo }).toISO()!,
  };
}

function byPosition(a: DashboardTile, b: DashboardTile): number {
  return a.layout.y - b.layout.y || a.layout.x - b.layout.x;
}

function seedTiles(bundle: AppBundle, seed: DashboardSeed): DashboardTile[] {
  return seed
    .tiles(bundle)
    .map((tile) => toTile(bundle, seed, tile))
    .sort(byPosition);
}

function toDashboardInfo(bundle: AppBundle, seed: DashboardSeed) {
  const builtAt = catalog().builtAt;
  const id = dashboardId(bundle, seed.key);
  return {
    id,
    app_id: bundle.app.id,
    name: seed.name,
    description: seed.description,
    pinned: pinnedIdsFor(bundle).includes(id),
    created_by: seed.creator.id,
    created_by_email: seed.creator.email,
    created_at: builtAt.minus({ days: seed.createdDaysAgo }).toISO()!,
    updated_at: builtAt.minus({ days: seed.updatedDaysAgo }).toISO()!,
  };
}

function toDashboard(bundle: AppBundle, seed: DashboardSeed): Dashboard {
  return { ...toDashboardInfo(bundle, seed), tiles: seedTiles(bundle, seed) };
}

function toDashboardListItem(
  bundle: AppBundle,
  seed: DashboardSeed,
): DashboardListItem {
  return {
    ...toDashboardInfo(bundle, seed),
    preview_tile: seedTiles(bundle, seed)[0] ?? null,
  };
}

function pinnedResponse(bundle: AppBundle): Response {
  return jsonResponse({
    results: pinnedIdsFor(bundle).map((id) =>
      toDashboardListItem(
        bundle,
        DASHBOARD_SEEDS.find((seed) => dashboardId(bundle, seed.key) === id)!,
      ),
    ),
  });
}

function withDashboard(
  appId: string,
  id: string,
  handle: (
    bundle: AppBundle,
    seed: DashboardSeed,
  ) => Response | Promise<Response>,
): Response | Promise<Response> {
  const bundle = catalog().appById.get(appId);
  const seed = bundle
    ? DASHBOARD_SEEDS.find((s) => dashboardId(bundle, s.key) === id)
    : undefined;
  if (!bundle || !seed) {
    return jsonResponse({ error: "Dashboard not found" }, 404);
  }
  return handle(bundle, seed);
}

// Sorts object keys so specs with the same fields compare equal, regardless
// of key order.
function canonicalJson(value: unknown): string {
  return JSON.stringify(value, (_key, field: unknown) =>
    field !== null && typeof field === "object" && !Array.isArray(field)
      ? Object.fromEntries(
          Object.entries(field as Record<string, unknown>).sort(([a], [b]) =>
            a.localeCompare(b),
          ),
        )
      : field,
  );
}

// SandboxField is a field as the fields endpoint sends it. Fields with
// collections appear only in those collections. They use each collection's
// field group unless they set their own group; fields without collections
// appear in every collection.
type SandboxField = Omit<TileField, "name" | "key_group"> &
  ({ group: string; collections?: string[] } | { collections: string[] });

// The collections of the demo, as the backend lists them.
const COLLECTIONS: (TileCollection & { fieldGroup?: string })[] = [
  {
    name: "events",
    label: "All events",
    group: "General",
    description: "All events, with the fields of each event.",
  },
  {
    name: "errors",
    label: "Errors",
    group: "Errors",
    description: "Crashes, ANRs, handled and unhandled errors, and app hangs.",
    fieldGroup: "Error",
  },
  {
    name: "http",
    label: "HTTP requests",
    group: "Network",
    description: "HTTP requests made by the app.",
    fieldGroup: "Request",
  },
  {
    name: "spans",
    label: "Spans",
    group: "Performance",
    description: "The spans traced by the app.",
    fieldGroup: "Span",
  },
  {
    name: "custom_events",
    label: "Custom events",
    group: "Usage",
    description: "The custom events tracked by the app.",
    fieldGroup: "Event",
  },
  {
    name: "screen_views",
    label: "Screen views",
    group: "Usage",
    description: "The screen views tracked by the app.",
    fieldGroup: "Screen",
  },
  {
    name: "app_launches",
    label: "App launches",
    group: "Performance",
    description: "The cold, warm and hot app launches tracked by the SDK.",
    fieldGroup: "Launch",
  },
  {
    name: "memory_usage",
    label: "Memory usage",
    group: "Performance",
    description: "The memory samples taken by the SDK while the app runs.",
    fieldGroup: "Memory",
  },
  {
    name: "bug_reports",
    label: "Bug reports",
    group: "Feedback",
    description: "The bug reports sent by app users.",
    fieldGroup: "Bug Report",
  },
];

const EVENT_COLLECTIONS = COLLECTIONS.map(({ name }) => name).filter(
  (name) => name !== "spans" && name !== "bug_reports",
);

const PICKED_FIELD = {
  breakdown: true,
  calculate: false,
  count_distinct: true,
  control: true,
};

function sampled(
  label: string,
  description: string,
  place: { group: string } | { collections: string[] },
  operators: FilterOperator[] = ["in", "not_in"],
): SandboxField {
  return {
    label,
    description,
    value_type: "string",
    operators,
    value_suggestion_mode: "sample",
    ...PICKED_FIELD,
    ...place,
  };
}

function fixed(
  label: string,
  description: string,
  values: string[],
  place: { group: string } | { collections: string[] },
  valueType = "enum",
): SandboxField {
  return {
    label,
    description,
    value_type: valueType,
    operators: valueType === "bool" ? ["eq"] : ["in", "not_in"],
    value_suggestion_mode: "full_list",
    values,
    ...PICKED_FIELD,
    ...place,
  };
}

function measured(
  label: string,
  description: string,
  unit: TileField["unit"],
  collections: string[],
): SandboxField {
  return {
    label,
    description,
    value_type: "uint64",
    operators: ["eq", "neq", "gt", "gte", "lt", "lte"],
    value_suggestion_mode: "none",
    unit,
    breakdown: false,
    calculate: true,
    count_distinct: true,
    control: false,
    collections,
  };
}

const BOOL_VALUES = ["true", "false"];

const TEXT_OPERATORS: FilterOperator[] = [
  "in",
  "not_in",
  "contains",
  "not_contains",
  "starts_with",
  "ends_with",
];

// The fields of the demo. The backend defines the full list.
const SANDBOX_FIELDS: Record<string, SandboxField> = {
  session_id: {
    label: "Session ID",
    description: "The id of the session.",
    value_type: "uuid",
    operators: ["in", "not_in"],
    value_suggestion_mode: "none",
    breakdown: false,
    calculate: false,
    count_distinct: true,
    control: false,
    group: "Session",
  },
  user_id: {
    label: "User ID",
    description: "The user id of the session.",
    value_type: "string",
    operators: ["in", "not_in", "contains", "starts_with"],
    value_suggestion_mode: "sample",
    breakdown: false,
    calculate: false,
    count_distinct: true,
    control: true,
    group: "User",
  },
  version_name: sampled("App version", "The version of the app.", {
    group: "Version",
  }),
  version_code: sampled("Build number", "The build number of the app.", {
    group: "Version",
  }),
  os_name: sampled("OS name", "The name of the operating system.", {
    group: "OS",
  }),
  os_version: sampled("OS version", "The version of the operating system.", {
    group: "OS",
  }),
  device_manufacturer: sampled(
    "Device manufacturer",
    "The manufacturer of the device.",
    { group: "Device" },
  ),
  device_model: sampled("Device model", "The model of the device.", {
    group: "Device",
  }),
  device_name: sampled("Device name", "The name of the device.", {
    group: "Device",
  }),
  locale: sampled("Locale", "The device locale.", { group: "Device" }),
  network_type: sampled("Network type", "The kind of network connection.", {
    group: "Network",
  }),
  network_generation: sampled(
    "Network generation",
    "The cellular network generation.",
    { group: "Network" },
  ),
  network_provider: sampled(
    "Network provider",
    "The name of the network service provider.",
    { group: "Network" },
  ),
  country: sampled("Country", "The country the device was in.", {
    group: "Location",
  }),
  device_low_power_mode: fixed(
    "Low power mode",
    "Whether the device was in low power mode.",
    BOOL_VALUES,
    { group: "Device" },
    "bool",
  ),
  device_is_foldable: fixed(
    "Foldable device",
    "Whether the device is foldable.",
    BOOL_VALUES,
    { collections: EVENT_COLLECTIONS },
    "bool",
  ),
  error_type: fixed(
    "Error type",
    "Crash, ANR, handled error, unhandled error or app hang.",
    ["Crash", "ANR", "Handled Error", "Unhandled Error", "App Hang"],
    { collections: ["errors"] },
  ),
  http_method: fixed(
    "HTTP method",
    "The HTTP method of the request.",
    ["get", "post", "put", "patch", "delete"],
    { collections: ["http"] },
  ),
  status_code: {
    label: "Status code",
    description:
      "The HTTP status code. 0 when the request failed with no response.",
    value_type: "uint16",
    operators: ["eq", "neq", "gt", "gte", "lt", "lte", "in", "not_in"],
    value_suggestion_mode: "none",
    breakdown: true,
    calculate: false,
    count_distinct: true,
    control: false,
    collections: ["http"],
  },
  status_code_bucket: fixed(
    "Status code class",
    "The class of the response status code.",
    ["1xx", "2xx", "3xx", "4xx", "5xx", "unknown"],
    { collections: ["http"] },
  ),
  domain: sampled(
    "Domain",
    "The domain of the URL.",
    { collections: ["http"] },
    TEXT_OPERATORS,
  ),
  path: sampled(
    "Path",
    "The path of the URL, with its IDs.",
    { collections: ["http"] },
    TEXT_OPERATORS,
  ),
  span_name: sampled("Span name", "The name of the span.", {
    collections: ["spans"],
  }),
  span_status: fixed(
    "Span status",
    "Status of the span.",
    ["unset", "ok", "error"],
    { collections: ["spans"] },
  ),
  is_root: fixed(
    "Root span",
    "Whether the span is the root span of a trace.",
    BOOL_VALUES,
    { collections: ["spans"] },
    "bool",
  ),
  launch_type: fixed(
    "Launch type",
    "The type of the app launch.",
    ["cold", "warm", "hot"],
    { collections: ["app_launches"] },
  ),
  event_name: sampled("Event name", "The name of the custom event.", {
    collections: ["custom_events"],
  }),
  duration: measured("Duration", "The duration.", "milliseconds", [
    "http",
    "app_launches",
    "spans",
  ]),
  "custom.total": {
    label: "total",
    description: "",
    value_type: "float64",
    operators: ["eq", "neq", "gt", "gte", "lt", "lte", "is_set", "is_not_set"],
    value_suggestion_mode: "none",
    breakdown: true,
    calculate: true,
    count_distinct: true,
    control: false,
    group: "Custom Attributes",
    collections: ["custom_events"],
  },
  usage: measured("Memory usage", "The memory used by the app.", "kibibytes", [
    "memory_usage",
  ]),
};

function controlValues(bundle: AppBundle, field: string): string[] {
  const fixedValues = SANDBOX_FIELDS[field]?.values;
  if (fixedValues !== undefined) {
    return fixedValues;
  }
  if (field === "span_name") {
    return bundle.rootSpanNames;
  }
  return appWideValues(bundle, field) ?? [];
}

async function runTile(
  bundle: AppBundle,
  tile: TileSeed,
  url: URL,
): Promise<Response> {
  const to = DateTime.fromISO(url.searchParams.get("to") ?? "", {
    zone: "utc",
  });
  const from = DateTime.fromISO(url.searchParams.get("from") ?? "", {
    zone: "utc",
  });
  if (!from.isValid || !to.isValid || from >= to) {
    return jsonResponse(
      { error: "The from and to values must define a valid time range." },
      400,
    );
  }
  const timezone = url.searchParams.get("timezone") ?? "UTC";
  const controlsFilter = url.searchParams.get("filter_expr") ?? "";
  // Import here to avoid a circular dependency: handlers imports this module.
  const { handleSandboxRequest } = await import("./handlers");
  const context: TileContext = {
    bundle,
    from,
    to,
    get: async (path, params = {}, filter = "") => {
      const parts = [controlsFilter, filter].filter((expr) => expr !== "");
      // AND takes precedence over OR, so group each filter before joining.
      const filterExpr =
        parts.length > 1
          ? parts.map((expr) => `(${expr})`).join(" AND ")
          : (parts[0] ?? "");
      const search = new URLSearchParams({
        from: from.toISO()!,
        to: to.toISO()!,
        timezone,
        ...(filterExpr === "" ? {} : { filter_expr: filterExpr }),
        ...params,
      });
      const response = await handleSandboxRequest(
        `/api/apps/${bundle.app.id}/${path}?${search.toString()}`,
      );
      return response.json();
    },
  };
  return jsonResponse(await tile.result(context));
}

export const dashboardsRoutes: SandboxRoute[] = [
  {
    method: "GET",
    path: "/api/apps/:appId/dashboards",
    handle: ({ params, url }) => {
      const bundle = catalog().appById.get(params.appId);
      if (!bundle) {
        return pageResponse([], url);
      }
      const search = (url.searchParams.get("search") ?? "").toLowerCase();
      const dashboards = DASHBOARD_SEEDS.filter((seed) =>
        seed.name.toLowerCase().includes(search),
      )
        .sort((a, b) => a.updatedDaysAgo - b.updatedDaysAgo)
        .map((seed) => toDashboardListItem(bundle, seed));
      return pageResponse(dashboards, url);
    },
  },
  { method: "POST", path: "/api/apps/:appId/dashboards", handle: notAvailable },
  {
    method: "GET",
    path: "/api/apps/:appId/dashboards/pinned",
    handle: ({ params }) => {
      const bundle = catalog().appById.get(params.appId);
      return bundle ? pinnedResponse(bundle) : jsonResponse({ results: [] });
    },
  },
  {
    method: "PUT",
    path: "/api/apps/:appId/dashboards/pinned",
    handle: ({ params, body }) => {
      const bundle = catalog().appById.get(params.appId);
      if (!bundle) {
        return jsonResponse({ error: "App not found" }, 404);
      }
      const ids = (body as { dashboard_ids?: unknown })?.dashboard_ids;
      const current = pinnedIdsFor(bundle);
      if (
        !Array.isArray(ids) ||
        ids.length !== current.length ||
        new Set(ids).size !== ids.length ||
        !ids.every((id) => current.includes(id))
      ) {
        return jsonResponse(
          {
            error:
              "Pinned dashboards have changed. Refresh the page to see the latest pins.",
          },
          409,
        );
      }
      pinnedIdsByApp.set(bundle.app.id, ids);
      return pinnedResponse(bundle);
    },
  },
  {
    method: "POST",
    path: "/api/apps/:appId/dashboards/query",
    handle: ({ params, url, body }) => {
      const bundle = catalog().appById.get(params.appId);
      if (!bundle) {
        return jsonResponse({ error: "App not found" }, 404);
      }
      const spec = canonicalJson((body as { spec?: unknown })?.spec ?? null);
      const tile = DASHBOARD_SEEDS.flatMap((seed) => seed.tiles(bundle)).find(
        (t) => canonicalJson(t.spec(bundle)) === spec,
      );
      if (!tile) {
        return jsonResponse(
          {
            error:
              "The demo can run specs only for its dashboard tiles. Sign up to run your own specs.",
          },
          422,
        );
      }
      return runTile(bundle, tile, url);
    },
  },
  {
    method: "GET",
    path: "/api/apps/:appId/dashboards/collections",
    handle: () =>
      jsonResponse({
        collections: COLLECTIONS.map(({ fieldGroup: _, ...collection }) => ({
          ...collection,
        })),
      }),
  },
  {
    method: "GET",
    path: "/api/apps/:appId/dashboards/fields",
    handle: ({ url }) => {
      const collections = url.searchParams.getAll("collection");
      const fieldGroup = COLLECTIONS.find(
        ({ name }) => name === collections[0],
      )?.fieldGroup;
      const fields = Object.entries(SANDBOX_FIELDS)
        .filter(
          ([, field]) =>
            collections.length > 0 &&
            collections.every(
              (collection) =>
                field.collections === undefined ||
                field.collections.includes(collection),
            ),
        )
        .map(([name, { collections: _, ...field }]) => ({
          ...field,
          name,
          group: "group" in field ? field.group : (fieldGroup ?? ""),
        }));
      const groups = [...new Set(fields.map((field) => field.group))];
      return jsonResponse({
        fields,
        field_groups: groups,
        custom_fields_truncated: false,
        name_errors: [],
      });
    },
  },
  {
    method: "GET",
    path: "/api/apps/:appId/dashboards/fields/values",
    handle: ({ params, url }) => {
      const bundle = catalog().appById.get(params.appId);
      const field = url.searchParams.get("field") ?? "";
      const search = (url.searchParams.get("search") ?? "").toLowerCase();
      const values: FilterValue[] = (bundle ? controlValues(bundle, field) : [])
        .filter((text) => text.toLowerCase().includes(search))
        .map((text) => ({ text }));
      return jsonResponse({ values, truncated: false });
    },
  },
  {
    method: "GET",
    path: "/api/apps/:appId/dashboards/:dashboardId",
    handle: ({ params }) =>
      withDashboard(params.appId, params.dashboardId, (bundle, seed) =>
        jsonResponse(toDashboard(bundle, seed)),
      ),
  },
  {
    method: "PATCH",
    path: "/api/apps/:appId/dashboards/:dashboardId",
    handle: notAvailable,
  },
  {
    method: "DELETE",
    path: "/api/apps/:appId/dashboards/:dashboardId",
    handle: notAvailable,
  },
  {
    method: "PUT",
    path: "/api/apps/:appId/dashboards/:dashboardId/pin",
    handle: ({ params }) =>
      withDashboard(params.appId, params.dashboardId, (bundle, seed) => {
        const ids = pinnedIdsFor(bundle);
        if (!ids.includes(params.dashboardId)) {
          if (ids.length >= MAX_PINNED_DASHBOARDS) {
            return jsonResponse(
              {
                error: `You can pin up to ${MAX_PINNED_DASHBOARDS} dashboards. Unpin one to pin another.`,
              },
              409,
            );
          }
          pinnedIdsByApp.set(bundle.app.id, [...ids, params.dashboardId]);
        }
        return jsonResponse(toDashboard(bundle, seed));
      }),
  },
  {
    method: "DELETE",
    path: "/api/apps/:appId/dashboards/:dashboardId/pin",
    handle: ({ params }) =>
      withDashboard(params.appId, params.dashboardId, (bundle, seed) => {
        pinnedIdsByApp.set(
          bundle.app.id,
          pinnedIdsFor(bundle).filter((id) => id !== params.dashboardId),
        );
        return jsonResponse(toDashboard(bundle, seed));
      }),
  },
  {
    method: "PUT",
    path: "/api/apps/:appId/dashboards/:dashboardId/layout",
    handle: notAvailable,
  },
  {
    method: "POST",
    path: "/api/apps/:appId/dashboards/:dashboardId/tiles",
    handle: notAvailable,
  },
  {
    method: "PATCH",
    path: "/api/apps/:appId/dashboards/:dashboardId/tiles/:tileId",
    handle: notAvailable,
  },
  {
    method: "DELETE",
    path: "/api/apps/:appId/dashboards/:dashboardId/tiles/:tileId",
    handle: notAvailable,
  },
  {
    method: "GET",
    path: "/api/apps/:appId/dashboards/:dashboardId/tiles/:tileId/data",
    handle: ({ params, url }) =>
      withDashboard(params.appId, params.dashboardId, (bundle, seed) => {
        const tile = seed
          .tiles(bundle)
          .find((t) => tileId(bundle, seed, t) === params.tileId);
        if (!tile) {
          return jsonResponse({ error: "Tile not found" }, 404);
        }
        return runTile(bundle, tile, url);
      }),
  },
];
