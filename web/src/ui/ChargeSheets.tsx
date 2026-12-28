import { useState } from "react";
import type React from "react";
import { editable as editableAmount, formatMoney, HOME } from "../data/amounts.ts";
import { longDate } from "../data/dates.ts";
import { edited, recordIn, subIn } from "../data/index.ts";
import type { Meaning } from "../data/index.ts";
import { AmountField, priceAgain, useAmountReader } from "./fields.tsx";
import { Choice, Field, SaveForm, Sheet, useApp, useDone, useDraft, useSave } from "./shared.tsx";
import { Quick } from "./Quick.tsx";
import type { Answer, Charge, ChargeKind, ChargeRecord, OpResult, Source, Subscription } from "../types.ts";

const SOURCES = [["receipt", "Receipt"], ["statement", "Card statement"]] as const;
const KINDS = [["regular", "Regular"], ["extra", "Extra"], ["refund", "Refund"]] as const;

interface Draft {
  source: Source;
  kind: ChargeKind;
  date: string;
  amount: string;
  currency: string;
  originalAmount: string;
  originalCurrency: string;
  billingDate: string;
  note: string;
  copies: string;
}

function ChargeFields({ draft, onChange, isNew }: { draft: Draft; onChange: (patch: Partial<Draft>) => void; isNew: boolean }): React.JSX.Element {
  const { snapshot } = useApp();
  const statement = draft.source === "statement";
  return (
    <>
      <Choice label="Source" value={draft.source} options={SOURCES}
        onChange={source => {
          // A statement line is in lira, so an amount in another currency isn't its amount.
          const foreign = source === "statement" && draft.currency !== HOME;
          onChange({ source, ...(foreign ? { currency: HOME, amount: "" } : {}) });
        }} />
      <Choice label="Kind" value={draft.kind} options={KINDS} onChange={kind => onChange({ kind })} />
      <Field label="Date">
        <input type="date" value={draft.date} max={snapshot.today} onChange={event => onChange({ date: event.target.value })} />
      </Field>
      <AmountField
        label={draft.kind === "refund" ? "Amount that came back" : "Amount"} amount={draft.amount} currency={draft.currency} fixedCurrency={statement}
        onAmount={amount => onChange({ amount })} onCurrency={currency => onChange({ currency })}
      />
      {statement && (
        <AmountField
          label="Foreign amount it prints, if any" amount={draft.originalAmount} currency={draft.originalCurrency} placeholder="4,70"
          onAmount={originalAmount => onChange({ originalAmount })} onCurrency={originalCurrency => onChange({ originalCurrency })}
        />
      )}
      <details>
        <summary>More</summary>
        <div>
          {draft.kind === "regular" && (
            <Field label="For the billing date" hint="Only when the nearest one is wrong, as for a payment that was taken weeks later.">
              <input type="date" value={draft.billingDate} onChange={event => onChange({ billingDate: event.target.value })} />
            </Field>
          )}
          {isNew && (
            <Field label="How many are exactly like this" hint="2 for two equal lines on one statement.">
              <input inputMode="numeric" value={draft.copies} onChange={event => onChange({ copies: event.target.value })} />
            </Field>
          )}
          <Field label="Note">
            <input value={draft.note} maxLength={200} onChange={event => onChange({ note: event.target.value })} />
          </Field>
        </div>
      </details>
    </>
  );
}

/** What gives an amount its meaning. */
const CHARGE_MEANING: Meaning<Draft> = { amount: ["currency", "source", "kind"], originalAmount: ["originalCurrency"] };

function useDraftReader(): (draft: Draft) => { fields: Record<string, unknown>; error: string } {
  const read = useAmountReader();
  return draft => {
    const fields: Record<string, unknown> = { source: draft.source, kind: draft.kind, date: draft.date, currency: draft.currency, note: draft.note };
    if (!draft.date) return { fields, error: "Enter the date." };
    const amount = read(draft.amount, draft.currency);
    if (amount.error) return { fields, error: amount.error };
    fields.amount = amount.value;
    if (draft.source === "statement" && draft.originalAmount.trim()) {
      const original = read(draft.originalAmount, draft.originalCurrency);
      if (original.error) return { fields, error: original.error };
      fields.original_amount = original.value;
      fields.original_currency = draft.originalCurrency;
    }
    if (draft.kind === "regular" && draft.billingDate) fields.billing_date = draft.billingDate;
    return { fields, error: "" };
  };
}

