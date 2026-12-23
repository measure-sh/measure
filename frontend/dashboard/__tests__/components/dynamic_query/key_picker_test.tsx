import { afterEach, beforeEach, describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import { act, fireEvent, render, screen } from "@testing-library/react";
import React from "react";

// The real popover renders its content only while open, so this stub does the
// same.
jest.mock("@/app/components/popover", () => {
  const PopoverOpen = { current: false };
  // The tests pass this handler a press they build themselves, as the popover
  // would when a press happens outside it.
  const openChange = { current: (_open: boolean, _details: any) => {} };
  return {
    __esModule: true,
    openChange,
    Popover: ({ children, open, onOpenChange }: any) => {
      PopoverOpen.current = open;
      openChange.current = onOpenChange;
      return <div data-testid="popover">{children}</div>;
    },
    PopoverTrigger: ({ render }: any) => (
      <div data-testid="popover-trigger">{render}</div>
    ),
    PopoverClose: () => null,
    PopoverContent: ({ children, finalFocus, ref }: any) =>
      PopoverOpen.current ? (
        <div data-testid="popover-content" ref={ref}>
          {children}
          {/* The popover asks finalFocus where to put focus as it closes. */}
          <button
            data-testid="close-popover"
            onClick={() => {
              const target = finalFocus?.();
              if (target instanceof HTMLElement) {
                target.focus();
              }
            }}
          >
            close
          </button>
        </div>
      ) : null,
  };
});

jest.mock("@/app/components/input", () => ({
  __esModule: true,
  Input: (props: any) => <input {...props} />,
}));

jest.mock("@/app/components/tab_select", () => ({
  __esModule: true,
  default: ({ items, selected, onChangeSelected }: any) => (
    <div data-testid="tabs" data-selected={selected}>
      {items.map((item: string) => (
        <button
          key={item}
          data-testid={`tab-${item}`}
          onClick={() => onChangeSelected(item)}
        >
          {item}
        </button>
      ))}
    </div>
  ),
}));

jest.mock("@/app/components/button", () => ({
  __esModule: true,
  Button: ({ children, onClick, ...props }: any) => (
    <button onClick={onClick} {...props}>
      {children}
    </button>
  ),
}));

jest.mock("@/app/components/skeleton", () => ({
  __esModule: true,
  Skeleton: (props: any) => <div data-testid="skeleton" {...props} />,
}));

const mockUseFilterKeysQuery = jest.fn();
const mockUseTileFieldsQuery = jest.fn();
jest.mock("@/app/query/hooks", () => ({
  __esModule: true,
  useFilterKeysQuery: (
    appId: string | undefined,
    entity: string,
    keyNames: string[],
    search: string,
  ) => mockUseFilterKeysQuery(appId, entity, keyNames, search),
  useTileFieldsQuery: (
    appId: string,
    collections: string[] | null,
    keyNames: string[],
    search: string,
  ) => mockUseTileFieldsQuery(appId, collections, keyNames, search),
}));

import type { FilterKey } from "@/app/api/filter_types";
import KeyPicker, {
  OperatorPicker,
} from "@/app/components/dynamic_query/key_picker";
import { operatorLabels as filterBarOperatorLabels } from "@/app/components/dynamic_query/operators";

const key = (
  name: string,
  label: string,
  keyGroup: string,
  description: string,
) =>
  ({
    name,
    label,
    key_group: keyGroup,
    description,
    value_type: "string",
    value_suggestion_mode: "full_list",
    operators: ["in", "not_in"],
  }) as unknown as FilterKey;

const keys = [
  key("version", "App version", "Version", "The version the build reports"),
  key("patch_id", "Patch id", "Build", "The id of an Over-The-Air patch"),
  key("mapping_type", "File type", "Build", "The kind of mapping file"),
];

const keyGroups = ["Version", "Build"];

function openPicker(
  props: Partial<React.ComponentProps<typeof KeyPicker>> = {},
) {
  const onSelect = jest.fn();
  const onOpenChange = jest.fn();
  render(
    <KeyPicker
      appId="app-1"
      source={{ entity: "sessions" }}
      keys={keys}
      keyGroups={keyGroups}
      customKeysTruncated={false}
      selected={null}
      open
      onOpenChange={onOpenChange}
      onSelect={onSelect}
      trigger={<button>open</button>}
      {...props}
    />,
  );
  return { onSelect, onOpenChange };
}

function search(text: string) {
  fireEvent.change(screen.getByTestId("filter-key-search"), {
    target: { value: text },
  });
}

const popover = jest.requireMock("@/app/components/popover") as {
  openChange: { current: (open: boolean, details: unknown) => void };
};

// The tests pass the picker an outside press, as the popover would, and check
// whether the picker asks to stay open.
function pressOutside(
  target: Node,
  press: { button?: number; ctrlKey?: boolean } = {},
) {
  const cancel = jest.fn();
  popover.openChange.current(false, {
    reason: "outside-press",
    event: { target, button: 0, ctrlKey: false, ...press },
    cancel,
  });
  return cancel;
}

function chipHoldingASegment() {
  const chip = document.createElement("div");
  chip.appendChild(document.createElement("button"));
  return chip;
}

const customKeysPending = {
  data: undefined,
  isPending: true,
  isPlaceholderData: false,
  isError: false,
  isSuccess: false,
};

describe("KeyPicker", () => {
  beforeEach(() => {
    mockUseFilterKeysQuery.mockReset();
    mockUseFilterKeysQuery.mockReturnValue(customKeysPending);
  });

  it("shows nothing until it is opened", () => {
    render(
      <KeyPicker
        appId="app-1"
        source={{ entity: "sessions" }}
        keys={keys}
        keyGroups={keyGroups}
        customKeysTruncated={false}
        selected={null}
        open={false}
        onOpenChange={jest.fn()}
        onSelect={jest.fn()}
        trigger={<button>open</button>}
      />,
    );

    expect(screen.queryByTestId("popover-content")).not.toBeInTheDocument();
  });

  it("opens on the first group, with each key's description", () => {
    openPicker();

    expect(screen.getByTestId("tabs")).toHaveAttribute(
      "data-selected",
      "Version",
    );
    expect(screen.getByText("App version")).toBeInTheDocument();
    expect(
      screen.getByText("The version the build reports"),
    ).toBeInTheDocument();
    expect(screen.queryByText("Patch id")).not.toBeInTheDocument();
  });

  it("opens on the group of the key already selected", () => {
    openPicker({ selected: keys[1] });

    expect(screen.getByTestId("tabs")).toHaveAttribute(
      "data-selected",
      "Build",
    );
    expect(screen.getByText("Patch id")).toBeInTheDocument();
    expect(screen.queryByText("App version")).not.toBeInTheDocument();
  });

  it("shows the keys of the group that is picked", () => {
    openPicker();

    fireEvent.click(screen.getByTestId("tab-Build"));

    expect(screen.getByText("Patch id")).toBeInTheDocument();
    expect(screen.getByText("File type")).toBeInTheDocument();
    expect(screen.queryByText("App version")).not.toBeInTheDocument();
  });

  it("falls back to the first group when the one picked is gone", () => {
    const { rerender } = render(
      <KeyPicker
        appId="app-1"
        source={{ entity: "sessions" }}
        keys={keys}
        keyGroups={keyGroups}
        customKeysTruncated={false}
        selected={null}
        open
        onOpenChange={jest.fn()}
        onSelect={jest.fn()}
        trigger={<button>open</button>}
      />,
    );
    fireEvent.click(screen.getByTestId("tab-Build"));

    rerender(
      <KeyPicker
        appId="app-1"
        source={{ entity: "sessions" }}
        keys={keys.filter((k) => k.key_group === "Version")}
        keyGroups={["Version"]}
        customKeysTruncated={false}
        selected={null}
        open
        onOpenChange={jest.fn()}
        onSelect={jest.fn()}
        trigger={<button>open</button>}
      />,
    );

    expect(screen.getByText("App version")).toBeInTheDocument();
  });

  it("searches every group, not the one on screen", () => {
    openPicker();

    search("patch");

    expect(screen.getByText("Patch id")).toBeInTheDocument();
    expect(screen.queryByText("App version")).not.toBeInTheDocument();
  });

  it("matches a key's description as well as its label", () => {
    openPicker();

    search("Over-The-Air");

    expect(screen.getByText("Patch id")).toBeInTheDocument();
  });

  it("heads search results by group, and hides the tabs", () => {
    openPicker();

    search("i");

    expect(screen.queryByTestId("tabs")).not.toBeInTheDocument();
    expect(screen.getByText("Build", { selector: "p" })).toBeInTheDocument();
  });

  it("says so when a search matches nothing", () => {
    openPicker();

    search("nothing goes by this");

    expect(screen.getByText("No filters found")).toBeInTheDocument();
  });

  it("offers no tabs for an entity with one group", () => {
    render(
      <KeyPicker
        appId="app-1"
        source={{ entity: "sessions" }}
        keys={keys.filter((k) => k.key_group === "Build")}
        keyGroups={["Build"]}
        customKeysTruncated={false}
        selected={null}
        open
        onOpenChange={jest.fn()}
        onSelect={jest.fn()}
        trigger={<button>open</button>}
      />,
    );

    expect(screen.queryByTestId("tabs")).not.toBeInTheDocument();
    expect(screen.getByText("Patch id")).toBeInTheDocument();
  });

  it("reports the picked key and closes, leaving the close itself unreported", () => {
    const { onSelect, onOpenChange } = openPicker();

    fireEvent.click(screen.getByTestId("filter-key-version"));

    expect(onSelect).toHaveBeenCalledWith(keys[0]);
    expect(onOpenChange).not.toHaveBeenCalledWith(false);
  });

  it("asks for a name to complete a prefixed key", () => {
    const header = {
      ...key("request_header", "Request header", "Version", "A header"),
      name_prefix: "request_header.",
    };
    const { onSelect } = openPicker({ keys: [...keys, header] });

    fireEvent.click(screen.getByTestId("filter-key-request_header"));
    const name = screen.getByLabelText("Request header name");
    const done = screen.getByRole("button", { name: "Done" });
    expect(done).toBeDisabled();
    fireEvent.keyDown(name, { key: "Enter" });
    expect(onSelect).not.toHaveBeenCalled();

    fireEvent.change(name, { target: { value: " X-Region " } });
    expect(done).toBeEnabled();
    fireEvent.keyDown(name, { key: "Enter" });

    expect(onSelect).toHaveBeenCalledWith(
      expect.objectContaining({
        name: "request_header.X-Region",
        label: "Request header: X-Region",
        name_prefix: undefined,
      }),
    );
  });

  it("stays open when the left button goes down inside the chip it was given", () => {
    const chip = chipHoldingASegment();
    openPicker({ stayOpenWithin: { current: chip } });

    expect(pressOutside(chip.firstChild!)).toHaveBeenCalled();
    expect(pressOutside(document.body)).not.toHaveBeenCalled();
    expect(
      pressOutside(chip.firstChild!, { button: 2 }),
    ).not.toHaveBeenCalled();
    expect(
      pressOutside(chip.firstChild!, { ctrlKey: true }),
    ).not.toHaveBeenCalled();
  });

  it("hands focus to the control the caller named as it closes", () => {
    function Harness() {
      const ref = React.useRef<HTMLButtonElement>(null);
      return (
        <>
          <button ref={ref} data-testid="lands-here">
            lands here
          </button>
          <KeyPicker
            appId="app-1"
            source={{ entity: "sessions" }}
            keys={keys}
            keyGroups={keyGroups}
            customKeysTruncated={false}
            selected={null}
            open
            onOpenChange={jest.fn()}
            focusOnClose={ref}
            onSelect={jest.fn()}
            trigger={<button>open</button>}
          />
        </>
      );
    }

    render(<Harness />);
    fireEvent.click(screen.getByTestId("close-popover"));

    expect(screen.getByTestId("lands-here")).toHaveFocus();
  });

  it("does not take focus back from a value input that gained it while the list was closing", () => {
    function Harness() {
      const ref = React.useRef<HTMLButtonElement>(null);
      return (
        <>
          <button ref={ref} data-testid="lands-here">
            lands here
          </button>
          <input data-testid="value-input" />
          <KeyPicker
            appId="app-1"
            source={{ entity: "sessions" }}
            keys={keys}
            keyGroups={keyGroups}
            customKeysTruncated={false}
            selected={null}
            open
            onOpenChange={jest.fn()}
            focusOnClose={ref}
            onSelect={jest.fn()}
            trigger={<button>open</button>}
          />
        </>
      );
    }

    render(<Harness />);
    screen.getByTestId("value-input").focus();
    fireEvent.click(screen.getByTestId("close-popover"));

    expect(screen.getByTestId("value-input")).toHaveFocus();
  });

  it("does not take focus back from a value input after an operator was picked", () => {
    render(
      <>
        <input data-testid="value-input" />
        <OperatorPicker
          operators={["in", "contains"]}
          selected="in"
          operatorLabels={{ in: "is", contains: "contains" }}
          onSelect={jest.fn()}
          open
          onOpenChange={jest.fn()}
          trigger={<button>is</button>}
        />
      </>,
    );
    screen.getByTestId("value-input").focus();
    fireEvent.click(screen.getByTestId("close-popover"));

    expect(screen.getByTestId("value-input")).toHaveFocus();
  });

  describe("a user-defined key", () => {
    const customKey = key(
      "custom.is_premium",
      "is_premium",
      "Custom Attributes",
      "A user-defined attribute",
    );
    const foundKey = key(
      "custom.zone",
      "zone",
      "Custom Attributes",
      "An attribute",
    );
    const withCustom = {
      keys: [...keys, customKey],
      keyGroups: [...keyGroups, "Custom Attributes"],
    };

    // Without an app id, the query is disabled and has no data, matching the
    // real hook's pending state.
    function searchAnswer(answer: object) {
      mockUseFilterKeysQuery.mockImplementation((appId) =>
        appId === undefined ? customKeysPending : answer,
      );
    }

    function searchFound(customKeys: FilterKey[], truncated = false) {
      searchAnswer({
        data: {
          keys: [...keys, ...customKeys],
          key_groups: withCustom.keyGroups,
          custom_keys_truncated: truncated,
        },
        isPending: false,
        isPlaceholderData: false,
        isError: false,
        isSuccess: true,
      });
    }

    function waitOutTheDebounce() {
      act(() => {
        jest.advanceTimersByTime(500);
      });
    }

    beforeEach(() => {
      jest.useFakeTimers();
      searchFound([foundKey]);
    });

    afterEach(() => {
      jest.useRealTimers();
    });

    it("shows the Custom Attributes tab, and the key by its raw name", () => {
      openPicker(withCustom);

      fireEvent.click(screen.getByTestId("tab-Custom Attributes"));

      expect(screen.getByText("is_premium")).toBeInTheDocument();
      expect(screen.queryByText("custom.is_premium")).not.toBeInTheDocument();
    });

    it("reports the key with its full dotted name when picked", () => {
      const { onSelect } = openPicker(withCustom);

      fireEvent.click(screen.getByTestId("tab-Custom Attributes"));
      fireEvent.click(screen.getByTestId("filter-key-custom.is_premium"));

      expect(onSelect).toHaveBeenCalledWith(customKey);
    });

    it("shows the provided custom keys on the Custom Attributes tab without a request", () => {
      openPicker(withCustom);

      fireEvent.click(screen.getByTestId("tab-Custom Attributes"));

      expect(screen.getByText("is_premium")).toBeInTheDocument();
      expect(screen.queryByTestId("skeleton")).not.toBeInTheDocument();
      expect(mockUseFilterKeysQuery).not.toHaveBeenCalledWith(
        "app-1",
        expect.anything(),
        expect.anything(),
        expect.anything(),
      );
    });

    it("does not search the server when the entity has no Custom Attributes group", () => {
      openPicker();

      search("premium");
      waitOutTheDebounce();

      expect(mockUseFilterKeysQuery).not.toHaveBeenCalledWith(
        "app-1",
        expect.anything(),
        expect.anything(),
        expect.anything(),
      );
    });

    it("sends the search to the server 500 ms after the last keystroke", () => {
      openPicker(withCustom);

      search(" premium ");
      act(() => {
        jest.advanceTimersByTime(499);
      });

      expect(mockUseFilterKeysQuery).not.toHaveBeenCalledWith(
        "app-1",
        expect.anything(),
        expect.anything(),
        expect.anything(),
      );

      act(() => {
        jest.advanceTimersByTime(1);
      });

      expect(mockUseFilterKeysQuery).toHaveBeenLastCalledWith(
        "app-1",
        "sessions",
        [],
        "premium",
      );
    });

    it("shows matching fixed keys and skeleton rows while custom keys load", () => {
      openPicker(withCustom);

      search("p");

      expect(screen.getByText("Patch id")).toBeInTheDocument();
      expect(
        screen.getByText("Custom Attributes", { selector: "p" }),
      ).toBeInTheDocument();
      expect(screen.getAllByTestId("skeleton")).toHaveLength(2);
      expect(screen.queryByText("is_premium")).not.toBeInTheDocument();
    });

    it("shows skeleton rows while the query holds the previous search's keys as placeholder data", () => {
      searchAnswer({
        data: {
          keys: [...keys, foundKey],
          key_groups: withCustom.keyGroups,
          custom_keys_truncated: false,
        },
        isPending: false,
        isPlaceholderData: true,
        isError: false,
        isSuccess: true,
      });
      openPicker(withCustom);

      search("p");
      waitOutTheDebounce();

      expect(screen.getAllByTestId("skeleton")).toHaveLength(2);
      expect(screen.queryByText("zone")).not.toBeInTheDocument();
    });

    it("shows the custom keys returned by the server", () => {
      openPicker(withCustom);

      search("p");
      waitOutTheDebounce();

      expect(
        screen.getByText("Custom Attributes", { selector: "p" }),
      ).toBeInTheDocument();
      expect(screen.getByText("zone")).toBeInTheDocument();
      expect(screen.queryByText("is_premium")).not.toBeInTheDocument();
      expect(screen.queryByTestId("skeleton")).not.toBeInTheDocument();
    });

    it("shows no results only after the server responds", () => {
      searchFound([]);
      openPicker(withCustom);

      search("nothing goes by this");

      expect(screen.queryByText("No filters found")).not.toBeInTheDocument();

      waitOutTheDebounce();

      expect(screen.getByText("No filters found")).toBeInTheDocument();
    });

    it("shows an error when custom keys fail to load and keeps other matches", () => {
      searchAnswer({
        data: undefined,
        isPending: false,
        isPlaceholderData: false,
        isError: true,
        isSuccess: false,
      });
      openPicker(withCustom);

      search("p");
      waitOutTheDebounce();

      expect(
        screen.getByText(
          "Couldn't load custom filters. Close and open this list to try again",
        ),
      ).toBeInTheDocument();
      expect(screen.getByText("Patch id")).toBeInTheDocument();
    });

    it("shows a notice when the provided custom keys are truncated", () => {
      openPicker({ ...withCustom, customKeysTruncated: true });

      expect(screen.queryByText(/Showing the first/)).not.toBeInTheDocument();

      fireEvent.click(screen.getByTestId("tab-Custom Attributes"));

      expect(
        screen.getByText(
          "Showing the first 1 custom filters. Keep typing to narrow",
        ),
      ).toBeInTheDocument();
    });

    it("shows a notice when the search results are truncated", () => {
      searchFound([foundKey], true);
      openPicker(withCustom);

      search("zo");
      waitOutTheDebounce();

      expect(
        screen.getByText(
          "Showing the first 1 custom filters. Keep typing to narrow",
        ),
      ).toBeInTheDocument();
    });
  });
});

describe("KeyPicker for tile fields", () => {
  const fieldKey = (name: string) =>
    key(name, name, "Custom Attributes", "A user-defined attribute");
  const fieldKeys = [...keys, fieldKey("custom.plan")];
  const fieldGroups = [...keyGroups, "Custom Attributes"];

  beforeEach(() => {
    jest.useFakeTimers();
    mockUseFilterKeysQuery.mockReset();
    mockUseFilterKeysQuery.mockReturnValue(customKeysPending);
    mockUseTileFieldsQuery.mockReset();
    mockUseTileFieldsQuery.mockReturnValue(customKeysPending);
  });

  afterEach(() => {
    jest.useRealTimers();
  });

  function openFieldPicker(props = {}) {
    return openPicker({
      source: { collections: ["sessions"] },
      keys: fieldKeys,
      keyGroups: fieldGroups,
      noun: "fields",
      ...props,
    });
  }

  it("searches collection fields for custom keys", () => {
    mockUseTileFieldsQuery.mockImplementation((_app, collections) =>
      collections === null
        ? customKeysPending
        : {
            data: {
              keys: [fieldKey("custom.zone"), fieldKey("custom.zip")],
              key_groups: fieldGroups,
            },
            isPending: false,
            isPlaceholderData: false,
            isError: false,
            isSuccess: true,
          },
    );
    openFieldPicker({ usable: (k: FilterKey) => k.name !== "custom.zip" });

    search("z");
    act(() => {
      jest.advanceTimersByTime(500);
    });

    expect(mockUseTileFieldsQuery).toHaveBeenLastCalledWith(
      "app-1",
      ["sessions"],
      [],
      "z",
    );
    expect(mockUseFilterKeysQuery).not.toHaveBeenCalledWith(
      "app-1",
      expect.anything(),
      expect.anything(),
      expect.anything(),
    );
    expect(screen.getByText("custom.zone")).toBeInTheDocument();
    expect(screen.queryByText("custom.zip")).not.toBeInTheDocument();
  });

  it("uses the supplied noun in the search placeholder and empty state", () => {
    openPicker({ noun: "fields" });

    expect(screen.getByPlaceholderText("Search fields...")).toBeInTheDocument();
    search("nothing goes by this");

    expect(screen.getByText("No fields found")).toBeInTheDocument();
  });
});

describe("KeyPicker extras", () => {
  const header = {
    ...key("request_header", "Request header", "Version", "A header"),
    name_prefix: "request_header.",
  };

  beforeEach(() => {
    mockUseFilterKeysQuery.mockReturnValue(customKeysPending);
  });

  it.each([true, false])(
    "shows Add Group only when an onAddGroup handler is provided: %s",
    (withHandler) => {
      const onAddGroup = jest.fn();
      openPicker(withHandler ? { onAddGroup } : {});

      const addGroup = screen.queryByTestId("filter-add-group");
      expect(addGroup !== null).toBe(withHandler);
      if (addGroup) {
        fireEvent.click(addGroup);
        expect(onAddGroup).toHaveBeenCalledTimes(1);
      }
    },
  );

  it("prefills the name step with the selected key's name and returns to the key list", () => {
    const { onSelect } = openPicker({
      keys: [header],
      keyGroups: ["Version"],
      selected: { ...header, name: "request_header.X-Region" },
    });

    fireEvent.click(screen.getByTestId("filter-key-request_header"));
    expect(screen.getByLabelText("Request header name")).toHaveValue(
      "X-Region",
    );

    fireEvent.click(screen.getByRole("button", { name: /Request header/ }));
    expect(screen.getByTestId("filter-key-request_header")).toBeInTheDocument();
    expect(onSelect).not.toHaveBeenCalled();
  });
});

describe("OperatorPicker", () => {
  const operatorLabels = { in: "is", not_in: "is not" };

  it("shows every operator by the name a person reads", () => {
    render(
      <OperatorPicker
        operators={["in", "not_in"]}
        selected="in"
        operatorLabels={operatorLabels}
        onSelect={jest.fn()}
        open
        onOpenChange={jest.fn()}
        trigger={<button>open</button>}
      />,
    );

    expect(screen.getByTestId("filter-op-in")).toHaveTextContent("is");
    expect(screen.getByTestId("filter-op-not_in")).toHaveTextContent("is not");
  });

  it("falls back to the wire name for an operator with no label", () => {
    render(
      <OperatorPicker
        operators={["between"]}
        selected={null}
        operatorLabels={operatorLabels}
        onSelect={jest.fn()}
        open
        onOpenChange={jest.fn()}
        trigger={<button>open</button>}
      />,
    );

    expect(screen.getByTestId("filter-op-between")).toHaveTextContent(
      "between",
    );
  });

  it("has a label for every comparison a number key offers", () => {
    render(
      <OperatorPicker
        operators={["eq", "neq", "gt", "gte", "lt", "lte"]}
        selected={null}
        operatorLabels={filterBarOperatorLabels}
        onSelect={jest.fn()}
        open
        onOpenChange={jest.fn()}
        trigger={<button>open</button>}
      />,
    );

    expect(screen.getByTestId("filter-op-eq")).toHaveTextContent("=");
    expect(screen.getByTestId("filter-op-neq")).toHaveTextContent("≠");
    expect(screen.getByTestId("filter-op-gt")).toHaveTextContent(">");
    expect(screen.getByTestId("filter-op-gte")).toHaveTextContent("≥");
    expect(screen.getByTestId("filter-op-lt")).toHaveTextContent("<");
    expect(screen.getByTestId("filter-op-lte")).toHaveTextContent("≤");
  });

  it("has a label for every match a text key offers", () => {
    render(
      <OperatorPicker
        operators={["contains", "not_contains", "starts_with", "ends_with"]}
        selected={null}
        operatorLabels={filterBarOperatorLabels}
        onSelect={jest.fn()}
        open
        onOpenChange={jest.fn()}
        trigger={<button>open</button>}
      />,
    );

    expect(screen.getByTestId("filter-op-contains")).toHaveTextContent(
      "contains",
    );
    expect(screen.getByTestId("filter-op-not_contains")).toHaveTextContent(
      "does not contain",
    );
    expect(screen.getByTestId("filter-op-starts_with")).toHaveTextContent(
      "starts with",
    );
    expect(screen.getByTestId("filter-op-ends_with")).toHaveTextContent(
      "ends with",
    );
  });

  it("reports the picked operator and closes, leaving the close itself unreported", () => {
    const onSelect = jest.fn();
    const onOpenChange = jest.fn();
    render(
      <OperatorPicker
        operators={["in", "not_in"]}
        selected="in"
        operatorLabels={operatorLabels}
        onSelect={onSelect}
        open
        onOpenChange={onOpenChange}
        trigger={<button>open</button>}
      />,
    );

    fireEvent.click(screen.getByTestId("filter-op-not_in"));

    expect(onSelect).toHaveBeenCalledWith("not_in");
    expect(onOpenChange).not.toHaveBeenCalledWith(false);
  });

  it("stays open when the left button goes down inside the chip it was given", () => {
    const chip = chipHoldingASegment();
    render(
      <OperatorPicker
        operators={["in", "not_in"]}
        selected="in"
        operatorLabels={operatorLabels}
        onSelect={jest.fn()}
        open
        onOpenChange={jest.fn()}
        stayOpenWithin={{ current: chip }}
        trigger={<button>open</button>}
      />,
    );

    expect(pressOutside(chip.firstChild!)).toHaveBeenCalled();
    expect(pressOutside(document.body)).not.toHaveBeenCalled();
    expect(
      pressOutside(chip.firstChild!, { button: 2 }),
    ).not.toHaveBeenCalled();
    expect(
      pressOutside(chip.firstChild!, { ctrlKey: true }),
    ).not.toHaveBeenCalled();
  });
});
