import { createHash, createHmac, timingSafeEqual } from "crypto";
import { secretFromEnvOrFile } from "@/app/utils/secret_key";

// Server-side helpers for the blog newsletter's double opt-in signup.
//
// 1. The blog form posts an email and a Cloudflare Turnstile token to
//    /newsletter/subscribe, which checks the token and emails a confirm link
//    through Resend. Nothing is stored yet.
// 2. The link opens /newsletter/confirm. Its button posts the signed token to
//    /newsletter/verify, which creates the Resend contact.
//
// The confirm page needs a click because mail scanners open links in emails,
// and a GET that subscribed would subscribe every scanned address.
//
// Enabled only when RESEND_API_KEY and TURNSTILE_SECRET_KEY (env or secret
// file), TURNSTILE_SITE_KEY, NEWSLETTER_FROM, NEXT_PUBLIC_SITE_URL,
// RESEND_NEWSLETTER_SEGMENT_ID and RESEND_NEWSLETTER_TOPIC_ID are all set.
// Self-hosted installs leave them unset, so the form never shows.
//
// The segment holds everyone who confirmed a signup, and contacts stay in it
// after unsubscribing. Resend sends a broadcast only to a segment. The topic
// records whether the reader wants the newsletter now. Create it with
// default_subscription "opt_out", so only contacts who confirmed get it.

const RESEND_API = "https://api.resend.com";
const TURNSTILE_VERIFY_URL =
  "https://challenges.cloudflare.com/turnstile/v0/siteverify";
export const TURNSTILE_ACTION = "newsletter";
const DAY_MS = 24 * 60 * 60 * 1000;
// A link stays valid for the rest of the day it was sent plus two more days.
const TOKEN_DAYS = 3;

export interface NewsletterConfig {
  resendApiKey: string;
  turnstileSecretKey: string;
  turnstileSiteKey: string;
  from: string;
  siteUrl: string;
  segmentId: string;
  topicId: string;
}

/** Reads the config, or returns null when the newsletter is not set up. */
export function newsletterConfig(): NewsletterConfig | null {
  const config = {
    resendApiKey: secretFromEnvOrFile("RESEND_API_KEY"),
    turnstileSecretKey: secretFromEnvOrFile("TURNSTILE_SECRET_KEY"),
    turnstileSiteKey: process.env.TURNSTILE_SITE_KEY?.trim() ?? "",
    from: process.env.NEWSLETTER_FROM?.trim() ?? "",
    // The confirm link is built from the configured site URL, never from the
    // request's Host header, so a forged header can't point it elsewhere.
    siteUrl: process.env.NEXT_PUBLIC_SITE_URL?.trim().replace(/\/+$/, "") ?? "",
    segmentId: process.env.RESEND_NEWSLETTER_SEGMENT_ID?.trim() ?? "",
    topicId: process.env.RESEND_NEWSLETTER_TOPIC_ID?.trim() ?? "",
  };
  const required = [
    config.resendApiKey,
    config.turnstileSecretKey,
    config.turnstileSiteKey,
    config.from,
    config.siteUrl,
    config.segmentId,
    config.topicId,
  ];
  return required.every(Boolean) ? config : null;
}

/** Trims and lowercases an email, or returns null when it isn't one. */
export function normalizeEmail(value: unknown): string | null {
  if (typeof value !== "string") {
    return null;
  }
  const email = value.trim().toLowerCase();
  if (email.length > 254 || !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) {
    return null;
  }
  return email;
}

// The signing key is derived from the Resend key so there is no extra secret
// to manage. Rotating the Resend key voids links that are still unclicked.
function signingKey(config: NewsletterConfig): Buffer {
  return createHmac("sha256", config.resendApiKey)
    .update("newsletter-confirm-v1")
    .digest();
}

function sign(payload: string, config: NewsletterConfig): string {
  return createHmac("sha256", signingKey(config))
    .update(payload)
    .digest("base64url");
}

/**
 * Makes the confirm token for an email. The expiry is rounded to a day, so
 * one address gets the same token, and the same email body, all day long.
 * That lets Resend's idempotency key drop repeat sends.
 */
export function createConfirmToken(
  email: string,
  config: NewsletterConfig,
  now = Date.now(),
): string {
  const startOfDay = Math.floor(now / DAY_MS) * DAY_MS;
  const expiresAt = startOfDay + TOKEN_DAYS * DAY_MS;
  const payload = Buffer.from(
    JSON.stringify({ e: email, x: expiresAt }),
  ).toString("base64url");
  return `${payload}.${sign(payload, config)}`;
}

