import { beforeEach, describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import {
  fireEvent,
  render,
  renderHook,
  screen,
  within,
} from "@testing-library/react";

import {
  tileCollections,
  type TileField,
  type TileSpec,
} from "@/app/api/api_calls";
import { fieldList } from "@/app/components/dashboard/builder_spec";

function field(name: string, flags: Partial<TileField> = {}): TileField {
  return {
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
  };
}

const fields = [
  field("os_name"),
  field("duration", { calculate: true, breakdown: false, control: false }),
  field("country", { control: false }),
  field("region", { breakdown: false }),
];

const defaultCollections = {
  isSuccess: true,
  isError: false,
  data: {
    collections: [
      { name: "events", label: "All events", group: "", description: "" },
      { name: "http", label: "HTTP requests", group: "", description: "" },
    ],
  },
};

const defaultFields = {
  isError: false,
  isPlaceholderData: false,
  data: {
    keys: fields,
    key_groups: ["Device"],
    custom_keys_truncated: false,
    name_errors: [] as { name: string; message: string }[],
  },
};

let mockCollections: any = defaultCollections;
let mockFields: any = defaultFields;
const mockUseTileFieldsQuery = jest.fn();
const mockUseTileFieldsQueries = jest.fn();
const mockLoadTileFields = jest.fn();

jest.mock("@/app/query/hooks", () => ({
  __esModule: true,
  useTileCollectionsQuery: () => mockCollections,
  useLoadTileFields: () => mockLoadTileFields,
  useTileFieldsQuery: (...args: unknown[]) => {
    mockUseTileFieldsQuery(...args);
    return mockFields;
  },
  useTileFieldsQueries: (...args: unknown[]) => {
    mockUseTileFieldsQueries(...args);
    return (args[1] as string[]).map(() => mockFields);
  },
}));

// Each item is a button labeled "<title>: <value>", so tests can click an item
// by its text. data-selected marks the initial selection.
jest.mock("@/app/components/dropdown_select", () => ({
  __esModule: true,
  DropdownSelectType: { SingleString: "SingleString" },
  default: ({
    title,
    items,
    initialSelected,
    disabled,
    onChangeSelected,
  }: any) => (
    <div>
      {items.map((item: any, index: number) => {
        const value = typeof item === "string" ? item : item.value;
        return (
          <button
            key={index}
            type="button"
            disabled={disabled}
            data-selected={String(value === initialSelected)}
            onClick={() => onChangeSelected(value)}
          >
            {`${title}: ${value}`}
          </button>
        );
      })}
    </div>
  ),
}));

jest.mock("@/app/components/dynamic_query/condition_input", () => ({
  __esModule: true,
  default: ({
    placeholder,
    keys,
    keysUnavailable,
    filterExpr,
    onChange,
  }: any) => (
    <div
      data-testid="filter"
      data-keys={keys === null ? "loading" : String(keys.length)}
      data-unavailable={String(keysUnavailable)}
      data-expr={filterExpr ?? ""}
    >
      {placeholder}
      <button type="button" onClick={() => onChange("os_name:in:ios")}>
        {`set ${placeholder}`}
      </button>
      <button type="button" onClick={() => onChange(null)}>
        {`clear ${placeholder}`}
      </button>
    </div>
  ),
}));

// Render offered fields so tests can check which fields each picker shows.
jest.mock("@/app/components/dynamic_query/key_picker", () => ({
  __esModule: true,
  default: ({ keys, onSelect, trigger }: any) => (
    <div>
      {trigger}
      {keys.map((key: any) => (
        <button key={key.name} type="button" onClick={() => onSelect(key)}>
          {`pick ${key.name}`}
        </button>
      ))}
    </div>
  ),
}));

import TileBuilder, {
  useLoadSpecFields,
  useSpecFields,
} from "@/app/components/dashboard/tile_builder";

const spec: TileSpec = {
  chart_type: "line_time",
  calculations: [
    {
      name: "p95_duration",
      collection: "http",
      op: "p95",
      field: "duration",
      where: { condition: { key_name: "os_name", operator: "in" } },
    },
  ],
  breakdowns: ["os_name"],
  orders: [{ by: "os_name", direction: "asc" }],
};

const sumCalc = { name: "sum_http", collection: "http", op: "sum" };

// Builds the fields passed to the builder from the mocked query result in
// mockFields.
function specFields(next: TileSpec) {
  const collections = tileCollections(next);
  return {
    shared: fieldList(collections, mockFields),
    byCollection: Object.fromEntries(
      collections.map((collection) => [
        collection,
        fieldList([collection], mockFields),
      ]),
    ),
  };
}

function renderBuilder(next: Partial<TileSpec> = {}) {
  const onChange = jest.fn();
  const full = { ...spec, ...next };
  render(
    <TileBuilder
      appId="app"
      spec={full}
      fields={specFields(full)}
      onChange={onChange}
    />,
  );
  return onChange;
}

const noCalculations = { calculations: [], breakdowns: [], orders: [] };

const lastSpec = (onChange: jest.Mock) =>
  onChange.mock.lastCall![0] as TileSpec;
const click = (text: string, index = 0) =>
  fireEvent.click(screen.getAllByText(text)[index]);
const section = (title: string) => screen.getByText(title).parentElement!;
const button = (name: string) => screen.getByRole("button", { name });
const type = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });

