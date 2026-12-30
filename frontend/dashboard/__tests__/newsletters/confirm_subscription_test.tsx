import { beforeEach, describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import { fireEvent, render, screen } from "@testing-library/react";

jest.mock("@/app/utils/analytics/track", () => ({
  track: jest.fn(),
}));

let searchParams = new URLSearchParams();
jest.mock("next/navigation", () => ({
  __esModule: true,
  useSearchParams: () => searchParams,
}));

import ConfirmSubscription from "@/app/newsletters/confirm/confirm_subscription";
import { track } from "@/app/utils/analytics/track";

const fetchMock = jest.fn() as jest.MockedFunction<typeof fetch>;

beforeEach(() => {
  jest.clearAllMocks();
  globalThis.fetch = fetchMock;
  searchParams = new URLSearchParams({ token: "signed.token" });
});

describe("ConfirmSubscription", () => {
  it("does not call the server until the reader clicks Confirm", () => {
    render(<ConfirmSubscription />);

    expect(
      screen.getByRole("button", { name: "Confirm subscription" }),
    ).toBeInTheDocument();
    expect(fetchMock).not.toHaveBeenCalled();
    expect(track).not.toHaveBeenCalled();
  });

  it("posts the token and shows the subscribed state", async () => {
    fetchMock.mockResolvedValueOnce(Response.json({ ok: true }));
    render(<ConfirmSubscription />);

    fireEvent.click(
      screen.getByRole("button", { name: "Confirm subscription" }),
    );

    expect(
      await screen.findByRole("heading", { name: "You're subscribed" }),
    ).toBeInTheDocument();
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe("/newsletters/verify");
    expect(JSON.parse(init!.body as string)).toEqual({ token: "signed.token" });
    expect(track).toHaveBeenCalledWith("newsletter_subscription_confirmed");
  });

  it("shows the server's error for an expired link", async () => {
    fetchMock.mockResolvedValueOnce(
      Response.json({ error: "This link has expired." }, { status: 410 }),
    );
    render(<ConfirmSubscription />);

    fireEvent.click(
      screen.getByRole("button", { name: "Confirm subscription" }),
    );

    expect(await screen.findByRole("alert")).toHaveTextContent(/expired/);
    expect(track).toHaveBeenCalledWith(
      "newsletter_subscription_confirmation_failed",
      { reason: "link_expired" },
    );
    expect(track).not.toHaveBeenCalledWith("newsletter_subscription_confirmed");
  });

  it("reports a link that doesn't work as invalid", async () => {
    fetchMock.mockResolvedValueOnce(
      Response.json({ error: "This link doesn't work." }, { status: 400 }),
    );
    render(<ConfirmSubscription />);

    fireEvent.click(
      screen.getByRole("button", { name: "Confirm subscription" }),
    );

    expect(await screen.findByRole("alert")).toHaveTextContent(/doesn't work/);
    expect(track).toHaveBeenCalledWith(
      "newsletter_subscription_confirmation_failed",
      { reason: "link_invalid" },
    );
  });

  it("reports a subscriber the service couldn't save", async () => {
    fetchMock.mockResolvedValueOnce(
      Response.json(
        { error: "We couldn't finish subscribing you. Try again later." },
        { status: 502 },
      ),
    );
    render(<ConfirmSubscription />);

    fireEvent.click(
      screen.getByRole("button", { name: "Confirm subscription" }),
    );

    expect(await screen.findByRole("alert")).toHaveTextContent(
      /couldn't finish subscribing/,
    );
    expect(track).toHaveBeenCalledWith(
      "newsletter_subscription_confirmation_failed",
      { reason: "subscriber_not_saved" },
    );
  });

  it("reports any other answer as unexpected", async () => {
    fetchMock.mockResolvedValueOnce(new Response("", { status: 500 }));
    render(<ConfirmSubscription />);

    fireEvent.click(
      screen.getByRole("button", { name: "Confirm subscription" }),
    );

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Something went wrong. Try again later.",
    );
    expect(track).toHaveBeenCalledWith(
      "newsletter_subscription_confirmation_failed",
      { reason: "unexpected_error" },
    );
  });

  it("reports a network failure as unexpected", async () => {
    fetchMock.mockRejectedValueOnce(new TypeError("Failed to fetch"));
    render(<ConfirmSubscription />);

    fireEvent.click(
      screen.getByRole("button", { name: "Confirm subscription" }),
    );

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Something went wrong. Try again later.",
    );
    expect(track).toHaveBeenCalledWith(
      "newsletter_subscription_confirmation_failed",
      { reason: "unexpected_error" },
    );
  });

  it("explains a link without a token instead of offering Confirm", () => {
    searchParams = new URLSearchParams();
    render(<ConfirmSubscription />);

    expect(
      screen.getByText(/Open the confirmation link from your email/),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});
