import { afterEach, describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

// Radix tooltip content measures its arrow via ResizeObserver, absent in jsdom.
if (typeof globalThis.ResizeObserver === "undefined") {
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as any;
}

let mockPathname = "/";
let mockSearchParams = new URLSearchParams();
let mockIsCloud = false;

jest.mock("next/navigation", () => ({
  __esModule: true,
  usePathname: () => mockPathname,
  useSearchParams: () => mockSearchParams,
}));

jest.mock("next/link", () => ({
  __esModule: true,
  default: ({ children, href, ...props }: any) => (
    <a href={href} {...props}>
      {children}
    </a>
  ),
}));

jest.mock("@/app/utils/env_utils", () => ({
  __esModule: true,
  isCloud: () => mockIsCloud,
}));

import AppBreadcrumbs from "@/app/components/app_breadcrumbs";

afterEach(() => {
  mockPathname = "/";
  mockSearchParams = new URLSearchParams();
  mockIsCloud = false;
});

describe("AppBreadcrumbs", () => {
  describe("Rendering — invalid paths", () => {
    it("renders nothing for root path", () => {
      mockPathname = "/";
      const { container } = render(<AppBreadcrumbs />);
      expect(container.firstChild).toBeNull();
    });

    it("renders nothing when only teamId is in path", () => {
      mockPathname = "/team-123";
      const { container } = render(<AppBreadcrumbs />);
      expect(container.firstChild).toBeNull();
    });
  });

  describe("Section pages — current page (no link)", () => {
    it.each([
      ["overview", "Overview"],
      ["session_replays", "Session Replays"],
      ["journeys", "Journeys"],
      ["funnels", "Funnels"],
      ["dashboards", "Dashboards"],
      ["errors", "Errors"],
      ["bug_reports", "Bug Reports"],
      ["alerts", "Alerts"],
      ["traces", "Traces"],
      ["network", "Network"],
      ["profiles", "Profiles"],
      ["apps", "Apps"],
      ["team", "Team"],
      ["notif_prefs", "Notifications"],
      ["usage", "Usage"],
    ])(
      'renders "%s" slug as "%s" title with aria-current="page"',
      (slug, title) => {
        mockPathname = `/team-123/${slug}`;
        render(<AppBreadcrumbs />);
        const el = screen.getByText(title);
        expect(el).toBeInTheDocument();
        expect(el).toHaveAttribute("aria-current", "page");
        // Section page: no link back to section (it IS the section)
        expect(el.closest("a")).toBeNull();
      },
    );

    it("falls back to raw slug for unknown section", () => {
      mockPathname = "/team-123/mystery_section";
      render(<AppBreadcrumbs />);
      expect(screen.getByText("mystery_section")).toBeInTheDocument();
    });

    it('renders "usage" slug as "Usage & Billing" in cloud mode', () => {
      mockIsCloud = true;
      mockPathname = "/team-123/usage";
      render(<AppBreadcrumbs />);
      const el = screen.getByText("Usage & Billing");
      expect(el).toBeInTheDocument();
      expect(el).toHaveAttribute("aria-current", "page");
      expect(screen.queryByText("Usage")).toBeNull();
    });

    it('renders "usage" slug as "Usage" (not "Usage & Billing") in self-hosted mode', () => {
      mockIsCloud = false;
      mockPathname = "/team-123/usage";
      render(<AppBreadcrumbs />);
      expect(screen.getByText("Usage")).toBeInTheDocument();
      expect(screen.queryByText("Usage & Billing")).toBeNull();
    });
  });

  describe("Section info tooltips", () => {
    it("shows a capture-info tooltip on the session replay section", async () => {
      mockPathname = "/team-123/session_replays";
      render(<AppBreadcrumbs />);
      const trigger = document.querySelector(
        '[data-slot="tooltip-trigger"].lucide-info',
      ) as HTMLElement;
      expect(trigger).toBeTruthy();
      fireEvent.focus(trigger);
      const content = await waitFor(() => {
        const el = document.querySelector('[data-slot="tooltip-content"]');
        if (!el) {
          throw new Error("tooltip content not visible");
        }
        return el as HTMLElement;
      });
      expect(content.textContent).toContain(
        "Replays are captured for Errors, ANRs, Bug Reports",
      );
    });

    const openInfoTooltip = () =>
      openTooltip(
        document.querySelector(
          '[data-slot="tooltip-trigger"].lucide-info',
        ) as HTMLElement,
      );

    const openTooltip = async (trigger: HTMLElement) => {
      expect(trigger).toBeTruthy();
      fireEvent.focus(trigger);
      return waitFor(() => {
        const el = document.querySelector('[data-slot="tooltip-content"]');
        if (!el) {
          throw new Error("tooltip content not visible");
        }
        return el as HTMLElement;
      });
    };

    it.each([
      [
        "journeys",
        "Journeys are built from sampled screen views and custom events. Sampling rate can be changed using analytics sampling in app settings. Learn more",
        "/docs/journeys",
      ],
      [
        "funnels",
        "Funnels are built from sampled custom events. Sampling rate can be changed using analytics sampling in app settings. Learn more",
        "/docs/funnels",
      ],
    ])(
      "explains the analytics sampling rate on the %s section",
      async (section, text, docsHref) => {
        mockPathname = `/team-123/${section}`;
        render(<AppBreadcrumbs />);
        const content = await openInfoTooltip();
        expect(content.textContent).toContain(text);
        const links = content.querySelectorAll("a");
        expect(links[0]).toHaveTextContent("analytics sampling");
        expect(links[0]).toHaveAttribute("href", "apps");
        expect(links[1]).toHaveTextContent("Learn more");
        expect(links[1]).toHaveAttribute("href", docsHref);
      },
    );

    it("shows the beta badge and its tooltip on dashboards", async () => {
      mockPathname = "/team-123/dashboards";
      render(<AppBreadcrumbs />);
      const content = await openTooltip(screen.getByText("Beta"));
      expect(content.textContent).toContain(
        "Dashboards are in beta. Your saved queries might require updates in the future.",
      );
    });

    it("shows the beta badge on the dashboards section page, but not on other sections or dashboard detail pages", () => {
      mockPathname = "/team-123/errors";
      const { unmount } = render(<AppBreadcrumbs />);
      expect(screen.queryByText("Beta")).toBeNull();
      unmount();

      mockPathname = "/team-123/dashboards/app-1/dash-1";
      render(<AppBreadcrumbs />);
      expect(screen.queryByText("Beta")).toBeNull();
      expect(screen.getByText("Dashboards").closest("a")).toHaveAttribute(
        "href",
        "/team-123/dashboards",
      );
    });

    it("shows no info tooltip on sections without info", () => {
      mockPathname = "/team-123/errors";
      render(<AppBreadcrumbs />);
      expect(
        document.querySelector('[data-slot="tooltip-trigger"].lucide-info'),
      ).toBeNull();
    });

    it("shows no info tooltip on a section detail page", () => {
      mockPathname = "/team-123/session_replays/app-1/sess-001";
      render(<AppBreadcrumbs />);
      expect(
        document.querySelector('[data-slot="tooltip-trigger"].lucide-info'),
      ).toBeNull();
    });
  });

  describe("Detail pages — section link + current page", () => {
    it("renders section as link and last segment as current page", () => {
      mockPathname = "/team-123/errors/app-1/group-1/NullPointerException";
      render(<AppBreadcrumbs />);

      const sectionLink = screen.getByText("Errors").closest("a");
      expect(sectionLink).toBeInTheDocument();
      expect(sectionLink).toHaveAttribute("href", "/team-123/errors");

      const currentPage = screen.getByText("NullPointerException");
      expect(currentPage).toHaveAttribute("aria-current", "page");
      expect(currentPage.closest("a")).toBeNull();
    });

    it("URL-decodes the last segment", () => {
      mockPathname =
        "/team-123/errors/app-1/group-1/NullPointerException%40MainActivity.kt";
      render(<AppBreadcrumbs />);
      expect(
        screen.getByText("NullPointerException@MainActivity.kt"),
      ).toBeInTheDocument();
    });

    it("handles URL-encoded spaces in last segment", () => {
      mockPathname = "/team-123/errors/app-1/group-1/ANR%20in%20CartActivity";
      render(<AppBreadcrumbs />);
      expect(screen.getByText("ANR in CartActivity")).toBeInTheDocument();
    });

    it("shows raw traceId for trace detail pages", () => {
      mockPathname =
        "/team-123/traces/app-1/a1b2c3d4-5678-9abc-def0-123456789abc";
      render(<AppBreadcrumbs />);
      expect(screen.getByText("Traces").closest("a")).toHaveAttribute(
        "href",
        "/team-123/traces",
      );
      expect(
        screen.getByText("a1b2c3d4-5678-9abc-def0-123456789abc"),
      ).toBeInTheDocument();
    });

    it("shows raw sessionId for session timeline detail pages", () => {
      mockPathname = "/team-123/session_replays/app-1/sess-001";
      render(<AppBreadcrumbs />);
      expect(screen.getByText("Session Replays").closest("a")).toHaveAttribute(
        "href",
        "/team-123/session_replays",
      );
      expect(screen.getByText("sess-001")).toBeInTheDocument();
    });

    it("shows raw bugReportId for bug report detail pages", () => {
      mockPathname = "/team-123/bug_reports/app-1/evt-br-001";
      render(<AppBreadcrumbs />);
      expect(screen.getByText("Bug Reports").closest("a")).toHaveAttribute(
        "href",
        "/team-123/bug_reports",
      );
      expect(screen.getByText("evt-br-001")).toBeInTheDocument();
    });

    it("falls back to raw slug for unknown section with a detail segment", () => {
      mockPathname = "/team-123/unknown/something/NamedThing";
      render(<AppBreadcrumbs />);
      expect(screen.getByText("unknown").closest("a")).toHaveAttribute(
        "href",
        "/team-123/unknown",
      );
      expect(screen.getByText("NamedThing")).toBeInTheDocument();
    });
  });

  describe("Network details — endpoint label from search params", () => {
    it("renders a path-only endpoint selection", () => {
      mockPathname = "/team-123/network/details";
      mockSearchParams = new URLSearchParams("path=/images/*");
      render(<AppBreadcrumbs />);
      expect(screen.getByText("/images/*")).toBeInTheDocument();
    });

    it("does not use endpoint search params outside network details", () => {
      mockPathname = "/team-123/errors/details";
      mockSearchParams = new URLSearchParams(
        "domain=api.example.com&path=/v1/users",
      );
      render(<AppBreadcrumbs />);
      expect(screen.getByText("Endpoint details")).toBeInTheDocument();
      expect(screen.queryByText("api.example.com/v1/users")).toBeNull();
    });
  });

  describe("Structure", () => {
    it('uses aria-label="breadcrumb" on the nav element', () => {
      mockPathname = "/team-123/overview";
      render(<AppBreadcrumbs />);
      expect(screen.getByLabelText("breadcrumb")).toBeInTheDocument();
    });
  });
});
