import type { DashboardListItem } from "@/app/api/api_calls";
import { ApiError } from "@/app/api/api_error";
import DashboardsOverview from "@/app/components/dashboard/overview";
import type DashboardEditor from "@/app/components/dashboard/editor";
import { afterEach, beforeEach, describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import { act, fireEvent, render, screen, within } from "@testing-library/react";

type EditorProps = React.ComponentProps<typeof DashboardEditor>;

const mockPush = jest.fn();
const mockSetPinnedMutateAsync = jest.fn();
const trackMock = jest.fn();
const mockToastNegative = jest.fn();
const mockNextPage = jest.fn();
const mockPrevPage = jest.fn();
const mockSetPageUrlKey = jest.fn();
const mockReorderMutateAsync = jest.fn();
const mockDashboardsQuery = jest.fn();
const mockPinnedQuery = jest.fn();
let mockEditorProps: EditorProps | undefined;
let mockSearchParams = new URLSearchParams();
let mockFilterStatus: { kind: string; message?: string };
let mockPaginationOffset = 0;
let mockFilterApp = { id: "app-2", os_names: ["ios"] };
let mockCanChange = true;
let mockDashboardsState: Record<string, unknown>;
let mockPinnedState: Record<string, unknown>;
let mockSetPinnedState: Record<string, unknown>;

jest.mock("next/navigation", () => ({
  useRouter: () => ({ push: mockPush, replace: jest.fn() }),
  useSearchParams: () => mockSearchParams,
}));

jest.mock("@/app/components/filter_bar/filter_bar", () => ({
  __esModule: true,
  default: () => <div />,
}));

jest.mock("@/app/components/filter_bar/use_filter_page", () => ({
  __esModule: true,
  useFilterPage: () => ({
    value: { app: mockFilterApp },
    apps: [
      { id: "app-1", os_names: ["android"] },
      { id: "app-2", os_names: ["ios"] },
    ],
    keys: [],
    keyGroups: [],
    keysUnavailable: false,
    status: mockFilterStatus,
    paginationOffset: mockPaginationOffset,
    onChange: jest.fn(),
    nextPage: mockNextPage,
    prevPage: mockPrevPage,
    setPageUrlKey: mockSetPageUrlKey,
  }),
}));

const makeDashboard = (
  overrides: Partial<DashboardListItem>,
): DashboardListItem => ({
  id: "dashboard-id",
  app_id: "app-1",
  name: "Dashboard",
  description: "",
  pinned: false,
  created_by: "user-1",
  created_by_email: "ana@example.com",
  created_at: "2026-09-01T00:00:00Z",
  updated_at: "2026-10-06T12:00:00Z",
  preview_tile: null,
  ...overrides,
});

// Dashboards belong to app-1, but the filter bar has app-2 selected. Events
// should use the platform for the dashboard's app.
const crashes = makeDashboard({
  id: "d-crashes",
  name: "Crashes",
  pinned: true,
});
const launches = makeDashboard({ id: "d-launches", name: "Launches" });

jest.mock("@/app/query/hooks", () => ({
  __esModule: true,
  DASHBOARDS_LIMIT: 5,
  paginationOffsetUrlKey: "po",
  useAuthzAndMembersQuery: () => ({
    data: { can_change_dashboards: mockCanChange },
  }),
  useDashboardsQuery: (...args: unknown[]) => {
    mockDashboardsQuery(...args);
    return mockDashboardsState;
  },
  usePinnedDashboardsQuery: (...args: unknown[]) => {
    mockPinnedQuery(...args);
    return mockPinnedState;
  },
  useSetDashboardPinnedMutation: () => ({
    ...mockSetPinnedState,
    mutateAsync: mockSetPinnedMutateAsync,
  }),
  useReorderPinnedDashboardsMutation: () => ({
    mutateAsync: mockReorderMutateAsync,
  }),
  useDashboardTileDataQuery: () => ({ status: "pending" }),
}));

jest.mock("@/app/utils/analytics/track", () => ({
  __esModule: true,
  track: (...args: unknown[]) => trackMock(...args),
}));

jest.mock("@/app/components/toast", () => ({
  toastNegative: (...args: unknown[]) => mockToastNegative(...args),
}));

jest.mock("@/app/components/dashboard/tile_plot", () => ({
  __esModule: true,
  default: () => null,
}));

jest.mock("@/app/components/dashboard/editor", () => ({
  __esModule: true,
  default: (props: EditorProps) => {
    mockEditorProps = props;
    return null;
  },
}));

const props = {
  team_id: "team-1",
  app_id: "app-1",
  app_platform: "android",
  feature_area: "dashboards",
  entry_point: "direct",
};

const row = (name: string) =>
  screen
    .getAllByRole("link", { name })
    .map((link) => link.closest("tr"))
    .find((tr) => tr !== null) as HTMLElement;

beforeEach(() => {
  jest.clearAllMocks();
  mockSetPinnedMutateAsync.mockResolvedValue(undefined);
  mockReorderMutateAsync.mockResolvedValue(undefined);
  mockSearchParams = new URLSearchParams();
  mockFilterStatus = { kind: "ready" };
  mockPaginationOffset = 0;
  mockFilterApp = { id: "app-2", os_names: ["ios"] };
  mockCanChange = true;
  mockDashboardsState = {
    data: { results: [crashes, launches], meta: {} },
    isPending: false,
    isFetching: false,
    isError: false,
  };
  mockPinnedState = {
    data: { results: [crashes] },
    isPending: false,
    isFetching: false,
    isError: false,
  };
  mockSetPinnedState = { isPending: false, variables: undefined };
});

describe("DashboardsOverview analytics", () => {
  it("includes whether each dashboard link came from the pinned cards or the list", () => {
    render(<DashboardsOverview teamId="team-1" />);

    expect(
      screen
        .getAllByRole("link", { name: "Crashes" })
        .map((link) => link.getAttribute("href")),
    ).toEqual([
      "/team-1/dashboards/app-1/d-crashes?from=dashboards_overview_pinned",
      "/team-1/dashboards/app-1/d-crashes?from=dashboards_overview_list",
    ]);
  });

  it("tracks pinning and unpinning dashboards", async () => {
    render(<DashboardsOverview teamId="team-1" />);

    await act(async () => {
      fireEvent.click(
        within(row("Launches")).getByRole("button", { name: "Pin dashboard" }),
      );
    });
    await act(async () => {
      fireEvent.click(
        within(row("Crashes")).getByRole("button", {
          name: "Unpin dashboard",
        }),
      );
    });

    expect(trackMock.mock.calls).toEqual([
      ["dashboard_pinned", props],
      ["dashboard_unpinned", props],
    ]);
  });

  it("tracks a new dashboard and opens its link", () => {
    render(<DashboardsOverview teamId="team-1" />);

    act(() =>
      mockEditorProps!.onSaved!({
        ...makeDashboard({ id: "d-new" }),
        tiles: [],
      }),
    );

    expect(trackMock).toHaveBeenCalledWith("dashboard_created", props);
    expect(mockPush).toHaveBeenCalledWith(
      "/team-1/dashboards/app-1/d-new?from=dashboards_overview_created",
    );
  });
});

const pinnedLaunches = { ...launches, pinned: true };

const click = async (element: HTMLElement) => {
  await act(async () => {
    fireEvent.click(element);
  });
};

const button = (name: string) => screen.getByRole("button", { name });

describe("DashboardsOverview states", () => {
  it("shows a skeleton and no create button while the filters load", () => {
    mockFilterStatus = { kind: "loading" };
    render(<DashboardsOverview teamId="team-1" />);

    expect(screen.queryByText("Pinned Dashboards")).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Create Dashboard/ }),
    ).not.toBeInTheDocument();
    expect(mockDashboardsQuery).toHaveBeenCalledWith(undefined, "", 0);
  });

  it("shows the filter error", () => {
    mockFilterStatus = { kind: "error", message: "Error fetching apps" };
    render(<DashboardsOverview teamId="team-1" />);

    expect(screen.getByText("Error fetching apps")).toBeInTheDocument();
    expect(screen.queryByText("All Dashboards")).not.toBeInTheDocument();
  });

  it("queries the selected app with the search and page offset", () => {
    mockSearchParams = new URLSearchParams("q=cra");
    mockPaginationOffset = 5;
    render(<DashboardsOverview teamId="team-1" />);

    expect(mockDashboardsQuery).toHaveBeenCalledWith("app-2", "cra", 5);
    expect(mockPinnedQuery).toHaveBeenCalledWith("app-2");
  });

  it("lists dashboards with their creator, or Deleted user", () => {
    mockDashboardsState = {
      ...mockDashboardsState,
      data: {
        results: [launches, { ...crashes, created_by_email: null }],
        meta: {},
      },
    };
    render(<DashboardsOverview teamId="team-1" />);

    expect(within(row("Launches")).getByText("ana@example.com")).toBeVisible();
    expect(within(row("Crashes")).getByText("Deleted user")).toBeVisible();
  });

  it("shows a skeleton while the dashboards load", () => {
    mockDashboardsState = { isPending: true, isFetching: true, isError: false };
    render(<DashboardsOverview teamId="team-1" />);

    expect(screen.queryByRole("table")).not.toBeInTheDocument();
    expect(screen.queryByText(/Error fetching/)).not.toBeInTheDocument();
  });

  it("tells the user how to recover when the dashboards fail to load", () => {
    mockDashboardsState = {
      isPending: false,
      isFetching: false,
      isError: true,
    };
    render(<DashboardsOverview teamId="team-1" />);

    expect(
      screen.getByText(
        /Error fetching list of dashboards, please change filters/,
      ),
    ).toBeInTheDocument();
  });

  it("shows the empty state with a working create button when the app has no dashboards", async () => {
    mockDashboardsState = {
      ...mockDashboardsState,
      data: { results: [], meta: {} },
    };
    render(<DashboardsOverview teamId="team-1" />);

    expect(screen.getByText("No dashboards yet")).toBeInTheDocument();
    expect(screen.queryByText("Pinned Dashboards")).not.toBeInTheDocument();
    const [, emptyStateCreate] = screen.getAllByRole("button", {
      name: /Create Dashboard/,
    });
    await click(emptyStateCreate);

    expect(mockEditorProps!.open).toBe(true);
    expect(mockEditorProps!.appId).toBe("app-2");
    expect(mockEditorProps!.dashboard).toBeNull();
  });

  it("shows a no match message instead of the empty state when a search finds nothing", () => {
    mockSearchParams = new URLSearchParams("q=zzz");
    mockDashboardsState = {
      ...mockDashboardsState,
      data: { results: [], meta: {} },
    };
    render(<DashboardsOverview teamId="team-1" />);

    expect(
      screen.getByText("No dashboards match your search"),
    ).toBeInTheDocument();
    expect(screen.queryByText("No dashboards yet")).not.toBeInTheDocument();
    expect(screen.getByText("All Dashboards")).toBeInTheDocument();
  });

  it("opens the create editor from the header button", async () => {
    render(<DashboardsOverview teamId="team-1" />);
    expect(mockEditorProps!.open).toBe(false);

    await click(button("Create Dashboard"));

    expect(mockEditorProps!.open).toBe(true);
  });
});

