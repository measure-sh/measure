"use client";

import {
  type TileCalculation,
  type TileField,
  type TileSpec,
  tileCollections,
} from "@/app/api/api_calls";
import ConditionInput, {
  type ConditionScope,
} from "@/app/components/dynamic_query/condition_input";
import KeyPicker from "@/app/components/dynamic_query/key_picker";
import { findKey } from "@/app/components/dynamic_query/keys";
import { operatorLabels } from "@/app/components/dynamic_query/operators";
import {
  useLoadTileFields,
  useTileCollectionsQuery,
  useTileFieldsQueries,
  useTileFieldsQuery,
} from "@/app/query/hooks";
import { ChevronsUpDown, Plus, X } from "lucide-react";
import { type ReactNode, useState } from "react";
import { Button } from "../button";
import DropdownSelect, { DropdownSelectType } from "../dropdown_select";
import { Input } from "../input";
import { Skeleton } from "../skeleton";
import {
  CALCULATION_OPS,
  CHART_TYPES,
  type FieldList,
  GRANULARITIES,
  HAVING_OPERATORS,
  MAX_LABEL_LENGTH,
  type SpecFields,
  calculationName,
  collectionFields,
  compactSpec,
  fieldList,
  fieldProblem,
  filterText,
  filterTree,
  formulaProblem,
  havingProblem,
  limitProblem,
  nameError,
  nameProblem,
  orderProblem,
  readyKeys,
  shapeProblem,
  takenNames,
  uniqueName,
  unlistedFieldNames,
  unusableNames,
  usableFor,
  usesBreakdowns,
  usesGranularity,
  usesLimit,
  valueNames,
  withoutName,
} from "./builder_spec";

type TileLabel = NonNullable<TileCalculation["label"]>;
type TileFormula = NonNullable<TileSpec["formulas"]>[number];
type TileOrder = NonNullable<TileSpec["orders"]>[number];
type TileHaving = NonNullable<TileSpec["havings"]>[number];

// Loads fields shared by the spec's collections and fields for each
// collection.
export function useSpecFields(appId: string, spec: TileSpec): SpecFields {
  const names = unlistedFieldNames(spec);
  const collections = tileCollections(spec);
  const sharedQuery = useTileFieldsQuery(appId, collections, names);
  const collectionQueries = useTileFieldsQueries(appId, collections, names);
  return {
    shared: fieldList(collections, sharedQuery),
    byCollection: Object.fromEntries(
      collections.map((collection, i) => [
        collection,
        fieldList([collection], collectionQueries[i]),
      ]),
    ),
  };
}

// Returns a function that loads the spec's field lists read by useSpecFields.
// Rejects if any list fails to load.
export function useLoadSpecFields(appId: string) {
  const loadTileFields = useLoadTileFields();
  return (spec: TileSpec) => {
    const names = unlistedFieldNames(spec);
    const collections = tileCollections(spec);
    const lists =
      collections.length === 0
        ? []
        : [collections, ...collections.map((collection) => [collection])];
    return Promise.all(lists.map((list) => loadTileFields(appId, list, names)));
  };
}

function replaceAt<T>(items: T[], index: number, item: T): T[] {
  return items.map((other, i) => (i === index ? item : other));
}

function removeAt<T>(items: T[], index: number): T[] {
  return items.filter((_, i) => i !== index);
}

interface TileBuilderProps {
  appId: string;
  spec: TileSpec;
  fields: SpecFields;
  onChange: (spec: TileSpec) => void;
}

