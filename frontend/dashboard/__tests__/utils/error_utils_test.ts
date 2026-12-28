import { errorGroupPath, errorGroupTitle } from "@/app/utils/error_utils";
import { describe, expect, it } from "@jest/globals";

describe("errorGroupTitle", () => {
  it("joins the file and method and adds parentheses to the method", () => {
    expect(errorGroupTitle("Repo.kt", "load")).toBe("Repo.kt: load()");
  });

  it("keeps a method that already ends with its parameter list", () => {
    expect(errorGroupTitle("Repo.kt", "load(int)")).toBe("Repo.kt: load(int)");
  });

  it("keeps an Objective-C method that ends with a bracket", () => {
    expect(errorGroupTitle("Cart.m", "-[Cart checkout]")).toBe(
      "Cart.m: -[Cart checkout]",
    );
  });

  it("names a missing file and method as unknown", () => {
    expect(errorGroupTitle("", "")).toBe("unknown_file: unknown_method()");
    expect(errorGroupTitle("", "load")).toBe("unknown_file: load()");
    expect(errorGroupTitle("Repo.kt", "")).toBe("Repo.kt: unknown_method()");
  });
});

describe("errorGroupPath", () => {
  it("links to the group for the team and app", () => {
    expect(errorGroupPath("team-1", "app-1", "group-1")).toBe(
      "/team-1/errors/app-1/group-1",
    );
  });
});
