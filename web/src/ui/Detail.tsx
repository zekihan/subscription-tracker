import { useState } from "react";
import type React from "react";
import { formatMoney, lira } from "../data/amounts.ts";
import { chargesOf } from "../data/index.ts";
import { fullDate, longDate, nearDate } from "../data/dates.ts";
import { ChargeRecordSheet, ChargeSheet } from "./ChargeSheets.tsx";
import { perText } from "./Home.tsx";
import { expiryText } from "./MethodSheets.tsx";
import { ChangePriceSheet, EditPriceSheet } from "./PriceSheets.tsx";
import { navigate } from "./route.ts";
import { Notes, useApp } from "./shared.tsx";
import { EndSheet, RemoveSheet, ResumeSheet } from "./SubscriptionSheets.tsx";
import { priceText } from "./text.ts";
import { chargeId, NoBill, WaitingRow } from "./ToCheck.tsx";
import { Quick } from "./Quick.tsx";
import type { Charge, Subscription } from "../types.ts";

const SHOWN = 12;

function leadText(sub: Subscription, today: string): string {
  const next = sub.next_charge ? `, next charge ${nearDate(sub.next_charge.date, today)}` : "";
  switch (sub.status) {
    case "ended": return `Ended ${fullDate(sub.ends_on ?? "")}`;
    case "ending": return `Per month until it ends on ${nearDate(sub.ends_on ?? "", today)}${next}`;
    case "paused": return `Paused${next}`;
    case "trial": return `Per month after the free trial${next}`;
    default: return sub.ends_on ? `Per month, with a pause from ${nearDate(sub.ends_on, today)}${next}` : `Per month${next}`;
  }
}

export function Detail({ sub }: { sub: Subscription }): React.JSX.Element {
  const { snapshot, open, editable } = useApp();
  const today = snapshot.today;
  const running = sub.status === "active" || sub.status === "trial";
  return (
    <>
      <Lead sub={sub} />
      <Fields sub={sub} />
      <Charges sub={sub} />
      <div className="acts">
        <button type="button" className="btn" disabled={!editable || sub.status === "ended"} onClick={() => open(<ChangePriceSheet sub={sub} />)}>Change price</button>
        <button type="button" className="btn plain" disabled={!editable} onClick={() => open(<ChargeRecordSheet sub={sub} />)}>Record charge</button>
        {(running || sub.status === "paused") && (
          <button type="button" className="btn plain" disabled={!editable} onClick={() => open(<EndSheet sub={sub} />)}>Mark as cancelled</button>
        )}
        {(!running || sub.ends_on) && (
          <button type="button" className="btn plain" disabled={!editable} onClick={() => open(<ResumeSheet sub={sub} />)}>Resume</button>
        )}
        {(sub.status === "ending" || sub.status === "ended") && (
          <button type="button" className="btn plain" disabled={!editable} onClick={() => open(<EndSheet sub={sub} />)}>Change end date</button>
        )}
        <button type="button" className="btn plain" onClick={() => navigate({ page: "history", subscriptionId: sub.id })}>History</button>
        <button type="button" className="btn danger" disabled={!editable} onClick={() => open(<RemoveSheet sub={sub} />)}>Remove</button>
      </div>
      {sub.removed.length > 0 && (
        <details className="fold">
          <summary>Removed charges</summary>
          <ul className="card rows">
            {sub.removed.map(record => (
              <li key={record.id} className="row">
                <span className="n">{longDate(record.date, today)}<small>{record.source === "statement" ? "card statement" : "receipt"}{record.note && `, ${record.note}`}</small></span>
                <span className="a">{formatMoney(record.amount)}</span>
                <Quick type="decide_charge" input={{ charge_id: record.id, answer: "add" }} seen={[chargesOf(sub.id)]} label="Count it" done={`${sub.name}: counts again`} />
              </li>
            ))}
          </ul>
        </details>
      )}
    </>
  );
}

function Lead({ sub }: { sub: Subscription }): React.JSX.Element {
  const { snapshot, open } = useApp();
  const today = snapshot.today;
  const per = perText(sub);
  return (
    <div className="card big" data-testid="lead">
      <div className="lead">
        <span className="k">{leadText(sub, today)}</span>
        <b>{sub.status === "ended" ? priceText(sub.price) : sub.estimated_monthly ? lira(sub.estimated_monthly.minor) : "unknown"}</b>
        {sub.status !== "ended" && per !== "per month" && <span className="s">{per}</span>}
        {sub.unknown === "no_amount" && <p className="s">There is no bill and no expected amount yet.</p>}
        {sub.unknown === "no_rate" && <p className="s">The exchange rate isn't known yet.</p>}
        {sub.cancel_by && (
          <p className="s">Cancel by {nearDate(sub.cancel_by, today)} to avoid the charge on {nearDate(sub.cancel_avoids ?? "", today)}</p>
        )}
      </div>
      {sub.prices.map(price => (
        <button key={price.id} type="button" className={price.applies ? "line" : "line off"} onClick={() => open(<EditPriceSheet sub={sub} price={price} />)}>
          <span className="k">{price.first_charge_on > today ? "From" : "Since"} {fullDate(price.first_charge_on)}{!price.applies && ", never applied"}</span>
          <b>{priceText(price)}</b>
        </button>
      ))}
    </div>
  );
}

function Fields({ sub }: { sub: Subscription }): React.JSX.Element {
  const method = sub.paid_with;
  const seats = sub.seats === null ? "" : sub.members.length > 0 ? `${sub.members.length} of ${sub.seats} used` : String(sub.seats);
  const notice = sub.notice_days === null ? "none" : sub.notice_days === 1 ? "1 day" : `${sub.notice_days} days`;
  const rows: [string, React.ReactNode][] = [
    ["Tags", sub.tags.join(", ") || "none"],
    ["Used by", sub.members.join(", ") || "not set"],
    ...(seats ? [["Seats", seats] as [string, string]] : []),
    ["Paid with", method ? `${method.label}${method.expires ? `, expires ${expiryText(method.expires)}` : ""}` : "not set"],
    ["Account", sub.account || "not set"],
    ["Cancellation notice", notice],
    ...(sub.statement_names.length > 0 ? [["On statements", sub.statement_names.join(", ")] as [string, string]] : []),
  ];
  return (
    <dl className="card f">
      {rows.map(([name, value]) => <div key={name}><dt>{name}</dt><dd>{value}</dd></div>)}
      {sub.notes && <div><dt>Notes</dt><dd className="notes"><Notes text={sub.notes} /></dd></div>}
    </dl>
  );
}

function chargeText(charge: Charge): string {
  if (charge.state === "assumed") return charge.amount.minor === 0 ? "free trial starts" : "assumed";
  const parts: string[] = [];
  if (charge.kind !== "regular") parts.push(charge.kind);
  parts.push(charge.statement ? "on the card statement" : "receipt");
  if (charge.cost && charge.amount.currency !== "TRY") parts.push(formatMoney(charge.amount));
  if (!charge.cost) parts.push("not converted yet");
  return parts.join(", ");
}

function Charges({ sub }: { sub: Subscription }): React.JSX.Element | null {
  const { snapshot, open, editable } = useApp();
  const [all, setAll] = useState(false);
  const today = snapshot.today;
  const missing = [...sub.missing].reverse();
  const waiting = sub.charges.filter(charge => charge.state === "waiting");
  const counted = sub.charges.filter(charge => charge.state !== "waiting");
  if (counted.length + waiting.length + missing.length === 0) return null;
  const shown = all ? counted : counted.slice(0, SHOWN);
  return (
    <section className="sec" aria-label="Charges">
      <h2>Charges</h2>
      <ul className="card rows" data-testid="charges">
        {waiting.map(charge => <li key={chargeId(charge)}><WaitingRow sub={sub} charge={charge} /></li>)}
        {missing.map(({ billing_date: date, about }) => (
          <li key={date} className="row wrap">
            <span className="n">{longDate(date, today)}<small>no amount recorded{about ? `, about ${formatMoney(about)}` : ""}</small></span>
            <span className="acts">
              <button type="button" className="btn plain small" disabled={!editable} onClick={() => open(<ChargeRecordSheet sub={sub} date={date} />)}>Record</button>
              <NoBill sub={sub} date={date} />
            </span>
          </li>
        ))}
        {shown.map(charge => (
          <li key={chargeId(charge) || charge.date}>
            <button type="button" className="row" onClick={() => open(charge.state === "assumed"
              ? <ChargeRecordSheet sub={sub} date={charge.date} />
              : <ChargeSheet sub={sub} charge={charge} />)}>
              <span className="n">{longDate(charge.date, today)}<small>{chargeText(charge)}</small></span>
              <span className="a">{charge.cost ? lira(charge.cost.minor) : formatMoney(charge.amount)}</span>
            </button>
          </li>
        ))}
        {!all && counted.length > SHOWN && (
          <li><button type="button" className="row" onClick={() => setAll(true)}><span className="n muted">Show all {counted.length} charges</span></button></li>
        )}
      </ul>
    </section>
  );
}
