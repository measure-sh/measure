import { mockRouter } from "@/__tests__/helpers/mock_router";
import { promiseParams } from "@/__tests__/helpers/promise_params";
import { beforeEach, describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import { act, fireEvent, render, screen, within } from "@testing-library/react";

jest.mock("next/navigation", () =>
  require("@/__tests__/helpers/mock_router").nextNavigationMock(),
);

jest.mock("@/app/stores/provider", () =>
  require("@/__tests__/helpers/mock_filters_store").filtersProviderMock(),
);

const mockToastNegative = jest.fn();
jest.mock("@/app/components/toast", () => ({
  __esModule: true,
  toastNegative: (text: string) => mockToastNegative(text),
}));

jest.mock("@/app/api/api_calls", () => ({
  __esModule: true,
  emptyErrorGroupDetails: {
    meta: { next: false, previous: false },
    results: [],
  },
}));

const pendingQueryState = () => ({
  data: undefined as any,
  status: "pending" as string,
  isFetching: true,
  error: null as Error | null,
});

const mockUseAppsQuery = jest.fn();
const mockUseFilterKeysQuery = jest.fn();
const mockUseErrorGroupQuery = jest.fn();
const mockUseErrorsDetailsQuery = jest.fn(
  (_filter: any, _errorGroupId: string, _offset: number) => pendingQueryState(),
);
const mockUseErrorsDetailsPlotQuery = jest.fn(
  (_filter: any, _errorGroupId: string) => pendingQueryState(),
);
const mockUseErrorsDistributionPlotQuery = jest.fn(
  (_filter: any, _errorGroupId: string) => pendingQueryState(),
);
const mockUseErrorsAttributeDistributionPlotQuery = jest.fn(
  (_filter: any, _errorGroupId: string, _attribute: any, _placeholder: any) =>
    pendingQueryState(),
);

jest.mock("@/app/query/hooks", () => ({
  __esModule: true,
  paginationOffsetUrlKey: "po",
  useAppsQuery: (teamId: string) => mockUseAppsQuery(teamId),
  useFilterKeysQuery: (
    appId: string | undefined,
    entity: string,
    keyNames: string[],
  ) => mockUseFilterKeysQuery(appId, entity, keyNames),
  useSpanNamesQuery: () => ({
    data: undefined,
    isSuccess: false,
    isError: false,
  }),
  useErrorGroupQuery: (appId: string, errorGroupId: string) =>
    mockUseErrorGroupQuery(appId, errorGroupId),
  useErrorsDetailsQuery: (filter: any, errorGroupId: string, offset: number) =>
    mockUseErrorsDetailsQuery(filter, errorGroupId, offset),
  useErrorsDetailsPlotQuery: (filter: any, errorGroupId: string) =>
    mockUseErrorsDetailsPlotQuery(filter, errorGroupId),
  useErrorsDistributionPlotQuery: (filter: any, errorGroupId: string) =>
    mockUseErrorsDistributionPlotQuery(filter, errorGroupId),
  useErrorsAttributeDistributionPlotQuery: (
    filter: any,
    errorGroupId: string,
    attribute: any,
    placeholder: any,
  ) =>
    mockUseErrorsAttributeDistributionPlotQuery(
      filter,
      errorGroupId,
      attribute,
      placeholder,
    ),
}));

jest.mock("@/app/components/filter_bar/filter_bar", () => ({
  __esModule: true,
  default: (props: any) => (
    <div data-testid="filter-bar-mock">
      <span data-testid="filter-bar-entity">{props.entity}</span>
      <span data-testid="filter-bar-show-app-select">
        {String(props.showAppSelect)}
      </span>
      <span data-testid="filter-bar-app">
        {props.value?.app.name ?? "none"}
      </span>
      <span data-testid="filter-bar-expr">
        {props.value?.filterExpr ?? "none"}
      </span>
      <span data-testid="filter-bar-key-groups">
        {props.keyGroups.join(",")}
      </span>
      <span data-testid="filter-bar-keys">
        {props.keys?.map((key: any) => key.name).join(",") ?? "none"}
      </span>
      <button
        data-testid="filter-bar-apply"
        onClick={() => props.onChange({ filterExpr: "os_name:in:android" })}
      >
        apply
      </button>
      <button
        data-testid="filter-bar-clear"
        onClick={() => props.onChange({ filterExpr: null })}
      >
        clear
      </button>
    </div>
  ),
}));

jest.mock("@/app/components/errors_details_plot", () => ({
  __esModule: true,
  default: () => (
    <div data-testid="errors-details-plot-mock">ErrorsDetailsPlot Rendered</div>
  ),
}));

jest.mock("@/app/components/errors_distribution_plot", () => ({
  __esModule: true,
  default: (props: any) => (
    <div data-testid="errors-distribution-plot-mock">
      ErrorsDistributionPlot Rendered
      <span data-testid="distribution-selected">{String(props.selected)}</span>
      <button onClick={() => props.onSelect("device")}>select device</button>
    </div>
  ),
}));

jest.mock("@/app/components/error_group_common_path", () => ({
  __esModule: true,
  default: () => (
    <div data-testid="error-group-common-path-mock">
      ErrorGroupCommonPath Rendered
    </div>
  ),
}));

jest.mock("@/app/components/paginator", () => ({
  __esModule: true,
  default: (props: any) => (
    <div data-testid="paginator-mock">
      <button
        data-testid="prev-button"
        onClick={props.onPrev}
        disabled={!props.prevEnabled}
      >
        Prev
      </button>
      <button
        data-testid="next-button"
        onClick={props.onNext}
        disabled={!props.nextEnabled}
      >
        Next
      </button>
    </div>
  ),
}));

jest.mock("@/app/components/copy_agent_prompt", () => ({
  __esModule: true,
  default: () => <div data-testid="copy-ai-context-mock" />,
}));

jest.mock("@/app/components/code_block", () => ({
  __esModule: true,
  default: ({ code }: any) => <div data-testid="code-block-mock">{code}</div>,
}));

jest.mock("next/image", () => ({
  __esModule: true,
  default: (props: any) => <img alt={props.alt} {...props} />,
}));

jest.mock("next/link", () => ({
  __esModule: true,
  default: ({ children, href, ...rest }: any) => (
    <a href={href} {...rest}>
      {children}
    </a>
  ),
}));

jest.mock("@/app/utils/time_utils", () => ({
  formatDateToHumanReadableDateTime: () => "Jan 1, 2026, 12:00 AM",
  formatMillisToHumanReadable: jest.requireActual<
    typeof import("@/app/utils/time_utils")
  >("@/app/utils/time_utils").formatMillisToHumanReadable,
}));

import ErrorDetailsPage from "@/app/[teamId]/errors/[appId]/[errorGroupId]/page";

const mockApp = { id: "app-1", name: "measure demo", onboarded: true };

const osNameKey = {
  name: "os_name",
  label: "OS name",
  key_group: "OS",
  description: "The operating system the error occurred on",
  value_type: "string",
  value_suggestion_mode: "full_list",
  operators: ["in", "not_in"],
};

const appHangStateKey = {
  name: "app_hang_state",
  label: "State",
  key_group: "App Hang",
  description:
    "Whether the app was killed during the hang or recovered from it.",
  value_type: "enum",
  value_suggestion_mode: "full_list",
  operators: ["in", "not_in"],
};

const sampleErrorEvent = {
  id: "event-1",
  session_id: "sess-1",
  has_replay: true,
  timestamp: "2026-04-10T10:30:00Z",
  type: "java.lang.NullPointerException",
  attribute: {
    app_version: "3.1.0",
    app_build: "310",
    thread_name: "main",
    device_manufacturer: "Google",
    device_model: "Pixel 8",
    network_type: "wifi",
  },
  exception: {
    title: "NullPointerException at CheckoutActivity.onClick",
    stacktrace:
      "java.lang.NullPointerException\n\tat sh.measure.demo.CheckoutActivity.onClick(CheckoutActivity.kt:42)",
    message: "Attempt to invoke virtual method on null object reference",
  },
  anr: null,
  attachments: [],
  threads: [
    { name: "AsyncTask #1", frames: ["java.lang.Thread.run(Thread.java:920)"] },
  ],
};

const sampleErrorsDetails = {
  results: [sampleErrorEvent],
  meta: { previous: false, next: true },
};

function detailsLoaded(data: any = sampleErrorsDetails) {
  mockUseErrorsDetailsQuery.mockReturnValue({
    data,
    status: "success",
    isFetching: false,
    error: null,
  });
}

const settled = { a: "app-1", d: "Last 6 Hours" };

async function renderPage() {
  let utils!: ReturnType<typeof render>;
  await act(async () => {
    utils = render(
      <ErrorDetailsPage
        params={promiseParams({
          teamId: "123",
          appId: "app-1",
          errorGroupId: "g1",
        })}
      />,
    );
  });
  return utils;
}

function rerenderPage(rerender: ReturnType<typeof render>["rerender"]) {
  rerender(
    <ErrorDetailsPage
      params={promiseParams({
        teamId: "123",
        appId: "app-1",
        errorGroupId: "g1",
      })}
    />,
  );
}

describe("ErrorGroupDetails page", () => {
  beforeEach(() => {
    mockRouter.reset();
    mockToastNegative.mockClear();
    mockUseAppsQuery.mockReturnValue({ status: "success", data: [mockApp] });
    mockUseFilterKeysQuery.mockReturnValue({
      data: { keys: [osNameKey], key_groups: ["Error"] },
      isPending: false,
      isError: false,
      isPlaceholderData: false,
    });
    mockUseErrorGroupQuery.mockReturnValue({
      data: { id: "g1", title: "NullPointerException@CheckoutActivity.kt" },
      isPending: false,
    });
    mockUseErrorsDetailsQuery.mockReset();
    mockUseErrorsDetailsQuery.mockReturnValue(pendingQueryState());
    mockUseErrorsDetailsPlotQuery.mockReset();
    mockUseErrorsDetailsPlotQuery.mockReturnValue(pendingQueryState());
    mockUseErrorsDistributionPlotQuery.mockReset();
    mockUseErrorsDistributionPlotQuery.mockReturnValue(pendingQueryState());
    mockUseErrorsAttributeDistributionPlotQuery.mockReset();
    mockUseErrorsAttributeDistributionPlotQuery.mockReturnValue(
      pendingQueryState(),
    );
  });

  it("renders the filter bar fixed to the route's app, with no app select", async () => {
    await renderPage();

    expect(screen.getByTestId("filter-bar-mock")).toBeInTheDocument();
    expect(screen.getByTestId("filter-bar-entity")).toHaveTextContent(
      "error_group_events",
    );
    expect(screen.getByTestId("filter-bar-show-app-select")).toHaveTextContent(
      "false",
    );
    expect(screen.getByTestId("filter-bar-app")).toHaveTextContent(
      "measure demo",
    );
  });

  it("stays fixed to the route's app even when the URL names another one", async () => {
    mockRouter.setUrl("?a=some-other-app");
    await renderPage();

    expect(screen.getByTestId("filter-bar-app")).toHaveTextContent(
      "measure demo",
    );
    expect(mockUseErrorsDetailsQuery).toHaveBeenLastCalledWith(
      expect.objectContaining({ appId: "app-1" }),
      "g1",
      0,
    );
  });

  it("does not render the main UI until the app and range settle", async () => {
    mockUseAppsQuery.mockReturnValue({ status: "pending", data: undefined });
    await renderPage();

    expect(
      screen.queryByTestId("errors-details-plot-mock"),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("errors-distribution-plot-mock"),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("error-group-common-path-mock"),
    ).not.toBeInTheDocument();
  });

  it("renders details plot, distribution plot, and common path once ready", async () => {
    detailsLoaded();
    await renderPage();

    expect(
      await screen.findByTestId("errors-details-plot-mock"),
    ).toBeInTheDocument();
    expect(
      await screen.findByTestId("errors-distribution-plot-mock"),
    ).toBeInTheDocument();
    expect(
      await screen.findByTestId("error-group-common-path-mock"),
    ).toBeInTheDocument();
  });

  it("fetches the distribution attribute the plot selects", async () => {
    const deviceSummary = { attribute: "device", values: [] };
    mockUseErrorsDistributionPlotQuery.mockReturnValue({
      ...pendingQueryState(),
      status: "success",
      data: [deviceSummary],
    });
    detailsLoaded();
    // The stack trace accordion schedules more renders after mount. A sync
    // act stops flushing them once the page calls use(params), so later test
    // updates do not render until this act is awaited.
    await renderPage();

    expect(
      mockUseErrorsAttributeDistributionPlotQuery,
    ).toHaveBeenLastCalledWith(
      expect.objectContaining({ appId: "app-1" }),
      "g1",
      null,
      undefined,
    );

    fireEvent.click(screen.getByRole("button", { name: "select device" }));

    expect(screen.getByTestId("distribution-selected")).toHaveTextContent(
      "device",
    );
    expect(
      mockUseErrorsAttributeDistributionPlotQuery,
    ).toHaveBeenLastCalledWith(
      expect.objectContaining({ appId: "app-1" }),
      "g1",
      "device",
      deviceSummary,
    );
  });

  it("renders Stack traces heading and event details when the query succeeds", async () => {
    detailsLoaded();
    await renderPage();

    expect(screen.getByText(/Stack traces/)).toBeInTheDocument();
    expect(screen.getByText(/Id: event-1/)).toBeInTheDocument();
    expect(screen.getByText(/App version: 3\.1\.0/)).toBeInTheDocument();
    expect(screen.getByText(/Device: GooglePixel 8/)).toBeInTheDocument();
    expect(screen.getByText(/Network type: wifi/)).toBeInTheDocument();
  });

  it("shows the stack traces empty state and hides the paginator when there are no events", async () => {
    detailsLoaded({ results: null, meta: { previous: false, next: false } });
    await renderPage();

    expect(screen.getByText("No stack traces found")).toBeInTheDocument();
    expect(screen.queryByText("Next")).not.toBeInTheDocument();
  });

  it("renders the rest of the page without a title if the group fails to load", async () => {
    mockUseErrorGroupQuery.mockReturnValue({
      data: undefined,
      isPending: false,
    });
    detailsLoaded();
    await renderPage();

    expect(
      screen.queryByTestId("exception-detail-title"),
    ).not.toBeInTheDocument();
    expect(screen.getByText(/Id: event-1/)).toBeInTheDocument();
  });

  it("keeps the plots and common path and hides the event details when there are no events", async () => {
    detailsLoaded({ results: null, meta: { previous: false, next: false } });
    await renderPage();

    expect(screen.getByTestId("errors-details-plot-mock")).toBeInTheDocument();
    expect(
      screen.getByTestId("errors-distribution-plot-mock"),
    ).toBeInTheDocument();
    expect(
      screen.getByTestId("error-group-common-path-mock"),
    ).toBeInTheDocument();
    expect(screen.queryByTestId("exception-detail-id")).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("exception-detail-pills"),
    ).not.toBeInTheDocument();
    expect(screen.queryByText("View Session Replay")).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("copy-ai-context-mock"),
    ).not.toBeInTheDocument();
    expect(screen.queryByTestId("code-block-mock")).not.toBeInTheDocument();
  });

  it("keeps the paginator and hides the empty state when a page after the first has no events", async () => {
    mockRouter.setUrl("?po=1");
    detailsLoaded({ results: null, meta: { previous: true, next: false } });
    await renderPage();

    expect(screen.queryByText("No stack traces found")).not.toBeInTheDocument();
    expect(screen.getByTestId("prev-button")).toBeEnabled();
    expect(screen.getByTestId("next-button")).toBeDisabled();

    await act(async () => {
      fireEvent.click(screen.getByTestId("prev-button"));
    });
    expect(mockRouter.urlParams()).toEqual({ ...settled, po: "0" });
  });

  it("renders a View Session Replay link with teamId/appId/sessionId", async () => {
    detailsLoaded();
    await renderPage();

    const link = screen.getByText("View Session Replay").closest("a");
    expect(link).toBeInTheDocument();
    expect(link).toHaveAttribute(
      "href",
      "/123/session_replays/app-1/sess-1?from=error_details",
    );
  });

  it("hides the View Session Replay link when the session has no replay", async () => {
    detailsLoaded({
      ...sampleErrorsDetails,
      results: [{ ...sampleErrorEvent, has_replay: false }],
    });
    await renderPage();

    expect(screen.queryByText("View Session Replay")).not.toBeInTheDocument();
  });

  it("shows an error message when the details query errors", async () => {
    mockUseErrorsDetailsQuery.mockReturnValue({
      data: undefined,
      status: "error",
      isFetching: false,
      error: new Error("fail"),
    });
    await renderPage();

    expect(
      screen.getByText(/Error fetching list of errors/),
    ).toBeInTheDocument();
  });

  // Renders the page with a single event assembled from sampleErrorEvent plus
  // the given field overrides.
  function renderPageWithEvent(overrides: Record<string, any>) {
    detailsLoaded({
      results: [{ ...sampleErrorEvent, ...overrides }],
      meta: { previous: false, next: true },
    });
    return renderPage();
  }

  it("renders the ANR stack trace when the event is an ANR", async () => {
    await renderPageWithEvent({
      exception: null,
      anr: {
        title: "ANR at CheckoutActivity.onClick",
        stacktrace:
          "ANR in sh.measure.demo.CheckoutActivity.onClick(CheckoutActivity.kt:42)\n\tat android.os.Handler.dispatchMessage(Handler.java:106)",
      },
    });
    expect(screen.getByText(/ANR in sh\.measure\.demo/)).toBeInTheDocument();
  });

  function renderPageWithAppHang(state: string) {
    return renderPageWithEvent({
      type: "app_hang",
      exception: null,
      app_hang: {
        title: "ViewController.swift: blockMainThread()",
        stacktrace:
          "0 DemoApp 0x104a3f5c0 ViewController.blockMainThread() + 192 (ViewController.swift:319)",
        thread_name: "com.apple.main-thread",
        duration: 4996,
        state,
      },
      threads: [],
    });
  }

  it("renders the app hang stack trace under its blocked thread when the event is an app hang", async () => {
    await renderPageWithAppHang("killed");
    expect(
      screen.getByText(/ViewController\.blockMainThread\(\) \+ 192/),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Thread: com.apple.main-thread" }),
    ).toBeInTheDocument();
  });

  it.each([
    ["killed", "Killed", "Recovered"],
    ["recovered", "Recovered", "Killed"],
  ])(
    "renders the App Hang and state pills, with no severity pill, when the event is a %s app hang",
    async (state, shown, hidden) => {
      await renderPageWithAppHang(state);
      const pills = within(screen.getByTestId("exception-detail-pills"));
      expect(pills.getByText("App Hang")).toBeInTheDocument();
      expect(pills.getByText(shown)).toBeInTheDocument();
      expect(pills.queryByText(hidden)).not.toBeInTheDocument();
      for (const label of ["Crash", "Error", "ANR", "Fatal"]) {
        expect(pills.queryByText(label)).not.toBeInTheDocument();
      }
    },
  );

  it("renders the duration pill between time and app version when the event is an app hang", async () => {
    await renderPageWithAppHang("killed");
    const pills = within(screen.getByTestId("exception-detail-pills"));
    expect(pills.getByTestId("exception-detail-duration")).toHaveTextContent(
      "Duration: 4.996s",
    );
    const order = [
      "exception-detail-timestamp",
      "exception-detail-duration",
      "exception-detail-app-version",
    ].map((id) => pills.getByTestId(id));
    expect(
      order[0].compareDocumentPosition(order[1]) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      order[1].compareDocumentPosition(order[2]) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("omits duration and state rows when the event is an app hang", async () => {
    await renderPageWithAppHang("killed");
    expect(screen.queryByText("duration")).not.toBeInTheDocument();
    expect(screen.queryByText("state")).not.toBeInTheDocument();
    expect(screen.queryByText("killed")).not.toBeInTheDocument();
    expect(screen.queryAllByTestId("exception-detail-attribute")).toHaveLength(
      0,
    );
  });

  describe("App Hang filter", () => {
    beforeEach(() => {
      mockUseFilterKeysQuery.mockReturnValue({
        data: {
          keys: [osNameKey, appHangStateKey],
          key_groups: ["OS", "App Hang"],
        },
        isPending: false,
        isError: false,
        isPlaceholderData: false,
      });
    });

    function expectAppHangKeysOffered(offered: boolean) {
      expect(screen.getByTestId("filter-bar-key-groups")).toHaveTextContent(
        offered ? /^OS,App Hang$/ : /^OS$/,
      );
      expect(screen.getByTestId("filter-bar-keys")).toHaveTextContent(
        /^os_name,app_hang_state$/,
      );
    }

    it("offers the App Hang keys when the event is an app hang", async () => {
      await renderPageWithAppHang("killed");
      expectAppHangKeysOffered(true);
    });

    it("does not offer the App Hang keys when the event is an exception", async () => {
      await renderPageWithEvent({});
      expectAppHangKeysOffered(false);
    });

    it("does not offer the App Hang keys when the first response has no events", async () => {
      detailsLoaded({ results: null, meta: { previous: false, next: false } });
      await renderPage();
      expectAppHangKeysOffered(false);
    });

    it("stops offering the App Hang keys when a later response has no events", async () => {
      const { rerender } = await act(
        async () => await renderPageWithAppHang("killed"),
      );
      detailsLoaded({ results: null, meta: { previous: false, next: false } });
      await act(async () => rerenderPage(rerender));
      expectAppHangKeysOffered(false);
    });

    it("offers the App Hang keys when an app hang event loads after a response with no events", async () => {
      detailsLoaded({ results: null, meta: { previous: false, next: false } });
      const { rerender } = await renderPage();
      detailsLoaded({
        results: [
          {
            ...sampleErrorEvent,
            type: "app_hang",
            exception: null,
            app_hang: { stacktrace: "", thread_name: "", state: "killed" },
          },
        ],
        meta: { previous: false, next: false },
      });
      rerenderPage(rerender);
      expectAppHangKeysOffered(true);
    });

    it("applies an App Hang condition from the URL when no events load", async () => {
      mockRouter.setUrl("?filter_expr=app_hang_state:in:Killed");
      detailsLoaded({ results: null, meta: { previous: false, next: false } });
      await renderPage();

      expect(screen.getByTestId("filter-bar-expr")).toHaveTextContent(
        "app_hang_state:in:Killed",
      );
      expectAppHangKeysOffered(false);
      expect(mockUseErrorsDetailsQuery).toHaveBeenLastCalledWith(
        expect.objectContaining({ filterExpr: "app_hang_state:in:Killed" }),
        "g1",
        0,
      );
    });

    it("applies an App Hang condition from the URL when the event is an exception", async () => {
      mockRouter.setUrl(
        `?filter_expr=${encodeURIComponent("app_hang_state:in:Killed OR os_name:in:android")}`,
      );
      await renderPageWithEvent({});

      expect(screen.getByText(/Id: event-1/)).toBeInTheDocument();
      expect(screen.getByTestId("filter-bar-expr")).toHaveTextContent(
        "app_hang_state:in:Killed OR os_name:in:android",
      );
      expectAppHangKeysOffered(false);
      expect(mockUseErrorsDetailsQuery).toHaveBeenLastCalledWith(
        expect.objectContaining({
          filterExpr: "app_hang_state:in:Killed OR os_name:in:android",
        }),
        "g1",
        0,
      );
    });
  });

  it("hides the duration pill when the event is an exception", async () => {
    await renderPageWithEvent({});
    expect(
      screen.queryByTestId("exception-detail-duration"),
    ).not.toBeInTheDocument();
  });

  it("renders num_code, code, meta, and custom attributes rows when present", async () => {
    await renderPageWithEvent({
      num_code: 137,
      code: "OUT_OF_MEMORY",
      meta: {
        error_domain: "PaymentDomain",
        recoverable: false,
      },
      user_defined_attribute: {
        user_tier: "premium",
        account_age_days: 142,
      },
    });

    expect(screen.getByText("num_code")).toBeInTheDocument();
    expect(screen.getByText("137")).toBeInTheDocument();
    expect(screen.getByText("code")).toBeInTheDocument();
    expect(screen.getByText("OUT_OF_MEMORY")).toBeInTheDocument();
    expect(screen.getByText("meta")).toBeInTheDocument();
    expect(screen.getByText(/error_domain/)).toBeInTheDocument();
    expect(screen.getByText("custom attributes")).toBeInTheDocument();
    expect(screen.getByText(/user_tier/)).toBeInTheDocument();
    expect(screen.getByText(/premium/)).toBeInTheDocument();
  });

  it("prefers the exception's thread name over the attribute", async () => {
    await renderPageWithEvent({
      exception: {
        title: "SIGABRT@ViewController.swift",
        thread_name: "Thread 1 Crashed",
        stacktrace: "0   DemoApp   main",
        message: "",
        cause: "",
        memory_error: null,
      },
    });

    expect(
      screen.getByRole("button", { name: "Thread: Thread 1 Crashed" }),
    ).toBeInTheDocument();
  });

  it("renders name and message rows for an NSException", async () => {
    await renderPageWithEvent({
      exception: {
        title: "SIGABRT@ViewController.swift",
        name: "NSRangeException",
        stacktrace: "Thread 0 Crashed:",
        message: "index 1 beyond bounds for empty array",
        cause: "",
        memory_error: null,
      },
    });

    const rows = screen.getAllByTestId("exception-detail-attribute");
    expect(rows[0]).toHaveTextContent("nameNSRangeException");
    expect(rows[1]).toHaveTextContent(
      "messageindex 1 beyond bounds for empty array",
    );
  });

  it("omits the message row when the exception has no name", async () => {
    await renderPageWithEvent({
      exception: {
        title: "NullPointerException@Main.kt",
        name: "",
        stacktrace: "NullPointerException: value is null",
        message: "value is null",
        cause: "",
        memory_error: null,
      },
    });

    expect(screen.queryByText("name")).not.toBeInTheDocument();
    expect(screen.queryByText("message")).not.toBeInTheDocument();
  });

  it("omits num_code, code, meta, and custom attributes rows when absent", async () => {
    await renderPageWithEvent({});
    expect(screen.queryByText("num_code")).not.toBeInTheDocument();
    expect(screen.queryByText("code")).not.toBeInTheDocument();
    expect(screen.queryByText("meta")).not.toBeInTheDocument();
    expect(screen.queryByText("custom attributes")).not.toBeInTheDocument();
  });

  // The events endpoint returns num_code (number or null), code (string), and
  // meta (object or null) independently, so any combination can arrive. Each
  // row shows only when its value is available: num_code when it is a number
  // (including 0), code when it is a non-empty string, meta when it is a
  // non-null object with keys. The three cases below mirror real iOS error
  // payloads where that mix occurs.

  it("shows num_code 0 and meta, hides empty code", async () => {
    await renderPageWithEvent({
      num_code: 0,
      code: "",
      meta: {
        NSFilePath: "//invalid/file",
        NSURL: null,
        NSUnderlyingError: null,
        NSUserStringVariant: ["Remove"],
      },
    });

    expect(screen.getByText("num_code")).toBeInTheDocument();
    expect(screen.getByText("meta")).toBeInTheDocument();
    expect(screen.getByText(/NSFilePath/)).toBeInTheDocument();
    expect(screen.queryByText("code")).not.toBeInTheDocument();
  });

  it("shows num_code 0 and code, hides null meta", async () => {
    await renderPageWithEvent({
      num_code: 0,
      code: "NamedException, Something happened",
      meta: null,
    });

    expect(screen.getByText("num_code")).toBeInTheDocument();
    expect(screen.getByText("code")).toBeInTheDocument();
    expect(
      screen.getByText("NamedException, Something happened"),
    ).toBeInTheDocument();
    expect(screen.queryByText("meta")).not.toBeInTheDocument();
  });

  it("shows num_code, code, and meta together", async () => {
    await renderPageWithEvent({
      num_code: 260,
      code: "NSCocoaErrorDomain",
      meta: {
        NSFilePath: "/path/that/does/not/exist.txt",
        NSURL: null,
        NSUnderlyingError: null,
      },
    });

    expect(screen.getByText("num_code")).toBeInTheDocument();
    expect(screen.getByText("260")).toBeInTheDocument();
    expect(screen.getByText("code")).toBeInTheDocument();
    expect(screen.getByText("NSCocoaErrorDomain")).toBeInTheDocument();
    expect(screen.getByText("meta")).toBeInTheDocument();
    expect(screen.getByText(/NSFilePath/)).toBeInTheDocument();
  });

  it("hides the meta row when meta is an empty object", async () => {
    await renderPageWithEvent({ meta: {} });
    expect(screen.queryByText("meta")).not.toBeInTheDocument();
  });

  describe("pagination", () => {
    it("opens the first stack trace for each event after clicking Next", async () => {
      mockUseErrorsDetailsQuery.mockImplementation(
        (_filter, _groupId, offset) => ({
          data: {
            results: [
              offset === 0
                ? sampleErrorEvent
                : { ...sampleErrorEvent, id: "event-2" },
            ],
            meta: { previous: offset > 0, next: offset === 0 },
          },
          status: "success",
          isFetching: false,
          error: null,
        }),
      );
      await renderPage();

      const mainThread = screen.getByRole("button", { name: "Thread: main" });
      expect(mainThread).toHaveAttribute("data-panel-open");
      fireEvent.click(mainThread);
      expect(mainThread).not.toHaveAttribute("data-panel-open");

      await act(async () => {
        fireEvent.click(screen.getByTestId("next-button"));
      });

      expect(screen.getByText(/Id: event-2/)).toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: "Thread: main" }),
      ).toHaveAttribute("data-panel-open");
    });

    it("Next click increments the pagination offset by 1", async () => {
      detailsLoaded();
      await renderPage();

      const nextButton = await screen.findByTestId("next-button");
      await act(async () => {
        fireEvent.click(nextButton);
      });
      expect(mockRouter.urlParams()).toEqual({ ...settled, po: "1" });
      expect(mockUseErrorsDetailsQuery).toHaveBeenLastCalledWith(
        expect.objectContaining({ appId: "app-1" }),
        "g1",
        1,
      );
    });

    it("Prev click does not go below 0", async () => {
      mockRouter.setUrl("?po=1");
      detailsLoaded({
        ...sampleErrorsDetails,
        meta: { previous: true, next: true },
      });
      await renderPage();

      const prevButton = await screen.findByTestId("prev-button");
      await act(async () => {
        fireEvent.click(prevButton);
      });
      expect(mockRouter.urlParams()).toEqual({ ...settled, po: "0" });

      await act(async () => {
        fireEvent.click(prevButton);
      });
      expect(mockRouter.urlParams()).toEqual({ ...settled, po: "0" });
    });

    it("resets the pagination offset when the filter changes", async () => {
      mockRouter.setUrl("?po=1");
      detailsLoaded();
      await renderPage();

      await act(async () => {
        fireEvent.click(screen.getByTestId("filter-bar-apply"));
      });

      expect(mockRouter.urlParams()).toEqual({
        ...settled,
        po: "0",
        filter_expr: "os_name:in:android",
      });
    });
  });
});
