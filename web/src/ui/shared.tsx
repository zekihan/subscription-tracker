import { cloneElement, createContext, useContext, useEffect, useId, useRef, useState } from "react";
import type React from "react";
import type { ReactElement, ReactNode } from "react";
import { differing, follow, getStore, newOp, seenIn } from "../data/index.ts";
import type { Meaning, Op, StoreState, Typed } from "../data/index.ts";
import type { OpResponse, OpResult, Snapshot } from "../types.ts";

/** What every screen shows and whether changes can be saved now. */
export interface AppData {
  snapshot: Snapshot;
  state: StoreState;
  editable: boolean;
  open: (sheet: ReactNode) => void;
  close: () => void;
}

export const AppContext = createContext<AppData | null>(null);

export function useApp(): AppData {
  const app = useContext(AppContext);
  if (!app) throw new Error("missing app context");
  return app;
}

export function Notes({ text }: { text: string }): React.JSX.Element {
  return (
    <>
      {text.split(/(https?:\/\/[^\s<>"]+[^\s<>".,;:!?)\]])/g).map((part, index) => index % 2 === 1
        ? <a key={index} href={part} target="_blank" rel="noopener noreferrer">{part}</a>
        : part)}
    </>
  );
}

export function Sheet({ title, children }: { title: string; children: ReactNode }): React.JSX.Element {
  const { close } = useApp();
  const ref = useRef<HTMLDialogElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const titleId = useId();
  useEffect(() => {
    const dialog = ref.current;
    if (!dialog) return;
    const previous = document.activeElement;
    dialog.showModal();
    heading.current?.focus();
    return () => {
      dialog.close();
      if (previous instanceof HTMLElement && previous.isConnected) previous.focus();
    };
  }, []);
  return (
    <dialog ref={ref} className="sheet" aria-labelledby={titleId} onCancel={event => { event.preventDefault(); close(); }}>
      <div className="sheet-head">
        <h2 id={titleId} tabIndex={-1} ref={heading}>{title}</h2>
        <button type="button" className="close" onClick={close} aria-label="Close">×</button>
      </div>
      {children}
    </dialog>
  );
}

export type Saving = "idle" | "saving" | "unknown";

/**
 * Saves changes from a sheet. When the connection drops, the outcome is
 * unknown: the same request is sent again until there is an answer, so that
 * nothing is applied twice.
 *
 * `basis` is what the form is based on: everything as it was when the sheet
 * opened. `save` names the subscription or payment method that the change is
 * about, first the one it edits. When one of them has changed, nothing is saved,
 * and `basis` becomes what is there now. A form that takes everything but the
 * owner's own input from it needs nothing else. `isThere` finds the price or
 * charge that the form edits.
 */
export function useSave(isThere: (snapshot: Snapshot) => boolean = () => true): {
  basis: Snapshot;
  saving: Saving;
  error: string;
  setError: (message: string) => void;
  save: (type: string, input: object, seen: string[], done?: (result: OpResult) => void) => Promise<void>;
  retry: () => Promise<void>;
} {
  const store = getStore();
  const { snapshot } = useApp();
  const [basis, setBasis] = useState(snapshot);
  const [saving, setSaving] = useState<Saving>("idle");
  const [error, setError] = useState("");
  const pending = useRef<{ op: Op; seen: string[]; done?: (result: OpResult) => void } | null>(null);

  async function send(): Promise<void> {
    if (!pending.current) return;
    setSaving("saving");
    setError("");
    try {
      const { op, seen, done } = pending.current;
      const response = await store.change(op);
      pending.current = null;
      setSaving("idle");
      if (response.ok && response.result) {
        done?.(response.result);
      } else if (response.error?.code !== "changed") {
        setError(sentence(response.error?.message ?? "It could not be saved"));
      } else if (!response.snapshot.revs[seen[0]] || !isThere(response.snapshot)) {
        setError("This was removed elsewhere meanwhile.");
      } else {
        setBasis(response.snapshot);
        setError("This was changed elsewhere meanwhile, so nothing is saved yet. What you haven't edited shows the current values. Look at it and save again.");
      }
    } catch {
      setSaving("unknown");
    }
  }

  return {
    basis,
    saving,
    error,
    setError,
    save: (type, input, seen, done) => {
      pending.current = { op: newOp(type, input, seenIn(basis, seen)), seen, done };
      return send();
    },
    retry: send,
  };
}

/**
 * What a form shows: what is stored, except where the owner typed something
 * else. What is stored can depend on what was typed. `cleared` has the amounts
 * that lost their meaning, until they are typed again. `fit` takes out what the
 * owner couldn't have typed over what is stored now.
 */
export function useDraft<T extends object>(
  show: (typed: Partial<T>) => T, meaning: Meaning<T> = {}, fit: (typed: Partial<T>, stored: T) => Partial<T> = typed => typed,
): {
  draft: T;
  cleared: (keyof T)[];
  patch: (change: Partial<T>) => void;
} {
  const [state, setState] = useState<Typed<T>>(() => ({ stored: show({}), typed: {}, cleared: [] }));
  const stored = show(state.typed);
  const now = follow(state, stored, meaning);
  const typed = fit(now.typed, stored);
  return {
    draft: { ...stored, ...typed },
    cleared: now.cleared,
    patch: change => {
      const next = { ...typed, ...change };
      const under = show(next);
      setState({ stored: under, typed: differing(next, under), cleared: now.cleared.filter(field => !(field in change)) });
    },
  };
}

