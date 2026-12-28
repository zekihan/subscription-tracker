# Subscription Tracker: Design

Status: version 10, 2026-12-28. The owner has settled everything in
[section 1](#1-decisions). The app is being built.

Subscription Tracker is a personal app for the things one person pays for on repeat:
Spotify, Netflix, AWS, domains. It shows what they really cost in each month, what they
cost per month on average with the yearly ones spread out, and what will be charged
next. The owner adds and changes subscriptions by talking to Claude or ChatGPT, or in a
PWA. An agent outside this repository reads the receipts and card statements in the
owner's mail once a day and records what was charged.

The owner gives a price, an interval and a first charge date, and the app works out every
charge from them, past and future. Only bills that vary, such as AWS, need their amounts
recorded.

Every price, date, card and person below is made up.

## 1. Decisions

| Topic | Decision |
| --- | --- |
| When a charge counts | In full, in the calendar month it is charged |
| Fixed prices | Count as paid on their billing date without confirming |
| Variable bills | Count only when recorded. A missing one is named, never guessed into the actual cost |
| Estimate for a variable bill | The average of its last three bills ([details](#estimated-monthly-cost)) |
| Free trials | Count in the estimate at the price that follows |
| Cancelled plans | Count in the estimate until they run out |
| Refunds | Lower the month they come back in |
| Instalments | Ignored. The full price counts on the day of purchase |
| Several currencies | Totals in TRY, at the exchange rate of each charge's date |
| Receipt and card statement | One charge with both amounts. Costs use the TRY amount on the statement, the estimate the amount in the price's currency |
| Upcoming | Everything in the next 30 days, and the next charge of anything billed less often than monthly |
| Reminders | None. An agent can read what is coming up |
| Whose subscriptions | Only those the owner pays for. A family plan lists who uses it |
| Fields of their own | Card, cancellation notice, account, seats |
| Cards | Recorded with a name, the last four digits and the expiry date |
| Agents | May do everything the PWA can. Every change can be undone from the history |
| Home screen | Everything on one page, with a *To check* list when something needs the owner |
| Offline | The last data, read-only |
| Access | The owner only |
| Name | `subscription-tracker`, at `subscriptions.noqer.com` |
| Release | Everything at once |

## 2. Requirements

| # | Requirement | Done when |
| --- | --- | --- |
| R1 | Record a subscription | It has a name, price, currency, billing interval and first charge date, and can have tags, people, seats, a payment method, an account, a cancellation notice and notes |
| R2 | Fixed and variable prices at any interval | Every row in [Prices and intervals](#3-prices-and-intervals) can be entered |
| R3 | Tags | The list, both cost figures and the upcoming charges can be limited to a tag, such as `homelab` |
| R4 | Family plans | A subscription lists the people who use it and its seats, and "which ones does Mom use?" finds them |
| R5 | Works from Claude and ChatGPT | Everything in [section 7](#7-claude-and-chatgpt) works from both |
| R6 | Backdated entries | First charge, price change, recorded charge, refund and end date can all be in the past, and past months recalculate |
| R7 | Actual monthly cost | Each month shows what was charged in it, with a yearly charge in full in its own month |
| R8 | Estimated monthly cost | One figure spreads every price over its interval: a 96 USD two-year plan adds 4 USD |
| R9 | Upcoming charges | The list in [Upcoming charges](#upcoming-charges) is on Home, with the last day to cancel |
| R10 | Price history | A price increase doesn't change what earlier months cost |
| R11 | Several currencies | A dollar charge counts at the TRY amount on the card statement when that is known, and at the rate of its own date otherwise |
| R12 | Trials, cancelled plans and refunds | Each counts as in [section 1](#1-decisions) |
| R13 | Cards | Everything paid with an old card moves to a new one in one step |
| R14 | To check | Home lists charges that wait for an answer, missing bills, charges that differ from the price and cards about to expire, and shows no list when there are none |
| R15 | History | Every change shows who made it and when, and has its own Undo |
| R16 | Offline | The last data opens without a connection |
| R17 | Same kind of app as Basket and Family Tab | PWA, Authelia sign-in, JSON export, backups, hosted on cluster-1 |

### Not part of the app

- Who owes what for a shared plan. Family Tab keeps that. An agent connected to both can
  read the people here and record a purchase there.
- Reading mail, bank accounts or AWS. An agent outside this repository reads the owner's
  mail, and the app only receives charges.
- Cancelling, paying or renewing anything with a provider.
- Card numbers beyond the last four digits, and passwords.
- One-off purchases, budgets, more than one user, and totals in another currency than TRY.

## 3. Prices and intervals

Every price combines two choices: whether the amount is fixed or variable, and how often
it is charged. The interval is any number of days, weeks, months or years.

| Way to pay | Amount | Every | Example |
| --- | --- | --- | --- |
| Monthly, fixed | Fixed | 1 month | Spotify, Netflix |
| Yearly, fixed | Fixed | 1 year | A domain |
| Two-yearly, fixed | Fixed | 2 years | A VPN plan |
| Monthly, variable | Variable | 1 month | AWS |
| Yearly, variable | Variable | 1 year | Usage settled once a year |
| Any other interval | Either | 3 months, 4 weeks, 180 days | Quarterly hosting |
| Cheaper first term | Two fixed prices, the second from the renewal date | 2 years | 59,76 USD for the first two years, then 119,76 USD |
| Free trial | A price of 0, then the real price | 1 month | Free until 11 January, then 20 USD a month |
| Prepaid, or auto-renew off | Either, with an end date | 180 days | Stops unless the owner renews it |

## 4. Data model

Four records are stored: subscriptions, their prices, recorded charges, and payment
methods. Billing dates, monthly costs, upcoming charges, status and the To check list are
calculated when they are read. A backdated change therefore corrects every month it
touches, and nothing has to run on the day a charge is due.

### Subscription

| Field | Rules |
| --- | --- |
| `id` | ULID, as for every record |
| `name` | 1–100 characters, the service only: "Spotify" |
| `statement_names` | Up to 10 names it has on receipts and card statements, such as "AWS EMEA" |
| `tags` | Up to 10 names, such as `homelab` or `family` |
| `members` | Up to 20 names of the people who use it; `me` is the owner |
| `seats` | How many people the plan allows, 1–1,000, or null |
| `paid_with` | A payment method, or null |
| `account` | The sign-in address or user name at the provider, up to 200 characters |
| `end_dates` | The first day without the subscription, for each time it ended or will end. Empty while it has always renewed |
| `notice_days` | How many days before a charge the plan has to be cancelled, 1–365, or null |
| `notes` | Up to 2,000 characters: plan name, links |

### Price

A subscription has one or more, each starting on a different date. A price says what is
charged and how often, from its first charge date until the next price starts or the plan
[ends](#ending-and-resuming).

| Field | Rules |
| --- | --- |
| `first_charge_on` | First date charged at this price, past or future |
| `kind` | `fixed` or `variable` |
| `amount` | Integer in the currency's smallest unit. Required when fixed, where 0 means free. Optional when variable, as the amount the owner expects |
| `currency` | ISO 4217 code |
| `interval_unit`, `interval_count` | `day`, `week`, `month` or `year`, and how many of them; at most 10 years in total |
| `billing_day` | 1–31, for month and year intervals. The day of the first charge date, or a later one when that date is the last day of its month, as for a plan billed on the 31st that is added in February |
| `starts_period` | Set by the app: true for the first price, and for the first one after [resuming](#ending-and-resuming) |

### Recorded charge

Each one is a receipt or a line on a card statement. What the owner says in a chat or
types in counts as a receipt, unless it is what the card was charged. Then it is a
statement line.

| Field | Rules |
| --- | --- |
| `source` | `receipt` or `statement` |
| `kind` | `regular`, `extra` for a one-off on top, such as a setup fee, or `refund` |
| `date` | The date on the receipt or line, today or earlier |
| `amount`, `currency` | Positive or 0, also for a refund. A statement line is always in TRY |
| `original_amount`, `original_currency` | The foreign amount that a statement prints beside the TRY amount, or null |
| `billing_date` | The billing date it is for, when the [rule](#what-counts-as-charged) would pick the wrong one; otherwise null. If billing dates move later, the nearest one is meant |
| `decision` | What the owner answered when it [waited](#receipts-and-card-statements), with the charges it was paired with or told apart from; otherwise null |
| `keep_price` | The owner has seen that this charge differs from the price and keeps the price |
| `recorded_at` | When it was first recorded |
| `removed_at` | When it was removed, undone or replaced; otherwise null |
| `note` | Up to 200 characters |

Whether a recorded charge counts, waits or repeats another one is calculated like
everything else. A removed one counts nowhere, but it is kept while the subscription
exists, so that the same mail is recognized when it is read again. A correction keeps the
charge's ID, the owner's answers about it and the time it was first recorded. The earlier
version stays as a removed copy.

### Payment method

| Field | Rules |
| --- | --- |
| `name` | 1–60 characters, used once: "Main card", "PayPal" |
| `last_digits` | The last four digits of a card, or null |
| `expires` | The month and year on the card, or null. The card works until the end of that month |

The server also stores daily exchange rates, the history, the applied operations and the
sign-in sessions.

## 5. Rules

### Billing dates

A price is charged on its first charge date and once every interval after that, as long as
it applies. Month and year intervals keep the billing day and fall back to the last day of
a shorter month: a plan billed on the 31st is charged on 28 February, then 31 March. A
price of 0, as in a free trial, has only its first date.

### What counts as charged

- **Fixed price.** Every billing date up to today counts as paid at the price.
- **Variable price.** Only recorded charges count. A billing date that has passed
  without one is a missing amount.
- **Regular charge.** It replaces the assumed amount for the billing date it is for, and
  counts in the month of its own date.
- **Which billing date.** The one nearest to the date of the receipt, or of the statement
  line if there is no receipt. Halfway, it is the earlier one. It can be 31 days or a
  quarter of the interval away, whichever is more. The owner can name another one, for
  example for a failed payment that was taken five weeks later.
- **Before the first charge date and after the end.** Billing dates run on there, as if
  the plan had always existed and never ended, for older bills and the final one. If the
  plan ended at a fixed price nothing is due any more, so a charge for such a date waits.
- **Extra charge or refund.** It counts in the month of its own date and belongs to no
  billing date. A refund is subtracted.

### Receipts and card statements

A receipt and a statement line often describe the same charge, in two currencies. Which
ones belong together is worked out from everything recorded, each time the app
calculates. The order in which they were recorded makes no difference. Where a choice
remains, the earlier date goes first, then regular before extra, then the lower amount.

1. **Repeats.** A receipt with the same kind and amount as another one at most 7 days
   before it is another mail about the same charge. It counts nowhere, but its date still
   helps to find the statement line. Refunds, and plans that bill more often than every
   four weeks, have no repeats.
2. **Pairs.** A receipt and a statement line are one charge when they, or the line and a
   repeat of the receipt, are at most 7 days apart and their amounts agree. Amounts in
   the same currency have to be equal, including the foreign amount a statement prints.
   Otherwise the TRY amount has to be within 10% of the receipt at the rate of the
   receipt's date, which allows for the card's own rate and fees. If several pairs are
   possible, an `extra` receipt with an `extra` line and a regular one with a regular one
   come first, then the closest in time, then the closest in amount. Each receipt
   and each line has one partner at most. The date and the TRY amount of the line count.
   If the receipt is an `extra`, so is the pair.
3. **Waiting.** The resulting charges are checked one by one, those on a statement first,
   because that is what was really paid, then the receipts. A charge waits for the owner
   when
   - it is a regular charge and no billing date is near enough, or its billing date
     already has one, is free although something was charged, or is after the end of a
     fixed price;
   - it is a receipt that is close enough to a statement line without a receipt, but the
     amounts don't agree or the rate isn't known;
   - it is a refund receipt without a statement line, for the same amount as another one;
   - it has no partner and was first recorded after the removal of a receipt or line that
     it would repeat or pair with;
   - it has the source, date and amount of another one, but is `extra` where that one is
     regular, or prints a higher foreign amount. That could be one item read in two ways,
     so it takes no part in the pairs either.

The 7 days are 3 for a weekly plan, always less than half the interval, and 14 for a
refund and its statement line. Refunds pair only with refunds, and a line recorded as
`extra` only with an `extra` receipt.

A waiting charge counts nowhere. It is listed under [To check](#to-check), and agents ask
about it. The owner has four answers, and an answer comes before the rules above from
then on:

| Answer | Effect |
| --- | --- |
| `pair`: it is the same charge | The receipt and the statement line are one charge, whatever their amounts. Refused when the other one already has a partner from an earlier answer |
| `add`: it is another charge | It counts beside the ones it was told apart from, and is never paired with them |
| `replace`: the other one was wrong | The other one is removed, and this one counts |
| `dismiss`: this one is wrong | This one is removed |

A receipt that is removed takes its repeats with it.

A `pair` only counts while it is one receipt and one statement line of the same direction.
When a correction or an undo makes it something else, each of the two is looked at alone.

An entry with the same source, kind, date, amount and currency as a recorded one isn't
stored again, also when that one was removed or corrected. If only the new one has the
foreign amount that the statement prints, it is filled in. If both have one and they
differ, both are stored. Reading the same mail again therefore changes nothing, and a mail
run can't bring back what the owner removed. The earlier versions of a corrected charge
are the same charge as the corrected one, so `copies` counts them once, and a printed
amount that the owner took out isn't filled in again.

### Backdating

Every date can be in the past. Only a recorded charge can't be in the future. Changing a
past price or date recalculates every month it touches. Costs begin at the first charge
date or the first recorded charge, so the app never makes up months that the owner gave
no price for. A subscription that has already ended can be added with both dates to
complete an earlier year.

### Actual monthly cost

The total charged in a calendar month, with each charge in full on its own date, less
refunds. Estimates are never added to it. A month with a missing amount names it, for
example "AWS not recorded, about 210,00 TRY". The current month shows the amount so far
and, separately, what is still to come.

### Estimated monthly cost

What the current subscriptions cost per month when each price is spread over its
interval. A yearly price is divided by 12 and a two-year price by 24. A month counts as
365.25 / 12 days wherever months and days are compared. Halves are rounded up.

- It uses the price in effect today, or the first price if none has started. During a
  free trial it uses the price that follows.
- A cancelled plan counts until its end date, and a paused one counts as 0 until it
  resumes. A trial cancelled before its first charge counts as 0.
- A variable price counts at the average of its last three bills, or at the last one if it
  bills yearly or less often. A bill is the sum of the regular charges for one billing
  date. Bills for the billing dates of another price don't count. Until there is a bill,
  the expected amount is used. Without either, the subscription is named as unknown and
  left out of the total.
- Bills are averaged in the price's currency. A charge counts at its amount in that
  currency, on the receipt or else on the statement. If neither has one, the amount that
  counts for the costs is converted at the rate of its date, and a charge that can't be
  converted yet is left out. The AWS average therefore stays in dollars when the
  statement adds the TRY amounts.
- The average is rounded to the smallest unit of its currency, which is the amount shown
  under Upcoming. It is then converted at the latest rate, divided by the months in the
  interval and rounded again. The total is the sum of the rounded lines.

### Upcoming charges

In date order:

- everything due in the next 30 days;
- the next charge of anything billed less often than monthly, meaning an interval of more
  than one month or 31 days, however far away it is;
- end dates, and the first charge at an announced new price or after a pause.

Variable amounts are marked as estimates. A billing date that has been paid early is not
listed. A subscription with a cancellation notice shows the last day to cancel: the
notice before the first charge that can still be avoided, so 13 February for a charge on
20 February with 7 days' notice.

### To check

The list is worked out from the data, so a line disappears when its cause does.

| Line | Shown | Goes away when |
| --- | --- | --- |
| A waiting charge | As soon as it waits | The owner answers, or a new entry or exchange rate clears it up |
| A missing bill, also of an ended plan | From 10 days to a year after its billing date | The amount is recorded, or 0 if there was no bill |
| A charge that differs from a fixed price | For the latest regular charge at the current price. Any difference counts in the price's own currency, on the receipt or else on the statement, and more than 10% when only another currency is known. An amount of 0 says that nothing was charged, so it is passed over | The price or the charge is corrected, or the owner keeps the price |
| A card about to expire | From 60 days before its last day, while a current subscription is paid with it | The expiry date is updated, or the subscriptions are moved |

### Currencies

Totals are in TRY. A charge uses the amount of its statement line if it has one, and
otherwise its receipt at the exchange rate of the receipt's date. Estimates and upcoming
charges use the latest rate, and what a missing past bill was about uses the rate of its
date. Each charge is converted and rounded before it is added.

Daily rates come from version 2 of the [Frankfurter](https://frankfurter.dev) API, which
has one for every calendar day. Version 1 skips weekends and holidays. The API needs no
key, one request returns ten years of daily rates, and a request contains only currency
codes and dates. The server fetches rates at startup, every 6 hours, and when a new
currency or an earlier date appears. When the service says that it was asked too often, it
is asked again after the time it names. A stored rate never changes.

- A day without a rate uses the last one from the 7 days before it.
- Past days count as fetched only where no more than 7 in a row lack a rate. What the
  service answers beside that is stored, and it is asked for the rest again a day later.
  Missing newest days don't keep it from asking for older ones.
- No date before 2000 is accepted. A program without a date sends 1970-01-01.
- If there is none in those 7 days, the rate hasn't been fetched yet. The charge is then
  shown in its own currency beside the TRY total and named as not converted. No past
  charge is converted at the rate of another time.
- If fetching fails, estimates use the last stored rate and show its date.
- An amount of 0 needs no rate.

### Price changes and corrections

- A **change** adds a price from a given day, by default the next billing date. Earlier
  months keep the old price. The billing day stays, so "Netflix goes up in January" is
  first charged on 14 January. Moving the billing day, or switching to another interval,
  starts on the day given. A change that starts on an existing price's first charge date
  replaces that price, and one dated before the first price adds an older one.
- When **only the billing day moves**, the last old billing date has moved too if it is at
  most half an interval before the new first charge date. It isn't a billing date any
  more. A payment near it belongs to the new date. A 0 recorded for it says only that
  nothing was taken on the old one, so it is no bill in an estimate either. A date
  further away still counts as charged. The answer names the date and says which, so that
  a payment that was never taken can be recorded as 0. It does so too when another part of
  the price changes with the billing day, which leaves the old date as it is.
- When a price is removed or corrected and a date that had moved is back, the answer says
  that it is a billing date again.
- A **correction** edits any price that was entered wrongly, also an old one, and the
  months it covers recalculate. A price that never applied, such as an increase that was
  called off, is removed. A subscription keeps at least one price. Without the very first
  one the next is simply the start, and no pause comes before it. A price isn't removed
  when a plan that ended before the next one would start again without it.
- A change that would first be charged on or after the end date, or during a pause, is
  refused with the advice to resume instead. So is a correction that would move a price
  across an end date.

### Ending and resuming

- Cancelling sets an end date, the first day without the subscription. By default it is
  the first billing date that can still be avoided: the next one that isn't paid yet, or a
  later one if its notice has passed. A free plan ends today. The result names every
  charge that still comes before the end.
- A plan that already has an end date ahead keeps it, unless another date is given. If it
  was to resume later, cancelling only calls that off, whatever the notice, unless the
  first charge after the pause is paid already. A past end date is corrected the
  same way. Prepaid plans and plans with auto-renew off are recorded with the end of the
  paid period as the end date.
- An end date stops all prices of its period, also one that was planned for later. Those
  stay in the price history without applying. A plan that ends on its first charge date is
  never charged.
- Both answers name what was recorded and is no longer so: an end date that was replaced,
  and prices or end dates that are gone or apply again.
- Resuming on or before the end date removes it, and everything applies again as if the
  plan had not ended, such as the price that follows a trial. Resuming later starts a
  new period with a price of its own, so the pause has no charges. What is still planned
  after today is removed. What has started since the day of the restart stays, so that a
  pause can be added to the past. Resuming a running plan that has no end date changes
  nothing, and neither does naming a day on which it already started again, also when it
  has ended once more since. The PWA offers it whenever an end date lies ahead, whatever
  the status, and when the plan is paused or has ended.
- The status is worked out from the dates: trial, active, ending, paused (between an end
  date and a planned resumption) or ended. *Current* means any but ended. A plan with an
  end date ahead is ending, also when another price starts before that. With a planned
  resumption after it, it is active.

### Payment methods

- PayPal, a bank transfer or an app store has a name but no digits or expiry date.
- Moving takes every current subscription from one payment method to another as one
  change. Ended ones keep the old one.
- A card that is renewed under the same number gets its new expiry date by editing it.
- Removing one leaves its subscriptions without a payment method.

### Tags and people

- Both are plain names that exist while a subscription uses them. They are compared with
  Family Tab's name normalization, so "Homelab" and "homelab" are one tag.
- Two or more people make it a shared plan. Using the same names as Family Tab lets an
  agent match people between the two.
- A subscription with two tags counts under both, so tag totals can add up to more than
  the overall total.

### Similar names

A new name is compared with the names and statement names of all subscriptions, ended ones
included, in the way Basket compares titles. Adding "YouTube Premium" when there is a
"YouTube" adds nothing and returns it, so the agent can ask whether it is the same one,
one to resume, or a second one. The PWA shows the same check as a hint.

### History and undo

- Every change is one entry with its time, who made it (the PWA, Claude or ChatGPT) and
  one line of text. One tool call is one change, even when it records several charges.
- An entry can be undone while every record it changed is still as the entry left it.
  Charges recorded since then don't stand in the way of undoing a price change or a move
  to another card, only of undoing the adding of the subscription itself. A move can't
  be undone once the old payment method is gone. Neither can a change whose undoing
  would start an ended plan again, or leave a pair that isn't one receipt and one
  statement line. An entry that can't be undone any more shows "changed since".
- Undoing is an entry too, so it can be undone. A charge whose recording is undone counts
  as removed. What was recorded before it counts as it did.
- Entries are kept for a year.

## 6. Worked example

Today is 28 December 2026. To keep the arithmetic visible, 1 USD is 50 TRY on every date.

| Subscription | Price | Recorded charges | Tag |
| --- | --- | --- | --- |
| Spotify | 99,90 TRY monthly since 5 June 2025 | | `family` |
| Netflix | 229,90 TRY monthly since 14 March 2026, 289,90 TRY since 14 December 2026 | | `family` |
| AWS | Variable, monthly since 3 October 2026, USD | 4,10 in October, 3,80 in November, 4,70 in December | `homelab` |
| Domain | 10,44 USD yearly since 10 December 2025 | | `homelab` |
| VPN | 96,00 USD every 2 years since 20 February 2025, 7 days' notice | | `homelab` |

Costs in TRY:

| Subscription | Actual, November | Actual, December | Estimated per month |
| --- | ---: | ---: | ---: |
| Spotify | 99,90 | 99,90 | 99,90 |
| Netflix | 229,90 | 289,90 | 289,90 |
| AWS | 190,00 | 235,00 | 210,00 |
| Domain | | 522,00 | 43,50 |
| VPN | | | 200,00 |
| **Total** | **519,80** | **1.146,80** | **843,30** |

December cost more than the estimate because the whole domain fee fell in it. The VPN
costs nothing in either month but still adds 200 TRY to the estimate. The `homelab` tag
alone comes to 453,50 TRY a month.

Upcoming:

| Date | Charge | Amount | In TRY |
| --- | --- | ---: | ---: |
| 3 January 2027 | AWS | about 4,20 USD | 210,00 |
| 5 January 2027 | Spotify | 99,90 TRY | 99,90 |
| 14 January 2027 | Netflix | 289,90 TRY | 289,90 |
| 20 February 2027 | VPN, every 2 years, cancel by 13 February | 96,00 USD | 4.800,00 |
| 10 December 2027 | Domain, yearly | 10,44 USD | 522,00 |

Each of these changes starts from the tables above:

| Change | December | Estimated per month |
| --- | ---: | ---: |
| The card statement shows the AWS charge as 242,38 TRY on 4 December | 1.154,18 | 843,30 |
| Netflix is cancelled today and ends on 14 January | 1.146,80 | 843,30 until 13 January, then 553,40 |
| The registrar refunds 5,22 USD on 18 December, and the statement shows 268,00 TRY on 21 December | 878,80 | 843,30 |

## 7. Claude and ChatGPT

### What the owner says

| Said to either | Result |
| --- | --- |
| "Add Spotify, 99,90 a month since 5 June 2025. It's our family plan, for me, Mom and my sister." | Fixed, monthly, backdated; tag `family`; people `me`, Mom, Sister |
| "AWS is for the homelab and changes every month. It bills on the 3rd: 4,10 dollars in October, 3,80 in November, 4,70 in December." | Variable, monthly; tag `homelab`; three backdated charges |
| "The VPN is 96 dollars every two years, last paid on 20 February 2025. I have to cancel a week before." | Fixed, every 2 years; next charge 20 February 2027, cancel by 13 February |
| "Netflix is 289,90 since 14 December." | New price from that date; earlier months keep 229,90 |
| "AWS took 242,38 lira from my card on 4 December." | A statement line, paired with the 4,70 USD receipt of 3 December |
| "The Netflix price of 229,90 actually started on 20 March." | The first price is corrected; the increase in December stays |
| "What did I actually pay in December?" | 1.146,80 TRY, charge by charge |
| "What do all my subscriptions cost per month?" | 843,30 TRY, with the yearly and two-yearly ones spread out |
| "How much of that is the homelab?" | 453,50 TRY |
| "What did AWS cost me this year?" | 630,00 TRY in three bills |
| "Any big payments coming up?" | VPN on 20 February, 96,00 USD; domain on 10 December, 10,44 USD |
| "I got a new card ending in 5678. Move everything to it." | A new payment method, and every current subscription moved from the old one |
| "I cancelled Netflix." | Ends on 14 January 2027, its next billing date |
| "Undo that." | Netflix is active again |

### Tools

| Tool | Input | Effect |
| --- | --- | --- |
| `get_overview` | `tag?` | What Home shows: this month so far and still to come, the estimate, the To check list and the upcoming charges |
| `list_subscriptions` | `status?` (`current` by default, `ended`, `all`), `tag?`, `member?`, `paid_with?`, `query?` | Each subscription with its price, next charge, statement names and estimated monthly cost, and the total |
| `get_subscription` | `id` or `query`, `charges_from?` (default 13 months ago), `charges_to?` | Every field, the prices, the charges in TRY and as billed, assumed ones included, and the missing amounts. It says how many older charges there are and from when to when |
| `monthly_costs` | `from?`, `to?` (months, by default the current one), `id?`, `tag?`, `member?`, `paid_with?` (the payment method now) | What each past month cost, with missing amounts, and what is scheduled in coming months. Up to 3 months list their charges; longer ranges give totals |
| `upcoming_charges` | `within_days?` (default 30, at most 730), `tag?`, `member?`, `paid_with?` | The list in [Upcoming charges](#upcoming-charges) |
| `list_payment_methods` | none | Each with its digits, expiry date and subscriptions |
| `list_history` | `subscription_id?`, `limit?` (default 20, at most 100), `cursor?` | Changes, newest first, with who made each and whether it can be undone |
| `add_subscription` | `name`, `kind?` (default `fixed`), `amount` (optional when variable), `currency?` (default TRY), `interval_unit`, `interval_count?` (default 1), `first_charge_on`, `billing_day?`, `trial_started_on?`, `ends_on?`, the other fields in [Subscription](#subscription), `allow_similar?` | Adds it, or returns similar ones |
| `update_subscription` | `id`, any field in [Subscription](#subscription) except `end_dates`, `add_` and `remove_` lists for tags, people and statement names | Corrects what was recorded |
| `change_price` | `id`, `from?` (default the next billing date) or `first_charge_on?` to move the billing day, and the price fields that change | Adds a price from that day |
| `update_price` | `price_id`, any field in [Price](#price) except `starts_period` | Corrects a current or old price. The billing day follows a corrected first charge date unless it is given too |
| `remove_price` | `price_id` | Deletes a price that never applied |
| `record_charges` | `id`, `charges[]` (1–60, described below) | Records them, with one result each: `counted` with the billing date it is for, `repeat`, `already recorded`, `removed before`, or `waiting` with the reason. Names the others that wait because of them |
| `decide_charge` | `charge_id`, `answer` (`pair`, `add`, `replace`, `dismiss`), `other_id?` | Gives the owner's answer about a waiting charge. `add` also makes a repeat count and brings back a removed one. `other_id` names the other one for `pair` and `replace`. Refused when that one no longer stands in the way |
| `update_charge` | `charge_id`, any field in [Recorded charge](#recorded-charge) except `decision` and `removed_at` | Corrects it, or keeps the price although it differs |
| `remove_charges` | `charge_ids[]` | Removes them, a receipt with its repeats. A pair has two |
| `end_subscription` | `id`, `ends_on?` (default as in [Ending](#ending-and-resuming)) | Sets the end date |
| `resume_subscription` | `id`, `first_charge_on?` (default today), price fields? (only after the end; default the last price) | Removes the end date, or starts a new price after a pause |
| `remove_subscription` | `id` | Deletes it with its prices and charges. For mistakes; a cancelled plan is ended instead |
| `save_payment_method` | `id?`, `name`, `last_digits?`, `expires?` | Adds one, or changes the one with that ID |
| `move_subscriptions` | `from`, `to` | Moves every current subscription between two payment methods |
| `remove_payment_method` | `id` | Deletes it |
| `undo` | `change_id` | Reverts that change |

An entry in `charges[]` has:

- `source?` (default `receipt`; `statement` for what the card was charged), `amount` and
  `currency`, and for a statement line the `original_amount?` and `original_currency?`
  that it prints;
- `date?`. A regular receipt without one takes the latest billing date, so "AWS was 4,70"
  needs none, and an agent never fills in today for a date that wasn't given. An extra
  charge or a refund without one is dated today. A statement line always needs its date;
- `kind?`, `billing_date?` and `note?`;
- `copies?`, when there are several with the same source, kind, date and amounts, such as
  two equal lines on one statement. It says how many there are in all.

For all tools:

- Every change returns its `change_id`, so "undo that" reverts the right one even when the
  mail agent has made others since.
- A call can be repeated right away when its answer was lost. What is already there isn't
  added again, and a move, an answer, a resumption or an undo that was already applied
  stays as it is.
- `trial_started_on` adds a price of 0 from that day until `first_charge_on`.
- Amounts are given as plain numbers with a dot, "1299.90", and rejected in any other
  form, because "1.299" could mean two things. Results give them as text
  ("1.299,90 TRY") and as integers.
- A `query` that matches several subscriptions returns the candidates.
- An answer stays small enough for an agent, also after years. `get_subscription` has at
  most 60 charges, the newest ones, and every waiting one, and never splits a day;
  `upcoming_charges` has about 100 lines and leaves out the last of the monthly charges
  first; `get_overview` has at most 40 lines to check, with the oldest waiting charges
  first. All say what they leave out. The PWA gets everything.
- A waiting charge has one `charge_id`, the one that `decide_charge` takes, wherever it is
  returned.
- A list with a wrong entry is refused as a whole. The error names every wrong entry, up
  to ten, such as "charges[3].date: must not be in the future".
- The first seven tools are marked read-only and the four `remove_` tools destructive, so
  that Claude and ChatGPT can ask before running them.
- Only the JSON export and signing out have no tool.

The tool descriptions tell the agent to:

- ask for what a tool requires and the owner didn't say, such as a fixed amount, the
  interval or the charge date, and never fill in a provider's list price;
- keep the name to the service, and put the plan name and links in the notes;
- use `change_price` when the price or plan changed, `update_price` when the record was
  wrong, and ask when that or the date of the change is unclear;
- resume from the end date when the owner never stopped using a plan;
- say which amounts are estimates, and name anything left out of a total;
- never write more of a card number than its last four digits.

### Access

Both connect as they do for Basket: streamable HTTP at `/mcp`, with one Authelia client
each (`subscription-tracker-mcp` for Claude, `subscription-tracker-chatgpt` for ChatGPT)
so either can be revoked alone. Only the owner's identity is accepted.

## 8. Screens

![Home, costs, one subscription and history, with made-up figures](screens.png)

- **Home.** The tags at the top filter everything on the page except *To check*. That list
  is there only when it has lines, each with the actions that clear it. For a waiting
  charge they are *Same charge*, *Another charge*, *Replace* and *Dismiss*. The monthly
  charges of the next 30 days are one line that opens. The subscriptions are sorted by
  next charge date, and the ended ones have a filter of their own.
- **Costs.** One bar per month for the last 12 months, the current one included, and the
  next 12, with a line at the estimated monthly cost. Arrows move back a year at a time.
  Filters by tag, person and payment method.
- **Subscription.** Every field, the price history and the charges. Prices and charges
  open to correct or remove them. A charge form suggests the amount and currency of the
  price in effect on its date, until the owner types one. Actions to change the price,
  record a charge, refund or extra, end, resume and remove. Every date field accepts
  past dates.
- **Add.** Name, amount, fixed or variable, how often (monthly, yearly, every 2 years or
  another interval) and first charge date. A trial, an end date and the other fields are
  folded away.
- **Settings.** History, payment methods with *Move subscriptions*, export as JSON, sign
  out.

The interface is in English, writes amounts as in Turkey ("₺1.299,90") and has no
service logos. Everything an agent can do can be done here too.

## 9. Platform

Taken from Basket unchanged: one Go binary that serves the PWA, `/api`, `/auth`, `/mcp`
and `/healthz`, with `/metrics` on its own port; SQLite on `/data`; the `go-commons`
packages for sign-in, storage, backups and metrics; the CI and release workflows. The
rules run only on the server. The exact shapes of `/api` and the tools go into
`docs/API.md`, as in Basket.

| Area | Basket | Subscription Tracker |
| --- | --- | --- |
| Offline | Queues changes and keeps a local copy | Keeps a local copy to read |
| Undo | The last change of each side, for 30 days | Any entry in the history, for a year |
| Amounts | TRY | Any ISO 4217 currency, with its own number of decimals; totals in TRY |
| Outgoing traffic | DNS and Authelia | Also public addresses on port 443, for exchange rates |
| Time zone | A setting in the app | `TIME_ZONE` only |
| Volume | 1Gi, 3 MiB used | 128Mi, for about 2 MB of data and 28 backup copies |

- **Offline.** After each load the PWA stores what the server sent for all screens, and
  shows it with its time when there is no connection. Everything that changes data is off.
  Signing out needs a connection. It first marks the session as over for every tab, so
  that no late answer is stored any more, then deletes the copy and ends the session on
  the server. The copy is also deleted when the server answers that the session has ended.
- **Saving from the PWA.** Each change is one request with an `op_id`. If the connection
  drops, the form stays open and trying again sends the same ID, so nothing is applied
  twice.
- **Forms that are out of date.** Each subscription has one mark for everything about it:
  its details, prices and charge records, which of them form a charge, and what waits and
  why. A payment method has its own. Every form and button sends the marks of what it
  changes, also with the second step of an action that needs one. If one was changed
  elsewhere meanwhile, the server saves nothing. A button says so. A form says so too,
  shows the current values where the owner typed nothing, keeps the rest, and can be saved
  again. A new charge counts as a change as well, so then the owner saves twice. A new
  exchange rate only counts when it changes what forms a charge or waits.
  - A typed amount is cleared when its currency, interval or kind was changed, and the
    form says what the price or charge is now. So is a suggested one for which only
    another currency was chosen.
  - What the form shows then is something that could have been filled in. A statement line
    is in TRY, nothing hidden is required, and a choice that was removed, such as a card,
    has to be made again.
  - A change that doesn't say what it is based on is refused with the advice to reload the
    app. That is a page from before an update. New subscriptions and payment methods, and
    undoing, need no mark.
- **Who made a change.** `go-commons` checks which connector a token belongs to but
  doesn't pass it on. Its identity gets a field for it.
- **Mistakes in the program.** A panic in a request or a tool is answered as an internal
  error and logged, its transaction is rolled back, and the process goes on.
- **Logs** contain IDs and counts, never names, amounts or accounts.
- **Exchange rates.** A metric gives the age of the newest rate, and an alert fires after
  3 days.
- **Tests.** [rules.py](rules/rules.py) is a small executable version
  of section 5. [check.py](rules/check.py) runs it on the worked
  example, the edge cases, receipts and statement lines in random order, and random
  histories of real charges, in which no month may be wrong unless something waits. The
  checks become the app's first test fixtures. Neither file is production code.

## 10. Edge cases

| Case | Behaviour |
| --- | --- |
| Yearly plan first charged on 29 February | 28 February in other years, 29 February in leap years |
| Plan billed on the 31st, added in February | First charge date 28 February with billing day 31 |
| "AWS was 4,70 this month", said on 28 December | Without a date, it is for 3 December |
| Billing day entered as the 5th, really the 1st | Each receipt of the 1st replaces the charge assumed on the 5th |
| A payment of 5 January fails and is taken on the 20th, and the plan bills on the 20th from then on | The billing day moves to 20 January, and nothing is assumed for the 5th |
| Yearly charge due on 10 December, taken on 25 November | Counts in November, and nothing is assumed in December. Cancelling then ends it on 10 December of the next year |
| Yearly charge due on 10 December, paid on 20 January | Counts in January, and nothing is assumed in December |
| Two-year plan due on 20 February, renewed on 11 January | Counts in January, and the next charge is two years after 20 February |
| Monthly plan that becomes yearly on 5 December, with a charge on 6 November | For 5 November. The yearly charge still comes on 5 December |
| A charge in July on a plan that bills in December | Waits, because it has no billing date near enough |
| A dollar receipt and a line 12% away from it, two days apart | The line counts and the receipt waits, in any order. The owner can say that they are the same charge |
| Two refund receipts of 10,00 and 10,80 USD, one credit of 525,00 TRY | The credit pairs with the receipt closest in time, in any order |
| A part of the month charged on sign-up, then every 1st | The first charge date is the next 1st, and the part is recorded as `extra` |
| A setup fee on the day of the first charge | Recorded as `extra`, or it would replace the price. If the regular charge of that day is recorded with the same amount, the fee waits |
| Two bills for one variable billing date | The second waits. Added, both count and the estimate uses their sum |
| Charged twice on the card, on two dates | The second line waits |
| Two real charges of the same amount on the same day | Recorded with `copies: 2`. A second line waits, and a second receipt is a repeat, until the owner answers `add` |
| Three refunds of the same amount on a statement | All three count. Of three mails about one refund, one counts and two wait |
| A free month | Record 0 for that date |
| A fixed charge that never happened | Counts until 0 is recorded or the subscription is ended |
| A refund larger than the month's charges | The month is negative |
| Plan billed on the 5th with 30 days' notice, cancelled on 28 December | Ends on 5 February, and 5 January is still charged |
| Trial cancelled before it costs anything, then resumed before its end | Ends on the day of the first charge, at no cost. Resumed, it costs its price again from that day |
| Fixed-term contract, such as 12 monthly charges | Counts in the estimate until its end date |
| Last AWS bill after the account was closed | Can be recorded after the end date. It waits if it is nearer to a bill that is already there than to the next billing date |
| A fixed plan or a cancelled trial that is charged anyway, for a billing date on or after its end | Waits |
| The first payment of a free trial comes early | A day before the trial ends, it is for the day the price starts. Nearer to the start of the trial, it waits |
| Ended in April, resumed in July, and a price increase since March is entered in August | March counts at the new price, and the pause stays empty |
| Found in December to have ended in April, with a price increase entered for June | Nothing counts after April. If it resumes later, the increase doesn't come back |
| Price change entered months late | The months since then recalculate |
| "I've had Spotify since February 2024, for 79,90 back then" | An older price before the first one, and those months are added |
| A price known only in TRY, with dollar receipts | Receipt and statement line pair as usual, and the estimate stays in TRY. To check shows the difference until the price is entered in dollars |
| A currency without decimals | 1.000 JPY at 0,25 TRY is 250,00 TRY |
| No exchange rate yet for a new currency | Its charges get their own total, and a receipt near a statement line waits until the rate is known |
| More people than seats | Allowed, and shown as it is |
| A removed subscription is restored after its payment method was removed | It comes back without one |
| The same subscription added twice by a retry | A second one with the same name, account, price and first charge date is never added |
| A charge around midnight on the 1st | "Today" is the date in `TIME_ZONE` |

## 11. Existing tools

[SubTrackr](https://github.com/bscott/subtrackr) is the closest: Go, SQLite, tags and an
MCP server. It keeps one current price per subscription and no record of charges, so it
can't show what a past month really cost or follow an AWS bill that changes. Its MCP
server takes an API key, while the Claude and ChatGPT connectors here sign in through
Authelia. [Wallos](https://github.com/ellite/Wallos) lists no MCP server. Both were
checked on 2026-12-28.
