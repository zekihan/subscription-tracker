import { useState } from "react";
import type React from "react";
import { formatMoney, lira } from "../data/amounts.ts";
import { allTags, estimate, isDue, matching, monthTotals } from "../data/costs.ts";
import { distance, fullDate, MONTHS, monthOf, nearDate, shortDate } from "../data/dates.ts";
import { formatUnconverted, joined } from "./text.ts";
import { ToCheckList } from "./ToCheck.tsx";
import { navigate } from "./route.ts";
import { useApp } from "./shared.tsx";
import type { Snapshot, Subscription, Upcoming } from "../types.ts";

export function TagChips({ tag, onChange }: { tag: string; onChange: (tag: string) => void }): React.JSX.Element | null {
  const tags = allTags(useApp().snapshot);
  if (tags.length === 0) return null;
  return (
    <div className="chips" role="group" aria-label="Tags">
      {["", ...tags].map(name => (
        <button key={name} type="button" aria-pressed={tag === name} onClick={() => onChange(name)}>{name || "All"}</button>
      ))}
    </div>
  );
}

export function Home({ tag, setTag }: { tag: string; setTag: (tag: string) => void }): React.JSX.Element {
  const { snapshot } = useApp();
  const subs = matching(snapshot, { tag });
  const ids = new Set(subs.map(sub => sub.id));
  return (
    <>
      <TagChips tag={tag} onChange={setTag} />
      <Tiles snapshot={snapshot} subs={subs} />
      <ToCheckList />
      <ComingUp lines={snapshot.upcoming.filter(line => ids.has(line.subscription_id))} today={snapshot.today} />
      <SubscriptionList subs={subs} />
    </>
  );
}

function Tiles({ snapshot, subs }: { snapshot: Snapshot; subs: Subscription[] }): React.JSX.Element {
  const month = monthOf(snapshot.today);
  const [total] = monthTotals(subs, month, 1);
  const { minor, unknown } = estimate(subs);
  const left = formatUnconverted(total.notConverted, snapshot.currencies);
  const dueLeft = formatUnconverted(total.dueNotConverted, snapshot.currencies);
  const missing = [...new Set(total.missing.map(({ name }) => name))];
  return (
    <div className="tiles">
      <div className="card tile" data-testid="so-far">
        <p className="k">{MONTHS[Number(month.slice(5)) - 1]} so far</p>
        <p className="v">{lira(total.actual)}</p>
        {!isDue(total) && <p className="s">nothing more due</p>}
        {total.scheduled > 0 && <p className="s">{lira(total.scheduled)} still to come</p>}
        {total.dueUnknown.length > 0 && <p className="s">{joined(total.dueUnknown.map(({ name }) => name))} still due, amount unknown</p>}
        {dueLeft && <p className="s">{dueLeft} still due, not converted yet</p>}
        {left && <p className="s">and {left}, not converted yet</p>}
        {missing.length > 0 && <p className="s">{joined(missing)} not recorded</p>}
      </div>
      <div className="card tile" data-testid="estimate">
        <p className="k">Estimated per month</p>
        <p className="v">{lira(minor)}</p>
        <p className="s">{lira(minor * 12)} a year</p>
        {unknown.length > 0 && <p className="s">without {joined(unknown.map(({ name }) => name))}</p>}
        <RatesNote />
      </div>
    </div>
  );
}

/** Says how old the exchange rates are when they aren't fresh. */
export function RatesNote(): React.JSX.Element | null {
  const { snapshot } = useApp();
  if (!snapshot.rates_from || !isStale(snapshot.rates_from, snapshot.today)) return null;
  return <p className="s">at the rates of {fullDate(snapshot.rates_from)}</p>;
}

function isStale(from: string, today: string): boolean {
  return from < today && distance(today, from) !== "tomorrow";
}

function isRoutine(line: Upcoming): boolean {
  return line.kind === "charge" && !line.less_often_than_monthly;
}

function ComingUp({ lines, today }: { lines: Upcoming[]; today: string }): React.JSX.Element | null {
  const [open, setOpen] = useState(false);
  if (lines.length === 0) return null;
  const routine = lines.filter(isRoutine);
  const others = lines.filter(line => !isRoutine(line));
  const sum = routine.reduce((total, line) => total + (line.cost?.minor ?? 0), 0);
  const unknown = joined(routine.filter(line => !line.cost).map(({ name }) => name));
  const kind = routine.every(line => line.every === "monthly") ? "monthly charge" : "charge";
  const label = `${routine.length} ${kind}${routine.length === 1 ? "" : "s"} in the next 30 days`;
  return (
    <section className="sec" aria-label="Coming up">
      <h2>Coming up</h2>
      <ul className="card rows">
        {others.map(line => <ComingRow key={`${line.subscription_id}-${line.kind}-${line.date}`} line={line} today={today} />)}
        {routine.length > 0 && (
          <li>
            <button type="button" className="row" aria-expanded={open} onClick={() => setOpen(!open)}>
              <span className="n muted">{label}{unknown && <small>without {unknown}</small>}</span>
              <span className="a muted">{lira(sum)}</span>
            </button>
          </li>
        )}
        {open && routine.map(line => <ComingRow key={`${line.subscription_id}-${line.date}`} line={line} today={today} />)}
      </ul>
    </section>
  );
}

