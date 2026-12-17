import { ApiError } from "@/app/api/api_error";
import TileEditor from "@/app/components/dashboard/tile_editor";
import { toastNegative, toastPositive } from "@/app/components/toast";
import { DateRange, toDateSelection } from "@/app/components/date_range_select";
import { beforeEach, describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import { act, fireEvent, render, screen, within } from "@testing-library/react";

const mockSaveTile = jest.fn();
const onPreview = jest.fn();
const onSaved = jest.fn();
const mockRefetch = jest.fn();
const mockPreviewQuery = jest.fn();
let mockPreview: any = {};
let mockSavePending = false;
let mockCollections = { isSuccess: true, isError: false };
// The field list status for each collection that failed to load.
let mockFieldStatus: Record<string, "error"> = {};
const mockLoadFields = jest.fn();

jest.mock("@/app/query/hooks", () => ({
  __esModule: true,
  useTileQueryPreviewQuery: (...args: unknown[]) => {
    mockPreviewQuery(...args);
    return { refetch: mockRefetch, ...mockPreview };
  },
  useTileCollectionsQuery: () => mockCollections,
  useSaveDashboardTileMutation: () => ({
    isPending: mockSavePending,
    mutateAsync: mockSaveTile,
  }),
}));

jest.mock("@/app/components/toast", () => ({
  toastNegative: jest.fn(),
  toastPositive: jest.fn(),
}));

jest.mock("@/app/components/dashboard/tile_builder", () => ({
  __esModule: true,
  default: ({ spec, onChange }: any) => (
    <div>
      <span>{`builder chart ${spec.chart_type}`}</span>
      <input aria-label="builder draft" />
      <button type="button" onClick={() => onChange(validSpec)}>
        builder change
      </button>
      <button
        type="button"
        onClick={() => onChange({ ...validSpec, chart_type: "stat_sparkline" })}
      >
        builder other
      </button>
      <button
        type="button"
        onClick={() => onChange({ ...validSpec, controls: ["os_name"] })}
      >
        builder controls
      </button>
      <button
        type="button"
        onClick={() =>
          onChange({
            chart_type: "stat_sparkline",
            calculations: [
              { ...validSpec.calculations[0], collection: "spans" },
            ],
          })
        }
      >
        builder spans
      </button>
      <button
        type="button"
        onClick={() =>
          onChange({
            ...validSpec,
            calculations: [{ ...validSpec.calculations[0], name: "Bad Name" }],
          })
        }
      >
        builder invalid
      </button>
    </div>
  ),
  useLoadSpecFields: () => mockLoadFields,
  // A loaded list has status none, so only checks that do not need fields run.
  useSpecFields: (_appId: string, spec: any) => {
    const statuses = spec.calculations.map(
      (calc: any) => mockFieldStatus[calc.collection],
    );
    const status = statuses.includes("error") ? "error" : "none";
    return { shared: { status, collections: [] }, byCollection: {} };
  },
}));

jest.mock("@/app/components/dashboard/tile_controls", () => ({
  ...jest.requireActual("@/app/components/dashboard/tile_controls"),
  __esModule: true,
  default: ({ spec, onChange }: any) => (
    <div>
      <span>{`controls for ${spec === null ? "no spec" : spec.chart_type}`}</span>
      <button
        type="button"
        onClick={() =>
          onChange("os_name", {
            key_name: "os_name",
            operator: "in",
            values: [{ text: "ios" }],
          })
        }
      >
        pick ios
      </button>
    </div>
  ),
}));

jest.mock("@/app/components/dashboard/tile_plot", () => ({
  __esModule: true,
  default: ({ chartType, result }: any) => (
    <div>{`plot ${chartType} ${JSON.stringify(result)}`}</div>
  ),
}));

jest.mock("@/app/components/skeleton", () => ({
  ...jest.requireActual("@/app/components/skeleton"),
  SkeletonPlot: () => <div>loading preview</div>,
}));

const validSpec = {
  chart_type: "stat",
  calculations: [{ name: "crashes", collection: "events", op: "count" }],
};
const addCalculation = "Add a calculation";
const fixSpec = "Fix the problems in the spec";
const giveName = "Give the tile a name";

const range = toDateSelection({
  dateRange: DateRange.Last6Hours,
  startDate: null,
  endDate: null,
})!;

const existingTile = {
  id: "tile-1",
  dashboard_id: "dashboard-1",
  name: "Crashes",
  description: "Crash count",
  spec: validSpec,
  layout: { x: 0, y: 0, w: 6, h: 4 },
  updated_at: "",
} as any;

const onOpenChange = jest.fn();

const editorElement = (target: any, open = true) => (
  <TileEditor
    appId="app-1"
    dashboardId="dashboard-1"
    target={target}
    range={range}
    open={open}
    onOpenChange={onOpenChange}
    onPreview={onPreview}
    onSaved={onSaved}
  />
);

const newTarget = { layout: { x: 1, y: 2, w: 3, h: 4 } };

const openEditor = (target: any = newTarget) => render(editorElement(target));

// A change to other collections applies after their fields load.
const click = (text: string) =>
  act(async () => {
    fireEvent.click(screen.getByText(text));
  });

const setName = (name: string) =>
  fireEvent.change(screen.getByLabelText("Name"), { target: { value: name } });

const openValid = async () => {
  openEditor();
  setName("Crashes");
  await click("builder change");
};

const runButton = () => screen.getByRole("button", { name: "Run" });
const run = () => fireEvent.click(runButton());
const submit = () =>
  screen.getByRole("button", { name: /^(Add tile|Save changes)$/ });
const save = () =>
  act(async () => {
    fireEvent.click(submit());
  });

beforeEach(() => {
  jest.clearAllMocks();
  mockPreview = { status: "pending", isFetching: false };
  mockSavePending = false;
  mockCollections = { isSuccess: true, isError: false };
  mockFieldStatus = {};
  mockLoadFields.mockResolvedValue(undefined);
  mockSaveTile.mockResolvedValue(undefined);
});

describe("TileEditor dialog", () => {
  it("shows an empty form with the docs link, a run prompt, and a name request for a new tile", () => {
    openEditor();
    expect(
      screen.getByRole("heading", { name: "Add tile" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "docs" })).toHaveAttribute(
      "href",
      "/docs/dashboards",
    );
    for (const label of ["Name", "Description"]) {
      expect(screen.getByLabelText(label)).toHaveValue("");
      expect(screen.getByLabelText(label)).toHaveAttribute("maxlength", "256");
    }
    expect(screen.getByText("Spec")).toBeInTheDocument();
    expect(screen.getByText("builder chart line_time")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "JSON" })).toBeNull();

    expect(screen.getByText("Preview your tile")).toBeInTheDocument();
    expect(screen.getByText("controls for no spec")).toBeInTheDocument();
    expect(mockPreviewQuery).toHaveBeenLastCalledWith(
      "app-1",
      null,
      range,
      null,
    );

    expect(submit()).toBeDisabled();
    expect(screen.getByText(giveName)).toBeInTheDocument();
    expect(screen.getAllByText(addCalculation)).toHaveLength(1);
  });

  it("fills the form from an existing tile without a docs link, and enables Save changes only after the tile differs from the saved one", async () => {
    openEditor(existingTile);
    expect(
      screen.getByRole("heading", { name: "Edit tile" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "docs" })).toBeNull();
    expect(screen.getByLabelText("Name")).toHaveValue("Crashes");
    expect(screen.getByLabelText("Description")).toHaveValue("Crash count");
    expect(screen.getByText("builder chart stat")).toBeInTheDocument();

    expect(submit()).toBeDisabled();
    setName("Other");
    expect(submit()).toBeEnabled();
    setName("Crashes ");
    expect(submit()).toBeDisabled();
    expect(screen.queryByText(/^(Give|Add|Fix)/)).toBeNull();
    await click("builder other");
    expect(submit()).toBeEnabled();
  });

  it("renders nothing while closed", () => {
    render(editorElement(newTarget, false));
    expect(screen.queryByLabelText("Name")).toBeNull();
  });

  it("discards edits when the editor is cancelled and opened again", () => {
    const { rerender } = openEditor(existingTile);
    setName("Changed");
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onOpenChange).toHaveBeenCalledWith(false);

    rerender(editorElement(existingTile, false));
    rerender(editorElement(existingTile, true));
    expect(screen.getByLabelText("Name")).toHaveValue("Crashes");
  });
});

