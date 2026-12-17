import type { Dashboard } from "@/app/api/api_calls";
import { ApiError } from "@/app/api/api_error";
import DashboardEditor from "@/app/components/dashboard/editor";
import { beforeEach, describe, expect, it } from "@jest/globals";
import "@testing-library/jest-dom";
import { act, fireEvent, render, screen } from "@testing-library/react";

const mockCreate = jest.fn();
const mockUpdate = jest.fn();
const mockToastPositive = jest.fn();
const mockToastNegative = jest.fn();
let mockPending = false;

jest.mock("@/app/query/hooks", () => ({
  __esModule: true,
  useCreateDashboardMutation: () => ({
    mutateAsync: mockCreate,
    isPending: mockPending,
  }),
  useUpdateDashboardMutation: () => ({
    mutateAsync: mockUpdate,
    isPending: false,
  }),
}));

jest.mock("@/app/components/toast", () => ({
  toastPositive: (...args: unknown[]) => mockToastPositive(...args),
  toastNegative: (...args: unknown[]) => mockToastNegative(...args),
}));

const dashboard: Dashboard = {
  id: "dashboard-1",
  app_id: "app-1",
  name: "Stability",
  description: "Crash charts",
  pinned: false,
  created_by: "user-1",
  created_by_email: "ana@example.com",
  created_at: "2026-09-01T00:00:00Z",
  updated_at: "2026-10-06T12:00:00Z",
  tiles: [],
};

function renderEditor(existing: Dashboard | null = null, open = true) {
  const props = {
    appId: "app-1",
    dashboard: existing,
    open,
    onOpenChange: jest.fn(),
    onSaved: jest.fn(),
  };
  const result = render(<DashboardEditor {...props} />);
  return { ...result, props };
}

const setName = (name: string) =>
  fireEvent.change(screen.getByLabelText("Name"), { target: { value: name } });

const setDescription = (description: string) =>
  fireEvent.change(screen.getByLabelText("Description"), {
    target: { value: description },
  });

const button = (name: string) => screen.getByRole("button", { name });

const submit = async () => {
  await act(async () => {
    fireEvent.submit(screen.getByLabelText("Name").closest("form")!);
  });
};

beforeEach(() => {
  jest.clearAllMocks();
  mockPending = false;
  mockCreate.mockResolvedValue({ ...dashboard, name: "New" });
  mockUpdate.mockResolvedValue({ ...dashboard, name: "Renamed" });
});

describe("DashboardEditor", () => {
  it("renders nothing while closed", () => {
    renderEditor(null, false);

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it.each([
    ["create", null, "Create dashboard", "Create dashboard", "", ""],
    [
      "edit",
      dashboard,
      "Edit dashboard",
      "Save changes",
      "Stability",
      "Crash charts",
    ],
  ])(
    "shows the %s title, button, initial name, and description",
    (_, existing, title, buttonName, name, description) => {
      renderEditor(existing);

      expect(screen.getByRole("heading", { name: title })).toBeInTheDocument();
      expect(button(buttonName)).toBeInTheDocument();
      expect(screen.getByLabelText("Name")).toHaveValue(name);
      expect(screen.getByLabelText("Description")).toHaveValue(description);
    },
  );

  it("limits the name and description to 256 characters, asks for a name, and does not save while the name is blank", async () => {
    renderEditor();

    expect(screen.getByLabelText("Name")).toHaveAttribute("maxlength", "256");
    expect(screen.getByLabelText("Description")).toHaveAttribute(
      "maxlength",
      "256",
    );
    expect(screen.getByText("Give the dashboard a name")).toBeInTheDocument();
    expect(button("Create dashboard")).toBeDisabled();
    await submit();

    setName("   ");
    expect(button("Create dashboard")).toBeDisabled();
    await submit();
    expect(mockCreate).not.toHaveBeenCalled();

    setName("Launches");
    expect(
      screen.queryByText("Give the dashboard a name"),
    ).not.toBeInTheDocument();
    expect(button("Create dashboard")).toBeEnabled();
  });

  it("disables saving an existing dashboard until the name or description changes", () => {
    renderEditor(dashboard);

    expect(button("Save changes")).toBeDisabled();
    setName("  Stability  ");
    expect(button("Save changes")).toBeDisabled();
    setName("Renamed");
    expect(button("Save changes")).toBeEnabled();
    setName("Stability");
    setDescription("Launch charts");
    expect(button("Save changes")).toBeEnabled();
  });

  it("creates a dashboard with a trimmed name and description, then closes and reports it", async () => {
    const { props } = renderEditor();

    setName("  New  ");
    setDescription("  Launch charts  ");
    await submit();

    expect(mockCreate).toHaveBeenCalledWith({
      appId: "app-1",
      draft: { name: "New", description: "Launch charts" },
    });
    expect(mockToastPositive).toHaveBeenCalledWith(
      "Dashboard New has been saved",
    );
    expect(props.onOpenChange).toHaveBeenCalledWith(false);
    expect(props.onSaved).toHaveBeenCalledWith({ ...dashboard, name: "New" });
  });

  it("updates the name and description of a dashboard", async () => {
    const { props } = renderEditor(dashboard);

    setName("Renamed");
    setDescription("Launch charts");
    await submit();

    expect(mockUpdate).toHaveBeenCalledWith({
      appId: "app-1",
      dashboardId: "dashboard-1",
      draft: { name: "Renamed", description: "Launch charts" },
    });
    expect(mockCreate).not.toHaveBeenCalled();
    expect(props.onSaved).toHaveBeenCalledTimes(1);
  });

  it.each([
    [
      "a client error",
      new ApiError(409, "Name is taken"),
      "Error saving dashboard: Name is taken",
    ],
    ["a server error", new ApiError(500, "db down"), "Error saving dashboard"],
    ["a non-API error", new Error("boom"), "Error saving dashboard"],
  ])("shows %s and keeps the form open", async (_, error, message) => {
    mockCreate.mockRejectedValueOnce(error);
    const { props } = renderEditor();

    setName("New");
    await submit();

    expect(mockToastNegative).toHaveBeenCalledWith(message);
    expect(props.onOpenChange).not.toHaveBeenCalled();
    expect(props.onSaved).not.toHaveBeenCalled();
    expect(screen.getByLabelText("Name")).toHaveValue("New");
  });

  it("disables saving while a save is pending", () => {
    mockPending = true;
    renderEditor();

    setName("New");

    expect(button("Create dashboard")).toBeDisabled();
  });

  it("closes on cancel", () => {
    const { props } = renderEditor();

    fireEvent.click(button("Cancel"));

    expect(props.onOpenChange).toHaveBeenCalledWith(false);
  });

  it("starts from the saved name again after a cancelled edit", () => {
    const { rerender, props } = renderEditor(dashboard);

    setName("Draft");
    rerender(<DashboardEditor {...props} open={false} />);
    rerender(<DashboardEditor {...props} open />);

    expect(screen.getByLabelText("Name")).toHaveValue("Stability");
  });
});
