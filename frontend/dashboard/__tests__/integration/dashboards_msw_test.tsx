/**
 * Integration tests for the wiring between the Dashboards overview/detail
 * pages and the server: request paths, query parameters and bodies, the
 * mutations for pins, creates, tile adds and deletes, and the caches they
 * refresh. How tiles render each chart type is covered by the component tests
 * in __tests__/components/dashboard/.
 */
import { mockRouter } from "@/__tests__/helpers/mock_router";
import { promiseParams } from "@/__tests__/helpers/promise_params";
import {
  afterAll,
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
} from "@jest/globals";
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { Settings } from "luxon";
import { http, HttpResponse } from "msw";

// --- External dependency mocks ---

jest.mock("posthog-js", () => ({
  __esModule: true,
  default: { reset: jest.fn(), capture: jest.fn(), init: jest.fn() },
}));

const mockRouterPush = mockRouter.pushMock;

jest.mock("next/navigation", () => ({
  ...require("@/__tests__/helpers/mock_router").nextNavigationMock(),
  usePathname: () => "/test-team/dashboards",
}));

jest.mock("next/link", () => ({
  __esModule: true,
  default: ({ children, href, ...props }: any) => (
    <a href={href} {...props}>
      {children}
    </a>
  ),
}));

jest.mock("next-themes", () => ({
  __esModule: true,
  useTheme: () => ({ theme: "light" }),
}));

// The plots draw with chart libraries that jsdom cannot run, so the stand-in
// shows the first cell of the result.
jest.mock("@/app/components/dashboard/tile_plot", () => ({
  __esModule: true,
  default: ({ result }: any) => <p>{`value ${result.rows[0]?.[0]}`}</p>,
}));

// The grid measures its container, which jsdom cannot, so it lays the tiles
// out in a plain list.
jest.mock("react-grid-layout/css/styles.css", () => ({}));
jest.mock("react-resizable/css/styles.css", () => ({}));
jest.mock("react-grid-layout", () => ({
  __esModule: true,
  default: ({ children }: any) => <div>{children}</div>,
  useContainerWidth: () => ({
    width: 1200,
    containerRef: { current: null },
    mounted: true,
  }),
  verticalCompactor: {},
}));

// The dialogs and pickers are Radix components, which need a resize observer
// and pointer capture that jsdom does not have.
(globalThis as any).ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};
Element.prototype.scrollIntoView = jest.fn();
window.scrollTo = jest.fn();
Element.prototype.hasPointerCapture = jest.fn(() => false);
Element.prototype.setPointerCapture = jest.fn();
Element.prototype.releasePointerCapture = jest.fn();

// --- MSW ---
import {
  makeAppFixture,
  makeAuthzAndMembersFixture,
  makeDashboardFixture,
  makeDashboardListItemFixture,
  makeDashboardTileFixture,
  makeNetworkDashboardFixture,
  makeTileResultFixture,
} from "../msw/fixtures";
import { server } from "../msw/server";

jest.spyOn(console, "log").mockImplementation(() => {});
jest.spyOn(console, "error").mockImplementation(() => {});

beforeAll(() => server.listen({ onUnhandledFrame: "warn" }));
afterEach(() => {
  server.resetHandlers();
  mockRouterPush.mockClear();
});
afterAll(() => server.close());

// --- Store/component imports ---
import DashboardDetailsPage from "@/app/[teamId]/dashboards/[appId]/[dashboardId]/page";
import DashboardsPage from "@/app/[teamId]/dashboards/page";
import { Toaster } from "@/app/components/toast";
import { queryClient } from "@/app/query/query_client";
import { createFiltersStore } from "@/app/stores/filters_store";
import { createOnboardingStore } from "@/app/stores/onboarding_store";
import { QueryClientProvider } from "@tanstack/react-query";

let filtersStore = createFiltersStore();
let onboardingStore = createOnboardingStore();

