import { beforeEach, describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import { fireEvent, render, screen } from "@testing-library/react";

import type { TileField, TileSpec } from "@/app/api/api_calls";
import type { ExprTreeCondition } from "@/app/api/filter_types";
import TileControls, {
  controlsFilterExpr,
  withPicked,
} from "@/app/components/dashboard/tile_controls";

function field(name: string, flags: Partial<TileField> = {}): TileField {
  return {
    name,
    label: `${name} label`,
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

let mockFields: { isSuccess: boolean; data?: { keys: TileField[] } };
const mockUseTileFieldsQuery = jest.fn();

jest.mock("@/app/query/hooks", () => ({
  __esModule: true,
  useTileFieldsQuery: (...args: unknown[]) => mockUseTileFieldsQuery(...args),
}));

// Offers buttons that call onChange the way the real picker does.
jest.mock("@/app/components/dynamic_query/value_picker", () => ({
  __esModule: true,
  default: ({
    keyName,
    takesOneValue,
    takesTypedText,
    selected,
    onChange,
    open,
    onOpenChange,
    trigger,
  }: any) => (
    <div data-testid={`picker-${keyName}`}>
      {trigger}
      <span>{`${keyName} open=${open} one=${takesOneValue} typed=${takesTypedText}`}</span>
      <button onClick={() => onOpenChange(true)}>{`open ${keyName}`}</button>
      <button
        onClick={() => onChange([...selected, { text: "ios" }], false)}
      >{`add ios to ${keyName}`}</button>
      <button
        onClick={() => onChange([...selected, { text: "android" }], false)}
      >{`add android to ${keyName}`}</button>
      <button
        onClick={() => onChange([{ text: "true" }], true)}
      >{`set true on ${keyName}`}</button>
      <button onClick={() => onChange([], false)}>{`clear ${keyName}`}</button>
    </div>
  ),
}));

const spec: TileSpec = {
  chart_type: "line_time",
  calculations: [
    { name: "a", collection: "events", op: "count" },
    { name: "b", collection: "http", op: "count" },
  ],
  controls: ["os_name", "is_foreground", "duration", "missing"],
};

const fields = [
  field("os_name", { label: "OS" }),
  field("is_foreground", { label: "Foreground", value_type: "bool" }),
  field("duration", { control: false }),
];

const condition = (
  key_name: string,
  texts: string[],
  operator: ExprTreeCondition["operator"] = "in",
): ExprTreeCondition => ({
  key_name,
  operator,
  values: texts.map((text) => ({ text })),
});

function renderControls(values = {}, controlSpec: TileSpec | null = spec) {
  const onChange = jest.fn();
  render(
    <TileControls
      appId="app"
      spec={controlSpec}
      values={values}
      onChange={onChange}
    />,
  );
  return onChange;
}

beforeEach(() => {
  mockFields = { isSuccess: true, data: { keys: fields } };
  mockUseTileFieldsQuery.mockImplementation(() => mockFields);
});

describe("TileControls", () => {
  it("asks for the fields of the spec's collections and controls, and shows a picker for each control that the fields mark as a control", () => {
    renderControls();
    expect(mockUseTileFieldsQuery).toHaveBeenCalledWith(
      "app",
      ["events", "http"],
      spec.controls,
    );
    expect(screen.queryByTestId("picker-duration")).toBeNull();
    expect(screen.queryByTestId("picker-missing")).toBeNull();
    // A bool field takes one value and other fields take several.
    expect(
      screen.getByText("os_name open=false one=false typed=false"),
    ).toBeInTheDocument();
    expect(
      screen.getByText("is_foreground open=false one=true typed=false"),
    ).toBeInTheDocument();
  });

  it.each([
    ["the spec is null", null],
    ["the spec has no controls", { ...spec, controls: undefined }],
  ])("shows nothing and skips the fields query when %s", (_, controlSpec) => {
    const { container } = render(
      <TileControls
        appId="app"
        spec={controlSpec as TileSpec | null}
        values={{}}
        onChange={jest.fn()}
      />,
    );
    expect(container).toBeEmptyDOMElement();
    expect(mockUseTileFieldsQuery.mock.calls[0][1]).toBeNull();
  });

  it("shows nothing until the fields load", () => {
    mockFields = { isSuccess: false };
    renderControls();
    expect(screen.queryByTestId("picker-os_name")).toBeNull();
  });

  it("labels each picker with All or the picked values", () => {
    renderControls({ os_name: condition("os_name", ["ios", "android"]) });
    expect(screen.getByText("OS: ios, android")).toBeInTheDocument();
    expect(screen.getByText("Foreground: All")).toBeInTheDocument();
  });

  it("reports picked values as an in condition, and null when the selection is emptied", () => {
    const onChange = renderControls({
      os_name: condition("os_name", ["ios"]),
    });
    fireEvent.click(screen.getByText("add android to os_name"));
    expect(onChange).toHaveBeenLastCalledWith(
      "os_name",
      condition("os_name", ["ios", "android"]),
    );
    fireEvent.click(screen.getByText("clear os_name"));
    expect(onChange).toHaveBeenLastCalledWith("os_name", null);
  });

  it("reports an eq condition for a bool field", () => {
    const onChange = renderControls();
    fireEvent.click(screen.getByText("set true on is_foreground"));
    expect(onChange).toHaveBeenCalledWith(
      "is_foreground",
      condition("is_foreground", ["true"], "eq"),
    );
  });

  it("clears a bool field when its picked value is selected again", () => {
    const onChange = renderControls({
      is_foreground: condition("is_foreground", ["true"], "eq"),
    });
    fireEvent.click(screen.getByText("set true on is_foreground"));
    expect(onChange).toHaveBeenCalledWith("is_foreground", null);
  });

  it("closes the picker only when the pick is final", () => {
    renderControls();
    fireEvent.click(screen.getByText("open is_foreground"));
    expect(screen.getByText(/is_foreground open=true/)).toBeInTheDocument();
    fireEvent.click(screen.getByText("set true on is_foreground"));
    expect(screen.getByText(/is_foreground open=false/)).toBeInTheDocument();

    fireEvent.click(screen.getByText("open os_name"));
    fireEvent.click(screen.getByText("add ios to os_name"));
    expect(screen.getByText(/os_name open=true/)).toBeInTheDocument();
  });
});

describe("withPicked", () => {
  const values = { os_name: condition("os_name", ["ios"]) };

  it("adds or replaces the condition for a field without changing the input", () => {
    const replacement = condition("os_name", ["android"]);
    const added = condition("country", ["IN"]);
    expect(withPicked(values, "os_name", replacement)).toEqual({
      os_name: replacement,
    });
    expect(withPicked(values, "country", added)).toEqual({
      ...values,
      country: added,
    });
    expect(values).toEqual({ os_name: condition("os_name", ["ios"]) });
  });

  it("removes the field when the condition is null", () => {
    expect(withPicked(values, "os_name", null)).toEqual({});
    expect(values).toHaveProperty("os_name");
  });
});

describe("controlsFilterExpr", () => {
  it("returns null when no value is picked", () => {
    expect(controlsFilterExpr({})).toBeNull();
  });

  it("joins the picked conditions with AND", () => {
    expect(
      controlsFilterExpr({
        os_name: condition("os_name", ["ios"]),
        is_foreground: condition("is_foreground", ["true"], "eq"),
      }),
    ).toBe("os_name:in:ios AND is_foreground:eq:true");
  });
});
