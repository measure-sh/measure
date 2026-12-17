"use client";

import type { DashboardListItem } from "@/app/api/api_calls";
import { ApiError } from "@/app/api/api_error";
import FilterBar from "@/app/components/filter_bar/filter_bar";
import { useFilterPage } from "@/app/components/filter_bar/use_filter_page";
import {
  DASHBOARDS_LIMIT,
  paginationOffsetUrlKey,
  useAuthzAndMembersQuery,
  useDashboardsQuery,
  usePinnedDashboardsQuery,
  useReorderPinnedDashboardsMutation,
  useSetDashboardPinnedMutation,
} from "@/app/query/hooks";
import { appPlatform } from "@/app/utils/analytics/app_platform";
import { track } from "@/app/utils/analytics/track";
import {
  ArrowUpDown,
  Check,
  LayoutDashboard,
  Plus,
  Search,
  X,
} from "lucide-react";
import { DateTime } from "luxon";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useState } from "react";
import { Button } from "../button";
import DebounceTextInput from "../debounce_text_input";
import EmptyState from "../empty_state";
import LoadingBar from "../loading_bar";
import Paginator from "../paginator";
import RowLinkCell from "../row_link_cell";
import SimpleTooltip from "../simple_tooltip";
import { Skeleton, SkeletonTable } from "../skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "../table";
import { toastNegative } from "../toast";
import { dashboardEventProps } from "./analytics";
import DashboardEditor from "./editor";
import { dashboardHref } from "./format";
import DashboardPinnedCard, { DashboardPinButton } from "./pinned_card";

const searchUrlKey = "q";

