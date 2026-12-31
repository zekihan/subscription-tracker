"""Section 5 of docs/DESIGN.md as code, to check its rules and figures.

Not production code: it has no storage and no input checks, and check.py uses one
exchange rate for every day. Amounts are integers in the currency's smallest unit.
"""

from __future__ import annotations

import calendar
from dataclasses import dataclass, field, replace
from datetime import date, timedelta
from fractions import Fraction

HOME = "TRY"
DECIMALS = {"JPY": 0, "KWD": 3}
RATES = {
    "TRY": Fraction(1),
    "USD": Fraction(50),
    "EUR": Fraction(58),
    "JPY": Fraction(1, 4),
}  # TRY per whole unit
JOIN = timedelta(days=7)
REFUND_JOIN = timedelta(days=14)
TOLERANCE = Fraction(1, 10)


def day(n: int) -> timedelta:
    return timedelta(days=n)


def round_half_up(value: Fraction) -> int:
    return (2 * value.numerator + value.denominator) // (2 * value.denominator)


def rate(currency: str, _on: date | None) -> Fraction:
    """TRY per whole unit on a day, or the latest rate without one. compare.py varies it."""
    return RATES[currency]


def exact(amount: int, source: str, target: str, on: date | None = None) -> Fraction:
    """An amount in smallest units of source, in smallest units of target."""
    if amount == 0:
        return Fraction(0)  # needs no rate
    whole = (
        Fraction(amount, 10 ** DECIMALS.get(source, 2))
        * rate(source, on)
        / rate(target, on)
    )
    return whole * 10 ** DECIMALS.get(target, 2)


@dataclass
class Price:
    first: date
    kind: str  # fixed | variable
    amount: int | None
    currency: str
    unit: str  # day | week | month | year
    count: int = 1
    day: int | None = None
    resumes: bool = False  # starts a new period after an end date

    def months(self) -> int | None:
        return {"month": self.count, "year": 12 * self.count}.get(self.unit)

    def days(self) -> int | None:
        return {"day": self.count, "week": 7 * self.count}.get(self.unit)

    def interval_months(self) -> Fraction:
        return (
            Fraction(self.months())
            if self.months()
            else Fraction(self.days() * 48, 1461)
        )

    def interval_days(self) -> Fraction:
        return self.interval_months() * Fraction(1461, 48)

    def less_often_than_monthly(self) -> bool:
        return self.months() > 1 if self.months() else self.days() > 31

    def on_or_after(self, start: date) -> date:
        k = 0
        while self.at(k - 1) >= start:
            k -= 1
        while self.at(k) < start:
            k += 1
        return self.at(k)

    def at(self, k: int) -> date:
        if self.days():
            return self.first + day(k * self.days())
        index = self.first.year * 12 + self.first.month - 1 + k * self.months()
        year, month = divmod(index, 12)
        return date(
            year,
            month + 1,
            min(self.day or self.first.day, calendar.monthrange(year, month + 1)[1]),
        )


@dataclass(eq=False)
class Record:
    """One receipt, or one line on a card statement (always in TRY)."""

    source: str  # receipt | statement
    on: date
    amount: int
    currency: str = HOME
    original: tuple[int, str] | None = None  # the foreign amount a statement prints
    kind: str = "regular"  # regular | extra | refund
    billing_date: date | None = None
    keep_price: bool = False
    removed: bool = False
    at: int = 0  # when it was recorded
    removed_at: int = 0
    pair_with: Record | None = None  # the owner said: the same charge
    apart_from: tuple = ()  # the owner said: another charge than these
    accepted: bool = False  # the owner decided about it
    version_of: Record | None = None  # an earlier version of this corrected one

    def refund(self) -> bool:
        return self.kind == "refund"


def receipt(
    on: date, amount: int, currency: str = "USD", kind: str = "regular", **more
) -> Record:
    return Record("receipt", on, amount, currency, None, kind, **more)


def line(
    on: date,
    amount: int,
    original: tuple[int, str] | None = None,
    kind: str = "regular",
    **more,
) -> Record:
    return Record("statement", on, amount, HOME, original, kind, **more)


