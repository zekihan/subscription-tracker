# Subscription Tracker: API contract

The wire types, the changes and the MCP tools. Go (`internal/tracker/types.go`) and
TypeScript (`web/src/types.ts`) must match this file. The rules are in
[DESIGN.md](DESIGN.md); this file only fixes shapes.

## Conventions

- Field names are `snake_case`. A field without a value is `null` in an answer, never
  left out. An unknown field in a request is refused.
- IDs are 26-character ULIDs in upper case, made by the server. Only `op_id` is made by
  the PWA.
- Dates are `YYYY-MM-DD` in `TIME_ZONE`, from 2000 on in a request, and months `YYYY-MM`.
  Timestamps are RFC 3339 in UTC.
- Amounts in a request are plain numbers with a dot, as a string (`"1299.90"`) or a JSON
  number. Anything else, such as `"1.299,90"`, is refused.
- Amounts in an answer are `Money`: the text, and an integer in the currency's smallest
  unit. A `cost` is always in TRY, and `null` when its exchange rate isn't known yet.
- An error is `{"error": {"code", "message"}}`, with the codes `invalid` (400),
  `unauthenticated` (401), `forbidden` (403), `not_found` (404), `conflict` (409) and
  `internal` (500). `/api/ops` also has `changed`.
- What is wrong with an entry of a list is named by its place, counted from 0, such as
  `charges[3].date: must not be in the future` or `tags[1]: must have 1 to 100 characters`.
  The message has one line for each problem, up to ten, and then `and 2 more`. Such a
  request changes nothing.

## Types

```ts
interface Money { text: string; minor: number; currency: string }  // "1.299,90 TRY", 129990, "TRY"
interface Named { id: string; name: string }

interface PaymentMethod {
  id: string;
  name: string;
  last_digits: string | null;
  expires: string | null;           // "2027-01"
  label: string;                    // "Main card 1234"
}

interface Price {
  id: string;
  first_charge_on: string;
  until: string | null;             // the first day after it, when a later price or an end follows
  kind: "fixed" | "variable";
  amount: Money | null;             // null: variable, with nothing expected
  currency: string;
  interval_unit: "day" | "week" | "month" | "year";
  interval_count: number;
  every: string;                    // "monthly", "every 2 years"
  billing_day: number | null;       // null for a daily or weekly price
  starts_period: boolean;           // the first one, or the first after a pause
  applies: boolean;                 // false: another price or an end left it no billing date
}

interface Coming {
  date: string;
  amount: Money | null;             // null: variable, with nothing to estimate from
  cost: Money | null;
  estimated: boolean;
}

interface Subscription {
  id: string;
  name: string;
  status: "trial" | "active" | "ending" | "paused" | "ended";
  price: Price;                     // the current one, or the first when all are ahead
  expected: Money | null;           // what one billing date is expected to cost, as billed
  estimated_monthly: Money | null;  // in TRY; null when unknown
  unknown: "no_amount" | "no_rate" | null;
  next_charge: Coming | null;
  ends_on: string | null;           // the first day without it
  cancel_by: string | null;
  cancel_avoids: string | null;     // the charge that canceling by then avoids
  statement_names: string[];
  tags: string[];
  members: string[];                // "me" is the owner
  seats: number | null;
  paid_with: PaymentMethod | null;
  account: string;
  notice_days: number | null;
}

interface SubscriptionDetail extends Subscription {
  notes: string;
  end_dates: string[];
  prices: Price[];                  // newest first
  charges: Charge[];                // newest first, waiting ones included
  missing: Missing[];
  removed: Record[];
}

interface Charge {
  state: "counted" | "waiting" | "assumed";
  kind: "regular" | "extra" | "refund";
  date: string;                     // of the statement line when there is one
  billing_date: string | null;
  amount: Money;                    // as billed; positive, also for a refund
  cost: Money | null;               // what counts, in TRY; negative for a refund
  receipt: Record | null;
  statement: Record | null;
  repeats: Record[];                // more receipts about the same charge
  waiting: Waiting | null;
}

interface Record {                  // one receipt or statement line
  id: string;
  source: "receipt" | "statement";
  kind: "regular" | "extra" | "refund";
  date: string;
  amount: Money;
  original: Money | null;           // the foreign amount that a statement line prints
  billing_date: string | null;      // only when it was given
  decision: "pair" | "add" | null;
  keep_price: boolean;
  recorded_at: string;
  removed_at: string | null;
  note: string;
}

interface Waiting {
  charge_id: string;                // what decide_charge takes for this charge
  reason: string;                   // a stable code
  text: string;                     // a sentence for the owner
  others: { id: string; text: string; can_pair: boolean }[];
  answers: ("pair" | "add" | "replace" | "dismiss")[];
}

interface Missing { subscription_id: string; name: string; billing_date: string; about: Money | null }  // about: in TRY, at the rate of that date

interface Upcoming extends Coming {
  subscription_id: string;
  name: string;
  kind: "charge" | "trial_ends" | "new_price" | "resumes" | "ends";
  every: string;
  less_often_than_monthly: boolean;
  cancel_by: string | null;
  cancel_avoids: string | null;
}

interface ToCheck {
  type: "waiting" | "missing" | "differs" | "card_expires";
  text: string;
  subscription_id: string | null;
  name: string;
  charge: Charge | null;            // waiting, differs
  missing: Missing[];               // missing
  price: Price | null;              // differs
  payment_method: PaymentMethod | null;  // card_expires
  subscriptions: Named[];           // card_expires
}

interface HistoryEntry {
  id: string;                       // the change_id
  at: string;
  by: "PWA" | "Claude" | "ChatGPT" | "Agent";
  text: string;
  subscription_ids: string[];
  can_undo: boolean;
}

interface Snapshot {
  today: string;
  time_zone: string;
  generated_at: string;             // with microseconds, so that a later one also sorts later
  rates_from: string | null;        // oldest of the latest rates used for estimates and scheduled charges
  currencies: { [code: string]: number };  // decimals of each currency
  subscriptions: (SubscriptionDetail & { scheduled: Coming[] })[];
  payment_methods: (PaymentMethod & { subscriptions: Named[] })[];
  to_check: ToCheck[];
  upcoming: Upcoming[];
  history: { changes: HistoryEntry[]; next_cursor: string | null };  // the newest page
  revs: { [id: string]: string };   // of each subscription and payment method, below
}
```

