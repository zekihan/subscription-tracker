import { useEffect, useState } from "react";
import type React from "react";
import { currentDay, timeText } from "../data/dates.ts";
import { getStore } from "../data/index.ts";
import { Quick } from "./Quick.tsx";
import { navigate } from "./route.ts";
import { useApp } from "./shared.tsx";
import type { HistoryEntry, Me } from "../types.ts";

export function Settings(): React.JSX.Element {
  const { snapshot, editable } = useApp();
  const store = getStore();
  const [me, setMe] = useState<Me | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    void getStore().fetchMe().then(setMe).catch(() => setMe(null));
  }, []);

  async function exportJSON(): Promise<void> {
    setBusy(true);
    await store.exportJSON();
    setBusy(false);
  }

  const methods = snapshot.payment_methods.length;
  return (
    <>
      <ul className="card rows">
        <li>
          <button type="button" className="row" onClick={() => navigate({ page: "history" })}>
            <span className="n">History<small>every change, with Undo</small></span><span className="a muted" aria-hidden="true">›</span>
          </button>
        </li>
        <li>
          <button type="button" className="row" onClick={() => navigate({ page: "payment-methods" })}>
            <span className="n">Payment methods<small>{methods === 0 ? "cards, PayPal and others" : snapshot.payment_methods.map(method => method.label).join(", ")}</small></span>
            <span className="a muted" aria-hidden="true">›</span>
          </button>
        </li>
      </ul>
      <div className="acts">
        <button type="button" className="btn plain" data-testid="export" disabled={busy || !editable} onClick={() => void exportJSON()}>Export as JSON</button>
        <button type="button" className="btn plain" data-testid="sign-out" disabled={!editable} onClick={() => void store.signOut()}>Sign out</button>
      </div>
      <p className="hint">
        {me && <>Signed in as {me.name ?? me.email ?? me.subject}. </>}
        Today and all dates are in {snapshot.time_zone}.
      </p>
    </>
  );
}

export function History({ subscriptionId }: { subscriptionId?: string }): React.JSX.Element {
  const { snapshot, state } = useApp();
  const [older, setOlder] = useState<HistoryEntry[]>([]);
  const [cursor, setCursor] = useState<string | null>(null);
  const [status, setStatus] = useState<"idle" | "loading" | "failed">("idle");
  const own = !subscriptionId;
  const newest = snapshot.history.changes;

  async function load(from: string, reset: boolean): Promise<void> {
    setStatus("loading");
    try {
      const page = await getStore().fetchHistory(from, subscriptionId);
      setOlder(reset ? page.changes : [...older, ...page.changes]);
      setCursor(page.next_cursor);
      setStatus("idle");
    } catch {
      setStatus("failed");
    }
  }

  // What can be undone changes with every change, so everything is asked for again.
  useEffect(() => {
    setOlder([]);
    setCursor(own ? snapshot.history.next_cursor : null);
    if (!own && state.online) void load("", true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [snapshot, subscriptionId]);

  const known = own ? [...newest, ...older] : older;
  const shown = known.length > 0 || own || status !== "failed" ? known
    : newest.filter(change => change.subscription_ids.includes(subscriptionId ?? ""));
  return (
    <>
      {shown.length === 0 ? (
        <p className="card empty">{status === "loading" ? "Loading…" : "No changes yet."}</p>
      ) : (
        <ul className="card rows" data-testid="history">
          {shown.map(change => (
            <li key={change.id} className="row">
              <span className="n">{change.text}<small>{change.by === "PWA" ? "you" : change.by}, {timeText(change.at, snapshot.time_zone, currentDay(snapshot.time_zone))}</small></span>
              {change.can_undo
                ? <Quick type="undo" input={{ change_id: change.id }} seen={[]} label="Undo" done="Undone" />
                : <span className="gone">changed since</span>}
            </li>
          ))}
        </ul>
      )}
      {cursor && (
        <div className="acts">
          <button type="button" className="btn plain" disabled={status === "loading" || !state.online} onClick={() => void load(cursor, false)}>Older changes</button>
        </div>
      )}
      {status === "failed" && <p className="hint">Older changes need a connection.</p>}
      <p className="hint">Changes are kept for a year.</p>
    </>
  );
}
