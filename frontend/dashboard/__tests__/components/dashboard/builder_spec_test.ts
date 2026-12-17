import { describe, expect, it } from "@jest/globals";

import type { TileCalculation, TileField, TileSpec } from "@/app/api/api_calls";
import type { ExprTree } from "@/app/api/filter_types";
import {
  calculationName,
  compactSpec,
  fieldList,
  fieldsKey,
  specFieldsStatus,
  fieldProblem,
  filterText,
  filterTree,
  formulaProblem,
  formulaReferences,
  limitProblem,
  nameProblem,
  shapeProblem,
  specProblem,
  type FieldList,
  type SpecFields,
  takenNames,
  unlistedFieldNames,
  uniqueName,
  unusableNames,
  usesBreakdowns,
  usesGranularity,
  usesLimit,
  valueNames,
  withoutName,
} from "@/app/components/dashboard/builder_spec";

const spec: TileSpec = {
  chart_type: "table_categorical",
  calculations: [
    { name: "crashes", collection: "errors", op: "count" },
    {
      name: "sessions",
      collection: "events",
      op: "count_distinct",
      field: "session_id",
      where: {
        condition: {
          key_name: "custom.plan",
          operator: "in",
          values: [{ text: "pro" }],
        },
      },
    },
  ],
  formulas: [{ name: "rate", expression: "$crashes / $sessions * 100" }],
  breakdowns: ["custom.tier", "request_header.X-Trace", "os_name"],
  orders: [{ by: "crashes", direction: "desc" }],
  havings: [{ by: "sessions", operator: "gt", value: 10 }],
};

describe("builder spec", () => {
  it("removes only the orders and having clauses that refer to a removed name", () => {
    const withoutSessions = withoutName(spec, "sessions");
    expect(withoutSessions.havings).toEqual([]);
    expect(withoutSessions.orders).toEqual(spec.orders);
    const withoutCrashes = withoutName(spec, "crashes");
    expect(withoutCrashes.orders).toEqual([]);
    expect(withoutCrashes.havings).toEqual(spec.havings);
    expect(
      withoutName({ ...spec, orders: undefined }, "x").orders,
    ).toBeUndefined();
  });

  it("includes the custom and prefix fields used by the spec", () => {
    expect(unlistedFieldNames(spec)).toEqual([
      "custom.plan",
      "custom.tier",
      "request_header.X-Trace",
    ]);
    expect(
      unlistedFieldNames({
        chart_type: "stat",
        calculations: [
          {
            name: "p",
            collection: "spans",
            op: "p50",
            field: "checkpoint.drawn",
          },
        ],
      }),
    ).toEqual(["checkpoint.drawn"]);
  });

  it("round-trips a filter tree through its text form, and ignores filter text that does not parse", () => {
    const tree = spec.calculations[1].where;
    expect(filterTree(filterText(tree))).toEqual(tree);
    const checkpoint = {
      condition: {
        key_name: "checkpoint.first frame",
        operator: "gt" as const,
        values: [{ text: "100" }],
      },
    };
    expect(filterTree(filterText(checkpoint))).toEqual(checkpoint);
    expect(filterText(undefined)).toBeNull();
    expect(filterTree(null)).toBeUndefined();
    expect(filterTree("os_name:")).toBeUndefined();
    expect(filterText({ children: [] })).toBeNull();
  });

  it.each<[TileSpec, TileSpec]>([
    [
      {
        chart_type: "stat",
        calculations: spec.calculations.slice(0, 1),
        breakdowns: [],
        orders: undefined,
        limit: 0,
      },
      { chart_type: "stat", calculations: spec.calculations.slice(0, 1) },
    ],
    [
      {
        chart_type: "line_time",
        calculations: [],
        granularity: 0,
        limit: 5,
        controls: [],
        formulas: [{ name: "a", expression: "$b" }],
      },
      {
        chart_type: "line_time",
        calculations: [],
        limit: 5,
        formulas: [{ name: "a", expression: "$b" }],
      },
    ],
  ])(
    "omits empty sections, granularity 0 and limit 0, and keeps calculations and other values",
    (input, expected) => {
      expect(compactSpec(input)).toEqual(expected);
    },
  );
});

