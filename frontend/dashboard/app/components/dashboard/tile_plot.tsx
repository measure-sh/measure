"use client";

import type {
  TileChartType,
  TileResult,
  TileResultColumn,
} from "@/app/api/api_calls";
import { ResponsiveBar, ResponsiveBarCanvas } from "@nivo/bar";
import { ResponsivePie } from "@nivo/pie";
import { ChartLine } from "lucide-react";
import { DateTime } from "luxon";
import { useEffect, useMemo, useRef, useState } from "react";
import {
  CHART_TICK_PADDING,
  CHART_TICK_SIZE,
  CHART_VALUE_TICK_COUNT,
  chartAxisMargin,
  chartTheme,
  COUNT_TICK_LABEL_WIDTH,
  MEMORY_TICK_LABEL_WIDTH,
  useChartColors,
} from "../../utils/chart_utils";
import { formatMemoryKilobytes, numberToKMB } from "../../utils/number_utils";
import { cn } from "../../utils/shadcn_utils";
import {
  formatMillisToHumanReadable,
  formatPlotTooltipDate,
  formatTimeTick,
  type PlotTimeGroup,
} from "../../utils/time_utils";
import EmptyState from "../empty_state";
import {
  PlotTooltip,
  PlotTooltipArea,
  PlotTooltipSwatch,
} from "../plot_tooltip";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "../table";
import TimeSeriesPlot, { DURATION_TICK_LABEL_WIDTH } from "../time_series_plot";

const plainFormat = new Intl.NumberFormat(undefined, {
  maximumFractionDigits: 2,
  useGrouping: false,
});

function toNumber(value: unknown): number | null {
  if (value === null || value === undefined || value === "") {
    return null;
  }
  const number = Number(value);
  return Number.isFinite(number) ? number : null;
}

// A label replaces the unit format, so a labelled value shows the plain
// number with the label text as written.
export function formatTileValue(
  value: unknown,
  column: TileResultColumn,
): string {
  const number = toNumber(value);
  if (number === null) {
    return "–";
  }
  if (column.label === undefined) {
    if (column.unit === "milliseconds") {
      return formatMillisToHumanReadable(number);
    }
    if (column.unit === "kibibytes") {
      return formatMemoryKilobytes(number);
    }
  }
  const plain =
    column.decimals === undefined
      ? plainFormat.format(number)
      : number.toFixed(column.decimals);
  if (column.label === undefined) {
    return plain;
  }
  return column.label.position === "before"
    ? `${column.label.text}${plain}`
    : `${plain}${column.label.text}`;
}

function valueAxis(columns: TileResultColumn[]): {
  format: (value: number) => string;
  labelWidth: number;
} {
  const first = columns[0];
  const shared =
    first !== undefined &&
    first.unit !== undefined &&
    columns.every(
      (column) => column.unit === first.unit && column.label === undefined,
    );
  if (!shared) {
    return { format: numberToKMB, labelWidth: COUNT_TICK_LABEL_WIDTH };
  }
  return first.unit === "milliseconds"
    ? {
        format: formatMillisToHumanReadable,
        labelWidth: DURATION_TICK_LABEL_WIDTH,
      }
    : { format: formatMemoryKilobytes, labelWidth: MEMORY_TICK_LABEL_WIDTH };
}

function formatBreakdown(value: unknown): string {
  if (value === null || value === undefined) {
    return "(not set)";
  }
  if (value === "") {
    return "(empty)";
  }
  return String(value);
}

function plotTimeGroup(bucket: TileResult["bucket"]): PlotTimeGroup {
  if (bucket === undefined) {
    return "minutes";
  }
  if (bucket.unit === "month") {
    return "months";
  }
  // The backend writes a bucket as a date only when its size is a whole number
  // of days.
  if (bucket.size % 86400 === 0) {
    return "days";
  }
  // The plot rounds each point down to the group's unit, so hours are used
  // only for a whole number of hours.
  return bucket.size % 3600 === 0 ? "hours" : "minutes";
}

function truncateLabel(label: string): string {
  return label.length > 11 ? `${label.slice(0, 10)}…` : label;
}

