"use client";

import { Tooltip as TooltipPrimitive } from "@base-ui/react/tooltip";

import { cn } from "@/app/utils/shadcn_utils";
import { usePortalContainer } from "./portal_container";

// Height of the arrow box drawn by TooltipContent.
const ARROW_SIZE = 10;

function TooltipProvider({
  delay = 0,
  ...props
}: TooltipPrimitive.Provider.Props) {
  return <TooltipPrimitive.Provider delay={delay} {...props} />;
}

function Tooltip(props: TooltipPrimitive.Root.Props) {
  const container = usePortalContainer();
  return (
    <TooltipProvider>
      <TooltipPrimitive.Root
        // In the scaled-preview iframe, tooltips close when the pointer
        // leaves the trigger, so it cannot move into the tooltip.
        disableHoverablePopup={container ? true : undefined}
        {...props}
      />
    </TooltipProvider>
  );
}

function TooltipTrigger(props: TooltipPrimitive.Trigger.Props) {
  return <TooltipPrimitive.Trigger data-slot="tooltip-trigger" {...props} />;
}

interface TooltipContentProps
  extends
    Omit<TooltipPrimitive.Popup.Props, "className">,
    Pick<TooltipPrimitive.Positioner.Props, "side" | "align" | "alignOffset"> {
  className?: string;
  sideOffset?: number;
}

function TooltipContent({
  className,
  side,
  align,
  sideOffset = 0,
  alignOffset,
  children,
  ...props
}: TooltipContentProps) {
  const container = usePortalContainer();
  return (
    <TooltipPrimitive.Portal container={container ?? undefined}>
      <TooltipPrimitive.Positioner
        side={side}
        align={align}
        // The arrow fills the gap between the popup and the trigger.
        sideOffset={sideOffset + ARROW_SIZE}
        alignOffset={alignOffset}
        positionMethod="fixed"
        collisionPadding={0}
        arrowPadding={0}
        collisionAvoidance={{
          side: "flip",
          align: "shift",
          fallbackAxisSide: "none",
        }}
        className="z-50 min-w-max"
      >
        <TooltipPrimitive.Popup
          data-slot="tooltip-content"
          className={cn(
            "bg-background text-foreground border drop-shadow-[0_2px_4px_rgba(0,0,0,0.12)] animate-in fade-in-0 zoom-in-95 data-closed:animate-out data-closed:fade-out-0 data-closed:zoom-out-95 data-[side=bottom]:slide-in-from-top-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2 z-50 w-fit origin-(--transform-origin) rounded-md px-3 py-1.5 text-xs",
            className,
          )}
          {...props}
        >
          {children}
          {/* The arrow box sits on the popup edge facing the trigger, turned
              so the square's bordered corner points toward the trigger. Its
              length along that edge keeps the square centered on the trigger,
              because base-ui positions it from inside the popup border. */}
          <TooltipPrimitive.Arrow className="data-[side=top]:w-3 data-[side=top]:bottom-0 data-[side=top]:transform-[translateY(100%)] data-[side=bottom]:w-3 data-[side=bottom]:top-0 data-[side=bottom]:origin-[5px_0] data-[side=bottom]:transform-[rotate(180deg)] data-[side=right]:h-3 data-[side=right]:left-0 data-[side=right]:origin-top-left data-[side=right]:transform-[translateY(5px)_rotate(90deg)_translateX(-50%)] data-[side=left]:h-3 data-[side=left]:right-0 data-[side=left]:origin-top-right data-[side=left]:transform-[translateY(5px)_rotate(-90deg)_translateX(50%)] data-uncentered:invisible">
            <div className="bg-background z-50 size-2.5 translate-y-[calc(-50%-2px)] rotate-45 rounded-[2px] border-r border-b" />
          </TooltipPrimitive.Arrow>
        </TooltipPrimitive.Popup>
      </TooltipPrimitive.Positioner>
    </TooltipPrimitive.Portal>
  );
}

export { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger };
