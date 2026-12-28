import { useEffect, useState } from "react";
import type React from "react";
import { allMembers, allTags } from "../data/costs.ts";
import { longDate, nearDate } from "../data/dates.ts";
import { edited, getStore, priceBefore, subIn } from "../data/index.ts";
import { formatMoney } from "../data/amounts.ts";
import { BillingDayField, billingDayOf, IntervalField, KindField, PriceAmount, readNewPrice, readPrice, useAmountReader, useNewPrice } from "./fields.tsx";
import type { PriceDraft } from "./fields.tsx";
import { navigate } from "./route.ts";
import { Field, SaveForm, Sheet, splitNames, useApp, useDone, useDraft, useSave } from "./shared.tsx";
import { joined, priceText } from "./text.ts";
import type { Subscription } from "../types.ts";

interface Details {
  tags: string;
  members: string;
  seats: string;
  paidWith: string;
  account: string;
  notice: string;
  statementNames: string;
  notes: string;
}

const NO_DETAILS: Details = { tags: "", members: "", seats: "", paidWith: "", account: "", notice: "", statementNames: "", notes: "" };

function DetailFields({ details, onChange }: { details: Details; onChange: (patch: Partial<Details>) => void }): React.JSX.Element {
  const { snapshot } = useApp();
  const tags = allTags(snapshot);
  const members = allMembers(snapshot);
  return (
    <>
      <Field label="Tags" hint={`With commas between them${tags.length > 0 ? `. In use: ${tags.join(", ")}` : ", such as family, homelab"}`}>
        <input value={details.tags} autoCapitalize="none" onChange={event => onChange({ tags: event.target.value })} />
      </Field>
      <Field label="Used by" hint={`“me” is you${members.length > 1 ? `. In use: ${members.join(", ")}` : ". Two or more people make it a shared plan"}`}>
        <input value={details.members} placeholder="me, Mom" onChange={event => onChange({ members: event.target.value })} />
      </Field>
      <div className="pair">
        <Field label="Seats"><input inputMode="numeric" value={details.seats} onChange={event => onChange({ seats: event.target.value })} /></Field>
        <Field label="Notice in days">
          <input inputMode="numeric" value={details.notice} onChange={event => onChange({ notice: event.target.value })} />
        </Field>
      </div>
      <Field label="Paid with">
        <select value={details.paidWith} onChange={event => onChange({ paidWith: event.target.value })}>
          <option value="">not set</option>
          {snapshot.payment_methods.map(method => <option key={method.id} value={method.id}>{method.label}</option>)}
          {details.paidWith && !snapshot.payment_methods.some(({ id }) => id === details.paidWith) && (
            <option value={details.paidWith}>removed, choose another one</option>
          )}
        </select>
      </Field>
      <Field label="Account" hint="Your sign-in address or user name there. Never a password.">
        <input value={details.account} maxLength={200} autoCapitalize="none" autoComplete="off" onChange={event => onChange({ account: event.target.value })} />
      </Field>
      <Field label="Names on receipts and statements" hint="One on each line, such as AWS EMEA.">
        <textarea rows={2} value={details.statementNames} onChange={event => onChange({ statementNames: event.target.value })} />
      </Field>
      <Field label="Notes">
        <textarea value={details.notes} maxLength={2000} onChange={event => onChange({ notes: event.target.value })} />
      </Field>
    </>
  );
}

/** The details for the server, or what is wrong with them. */
function readDetails(details: Details): { fields: Record<string, unknown>; error: string } {
  const number = (text: string) => (text.trim() ? Number(text) : null);
  const fields = {
    tags: splitNames(details.tags), members: splitNames(details.members), statement_names: splitNames(details.statementNames, "\n"),
    seats: number(details.seats), notice_days: number(details.notice), paid_with: details.paidWith || null,
    account: details.account, notes: details.notes,
  };
  for (const [name, value] of [["seats", fields.seats], ["notice", fields.notice_days]] as const) {
    if (value !== null && !Number.isInteger(value)) return { fields, error: `Enter the ${name} as a whole number, or leave it empty.` };
  }
  return { fields, error: "" };
}