@dataclass
class Charge:
    """A receipt, a statement line, or a pair of them."""

    receipt: Record | None
    line: Record | None
    repeats: tuple = ()  # further mails about the same receipt

    def records(self) -> list[Record]:
        return [r for r in (self.receipt, self.line) if r]

    @property
    def dates(self) -> list[date]:
        return [r.on for r in (self.receipt, *self.repeats) if r]

    @property
    def kind(self) -> str:
        return next((r.kind for r in self.records() if r.kind != "regular"), "regular")

    @property
    def on(self) -> date:
        return (self.line or self.receipt).on

    @property
    def keep_price(self) -> bool:
        return any(r.keep_price for r in self.records())

    def cost(self) -> int:
        value = (
            self.line.amount
            if self.line
            else round_half_up(
                exact(self.receipt.amount, self.receipt.currency, HOME, self.receipt.on)
            )
        )
        return -value if self.kind == "refund" else value

    def known(self) -> list[tuple[int, str]]:
        """Amounts as written, the receipt first."""
        rows = [(self.receipt.amount, self.receipt.currency)] if self.receipt else []
        if self.line:
            rows += ([self.line.original] if self.line.original else []) + [
                (self.line.amount, HOME)
            ]
        return rows

    def amount_in(self, currency: str) -> Fraction:
        for amount, known in self.known():
            if known == currency:
                return Fraction(amount)
        return exact(abs(self.cost()), HOME, currency, self.on)


