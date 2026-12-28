import type React from "react";
import { formatMoney } from "../data/amounts.ts";
import { MONTHS, longDate } from "../data/dates.ts";
import { chargesOf, pricesOf } from "../data/index.ts";
import { ChangePriceSheet } from "./PriceSheets.tsx";
import { ChargeRecordSheet, OtherSheet } from "./ChargeSheets.tsx";
import { MoveSheet } from "./MethodSheets.tsx";
import { Quick } from "./Quick.tsx";
import { joined } from "./text.ts";
import { navigate } from "./route.ts";
import { useApp } from "./shared.tsx";
import type { Answer, Charge, Subscription, ToCheck } from "../types.ts";

const ANSWERS: Record<Answer, string> = { pair: "Same charge", add: "Another charge", replace: "Replace", dismiss: "Dismiss" };

export function ToCheckList(): React.JSX.Element | null {
  const { snapshot } = useApp();
  if (snapshot.to_check.length === 0) return null;
  return (
    <section className="sec" aria-label="To check" data-testid="to-check">
      <h2>To check</h2>
      <ul className="card rows">
        {snapshot.to_check.map(line => (
          <li key={`${line.type}-${line.subscription_id ?? line.payment_method?.id}-${line.charge ? chargeId(line.charge) : ""}`}>
            <CheckRow line={line} sub={snapshot.subscriptions.find(sub => sub.id === line.subscription_id)} />
          </li>
        ))}
      </ul>
    </section>
  );
}

export function chargeId(charge: Charge): string {
  return (charge.receipt ?? charge.statement)?.id ?? "";
}

function CheckRow({ line, sub }: { line: ToCheck; sub?: Subscription }): React.JSX.Element | null {
  const { snapshot, open, editable } = useApp();
  const today = snapshot.today;
  if (line.type === "card_expires" && line.payment_method) {
    const method = line.payment_method;
    const month = MONTHS[Number(method.expires?.slice(5)) - 1];
    const past = (method.expires ?? "") < today.slice(0, 7);
    return (
      <div className="row">
        <span className="n">
          {method.label} {past ? "expired" : "expires"} in {month}
          <small>pays for {joined(line.subscriptions.map(({ name }) => name))}</small>
        </span>
        <button type="button" className="btn plain small" disabled={!editable} onClick={() => open(<MoveSheet from={method} />)}>Move</button>
      </div>
    );
  }
  if (!sub) return null;
  if (line.type === "waiting" && line.charge) return <WaitingRow sub={sub} charge={line.charge} name={sub.name} />;
  if (line.type === "missing") {
    const [first] = line.missing;
    const dates = line.missing.map(missing => longDate(missing.billing_date, today));
    return (
      <div className="row wrap">
        <span className="n">
          <button type="button" className="link" onClick={() => navigate({ page: "subscription", id: sub.id })}>{sub.name}</button>: no amount yet
          <small>for {joined(dates)}</small>
        </span>
        <span className="acts">
          <button type="button" className="btn plain small" disabled={!editable}
            onClick={() => open(<ChargeRecordSheet sub={sub} date={first.billing_date} />)}>Record</button>
          <NoBill sub={sub} date={first.billing_date} />
        </span>
      </div>
    );
  }
  if (line.type === "differs" && line.charge && line.price) {
    const { charge, price } = line;
    return (
      <div className="row wrap">
        <span className="n">
          <button type="button" className="link" onClick={() => navigate({ page: "subscription", id: sub.id })}>{sub.name}</button>
          {` was ${formatMoney(charge.amount)} on ${longDate(charge.date, today)}`}
          <small>its price is {price.amount ? formatMoney(price.amount) : ""}</small>
        </span>
        <span className="acts">
          <button type="button" className="btn plain small" disabled={!editable}
            onClick={() => open(<ChangePriceSheet sub={sub} charged={charge} />)}>Change price</button>
          <Quick type="update_charge" input={{ charge_id: chargeId(charge), keep_price: true }} seen={[chargeId(charge), pricesOf(sub.id)]}
            label="Keep price" done={`${sub.name}: price kept`} />
        </span>
      </div>
    );
  }
  return null;
}

/** Records 0 for a billing date that had no bill. */
export function NoBill({ sub, date }: { sub: Subscription; date: string }): React.JSX.Element {
  return (
    <Quick
      type="record_charges" label="No bill" done={`${sub.name}: no bill`}
      input={{ id: sub.id, charges: [{ date, billing_date: date, amount: "0", currency: sub.price.currency }] }}
      seen={[pricesOf(sub.id), chargesOf(sub.id)]}
      next={({ results }) => results?.[0]?.result === "removed before"
        ? { type: "decide_charge", input: { charge_id: results[0].charge_ids[0], answer: "add" } } : undefined}
    />
  );
}

export function WaitingRow({ sub, charge, name }: { sub: Subscription; charge: Charge; name?: string }): React.JSX.Element {
  const { snapshot, open, editable } = useApp();
  const waiting = charge.waiting;
  const kind = charge.kind === "refund" ? "refund of " : charge.kind === "extra" ? "extra " : "";
  const id = chargeId(charge);
  return (
    <div className="row wrap" data-testid="waiting">
      <span className="n">
        {name && <><button type="button" className="link" onClick={() => navigate({ page: "subscription", id: sub.id })}>{name}</button>: </>}
        {kind}{formatMoney(charge.amount)} on {longDate(charge.date, snapshot.today)}
        <small>{waiting?.text}</small>
      </span>
      <span className="acts">
        {waiting?.answers.map(answer => {
          const others = waiting.others.filter(other => answer !== "pair" || other.can_pair);
          const needsOther = answer === "pair" || answer === "replace";
          if (needsOther && others.length > 1) {
            return (
              <button key={answer} type="button" className="btn plain small" disabled={!editable}
                onClick={() => open(<OtherSheet sub={sub} chargeId={id} answer={answer} title={ANSWERS[answer]} others={others} />)}>{ANSWERS[answer]}</button>
            );
          }
          return (
            <Quick key={answer} type="decide_charge" seen={[chargesOf(sub.id)]} label={ANSWERS[answer]} done={`${sub.name}: answered`}
              input={{ charge_id: id, answer, ...(needsOther ? { other_id: others[0].id } : {}) }} />
          );
        })}
      </span>
    </div>
  );
}
