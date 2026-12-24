"use client";

import Link from "next/link";
import { type App, type SpanName } from "../../api/api_calls";
import type { FilterExprIssue } from "../../api/api_error";
import type { FilterKey } from "../../api/filter_types";
import { underlineLinkStyle } from "../../utils/shared_styles";
import Onboarding from "../onboarding";
import { Skeleton } from "../skeleton";
import DropdownSelect, { DropdownSelectType } from "../dropdown_select";
import DateRangeSelect, {
  DateRange,
  type DateSelection,
  type UncheckedDateRange,
} from "../date_range_select";
import ConditionInput from "../dynamic_query/condition_input";
import AppSelect from "./app_select";
import type { FilterStatus } from "./resolve_filters";

export type FilterSelection = {
  app: App;
  date: DateSelection;
  filterExpr: string | null;
  spanName: string | null;
  discarded: boolean;
};

export type FilterChange = Partial<{
  appId: string;
  dateRange: UncheckedDateRange;
  filterExpr: string | null;
  spanName: string | null;
}>;

interface FilterBarProps {
  entity: string;
  teamId: string;
  placeholder?: string;
  status: FilterStatus;
  value: FilterSelection | null;
  apps: App[];
  keys: FilterKey[] | null;
  keyGroups: string[];
  customKeysTruncated: boolean;
  keysUnavailable: boolean;
  spanNames?: SpanName[] | null;
  filterExprIssues?: FilterExprIssue[] | null;
  showAppSelect?: boolean;
  // False hides the filter expression editor and keeps the app and date
  // range controls.
  showFilterExpr?: boolean;
  // False hides the date range control, for consumers who handle their own
  // date range.
  showDateRange?: boolean;
  onChange: (change: FilterChange) => void;
}

export default function FilterBar({
  entity,
  teamId,
  placeholder = "Filter…",
  status,
  value,
  apps,
  keys,
  keyGroups,
  customKeysTruncated,
  keysUnavailable,
  spanNames,
  filterExprIssues,
  showAppSelect = true,
  showFilterExpr = true,
  showDateRange = true,
  onChange,
}: FilterBarProps) {
  if (status.kind === "no-apps") {
    return (
      <p className="font-body">
        Looks like you don&apos;t have any apps yet. Get started by{" "}
        <Link className={underlineLinkStyle} href="apps">
          creating your first app!
        </Link>
      </p>
    );
  }

  // A team with no apps, or an app that has not reported an event yet, gets
  // the integration wizard in place of the filters. The app selector stays so
  // the user can change apps.
  if (status.kind === "onboarding") {
    return (
      <div className="flex flex-col w-full">
        {status.reason === "not-onboarded" &&
          showAppSelect &&
          value !== null && (
            <>
              <div className="flex flex-wrap gap-4 items-center w-full">
                <AppSelect
                  apps={apps}
                  selected={value.app}
                  onChange={(picked) => onChange({ appId: picked.id })}
                />
              </div>
              <div className="py-4" />
            </>
          )}
        <Onboarding teamId={teamId} />
      </div>
    );
  }

  const loading = value === null || keys === null;

  return (
    <div className="flex flex-wrap gap-4 items-start w-full">
      {showAppSelect &&
        (loading ? (
          <Skeleton className="h-9 w-37.5" />
        ) : (
          <AppSelect
            apps={apps}
            selected={value.app}
            onChange={(app) =>
              onChange({ appId: app.id, filterExpr: null, spanName: null })
            }
          />
        ))}
      {showDateRange &&
        (loading ? (
          <Skeleton className="h-9 w-37.5" />
        ) : (
          <DateRangeSelect
            selection={value.date}
            onChange={(selection) =>
              onChange({
                dateRange:
                  selection.dateRange === DateRange.Custom
                    ? selection
                    : { ...selection, startDate: null, endDate: null },
              })
            }
          />
        ))}
      {!loading &&
        spanNames !== undefined &&
        (spanNames === null ? (
          <Skeleton className="h-9 w-37.5" />
        ) : spanNames.length > 0 ? (
          <DropdownSelect
            title="Span Name"
            type={DropdownSelectType.SingleString}
            items={spanNames.map(({ span_name, is_root }) => ({
              value: span_name,
              label: span_name,
              badge: is_root ? "root" : "child",
            }))}
            initialSelected={value.spanName ?? spanNames[0].span_name}
            onChangeSelected={(item) => {
              const name = item as string;
              if (name !== value.spanName) {
                onChange({ spanName: name });
              }
            }}
          />
        ) : null)}

      {showFilterExpr && (
        <ConditionInput
          source={{ entity }}
          scope={{
            appId: value?.app.id ?? "",
            date: value?.date ?? null,
            spanName: value?.spanName ?? null,
            discarded: value?.discarded ?? false,
          }}
          placeholder={placeholder}
          filterExpr={value?.filterExpr ?? null}
          keys={loading ? null : keys}
          keyGroups={keyGroups}
          customKeysTruncated={customKeysTruncated}
          keysUnavailable={keysUnavailable}
          filterExprIssues={filterExprIssues}
          onChange={(filterExpr) => onChange({ filterExpr })}
        />
      )}
    </div>
  );
}
