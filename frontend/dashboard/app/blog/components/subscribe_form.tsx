"use client";

import { buttonVariants } from "@/app/components/button_variants";
import { Input } from "@/app/components/input";
import { track } from "@/app/utils/analytics/track";
import { cn } from "@/app/utils/shadcn_utils";
import { Mail } from "lucide-react";
import { usePathname } from "next/navigation";
import {
  FormEvent,
  ReactNode,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { deriveBlogSection } from "./blog_tracking";

const TURNSTILE_SCRIPT =
  "https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit";

interface Turnstile {
  render(
    container: HTMLElement,
    options: {
      sitekey: string;
      action: string;
      appearance: "always" | "execute" | "interaction-only";
      callback: (token: string) => void;
      "expired-callback": () => void;
      "error-callback": () => void;
    },
  ): string;
  reset(widgetId: string): void;
  remove(widgetId: string): void;
}

declare global {
  interface Window {
    turnstile?: Turnstile;
  }
}

let scriptPromise: Promise<Turnstile> | undefined;

/** Loads Cloudflare's Turnstile script once per page. */
function loadTurnstile(): Promise<Turnstile> {
  scriptPromise ??= new Promise((resolve, reject) => {
    if (window.turnstile) {
      resolve(window.turnstile);
      return;
    }
    const script = document.createElement("script");
    script.src = TURNSTILE_SCRIPT;
    script.async = true;
    script.onload = () =>
      window.turnstile
        ? resolve(window.turnstile)
        : reject(new Error("Turnstile did not load"));
    script.onerror = () => {
      scriptPromise = undefined;
      reject(new Error("Turnstile did not load"));
    };
    document.head.appendChild(script);
  });
  return scriptPromise;
}

type Status =
  | { kind: "idle" }
  | { kind: "sending" }
  | { kind: "sent" }
  | { kind: "error"; message: string };

/**
 * Asks the server for the Turnstile site key. Stays null when the
 * newsletter isn't configured, as on self-hosted installs.
 */
function useNewsletterSiteKey(): string | null {
  const [siteKey, setSiteKey] = useState<string | null>(null);
  useEffect(() => {
    let cancelled = false;
    fetch("/newsletter/subscribe")
      .then((res) => (res.ok ? res.json() : null))
      .then((body) => {
        if (!cancelled && typeof body?.turnstileSiteKey === "string") {
          setSiteKey(body.turnstileSiteKey);
        }
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, []);
  return siteKey;
}

/**
 * Text about the newsletter for the paragraph above the form. Renders only
 * when the form does, so the text never points at a missing form.
 */
export function NewsletterPitch({ children }: { children: ReactNode }) {
  return useNewsletterSiteKey() ? <>{children}</> : null;
}

/**
 * Newsletter signup for blog pages. Renders nothing until the server says
 * the newsletter is configured, so self-hosted installs never show it.
 * Signing up only sends a confirm email; see app/utils/newsletter.ts.
 * With onSent, the caller shows the sent state in place of the form's own.
 */
export default function SubscribeForm({
  className,
  onSent,
}: {
  className?: string;
  onSent?: (email: string) => void;
}) {
  const siteKey = useNewsletterSiteKey();
  const [email, setEmail] = useState("");
  const [website, setWebsite] = useState("");
  const [token, setToken] = useState("");
  const [status, setStatus] = useState<Status>({ kind: "idle" });
  const widgetRef = useRef<HTMLDivElement>(null);
  const widgetId = useRef<string | null>(null);
  const turnstile = useRef<Turnstile | null>(null);
  const emailId = useId();
  const blogSection = deriveBlogSection(usePathname());

  useEffect(() => {
    if (!siteKey) {
      return;
    }
    let cancelled = false;
    loadTurnstile()
      .then((ts) => {
        if (cancelled || !widgetRef.current) {
          return;
        }
        turnstile.current = ts;
        // interaction-only keeps the widget hidden unless Cloudflare needs
        // the visitor to click a checkbox.
        widgetId.current = ts.render(widgetRef.current, {
          sitekey: siteKey,
          action: "newsletter",
          appearance: "interaction-only",
          callback: setToken,
          "expired-callback": () => setToken(""),
          "error-callback": () => setToken(""),
        });
      })
      .catch(() => {
        if (!cancelled) {
          setStatus({
            kind: "error",
            message:
              "The spam check didn't load. Disable blockers for this site or try again later.",
          });
        }
      });
    return () => {
      cancelled = true;
      if (widgetId.current) {
        turnstile.current?.remove(widgetId.current);
        widgetId.current = null;
      }
    };
  }, [siteKey]);

  if (!siteKey) {
    return null;
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!token) {
      setStatus({
        kind: "error",
        message: "Still checking you're human. Try again in a moment.",
      });
      return;
    }
    setStatus({ kind: "sending" });
    try {
      const res = await fetch("/newsletter/subscribe", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ email, website, turnstileToken: token }),
      });
      if (res.ok) {
        setStatus({ kind: "sent" });
        onSent?.(email);
        track("blog_action_click", {
          action: "subscribe",
          blog_section: blogSection,
        });
        return;
      }
      const body = await res.json().catch(() => null);
      setStatus({
        kind: "error",
        message: body?.error ?? "Something went wrong. Try again later.",
      });
    } catch {
      setStatus({
        kind: "error",
        message: "Something went wrong. Try again later.",
      });
    } finally {
      // A Turnstile token works once, so get a fresh one for the next try.
      setToken("");
      if (widgetId.current) {
        turnstile.current?.reset(widgetId.current);
      }
    }
  }

  const form =
    status.kind === "sent" ? (
      <p role="status" className="text-sm text-fd-foreground">
        Check your inbox and click the link to confirm your subscription.
      </p>
    ) : (
      <form
        onSubmit={submit}
        className="flex w-full max-w-md flex-col gap-2 sm:flex-row"
      >
        <label htmlFor={emailId} className="sr-only">
          Email address
        </label>
        <div className="relative flex-1">
          <Mail
            className="text-fd-muted-foreground pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2"
            aria-hidden
          />
          <Input
            id={emailId}
            type="email"
            name="email"
            autoComplete="email"
            required
            placeholder="you@example.com"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            className="h-10 pl-9"
          />
        </div>
        {/* Honeypot: hidden from people and screen readers, filled by bots. */}
        <input
          type="text"
          name="website"
          tabIndex={-1}
          autoComplete="off"
          aria-hidden="true"
          value={website}
          onChange={(e) => setWebsite(e.target.value)}
          className="absolute -left-[9999px] h-px w-px opacity-0"
        />
        <button
          type="submit"
          disabled={status.kind === "sending"}
          className={cn(buttonVariants({ variant: "default", size: "lg" }))}
        >
          {status.kind === "sending" ? "Subscribing…" : "Subscribe"}
        </button>
      </form>
    );

  return (
    <div className={cn("flex w-full flex-col gap-1.5", className)}>
      {form}
      {status.kind === "error" && (
        <p role="alert" className="text-destructive text-sm">
          {status.message}
        </p>
      )}
      <div ref={widgetRef} />
    </div>
  );
}
