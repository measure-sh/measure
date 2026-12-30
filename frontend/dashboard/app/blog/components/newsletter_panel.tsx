"use client";

import { MailCheck } from "lucide-react";
import { useState } from "react";
import { recaptchaSiteKey } from "@/app/utils/recaptcha";
import SubscribeForm, { RECAPTCHA_DISCLOSURE } from "./subscribe_form";

export default function NewsletterPanel() {
  const [sentTo, setSentTo] = useState<string | null>(null);

  if (recaptchaSiteKey() === "") {
    return null;
  }

  return (
    <section
      aria-labelledby="newsletter-panel-title"
      className="bg-fd-card rounded-xl border p-6 md:col-span-2 md:my-4 md:p-10"
    >
      {sentTo ? (
        <div
          role="status"
          className="flex flex-col items-center gap-2 text-center"
        >
          <MailCheck className="text-primary mb-2 size-6" aria-hidden />
          <h2
            id="newsletter-panel-title"
            className="text-2xl font-semibold tracking-tight"
          >
            Check your inbox
          </h2>
          <p className="text-fd-muted-foreground">
            Click the link we sent to{" "}
            <span className="text-fd-foreground font-medium">{sentTo}</span> to
            confirm your subscription.
          </p>
        </div>
      ) : (
        <div className="grid gap-6 md:grid-cols-2 md:items-center md:gap-10">
          <div className="flex flex-col gap-2">
            <h2
              id="newsletter-panel-title"
              className="text-xl font-semibold tracking-tight"
            >
              Subscribe to our newsletter
            </h2>
            <p className="text-fd-muted-foreground">
              Get new posts and what we&apos;re building, straight to your
              inbox. {RECAPTCHA_DISCLOSURE}
            </p>
          </div>
          <SubscribeForm onSent={setSentTo} />
        </div>
      )}
    </section>
  );
}
