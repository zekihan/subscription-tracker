import { useState } from "react";
import type React from "react";
import { editable as editableAmount } from "../data/amounts.ts";
import { longDate, nearDate } from "../data/dates.ts";
import { edited, priceOn, subIn } from "../data/index.ts";
import {
  BillingDayField, billingDayOf, draftOf, IntervalField, KindField, PRICE_MEANING, PRICE_PARTS, PriceAmount, priceAgain, readNewPrice, readPrice, useAmountReader, useNewPrice,
} from "./fields.tsx";
import type { PriceDraft } from "./fields.tsx";
import { Field, SaveForm, Sheet, useApp, useDone, useDraft, useSave } from "./shared.tsx";
import { priceText } from "./text.ts";
import type { Charge, Price, Subscription } from "../types.ts";

/** `charged` is a charge at another price, which the new one starts from. */
export function ChangePriceSheet({ sub: given, charged }: { sub: Subscription; charged?: Charge }): React.JSX.Element {
  const { snapshot } = useApp();
  const form = useSave();
  const sub = subIn(form.basis, given);
  const records = [charged?.receipt, charged?.statement].flatMap(record => record?.id ?? []);
  const charge = sub.charges.find(({ receipt, statement }) => [receipt, statement].some(record => record && records.includes(record.id)));
  const done = useDone();
  const read = useAmountReader();
  const { draft, base, patch, again } = useNewPrice(
    form.basis, charge?.billing_date ?? charge?.date ?? sub.next_charge?.date ?? snapshot.today, day => priceOn(sub, day), charge?.amount,
  );
  const [moves, setMoves] = useState(false);

  function submit(): void {
    const { fields, error } = readNewPrice(draft, base, read);
    if (error || !draft.first || (!moves && Object.keys(fields).length === 0)) {
      form.setError(error || (draft.first ? "Enter the new amount." : "Enter the date."));
      return;
    }
    void form.save("change_price", {
      id: sub.id, ...fields, [moves ? "first_charge_on" : "from"]: draft.first, ...(moves ? billingDayOf(draft) : {}),
    }, [sub.id], result => done(`${sub.name}: price changed`, result));
  }

  return (
    <Sheet title={`${sub.name}: change price`}>
      <SaveForm form={form} submit={submit} again={again}>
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
          <input type="date" value={draft.first} onChange={event => patch({ first: event.target.value, billingDay: "" })} />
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

export function EditPriceSheet({ sub: given, price: opened }: { sub: Subscription; price: Price }): React.JSX.Element {
  const { snapshot, editable } = useApp();
  const form = useSave(now => subIn(now, given).prices.some(({ id }) => id === opened.id));
  const done = useDone();
  const read = useAmountReader();
  const sub = subIn(form.basis, given);
  const price = sub.prices.find(({ id }) => id === opened.id) ?? opened;
  const stored = { ...draftOf(price), amount: editableAmount(price.amount) };
  const { draft, cleared, patch } = useDraft(() => stored, PRICE_MEANING);

  function submit(): void {
    const { fields, error } = readPrice(draft, read);
    if (error || !draft.first) {
      form.setError(error || "Enter the first charge date.");
      return;
    }
    const changes = edited(all(draft, fields), all(stored, readPrice(stored, read).fields), PRICE_PARTS);
    if (Object.keys(changes).length === 0) {
      form.setError("There is nothing to correct.");
      return;
    }
    void form.save("update_price", { price_id: price.id, ...changes }, [sub.id],
      result => done(`${sub.name}: price corrected`, result));
  }

  return (
    <Sheet title={`${sub.name}: correct price`}>
      <SaveForm
        form={form} submit={submit} label="Correct" again={cleared.length > 0 ? priceAgain(price) : ""}
        extra={sub.prices.length > 1 && (
          <button type="button" className="btn danger" disabled={!editable || form.saving !== "idle"}
            onClick={() => void form.save("remove_price", { price_id: price.id }, [sub.id], result => done(`${sub.name}: price removed`, result))}>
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