@dataclass
class Subscription:
    name: str
    prices: list[Price]
    records: list[Record] = field(default_factory=list)
    end_dates: list[date] = field(default_factory=list)
    tags: tuple = ()
    notice: int | None = None
    paid_with: str | None = None

    def sorted_out(
        self,
    ) -> tuple[list[Charge], list[tuple[Charge, list[Charge]]], list[Record]]:
        """Charges that count, charges that wait with what they collide with, and repeated receipts.

        Worked out from the records and the owner's decisions alone, never from their order.
        """

        def order(r: Record):
            return (
                r.on,
                r.kind != "regular",
                r.amount,
                r.currency,
                r.original or (0, ""),
                r.source,
            )

        confirmed = {}
        for one in self.records:
            other = one.pair_with
            if not other or one.removed or other.removed:
                continue
            if one.source == other.source or one.refund() != other.refund():
                continue
            if one.source == "receipt":
                confirmed[one] = other
            elif not other.pair_with:
                confirmed[other] = one

        kept: list[Record] = []
        repeats: list[Record] = []
        mails: dict[int, tuple] = {}  # each kept receipt with its repeats
        for r in sorted(
            (r for r in self.records if r.source == "receipt" and not r.removed),
            key=order,
        ):
            first = (
                None
                if (r.accepted or r.pair_with) and r not in confirmed
                else next(
                    (
                        k
                        for k in kept
                        if r not in confirmed or not (k.accepted or k in confirmed)
                        if any(repeats_of(self, k, r, m.on) for m in mails[id(k)])
                    ),
                    None,
                )
            )
            if first and r in confirmed:  # keep the paired receipt, even if it came later
                kept[kept.index(first)] = r
                repeats.append(first)
                mails[id(r)] = (r,) + mails.pop(id(first))
            else:
                (repeats if first else kept).append(r)
                mails[id(first or r)] = mails.get(id(first or r), ()) + (r,)

        def double(r: Record) -> bool:
            """One item read in two ways: as regular and extra, or with two printed amounts."""
            return not r.accepted and any(
                not o.removed
                and key(o)[:-1] == key(r)[:-1]
                and (
                    (o.kind, r.kind) == ("regular", "extra")
                    or (o.kind == r.kind and conflict(o, r) and o.original < r.original)
                )
                for o in self.records
            )

        twice = [
            r
            for r in self.records
            if not r.removed and double(r) and not any(r is o for o in repeats)
        ]
        receipts = [r for r in kept if not double(r)]
        lines = sorted(
            (
                r
                for r in self.records
                if r.source == "statement" and not r.removed and not double(r)
            ),
            key=order,
        )
        charges, used = [], set()
        for r in receipts:
            x = confirmed.get(r)
            if x and id(x) not in used:
                charges.append(Charge(r, x, mails[id(r)][1:]))
                used |= {id(r), id(x)}
        fits = sorted(
            (
                (
                    r.kind != x.kind,
                    min(abs(m.on - x.on) for m in mails[id(r)]),
                    gap,
                    order(r),
                    order(x),
                    i,
                    j,
                ),
                r,
                x,
            )
            for i, r in enumerate(receipts)
            for j, x in enumerate(lines)
            if near(self, r, x, [m.on for m in mails[id(r)]])
            and not apart(r, x)
            and (gap := difference(r, x)) is not None
            and gap <= TOLERANCE
        )
        for _, r, x in fits:
            if id(r) not in used and id(x) not in used:
                used |= {id(r), id(x)}
                charges.append(Charge(r, x, mails[id(r)][1:]))
        charges += [
            Charge(r, None, mails[id(r)][1:]) for r in receipts if id(r) not in used
        ] + [Charge(None, x) for x in lines if id(x) not in used]
        gone = [r for r in self.records if r.removed]
        where = {id(c): self.billing_date(c) for c in charges}
        counted, waiting = [], []
        for c in sorted(
            charges,
            key=lambda c: (
                not any(r.accepted for r in c.records()),
                c.line is None,
                c.on,
                [order(r) for r in c.records()],
            ),
        ):
            hits = [
                o for o in counted if self.collide(c, o, where[id(c)], where[id(o)])
            ]
            lost = len(c.records()) == 1 and any(
                o.removed_at < c.records()[0].at
                and (
                    couple(self, o, c.records()[0])
                    if o.source != c.records()[0].source
                    else repeats_of(self, o, c.records()[0], o.on)
                )
                for o in gone
            )
            decided = any(r.accepted for r in c.records())
            nowhere = c.kind == "regular" and where[id(c)] is None
            (
                waiting.append((c, hits))
                if (hits or lost or nowhere) and not decided
                else counted.append(c)
            )
        for r in twice:
            alone = (
                Charge(r, None, mails[id(r)][1:])
                if r.source == "receipt"
                else Charge(None, r)
            )
            waiting.append(
                (
                    alone,
                    [
                        c
                        for c in counted
                        if any(key(o)[:-1] == key(r)[:-1] for o in c.records())
                    ],
                )
            )
        return sorted(counted, key=lambda c: c.on), waiting, repeats

    def collide(
        self, c: Charge, o: Charge, mine: date | None, theirs: date | None
    ) -> bool:
        if any(apart(a, b) for a in c.records() for b in o.records()):
            return False
        if mine and mine == theirs:
            return True
        if (
            c.kind == o.kind == "refund"
            and not c.line
            and o.receipt
            and (c.receipt.amount, c.receipt.currency)
            == (o.receipt.amount, o.receipt.currency)
        ):
            return True
        return bool(
            c.receipt
            and not c.line
            and o.line
            and not o.receipt
            and near(self, c.receipt, o.line, c.dates)
        )

    def charges(self) -> list[Charge]:
        return self.sorted_out()[0]

    def waiting(self) -> list[Charge]:
        return [c for c, _ in self.sorted_out()[1]]

    def ordered(self) -> list[Price]:
        return sorted(self.prices, key=lambda p: p.first)

    def opened(self, on: date) -> date | None:
        """The first charge date of the period that a day belongs to."""
        return max(
            (
                p.first
                for p in self.prices
                if p.first <= on and (p.resumes or p is self.ordered()[0])
            ),
            default=None,
        )

    def applies(self, price: Price) -> bool:
        """Not when its period has an end date on or before its start."""
        opened = self.opened(price.first)
        return not any(opened <= e <= price.first for e in self.end_dates)

    def stop(self, price: Price) -> tuple[date | None, bool]:
        """When a price stops: at the next price that applies, or at the first end date on or after its start."""
        later = [
            p.first for p in self.prices if p.first > price.first and self.applies(p)
        ]
        ends = [e for e in self.end_dates if e >= price.first]
        stops = later + ends
        return (
            (min(stops), bool(ends) and min(ends) == min(stops))
            if stops
            else (None, False)
        )

    def billing_dates(self, until: date):
        out = []
        for price in self.ordered():
            if not self.applies(price):
                continue
            stop, k = self.stop(price)[0], 0
            free = price.kind == "fixed" and price.amount == 0
            while (on := price.at(k)) <= until and (stop is None or on < stop):
                out.append((on, price))
                k += 1
                if free:  # nothing is due until the next price
                    break
        return out

    def until(self, price: Price) -> date:
        """The first charge date of the next price."""
        later = [
            p.first for p in self.prices if p.first > price.first and self.applies(p)
        ]
        return min(later, default=date.max)

    def moved(self, on: date, price: Price) -> bool:
        """The last old billing date, at most half an interval before the day to which only the billing day moved.

        It was taken on the new day, so it isn't a billing date any more. One further away was taken itself.
        """
        new = next((p for p in self.prices if p.first == self.until(price)), price)
        terms = [(p.kind, p.amount, p.currency, p.unit, p.count) for p in (price, new)]
        if new.resumes or terms[0] != terms[1]:
            return False
        return 0 < (new.first - on).days <= price.interval_days() / 2

    def due(self, until: date):
        """The billing dates on which something is expected even if nothing is recorded."""
        return [(on, p) for on, p in self.billing_dates(until) if not self.moved(on, p)]

    def grid(self, around: date):
        """Billing dates, run on before the first charge date and after an end, as if the plan had not ended.

        A row has the date to be near to, its price, whether nothing was due any more because the plan had
        ended at a fixed price, and the billing date it stands for: a date that moved stands for the new one.
        """
        until = around + day(1000)
        prices = [p for p in self.ordered() if self.applies(p)] or self.ordered()[:1]
        live = self.billing_dates(until)
        now = {on: self.until(p) for on, p in live if self.moved(on, p)}
        rows, k = [(on, p, False) for on, p in live], -1
        while (on := prices[0].at(k)) >= around - day(1000):
            rows.append((on, prices[0], False))
            k -= 1
        due = {on for on, _, _ in rows}
        for on, p in replace(self, end_dates=[]).billing_dates(until):
            if on not in due:
                last = ([q for q in prices if q.first <= on] or [p])[-1]
                rows.append((on, p, last.kind == "fixed"))
        result = []
        for on, p, over in sorted(rows, key=lambda row: row[0]):
            means = on
            while means in now:  # it can have moved more than once
                means = now[means]
            result.append((on, p, over, means))
        return result

    def rule_date(self, on: date, paid: bool = True) -> date | None:
        """The nearest billing date, at most 31 days or a quarter of its interval away; halfway, the earlier one.

        A payment near a date that moved is for the new one. A 0 there says that nothing was taken on the old one.
        """
        fits = [
            (abs(d - on), d, over or (paid and p.kind == "fixed" and p.amount == 0), means)
            for d, p, over, means in self.grid(on)
            if abs((d - on).days) <= max(31, p.interval_days() / 4)
        ]
        _, nearest, over, means = min(fits, default=(None, None, False, None))
        return None if over else means if paid else nearest

    def billing_date(self, charge: Charge) -> date | None:
        if charge.kind != "regular":
            return None
        named = next((r.billing_date for r in charge.records() if r.billing_date), None)
        paper = charge.receipt or charge.line
        return self.rule_date(named or paper.on, paper.amount > 0)

    def settled(self) -> set[date]:
        return {self.billing_date(c) for c in self.charges()} - {None}

    def timeline(self, today: date):
        settled, rows, missing = (
            self.settled(),
            [(c.on, c.cost(), c.kind) for c in self.charges()],
            [],
        )
        for on, price in self.due(today):
            if on in settled:
                continue
            if price.kind == "fixed":
                rows.append(
                    (
                        on,
                        round_half_up(exact(price.amount, price.currency, HOME, on)),
                        "assumed",
                    )
                )
            else:
                missing.append(on)
        return sorted(rows), missing

    def current_price(self, today: date) -> Price:
        prices = [p for p in self.ordered() if self.applies(p)] or self.ordered()[:1]
        started = [p for p in prices if p.first <= today]
        price = started[-1] if started else prices[0]
        later = [p for p in prices if p.first > price.first]
        return (
            later[0] if price.kind == "fixed" and price.amount == 0 and later else price
        )

    def expected(self, price: Price) -> int | None:
        """What the next charge at this price is expected to be, in its own currency."""
        if price.kind == "fixed":
            return price.amount
        since = price.first if price is not self.ordered()[0] else date.min
        until = self.until(price)
        bills: dict[date, Fraction] = {}
        for c in self.charges():
            on = self.billing_date(c)
            # A 0 on a date that moved is no bill.
            if on and since <= on < until and not self.moved(on, price):
                bills[on] = bills.get(on, Fraction(0)) + c.amount_in(price.currency)
        if not bills:
            return price.amount
        recent = [
            bills[k]
            for k in sorted(bills)[-1 if price.interval_months() >= 12 else -3 :]
        ]
        return round_half_up(sum(recent) / len(recent))

    def running(self, today: date) -> Price | None:
        """The price in effect today, or None before the first one and in a gap."""
        started = [p for p in self.ordered() if p.first <= today and self.applies(p)]
        stop = self.stop(started[-1])[0] if started else None
        return started[-1] if started and (stop is None or stop > today) else None

    def planned(self, today: date) -> list[Price]:
        return [p for p in self.ordered() if p.first > today and self.applies(p)]

    def status(self, today: date) -> str:
        now, later = self.running(today), self.planned(today)
        if not now:
            return (
                "ended"
                if not later
                else (
                    "active"
                    if not [p for p in self.prices if p.first <= today]
                    else "paused"
                )
            )
        if now.kind == "fixed" and now.amount == 0 and later:
            return "trial"
        goes_on = [p for p in later if p.resumes]
        return "ending" if self.end_date(today) and not goes_on else "active"

    def ended(self, today: date) -> bool:
        return self.status(today) == "ended"

    def end_date(self, today: date) -> date | None:
        """The end date of the period that is running or comes next."""
        prices = [
            p for p in self.ordered() if p is self.running(today) or p.first > today
        ]
        return next((self.stop(p)[0] for p in prices if self.stop(p)[1]), None)

    def monthly_estimate(self, today: date) -> int | None:
        if self.status(today) in ("ended", "paused"):
            return 0
        price = self.current_price(today)
        amount = self.expected(price)
        return (
            None
            if amount is None
            else round_half_up(
                exact(amount, price.currency, HOME) / price.interval_months()
            )
        )

    def open_dates(self, today: date):
        """Billing dates from tomorrow on that nothing has been paid for yet."""
        settled = self.settled()
        longest = max(int(p.interval_days()) for p in self.prices)
        return [
            (on, p)
            for on, p in self.due(today + day(4000 + longest))
            if on > today and on not in settled
        ]

    def first_avoidable(self, today: date, after: date | None = None) -> date | None:
        return next(
            (
                on
                for on, _ in self.open_dates(today)
                if on - day(self.notice or 0) >= today and on >= (after or today)
            ),
            None,
        )

    def cancel_by(self, today: date) -> date | None:
        on = (
            self.first_avoidable(today)
            if self.notice and not self.end_date(today)
            else None
        )
        return on - day(self.notice) if on else None


