"use client";

import { useRender } from "@base-ui/react/use-render";
import { type VariantProps } from "class-variance-authority";
import * as React from "react";

import { cn } from "@/app/utils/shadcn_utils";
import { buttonVariants } from "./button_variants";

// Loading spinner component
const LoadingSpinner = ({ className }: { className?: string }) => (
  <svg
    className={cn("animate-spin", className)}
    xmlns="http://www.w3.org/2000/svg"
    fill="none"
    viewBox="0 0 24 24"
  >
    <circle
      className="opacity-25"
      cx="12"
      cy="12"
      r="10"
      stroke="currentColor"
      strokeWidth="4"
    />
    <path
      className="opacity-75"
      fill="currentColor"
      d="m4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"
    />
  </svg>
);

const Button = React.forwardRef<
  HTMLButtonElement,
  Omit<useRender.ComponentProps<"button">, "className"> &
    VariantProps<typeof buttonVariants> & {
      className?: string;
      loading?: boolean;
    }
>(
  (
    {
      className,
      variant,
      size,
      render,
      loading = false,
      disabled,
      children,
      ...props
    },
    ref,
  ) => {
    return useRender({
      // useRender's default button tag sets type="button". Passing a button
      // element keeps the browser's default type, so a Button in a form without
      // a type prop still submits the form.
      render: render ?? <button />,
      ref,
      props: {
        "data-slot": "button",
        ...props,
        className: cn(buttonVariants({ variant, size, className })),
        disabled: disabled || loading,
        children: loading ? (
          <>
            <span
              className={cn(
                "flex items-center justify-center",
                loading && "invisible",
              )}
            >
              {children}
            </span>
            <div className="absolute inset-0 flex items-center justify-center">
              <LoadingSpinner className="size-4" />
            </div>
          </>
        ) : (
          children
        ),
      },
    });
  },
);
Button.displayName = "Button";

export { Button };
