import { describe, expect, it } from "@jest/globals";
import type { FilterKey } from "@/app/api/filter_types";
import { findKey, namedKey } from "@/app/components/dynamic_query/keys";

const key = (name: string, extra: Partial<FilterKey> = {}) =>
  ({ name, label: name, ...extra }) as unknown as FilterKey;

const version = key("version_name");
const header = key("request_header", {
  label: "Request header",
  name_prefix: "request_header.",
});
const keys = [version, header];

describe("namedKey", () => {
  it("completes a prefixed key with the typed name", () => {
    expect(namedKey(header, "X-Region")).toEqual({
      ...header,
      name: "request_header.X-Region",
      label: "Request header: X-Region",
      name_prefix: undefined,
    });
  });
});

describe("findKey", () => {
  it.each([
    ["a listed key", "version_name", version],
    ["a prefixed name", "request_header.X-Region", "named"],
    ["a name that is only the prefix", "request_header.", undefined],
    ["a name that is not listed", "unknown", undefined],
  ])("finds %s", (_case, name, expected) => {
    const found = findKey(keys, name);

    if (expected === "named") {
      expect(found).toEqual(namedKey(header, "X-Region"));
    } else {
      expect(found).toEqual(expected);
    }
  });

  it("prefers a key listed under the exact name over a prefix key", () => {
    const exact = key("request_header.Host");

    expect(findKey([header, exact], "request_header.Host")).toBe(exact);
  });
});
