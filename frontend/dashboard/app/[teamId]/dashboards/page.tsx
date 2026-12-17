"use client";

import DashboardsOverview from "@/app/components/dashboard/overview";
import { use } from "react";

export default function DashboardsPage({
  params,
}: {
  params: Promise<{ teamId: string }>;
}) {
  const { teamId } = use(params);
  return <DashboardsOverview teamId={teamId} />;
}