/** Returns the email a token was made for, or null if it's forged or expired. */
export function verifyConfirmToken(
  token: unknown,
  config: NewsletterConfig,
  now = Date.now(),
): string | null {
  if (typeof token !== "string" || token.length > 1024) {
    return null;
  }
  const [payload, signature, extra] = token.split(".");
  if (!payload || !signature || extra !== undefined) {
    return null;
  }
  const expected = Buffer.from(sign(payload, config));
  const given = Buffer.from(signature);
  if (expected.length !== given.length || !timingSafeEqual(expected, given)) {
    return null;
  }
  try {
    const { e, x } = JSON.parse(Buffer.from(payload, "base64url").toString());
    if (typeof x !== "number" || x <= now) {
      return null;
    }
    return normalizeEmail(e);
  } catch {
    return null;
  }
}

/** Asks Cloudflare whether a Turnstile token is real and meant for this form. */
export async function verifyTurnstile(
  token: unknown,
  ip: string | null,
  config: NewsletterConfig,
): Promise<boolean> {
  if (typeof token !== "string" || token === "" || token.length > 2048) {
    return false;
  }
  const body = new URLSearchParams({
    secret: config.turnstileSecretKey,
    response: token,
  });
  if (ip) {
    body.set("remoteip", ip);
  }
  try {
    const res = await fetch(TURNSTILE_VERIFY_URL, { method: "POST", body });
    if (!res.ok) {
      return false;
    }
    const result = await res.json();
    // Cloudflare's test secret keys answer without an action, while real
    // keys always include it. A token from another widget is refused.
    return (
      result.success === true &&
      (result.action === undefined || result.action === TURNSTILE_ACTION)
    );
  } catch {
    return false;
  }
}

function resend(
  path: string,
  init: { method: string; body?: unknown; idempotencyKey?: string },
  config: NewsletterConfig,
): Promise<Response> {
  const headers: Record<string, string> = {
    Authorization: `Bearer ${config.resendApiKey}`,
    "Content-Type": "application/json",
    // Resend refuses requests without a User-Agent.
    "User-Agent": "measure-dashboard",
  };
  if (init.idempotencyKey) {
    headers["Idempotency-Key"] = init.idempotencyKey;
  }
  return fetch(`${RESEND_API}${path}`, {
    method: init.method,
    headers,
    body: init.body === undefined ? undefined : JSON.stringify(init.body),
  });
}

