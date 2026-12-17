import type { DashboardListItem, DashboardTile } from "@/app/api/api_calls";
import { ApiError } from "@/app/api/api_error";
import DashboardPinnedCard, {
  DashboardPinButton,
} from "@/app/components/dashboard/pinned_card";
import { beforeEach, describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import { fireEvent, render, screen } from "@testing-library/react";

const mockPush = jest.fn();
const mockTileDataQuery = jest.fn();
let mockTileState: Record<string, unknown>;
let mockPlotProps: Record<string, unknown> | undefined;

jest.mock("next/navigation", () => ({
  useRouter: () => ({ push: mockPush }),
}));

jest.mock("@/app/query/hooks", () => ({
  __esModule: true,
  useDashboardTileDataQuery: (...args: unknown[]) => {
    mockTileDataQuery(...args);
    return mockTileState;
  },
}));

jest.mock("@/app/components/dashboard/tile_plot", () => ({
  __esModule: true,
  default: (props: Record<string, unknown>) => {
    mockPlotProps = props;
    return <div data-testid="tile-plot" />;
  },
}));

const tile: DashboardTile = {
  id: "tile-1",
  dashboard_id: "dashboard-1",
  name: "Crashes by version",
  description: "",
  spec: { chart_type: "pie_categorical", calculations: [] },
  layout: { x: 0, y: 0, w: 6, h: 4 },
  updated_at: "2026-10-06T12:00:00Z",
};

const dashboard: DashboardListItem = {
  id: "dashboard-1",
  app_id: "app-1",
  name: "Stability",
  description: "",
  pinned: true,
  created_by: "user-1",
  created_by_email: "ana@example.com",
  created_at: "2026-09-01T00:00:00Z",
  updated_at: "2026-10-06T12:00:00Z",
  preview_tile: tile,
};

function renderCard(
  overrides: Partial<React.ComponentProps<typeof DashboardPinnedCard>> = {},
) {
  const props = {
    teamId: "team-1",
    dashboard,
    reordering: false,
    isFirst: false,
    isLast: false,
    pinDisabled: false,
    onMoveUp: jest.fn(),
    onMoveDown: jest.fn(),
    onUnpin: jest.fn(),
    ...overrides,
  };
  render(<DashboardPinnedCard {...props} />);
  return props;
}

const loadedTileState = (data: unknown = {}) => ({
  isPending: false,
  isError: false,
  isSuccess: true,
  data,
});

beforeEach(() => {
  jest.clearAllMocks();
  mockPlotProps = undefined;
  mockTileState = { isPending: true, isError: false, isSuccess: false };
});

describe("DashboardPinnedCard", () => {
  it("links to the dashboard with the pinned entry point and unpins from the pin button", () => {
    const props = renderCard();

    expect(screen.getByRole("link", { name: "Stability" })).toHaveAttribute(
      "href",
      "/team-1/dashboards/app-1/dashboard-1?from=dashboards_overview_pinned",
    );
    fireEvent.click(screen.getByRole("button", { name: "Unpin dashboard" }));

    expect(props.onUnpin).toHaveBeenCalledTimes(1);
  });

  it("disables the pin button when pinning is disabled", () => {
    renderCard({ pinDisabled: true });

    expect(
      screen.getByRole("button", { name: "Unpin dashboard" }),
    ).toBeDisabled();
  });

  describe("while reordering", () => {
    it("drops the link and the pin button, and does not open the dashboard on click", () => {
      mockTileState = loadedTileState();
      renderCard({ reordering: true });

      expect(screen.queryByRole("link")).not.toBeInTheDocument();
      expect(
        screen.queryByRole("button", { name: "Unpin dashboard" }),
      ).not.toBeInTheDocument();

      fireEvent.click(screen.getByTestId("tile-plot"));
      expect(mockPush).not.toHaveBeenCalled();
    });

    it.each([
      [{ isFirst: true }, "up", "down"],
      [{ isLast: true }, "down", "up"],
    ])(
      "disables the move button at the end of the list %j",
      (flags, disabled, enabled) => {
        renderCard({ reordering: true, ...flags });

        expect(
          screen.getByRole("button", { name: `Move Stability ${disabled}` }),
        ).toBeDisabled();
        expect(
          screen.getByRole("button", { name: `Move Stability ${enabled}` }),
        ).toBeEnabled();
      },
    );

    it("moves the card from its buttons", () => {
      const props = renderCard({ reordering: true });

      fireEvent.click(
        screen.getByRole("button", { name: "Move Stability up" }),
      );
      fireEvent.click(
        screen.getByRole("button", { name: "Move Stability down" }),
      );

      expect(props.onMoveUp).toHaveBeenCalledTimes(1);
      expect(props.onMoveDown).toHaveBeenCalledTimes(1);
    });
  });

  describe("preview", () => {
    it("shows an empty state when the dashboard has no tiles", () => {
      renderCard({ dashboard: { ...dashboard, preview_tile: null } });

      expect(screen.getByText("No tiles yet")).toBeInTheDocument();
      expect(
        screen.getByText("Open the dashboard to add a tile."),
      ).toBeInTheDocument();
      expect(mockTileDataQuery.mock.calls[0][0]).toBeUndefined();
    });

    it("queries the preview tile for the last 6 hours without a controls filter, and shows a skeleton while the tile data loads", () => {
      renderCard();

      const [appId, dashboardId, tileId, updatedAt, range, filterExpr] =
        mockTileDataQuery.mock.calls[0];
      expect([appId, dashboardId, tileId, updatedAt, filterExpr]).toEqual([
        "app-1",
        "dashboard-1",
        "tile-1",
        "2026-10-06T12:00:00Z",
        null,
      ]);
      expect(range.dateRange).toBe("Last 6 Hours");
      expect(
        screen.getByText("Crashes by version · Last 6 Hours"),
      ).toBeInTheDocument();
      expect(screen.queryByTestId("tile-plot")).not.toBeInTheDocument();
      expect(screen.queryByText(/Error/)).not.toBeInTheDocument();
    });

    it("shows the query error message", () => {
      mockTileState = {
        isPending: false,
        isError: true,
        isSuccess: false,
        error: new ApiError(400, "Pick a valid field"),
      };
      renderCard();

      expect(screen.getByText("Pick a valid field")).toBeInTheDocument();
    });

    it("plots the tile data over the range and opens the dashboard when the plot is clicked", () => {
      const data = { columns: [], rows: [] };
      mockTileState = loadedTileState(data);
      renderCard();

      expect(mockPlotProps).toMatchObject({
        chartType: "pie_categorical",
        result: data,
      });
      expect(mockPlotProps!.startDate).toEqual(expect.any(String));
      expect(mockPlotProps!.endDate).toEqual(expect.any(String));

      fireEvent.click(screen.getByTestId("tile-plot"));

      expect(mockPush).toHaveBeenCalledWith(
        "/team-1/dashboards/app-1/dashboard-1?from=dashboards_overview_pinned",
      );
    });
  });
});

describe("DashboardPinButton", () => {
  it.each([
    [true, "Unpin dashboard"],
    [false, "Pin dashboard"],
  ])("labels the button for pinned=%s", (pinned, label) => {
    const onClick = jest.fn();
    render(
      <DashboardPinButton pinned={pinned} disabled={false} onClick={onClick} />,
    );

    const button = screen.getByRole("button", { name: label });
    expect(button).toHaveAttribute("aria-pressed", String(pinned));
    fireEvent.click(button);
    expect(onClick).toHaveBeenCalledTimes(1);
  });
});