beforeEach(() => {
  mockCollections = defaultCollections;
  mockFields = defaultFields;
});

describe("TileBuilder", () => {
  it("shows only supported fields in each spec section", () => {
    renderBuilder();
    expect(screen.getAllByText("pick duration")).toHaveLength(1);
    expect(screen.getAllByText("pick os_name")).toHaveLength(2);
  });

  it("clears a calculation's field and filter and updates its generated name when the collection changes", () => {
    const onChange = renderBuilder();
    fireEvent.click(screen.getByText("Collection: events"));
    expect(onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        calculations: [{ name: "p95_events", collection: "events", op: "p95" }],
      }),
    );
  });

  it("removes order clauses that use a deleted breakdown", () => {
    const onChange = renderBuilder();
    fireEvent.click(screen.getByLabelText("Remove os_name"));
    const next = lastSpec(onChange);
    expect(next.breakdowns).toBeUndefined();
    expect(next.orders).toBeUndefined();
  });

  it("disables the name-based actions, marks filters unavailable, and adds a count of events when the spec has no calculations", () => {
    const onChange = renderBuilder(noCalculations);
    expect(screen.getByTestId("filter")).toHaveAttribute(
      "data-unavailable",
      "true",
    );
    expect(button("Add formula")).toBeDisabled();
    expect(button("Add order")).toBeDisabled();
    expect(button("Add having")).toBeDisabled();

    fireEvent.click(button("Add calculation"));
    expect(lastSpec(onChange).calculations).toEqual([
      { name: "count_events", collection: "events", op: "count" },
    ]);
  });
});

describe("TileBuilder loading states", () => {
  it("shows a skeleton until collections load", () => {
    mockCollections = { isSuccess: false, isError: false };
    renderBuilder();
    expect(screen.queryByText("Calculations")).toBeNull();
  });

  it.each([
    [
      "loading",
      { data: undefined, isError: false, isPlaceholderData: false },
      "loading",
    ],
    [
      "showing placeholder data",
      { ...defaultFields, isPlaceholderData: true },
      "loading",
    ],
    ["ready", defaultFields, "4"],
  ])(
    "passes the available fields to filters, and disables field controls until they load, when field data is %s",
    (_, query, keys) => {
      mockFields = query;
      renderBuilder();
      const filter = screen.getAllByTestId("filter")[0];
      expect(filter).toHaveAttribute("data-keys", keys);
      expect(filter).toHaveAttribute("data-unavailable", "false");
      const loading = keys === "loading";
      expect(button("Add breakdown").hasAttribute("disabled")).toBe(loading);
      expect(button("Add control").hasAttribute("disabled")).toBe(loading);
      expect(
        button("Remove os_name")
          .closest("li")!
          .querySelector("button")!
          .hasAttribute("disabled"),
      ).toBe(loading);
    },
  );

  it("requests fields for the spec's collections and custom fields", () => {
    const { result } = renderHook(() =>
      useSpecFields("app", {
        ...spec,
        calculations: [
          spec.calculations[0],
          { ...sumCalc, collection: "events" },
        ],
        breakdowns: ["custom.plan"],
      }),
    );
    expect(mockUseTileFieldsQuery).toHaveBeenCalledWith(
      "app",
      ["http", "events"],
      ["custom.plan"],
    );
    expect(mockUseTileFieldsQueries).toHaveBeenCalledWith(
      "app",
      ["http", "events"],
      ["custom.plan"],
    );
    expect(result.current.shared.status).toBe("ready");
    expect(Object.keys(result.current.byCollection)).toEqual([
      "http",
      "events",
    ]);
  });

  it("loads the shared and collection field lists read by useSpecFields", async () => {
    mockLoadTileFields.mockResolvedValue(undefined);
    const { result } = renderHook(() => useLoadSpecFields("app"));
    await result.current({
      ...spec,
      calculations: [
        spec.calculations[0],
        { ...sumCalc, collection: "events" },
      ],
      breakdowns: ["custom.plan"],
    });
    expect(mockLoadTileFields.mock.calls).toEqual([
      ["app", ["http", "events"], ["custom.plan"]],
      ["app", ["http"], ["custom.plan"]],
      ["app", ["events"], ["custom.plan"]],
    ]);
  });
});