// Estimates each label's width at about 7px per character. Returns true when
// the longest label is wider than the plot width divided by the label count.
function rotateLabels(labels: string[], width: number): boolean {
  const longest = Math.max(...labels.map((label) => label.length));
  return longest * 7 > width / labels.length;
}

type PlotSize = { width: number; height: number };

// Show only a few time-axis labels to keep dates from overlapping, regardless
// of how many buckets the range contains.
function timeLabelCount(width: number): number {
  return Math.max(2, Math.min(6, Math.floor(width / 90)));
}

// The plots use their container size to hide or rotate labels in small tiles.
function usePlotSize() {
  const ref = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState<PlotSize>({ width: 0, height: 0 });
  useEffect(() => {
    const element = ref.current!;
    const observer = new ResizeObserver(([entry]) =>
      setSize({
        width: entry.contentRect.width,
        height: entry.contentRect.height,
      }),
    );
    observer.observe(element);
    return () => observer.disconnect();
  }, []);
  return { ref, size };
}

type Indexed = { column: TileResultColumn; index: number };

function columnsOf(result: TileResult) {
  const indexed = result.columns.map((column, index) => ({ column, index }));
  return {
    time: indexed.find(({ column }) => column.kind === "time"),
    breakdowns: indexed.filter(({ column }) => column.kind === "breakdown"),
    values: indexed.filter(({ column }) => column.kind === "value"),
  };
}

function groupLabel(row: unknown[], breakdowns: Indexed[]): string {
  return breakdowns.map(({ index }) => formatBreakdown(row[index])).join(", ");
}

// A series is one group of breakdown values and one value column.
type Series = {
  id: string;
  column: TileResultColumn;
  data: { x: string; y: number | null }[];
};

function seriesName(group: string, value: TileResultColumn, values: number) {
  if (group === "") {
    return value.name;
  }
  return values === 1 ? group : `${group} · ${value.name}`;
}

// Each series has a point for every time bucket, with null where the group
// has no row.
export function timeSeries(result: TileResult): Series[] {
  const { time, breakdowns, values } = columnsOf(result);
  if (time === undefined) {
    return [];
  }
  const xs = [...new Set(result.rows.map((row) => String(row[time.index])))];
  const bySeries = new Map<
    string,
    { column: TileResultColumn; points: Map<string, number | null> }
  >();
  for (const row of result.rows) {
    const group = groupLabel(row, breakdowns);
    for (const value of values) {
      const id = seriesName(group, value.column, values.length);
      const series = bySeries.get(id) ?? {
        column: value.column,
        points: new Map(),
      };
      series.points.set(String(row[time.index]), toNumber(row[value.index]));
      bySeries.set(id, series);
    }
  }
  return [...bySeries].map(([id, { column, points }]) => ({
    id,
    column,
    data: xs.map((x) => ({ x, y: points.get(x) ?? null })),
  }));
}

function LineTimePlot({
  result,
  size,
  startDate,
  endDate,
}: {
  result: TileResult;
  size: PlotSize;
  startDate: string;
  endDate: string;
}) {
  const series = useMemo(() => timeSeries(result), [result]);
  const columnOf = new Map(series.map((line) => [line.id, line.column]));
  const group = plotTimeGroup(result.bucket);
  const lines = useMemo(
    () =>
      series.map((line) => ({
        id: line.id,
        data: line.data.filter(
          (datum): datum is { x: string; y: number } => datum.y !== null,
        ),
      })),
    [series],
  );
  // Time buckets can start before the selected range, so the x axis includes
  // the data bounds to keep every line within the plot.
  const xRange = useMemo(() => {
    const times = [
      startDate,
      endDate,
      ...lines.flatMap((line) => line.data.map((datum) => datum.x)),
    ].map((time) => DateTime.fromISO(time));
    return {
      start: DateTime.min(...times)!.toISO()!,
      end: DateTime.max(...times)!.toISO()!,
    };
  }, [lines, startDate, endDate]);
  const xTickCount = timeLabelCount(size.width);
  const yAxis = valueAxis(series.map((line) => line.column));
  return (
    <TimeSeriesPlot
      data={lines}
      plotTimeGroup={group}
      xTickCount={xTickCount}
      startDate={xRange.start}
      endDate={xRange.end}
      formatTick={yAxis.format}
      tickLabelWidth={yAxis.labelWidth}
      showAllSeriesInTooltip
      formatTooltip={(seriesId, datum) =>
        `${seriesId}: ${formatTileValue(datum.y, columnOf.get(seriesId)!)}`
      }
    />
  );
}

