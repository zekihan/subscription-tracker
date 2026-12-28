// Wire types. Must match docs/API.md and internal/tracker/types.go.

export interface Money {
  text: string;
  minor: number;
  currency: string;
}

export interface Named {
  id: string;
  name: string;
}

export interface PaymentMethod {
  id: string;
  name: string;
  last_digits: string | null;
  expires: string | null;
  label: string;
}

export interface PaymentMethodUse extends PaymentMethod {
  subscriptions: Named[];
}

export type PriceKind = "fixed" | "variable";
export type IntervalUnit = "day" | "week" | "month" | "year";

export interface Price {
  id: string;
  first_charge_on: string;
  until: string | null;
  kind: PriceKind;
  amount: Money | null;
  currency: string;
  interval_unit: IntervalUnit;
  interval_count: number;
  every: string;
  billing_day: number | null;
  starts_period: boolean;
  applies: boolean;
}

export interface Coming {
  date: string;
  amount: Money | null;
  cost: Money | null;
  estimated: boolean;
}

export type Status = "trial" | "active" | "ending" | "paused" | "ended";
export type Source = "receipt" | "statement";
export type ChargeKind = "regular" | "extra" | "refund";
export type Answer = "pair" | "add" | "replace" | "dismiss";

export interface ChargeRecord {
  id: string;
  source: Source;
  kind: ChargeKind;
  date: string;
  amount: Money;
  original: Money | null;
  billing_date: string | null;
  decision: "pair" | "add" | null;
  keep_price: boolean;
  recorded_at: string;
  removed_at: string | null;
  note: string;
}

export interface Waiting {
  charge_id: string;
  reason: string;
  text: string;
  others: { id: string; text: string; can_pair: boolean }[];
  answers: Answer[];
}

export interface Charge {
  state: "counted" | "waiting" | "assumed";
  kind: ChargeKind;
  date: string;
  billing_date: string | null;
  amount: Money;
  cost: Money | null;
  receipt: ChargeRecord | null;
  statement: ChargeRecord | null;
  repeats: ChargeRecord[];
  waiting: Waiting | null;
}

export interface Missing {
  subscription_id: string;
  name: string;
  billing_date: string;
  about: Money | null;
}

export interface Subscription {
  id: string;
  name: string;
  status: Status;
  price: Price;
  expected: Money | null;
  estimated_monthly: Money | null;
  unknown: "no_amount" | "no_rate" | null;
  next_charge: Coming | null;
  ends_on: string | null;
  cancel_by: string | null;
  cancel_avoids: string | null;
  statement_names: string[];
  tags: string[];
  members: string[];
  seats: number | null;
  paid_with: PaymentMethod | null;
  account: string;
  notice_days: number | null;
  notes: string;
  end_dates: string[];
  prices: Price[];
  charges: Charge[];
  missing: Missing[];
  removed: ChargeRecord[];
  scheduled: Coming[];
}

export interface Upcoming extends Coming {
  subscription_id: string;
  name: string;
  kind: "charge" | "trial_ends" | "new_price" | "resumes" | "ends";
  every: string;
  less_often_than_monthly: boolean;
  cancel_by: string | null;
  cancel_avoids: string | null;
}

export interface ToCheck {
  type: "waiting" | "missing" | "differs" | "card_expires";
  text: string;
  subscription_id: string | null;
  name: string;
  charge: Charge | null;
  missing: Missing[];
  price: Price | null;
  payment_method: PaymentMethod | null;
  subscriptions: Named[];
}

export interface HistoryEntry {
  id: string;
  at: string;
  by: "PWA" | "Claude" | "ChatGPT" | "Agent";
  text: string;
  subscription_ids: string[];
  can_undo: boolean;
}

export interface HistoryPage {
  next_cursor: string | null;
  changes: HistoryEntry[];
}

export interface Snapshot {
  today: string;
  time_zone: string;
  generated_at: string;
  rates_from: string | null;
  currencies: Record<string, number>;
  subscriptions: Subscription[];
  payment_methods: PaymentMethodUse[];
  to_check: ToCheck[];
  upcoming: Upcoming[];
  history: HistoryPage;
  /** A short hash of every stored record by its ID, and of the prices and charges of each subscription together. */
  revs: Record<string, string>;
}

export interface Me {
  subject: string;
  name: string | null;
  email: string | null;
}

export interface OpError {
  code: string;
  message: string;
}

/** What a change returns beside the new snapshot. Only the fields of its type are there. */
export interface OpResult {
  change_id: string | null;
  changed: boolean;
  result?: "added" | "already_there" | "similar";
  subscription?: Subscription;
  similar?: Subscription[];
  ends_on?: string;
  still_charged?: Coming[];
  results?: { result: string; charge_ids: string[]; waiting: Waiting | null }[];
  now_waiting?: Charge[];
  payment_method?: PaymentMethod;
  note?: string | null;
}

export interface OpResponse {
  ok: boolean;
  result: OpResult | null;
  error: OpError | null;
  snapshot: Snapshot;
}