describe("TileBuilder chart type, granularity and limit", () => {
  it.each([
    ["line_time", true, true, true],
    ["bar_clustered_categorical", false, true, true],
    ["stat", false, false, false],
    ["stat_sparkline", true, false, false],
  ] as const)(
    "shows the controls %s uses",
    (chartType, granularity, limit, breakdowns) => {
      renderBuilder({ chart_type: chartType });
      expect(screen.queryByText("Granularity") !== null).toBe(granularity);
      expect(screen.queryByLabelText("Limit") !== null).toBe(limit);
      expect(screen.queryByText("Breakdowns") !== null).toBe(breakdowns);
    },
  );

  it("marks the current chart type as selected", () => {
    renderBuilder();
    expect(screen.getByText("Chart: line_time")).toHaveAttribute(
      "data-selected",
      "true",
    );
    expect(screen.getByText("Chart: pie_categorical")).toHaveAttribute(
      "data-selected",
      "false",
    );
  });

  it("clears the breakdowns, orders, granularity and limit that the new chart type does not use, and keeps the ones it uses", () => {
    const onChange = renderBuilder({ granularity: 3600, limit: 5 });
    click("Chart: stat");
    const next = lastSpec(onChange);
    expect(next.chart_type).toBe("stat");
    expect(next.breakdowns).toBeUndefined();
    expect(next.orders).toBeUndefined();
    expect(next.granularity).toBeUndefined();
    expect(next.limit).toBeUndefined();

    click("Chart: bar_stacked_time");
    expect(lastSpec(onChange)).toMatchObject({
      chart_type: "bar_stacked_time",
      granularity: 3600,
      limit: 5,
    });
  });

  it("selects a granularity that is not in the picker, sets granularity, and omits it for Auto", () => {
    const onChange = renderBuilder({ granularity: 7 });
    expect(screen.getByText("Granularity: 7")).toHaveAttribute(
      "data-selected",
      "true",
    );
    click("Granularity: 300");
    expect(lastSpec(onChange).granularity).toBe(300);
    click("Granularity: 0");
    expect(lastSpec(onChange).granularity).toBeUndefined();
  });

  it("marks an invalid limit and restores the last valid value on blur, sets valid numbers, and clears the limit when empty", () => {
    const onChange = renderBuilder({ limit: 5 });
    const input = screen.getByLabelText("Limit") as HTMLInputElement;
    for (const text of ["0", "1.5"]) {
      fireEvent.change(input, { target: { value: text } });
      expect(input).toHaveAttribute("aria-invalid", "true");
      expect(input.value).toBe(text);
    }
    expect(onChange).not.toHaveBeenCalled();
    fireEvent.blur(input);
    expect(input.value).toBe("5");
    expect(input).toHaveAttribute("aria-invalid", "false");

    fireEvent.change(input, { target: { value: "10" } });
    expect(lastSpec(onChange).limit).toBe(10);
    fireEvent.change(input, { target: { value: "" } });
    expect(lastSpec(onChange).limit).toBeUndefined();
  });

  it.each([
    [25, null],
    [
      26,
      "Enter a limit from 1 to 25. Line over time can draw up to 50 series, 2 per group",
    ],
  ] as const)(
    "shows the limit range for line_time with a limit of %i",
    (limit, message) => {
      renderBuilder({
        calculations: [0, 1].map((i) => ({
          ...sumCalc,
          name: `c${i}`,
          field: "duration",
        })),
        limit,
      });
      const shown = screen.queryByText(/^Enter a limit from/);
      if (message === null) {
        expect(shown).toBeNull();
      } else {
        expect(shown).toHaveTextContent(message);
      }
    },
  );
});

