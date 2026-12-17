"use client";

import Overview from "@/app/components/overview";
import { track } from "@/app/utils/analytics/track";
import { use, useEffect } from "react";

interface PageProps {
  params: Promise<{ teamId: string }>;
}

export default function OverviewPage({ params }: PageProps) {
  const resolvedParams = use(params);
  useEffect(() => {
    // This event was previously named dashboard_opened, so older Overview page
    // views appear under that name in PostHog. Events starting with dashboard_
    // are reserved for custom dashboards.
    track("overview_viewed", {
      team_id: resolvedParams.teamId,
      feature_area: "overview",
      entry_point: "direct",
    });
  }, [resolvedParams.teamId]);

  return <Overview params={resolvedParams} />;
}
