// Adds up what the server calculated. No rule of docs/DESIGN.md is worked out here.
import type { Money, Named, Snapshot, Subscription } from "../types.ts";
import { addMonths, monthOf } from "./dates.ts";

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
}

function add(lines: MonthLine[], sub: Subscription, minor: number, estimated: boolean, every: string): void {
  const line = lines.find(other => other.id === sub.id);
  if (line) {
    line.minor += minor;
    line.count += 1;
    line.estimated ||= estimated;
  } else {
    lines.push({ id: sub.id, name: sub.name, every, minor, count: 1, estimated });
  }
}

/** What months cost and will cost, from the first one on. */
export function monthTotals(subs: Subscription[], first: string, count: number): MonthTotal[] {
  const totals = Array.from({ length: count }, (_, index): MonthTotal => ({
    month: addMonths(first, index), actual: 0, scheduled: 0, actualLines: [], scheduledLines: [], missing: [], notConverted: {},
  }));
  const byMonth = new Map(totals.map(total => [total.month, total]));
  const unconverted = (total: MonthTotal, amount: Money | null, sign: number) => {
    if (amount) total.notConverted[amount.currency] = (total.notConverted[amount.currency] ?? 0) + sign * amount.minor;
  };

  for (const sub of subs) {
    const every = sub.price.interval_unit === "month" && sub.price.interval_count === 1 ? "" : sub.price.every;
    for (const charge of sub.charges) {
      const total = byMonth.get(monthOf(charge.date));
      if (!total || charge.state === "waiting" || (charge.state === "assumed" && charge.amount.minor === 0)) continue;
      if (charge.cost) {
        total.actual += charge.cost.minor;
        add(total.actualLines, sub, charge.cost.minor, false, every);
      } else {
        unconverted(total, charge.amount, charge.kind === "refund" ? -1 : 1);
      }
    }
    for (const coming of sub.scheduled) {
      const total = byMonth.get(monthOf(coming.date));
      if (!total) continue;
      if (coming.cost) {
        total.scheduled += coming.cost.minor;
        add(total.scheduledLines, sub, coming.cost.minor, coming.estimated, every);
      } else {
        unconverted(total, coming.amount, 1);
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

/** The first month with a charge, or this one. */
export function firstMonth(snapshot: Snapshot): string {
  return snapshot.subscriptions.flatMap(sub => sub.charges.map(charge => monthOf(charge.date)))
    .reduce((first, month) => (month < first ? month : first), monthOf(snapshot.today));
}

/** Round numbers for the axis, from 0 to at least the highest value. */
export function axisTicks(highest: number): number[] {
  if (highest <= 0) return [0, 10000];
  const rough = highest / 3;
  const power = 10 ** Math.floor(Math.log10(rough));
  const step = [1, 2, 2.5, 5, 10].map(factor => factor * power).find(value => value >= rough) ?? 10 * power;
  const ticks = [0];
  while (ticks[ticks.length - 1] < highest) ticks.push(ticks.length * step);
  return ticks;
}
