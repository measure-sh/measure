import {
  tileCollections,
  type TileCalculation,
  type TileChartType,
  type TileField,
  type TileFieldsResponse,
  type TileSpec,
} from "@/app/api/api_calls";
import type { ExprTree } from "@/app/api/filter_types";
import { buildConditionGroup } from "../dynamic_query/conditions";
import { findKey } from "../dynamic_query/keys";
import { formatFilterExpr, parseFilterExpr } from "../dynamic_query/parse";
import { findFilterIssues } from "../dynamic_query/validate";

export const CHART_TYPES: { value: TileChartType; label: string }[] = [
  { value: "line_time", label: "Line over time" },
  { value: "bar_clustered_time", label: "Clustered bars over time" },
  { value: "bar_stacked_time", label: "Stacked bars over time" },
  { value: "bar_clustered_categorical", label: "Clustered bars" },
  { value: "bar_stacked_categorical", label: "Stacked bars" },
  { value: "pie_categorical", label: "Pie" },
  { value: "table_categorical", label: "Table" },
  { value: "stat", label: "Number" },
  { value: "stat_sparkline", label: "Number with sparkline" },
];

export const CALCULATION_OPS = [
  { value: "count", label: "Count" },
  { value: "count_distinct", label: "Count distinct" },
  { value: "sum", label: "Sum" },
  { value: "avg", label: "Average" },
  { value: "min", label: "Minimum" },
  { value: "max", label: "Maximum" },
  { value: "p50", label: "p50" },
  { value: "p75", label: "p75" },
  { value: "p90", label: "p90" },
  { value: "p95", label: "p95" },
  { value: "p99", label: "p99" },
];

// Granularity sets the bucket size in seconds. A value of 0 lets the backend
// choose a size for the date range.
export const GRANULARITIES = [
  { value: 0, label: "Auto" },
  { value: 60, label: "1 minute" },
  { value: 300, label: "5 minutes" },
  { value: 600, label: "10 minutes" },
  { value: 900, label: "15 minutes" },
  { value: 1800, label: "30 minutes" },
  { value: 3600, label: "1 hour" },
  { value: 10800, label: "3 hours" },
  { value: 21600, label: "6 hours" },
  { value: 43200, label: "12 hours" },
  { value: 86400, label: "1 day" },
  { value: 604800, label: "1 week" },
];

export const HAVING_OPERATORS = ["eq", "neq", "gt", "gte", "lt", "lte"];

export function usesGranularity(chartType: TileChartType): boolean {
  return chartType.endsWith("_time") || chartType === "stat_sparkline";
}

export function usesLimit(chartType: TileChartType): boolean {
  return chartType !== "stat" && chartType !== "stat_sparkline";
}

export function usesBreakdowns(chartType: TileChartType): boolean {
  return chartType !== "stat" && chartType !== "stat_sparkline";
}

// The chart shows formulas when the spec has any; otherwise, it shows
// calculations.
function shownValueCount(spec: TileSpec): number {
  return (spec.formulas ?? []).length || spec.calculations.length;
}

// shapeProblem says what to change when the chart type cannot show the spec’s
// values and breakdowns. A spec with no calculations is still being built, so
// it has no shape problem yet.
export function shapeProblem(spec: TileSpec): string | null {
  if (spec.calculations.length === 0) {
    return null;
  }
  const label = CHART_TYPES.find((c) => c.value === spec.chart_type)?.label;
  const oneValue =
    spec.chart_type === "stat" ||
    spec.chart_type === "stat_sparkline" ||
    spec.chart_type === "pie_categorical";
  if (oneValue && shownValueCount(spec) !== 1) {
    return `${label} shows one value. Use one calculation or one formula`;
  }
  if (
    spec.chart_type === "pie_categorical" &&
    (spec.breakdowns ?? []).length === 0
  ) {
    return "Pie charts need a breakdown, with each group as a slice";
  }
  const groups = groupLimit(spec);
  if (groups !== null && groups.max === 0) {
    return `${label} can draw up to ${groups.total} ${groups.unit}. Use at most ${groups.total} calculations or formulas`;
  }
  return null;
}

