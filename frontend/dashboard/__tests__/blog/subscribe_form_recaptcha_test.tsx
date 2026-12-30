import { afterEach, beforeEach, describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import { act, fireEvent, render, screen } from "@testing-library/react";

jest.mock("@/app/utils/analytics/track", () => ({
  track: jest.fn(),
}));

jest.mock("next/navigation", () => ({
  __esModule: true,
  usePathname: () => "/blog/mobile-app-funnels",
}));

import { track } from "@/app/utils/analytics/track";
import SubscribeForm from "@/app/blog/components/subscribe_form";

// This file has its own module state, so the form's cached reCAPTCHA load
// starts empty here, unlike in subscribe_form_test.tsx.

const fetchMock = jest.fn() as jest.MockedFunction<typeof fetch>;
let readyCallbacks = true;
const recaptcha = {
  ready: jest.fn((callback: () => void) => {
    if (readyCallbacks) callback();
  }),
  execute: jest.fn(
    async (_siteKey: string, _options: { action: string }) => "rc-token",
  ),
};

const savedEnv = {
  NEXT_PUBLIC_IS_CLOUD: process.env.NEXT_PUBLIC_IS_CLOUD,
  NEXT_PUBLIC_RECAPTCHA_SITE_KEY: process.env.NEXT_PUBLIC_RECAPTCHA_SITE_KEY,
};

beforeEach(() => {
  jest.useFakeTimers();
  jest.clearAllMocks();
  globalThis.fetch = fetchMock;
  window.grecaptcha = { enterprise: recaptcha };
  process.env.NEXT_PUBLIC_IS_CLOUD = "true";
  process.env.NEXT_PUBLIC_RECAPTCHA_SITE_KEY = "site-key";
});

afterEach(() => {
  jest.useRealTimers();
  for (const [k, v] of Object.entries(savedEnv)) {
    if (v === undefined) delete process.env[k];
    else process.env[k] = v;
  }
});

describe("SubscribeForm when reCAPTCHA never becomes ready", () => {
  it("gives up after 10 seconds, then loads it again on the next click", async () => {
    readyCallbacks = false;
    render(<SubscribeForm />);
    fireEvent.change(screen.getByLabelText("Email address"), {
      target: { value: "dev@example.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Subscribe" }));
    expect(screen.getByRole("button", { name: "Subscribing…" })).toBeDisabled();

    await act(() => jest.advanceTimersByTimeAsync(10_000));

    expect(screen.getByRole("alert")).toHaveTextContent(
      "Failed to subscribe. Please try again later.",
    );
    expect(screen.getByRole("button", { name: "Subscribe" })).toBeEnabled();
    expect(fetchMock).not.toHaveBeenCalled();
    expect(track).toHaveBeenCalledWith(
      "newsletter_subscription_request_failed",
      { blog_section: "mobile-app-funnels", reason: "unexpected_error" },
    );

    readyCallbacks = true;
    fetchMock.mockResolvedValueOnce(Response.json({ ok: true }));
    fireEvent.click(screen.getByRole("button", { name: "Subscribe" }));
    await act(() => jest.advanceTimersByTimeAsync(0));

    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(
      await screen.findByText(/Check your inbox and click the link/),
    ).toBeInTheDocument();
  });
});