describe("builder spec chart type rules", () => {
  it.each([
    ["line_time", true, true, true],
    ["bar_clustered_time", true, true, true],
    ["bar_stacked_time", true, true, true],
    ["bar_clustered_categorical", false, true, true],
    ["bar_stacked_categorical", false, true, true],
    ["pie_categorical", false, true, true],
    ["table_categorical", false, true, true],
    ["stat", false, false, false],
    ["stat_sparkline", true, false, false],
  ] as const)(
    "%s: granularity %s, limit %s, breakdowns %s",
    (chartType, granularity, limit, breakdowns) => {
      expect(usesGranularity(chartType)).toBe(granularity);
      expect(usesLimit(chartType)).toBe(limit);
      expect(usesBreakdowns(chartType)).toBe(breakdowns);
    },
  );

  const one = spec.calculations.slice(0, 1);
  it.each([
    [
      "no calculations",
      {
        ...spec,
        chart_type: "pie_categorical",
        calculations: [],
        formulas: undefined,
      },
      null,
    ],
    [
      "stat with two values",
      { ...spec, chart_type: "stat", formulas: undefined },
      "Number shows one value. Use one calculation or one formula",
    ],
    [
      "stat_sparkline with two values",
      { ...spec, chart_type: "stat_sparkline", formulas: undefined },
      "Number with sparkline shows one value. Use one calculation or one formula",
    ],
    [
      "pie with two values",
      { ...spec, chart_type: "pie_categorical", formulas: undefined },
      "Pie shows one value. Use one calculation or one formula",
    ],
    [
      "stat with one formula over two calculations",
      { ...spec, chart_type: "stat" },
      null,
    ],
    [
      "stat with two formulas",
      {
        ...spec,
        chart_type: "stat",
        formulas: [
          { name: "a", expression: "$crashes" },
          { name: "b", expression: "$sessions" },
        ],
      },
      "Number shows one value. Use one calculation or one formula",
    ],
    [
      "pie with one value and no breakdown",
      {
        ...spec,
        chart_type: "pie_categorical",
        calculations: one,
        formulas: undefined,
        breakdowns: undefined,
      },
      "Pie charts need a breakdown, with each group as a slice",
    ],
    [
      "pie with one value and a breakdown",
      {
        ...spec,
        chart_type: "pie_categorical",
        calculations: one,
        formulas: undefined,
      },
      null,
    ],
    [
      "table with many values and no breakdown",
      { ...spec, breakdowns: undefined },
      null,
    ],
  ] as [string, TileSpec, string | null][])(
    "shapeProblem for %s",
    (_, input, expected) => {
      expect(shapeProblem(input)).toBe(expected);
    },
  );
});

describe("builder spec names", () => {
  it("lists calculation and formula names, and adds breakdowns when taking names", () => {
    expect(valueNames(spec)).toEqual(["crashes", "sessions", "rate"]);
    expect(takenNames(spec)).toEqual([
      "crashes",
      "sessions",
      "rate",
      "custom.tier",
      "request_header.X-Trace",
      "os_name",
    ]);
    expect(takenNames(spec, "rate")).not.toContain("rate");
    expect(takenNames({ ...spec, breakdowns: ["rate"] }, "rate")).toContain(
      "rate",
    );
  });

  it("adds the lowest free numeric suffix and keeps a free name unchanged", () => {
    expect(uniqueName("formula", ["other"])).toBe("formula");
    expect(uniqueName("formula", ["formula", "formula_2"])).toBe("formula_3");
  });

  it("keeps a suffixed name within 64 characters", () => {
    const base = "a".repeat(64);
    const name = uniqueName(base, [base]);
    expect(name).toBe(`${"a".repeat(62)}_2`);
    expect(nameProblem(name, [])).toBeNull();
  });

  it.each([
    ["crash_rate", null],
    ["a".repeat(64), null],
    [
      "",
      "Start with a lowercase letter, then use lowercase letters, digits, and _",
    ],
    [
      "Rate",
      "Start with a lowercase letter, then use lowercase letters, digits, and _",
    ],
    [
      "a".repeat(65),
      "Start with a lowercase letter, then use lowercase letters, digits, and _",
    ],
    [
      "1abc",
      "Start with a lowercase letter, then use lowercase letters, digits, and _",
    ],
    [
      "a-b",
      "Start with a lowercase letter, then use lowercase letters, digits, and _",
    ],
    ["taken", "Another calculation, formula, or breakdown has this name"],
  ])("checks name %s", (name, expected) => {
    expect(nameProblem(name, ["taken"])).toBe(expected);
  });

  it.each<[Omit<TileCalculation, "name">, string[], string]>([
    [{ collection: "http", op: "count", field: "duration" }, [], "count_http"],
    [{ collection: "http", op: "p95", field: "duration" }, [], "p95_duration"],
    [{ collection: "http", op: "sum" }, [], "sum_http"],
    [
      { collection: "events", op: "avg", field: "custom.Load Time!" },
      [],
      "avg_load_time",
    ],
    [{ collection: "events", op: "max", field: "custom.1" }, [], "max_1"],
    [{ collection: "events", op: "max", field: "custom.___" }, [], "max"],
    [
      { collection: "events", op: "p95", field: "custom.load_time" },
      ["p95_load_time"],
      "p95_load_time_2",
    ],
  ])("generates the name for %j", (calc, taken, expected) => {
    expect(calculationName(calc, taken)).toBe(expected);
  });

  it("truncates a generated name to 64 characters", () => {
    const name = calculationName(
      { collection: "events", op: "sum", field: `custom.${"x".repeat(80)}` },
      [],
    );
    expect(name).toHaveLength(64);
  });
});

