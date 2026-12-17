import { dashboardHref } from "@/app/components/dashboard/format";
import { describe, expect, it } from "@jest/globals";

describe("dashboardHref", () => {
  it.each([
    [undefined, "/team-1/dashboards/app-1/d-1"],
    [
      "dashboards_overview_list",
      "/team-1/dashboards/app-1/d-1?from=dashboards_overview_list",
    ],
  ])("builds the dashboard path for from=%s", (from, expected) => {
    expect(dashboardHref("team-1", { id: "d-1", app_id: "app-1" }, from)).toBe(
      expected,
    );
  });
});
