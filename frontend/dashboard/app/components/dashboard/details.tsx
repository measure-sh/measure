"use client";

import type {
  Dashboard,
  DashboardTile,
  TileControlValues,
  TileLayout,
  TileSpec,
} from "@/app/api/api_calls";
import type { ExprTreeCondition } from "@/app/api/filter_types";
import DateRangeSelect, {
  DateRange,
  type DateSelection,
  toDateSelection,
} from "@/app/components/date_range_select";
import {
  useAppsQuery,
  useAuthzAndMembersQuery,
  useDashboardQuery,
  useDashboardTileDataQuery,
  useDeleteDashboardMutation,
  useDeleteDashboardTileMutation,
  useSaveDashboardLayoutMutation,
} from "@/app/query/hooks";
import { appPlatform } from "@/app/utils/analytics/app_platform";
import { track } from "@/app/utils/analytics/track";
import { LayoutDashboard, Pencil, Plus, Trash2 } from "lucide-react";
import { useRouter, useSearchParams } from "next/navigation";
import { useEffect, useMemo, useState } from "react";
import ReactGridLayout, {
  useContainerWidth,
  verticalCompactor,
} from "react-grid-layout";
import "react-grid-layout/css/styles.css";
import "react-resizable/css/styles.css";
import { Button } from "../button";
import { Card } from "../card";
import DangerConfirmationDialog from "../danger_confirmation_dialog";
import EmptyState from "../empty_state";
import Pill from "../pill";
import SimpleTooltip from "../simple_tooltip";
import { Skeleton, SkeletonPlot } from "../skeleton";
import { Switch } from "../switch";
import { toastNegative, toastPositive } from "../toast";
import { formatDateToHumanReadableDateTime } from "../../utils/time_utils";
import { dashboardEventProps } from "./analytics";
import DashboardEditor from "./editor";
import TileEditor from "./tile_editor";
import TileError, { tileQueryErrorMessage } from "./tile_error";
import TilePlot from "./tile_plot";
import TileControls, {
  controlsFilterExpr,
  pickControls,
  withPicked,
} from "./tile_controls";

const MAX_TILES = 10;
const GRID_COLUMNS = 12;
const GRID_ROW_HEIGHT = 80;
const GRID_MARGIN = 16;
// Below this container width the tiles stack in one column and cannot be
// moved.
const MIN_GRID_WIDTH = 640;
const NEW_TILE_WIDTH = 6;
const NEW_TILE_HEIGHT = 4;
// Smallest tile size in grid units that fits the header and a readable chart.
const MIN_TILE_WIDTH = 4;
const MIN_TILE_HEIGHT = 3;
const MAX_TILE_HEIGHT = 20;
// Identifies the add tile placeholder in the grid layout.
const ADD_TILE_ID = "add-tile";

