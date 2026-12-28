import { useState } from "react";
import type React from "react";
import { editable, parseAmount } from "../data/amounts.ts";
import { isLastOfMonth } from "../data/dates.ts";
import { edited, follow } from "../data/index.ts";
import type { Meaning, Typed } from "../data/index.ts";
import { Choice, Field, useApp } from "./shared.tsx";
import { priceText } from "./text.ts";
import type { IntervalUnit, Money, Price, PriceKind, Snapshot } from "../types.ts";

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
function hasBillingDay({ first, unit }: PriceDraft): boolean {
  return isLastOfMonth(first) && !first.endsWith("-31") && (unit === "month" || unit === "year");
}

export function BillingDayField({ draft, onChange }: { draft: PriceDraft; onChange: (patch: Partial<PriceDraft>) => void }): React.JSX.Element | null {
  if (!hasBillingDay(draft)) return null;
  const day = Number(draft.first.slice(8));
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

/**
 * A price that follows another one. What the owner hasn't touched is that of
 * the price on the chosen day. From the first edit on, everything stays as it
 * was shown then, so that an amount never changes its currency or interval.
 * Only when the form gets another basis, because of a change elsewhere, the
 * rest follows that. `first` is the day to start with, and `amount` the one to
 * suggest if the price has its currency.
 */
export function useNewPrice(basis: Snapshot, first: string, on: (day: string) => Price, amount?: Money): {
  draft: PriceDraft;
  base: Price;
  touched: boolean;
  again: string;
  patch: (change: Partial<PriceDraft>) => void;
} {
  const show = (day: string) => {
    const price = draftOf(on(day));
    return amount?.currency === price.currency ? { ...price, amount: editable(amount) } : price;
  };
  const start = (day: string) => {
    const stored = show(day);
    return { stored, typed: {}, cleared: [], touched: stored.amount !== "" };
  };
  const refresh = (day: string) => {
    const next = follow(state, show(day), PRICE_MEANING);
    return { ...next, touched: next.stored.amount !== "" || Object.keys(next.typed).length > 0 };
  };
  const [state, setState] = useState<Typed<PriceDraft> & { basis: Snapshot; first?: string; billingDay: string; touched: boolean }>(
    () => ({ basis, billingDay: "", ...start(first) }),
  );
  const now = state.basis === basis ? state : { ...state, basis, ...refresh(state.first ?? first) };
  const draft = { ...now.stored, ...now.typed, first: now.first ?? first, billingDay: now.billingDay };
  const base = on(draft.first);
  return {
    draft,
    base,
    touched: now.touched,
    again: now.cleared.length > 0 ? priceAgain(base) : "",
    patch: ({ first: day = draft.first, billingDay = draft.billingDay, ...change }) => {
      const price = now.touched || Object.keys(change).length > 0
        ? { typed: { ...now.typed, ...change }, cleared: now.cleared.filter(field => !(field in change)), touched: true }
        : start(day);
      setState({ ...now, ...price, first: day === first ? undefined : day, billingDay });
    },
  };
}

/** What gives the amount of a price its meaning. */
export const PRICE_MEANING: Meaning<PriceDraft> = { amount: { unit: "currency", parts: ["kind", "unit", "count"] } };

/** Asks for an amount again that was typed for another currency, interval or kind. */
export function priceAgain(price: Price): string {
  return `The price is now ${priceText(price)}${price.every === "monthly" ? " monthly" : ""}, so enter the amount again.`;
}

/** The parts of a price that only make sense together. */
export const PRICE_PARTS = {
  kind: ["amount"], currency: ["amount"], amount: ["kind", "currency", "interval_unit", "interval_count"],
  interval_unit: ["interval_count"], interval_count: ["interval_unit"], first_charge_on: ["billing_day"],
};

/**
 * The parts of a new price that differ from the one it follows. An amount that
 * was left empty stays as it is.
 */
export function readNewPrice(
  draft: PriceDraft, price: Price, read: (text: string, currency: string) => { value: string; error: string },
): { fields: Record<string, unknown>; error: string } {
  const before = draftOf(price);
  const keeps = !draft.amount.trim() && draft.kind === before.kind && draft.currency === before.currency;
  const now = readPrice(keeps ? { ...draft, kind: "variable" } : draft, read);
  if (now.error) return now;
  if (keeps) now.fields.kind = before.kind;
  return { fields: edited(now.fields, { ...readPrice({ ...before, kind: "variable" }, read).fields, kind: before.kind }, PRICE_PARTS), error: "" };
}

/** The billing day to send with a first charge date, when that date leaves it open. */
export function billingDayOf(draft: PriceDraft): Record<string, number> {
  return hasBillingDay(draft) ? { billing_day: Number(draft.billingDay) || Number(draft.first.slice(8)) } : {};
}