function comingText(line: Upcoming, today: string): string {
  const parts: string[] = [];
  if (line.kind === "ends") return "last day before it ends";
  if (line.kind === "trial_ends") parts.push("the trial ends");
  if (line.kind === "new_price") parts.push("new price");
  if (line.kind === "resumes") parts.push("starts again");
  parts.push(line.every);
  if (line.cancel_by) {
    parts.push(`cancel by ${shortDate(line.cancel_by)}`);
    if (line.cancel_avoids && line.cancel_avoids !== line.date) parts[parts.length - 1] += ` to avoid ${shortDate(line.cancel_avoids)}`;
  } else if (line.less_often_than_monthly) {
    parts.push(distance(line.date, today));
  }
  return parts.join(", ");
}

function ComingRow({ line, today }: { line: Upcoming; today: string }): React.JSX.Element {
  const foreign = line.amount && line.amount.currency !== "TRY";
  return (
    <li>
      <button type="button" className="row" onClick={() => navigate({ page: "subscription", id: line.subscription_id })}>
        <span className="day"><b>{Number(line.date.slice(8))}</b>{shortDate(line.date).split(" ")[1]}</span>
        <span className="n">{line.name}<small>{line.kind === "ends" ? "ends, no more charges" : comingText(line, today)}</small></span>
        {line.kind !== "ends" && (
          <span className="a">
            {line.estimated && line.cost ? "about " : ""}
            {line.cost ? lira(line.cost.minor) : line.amount ? formatMoney(line.amount) : "varies"}
            {foreign && line.cost && <small>{formatMoney(line.amount!)}</small>}
          </span>
        )}
      </button>
    </li>
  );
}

export function SubscriptionList({ subs }: { subs: Subscription[] }): React.JSX.Element {
  const { snapshot } = useApp();
  const [wantsEnded, setWantsEnded] = useState(false);
  const ended = subs.filter(sub => sub.status === "ended");
  const current = subs.filter(sub => sub.status !== "ended");
  const showEnded = wantsEnded && ended.length > 0;
  const shown = showEnded ? ended : current;
  return (
    <section className="sec" aria-label="Subscriptions">
      {ended.length > 0 && (
        <div className="chips" role="group" aria-label="Status">
          <button type="button" aria-pressed={!showEnded} onClick={() => setWantsEnded(false)}>Current</button>
          <button type="button" aria-pressed={showEnded} onClick={() => setWantsEnded(true)}>Ended</button>
        </div>
      )}
      {shown.length === 0 ? (
        <p className="card empty">
          {snapshot.subscriptions.length === 0 ? "Nothing here yet. Add what you pay for on repeat, or tell Claude or ChatGPT." : "No current subscriptions here."}
        </p>
      ) : (
        <ul className="card rows" data-testid="subscriptions">
          {shown.map(sub => <SubscriptionRow key={sub.id} sub={sub} today={snapshot.today} />)}
        </ul>
      )}
    </section>
  );
}

function rowText(sub: Subscription, today: string): string {
  const parts = [...sub.tags];
  if (sub.members.length > 1) parts.push(`${sub.members.length} people`);
  switch (sub.status) {
    case "ended":
      if (sub.ends_on) parts.push(`ended ${fullDate(sub.ends_on)}`);
      break;
    case "ending":
      parts.push(`ends ${nearDate(sub.ends_on ?? "", today)}`);
      break;
    case "trial":
      parts.push("free trial");
      break;
    case "paused":
      parts.push("paused");
      break;
    default:
  }
  if (sub.next_charge) parts.push(`next ${shortDate(sub.next_charge.date)}`);
  return parts.join(", ");
}

/** "per month", "$96,00 per 2 years" */
export function perText(sub: Subscription): string {
  const { price } = sub;
  const monthly = price.interval_unit === "month" && price.interval_count === 1;
  if (monthly && price.currency === "TRY") return price.kind === "variable" ? "average per month" : "per month";
  if (monthly && price.kind === "variable") return "average per month";
  const amount = sub.expected ? formatMoney(sub.expected) : "varies";
  const unit = price.interval_count === 1 ? price.interval_unit : `${price.interval_count} ${price.interval_unit}s`;
  return `${price.kind === "variable" && sub.expected ? "about " : ""}${amount} per ${unit}`;
}

function SubscriptionRow({ sub, today }: { sub: Subscription; today: string }): React.JSX.Element {
  const waiting = sub.charges.some(charge => charge.state === "waiting");
  const text = rowText(sub, today);
  return (
    <li>
      <button type="button" className="row" onClick={() => navigate({ page: "subscription", id: sub.id })}>
        <span className="n">
          {sub.name}{waiting && <> <span className="badge">to check</span></>}
          {text && <small>{text}</small>}
        </span>
        {sub.status !== "ended" && (
          <span className="a">
            {sub.estimated_monthly ? lira(sub.estimated_monthly.minor) : "unknown"}
            <small>{sub.status === "paused" ? "while paused" : perText(sub)}</small>
          </span>
        )}
      </button>
    </li>
  );
}