// `label` is shown in the tooltip and on categorical bar axes. Time bars can set
// `tick` to use the line chart’s shorter time format on the axis.
type BarDatum = { index: string; label: string; tick?: string } & Record<
  string,
  string | number
>;

// Store each series' values under a key made from its position, not its name.
// A name like "index" or "label" could overwrite the BarDatum keys nivo uses
// to position and label bars.
type BarSeries = { key: string; name: string; column: TileResultColumn };

const barSeriesKey = (position: number) => `v${position}`;

function BarPlot({
  data,
  series,
  stacked,
  size,
  labelCount,
}: {
  data: BarDatum[];
  series: BarSeries[];
  stacked: boolean;
  size: PlotSize;
  labelCount?: number;
}) {
  const seriesOf = new Map(series.map((s) => [s.key, s]));
  const chartColors = useChartColors();
  const yAxis = valueAxis(series.map((s) => s.column));
  // Short tiles hide the labels under the bars; the tooltip still shows them.
  const showLabels = size.height >= 180;
  const step = labelCount ? Math.ceil(data.length / labelCount) : 1;
  const labeled = data.filter((_, i) => i % step === 0);
  const rotate = rotateLabels(
    labeled.map((datum) => datum.tick ?? datum.label),
    size.width,
  );
  // Old ticks can outlast the data during transitions, so guard indices when
  // the new data has fewer rows.
  const labelAt = (index: string | number) => data[Number(index)]?.label ?? "";
  const tickAt = (index: string | number) =>
    data[Number(index)]?.tick ?? labelAt(index);
  return (
    <PlotTooltipArea>
      <ResponsiveBar
        data={data}
        keys={series.map((s) => s.key)}
        indexBy="index"
        groupMode={stacked ? "stacked" : "grouped"}
        theme={chartTheme}
        colors={chartColors}
        margin={{
          top: 16,
          right: 16,
          bottom: !showLabels ? 8 : rotate ? 72 : 32,
          left: chartAxisMargin(yAxis.labelWidth, false),
        }}
        padding={0.3}
        axisTop={null}
        axisRight={null}
        axisBottom={
          showLabels
            ? {
                tickPadding: CHART_TICK_PADDING,
                tickRotation: rotate ? 45 : 0,
                tickValues: labeled.map((datum) => datum.index),
                format: (index) =>
                  rotate ? truncateLabel(tickAt(index)) : tickAt(index),
              }
            : null
        }
        axisLeft={{
          tickSize: CHART_TICK_SIZE,
          tickPadding: CHART_TICK_PADDING,
          tickValues: CHART_VALUE_TICK_COUNT,
          format: yAxis.format,
        }}
        enableLabel={false}
        enableGridX={false}
        enableGridY={false}
        tooltip={({ id, value, color, indexValue }) => (
          <PlotTooltip className="px-4 py-2">
            <div className="flex flex-row items-center p-2">
              <PlotTooltipSwatch color={color} />
              <span className="px-2">
                {labelAt(indexValue)} · {seriesOf.get(String(id))!.name}:{" "}
                {formatTileValue(value, seriesOf.get(String(id))!.column)}
              </span>
            </div>
          </PlotTooltip>
        )}
      />
    </PlotTooltipArea>
  );
}

