import { afterEach, beforeEach, describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import { fireEvent, render, screen } from "@testing-library/react";

jest.mock("@/app/utils/analytics/track", () => ({
  track: jest.fn(),
}));

jest.mock("next/navigation", () => ({
  __esModule: true,
  usePathname: () => "/blog/mobile-app-funnels",
}));

import { track } from "@/app/utils/analytics/track";
import SubscribeForm from "@/app/blog/components/subscribe_form";

const fetchMock = jest.fn() as jest.MockedFunction<typeof fetch>;
const recaptcha = {
  ready: jest.fn((callback: () => void) => callback()),
  execute: jest.fn(
    async (_siteKey: string, _options: { action: string }) => "rc-token",
  ),
};

const savedEnv = {
  NEXT_PUBLIC_IS_CLOUD: process.env.NEXT_PUBLIC_IS_CLOUD,
  NEXT_PUBLIC_RECAPTCHA_SITE_KEY: process.env.NEXT_PUBLIC_RECAPTCHA_SITE_KEY,
};

beforeEach(() => {
  jest.clearAllMocks();
  globalThis.fetch = fetchMock;
  window.grecaptcha = { enterprise: recaptcha };
  process.env.NEXT_PUBLIC_IS_CLOUD = "true";
  process.env.NEXT_PUBLIC_RECAPTCHA_SITE_KEY = "site-key";
});

afterEach(() => {
  for (const [k, v] of Object.entries(savedEnv)) {
    if (v === undefined) delete process.env[k];
    else process.env[k] = v;
  }
});

async function renderConfigured() {
  render(<SubscribeForm />);
  await screen.findByRole("button", { name: "Subscribe" });
}

describe("SubscribeForm", () => {
  it("renders nothing without a site key or off Measure Cloud", () => {
    delete process.env.NEXT_PUBLIC_RECAPTCHA_SITE_KEY;
    expect(render(<SubscribeForm />).container).toBeEmptyDOMElement();

    process.env.NEXT_PUBLIC_RECAPTCHA_SITE_KEY = "site-key";
    process.env.NEXT_PUBLIC_IS_CLOUD = "false";
    expect(render(<SubscribeForm />).container).toBeEmptyDOMElement();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("posts the email with the token header and asks the reader to check their inbox", async () => {
    await renderConfigured();
    fetchMock.mockResolvedValueOnce(Response.json({ ok: true }));

    fireEvent.change(screen.getByLabelText("Email address"), {
      target: { value: "dev@example.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Subscribe" }));

    expect(await screen.findByRole("status")).toHaveTextContent(
      /check your inbox/i,
    );
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe("/newsletters/subscribe");
    expect(JSON.parse(init!.body as string)).toEqual({
      email: "dev@example.com",
    });
    expect((init!.headers as Record<string, string>)["X-Recaptcha-Token"]).toBe(
      "rc-token",
    );
    expect(recaptcha.execute).toHaveBeenCalledWith("site-key", {
      action: "newsletter",
    });
    expect(track).toHaveBeenCalledWith("newsletter_subscription_requested", {
      blog_section: "mobile-app-funnels",
    });
    expect(track).toHaveBeenCalledWith("newsletter_confirmation_email_sent", {
      blog_section: "mobile-app-funnels",
    });
    expect(track).not.toHaveBeenCalledWith(
      "newsletter_subscription_request_failed",
      expect.anything(),
    );
  });

  it("shows the server's error and lets the reader try again", async () => {
    await renderConfigured();
    fetchMock.mockResolvedValueOnce(
      Response.json({ error: "Enter a valid email address." }, { status: 400 }),
    );

    fireEvent.change(screen.getByLabelText("Email address"), {
      target: { value: "dev@example.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Subscribe" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Enter a valid email address.",
    );
    expect(screen.getByRole("button", { name: "Subscribe" })).toBeEnabled();
    expect(track).toHaveBeenCalledWith(
      "newsletter_subscription_request_failed",
      {
        blog_section: "mobile-app-funnels",
        reason: "invalid_email",
      },
    );
    expect(track).not.toHaveBeenCalledWith(
      "newsletter_confirmation_email_sent",
      expect.anything(),
    );
  });

  it.each([
    [403, /verify you're human/i, "flagged_as_bot"],
    [429, /too many attempts/i, "rate_limited"],
  ])("explains a %i from Cloud Armor", async (status, message, reason) => {
    await renderConfigured();
    fetchMock.mockResolvedValueOnce(
      new Response("<html>Forbidden</html>", { status }),
    );

    fireEvent.change(screen.getByLabelText("Email address"), {
      target: { value: "dev@example.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Subscribe" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(message);
    expect(screen.getByRole("button", { name: "Subscribe" })).toBeEnabled();
    expect(track).toHaveBeenCalledWith(
      "newsletter_subscription_request_failed",
      {
        blog_section: "mobile-app-funnels",
        reason,
      },
    );
  });

  it.each([
    [502, "email_not_sent"],
    [500, "unexpected_error"],
  ])("reports a %i as %s", async (status, reason) => {
    await renderConfigured();
    fetchMock.mockResolvedValueOnce(
      Response.json({ error: "Try again later." }, { status }),
    );

    fireEvent.change(screen.getByLabelText("Email address"), {
      target: { value: "dev@example.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Subscribe" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Try again later.",
    );
    expect(track).toHaveBeenCalledWith(
      "newsletter_subscription_request_failed",
      {
        blog_section: "mobile-app-funnels",
        reason,
      },
    );
  });

  it("reports a network failure as an unexpected error", async () => {
    await renderConfigured();
    fetchMock.mockRejectedValueOnce(new TypeError("Failed to fetch"));

    fireEvent.change(screen.getByLabelText("Email address"), {
      target: { value: "dev@example.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Subscribe" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      /something went wrong/i,
    );
    expect(track).toHaveBeenCalledWith(
      "newsletter_subscription_request_failed",
      {
        blog_section: "mobile-app-funnels",
        reason: "unexpected_error",
      },
    );
  });

  it("does not post when reCAPTCHA can't make a token", async () => {
    await renderConfigured();
    recaptcha.execute.mockRejectedValueOnce(new Error("blocked"));

    fireEvent.change(screen.getByLabelText("Email address"), {
      target: { value: "dev@example.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Subscribe" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Failed to subscribe. Please try again later.",
    );
    expect(fetchMock).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Subscribe" })).toBeEnabled();
    expect(track).toHaveBeenCalledWith(
      "newsletter_subscription_request_failed",
      {
        blog_section: "mobile-app-funnels",
        reason: "unexpected_error",
      },
    );
  });
});