// Maximum items each chart type can draw: series, bars, slices, or rows.
const MAX_TIME_SERIES = 50;
const MAX_BARS = 25;
const MAX_SLICES = 25;
const MAX_TABLE_ROWS = 1000;

// Returns the chart type's maximum number of groups, or null if it has no
// limit. Time and bar charts draw a series or bar for each group and value, so
// more values mean fewer groups.
function groupLimit(
  spec: TileSpec,
): { max: number; total: number; unit: string } | null {
  const values = shownValueCount(spec);
  const perGroup = (total: number, unit: string) => ({
    max: Math.floor(total / values),
    total,
    unit,
  });
  switch (spec.chart_type) {
    case "line_time":
    case "bar_clustered_time":
    case "bar_stacked_time":
      return perGroup(MAX_TIME_SERIES, "series");
    case "bar_clustered_categorical":
    case "bar_stacked_categorical":
      return perGroup(MAX_BARS, "bars");
    case "pie_categorical":
      return { max: MAX_SLICES, total: MAX_SLICES, unit: "slices" };
    case "table_categorical":
      return { max: MAX_TABLE_ROWS, total: MAX_TABLE_ROWS, unit: "rows" };
    default:
      return null;
  }
}

export function limitProblem(spec: TileSpec): string | null {
  const groups = groupLimit(spec);
  if (spec.limit === undefined || groups === null || groups.max === 0) {
    return null;
  }
  if (
    Number.isInteger(spec.limit) &&
    spec.limit >= 1 &&
    spec.limit <= groups.max
  ) {
    return null;
  }
  const label = CHART_TYPES.find((c) => c.value === spec.chart_type)?.label;
  const values = shownValueCount(spec);
  const each = groups.max === groups.total ? "" : `, ${values} per group`;
  return `Enter a limit from 1 to ${groups.max}. ${label} can draw up to ${groups.total} ${groups.unit}${each}`;
}

export function filterText(tree: ExprTree | undefined): string | null {
  return tree === undefined ? null : formatFilterExpr(tree) || null;
}

export function filterTree(text: string | null): ExprTree | undefined {
  if (text === null) {
    return undefined;
  }
  const parsed = parseFilterExpr(text);
  return parsed.ok ? parsed.tree : undefined;
}

function treeKeys(tree: ExprTree | undefined): string[] {
  if (tree === undefined) {
    return [];
  }
  if (tree.condition !== undefined) {
    return [tree.condition.key_name];
  }
  return (tree.children ?? []).flatMap(treeKeys);
}

const UNLISTED_PREFIXES = [
  "custom.",
  "request_header.",
  "response_header.",
  "checkpoint.",
];

// unlistedFieldNames returns the custom and prefix fields used by the spec so
// the field lists can include them.
export function unlistedFieldNames(spec: TileSpec): string[] {
  const names = [
    ...(spec.breakdowns ?? []),
    ...(spec.controls ?? []),
    ...treeKeys(spec.filters),
    ...spec.calculations.flatMap((calc) => [
      ...(calc.field === undefined ? [] : [calc.field]),
      ...treeKeys(calc.where),
    ]),
  ];
  return [
    ...new Set(
      names.filter((name) =>
        UNLISTED_PREFIXES.some((prefix) => name.startsWith(prefix)),
      ),
    ),
  ].sort();
}

export function valueNames(spec: TileSpec): string[] {
  return [
    ...spec.calculations.map((calc) => calc.name),
    ...(spec.formulas ?? []).map((formula) => formula.name),
  ];
}

// Names start with a lowercase letter and contain only lowercase letters,
// digits, and underscores. They can be up to 64 characters long.
const MAX_NAME_LENGTH = 64;
const NAME_PATTERN = new RegExp(`^[a-z][a-z0-9_]{0,${MAX_NAME_LENGTH - 1}}$`);

