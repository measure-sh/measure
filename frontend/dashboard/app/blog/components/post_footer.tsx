import Link from "next/link";
import { recaptchaSiteKey } from "@/app/utils/recaptcha";
import SubscribeForm, { RECAPTCHA_DISCLOSURE } from "./subscribe_form";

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
        {recaptchaSiteKey() !== "" && (
          <>
            {" "}
            Subscribe to our newsletter to get what we&apos;re building and new
            posts in your inbox. {RECAPTCHA_DISCLOSURE}
          </>
        )}
      </p>
      <SubscribeForm />
    </footer>
  );
}