export default function DashboardsOverview({ teamId }: { teamId: string }) {
  const router = useRouter();
  const searchParams = useSearchParams();
  const search = searchParams.get(searchUrlKey) ?? "";
  const {
    value,
    apps,
    keys,
    keyGroups,
    customKeysTruncated,
    keysUnavailable,
    status: filterStatus,
    paginationOffset,
    onChange,
    nextPage,
    prevPage,
    setPageUrlKey,
  } = useFilterPage({
    teamId,
    entity: "dashboards",
    paginationLimit: DASHBOARDS_LIMIT,
  });
  const readyValue = filterStatus.kind === "ready" ? value : null;
  const dashboardsQuery = useDashboardsQuery(
    readyValue?.app.id,
    search,
    paginationOffset,
  );
  const dashboards = dashboardsQuery.data?.results;
  const pinnedQuery = usePinnedDashboardsQuery(readyValue?.app.id);
  const setDashboardPinned = useSetDashboardPinnedMutation();
  const reorderPinned = useReorderPinnedDashboardsMutation();
  // The pinned dashboards in the order the user is arranging, and their app,
  // or null outside reorder mode.
  const [reorderDraft, setReorderDraft] = useState<{
    appId: string;
    dashboards: DashboardListItem[];
  } | null>(null);
  const reorderDashboards = reorderDraft?.dashboards ?? null;
  // Clear draft on app switch.
  const appId = value?.app.id;
  const [draftAppId, setDraftAppId] = useState(appId);
  if (appId !== undefined && appId !== draftAppId) {
    setDraftAppId(appId);
    setReorderDraft(null);
  }
  const pinned = reorderDashboards ?? pinnedQuery.data?.results;
  const { data: authzAndMembers } = useAuthzAndMembersQuery(teamId);
  const canChangeDashboards = authzAndMembers?.can_change_dashboards === true;
  const [editorOpen, setEditorOpen] = useState(false);
  // The app has no dashboards at all, as opposed to none matching the search.
  const noDashboards =
    dashboards?.length === 0 && search === "" && paginationOffset === 0;

  // DebounceTextInput calls onChange with its initial value once its debounce
  // ends after mount. Resetting the offset on that call would send a user who
  // opened a later page back to the first page.
  const handleSearch = (text: string) => {
    if (text === search) {
      return;
    }
    setPageUrlKey(searchUrlKey, text);
    setPageUrlKey(paginationOffsetUrlKey, "0");
  };

  const pinPending = (dashboard: DashboardListItem) =>
    setDashboardPinned.isPending &&
    setDashboardPinned.variables.dashboardId === dashboard.id;

  const togglePinned = async (dashboard: DashboardListItem) => {
    try {
      await setDashboardPinned.mutateAsync({
        appId: dashboard.app_id,
        dashboardId: dashboard.id,
        pinned: !dashboard.pinned,
      });
      track(
        dashboard.pinned ? "dashboard_unpinned" : "dashboard_pinned",
        dashboardEventProps({
          teamId,
          appId: dashboard.app_id,
          platform: appPlatform(apps, dashboard.app_id),
        }),
      );
    } catch (error) {
      toastNegative(
        `Error ${dashboard.pinned ? "unpinning" : "pinning"} dashboard: ${error instanceof Error ? error.message : "Unknown error"}`,
      );
    }
  };

  const moveInDraft = (index: number, offset: number) => {
    const dashboards = [...reorderDashboards!];
    [dashboards[index], dashboards[index + offset]] = [
      dashboards[index + offset],
      dashboards[index],
    ];
    setReorderDraft({ appId: reorderDraft!.appId, dashboards });
  };

  const saveOrder = async () => {
    const draft = reorderDraft!;
    setReorderDraft(null);
    const unchanged = draft.dashboards.every(
      (dashboard, i) => dashboard.id === pinnedQuery.data?.results[i]?.id,
    );
    if (unchanged) {
      return;
    }
    try {
      await reorderPinned.mutateAsync({
        appId: draft.appId,
        dashboards: draft.dashboards,
      });
    } catch (error) {
      if (error instanceof ApiError && error.status === 409) {
        toastNegative(
          "Pinned dashboards changed before your reorder, please try again",
        );
        return;
      }
      toastNegative(
        `Error reordering pinned dashboards: ${error instanceof Error ? error.message : "Unknown error"}`,
      );
    }
  };

  return (
    <div className="flex flex-col items-start">
      <div className="py-4" />

      <div className="flex w-full items-start gap-4">
        <div className="flex-1">
          <FilterBar
            entity="dashboards"
            teamId={teamId}
            value={value}
            apps={apps}
            keys={keys}
            keyGroups={keyGroups}
            customKeysTruncated={customKeysTruncated}
            keysUnavailable={keysUnavailable}
            status={filterStatus}
            showFilterExpr={false}
            showDateRange={false}
            onChange={onChange}
          />
        </div>
        {readyValue !== null && (
          <Button
            variant="outline"
            disabled={!canChangeDashboards}
            onClick={() => setEditorOpen(true)}
          >
            <Plus /> Create Dashboard
          </Button>
        )}
      </div>
      <div className="py-4" />

      {filterStatus.kind === "error" && (
        <p className="text-lg font-display">{filterStatus.message}</p>
      )}

      {readyValue !== null && !noDashboards && (
        <>
          <div className="flex w-full items-center justify-between gap-4">
            <p className="font-display text-xl">Pinned Dashboards</p>
            {reorderDashboards !== null ? (
              <div className="flex gap-2">
                <SimpleTooltip content="Cancel reorder" align="end">
                  <Button
                    variant="outline"
                    size="icon"
                    aria-label="Cancel reorder"
                    onClick={() => setReorderDraft(null)}
                  >
                    <X />
                  </Button>
                </SimpleTooltip>
                <SimpleTooltip content="Save order" align="end">
                  <Button
                    variant="outline"
                    size="icon"
                    aria-label="Save order"
                    onClick={saveOrder}
                  >
                    <Check />
                  </Button>
                </SimpleTooltip>
              </div>
            ) : (
              (pinnedQuery.data?.results.length ?? 0) > 1 && (
                <SimpleTooltip content="Reorder pinned dashboards" align="end">
                  <Button
                    variant="outline"
                    size="icon"
                    aria-label="Reorder pinned dashboards"
                    disabled={!canChangeDashboards || pinnedQuery.isFetching}
                    onClick={() =>
                      setReorderDraft({
                        appId: readyValue.app.id,
                        dashboards: pinnedQuery.data!.results,
                      })
                    }
                  >
                    <ArrowUpDown />
                  </Button>
                </SimpleTooltip>
              )
            )}
          </div>
          <div className="py-2" />
          {pinnedQuery.isPending && <Skeleton className="w-full h-40" />}
          {pinnedQuery.isError && (
            <p className="text-lg font-display">
              Error fetching pinned dashboards, please refresh page to try again
            </p>
          )}
          {pinned?.length === 0 && (
            <p className="w-full rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground font-body">
              Pin a dashboard to see it here
            </p>
          )}
          {pinned && pinned.length > 0 && (
            <div className="flex flex-col w-full gap-4">
              {pinned.map((dashboard, i) => (
                <DashboardPinnedCard
                  key={dashboard.id}
                  teamId={teamId}
                  dashboard={dashboard}
                  reordering={reorderDashboards !== null}
                  isFirst={i === 0}
                  isLast={i === pinned.length - 1}
                  pinDisabled={!canChangeDashboards || pinPending(dashboard)}
                  onMoveUp={() => moveInDraft(i, -1)}
                  onMoveDown={() => moveInDraft(i, 1)}
                  onUnpin={() => togglePinned(dashboard)}
                />
              ))}
            </div>
          )}
          <div className="py-6" />

          <p className="font-display text-xl">All Dashboards</p>
          <div className="py-2" />
          <div className="flex w-full items-center justify-between gap-4">
            <div className="relative w-64">
              <Search className="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground pointer-events-none" />
              <DebounceTextInput
                className="pl-8"
                id="dashboard-search"
                placeholder="Search dashboards..."
                initialValue={search}
                onChange={handleSearch}
              />
            </div>
            <Paginator
              prevEnabled={
                !dashboardsQuery.isFetching &&
                (dashboardsQuery.data?.meta.previous ?? false)
              }
              nextEnabled={
                !dashboardsQuery.isFetching &&
                (dashboardsQuery.data?.meta.next ?? false)
              }
              displayText=""
              onNext={nextPage}
              onPrev={prevPage}
            />
          </div>
          <div
            className={`py-4 w-full ${dashboardsQuery.isFetching && !dashboardsQuery.isPending ? "visible" : "invisible"}`}
          >
            <LoadingBar />
          </div>
        </>
      )}

      {(filterStatus.kind === "loading" ||
        (readyValue !== null && dashboardsQuery.isPending)) && (
        <SkeletonTable rows={5} columns={4} />
      )}

      {readyValue !== null && dashboardsQuery.isError && (
        <p className="text-lg font-display">
          Error fetching list of dashboards, please change filters, refresh page
          or select a different app to try again
        </p>
      )}

      {readyValue !== null && dashboards?.length === 0 && !noDashboards && (
        <EmptyState
          className="h-144"
          icon={Search}
          title="No dashboards match your search"
          description="Try a different name."
        />
      )}

      {readyValue !== null && noDashboards && (
        <EmptyState
          className="h-144"
          icon={LayoutDashboard}
          title="No dashboards yet"
          description="Create a dashboard to chart events and spans of your app."
          action={
            <Button
              variant="outline"
              disabled={!canChangeDashboards}
              onClick={() => setEditorOpen(true)}
            >
              <Plus /> Create Dashboard
            </Button>
          }
        />
      )}

      {readyValue !== null && dashboards && dashboards.length > 0 && (
        <Table className="table-auto font-display select-none overflow-hidden max-lg:min-w-180">
          <TableHeader>
            <TableRow>
              <TableHead className="w-[75%]">Dashboard</TableHead>
              <TableHead className="w-[25%] text-center">Created by</TableHead>
              <TableHead className="w-px whitespace-nowrap text-center">
                Updated
              </TableHead>
              <TableHead className="w-12" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {dashboards.map((dashboard) => {
              const href = dashboardHref(
                teamId,
                dashboard,
                "dashboards_overview_list",
              );
              return (
                <TableRow
                  key={dashboard.id}
                  className="font-body cursor-pointer"
                  tabIndex={0}
                  onKeyDown={(e) => {
                    // Keys pressed on the pin button reach the row too, and
                    // must not open the dashboard.
                    if (e.target !== e.currentTarget) {
                      return;
                    }
                    if (e.key === "Enter" || e.key === " ") {
                      e.preventDefault();
                      router.push(href);
                    }
                  }}
                >
                  <TableCell className="relative p-0 max-w-0">
                    <SimpleTooltip content={dashboard.name}>
                      <Link
                        href={href}
                        className="absolute inset-0 z-10"
                        tabIndex={-1}
                        aria-label={dashboard.name}
                      />
                    </SimpleTooltip>
                    <p className="p-4 truncate">{dashboard.name}</p>
                  </TableCell>
                  <RowLinkCell href={href} className="text-center max-w-0">
                    <p className="truncate">
                      {dashboard.created_by_email ?? "Deleted user"}
                    </p>
                  </RowLinkCell>
                  <RowLinkCell
                    href={href}
                    className="text-center whitespace-nowrap"
                  >
                    {DateTime.fromISO(dashboard.updated_at).toRelative()}
                  </RowLinkCell>
                  <TableCell className="w-12 text-center py-0">
                    {/* Pinning or unpinning is disallowed during reorder. */}
                    <DashboardPinButton
                      pinned={dashboard.pinned}
                      disabled={
                        !canChangeDashboards ||
                        pinPending(dashboard) ||
                        reorderDashboards !== null
                      }
                      onClick={() => togglePinned(dashboard)}
                    />
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      )}

      {readyValue !== null && (
        <DashboardEditor
          appId={readyValue.app.id}
          dashboard={null}
          open={editorOpen}
          onOpenChange={setEditorOpen}
          onSaved={(dashboard) => {
            track(
              "dashboard_created",
              dashboardEventProps({
                teamId,
                appId: dashboard.app_id,
                platform: appPlatform(apps, dashboard.app_id),
              }),
            );
            router.push(
              dashboardHref(teamId, dashboard, "dashboards_overview_created"),
            );
          }}
        />
      )}
    </div>
  );
}
