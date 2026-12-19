"use client";

import { Popover as PopoverPrimitive } from "@base-ui/react/popover";
import * as React from "react";
import { cn } from "../utils/shadcn_utils";
import { usePortalContainer } from "./portal_container";

// The popup can touch the viewport edge. It slides along the edge to stay in
// view instead of switching to the other alignment. It moves to the opposite
// side only when there is no room on the requested side.
export const popupPositionProps = {
  collisionPadding: 0,
  collisionAvoidance: {
    side: "flip",
    align: "shift",
    fallbackAxisSide: "none",
  },
  positionMethod: "fixed",
} as const satisfies Partial<PopoverPrimitive.Positioner.Props>;

const Popover = PopoverPrimitive.Root;

const PopoverTrigger = PopoverPrimitive.Trigger;

const PopoverClose = PopoverPrimitive.Close;

type PopoverContentProps = Omit<PopoverPrimitive.Popup.Props, "className"> &
  Pick<
    PopoverPrimitive.Positioner.Props,
    "side" | "sideOffset" | "align" | "alignOffset"
  > & {
    className?: string;
  };

const PopoverContent = React.forwardRef<HTMLDivElement, PopoverContentProps>(
  (
    {
      className,
      side,
      sideOffset = 4,
      align = "center",
      alignOffset,
      ...props
    },
    ref,
  ) => {
    const container = usePortalContainer();
    return (
      <PopoverPrimitive.Portal container={container ?? undefined}>
        <PopoverPrimitive.Positioner
          className="z-50"
          side={side}
          sideOffset={sideOffset}
          align={align}
          alignOffset={alignOffset}
          {...popupPositionProps}
        >
          <PopoverPrimitive.Popup
            ref={ref}
            className={cn(
              "z-50 w-72 rounded-md border bg-popover p-4 text-popover-foreground shadow-md outline-none data-open:animate-in data-closed:animate-out data-closed:fade-out-0 data-open:fade-in-0 data-closed:zoom-out-95 data-open:zoom-in-95 data-[side=bottom]:slide-in-from-top-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2",
              className,
            )}
            {...props}
          />
        </PopoverPrimitive.Positioner>
      </PopoverPrimitive.Portal>
    );
  },
);
PopoverContent.displayName = "PopoverContent";

export { Popover, PopoverClose, PopoverContent, PopoverTrigger };