// The maximum label length for a calculation or formula.
export const MAX_LABEL_LENGTH = 64;

export function nameProblem(name: string, taken: string[]): string | null {
  if (!NAME_PATTERN.test(name)) {
    return "Start with a lowercase letter, then use lowercase letters, digits, and _";
  }
  if (taken.includes(name)) {
    return "Another calculation, formula, or breakdown has this name";
  }
  return null;
}

const MAX_FORMULA_LENGTH = 1000;
// The maximum nesting of parentheses and minus signs in a formula.
const MAX_FORMULA_DEPTH = 32;

// Reads an expression of numbers, $name references, + - * / and parentheses,
// and returns the referenced names.
//
//	expression = term { ("+" | "-") term }
//	term       = factor { ("*" | "/") factor }
//	factor     = "-" factor | "(" expression ")" | number | "$" name
export function formulaReferences(
  text: string,
): { references: string[] } | { error: string } {
  if (text.length > MAX_FORMULA_LENGTH) {
    return { error: `Use at most ${MAX_FORMULA_LENGTH} characters` };
  }
  let pos = 0;
  const references: string[] = [];
  const skipSpace = () => {
    while (pos < text.length && /\s/.test(text[pos])) {
      pos++;
    }
  };
  const unexpected = () => `Unexpected ${text[pos]} at character ${pos + 1}`;
  // Each function returns an error message, or null if it read its part.
  const expression = (depth: number, operators: string): string | null => {
    const read =
      operators === "+-" ? () => expression(depth, "*/") : () => factor(depth);
    const error = read();
    if (error !== null) {
      return error;
    }
    for (;;) {
      skipSpace();
      if (pos >= text.length || !operators.includes(text[pos])) {
        return null;
      }
      pos++;
      const next = read();
      if (next !== null) {
        return next;
      }
    }
  };
  const factor = (depth: number): string | null => {
    if (depth > MAX_FORMULA_DEPTH) {
      return `Use at most ${MAX_FORMULA_DEPTH} levels of parentheses and minus signs`;
    }
    skipSpace();
    if (pos >= text.length) {
      return "Finish with a number, a $name or (";
    }
    const char = text[pos];
    if (char === "-") {
      pos++;
      return factor(depth + 1);
    }
    if (char === "(") {
      const open = pos;
      pos++;
      const error = expression(depth + 1, "+-");
      if (error !== null) {
        return error;
      }
      skipSpace();
      if (text[pos] !== ")") {
        return `Close ( at character ${open + 1} with )`;
      }
      pos++;
      return null;
    }
    if (char === "$") {
      pos++;
      const start = pos;
      while (pos < text.length && /[a-z0-9_]/.test(text[pos])) {
        pos++;
      }
      if (pos === start) {
        return `Add a calculation name after $ at character ${start}`;
      }
      references.push(text.slice(start, pos));
      return null;
    }
    if (/[0-9.]/.test(char)) {
      const start = pos;
      while (pos < text.length && /[0-9.]/.test(text[pos])) {
        pos++;
      }
      const number = text.slice(start, pos);
      return /^(\d+\.?\d*|\.\d+)$/.test(number)
        ? null
        : `${number} is not a valid number`;
    }
    return unexpected();
  };
  skipSpace();
  if (pos >= text.length) {
    return {
      error: "Write an expression, for example $crashes / $sessions * 100",
    };
  }
  const error = expression(0, "+-");
  if (error !== null) {
    return { error };
  }
  skipSpace();
  return pos < text.length ? { error: unexpected() } : { references };
}

export function formulaProblem(
  expression: string,
  calculations: string[],
): string | null {
  const parsed = formulaReferences(expression);
  if ("error" in parsed) {
    return parsed.error;
  }
  const unknown = parsed.references.find(
    (name) => !calculations.includes(name),
  );
  return unknown === undefined ? null : `$${unknown} is not a calculation`;
}

