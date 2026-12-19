"use client";

import { Slider as SliderPrimitive } from "@base-ui/react/slider";
import * as React from "react";

import { cn } from "@/app/utils/shadcn_utils";

type SliderProps = Omit<
  SliderPrimitive.Root.Props,
  "className" | "value" | "defaultValue" | "onValueChange"
> & {
  className?: string;
  value?: number[];
  defaultValue?: number[];
  onValueChange?: (value: number[]) => void;
};

// The library treats an array as a range and fills between its thumbs. Passing
// a one-item array as a number keeps the indicator filled from the track start.
function toRootValue(value: number[] | undefined) {
  return value?.length === 1 ? value[0] : value;
}

function Slider({
  className,
  defaultValue,
  value,
  onValueChange,
  min = 0,
  max = 100,
  step = 1,
  largeStep = step * 10,
  ...props
}: SliderProps) {
  const _values = React.useMemo(
    () =>
      Array.isArray(value)
        ? value
        : Array.isArray(defaultValue)
          ? defaultValue
          : [min],
    [value, defaultValue, min],
  );

  return (
    <SliderPrimitive.Root
      data-slot="slider"
      defaultValue={toRootValue(defaultValue)}
      value={toRootValue(value)}
      onValueChange={(next) =>
        onValueChange?.(Array.isArray(next) ? [...next] : [next])
      }
      min={min}
      max={max}
      step={step}
      largeStep={largeStep}
      thumbAlignment="edge"
      className={cn(
        "relative flex w-full touch-none items-center select-none data-disabled:opacity-50 data-[orientation=vertical]:h-full data-[orientation=vertical]:min-h-44 data-[orientation=vertical]:w-auto data-[orientation=vertical]:flex-col",
        className,
      )}
      {...props}
    >
      <SliderPrimitive.Control className="relative flex w-full touch-none items-center select-none data-[orientation=vertical]:h-full data-[orientation=vertical]:w-auto data-[orientation=vertical]:flex-col">
        <SliderPrimitive.Track
          data-slot="slider-track"
          className="bg-muted relative grow overflow-hidden rounded-full data-[orientation=horizontal]:h-1.5 data-[orientation=horizontal]:w-full data-[orientation=vertical]:h-full data-[orientation=vertical]:w-1.5"
        >
          <SliderPrimitive.Indicator
            data-slot="slider-range"
            className="bg-primary absolute data-[orientation=horizontal]:h-full data-[orientation=vertical]:w-full"
          />
        </SliderPrimitive.Track>
        {/* The thumbs sit outside the track because overflow-hidden would clip
            them. */}
        {_values.map((_, index) => (
          <SliderPrimitive.Thumb
            data-slot="slider-thumb"
            key={index}
            index={_values.length > 1 ? index : undefined}
            // When min equals max, the library hides the thumb because it
            // cannot compute its position. This style centers it at the
            // start of the track.
            style={
              min === max
                ? {
                    visibility: "visible",
                    insetInlineStart: 0,
                    translate: "-50% -50%",
                  }
                : undefined
            }
            className="border-primary ring-ring/50 block size-4 shrink-0 rounded-full border bg-white shadow-sm transition-[color,box-shadow] hover:ring-4 has-focus-visible:ring-4"
          />
        ))}
      </SliderPrimitive.Control>
    </SliderPrimitive.Root>
  );
}

export { Slider };
