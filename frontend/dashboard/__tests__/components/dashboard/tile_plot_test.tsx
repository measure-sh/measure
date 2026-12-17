import { PlotTooltipArea } from "@/app/components/plot_tooltip";
import TilePlot, {
  formatTileValue,
  timeSeries,
} from "@/app/components/dashboard/tile_plot";
import { describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import { act, render, screen } from "@testing-library/react";
import type { TileChartType, TileResult } from "@/app/api/api_calls";
import { DateTime } from "luxon";

// jsdom does not provide ResizeObserver. These tests call its callback to
// size the plot. The tooltip area also observes its size, so multiple observers
// can be created.
let resizeCallbacks: ((entries: any[]) => void)[] = [];
globalThis.ResizeObserver = class ResizeObserver {
  constructor(callback: (entries: any[]) => void) {
    resizeCallbacks.push(callback);
  }
  observe() {}
  unobserve() {}
  disconnect() {}
} as any;

const mockProps: Record<string, any> = {};

jest.mock("@nivo/bar", () => ({
  ResponsiveBar: (props: any) => {
    mockProps.bar = props;
    return <div data-testid="bar" />;
  },
  ResponsiveBarCanvas: (props: any) => {
    mockProps.sparkline = props;
    return <div data-testid="sparkline" />;
  },
}));
jest.mock("@nivo/pie", () => ({
  ResponsivePie: (props: any) => {
    mockProps.pie = props;
    return <div data-testid="pie" />;
  },
}));
jest.mock("@/app/components/time_series_plot", () => ({
  __esModule: true,
  DURATION_TICK_LABEL_WIDTH: 38,
  default: (props: any) => {
    mockProps.line = props;
    return <div data-testid="line" />;
  },
}));

const range = {
  startDate: "2026-11-13T00:00:00.000Z",
  endDate: "2026-11-13T06:00:00.000Z",
};

describe("formatTileValue", () => {
  it("formats values using their units, labels and decimal settings", () => {
    const value = { name: "v", kind: "value" } as const;
    expect(formatTileValue(2300, { ...value, unit: "milliseconds" })).toBe(
      "2.3s",
    );
    expect(formatTileValue(524288, { ...value, unit: "kibibytes" })).toBe(
      "512.0 MB",
    );
    expect(
      formatTileValue(2300, {
        ...value,
        unit: "milliseconds",
        label: { text: " ms", position: "after" },
      }),
    ).toBe("2300 ms");
    expect(
      formatTileValue(42.5, {
        ...value,
        label: { text: "$", position: "before" },
        decimals: 2,
      }),
    ).toBe("$42.50");
    expect(formatTileValue(3.6, { ...value, decimals: 0 })).toBe("4");
    expect(formatTileValue(99.7512, value)).toBe("99.75");
    expect(formatTileValue(42.5, value)).toBe("42.5");
    expect(formatTileValue(null, value)).toBe("–");
    expect(formatTileValue(undefined, value)).toBe("–");
    expect(formatTileValue("", value)).toBe("–");
    expect(formatTileValue("abc", value)).toBe("–");
    expect(formatTileValue("7", value)).toBe("7");
    expect(formatTileValue(1234567, value)).toBe("1234567");
  });
});

describe("timeSeries", () => {
  it("creates a series for each breakdown group and value column", () => {
    const series = timeSeries({
      columns: [
        { name: "time", kind: "time" },
        { name: "version_name", kind: "breakdown" },
        { name: "crashes", kind: "value" },
        { name: "users", kind: "value" },
      ],
      rows: [
        ["2026-11-13T00:00:00", "1.0", 2, 1],
        ["2026-11-13T01:00:00", "1.1", 3, 2],
      ],
    });
    expect(series.map(({ id, data }) => ({ id, data }))).toEqual([
      {
        id: "1.0 · crashes",
        data: [
          { x: "2026-11-13T00:00:00", y: 2 },
          { x: "2026-11-13T01:00:00", y: null },
        ],
      },
      {
        id: "1.0 · users",
        data: [
          { x: "2026-11-13T00:00:00", y: 1 },
          { x: "2026-11-13T01:00:00", y: null },
        ],
      },
      {
        id: "1.1 · crashes",
        data: [
          { x: "2026-11-13T00:00:00", y: null },
          { x: "2026-11-13T01:00:00", y: 3 },
        ],
      },
      {
        id: "1.1 · users",
        data: [
          { x: "2026-11-13T00:00:00", y: null },
          { x: "2026-11-13T01:00:00", y: 2 },
        ],
      },
    ]);
  });

  it("names a series after the group alone with one value column", () => {
    const series = timeSeries({
      columns: [
        { name: "time", kind: "time" },
        { name: "os", kind: "breakdown" },
        { name: "country", kind: "breakdown" },
        { name: "crashes", kind: "value" },
      ],
      rows: [
        ["2026-11-13T00:00:00", "android", null, 1],
        ["2026-11-13T00:00:00", "ios", "", 2],
      ],
    });
    expect(series.map(({ id }) => id)).toEqual([
      "android, (not set)",
      "ios, (empty)",
    ]);
  });

  it("names a series after its value column without a breakdown", () => {
    const series = timeSeries({
      columns: [
        { name: "time", kind: "time" },
        { name: "crashes", kind: "value" },
        { name: "users", kind: "value" },
      ],
      rows: [
        ["2026-11-13T00:00:00", 1, "x"],
        ["2026-11-13T01:00:00", null, 2],
      ],
    });
    expect(
      series.map(({ id, data }) => ({ id, y: data.map((d) => d.y) })),
    ).toEqual([
      { id: "crashes", y: [1, null] },
      { id: "users", y: [null, 2] },
    ]);
  });

  it("returns no series without a time column", () => {
    expect(
      timeSeries({
        columns: [{ name: "crashes", kind: "value" }],
        rows: [[1]],
      }),
    ).toEqual([]);
  });
});

function renderTile(
  chartType: TileChartType,
  result: TileResult,
  size = { width: 600, height: 300 },
  dates = range,
) {
  const view = render(
    <TilePlot chartType={chartType} result={result} {...dates} />,
  );
  act(() =>
    resizeCallbacks.forEach((callback) => callback([{ contentRect: size }])),
  );
  return view;
}

beforeEach(() => {
  resizeCallbacks = [];
});

const timeCol = { name: "time", kind: "time" } as const;
const sessionsCol = { name: "sessions", kind: "value" } as const;
const deviceCol = { name: "device", kind: "breakdown" } as const;

describe("TilePlot line chart", () => {
  const result: TileResult = {
    columns: [
      timeCol,
      deviceCol,
      { name: "p95", kind: "value", unit: "milliseconds" },
    ],
    rows: [
      ["2026-11-12T22:00:00Z", "pixel", 1500],
      ["2026-11-13T01:00:00Z", "pixel", null],
      ["2026-11-13T02:00:00Z", "galaxy", 800],
    ],
    bucket: { unit: "second", size: 3600 },
  };

  it("plots one line per group without the empty points, widens the x axis to buckets that start before the range, and formats the value axis and tooltip with the column unit", () => {
    renderTile("line_time", result);
    expect(mockProps.line.data).toEqual([
      { id: "pixel", data: [{ x: "2026-11-12T22:00:00Z", y: 1500 }] },
      { id: "galaxy", data: [{ x: "2026-11-13T02:00:00Z", y: 800 }] },
    ]);
    expect(new Date(mockProps.line.startDate).toISOString()).toBe(
      "2026-11-12T22:00:00.000Z",
    );
    expect(new Date(mockProps.line.endDate).toISOString()).toBe(
      "2026-11-13T06:00:00.000Z",
    );
    expect(mockProps.line.formatTick(1500)).toBe("1.5s");
    expect(mockProps.line.tickLabelWidth).toBe(38);
    expect(mockProps.line.showAllSeriesInTooltip).toBe(true);
    expect(mockProps.line.formatTooltip("pixel", { y: 1500 })).toBe(
      "pixel: 1.5s",
    );
  });

  it.each([
    [{ unit: "month", size: 1 }, "months"],
    [{ unit: "second", size: 86400 }, "days"],
    [{ unit: "second", size: 172800 }, "days"],
    [{ unit: "second", size: 3600 }, "hours"],
    [{ unit: "second", size: 5400 }, "minutes"],
    [{ unit: "second", size: 900 }, "minutes"],
    [undefined, "minutes"],
  ] as const)("uses the time group for bucket %j", (bucket, group) => {
    renderTile("line_time", { ...result, bucket });
    expect(mockProps.line.plotTimeGroup).toBe(group);
  });

  it.each([
    [100, 2],
    [270, 3],
    [450, 5],
    [2000, 6],
  ])("labels about %i px wide plots with %i date ticks", (width, count) => {
    renderTile("line_time", result, { width, height: 300 });
    expect(mockProps.line.xTickCount).toBe(count);
  });

  it("formats the value axis as counts when units differ", () => {
    renderTile("line_time", {
      columns: [
        timeCol,
        { name: "a", kind: "value", unit: "milliseconds" },
        { name: "b", kind: "value" },
      ],
      rows: [["2026-11-13T01:00:00Z", 1, 2000]],
      bucket: { unit: "second", size: 3600 },
    });
    expect(mockProps.line.formatTick(2000)).toBe("2K");
    expect(mockProps.line.tickLabelWidth).toBe(26);
  });
});

describe("TilePlot bar charts", () => {
  const timeResult: TileResult = {
    columns: [timeCol, deviceCol, sessionsCol],
    rows: [
      ["2026-11-13T00:00:00", "pixel", 3],
      ["2026-11-13T01:00:00", "index", null],
    ],
    bucket: { unit: "second", size: 3600 },
  };

  const barTooltip = (id: string, indexValue: string) =>
    render(
      <PlotTooltipArea>
        {mockProps.bar.tooltip({ id, value: 1, color: "#000", indexValue })}
      </PlotTooltipArea>,
    );

  it.each([
    ["bar_clustered_time", "grouped"],
    ["bar_stacked_time", "stacked"],
  ] as const)("%s puts a bar for each series in each bucket", (type, mode) => {
    renderTile(type, timeResult);
    expect(mockProps.bar.groupMode).toBe(mode);
    expect(mockProps.bar.keys).toEqual(["v0", "v1"]);
    expect(mockProps.bar.data).toEqual([
      { index: "0", label: expect.any(String), tick: "Nov 13", v0: 3, v1: 0 },
      { index: "1", label: expect.any(String), tick: "01:00", v0: 0, v1: 0 },
    ]);
    expect(mockProps.bar.data[0].label).not.toBe(mockProps.bar.data[1].label);
    barTooltip("v1", "1");
    expect(screen.getByText(/ · index: 1$/)).toBeInTheDocument();
  });

  it.each([
    ["bar_clustered_categorical", "grouped"],
    ["bar_stacked_categorical", "stacked"],
  ] as const)(
    "%s puts a bar for each value column in each row",
    (type, mode) => {
      renderTile(type, {
        columns: [
          deviceCol,
          { name: "index", kind: "value" },
          { name: "label", kind: "value" },
        ],
        rows: [
          ["pixel", 5, 1],
          ["pixel", null, "x"],
          [null, 2, 2],
        ],
      });
      expect(mockProps.bar.groupMode).toBe(mode);
      expect(mockProps.bar.keys).toEqual(["v0", "v1"]);
      expect(mockProps.bar.data).toEqual([
        { index: "0", label: "pixel", v0: 5, v1: 1 },
        { index: "1", label: "pixel", v0: 0, v1: 0 },
        { index: "2", label: "(not set)", v0: 2, v1: 2 },
      ]);
      barTooltip("v1", "2");
      expect(screen.getByText("(not set) · label: 1")).toBeInTheDocument();
    },
  );

  it("shows only a few x-axis labels on a time bar chart with many buckets", () => {
    const start = DateTime.fromISO("2026-11-13T10:00:00");
    renderTile("bar_clustered_time", {
      columns: [timeCol, sessionsCol],
      rows: Array.from({ length: 360 }, (_, i) => [
        start.plus({ minutes: i }).toFormat("yyyy-MM-dd'T'HH:mm:ss"),
        1,
      ]),
      bucket: { unit: "second", size: 60 },
    });
    expect(mockProps.bar.data).toHaveLength(360);
    const axis = mockProps.bar.axisBottom;
    expect(axis.tickValues).toEqual(["0", "60", "120", "180", "240", "300"]);
    expect(axis.tickRotation).toBe(0);
    expect(axis.format("60")).toBe("11:00");
  });

  it("labels a categorical bar without breakdowns as All", () => {
    renderTile("bar_clustered_categorical", {
      columns: [sessionsCol],
      rows: [[5]],
    });
    expect(mockProps.bar.data[0].label).toBe("All");
  });

  it.each([
    ["long labels in a narrow plot", { width: 300, height: 300 }, 45, 72],
    ["short labels in a wide plot", { width: 2000, height: 300 }, 0, 32],
    ["a short plot", { width: 300, height: 100 }, null, 8],
  ])("shows bar labels for %s", (_, size, rotation, bottomMargin) => {
    renderTile(
      "bar_clustered_categorical",
      {
        columns: [deviceCol, sessionsCol],
        rows: [
          ["a very long device name", 1],
          ["b", 2],
        ],
      },
      size,
    );
    expect(mockProps.bar.margin.bottom).toBe(bottomMargin);
    if (rotation === null) {
      expect(mockProps.bar.axisBottom).toBeNull();
      return;
    }
    const axis = mockProps.bar.axisBottom;
    expect(axis.tickValues).toEqual(["0", "1"]);
    expect(axis.tickRotation).toBe(rotation);
    expect(axis.format("0")).toBe(
      rotation ? "a very lon…" : "a very long device name",
    );
    expect(axis.format("9")).toBe("");
  });

  it("formats the value axis and tooltip with the column unit", () => {
    renderTile("bar_clustered_categorical", {
      columns: [
        deviceCol,
        { name: "memory", kind: "value", unit: "kibibytes" },
      ],
      rows: [["pixel", 524288]],
    });
    expect(mockProps.bar.axisLeft.format(524288)).toBe("512.0 MB");
    render(
      <PlotTooltipArea>
        {mockProps.bar.tooltip({
          id: "v0",
          value: 524288,
          color: "#000",
          indexValue: "0",
        })}
      </PlotTooltipArea>,
    );
    expect(screen.getByText(/pixel · memory: 512.0 MB/)).toBeInTheDocument();
  });
});

describe("TilePlot pie chart", () => {
  const result: TileResult = {
    columns: [deviceCol, sessionsCol],
    rows: [
      ["pixel", 3],
      [null, null],
      ["pixel", 1],
    ],
  };

  it("makes a slice for each row, keeping duplicate labels apart", () => {
    renderTile("pie_categorical", result);
    expect(mockProps.pie.data).toEqual([
      { id: "0", label: "pixel", value: 3 },
      { id: "1", label: "(not set)", value: 0 },
      { id: "2", label: "pixel", value: 1 },
    ]);
  });

  it.each([
    [{ width: 500, height: 300 }, true, 24],
    [{ width: 300, height: 300 }, false, 8],
    [{ width: 500, height: 200 }, false, 8],
  ])("sizes %j: labels %s, margin %i", (size, labels, margin) => {
    renderTile("pie_categorical", result, size);
    expect(mockProps.pie.enableArcLinkLabels).toBe(labels);
    expect(mockProps.pie.margin.top).toBe(margin);
    expect(mockProps.pie.arcLinkLabel({ label: "pixel" })).toBe("pixel");
  });

  it("shows the slice label and formatted value in the tooltip", () => {
    renderTile("pie_categorical", {
      columns: [
        deviceCol,
        { name: "p95", kind: "value", unit: "milliseconds" },
      ],
      rows: [["pixel", 2300]],
    });
    render(
      <PlotTooltipArea>
        {mockProps.pie.tooltip({
          datum: { color: "#000", label: "pixel", value: 2300 },
        })}
      </PlotTooltipArea>,
    );
    expect(screen.getByText("pixel: 2.3s")).toBeInTheDocument();
  });
});

describe("TilePlot table", () => {
  it("formats cells by column kind, right-aligns values, keeps the first column sticky, and renders every row", () => {
    renderTile("table_categorical", {
      columns: [
        deviceCol,
        { name: "country", kind: "breakdown" },
        { name: "p95", kind: "value", unit: "milliseconds" },
      ],
      rows: [
        ["pixel", "", 2300],
        [null, "IN", null],
      ],
    });
    expect(screen.getByRole("table").parentElement).toHaveClass("size-full");
    expect(screen.getByText("p95")).toHaveClass("text-right");
    expect(screen.getByText("device")).not.toHaveClass("text-right");
    expect(screen.getByText("pixel")).toBeInTheDocument();
    expect(screen.getByText("(empty)")).toBeInTheDocument();
    expect(screen.getByText("(not set)")).toBeInTheDocument();
    expect(screen.getByText("2.3s").closest("td")).toHaveClass("text-right");
    expect(screen.getByText("–")).toBeInTheDocument();
    expect(screen.getByText("2.3s").closest("td")).toHaveAttribute(
      "title",
      "2.3s",
    );
    expect(screen.getByText("device")).toHaveClass("sticky");
    expect(screen.getByText("pixel").closest("td")).toHaveClass("sticky");
    expect(screen.getByText("p95")).not.toHaveClass("sticky");
    expect(screen.getAllByRole("row")).toHaveLength(3);
  });
});

describe("TilePlot stat charts", () => {
  it("formats the stat value with its unit and shows a dash for null", () => {
    const columns = [
      { name: "p95", kind: "value", unit: "milliseconds" },
    ] as const;
    const { unmount } = renderTile("stat", {
      columns: [...columns],
      rows: [[2300]],
    });
    expect(screen.getByText("2.3s")).toBeInTheDocument();
    unmount();
    renderTile("stat", { columns: [...columns], rows: [[null]] });
    expect(screen.getByText("–")).toBeInTheDocument();
  });

  it("shows one bar per bucket and its date in the tooltip", () => {
    renderTile("stat_sparkline", {
      columns: [timeCol, sessionsCol],
      rows: [
        ["2026-11-13T00:00:00", 4],
        ["2026-11-13T01:00:00", null],
      ],
      total: [4],
      bucket: { unit: "second", size: 3600 },
    });
    expect(mockProps.sparkline.data).toEqual([
      { time: "2026-11-13T00:00:00", value: 4 },
      { time: "2026-11-13T01:00:00", value: 0 },
    ]);
    render(
      <PlotTooltipArea>
        {mockProps.sparkline.tooltip({ data: mockProps.sparkline.data[0] })}
      </PlotTooltipArea>,
    );
    expect(screen.getByText(/: 4$/)).toBeInTheDocument();
  });
});

describe("TilePlot empty state", () => {
  const rowless = { columns: [deviceCol, sessionsCol], rows: [] };
  it.each([
    "line_time",
    "bar_clustered_time",
    "bar_stacked_time",
    "bar_clustered_categorical",
    "bar_stacked_categorical",
    "pie_categorical",
    "table_categorical",
    "stat",
    "stat_sparkline",
  ] as const)("shows no data for %s without rows", (type) => {
    renderTile(type, rowless);
    expect(screen.getByText("No data")).toBeInTheDocument();
    expect(
      screen.getByText("Try a wider date range or change the query"),
    ).toBeInTheDocument();
  });

  it.each([
    [
      {
        columns: [timeCol, sessionsCol],
        rows: [["2026-11-13T00:00:00", 1]],
        total: [null],
      },
    ],
    [{ columns: [timeCol, sessionsCol], rows: [["2026-11-13T00:00:00", 1]] }],
  ] as TileResult[][])(
    "shows no data for a sparkline whose total is empty",
    (result) => {
      renderTile("stat_sparkline", result);
      expect(screen.getByText("No data")).toBeInTheDocument();
    },
  );
});