function recordedText(sub: Subscription, result: OpResult): string {
  const outcomes = result.results?.map(item => item.result) ?? [];
  if (outcomes.includes("waiting")) return `${sub.name}: recorded, but it waits for your answer`;
  if (result.now_waiting?.length) return `${sub.name}: recorded, and an earlier charge waits for your answer`;
  if (outcomes.includes("repeat")) return `${sub.name}: recorded as another mail about the same charge`;
  return `${sub.name}: recorded`;
}

export function ChargeRecordSheet({ sub: given, date, kind = "regular" }: { sub: Subscription; date?: string; kind?: ChargeKind }): React.JSX.Element {
  const { snapshot } = useApp();
  const form = useSave();
  const done = useDone();
  const read = useDraftReader();
  const sub = subIn(form.basis, given);
  const latest = [...sub.missing.map(missing => missing.billing_date), ...sub.charges.flatMap(charge => charge.billing_date ?? [])]
    .filter(on => on <= snapshot.today).sort().at(-1);
  const { draft, cleared, patch } = useDraft<Draft>({
    source: "receipt", kind, date: date ?? latest ?? snapshot.today, currency: sub.price.currency, originalAmount: "", billingDate: "", note: "",
    amount: sub.price.kind === "fixed" ? editableAmount(sub.price.amount) : "", copies: "1",
    originalCurrency: sub.price.currency === HOME ? "USD" : sub.price.currency,
  }, CHARGE_MEANING);

  function submit(): void {
    const { fields, error } = read(draft);
    const copies = Number(draft.copies);
    if (error || !Number.isInteger(copies) || copies < 1) {
      form.setError(error || "Enter how many there are.");
      return;
    }
    if (copies > 1) fields.copies = copies;
    void form.save("record_charges", { id: sub.id, charges: [fields] }, [sub.id], result => {
      const [outcome] = result.results ?? [];
      if (outcome?.result === "removed before") {
        form.setError("This charge was removed before. Open the removed charges of the subscription to count it again.");
        return;
      }
      done(recordedText(sub, result), result);
    });
  }

  return (
    <Sheet title={`${sub.name}: record charge`}>
      <SaveForm form={form} submit={submit} label="Record" again={cleared.length > 0 ? priceAgain(sub.price) : ""}>
        <ChargeFields draft={draft} onChange={patch} isNew />
        {sub.price.kind === "fixed" && <p className="hint">The fixed price counts by itself. Record a charge when it was different, or an extra or a refund.</p>}
      </SaveForm>
    </Sheet>
  );
}

function sourceText(record: ChargeRecord): string {
  return record.source === "statement" ? "card statement" : "receipt";
}

/** Shows what a charge is made of, to correct or remove each part. */
export function ChargeSheet({ sub, charge }: { sub: Subscription; charge: Charge }): React.JSX.Element {
  const { snapshot, open, editable } = useApp();
  const [basis] = useState(snapshot);
  const records = [charge.receipt, charge.statement].filter(record => record !== null);
  return (
    <Sheet title={`${sub.name}: ${longDate(charge.date, snapshot.today)}`}>
      <div className="sheet-body">
        {charge.waiting && <p className="notice">{charge.waiting.text}</p>}
        <ul className="card rows">
          {records.map(record => (
            <li key={record.id}>
              <button type="button" className="row" disabled={!editable} onClick={() => open(<EditChargeSheet sub={sub} record={record} />)}>
                <span className="n">
                  {longDate(record.date, snapshot.today)}, {sourceText(record)}
                  <small>
                    {[
                      record.original && `prints ${formatMoney(record.original)}`,
                      record.billing_date && `for ${longDate(record.billing_date, snapshot.today)}`,
                      record.keep_price && "price kept", record.note,
                    ].filter(Boolean).join(", ") || "correct or remove"}
                  </small>
                </span>
                <span className="a">{formatMoney(record.amount)}</span>
              </button>
            </li>
          ))}
          {charge.repeats.map(record => (
            <li key={record.id} className="row">
              <span className="n">{longDate(record.date, snapshot.today)}<small>another mail about it</small></span>
              <Quick type="decide_charge" input={{ charge_id: record.id, answer: "add" }} seen={[sub.id]} basis={basis}
                label="Another charge" done={`${sub.name}: counted`} closes />
            </li>
          ))}
        </ul>
        {charge.billing_date && <p className="hint">It is for the billing date {longDate(charge.billing_date, snapshot.today)}.</p>}
      </div>
      <div className="sheet-foot">
        <div className="acts">
          <Quick
            className="btn danger" type="remove_charges" input={{ charge_ids: records.map(record => record.id) }} closes
            seen={[sub.id]} basis={basis}
            label={records.length > 1 ? "Remove both" : "Remove"} done={`${sub.name}: charge removed`}
          />
        </div>
      </div>
    </Sheet>
  );
}