describe("TileBuilder calculations", () => {
  it("does not let the user remove the only calculation, and adds a calculation that counts the last calculation's collection", () => {
    const onChange = renderBuilder();
    expect(button("Remove calculation")).toBeDisabled();
    fireEvent.click(button("Add calculation"));
    expect(lastSpec(onChange).calculations).toEqual([
      spec.calculations[0],
      { name: "count_http", collection: "http", op: "count" },
    ]);
  });

  it("removes a calculation with the orders and havings that use it", () => {
    const onChange = renderBuilder({
      calculations: [
        spec.calculations[0],
        { name: "total", collection: "events", op: "count" },
      ],
      orders: [
        { by: "total", direction: "asc" },
        { by: "os_name", direction: "asc" },
      ],
      havings: [{ by: "total", operator: "gt", value: 1 }],
    });
    fireEvent.click(
      screen.getAllByRole("button", { name: "Remove calculation" })[1],
    );
    const next = lastSpec(onChange);
    expect(next.calculations.map((calc) => calc.name)).toEqual([
      "p95_duration",
    ]);
    expect(next.orders).toEqual([{ by: "os_name", direction: "asc" }]);
    expect(next.havings).toBeUndefined();
  });

  it("updates the spec with the entered calculation name even when invalid, and keeps formulas unchanged", () => {
    const onChange = renderBuilder({
      formulas: [{ name: "seconds", expression: "$p95_duration / 1000" }],
    });
    const input = screen.getByLabelText("Calculation name");
    expect(input).toHaveAttribute("aria-invalid", "false");
    type("Calculation name", "Bad Name");
    const next = lastSpec(onChange);
    expect(next.calculations[0].name).toBe("Bad Name");
    expect(next.formulas![0].expression).toBe("$p95_duration / 1000");
  });

  it("keeps a supported field and renames the generated name when the operation changes", () => {
    const onChange = renderBuilder();
    click("Op: sum");
    expect(lastSpec(onChange).calculations[0]).toMatchObject({
      op: "sum",
      field: "duration",
      name: "sum_duration",
    });
  });

  it("clears the field when the new operation is count or does not support it", () => {
    const onChange = renderBuilder({
      calculations: [
        {
          name: "count_distinct_os_name",
          collection: "http",
          op: "count_distinct",
          field: "os_name",
        },
      ],
    });
    click("Op: count");
    expect(lastSpec(onChange).calculations[0]).toMatchObject({
      op: "count",
      name: "count_http",
    });
    expect(lastSpec(onChange).calculations[0].field).toBeUndefined();

    click("Op: sum");
    expect(lastSpec(onChange).calculations[0].field).toBeUndefined();
  });

  it("keeps a user-written name when the calculation changes", () => {
    const onChange = renderBuilder({
      calculations: [{ ...spec.calculations[0], name: "latency" }],
    });
    click("Op: avg");
    expect(lastSpec(onChange).calculations[0].name).toBe("latency");
  });

  it("sets the field from the picker and renames a generated name", () => {
    const onChange = renderBuilder({
      calculations: [sumCalc],
      breakdowns: [],
      orders: [],
    });
    fireEvent.click(within(section("Calculations")).getByText("pick duration"));
    expect(lastSpec(onChange).calculations[0]).toMatchObject({
      field: "duration",
      name: "sum_duration",
    });
  });

  it("sets the filter on a calculation, and clears it", () => {
    const onChange = renderBuilder({
      calculations: [
        {
          ...sumCalc,
          where: { condition: { key_name: "os_name", operator: "in" } },
        },
      ],
    });
    click("set Add filter…");
    expect(lastSpec(onChange).calculations[0].where).toEqual({
      condition: {
        key_name: "os_name",
        operator: "in",
        values: [{ text: "ios" }],
      },
    });
    click("clear Add filter…");
    expect(lastSpec(onChange).calculations[0].where).toBeUndefined();
  });

  it("does not offer the field picker for count", () => {
    renderBuilder({
      calculations: [{ name: "n", collection: "http", op: "count" }],
    });
    expect(screen.queryByText("Select field")).toBeNull();
  });

  it.each<[string, Partial<TileSpec>]>([
    [
      "two calculations",
      { calculations: [spec.calculations[0], spec.calculations[0]] },
    ],
    [
      "a formula and a calculation",
      { formulas: [{ name: "p95_duration", expression: "$p95_duration" }] },
    ],
    [
      "a calculation and a breakdown",
      { calculations: [{ ...spec.calculations[0], name: "os_name" }] },
    ],
  ])("shows the duplicate name error when %s share a name", (_, next) => {
    renderBuilder(next);
    expect(
      screen.getAllByText(
        "Another calculation, formula, or breakdown has this name",
      ).length,
    ).toBeGreaterThan(0);
  });

  it("tells the user what to change when no field is picked, or the operation cannot use the field, or the field is not loaded", () => {
    renderBuilder({
      calculations: [
        sumCalc,
        { ...sumCalc, name: "b", field: "os_name" },
        { ...sumCalc, name: "c", field: "gone" },
      ],
      breakdowns: [],
      orders: [],
    });
    expect(screen.getByText("Pick a field")).toBeInTheDocument();
    expect(
      screen.getAllByText(
        "This operation cannot use this field. Pick another field",
      ),
    ).toHaveLength(2);
  });

  it("shows the backend's error for a calculation field and a breakdown it cannot provide", () => {
    mockFields = {
      ...defaultFields,
      data: {
        ...defaultFields.data,
        name_errors: [
          { name: "duration", message: "duration is not in every collection" },
          { name: "os_name", message: "os_name is ambiguous" },
        ],
      },
    };
    renderBuilder({ calculations: [{ ...sumCalc, field: "duration" }] });
    expect(
      screen.getByText("duration is not in every collection"),
    ).toBeInTheDocument();
    expect(screen.getByText("os_name is ambiguous")).toBeInTheDocument();
  });

  it("shows the calculation shape problem for the chart type", () => {
    renderBuilder({
      chart_type: "stat",
      calculations: [
        spec.calculations[0],
        { name: "n", collection: "http", op: "count" },
      ],
      breakdowns: undefined,
      orders: [],
    });
    expect(
      screen.getByText(
        "Number shows one value. Use one calculation or one formula",
      ),
    ).toBeInTheDocument();
  });

  it("sets and clears the label and decimals of a calculation", () => {
    const onChange = renderBuilder();
    expect(screen.getByText("Label position: before")).toBeDisabled();
    expect(screen.getByLabelText("Label text")).toHaveAttribute(
      "maxlength",
      "64",
    );

    type("Label text", "ms");
    expect(lastSpec(onChange).calculations[0].label).toEqual({
      text: "ms",
      position: "after",
    });
    type("Decimals", "2");
    expect(lastSpec(onChange).calculations[0].decimals).toBe(2);
    type("Decimals", "7");
    expect(screen.getByLabelText("Decimals")).toHaveAttribute(
      "aria-invalid",
      "true",
    );
    expect(lastSpec(onChange).calculations[0].decimals).toBe(2);
  });

  it("changes the label position and removes the label when its text is cleared", () => {
    const labeled = {
      ...spec.calculations[0],
      label: { text: "ms", position: "after" as const },
    };
    const onChange = renderBuilder({ calculations: [labeled] });
    click("Label position: before");
    expect(lastSpec(onChange).calculations[0].label).toEqual({
      text: "ms",
      position: "before",
    });
    type("Label text", "");
    expect(lastSpec(onChange).calculations[0].label).toBeUndefined();
  });
});

