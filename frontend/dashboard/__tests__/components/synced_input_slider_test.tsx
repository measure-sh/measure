import { SyncedInputSlider } from "@/app/components/synced_input_slider";
import { afterAll, beforeAll, describe, expect, it, jest } from "@jest/globals";
import "@testing-library/jest-dom";
import { act, fireEvent, render, screen } from "@testing-library/react";
import type { ComponentProps } from "react";

// jsdom lacks ResizeObserver, which the slider uses to measure its track.
if (typeof globalThis.ResizeObserver === "undefined") {
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as any;
}

// The slider waits for a track width before showing its thumb. jsdom gives
// every element a zero-size box.
beforeAll(() => {
  jest
    .spyOn(Element.prototype, "getBoundingClientRect")
    .mockReturnValue(new DOMRect(0, 0, 100, 16));
});

afterAll(() => {
  jest.restoreAllMocks();
});

type Props = ComponentProps<typeof SyncedInputSlider>;

async function setup(overrides: Partial<Props> = {}) {
  const onChange = jest.fn();
  const props: Props = {
    label: "Daily users",
    description: "How many users",
    value: 50,
    onChange,
    min: 0,
    max: 100,
    step: 1,
    rangeStartLabel: "0",
    rangeEndLabel: "100",
    ...overrides,
  };
  // The thumb measures its position in a microtask and updates state with
  // flushSync. Awaiting `act` lets that update finish before the test
  // continues.
  let utils!: ReturnType<typeof render>;
  await act(async () => {
    utils = render(<SyncedInputSlider {...props} />);
  });
  return { onChange, props, ...utils };
}

const input = () => screen.getByRole("textbox") as HTMLInputElement;