function nameFrom(text: string): string {
  const name = text
    .toLowerCase()
    .replace(/[^a-z0-9_]+/g, "_")
    .replace(/^[^a-z]+/, "")
    .replace(/_+$/, "")
    .slice(0, MAX_NAME_LENGTH);
  return name === "" ? "value" : name;
}

export function uniqueName(base: string, taken: string[]): string {
  if (!taken.includes(base)) {
    return base;
  }
  for (let i = 2; ; i++) {
    const suffix = `_${i}`;
    const name = base.slice(0, MAX_NAME_LENGTH - suffix.length) + suffix;
    if (!taken.includes(name)) {
      return name;
    }
  }
}

export function calculationName(
  calc: Pick<TileCalculation, "collection" | "op" | "field">,
  taken: string[],
): string {
  const base =
    calc.op === "count" || calc.field === undefined
      ? `${calc.op}_${calc.collection}`
      : `${calc.op}_${calc.field.replace(/^custom\./, "")}`;
  return uniqueName(nameFrom(base), taken);
}

// Remove the edited item's name from the list. Other items with the same
// name remain, so the name is still considered taken.
export function takenNames(spec: TileSpec, except?: string): string[] {
  const names = [...valueNames(spec), ...(spec.breakdowns ?? [])];
  const own = except === undefined ? -1 : names.indexOf(except);
  return names.filter((_, index) => index !== own);
}

// withoutName removes orders and having clauses that refer to the deleted name.
export function withoutName(spec: TileSpec, name: string): TileSpec {
  return {
    ...spec,
    orders: spec.orders?.filter((order) => order.by !== name),
    havings: spec.havings?.filter((having) => having.by !== name),
  };
}

// compactSpec removes empty sections and default values from the spec.
export function compactSpec(spec: TileSpec): TileSpec {
  const compact: Record<string, unknown> = { ...spec };
  for (const [key, value] of Object.entries(compact)) {
    // Keep calculations in the spec; later code expects the list to exist.
    if (key === "calculations") {
      continue;
    }
    if (value === undefined || (Array.isArray(value) && value.length === 0)) {
      delete compact[key];
    }
  }
  for (const key of ["granularity", "limit"]) {
    if (compact[key] === 0) {
      delete compact[key];
    }
  }
  return compact as TileSpec;
}

// A spec with no calculations has no collections, so it has no fields.
export type FieldList =
  | { status: "none"; collections: [] }
  | { status: "loading"; collections: string[] }
  | { status: "error"; collections: string[] }
  | { status: "ready"; collections: string[]; response: TileFieldsResponse };

// Fields shared by every collection in the spec, and the fields of each
// collection.
export type SpecFields = {
  shared: FieldList;
  byCollection: Record<string, FieldList>;
};

export function fieldList(
  collections: string[],
  query: {
    data?: TileFieldsResponse;
    isError: boolean;
    isPlaceholderData: boolean;
  },
): FieldList {
  if (collections.length === 0) {
    return { status: "none", collections: [] };
  }
  // Placeholder data retains fields from the previous collections. A failed
  // refetch retains the fields that loaded before it.
  if (query.data !== undefined && !query.isPlaceholderData) {
    return { status: "ready", collections, response: query.data };
  }
  return query.isError
    ? { status: "error", collections }
    : { status: "loading", collections };
}

export function specFieldsStatus(
  fields: SpecFields,
): "loading" | "error" | "ready" {
  const statuses = [
    fields.shared.status,
    ...Object.values(fields.byCollection).map((list) => list.status),
  ];
  if (statuses.includes("error")) {
    return "error";
  }
  return statuses.includes("loading") ? "loading" : "ready";
}

// Specs with the same key use the same field lists.
export function fieldsKey(spec: TileSpec): string {
  return JSON.stringify([tileCollections(spec), unlistedFieldNames(spec)]);
}

export function collectionFields(
  fields: SpecFields,
  collection: string,
): FieldList {
  return (
    fields.byCollection[collection] ?? {
      status: "loading",
      collections: [collection],
    }
  );
}

