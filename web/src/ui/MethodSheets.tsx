import { useState } from "react";
import type React from "react";
import { Field, SaveForm, Sheet, useApp, useDone, useDraft, useSave } from "./shared.tsx";
import { Quick } from "./Quick.tsx";
import { MONTHS } from "../data/dates.ts";
import { edited, paidWith } from "../data/index.ts";
import { joined } from "./text.ts";
import type { PaymentMethod, PaymentMethodUse, Snapshot } from "../types.ts";

export function expiryText(expires: string): string {
  return `${expires.slice(5)}/${expires.slice(0, 4)}`;
}

function methodIn(snapshot: Snapshot, method: PaymentMethod): PaymentMethod {
  return snapshot.payment_methods.find(({ id }) => id === method.id) ?? method;
}

export function MethodSheet({ method, onAdded }: { method?: PaymentMethod; onAdded?: (added: PaymentMethod) => void }): React.JSX.Element {
  const { snapshot, close } = useApp();
  const form = useSave();
  const done = useDone();
  const stored = method && methodIn(form.basis, method);
  const { draft: { name, digits, month, year }, patch } = useDraft(() => ({
    name: stored?.name ?? "", digits: stored?.last_digits ?? "", month: stored?.expires?.slice(5) ?? "", year: stored?.expires?.slice(0, 4) ?? "",
  }));
  const thisYear = Number(snapshot.today.slice(0, 4));
  const years = [...new Set([...(year ? [Number(year)] : []), ...Array.from({ length: 16 }, (_, index) => thisYear + index)])].sort();

  function submit(): void {
    if (!month !== !year) {
      form.setError("Choose both the month and the year, or neither.");
      return;
    }
    const fields = { name, last_digits: digits.trim() || null, expires: month ? `${year}-${month}` : null };
    void form.save("save_payment_method", stored ? { id: stored.id, ...edited(fields, { ...stored }) } : fields, stored ? [stored.id] : [], result => {
      if (onAdded && result.payment_method) {
        close();
        onAdded(result.payment_method);
      } else {
        done(method ? "Payment method changed" : "Payment method added", result);
      }
    });
  }

  return (
    <Sheet title={method ? method.label : "Add payment method"}>
      <SaveForm form={form} submit={submit} label={method ? "Save" : "Add"}>
        <Field label="Name"><input value={name} maxLength={60} placeholder="Main card" onChange={event => patch({ name: event.target.value })} /></Field>
        <Field label="Last four digits" hint="Leave the rest out for PayPal, a bank transfer or an app store.">
          <input inputMode="numeric" value={digits} maxLength={4} placeholder="1234" onChange={event => patch({ digits: event.target.value })} />
        </Field>
        <div className="pair">
          <Field label="Expires in">
            <select value={month} onChange={event => patch({ month: event.target.value })}>
              <option value="">no month</option>
              {MONTHS.map((text, index) => <option key={text} value={String(index + 1).padStart(2, "0")}>{text}</option>)}
            </select>
          </Field>
          <Field label="Year">
            <select value={year} onChange={event => patch({ year: event.target.value })}>
              <option value="">no year</option>
              {years.map(value => <option key={value}>{value}</option>)}
            </select>
          </Field>
        </div>
      </SaveForm>
    </Sheet>
  );
}

export function MoveSheet({ from: given, to }: { from: PaymentMethod; to?: string }): React.JSX.Element {
  const { open } = useApp();
  const form = useSave();
  const done = useDone();
  const from = methodIn(form.basis, given);
  const others = form.basis.payment_methods.filter(method => method.id !== from.id);
  const [target, setTarget] = useState(to ?? others[0]?.id ?? "");
  const users = form.basis.payment_methods.find(method => method.id === from.id)?.subscriptions ?? [];
  const chosen = others.find(method => method.id === target);
  const addNew = () => open(<MethodSheet onAdded={added => open(<MoveSheet from={from} to={added.id} />)} />);
  return (
    <Sheet title="Move subscriptions">
      <SaveForm
        form={form} label={others.length > 0 ? "Move" : "Add a new card"}
        again={others.length > 0 && !chosen ? "The chosen one was removed. Choose where to move them." : ""}
        submit={() => {
          if (!chosen) addNew();
          else void form.save("move_subscriptions", { from: from.id, to: chosen.id }, [from.id, chosen.id, ...paidWith(form.basis, from.id)], result => done(`Moved to ${chosen.label}`, result));
        }}
        extra={others.length > 0 && <button type="button" className="btn plain" onClick={addNew}>Add a new card</button>}
      >
        <p>{from.label} pays for {users.length > 0 ? joined(users.map(({ name }) => name)) : "nothing"}.</p>
        {others.length > 0 && (
          <Field label="Move them to">
            <select value={chosen?.id ?? ""} onChange={event => setTarget(event.target.value)}>
              {!chosen && <option value="" disabled>not chosen</option>}
              {others.map(method => <option key={method.id} value={method.id}>{method.label}</option>)}
            </select>
          </Field>
        )}
        {from.expires && <p className="hint">A card that was renewed under the same number only needs its new expiry date, under Payment methods.</p>}
      </SaveForm>
    </Sheet>
  );
}

function methodText(method: PaymentMethodUse): string {
  const parts = method.expires ? [`expires ${expiryText(method.expires)}`] : [];
  parts.push(method.subscriptions.length > 0 ? `pays for ${joined(method.subscriptions.map(({ name }) => name))}` : "not used");
  return parts.join(", ");
}

export function PaymentMethods(): React.JSX.Element {
  const { snapshot, open, editable } = useApp();
  return (
    <>
      {snapshot.payment_methods.length === 0 ? (
        <p className="card empty">No payment methods yet.</p>
      ) : (
        <ul className="card rows">
          {snapshot.payment_methods.map(method => (
            <li key={method.id} className="row wrap">
              <span className="n">{method.label}<small>{methodText(method)}</small></span>
              <span className="acts">
                <button type="button" className="btn plain small" disabled={!editable} onClick={() => open(<MethodSheet method={method} />)}>Edit</button>
                {method.subscriptions.length > 0 && (
                  <button type="button" className="btn plain small" disabled={!editable} onClick={() => open(<MoveSheet from={method} />)}>Move subscriptions</button>
                )}
                <Quick type="remove_payment_method" input={{ id: method.id }} seen={[method.id, ...paidWith(snapshot, method.id)]} label="Remove" done={`${method.label} removed`} />
              </span>
            </li>
          ))}
        </ul>
      )}
      <div className="acts">
        <button type="button" className="btn" disabled={!editable} onClick={() => open(<MethodSheet />)}>Add payment method</button>
      </div>
    </>
  );
}

