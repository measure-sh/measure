"use client";

import { ApiError, filterExprIssuesIn } from "@/app/api/api_error";
import { CircleAlert } from "lucide-react";
import EmptyState from "../empty_state";

// A 400 response means the spec or a picked control value is not valid, and
// a 422 response means the query is over the processing limits. The message
// says what to change.
export function tileQueryErrorMessage(error: Error): string {
  const [first, ...rest] = filterExprIssuesIn(error) ?? [];
  if (first) {
    return rest.length === 0
      ? first.message
      : `${first.message} (+${rest.length} more)`;
  }
  return error instanceof ApiError &&
    (error.status === 400 || error.status === 422)
    ? error.message
    : "Error running the query, please try again";
}

export default function TileError({ message }: { message: string }) {
  return (
    // The message can be long, so the panel scrolls and its text can be
    // selected.
    <EmptyState
      icon={CircleAlert}
      title="Query failed"
      description={
        <span className="text-destructive whitespace-pre-wrap break-words select-text">
          {message}
        </span>
      }
      className="no-drag h-full min-h-0 overflow-auto p-2 border-none cursor-auto"
    />
  );
}
