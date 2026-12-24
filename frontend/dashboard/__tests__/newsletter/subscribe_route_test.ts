/** @jest-environment node */
/**
 * Pins the signup step of the newsletter double opt-in: the probe hides the
 * form when unconfigured, and nothing is emailed until the honeypot, email,
 * Turnstile and rate limit checks pass.
 */
import { afterEach, beforeEach, describe, expect, it } from "@jest/globals";

const ENV = {
  RESEND_API_KEY: "re_test",
  TURNSTILE_SECRET_KEY: "ts_secret",
  TURNSTILE_SITE_KEY: "ts_site",
  NEWSLETTER_FROM: "Measure <newsletter@measure.sh>",
  NEXT_PUBLIC_SITE_URL: "https://measure.sh",
  RESEND_NEWSLETTER_SEGMENT_ID: "seg_1",
  RESEND_NEWSLETTER_TOPIC_ID: "topic_1",
};

const saved = Object.fromEntries(
  Object.keys(ENV).map((k) => [k, process.env[k]]),
);
const fetchMock = jest.fn() as jest.MockedFunction<typeof fetch>;

// Each test loads the route fresh, so its rate limiter starts empty.
function loadRoute(): typeof import("@/app/newsletter/subscribe/route") {
  let route!: typeof import("@/app/newsletter/subscribe/route");
  jest.isolateModules(() => {
    route = require("@/app/newsletter/subscribe/route");
  });
  return route;
}

function post(path: string, body: unknown, ip = "1.2.3.4") {
  return new Request(`https://measure.sh${path}`, {
    method: "POST",
    headers: { "content-type": "application/json", "x-forwarded-for": ip },
    body: typeof body === "string" ? body : JSON.stringify(body),
  });
}

function turnstileOk() {
  return Response.json({ success: true, action: "newsletter" });
}

beforeEach(() => {
  Object.assign(process.env, ENV);
  fetchMock.mockReset();
  globalThis.fetch = fetchMock;
});

afterEach(() => {
  for (const [k, v] of Object.entries(saved)) {
    if (v === undefined) delete process.env[k];
    else process.env[k] = v;
  }
});

describe("/newsletter/subscribe", () => {
  it("probe returns the site key when configured", async () => {
    const res = await loadRoute().GET();
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ turnstileSiteKey: "ts_site" });
  });

  it("probe and POST 404 when not configured", async () => {
    delete process.env.RESEND_API_KEY;
    const subscribe = loadRoute();
    expect((await subscribe.GET()).status).toBe(404);
    expect(
      (await subscribe.POST(post("/newsletter/subscribe", {}))).status,
    ).toBe(404);
  });

  it("checks Turnstile, then sends the confirm email", async () => {
    fetchMock
      .mockResolvedValueOnce(turnstileOk())
      .mockResolvedValueOnce(Response.json({ id: "email_1" }));
    const res = await loadRoute().POST(
      post("/newsletter/subscribe", {
        email: "Dev@Example.com",
        turnstileToken: "tok",
      }),
    );
    expect(res.status).toBe(200);
    expect(String(fetchMock.mock.calls[0][0])).toContain(
      "challenges.cloudflare.com",
    );
    expect(String(fetchMock.mock.calls[1][0])).toBe(
      "https://api.resend.com/emails",
    );
    expect(JSON.parse(fetchMock.mock.calls[1][1]!.body as string).to).toBe(
      "dev@example.com",
    );
  });

  it("quietly drops honeypot submissions", async () => {
    const res = await loadRoute().POST(
      post("/newsletter/subscribe", {
        email: "bot@example.com",
        website: "spam.example",
        turnstileToken: "tok",
      }),
    );
    expect(res.status).toBe(200);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("rejects bad emails and bad JSON before calling anyone", async () => {
    const subscribe = loadRoute();
    expect(
      (await subscribe.POST(post("/newsletter/subscribe", { email: "nope" })))
        .status,
    ).toBe(400);
    expect(
      (await subscribe.POST(post("/newsletter/subscribe", "{"))).status,
    ).toBe(400);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("refuses when Turnstile fails and sends nothing", async () => {
    fetchMock.mockResolvedValueOnce(Response.json({ success: false }));
    const res = await loadRoute().POST(
      post("/newsletter/subscribe", {
        email: "dev@example.com",
        turnstileToken: "bad",
      }),
    );
    expect(res.status).toBe(403);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("returns 502 when Resend fails", async () => {
    fetchMock
      .mockResolvedValueOnce(turnstileOk())
      .mockResolvedValueOnce(new Response(null, { status: 500 }));
    const res = await loadRoute().POST(
      post("/newsletter/subscribe", {
        email: "dev@example.com",
        turnstileToken: "tok",
      }),
    );
    expect(res.status).toBe(502);
  });

  it("rate limits each IP after five attempts", async () => {
    const subscribe = loadRoute();
    for (let i = 0; i < 5; i++) {
      await subscribe.POST(post("/newsletter/subscribe", { email: "nope" }));
    }
    const limited = await subscribe.POST(
      post("/newsletter/subscribe", { email: "nope" }),
    );
    expect(limited.status).toBe(429);
    const otherIp = await subscribe.POST(
      post("/newsletter/subscribe", { email: "nope" }, "5.6.7.8"),
    );
    expect(otherIp.status).toBe(400);
  });
});