const CHARGE_PARTS = {
  source: ["amount", "currency", "original_amount", "original_currency"], amount: ["currency"], currency: ["amount"],
  original_amount: ["original_currency"], original_currency: ["original_amount"],
};

function chargeAgain(record: ChargeRecord): string {
  const kind = record.kind === "regular" ? "" : `${record.kind === "extra" ? "an extra" : "a refund"} of `;
  const printed = record.original ? `, printed as ${formatMoney(record.original)}` : "";
  return `The charge is now ${kind}${formatMoney(record.amount)}${printed}, so enter the amount again.`;
}

export function EditChargeSheet({ sub: given, record: opened }: { sub: Subscription; record: ChargeRecord }): React.JSX.Element {
  const form = useSave(now => recordIn(subIn(now, given), opened).removed_at === null);
  const done = useDone();
  const read = useDraftReader();
  const { editable } = useApp();
  const sub = subIn(form.basis, given);
  const record = recordIn(sub, opened);
  const stored: Draft & { keepPrice: boolean } = {
    source: record.source, kind: record.kind, date: record.date, amount: editableAmount(record.amount), currency: record.amount.currency,
    originalAmount: editableAmount(record.original), originalCurrency: record.original?.currency ?? "USD",
    billingDate: record.billing_date ?? "", note: record.note, copies: "1",
    keepPrice: record.keep_price,
  };
  const { draft, cleared, patch } = useDraft(stored, CHARGE_MEANING);

  function submit(): void {
    const { fields, error } = read(draft);
    if (error) {
      form.setError(error);
      return;
    }
    const none = { original_amount: null, original_currency: null, billing_date: null };
    const before = { ...none, keep_price: record.keep_price, ...read(stored).fields };
    void form.save("update_charge", { charge_id: record.id, ...edited({ ...none, keep_price: draft.keepPrice, ...fields }, before, CHARGE_PARTS) }, [sub.id],
      result => done(`${sub.name}: charge corrected`, result));
  }

  return (
    <Sheet title={`${sub.name}: correct charge`}>
      <SaveForm form={form} submit={submit} label="Correct" again={cleared.length > 0 ? chargeAgain(record) : ""} extra={(
        <button type="button" className="btn danger" disabled={!editable || form.saving !== "idle"}
          onClick={() => void form.save("remove_charges", { charge_ids: [record.id] }, [sub.id], result => done(`${sub.name}: charge removed`, result))}>
          Remove
        </button>
      )}>
        <ChargeFields draft={draft} onChange={patch} isNew={false} />
        {draft.kind === "regular" && sub.price.kind === "fixed" && (
          <label className="tick">
            <input type="checkbox" checked={draft.keepPrice} onChange={event => patch({ keepPrice: event.target.checked })} />
            The price stays, although this charge differs
          </label>
        )}
      </SaveForm>
    </Sheet>
  );
}

/** Asks which of several charges an answer is about. */
export function OtherSheet({ sub, chargeId, answer, title, others }: {
  sub: Subscription;
  chargeId: string;
  answer: Answer;
  title: string;
  others: { id: string; text: string }[];
}): React.JSX.Element {
  const { snapshot } = useApp();
  const [basis] = useState(snapshot);
  return (
    <Sheet title={title}>
      <div className="sheet-body">
        <p className="hint">Which one?</p>
        <ul className="card rows">
          {others.map(other => (
            <li key={other.id} className="row">
              <span className="n">{other.text}</span>
              <Quick type="decide_charge" input={{ charge_id: chargeId, answer, other_id: other.id }} seen={[sub.id]} basis={basis}
                label="This one" done="Answered" closes />
            </li>
          ))}
        </ul>
      </div>
    </Sheet>
  );
}