describe("builder spec formulas", () => {
  it.each([
    ["$crashes", ["crashes"]],
    ["$crashes / $sessions * 100", ["crashes", "sessions"]],
    ["-($a + 1.5) / .5 - $a", ["a", "a"]],
    ["100", []],
  ])("finds the references in %s", (text, references) => {
    expect(formulaReferences(text)).toEqual({ references });
  });

  it.each([
    ["", "Write an expression, for example $crashes / $sessions * 100"],
    [" ", "Write an expression, for example $crashes / $sessions * 100"],
    ["$a".repeat(501), "Use at most 1000 characters"],
    ["$a + #", "Unexpected # at character 6"],
    ["$a $b", "Unexpected $ at character 4"],
    ["$a +", "Finish with a number, a $name or ("],
    ["($a + 1", "Close ( at character 1 with )"],
    ["$a + $", "Add a calculation name after $ at character 6"],
    ["1.2.3", "1.2.3 is not a valid number"],
    [
      "(".repeat(34) + "1",
      "Use at most 32 levels of parentheses and minus signs",
    ],
    [
      "-".repeat(34) + "1",
      "Use at most 32 levels of parentheses and minus signs",
    ],
  ])("returns the error for %j", (text, error) => {
    expect(formulaReferences(text)).toEqual({ error });
  });

  it.each([
    ["$crashes / $sessions", null],
    ["$crashes / $users", "$users is not a calculation"],
    ["$crashes /", "Finish with a number, a $name or ("],
  ])("returns the formula problem for %j", (text, expected) => {
    expect(formulaProblem(text, ["crashes", "sessions"])).toBe(expected);
  });
});

describe("builder spec limits", () => {
  const calc = (name: string): TileCalculation => ({
    name,
    collection: "events",
    op: "count",
  });
  const calcs = (count: number) =>
    Array.from({ length: count }, (_, i) => calc(`c${i}`));
  const make = (
    chart_type: TileSpec["chart_type"],
    values: number,
    limit?: number,
  ): TileSpec => ({
    chart_type,
    calculations: calcs(values),
    breakdowns: ["os_name"],
    limit,
  });

  it.each([
    ["line_time", 1, 50, 51, "Line over time can draw up to 50 series"],
    [
      "bar_stacked_time",
      3,
      16,
      17,
      "Stacked bars over time can draw up to 50 series, 3 per group",
    ],
    [
      "bar_clustered_categorical",
      2,
      12,
      13,
      "Clustered bars can draw up to 25 bars, 2 per group",
    ],
    ["pie_categorical", 1, 25, 26, "Pie can draw up to 25 slices"],
    ["table_categorical", 4, 1000, 1001, "Table can draw up to 1000 rows"],
  ] as const)(
    "%s with %i values accepts up to %i",
    (chartType, values, max, over, message) => {
      expect(limitProblem(make(chartType, values, max))).toBeNull();
      expect(limitProblem(make(chartType, values, 1))).toBeNull();
      expect(limitProblem(make(chartType, values))).toBeNull();
      const problem = `Enter a limit from 1 to ${max}. ${message}`;
      expect(limitProblem(make(chartType, values, over))).toBe(problem);
      expect(limitProblem(make(chartType, values, 0))).toBe(problem);
      expect(limitProblem(make(chartType, values, 1.5))).toBe(problem);
    },
  );

  it("uses the formula count when the spec has formulas", () => {
    const input = {
      ...make("line_time", 4, 20),
      formulas: [{ name: "a", expression: "$c0" }],
    };
    expect(limitProblem(input)).toBeNull();
    expect(limitProblem({ ...input, limit: 51 })).not.toBeNull();
  });

  it("does not apply limits to stat charts", () => {
    expect(limitProblem(make("stat", 1, 999))).toBeNull();
    expect(limitProblem(make("stat_sparkline", 1, 999))).toBeNull();
  });

  it("reports when the chart type cannot show all the values", () => {
    expect(shapeProblem(make("bar_clustered_categorical", 25))).toBeNull();
    expect(shapeProblem(make("bar_clustered_categorical", 26))).toBe(
      "Clustered bars can draw up to 25 bars. Use at most 25 calculations or formulas",
    );
    expect(shapeProblem(make("line_time", 51))).toBe(
      "Line over time can draw up to 50 series. Use at most 50 calculations or formulas",
    );
    expect(limitProblem(make("bar_clustered_categorical", 26, 1))).toBeNull();
  });
});