describe("DashboardsOverview list row keyboard interaction", () => {
  it("opens a dashboard row on Enter and Space, and ignores other keys and key presses on the pin button", () => {
    render(<DashboardsOverview teamId="team-1" />);

    fireEvent.keyDown(row("Launches"), { key: "a" });
    fireEvent.keyDown(
      within(row("Launches")).getByRole("button", { name: "Pin dashboard" }),
      { key: "Enter" },
    );
    expect(mockPush).not.toHaveBeenCalled();

    fireEvent.keyDown(row("Launches"), { key: "Enter" });
    fireEvent.keyDown(row("Launches"), { key: " " });

    const href =
      "/team-1/dashboards/app-1/d-launches?from=dashboards_overview_list";
    expect(mockPush.mock.calls).toEqual([[href], [href]]);
  });
});

describe("DashboardsOverview permission", () => {
  it("disables creating, pinning and reordering without dashboard change permission", () => {
    mockCanChange = false;
    mockPinnedState = {
      ...mockPinnedState,
      data: { results: [crashes, pinnedLaunches] },
    };
    render(<DashboardsOverview teamId="team-1" />);

    expect(button("Create Dashboard")).toBeDisabled();
    expect(button("Reorder pinned dashboards")).toBeDisabled();
    for (const pin of screen.getAllByRole("button", {
      name: /^(Un)?[Pp]in dashboard$/,
    })) {
      expect(pin).toBeDisabled();
    }
  });

  it("disables the create button in the empty state", () => {
    mockCanChange = false;
    mockDashboardsState = {
      ...mockDashboardsState,
      data: { results: [], meta: {} },
    };
    render(<DashboardsOverview teamId="team-1" />);

    for (const create of screen.getAllByRole("button", {
      name: /Create Dashboard/,
    })) {
      expect(create).toBeDisabled();
    }
  });
});