function Tile({
  appId,
  tile,
  range,
  controls,
  canChange,
  draggable,
  onRangeChange,
  onControlChange,
  onEdit,
  onRemoved,
}: {
  appId: string;
  tile: DashboardTile;
  range: DateSelection;
  controls: TileControlValues;
  canChange: boolean;
  draggable: boolean;
  onRangeChange: (range: DateSelection) => void;
  onControlChange: (field: string, condition: ExprTreeCondition | null) => void;
  onEdit: (tile: DashboardTile) => void;
  onRemoved: (tile: DashboardTile) => void;
}) {
  const deleteTile = useDeleteDashboardTileMutation();
  const [removeOpen, setRemoveOpen] = useState(false);
  const dataQuery = useDashboardTileDataQuery(
    appId,
    tile.dashboard_id,
    tile.id,
    tile.updated_at,
    range,
    controlsFilterExpr(controls),
  );

  const handleRemove = async () => {
    setRemoveOpen(false);
    try {
      await deleteTile.mutateAsync({
        appId,
        dashboardId: tile.dashboard_id,
        tileId: tile.id,
      });
      onRemoved(tile);
      toastPositive(`Tile ${tile.name} has been removed`);
    } catch (error) {
      toastNegative(
        `Error removing tile: ${error instanceof Error ? error.message : "Unknown error"}`,
      );
    }
  };

  return (
    <Card className="flex h-full flex-col gap-4 overflow-hidden p-5 font-body select-none">
      <div
        className={`tile-drag-handle flex items-start gap-2 ${draggable ? "cursor-grab active:cursor-grabbing" : ""}`}
      >
        <div className="flex min-w-0 flex-1 flex-col">
          <p className="truncate font-display">{tile.name}</p>
          {tile.description !== "" && (
            <SimpleTooltip content={tile.description}>
              <p className="line-clamp-2 wrap-anywhere text-xs text-muted-foreground">
                {tile.description}
              </p>
            </SimpleTooltip>
          )}
        </div>
        <div className="no-drag flex shrink-0 cursor-default">
          <SimpleTooltip content="Edit tile" align="end">
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label="Edit tile"
              disabled={!canChange}
              onClick={() => onEdit(tile)}
            >
              <Pencil />
            </Button>
          </SimpleTooltip>
          <SimpleTooltip content="Remove tile" align="end">
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label="Remove tile"
              disabled={!canChange}
              loading={deleteTile.isPending}
              onClick={() => setRemoveOpen(true)}
            >
              <Trash2 />
            </Button>
          </SimpleTooltip>
        </div>
      </div>
      <div className="flex min-w-0 flex-wrap gap-2">
        <DateRangeSelect
          selection={range}
          onChange={onRangeChange}
          className="flex-wrap gap-y-2 [&_input]:w-auto"
        />
        <TileControls
          appId={appId}
          spec={tile.spec}
          values={controls}
          onChange={onControlChange}
        />
      </div>
      {/* This container lets the states below use the height left by the header. */}
      <div className="flex min-h-0 w-full flex-1 items-center justify-center [container-type:size]">
        {dataQuery.status === "pending" && <SkeletonPlot className="p-0" />}
        {dataQuery.status === "error" && (
          <TileError message={tileQueryErrorMessage(dataQuery.error)} />
        )}
        {dataQuery.status === "success" && (
          <div className="size-full">
            <TilePlot
              chartType={tile.spec.chart_type}
              result={dataQuery.data}
              startDate={range.startDate}
              endDate={range.endDate}
            />
          </div>
        )}
      </div>
      <DangerConfirmationDialog
        body={
          <p className="font-body">
            Remove tile{" "}
            <span className="font-display font-bold">{tile.name}</span> from
            this dashboard? This cannot be undone.
          </p>
        }
        open={removeOpen}
        affirmativeText="Remove tile"
        cancelText="Cancel"
        onAffirmativeAction={handleRemove}
        onCancelAction={() => setRemoveOpen(false)}
      />
    </Card>
  );
}

function AddTileCard({ onAddTile }: { onAddTile: () => void }) {
  return (
    <EmptyState
      className="h-full"
      icon={LayoutDashboard}
      title="Add a tile"
      action={
        <Button variant="outline" onClick={onAddTile}>
          <Plus /> Add Tile
        </Button>
      }
    />
  );
}

