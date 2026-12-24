/**
 * Pins the newsletter helpers: a confirm token can't be forged or moved to
 * another email, and one token serves a whole day so Resend drops repeat
 * sends.
 */
import { afterEach, beforeEach, describe, expect, it } from "@jest/globals";
import {
  createConfirmToken,
  createRateLimiter,
  NewsletterConfig,
  newsletterConfig,
  normalizeEmail,
  sendConfirmEmail,
  subscribeContact,
  verifyConfirmToken,
  verifyTurnstile,
} from "@/app/utils/newsletter";

const config: NewsletterConfig = {
  resendApiKey: "re_test",
  turnstileSecretKey: "ts_secret",
  turnstileSiteKey: "ts_site",
  from: "Measure <newsletter@measure.sh>",
  siteUrl: "https://measure.sh",
  segmentId: "seg_1",
  topicId: "topic_1",
};

const DAY = 24 * 60 * 60 * 1000;
const NOON = Date.UTC(2026, 11, 23, 12);

describe("newsletterConfig", () => {
  const keys = [
    "RESEND_API_KEY",
    "TURNSTILE_SECRET_KEY",
    "TURNSTILE_SITE_KEY",
    "NEWSLETTER_FROM",
    "NEXT_PUBLIC_SITE_URL",
    "RESEND_NEWSLETTER_SEGMENT_ID",
    "RESEND_NEWSLETTER_TOPIC_ID",
  ];
  const saved = Object.fromEntries(keys.map((k) => [k, process.env[k]]));

  afterEach(() => {
    for (const k of keys) {
      if (saved[k] === undefined) delete process.env[k];
      else process.env[k] = saved[k];
    }
  });

  it("is null unless every required value is set", () => {
    for (const k of keys) delete process.env[k];
    expect(newsletterConfig()).toBeNull();

    process.env.RESEND_API_KEY = "re";
    process.env.TURNSTILE_SECRET_KEY = "s";
    process.env.TURNSTILE_SITE_KEY = "k";
    process.env.NEWSLETTER_FROM = "a@b.co";
    expect(newsletterConfig()).toBeNull();

    process.env.NEXT_PUBLIC_SITE_URL = "https://measure.sh/";
    expect(newsletterConfig()).toBeNull();

    process.env.RESEND_NEWSLETTER_TOPIC_ID = "topic_1";
    expect(newsletterConfig()).toBeNull();

    process.env.RESEND_NEWSLETTER_SEGMENT_ID = "seg_1";
    expect(newsletterConfig()?.siteUrl).toBe("https://measure.sh");
  });
});

describe("normalizeEmail", () => {
  it("trims and lowercases", () => {
    expect(normalizeEmail("  Dev@Example.COM ")).toBe("dev@example.com");
  });

  it.each([
    undefined,
    42,
    "",
    "nope",
    "a@b",
    "a b@c.co",
    "x".repeat(250) + "@a.co",
  ])("rejects %p", (value) => {
    expect(normalizeEmail(value)).toBeNull();
  });
});

describe("confirm tokens", () => {
  it("round-trips the email", () => {
    const token = createConfirmToken("dev@example.com", config, NOON);
    expect(verifyConfirmToken(token, config, NOON)).toBe("dev@example.com");
  });

  it("is the same all day, so repeat sends are identical", () => {
    const morning = createConfirmToken(
      "dev@example.com",
      config,
      NOON - 11 * 3600_000,
    );
    expect(createConfirmToken("dev@example.com", config, NOON)).toBe(morning);
  });

  it("expires at the end of the second day after sending", () => {
    const token = createConfirmToken("dev@example.com", config, NOON);
    const startOfDay = Date.UTC(2026, 11, 23);
    expect(verifyConfirmToken(token, config, startOfDay + 3 * DAY - 1)).toBe(
      "dev@example.com",
    );
    expect(verifyConfirmToken(token, config, startOfDay + 3 * DAY)).toBeNull();
  });

  it("rejects a token signed with another key", () => {
    const token = createConfirmToken("dev@example.com", config, NOON);
    expect(
      verifyConfirmToken(token, { ...config, resendApiKey: "re_other" }, NOON),
    ).toBeNull();
  });

  it("rejects a token whose email was swapped", () => {
    const [, signature] = createConfirmToken(
      "dev@example.com",
      config,
      NOON,
    ).split(".");
    const payload = Buffer.from(
      JSON.stringify({ e: "victim@example.com", x: NOON + DAY }),
    ).toString("base64url");
    expect(
      verifyConfirmToken(`${payload}.${signature}`, config, NOON),
    ).toBeNull();
  });

  it.each([undefined, "", "abc", "a.b.c", "x".repeat(2000)])(
    "rejects %p",
    (token) => {
      expect(verifyConfirmToken(token, config, NOON)).toBeNull();
    },
  );
});

