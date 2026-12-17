"use client";

import DashboardDetails from "@/app/components/dashboard/details";
import { use } from "react";

export default function DashboardDetailsPage({
  params,
}: {
  params: Promise<{ teamId: string; appId: string; dashboardId: string }>;
}) {
  const { teamId, appId, dashboardId } = use(params);
  return (
    <DashboardDetails teamId={teamId} appId={appId} dashboardId={dashboardId} />
  );
}