// Each time bucket is one bar position, with a bar or segment for each series.
function BarTimePlot({
  result,
  stacked,
  size,
}: {
  result: TileResult;
  stacked: boolean;
  size: PlotSize;
}) {
  const series = useMemo(() => timeSeries(result), [result]);
  const group = plotTimeGroup(result.bucket);
  const xs = series[0]?.data.map((datum) => datum.x) ?? [];
  const data = xs.map((x, i) => ({
    index: String(i),
    label: formatPlotTooltipDate(x, group),
    tick: formatTimeTick(DateTime.fromISO(x).toJSDate(), group),
    ...Object.fromEntries(
      series.map((s, position) => [barSeriesKey(position), s.data[i].y ?? 0]),
    ),
  }));
  return (
    <BarPlot
      data={data}
      series={series.map((s, position) => ({
        key: barSeriesKey(position),
        name: s.id,
        column: s.column,
      }))}
      stacked={stacked}
      size={size}
      labelCount={timeLabelCount(size.width)}
    />
  );
}

// Each row is one group, with a bar or segment for each value column.
function BarCategoricalPlot({
  result,
  stacked,
  size,
}: {
  result: TileResult;
  stacked: boolean;
  size: PlotSize;
}) {
  const { breakdowns, values } = columnsOf(result);
  const data = result.rows.map((row, i) => ({
    // Position-based indices keep rows with duplicate labels distinct.
    index: String(i),
    label: groupLabel(row, breakdowns) || "All",
    ...Object.fromEntries(
      values.map(({ index }, position) => [
        barSeriesKey(position),
        toNumber(row[index]) ?? 0,
      ]),
    ),
  }));
  return (
    <BarPlot
      data={data}
      series={values.map(({ column }, position) => ({
        key: barSeriesKey(position),
        name: column.name,
        column,
      }))}
      stacked={stacked}
      size={size}
    />
  );
}

function PiePlot({ result, size }: { result: TileResult; size: PlotSize }) {
  const chartColors = useChartColors();
  const { breakdowns, values } = columnsOf(result);
  const value = values[0];
  // Small tiles hide the labels beside the pie to leave room around it. The
  // tooltip still shows each slice's label.
  const showLabels = size.width >= 400 && size.height >= 220;
  const margin = showLabels ? 24 : 8;
  const data = result.rows.map((row, i) => ({
    // Position-based indices keep rows with duplicate labels distinct.
    id: String(i),
    label: groupLabel(row, breakdowns),
    value: toNumber(row[value.index]) ?? 0,
  }));
  return (
    <PlotTooltipArea>
      <ResponsivePie
        data={data}
        theme={chartTheme}
        margin={{ top: margin, right: margin, bottom: margin, left: margin }}
        enableArcLinkLabels={showLabels}
        innerRadius={0.7}
        enableArcLabels={false}
        arcLinkLabel={(datum) => `${datum.label}`}
        padAngle={0.7}
        cornerRadius={3}
        activeOuterRadiusOffset={8}
        colors={chartColors}
        arcLinkLabelsSkipAngle={10}
        arcLinkLabelsThickness={2}
        arcLinkLabelsColor={{ from: "color" }}
        tooltip={({ datum }) => (
          <PlotTooltip className="px-4 py-2">
            <div className="flex flex-row items-center p-2">
              <PlotTooltipSwatch color={datum.color} />
              <span className="px-2">
                {datum.label}: {formatTileValue(datum.value, value.column)}
              </span>
            </div>
          </PlotTooltip>
        )}
      />
    </PlotTooltipArea>
  );
}

// The first column stays visible during horizontal scrolling, covering columns
// as they pass beneath it. Its opaque bg-card background matches the tile
// surface.
const stickyColumn = "sticky left-0 z-10 bg-card";

