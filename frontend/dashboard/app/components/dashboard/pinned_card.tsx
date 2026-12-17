"use client";

import type { DashboardListItem } from "@/app/api/api_calls";
import { DateRange, toDateSelection } from "@/app/components/date_range_select";
import { useDashboardTileDataQuery } from "@/app/query/hooks";
import { ArrowDown, ArrowUp, LayoutDashboard, Pin } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { Button } from "../button";
import { Card } from "../card";
import EmptyState from "../empty_state";
import SimpleTooltip from "../simple_tooltip";
import { Skeleton } from "../skeleton";
import { dashboardHref } from "./format";
import { tileQueryErrorMessage } from "./tile_error";
import TilePlot from "./tile_plot";

export function DashboardPinButton({
  pinned,
  disabled,
  onClick,
}: {
  pinned: boolean;
  disabled: boolean;
  onClick: () => void;
}) {
  return (
    <SimpleTooltip content={pinned ? "Unpin" : "Pin"} side="top" align="center">
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={pinned ? "Unpin dashboard" : "Pin dashboard"}
        aria-pressed={pinned}
        disabled={disabled}
        onClick={onClick}
        className={pinned ? undefined : "text-muted-foreground"}
      >
        <Pin fill={pinned ? "currentColor" : "none"} />
      </Button>
    </SimpleTooltip>
  );
}

function PreviewPlot({
  dashboard,
  href,
}: {
  dashboard: DashboardListItem;
  href: string | null;
}) {
  const router = useRouter();
  const tile = dashboard.preview_tile;
  // Compute the range once so renders don't create a new query key as time moves.
  const [range] = useState(() =>
    toDateSelection({
      dateRange: DateRange.Last6Hours,
      startDate: null,
      endDate: null,
    })!,
  );
  const dataQuery = useDashboardTileDataQuery(
    tile ? dashboard.app_id : undefined,
    dashboard.id,
    tile?.id ?? "",
    tile?.updated_at ?? "",
    range,
    // The card has no controls, so its tile runs without a controls filter.
    null,
  );

  if (tile === null) {
    return (
      <EmptyState
        className="h-full"
        icon={LayoutDashboard}
        title="No tiles yet"
        description="Open the dashboard to add a tile."
      />
    );
  }
  return (
    <div className="flex h-full flex-col gap-1">
      <p className="font-display text-xs text-muted-foreground truncate">
        {tile.name} · {range.dateRange}
      </p>
      {/* The plot is raised above the card link so hovering shows its tooltip.
          A click on the plot opens the dashboard like the rest of the card. */}
      <div
        className={`relative z-20 min-h-0 flex-1 ${href === null ? "" : "cursor-pointer"}`}
        onClick={() => href !== null && router.push(href)}
      >
        {dataQuery.isPending && <Skeleton className="h-full w-full" />}
        {dataQuery.isError && (
          <p className="text-sm text-muted-foreground line-clamp-6 font-mono">
            {tileQueryErrorMessage(dataQuery.error)}
          </p>
        )}
        {dataQuery.isSuccess && (
          <TilePlot
            chartType={tile.spec.chart_type}
            result={dataQuery.data}
            startDate={range.startDate}
            endDate={range.endDate}
          />
        )}
      </div>
    </div>
  );
}

export default function DashboardPinnedCard({
  teamId,
  dashboard,
  reordering,
  isFirst,
  isLast,
  pinDisabled,
  onMoveUp,
  onMoveDown,
  onUnpin,
}: {
  teamId: string;
  dashboard: DashboardListItem;
  reordering: boolean;
  isFirst: boolean;
  isLast: boolean;
  pinDisabled: boolean;
  onMoveUp: () => void;
  onMoveDown: () => void;
  onUnpin: () => void;
}) {
  // While the user reorders the pinned dashboards, the card has no link, so a
  // click cannot leave the page and lose the unsaved order.
  const href = reordering
    ? null
    : dashboardHref(teamId, dashboard, "dashboards_overview_pinned");

  return (
    <Card className="relative w-full p-5 font-body select-none has-[a:focus-visible]:ring-[3px] has-[a:focus-visible]:ring-ring/50">
      {href !== null && (
        <Link
          href={href}
          className="absolute inset-0 z-10 rounded-lg outline-none"
          aria-label={dashboard.name}
        />
      )}
      <div className="flex flex-col gap-4">
        <div className="flex items-start justify-between gap-4">
          <p className="font-display text-lg truncate min-w-0">
            {dashboard.name}
          </p>
          {reordering ? (
            <div className="flex shrink-0">
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={`Move ${dashboard.name} up`}
                disabled={isFirst}
                onClick={onMoveUp}
              >
                <ArrowUp />
              </Button>
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={`Move ${dashboard.name} down`}
                disabled={isLast}
                onClick={onMoveDown}
              >
                <ArrowDown />
              </Button>
            </div>
          ) : (
            <div className="relative z-20">
              <DashboardPinButton
                pinned
                disabled={pinDisabled}
                onClick={onUnpin}
              />
            </div>
          )}
        </div>
        <div className="h-40">
          <PreviewPlot dashboard={dashboard} href={href} />
        </div>
      </div>
    </Card>
  );
}
