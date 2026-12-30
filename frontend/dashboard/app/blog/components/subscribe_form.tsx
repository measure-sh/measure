"use client";

import { buttonVariants } from "@/app/components/button_variants";
import { Input } from "@/app/components/input";
import { track } from "@/app/utils/analytics/track";
import { recaptchaSiteKey } from "@/app/utils/recaptcha";
import { cn } from "@/app/utils/shadcn_utils";
import { Mail, MailCheck } from "lucide-react";
import { usePathname } from "next/navigation";
import { FormEvent, useEffect, useId, useState } from "react";
import { deriveBlogSection } from "./blog_tracking";

const RECAPTCHA_SCRIPT = "https://www.google.com/recaptcha/enterprise.js";
// Cloud Armor refuses a subscribe request whose token has another action.
const RECAPTCHA_ACTION = "newsletter";

// Cloud Armor answers 403 and 429. The newsletter service answers 400 and 502.
const SUBSCRIBE_FAILURE_REASONS: Record<number, string> = {
  400: "invalid_email",
  403: "flagged_as_bot",
  429: "rate_limited",
  502: "email_not_sent",
};

interface Recaptcha {
  ready(callback: () => void): void;
  execute(siteKey: string, options: { action: string }): Promise<string>;
}

declare global {
  interface Window {
    grecaptcha?: { enterprise?: Recaptcha };
  }
}

// enterprise.js loads a second script from gstatic. If that one is blocked,
// ready() never calls back and no error fires, so the load gives up after this.
const RECAPTCHA_LOAD_TIMEOUT_MS = 10_000;

let scriptPromise: Promise<Recaptcha> | undefined;

function loadRecaptcha(siteKey: string): Promise<Recaptcha> {
  scriptPromise ??= new Promise((resolve, reject) => {
    const fail = () => {
      clearTimeout(timer);
      scriptPromise = undefined;
      reject(new Error("reCAPTCHA did not load"));
    };
    const timer = setTimeout(fail, RECAPTCHA_LOAD_TIMEOUT_MS);
    const whenReady = () => {
      const recaptcha = window.grecaptcha?.enterprise;
      if (recaptcha) {
        recaptcha.ready(() => {
          clearTimeout(timer);
          resolve(recaptcha);
        });
      } else {
        fail();
      }
    };
    if (window.grecaptcha?.enterprise) {
      whenReady();
      return;
    }
    const script = document.createElement("script");
    script.src = `${RECAPTCHA_SCRIPT}?render=${encodeURIComponent(siteKey)}`;
    script.async = true;
    script.onload = whenReady;
    script.onerror = fail;
    document.head.appendChild(script);
  });
  return scriptPromise;
}

const LOAD_ERROR = "Failed to subscribe. Please try again later.";

const BOT_CHECK_ERROR =
  "We couldn't verify you're human. Refresh and try again.";
const RATE_LIMIT_ERROR = "Too many attempts. Try again in a few minutes.";

type Status =
  | { kind: "idle" }
  | { kind: "sending" }
  | { kind: "sent" }
  | { kind: "error"; message: string };

/** With onSent, the caller shows the sent state in place of the form's own. */
export default function SubscribeForm({
  className,
  onSent,
}: {
  className?: string;
  onSent?: (email: string) => void;
}) {
  const siteKey = recaptchaSiteKey();
  const [email, setEmail] = useState("");
  const [status, setStatus] = useState<Status>({ kind: "idle" });
  const emailId = useId();
  const blogSection = deriveBlogSection(usePathname());

  // reCAPTCHA scores how the visitor uses the page before they submit, so the
  // script loads with the page. If it fails to load, submit() loads it again
  // and shows an error only if that fails too.
  useEffect(() => {
    if (siteKey) {
      loadRecaptcha(siteKey).catch(() => {});
    }
  }, [siteKey]);

  if (!siteKey) {
    return null;
  }

  function trackFailure(reason: string) {
    track("newsletter_subscription_request_failed", {
      blog_section: blogSection,
      reason,
    });
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setStatus({ kind: "sending" });
    track("newsletter_subscription_requested", { blog_section: blogSection });
    let token: string;
    try {
      const recaptcha = await loadRecaptcha(siteKey);
      token = await recaptcha.execute(siteKey, { action: RECAPTCHA_ACTION });
    } catch {
      setStatus({ kind: "error", message: LOAD_ERROR });
      trackFailure("unexpected_error");
      return;
    }
    try {
      const res = await fetch("/newsletters/subscribe", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-Recaptcha-Token": token,
        },
        body: JSON.stringify({ email }),
      });
      if (res.ok) {
        setStatus({ kind: "sent" });
        onSent?.(email);
        track("newsletter_confirmation_email_sent", {
          blog_section: blogSection,
        });
        return;
      }
      trackFailure(SUBSCRIBE_FAILURE_REASONS[res.status] ?? "unexpected_error");
      // Cloud Armor answers these two before the request reaches the newsletter
      // service, so their bodies carry no error message.
      if (res.status === 403) {
        setStatus({ kind: "error", message: BOT_CHECK_ERROR });
        return;
      }
      if (res.status === 429) {
        setStatus({ kind: "error", message: RATE_LIMIT_ERROR });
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
      trackFailure("unexpected_error");
    }
  }

  const form =
    status.kind === "sent" ? (
      <p
        role="status"
        className="text-fd-foreground flex items-center gap-2 text-sm"
      >
        <MailCheck className="text-primary size-4 shrink-0" aria-hidden />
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
            disabled={status.kind === "sending"}
            className="h-10 pl-9"
          />
        </div>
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
    <div className={cn("flex w-full max-w-md flex-col gap-1.5", className)}>
      {form}
      {status.kind === "error" && (
        <p role="alert" className="text-destructive text-sm">
          {status.message}
        </p>
      )}
    </div>
  );
}

// Google allows hiding the reCAPTCHA badge when the page says it uses
// reCAPTCHA, so the text next to every subscribe form ends with this.
export const RECAPTCHA_DISCLOSURE = "The form is protected by reCAPTCHA.";