`revs` has a short hash of every subscription and payment method by its ID. That of a
subscription covers its fields, prices and charge records, removed ones included, which
records form a charge, and what waits and why. It doesn't cover amounts in TRY.

`Agent` is a client whose ID ends in neither `-mcp` (Claude) nor `-chatgpt` (ChatGPT).

## Routes

| Route | Answer |
| --- | --- |
| `GET /api/snapshot` | `Snapshot`, everything that the PWA shows and stores |
| `POST /api/ops` | One change, below |
| `GET /api/similar?name=` | `{"subscriptions": Subscription[]}` |
| `GET /api/history?cursor=&subscription_id=&limit=` | As `list_history` |
| `GET /api/export` | `{"exported_at", "time_zone", "subscriptions", "payment_methods"}`, with every stored price and charge, as an attachment |
| `GET /auth/me` | `{"subject", "name", "email"}` or 401 |
| `GET /auth/login`, `GET /auth/callback`, `POST /auth/logout` | Sign-in redirects; logout answers 204 |
| `/mcp` | The MCP endpoint, for the clients in `MCP_CLIENT_ID` |
| `GET /healthz` | 200 when the database answers |

### `POST /api/ops`

Needs `Content-Type: application/json` and `X-Subscription-Tracker-Request: 1`.

```ts
interface Op { op_id: string; type: string; input: object; seen?: { [id: string]: string } }
interface OpResponse {
  ok: boolean;
  result: object | null;
  error: { code: string; message: string } | null;
  snapshot: Snapshot;
}
```

- `type` is the name of a tool that changes something, and `input` and `result` are those
  of the tool.
- `op_id` is a ULID. A repeated one with the same content gets the first result again and
  changes nothing. With other content it is a `conflict`.
