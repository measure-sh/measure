"use client";

import type { Dashboard } from "@/app/api/api_calls";
import { ApiError } from "@/app/api/api_error";
import {
  useCreateDashboardMutation,
  useUpdateDashboardMutation,
} from "@/app/query/hooks";
import { type SubmitEventHandler, useState } from "react";
import { Button } from "../button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "../dialog";
import { Input } from "../input";
import { toastNegative, toastPositive } from "../toast";

interface DashboardEditorProps {
  appId: string;
  // The dashboard to edit, or null to create one.
  dashboard: Dashboard | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSaved?: (dashboard: Dashboard) => void;
}

export default function DashboardEditor(props: DashboardEditorProps) {
  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent className="bg-background text-foreground sm:max-w-xl">
        {/* Mounted only while open, so every opening starts from the saved
            dashboard and drops edits that were cancelled. */}
        {props.open && <DashboardEditorForm {...props} />}
      </DialogContent>
    </Dialog>
  );
}

function DashboardEditorForm({
  appId,
  dashboard,
  onOpenChange,
  onSaved,
}: DashboardEditorProps) {
  const createDashboard = useCreateDashboardMutation();
  const updateDashboard = useUpdateDashboardMutation();
  const saving = createDashboard.isPending || updateDashboard.isPending;
  const [name, setName] = useState(dashboard?.name ?? "");
  const [description, setDescription] = useState(dashboard?.description ?? "");
  const problem = name.trim() === "" ? "Give the dashboard a name" : null;
  const changed =
    dashboard === null ||
    name.trim() !== dashboard.name ||
    description.trim() !== dashboard.description;

  const handleSave: SubmitEventHandler<HTMLFormElement> = async (event) => {
    event.preventDefault();
    if (problem !== null || !changed) {
      return;
    }
    const draft = { name: name.trim(), description: description.trim() };
    try {
      const saved =
        dashboard === null
          ? await createDashboard.mutateAsync({ appId, draft })
          : await updateDashboard.mutateAsync({
              appId,
              dashboardId: dashboard.id,
              draft,
            });
      toastPositive(`Dashboard ${saved.name} has been saved`);
      onOpenChange(false);
      onSaved?.(saved);
    } catch (error) {
      toastNegative(
        error instanceof ApiError && error.status < 500
          ? `Error saving dashboard: ${error.message}`
          : "Error saving dashboard",
      );
    }
  };

  return (
    <>
      <DialogHeader>
        <DialogTitle className="font-display">
          {dashboard === null ? "Create dashboard" : "Edit dashboard"}
        </DialogTitle>
        <DialogDescription>
          A dashboard shows tiles that chart your app&apos;s events and spans.
          Add the tiles on the dashboard.
        </DialogDescription>
      </DialogHeader>
      <form onSubmit={handleSave} className="flex flex-col gap-6 font-body">
        <div className="flex flex-col gap-2">
          <label htmlFor="dashboard-name" className="text-sm font-display">
            Name
          </label>
          <Input
            id="dashboard-name"
            placeholder="e.g. App health"
            value={name}
            maxLength={256}
            onChange={(event) => setName(event.target.value)}
          />
        </div>
        <div className="flex flex-col gap-2">
          <label
            htmlFor="dashboard-description"
            className="text-sm font-display"
          >
            Description
          </label>
          <Input
            id="dashboard-description"
            placeholder="e.g. Crashes and launch times for the latest release"
            value={description}
            maxLength={256}
            onChange={(event) => setDescription(event.target.value)}
          />
        </div>
        <div className="flex flex-col gap-2">
          <div className="flex items-center gap-2">
            <Button
              variant="outline"
              type="submit"
              loading={saving}
              disabled={saving || problem !== null || !changed}
            >
              {dashboard === null ? "Create dashboard" : "Save changes"}
            </Button>
            <Button
              variant="outline"
              type="button"
              onClick={() => onOpenChange(false)}
            >
              Cancel
            </Button>
          </div>
          {problem !== null && (
            <p className="text-xs text-muted-foreground">{problem}</p>
          )}
        </div>
      </form>
    </>
  );
}