function TablePlot({ result }: { result: TileResult }) {
  const format = (value: unknown, column: TileResultColumn) =>
    column.kind === "value"
      ? formatTileValue(value, column)
      : formatBreakdown(value);
  return (
    <Table
      containerClassName="size-full"
      className="w-max min-w-full table-auto font-display"
    >
      <TableHeader>
        <TableRow>
          {result.columns.map((column, i) => (
            <TableHead
              key={i}
              className={cn(
                column.kind === "value" && "text-right",
                i === 0 && stickyColumn,
              )}
            >
              {column.name}
            </TableHead>
          ))}
        </TableRow>
      </TableHeader>
      <TableBody>
        {result.rows.map((row, i) => (
          <TableRow key={i} className="font-body hover:bg-transparent">
            {result.columns.map((column, j) => (
              <TableCell
                key={j}
                title={format(row[j], column)}
                className={cn(
                  column.kind === "value" && "text-right",
                  j === 0 && stickyColumn,
                )}
              >
                <div className="max-w-64 truncate">
                  {format(row[j], column)}
                </div>
              </TableCell>
            ))}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function StatNumber({ text }: { text: string }) {
  return (
    <p className="max-w-full truncate font-display text-[min(4.5rem,45cqh,20cqw)]">
      {text}
    </p>
  );
}

function StatPlot({ result }: { result: TileResult }) {
  const value = columnsOf(result).values[0];
  return (
    <div className="flex size-full items-center justify-center">
      <StatNumber
        text={formatTileValue(result.rows[0][value.index], value.column)}
      />
    </div>
  );
}

function StatSparklinePlot({ result }: { result: TileResult }) {
  const chartColors = useChartColors();
  const { time, values } = columnsOf(result);
  const value = values[0];
  const total = result.total?.[0] ?? null;
  const group = plotTimeGroup(result.bucket);
  const data = result.rows.map((row) => ({
    time: String(row[time!.index]),
    value: toNumber(row[value.index]) ?? 0,
  }));
  return (
    <div className="flex size-full flex-col items-center justify-center gap-2">
      <StatNumber text={formatTileValue(total, value.column)} />
      <div className="h-[min(3rem,25cqh)] w-full">
        <PlotTooltipArea>
          <ResponsiveBarCanvas
            data={data}
            keys={["value"]}
            indexBy="time"
            colors={chartColors}
            margin={{ top: 0, right: 0, bottom: 0, left: 0 }}
            padding={0.2}
            valueScale={{ type: "linear", min: 0 }}
            axisTop={null}
            axisRight={null}
            axisBottom={null}
            axisLeft={null}
            enableGridY={false}
            enableLabel={false}
            tooltip={({ data: datum }) => (
              <PlotTooltip className="px-4 py-2">
                <p className="p-2">
                  {formatPlotTooltipDate(String(datum.time), group)}:{" "}
                  {formatTileValue(datum.value, value.column)}
                </p>
              </PlotTooltip>
            )}
          />
        </PlotTooltipArea>
      </div>
    </div>
  );
}

function hasData(chartType: TileChartType, result: TileResult): boolean {
  if (chartType === "stat_sparkline") {
    return (result.total ?? []).some((value) => value !== null);
  }
  return result.rows.length > 0;
}

export default function TilePlot({
  chartType,
  result,
  startDate,
  endDate,
}: {
  chartType: TileChartType;
  result: TileResult;
  startDate: string;
  endDate: string;
}) {
  const { ref, size } = usePlotSize();
  const plot = () => {
    switch (chartType) {
      case "line_time":
        return (
          <LineTimePlot
            result={result}
            size={size}
            startDate={startDate}
            endDate={endDate}
          />
        );
      case "bar_clustered_time":
      case "bar_stacked_time":
        return (
          <BarTimePlot
            result={result}
            stacked={chartType === "bar_stacked_time"}
            size={size}
          />
        );
      case "bar_clustered_categorical":
      case "bar_stacked_categorical":
        return (
          <BarCategoricalPlot
            result={result}
            stacked={chartType === "bar_stacked_categorical"}
            size={size}
          />
        );
      case "pie_categorical":
        return <PiePlot result={result} size={size} />;
      case "table_categorical":
        return <TablePlot result={result} />;
      case "stat":
        return <StatPlot result={result} />;
      case "stat_sparkline":
        return <StatSparklinePlot result={result} />;
    }
  };
  return (
    <div ref={ref} className="size-full">
      {hasData(chartType, result) ? (
        plot()
      ) : (
        // Short tiles hide the description and then the icon so the name still fits.
        <EmptyState
          icon={ChartLine}
          title="No data"
          description={
            <span className="[@container(max-height:8rem)]:hidden">
              Try a wider date range or change the query
            </span>
          }
          className="h-full p-2 border-none [@container(max-height:5rem)]:[&_svg]:hidden"
        />
      )}
    </div>
  );
}