def window(sub: Subscription, on: date) -> timedelta:
    """7 days, and always less than half the interval: 3 for a weekly plan."""
    return min(JOIN, day(int((sub.current_price(on).interval_days() - 1) / 2)))


def near(sub: Subscription, r: Record, x: Record, dates: list | None = None) -> bool:
    """Whether a receipt and a statement line can belong together by kind and date."""
    if r.refund() != x.refund() or (x.kind == "extra" and r.kind != "extra"):
        return False
    apart_by = min(abs(on - x.on) for on in dates or (r.on,))
    return apart_by <= (REFUND_JOIN if r.refund() else window(sub, x.on))


def difference(r: Record, x: Record) -> Fraction | None:
    """How far a statement line is from a receipt. A printed original amount has to be equal."""
    if x.original and x.original[1] == r.currency:
        return Fraction(0) if x.original[0] == r.amount else None
    if r.currency == HOME:
        return Fraction(0) if x.amount == r.amount else None
    want = exact(r.amount, r.currency, HOME, r.on)
    return (
        abs(x.amount - want) / want
        if want
        else (Fraction(0) if x.amount == 0 else None)
    )


def repeats_of(sub: Subscription, old: Record, new: Record, on: date) -> bool:
    """A second mail about the same charge."""
    if (
        old.refund() != new.refund()
        or (new.kind == "extra") != (old.kind == "extra")
        or (old.amount, old.currency) != (new.amount, new.currency)
    ):
        return False
    return (
        new.source == "receipt"
        and not new.refund()
        and sub.current_price(new.on).interval_days() >= 28
        and abs(on - new.on) <= JOIN
    )


