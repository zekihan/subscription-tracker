import { useEffect, useRef, useState } from "react";
import type React from "react";
import { lira, wholeLira } from "../data/amounts.ts";
import { axisTicks, isDue } from "../data/costs.ts";
import type { MonthTotal } from "../data/costs.ts";
import { MONTHS, monthName } from "../data/dates.ts";

const HEIGHT = 190;
const LEFT = 40;
const RIGHT = 2;
const TOP = 16;
const BASE = 160;

/** A bar with rounded corners at its end, which is above or below its start. */
function bar(x: number, width: number, from: number, to: number): string {
  const radius = Math.sign(from - to) * Math.min(4, width / 2, Math.abs(from - to));
  const round = Math.abs(radius);
  return `M${x},${from}V${to + radius}Q${x},${to} ${x + round},${to}H${x + width - round}Q${x + width},${to} ${x + width},${to + radius}V${from}Z`;
}

export function describeMonth(total: MonthTotal, today: string): string {
  const month = today.slice(0, 7);
  if (total.month < month) return "actual";
  if (total.month > month) return "scheduled";
  return isDue(total) ? "so far and to come" : "actual";
}

/** One bar per month, with a line at the estimated monthly cost. */
export function Chart({ months, estimate, picked, onPick, today }: {
  months: MonthTotal[];
  estimate: number;
  picked: string;
  onPick: (month: string) => void;
  today: string;
}): React.JSX.Element {
  const ref = useRef<SVGSVGElement>(null);
  const [width, setWidth] = useState(300);

  useEffect(() => {
    const parent = ref.current?.parentElement;
    if (!parent) return;
    const measure = () => setWidth(ref.current?.clientWidth || 300);
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(parent);
    return () => observer.disconnect();
  }, []);

  const sums = months.map(total => Math.max(0, total.actual) + total.scheduled);
  const ticks = axisTicks(Math.max(estimate, ...sums), Math.min(...months.map(total => total.actual)));
  const [min, max] = [ticks[0], ticks[ticks.length - 1]];
  const y = (value: number) => BASE - ((value - min) / (max - min)) * (BASE - TOP);
  const step = (width - LEFT - RIGHT) / months.length;
  const barWidth = Math.max(2, Math.min(step - 2, 24));
  const top = sums.indexOf(Math.max(...sums));
  const labelled = sums[top] > Math.max(estimate * 1.5, 1);
  const onLeft = top > months.length / 2 + 3;

  return (
    <svg
      ref={ref} className="plot" viewBox={`0 0 ${width} ${HEIGHT}`} role="group"
      aria-label={`Cost per month in TRY, ${monthName(months[0].month)} to ${monthName(months[months.length - 1].month)}`}
    >
      {ticks.map(tick => (
        <g key={tick}>
          <line x1={LEFT} x2={width - RIGHT} y1={y(tick)} y2={y(tick)} stroke="var(--line)" />
          <text x={LEFT - 6} y={y(tick) + 4} textAnchor="end">{wholeLira(tick).replace("₺", "")}</text>
        </g>
      ))}
      {months.map((total, index) => {
        const x = LEFT + index * step;
        const inner = x + (step - barWidth) / 2;
        const actual = Math.max(0, total.actual);
        const pick = () => onPick(total.month);
        return (
          <g key={total.month} className="col">
            <rect className={total.month === picked ? "pick on" : "pick"} x={x} y={TOP - 12} width={step} height={BASE - TOP + 12} rx={4} />
            {total.scheduled > 0 && <path className="b" fill="var(--bar-next)" d={bar(inner, barWidth, y(actual), y(actual + total.scheduled))} />}
            {actual > 0 && <path className="b" fill="var(--bar-actual)" d={bar(inner, barWidth, y(0), y(actual))} />}
            {total.actual < 0 && <path className="b" fill="var(--bar-actual)" d={bar(inner, barWidth, y(0), y(total.actual))} />}
            <rect
              className="hit" x={x} y={0} width={step} height={BASE} tabIndex={0} role="button" aria-pressed={total.month === picked}
              aria-label={`${monthName(total.month)}, ${describeMonth(total, today)} ${lira(total.actual + total.scheduled)}`}
              onClick={pick}
              onKeyDown={event => {
                if (event.key !== "Enter" && event.key !== " ") return;
                event.preventDefault();
                pick();
              }}
            >
              <title>{`${lira(total.actual + total.scheduled)}  ${monthName(total.month)}`}</title>
            </rect>
          </g>
        );
      })}
      {months.map(({ month }, index) => {
        const number = Number(month.slice(5));
        if ((number - 1) % 3 !== 0 || index > months.length - 2) return null;
        return (
          <g key={month}>
            <text x={LEFT + index * step} y={BASE + 15}>{MONTHS[number - 1].slice(0, 3)}</text>
            {(number === 1 || index < 3) && <text x={LEFT + index * step} y={BASE + 28}>{month.slice(0, 4)}</text>}
          </g>
        );
      })}
      {estimate > 0 && (
        <line x1={LEFT} x2={width - RIGHT} y1={y(estimate)} y2={y(estimate)} stroke="var(--ink-2)" strokeWidth={1.5} strokeDasharray="6 4" pointerEvents="none" />
      )}
      {labelled && (
        <text className="lab" pointerEvents="none" y={y(sums[top]) + 9} textAnchor={onLeft ? "end" : "start"} x={onLeft ? LEFT + top * step - 3 : LEFT + (top + 1) * step + 3}>
          {wholeLira(sums[top])} in {MONTHS[Number(months[top].month.slice(5)) - 1]}
        </text>
      )}
    </svg>
  );
}