const FIELD_NAMES: Record<string, string> = {
  first_charge_on: "The first charge date", interval_count: "The interval", interval_unit: "The interval", notice_days: "The notice",
  billing_day: "The billing day", trial_started_on: "The start of the trial", ends_on: "The end date", last_digits: "The last digits",
  original_amount: "The original amount", billing_date: "The billing date", statement_names: "The statement names",
};

/** Turns a refusal of the server into a sentence for the form. */
export function sentence(message: string): string {
  return message.split("\n").map(line => sentenceOf(line.replace(/^(\w+)\[\d+\](?:\.(\w+))?: /, (_, list: string, field?: string) => `${field ?? list} `))).join(" ");
}

function sentenceOf(message: string): string {
  const [first] = message.split(" ", 1);
  const text = FIELD_NAMES[first] ? FIELD_NAMES[first] + message.slice(first.length) : message;
  return text.charAt(0).toUpperCase() + text.slice(1) + (/[.!?]$/.test(text) ? "" : ".");
}

/** A form in a sheet, with its save button, errors and "Try again". */
export function SaveForm({ form, submit, label = "Save", again = "", children, extra }: {
  form: ReturnType<typeof useSave>;
  submit: () => void;
  label?: string;
  /** Why an amount has to be typed again before this can be saved. */
  again?: string;
  children: ReactNode;
  extra?: ReactNode;
}): React.JSX.Element {
  const { editable } = useApp();
  const unknown = form.saving === "unknown";
  return (
    <form
      noValidate
      onSubmit={event => {
        event.preventDefault();
        if (unknown) void form.retry();
        else if (form.saving !== "idle" || !editable) return;
        else if (again) form.setError("");
        else submit();
      }}
    >
      <div className="sheet-body">
        <fieldset disabled={form.saving !== "idle"}>{children}</fieldset>
      </div>
      <div className="sheet-foot">
        {(form.error || again) && <p className="error" role="alert">{[form.error, again].filter(Boolean).join(" ")}</p>}
        {unknown && (
          <p className="error" role="alert">
            The connection was lost, so it may or may not be saved. Try again: it is never saved twice.
          </p>
        )}
        {!editable && !unknown && <p className="hint">You are offline. Changes can be saved again when there is a connection.</p>}
        <div className="acts">
          <button type="submit" className="btn" disabled={form.saving === "saving" || (!editable && !unknown)}>
            {unknown ? "Try again" : form.saving === "saving" ? "Saving…" : label}
          </button>
          {!unknown && extra}
        </div>
      </div>
    </form>
  );
}

/** Says what happened to a change, with an Undo. */
export function report({ ok, result, error }: Pick<OpResponse, "ok" | "result" | "error">, done: string): void {
  const store = getStore();
  if (error?.code === "changed") store.pushToast("This was changed elsewhere meanwhile, so nothing was saved. Look at it again.");
  else if (!ok || !result) store.pushToast(sentence(error?.message ?? "It could not be saved"));
  else if (result.changed) store.pushToast(result.note ? `${done}. ${result.note}` : done, result.change_id ?? undefined);
  else store.pushToast("It was like that already.");
}

/** A change that needs no form, and what may have to follow it. */
export interface Step {
  op: Op;
  done: string;
  /** What the change is based on, also the one that follows. */
  seen?: Record<string, string>;
  next?: (result: OpResult) => { type: string; input: object } | undefined;
}

/** Sends a change and what follows it. Returns the one that got no answer, or null. */
export async function send(step: Step): Promise<Step | null> {
  for (let current = step; ;) {
    let response: OpResponse;
    try {
      response = await getStore().change(current.op);
    } catch {
      return current;
    }
    const more = response.ok && response.result ? current.next?.(response.result) : undefined;
    if (!more) {
      report(response, step.done);
      return null;
    }
    current = { op: newOp(more.type, more.input, step.seen), done: step.done, seen: step.seen };
  }
}

/** Closes the sheet and says what happened, with an Undo. */
export function useDone(): (message: string, result: OpResult) => void {
  const { close } = useApp();
  return (message, result) => {
    close();
    report({ ok: true, result, error: null }, message);
  };
}

export function Field({ label, hint, children }: { label: string; hint?: string; children: ReactElement<React.AriaAttributes> }): React.JSX.Element {
  const hintId = useId();
  return (
    <div className="field">
      <label>
        <span>{label}</span>
        {hint ? cloneElement(children, { "aria-describedby": hintId }) : children}
      </label>
      {hint && <small id={hintId}>{hint}</small>}
    </div>
  );
}

/** A choice between a few values, as in the tabs. */
export function Choice<T extends string>({ label, value, options, onChange }: {
  label: string;
  value: T;
  options: readonly (readonly [T, string])[];
  onChange: (value: T) => void;
}): React.JSX.Element {
  return (
    <div className="tabs" role="group" aria-label={label}>
      {options.map(([option, text]) => (
        <button key={option} type="button" aria-pressed={value === option} onClick={() => onChange(option)}>{text}</button>
      ))}
    </div>
  );
}

/** Names typed with commas, or something else, between them. */
export function splitNames(text: string, separator = ","): string[] {
  return text.split(separator).map(name => name.trim()).filter(Boolean);
}