def apart(a: Record, b: Record) -> bool:
    return b in a.apart_from or a in b.apart_from


def couple(sub: Subscription, a: Record, b: Record) -> bool:
    r, x = (a, b) if a.source == "receipt" else (b, a)
    gap = difference(r, x) if near(sub, r, x) and not apart(r, x) else None
    return gap is not None and gap <= TOLERANCE


def key(r: Record):
    return r.source, r.on, r.amount, r.currency, r.kind


def conflict(a: Record, b: Record) -> bool:
    """Both name the foreign amount that the statement prints, and it differs."""
    return bool(a.original and b.original and a.original != b.original)


def record(sub: Subscription, new: Record, copies: int = 1) -> str:
    """Stores it unless it is there already. copies says how many identical ones there are in all.

    An earlier version of a corrected charge is the same charge as that one.
    """
    there = [r for r in sub.records if key(r) == key(new) and not conflict(r, new)]
    for r in there:
        same = [v for v in sub.records if (v.version_of or v) is (r.version_of or r)]
        if not any(v.original == new.original for v in same):  # not what was corrected
            r.original = r.original or new.original
    charges = len({id(r.version_of or r) for r in there})
    if charges >= copies:
        return "removed before" if all(r.removed for r in there) else "already recorded"
    new.at = tick()
    for _ in range(copies - charges - 1):
        sub.records.append(replace(new))
    sub.records.append(new)
    counted, waiting, repeats = sub.sorted_out()
    if any(new is r for c in counted for r in c.records()):
        return "counted"
    return (
        "waiting"
        if any(new is r for c, _ in waiting for r in c.records())
        else "repeat"
    )


