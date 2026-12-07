import { beforeEach, describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import { render, waitFor } from "@testing-library/react";

jest.mock("posthog-js", () => ({
  __esModule: true,
  default: {
    identify: jest.fn(),
    get_distinct_id: jest.fn(),
  },
}));

jest.mock("@/app/context/posthog", () => ({
  usePostHogReady: jest.fn(),
}));

jest.mock("@/app/query/hooks", () => ({
  useSessionQuery: jest.fn(),
}));

import { IdentifyUser } from "@/app/components/analytics/identify_user";
import { usePostHogReady } from "@/app/context/posthog";
import { useSessionQuery } from "@/app/query/hooks";
import posthog from "posthog-js";

const session = {
  user: {
    id: "user-1",
    email: "test@example.com",
    name: "Test User",
    own_team_id: "team-1",
  },
};

beforeEach(() => {
  (posthog.identify as jest.Mock).mockClear();
  (posthog.get_distinct_id as jest.Mock).mockReturnValue("anon-id");
  (usePostHogReady as jest.Mock).mockReturnValue(true);
  (useSessionQuery as jest.Mock).mockReturnValue({ data: session });
});

describe("IdentifyUser", () => {
  it("identifies with the signup payload when ready", async () => {
    render(<IdentifyUser />);

    await waitFor(() => {
      expect(posthog.identify).toHaveBeenCalledWith(
        "user-1",
        { email: "test@example.com", name: "Test User" },
        {
          first_touch_utm_source: undefined,
          first_touch_utm_medium: undefined,
          first_touch_utm_campaign: undefined,
          last_touch_utm_source: undefined,
          last_touch_utm_medium: undefined,
          referrer_domain: undefined,
          signup_acquisition_source: "direct",
          signup_is_inbound: true,
          email_domain: "example.com",
        },
      );
    });
  });

  it("does not identify before PostHog is ready", () => {
    (usePostHogReady as jest.Mock).mockReturnValue(false);

    render(<IdentifyUser />);

    expect(posthog.identify).not.toHaveBeenCalled();
  });

  it("identifies once ready flips later", async () => {
    (usePostHogReady as jest.Mock).mockReturnValue(false);
    const { rerender } = render(<IdentifyUser />);
    expect(posthog.identify).not.toHaveBeenCalled();

    (usePostHogReady as jest.Mock).mockReturnValue(true);
    rerender(<IdentifyUser />);

    await waitFor(() => {
      expect(posthog.identify).toHaveBeenCalledTimes(1);
    });
  });

  it("does not identify without a session", () => {
    (useSessionQuery as jest.Mock).mockReturnValue({ data: undefined });

    render(<IdentifyUser />);

    expect(posthog.identify).not.toHaveBeenCalled();
  });

  it("does not identify when the distinct id already is the user id", () => {
    (posthog.get_distinct_id as jest.Mock).mockReturnValue("user-1");

    render(<IdentifyUser />);

    expect(posthog.identify).not.toHaveBeenCalled();
  });
});