export default function TileBuilder({
  appId,
  spec,
  fields,
  onChange,
}: TileBuilderProps) {
  const collectionsQuery = useTileCollectionsQuery(appId);
  const shared = fields.shared;

  const update = (next: TileSpec) => onChange(compactSpec(next));
  const values = valueNames(spec);
  const orderNames = takenNames(spec);

  if (!collectionsQuery.isSuccess) {
    return <Skeleton className="h-72 w-full" />;
  }
  const collectionItems = collectionsQuery.data.collections.map(
    (collection) => ({ value: collection.name, label: collection.label }),
  );

  const formulas = spec.formulas ?? [];
  const orders = spec.orders ?? [];
  const havings = spec.havings ?? [];

  const setChartType = (chartType: TileSpec["chart_type"]) => {
    const next: TileSpec = {
      ...spec,
      chart_type: chartType,
      granularity: usesGranularity(chartType) ? spec.granularity : undefined,
      limit: usesLimit(chartType) ? spec.limit : undefined,
      breakdowns: usesBreakdowns(chartType) ? spec.breakdowns : undefined,
    };
    const removed = usesBreakdowns(chartType) ? [] : (spec.breakdowns ?? []);
    update(removed.reduce((acc, name) => withoutName(acc, name), next));
  };

  const setCalculation = (index: number, calc: TileCalculation) =>
    update({
      ...spec,
      calculations: replaceAt(spec.calculations, index, calc),
    });

  const addCalculation = () => {
    const calc = {
      collection: spec.calculations.at(-1)?.collection ?? "events",
      op: "count",
    };
    update({
      ...spec,
      calculations: [
        ...spec.calculations,
        { name: calculationName(calc, takenNames(spec)), ...calc },
      ],
    });
  };

  const setFormula = (index: number, formula: TileFormula) =>
    update({ ...spec, formulas: replaceAt(formulas, index, formula) });

  const removeCalculation = (index: number) =>
    update(
      withoutName(
        { ...spec, calculations: removeAt(spec.calculations, index) },
        spec.calculations[index].name,
      ),
    );

  return (
    <div className="flex flex-col gap-12">
      <div className="flex flex-col gap-4">
        <Row label="Type">
          <DropdownSelect
            title="Chart"
            type={DropdownSelectType.SingleString}
            items={CHART_TYPES}
            initialSelected={spec.chart_type}
            onChangeSelected={(selected) =>
              setChartType(selected as TileSpec["chart_type"])
            }
          />
        </Row>
        {usesGranularity(spec.chart_type) && (
          <Row label="Granularity">
            <DropdownSelect
              title="Granularity"
              type={DropdownSelectType.SingleString}
              items={granularityItems(spec.granularity ?? 0)}
              initialSelected={String(spec.granularity ?? 0)}
              onChangeSelected={(seconds) =>
                update({ ...spec, granularity: Number(seconds) })
              }
            />
          </Row>
        )}
        {usesLimit(spec.chart_type) && (
          <>
            <Row label="Limit">
              <NumberInput
                label="Limit"
                placeholder="Default"
                rule={{ whole: true, min: 1 }}
                value={spec.limit}
                onChange={(limit) => update({ ...spec, limit })}
              />
            </Row>
            <Problem text={limitProblem(spec)} />
          </>
        )}
      </div>

      <Section title="Calculations">
        <Problem text={shapeProblem(spec)} />
        {spec.calculations.map((calc, index) => (
          <CalculationEditor
            key={index}
            appId={appId}
            spec={spec}
            calc={calc}
            collectionItems={collectionItems}
            fields={collectionFields(fields, calc.collection)}
            removable={spec.calculations.length > 1}
            onChange={(next) => setCalculation(index, next)}
            onRemove={() => removeCalculation(index)}
          />
        ))}
        <AddButton onClick={addCalculation}>Add calculation</AddButton>
      </Section>

      <Section title="Formulas">
        {formulas.map((formula, index) => (
          <FormulaEditor
            key={index}
            formula={formula}
            calculations={spec.calculations.map((calc) => calc.name)}
            taken={takenNames(spec, formula.name)}
            onChange={(next) => setFormula(index, next)}
            onRemove={() =>
              update(
                withoutName(
                  { ...spec, formulas: removeAt(formulas, index) },
                  formula.name,
                ),
              )
            }
          />
        ))}
        <AddButton
          disabled={spec.calculations.length === 0}
          onClick={() =>
            update({
              ...spec,
              formulas: [
                ...formulas,
                {
                  name: uniqueName("formula", takenNames(spec)),
                  expression: spec.calculations
                    .map((calc) => `$${calc.name}`)
                    .join(" / "),
                },
              ],
            })
          }
        >
          Add formula
        </AddButton>
      </Section>

      <Section title="Filters">
        <FieldFilter
          appId={appId}
          fields={shared}
          placeholder="Filter all calculations…"
          tree={spec.filters}
          onChange={(filters) => update({ ...spec, filters })}
        />
      </Section>

      {usesBreakdowns(spec.chart_type) && (
        <Section title="Breakdowns">
          <FieldNameList
            appId={appId}
            fields={shared}
            names={spec.breakdowns ?? []}
            usable={(field) => field.breakdown}
            addLabel="Add breakdown"
            onAdd={(name) =>
              update({
                ...spec,
                breakdowns: [...(spec.breakdowns ?? []), name],
              })
            }
            onReplace={(from, to) =>
              update({
                ...spec,
                breakdowns: (spec.breakdowns ?? []).map((b) =>
                  b === from ? to : b,
                ),
              })
            }
            onRemove={(name) =>
              update(
                withoutName(
                  {
                    ...spec,
                    breakdowns: (spec.breakdowns ?? []).filter(
                      (b) => b !== name,
                    ),
                  },
                  name,
                ),
              )
            }
          />
        </Section>
      )}

      <Section title="Controls">
        <FieldNameList
          appId={appId}
          fields={shared}
          names={spec.controls ?? []}
          usable={(field) => field.control}
          addLabel="Add control"
          onAdd={(name) =>
            update({ ...spec, controls: [...(spec.controls ?? []), name] })
          }
          onReplace={(from, to) =>
            update({
              ...spec,
              controls: (spec.controls ?? []).map((c) => (c === from ? to : c)),
            })
          }
          onRemove={(name) =>
            update({
              ...spec,
              controls: (spec.controls ?? []).filter((c) => c !== name),
            })
          }
        />
      </Section>

      <Section title="Order">
        {orders.map((order, index) => (
          <OrderEditor
            key={index}
            order={order}
            names={orderNames}
            onChange={(next) =>
              update({ ...spec, orders: replaceAt(orders, index, next) })
            }
            onRemove={() =>
              update({ ...spec, orders: removeAt(orders, index) })
            }
          />
        ))}
        <AddButton
          disabled={orderNames.length === 0}
          onClick={() =>
            update({
              ...spec,
              orders: [...orders, { by: orderNames[0], direction: "desc" }],
            })
          }
        >
          Add order
        </AddButton>
      </Section>

      <Section title="Having">
        {havings.map((having, index) => (
          <HavingEditor
            key={index}
            having={having}
            names={values}
            onChange={(next) =>
              update({ ...spec, havings: replaceAt(havings, index, next) })
            }
            onRemove={() =>
              update({ ...spec, havings: removeAt(havings, index) })
            }
          />
        ))}
        <AddButton
          disabled={values.length === 0}
          onClick={() =>
            update({
              ...spec,
              havings: [
                ...havings,
                { by: values[0], operator: "gt", value: 0 },
              ],
            })
          }
        >
          Add having
        </AddButton>
      </Section>
    </div>
  );
}