describe("TileEditor field loading", () => {
  it("keeps the current spec and disables Run and Save while a change's fields load, then applies the change", async () => {
    let finishLoad = () => {};
    mockLoadFields.mockReturnValueOnce(
      new Promise<void>((resolve) => (finishLoad = resolve)),
    );
    openEditor(existingTile);
    setName("Changed");
    await click("builder spans");
    expect(mockLoadFields).toHaveBeenCalledWith(
      expect.objectContaining({ chart_type: "stat_sparkline" }),
    );
    expect(
      screen.getByText("builder chart stat").closest("[inert]"),
    ).not.toBeNull();
    expect(runButton()).toBeDisabled();
    expect(submit()).toBeDisabled();

    await act(async () => finishLoad());
    expect(
      screen.getByText("builder chart stat_sparkline").closest("[inert]"),
    ).toBeNull();
    expect(runButton()).toBeEnabled();
    expect(submit()).toBeEnabled();
  });

  it("keeps the current spec and resets the builder inputs to it with a toast when a change's fields fail to load", async () => {
    mockLoadFields.mockRejectedValueOnce(new Error("boom"));
    openEditor(existingTile);
    fireEvent.change(screen.getByLabelText("builder draft"), {
      target: { value: "spans" },
    });
    await click("builder spans");
    expect(screen.getByLabelText("builder draft")).toHaveValue("");
    expect(toastNegative).toHaveBeenCalledWith(
      "Error loading fields, please try again",
    );
    expect(screen.getByText("builder chart stat")).toBeInTheDocument();
    expect(runButton()).toBeEnabled();
    expect(onOpenChange).not.toHaveBeenCalled();
  });

  it("applies a change that uses the same field lists without loading them", async () => {
    openEditor(existingTile);
    await click("builder other");
    expect(mockLoadFields).not.toHaveBeenCalled();
    expect(
      screen.getByText("builder chart stat_sparkline"),
    ).toBeInTheDocument();
  });

  it.each([
    ["fields", () => (mockFieldStatus = { events: "error" })],
    [
      "collections",
      () => (mockCollections = { isSuccess: false, isError: true }),
    ],
  ])(
    "closes the editor with a toast when the %s fail to load on open",
    (_, fail) => {
      fail();
      openEditor(existingTile);
      expect(toastNegative).toHaveBeenCalledWith(
        "Error loading tile editor, please try again",
      );
      expect(onOpenChange).toHaveBeenCalledWith(false);
    },
  );
});

