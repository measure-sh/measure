import { useScrollLock } from "@base-ui/utils/useScrollLock";
import {
  useEffect,
  useRef,
  type KeyboardEvent,
  type ReactElement,
  type ReactNode,
  type RefObject,
} from "react";
import { cn } from "../../utils/shadcn_utils";
import { Popover, PopoverContent, PopoverTrigger } from "../popover";
import { usePortalContainer } from "../portal_container";

// After a picker closes, the popover focuses its trigger by default. The bar
// may have opened another picker on the same condition, which already has
// focus. Returning focus to the trigger would take it away. If focus is
// already outside the closed picker, leave it there. Otherwise, as after
// Escape, focus the control the caller named, or the trigger if none was named.
function settleFocusOnClose(
  popup: HTMLElement | null,
  focusOnClose?: RefObject<HTMLElement | null>,
): HTMLElement | boolean {
  const active = popup?.ownerDocument.activeElement ?? null;
  const elsewhere =
    active !== null &&
    active !== active.ownerDocument.body &&
    !popup?.contains(active);
  if (elsewhere) {
    return false;
  }
  return focusOnClose?.current ?? true;
}

// A picker is dismissed by any pointer press outside it. A picker that belongs
// to a condition chip is given the chip's element as `stayOpenWithin`, and a
// plain left press anywhere inside that chip does not close the picker, so
// pressing another segment of the chip opens that segment's picker. Right,
// middle and ctrl presses still dismiss.
function isPressWithin(
  event: MouseEvent | TouchEvent,
  stayOpenWithin: RefObject<HTMLElement | null> | undefined,
) {
  const button = "button" in event ? event.button : 0;
  return (
    button === 0 &&
    !event.ctrlKey &&
    stayOpenWithin?.current?.contains(event.target as Node) === true
  );
}

// Arrow keys move focus through options and wrap at either end. Options are
// not TAB stops, so TAB moves between the search box and other controls.
function moveOptionFocus(event: KeyboardEvent<HTMLElement>) {
  if (event.key !== "ArrowDown" && event.key !== "ArrowUp") {
    return;
  }
  const options = Array.from(
    event.currentTarget.querySelectorAll<HTMLElement>("[data-picker-option]"),
  );
  if (options.length === 0) {
    return;
  }
  event.preventDefault();
  const step = event.key === "ArrowDown" ? 1 : -1;
  const current = options.indexOf(event.target as HTMLElement);
  const next =
    current === -1 && step === -1
      ? options.length - 1
      : (current + step + options.length) % options.length;
  options[next].focus();
}

// The open picker blocks pointer input behind it, so an outside press only
// closes it. Elements that must stay pressable set pointer-events: auto. The
// count allows one picker to open while another is still closing.
let openPickerCount = 0;
let pageBodyPointerEvents = "";

function useBlockPagePointerEvents(
  open: boolean,
  portalContainer: HTMLElement | null,
) {
  useEffect(() => {
    if (!open) {
      return;
    }
    const { style } = (portalContainer?.ownerDocument ?? document).body;
    if (openPickerCount === 0) {
      pageBodyPointerEvents = style.pointerEvents;
      style.setProperty("pointer-events", "none");
    }
    openPickerCount += 1;
    return () => {
      openPickerCount -= 1;
      if (openPickerCount === 0) {
        style.setProperty("pointer-events", pageBodyPointerEvents);
      }
    };
  }, [open, portalContainer]);
}

export function PickerPopover({
  open,
  onOpenChange,
  trigger,
  className,
  align = "start",
  focusOnClose,
  stayOpenWithin,
  children,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  trigger: ReactElement;
  className: string;
  align?: "start" | "end";
  focusOnClose?: RefObject<HTMLElement | null>;
  stayOpenWithin?: RefObject<HTMLElement | null>;
  children: ReactNode;
}) {
  // The popup element is kept because focus settles after it leaves the page.
  const popupRef = useRef<HTMLDivElement | null>(null);
  useBlockPagePointerEvents(open, usePortalContainer());
  useScrollLock(open);

  return (
    // trap-focus dismisses on outside pointerdown; modal={false} waits for
    // click. Focus trapping requires a Popover.Close part, which this lacks.
    <Popover
      open={open}
      onOpenChange={(nextOpen, details) => {
        if (
          !nextOpen &&
          details.reason === "outside-press" &&
          isPressWithin(details.event, stayOpenWithin)
        ) {
          details.cancel();
          return;
        }
        onOpenChange(nextOpen);
      }}
      modal="trap-focus"
    >
      <PopoverTrigger render={trigger} />
      <PopoverContent
        ref={(element) => {
          if (element !== null) {
            popupRef.current = element;
          }
        }}
        className={cn("pointer-events-auto", className)}
        align={align}
        finalFocus={() => settleFocusOnClose(popupRef.current, focusOnClose)}
        onKeyDown={moveOptionFocus}
      >
        {children}
      </PopoverContent>
    </Popover>
  );
}
