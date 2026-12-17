"use client";

import type {
  DashboardTile,
  TileControlValues,
  TileLayout,
  TileSpec,
} from "@/app/api/api_calls";
import DateRangeSelect, {
  type DateSelection,
} from "@/app/components/date_range_select";
import {
  useSaveDashboardTileMutation,
  useTileCollectionsQuery,
  useTileQueryPreviewQuery,
} from "@/app/query/hooks";
import { ApiError } from "@/app/api/api_error";
import { underlineLinkStyle } from "@/app/utils/shared_styles";
import { ChartLine, Play } from "lucide-react";
import Link from "next/link";
import { type SubmitEventHandler, useEffect, useState } from "react";
import { Button } from "../button";
import { Card } from "../card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "../dialog";
import EmptyState from "../empty_state";
import { Input } from "../input";
import { SkeletonPlot } from "../skeleton";
import { toastNegative, toastPositive } from "../toast";
import { fieldsKey, specFieldsStatus, specProblem } from "./builder_spec";
import TileBuilder, { useLoadSpecFields, useSpecFields } from "./tile_builder";
import TileControls, {
  controlsFilterExpr,
  pickControls,
  withPicked,
} from "./tile_controls";
import TileError, { tileQueryErrorMessage } from "./tile_error";
import TilePlot from "./tile_plot";

const EMPTY_SPEC: TileSpec = { chart_type: "line_time", calculations: [] };

interface TileEditorProps {
  appId: string;
  dashboardId: string;
  // Existing tile to edit, or the layout for a new tile.
  target: DashboardTile | { layout: TileLayout };
  range: DateSelection;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onPreview: (spec: TileSpec) => void;
  onSaved: (spec: TileSpec) => void;
}

export default function TileEditor(props: TileEditorProps) {
  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent
        // Only new tiles have a description, so omit aria-describedby for existing
        // tiles to avoid a Radix warning.
        {...("id" in props.target ? { "aria-describedby": undefined } : {})}
        className="bg-background text-foreground sm:max-w-3xl max-h-[90vh] overflow-y-auto"
      >
        {/* Mount only while open so cancelled edits are discarded on close. */}
        {props.open && <TileEditorForm {...props} />}
      </DialogContent>
    </Dialog>
  );
}