def decide(
    sub: Subscription, one: Record, action: str, other: Record | None = None
) -> str:
    """add, pair, replace or dismiss a waiting charge, both halves of it. Saying it twice changes nothing."""
    found = next(
        ((c, hits) for c, hits in sub.sorted_out()[1] if one in c.records()), None
    )
    counted, _, repeats = sub.sorted_out()
    if not found and not one.removed and not any(one is r for r in repeats):
        return "already decided"
    alone = Charge(one, None) if one.source == "receipt" else Charge(None, one)
    mine, hits = found or (
        alone,
        [
            o
            for o in counted
            if sub.collide(alone, o, sub.billing_date(alone), sub.billing_date(o))
        ],
    )
    if action == "dismiss":
        remove(*mine.records(), *mine.repeats)
        return "dismissed"
    if action == "pair":
        partners = [
            r
            for r in sub.records
            if not r.removed
            and r is not one
            and other in (r.pair_with, *([r] if r.pair_with else []))
        ]
        if one.source == other.source or partners:
            return "refused"
        one.pair_with, one.accepted, one.version_of = other, True, None
        return "counted"
    if action == "replace":
        wrong = next(c for c in sub.charges() if other in c.records())
        remove(*wrong.records(), *wrong.repeats)
    for r in mine.records():
        if r.version_of:  # the corrected one keeps its partner
            r.pair_with = None
        r.removed, r.accepted, r.version_of = False, True, None
        r.apart_from += tuple(o for c in hits for o in c.records() if not o.removed)
    return "counted"


CLOCK = [0]


def tick() -> int:
    CLOCK[0] += 1
    return CLOCK[0]


