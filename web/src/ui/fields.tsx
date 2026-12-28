import type React from "react";
import { parseAmount } from "../data/amounts.ts";
import { isLastOfMonth } from "../data/dates.ts";
import { Choice, Field, useApp } from "./shared.tsx";
import type { IntervalUnit, Price, PriceKind } from "../types.ts";

export function CurrencySelect({ value, onChange, disabled }: { value: string; onChange: (value: string) => void; disabled?: boolean } & React.AriaAttributes): React.JSX.Element {
  const { snapshot } = useApp();
  const used = [...new Set(["TRY", "USD", "EUR", ...snapshot.subscriptions.map(sub => sub.price.currency)])];
  const others = Object.keys(snapshot.currencies).filter(code => !used.includes(code)).sort();
  return (
    <select value={value} disabled={disabled} onChange={event => onChange(event.target.value)}>
      {used.map(code => <option key={code}>{code}</option>)}
      <optgroup label="More">{others.map(code => <option key={code}>{code}</option>)}</optgroup>
    </select>
  );
}

export function AmountField({ label, amount, currency, onAmount, onCurrency, hint, fixedCurrency, placeholder = "99,90" }: {
  label: string;
  amount: string;
  currency: string;
  onAmount: (value: string) => void;
  onCurrency: (value: string) => void;
  hint?: string;
  fixedCurrency?: boolean;
  placeholder?: string;
}): React.JSX.Element {
  return (
    <div className="pair amount">
      <Field label={label} hint={hint}>
        <input inputMode="decimal" autoComplete="off" value={amount} placeholder={placeholder} onChange={event => onAmount(event.target.value)} />
      </Field>
      <Field label="Currency">
        <CurrencySelect value={currency} onChange={onCurrency} disabled={fixedCurrency} />
      </Field>
    </div>
  );
}

/** Reads a typed amount for the server, or says what is wrong with it. */
export function useAmountReader(): (text: string, currency: string) => { value: string; error: string } {
  const { snapshot } = useApp();
  return (text, currency) => {
    const value = parseAmount(text, snapshot.currencies[currency] ?? 2);
    return value === null
      ? { value: "", error: text.trim() ? `“${text.trim()}” is not an amount in ${currency}. Write it like 1.299,90.` : "Enter an amount." }
      : { value, error: "" };
  };
}

export interface PriceDraft {
  kind: PriceKind;
  amount: string;
  currency: string;
  unit: IntervalUnit;
  count: string;
  first: string;
  billingDay: string;
}

type Preset = "month" | "year" | "2years" | "other";

function presetOf(draft: PriceDraft): Preset {
  if (draft.unit === "month" && draft.count === "1") return "month";
  if (draft.unit === "year" && draft.count === "1") return "year";
  if (draft.unit === "year" && draft.count === "2") return "2years";
  return "other";
}

const PRESETS = { month: ["month", "1"], year: ["year", "1"], "2years": ["year", "2"], other: ["month", "3"] } as const;

export function KindField({ draft, onChange }: { draft: PriceDraft; onChange: (patch: Partial<PriceDraft>) => void }): React.JSX.Element {
  return (
    <Choice label="Fixed or variable" value={draft.kind} onChange={kind => onChange({ kind })}
      options={[["fixed", "Fixed amount"], ["variable", "Varies"]]} />
  );
}

export function PriceAmount({ draft, onChange }: { draft: PriceDraft; onChange: (patch: Partial<PriceDraft>) => void }): React.JSX.Element {
  return (
    <AmountField
      label={draft.kind === "fixed" ? "Amount" : "Expected amount, if you know"} amount={draft.amount} currency={draft.currency}
      onAmount={amount => onChange({ amount })} onCurrency={currency => onChange({ currency })}
    />
  );
}

export function IntervalField({ draft, onChange }: { draft: PriceDraft; onChange: (patch: Partial<PriceDraft>) => void }): React.JSX.Element {
  const preset = presetOf(draft);
  return (
    <div className="field">
      <span>How often</span>
      <Choice
        label="How often" value={preset} options={[["month", "Monthly"], ["year", "Yearly"], ["2years", "2 years"], ["other", "Other"]]}
        onChange={value => onChange({ unit: PRESETS[value][0], count: PRESETS[value][1] })}
      />
      {preset === "other" && (
        <div className="pair">
          <Field label="Every">
            <input inputMode="numeric" value={draft.count} onChange={event => onChange({ count: event.target.value })} />
          </Field>
          <Field label="Unit">
            <select value={draft.unit} onChange={event => onChange({ unit: event.target.value as IntervalUnit })}>
              <option value="day">days</option>
              <option value="week">weeks</option>
              <option value="month">months</option>
              <option value="year">years</option>
            </select>
          </Field>
        </div>
      )}
    </div>
  );
}

/** Only a date at the end of a short month leaves open on which day the plan bills. */
export function BillingDayField({ draft, onChange }: { draft: PriceDraft; onChange: (patch: Partial<PriceDraft>) => void }): React.JSX.Element | null {
  const day = Number(draft.first.slice(8));
  if (!isLastOfMonth(draft.first) || day === 31 || (draft.unit !== "month" && draft.unit !== "year")) return null;
  return (
    <Field label="Bills on day" hint="In longer months, this day is used.">
      <select value={draft.billingDay || String(day)} onChange={event => onChange({ billingDay: event.target.value })}>
        {Array.from({ length: 32 - day }, (_, index) => String(day + index)).map(value => <option key={value}>{value}</option>)}
      </select>
    </Field>
  );
}

export function draftOf(price: Price): PriceDraft {
  return {
    kind: price.kind, amount: "", currency: price.currency, unit: price.interval_unit, count: String(price.interval_count),
    first: price.first_charge_on, billingDay: price.billing_day ? String(price.billing_day) : "",
  };
}

/** The price part of an input for the server, or what is wrong with it. */
export function readPrice(
  draft: PriceDraft, read: (text: string, currency: string) => { value: string; error: string },
): { fields: Record<string, unknown>; error: string } {
  const fields: Record<string, unknown> = {
    kind: draft.kind, currency: draft.currency, interval_unit: draft.unit, interval_count: Number(draft.count),
  };
  if (!/^\d+$/.test(draft.count) || Number(draft.count) < 1) return { fields, error: "Enter how often it is charged." };
  if (draft.kind === "fixed" || draft.amount.trim()) {
    const { value, error } = read(draft.amount, draft.currency);
    if (error) return { fields, error };
    fields.amount = value;
  }
  return { fields, error: "" };
}

/** The billing day to send with a first charge date, if it isn't that day. */
export function billingDayOf(draft: PriceDraft): Record<string, number> {
  const day = Number(draft.billingDay);
  const monthly = draft.unit === "month" || draft.unit === "year";
  return monthly && isLastOfMonth(draft.first) && day > Number(draft.first.slice(8)) ? { billing_day: day } : {};
}
