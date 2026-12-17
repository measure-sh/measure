import type { Dashboard, DashboardTile, TileSpec } from "@/app/api/api_calls";
import { ApiError } from "@/app/api/api_error";
import DashboardDetails from "@/app/components/dashboard/details";
import type DashboardEditor from "@/app/components/dashboard/editor";
import type TileEditor from "@/app/components/dashboard/tile_editor";
import { beforeEach, describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import type ReactGridLayout from "react-grid-layout";

type EditorProps = React.ComponentProps<typeof DashboardEditor>;
type TileEditorProps = React.ComponentProps<typeof TileEditor>;
type GridProps = React.ComponentProps<typeof ReactGridLayout>;

const trackMock = jest.fn();
const mockPush = jest.fn();
const mockToastPositive = jest.fn();
const mockToastNegative = jest.fn();
const mockTileDataQuery = jest.fn();
let mockCanChange = true;
let mockDashboardError = false;
let mockGridWidth = 1200;
let mockTileStates: Record<string, Record<string, unknown>> = {};
const mockDeleteDashboard = jest.fn();
const mockDeleteTile = jest.fn();
const mockSaveLayout = jest.fn();
let mockSaveLayoutPending = false;
let mockSearchParams = new URLSearchParams();
let mockDashboard: Dashboard | undefined;
let mockApps: { id: string; os_names: string[] }[];
let mockEditorProps: EditorProps | undefined;
let mockTileEditorProps: TileEditorProps | undefined;
let mockGridProps: GridProps | undefined;

jest.mock("next/navigation", () => ({
  useRouter: () => ({ push: mockPush, replace: jest.fn() }),
  useSearchParams: () => mockSearchParams,
}));

jest.mock("@/app/query/hooks", () => ({
  __esModule: true,
  useAppsQuery: () => ({ data: mockApps }),
  useAuthzAndMembersQuery: () => ({
    data: { can_change_dashboards: mockCanChange },
  }),
  useDashboardQuery: () => ({
    data: mockDashboard,
    isError: mockDashboardError,
  }),
  useDashboardTileDataQuery: (...args: unknown[]) => {
    mockTileDataQuery(...args);
    return mockTileStates[args[2] as string] ?? { status: "pending" };
  },
  useDeleteDashboardMutation: () => ({
    isPending: false,
    mutateAsync: mockDeleteDashboard,
  }),
  useDeleteDashboardTileMutation: () => ({
    isPending: false,
    mutateAsync: mockDeleteTile,
  }),
  useSaveDashboardLayoutMutation: () => ({
    mutate: mockSaveLayout,
    isPending: mockSaveLayoutPending,
  }),
}));

jest.mock("@/app/utils/analytics/track", () => ({
  __esModule: true,
  track: (...args: unknown[]) => trackMock(...args),
}));

jest.mock("@/app/components/toast", () => ({
  toastNegative: (...args: unknown[]) => mockToastNegative(...args),
  toastPositive: (...args: unknown[]) => mockToastPositive(...args),
}));

jest.mock("react-grid-layout/css/styles.css", () => ({}));
jest.mock("react-resizable/css/styles.css", () => ({}));
jest.mock("react-grid-layout", () => ({
  __esModule: true,
  default: (props: GridProps) => {
    mockGridProps = props;
    return <div>{props.children}</div>;
  },
  useContainerWidth: () => ({
    width: mockGridWidth,
    containerRef: { current: null },
    mounted: true,
  }),
  verticalCompactor: {},
}));

jest.mock("@/app/components/dashboard/tile_plot", () => ({
  __esModule: true,
  default: (props: { chartType: string }) => (
    <div data-testid="plot" data-chart-type={props.chartType} />
  ),
}));

jest.mock("@/app/components/date_range_select", () => ({
  ...jest.requireActual("@/app/components/date_range_select"),
  __esModule: true,
  default: (props: {
    selection: { dateRange: string };
    onChange: (selection: unknown) => void;
  }) => (
    <button
      aria-label="Change range"
      onClick={() =>
        props.onChange({
          dateRange: "Last Week",
          startDate: "week-start",
          endDate: "week-end",
        })
      }
    >
      {props.selection.dateRange}
    </button>
  ),
}));

jest.mock("@/app/components/dashboard/tile_controls", () => ({
  ...jest.requireActual("@/app/components/dashboard/tile_controls"),
  __esModule: true,
  default: (props: {
    values: Record<string, unknown>;
    onChange: (field: string, condition: unknown) => void;
  }) => (
    <>
      <span data-testid="controls">{Object.keys(props.values).join(",")}</span>
      <button
        aria-label="Pick os"
        onClick={() =>
          props.onChange("os", {
            key_name: "os",
            operator: "in",
            values: [{ text: "android" }],
          })
        }
      />
    </>
  ),
}));

jest.mock("@/app/components/dashboard/editor", () => ({
  __esModule: true,
  default: (props: EditorProps) => {
    mockEditorProps = props;
    return null;
  },
}));

jest.mock("@/app/components/dashboard/tile_editor", () => ({
  __esModule: true,
  default: (props: TileEditorProps) => {
    mockTileEditorProps = props;
    return null;
  },
}));

const pieSpec: TileSpec = { chart_type: "pie_categorical", calculations: [] };

const tile: DashboardTile = {
  id: "tile-1",
  dashboard_id: "dashboard-1",
  name: "Crashes by version",
  description: "",
  spec: pieSpec,
  layout: { x: 0, y: 0, w: 6, h: 4 },
  updated_at: "2026-10-06T12:00:00Z",
};

const dashboard: Dashboard = {
  id: "dashboard-1",
  app_id: "app-1",
  name: "Stability",
  description: "",
  pinned: false,
  created_by: "user-1",
  created_by_email: "ana@example.com",
  created_at: "2026-09-01T00:00:00Z",
  updated_at: "2026-10-06T12:00:00Z",
  tiles: [tile],
};

const props = {
  team_id: "team-1",
  app_id: "app-1",
  app_platform: "android",
  feature_area: "dashboards",
  entry_point: "dashboards_overview_pinned",
};

const details = () => (
  <DashboardDetails teamId="team-1" appId="app-1" dashboardId="dashboard-1" />
);

const renderDetails = () => render(details());

const confirm = async (label: string) => {
  fireEvent.click(screen.getByLabelText(label));
  await act(async () => {
    fireEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", { name: label }),
    );
  });
};

