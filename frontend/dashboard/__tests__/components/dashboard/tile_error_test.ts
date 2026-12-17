import { describe, expect, it } from "@jest/globals";

import { ApiError } from "@/app/api/api_error";
import { tileQueryErrorMessage } from "@/app/components/dashboard/tile_error";

const generic = "Error running the query, please try again";

describe("tileQueryErrorMessage", () => {
  it.each([
    ["a 400 error", new ApiError(400, "unknown field os"), "unknown field os"],
    [
      "a refused filter",
      new ApiError(400, "invalid_filter_expr", [
        { message: 'Key "version_name" carries more than 200 values' },
        { message: 'Key "os_version" carries more than 200 values' },
      ]),
      'Key "version_name" carries more than 200 values (+1 more)',
    ],
    [
      "a 422 error",
      new ApiError(422, "query is too large"),
      "query is too large",
    ],
    ["a 500 error", new ApiError(500, "internal detail"), generic],
    ["a 404 error", new ApiError(404, "not found"), generic],
    ["an error that is not an ApiError", new Error("network down"), generic],
  ])("returns the expected message for %s", (_, error, expected) => {
    expect(tileQueryErrorMessage(error)).toBe(expected);
  });
});
