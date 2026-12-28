import { useState } from "react";
import type React from "react";
import { editable as editableAmount } from "../data/amounts.ts";
import { longDate, nearDate } from "../data/dates.ts";
import { edited, priceOn } from "../data/index.ts";
import {
  BillingDayField, billingDayOf, draftOf, IntervalField, KindField, PRICE_PARTS, PriceAmount, readNewPrice, readPrice, useAmountReader,
} from "./fields.tsx";
import type { PriceDraft } from "./fields.tsx";
import { Field, SaveForm, Sheet, useApp, useDone, useSave } from "./shared.tsx";
import { priceText } from "./text.ts";
import type { Money, Price, Subscription } from "../types.ts";

export function ChangePriceSheet({ sub, from, amount }: { sub: Subscription; from?: string; amount?: Money }): React.JSX.Element {
  const { snapshot } = useApp();
  const form = useSave();
  const done = useDone();
  const read = useAmountReader();
  const same = amount?.currency === sub.price.currency;
  // What wasn't edited follows the price in effect on the chosen day, which can be one that is planned.
  const [edits, setEdits] = useState<Partial<PriceDraft> & { first: string }>({
    first: from ?? sub.next_charge?.date ?? snapshot.today, billingDay: "", amount: amount && same ? editableAmount(amount) : "",
  });
  const base = priceOn(sub, edits.first);
  const draft: PriceDraft = { ...draftOf(base), ...edits };
  const [moves, setMoves] = useState(false);
  const patch = (change: Partial<PriceDraft>) => setEdits({ ...edits, ...change });

  function submit(): void {
    const { fields, error } = readNewPrice(draft, base, read);
    if (error || !draft.first || (!moves && Object.keys(fields).length === 0)) {
      form.setError(error || (draft.first ? "Enter the new amount." : "Enter the date."));
      return;
    }
    void form.save("change_price", {
      id: sub.id, ...fields, [moves ? "first_charge_on" : "from"]: draft.first, ...(moves ? billingDayOf(draft) : {}),
    }, result => done(`${sub.name}: price changed`, result));
  }

  return (
    <Sheet title={`${sub.name}: change price`}>
      <SaveForm form={form} submit={submit}>
        <p className="hint">
          {base.id === sub.price.id ? "Now" : `From ${nearDate(base.first_charge_on, snapshot.today)} on`} {priceText(base)}. Earlier months keep the old price.
        </p>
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

function all(draft: PriceDraft, fields: Record<string, unknown>): Record<string, unknown> {
  return { amount: null, ...fields, first_charge_on: draft.first, ...billingDayOf(draft) };
}

export function EditPriceSheet({ sub, price }: { sub: Subscription; price: Price }): React.JSX.Element {
  const { snapshot, editable } = useApp();
  const form = useSave();
  const done = useDone();
  const read = useAmountReader();
  const [stored] = useState({ ...draftOf(price), amount: editableAmount(price.amount) });
  const [draft, setDraft] = useState(stored);
  const patch = (change: Partial<typeof draft>) => setDraft({ ...draft, ...change });

  function submit(): void {
    const { fields, error } = readPrice(draft, read);
    if (error || !draft.first) {
      form.setError(error || "Enter the first charge date.");
      return;
    }
    void form.save("update_price", { price_id: price.id, ...edited(all(draft, fields), all(stored, readPrice(stored, read).fields), PRICE_PARTS) },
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