def correct(sub: Subscription, old: Record, **changes) -> Record:
    """The old version is kept to recognize the same mail. The new one keeps its time and its answers.

    Only a receipt and a line of the same direction can be one charge, so that answer goes when they no longer are.
    """
    new = replace(old, **changes)
    remove(old)
    for r in sub.records:
        r.pair_with = new if r.pair_with is old else r.pair_with
        r.apart_from = tuple(new if o is old else o for o in r.apart_from)
        r.version_of = new if r.version_of is old else r.version_of
    old.version_of = new
    sub.records.append(new)
    if (new.source, new.refund()) != (old.source, old.refund()):
        for r in sub.records:
            if not r.removed and r.pair_with and new in (r, r.pair_with):
                r.pair_with, r.accepted = None, False
    return new


def remove_charges(sub: Subscription, *records: Record) -> None:
    """A receipt takes its repeats along."""
    counted, waiting, _ = sub.sorted_out()
    for c in [*counted, *(c for c, _ in waiting)]:
        gone = [r for r in c.records() if any(r is one for one in records)]
        remove(*gone, *(c.repeats if c.receipt and c.receipt in gone else ()))


def remove(*records: Record) -> None:
    for r in records:
        r.removed, r.removed_at = True, tick()


def same_price(a: Price, b: Price) -> bool:
    days = [p.unit in ("month", "year") and (p.day or p.first.day) for p in (a, b)]
    return days[0] == days[1] and (a.kind, a.amount, a.currency, a.unit, a.count) == (
        (b.kind, b.amount, b.currency, b.unit, b.count)
    )


def change_price(sub: Subscription, start: date, move: bool = False, **new) -> str:
    """Keep the billing day unless the interval changes or the day itself moves."""
    prices = sub.ordered()
    base = ([p for p in prices if p.first <= start and sub.applies(p)] or prices[:1])[
        -1
    ]
    interval = new.get("unit", base.unit), new.get("count", base.count)
    keeps = interval == (base.unit, base.count) and not move
    first = base.on_or_after(start) if keeps else start
    if keeps and start >= base.first:
        for price in prices:
            if price.first <= base.first or not sub.applies(price):
                continue
            if sub.stop(base)[1]:
                break
            free = base.kind == "fixed" and base.amount == 0 and first > base.first
            if first < price.first and not free and not sub.moved(first, base):
                break
            base, first = price, price.first
    stop, is_end = sub.stop(base)
    if is_end and stop <= first:
        return "resume instead"
    same = [p for p in prices if p.first == first]
    price = replace(
        base,
        first=first,
        day=(base.day or base.first.day) if keeps else None,
        resumes=bool(same and same[0].resumes),
        **new,
    )
    there = same or ([base] if keeps and base.first <= first else [])
    if there and same_price(there[0], price):  # said again
        return "unchanged"
    sub.prices = [p for p in prices if p.first != first] + [price]
    return "changed"


def move_price(sub: Subscription, price: Price, first: date) -> str:
    """Correct a first charge date. A price never moves across an end date."""
    low, high = sorted((price.first, first))
    if any(low < e <= high for e in sub.end_dates):
        return "resume instead"
    price.first = first
    return "corrected"


def end(sub: Subscription, today: date, on: date | None = None) -> date:
    """By default the first billing date that can still be avoided, or today for a free plan.

    A plan that already has an end date ahead keeps it, and only a planned restart is cancelled.
    """
    if on is None:
        there = sub.end_date(today)
        restart = next((p.first for p in sub.planned(today) if p.resumes), None)
        if there and not restart:
            return there
        before = [e for e in sub.end_dates if restart and e < restart]
        left = [p for p in sub.prices if restart and p.first < restart]
        # Whatever the notice, as long as there was a period before it.
        if before and left and restart not in sub.settled():
            sub.prices = left
            sub.end_dates = before
            return max(before)
        on = sub.first_avoidable(today, restart if there else None) or today
    else:  # another date for the same period
        opened = sub.opened(on) or on
        after = min(
            (p.first for p in sub.prices if p.resumes and p.first > opened),
            default=date.max,
        )
        sub.end_dates = [e for e in sub.end_dates if not opened <= e < after]
    sub.end_dates.append(on)
    return min(e for e in sub.end_dates if e >= (sub.opened(on) or on))