describe("DashboardsOverview pinning", () => {
  it("disables the pin button of the dashboard being saved", () => {
    mockSetPinnedState = {
      isPending: true,
      variables: { dashboardId: "d-launches" },
    };
    render(<DashboardsOverview teamId="team-1" />);

    expect(
      within(row("Launches")).getByRole("button", { name: "Pin dashboard" }),
    ).toBeDisabled();
    expect(
      within(row("Crashes")).getByRole("button", { name: "Unpin dashboard" }),
    ).toBeEnabled();
  });

  it.each([
    ["Launches", "d-launches", "Pin dashboard", true, "pinning"],
    ["Crashes", "d-crashes", "Unpin dashboard", false, "unpinning"],
  ])(
    "pins %s through the list, and reports a failure without tracking it",
    async (name, dashboardId, label, pinned, verb) => {
      mockSetPinnedMutateAsync.mockRejectedValueOnce(new Error("boom"));
      render(<DashboardsOverview teamId="team-1" />);

      await click(within(row(name)).getByRole("button", { name: label }));

      expect(mockSetPinnedMutateAsync).toHaveBeenCalledWith({
        appId: "app-1",
        dashboardId,
        pinned,
      });
      expect(mockToastNegative).toHaveBeenCalledWith(
        `Error ${verb} dashboard: boom`,
      );
      expect(trackMock).not.toHaveBeenCalled();
    },
  );

  it("shows a hint when no dashboard is pinned", () => {
    mockPinnedState = { ...mockPinnedState, data: { results: [] } };
    render(<DashboardsOverview teamId="team-1" />);

    expect(
      screen.getByText("Pin a dashboard to see it here"),
    ).toBeInTheDocument();
  });

  it("shows an error when the pinned dashboards fail to load", () => {
    mockPinnedState = { isPending: false, isFetching: false, isError: true };
    render(<DashboardsOverview teamId="team-1" />);

    expect(
      screen.getByText(/Error fetching pinned dashboards, please refresh page/),
    ).toBeInTheDocument();
  });

  it("shows a skeleton while the pinned dashboards load", () => {
    mockPinnedState = { isPending: true, isFetching: true, isError: false };
    render(<DashboardsOverview teamId="team-1" />);

    expect(screen.getByText("Pinned Dashboards")).toBeInTheDocument();
    expect(
      screen.queryByText("Pin a dashboard to see it here"),
    ).not.toBeInTheDocument();
  });
});

