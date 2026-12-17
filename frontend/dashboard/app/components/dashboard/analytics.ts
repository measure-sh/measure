export function dashboardEventProps({
  teamId,
  appId,
  platform,
  entryPoint = "direct",
}: {
  teamId: string;
  appId: string;
  platform: string | undefined;
  entryPoint?: string;
}) {
  return {
    team_id: teamId,
    app_id: appId,
    app_platform: platform,
    feature_area: "dashboards",
    entry_point: entryPoint,
  };
}