function DashboardTiles({
  appId,
  dashboard,
  canChange,
  addTileLayout,
  rangeOf,
  controlsOf,
  onRangeChange,
  onControlChange,
  onEdit,
  onAddTile,
  onTileRemoved,
  onLayoutSaved,
}: {
  appId: string;
  dashboard: Dashboard;
  canChange: boolean;
  // Position of the add tile placeholder, or null when it is hidden.
  addTileLayout: TileLayout | null;
  rangeOf: (tileId: string) => DateSelection;
  controlsOf: (tile: DashboardTile) => TileControlValues;
  onRangeChange: (tileId: string, range: DateSelection) => void;
  onControlChange: (
    tile: DashboardTile,
    field: string,
    condition: ExprTreeCondition | null,
  ) => void;
  onEdit: (tile: DashboardTile) => void;
  onAddTile: () => void;
  onTileRemoved: (tile: DashboardTile) => void;
  onLayoutSaved: () => void;
}) {
  const saveLayout = useSaveDashboardLayoutMutation();
  const { width, containerRef, mounted } = useContainerWidth({
    measureBeforeMount: true,
  });
  const stacked = width < MIN_GRID_WIDTH;
  const tiles = dashboard.tiles;
  const layout = useMemo(
    () => [
      ...tiles.map((tile) => ({
        i: tile.id,
        ...tile.layout,
        minW: MIN_TILE_WIDTH,
        minH: MIN_TILE_HEIGHT,
        maxH: MAX_TILE_HEIGHT,
      })),
      ...(addTileLayout === null
        ? []
        : [
            {
              i: ADD_TILE_ID,
              ...addTileLayout,
              isDraggable: false,
              isResizable: false,
            },
          ]),
    ],
    [tiles, addTileLayout],
  );

  const tileProps = (tile: DashboardTile) => ({
    appId,
    tile,
    range: rangeOf(tile.id),
    controls: controlsOf(tile),
    canChange,
    onRangeChange: (range: DateSelection) => onRangeChange(tile.id, range),
    onControlChange: (field: string, condition: ExprTreeCondition | null) =>
      onControlChange(tile, field, condition),
    onEdit,
    onRemoved: onTileRemoved,
  });

  const handleLayoutStop = (
    nextWithPlaceholder: readonly (TileLayout & { i: string })[],
  ) => {
    const next = nextWithPlaceholder.filter((item) => item.i !== ADD_TILE_ID);
    const changed = next.some((item) => {
      const current = tiles.find((tile) => tile.id === item.i)?.layout;
      return (
        current === undefined ||
        current.x !== item.x ||
        current.y !== item.y ||
        current.w !== item.w ||
        current.h !== item.h
      );
    });
    if (!changed) {
      return;
    }
    saveLayout.mutate(
      {
        appId,
        dashboardId: dashboard.id,
        tiles: next.map(({ i, x, y, w, h }) => ({ id: i, x, y, w, h })),
      },
      {
        onSuccess: onLayoutSaved,
        onError: (error) => toastNegative(error.message),
      },
    );
  };

  return (
    <div ref={containerRef} className="w-full">
      {mounted && stacked && (
        <div className="flex flex-col gap-4">
          {sortedTiles(tiles).map((tile) => (
            <div key={tile.id} className="h-96">
              <Tile {...tileProps(tile)} draggable={false} />
            </div>
          ))}
          {addTileLayout !== null && (
            <div className="h-72">
              <AddTileCard onAddTile={onAddTile} />
            </div>
          )}
        </div>
      )}
      {mounted && !stacked && (
        <ReactGridLayout
          width={width}
          layout={layout}
          gridConfig={{
            cols: GRID_COLUMNS,
            rowHeight: GRID_ROW_HEIGHT,
            margin: [GRID_MARGIN, GRID_MARGIN],
            containerPadding: [0, 0],
          }}
          dragConfig={{
            enabled: canChange && !saveLayout.isPending,
            handle: ".tile-drag-handle",
            cancel: ".no-drag",
          }}
          resizeConfig={{ enabled: canChange && !saveLayout.isPending }}
          compactor={verticalCompactor}
          onDragStop={handleLayoutStop}
          onResizeStop={handleLayoutStop}
        >
          {tiles.map((tile) => (
            <div key={tile.id}>
              <Tile {...tileProps(tile)} draggable={canChange} />
            </div>
          ))}
          {addTileLayout !== null && (
            <div key={ADD_TILE_ID}>
              <AddTileCard onAddTile={onAddTile} />
            </div>
          )}
        </ReactGridLayout>
      )}
    </div>
  );
}

function sortedTiles(tiles: DashboardTile[]): DashboardTile[] {
  return [...tiles].sort(
    (a, b) => a.layout.y - b.layout.y || a.layout.x - b.layout.x,
  );
}

function overlaps(a: TileLayout, b: TileLayout): boolean {
  return (
    a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h
  );
}