- `seen` has the `revs` of every existing subscription and payment method that the change
  touches, as the PWA saw them. If one differs, is gone or is left out, nothing is saved and
  the error is `changed`. Without `seen`, or with another ID in it, a change to an existing
  record is a `conflict` that says to reload the app. Only `undo` needs none. This is
  decided in the transaction of the change, after looking up `op_id`. The tools have no
  such parameter.
- A change that is refused answers 200 with `ok: false`, and the new snapshot. It isn't
  remembered, so the same `op_id` can be tried again.

## MCP tools

Each answer is structured JSON with a short text summary. A refused call is a tool error
with the reason. Every tool that changes something also returns:

| Field | |
| --- | --- |
| `change_id` | For `undo`. `null` when nothing changed |
| `changed` | `false` when it was like that already |

### Reading

`tag`, `member` and `paid_with` filter; `paid_with` is an ID or a name.

| Tool | Input | Result |
| --- | --- | --- |
| `get_overview` | `tag?` | `today`, `month`, `so_far`, `to_come`, `to_come_unknown[]` (`Named`), `estimated_monthly`, `estimated_yearly`, `unknown[]`, `missing[]`, `not_converted[]`, `rates_from`, `to_check[]`, `to_check_more[]`, `upcoming[]` |
| `list_subscriptions` | `status?` (`current`, `ended`, `all`), `tag?`, `member?`, `paid_with?`, `query?` | `subscriptions[]`, `estimated_monthly`, `unknown[]`, `rates_from` |
| `get_subscription` | `id` or `query`, `charges_from?`, `charges_to?` | `subscription` (`SubscriptionDetail`) and `older_charges`, or `candidates[]` when several match |
| `monthly_costs` | `from?`, `to?`, `id?`, `tag?`, `member?`, `paid_with?` | `months[]`, `actual_total`, `scheduled_total`, `rates_from` |
| `upcoming_charges` | `within_days?` (0–730, default 30), `tag?`, `member?`, `paid_with?` | `today`, `upcoming[]`, `later`, `rates_from` |
| `list_payment_methods` | none | `payment_methods[]`, each with its `subscriptions[]` |
| `list_history` | `subscription_id?`, `limit?` (1–100, default 20), `cursor?` | `changes[]`, `next_cursor` |

- `unknown[]` has `id`, `name` and `reason` (`no_amount`, `no_rate`), and `not_converted[]`
  is a `Money` with the `names` it belongs to. Both are left out of the totals.
- `to_check[]` of `get_overview` has at most 40 lines: waiting charges, the oldest first,
  then the others. `to_check_more[]` has `subscription_id` (`null` for a payment method),
  `name` and `count` of the lines that are left out.
- `to_come_unknown[]` names what is still due this month without a known amount.
- A month has `month`, `actual` (`null` ahead), `scheduled` (`null` in the past),
  `missing[]`, `not_converted[]`, `unknown[]`, and up to 3 months `charges[]` with
  `subscription_id`, `name`, `date`, `kind`, `amount`, `cost` and `estimated`.
- The charges of `get_subscription` go back to `charges_from`, 13 months without it, and
  are the newest 60 at most, or more when the last day has more. Removed records
  go back to the same day. Charges that wait are always there and don't count towards
  the 60. The prices and missing amounts are complete.
- `older_charges` is `null` or `{from, to, count, removed}`: how many charges before those
  are left out, how many removed records, and the first and last day of them. Another call
  with `charges_to` set to its `to` goes further back; `charges_to` alone has no first day.
- `upcoming[]` of `upcoming_charges` has 100 lines at most, except when more than that have to stay. `later` is `null` or
  `{from, count}`: the charges that are left out, the last of the monthly or more frequent
  ones, and the day of the first of them.
- `monthly_costs` covers at most 20 years, and at most 10 years ahead.

### Subscriptions and prices

The price fields are `kind`, `amount`, `currency`, `interval_unit`, `interval_count` and
`billing_day`. The details are `statement_names[]`, `tags[]`, `members[]`, `seats`,
`paid_with`, `account`, `notice_days` and `notes`; `null` clears one.