const tile2: DashboardTile = {
  ...tile,
  id: "tile-2",
  name: "Launches",
  layout: { x: 6, y: 0, w: 6, h: 4 },
};

const withControls = (base: DashboardTile): DashboardTile => ({
  ...base,
  spec: { ...pieSpec, controls: ["os"] },
});

const withTiles = (...tiles: DashboardTile[]) => {
  mockDashboard = { ...dashboard, tiles };
};

const button = (name: string) => screen.getByRole("button", { name });

const click = async (element: HTMLElement) => {
  await act(async () => {
    fireEvent.click(element);
  });
};

const lastQuery = (tileId: string) => {
  const call = mockTileDataQuery.mock.calls.findLast(
    (args) => args[2] === tileId,
  )!;
  return { range: call[4].dateRange as string, filterExpr: call[5] as string };
};

const rangeOf = (tileId: string) => lastQuery(tileId).range;

const gridStop = (
  handler: "onDragStop" | "onResizeStop",
  layout: { i: string; x: number; y: number; w: number; h: number }[],
) =>
  act(() =>
    mockGridProps![handler]!(
      layout,
      null,
      null,
      null,
      new MouseEvent("mouseup"),
      null,
    ),
  );

const dragTo = (layout: Parameters<typeof gridStop>[1]) =>
  gridStop("onDragStop", layout);

beforeEach(() => {
  jest.clearAllMocks();
  mockCanChange = true;
  mockDashboardError = false;
  mockGridWidth = 1200;
  mockSaveLayoutPending = false;
  mockTileStates = {};
  mockGridProps = undefined;
  mockSearchParams = new URLSearchParams("from=dashboards_overview_pinned");
  mockDashboard = dashboard;
  mockApps = [{ id: "app-1", os_names: ["android"] }];
  mockDeleteDashboard.mockResolvedValue(undefined);
  mockDeleteTile.mockResolvedValue(undefined);
});