function granularityItems(current: number) {
  const items = GRANULARITIES.map(({ value, label }) => ({
    value: String(value),
    label,
  }));
  // Keep the current granularity if it isn't in the picker, such as one saved
  // through the API.
  if (!GRANULARITIES.some(({ value }) => value === current)) {
    items.push({ value: String(current), label: `${current} seconds` });
  }
  return items;
}

function CalculationEditor({
  appId,
  spec,
  calc,
  collectionItems,
  fields,
  removable,
  onChange,
  onRemove,
}: {
  appId: string;
  spec: TileSpec;
  calc: TileCalculation;
  collectionItems: { value: string; label: string }[];
  fields: FieldList;
  removable: boolean;
  onChange: (calc: TileCalculation) => void;
  onRemove: () => void;
}) {
  // Refresh generated names when the operation, field, or collection changes.
  // Preserve names the user has edited.
  const taken = takenNames(spec, calc.name);
  const autoNamed = calc.name === calculationName(calc, taken);
  const withName = (next: TileCalculation) =>
    autoNamed ? { ...next, name: calculationName(next, taken) } : next;

  return (
    <Block
      remove={
        <RemoveButton
          label="Remove calculation"
          disabled={!removable}
          onClick={onRemove}
        />
      }
    >
      <Line>
        <DropdownSelect
          title="Op"
          type={DropdownSelectType.SingleString}
          items={CALCULATION_OPS}
          initialSelected={calc.op}
          onChangeSelected={(selected) => {
            const op = selected as string;
            const current =
              calc.field === undefined
                ? undefined
                : findKey(readyKeys(fields), calc.field);
            const field =
              op !== "count" && current !== undefined && usableFor(op)(current)
                ? current.name
                : undefined;
            onChange(withName({ ...calc, op, field }));
          }}
        />
        <Word>of</Word>
        {calc.op !== "count" && (
          <>
            <FieldPicker
              appId={appId}
              fields={fields}
              selected={calc.field ?? null}
              invalid={fieldProblem(calc, fields) !== null}
              usable={usableFor(calc.op)}
              onSelect={(field) => onChange(withName({ ...calc, field }))}
            />
            <Word>across</Word>
          </>
        )}
        <DropdownSelect
          title="Collection"
          type={DropdownSelectType.SingleString}
          items={collectionItems}
          initialSelected={calc.collection}
          // Clear the field and filter because they apply to the previous collection.
          onChangeSelected={(collection) =>
            onChange(
              withName({
                ...calc,
                collection: collection as string,
                field: undefined,
                where: undefined,
              }),
            )
          }
        />
      </Line>
      <Line>
        <Word>where</Word>
        <FieldFilter
          appId={appId}
          fields={fields}
          placeholder="Add filter…"
          tree={calc.where}
          onChange={(where) => onChange({ ...calc, where })}
        />
      </Line>
      <Line>
        <Word>named</Word>
        <NameInput
          label="Calculation name"
          value={calc.name}
          taken={taken}
          onChange={(name) => onChange({ ...calc, name })}
        />
      </Line>
      <FormatInputs
        label={calc.label}
        decimals={calc.decimals}
        onChange={(format) => onChange({ ...calc, ...format })}
      />
      <Problem
        text={nameProblem(calc.name, taken) ?? fieldProblem(calc, fields)}
      />
    </Block>
  );
}

