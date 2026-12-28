import { useState } from "react";
import type React from "react";
import { editable as editableAmount } from "../data/amounts.ts";
import { longDate } from "../data/dates.ts";
import { BillingDayField, billingDayOf, draftOf, IntervalField, KindField, PriceAmount, readPrice, useAmountReader } from "./fields.tsx";
import { Field, SaveForm, Sheet, useApp, useDone, useSave } from "./shared.tsx";
import { priceText } from "./text.ts";
import type { Money, Price, Subscription } from "../types.ts";

export function ChangePriceSheet({ sub, from, amount }: { sub: Subscription; from?: string; amount?: Money }): React.JSX.Element {
  const { snapshot } = useApp();
  const form = useSave();
  const done = useDone();
  const read = useAmountReader();
  const same = amount?.currency === sub.price.currency;
  const [draft, setDraft] = useState({
    ...draftOf(sub.price), first: from ?? sub.next_charge?.date ?? snapshot.today, billingDay: "",
    amount: amount && same ? editableAmount(amount) : "",
  });
  const [moves, setMoves] = useState(false);
  const patch = (change: Partial<typeof draft>) => setDraft({ ...draft, ...change });

  function submit(): void {
    const { fields, error } = readPrice(
      moves && !draft.amount.trim() && draft.currency === sub.price.currency && draft.kind === sub.price.kind
        ? { ...draft, amount: editableAmount(sub.price.amount) } : draft, read,
    );
    if (error || !draft.first) {
      form.setError(error || "Enter the date.");
      return;
    }
    const interval = draft.unit !== sub.price.interval_unit || Number(draft.count) !== sub.price.interval_count;
    void form.save("change_price", {
      id: sub.id, ...fields, [moves ? "first_charge_on" : "from"]: draft.first, ...(moves || interval ? billingDayOf(draft) : {}),
    }, result => done(`${sub.name}: price changed`, result));
  }

  return (
    <Sheet title={`${sub.name}: change price`}>
      <SaveForm form={form} submit={submit}>
        <p className="hint">Now {priceText(sub.price)}. Earlier months keep the old price.</p>
        <KindField draft={draft} onChange={patch} />
        <PriceAmount draft={draft} onChange={patch} />
        <IntervalField draft={draft} onChange={patch} />
        <Field
          label={moves ? "First charge on the new day" : "From"}
          hint={moves ? undefined : "It is charged from the first billing date on or after this day."}
        >
          <input type="date" value={draft.first} onChange={event => patch({ first: event.target.value })} />
        </Field>
        <label className="tick">
          <input type="checkbox" checked={moves} onChange={event => setMoves(event.target.checked)} />
          It also bills on another day from then on
        </label>
        {moves && <BillingDayField draft={draft} onChange={patch} />}
      </SaveForm>
    </Sheet>
  );
}

export function EditPriceSheet({ sub, price }: { sub: Subscription; price: Price }): React.JSX.Element {
  const { snapshot, editable } = useApp();
  const form = useSave();
  const done = useDone();
  const read = useAmountReader();
  const [draft, setDraft] = useState({ ...draftOf(price), amount: editableAmount(price.amount) });
  const patch = (change: Partial<typeof draft>) => setDraft({ ...draft, ...change });

  function submit(): void {
    const { fields, error } = readPrice(draft, read);
    if (error || !draft.first) {
      form.setError(error || "Enter the first charge date.");
      return;
    }
    if (draft.kind === "variable" && !draft.amount.trim()) fields.amount = null;
    const moved = draft.first !== price.first_charge_on ? { first_charge_on: draft.first } : {};
    void form.save("update_price", { price_id: price.id, ...fields, ...moved, ...billingDayOf(draft) },
      result => done(`${sub.name}: price corrected`, result));
  }

  return (
    <Sheet title={`${sub.name}: correct price`}>
      <SaveForm
        form={form} submit={submit} label="Correct"
        extra={sub.prices.length > 1 && (
          <button type="button" className="btn danger" disabled={!editable || form.saving !== "idle"}
            onClick={() => void form.save("remove_price", { price_id: price.id }, result => done(`${sub.name}: price removed`, result))}>
            It never applied
          </button>
        )}
      >
        <p className="hint">
          For a price that was entered wrongly. It applies from {longDate(price.first_charge_on, snapshot.today)}, and the months it
          covers are calculated again.
        </p>
        <KindField draft={draft} onChange={patch} />
        <PriceAmount draft={draft} onChange={patch} />
        <IntervalField draft={draft} onChange={patch} />
        <Field label="First charge date">
          <input type="date" value={draft.first} onChange={event => patch({ first: event.target.value, billingDay: "" })} />
        </Field>
        <BillingDayField draft={draft} onChange={patch} />
      </SaveForm>
    </Sheet>
  );
}
