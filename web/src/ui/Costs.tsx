import { useState } from "react";
import type React from "react";
import { formatMoney, lira, wholeLira } from "../data/amounts.ts";
import { allMembers, estimate, firstMonth, isDue, matching, monthTotals } from "../data/costs.ts";
import type { MonthLine, MonthTotal } from "../data/costs.ts";
import { addMonths, monthName, monthOf } from "../data/dates.ts";
import { Chart, describeMonth } from "./Chart.tsx";
import { RatesNote, TagChips } from "./Home.tsx";
import { navigate } from "./route.ts";
import { useApp } from "./shared.tsx";
import { formatUnconverted, joined } from "./text.ts";

const BEFORE = 11;
const SHOWN = 24;

export function Costs({ tag, setTag }: { tag: string; setTag: (tag: string) => void }): React.JSX.Element {
  const { snapshot } = useApp();
  const month = monthOf(snapshot.today);
  const [member, setMember] = useState("");
  const [paidWith, setPaidWith] = useState("");
  const [years, setYears] = useState(0);
  const [choice, setChoice] = useState(month);
  const members = allMembers(snapshot);
  const methods = snapshot.payment_methods;

  const subs = matching(snapshot, { tag, member, paidWith });
  const first = addMonths(month, -BEFORE - 12 * years);
  const months = monthTotals(subs, first, SHOWN);
  const { minor, unknown } = estimate(subs);
  const picked = months.find(total => total.month === choice) ?? months[BEFORE];
  const earlier = firstMonth(snapshot) < first;

  function turn(by: number): void {
    setYears(years + by);
    setChoice(addMonths(picked.month, -12 * by));
  }

  return (
    <>
      <TagChips tag={tag} onChange={setTag} />
      {(members.length > 0 || methods.length > 0) && (
        <div className="chips">
          {members.length > 0 && (
            <select aria-label="Used by" className={member ? "on" : ""} value={member} onChange={event => setMember(event.target.value)}>
              <option value="">Used by anyone</option>
              {members.map(name => <option key={name} value={name}>Used by {name}</option>)}
            </select>
          )}
          {methods.length > 0 && (
            <select aria-label="Paid with" className={paidWith ? "on" : ""} value={paidWith} onChange={event => setPaidWith(event.target.value)}>
              <option value="">Paid with anything</option>
              {methods.map(method => <option key={method.id} value={method.id}>{method.label}</option>)}
            </select>
          )}
        </div>
      )}
      <div className="card chart">
        <div className="chart-head">
          <div className="legend">
            <span><i style={{ background: "var(--bar-actual)" }} />Actual</span>
            <span><i style={{ background: "var(--bar-next)" }} />Scheduled</span>
            <span><i className="dash" />Estimated per month, {wholeLira(minor)}</span>
          </div>
          <div className="arrows">
            <button type="button" aria-label="A year earlier" disabled={!earlier} onClick={() => turn(1)}>‹</button>
            <button type="button" aria-label="A year later" disabled={years === 0} onClick={() => turn(-1)}>›</button>
          </div>
        </div>
        <Chart months={months} estimate={minor} picked={picked.month} onPick={setChoice} today={snapshot.today} />
      </div>
      <Month total={picked} />
      {unknown.length > 0 && <p className="hint">The estimate leaves out {joined(unknown.map(({ name }) => name))}, because an amount or rate isn't known.</p>}
      <RatesNote />
      <details className="fold">
        <summary>All months as a table</summary>
        <table>
          <tbody>
            {months.map(total => (
              <tr key={total.month}>
                <td>{monthName(total.month)}{total.month > month ? ", scheduled" : ""}</td>
                <td>{lira(total.actual + total.scheduled)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </details>
    </>
  );
}

function Month({ total }: { total: MonthTotal }): React.JSX.Element {
  const { snapshot } = useApp();
  const left = formatUnconverted(total.notConverted, snapshot.currencies);
  const dueLeft = formatUnconverted(total.dueNotConverted, snapshot.currencies);
  const both = total.month === monthOf(snapshot.today) && isDue(total);
  const empty = total.actualLines.length + total.scheduledLines.length + total.missing.length + total.dueUnknown.length === 0;
  return (
    <section className="sec" aria-label="Month">
      <h2>{monthName(total.month)}, {both ? "so far" : describeMonth(total, snapshot.today)}</h2>
      <ul className="card rows" data-testid="month">
        {empty && !left && !dueLeft && <li className="row muted">Nothing charged</li>}
        <Lines lines={total.actualLines} />
        {both && <li className="row total"><span className="n">So far</span><span className="a">{lira(total.actual)}</span></li>}
        <Lines lines={total.scheduledLines} />
        {total.dueUnknown.map(({ id, name }) => (
          <li key={id}>
            <button type="button" className="row" onClick={() => navigate({ page: "subscription", id })}>
              <span className="n muted">{name}{both ? ", still due" : ""}</span><span className="a muted">unknown</span>
            </button>
          </li>
        ))}
        {dueLeft && <li className="row"><span className="n muted">{both ? "Still due, not converted yet" : "Not converted yet"}</span><span className="a muted">{dueLeft}</span></li>}
        {total.missing.map((missing, index) => (
          <li key={`${missing.id}-${index}`}>
            <button type="button" className="row" onClick={() => navigate({ page: "subscription", id: missing.id })}>
              <span className="n muted">{missing.name} not recorded</span>
              <span className="a muted">{missing.about ? `about ${formatMoney(missing.about)}` : "unknown"}</span>
            </button>
          </li>
        ))}
        {left && <li className="row"><span className="n muted">Not converted yet</span><span className="a muted">{left}</span></li>}
        <li className="row total"><span className="n">{both ? "Total with what is to come" : "Total"}</span><span className="a">{lira(total.actual + total.scheduled)}</span></li>
      </ul>
    </section>
  );
}

function Lines({ lines }: { lines: MonthLine[] }): React.JSX.Element {
  return (
    <>
      {lines.map(line => (
        <li key={`${line.id}-${line.estimated}`}>
          <button type="button" className="row" onClick={() => navigate({ page: "subscription", id: line.id })}>
            <span className="n">{line.name}{line.estimated ? ", about" : line.every ? `, ${line.every}` : ""}{line.count > 1 && <small>{line.count} charges</small>}</span>
            <span className="a">{lira(line.minor)}</span>
          </button>
        </li>
      ))}
    </>
  );
}