describe("TileBuilder formulas", () => {
  const formula = { name: "rate", expression: "$p95_duration / 2" };

  it("adds a formula named formula that divides the calculations", () => {
    const onChange = renderBuilder({
      calculations: [
        spec.calculations[0],
        { name: "n", collection: "http", op: "count" },
      ],
    });
    fireEvent.click(button("Add formula"));
    expect(lastSpec(onChange).formulas).toEqual([
      { name: "formula", expression: "$p95_duration / $n" },
    ]);
  });

  it("edits the name, expression, unit and label of a formula", () => {
    const onChange = renderBuilder({ formulas: [formula] });
    type("Formula name", "ratio");
    expect(lastSpec(onChange).formulas![0].name).toBe("ratio");
    type("Formula expression", "$p95_duration");
    expect(lastSpec(onChange).formulas![0].expression).toBe("$p95_duration");
    click("Unit: milliseconds");
    expect(lastSpec(onChange).formulas![0].unit).toBe("milliseconds");
    fireEvent.change(screen.getAllByLabelText("Label text")[1], {
      target: { value: "x" },
    });
    expect(lastSpec(onChange).formulas![0].label).toEqual({
      text: "x",
      position: "after",
    });
  });

  it("omits the unit when no unit is chosen", () => {
    const onChange = renderBuilder({
      formulas: [{ ...formula, unit: "kibibytes" }],
    });
    expect(screen.getByText("Unit: kibibytes")).toHaveAttribute(
      "data-selected",
      "true",
    );
    fireEvent.click(screen.getByText(/^Unit:\s*$/));
    expect(lastSpec(onChange).formulas![0].unit).toBeUndefined();
  });

  it("shows the problem for an empty expression and for a reference to a missing calculation", () => {
    renderBuilder({
      formulas: [
        { ...formula, expression: " " },
        { name: "other", expression: "$nope" },
      ],
    });
    expect(
      screen.getByText(
        "Write an expression, for example $crashes / $sessions * 100",
      ),
    ).toBeInTheDocument();
    expect(screen.getByText("$nope is not a calculation")).toBeInTheDocument();
  });

  it("removes a formula with the orders and havings that use it", () => {
    const onChange = renderBuilder({
      formulas: [formula],
      orders: [{ by: "rate", direction: "asc" }],
      havings: [{ by: "rate", operator: "gt", value: 1 }],
    });
    fireEvent.click(button("Remove formula"));
    const next = lastSpec(onChange);
    expect(next.formulas).toBeUndefined();
    expect(next.orders).toBeUndefined();
    expect(next.havings).toBeUndefined();
  });
});