function TileEditorForm({
  appId,
  dashboardId,
  target,
  range: initialRange,
  onOpenChange,
  onPreview,
  onSaved,
}: TileEditorProps) {
  const tile = "id" in target ? target : null;
  const [name, setName] = useState(tile?.name ?? "");
  const [description, setDescription] = useState(tile?.description ?? "");
  const [spec, setSpec] = useState(tile?.spec ?? EMPTY_SPEC);
  // A change that needs other field lists applies after they load, so the
  // builder only shows a spec whose fields have loaded.
  const [changeLoading, setChangeLoading] = useState(false);
  // Builder inputs keep their own selection, so remount the builder to reset
  // them to the spec when a change is dropped.
  const [builderKey, setBuilderKey] = useState(0);
  const fields = useSpecFields(appId, spec);
  const fieldsStatus = specFieldsStatus(fields);
  const loadSpecFields = useLoadSpecFields(appId);
  const collectionsQuery = useTileCollectionsQuery(appId);
  const [range, setRange] = useState(initialRange);
  // The error returned by the backend when saving the spec.
  const [specError, setSpecError] = useState<string | null>(null);
  // Keep the preview on the last spec the user ran.
  const [ranSpec, setRanSpec] = useState<TileSpec | null>(null);
  const [controls, setControls] = useState<TileControlValues>({});
  const ranControls = pickControls(controls, ranSpec?.controls ?? []);
  const previewQuery = useTileQueryPreviewQuery(
    appId,
    ranSpec,
    range,
    controlsFilterExpr(ranControls),
  );
  const saveTile = useSaveDashboardTileMutation();

  // Nothing has changed before the first load completes, so a failed first
  // load closes the editor.
  const loadFailed = collectionsQuery.isError || fieldsStatus === "error";
  useEffect(() => {
    if (loadFailed) {
      toastNegative("Error loading tile editor, please try again");
      onOpenChange(false);
    }
  }, [loadFailed, onOpenChange]);

  const changeSpec = async (next: TileSpec) => {
    if (fieldsKey(next) === fieldsKey(spec)) {
      setSpec(next);
      return;
    }
    setChangeLoading(true);
    try {
      await loadSpecFields(next);
      setSpec(next);
    } catch {
      toastNegative("Error loading fields, please try again");
      setBuilderKey((key) => key + 1);
    } finally {
      setChangeLoading(false);
    }
  };

  const builderLoading =
    changeLoading || fieldsStatus !== "ready" || !collectionsQuery.isSuccess;
  const runProblem = specProblem(spec, fields);
  const saveProblem = name.trim() === "" ? "Give the tile a name" : runProblem;

  const runPreview = () => {
    setSpecError(null);
    onPreview(spec);
    if (JSON.stringify(spec) === JSON.stringify(ranSpec)) {
      previewQuery.refetch();
      return;
    }
    setRanSpec(spec);
  };

  const previewContent = () => {
    if (specError !== null) {
      return (
        <Card className="size-full p-5">
          <TileError message={specError} />
        </Card>
      );
    }
    if (previewQuery.isFetching) {
      return <SkeletonPlot />;
    }
    switch (previewQuery.status) {
      case "pending":
        return (
          <Card className="size-full p-5">
            <EmptyState
              icon={ChartLine}
              title="Preview your tile"
              description="Build or edit a spec, then press Run to preview your tile"
              className="h-full p-2 border-none"
            />
          </Card>
        );
      case "error":
        return (
          <Card className="size-full p-5">
            <TileError message={tileQueryErrorMessage(previewQuery.error)} />
          </Card>
        );
      case "success":
        return (
          <Card className="size-full p-5">
            <TilePlot
              chartType={ranSpec!.chart_type}
              result={previewQuery.data}
              startDate={range.startDate}
              endDate={range.endDate}
            />
          </Card>
        );
    }
  };

  const changed =
    tile === null ||
    name.trim() !== tile.name ||
    description.trim() !== tile.description ||
    JSON.stringify(spec) !== JSON.stringify(tile.spec);

  const handleSave: SubmitEventHandler<HTMLFormElement> = async (event) => {
    event.preventDefault();
    if (builderLoading || saveProblem !== null || !changed) {
      return;
    }
    setSpecError(null);
    try {
      await saveTile.mutateAsync({
        appId,
        dashboardId,
        target: "id" in target ? { tileId: target.id } : target,
        draft: { name: name.trim(), description: description.trim(), spec },
      });
      onSaved(spec);
      toastPositive(`Tile ${name.trim()} has been saved`);
      onOpenChange(false);
    } catch (error) {
      if (error instanceof ApiError && error.status === 400) {
        setSpecError(error.message);
      }
      toastNegative(
        error instanceof ApiError && error.status < 500
          ? `Error saving tile: ${error.message}`
          : "Error saving tile",
      );
    }
  };

  return (
    <>
      <DialogHeader>
        <DialogTitle className="font-display">
          {tile === null ? "Add tile" : "Edit tile"}
        </DialogTitle>
        {tile === null && (
          <DialogDescription className="mb-4">
            Need help building queries? Explore the{" "}
            <Link href="/docs/dashboards" className={underlineLinkStyle}>
              docs
            </Link>
          </DialogDescription>
        )}
      </DialogHeader>
      <form onSubmit={handleSave} className="flex flex-col gap-6 font-body">
        <div className="flex flex-col gap-2">
          <label htmlFor="tile-name" className="text-sm font-display">
            Name
          </label>
          <Input
            id="tile-name"
            placeholder="e.g. Events per hour"
            value={name}
            maxLength={256}
            onChange={(event) => setName(event.target.value)}
          />
        </div>

        <div className="flex flex-col gap-2">
          <label htmlFor="tile-description" className="text-sm font-display">
            Description
          </label>
          <Input
            id="tile-description"
            value={description}
            maxLength={256}
            onChange={(event) => setDescription(event.target.value)}
          />
        </div>

        <div className="flex flex-col gap-6 mt-6">
          <p className="font-display text-xl">Spec</p>
          <div
            inert={builderLoading}
            className={builderLoading ? "opacity-50" : ""}
          >
            <TileBuilder
              key={builderKey}
              appId={appId}
              spec={spec}
              fields={fields}
              onChange={changeSpec}
            />
          </div>
        </div>

        <div className="flex flex-col gap-4 mt-6">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="font-display text-xl">Preview</p>
            <div className="flex flex-wrap items-center gap-2">
              <TileControls
                appId={appId}
                spec={ranSpec}
                values={ranControls}
                onChange={(field, condition) =>
                  setControls(withPicked(controls, field, condition))
                }
              />
              <DateRangeSelect selection={range} onChange={setRange} />
              <Button
                type="button"
                variant="outline"
                disabled={
                  builderLoading ||
                  runProblem !== null ||
                  previewQuery.isFetching
                }
                onClick={runPreview}
              >
                <Play /> Run
              </Button>
            </div>
          </div>
          {runProblem !== null && (
            <p className="text-xs text-muted-foreground text-right">
              {runProblem}
            </p>
          )}
          <div className="flex h-72 w-full items-center justify-center">
            {previewContent()}
          </div>
        </div>

        <div className="flex flex-col gap-2">
          <div className="flex items-center gap-2">
            <Button
              variant="outline"
              type="submit"
              loading={saveTile.isPending}
              disabled={
                builderLoading ||
                saveTile.isPending ||
                saveProblem !== null ||
                !changed
              }
            >
              {tile === null ? "Add tile" : "Save changes"}
            </Button>
            <Button
              variant="outline"
              type="button"
              onClick={() => onOpenChange(false)}
            >
              Cancel
            </Button>
          </div>
          {saveProblem !== null && (
            <p className="text-xs text-muted-foreground">{saveProblem}</p>
          )}
        </div>
      </form>
    </>
  );
}
