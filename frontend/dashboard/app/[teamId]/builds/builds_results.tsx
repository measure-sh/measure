"use client";

import {
  type Build,
  type BuildFile,
  downloadBuildFile,
  emptyBuildsResponse,
} from "@/app/api/api_calls";
import { Button } from "@/app/components/button";
import EmptyState from "@/app/components/empty_state";
import type { FilterStatus } from "@/app/components/filter_bar/use_filter_page";
import LoadingBar from "@/app/components/loading_bar";
import Paginator from "@/app/components/paginator";
import SimpleTooltip from "@/app/components/simple_tooltip";
import { SkeletonListPage } from "@/app/components/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/app/components/table";
import type { useBuildsQuery } from "@/app/query/hooks";
import { Download, Package } from "lucide-react";
import { formatDateToHumanReadableDateTime } from "@/app/utils/time_utils";

export default function BuildsResults({
  status,
  query,
  filterExprHasIssues,
  onNextPage,
  onPrevPage,
  downloadsDisabled = false,
}: {
  status: FilterStatus;
  query: ReturnType<typeof useBuildsQuery>;
  filterExprHasIssues: boolean;
  onNextPage: () => void;
  onPrevPage: () => void;
  downloadsDisabled?: boolean;
}) {
  const builds = query.data ?? emptyBuildsResponse;
  const listEmpty =
    (builds.results?.length ?? 0) === 0 && !builds.meta.previous;

  return (
    <>
      {status.kind === "error" && (
        <p className="text-lg font-display">{status.message}</p>
      )}

      {(status.kind === "loading" || status.kind === "ready") &&
        query.status === "pending" && <SkeletonListPage />}

      {query.status === "error" && !filterExprHasIssues && (
        <p className="text-lg font-display">
          Error fetching list of builds, please change filters, refresh page or
          select a different app to try again
        </p>
      )}

      {query.status === "success" && listEmpty && (
        <EmptyState
          icon={Package}
          title="No builds found"
          description="Try a wider time range or different filters"
          className="h-144"
        />
      )}

      {query.status === "success" && !listEmpty && (
        <div className="flex flex-col items-center w-full">
          <div className="self-end">
            <Paginator
              prevEnabled={query.isFetching ? false : builds.meta.previous}
              nextEnabled={query.isFetching ? false : builds.meta.next}
              displayText=""
              onNext={onNextPage}
              onPrev={onPrevPage}
            />
          </div>
          <div
            className={`py-4 w-full ${query.isFetching ? "visible" : "invisible"}`}
          >
            <LoadingBar />
          </div>
          <BuildsTable
            builds={builds.results}
            downloadsDisabled={downloadsDisabled}
          />
        </div>
      )}
    </>
  );
}

function BuildsTable({
  builds,
  downloadsDisabled,
}: {
  builds: Build[];
  downloadsDisabled: boolean;
}) {
  return (
    <Table className="font-display select-none">
      <TableHeader>
        <TableRow>
          <TableHead className="w-[60%]">Build</TableHead>
          <TableHead className="w-[40%] text-right">Files</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {builds?.map((build) => (
          <BuildRow
            key={buildKey(build)}
            build={build}
            downloadsDisabled={downloadsDisabled}
          />
        ))}
      </TableBody>
    </Table>
  );
}

function BuildRow({
  build,
  downloadsDisabled,
}: {
  build: Build;
  downloadsDisabled: boolean;
}) {
  const { title, subtitle } = describeBuild(build);

  return (
    <TableRow
      data-testid="build-row"
      className="font-body hover:bg-transparent"
    >
      <TableCell className="w-[60%] align-top">
        <p className="truncate select-none">{title}</p>
        {subtitle && (
          <>
            <div className="py-0.5" />
            <p className="text-xs truncate text-muted-foreground select-none">
              {subtitle}
            </p>
          </>
        )}
      </TableCell>
      <TableCell className="w-[40%] align-top">
        <div className="flex flex-col items-end gap-2">
          {build.files?.map((file) => (
            <FileRow key={file.id} file={file} disabled={downloadsDisabled} />
          ))}
        </div>
      </TableCell>
    </TableRow>
  );
}

function FileRow({ file, disabled }: { file: BuildFile; disabled: boolean }) {
  const url = `/api${file.download_url}`;

  return (
    <div className="flex items-center gap-4 py-0.5">
      <div className="flex flex-col items-end gap-0.5">
        <p className="text-xs truncate text-muted-foreground select-none">
          {file.mapping_type}
        </p>
        <p className="text-xs truncate text-muted-foreground select-none">
          {formatDateToHumanReadableDateTime(file.last_updated)}
        </p>
      </div>
      {disabled ? (
        <Button variant="outline" size="icon" aria-label="Download" disabled>
          <Download />
        </Button>
      ) : (
        <SimpleTooltip content="Download" align="end">
          <Button
            variant="outline"
            size="icon"
            render={
              <a
                href={url}
                download
                aria-label="Download"
                onClick={(e) => {
                  e.preventDefault();
                  downloadBuildFile(url);
                }}
              />
            }
          >
            <Download />
          </Button>
        </SimpleTooltip>
      )}
    </div>
  );
}

// A build has no id of its own: it is an app version, an Over-The-Air patch,
// or a patch against a version, so those three fields together identify it.
function buildKey(build: Build): string {
  return JSON.stringify([
    build.version_name,
    build.version_code,
    build.patch_id,
  ]);
}

// An Over-The-Air patch has no app version, so the title falls back to the
// patch version, and then to the patch id.
function describeBuild(build: Build): {
  title: string;
  subtitle: string | null;
} {
  if (build.version_name) {
    return {
      title: `${build.version_name} (${build.version_code})`,
      subtitle: null,
    };
  }
  if (build.patch_version) {
    return {
      title: `patch_version: ${build.patch_version}`,
      subtitle: `patch_id: ${build.patch_id}`,
    };
  }
  return { title: `patch_id: ${build.patch_id}`, subtitle: null };
}