const field = (name: string, flags: Partial<TileField> = {}): TileField => ({
  name,
  label: name,
  description: "",
  key_group: "Device",
  value_type: "string",
  operators: ["in"],
  value_suggestion_mode: "sample",
  breakdown: true,
  calculate: false,
  count_distinct: true,
  control: true,
  ...flags,
});

describe("builder spec fields", () => {
  const keys = [
    field("os_name"),
    field("duration", { calculate: true, breakdown: false, control: false }),
  ];
  const ready = (
    nameErrors: { name: string; message: string }[] = [],
  ): FieldList => ({
    status: "ready",
    collections: ["events"],
    response: {
      keys,
      key_groups: ["Device"],
      custom_keys_truncated: false,
      name_errors: nameErrors,
    },
  });
  const loading: FieldList = { status: "loading", collections: ["events"] };
  const data = (ready() as Extract<FieldList, { status: "ready" }>).response;

  it.each([
    [
      "no collections",
      [],
      { data, isError: false, isPlaceholderData: false },
      "none",
    ],
    [
      "an error",
      ["events"],
      { isError: true, isPlaceholderData: false },
      "error",
    ],
    [
      "a failed refetch",
      ["events"],
      { data, isError: true, isPlaceholderData: false },
      "ready",
    ],
    [
      "no data",
      ["events"],
      { isError: false, isPlaceholderData: false },
      "loading",
    ],
    [
      "placeholder data",
      ["events"],
      { data, isError: false, isPlaceholderData: true },
      "loading",
    ],
    [
      "data",
      ["events"],
      { data, isError: false, isPlaceholderData: false },
      "ready",
    ],
  ])("fieldList with %s is %s", (_, collections, query, status) => {
    expect(fieldList(collections, query).status).toBe(status);
  });

  it.each([
    ["ready", { status: "none", collections: [] }, ready(), "ready"],
    ["loading", ready(), loading, "loading"],
    ["error", loading, { status: "error", collections: ["events"] }, "error"],
  ] as [string, FieldList, FieldList, string][])(
    "specFieldsStatus is %s for the shared and collection lists",
    (_, shared, events, status) => {
      expect(specFieldsStatus({ shared, byCollection: { events } })).toBe(
        status,
      );
    },
  );

  it("fieldsKey changes only with the collections and unlisted fields", () => {
    const spec: TileSpec = {
      chart_type: "stat",
      calculations: [{ name: "launches", collection: "events", op: "count" }],
    };
    const key = fieldsKey(spec);
    expect(
      fieldsKey({
        ...spec,
        chart_type: "pie_categorical",
        breakdowns: ["os_name"],
      }),
    ).toBe(key);
    expect(fieldsKey({ ...spec, breakdowns: ["custom.plan"] })).not.toBe(key);
    expect(
      fieldsKey({
        ...spec,
        calculations: [{ ...spec.calculations[0], collection: "spans" }],
      }),
    ).not.toBe(key);
  });

  it("lists names that the loaded fields cannot be used for", () => {
    const sum = (field: TileField) => field.calculate;
    const names = ["os_name", "duration", "gone", "custom.x"];
    expect(unusableNames(ready(), names, sum)).toEqual([
      "os_name",
      "gone",
      "custom.x",
    ]);
    expect(
      unusableNames(ready([{ name: "duration", message: "m" }]), names, sum),
    ).toContain("duration");
    expect(unusableNames(loading, names, sum)).toEqual([]);
  });

  it.each<[string, TileCalculation, FieldList, string | null]>([
    [
      "count needs no field",
      { name: "a", collection: "events", op: "count" },
      ready(),
      null,
    ],
    [
      "no field is picked",
      { name: "a", collection: "events", op: "sum" },
      ready(),
      "Pick a field",
    ],
    [
      "a usable field",
      { name: "a", collection: "events", op: "sum", field: "duration" },
      ready(),
      null,
    ],
    [
      "a field the operation cannot use",
      { name: "a", collection: "events", op: "sum", field: "os_name" },
      ready(),
      "This operation cannot use this field. Pick another field",
    ],
    [
      "a backend name error",
      { name: "a", collection: "events", op: "sum", field: "duration" },
      ready([{ name: "duration", message: "duration is ambiguous" }]),
      "duration is ambiguous",
    ],
    [
      "fields still loading",
      { name: "a", collection: "events", op: "sum", field: "gone" },
      loading,
      null,
    ],
  ])("returns the field problem for %s", (_, calc, fields, expected) => {
    expect(fieldProblem(calc, fields)).toBe(expected);
  });
});

