/** @jest-environment node */
/**
 * Pins the confirm step of the newsletter double opt-in: only a validly
 * signed token creates a Resend contact.
 */
import { afterEach, beforeEach, describe, expect, it } from "@jest/globals";
import * as route from "@/app/newsletter/verify/route";
import { createConfirmToken, newsletterConfig } from "@/app/utils/newsletter";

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

function post(path: string, body: unknown) {
  return new Request(`https://measure.sh${path}`, {
    method: "POST",
    headers: {
      "content-type": "application/json",
      "x-forwarded-for": "1.2.3.4",
    },
    body: typeof body === "string" ? body : JSON.stringify(body),
  });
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

describe("/newsletter/verify", () => {
  it("subscribes the email in a valid token", async () => {
    fetchMock.mockResolvedValue(Response.json({ id: "c_1" }));
    const token = createConfirmToken("dev@example.com", newsletterConfig()!);
    const res = await route.POST(post("/newsletter/verify", { token }));
    expect(res.status).toBe(200);
    expect(String(fetchMock.mock.calls[0][0])).toBe(
      "https://api.resend.com/contacts",
    );
    expect(JSON.parse(fetchMock.mock.calls[0][1]!.body as string).email).toBe(
      "dev@example.com",
    );
  });

  it("rejects an invalid token without calling Resend", async () => {
    const res = await route.POST(
      post("/newsletter/verify", { token: "forged.token" }),
    );
    expect(res.status).toBe(400);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("returns 502 when Resend fails", async () => {
    fetchMock.mockResolvedValue(new Response(null, { status: 500 }));
    const token = createConfirmToken("dev@example.com", newsletterConfig()!);
    const res = await route.POST(post("/newsletter/verify", { token }));
    expect(res.status).toBe(502);
  });
});