describe("DashboardDetails analytics", () => {
  it("tracks the dashboard view once with the URL entry point", () => {
    const { rerender } = renderDetails();
    mockDashboard = { ...dashboard, name: "Stability v2" };
    mockApps = [{ id: "app-1", os_names: ["android"] }];
    rerender(details());

    expect(trackMock.mock.calls).toEqual([["dashboard_investigated", props]]);
  });

  it("uses the direct entry point when the URL has no from parameter", () => {
    mockSearchParams = new URLSearchParams();
    renderDetails();

    expect(trackMock).toHaveBeenCalledWith("dashboard_investigated", {
      ...props,
      entry_point: "direct",
    });
  });

  it("does not track the dashboard view until the app has loaded", () => {
    mockApps = [];
    renderDetails();

    expect(trackMock).not.toHaveBeenCalled();
  });

  it("tracks a saved dashboard edit", () => {
    renderDetails();

    act(() => mockEditorProps!.onSaved!(dashboard));

    expect(trackMock).toHaveBeenLastCalledWith("dashboard_edited", props);
  });

  it("tracks added, edited, and previewed tiles with their chart type", () => {
    renderDetails();

    act(() => mockTileEditorProps!.onSaved(pieSpec));
    fireEvent.click(screen.getByLabelText("Edit tile"));
    act(() => mockTileEditorProps!.onSaved(pieSpec));
    act(() => mockTileEditorProps!.onPreview(pieSpec));

    const tileProps = { ...props, chart_type: "pie_categorical" };
    expect(trackMock.mock.calls.slice(1)).toEqual([
      ["dashboard_tile_added", tileProps],
      ["dashboard_tile_edited", tileProps],
      ["dashboard_tile_previewed", tileProps],
    ]);
  });
});

describe("DashboardDetails states", () => {
  it("shows no header, tiles or actions and tracks nothing while the dashboard loads", () => {
    mockDashboard = undefined;
    renderDetails();

    expect(screen.queryByLabelText("Edit dashboard")).not.toBeInTheDocument();
    expect(screen.queryByText("Stability")).not.toBeInTheDocument();
    expect(screen.queryByTestId("plot")).not.toBeInTheDocument();
    expect(trackMock).not.toHaveBeenCalled();
  });

  it("tells the user to refresh when the dashboard fails to load", () => {
    mockDashboardError = true;
    renderDetails();

    expect(
      screen.getByText(
        "Error fetching dashboard, please refresh page to try again",
      ),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText("Edit dashboard")).not.toBeInTheDocument();
  });

  it.each([
    ["an email address", "ana@example.com", "Created by: ana@example.com"],
    ["Deleted user", null, "Created by: Deleted user"],
  ])("shows the name, description and creator as %s", (_, email, text) => {
    mockDashboard = {
      ...dashboard,
      description: "Crash charts",
      created_by_email: email,
    };
    renderDetails();

    expect(screen.getByText("Stability")).toBeInTheDocument();
    expect(screen.getByText("Crash charts")).toBeInTheDocument();
    expect(screen.getByText(text)).toBeInTheDocument();
    expect(screen.getByText(/^Updated: /)).toBeInTheDocument();
  });

  it("shows an empty state with an add tile button for a dashboard without tiles", async () => {
    withTiles();
    renderDetails();

    expect(screen.getByText("No tiles yet")).toBeInTheDocument();
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();
    await click(button("Add Tile"));

    expect(mockTileEditorProps!.open).toBe(true);
    expect(mockTileEditorProps!.target).toEqual({
      layout: { x: 0, y: 0, w: 6, h: 4 },
    });
  });

  it("shows the sync switch only for more than one tile", () => {
    const { unmount } = renderDetails();
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();
    unmount();

    withTiles(tile, tile2);
    renderDetails();
    expect(screen.getByRole("switch")).toBeChecked();
  });
});