describe("TileEditor preview", () => {
  it("enables Run without a reason for a valid spec, and queries the preview with the spec, range and no filter when the user runs it", async () => {
    await openValid();
    expect(runButton()).toBeEnabled();
    expect(screen.queryByText(addCalculation)).toBeNull();
    expect(screen.queryByText(fixSpec)).toBeNull();

    run();
    expect(onPreview).toHaveBeenCalledWith(validSpec);
    expect(mockPreviewQuery).toHaveBeenLastCalledWith(
      "app-1",
      validSpec,
      range,
      null,
    );
    expect(screen.getByText("controls for stat")).toBeInTheDocument();
  });

  it("adds the picked control values to the preview query as a filter, and ignores removed controls", async () => {
    openEditor();
    await click("builder controls");
    run();
    fireEvent.click(screen.getByText("pick ios"));
    expect(mockPreviewQuery).toHaveBeenLastCalledWith(
      "app-1",
      { ...validSpec, controls: ["os_name"] },
      range,
      "os_name:in:ios",
    );

    await click("builder change");
    run();

    expect(mockPreviewQuery).toHaveBeenLastCalledWith(
      "app-1",
      validSpec,
      range,
      null,
    );
  });

  it("refetches when Run is clicked again with the same spec, but not after the spec changes", async () => {
    await openValid();
    run();
    expect(mockRefetch).not.toHaveBeenCalled();
    run();
    expect(mockRefetch).toHaveBeenCalledTimes(1);
    expect(onPreview).toHaveBeenCalledTimes(2);

    await click("builder other");
    run();
    expect(mockRefetch).toHaveBeenCalledTimes(1);
    expect(mockPreviewQuery).toHaveBeenLastCalledWith(
      "app-1",
      { ...validSpec, chart_type: "stat_sparkline" },
      range,
      null,
    );
  });

  it("shows a skeleton and disables Run while the preview loads", async () => {
    mockPreview = { status: "pending", isFetching: true };
    await openValid();
    expect(screen.getByText("loading preview")).toBeInTheDocument();
    expect(runButton()).toBeDisabled();
  });

  it("shows the result in the plot for the spec's chart type", async () => {
    await openValid();
    run();
    mockPreview = { status: "success", isFetching: false, data: { rows: 1 } };
    // The mocked query hook reads mockPreview on every render, so editing
    // the description renders the editor again with the preview result.
    fireEvent.change(screen.getByLabelText("Description"), {
      target: { value: "x" },
    });
    expect(screen.getByText('plot stat {"rows":1}')).toBeInTheDocument();
  });

  it("shows the query error message", () => {
    mockPreview = {
      status: "error",
      isFetching: false,
      error: new ApiError(400, "unknown field os"),
    };
    openEditor();
    expect(screen.getByText("Query failed")).toBeInTheDocument();
    expect(screen.getByText("unknown field os")).toBeInTheDocument();
  });
});

