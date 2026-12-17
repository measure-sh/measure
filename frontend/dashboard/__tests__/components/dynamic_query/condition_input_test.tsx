import { describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import { act, fireEvent, render, screen } from "@testing-library/react";
import type { ComponentProps } from "react";

const mockUseFilterKeysQuery = jest.fn();
const mockUseTileFieldsQuery = jest.fn();

jest.mock("@/app/components/toast", () => ({
  __esModule: true,
  toastNegative: jest.fn(),
}));

jest.mock("@/app/query/hooks", () => ({
  __esModule: true,
  useFilterKeysQuery: (
    appId: string | undefined,
    entity: string,
    keyNames: string[],
  ) => mockUseFilterKeysQuery(appId, entity, keyNames),
  useTileFieldsQuery: (
    appId: string,
    collections: string[] | null,
    keyNames: string[],
  ) => mockUseTileFieldsQuery(appId, collections, keyNames),
}));

jest.mock("@/app/components/skeleton", () => ({
  __esModule: true,
  Skeleton: () => <div data-testid="skeleton" />,
}));

jest.mock("@/app/components/dynamic_query/key_picker", () => ({
  __esModule: true,
  default: ({
    keys,
    source,
    selected,
    onSelect,
    onOpenChange,
    trigger,
  }: any) => (
    <div data-testid="key-picker" data-source={JSON.stringify(source)}>
      {trigger}
      <button data-testid="open-keys" onClick={() => onOpenChange(true)}>
        open
      </button>
      {keys.map((key: any) => (
        <button
          key={key.name}
          data-testid={`pick-key-${key.name}${selected ? "-in-row" : ""}`}
          onClick={() => onSelect(key)}
        >
          pick {key.label}
        </button>
      ))}
    </div>
  ),
  OperatorPicker: ({ trigger }: any) => <div>{trigger}</div>,
}));

jest.mock("@/app/components/dynamic_query/value_picker", () => ({
  __esModule: true,
  default: ({ source, onChange, trigger }: any) => (
    <div data-testid="value-picker" data-source={JSON.stringify(source)}>
      {trigger}
      <button
        data-testid="pick-value"
        onClick={() => onChange([{ text: "dsym" }], true)}
      >
        choose dsym
      </button>
    </div>
  ),
}));

import type { FilterKey } from "@/app/api/filter_types";
import { toDateSelection } from "@/app/components/date_range_select";
import ConditionInput, {
  type ConditionScope,
} from "@/app/components/dynamic_query/condition_input";

const key = (name: string, label: string, operators = ["in", "not_in"]) =>
  ({
    name,
    label,
    key_group: "Build",
    description: label,
    value_type: "string",
    value_suggestion_mode: "full_list",
    operators,
  }) as unknown as FilterKey;

const mappingType = key("mapping_type", "File type");
const patch = key("patch_id", "Patch", ["is_set", "is_not_set"]);
const keys = [mappingType, patch];

const scope: ConditionScope = {
  appId: "app-1",
  date: null,
  rootSpanName: null,
  discarded: false,
};

type Props = Partial<ComponentProps<typeof ConditionInput>>;

async function renderInput(initial: Props = {}) {
  let props: Props = initial;
  let result!: ReturnType<typeof render>;
  const onChange = jest.fn((filterExpr: string | null) => {
    props = { ...props, filterExpr };
    result.rerender(input());
  });
  const input = () => (
    <ConditionInput
      source={{ entity: "builds" }}
      scope={scope}
      filterExpr={null}
      keys={keys}
      keyGroups={["Build"]}
      customKeysTruncated={false}
      keysUnavailable={false}
      onChange={onChange}
      {...props}
    />
  );
  await act(async () => {
    result = render(input());
  });
  const setProps = async (next: Props) => {
    props = { ...props, ...next };
    await act(async () => {
      result.rerender(input());
    });
  };
  return { onChange, setProps };
}

const click = async (element: HTMLElement) => {
  await act(async () => {
    fireEvent.click(element);
  });
};

describe("ConditionInput", () => {
  beforeEach(() => {
    mockUseFilterKeysQuery.mockReset();
    mockUseFilterKeysQuery.mockReturnValue({ data: undefined });
    mockUseTileFieldsQuery.mockReset();
    mockUseTileFieldsQuery.mockReturnValue({ data: undefined });
  });

  it("draws a skeleton while the keys load", async () => {
    await renderInput({ keys: null });

    expect(screen.getByTestId("skeleton")).toBeInTheDocument();
    expect(screen.queryByTestId("filter-bar")).not.toBeInTheDocument();
  });

  it.each([
    ["the default", undefined, "Filter…"],
    ["the one it was given", "Filter fields…", "Filter fields…"],
  ])("shows %s placeholder while empty", async (_case, placeholder, shown) => {
    await renderInput({ placeholder });

    expect(screen.getByTestId("filter-input")).toHaveTextContent(shown);
  });

  it("shows the placeholder as plain text and refuses input when the keys are unavailable", async () => {
    await renderInput({ keysUnavailable: true });

    expect(screen.getByTestId("filter-bar")).toHaveAttribute(
      "aria-disabled",
      "true",
    );
    expect(screen.getByText("Filter…")).toBeInTheDocument();
    expect(screen.queryByTestId("filter-input")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Edit as text")).not.toBeInTheDocument();
  });

  it("adds, switches and removes conditions, reporting the filter text each time", async () => {
    const { onChange } = await renderInput();

    await click(screen.getAllByTestId("pick-key-mapping_type")[0]);
    await click(screen.getByTestId("pick-value"));
    expect(onChange).toHaveBeenLastCalledWith("mapping_type:in:dsym");

    await click(screen.getAllByTestId("pick-key-patch_id")[0]);
    expect(onChange).toHaveBeenLastCalledWith(
      "mapping_type:in:dsym AND patch_id:is_set",
    );

    await click(screen.getByTestId("filter-logical-operator"));
    expect(onChange).toHaveBeenLastCalledWith(
      "mapping_type:in:dsym OR patch_id:is_set",
    );

    await click(screen.getAllByLabelText("Remove condition")[0]);
    expect(onChange).toHaveBeenLastCalledWith("patch_id:is_set");

    await click(screen.getByLabelText("Clear filter"));
    expect(onChange).toHaveBeenLastCalledWith(null);
  });

  it("hands the field source to its pickers", async () => {
    await renderInput({
      source: { collections: ["sessions"] },
      filterExpr: "mapping_type:in:dsym",
    });

    for (const picker of [
      ...screen.getAllByTestId("key-picker"),
      ...screen.getAllByTestId("value-picker"),
    ]) {
      expect(picker).toHaveAttribute(
        "data-source",
        JSON.stringify({ collections: ["sessions"] }),
      );
    }
  });

  describe("custom keys typed as text", () => {
    async function type(text: string) {
      await click(screen.getByLabelText("Edit as text"));
      await act(async () => {
        fireEvent.change(screen.getByTestId("filter-text"), {
          target: { value: text },
        });
      });
    }

    it.each([
      [
        "the entity's filter keys for an entity source",
        { entity: "builds" },
        ["app-1", "builds", ["custom.plan"]],
        ["app-1", null, ["custom.plan"]],
      ],
      [
        "the collections' fields for a collections source",
        { collections: ["sessions", "builds"] },
        [undefined, "", ["custom.plan"]],
        ["app-1", ["sessions", "builds"], ["custom.plan"]],
      ],
    ])("loads them from %s", async (_case, source, filterKeys, tileFields) => {
      await renderInput({ source });

      await type("custom.plan:in:pro");

      expect(mockUseFilterKeysQuery).toHaveBeenLastCalledWith(...filterKeys);
      expect(mockUseTileFieldsQuery).toHaveBeenLastCalledWith(...tileFields);
    });

    it("uses the keys the query returns to accept the text", async () => {
      const plan = key("custom.plan", "plan");
      mockUseTileFieldsQuery.mockImplementation((_app, collections) => ({
        data: collections === null ? undefined : { keys: [...keys, plan] },
      }));
      const { onChange } = await renderInput({
        source: { collections: ["sessions"] },
      });

      await type("custom.plan:in:pro");
      await act(async () => {
        fireEvent.keyDown(screen.getByTestId("filter-text"), { key: "Enter" });
      });

      expect(screen.queryByTestId("filter-issue")).toBeNull();
      expect(onChange).toHaveBeenLastCalledWith("custom.plan:in:pro");
    });
  });

  describe("a condition being built", () => {
    const opensValues = async () => {
      const rendered = await renderInput({ filterExpr: "patch_id:is_set" });
      await click(screen.getAllByTestId("pick-key-mapping_type")[0]);
      return rendered;
    };

    it("stays pending when the date is absent on both sides", async () => {
      const { setProps } = await opensValues();

      await setProps({ scope: { ...scope } });

      expect(screen.getAllByTestId("value-picker")).toHaveLength(1);
    });

    it("is dropped when a date arrives", async () => {
      const { setProps } = await opensValues();

      await setProps({
        scope: {
          ...scope,
          date: toDateSelection({
            dateRange: "Last 6 Hours",
            startDate: null,
            endDate: null,
          }),
        },
      });

      expect(screen.queryByTestId("value-picker")).not.toBeInTheDocument();
    });
  });

  it("shows the issue the server sent for the filter it is showing", async () => {
    await renderInput({
      filterExpr: "mapping_type:in:dsym",
      filterExprIssues: [{ message: "File type is not allowed here" } as any],
    });

    expect(screen.getByTestId("filter-issue")).toHaveTextContent(
      "File type is not allowed here",
    );
  });
});
