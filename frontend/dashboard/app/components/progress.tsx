"use client";

import { Progress as ProgressPrimitive } from "@base-ui/react/progress";
import * as React from "react";
import { cn } from "../utils/shadcn_utils";

function Progress({
  className,
  value,
  ...props
}: Omit<ProgressPrimitive.Root.Props, "className" | "value"> & {
  className?: string;
  value?: number | null;
}) {
  return (
    <ProgressPrimitive.Root
      data-slot="progress"
      value={value ?? null}
      className={cn(
        "bg-muted h-1 rounded-full relative flex w-full items-center overflow-x-hidden",
        className,
      )}
      {...props}
    >
      <ProgressPrimitive.Indicator
        data-slot="progress-indicator"
        className="bg-primary size-full flex-1 transition-all"
        // The indicator stays full width and slides left by the remaining
        // percentage, replacing the width set by the library.
        style={{
          width: "100%",
          transform: `translateX(-${100 - (value || 0)}%)`,
        }}
      />
    </ProgressPrimitive.Root>
  );
}

export { Progress };