jest.mock("@/app/stores/provider", () => {
  const { useStore } = require("zustand");
  return {
    __esModule: true,
    useFiltersStore: (selector?: any) =>
      useStore(filtersStore, selector ?? ((s: any) => s)),
    useOnboardingStore: (selector?: any) =>
      useStore(onboardingStore, selector ?? ((s: any) => s)),
    useMeasureStoreRegistry: () => ({ filtersStore, onboardingStore }),
  };
});

const appId = makeAppFixture().id;
const releaseHealth = makeDashboardFixture();
const network = makeNetworkDashboardFixture();
const dashboardsBase = `/api/apps/${appId}/dashboards`;

beforeEach(() => {
  filtersStore = createFiltersStore();
  onboardingStore = createOnboardingStore();
  queryClient.clear();
  mockRouter.reset();
  const { apiClient } = require("@/app/api/api_client");
  apiClient.init({ replace: jest.fn(), push: jest.fn() });
});

afterEach(() => {
  cleanup();
  Settings.now = () => Date.now();
});

// A relative date range reads the clock separately for its start and end, so
// the two times can differ by a millisecond. Fixing the clock keeps the range
// exactly six hours long.
function fixClock() {
  const now = Date.now();
  Settings.now = () => now;
}

function renderWithProviders(ui: React.ReactElement) {
  return render(
    <QueryClientProvider client={queryClient}>
      {ui}
      <Toaster />
    </QueryClientProvider>,
  );
}

type SentRequest = { url: URL; body: any };

// Records requests to a dashboard endpoint, then lets the default handler
// answer unless `respond` returns a response. `path` follows
// /api/apps/:appId/dashboards.
function record(
  method: "get" | "put" | "post" | "patch" | "delete",
  path: string,
  respond?: (sent: SentRequest) => Response | undefined,
) {
  const sent: SentRequest[] = [];
  server.use(
    http[method](
      `*/api/apps/:appId/dashboards${path}`,
      async ({ request, params }) => {
        // /dashboards/:dashboardId also matches the fixed paths.
        if (
          path.startsWith("/:dashboardId") &&
          ["pinned", "query", "collections", "fields"].includes(
            params.dashboardId as string,
          )
        ) {
          return;
        }
        const text = await request.clone().text();
        const entry = {
          url: new URL(request.url),
          body: text === "" ? null : JSON.parse(text),
        };
        sent.push(entry);
        return respond?.(entry);
      },
    ),
  );
  return sent;
}

function serverError(message: string, status = 500) {
  return HttpResponse.json({ error: message }, { status });
}

// ====================================================================
// DASHBOARDS OVERVIEW
// ====================================================================
describe("Dashboards Overview (MSW integration)", () => {
  function renderPage() {
    return renderWithProviders(
      <DashboardsPage params={promiseParams({ teamId: "test-team" })} />,
    );
  }

  async function waitForDashboards() {
    await waitFor(
      () =>
        expect(screen.getAllByText("Network health").length).toBeGreaterThan(0),
      { timeout: 5000 },
    );
  }

  const table = () => within(screen.getByRole("table"));
  const row = (name: string) =>
    within(table().getByRole("link", { name }).closest("tr") as HTMLElement);

  // Keeps pin state, so the list and the pinned dashboards reflect pins.
  function servePins(initial: string[]) {
    let pinnedIds = [...initial];
    const all = [releaseHealth, network];
    const withPin = (dashboard: typeof releaseHealth) => ({
      ...dashboard,
      pinned: pinnedIds.includes(dashboard.id),
    });
    server.use(
      http.get("*/api/apps/:appId/dashboards", () =>
        HttpResponse.json({
          meta: { next: false, previous: false },
          results: all.map((d) =>
            makeDashboardListItemFixture(withPin(d) as typeof releaseHealth),
          ),
        }),
      ),
      http.get("*/api/apps/:appId/dashboards/pinned", () =>
        HttpResponse.json({
          results: pinnedIds.map((id) =>
            makeDashboardListItemFixture(
              withPin(all.find((d) => d.id === id)!) as typeof releaseHealth,
            ),
          ),
        }),
      ),
    );
    const idOf = (url: URL) => url.pathname.split("/").at(-2)!;
    const pins = record("put", "/:dashboardId/pin", ({ url }) => {
      pinnedIds = [...pinnedIds, idOf(url)];
      return HttpResponse.json(withPin(all.find((d) => d.id === idOf(url))!));
    });
    const unpins = record("delete", "/:dashboardId/pin", ({ url }) => {
      pinnedIds = pinnedIds.filter((id) => id !== idOf(url));
      return HttpResponse.json(withPin(all.find((d) => d.id === idOf(url))!));
    });
    return { pins, unpins };
  }

  it("lists the dashboards linked to their pages and shows the pinned ones as cards with their first tile's data over the last six hours", async () => {
    fixClock();
    const lists = record("get", "");
    const pinned = record("get", "/pinned");
    const data = record("get", "/:dashboardId/tiles/:tileId/data");
    renderPage();
    await waitForDashboards();

    expect(lists).toHaveLength(1);
    expect(lists[0].url.pathname).toBe(dashboardsBase);
    expect(lists[0].url.searchParams.get("limit")).toBe("5");
    expect(lists[0].url.searchParams.get("offset")).toBe("0");
    expect(lists[0].url.searchParams.has("search")).toBe(false);
    expect(pinned[0].url.pathname).toBe(`${dashboardsBase}/pinned`);
    expect(row("Release health").getByText("test@example.com")).toBeTruthy();
    expect(
      table()
        .getByRole("link", { name: "Network health" })
        .getAttribute("href"),
    ).toBe(
      `/test-team/dashboards/${appId}/dashboard-002?from=dashboards_overview_list`,
    );
    expect(
      screen
        .getAllByRole("link", { name: "Release health" })
        .map((link) => link.getAttribute("href")),
    ).toContain(
      `/test-team/dashboards/${appId}/dashboard-001?from=dashboards_overview_pinned`,
    );
    expect(new URLSearchParams(window.location.search).get("a")).toBe(appId);

    await waitFor(() => expect(data.length).toBeGreaterThan(0));
    expect(data[0].url.pathname).toBe(
      `${dashboardsBase}/dashboard-001/tiles/tile-001/data`,
    );
    const params = data[0].url.searchParams;
    expect(
      Date.parse(params.get("to")!) - Date.parse(params.get("from")!),
    ).toBe(6 * 60 * 60 * 1000);
    expect(params.get("timezone")).toBeTruthy();
  });

  it("pins and unpins a dashboard and shows the new state from the refetched lists", async () => {
    const { pins, unpins } = servePins(["dashboard-001"]);
    renderPage();
    await waitForDashboards();

    await act(async () => {
      fireEvent.click(
        row("Network health").getByRole("button", { name: "Pin dashboard" }),
      );
    });
    await waitFor(() => expect(pins).toHaveLength(1));
    expect(pins[0].url.pathname).toBe(`${dashboardsBase}/dashboard-002/pin`);
    await waitFor(() =>
      expect(
        row("Network health").getByRole("button", { name: "Unpin dashboard" }),
      ).toBeTruthy(),
    );

    await act(async () => {
      fireEvent.click(
        row("Release health").getByRole("button", { name: "Unpin dashboard" }),
      );
    });
    await waitFor(() => expect(unpins).toHaveLength(1));
    expect(unpins[0].url.pathname).toBe(`${dashboardsBase}/dashboard-001/pin`);
    await waitFor(() =>
      expect(
        row("Release health").getByRole("button", { name: "Pin dashboard" }),
      ).toBeTruthy(),
    );
  });

  it("saves a new pinned order with the ids in order", async () => {
    server.use(
      http.get("*/api/apps/:appId/dashboards/pinned", () =>
        HttpResponse.json({
          results: [releaseHealth, network].map(makeDashboardListItemFixture),
        }),
      ),
    );
    const reorders = record("put", "/pinned");
    renderPage();
    await waitForDashboards();

    fireEvent.click(
      await screen.findByRole("button", { name: "Reorder pinned dashboards" }),
    );
    fireEvent.click(screen.getAllByRole("button", { name: /Move.*down/i })[0]);
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Save order" }));
    });

    await waitFor(() => expect(reorders).toHaveLength(1));
    expect(reorders[0].body).toEqual({
      dashboard_ids: ["dashboard-002", "dashboard-001"],
    });
  });

  it("creates a dashboard from the trimmed name and opens it, after showing the server's message when a create fails", async () => {
    const creates = record("post", "", () =>
      creates.length === 1
        ? serverError("Dashboard limit reached", 400)
        : undefined,
    );
    renderPage();
    await waitForDashboards();

    fireEvent.click(screen.getByRole("button", { name: "Create Dashboard" }));
    fireEvent.change(await screen.findByLabelText("Name"), {
      target: { value: " Startup time " },
    });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Create dashboard" }));
    });
    expect(
      await screen.findByText(
        "Error saving dashboard: Dashboard limit reached",
      ),
    ).toBeTruthy();
    expect(mockRouterPush).not.toHaveBeenCalled();

    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Create dashboard" }));
    });

    await waitFor(() => expect(creates).toHaveLength(2));
    expect(creates[1].url.pathname).toBe(dashboardsBase);
    expect(creates[1].body).toEqual({ name: "Startup time", description: "" });
    await waitFor(() =>
      expect(mockRouterPush).toHaveBeenCalledWith(
        `/test-team/dashboards/${appId}/dashboard-new?from=dashboards_overview_created`,
      ),
    );
    expect(
      await screen.findByText("Dashboard Startup time has been saved"),
    ).toBeTruthy();
  });

  it("shows an empty state with a create button when the app has no dashboards", async () => {
    server.use(
      http.get("*/api/apps/:appId/dashboards", () =>
        HttpResponse.json({
          meta: { next: false, previous: false },
          results: [],
        }),
      ),
    );
    renderPage();

    expect(await screen.findByText("No dashboards yet")).toBeTruthy();
    expect(screen.queryByRole("table")).toBeNull();
  });

  it("disables creating and pinning for members who cannot change dashboards", async () => {
    server.use(
      http.get("*/api/teams/:teamId/authz", () =>
        HttpResponse.json(
          makeAuthzAndMembersFixture({ can_change_dashboards: false }),
        ),
      ),
    );
    renderPage();
    await waitForDashboards();

    await waitFor(() =>
      expect(
        (
          screen.getByRole("button", {
            name: "Create Dashboard",
          }) as HTMLButtonElement
        ).disabled,
      ).toBe(true),
    );
    expect(
      (
        row("Network health").getByRole("button", {
          name: "Pin dashboard",
        }) as HTMLButtonElement
      ).disabled,
    ).toBe(true);
  });

  it("says so when the dashboards cannot be fetched", async () => {
    record("get", "", () => serverError("boom"));
    renderPage();

    expect(
      await screen.findByText(/Error fetching list of dashboards/),
    ).toBeTruthy();
    expect(screen.queryByRole("table")).toBeNull();
  });
});

