import type { Charge, Coming, Money, Price, Snapshot, Subscription } from "../src/types.ts";

export function emptySnapshot(generatedAt = "2026-12-28T09:00:00Z"): Snapshot {
  return {
    today: "2026-12-28", time_zone: "Europe/Istanbul", generated_at: generatedAt, rates_from: null,
    currencies: { TRY: 2, USD: 2, JPY: 0, KWD: 3 }, subscriptions: [], payment_methods: [], to_check: [], upcoming: [],
    history: { next_cursor: null, changes: [] }, revs: {},
  };
}

export function lira(minor: number): Money {
  return { text: "", minor, currency: "TRY" };
}

export function charge(date: string, cost: number | null, more: Partial<Charge> = {}): Charge {
  return {
    state: "assumed", kind: "regular", date, billing_date: date, amount: lira(cost ?? 0),
    cost: cost === null ? null : lira(cost), receipt: null, statement: null, repeats: [], waiting: null, ...more,
  };
}

export function coming(date: string, cost: number): Coming {
  return { date, amount: lira(cost), cost: lira(cost), estimated: false };
}

export function subscription(name: string, more: Partial<Subscription> = {}): Subscription {
  const price: Price = {
    id: `${name}-price`, first_charge_on: "2026-01-05", until: null, kind: "fixed", amount: lira(100), currency: "TRY",
    interval_unit: "month", interval_count: 1, every: "monthly", billing_day: 5, starts_period: true, applies: true,
  };
  return {
    id: name, name, status: "active", price, expected: lira(100), estimated_monthly: lira(100), unknown: null,
    next_charge: null, ends_on: null, cancel_by: null, cancel_avoids: null, statement_names: [], tags: [], members: [],
    seats: null, paid_with: null, account: "", notice_days: null, notes: "", end_dates: [], prices: [price], charges: [],
    missing: [], removed: [], scheduled: [], ...more,
  };
}
