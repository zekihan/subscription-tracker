"""Writes random histories and what rules.py makes of them, one JSON object per line.

Usage: python3 compare.py [seed] [histories], by default 11 and 100. The Go test
internal/rules/compare_test.go replays them and compares every step. The exchange rate
differs from day to day here.
"""

import json
import random
import sys
from datetime import date
from fractions import Fraction

import rules
from rules import Price, Subscription, day

KINDS = ["regular"] * 6 + ["extra", "refund", "refund"]
LATEST = {"USD": 50, "EUR": 58, "JPY": Fraction(1, 4), "TRY": 1}


def rate(currency, on):
    base = Fraction(LATEST[currency])
    if currency == "TRY" or on is None:
        return base
    return base * (100 + on.toordinal() * 7 % 13) / 100


rules.rate = rate


def text(on):
    return on and on.isoformat()


def price_of(p):
    return {
        "name": p.name,
        "first": text(p.first),
        "kind": p.kind,
        "amount": p.amount,
        "currency": p.currency,
        "unit": p.unit,
        "count": p.count,
        "day": (p.day or p.first.day) if p.months() else 0,
        "resumes": p.resumes,
    }


def record_of(r):
    return {
        "source": r.source,
        "on": text(r.on),
        "amount": r.amount,
        "currency": r.currency,
        "original": r.original and {"minor": r.original[0], "currency": r.original[1]},
        "kind": r.kind,
        "billing_date": text(r.billing_date),
    }