describe("createRateLimiter", () => {
  it("allows the limit per window, then blocks until it slides", () => {
    const limited = createRateLimiter(2, 1000);
    expect(limited("ip", 0)).toBe(false);
    expect(limited("ip", 10)).toBe(false);
    expect(limited("ip", 20)).toBe(true);
    expect(limited("other", 20)).toBe(false);
    expect(limited("ip", 1001)).toBe(false);
  });
});

describe("Resend and Turnstile calls", () => {
  const fetchMock = jest.fn() as jest.MockedFunction<typeof fetch>;

  beforeEach(() => {
    fetchMock.mockReset();
    globalThis.fetch = fetchMock;
  });

  function call(i: number) {
    const [url, init] = fetchMock.mock.calls[i];
    return {
      url: String(url),
      method: init?.method,
      headers: init?.headers as Record<string, string>,
      body: typeof init?.body === "string" ? JSON.parse(init.body) : init?.body,
    };
  }

  it("accepts a Turnstile token only for the newsletter action", async () => {
    fetchMock.mockResolvedValueOnce(
      Response.json({ success: true, action: "newsletter" }),
    );
    expect(await verifyTurnstile("tok", "1.2.3.4", config)).toBe(true);
    const body = call(0).body as URLSearchParams;
    expect(body.get("secret")).toBe("ts_secret");
    expect(body.get("remoteip")).toBe("1.2.3.4");

    fetchMock.mockResolvedValueOnce(
      Response.json({ success: true, action: "login" }),
    );
    expect(await verifyTurnstile("tok", null, config)).toBe(false);
    expect(await verifyTurnstile("", null, config)).toBe(false);

    // Cloudflare's test secret keys succeed without an action.
    fetchMock.mockResolvedValueOnce(Response.json({ success: true }));
    expect(await verifyTurnstile("XXXX.DUMMY.TOKEN.XXXX", null, config)).toBe(
      true,
    );
    expect(fetchMock).toHaveBeenCalledTimes(3);
  });

  it("sends the confirm email with a per-day idempotency key", async () => {
    fetchMock.mockResolvedValue(Response.json({ id: "email_1" }));
    expect(await sendConfirmEmail("dev@example.com", config, NOON)).toBe(true);
    await sendConfirmEmail("dev@example.com", config, NOON + 3600_000);

    const first = call(0);
    expect(first.url).toBe("https://api.resend.com/emails");
    expect(first.headers.Authorization).toBe("Bearer re_test");
    expect(first.headers["User-Agent"]).toBeTruthy();
    expect(first.body.to).toBe("dev@example.com");
    expect(first.body.html).toContain(
      "https://measure.sh/newsletter/confirm?token=",
    );
    expect(call(1).headers["Idempotency-Key"]).toBe(
      first.headers["Idempotency-Key"],
    );
    expect(call(1).body).toEqual(first.body);
  });

  it("treats an idempotency conflict as already sent", async () => {
    fetchMock.mockResolvedValue(new Response(null, { status: 409 }));
    expect(await sendConfirmEmail("dev@example.com", config, NOON)).toBe(true);
    fetchMock.mockResolvedValue(new Response(null, { status: 500 }));
    expect(await sendConfirmEmail("dev@example.com", config, NOON)).toBe(false);
  });

  it("creates a contact with the segment and topic", async () => {
    fetchMock.mockResolvedValue(Response.json({ id: "c_1" }));
    expect(await subscribeContact("dev@example.com", config)).toBe(true);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(call(0).body).toEqual({
      email: "dev@example.com",
      unsubscribed: false,
      segments: [{ id: "seg_1" }],
      topics: [{ id: "topic_1", subscription: "opt_in" }],
    });
  });

  it("reports failure when Resend refuses the contact", async () => {
    fetchMock.mockResolvedValue(new Response(null, { status: 422 }));
    expect(await subscribeContact("dev@example.com", config)).toBe(false);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});
