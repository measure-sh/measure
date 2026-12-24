/**
 * Pins the newsletter confirm page: visiting the emailed link alone must not
 * subscribe anyone, since mail scanners open links, so the token is posted
 * only when the reader clicks Confirm.
 */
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

import { track } from "@/app/utils/analytics/track";
import ConfirmSubscription from "@/app/newsletter/confirm/confirm_subscription";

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
    expect(url).toBe("/newsletter/verify");
    expect(JSON.parse(init!.body as string)).toEqual({ token: "signed.token" });
    expect(track).toHaveBeenCalledWith("newsletter_subscription_confirmed");
  });

  it("shows the server's error for an expired link", async () => {
    fetchMock.mockResolvedValueOnce(
      Response.json({ error: "This link has expired." }, { status: 400 }),
    );
    render(<ConfirmSubscription />);

    fireEvent.click(
      screen.getByRole("button", { name: "Confirm subscription" }),
    );

    expect(await screen.findByRole("alert")).toHaveTextContent(/expired/);
    expect(track).not.toHaveBeenCalled();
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
