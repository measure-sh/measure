import { describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import { fireEvent, render, screen } from "@testing-library/react";
import type { ReactElement } from "react";
import { createPortal } from "react-dom";

jest.mock("@/app/components/popover", () => {
  const PopoverOpen = { current: false };
  // Radix reports a press outside the popover to this handler; the tests call
  // it with a press they build themselves.
  const pointerDownOutside = { current: (_event: any) => {} };
  return {
    __esModule: true,
    pointerDownOutside,
    Popover: ({ children, open }: any) => {
      PopoverOpen.current = open;
      return <div data-testid="popover">{children}</div>;
    },
    PopoverTrigger: ({ children }: any) => (
      <div data-testid="popover-trigger">{children}</div>
    ),
    PopoverContent: ({
      children,
      onCloseAutoFocus,
      onPointerDownOutside,
    }: any) => {
      pointerDownOutside.current = onPointerDownOutside;
      return PopoverOpen.current ? (
        <div data-testid="popover-content">
          {children}
          {/* Stands in for Radix finishing a close: it offers the close to the
              handler and, unless the handler takes it, focuses the trigger. */}
          <button
            data-testid="close-popover"
            onClick={(e) => {
              let taken = false;
              onCloseAutoFocus?.({
                preventDefault: () => {
                  taken = true;
                },
                currentTarget: e.currentTarget.parentElement,
              } as any);
              if (!taken) {
                document
                  .querySelector<HTMLElement>(
                    "[data-testid='popover-trigger'] button",
                  )
                  ?.focus();
              }
            }}
          >
            close
          </button>
        </div>
      ) : null;
    },
  };
});

jest.mock("@/app/components/input", () => ({
  __esModule: true,
  Input: (props: any) => <input {...props} />,
}));

// The real input waits for a pause in typing before it reports a change.
jest.mock("@/app/components/debounce_text_input", () => ({
  __esModule: true,
  default: ({ onChange, initialValue, ...props }: any) => (
    <input
      data-testid="value-search"
      defaultValue={initialValue}
      onChange={(e: any) => onChange(e.target.value)}
      {...props}
    />
  ),
}));

jest.mock("@/app/components/skeleton", () => ({
  __esModule: true,
  Skeleton: (props: any) => <div data-testid="skeleton" {...props} />,
}));

const mockUseFilterValuesQuery = jest.fn();
const mockUseTileFieldValuesQuery = jest.fn();
jest.mock("@/app/query/hooks", () => ({
  __esModule: true,
  useFilterValuesQuery: (
    appId: string,
    entity: string,
    keyName: string,
    search: string,
  ) => mockUseFilterValuesQuery(appId, entity, keyName, search),
  useTileFieldValuesQuery: (
    appId: string,
    collections: string[] | null,
    field: string,
    search: string,
  ) => mockUseTileFieldValuesQuery(appId, collections, field, search),
}));

import ValuePicker from "@/app/components/dynamic_query/value_picker";

function valuesLoaded(
  values: { text: string; label?: string }[],
  truncated = false,
) {
  mockUseFilterValuesQuery.mockReturnValue({
    data: { values, truncated },
    isPending: false,
    isError: false,
    isSuccess: true,
  } as any);
}

function renderPicker(
  props: any = {},
  wrap = (picker: ReactElement) => picker,
) {
  const onChange = jest.fn();
  const onOpenChange = jest.fn();
  render(
    wrap(
      <ValuePicker
        appId="app-1"
        source={{ entity: "builds" }}
        keyName="version"
        valueType="string"
        valueSuggestionMode="full_list"
        takesTypedText={false}
        takesOneValue={false}
        selected={[]}
        onChange={onChange}
        onOpenChange={onOpenChange}
        open
        trigger={<button>open</button>}
        {...props}
      />,
    ),
  );
  return { onChange, onOpenChange };
}

const popover = jest.requireMock("@/app/components/popover") as {
  pointerDownOutside: { current: (event: unknown) => void };
};

// Hands the picker a press it did not receive itself, the way Radix does, and
// reports whether the picker asked to stay open.
function pressOutside(
  target: Node,
  press: { button?: number; ctrlKey?: boolean } = {},
) {
  const preventDefault = jest.fn();
  popover.pointerDownOutside.current({
    detail: { originalEvent: { target, button: 0, ...press } },
    preventDefault,
  });
  return preventDefault;
}

describe("ValuePicker", () => {
  beforeEach(() => {
    valuesLoaded([{ text: "1.0.0" }, { text: "1.0.1" }]);
  });

  it("stays open when the left button goes down inside the chip it was given", () => {
    const chip = document.createElement("div");
    chip.appendChild(document.createElement("button"));
    renderPicker({ stayOpenWithin: { current: chip } });

    expect(pressOutside(chip.firstChild!)).toHaveBeenCalled();
    expect(pressOutside(document.body)).not.toHaveBeenCalled();
    expect(
      pressOutside(chip.firstChild!, { button: 2 }),
    ).not.toHaveBeenCalled();
    expect(
      pressOutside(chip.firstChild!, { ctrlKey: true }),
    ).not.toHaveBeenCalled();
  });

  it("leaves focus with whatever took it while the picker was closing", () => {
    renderPicker();
    const elsewhere = document.createElement("input");
    document.body.appendChild(elsewhere);
    elsewhere.focus();

    fireEvent.click(screen.getByTestId("close-popover"));

    expect(elsewhere).toHaveFocus();
    elsewhere.remove();
  });

  it("shows nothing until it is opened", () => {
    renderPicker({ open: false });

    expect(screen.queryByTestId("popover-content")).not.toBeInTheDocument();
  });

  it("lists the values the app has reported", () => {
    renderPicker();

    expect(screen.getByTestId("filter-value-1.0.0")).toBeInTheDocument();
    expect(screen.getByTestId("filter-value-1.0.1")).toBeInTheDocument();
  });

  it("shows a value's label rather than its text when it has one", () => {
    valuesLoaded([{ text: "dsym", label: "dSYM" }]);
    renderPicker();

    expect(screen.getByTestId("filter-value-dsym")).toHaveTextContent("dSYM");
  });

  it("asks the server for what is being typed", () => {
    renderPicker();

    fireEvent.change(screen.getByTestId("value-search"), {
      target: { value: "1.0.1" },
    });

    expect(mockUseFilterValuesQuery).toHaveBeenLastCalledWith(
      "app-1",
      "builds",
      "version",
      "1.0.1",
    );
  });

  it("adds a value to the ones already picked", () => {
    const { onChange } = renderPicker({ selected: [{ text: "1.0.0" }] });

    fireEvent.click(screen.getByTestId("filter-value-1.0.1"));

    expect(onChange).toHaveBeenCalledWith(
      [{ text: "1.0.0" }, { text: "1.0.1" }],
      false,
    );
  });

  it("takes a picked value back off the list", () => {
    const { onChange } = renderPicker({
      selected: [{ text: "1.0.0" }, { text: "1.0.1" }],
    });

    fireEvent.click(screen.getByTestId("filter-value-1.0.0"));

    expect(onChange).toHaveBeenCalledWith([{ text: "1.0.1" }], false);
  });

  it("marks the values that are picked", () => {
    renderPicker({ selected: [{ text: "1.0.0" }] });

    expect(screen.getByTestId("filter-value-1.0.0")).toHaveAttribute(
      "aria-checked",
      "true",
    );
    expect(screen.getByTestId("filter-value-1.0.1")).toHaveAttribute(
      "aria-checked",
      "false",
    );
  });

  it("replaces the selection and reports it done for a one-value operator", () => {
    const { onChange, onOpenChange } = renderPicker({
      takesOneValue: true,
      selected: [{ text: "1.0.0" }],
    });

    fireEvent.click(screen.getByTestId("filter-value-1.0.1"));

    expect(onChange).toHaveBeenCalledWith([{ text: "1.0.1" }], true);
    expect(onOpenChange).not.toHaveBeenCalled();
  });

  it("offers what was typed when the list is only a sample", () => {
    renderPicker({ valueSuggestionMode: "sample" });

    fireEvent.change(screen.getByTestId("value-search"), {
      target: { value: "9.9.9" },
    });

    expect(screen.getByTestId("filter-value-9.9.9")).toBeInTheDocument();
  });

  it("shows a chosen value the list does not hold, so it can be taken off", () => {
    const { onChange } = renderPicker({
      valueSuggestionMode: "sample",
      selected: [{ text: "1.0.0" }, { text: "9.9.9" }],
    });

    expect(screen.getByTestId("filter-value-9.9.9")).toHaveAttribute(
      "aria-checked",
      "true",
    );

    fireEvent.click(screen.getByTestId("filter-value-9.9.9"));

    expect(onChange).toHaveBeenCalledWith([{ text: "1.0.0" }], false);
  });

  it("shows a chosen value the sample left out, whatever its source", () => {
    valuesLoaded([{ text: "1.0.0" }], true);
    renderPicker({
      valueSuggestionMode: "full_list",
      selected: [{ text: "left-out" }],
    });

    expect(screen.getByTestId("filter-value-left-out")).toBeInTheDocument();
  });

  it("does not show a chosen value twice when the list holds it", () => {
    renderPicker({
      valueSuggestionMode: "sample",
      selected: [{ text: "1.0.0" }],
    });

    expect(screen.getAllByTestId("filter-value-1.0.0")).toHaveLength(1);
  });

  it("leaves a chosen value out while something is being searched for", () => {
    renderPicker({
      valueSuggestionMode: "sample",
      selected: [{ text: "9.9.9" }],
    });

    fireEvent.change(screen.getByTestId("value-search"), {
      target: { value: "1.0" },
    });

    expect(screen.queryByTestId("filter-value-9.9.9")).not.toBeInTheDocument();
  });

  it("does not offer what was typed twice when the list already has it", () => {
    renderPicker({ valueSuggestionMode: "sample" });

    fireEvent.change(screen.getByTestId("value-search"), {
      target: { value: "1.0.0" },
    });

    expect(screen.getAllByTestId("filter-value-1.0.0")).toHaveLength(1);
  });

  it("offers nothing outside a list that is the whole story", () => {
    renderPicker({ valueSuggestionMode: "full_list" });

    fireEvent.change(screen.getByTestId("value-search"), {
      target: { value: "9.9.9" },
    });

    expect(screen.queryByTestId("filter-value-9.9.9")).not.toBeInTheDocument();
  });

  it("says when a search matches nothing", () => {
    valuesLoaded([]);
    renderPicker();

    expect(screen.getByText("No values match")).toBeInTheDocument();
  });

  it("shows placeholders while the values are being fetched", () => {
    mockUseFilterValuesQuery.mockReturnValue({
      data: undefined,
      isPending: true,
      isError: false,
      isSuccess: false,
    } as any);
    renderPicker();

    expect(screen.getAllByTestId("skeleton").length).toBeGreaterThan(0);
  });

  it("says so when the values could not be fetched", () => {
    mockUseFilterValuesQuery.mockReturnValue({
      data: undefined,
      isPending: false,
      isError: true,
      isSuccess: false,
    } as any);
    renderPicker();

    expect(screen.getByText(/Couldn't load values/)).toBeInTheDocument();
  });

  it("says when more values matched than were sent", () => {
    valuesLoaded([{ text: "1.0.0" }, { text: "1.0.1" }], true);
    renderPicker();

    expect(screen.getByText(/Showing the first 2/)).toBeInTheDocument();
  });

  describe("a value that is typed rather than picked", () => {
    it("replaces the list when the operator matches part of a value", () => {
      renderPicker({ takesTypedText: true });

      expect(screen.getByTestId("filter-value-input")).toBeInTheDocument();
      expect(screen.queryByTestId("value-search")).not.toBeInTheDocument();
    });

    it("replaces the list when the key has no values to offer", () => {
      renderPicker({ valueSuggestionMode: "none" });

      expect(screen.getByTestId("filter-value-input")).toBeInTheDocument();
    });

    it("asks the server for nothing when the key offers no values", () => {
      mockUseFilterValuesQuery.mockClear();
      renderPicker({ valueSuggestionMode: "none", valueType: "string" });

      expect(mockUseFilterValuesQuery).not.toHaveBeenCalled();
    });

    it("opens on the value the condition already has", () => {
      renderPicker({ valueSuggestionMode: "none", selected: [{ text: "42" }] });

      expect(screen.getByTestId("filter-value-input")).toHaveValue("42");
    });

    it("takes digits only for a number key", () => {
      renderPicker({ valueSuggestionMode: "none", valueType: "int32" });

      expect(screen.getByTestId("filter-value-input")).toHaveAttribute(
        "type",
        "number",
      );
    });

    it.each([
      ["int32", "-2147483648", "2147483647"],
      ["uint8", "0", "255"],
      ["uint16", "0", "65535"],
      ["uint64", "0", null],
    ])("bounds a %s key to match its column type", (valueType, min, max) => {
      renderPicker({ valueSuggestionMode: "none", valueType });

      const input = screen.getByTestId("filter-value-input");
      expect(input).toHaveAttribute("type", "number");
      expect(input).toHaveAttribute("step", "1");
      expect(input).toHaveAttribute("min", min);
      if (max === null) {
        expect(input).not.toHaveAttribute("max");
      } else {
        expect(input).toHaveAttribute("max", max);
      }
    });

    it("leaves a number key that takes fractions unbounded", () => {
      renderPicker({ valueSuggestionMode: "none", valueType: "float64" });

      const input = screen.getByTestId("filter-value-input");
      expect(input).toHaveAttribute("step", "any");
      expect(input).not.toHaveAttribute("min");
    });

    it("takes free text for a key that is not a number", () => {
      renderPicker({ valueSuggestionMode: "none", valueType: "string" });

      expect(screen.getByTestId("filter-value-input")).toHaveAttribute(
        "type",
        "text",
      );
    });

    it("applies what was typed, trimmed, and reports it done", () => {
      const { onChange, onOpenChange } = renderPicker({
        valueSuggestionMode: "none",
      });

      fireEvent.change(screen.getByTestId("filter-value-input"), {
        target: { value: "  1.0.2  " },
      });
      fireEvent.submit(
        screen.getByTestId("filter-value-input").closest("form")!,
      );

      expect(onChange).toHaveBeenCalledWith([{ text: "1.0.2" }], true);
      expect(onOpenChange).not.toHaveBeenCalled();
    });

    it("prevents the submit from reaching the parent form the picker is rendered in", () => {
      const outerSubmit = jest.fn();
      const { onChange } = renderPicker(
        { valueSuggestionMode: "none" },
        (picker) => (
          <form onSubmit={outerSubmit}>
            {createPortal(picker, document.body)}
          </form>
        ),
      );

      fireEvent.change(screen.getByTestId("filter-value-input"), {
        target: { value: "20" },
      });
      fireEvent.submit(
        screen.getByTestId("filter-value-input").closest("form")!,
      );

      expect(onChange).toHaveBeenCalledWith([{ text: "20" }], true);
      expect(outerSubmit).not.toHaveBeenCalled();
    });

    it("applies nothing when the box is empty", () => {
      const { onChange, onOpenChange } = renderPicker({
        valueSuggestionMode: "none",
      });

      fireEvent.change(screen.getByTestId("filter-value-input"), {
        target: { value: "   " },
      });
      fireEvent.submit(
        screen.getByTestId("filter-value-input").closest("form")!,
      );

      expect(onChange).not.toHaveBeenCalled();
      expect(onOpenChange).not.toHaveBeenCalled();
    });
  });

  describe("a tile field source", () => {
    it("loads field values from the selected collections", () => {
      mockUseFilterValuesQuery.mockClear();
      mockUseTileFieldValuesQuery.mockReturnValue({
        data: { values: [{ text: "pro" }], truncated: false },
        isPending: false,
        isError: false,
        isSuccess: true,
      });
      renderPicker({
        source: { collections: ["sessions", "builds"] },
        keyName: "custom.plan",
      });

      fireEvent.change(screen.getByTestId("value-search"), {
        target: { value: "pr" },
      });

      expect(screen.getByTestId("filter-value-pro")).toBeInTheDocument();
      expect(mockUseTileFieldValuesQuery).toHaveBeenLastCalledWith(
        "app-1",
        ["sessions", "builds"],
        "custom.plan",
        "pr",
      );
      expect(mockUseFilterValuesQuery).toHaveBeenLastCalledWith(
        "app-1",
        "",
        null,
        "pr",
      );
    });
  });

  describe("a user-defined key", () => {
    it("lists the fetched values for a bool key and replaces on pick", () => {
      valuesLoaded([{ text: "true" }, { text: "false" }]);
      const { onChange, onOpenChange } = renderPicker({
        keyName: "custom.is_premium",
        valueType: "bool",
        valueSuggestionMode: "full_list",
        takesOneValue: true,
      });

      expect(mockUseFilterValuesQuery).toHaveBeenLastCalledWith(
        "app-1",
        "builds",
        "custom.is_premium",
        "",
      );
      expect(screen.getByTestId("filter-value-true")).toBeInTheDocument();
      expect(screen.getByTestId("filter-value-false")).toBeInTheDocument();

      fireEvent.click(screen.getByTestId("filter-value-true"));

      expect(onChange).toHaveBeenCalledWith([{ text: "true" }], true);
      expect(onOpenChange).not.toHaveBeenCalled();
    });

    it("asks for a string key's suggestions under its full dotted name", () => {
      valuesLoaded([{ text: "pro" }]);
      renderPicker({
        keyName: "custom.plan",
        valueSuggestionMode: "sample",
      });

      fireEvent.change(screen.getByTestId("value-search"), {
        target: { value: "fr" },
      });

      expect(mockUseFilterValuesQuery).toHaveBeenLastCalledWith(
        "app-1",
        "builds",
        "custom.plan",
        "fr",
      );
    });

    it("takes a typed whole number, unbounded, for an int64 key", () => {
      renderPicker({
        keyName: "custom.launch_count",
        valueType: "int64",
        valueSuggestionMode: "none",
      });

      const input = screen.getByTestId("filter-value-input");
      expect(input).toHaveAttribute("type", "number");
      expect(input).toHaveAttribute("step", "1");
      expect(input).not.toHaveAttribute("min");
      expect(input).not.toHaveAttribute("max");
    });
  });
});