function FormulaEditor({
  formula,
  calculations,
  taken,
  onChange,
  onRemove,
}: {
  formula: TileFormula;
  calculations: string[];
  taken: string[];
  onChange: (formula: TileFormula) => void;
  onRemove: () => void;
}) {
  const expressionProblem = formulaProblem(formula.expression, calculations);
  return (
    <Block remove={<RemoveButton label="Remove formula" onClick={onRemove} />}>
      <Line>
        <NameInput
          label="Formula name"
          value={formula.name}
          taken={taken}
          onChange={(name) => onChange({ ...formula, name })}
        />
        <Word>=</Word>
        <Input
          aria-label="Formula expression"
          aria-invalid={expressionProblem !== null}
          placeholder="e.g. $crashes / $sessions * 100"
          className="flex-1 min-w-48"
          value={formula.expression}
          onChange={(event) =>
            onChange({ ...formula, expression: event.target.value })
          }
        />
        <Word>as</Word>
        <DropdownSelect
          title="Unit"
          type={DropdownSelectType.SingleString}
          items={[
            { value: "", label: "no unit" },
            { value: "milliseconds", label: "milliseconds" },
            { value: "kibibytes", label: "kibibytes" },
          ]}
          initialSelected={formula.unit ?? ""}
          onChangeSelected={(unit) =>
            onChange({
              ...formula,
              unit: unit === "" ? undefined : (unit as TileFormula["unit"]),
            })
          }
        />
      </Line>
      <FormatInputs
        label={formula.label}
        decimals={formula.decimals}
        onChange={(format) => onChange({ ...formula, ...format })}
      />
      <Problem text={nameProblem(formula.name, taken) ?? expressionProblem} />
    </Block>
  );
}