describe("TileBuilder filters, breakdowns and controls", () => {
  it("sets and clears the filter for all calculations", () => {
    const onChange = renderBuilder();
    click("set Filter all calculations…");
    expect(lastSpec(onChange).filters).toEqual({
      condition: {
        key_name: "os_name",
        operator: "in",
        values: [{ text: "ios" }],
      },
    });
    click("clear Filter all calculations…");
    expect(lastSpec(onChange).filters).toBeUndefined();
  });

  it("adds, replaces and removes a breakdown", () => {
    const onChange = renderBuilder({ breakdowns: ["os_name"], orders: [] });
    const breakdowns = section("Breakdowns");
    const item = screen.getByLabelText("Remove os_name").closest("li")!;
    expect(within(item).queryByText("pick duration")).toBeNull();
    expect(within(breakdowns).getAllByText("pick country")).toHaveLength(2);

    fireEvent.click(within(breakdowns).getAllByText("pick country")[1]);
    expect(lastSpec(onChange).breakdowns).toEqual(["os_name", "country"]);

    fireEvent.click(within(item).getByText("pick country"));
    expect(lastSpec(onChange).breakdowns).toEqual(["country"]);

    fireEvent.click(screen.getByLabelText("Remove os_name"));
    expect(lastSpec(onChange).breakdowns).toBeUndefined();
  });

  it("does not offer a breakdown again once it is listed", () => {
    renderBuilder({ breakdowns: ["os_name", "country"], orders: [] });
    const item = screen.getByLabelText("Remove os_name").closest("li")!;
    expect(within(item).queryByText("pick country")).toBeNull();
    expect(within(section("Breakdowns")).getAllByText(/^pick /)).toHaveLength(
      2,
    );
  });

  it("adds, replaces and removes a control", () => {
    const onChange = renderBuilder({
      controls: ["os_name"],
      breakdowns: [],
      orders: [],
    });
    const controls = section("Controls");
    const item = screen.getByLabelText("Remove os_name").closest("li")!;
    expect(within(controls).queryByText("pick country")).toBeNull();
    expect(within(controls).getAllByText("pick region")).toHaveLength(2);

    fireEvent.click(within(controls).getAllByText("pick region")[1]);
    expect(lastSpec(onChange).controls).toEqual(["os_name", "region"]);

    fireEvent.click(within(item).getByText("pick region"));
    expect(lastSpec(onChange).controls).toEqual(["region"]);

    fireEvent.click(screen.getByLabelText("Remove os_name"));
    expect(lastSpec(onChange).controls).toBeUndefined();
  });

  it("marks fields unsupported by the calculations' collections", () => {
    renderBuilder({ breakdowns: ["gone", "duration", "os_name"], orders: [] });
    expect(
      screen.getAllByText(
        /fields marked in red are not in every collection.*Remove or replace/,
      ),
    ).toHaveLength(1);
    const invalid = (name: string) =>
      within(
        screen.getByLabelText(`Remove ${name}`).closest("li")!,
      ).getAllByRole("button")[0];
    expect(invalid("gone")).toHaveAttribute("aria-invalid", "true");
    expect(invalid("duration")).toHaveAttribute("aria-invalid", "true");
    expect(invalid("os_name")).toHaveAttribute("aria-invalid", "false");
  });
});