def resume(sub: Subscription, on: date, today: date | None = None, **new) -> None:
    """On or before the end date the plan goes on as if it had not ended.

    Later it starts again with a price of its own, and what is still planned after that day is removed. What has
    already started since then stays, so that a pause can be added to the past.
    When it started again on that day already, saying so again changes nothing.
    """
    if any(p.resumes and p.first == on and sub.applies(p) for p in sub.prices):
        return
    e, prices = min((e for e in sub.end_dates if e >= on), default=None), sub.ordered()
    if e and (sub.opened(e) or e) <= max(on, prices[0].first):
        sub.end_dates.remove(e)
        return
    if sub.running(on):
        return
    base = ([p for p in prices if p.first <= on and sub.applies(p)] or prices[:1])[-1]
    later = [p for p in prices if p.first > base.first]
    if (base.kind, base.amount) == ("fixed", 0) and later:
        base = later[0]  # the price after a trial
    sub.prices = [p for p in prices if p.first < on or on < p.first <= (today or on)]
    sub.end_dates = [e for e in sub.end_dates if e < on or on < e <= (today or on)]
    sub.prices.append(replace(base, first=on, day=None, resumes=True, **new))


def remove_price(sub: Subscription, price: Price) -> str:
    """The next price of the same period starts it when its first price is removed, if it is ever charged.

    After the very first one, the next is simply the start, and no pause comes before it. Refused when a price
    would apply afterwards that doesn't now, because the plan ended before it.
    """
    prices = sub.ordered()
    if len(prices) < 2:
        return "refused"
    left = replace(sub, prices=[p for p in prices if p is not price])
    if not price.resumes and any(
        left.applies(p) and not sub.applies(p) for p in left.prices
    ):
        return "refused"
    after = [p for p in prices if p.first > price.first]
    if price.resumes and after and sub.applies(after[0]):
        after[0].resumes = True
    sub.prices = [p for p in prices if p is not price]
    if price is prices[0]:
        after[0].resumes = False
        sub.end_dates = [e for e in sub.end_dates if e >= after[0].first]
    return "removed"


def upcoming(sub: Subscription, today: date, within: int = 30):
    rows, first, prices = [], True, sub.ordered()
    for on, price in sub.open_dates(today):
        if price.kind == "fixed" and price.amount == 0:
            continue
        new_price = on == price.first and price is not prices[0]
        if (
            on <= today + day(within)
            or (first and price.less_often_than_monthly())
            or new_price
        ):
            rows.append(
                (
                    on,
                    "new price" if new_price else "charge",
                    sub.expected(price),
                    price.currency,
                )
            )
        first = False
    rows += [(e, "ends", None, None) for e in sub.end_dates if e > today]
    return sorted(rows, key=lambda r: r[0])


def to_check(subs, today: date, methods=None):
    rows = []
    for sub in subs:
        gaps = [
            d.isoformat()
            for d in sub.timeline(today)[1]
            if day(10) <= today - d <= day(365)
        ]
        if gaps:
            rows.append((sub.name, "missing", gaps))
        if waiting := sub.waiting():
            rows.append((sub.name, "waits", len(waiting)))
        price = sub.current_price(today)
        if sub.ended(today) or price.kind != "fixed":
            continue
        mine = [
            (sub.billing_date(c), c)
            for c in sub.charges()
            if sub.billing_date(c)
            and price.first <= sub.billing_date(c) < sub.until(price)
            and any(r.amount for r in c.records())  # 0: nothing was charged
        ]
        for on, c in sorted(mine, key=lambda r: r[0])[-1:]:
            got = c.amount_in(price.currency)
            off = (
                got != price.amount
                if price.currency in [known for _, known in c.known()]
                else abs(got - price.amount) > TOLERANCE * price.amount
            )
            if off and not c.keep_price:
                rows.append((sub.name, "differs", on.isoformat()))
    for name, expires in (methods or {}).items():
        users = [s.name for s in subs if s.paid_with == name and not s.ended(today)]
        if users and expires - today <= day(60):
            rows.append((name, "expires", users))
    return rows


def actual(subs, year: int, month: int, today: date) -> int:
    return sum(
        amount
        for s in subs
        for on, amount, _ in s.timeline(today)[0]
        if (on.year, on.month) == (year, month)
    )


def estimate(subs, today: date) -> int:
    return sum(s.monthly_estimate(today) or 0 for s in subs)