export function AddSheet(): React.JSX.Element {
  const { snapshot, close } = useApp();
  const form = useSave();
  const done = useDone();
  const read = useAmountReader();
  const [name, setName] = useState("");
  const [draft, setDraft] = useState<PriceDraft>({ kind: "fixed", amount: "", currency: "TRY", unit: "month", count: "1", first: snapshot.today, billingDay: "" });
  const [trial, setTrial] = useState("");
  const [ends, setEnds] = useState("");
  const [details, setDetails] = useState(NO_DETAILS);
  const [similar, setSimilar] = useState<Subscription[]>([]);
  const [second, setSecond] = useState(false);
  const patch = (change: Partial<PriceDraft>) => setDraft({ ...draft, ...change });

  useEffect(() => {
    setSecond(false);
    if (!name.trim()) {
      setSimilar([]);
      return;
    }
    let stale = false;
    const timer = setTimeout(() => {
      void getStore().fetchSimilar(name.trim()).then(found => {
        if (!stale) setSimilar(found);
      });
    }, 300);
    return () => {
      stale = true;
      clearTimeout(timer);
    };
  }, [name]);

  function submit(): void {
    const price = readPrice(draft, read);
    const more = readDetails(details);
    const error = !name.trim() ? "Enter a name." : price.error || (!draft.first ? "Enter the first charge date." : more.error);
    if (error) {
      form.setError(error);
      return;
    }
    void form.save("add_subscription", {
      name, ...price.fields, first_charge_on: draft.first, ...billingDayOf(draft), ...more.fields,
      ...(trial ? { trial_started_on: trial } : {}), ...(ends ? { ends_on: ends } : {}), ...(second ? { allow_similar: true } : {}),
    }, [], result => {
      if (result.result === "similar") {
        setSimilar(result.similar ?? []);
        form.setError("There is a similar one. Open it, or say that this is a second one.");
        return;
      }
      done(result.result === "already_there" ? `${name.trim()} is there already` : `${name.trim()} added`, result);
      if (result.subscription) navigate({ page: "subscription", id: result.subscription.id });
    });
  }

  return (
    <Sheet title="Add subscription">
      <SaveForm form={form} submit={submit} label="Add">
        <Field label="Name" hint="Only the service. The plan goes into the notes.">
          <input value={name} maxLength={100} placeholder="Spotify" autoComplete="off" onChange={event => setName(event.target.value)} />
        </Field>
        {similar.length > 0 && (
          <div className="notice" role="status">
            <p>
              Similar: {similar.map((sub, index) => (
                <span key={sub.id}>
                  {index > 0 && ", "}
                  <button type="button" className="link" onClick={() => { close(); navigate({ page: "subscription", id: sub.id }); }}>{sub.name}</button>
                  {sub.status === "ended" && " (ended)"}
                </span>
              ))}
            </p>
            <label className="tick">
              <input type="checkbox" checked={second} onChange={event => setSecond(event.target.checked)} /> This is a second one
            </label>
          </div>
        )}
        <KindField draft={draft} onChange={patch} />
        <PriceAmount draft={draft} onChange={patch} />
        <IntervalField draft={draft} onChange={patch} />
        <Field label="First charge date" hint="Past dates count too.">
          <input type="date" value={draft.first} onChange={event => patch({ first: event.target.value, billingDay: "" })} />
        </Field>
        <BillingDayField draft={draft} onChange={patch} />
        <details>
          <summary>Trial, end date and more</summary>
          <div>
            <div className="pair">
              <Field label="Free trial since" hint="Free until the first charge."><input type="date" value={trial} onChange={event => setTrial(event.target.value)} /></Field>
              <Field label="Ends on" hint="The first day without it."><input type="date" value={ends} onChange={event => setEnds(event.target.value)} /></Field>
            </div>
            <DetailFields details={details} onChange={change => setDetails({ ...details, ...change })} />
          </div>
        </details>
      </SaveForm>
    </Sheet>
  );
}

export function EditSheet({ sub: given }: { sub: Subscription }): React.JSX.Element {
  const form = useSave();
  const done = useDone();
  const sub = subIn(form.basis, given);
  const stored: Details & { name: string } = {
    name: sub.name, tags: sub.tags.join(", "), members: sub.members.join(", "), seats: String(sub.seats ?? ""), paidWith: sub.paid_with?.id ?? "",
    account: sub.account, notice: String(sub.notice_days ?? ""), statementNames: sub.statement_names.join("\n"), notes: sub.notes,
  };
  const { draft: details, patch } = useDraft(() => stored);
  const { name } = details;

  function submit(): void {
    const { fields, error } = readDetails(details);
    if (error || !name.trim()) {
      form.setError(error || "Enter a name.");
      return;
    }
    void form.save("update_subscription", { id: sub.id, ...edited({ name, ...fields }, { name: sub.name, ...readDetails(stored).fields }) }, [sub.id], result => done(`${name.trim()} saved`, result));
  }

  return (
    <Sheet title={`Edit ${sub.name}`}>
      <SaveForm form={form} submit={submit}>
        <Field label="Name"><input value={name} maxLength={100} onChange={event => patch({ name: event.target.value })} /></Field>
        <DetailFields details={details} onChange={patch} />
      </SaveForm>
    </Sheet>
  );
}