describe("DashboardsOverview reordering pinned dashboards", () => {
  const renderReorder = async () => {
    mockPinnedState = {
      ...mockPinnedState,
      data: { results: [crashes, pinnedLaunches] },
    };
    const result = render(<DashboardsOverview teamId="team-1" />);
    await click(button("Reorder pinned dashboards"));
    return result;
  };

  it("offers reordering only with more than one pinned dashboard", () => {
    render(<DashboardsOverview teamId="team-1" />);

    expect(
      screen.queryByRole("button", { name: "Reorder pinned dashboards" }),
    ).not.toBeInTheDocument();
  });

  it("disables reordering while the pinned dashboards refetch", () => {
    mockPinnedState = {
      ...mockPinnedState,
      data: { results: [crashes, pinnedLaunches] },
      isFetching: true,
    };
    render(<DashboardsOverview teamId="team-1" />);

    expect(button("Reorder pinned dashboards")).toBeDisabled();
  });

  it("disables pinning in the list and hides the card links while reordering, and saves the moved order for the selected app", async () => {
    await renderReorder();
    expect(
      within(row("Crashes")).getByRole("button", { name: "Unpin dashboard" }),
    ).toBeDisabled();
    expect(screen.getAllByRole("link", { name: "Crashes" })).toHaveLength(1);

    await click(button("Move Crashes down"));
    await click(button("Save order"));

    expect(mockReorderMutateAsync).toHaveBeenCalledWith({
      appId: "app-2",
      dashboards: [pinnedLaunches, crashes],
    });
    expect(button("Reorder pinned dashboards")).toBeInTheDocument();
  });

  it("does not save an unchanged order, and drops the new order on cancel", async () => {
    await renderReorder();

    await click(button("Save order"));
    expect(button("Reorder pinned dashboards")).toBeInTheDocument();

    await click(button("Reorder pinned dashboards"));
    await click(button("Move Crashes down"));
    await click(button("Cancel reorder"));

    expect(mockReorderMutateAsync).not.toHaveBeenCalled();
    expect(button("Reorder pinned dashboards")).toBeInTheDocument();
  });

  it("drops the new order when another app is selected", async () => {
    const { rerender } = await renderReorder();
    expect(button("Save order")).toBeInTheDocument();

    mockFilterApp = { id: "app-1", os_names: ["android"] };
    rerender(<DashboardsOverview teamId="team-1" />);

    expect(
      screen.queryByRole("button", { name: "Save order" }),
    ).not.toBeInTheDocument();
  });

  it.each([
    [
      "a conflict",
      new ApiError(409, "conflict"),
      "Pinned dashboards changed before your reorder, please try again",
    ],
    [
      "another error",
      new Error("boom"),
      "Error reordering pinned dashboards: boom",
    ],
  ])("reports %s when saving the order fails", async (_, error, message) => {
    await renderReorder();
    mockReorderMutateAsync.mockRejectedValueOnce(error);

    await click(button("Move Crashes down"));
    await click(button("Save order"));

    expect(mockToastNegative).toHaveBeenCalledWith(message);
  });
});