function OrderEditor({
  order,
  names,
  onChange,
  onRemove,
}: {
  order: TileOrder;
  names: string[];
  onChange: (order: TileOrder) => void;
  onRemove: () => void;
}) {
  return (
    <div className="flex flex-col gap-2">
      <Line>
        <Word>Order by</Word>
        <DropdownSelect
          title="Order by"
          type={DropdownSelectType.SingleString}
          items={names}
          initialSelected={order.by}
          onChangeSelected={(by) => onChange({ ...order, by: by as string })}
        />
        <DropdownSelect
          title="Direction"
          type={DropdownSelectType.SingleString}
          items={[
            { value: "desc", label: "descending" },
            { value: "asc", label: "ascending" },
          ]}
          initialSelected={order.direction}
          onChangeSelected={(direction) =>
            onChange({
              ...order,
              direction: direction as TileOrder["direction"],
            })
          }
        />
        <RemoveButton label="Remove order" onClick={onRemove} />
      </Line>
      <Problem text={orderProblem(order.by, names)} />
    </div>
  );
}

function HavingEditor({
  having,
  names,
  onChange,
  onRemove,
}: {
  having: TileHaving;
  names: string[];
  onChange: (having: TileHaving) => void;
  onRemove: () => void;
}) {
  return (
    <div className="flex flex-col gap-2">
      <Line>
        <Word>Keep rows where</Word>
        <DropdownSelect
          title="Value"
          type={DropdownSelectType.SingleString}
          items={names}
          initialSelected={having.by}
          onChangeSelected={(by) => onChange({ ...having, by: by as string })}
        />
        <DropdownSelect
          title="Operator"
          type={DropdownSelectType.SingleString}
          items={HAVING_OPERATORS.map((operator) => ({
            value: operator,
            label: operatorLabels[operator as keyof typeof operatorLabels],
          }))}
          initialSelected={having.operator}
          onChangeSelected={(operator) =>
            onChange({ ...having, operator: operator as string })
          }
        />
        <NumberInput
          label="Having value"
          rule={{ required: true }}
          value={having.value}
          onChange={(value) =>
            value !== undefined && onChange({ ...having, value })
          }
        />
        <RemoveButton label="Remove having" onClick={onRemove} />
      </Line>
      <Problem text={havingProblem(having.by, names)} />
    </div>
  );
}

// The tile builder's filter editor is not tied to a selected date range or span name.
function builderScope(appId: string): ConditionScope {
  return { appId, date: null, spanName: null, discarded: false };
}

function FieldFilter({
  appId,
  fields,
  placeholder,
  tree,
  onChange,
}: {
  appId: string;
  fields: FieldList;
  placeholder: string;
  tree: TileSpec["filters"];
  onChange: (tree: TileSpec["filters"]) => void;
}) {
  return (
    <div className="flex flex-1 min-w-0">
      <ConditionInput
        source={{ collections: fields.collections }}
        scope={builderScope(appId)}
        placeholder={placeholder}
        filterExpr={filterText(tree)}
        keys={
          fields.status === "ready"
            ? fields.response.keys
            : fields.status === "none"
              ? []
              : null
        }
        keyGroups={fields.status === "ready" ? fields.response.key_groups : []}
        customKeysTruncated={
          fields.status === "ready" && fields.response.custom_keys_truncated
        }
        keysUnavailable={fields.status === "none"}
        onChange={(text) => onChange(filterTree(text))}
      />
    </div>
  );
}

