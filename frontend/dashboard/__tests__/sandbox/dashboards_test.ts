import { catalog } from "@/app/sandbox/catalog";
import { handleSandboxRequest } from "@/app/sandbox/handlers";
import { describe, expect, it } from "@jest/globals";
import { DateTime } from "luxon";

const world = catalog();
const to = DateTime.utc();
const range = new URLSearchParams({
  from: to.minus({ days: 7 }).toISO()!,
  to: to.toISO()!,
});

async function fetchJson(path: string, init?: RequestInit) {
  const res = await handleSandboxRequest(path, init);
  return { status: res.status, json: await res.json() };
}

async function dashboardsOf(appId: string): Promise<any[]> {
  const { json } = await fetchJson(
    `/api/apps/${appId}/dashboards?limit=100&offset=0`,
  );
  return Promise.all(
    json.results.map(
      async (d: any) =>
        (await fetchJson(`/api/apps/${appId}/dashboards/${d.id}`)).json,
    ),
  );
}

async function tileData(tile: any, appId: string, extra = "") {
  return fetchJson(
    `/api/apps/${appId}/dashboards/${tile.dashboard_id}/tiles/${tile.id}/data?${range}${extra}`,
  );
}

function treeKeys(tree: any): string[] {
  if (tree === undefined) {
    return [];
  }
  if (tree.condition !== undefined) {
    return [tree.condition.key_name];
  }
  return (tree.children ?? []).flatMap(treeKeys);
}

function reverseKeys(spec: unknown) {
  return JSON.parse(
    JSON.stringify(spec, (_key, value) =>
      value && typeof value === "object" && !Array.isArray(value)
        ? Object.fromEntries(Object.entries(value).reverse())
        : value,
    ),
  );
}

function tileNamed(dashboards: any[], name: string) {
  return dashboards.flatMap((d) => d.tiles).find((t) => t.name === name);
}

