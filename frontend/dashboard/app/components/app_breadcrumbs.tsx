"use client";

import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
} from "@/app/components/breadcrumb";
import { Badge } from "@/app/components/badge";
import InfoTooltip from "@/app/components/info_tooltip";
import SimpleTooltip from "@/app/components/simple_tooltip";
import { isCloud } from "@/app/utils/env_utils";
import { underlineLinkStyle } from "@/app/utils/shared_styles";
import Link from "next/link";
import { usePathname, useSearchParams } from "next/navigation";
import type { ReactNode } from "react";

const sectionTitles: Record<string, string> = {
  overview: "Overview",
  session_replays: "Session Replays",
  journeys: "Journeys",
  funnels: "Funnels",
  dashboards: "Dashboards",
  errors: "Errors",
  bug_reports: "Bug Reports",
  alerts: "Alerts",
  traces: "Traces",
  network: "Network",
  memory: "Memory",
  profiles: "Profiles",
  devices: "Devices",
  apps: "Apps",
  builds: "Builds",
  team: "Team",
  notif_prefs: "Notifications",
  usage: "Usage",
};

function resolveSectionTitle(slug: string): string {
  if (slug === "usage" && isCloud()) {
    return "Usage & Billing";
  }
  return sectionTitles[slug] ?? slug;
}

const subrouteTitles: Record<string, string> = {
  details: "Endpoint details",
};

// Helper text shown as an info tooltip beside section titles in the breadcrumb.
const sectionInfo: Record<string, ReactNode> = {
  session_replays: (
    <>
      Replays are captured for Errors, ANRs, Bug Reports & sampled sessions.{" "}
      <Link href="/docs/session-replay" className={underlineLinkStyle}>
        Learn more
      </Link>
    </>
  ),
  journeys: (
    <>
      Journeys are built from sampled screen views and custom events. Sampling
      rate can be changed using{" "}
      <Link href="apps" className={underlineLinkStyle}>
        analytics sampling
      </Link>{" "}
      in app settings.{" "}
      <Link href="/docs/journeys" className={underlineLinkStyle}>
        Learn more
      </Link>
    </>
  ),
  funnels: (
    <>
      Funnels are built from sampled custom events. Sampling rate can be changed
      using{" "}
      <Link href="apps" className={underlineLinkStyle}>
        analytics sampling
      </Link>{" "}
      in app settings.{" "}
      <Link href="/docs/funnels" className={underlineLinkStyle}>
        Learn more
      </Link>
    </>
  ),
  memory: (
    <>
      Requires Measure Android SDK 0.21.0+ or iOS SDK 0.14.0+.{" "}
      <Link href="/docs/memory-monitoring" className={underlineLinkStyle}>
        Learn more
      </Link>
    </>
  ),
};

// Tooltip text shown when a beta badge beside a section title is hovered.
const sectionBetaInfo: Record<string, ReactNode> = {
  dashboards:
    "Dashboards are in beta. Your saved queries might require updates in the future.",
};

export default function AppBreadcrumbs() {
  const pathname = usePathname();
  const searchParams = useSearchParams();
  const parts = pathname.split("/").filter(Boolean);
  const teamId = parts[0];
  const sectionSlug = parts[1];
  const rest = parts.slice(2);

  if (!teamId || !sectionSlug) {
    return null;
  }

  const sectionTitle = resolveSectionTitle(sectionSlug);
  const sectionHref = `/${teamId}/${sectionSlug}`;
  const isSectionPage = rest.length === 0;

  const lastSegment = rest[rest.length - 1];
  const lastLabel = (() => {
    if (!lastSegment) {
      return "";
    }
    if (sectionSlug === "network" && lastSegment === "details") {
      const domain = searchParams.get("domain");
      const path = searchParams.get("path");
      if (domain || path) {
        return `${domain ?? ""}${path ?? ""}`;
      }
    }
    return subrouteTitles[lastSegment] ?? decodeURIComponent(lastSegment);
  })();

  return (
    <Breadcrumb>
      <BreadcrumbList>
        {isSectionPage ? (
          <BreadcrumbItem>
            <BreadcrumbPage className="font-display">
              {sectionTitle}
            </BreadcrumbPage>
            {sectionInfo[sectionSlug] ? (
              <InfoTooltip
                className="h-3.5 w-3.5 text-foreground"
                content={sectionInfo[sectionSlug]}
              />
            ) : null}
            {sectionBetaInfo[sectionSlug] ? (
              <SimpleTooltip content={sectionBetaInfo[sectionSlug]}>
                <Badge variant="outline" className="select-none">
                  Beta
                </Badge>
              </SimpleTooltip>
            ) : null}
          </BreadcrumbItem>
        ) : (
          <>
            <BreadcrumbItem>
              <BreadcrumbLink
                render={<Link href={sectionHref} />}
                className="font-display"
              >
                {sectionTitle}
              </BreadcrumbLink>
            </BreadcrumbItem>
            <BreadcrumbSeparator />
            <BreadcrumbItem>
              <BreadcrumbPage className="font-display">
                {lastLabel}
              </BreadcrumbPage>
            </BreadcrumbItem>
          </>
        )}
      </BreadcrumbList>
    </Breadcrumb>
  );
}