describe("TileBuilder order and having", () => {
  it("adds an order by the first name, descending, and a having on the first value with operator gt and value 0", () => {
    const onChange = renderBuilder({ orders: [] });
    fireEvent.click(button("Add order"));
    expect(lastSpec(onChange).orders).toEqual([
      { by: "p95_duration", direction: "desc" },
    ]);
    fireEvent.click(button("Add having"));
    expect(lastSpec(onChange).havings).toEqual([
      { by: "p95_duration", operator: "gt", value: 0 },
    ]);
  });

  it("changes and removes an order", () => {
    const onChange = renderBuilder();
    click("Order by: p95_duration");
    expect(lastSpec(onChange).orders).toEqual([
      { by: "p95_duration", direction: "asc" },
    ]);
    click("Direction: desc");
    expect(lastSpec(onChange).orders).toEqual([
      { by: "os_name", direction: "desc" },
    ]);
    fireEvent.click(button("Remove order"));
    expect(lastSpec(onChange).orders).toBeUndefined();
  });

  it("reports an unknown name in an order and an unknown value in a having", () => {
    renderBuilder({
      orders: [{ by: "gone", direction: "asc" }],
      havings: [{ by: "os_name", operator: "gt", value: 1 }],
    });
    expect(
      screen.getByText(
        "gone isn’t a calculation, formula, or breakdown. Choose another",
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        "os_name isn’t a calculation or formula. Choose another",
      ),
    ).toBeInTheDocument();
  });

  it("changes and removes a having, and does not send an empty having value but marks it", () => {
    const having = { by: "p95_duration", operator: "gt", value: 3 };
    const onChange = renderBuilder({ havings: [having] });
    expect(screen.getByText("Operator: gt")).toHaveAttribute(
      "data-selected",
      "true",
    );
    click("Operator: lte");
    expect(lastSpec(onChange).havings).toEqual([
      { ...having, operator: "lte" },
    ]);
    type("Having value", "-2.5");
    expect(lastSpec(onChange).havings).toEqual([{ ...having, value: -2.5 }]);

    onChange.mockClear();
    type("Having value", "");
    expect(onChange).not.toHaveBeenCalled();
    expect(screen.getByLabelText("Having value")).toHaveAttribute(
      "aria-invalid",
      "true",
    );

    fireEvent.click(button("Remove having"));
    expect(lastSpec(onChange).havings).toBeUndefined();
  });
});