export function readyKeys(fields: FieldList): TileField[] {
  return fields.status === "ready" ? fields.response.keys : [];
}

export function nameError(fields: FieldList, name: string): string | null {
  if (fields.status !== "ready") {
    return null;
  }
  return (
    fields.response.name_errors.find((error) => error.name === name)?.message ??
    null
  );
}

// unusableNames returns names the loaded fields do not support for this use,
// and names that the backend reported a name error for. It returns no names
// until the fields load.
export function unusableNames(
  fields: FieldList,
  names: string[],
  usable: (field: TileField) => boolean,
): string[] {
  if (fields.status !== "ready") {
    return [];
  }
  return names.filter((name) => {
    const key = findKey(fields.response.keys, name);
    return (
      key === undefined || !usable(key) || nameError(fields, name) !== null
    );
  });
}

export function usableFor(op: string): (field: TileField) => boolean {
  return op === "count_distinct"
    ? (field) => field.count_distinct
    : (field) => field.calculate;
}

export function fieldProblem(
  calc: TileCalculation,
  fields: FieldList,
): string | null {
  if (calc.op === "count") {
    return null;
  }
  if (calc.field === undefined) {
    return "Pick a field";
  }
  if (unusableNames(fields, [calc.field], usableFor(calc.op)).length === 0) {
    return null;
  }
  return (
    nameError(fields, calc.field) ??
    "This operation cannot use this field. Pick another field"
  );
}

// names is the list of names that an order can use; the function reports a
// problem when by is not in names.
export function orderProblem(by: string, names: string[]): string | null {
  return names.includes(by)
    ? null
    : `${by} isn’t a calculation, formula, or breakdown. Choose another`;
}

// names is the list of names that a having can use; the function reports a
// problem when by is not in names.
export function havingProblem(by: string, names: string[]): string | null {
  return names.includes(by)
    ? null
    : `${by} isn’t a calculation or formula. Choose another`;
}

// Returns the first filter issue, such as a field missing from one or more
// collections.
function filterProblem(
  tree: ExprTree | undefined,
  fields: FieldList,
): string | null {
  const text = filterText(tree);
  if (text === null || fields.status !== "ready") {
    return null;
  }
  const parsed = parseFilterExpr(text);
  const keys = fields.response.keys;
  const conditions = buildConditionGroup(parsed.ok ? parsed.tree : null, keys);
  return findFilterIssues(parsed, keys, conditions)[0]?.message ?? null;
}

// Returns why the spec cannot run, or null if it can. The builder shows each
// problem beside the relevant part of the spec.
export function specProblem(spec: TileSpec, fields: SpecFields): string | null {
  if (spec.calculations.length === 0) {
    return "Add a calculation";
  }
  const taken = (name: string) => takenNames(spec, name);
  const calculations = spec.calculations.map((calc) => calc.name);
  // Each unusable breakdown or control name is a problem.
  const problems = [
    shapeProblem(spec),
    limitProblem(spec),
    ...spec.calculations.flatMap((calc) => {
      const calcFields = collectionFields(fields, calc.collection);
      return [
        nameProblem(calc.name, taken(calc.name)),
        fieldProblem(calc, calcFields),
        filterProblem(calc.where, calcFields),
      ];
    }),
    ...(spec.formulas ?? []).flatMap((formula) => [
      nameProblem(formula.name, taken(formula.name)),
      formulaProblem(formula.expression, calculations),
    ]),
    filterProblem(spec.filters, fields.shared),
    ...unusableNames(fields.shared, spec.breakdowns ?? [], (f) => f.breakdown),
    ...unusableNames(fields.shared, spec.controls ?? [], (f) => f.control),
    ...(spec.orders ?? []).map((order) =>
      orderProblem(order.by, takenNames(spec)),
    ),
    ...(spec.havings ?? []).map((having) =>
      havingProblem(having.by, valueNames(spec)),
    ),
  ];
  return problems.some((problem) => problem !== null)
    ? "Fix the problems in the spec"
    : null;
}