export function EndSheet({ sub: given }: { sub: Subscription }): React.JSX.Element {
  const { snapshot } = useApp();
  const form = useSave();
  const done = useDone();
  const sub = subIn(form.basis, given);
  const stored = sub.status === "ending" || sub.status === "ended" ? sub.ends_on ?? "" : "";
  const { draft: { on }, patch } = useDraft(() => ({ on: stored }));
  const correcting = sub.ends_on !== null;

  function submit(): void {
    void form.save("end_subscription", { id: sub.id, ...(on && on !== stored ? { ends_on: on } : {}) }, [sub.id], result => {
      const still = result.still_charged ?? [];
      const dates = joined(still.map(line => `${line.cost ? formatMoney(line.cost) : "a charge"} on ${nearDate(line.date, snapshot.today)}`));
      const verb = (result.ends_on ?? "") > snapshot.today ? "ends" : "ended";
      done(`${sub.name} ${verb} on ${nearDate(result.ends_on ?? "", snapshot.today)}${dates ? `. Still charged: ${dates}` : ""}`, result);
    });
  }

  return (
    <Sheet title={correcting ? `${sub.name}: end date` : `${sub.name}: cancelled`}>
      <SaveForm form={form} submit={submit} label={correcting ? "Save" : "Mark as cancelled"}>
        <p>
          {correcting
            ? "The first day without it."
            : `Without a date it ends on the first billing date that can still be avoided${sub.notice_days ? `, after ${sub.notice_days} days' notice` : ""}.`}
        </p>
        <Field label="Ends on" hint="The first day without the subscription. Past dates count too.">
          <input type="date" value={on} onChange={event => patch({ on: event.target.value })} />
        </Field>
        <p className="hint">This only records it. Cancel the plan with the provider yourself.</p>
      </SaveForm>
    </Sheet>
  );
}

export function ResumeSheet({ sub: given }: { sub: Subscription }): React.JSX.Element {
  const { snapshot } = useApp();
  const form = useSave();
  const sub = subIn(form.basis, given);
  const seen = [sub.id];
  const done = useDone();
  const read = useAmountReader();
  // A paused plan has no end date ahead, only the one that began the pause.
  const ended = sub.ends_on ?? sub.end_dates.filter(end => end <= snapshot.today).at(-1) ?? snapshot.today;
  const ahead = ended >= snapshot.today;
  const [never, setNever] = useState(false);
  const { draft, base, patch, touched, again } = useNewPrice(form.basis, snapshot.today, day => priceBefore(sub, day));
  const simple = ahead || never;

  function submit(): void {
    if (simple) {
      void form.save("resume_subscription", { id: sub.id, first_charge_on: ended }, seen,
        result => done(`${sub.name} goes on`, result));
      return;
    }
    const { fields, error } = readNewPrice(draft, base, read);
    if (error || !draft.first) {
      form.setError(error || "Enter the date.");
      return;
    }
    void form.save("resume_subscription", { id: sub.id, first_charge_on: draft.first, ...fields, ...billingDayOf(draft) }, seen,
      result => done(`${sub.name} resumed`, result));
  }

  return (
    <Sheet title={`Resume ${sub.name}`}>
      <SaveForm form={form} submit={submit} label="Resume" again={simple ? "" : again}>
        {ahead ? (
          <p>It goes on as if it had not been cancelled.</p>
        ) : (
          <>
            <p>It ended on {longDate(ended, snapshot.today)}. The time until it starts again has no charges.</p>
            <label className="tick">
              <input type="checkbox" checked={never} onChange={event => setNever(event.target.checked)} /> It never stopped
            </label>
          </>
        )}
        {!simple && (
          <>
            <Field label="First charge">
              <input type="date" value={draft.first} onChange={event => patch({ first: event.target.value, billingDay: "" })} />
            </Field>
            <BillingDayField draft={draft} onChange={patch} />
            {!touched && <p className="hint">It starts again at {priceText(base)}.</p>}
            <details>
              <summary>Another price than before</summary>
              <div>
                <KindField draft={draft} onChange={patch} />
                <PriceAmount draft={draft} onChange={patch} />
                <IntervalField draft={draft} onChange={patch} />
              </div>
            </details>
          </>
        )}
      </SaveForm>
    </Sheet>
  );
}

export function RemoveSheet({ sub }: { sub: Subscription }): React.JSX.Element {
  const form = useSave();
  const done = useDone();
  return (
    <Sheet title={`Remove ${sub.name}?`}>
      <SaveForm form={form} label="Remove" submit={() => void form.save("remove_subscription", { id: sub.id }, [sub.id], result => {
        done(`${sub.name} removed`, result);
        navigate({ page: "home" }, true);
      })}>
        <p>This deletes it with its prices and charges, also from past months. It is for mistakes: a plan that you cancelled is marked as cancelled instead.</p>
      </SaveForm>
    </Sheet>
  );
}