describe("TileEditor saving", () => {
  it("saves a new tile with a trimmed name and description, layout, and spec", async () => {
    openEditor();
    await click("builder change");
    setName("  Crashes  ");
    fireEvent.change(screen.getByLabelText("Description"), {
      target: { value: "  per hour  " },
    });
    await save();
    expect(mockSaveTile).toHaveBeenCalledWith({
      appId: "app-1",
      dashboardId: "dashboard-1",
      target: newTarget,
      draft: {
        name: "Crashes",
        description: "per hour",
        spec: validSpec,
      },
    });
    expect(onSaved).toHaveBeenCalledWith(validSpec);
    expect(toastPositive).toHaveBeenCalledWith("Tile Crashes has been saved");
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("saves changes to an existing tile by its id", async () => {
    openEditor(existingTile);
    fireEvent.change(screen.getByLabelText("Description"), {
      target: { value: "new" },
    });
    await save();
    expect(mockSaveTile).toHaveBeenCalledWith(
      expect.objectContaining({ target: { tileId: "tile-1" } }),
    );
  });

  it.each([
    ["the name is empty", " ", "builder change", giveName, true],
    ["the spec has no calculations", "Crashes", null, addCalculation, false],
    ["the spec has a problem", "Crashes", "builder invalid", fixSpec, false],
  ])(
    "disables Save, and Run for a spec problem, and explains why when %s",
    async (_, name, button, reason, runs) => {
      openEditor();
      setName(name);
      if (button !== null) {
        await click(button);
      }
      expect(submit()).toBeDisabled();
      expect(screen.getAllByText(reason).length).toBeGreaterThan(0);
      expect(runButton().hasAttribute("disabled")).toBe(!runs);
      run();
      expect(onPreview).toHaveBeenCalledTimes(runs ? 1 : 0);
    },
  );

  it("disables the save button while saving", async () => {
    mockSavePending = true;
    await openValid();
    expect(submit()).toBeDisabled();
  });

  it("shows a 400 error on the spec and in a toast, and keeps the editor open", async () => {
    mockSaveTile.mockRejectedValueOnce(new ApiError(400, "unknown collection"));
    await openValid();
    await save();
    expect(screen.getByText("Query failed")).toBeInTheDocument();
    expect(screen.getByText("unknown collection")).toBeInTheDocument();
    expect(toastNegative).toHaveBeenCalledWith(
      "Error saving tile: unknown collection",
    );
    expect(onOpenChange).not.toHaveBeenCalled();
    expect(onSaved).not.toHaveBeenCalled();
    expect(toastPositive).not.toHaveBeenCalled();
  });

  it.each([
    [
      "another client error",
      new ApiError(404, "dashboard not found"),
      "Error saving tile: dashboard not found",
    ],
    ["a server error", new ApiError(500, "db down"), "Error saving tile"],
    [
      "an error that is not an ApiError",
      new Error("offline"),
      "Error saving tile",
    ],
  ])("shows a toast and no spec error for %s", async (_, error, message) => {
    mockSaveTile.mockRejectedValueOnce(error);
    await openValid();
    await save();
    expect(toastNegative).toHaveBeenCalledWith(message);
    expect(screen.queryByText("Query failed")).toBeNull();
    expect(onOpenChange).not.toHaveBeenCalled();
    expect(onSaved).not.toHaveBeenCalled();
  });
});