describe("DashboardDetails permission", () => {
  it.each([true, false])(
    "enables the dashboard and tile actions, the add tile placeholder, and the movable grid only with can_change_dashboards=%s",
    (canChange) => {
      mockCanChange = canChange;
      renderDetails();

      for (const name of [
        "Edit dashboard",
        "Delete dashboard",
        "Edit tile",
        "Remove tile",
      ]) {
        expect(button(name).hasAttribute("disabled")).toBe(!canChange);
      }
      expect(screen.queryByRole("button", { name: "Add Tile" }) !== null).toBe(
        canChange,
      );
      expect(mockGridProps!.dragConfig!.enabled).toBe(canChange);
      expect(mockGridProps!.resizeConfig!.enabled).toBe(canChange);
    },
  );

  it("disables adding the first tile without dashboard change permission", () => {
    mockCanChange = false;
    withTiles();
    renderDetails();

    expect(button("Add Tile")).toBeDisabled();
  });

  it("hides the add tile placeholder at the tile limit", () => {
    withTiles(
      ...Array.from({ length: 10 }, (_, i) => ({ ...tile, id: `tile-${i}` })),
    );
    renderDetails();

    expect(
      screen.queryByRole("button", { name: "Add Tile" }),
    ).not.toBeInTheDocument();
  });
});

describe("DashboardDetails dashboard actions", () => {
  it("opens the editor with the dashboard", async () => {
    renderDetails();
    expect(mockEditorProps!.open).toBe(false);

    await click(button("Edit dashboard"));

    expect(mockEditorProps!.open).toBe(true);
    expect(mockEditorProps!.dashboard).toBe(dashboard);
    expect(mockEditorProps!.appId).toBe("app-1");
  });

  it("deletes the dashboard after confirmation, tracks it and returns to the list", async () => {
    renderDetails();

    await confirm("Delete dashboard");

    expect(mockDeleteDashboard).toHaveBeenCalledWith({
      appId: "app-1",
      dashboardId: "dashboard-1",
    });
    expect(mockToastPositive).toHaveBeenCalledWith(
      "Dashboard Stability has been deleted",
    );
    expect(trackMock).toHaveBeenLastCalledWith("dashboard_deleted", props);
    expect(mockPush).toHaveBeenCalledWith("/team-1/dashboards");
  });

  it("stays on the page and shows the error when deleting fails", async () => {
    mockDeleteDashboard.mockRejectedValueOnce(new Error("boom"));
    renderDetails();

    await confirm("Delete dashboard");

    expect(mockToastNegative).toHaveBeenCalledWith(
      "Error deleting dashboard: boom",
    );
    expect(mockPush).not.toHaveBeenCalled();
    expect(trackMock).not.toHaveBeenCalledWith(
      "dashboard_deleted",
      expect.anything(),
    );
  });

  it("does not delete when the confirmation is cancelled", async () => {
    renderDetails();

    fireEvent.click(screen.getByLabelText("Delete dashboard"));
    await click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Cancel",
      }),
    );

    expect(mockDeleteDashboard).not.toHaveBeenCalled();
  });
});