describe("sandbox dashboards", () => {
  it("returns rows matching each tile's columns and runs each tile spec in the editor regardless of key order", async () => {
    const previewed = new Set<string>();
    for (const app of world.apps) {
      const dashboards = await dashboardsOf(app.id);
      expect(dashboards.filter((d) => d.pinned).length).toBe(2);
      for (const tile of dashboards.flatMap((d) => d.tiles)) {
        const { status, json } = await tileData(tile, app.id);
        expect({ tile: tile.name, status }).toEqual({
          tile: tile.name,
          status: 200,
        });
        expect({ tile: tile.name, empty: json.rows.length === 0 }).toEqual({
          tile: tile.name,
          empty: false,
        });
        const breakdowns = json.columns
          .filter((column: any) => column.kind === "breakdown")
          .map((column: any) => column.name);
        expect({ tile: tile.name, breakdowns }).toEqual({
          tile: tile.name,
          breakdowns: tile.spec.breakdowns ?? [],
        });
        expect({
          tile: tile.name,
          rowLengths: [
            ...new Set(json.rows.map((row: unknown[]) => row.length)),
          ],
        }).toEqual({ tile: tile.name, rowLengths: [json.columns.length] });
        // The six sandbox apps share most tile specs, and the editor previews each
        // spec the same way for every app, so preview each distinct spec once.
        const specText = JSON.stringify(tile.spec);
        if (previewed.has(specText)) {
          continue;
        }
        previewed.add(specText);
        const preview = await fetchJson(
          `/api/apps/${app.id}/dashboards/query?${range}`,
          {
            method: "POST",
            body: JSON.stringify({ spec: reverseKeys(tile.spec) }),
          },
        );
        expect(preview.json).toEqual(json);
      }
    }
  });

  it("checks tile spec fields against their builder flags", async () => {
    const problems: string[] = [];
    for (const app of world.apps) {
      const fieldsByQuery = new Map<string, Map<string, any>>();
      const fieldsOf = async (collections: string[]) => {
        const query = collections.map((c) => `collection=${c}`).join("&");
        if (!fieldsByQuery.has(query)) {
          const { json } = await fetchJson(
            `/api/apps/${app.id}/dashboards/fields?${query}`,
          );
          fieldsByQuery.set(
            query,
            new Map<string, any>(json.fields.map((f: any) => [f.name, f])),
          );
        }
        return fieldsByQuery.get(query)!;
      };
      const check = (
        fields: Map<string, any>,
        tile: string,
        names: string[],
        flag?: string,
      ) => {
        for (const name of names) {
          const field = fields.get(name);
          if (field === undefined || (flag && !field[flag])) {
            problems.push(`${tile}: ${name}${flag ? ` (${flag})` : ""}`);
          }
        }
      };
      for (const tile of (await dashboardsOf(app.id)).flatMap((d) => d.tiles)) {
        const spec = tile.spec;
        for (const calc of spec.calculations) {
          const fields = await fieldsOf([calc.collection]);
          check(fields, tile.name, treeKeys(calc.where));
          if (calc.field !== undefined) {
            const flag =
              calc.op === "count_distinct" ? "count_distinct" : "calculate";
            check(fields, tile.name, [calc.field], flag);
          }
        }
        const shared = await fieldsOf([
          ...new Set<string>(spec.calculations.map((c: any) => c.collection)),
        ]);
        check(shared, tile.name, treeKeys(spec.filters));
        check(shared, tile.name, spec.breakdowns ?? [], "breakdown");
        check(shared, tile.name, spec.controls ?? [], "control");
      }
    }
    expect([...new Set(problems)]).toEqual([]);
  });

  it("matches the funnel and overview page numbers", async () => {
    const appId = world.apps[0].id;
    const dashboards = await dashboardsOf(appId);
    const funnels = await fetchJson(`/api/apps/${appId}/funnels?limit=100`);
    const checkout = funnels.json.results.find(
      (f: any) => f.name === "Checkout",
    );
    const conversion = await fetchJson(
      `/api/apps/${appId}/funnels/${checkout.id}/conversion?${range}`,
    );
    const funnelTile = await tileData(
      tileNamed(dashboards, "Checkout steps"),
      appId,
    );
    expect(funnelTile.json.rows.map((row: unknown[]) => row[1])).toEqual(
      conversion.json.steps.map((step: any) => step.users),
    );

    const metrics = await fetchJson(`/api/apps/${appId}/metrics?${range}`);
    const crashFree = await tileData(
      tileNamed(dashboards, "Crash-free sessions"),
      appId,
    );
    expect(crashFree.json.rows).toEqual([
      [metrics.json.crash_free_sessions.crash_free_sessions],
    ]);
  });

  it("starts the tile’s hourly buckets in the requested time zone", async () => {
    const appId = world.apps[0].id;
    const zoned = `${range}&timezone=Asia/Kolkata`;
    const tile = tileNamed(await dashboardsOf(appId), "Sessions");
    const sessions = await fetchJson(
      `/api/apps/${appId}/sessions/plots/instances?${zoned}&plot_time_group=hours`,
    );
    const hours = new Set(
      sessions.json.flatMap((series: any) =>
        series.data.map((point: any) => point.datetime),
      ),
    );

    const rows = (await tileData(tile, appId, "&timezone=Asia/Kolkata")).json
      .rows;

    expect(new Set(rows.map((row: unknown[]) => row[0]))).toEqual(hours);
  });

  it("filters a tile by the selected control values", async () => {
    const app = world.appById.get(world.apps[0].id)!;
    const [first, version] = app.scenario.app.versions.map((v) => v.name);
    const tile = tileNamed(
      await dashboardsOf(app.app.id),
      "Crashes by version",
    );
    const filtered = (filterExpr: string) =>
      tileData(
        tile,
        app.app.id,
        `&${new URLSearchParams({ filter_expr: filterExpr })}`,
      );
    const all = await tileData(tile, app.app.id);
    const picked = await filtered(`version_name:in:${version}`);
    expect(new Set(all.json.rows.map((row: unknown[]) => row[1])).size).toBe(
      app.scenario.app.versions.length,
    );
    expect(new Set(picked.json.rows.map((row: unknown[]) => row[1]))).toEqual(
      new Set([version]),
    );
    expect(
      (await filtered(`version_name:in:${first} OR version_name:in:${version}`))
        .json,
    ).toEqual((await filtered(`version_name:in:[${first},${version}]`)).json);
  });

  it("rejects edits and specs for tiles outside the demo dashboards", async () => {
    const appId = world.apps[0].id;
    const [dashboard] = await dashboardsOf(appId);
    const base = `/api/apps/${appId}/dashboards`;
    for (const [method, path] of [
      ["POST", base],
      ["PATCH", `${base}/${dashboard.id}`],
      ["DELETE", `${base}/${dashboard.id}`],
      ["PUT", `${base}/${dashboard.id}/layout`],
      ["POST", `${base}/${dashboard.id}/tiles`],
      ["PATCH", `${base}/${dashboard.id}/tiles/${dashboard.tiles[0].id}`],
      ["DELETE", `${base}/${dashboard.id}/tiles/${dashboard.tiles[0].id}`],
    ]) {
      expect((await handleSandboxRequest(path, { method })).status).toBe(403);
    }
    const customSpec = {
      chart_type: "stat",
      calculations: [{ name: "events", collection: "events", op: "count" }],
    };
    for (const body of [{ spec: customSpec }, {}]) {
      const { status, json } = await fetchJson(`${base}/query?${range}`, {
        method: "POST",
        body: JSON.stringify(body),
      });
      expect(status).toBe(422);
      expect(json.error).toContain("Sign up");
    }
  });

  it("keeps pins and their order in memory, and makes pinning and unpinning idempotent", async () => {
    const appId = world.apps[0].id;
    const base = `/api/apps/${appId}/dashboards`;
    const pinnedIds = async () =>
      (await fetchJson(`${base}/pinned`)).json.results.map((d: any) => d.id);
    const seeded = await pinnedIds();
    const unpinned = (await dashboardsOf(appId)).find((d) => !d.pinned);
    const pin = async (method: string) =>
      (await fetchJson(`${base}/${unpinned.id}/pin`, { method })).json.pinned;

    expect([await pin("PUT"), await pin("PUT")]).toEqual([true, true]);
    expect(await pinnedIds()).toEqual([...seeded, unpinned.id]);
    await handleSandboxRequest(`${base}/pinned`, {
      method: "PUT",
      body: JSON.stringify({ dashboard_ids: [unpinned.id, ...seeded] }),
    });
    expect(await pinnedIds()).toEqual([unpinned.id, ...seeded]);
    expect([await pin("DELETE"), await pin("DELETE")]).toEqual([false, false]);
    expect(await pinnedIds()).toEqual(seeded);
  });
});