describe("specProblem", () => {
  const list = (keys: TileField[]): FieldList => ({
    status: "ready",
    collections: ["events"],
    response: {
      keys,
      key_groups: [],
      custom_keys_truncated: false,
      name_errors: [],
    },
  });
  const keys = [field("os_name"), field("duration", { calculate: true })];
  const fields: SpecFields = {
    shared: list(keys),
    byCollection: { events: list(keys) },
  };
  const loading: SpecFields = {
    shared: { status: "loading", collections: ["events"] },
    byCollection: { events: { status: "loading", collections: ["events"] } },
  };
  const valid: TileSpec = {
    chart_type: "table_categorical",
    calculations: [
      { name: "total", collection: "events", op: "sum", field: "duration" },
    ],
    formulas: [{ name: "rate", expression: "$total * 2" }],
    breakdowns: ["os_name"],
    controls: ["os_name"],
    orders: [{ by: "total", direction: "desc" }],
    havings: [{ by: "total", operator: "gt", value: 1 }],
  };
  const fix = "Fix the problems in the spec";
  // A filter on a field that the collections don't have.
  const missingField: ExprTree = {
    condition: { key_name: "gone", operator: "in", values: [{ text: "x" }] },
  };
  const calc = valid.calculations[0];

  it("returns null for a valid spec", () => {
    expect(specProblem(valid, fields)).toBeNull();
  });

  it("asks for a calculation before checking the rest of the spec", () => {
    expect(specProblem({ ...valid, calculations: [] }, fields)).toBe(
      "Add a calculation",
    );
  });

  it.each<[string, Partial<TileSpec>]>([
    ["shape", { chart_type: "pie_categorical", breakdowns: [] }],
    ["limit", { limit: 1001 }],
    ["calculation name", { calculations: [{ ...calc, name: "Bad" }] }],
    ["calculation field", { calculations: [{ ...calc, field: undefined }] }],
    [
      "calculation filter",
      {
        calculations: [
          {
            ...calc,
            where: missingField,
          },
        ],
      },
    ],
    ["formula name", { formulas: [{ name: "total", expression: "$total" }] }],
    ["formula expression", { formulas: [{ name: "rate", expression: "$x" }] }],
    [
      "shared filter",
      {
        filters: missingField,
      },
    ],
    ["breakdown", { breakdowns: ["gone"] }],
    ["control", { controls: ["gone"] }],
    ["order", { orders: [{ by: "gone", direction: "asc" }] }],
    ["having", { havings: [{ by: "gone", operator: "gt", value: 1 }] }],
  ])("reports a %s problem", (_, change) => {
    expect(specProblem({ ...valid, ...change }, fields)).toBe(fix);
  });

  it("skips field checks until the fields load", () => {
    const needsFields: TileSpec = {
      ...valid,
      calculations: [{ ...calc, field: "gone" }],
      breakdowns: ["gone"],
      controls: ["gone"],
      filters: missingField,
    };
    expect(specProblem(needsFields, fields)).toBe(fix);
    expect(specProblem(needsFields, loading)).toBeNull();
    expect(specProblem({ ...valid, limit: 1001 }, loading)).toBe(fix);
  });
});