describe("DashboardDetails tiles", () => {
  it("shows each tile's name and description, and its plot, error or loading state", () => {
    withTiles({ ...tile, description: "By app version" }, tile2, {
      ...tile,
      id: "tile-3",
      name: "Hangs",
    });
    mockTileStates = {
      "tile-1": {
        status: "error",
        error: new ApiError(400, "Pick a valid field"),
      },
      "tile-2": { status: "success", data: {} },
    };
    renderDetails();

    expect(screen.getByText("Crashes by version")).toBeInTheDocument();
    expect(screen.getByText("By app version")).toBeInTheDocument();
    expect(screen.getByText("Launches")).toBeInTheDocument();
    expect(screen.getByText("Hangs")).toBeInTheDocument();
    expect(screen.getAllByText("Query failed")).toHaveLength(1);
    expect(screen.getByText("Pick a valid field")).toBeInTheDocument();
    expect(screen.getByTestId("plot")).toHaveAttribute(
      "data-chart-type",
      "pie_categorical",
    );
  });

  it("opens the tile editor on the tile and closes it", async () => {
    renderDetails();

    await click(button("Edit tile"));
    expect(mockTileEditorProps).toMatchObject({
      open: true,
      appId: "app-1",
      dashboardId: "dashboard-1",
      target: tile,
    });

    act(() => mockTileEditorProps!.onOpenChange(false));
    expect(mockTileEditorProps!.open).toBe(false);
  });

  it.each([
    [
      "beside the last tile when there is room",
      [tile],
      { x: 6, y: 0, w: 6, h: 4 },
    ],
    ["below when the row is full", [tile, tile2], { x: 0, y: 4, w: 6, h: 4 }],
    [
      "below when the room is narrower than a tile",
      [{ ...tile, layout: { x: 0, y: 0, w: 9, h: 3 } }],
      { x: 0, y: 3, w: 6, h: 4 },
    ],
    [
      "below when a tile to the right is in the way",
      [
        { ...tile, layout: { x: 0, y: 0, w: 4, h: 4 } },
        { ...tile2, layout: { x: 6, y: 0, w: 6, h: 4 } },
      ],
      { x: 0, y: 4, w: 6, h: 4 },
    ],
  ])("puts a new tile %s", async (_, tiles, layout) => {
    withTiles(...(tiles as DashboardTile[]));
    renderDetails();

    await click(button("Add Tile"));

    expect(mockTileEditorProps!.target).toEqual({ layout });
  });

  it("removes a tile after confirmation and tracks it with its chart type", async () => {
    renderDetails();

    await confirm("Remove tile");

    expect(mockDeleteTile).toHaveBeenCalledWith({
      appId: "app-1",
      dashboardId: "dashboard-1",
      tileId: "tile-1",
    });
    expect(mockToastPositive).toHaveBeenCalledWith(
      "Tile Crashes by version has been removed",
    );
    expect(trackMock).toHaveBeenLastCalledWith("dashboard_tile_removed", {
      ...props,
      chart_type: "pie_categorical",
    });
  });

  it("shows the error and keeps the tile when removing fails", async () => {
    mockDeleteTile.mockRejectedValueOnce(new Error("boom"));
    renderDetails();

    await confirm("Remove tile");

    expect(mockToastNegative).toHaveBeenCalledWith("Error removing tile: boom");
    expect(trackMock).not.toHaveBeenCalledWith(
      "dashboard_tile_removed",
      expect.anything(),
    );
  });
});

describe("DashboardDetails layout", () => {
  const moved = [
    { i: "tile-1", x: 6, y: 0, w: 6, h: 4 },
    { i: "add-tile", x: 0, y: 4, w: 6, h: 4 },
  ];

  it("saves and tracks a moved or resized layout without the add tile placeholder", () => {
    mockSaveLayout.mockImplementation((_, options) => options.onSuccess());
    renderDetails();

    dragTo(moved);
    gridStop("onResizeStop", [{ i: "tile-1", x: 0, y: 0, w: 8, h: 5 }]);

    expect(mockSaveLayout.mock.calls.map(([variables]) => variables)).toEqual([
      {
        appId: "app-1",
        dashboardId: "dashboard-1",
        tiles: [{ id: "tile-1", x: 6, y: 0, w: 6, h: 4 }],
      },
      {
        appId: "app-1",
        dashboardId: "dashboard-1",
        tiles: [{ id: "tile-1", x: 0, y: 0, w: 8, h: 5 }],
      },
    ]);
    expect(trackMock).toHaveBeenLastCalledWith(
      "dashboard_layout_changed",
      props,
    );
  });

  it("disables dragging and resizing while a layout save is pending", () => {
    mockSaveLayoutPending = true;
    renderDetails();

    expect(mockGridProps!.dragConfig!.enabled).toBe(false);
    expect(mockGridProps!.resizeConfig!.enabled).toBe(false);
  });

  it("does not save when no tile moved", () => {
    renderDetails();

    dragTo([
      { i: "tile-1", x: 0, y: 0, w: 6, h: 4 },
      { i: "add-tile", x: 6, y: 0, w: 6, h: 4 },
    ]);

    expect(mockSaveLayout).not.toHaveBeenCalled();
  });

  it("shows the error when saving the layout fails", () => {
    mockSaveLayout.mockImplementation((_, options) =>
      options.onError(new Error("conflict")),
    );
    renderDetails();

    dragTo(moved);

    expect(mockToastNegative).toHaveBeenCalledWith("conflict");
    expect(trackMock).not.toHaveBeenCalledWith(
      "dashboard_layout_changed",
      expect.anything(),
    );
  });

  it("stacks the tiles by position on a narrow screen without a movable grid", () => {
    mockGridWidth = 500;
    withTiles(tile2, tile);
    renderDetails();

    expect(mockGridProps).toBeUndefined();
    expect(
      screen
        .getAllByText(/^(Crashes by version|Launches)$/)
        .map((el) => el.textContent),
    ).toEqual(["Crashes by version", "Launches"]);
    expect(
      screen.getByRole("button", { name: "Add Tile" }),
    ).toBeInTheDocument();
  });
});

