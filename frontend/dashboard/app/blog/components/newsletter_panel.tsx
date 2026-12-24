"use client";

import { Mail, MailCheck } from "lucide-react";
import { useState } from "react";
import SubscribeForm, { NewsletterPitch } from "./subscribe_form";

/** Newsletter signup panel for the blog index. */
export default function NewsletterPanel() {
  const [sentTo, setSentTo] = useState<string | null>(null);

  return (
    <NewsletterPitch>
      <section
        aria-labelledby="newsletter-panel-title"
        className="bg-fd-card rounded-xl border p-6 md:my-4 md:p-10"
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
              We sent a confirmation link to{" "}
              <span className="text-fd-foreground font-medium">{sentTo}</span>.
              Click it to start getting the newsletter.
            </p>
          </div>
        ) : (
          <div className="grid gap-6 md:grid-cols-2 md:items-center md:gap-10">
            <div className="flex flex-col gap-2">
              <Mail className="text-primary mb-2 size-6" aria-hidden />
              <h2
                id="newsletter-panel-title"
                className="text-2xl font-semibold tracking-tight"
              >
                Get the monthly newsletter from Measure
              </h2>
              <p className="text-fd-muted-foreground">
                One email a month. Unsubscribe any time.
              </p>
            </div>
            <SubscribeForm onSent={setSentTo} />
          </div>
        )}
      </section>
    </NewsletterPitch>
  );
}