describe("DashboardsOverview pagination", () => {
  it.each([
    ["both pages", { previous: true, next: true }, false, true, true],
    ["only a next page", { previous: false, next: true }, false, false, true],
    ["no other page", {}, false, false, false],
    ["a page loading", { previous: true, next: true }, true, false, false],
  ])(
    "enables only the buttons that lead somewhere for %s",
    (_, meta, isFetching, previous, next) => {
      mockDashboardsState = {
        ...mockDashboardsState,
        data: { results: [crashes, launches], meta },
        isFetching,
      };
      render(<DashboardsOverview teamId="team-1" />);

      expect(button("Previous").hasAttribute("disabled")).toBe(!previous);
      expect(button("Next").hasAttribute("disabled")).toBe(!next);
      fireEvent.click(button("Previous"));
      fireEvent.click(button("Next"));
      expect(mockPrevPage).toHaveBeenCalledTimes(previous ? 1 : 0);
      expect(mockNextPage).toHaveBeenCalledTimes(next ? 1 : 0);
    },
  );
});

describe("DashboardsOverview search", () => {
  beforeEach(() => {
    jest.useFakeTimers();
  });
  afterEach(() => {
    jest.useRealTimers();
  });

  it("puts the search in the URL and returns to the first page", () => {
    render(<DashboardsOverview teamId="team-1" />);

    fireEvent.change(screen.getByPlaceholderText("Search dashboards..."), {
      target: { value: "cra" },
    });
    act(() => {
      jest.advanceTimersByTime(500);
    });

    expect(mockSetPageUrlKey.mock.calls).toEqual([
      ["q", "cra"],
      ["po", "0"],
    ]);
  });

  it("keeps the current page when the search is restored", () => {
    mockSearchParams = new URLSearchParams("q=cra");
    mockPaginationOffset = 5;
    render(<DashboardsOverview teamId="team-1" />);

    for (const value of ["cras", "cra"]) {
      fireEvent.change(screen.getByPlaceholderText("Search dashboards..."), {
        target: { value },
      });
    }
    act(() => {
      jest.advanceTimersByTime(500);
    });

    expect(mockSetPageUrlKey).not.toHaveBeenCalled();
  });
});