class Trace:
    def __init__(self, rng):
        self.rng, self.now, self.names = rng, 0, 0
        currency = rng.choice(["TRY", "USD", "USD", "EUR", "JPY"])
        unit, count = rng.choice(
            [("month", 1)] * 8
            + [("week", 1), ("week", 4), ("day", 10), ("day", 180), ("month", 3)]
            + [("year", 1), ("year", 1), ("year", 2), ("year", 6), ("year", 10)]
        )
        kind = rng.choice(["fixed", "fixed", "variable"])
        first = date(2025, 1, 1) + day(rng.randint(0, 700))
        amount = 10000 if kind == "fixed" else rng.choice([None, 10000])
        prices = [self.price(first, kind, amount, currency, unit, count)]
        if rng.random() < 0.2:
            before = first - day(rng.choice([7, 14, 30, 90]))
            prices.insert(0, self.price(before, "fixed", 0, currency, unit, count))
        if unit in ("month", "year") and first.day == 28 and first.month == 2:
            prices[-1].day = 31
        self.sub = Subscription("x", prices, notice=rng.choice([None, None, 7, 30]))
        self.start = {
            "prices": [price_of(p) for p in prices],
            "notice": self.sub.notice or 0,
        }
        self.today = first + day(rng.randint(0, 400))

    def price(self, *args):
        return self.named(Price(*args))

    def named(self, thing, prefix="p"):
        self.names += 1
        thing.name = f"{prefix}{self.names}"
        return thing

    def pick(self, around=None):
        """A likely date for a mail: near a billing date, seldom anywhere."""
        dates = [on for on, _ in self.sub.billing_dates(self.today)] or [self.today]
        on = self.rng.choice(dates[-6:]) + day(self.rng.randint(-5, 6))
        if self.rng.random() < 0.1:
            on = self.today - day(self.rng.randint(0, 300))
        return min(on, self.today)

    def steps(self):
        rng, sub = self.rng, self.sub
        weights = {
            "record": 12, "decide": 5, "correct": 1, "remove": 1, "change_price": 2,
            "move_price": 1, "end": 1, "resume": 1, "remove_price": 1, "wait": 2,
        }  # fmt: skip
        if rng.random() < 0.4:  # mostly prices, ends and pauses
            weights |= {"record": 2, "change_price": 4, "end": 5, "resume": 5}
        for _ in range(rng.randint(3, 12)):
            what = rng.choices(list(weights), weights.values())[0]
            step = getattr(self, what)()
            if step is None:
                continue
            for r in sub.records:
                if not hasattr(r, "name"):
                    self.named(r, "c")
            for p in sub.prices:
                if not hasattr(p, "name"):
                    self.named(p)
            yield {"do": what, **step, "today": text(self.today), "seen": self.seen()}

    def wait(self):
        self.today += day(self.rng.randint(1, 60))
        return {}

    def record(self):
        rng, records = self.rng, self.sub.records
        amount = rng.choice([10000, 10000, 10400, 0, rng.randint(5000, 20000)])
        currency = rng.choice([self.sub.prices[-1].currency] * 5 + ["USD", "TRY"])
        kind = rng.choice(KINDS)
        near = [r for r in records if r.source == "receipt"]
        if rng.random() < 0.5:
            new = rules.receipt(self.pick(), amount, currency, kind)
        else:
            original = None
            on, base = self.pick(), (amount, currency)
            if near and rng.random() < 0.7:
                old = rng.choice(near)
                late = 15 if old.refund() else 5
                on = min(old.on + day(rng.randint(-1, late)), self.today)
                base, kind = (old.amount, old.currency), old.kind
            if base[1] != "TRY" and rng.random() < 0.3:
                original = (base[0] + rng.choice([0, 0, 0, 5]), base[1])
            lira = rules.exact(*base, "TRY", on)
            if base[1] != "TRY" or rng.random() < 0.1:
                lira = lira * rng.randint(92, 113) / 100
            kind = rng.choice([kind, "regular"]) if kind == "extra" else kind
            new = rules.line(on, rules.round_half_up(lira), original, kind)
        if records and rng.random() < 0.2:
            old = rng.choice(records)
            new = rules.replace(
                old, removed=False, removed_at=0, pair_with=None, apart_from=(),
                accepted=False, billing_date=None, keep_price=False, version_of=None,
            )  # fmt: skip
        if rng.random() < 0.08:
            new.billing_date = self.pick()
        entry, copies = record_of(new), rng.choice([1] * 9 + [2])
        before = len(records)
        rules.record(self.sub, new, copies)
        added = [self.named(r, "c").name for r in records[before:]]
        return {"entry": entry, "copies": copies, "names": added, "at": new.at}

    def decide(self):
        rng = self.rng
        _, waiting, repeats = self.sub.sorted_out()
        choices = [(c, hits) for c, hits in waiting]
        choices += [(rules.Charge(r, None), []) for r in repeats]
        if not choices:
            return None
        charge, hits = rng.choice(choices)
        one = rng.choice(charge.records())
        others = [r for c in hits for r in c.records()]
        answer = rng.choice(["add", "add", "dismiss"] + ["pair", "replace"] * bool(hits))
        other = rng.choice(others) if answer in ("pair", "replace") else None
        if answer == "pair" and one.refund() != other.refund():
            return None
        result = rules.decide(self.sub, one, answer, other)
        return {
            "answer": answer,
            "name": one.name,
            "other": other and other.name,
            "at": rules.tick(),
            "result": result,
        }

    def live(self):
        records = [r for r in self.sub.records if not r.removed]
        return self.rng.choice(records) if records else None

    def correct(self):
        old = self.live()
        if not old:
            return None
        on = min(old.on + day(self.rng.randint(1, 4)), self.today)
        amount = old.amount + self.rng.choice([0, 100])
        more = {}
        if self.rng.random() < 0.3:
            source = "statement" if old.source == "receipt" else "receipt"
            more = {"source": source, "currency": "TRY", "original": None}
        if self.rng.random() < 0.2:
            more["kind"] = self.rng.choice(KINDS)
        if (on, amount) == (old.on, old.amount) and not more:
            return None
        new = rules.correct(self.sub, old, on=on, amount=amount, **more)
        new.name = old.name
        self.named(old, "c")
        return {
            "name": new.name,
            "names": [old.name],
            "on": text(on),
            "amount": amount,
            "source": new.source,
            "kind": new.kind,
            "at": old.removed_at,
        }

    def remove(self):
        counted, waiting, _ = self.sub.sorted_out()
        charges = counted + [c for c, _ in waiting]
        if not charges:
            return None
        one = self.rng.choice(self.rng.choice(charges).records())
        rules.remove_charges(self.sub, one)
        return {"name": one.name, "at": rules.tick()}

    def change_price(self):
        start = self.today + day(self.rng.randint(-200, 100))
        move = self.rng.random() < 0.3
        new = {} if move else {"amount": self.rng.choice([9000, 13000, 14000])}
        if move and self.rng.random() < 0.3:
            new = {"amount": 13000}
        if not move and self.rng.random() < 0.2:
            new |= {"unit": "year", "count": 1}
        result = rules.change_price(self.sub, start, move, **new)
        return {"start": text(start), "move": move, "new": new, "result": result}

    def move_price(self):
        price = self.rng.choice(self.sub.prices)
        first = price.first + day(self.rng.randint(-20, 20))
        if any(p.first == first for p in self.sub.prices):
            return None
        price.day = None
        result = rules.move_price(self.sub, price, first)
        return {"name": price.name, "start": text(first), "result": result}

    def end(self):
        on = None
        if self.rng.random() < 0.4:
            on = self.today + day(self.rng.randint(-120, 100))
            if on < self.sub.ordered()[0].first:
                return None
        elif self.sub.ended(self.today):
            return None
        return {
            "start": text(on),
            "result": text(rules.end(self.sub, self.today, on)),
        }

    def resume(self):
        on = self.today + day(self.rng.randint(-60, 30))
        if not self.sub.end_dates or on < self.sub.ordered()[0].first:
            return None
        rules.resume(self.sub, on, self.today)
        return {"start": text(on)}

    def remove_price(self):
        if len(self.sub.prices) < 2:
            return None
        price = self.rng.choice(self.sub.prices)
        return {"name": price.name, "result": rules.remove_price(self.sub, price)}

    def seen(self):
        """Everything that the app shows about the subscription."""
        s, today = self.sub, self.today
        counted, waiting, repeats = s.sorted_out()
        rows, missing = s.timeline(today)

        def names(c):
            return "+".join(r.name for r in c.records())

        return {
            "prices": [price_of(p) for p in s.ordered()],
            "ends": sorted({text(e) for e in s.end_dates}),
            "counted": sorted(
                f"{names(c)} {s.billing_date(c)} {c.cost()} {c.kind}" for c in counted
            ),
            "waiting": sorted(
                f"{names(c)} < {' '.join(sorted(names(h) for h in hits))}"
                for c, hits in waiting
            ),
            "repeats": sorted(r.name for r in repeats),
            "rows": sorted(f"{on} {cost} {kind}" for on, cost, kind in rows),
            "missing": [text(on) for on in missing],
            "status": s.status(today),
            "end": text(s.end_date(today)),
            "current": s.current_price(today).name,
            "expected": s.expected(s.current_price(today)),
            "estimate": s.monthly_estimate(today),
            "cancel_by": text(s.cancel_by(today)),
            "upcoming": sorted(
                f"{on} {'new' if kind == 'new price' else kind} {amount}"
                for on, kind, amount, _ in rules.upcoming(s, today)
            ),
            "check": sorted(
                f"{kind} {what}" for _, kind, what in rules.to_check([s], today)
            ),
        }


if __name__ == "__main__":
    seed, runs = (int(a) for a in (sys.argv[1:] or ["11", "100"])[:2])
    for n in range(runs):
        trace = Trace(random.Random(seed * 1_000_003 + n))
        steps = list(trace.steps())
        print(json.dumps({"id": n, **trace.start, "steps": steps}))