| Tool | Input | Result |
| --- | --- | --- |
| `add_subscription` | `name`, `interval_unit`, `first_charge_on`, `kind?`, `amount` (optional when variable), `currency?`, `interval_count?`, `billing_day?`, `trial_started_on?`, `ends_on?`, details, `allow_similar?` | `result` (`added`, `already_there`, `similar`), `subscription`, `similar[]` |
| `update_subscription` | `id`, `name?`, details, `add_tags?`, `remove_tags?`, `add_members?`, `remove_members?`, `add_statement_names?`, `remove_statement_names?` | `subscription` |
| `change_price` | `id`, `from?` or `first_charge_on?`, price fields that change | `price`, `note`, `subscription` |
| `update_price` | `price_id`, `first_charge_on?`, price fields that change | `price`, `note`, `subscription` |
| `remove_price` | `price_id` | `price`, `note`, `subscription` |
| `end_subscription` | `id`, `ends_on?` | `ends_on`, `still_charged[]` (`Coming`), `note`, `subscription` |
| `resume_subscription` | `id`, `first_charge_on?`, price fields | `note`, `subscription` |
| `remove_subscription` | `id` | `removed` (`Named`) |

The `note` of a price is `null` while the billing day stays. Otherwise it is a sentence
for the owner about the last billing date before the new price, such as "5 January is no
longer a billing date." or "5 January still counts as paid. Record 0 for it if it wasn't
taken." It has a second sentence when the last date before the price that follows
changes too. A date that had moved and is back is named as well: "25 December is a
billing date again." A request that is repeated right away gets the same `note` again.

The `note` of `end_subscription` and `resume_subscription` is `null` unless they change
something else that was recorded: "Its end date was 5 November 2026.", "The price from
5 March 2027 (₺300,00, monthly) was removed." or "… applies again."

### Charges

| Tool | Input | Result |
| --- | --- | --- |
| `record_charges` | `id`, `charges[]` (1–60) | `results[]`, `now_waiting[]` (`Charge`), `subscription` |
| `decide_charge` | `charge_id`, `answer` (`pair`, `add`, `replace`, `dismiss`), `other_id?` | `charge`, `subscription` |
| `update_charge` | `charge_id`, `source?`, `kind?`, `date?`, `amount?`, `currency?`, `original_amount?`, `original_currency?`, `billing_date?`, `keep_price?`, `note?` | `charge`, `subscription` |
| `remove_charges` | `charge_ids[]` (1–60) | `removed_ids[]`, `subscriptions[]` |

- An entry in `charges[]` has `amount`, `currency` (TRY by default for a statement line),
  `source?`, `kind?`, `date?`, `original_amount?`, `original_currency?`, `billing_date?`,
  `note?` and `copies?`.
- Its entry in `results[]` has `result` (`counted`, `repeat`, `already recorded`,
  `removed before`, `waiting`), `charge_ids[]`, `date`, `billing_date` and `waiting`.
- `charge_ids[]` has every matching record, so with `copies` it has several. Which of them
  waits is `waiting.charge_id`.
- `now_waiting[]` lists the other charges that wait: earlier ones that wait because of
  these, and further copies when more than one waits.

### Payment methods and undo

| Tool | Input | Result |
| --- | --- | --- |
| `save_payment_method` | `id?`, `name` (optional with `id`), `last_digits?`, `expires?` | `payment_method` |
| `move_subscriptions` | `from`, `to` (ID or name) | `moved[]` (`Named`), `payment_method` |
| `remove_payment_method` | `id` | `removed`, `subscriptions[]` (`Named`) |
| `undo` | `change_id` | `undone`, the text of the change |

The seven reading tools are marked read-only. `remove_price`, `remove_subscription`,
`remove_charges` and `remove_payment_method` are marked destructive.

## Differences from section 7 of the design

None of the names or parameters differ. Added to what it says:

- `save_payment_method` needs no `name` when it changes an existing one.
- `paid_with`, `from` and `to` accept the name of a payment method as well as its ID.
- `add_subscription` says with `result` what happened, because adding the same one twice
  isn't an error.
- `monthly_costs` has limits on its range.
