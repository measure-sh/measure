import Link from "next/link";
import SubscribeForm, { NewsletterPitch } from "./subscribe_form";

/** End-of-post footer: a thanks note and the newsletter signup. */
export default function PostFooter() {
  return (
    <footer className="mt-12 flex flex-col gap-4 border-t pt-8 pb-4">
      <p className="text-fd-muted-foreground">
        Thanks for reading!{" "}
        <Link href="/" className="text-fd-foreground underline">
          Measure
        </Link>{" "}
        helps mobile developers monitor and fix bugs, crashes and performance
        issues.
        <NewsletterPitch>
          {" "}
          Get the monthly newsletter: one email a month, unsubscribe any time.
        </NewsletterPitch>
      </p>
      <SubscribeForm />
    </footer>
  );
}