// ====================================================================
// DASHBOARD DETAILS
// ====================================================================
describe("Dashboard Details (MSW integration)", () => {
  function renderPage(dashboardId = releaseHealth.id) {
    return renderWithProviders(
      <DashboardDetailsPage
        params={promiseParams({
          teamId: "test-team",
          appId,
          dashboardId,
        })}
      />,
    );
  }

  // Serves one dashboard whose tiles change as the page adds and removes them.
  function serveDashboard(initial = releaseHealth) {
    let current = { ...initial };
    server.use(
      http.get("*/api/apps/:appId/dashboards/:dashboardId", ({ params }) =>
        params.dashboardId === current.id
          ? HttpResponse.json(current)
          : undefined,
      ),
    );
    return {
      setTiles: (tiles: any[]) => {
        current = { ...current, tiles };
      },
    };
  }

  const settingsStat = makeTileResultFixture({
    columns: [{ name: "events", kind: "value" }],
    rows: [[4321]],
  });

  it("shows the dashboard, runs each tile over the selected range and shows a failed tile's message on that tile only", async () => {
    fixClock();
    const other = makeDashboardTileFixture({
      id: "tile-002",
      name: "Crashes",
      layout: { x: 6, y: 0, w: 6, h: 4 },
    });
    serveDashboard({
      ...releaseHealth,
      tiles: [releaseHealth.tiles[0], other],
    });
    const detail = record("get", "/:dashboardId");
    const data = record("get", "/:dashboardId/tiles/:tileId/data", ({ url }) =>
      url.pathname.includes("tile-002")
        ? serverError("Unknown field: foo", 400)
        : HttpResponse.json(settingsStat),
    );
    renderPage();

    expect(await screen.findByText("Release health")).toBeTruthy();
    expect(await screen.findByText("Events")).toBeTruthy();
    expect(await screen.findByText("value 4321")).toBeTruthy();
    expect(await screen.findByText("Unknown field: foo")).toBeTruthy();
    expect(screen.getByText("Created by: test@example.com")).toBeTruthy();
    expect(detail[0].url.pathname).toBe(`${dashboardsBase}/dashboard-001`);
    expect(data.map((sent) => sent.url.pathname).sort()).toEqual([
      `${dashboardsBase}/dashboard-001/tiles/tile-001/data`,
      `${dashboardsBase}/dashboard-001/tiles/tile-002/data`,
    ]);
    for (const { url } of data) {
      expect(
        Date.parse(url.searchParams.get("to")!) -
          Date.parse(url.searchParams.get("from")!),
      ).toBe(6 * 60 * 60 * 1000);
      expect(url.searchParams.has("filter_expr")).toBe(false);
    }
  });

  it("says so when the dashboard cannot be fetched", async () => {
    record("get", "/:dashboardId", () => serverError("boom"));
    renderPage();

    expect(await screen.findByText(/Error fetching dashboard/)).toBeTruthy();
  });

  it("adds a tile from a previewed spec at the next free position and shows it, after keeping the editor open with the server's message for a rejected spec", async () => {
    const empty = serveDashboard({ ...releaseHealth, tiles: [] });
    const previews = record("post", "/query");
    const creates = record("post", "/:dashboardId/tiles", () => {
      if (creates.length === 1) {
        return serverError("Unknown collection: foo", 400);
      }
      const tile = makeDashboardTileFixture({
        id: "tile-new",
        name: "Launches",
      });
      empty.setTiles([tile]);
      return HttpResponse.json(tile);
    });
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "Add Tile" }));
    const spec = {
      chart_type: "line_time",
      calculations: [
        { name: "count_events", collection: "events", op: "count" },
      ],
    };
    fireEvent.change(screen.getByLabelText("Name"), {
      target: { value: " Launches " },
    });
    fireEvent.click(
      await screen.findByRole("button", { name: "Add calculation" }),
    );
    await waitFor(() =>
      expect(
        (screen.getByRole("button", { name: "Run" }) as HTMLButtonElement)
          .disabled,
      ).toBe(false),
    );
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Run" }));
    });

    await waitFor(() => expect(previews).toHaveLength(1));
    expect(previews[0].url.pathname).toBe(`${dashboardsBase}/query`);
    expect(previews[0].url.searchParams.get("timezone")).toBeTruthy();
    expect(previews[0].body).toEqual({ spec });

    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Add tile" }));
    });
    expect(
      await screen.findByText("Error saving tile: Unknown collection: foo"),
    ).toBeTruthy();
    expect(screen.getByRole("button", { name: "Add tile" })).toBeTruthy();

    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Add tile" }));
    });

    await waitFor(() => expect(creates).toHaveLength(2));
    expect(creates[1].url.pathname).toBe(
      `${dashboardsBase}/dashboard-001/tiles`,
    );
    expect(creates[1].body).toEqual({
      name: "Launches",
      description: "",
      spec,
      layout: { x: 0, y: 0, w: 6, h: 4 },
    });
    expect(
      await screen.findByText("Tile Launches has been saved"),
    ).toBeTruthy();
    expect(await screen.findByText("Launches")).toBeTruthy();
    expect(screen.queryByText("No tiles yet")).toBeNull();
  });

  it.each([
    {
      name: "a tile",
      button: "Edit tile",
      value: "All events",
      path: "/:dashboardId/tiles/:tileId",
      sentPath: `${dashboardsBase}/dashboard-001/tiles/tile-001`,
      body: {
        name: "All events",
        description: "All events",
        spec: releaseHealth.tiles[0].spec,
      },
    },
    {
      name: "the dashboard",
      button: "Edit dashboard",
      value: "Stability",
      path: "/:dashboardId",
      sentPath: `${dashboardsBase}/dashboard-001`,
      body: { name: "Stability", description: "" },
    },
  ])(
    "renames $name through its own endpoint and keeps its other fields",
    async ({ button, value, path, sentPath, body }) => {
      const updates = record("patch", path);
      renderPage();

      fireEvent.click(await screen.findByRole("button", { name: button }));
      fireEvent.change(await screen.findByLabelText("Name"), {
        target: { value },
      });
      await act(async () => {
        fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
      });

      await waitFor(() => expect(updates).toHaveLength(1));
      expect(updates[0].url.pathname).toBe(sentPath);
      expect(updates[0].body).toEqual(body);
    },
  );

  it("removes a tile after confirmation and shows the empty dashboard", async () => {
    const dashboard = serveDashboard();
    const removes = record("delete", "/:dashboardId/tiles/:tileId", () => {
      dashboard.setTiles([]);
      return new HttpResponse(null, { status: 204 });
    });
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "Remove tile" }));
    expect(removes).toHaveLength(0);
    await act(async () => {
      fireEvent.click(
        await screen.findByRole("button", {
          name: "Remove tile",
          hidden: false,
        }),
      );
    });

    await waitFor(() => expect(removes).toHaveLength(1));
    expect(removes[0].url.pathname).toBe(
      `${dashboardsBase}/dashboard-001/tiles/tile-001`,
    );
    expect(await screen.findByText("No tiles yet")).toBeTruthy();
    expect(
      await screen.findByText("Tile Events has been removed"),
    ).toBeTruthy();
  });

  it("deletes the dashboard after confirmation and returns to the list, after staying on the page with the error when a delete fails", async () => {
    const deletes = record("delete", "/:dashboardId", () =>
      deletes.length === 1 ? serverError("boom") : undefined,
    );
    renderPage();
    const confirmDelete = async () => {
      fireEvent.click(
        await screen.findByRole("button", { name: "Delete dashboard" }),
      );
      await act(async () => {
        fireEvent.click(
          within(
            await screen.findByRole("dialog", { name: "Are you sure?" }),
          ).getByRole("button", { name: "Delete dashboard" }),
        );
      });
    };

    await confirmDelete();
    expect(
      await screen.findByText(/Error deleting dashboard: boom/),
    ).toBeTruthy();
    expect(mockRouterPush).not.toHaveBeenCalled();

    await confirmDelete();

    await waitFor(() => expect(deletes).toHaveLength(2));
    expect(deletes[1].url.pathname).toBe(`${dashboardsBase}/dashboard-001`);
    await waitFor(() =>
      expect(mockRouterPush).toHaveBeenCalledWith("/test-team/dashboards"),
    );
    expect(
      await screen.findByText("Dashboard Release health has been deleted"),
    ).toBeTruthy();
  });
});