describe("DashboardDetails date range and controls", () => {
  const changeRange = (index: number) =>
    click(screen.getAllByRole("button", { name: "Change range" })[index]);
  const pickOs = (index: number) =>
    click(screen.getAllByRole("button", { name: "Pick os" })[index]);
  const sync = () => screen.getByRole("switch");
  const filterOf = (tileId: string) => lastQuery(tileId).filterExpr;

  beforeEach(() => withTiles(withControls(tile), withControls(tile2)));

  it("starts every tile on the last 6 hours and changes the range of every tile while synced", async () => {
    renderDetails();
    expect(rangeOf("tile-1")).toBe("Last 6 Hours");
    expect(rangeOf("tile-2")).toBe("Last 6 Hours");

    await changeRange(0);

    expect(rangeOf("tile-1")).toBe("Last Week");
    expect(rangeOf("tile-2")).toBe("Last Week");
  });

  it("changes only one tile while not synced, and syncs again to the range of the first tile", async () => {
    renderDetails();
    await click(sync());
    await changeRange(1);
    expect(rangeOf("tile-1")).toBe("Last 6 Hours");
    expect(rangeOf("tile-2")).toBe("Last Week");

    await click(sync());

    expect(rangeOf("tile-1")).toBe("Last 6 Hours");
    expect(rangeOf("tile-2")).toBe("Last 6 Hours");
  });

  it("filters every tile with a shared control while synced, and keeps the filters when syncing is turned off", async () => {
    renderDetails();
    await pickOs(0);
    expect(filterOf("tile-1")).toContain("android");
    expect(filterOf("tile-2")).toBe(filterOf("tile-1"));

    await click(sync());

    expect(filterOf("tile-1")).toContain("android");
    expect(filterOf("tile-2")).toContain("android");
  });

  it.each([
    ["the first tile's picked value", 0, "android"],
    ["the first tile's empty value", 1, null],
  ])(
    "filters only the picked tile while not synced, and when sync is restored, each control takes %s",
    async (_, index, want) => {
      const tileIds = ["tile-1", "tile-2"];
      renderDetails();
      await click(sync());
      await pickOs(index);
      expect(filterOf(tileIds[index])).toContain("android");
      expect(filterOf(tileIds[1 - index])).toBeNull();

      await click(sync());

      for (const tileId of tileIds) {
        expect(filterOf(tileId)).toEqual(
          want === null ? null : expect.stringContaining(want),
        );
      }
    },
  );

  it("ignores removed controls on unsynced tiles", async () => {
    const { rerender } = renderDetails();
    await click(sync());
    await pickOs(0);

    withTiles(tile, withControls(tile2));
    rerender(details());

    expect(filterOf("tile-1")).toBeNull();
  });

  it("gives a tile without the control no filter while synced", async () => {
    withTiles(withControls(tile), tile2);
    renderDetails();

    await pickOs(0);

    expect(filterOf("tile-1")).toContain("android");
    expect(filterOf("tile-2")).toBeNull();
  });
});