describe("sandbox dashboard routes", () => {
  const appId = world.apps[0].id;
  const base = `/api/apps/${appId}/dashboards`;
  const unknownId = "00000000-0000-0000-0000-000000000000";

  it("lists dashboards by update time with pagination and case-insensitive search", async () => {
    const all = (await fetchJson(`${base}?limit=100&offset=0`)).json;
    const updated = all.results.map((d: any) => d.updated_at);
    expect(updated).toEqual([...updated].sort().reverse());
    expect(all.meta).toEqual({ next: false, previous: false });
    expect(all.results.every((d: any) => d.app_id === appId)).toBe(true);

    const second = (await fetchJson(`${base}?limit=2&offset=2`)).json;
    expect(second.results.map((d: any) => d.id)).toEqual(
      all.results.slice(2, 4).map((d: any) => d.id),
    );
    expect(second.meta).toEqual({ next: true, previous: true });

    const found = (await fetchJson(`${base}?search=CRASH`)).json.results;
    expect(found.length).toBeGreaterThan(0);
    expect(
      found.every((d: any) => d.name.toLowerCase().includes("crash")),
    ).toBe(true);
    expect((await fetchJson(`${base}?search=zzz-none`)).json.results).toEqual(
      [],
    );
  });

  it("uses the top-left tile as each dashboard's preview", async () => {
    const { json } = await fetchJson(`${base}?limit=100`);
    for (const item of json.results) {
      const detail = (await fetchJson(`${base}/${item.id}`)).json;
      expect(item.preview_tile).toEqual(detail.tiles[0]);
      const positions = detail.tiles.map((t: any) => [t.layout.y, t.layout.x]);
      expect(positions).toEqual(
        [...positions].sort((a, b) => a[0] - b[0] || a[1] - b[1]),
      );
    }
  });

  it("returns empty lists for unknown apps and 404 for missing dashboards and tiles", async () => {
    const other = "/api/apps/unknown-app/dashboards";
    expect((await fetchJson(other)).json.results).toEqual([]);
    expect((await fetchJson(`${other}/pinned`)).json).toEqual({ results: [] });
    const [dashboard] = await dashboardsOf(appId);
    const missing = [
      ["GET", `${base}/${unknownId}`],
      ["PUT", `${base}/${unknownId}/pin`],
      ["DELETE", `${base}/${unknownId}/pin`],
      ["GET", `${base}/${unknownId}/tiles/${unknownId}/data?${range}`],
      ["GET", `${base}/${dashboard.id}/tiles/${unknownId}/data?${range}`],
      ["GET", `${other}/${dashboard.id}`],
      ["PUT", `${other}/pinned`],
      ["POST", `${other}/query`],
    ];
    for (const [method, path] of missing) {
      expect({
        path,
        status: (await handleSandboxRequest(path, { method })).status,
      }).toEqual({ path, status: 404 });
    }
  });

  it("rejects a tile run without a valid time range", async () => {
    const [dashboard] = await dashboardsOf(appId);
    const path = `${base}/${dashboard.id}/tiles/${dashboard.tiles[0].id}/data`;
    const reversed = new URLSearchParams({
      from: range.get("to")!,
      to: range.get("from")!,
    });
    for (const query of ["", `?${reversed}`, "?from=x&to=y"]) {
      const { status, json } = await fetchJson(path + query);
      expect(status).toBe(400);
      expect(json.error).toBe(
        "The from and to values must define a valid time range.",
      );
    }
  });

  it("returns 409 when the submitted pin order differs from the current order", async () => {
    const pinned = (await fetchJson(`${base}/pinned`)).json.results.map(
      (d: any) => d.id,
    );
    const other = (await dashboardsOf(appId)).find((d) => !d.pinned).id;
    const bodies = [
      { dashboard_ids: [pinned[0]] },
      { dashboard_ids: [pinned[0], pinned[0]] },
      { dashboard_ids: [pinned[0], other] },
      { dashboard_ids: [...pinned, other] },
      { dashboard_ids: "x" },
      {},
    ];
    for (const body of bodies) {
      const { status, json } = await fetchJson(`${base}/pinned`, {
        method: "PUT",
        body: JSON.stringify(body),
      });
      expect({ body, status }).toEqual({ body, status: 409 });
      expect(json.error).toContain("Refresh the page");
    }
    expect(
      (await fetchJson(`${base}/pinned`)).json.results.map((d: any) => d.id),
    ).toEqual(pinned);
  });

  it("limits fields to the collections asked for and groups them by collection", async () => {
    const fieldsOf = async (query: string) =>
      (await fetchJson(`${base}/fields?${query}`)).json;
    const none = await fieldsOf("");
    expect(none.fields).toEqual([]);

    const errors = await fieldsOf("collection=errors");
    const names = errors.fields.map((f: any) => f.name);
    expect(names).toContain("error_type");
    expect(names).not.toContain("http_method");
    const errorType = errors.fields.find((f: any) => f.name === "error_type");
    expect(errorType.group).toBe("Error");
    expect(errorType.values).toContain("Crash");
    expect(errors.field_groups).toEqual([
      ...new Set(errors.fields.map((f: any) => f.group)),
    ]);
    expect(errors.field_groups).toContain("Version");
    expect(errors.custom_fields_truncated).toBe(false);
    expect(errors.name_errors).toEqual([]);

    const shared = (
      await fieldsOf("collection=events&collection=errors")
    ).fields.map((f: any) => f.name);
    expect(shared).toContain("version_name");
    expect(shared).not.toContain("error_type");

    const spans = await fieldsOf("collection=spans");
    expect(spans.fields.map((f: any) => f.name)).not.toContain(
      "device_is_foldable",
    );
  });

  it("lists a field's values, filters them case-insensitively, and returns no values for an unknown field", async () => {
    const values = async (query: string) =>
      (
        await fetchJson(`${base}/fields/values?collection=errors&${query}`)
      ).json.values.map((v: any) => v.text);
    expect(await values("field=version_name")).toEqual(
      world.appById.get(appId)!.scenario.app.versions.map((v) => v.name),
    );
    expect(await values("field=error_type&search=ANR")).toEqual(["ANR"]);
    expect(await values("field=nope")).toEqual([]);
  });

  it("lists the collections without the internal field group", async () => {
    const { collections } = (await fetchJson(`${base}/collections`)).json;
    expect(collections.map((c: any) => c.name)).toEqual(
      expect.arrayContaining(["events", "errors", "http", "spans"]),
    );
    for (const collection of collections) {
      expect(Object.keys(collection).sort()).toEqual([
        "description",
        "group",
        "label",
        "name",
      ]);
    }
  });
});