function escapeHtml(value: string): string {
  return value
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

/**
 * Emails the confirm link. Returns true when Resend accepted it, or had
 * already accepted the same email today.
 */
export async function sendConfirmEmail(
  email: string,
  config: NewsletterConfig,
  now = Date.now(),
): Promise<boolean> {
  const token = createConfirmToken(email, config, now);
  const link = `${config.siteUrl}/newsletter/confirm?token=${encodeURIComponent(token)}`;
  const day = new Date(now).toISOString().slice(0, 10);
  const idempotencyKey = `newsletter-confirm-${createHash("sha256")
    .update(`${email}:${day}`)
    .digest("hex")}`;

  const res = await resend(
    "/emails",
    {
      method: "POST",
      idempotencyKey,
      body: {
        from: config.from,
        to: email,
        subject: "Confirm your subscription",
        text: [
          "Confirm your subscription",
          "",
          "Thanks for subscribing to the monthly newsletter from Measure. Confirm your email address to start getting it.",
          "",
          `Confirm Subscription: ${link}`,
          "",
          "This link is valid for 2 days. If you didn't subscribe, ignore this email.",
        ].join("\n"),
        html: confirmEmailHtml(link),
      },
    },
    config,
  );
  // 409 means the same idempotency key is in flight or was used with a
  // different body. Either way an email for this address is already going.
  return res.ok || res.status === 409;
}

// Inbox lists show this line after the subject. Without it they show the
// heading, which repeats the subject.
const CONFIRM_EMAIL_PREVIEW =
  "Thanks for subscribing to the monthly newsletter from Measure.";

// confirmEmailHtml uses the layout of RenderEmailBody and MessageContent in
// backend/libs/email/email.go, so the newsletter confirmation looks like the
// sign-up and team emails. Keep the markup in step with that file.
function confirmEmailHtml(link: string): string {
  const title = "Confirm your subscription";
  const ctaText = "Confirm Subscription";
  const ctaUrl = escapeHtml(link);
  const content = `
            <!-- Message -->
            <div style="margin-bottom: 32px; font-size: 16px; line-height: 1.6; color: #4a5568;">
                Thanks for subscribing to the monthly newsletter from Measure. Confirm your email address to start getting it.<br/><br/>This link is valid for <b>2 days</b>. If you didn't subscribe, ignore this email.
            </div>`;
  return `
<!DOCTYPE html>
<html>
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <meta name="color-scheme" content="light dark">
    <meta name="supported-color-schemes" content="light dark">
    <link href="https://fonts.googleapis.com/css2?family=Josefin+Sans:wght@400;600&family=Space+Mono:wght@400;700&display=swap" rel="stylesheet">
    <style>
        :root { color-scheme: light dark; supported-color-schemes: light dark; }
        /* Every colour in this email is a hardcoded light one, but declaring
           dark support above makes a dark-mode browser pick its dark highlight
           for selected text, which reads as grey on the white panels, so we set
           our own selection colour here. */
        ::selection { background-color: #000000; color: #ffffff; }
        ::-moz-selection { background-color: #000000; color: #ffffff; }
    </style>
    <title>${title}</title>
</head>
<body style="margin: 0; padding: 0; font-family: 'Space Mono', monospace; line-height: 1.6; color: #333; background-color: #f8f9fa;">
    <!-- Preview text: hidden, and padded so the body doesn't follow it in the inbox list -->
    <div style="display: none; max-height: 0; overflow: hidden; mso-hide: all;">${CONFIRM_EMAIL_PREVIEW}${"&#8204;&nbsp;".repeat(80)}</div>
    <div style="max-width: 600px; margin: 0 auto; background-color: #ffffff; box-shadow: 0 2px 10px rgba(0, 0, 0, 0.1);">
        <!-- Header -->
        <table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%" style="background-color: #000000;">
            <tr>
                <td style="padding: 20px;">
                    <h1 style="margin: 0; padding: 0; font-size: 20px; line-height: 32px; font-weight: 600; letter-spacing: -0.5px; font-family: 'Josefin Sans', sans-serif; color: #ffffff;">${title}</h1>
                </td>
            </tr>
        </table>

        <!-- Content -->
        <div style="padding: 40px 30px;">${content}

            <!-- CTA Button -->
            <div style="text-align: center; margin: 32px 0;">
                <a href="${ctaUrl}" style="display: inline-block; background-color: #000000; color: #ffffff; text-decoration: none; padding: 12px 24px; border-radius: 6px; font-weight: 500; font-size: 16px; transition: background-color 0.2s ease; font-family: 'Josefin Sans', sans-serif;">
                    ${ctaText}
                </a>
            </div>
        </div>

        <!-- Footer -->
        <div style="background-color: #f8f9fa; padding: 20px 30px; border-top: 1px solid #e2e8f0; text-align: center;">
            <table role="presentation" cellpadding="0" cellspacing="0" border="0" align="center" style="margin: 0 auto;">
                <tr>
                    <td valign="middle" style="vertical-align: middle; padding-right: 16px;">
                        <!-- 60px keeps the logo above Gmail dark mode's small-image inversion threshold; increase if logos invert in dark mode -->
                        <img src="https://measure.sh/images/measure_logo.png" alt="measure" width="60" height="60" style="display: block; height: 60px; width: 60px; border: 0;">
                    </td>
                    <td valign="middle" style="vertical-align: middle; text-align: left;">
                        <p style="margin: 0; font-size: 14px; color: #718096;">
                            This notification was sent from <a href="https://measure.sh" style="text-decoration: none; color: inherit; cursor: pointer;"><strong>measure.sh</strong></a>
                        </p>
                        <p style="margin: 4px 0 0 0; font-size: 12px; color: #a0aec0;">
                            Mobile apps break, get to the root cause faster
                        </p>
                    </td>
                </tr>
            </table>
        </div>
    </div>
</body>
</html>`;
}

/**
 * Adds a confirmed email to the newsletter segment and opts it in to the
 * topic. Resend's create call also updates an existing
 * contact, so someone who unsubscribed and signs up again is subscribed again.
 */
export async function subscribeContact(
  email: string,
  config: NewsletterConfig,
): Promise<boolean> {
  const res = await resend(
    "/contacts",
    {
      method: "POST",
      body: {
        email,
        unsubscribed: false,
        segments: [{ id: config.segmentId }],
        topics: [{ id: config.topicId, subscription: "opt_in" }],
      },
    },
    config,
  );
  return res.ok;
}

/** Best guess at the caller's IP, from the proxy headers. */
export function clientIp(request: Request): string | null {
  return (
    request.headers.get("x-forwarded-for")?.split(",")[0].trim() ||
    request.headers.get("x-real-ip") ||
    null
  );
}

/**
 * In-memory sliding-window limiter keyed by IP. Resets when the process
 * restarts, which is fine for slowing down a single noisy client.
 */
export function createRateLimiter(limit: number, windowMs: number) {
  const log = new Map<string, number[]>();
  return function isLimited(key: string, now = Date.now()): boolean {
    const recent = (log.get(key) ?? []).filter((at) => now - at < windowMs);
    const limited = recent.length >= limit;
    if (!limited) {
      recent.push(now);
    }
    log.set(key, recent);
    if (log.size > 10_000) {
      log.clear();
    }
    return limited;
  };
}
