/**
 * Pins the blog newsletter form: it stays hidden unless the probe says the
 * newsletter is configured, posts the email with the Turnstile token and
 * honeypot, and gets a fresh token after each attempt because a Turnstile
 * token works only once.
 */
import { beforeEach, describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";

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
let turnstileCallback: (token: string) => void = () => {};
const turnstile = {
  render: jest.fn(
    (_el: HTMLElement, options: { callback: typeof turnstileCallback }) => {
      turnstileCallback = options.callback;
      return "widget-1";
    },
  ),
  reset: jest.fn(),
  remove: jest.fn(),
};

beforeEach(() => {
  jest.clearAllMocks();
  globalThis.fetch = fetchMock;
  window.turnstile = turnstile;
});

function probeReturns(res: Response) {
  fetchMock.mockResolvedValueOnce(res);
}

async function renderConfigured() {
  probeReturns(Response.json({ turnstileSiteKey: "site-key" }));
  render(<SubscribeForm />);
  await screen.findByRole("button", { name: "Subscribe" });
  await waitFor(() => expect(turnstile.render).toHaveBeenCalled());
}

describe("SubscribeForm", () => {
  it("renders nothing when the newsletter is not configured", async () => {
    probeReturns(new Response(null, { status: 404 }));
    const { container } = render(<SubscribeForm />);

    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith("/newsletter/subscribe"),
    );
    expect(container).toBeEmptyDOMElement();
  });

  it("renders the Turnstile widget with the probed site key", async () => {
    await renderConfigured();

    expect(turnstile.render).toHaveBeenCalledWith(
      expect.any(HTMLElement),
      expect.objectContaining({ sitekey: "site-key", action: "newsletter" }),
    );
  });

  it("posts the email with the token and asks the reader to check their inbox", async () => {
    await renderConfigured();
    act(() => turnstileCallback("ts-token"));
    fetchMock.mockResolvedValueOnce(Response.json({ ok: true }));

    fireEvent.change(screen.getByLabelText("Email address"), {
      target: { value: "dev@example.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Subscribe" }));

    expect(await screen.findByRole("status")).toHaveTextContent(
      /check your inbox/i,
    );
    const [url, init] = fetchMock.mock.calls[1];
    expect(url).toBe("/newsletter/subscribe");
    expect(JSON.parse(init!.body as string)).toEqual({
      email: "dev@example.com",
      website: "",
      turnstileToken: "ts-token",
    });
    expect(turnstile.reset).toHaveBeenCalledWith("widget-1");
    expect(track).toHaveBeenCalledWith("blog_action_click", {
      action: "subscribe",
      blog_section: "mobile-app-funnels",
    });
  });

  it("shows the server's error and lets the reader try again", async () => {
    await renderConfigured();
    act(() => turnstileCallback("ts-token"));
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
    expect(track).not.toHaveBeenCalled();
  });

  it("does not post before Turnstile has issued a token", async () => {
    await renderConfigured();

    fireEvent.change(screen.getByLabelText("Email address"), {
      target: { value: "dev@example.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Subscribe" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      /still checking/i,
    );
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});
