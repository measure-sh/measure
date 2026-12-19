"use client";

import { Separator as SeparatorPrimitive } from "@base-ui/react/separator";
import * as React from "react";

import { cn } from "@/app/utils/shadcn_utils";

function Separator({
  className,
  orientation = "horizontal",
  decorative = true,
  ...props
}: Omit<SeparatorPrimitive.Props, "className"> & {
  className?: string;
  // The decorative prop hides the separator from assistive technology.
  decorative?: boolean;
}) {
  return (
    <SeparatorPrimitive
      data-slot="separator-root"
      orientation={orientation}
      className={cn(
        "bg-border shrink-0 data-[orientation=horizontal]:h-px data-[orientation=horizontal]:w-full data-[orientation=vertical]:h-full data-[orientation=vertical]:w-px",
        className,
      )}
      {...(decorative
        ? { role: "none", "aria-orientation": undefined }
        : orientation === "horizontal"
          ? { "aria-orientation": undefined }
          : {})}
      {...props}
    />
  );
}

export { Separator };