// Put the new tile beside the last tile when there is room; otherwise, put it
// below the existing tiles.
function newTileLayout(tiles: DashboardTile[]): TileLayout {
  const below = {
    x: 0,
    y: Math.max(0, ...tiles.map((tile) => tile.layout.y + tile.layout.h)),
    w: NEW_TILE_WIDTH,
    h: NEW_TILE_HEIGHT,
  };
  const last = sortedTiles(tiles).at(-1);
  if (last === undefined) {
    return below;
  }
  const x = last.layout.x + last.layout.w;
  const { y, h } = last.layout;
  // A taller tile above can extend into this row, so end the space at the
  // nearest tile to the right that overlaps these rows.
  const end = Math.min(
    GRID_COLUMNS,
    ...tiles
      .filter(
        (tile) =>
          tile.layout.x >= x &&
          tile.layout.y < y + h &&
          y < tile.layout.y + tile.layout.h,
      )
      .map((tile) => tile.layout.x),
  );
  const right = { x, y, w: end - x, h };
  const free =
    right.w >= MIN_TILE_WIDTH &&
    tiles.every((tile) => !overlaps(tile.layout, right));
  return free ? right : below;
}

function DashboardHeader({
  dashboard,
  actions,
}: {
  dashboard: Dashboard | undefined;
  actions: {
    canChange: boolean;
    deleting: boolean;
    onEdit: () => void;
    onDelete: () => void;
  };
}) {
  if (dashboard === undefined) {
    return (
      <div className="flex flex-col gap-3 w-full">
        <Skeleton className="h-9 w-56" />
        <div className="flex flex-wrap gap-2">
          <Skeleton className="h-6.5 w-48 rounded-full" />
          <Skeleton className="h-6.5 w-52 rounded-full" />
        </div>
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-3 w-full">
      <div className="flex w-full items-center justify-between gap-4">
        <p className="font-display text-2xl truncate min-w-0 select-none">
          {dashboard.name}
        </p>
        <div className="flex flex-row gap-2 shrink-0">
          <SimpleTooltip content="Edit dashboard" align="end">
            <Button
              variant="outline"
              size="icon"
              aria-label="Edit dashboard"
              disabled={!actions.canChange}
              onClick={actions.onEdit}
            >
              <Pencil />
            </Button>
          </SimpleTooltip>
          <SimpleTooltip content="Delete dashboard" align="end">
            <Button
              variant="outline"
              size="icon"
              aria-label="Delete dashboard"
              disabled={!actions.canChange}
              loading={actions.deleting}
              onClick={actions.onDelete}
            >
              <Trash2 />
            </Button>
          </SimpleTooltip>
        </div>
      </div>
      {dashboard.description !== "" && (
        <SimpleTooltip content={dashboard.description}>
          <p className="line-clamp-2 wrap-anywhere text-sm text-muted-foreground font-body select-none">
            {dashboard.description}
          </p>
        </SimpleTooltip>
      )}
      <div className="flex flex-wrap gap-2 items-center">
        <Pill tooltip>
          {`Created by: ${dashboard.created_by_email ?? "Deleted user"}`}
        </Pill>
        <Pill tooltip>
          {`Updated: ${formatDateToHumanReadableDateTime(dashboard.updated_at)}`}
        </Pill>
      </div>
    </div>
  );
}

export default function DashboardDetails({
  teamId,
  appId,
  dashboardId,
}: {
  teamId: string;
  appId: string;
  dashboardId: string;
}) {
  const router = useRouter();
  const searchParams = useSearchParams();
  const dashboardQuery = useDashboardQuery(appId, dashboardId);
  const dashboard = dashboardQuery.data;
  const { data: apps = [] } = useAppsQuery(teamId);
  const platform = appPlatform(apps, appId);
  const entryPoint = searchParams.get("from") ?? "direct";
  const viewReady =
    dashboard !== undefined && apps.some((app) => app.id === appId);
  const deleteDashboard = useDeleteDashboardMutation();
  const { data: authzAndMembers } = useAuthzAndMembersQuery(teamId);
  const canChange = authzAndMembers?.can_change_dashboards === true;
  const [editorOpen, setEditorOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  // Tracks the tile being edited, "new" for a new tile, or null when closed.
  const [editingTile, setEditingTile] = useState<DashboardTile | "new" | null>(
    null,
  );

  // Date ranges, selected control values, and sync are page state. They are not
  // saved.
  const [defaultRange] = useState(() =>
    toDateSelection({
      dateRange: DateRange.Last6Hours,
      startDate: null,
      endDate: null,
    })!,
  );
  const [tileRanges, setTileRanges] = useState<Record<string, DateSelection>>(
    {},
  );
  const [syncedRange, setSyncedRange] = useState(defaultRange);
  const [tileControls, setTileControls] = useState<
    Record<string, TileControlValues>
  >({});
  const [syncedControls, setSyncedControls] = useState<TileControlValues>({});
  const [sync, setSync] = useState(true);
  const rangeOf = (tileId: string) =>
    sync ? syncedRange : (tileRanges[tileId] ?? defaultRange);
  const controlsOf = (tile: DashboardTile): TileControlValues =>
    sync
      ? pickControls(syncedControls, tile.spec.controls ?? [])
      : pickControls(tileControls[tile.id] ?? {}, tile.spec.controls ?? []);

  const handleRangeChange = (tileId: string, range: DateSelection) => {
    if (sync) {
      setSyncedRange(range);
    } else {
      setTileRanges({ ...tileRanges, [tileId]: range });
    }
  };

  const handleControlChange = (
    tile: DashboardTile,
    field: string,
    condition: ExprTreeCondition | null,
  ) => {
    if (sync) {
      setSyncedControls(withPicked(syncedControls, field, condition));
    } else {
      setTileControls({
        ...tileControls,
        [tile.id]: withPicked(tileControls[tile.id] ?? {}, field, condition),
      });
    }
  };

  const handleSyncChange = (next: boolean) => {
    if (!dashboard) {
      return;
    }
    const tiles = sortedTiles(dashboard.tiles);
    if (next) {
      setSyncedRange(tiles[0] ? rangeOf(tiles[0].id) : defaultRange);
      const synced: TileControlValues = {};
      const seen = new Set<string>();
      for (const tile of tiles) {
        const values = controlsOf(tile);
        for (const field of tile.spec.controls ?? []) {
          if (!seen.has(field)) {
            seen.add(field);
            if (values[field] !== undefined) {
              synced[field] = values[field];
            }
          }
        }
      }
      setSyncedControls(synced);
    } else {
      setTileRanges(
        Object.fromEntries(
          dashboard.tiles.map((tile) => [tile.id, syncedRange]),
        ),
      );
      setTileControls(
        Object.fromEntries(
          dashboard.tiles.map((tile) => [tile.id, controlsOf(tile)]),
        ),
      );
    }
    setSync(next);
  };

  // Track once the dashboard and app have loaded. Exclude their objects since
  // they change on every refetch.
  useEffect(() => {
    if (!viewReady) {
      return;
    }
    track(
      "dashboard_investigated",
      dashboardEventProps({ teamId, appId, platform, entryPoint }),
    );
  }, [viewReady, teamId, appId, dashboardId, platform, entryPoint]);

  const trackDashboardEvent = (name: string, props?: Record<string, unknown>) =>
    track(name, {
      ...dashboardEventProps({ teamId, appId, platform, entryPoint }),
      ...props,
    });

  const trackTileEvent = (name: string, spec: TileSpec) =>
    trackDashboardEvent(name, { chart_type: spec.chart_type });

  const tiles = dashboard?.tiles;
  const addTileLayout = useMemo(() => newTileLayout(tiles ?? []), [tiles]);

  const handleDelete = async () => {
    setDeleteOpen(false);
    try {
      await deleteDashboard.mutateAsync({ appId, dashboardId });
      trackDashboardEvent("dashboard_deleted");
      toastPositive(`Dashboard ${dashboard?.name} has been deleted`);
      router.push(`/${teamId}/dashboards`);
    } catch (error) {
      toastNegative(
        `Error deleting dashboard: ${error instanceof Error ? error.message : "Unknown error"}`,
      );
    }
  };

  if (dashboardQuery.isError) {
    return (
      <div className="flex flex-col items-start w-full">
        <div className="py-4" />
        <p className="font-body text-sm">
          Error fetching dashboard, please refresh page to try again
        </p>
      </div>
    );
  }

  const editedTile =
    editingTile === null || editingTile === "new" ? null : editingTile;

  return (
    <div className="flex flex-col items-start w-full">
      <div className="py-4" />
      <DashboardHeader
        dashboard={dashboard}
        actions={{
          canChange,
          deleting: deleteDashboard.isPending,
          onEdit: () => setEditorOpen(true),
          onDelete: () => setDeleteOpen(true),
        }}
      />
      <div className="py-4" />

      {dashboard === undefined && <Skeleton className="w-full h-96" />}

      {dashboard && dashboard.tiles.length > 1 && (
        <>
          <div className="flex items-center gap-2 font-body">
            <Switch
              id="dashboard-sync-controls"
              checked={sync}
              onCheckedChange={handleSyncChange}
            />
            <label htmlFor="dashboard-sync-controls" className="text-sm">
              Sync shared controls across tiles
            </label>
          </div>
          <div className="py-4" />
        </>
      )}

      {dashboard && dashboard.tiles.length === 0 && (
        <EmptyState
          className="h-144"
          icon={LayoutDashboard}
          title="No tiles yet"
          action={
            <Button
              variant="outline"
              disabled={!canChange}
              onClick={() => setEditingTile("new")}
            >
              <Plus /> Add Tile
            </Button>
          }
        />
      )}

      {dashboard && dashboard.tiles.length > 0 && (
        <DashboardTiles
          appId={appId}
          dashboard={dashboard}
          canChange={canChange}
          addTileLayout={
            canChange && dashboard.tiles.length < MAX_TILES
              ? addTileLayout
              : null
          }
          rangeOf={rangeOf}
          controlsOf={controlsOf}
          onRangeChange={handleRangeChange}
          onControlChange={handleControlChange}
          onEdit={setEditingTile}
          onAddTile={() => setEditingTile("new")}
          onTileRemoved={(tile) =>
            trackTileEvent("dashboard_tile_removed", tile.spec)
          }
          onLayoutSaved={() => trackDashboardEvent("dashboard_layout_changed")}
        />
      )}

      {dashboard !== undefined && (
        <>
          <TileEditor
            appId={appId}
            dashboardId={dashboard.id}
            target={editedTile ?? { layout: addTileLayout }}
            range={
              editedTile !== null
                ? rangeOf(editedTile.id)
                : sync
                  ? syncedRange
                  : defaultRange
            }
            open={editingTile !== null}
            onOpenChange={(open) => !open && setEditingTile(null)}
            onPreview={(spec) =>
              trackTileEvent("dashboard_tile_previewed", spec)
            }
            onSaved={(spec) =>
              trackTileEvent(
                editedTile === null
                  ? "dashboard_tile_added"
                  : "dashboard_tile_edited",
                spec,
              )
            }
          />
          <DashboardEditor
            appId={appId}
            dashboard={dashboard}
            open={editorOpen}
            onOpenChange={setEditorOpen}
            onSaved={() => trackDashboardEvent("dashboard_edited")}
          />
          <DangerConfirmationDialog
            body={
              <p className="font-body">
                Delete dashboard{" "}
                <span className="font-display font-bold">{dashboard.name}</span>{" "}
                and its tiles? This cannot be undone.
              </p>
            }
            open={deleteOpen}
            affirmativeText="Delete dashboard"
            cancelText="Cancel"
            onAffirmativeAction={handleDelete}
            onCancelAction={() => setDeleteOpen(false)}
          />
        </>
      )}
    </div>
  );
}
