import type { Dashboard } from "@/app/api/api_calls";

export function dashboardHref(
  teamId: string,
  dashboard: Pick<Dashboard, "id" | "app_id">,
  from?: string,
): string {
  const path = `/${teamId}/dashboards/${dashboard.app_id}/${dashboard.id}`;
  return from === undefined ? path : `${path}?from=${from}`;
}