function FieldPicker({
  appId,
  fields,
  selected,
  invalid,
  usable,
  onSelect,
}: {
  appId: string;
  fields: FieldList;
  selected: string | null;
  invalid: boolean;
  usable: (field: TileField) => boolean;
  onSelect: (name: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const keys = readyKeys(fields).filter(usable);
  const selectedField =
    selected === null ? null : (findKey(keys, selected) ?? null);
  return (
    <KeyPicker
      appId={appId}
      source={{ collections: fields.collections }}
      keys={keys}
      keyGroups={
        fields.status === "ready"
          ? groupsOf(keys, fields.response.key_groups)
          : []
      }
      customKeysTruncated={
        fields.status === "ready" && fields.response.custom_keys_truncated
      }
      selected={selectedField}
      usable={usable}
      noun="fields"
      open={open}
      onOpenChange={setOpen}
      onSelect={(key) => {
        onSelect(key.name);
        setOpen(false);
      }}
      trigger={
        <Button
          variant="outline"
          type="button"
          aria-invalid={invalid}
          disabled={fields.status !== "ready"}
          className="flex justify-between w-fit min-w-37.5 select-none"
        >
          <span
            className={`truncate ${selected === null ? "text-muted-foreground" : ""}`}
          >
            {selected === null
              ? "Select field"
              : (selectedField?.label ?? selected)}
          </span>
          <ChevronsUpDown className="ml-2 h-4 w-4 shrink-0 opacity-50" />
        </Button>
      }
    />
  );
}

// Keep groups with fields, plus Custom Attributes so searches can
// find custom attribute keys.
function groupsOf(keys: TileField[], groups: string[]): string[] {
  return groups.filter(
    (group) =>
      group === "Custom Attributes" ||
      keys.some((key) => key.key_group === group),
  );
}

function FieldNameList({
  appId,
  fields,
  names,
  usable,
  addLabel,
  onAdd,
  onReplace,
  onRemove,
}: {
  appId: string;
  fields: FieldList;
  names: string[];
  usable: (field: TileField) => boolean;
  addLabel: string;
  onAdd: (name: string) => void;
  onReplace: (from: string, to: string) => void;
  onRemove: (name: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const offered = (key: TileField) => usable(key) && !names.includes(key.name);
  const keys = readyKeys(fields).filter(offered);
  const unusable = unusableNames(fields, names, usable);
  const reasons = [
    ...new Set(
      unusable.map(
        (name) =>
          nameError(fields, name) ??
          "The fields marked in red are not in every collection used by the calculations. Remove or replace them",
      ),
    ),
  ];
  return (
    <div className="flex flex-col items-start gap-2">
      {reasons.map((reason) => (
        <Problem key={reason} text={reason} />
      ))}
      {names.length > 0 && (
        <ul className="flex flex-col gap-2">
          {names.map((name) => (
            <li key={name} className="flex items-center gap-2">
              <FieldPicker
                appId={appId}
                fields={fields}
                selected={name}
                invalid={unusable.includes(name)}
                usable={(key) =>
                  usable(key) &&
                  (key.name === name || !names.includes(key.name))
                }
                onSelect={(next) => {
                  if (next === name || !names.includes(next)) {
                    onReplace(name, next);
                  }
                }}
              />
              <RemoveButton
                label={`Remove ${name}`}
                onClick={() => onRemove(name)}
              />
            </li>
          ))}
        </ul>
      )}
      <KeyPicker
        appId={appId}
        source={{ collections: fields.collections }}
        keys={keys}
        keyGroups={
          fields.status === "ready"
            ? groupsOf(keys, fields.response.key_groups)
            : []
        }
        customKeysTruncated={
          fields.status === "ready" && fields.response.custom_keys_truncated
        }
        selected={null}
        usable={offered}
        noun="fields"
        open={open}
        onOpenChange={setOpen}
        onSelect={(key) => {
          if (!names.includes(key.name)) {
            onAdd(key.name);
          }
          setOpen(false);
        }}
        trigger={
          <Button
            type="button"
            variant="outline"
            disabled={fields.status !== "ready"}
          >
            <Plus /> {addLabel}
          </Button>
        }
      />
    </div>
  );
}

function FormatInputs({
  label,
  decimals,
  onChange,
}: {
  label: TileLabel | undefined;
  decimals: number | undefined;
  onChange: (format: {
    label: TileLabel | undefined;
    decimals: number | undefined;
  }) => void;
}) {
  const position = label?.position ?? "after";
  return (
    <Line>
      <Word>display</Word>
      <Input
        aria-label="Label text"
        placeholder="label"
        maxLength={MAX_LABEL_LENGTH}
        className="w-28"
        value={label?.text ?? ""}
        onChange={(event) =>
          onChange({
            label:
              event.target.value === ""
                ? undefined
                : { text: event.target.value, position },
            decimals,
          })
        }
      />
      <DropdownSelect
        title="Label position"
        type={DropdownSelectType.SingleString}
        disabled={label === undefined}
        items={[
          { value: "after", label: "after the number" },
          { value: "before", label: "before the number" },
        ]}
        initialSelected={position}
        onChangeSelected={(next) =>
          label !== undefined &&
          onChange({
            label: { ...label, position: next as TileLabel["position"] },
            decimals,
          })
        }
      />
      <Word>with</Word>
      <NumberInput
        label="Decimals"
        placeholder="default"
        rule={{ whole: true, min: 0, max: MAX_DECIMALS }}
        value={decimals}
        onChange={(next) => onChange({ label, decimals: next })}
      />
      <Word>decimals</Word>
    </Line>
  );
}

// Each NumberRule check applies only when set.
type NumberRule = {
  required?: boolean;
  whole?: boolean;
  min?: number;
  max?: number;
};

// The backend accepts decimals from 0 to this number.
const MAX_DECIMALS = 6;

type ParsedNumber =
  { kind: "empty" } | { kind: "valid"; value: number } | { kind: "invalid" };

function parseNumber(text: string, rule: NumberRule): ParsedNumber {
  if (text.trim() === "") {
    return rule.required ? { kind: "invalid" } : { kind: "empty" };
  }
  const value = Number(text);
  const valid =
    Number.isFinite(value) &&
    (!rule.whole || Number.isInteger(value)) &&
    (rule.min === undefined || value >= rule.min) &&
    (rule.max === undefined || value <= rule.max);
  return valid ? { kind: "valid", value } : { kind: "invalid" };
}

// NumberInput sends a number only when the text is valid. Invalid text stays in
// the input and is marked in red; when the input loses focus, it shows the last
// valid number again.
function NumberInput({
  label,
  placeholder,
  rule = {},
  value,
  onChange,
}: {
  label: string;
  placeholder?: string;
  rule?: NumberRule;
  value: number | undefined;
  onChange: (value: number | undefined) => void;
}) {
  const shownText = value === undefined ? "" : String(value);
  // The text the user is typing. It is null when the input shows the value.
  const [draft, setDraft] = useState<string | null>(null);
  const text = draft ?? shownText;
  return (
    <Input
      aria-label={label}
      aria-invalid={parseNumber(text, rule).kind === "invalid"}
      type="number"
      placeholder={placeholder}
      min={rule.min}
      max={rule.max}
      step={rule.whole ? 1 : "any"}
      className="w-24"
      value={text}
      onChange={(event) => {
        const parsed = parseNumber(event.target.value, rule);
        setDraft(event.target.value);
        if (parsed.kind !== "invalid") {
          onChange(parsed.kind === "valid" ? parsed.value : undefined);
        }
      }}
      onBlur={() => setDraft(null)}
    />
  );
}

function NameInput({
  label,
  value,
  taken,
  onChange,
}: {
  label: string;
  value: string;
  taken: string[];
  onChange: (value: string) => void;
}) {
  return (
    <Input
      aria-label={label}
      aria-invalid={nameProblem(value, taken) !== null}
      className="w-36 shrink-0"
      maxLength={64}
      value={value}
      onChange={(event) => onChange(event.target.value)}
    />
  );
}

function Problem({ text }: { text: string | null }) {
  return text === null ? null : (
    <p className="text-sm text-destructive">{text}</p>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-4">
      <p className="font-display text-xl">{title}</p>
      {children}
    </div>
  );
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-center gap-4">
      <span className="w-24 text-sm">{label}</span>
      {children}
    </div>
  );
}

function Line({ children }: { children: ReactNode }) {
  return <div className="flex flex-wrap items-center gap-2">{children}</div>;
}

function Word({ children }: { children: ReactNode }) {
  return <span className="text-sm">{children}</span>;
}

function Block({
  remove,
  children,
}: {
  remove: ReactNode;
  children: ReactNode;
}) {
  return (
    <div className="flex items-start gap-2 rounded-md border border-input p-4">
      <div className="flex min-w-0 flex-1 flex-col gap-3">{children}</div>
      <div className="flex h-9 items-center">{remove}</div>
    </div>
  );
}

function AddButton({
  disabled = false,
  onClick,
  children,
}: {
  disabled?: boolean;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <Button
      type="button"
      variant="outline"
      className="w-fit"
      disabled={disabled}
      onClick={onClick}
    >
      <Plus /> {children}
    </Button>
  );
}

function RemoveButton({
  label,
  disabled = false,
  onClick,
}: {
  label: string;
  disabled?: boolean;
  onClick: () => void;
}) {
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon-sm"
      aria-label={label}
      disabled={disabled}
      onClick={onClick}
    >
      <X />
    </Button>
  );
}
