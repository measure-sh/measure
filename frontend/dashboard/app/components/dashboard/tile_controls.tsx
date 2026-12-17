"use client";

import {
  type TileControlValues,
  type TileField,
  type TileSpec,
  tileCollections,
} from "@/app/api/api_calls";
import type { ExprTreeCondition } from "@/app/api/filter_types";
import { useTileFieldsQuery } from "@/app/query/hooks";
import { useMemo, useState } from "react";
import { Button } from "../button";
import { formatFilterExpr } from "../dynamic_query/parse";
import ValuePicker from "../dynamic_query/value_picker";

interface TileControlsProps {
  appId: string;
  spec: TileSpec | null;
  values: TileControlValues;
  onChange: (field: string, condition: ExprTreeCondition | null) => void;
}

// A null condition means all values, so the field is omitted.
export function withPicked(
  values: TileControlValues,
  field: string,
  condition: ExprTreeCondition | null,
): TileControlValues {
  const next = { ...values };
  if (condition === null) {
    delete next[field];
  } else {
    next[field] = condition;
  }
  return next;
}

export function pickControls(
  values: TileControlValues,
  fields: string[],
): TileControlValues {
  return Object.fromEntries(
    fields
      .filter((field) => values[field] !== undefined)
      .map((field) => [field, values[field]]),
  );
}

export function controlsFilterExpr(values: TileControlValues): string | null {
  const conditions = Object.values(values);
  if (conditions.length === 0) {
    return null;
  }
  return formatFilterExpr({
    logical_operator: "and",
    children: conditions.map((condition) => ({ condition })),
  });
}

// Boolean fields only support eq, so they take one value.
function controlCondition(
  field: TileField,
  picked: string[],
): ExprTreeCondition | null {
  if (picked.length === 0) {
    return null;
  }
  return {
    key_name: field.name,
    operator: field.value_type === "bool" ? "eq" : "in",
    values: picked.map((text) => ({ text })),
  };
}

export default function TileControls({
  appId,
  spec,
  values,
  onChange,
}: TileControlsProps) {
  const names = useMemo(() => spec?.controls ?? [], [spec]);
  const collections = useMemo(
    () => (spec === null ? [] : tileCollections(spec)),
    [spec],
  );
  const fieldsQuery = useTileFieldsQuery(
    appId,
    names.length === 0 ? null : collections,
    names,
  );
  if (names.length === 0 || !fieldsQuery.isSuccess) {
    return null;
  }

  const fields = fieldsQuery.data.keys;
  return names.map((name) => {
    const field = fields.find((candidate) => candidate.name === name);
    if (field === undefined || !field.control) {
      return null;
    }
    return (
      <ControlPicker
        key={name}
        appId={appId}
        collections={collections}
        field={field}
        picked={(values[name]?.values ?? []).map((value) => value.text)}
        onChange={(picked) => onChange(name, controlCondition(field, picked))}
      />
    );
  });
}

// A bool field accepts one value. Selecting it again clears the selection
// and returns the tile to all values.
function ControlPicker({
  appId,
  collections,
  field,
  picked,
  onChange,
}: {
  appId: string;
  collections: string[];
  field: TileField;
  picked: string[];
  onChange: (picked: string[]) => void;
}) {
  const [open, setOpen] = useState(false);
  const takesOneValue = field.value_type === "bool";
  return (
    <ValuePicker
      appId={appId}
      source={{ collections }}
      keyName={field.name}
      valueType={field.value_type}
      valueSuggestionMode={field.value_suggestion_mode}
      takesTypedText={false}
      takesOneValue={takesOneValue}
      selected={picked.map((text) => ({ text }))}
      onChange={(selected, done) => {
        const texts = selected.map((value) => value.text);
        onChange(
          takesOneValue && texts.length === 1 && picked[0] === texts[0]
            ? []
            : texts,
        );
        if (done) {
          setOpen(false);
        }
      }}
      open={open}
      onOpenChange={setOpen}
      trigger={
        <Button variant="outline" className="min-w-0 max-w-full select-none">
          <span className="truncate">
            {field.label}: {picked.length === 0 ? "All" : picked.join(", ")}
          </span>
        </Button>
      }
    />
  );
}
