// Adds up what the server calculated. No rule of docs/DESIGN.md is worked out here.
import type { Money, Named, Snapshot, Subscription } from "../types.ts";
import { addMonths, monthOf } from "./dates.ts";
import { priceOn } from "./prices.ts";

export interface Filter {
  tag?: string;
  member?: string;
  paidWith?: string;
}

export function matching(snapshot: Snapshot, filter: Filter): Subscription[] {
  return snapshot.subscriptions.filter(sub =>
    (!filter.tag || sub.tags.includes(filter.tag)) &&
    (!filter.member || sub.members.includes(filter.member)) &&
    (!filter.paidWith || sub.paid_with?.id === filter.paidWith));
}

function names(snapshot: Snapshot, of: (sub: Subscription) => string[]): string[] {
  return [...new Set(snapshot.subscriptions.flatMap(of))].sort((a, b) => a.localeCompare(b, "tr"));
}

export const allTags = (snapshot: Snapshot): string[] => names(snapshot, sub => sub.tags);
export const allMembers = (snapshot: Snapshot): string[] => names(snapshot, sub => sub.members);

export interface MonthLine extends Named {
  every: string;
  minor: number;
  count: number;
  estimated: boolean;
}

export interface MonthTotal {
  month: string;
  actual: number;
  scheduled: number;
  actualLines: MonthLine[];
  scheduledLines: MonthLine[];
  missing: { name: string; id: string; about: Money | null }[];
  notConverted: Record<string, number>;
  /** Still due, with an amount or a rate that isn't known. */
  dueUnknown: Named[];
  dueNotConverted: Record<string, number>;
}

/** Whether anything is still due in a month, also when its amount isn't known. */
export function isDue(total: MonthTotal): boolean {
  return total.scheduled > 0 || total.dueUnknown.length > 0 || Object.keys(total.dueNotConverted).length > 0;
}

function add(lines: MonthLine[], sub: Subscription, minor: number, estimated: boolean, every: string): void {
  const line = lines.find(other => other.id === sub.id);
  if (line) {
    line.minor += minor;
    line.count += 1;
    line.estimated ||= estimated;
    if (line.every !== every) line.every = "";
  } else {
    lines.push({ id: sub.id, name: sub.name, every, minor, count: 1, estimated });
  }
}

/** What months cost and will cost, from the first one on. */
export function monthTotals(subs: Subscription[], first: string, count: number): MonthTotal[] {
  const totals = Array.from({ length: count }, (_, index): MonthTotal => ({
    month: addMonths(first, index), actual: 0, scheduled: 0, actualLines: [], scheduledLines: [], missing: [], notConverted: {},
    dueUnknown: [], dueNotConverted: {},
  }));
  const byMonth = new Map(totals.map(total => [total.month, total]));
  const unconverted = (amounts: Record<string, number>, amount: Money, sign: number) => {
    amounts[amount.currency] = (amounts[amount.currency] ?? 0) + sign * amount.minor;
  };

  for (const sub of subs) {
    const everyOn = (day: string): string => {
      const { every } = priceOn(sub, day);
      return every === "monthly" ? "" : every;
    };
    for (const charge of sub.charges) {
      const total = byMonth.get(monthOf(charge.date));
      if (!total || charge.state === "waiting" || (charge.state === "assumed" && charge.amount.minor === 0)) continue;
      if (charge.cost) {
        total.actual += charge.cost.minor;
        add(total.actualLines, sub, charge.cost.minor, false, everyOn(charge.billing_date ?? charge.date));
      } else {
        unconverted(total.notConverted, charge.amount, charge.kind === "refund" ? -1 : 1);
      }
    }
    for (const coming of sub.scheduled) {
      const total = byMonth.get(monthOf(coming.date));
      if (!total) continue;
      if (coming.cost) {
        total.scheduled += coming.cost.minor;
        add(total.scheduledLines, sub, coming.cost.minor, coming.estimated, everyOn(coming.date));
      } else if (coming.amount) {
        unconverted(total.dueNotConverted, coming.amount, 1);
      } else if (!total.dueUnknown.some(({ id }) => id === sub.id)) {
        total.dueUnknown.push({ id: sub.id, name: sub.name });
      }
    }
    for (const missing of sub.missing) {
      byMonth.get(monthOf(missing.billing_date))?.missing.push({ id: sub.id, name: sub.name, about: missing.about });
    }
  }
  for (const total of totals) {
    for (const lines of [total.actualLines, total.scheduledLines]) lines.sort((a, b) => b.minor - a.minor);
  }
  return totals;
}

export interface Estimate {
  minor: number;
  unknown: Named[];
}

export function estimate(subs: Subscription[]): Estimate {
  return {
    minor: subs.reduce((sum, sub) => sum + (sub.estimated_monthly?.minor ?? 0), 0),
    unknown: subs.filter(sub => !sub.estimated_monthly).map(({ id, name }) => ({ id, name })),
  };
}

/** The first month with a charge or a missing bill, or this one. */
export function firstMonth(snapshot: Snapshot): string {
  let first = snapshot.today;
  for (const sub of snapshot.subscriptions) {
    for (const charge of sub.charges) if (charge.date < first) first = charge.date;
    for (const bill of sub.missing) if (bill.billing_date < first) first = bill.billing_date;
  }
  return monthOf(first);
}

/** Round numbers for the axis, from the lowest value or 0 to at least the highest one. */
export function axisTicks(highest: number, lowest = 0): number[] {
  if (highest <= 0 && lowest >= 0) return [0, 10000];
  const rough = (Math.max(0, highest) - Math.min(0, lowest)) / 3;
  const power = 10 ** Math.floor(Math.log10(rough));
  const step = [1, 2, 2.5, 5, 10].map(factor => factor * power).find(value => value >= rough) ?? 10 * power;
  const ticks = [0];
  while (ticks[ticks.length - 1] < highest) ticks.push(ticks.length * step);
  while (ticks[0] > lowest) ticks.unshift(ticks[0] - step);
  return ticks;
}
