import { isCloud } from "@/app/utils/env_utils";

/**
 * The reCAPTCHA site key, or "" on self-hosted builds and builds without the
 * key. Next.js inlines NEXT_PUBLIC_ values at build time, so features that
 * need a token stay hidden on those builds.
 */
export function recaptchaSiteKey(): string {
  if (!isCloud()) {
    return "";
  }
  return process.env.NEXT_PUBLIC_RECAPTCHA_SITE_KEY?.trim() ?? "";
}