describe("SyncedInputSlider", () => {
  describe("rendering", () => {
    it("renders the label, description and value", async () => {
      await setup();
      expect(screen.getByText("Daily users")).toBeInTheDocument();
      expect(screen.getByText("How many users")).toBeInTheDocument();
      expect(input()).toHaveValue("50");
    });

    it("associates the label with the input", async () => {
      await setup();
      // The slider also carries the label as its aria-label, so scope to the
      // textbox role to confirm the <label> names the input.
      expect(screen.getByRole("textbox", { name: "Daily users" })).toBe(
        input(),
      );
    });

    it("groups large values with thousands separators", async () => {
      await setup({ value: 1000, max: 10_000_000, integer: true });
      expect(input()).toHaveValue("1,000");
    });

    it("renders the suffix when provided", async () => {
      await setup({ suffix: "users" });
      expect(screen.getByText("users")).toBeInTheDocument();
    });

    it("renders the range start and end labels", async () => {
      await setup({ rangeStartLabel: "0%", rangeEndLabel: "100%" });
      expect(screen.getByText("0%")).toBeInTheDocument();
      expect(screen.getByText("100%")).toBeInTheDocument();
    });

    it("exposes the value, min and max on the slider", async () => {
      await setup({ value: 42 });
      const slider = await screen.findByRole("slider");
      expect(slider).toHaveAttribute("aria-valuenow", "42");
      expect(slider).toHaveAttribute("min", "0");
      expect(slider).toHaveAttribute("max", "100");
    });

    it("computes the slider step from a step function", async () => {
      const step = jest.fn((v: number) => (v < 50 ? 1 : 10));
      await setup({ value: 50, step });
      expect(step).toHaveBeenCalledWith(50);
    });

    it("renders larger styling for the primary field", async () => {
      await setup({ large: true });
      expect(screen.getByText("Daily users")).toHaveClass("text-2xl");
    });
  });

  describe("manual entry — integer field", () => {
    it("calls onChange with the typed number", async () => {
      const { onChange } = await setup({ integer: true });
      act(() => fireEvent.change(input(), { target: { value: "75" } }));
      expect(input()).toHaveValue("75");
      expect(onChange).toHaveBeenCalledWith(75);
    });

    it("clamps to max when the entry exceeds it", async () => {
      const { onChange } = await setup({ integer: true, max: 100 });
      act(() => fireEvent.change(input(), { target: { value: "150" } }));
      expect(onChange).toHaveBeenCalledWith(100);
    });

    it("clamps to min when the entry is below it", async () => {
      const { onChange } = await setup({ integer: true, min: 10, max: 100 });
      act(() => fireEvent.change(input(), { target: { value: "5" } }));
      expect(onChange).toHaveBeenCalledWith(10);
    });

    it("clamps a negative entry to the default min of 0", async () => {
      const { onChange } = await setup({ integer: true });
      act(() => fireEvent.change(input(), { target: { value: "-10" } }));
      expect(onChange).toHaveBeenCalledWith(0);
    });

    it("keeps integer fields whole", async () => {
      const { onChange } = await setup({ integer: true });
      act(() => fireEvent.change(input(), { target: { value: "33.7" } }));
      expect(onChange).toHaveBeenCalledWith(33);
    });
  });

  describe("manual entry — decimal field", () => {
    const decimal = { value: 0.5, min: 0, max: 1, step: 0.01, precision: 2 };

    it("calls onChange with the typed float", async () => {
      const { onChange } = await setup(decimal);
      act(() => fireEvent.change(input(), { target: { value: "0.75" } }));
      expect(onChange).toHaveBeenCalledWith(0.75);
    });

    it("clamps a float above max", async () => {
      const { onChange } = await setup(decimal);
      act(() => fireEvent.change(input(), { target: { value: "1.5" } }));
      expect(onChange).toHaveBeenCalledWith(1);
    });

    it("clamps a float below min", async () => {
      const { onChange } = await setup(decimal);
      act(() => fireEvent.change(input(), { target: { value: "-0.5" } }));
      expect(onChange).toHaveBeenCalledWith(0);
    });

    it("rounds to the configured precision", async () => {
      const { onChange } = await setup(decimal);
      act(() => fireEvent.change(input(), { target: { value: "0.129" } }));
      expect(onChange).toHaveBeenCalledWith(0.13);
    });
  });

  describe("blur", () => {
    it("reverts to the last value when left empty", async () => {
      await setup({ integer: true });
      act(() => fireEvent.change(input(), { target: { value: "" } }));
      expect(input()).toHaveValue("");
      act(() => fireEvent.blur(input()));
      expect(input()).toHaveValue("50");
    });

    it("reverts to the last value when the text is invalid", async () => {
      await setup({ integer: true });
      act(() => fireEvent.change(input(), { target: { value: "abc" } }));
      act(() => fireEvent.blur(input()));
      expect(input()).toHaveValue("50");
    });

    it("clamps and reformats an out-of-range entry", async () => {
      await setup({ integer: true, max: 100 });
      act(() => fireEvent.change(input(), { target: { value: "150" } }));
      act(() => fireEvent.blur(input()));
      expect(input()).toHaveValue("100");
    });

    it("regroups a large entry with separators", async () => {
      await setup({ value: 1000, max: 10_000_000, integer: true });
      act(() => fireEvent.change(input(), { target: { value: "1500000" } }));
      act(() => fireEvent.blur(input()));
      expect(input()).toHaveValue("1,500,000");
    });
  });

  describe("focus formatting", () => {
    it("drops separators while editing and restores them on blur", async () => {
      await setup({ value: 1000, max: 10_000_000, integer: true });
      expect(input()).toHaveValue("1,000");

      act(() => fireEvent.focus(input()));
      expect(input()).toHaveValue("1000");

      act(() => fireEvent.blur(input()));
      expect(input()).toHaveValue("1,000");
    });
  });

  describe("external value changes", () => {
    it("syncs the input when the value prop changes (e.g. slider drag)", async () => {
      const { props, rerender } = await setup({ value: 50 });
      expect(input()).toHaveValue("50");

      rerender(<SyncedInputSlider {...props} value={75} />);
      expect(input()).toHaveValue("75");
    });

    it("updates the slider position when the value prop changes", async () => {
      const { props, rerender } = await setup({ value: 50 });
      expect(await screen.findByRole("slider")).toHaveAttribute(
        "aria-valuenow",
        "50",
      );

      rerender(<SyncedInputSlider {...props} value={75} />);
      expect(screen.getByRole("slider")).toHaveAttribute("aria-valuenow", "75");
    });

    it("keeps in-progress text when the value changes mid-edit", async () => {
      const { props, rerender } = await setup({ value: 50, integer: true });
      act(() => fireEvent.focus(input()));
      act(() => fireEvent.change(input(), { target: { value: "7" } }));

      // A slider-driven value change while the field is focused must not
      // overwrite what the user is typing.
      rerender(<SyncedInputSlider {...props} value={90} />);
      expect(input()).toHaveValue("7");
    });
  });

  describe("edge cases", () => {
    it("does not call onChange for an empty entry", async () => {
      const { onChange } = await setup();
      act(() => fireEvent.change(input(), { target: { value: "" } }));
      expect(onChange).not.toHaveBeenCalled();
    });

    it("does not call onChange for whitespace", async () => {
      const { onChange } = await setup();
      act(() => fireEvent.change(input(), { target: { value: "   " } }));
      expect(onChange).not.toHaveBeenCalled();
    });

    it("renders a zero value", async () => {
      await setup({ value: 0, integer: true });
      expect(input()).toHaveValue("0");
    });
  });
});
