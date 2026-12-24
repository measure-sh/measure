"use client";

import { Button } from "@/app/components/button";
import { track } from "@/app/utils/analytics/track";
import { underlineLinkStyle } from "@/app/utils/shared_styles";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useState } from "react";

type Status =
  | { kind: "idle" }
  | { kind: "confirming" }
  | { kind: "done" }
  | { kind: "error"; message: string };

/**
 * The page the confirm email links to. Subscribing takes a click, not just
 * the visit, because mail scanners open every link in an email.
 */
export default function ConfirmSubscription() {
  const token = useSearchParams().get("token") ?? "";
  const [status, setStatus] = useState<Status>({ kind: "idle" });

  async function confirm() {
    setStatus({ kind: "confirming" });
    try {
      const res = await fetch("/newsletter/verify", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ token }),
      });
      if (res.ok) {
        setStatus({ kind: "done" });
        track("newsletter_subscription_confirmed");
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
    }
  }

  if (!token) {
    return (
      <>
        <h1 className="font-display text-center text-xl">
          Confirm your subscription
        </h1>
        <p className="font-body text-muted-foreground text-center text-sm">
          Open the confirmation link from your email to finish subscribing.
        </p>
        <BlogLink />
      </>
    );
  }

  if (status.kind === "done") {
    return (
      <>
        <h1 className="font-display text-center text-xl">
          You&apos;re subscribed
        </h1>
        <p className="font-body text-muted-foreground text-center text-sm">
          The next newsletter will land in your inbox. Every email has a link to
          unsubscribe.
        </p>
        <BlogLink />
      </>
    );
  }

  return (
    <>
      <h1 className="font-display text-center text-xl">
        Confirm your subscription
      </h1>
      <p className="font-body text-muted-foreground text-center text-sm">
        Confirm to get the monthly newsletter from Measure.
      </p>
      <Button
        type="button"
        variant="outline"
        size="lg"
        onClick={confirm}
        loading={status.kind === "confirming"}
        disabled={status.kind === "confirming"}
        className="font-display border-border w-full justify-center border-2"
      >
        Confirm subscription
      </Button>
      {status.kind === "error" && (
        <p
          role="alert"
          className="font-display text-center text-sm text-red-600"
        >
          {status.message}
        </p>
      )}
    </>
  );
}

function BlogLink() {
  return (
    <p className="font-body text-center text-sm">
      <Link href="/blog" className={underlineLinkStyle}>
        Back to the blog
      </Link>
    </p>
  );
}
