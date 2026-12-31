"""Runs rules.py on the worked example, the edge cases and random histories.

Usage: python3 check.py [seed] [histories], by default 11 and 100. Stops at the first
result that differs from what docs/DESIGN.md says.
"""

import copy
import itertools
import random
import sys
from datetime import date as D
from fractions import Fraction

from rules import (
    RATES,
    Charge,
    Price,
    Subscription,
    actual,
    change_price,
    correct,
    day,
    decide,
    end,
    estimate,
    line,
    move_price,
    receipt,
    record,
    remove,
    remove_charges,
    remove_price,
    resume,
    round_half_up,
    to_check,
    upcoming,
)

today, F, V = D(2026, 12, 28), "fixed", "variable"
subs = [
    Subscription(
        "Spotify", [Price(D(2025, 6, 5), F, 9990, "TRY", "month")], tags=("family",)
    ),
    Subscription(
        "Netflix",
        [
            Price(D(2026, 3, 14), F, 22990, "TRY", "month"),
            Price(D(2026, 12, 14), F, 28990, "TRY", "month"),
        ],
        tags=("family",),
    ),
    Subscription(
        "AWS",
        [Price(D(2026, 10, 3), V, None, "USD", "month")],
        [
            receipt(D(2026, 10, 3), 410),
            receipt(D(2026, 11, 3), 380),
            receipt(D(2026, 12, 3), 470),
        ],
        tags=("homelab",),
    ),
    Subscription(
        "Domain", [Price(D(2025, 12, 10), F, 1044, "USD", "year")], tags=("homelab",)
    ),
    Subscription(
        "VPN",
        [Price(D(2025, 2, 20), F, 9600, "USD", "year", 2)],
        tags=("homelab",),
        notice=7,
    ),
]
done, ASK, OK, KNOWN, REPEAT = 0, "waiting", "counted", "already recorded", "repeat"


def eq(label, got, want):
    global done
    assert got == want, f"{label}: got {got!r}, want {want!r}"
    done += 1


def month(s, y, m, on=today):
    return actual(s if isinstance(s, list) else [s], y, m, on)


def fresh(i=None):
    return copy.deepcopy(subs if i is None else subs[i])


def plan(
    kind=F, amount=1000, cur="USD", first=D(2026, 1, 3), unit="month", count=1, **more
):
    return Subscription("x", [Price(first, kind, amount, cur, unit, count)], **more)


def orders(make, entries, look):
    return {
        look(s)
        for o in itertools.permutations(range(len(entries)))
        for s in [make()]
        if [record(s, copy.copy(entries[i])) for i in o]
    }


# section 6
eq("November", month(subs, 2026, 11), 51980)
eq("December", month(subs, 2026, 12), 114680)
eq("estimate", estimate(subs, today), 84330)
eq(
    "tags",
    [
        sum(s.monthly_estimate(today) for s in subs if t in s.tags)
        for t in ("homelab", "family")
    ],
    [45350, 38980],
)
eq(
    "upcoming",
    sorted((r[0].isoformat(), s.name, r[2]) for s in subs for r in upcoming(s, today)),
    [
        ("2027-01-03", "AWS", 420),
        ("2027-01-05", "Spotify", 9990),
        ("2027-01-14", "Netflix", 28990),
        ("2027-02-20", "VPN", 9600),
        ("2027-12-10", "Domain", 1044),
    ],
)
eq("VPN: cancel by", subs[4].cancel_by(today), D(2027, 2, 13))
eq("nothing to check", to_check(subs, today), [])
a = fresh()
eq("AWS line", record(a[2], line(D(2026, 12, 4), 24238)), OK)
eq("December", month(a, 2026, 12), 115418)
eq("estimate keeps the dollars", estimate(a, today), 84330)
eq("one charge", len(a[2].charges()), 3)
eq("receipt again", record(a[2], receipt(D(2026, 12, 3), 470)), KNOWN)
eq("line again", record(a[2], line(D(2026, 12, 4), 24238)), KNOWN)
c = fresh()
eq("Netflix ends", end(c[1], today), D(2027, 1, 14))
eq(
    "estimate until it ends",
    [estimate(c, d) for d in (today, D(2027, 1, 13), D(2027, 1, 14))],
    [84330, 84330, 55340],
)
d = fresh()
record(d[3], receipt(D(2026, 12, 18), 522, kind="refund"))
record(d[3], line(D(2026, 12, 21), 26800, kind="refund"))
eq("December less the refund", month(d, 2026, 12), 87880)
eq("estimate", estimate(d, today), 84330)

# receipts and card statements
jan = D(2027, 1, 5)


def state(s):
    return (
        tuple((x.on, x.cost(), x.kind) for x in s.charges()),
        tuple(sorted((x.on, x.cost(), x.kind) for x in s.waiting())),
    )


eq(
    "renewal taken four days early, any order",
    orders(
        plan,
        [receipt(D(2026, 12, 30), 1000), line(D(2027, 1, 1), 51000)],
        lambda s: (len(s.charges()), month(s, 2026, 12, jan), month(s, 2027, 1, jan)),
    ),
    {(1, 50000, 51000)},
)
eq(
    "line 12% off the receipt: the line counts, any order",
    orders(plan, [receipt(D(2026, 12, 31), 1000), line(D(2027, 1, 2), 56000)], state),
    {(((D(2027, 1, 2), 56000, "regular"),), ((D(2026, 12, 31), 50000, "regular"),))},
)
R = [
    receipt(D(2026, 12, 28), 1000, kind="refund"),
    receipt(D(2027, 1, 1), 1080, kind="refund"),
    line(D(2027, 1, 2), 52500, kind="refund"),
]
eq(
    "two refund receipts, one credit, any order",
    orders(
        lambda: plan(V, None),
        R,
        lambda s: (month(s, 2026, 12, jan), month(s, 2027, 1, jan), len(s.waiting())),
    ),
    {(-50000, -52500, 0)},
)
eq(
    "three refunds on the statement, any order",
    orders(
        lambda: plan(V, None),
        [line(D(2026, 12, n), 50000, kind="refund") for n in (1, 10, 20)],
        lambda s: month(s, 2026, 12),
    ),
    {-150000},
)
eq(
    "three mails about one refund, any order",
    orders(
        lambda: plan(V, None),
        [receipt(D(2026, 12, n), 50000, "TRY", "refund") for n in (1, 10, 20)],
        lambda s: (state(s)[0], len(s.waiting())),
    ),
    {(((D(2026, 12, 1), -50000, "refund"),), 2)},
)
E = [receipt(D(2026, 12, n), 1000) for n in (1, 6, 12)]
eq(
    "a chain of mails is one charge, any order",
    orders(lambda: plan(V, None), E, state),
    {(((D(2026, 12, 1), 50000, "regular"),), ())},
)
E = [
    receipt(D(2026, 12, 25), 1000),
    receipt(D(2026, 12, 31), 1000),
    receipt(D(2027, 1, 6), 1000),
    line(D(2027, 1, 6), 51000),
]
eq(
    "a chain and its line",
    orders(lambda: plan(V, None, first=D(2026, 1, 1)), E, state),
    {(((D(2027, 1, 6), 51000, "regular"),), ())},
)
E = [
    receipt(D(2026, 12, 31), 1000),
    receipt(D(2026, 12, 31), 1000, kind="extra"),
    line(D(2027, 1, 1), 51000),
]
eq(
    "one receipt read in two ways, and its line",
    orders(plan, E, state),
    {(((D(2027, 1, 1), 51000, "regular"),), ((D(2026, 12, 31), 50000, "extra"),))},
)
E = [
    receipt(D(2026, 12, 3), 470),
    receipt(D(2026, 12, 4), 470),
    line(D(2026, 12, 4), 24238),
    line(D(2026, 12, 9), 5160),
]
eq(
    "two mails, the line and another bill, any order",
    orders(lambda: plan(V, None, first=D(2026, 12, 3)), E, state),
    {(((D(2026, 12, 4), 24238, "regular"),), ((D(2026, 12, 9), 5160, "regular"),))},
)
s = plan()
[record(s, e) for e in (receipt(D(2026, 12, 3), 1000), line(D(2026, 12, 4), 50500))]
early = receipt(D(2026, 12, 30), 1000)
eq("next receipt four days early", record(s, early), OK)
eq(
    "and its line",
    (
        record(s, line(D(2027, 1, 1), 51000)),
        len(s.charges()),
        s.waiting(),
        month(s, 2027, 1, jan),
    ),
    (OK, 2, [], 51000),
)
eq("charged twice on the card", record(s, line(D(2026, 12, 7), 50500)), ASK)
eq("a second mail", record(s, receipt(D(2026, 12, 4), 1000)), REPEAT)
s = fresh(2)
more = line(D(2026, 12, 9), 5160)
record(s, line(D(2026, 12, 4), 24238))
eq("another bill", record(s, more), ASK)
eq("to check", to_check([s], today), [("AWS", "waits", 1)])
eq("read again", record(s, line(D(2026, 12, 9), 5160)), KNOWN)
eq(
    "added, and the answer sent twice",
    (decide(s, more, "add"), decide(s, more, "add"), len(s.charges())),
    (OK, "already decided", 4),
)
eq(
    "both in the estimate",
    s.expected(s.prices[0]),
    round_half_up((Fraction(1260) + Fraction(5160, 50)) / 3),
)
s = fresh(2)
more = line(D(2026, 12, 9), 5160)
record(s, line(D(2026, 12, 4), 24238))
record(s, more)
eq(
    "dismissed, then read again",
    (
        decide(s, more, "dismiss"),
        record(s, line(D(2026, 12, 9), 5160)),
        month(s, 2026, 12),
    ),
    ("dismissed", "removed before", 24238),
)
s = fresh(2)
more = receipt(D(2026, 12, 12), 520)
record(s, more)
old = s.records[2]
decide(s, more, "replace", old)
eq(
    "replaced, then the old receipt again",
    (month(s, 2026, 12), record(s, receipt(D(2026, 12, 3), 470)), month(s, 2026, 12)),
    (26000, "removed before", 26000),
)
eq("and its old line", record(s, line(D(2026, 12, 4), 23600)), ASK)
s = fresh(2)
far = line(D(2026, 12, 4), 26800)
record(s, far)
r = s.records[2]
eq(
    "the line is 14% off: the receipt waits",
    (s.waiting()[0].receipt is r, month(s, 2026, 12)),
    (True, 26800),
)
eq(
    "the owner says it is the same charge",
    (
        decide(s, r, "pair", far),
        month(s, 2026, 12),
        s.expected(s.prices[0]),
        len(s.charges()),
        s.waiting(),
    ),
    (OK, 26800, 420, 3, []),
)
s = fresh(2)
far = line(D(2026, 12, 4), 26800)
record(s, far)
r = s.records[2]
decide(s, r, "add")
RATES["USD"] = Fraction(53)
eq("kept apart when the rate would make them a pair", len(s.charges()), 4)
RATES["USD"] = Fraction(50)
s = plan(V, None, "TRY", D(2026, 12, 3))
eq(
    "two equal charges on one day",
    (
        record(s, line(D(2026, 12, 3), 50000), copies=2),
        len(s.charges()),
        len(s.waiting()),
    ),
    (ASK, 1, 1),
)
w = s.waiting()[0].line
decide(s, w, "add")
eq(
    "both count, also when read again",
    (
        month(s, 2026, 12),
        record(s, line(D(2026, 12, 3), 50000), copies=2),
        record(s, line(D(2026, 12, 3), 50000)),
        month(s, 2026, 12),
    ),
    (100000, KNOWN, KNOWN, 100000),
)
s = fresh(2)
remove(s.records[2])
eq(
    "undone, then the receipt and its line are read",
    (
        record(s, receipt(D(2026, 12, 3), 470)),
        record(s, line(D(2026, 12, 4), 24238)),
        month(s, 2026, 12),
    ),
    ("removed before", ASK, 0),
)
decide(s, s.records[2], "add")
eq("the owner brings it back", (month(s, 2026, 12), s.waiting()), (24238, []))
s = fresh(2)
remove(s.records[2])
eq(
    "undone, then a second mail",
    (record(s, receipt(D(2026, 12, 4), 470)), month(s, 2026, 12)),
    (ASK, 0),
)
s = plan(V, None, "TRY", D(2026, 12, 3))
record(s, receipt(D(2026, 12, 3), 10000, "TRY"))
record(s, receipt(D(2026, 12, 3), 50000, "TRY", "extra"))
eq(
    "setup fee on a variable plan",
    (s.monthly_estimate(today), month(s, 2026, 12)),
    (10000, 60000),
)
record(s, line(D(2026, 12, 5), 50000))
record(s, line(D(2026, 12, 5), 10000))
eq(
    "their lines pair",
    (len(s.charges()), len(s.waiting()), s.monthly_estimate(today)),
    (2, 0, 10000),
)
s = plan(F, 10000, "TRY", D(2026, 12, 1))
record(s, receipt(D(2026, 12, 1), 5000, "TRY", "extra"))
eq("setup fee on a fixed plan", month(s, 2026, 12), 15000)
s = plan(F, 10000, "TRY", D(2026, 12, 1))
fee = receipt(D(2026, 12, 1), 10000, "TRY", "extra")
eq(
    "a fee of the same amount on the same day waits",
    (
        record(s, receipt(D(2026, 12, 1), 10000, "TRY")),
        record(s, fee),
        month(s, 2026, 12),
        decide(s, fee, "add"),
        month(s, 2026, 12),
    ),
    (OK, ASK, 10000, OK, 20000),
)
eq(
    "in any order",
    len(
        orders(
            lambda: plan(F, 10000, "TRY", D(2026, 12, 1)),
            [
                receipt(D(2026, 12, 1), 10000, "TRY"),
                receipt(D(2026, 12, 1), 10000, "TRY", "extra"),
            ],
            state,
        )
    ),
    1,
)
s = plan(V, None, first=D(2026, 12, 3))
record(s, receipt(D(2026, 12, 3), 400))
record(s, line(D(2026, 12, 9), 26000, (400, "USD")))
eq("the statement prints the receipt's amount", len(s.charges()), 1)
s = plan(V, None, first=D(2026, 12, 3))
record(s, receipt(D(2026, 12, 3), 400))
record(s, line(D(2026, 12, 4), 20100, (402, "USD")))
eq("the statement prints another amount", len(s.waiting()), 1)
s = plan(V, None)
record(s, receipt(D(2026, 12, 5), 900))
late = receipt(D(2027, 1, 12), 700, billing_date=D(2026, 11, 3))
eq(
    "a retried payment for another month",
    (record(s, late), s.billing_date(s.charges()[-1])),
    (OK, D(2026, 11, 3)),
)
w = Subscription("weekly", [Price(D(2026, 12, 7), V, None, "TRY", "week")])
eq(
    "two weekly receipts of the same amount",
    (
        [record(w, receipt(D(2026, 12, n), 1000, "TRY")) for n in (7, 14)],
        [record(w, line(D(2026, 12, n), 1000)) for n in (9, 15)],
        len(w.charges()),
    ),
    ([OK, OK], [OK, OK], 2),
)
e = plan(V, None, first=D(2026, 12, 3))
record(e, receipt(D(2026, 12, 3), 1000, "EUR"))
record(e, line(D(2026, 12, 4), 59000))
eq("euro receipt for a dollar price", e.expected(e.prices[0]), 1180)
e = plan(V, None, first=D(2026, 12, 3))
record(e, line(D(2026, 12, 4), 59000, (1160, "USD")))
eq("the statement prints the price's currency", e.expected(e.prices[0]), 1160)

E = [
    receipt(D(2025, 12, 28), 1000),
    receipt(D(2026, 1, 2), 1000),
    line(D(2026, 1, 5), 50000),
]
eq(
    "the second mail is close enough to the line",
    orders(lambda: plan(V, None, first=D(2026, 1, 1)), E, state),
    {(((D(2026, 1, 5), 50000, "regular"),), ())},
)
s = plan(V, None, first=D(2026, 12, 3))
r1, x1, r2 = (
    receipt(D(2026, 12, 3), 1000),
    line(D(2026, 12, 4), 56000),
    receipt(D(2026, 12, 12), 1200),
)
[record(s, e) for e in (r1, x1, r2)]
eq(
    "a line has one partner",
    (
        decide(s, r1, "pair", x1),
        decide(s, r2, "pair", x1),
        month(s, 2026, 12),
        len(s.waiting()),
    ),
    (OK, "refused", 56000, 1),
)
eq(
    "two lines on one day: the lower one counts",
    orders(
        lambda: plan(V, None, "TRY", D(2026, 12, 3)),
        [line(D(2026, 12, 4), 12000), line(D(2026, 12, 4), 10000)],
        state,
    ),
    {(((D(2026, 12, 4), 10000, "regular"),), ((D(2026, 12, 4), 12000, "regular"),))},
)
for on, cost, waits in (
    (D(2026, 1, 12), (10000, 0), 0),  # January's payment, a week late
    (D(2026, 2, 3), (10000, 0), 1),
    (D(2026, 2, 5), (10000, 0), 1),
    (D(2026, 3, 9), (10000, 0), 1),
):
    s = plan(F, 10000, "TRY", D(2026, 1, 5))
    end(s, D(2026, 1, 20), D(2026, 2, 5))
    record(s, line(on, 10000))
    eq(
        f"ended on 5 February, charged on {on}",
        ((month(s, 2026, 1), month(s, 2026, 2)), len(s.waiting())),
        (cost, waits),
    )

# ending, notices, upcoming
s = plan(first=D(2026, 1, 5))
s.notice = 30
eq("30 days' notice: cancel by", s.cancel_by(today), D(2027, 1, 6))
eq("30 days' notice: ends", end(s, today), D(2027, 2, 5))
eq(
    "January is still charged",
    [r[0] for r in upcoming(s, today)],
    [D(2027, 1, 5), D(2027, 2, 5)],
)
s = plan(first=D(2025, 12, 10), unit="year")
s.notice = 7
record(s, receipt(D(2026, 11, 25), 1000))
eq(
    "already renewed early",
    (s.cancel_by(D(2026, 11, 26)), end(s, D(2026, 11, 26))),
    (D(2027, 12, 3), D(2027, 12, 10)),
)
s = plan(first=D(2027, 1, 5))
eq(
    "cancelled before its only first charge",
    (
        end(s, today),
        len(s.prices),
        s.billing_dates(D(2028, 1, 1)),
        s.monthly_estimate(D(2027, 1, 5)),
    ),
    (D(2027, 1, 5), 1, [], 0),
)
s = plan(first=D(2026, 9, 1), unit="day", count=180)
s.end_dates = [D(2027, 2, 28)]
eq(
    "prepaid plan keeps its end",
    (end(s, today), s.end_dates),
    (D(2027, 2, 28), [D(2027, 2, 28)]),
)
s = Subscription(
    "rise",
    [
        Price(D(2026, 1, 14), F, 100, "TRY", "month"),
        Price(D(2027, 6, 14), F, 200, "TRY", "month"),
    ],
    end_dates=[D(2027, 9, 14)],
)
remove_price(s, s.prices[1])
eq(
    "a called-off increase keeps the end",
    [d for d, _ in s.billing_dates(D(2028, 1, 1))][-1],
    D(2027, 8, 14),
)


def gap(**more):
    return Subscription(
        "gap",
        [
            Price(D(2027, 1, 5), F, 100, "TRY", "month"),
            Price(D(2027, 7, 5), F, 100, "TRY", "month", resumes=True),
        ],
        end_dates=[D(2027, 4, 5)],
        **more,
    )


def paid(s):
    return [d.month for d, _ in s.billing_dates(D(2027, 12, 31))]


s = gap()
remove_price(s, s.prices[1])
eq("a resumption that never happened leaves the gap", paid(s), [1, 2, 3])
eq(
    "a price change after the end is refused",
    (change_price(s, D(2027, 6, 5), amount=200), paid(s)),
    ("resume instead", [1, 2, 3]),
)
s = gap()
change_price(s, D(2027, 3, 5), amount=200)
eq(
    "a late price change stays before the gap",
    (
        paid(s),
        month(s, 2027, 3, D(2027, 8, 1)),
        month(s, 2027, 4, D(2027, 8, 1)),
        month(s, 2027, 7, D(2027, 8, 1)),
    ),
    ([1, 2, 3, 7, 8, 9, 10, 11, 12], 200, 0, 100),
)
s = gap()
eq(
    "in the gap",
    (
        s.status(D(2027, 6, 1)),
        s.monthly_estimate(D(2027, 6, 1)),
        [r[0] for r in upcoming(s, D(2027, 6, 10))],
    ),
    ("paused", 0, [D(2027, 7, 5)]),
)
end(s, D(2027, 6, 1))
eq(
    "the restart is cancelled in June",
    (paid(s), s.status(D(2027, 6, 1))),
    ([1, 2, 3], "ended"),
)
s = gap()
end(s, D(2027, 3, 10))
eq(
    "the restart is cancelled before the gap",
    (paid(s), s.status(D(2027, 3, 10))),
    ([1, 2, 3], "ending"),
)
s = gap()
eq(
    "it ended in May, not in April",
    (end(s, D(2027, 9, 1), D(2027, 5, 5)), paid(s)),
    (D(2027, 5, 5), [1, 2, 3, 4, 7, 8, 9, 10, 11, 12]),
)
s = Subscription(
    "late end",
    [
        Price(D(2027, 1, 5), F, 10000, "TRY", "month"),
        Price(D(2027, 6, 5), F, 12900, "TRY", "month"),
    ],
)
end(s, D(2027, 12, 20), D(2027, 4, 5))
eq(
    "found in December to have ended in April",
    (paid(s), s.status(D(2027, 12, 20))),
    ([1, 2, 3], "ended"),
)
s = gap()
change_price(s, D(2027, 9, 5), amount=120)
change_price(s, D(2027, 2, 5), amount=90)
end(s, D(2027, 12, 20), D(2027, 3, 5))
eq(
    "an earlier end leaves the real resumption",
    (paid(s), [p.amount for p in s.ordered()]),
    ([1, 2, 7, 8, 9, 10, 11, 12], [100, 90, 100, 120]),
)
s = gap()
change_price(s, D(2027, 9, 5), amount=120)
remove_price(s, s.ordered()[1])
eq("it resumed in September, not in July", paid(s), [1, 2, 3, 9, 10, 11, 12])
s = plan(first=D(2027, 1, 5))
end(s, today, D(2027, 1, 5))
eq("ended on the first charge date", s.billing_dates(D(2028, 1, 1)), [])
s = gap()
resume(s, D(2027, 4, 5))
eq("it never stopped in April", paid(s), list(range(1, 13)))
t = Subscription(
    "trial",
    [
        Price(today, F, 0, "USD", "month"),
        Price(D(2027, 1, 11), F, 2000, "USD", "month"),
    ],
)
eq("trial", t.monthly_estimate(today), 100000)
end(t, today, D(2027, 1, 11))
z = plan(F, 0, "GBP", D(2026, 12, 20))  # has no rate
eq("0 needs no rate", z.monthly_estimate(today), 0)
eq("trial cancelled", (t.monthly_estimate(today), t.ended(D(2027, 1, 11))), (0, True))
r = Subscription(
    "rise",
    [
        Price(D(2026, 10, 14), F, 22990, "TRY", "month"),
        Price(D(2027, 6, 14), F, 29990, "TRY", "month"),
    ],
)
end(r, today, D(2027, 3, 14))
eq(
    "cancelled before a rise",
    [x[0] for x in r.billing_dates(D(2028, 1, 1))][-1],
    D(2027, 2, 14),
)
eq(
    "quarterly is listed",
    [x[0] for x in upcoming(plan(first=D(2026, 12, 1), count=3), today)],
    [D(2027, 3, 1)],
)

s = Subscription(
    "switch",
    [
        Price(D(2025, 12, 5), F, 10000, "TRY", "month"),
        Price(D(2026, 12, 5), F, 100000, "TRY", "year"),
    ],
    notice=7,
)
record(s, receipt(D(2026, 11, 6), 10000, "TRY"))
eq(
    "monthly to yearly: a day late in November",
    (
        month(s, 2026, 11, D(2026, 11, 20)),
        s.cancel_by(D(2026, 11, 20)),
        month(s, 2026, 12, D(2026, 12, 20)),
    ),
    (10000, D(2026, 11, 28), 100000),
)
s = fresh()
x = line(D(2026, 12, 4), 24238)
record(s[2], x)
remove(x)
eq(
    "a statement line is undone: the receipt counts as before",
    (month(s, 2026, 12), estimate(s, today), s[2].waiting()),
    (114680, 84330, []),
)
s = plan(V, None, first=D(2026, 12, 3))
x, r = line(D(2026, 12, 4), 24238), receipt(D(2026, 12, 3), 470)
record(s, x)
record(s, r)
remove(r)
eq(
    "a receipt is undone: the line counts as before",
    (month(s, 2026, 12), s.waiting()),
    (24238, []),
)
t = Subscription(
    "trial",
    [
        Price(today, F, 0, "USD", "month"),
        Price(D(2027, 1, 11), F, 2000, "USD", "month"),
    ],
)
end(t, today, D(2027, 1, 11))
resume(t, D(2027, 1, 2))
eq(
    "a cancelled trial is resumed",
    (t.monthly_estimate(today), month(t, 2027, 1, D(2027, 1, 20))),
    (100000, 100000),
)
record(t, receipt(D(2027, 1, 11), 2000))
eq("and charged", (month(t, 2027, 1, D(2027, 1, 20)), t.waiting()), (100000, []))


def trial(days):
    return Subscription(
        "trial",
        [
            Price(D(2027, 3, 13) - day(days), F, 0, "USD", "month"),
            Price(D(2027, 3, 13), F, 2000, "USD", "month"),
        ],
    )


for days in (7, 30, 90):
    s = trial(days)
    record(s, receipt(D(2027, 3, 12), 2000))
    eq(
        f"first payment a day before a {days}-day trial ends",
        month(s, 2027, 3, D(2027, 4, 1)),
        100000,
    )
    s = trial(days)
    eq("cancelled on its first day", end(s, D(2027, 3, 13) - day(days)), D(2027, 3, 13))
    eq("and charged anyway", record(s, receipt(D(2027, 3, 13), 2000)), ASK)
s = plan(F, 0, "TRY")
eq("a free plan ends today", (end(s, today), s.ended(today)), (today, True))
s = gap()
end(s, D(2027, 3, 10), D(2027, 5, 5))
eq(
    "another end date keeps the planned restart",
    paid(s),
    [1, 2, 3, 4, 7, 8, 9, 10, 11, 12],
)
s = plan(V, None, "TRY", D(2026, 12, 3))
record(s, receipt(D(2026, 12, 3), 10000, "TRY"))
record(s, line(D(2026, 12, 4), 10500))
eq(
    "a lira receipt has to agree exactly",
    (month(s, 2026, 12), len(s.waiting())),
    (10500, 1),
)
s = plan(V, None, "TRY", D(2026, 12, 3))
record(s, receipt(D(2026, 12, 9), 5000, "TRY", "refund"), copies=2)
eq("two equal refunds", (len(s.charges()), len(s.waiting())), (1, 1))

# dates, answers and removals that depend on each other
for seen in (4, 7):
    s = plan(V, None, "TRY", D(2026, 12, 1))
    r = receipt(D(2026, 12, 5), 1000, "TRY", "extra")
    x = line(D(2026, 12, 6), 1200, kind="extra")
    record(s, r)
    record(s, x)
    decide(s, r, "pair", x)
    mail = receipt(D(2026, 12, seen), 1000, "TRY", "extra")
    eq("another mail about a confirmed pair", record(s, mail), REPEAT)
    eq("the pair keeps its repeat", (month(s, 2026, 12), s.charges()[0].repeats), (1200, (mail,)))
    decide(s, mail, "add")
    eq("the owner counts it separately", month(s, 2026, 12), 2200)
s = plan(F, 0, "TRY", D(2026, 12, 1))
r, x = receipt(D(2026, 12, 5), 1000, "TRY"), line(D(2026, 12, 6), 1200)
record(s, r)
record(s, x)
decide(s, x, "pair", r)
eq("a pair confirmed from the statement", record(s, receipt(D(2026, 12, 4), 1000, "TRY")), REPEAT)
eq("the statement still counts", month(s, 2026, 12), 1200)
w = Subscription("weekly", [Price(D(2026, 3, 2), F, 10000, "TRY", "week")])
for e in (receipt(D(2026, 4, 1), 10000, "TRY"), line(D(2026, 4, 3), 10000)):
    record(w, e)
    eq("the receipt says which week", w.settled(), {D(2026, 3, 30)})
s = plan(V, None, first=D(2026, 12, 3))
r, x = receipt(D(2026, 12, 3), 1000), line(D(2026, 12, 4), 56000)
record(s, r)
record(s, x)
decide(s, r, "pair", x)
correct(s, x, amount=57000)
eq("a corrected line stays paired", (month(s, 2026, 12), s.waiting()), (57000, []))
s = plan(V, None, first=D(2026, 10, 3))
r = receipt(D(2026, 12, 31), 470)
record(s, r)
r = correct(s, correct(s, r, on=D(2027, 1, 1)), on=D(2027, 1, 2))
eq(
    "a charge corrected twice still counts",
    (month(s, 2027, 1, jan), s.waiting()),
    (23500, []),
)
for amount, answer in ((2000, ASK), (0, OK)):
    s = Subscription(
        "trial",
        [
            Price(today, F, 0, "USD", "month"),
            Price(D(2027, 1, 11), F, 2000, "USD", "month"),
        ],
    )
    eq(
        f"{amount} charged at the start of a trial",
        (record(s, receipt(D(2027, 1, 2), amount)), month(s, 2027, 1, D(2027, 1, 31))),
        (answer, 100000),
    )
s = plan(V, None, first=D(2026, 12, 3))
[
    record(s, e)
    for e in (
        receipt(D(2026, 12, 3), 470),
        receipt(D(2026, 12, 4), 470),
        line(D(2026, 12, 4), 24238),
    )
]
remove_charges(s, *s.charges()[0].records())
eq("a removed charge takes its repeats along", (s.charges(), s.waiting()), ([], []))
s = plan(F, 10000, "TRY", D(2026, 9, 3))
record(s, receipt(D(2026, 11, 26), 10000, "TRY", billing_date=D(2026, 11, 3)))
eq("paid for 3 November", month(s, 2026, 11), 10000)
eq(
    "the billing day is corrected",
    move_price(s, s.prices[0], D(2026, 9, 5)),
    "corrected",
)
eq("and it is still paid", month(s, 2026, 11), 10000)
for kind, cost in (("regular", 24238), ("refund", -24238)):
    eq(
        f"one {kind} line read with two printed amounts, any order",
        orders(
            lambda: plan(V, None, first=D(2026, 12, 3)),
            [line(D(2026, 12, 4), 24238, (n, "USD"), kind) for n in (470, 407)]
            + [line(D(2026, 12, 4), 24238, None, kind)],
            lambda s: (month(s, 2026, 12), len(s.waiting()), len(s.records)),
        ),
        {(cost, 1, 2)},
    )
s = plan(V, None, "TRY", D(2026, 10, 1))
s.prices.append(Price(D(2027, 1, 1), F, 90000, "TRY", "month"))
[record(s, receipt(D(2026, m, 1), 10000, "TRY")) for m in (10, 11, 12)]
record(s, receipt(D(2026, 12, 28), 90000, "TRY"))
eq("the next price paid early", s.monthly_estimate(D(2026, 12, 30)), 10000)

# prices and end dates
s = plan(F, 1000, "TRY", D(2026, 11, 20))
s.prices.append(Price(jan, F, 1000, "TRY", "month"))
change_price(s, D(2027, 1, 1), amount=1200)
eq("one charge on the new billing day", month(s, 2027, 1, D(2027, 2, 1)), 1200)
s = plan(F, 0, "TRY", D(2026, 12, 15))
s.prices.append(Price(D(2027, 2, 28), F, 1000, "TRY", "month", day=31))
change_price(s, D(2027, 1, 1), amount=1200)
eq(
    "a change during a trial keeps the paid price's billing day",
    [(on, p.amount) for on, p in s.due(D(2027, 3, 31)) if on > today],
    [(D(2027, 2, 28), 1200), (D(2027, 3, 31), 1200)],
)
s = plan(F, 1000, "TRY", D(2026, 11, 20))
s.prices.append(Price(jan, F, 1000, "USD", "month"))
change_price(s, D(2027, 1, 1), amount=1200)
eq("the planned currency stays", month(s, 2027, 1, D(2027, 2, 1)), 60000)
s = plan(F, 10000, "TRY", D(2026, 1, 14))
s.end_dates = [D(2026, 4, 10)]
eq(
    "a change that would start after the end",
    (change_price(s, D(2026, 4, 1), amount=15000), len(s.prices)),
    ("resume instead", 1),
)
s = gap()
eq(
    "a restart moved before the end",
    (move_price(s, s.prices[1], D(2027, 3, 5)), paid(s)),
    ("resume instead", [1, 2, 3, 7, 8, 9, 10, 11, 12]),
)
s = plan(F, 10000, "TRY", D(2026, 6, 5))
change_price(s, D(2026, 2, 1), amount=8000)
eq(
    "an older price is added",
    ([p.first for p in s.ordered()], month(s, 2026, 2), month(s, 2026, 6)),
    ([D(2026, 2, 5), D(2026, 6, 5)], 8000, 10000),
)
s = plan(F, 10000, "TRY", D(2026, 1, 5))
change_price(s, D(2026, 10, 5), amount=20000)
end(s, D(2026, 2, 20), D(2026, 3, 5))
resume(s, D(2026, 7, 5), amount=13000)
eq(
    "an increase planned before the end doesn't come back",
    [month(s, 2026, m) for m in (2, 3, 6, 7, 10, 12)],
    [10000, 0, 0, 13000, 13000, 13000],
)
s = Subscription(
    "gap",
    [
        Price(D(2027, 1, 5), F, 100, "TRY", "month"),
        Price(D(2027, 7, 5), F, 100, "TRY", "month", resumes=True),
    ],
    end_dates=[D(2027, 5, 5)],
)
end(s, D(2027, 2, 10))
eq(
    "only the restart is cancelled",
    (paid(s), s.status(D(2027, 2, 10))),
    ([1, 2, 3, 4], "ending"),
)
resume(s, D(2027, 6, 1))
eq(
    "resumed before the cancelled restart",
    paid(s),
    [1, 2, 3, 4, 6, 7, 8, 9, 10, 11, 12],
)
s = gap()
change_price(s, D(2027, 12, 5), amount=300)
end(s, D(2027, 8, 20), D(2027, 9, 5))
remove_price(s, s.prices[1])
eq("the restart is removed, and its planned increase stays out", paid(s), [1, 2, 3])
s = Subscription(
    "planned switch",
    [
        Price(D(2026, 1, 15), F, 10000, "TRY", "month"),
        Price(D(2026, 4, 5), V, None, "TRY", "month"),
    ],
    end_dates=[D(2026, 3, 15)],
)
eq(
    "a switch that never happened makes no final bill",
    record(s, line(D(2026, 4, 5), 3000)),
    ASK,
)

for first, seen in (
    (D(2026, 1, 20), D(2026, 1, 20)),  # 5 January failed and was taken on the 20th
    (D(2026, 2, 1), D(2026, 1, 5)),
):
    s = plan(F, 9990, "TRY", D(2025, 6, 5))
    record(s, receipt(seen, 9990, "TRY"))
    change_price(s, first, move=True)
    eq(
        f"the billing day moves to {first}",
        [month(s, 2026, m, D(2026, 2, 28)) for m in (1, 2)],
        [9990, 9990],
    )
for first, on, months in (
    (D(2026, 2, 1), None, [9990, 9990]),  # four days earlier: 5 January was taken
    (D(2026, 1, 20), D(2026, 1, 9), [9990, 9990]),  # paid early for the 20th
    (D(2026, 1, 25), None, [19980, 9990]),  # further away: record 0 if it wasn't taken
):
    s = plan(F, 9990, "TRY", D(2025, 6, 5))
    if on:
        record(s, receipt(on, 9990, "TRY"))
    change_price(s, first, move=True)
    eq(
        f"the billing day moves to {first}, paid on {on}",
        [month(s, 2026, m, D(2026, 2, 28)) for m in (1, 2)],
        months,
    )
s = plan(F, 9990, "TRY", D(2025, 6, 5))
record(s, receipt(D(2026, 12, 27), 9990, "TRY"))  # early for 5 January
for first, months in ((D(2027, 1, 20), [19980, 0, 9990]), (D(2027, 2, 1), [19980, 0, 0])):
    change_price(s, first, move=True)
    eq(
        f"a payment near the old date belongs to {first}",
        (
            [month(s, y, m, D(2027, 2, 28)) for y, m in ((2026, 12), (2027, 1), (2027, 2))],
            s.settled(),
        ),
        (months, {first}),
    )
s = plan(F, 9990, "TRY", D(2025, 6, 5))
record(s, receipt(D(2027, 1, 5), 0, "TRY"))
change_price(s, D(2027, 1, 20), move=True)
eq("nothing was taken on the old day", month(s, 2027, 1, D(2027, 2, 1)), 9990)
s = plan(V, None, "TRY", D(2026, 10, 20))
for entry in (receipt(D(2026, 11, 20), 10000, "TRY"), receipt(D(2026, 12, 20), 0, "TRY")):
    record(s, entry)
change_price(s, D(2027, 1, 3), move=True)
eq("a 0 on a date that moved is no bill", s.monthly_estimate(today), 10000)
s = plan(F, 9990, "TRY", D(2025, 6, 5))
end(s, today, D(2027, 3, 5))
change_price(s, D(2027, 1, 5), amount=11990)
eq("a new price before the end", (s.status(today), s.end_date(today)), ("ending", D(2027, 3, 5)))
resume(s, D(2027, 5, 5))
eq("and a planned restart after it", s.status(today), "active")
s = plan(F, 10000, "TRY", D(2026, 1, 1))
change_price(s, D(2026, 6, 1), amount=20000)
end(s, today, D(2026, 4, 1))
eq(
    "removing the only price that applied can't start an ended plan again",
    (remove_price(s, s.ordered()[0]), s.status(today), month(s, 2026, 3), month(s, 2026, 7)),
    ("refused", "ended", 10000, 0),
)
s = plan(F, 10000, "TRY", D(2026, 1, 5))
change_price(s, D(2026, 9, 5), amount=20000)
change_price(s, D(2027, 3, 5), amount=30000)
end(s, today, D(2026, 3, 5))
resume(s, D(2026, 6, 5), today)
eq(
    "a pause added to the past keeps the price that came after it, not the one still planned",
    ([month(s, 2026, m) for m in (2, 3, 5, 6, 8, 9, 12)], [p.amount for p in s.ordered()]),
    ([10000, 0, 0, 10000, 10000, 20000, 20000], [10000, 10000, 20000]),
)
s = plan(F, 10000, "TRY", D(2026, 1, 5))
end(s, today, D(2026, 3, 5))
resume(s, D(2027, 2, 5))
eq("a planned restart whose earlier period goes", remove_price(s, s.ordered()[0]), "removed")
eq("starts then, without a pause before it", (s.status(today), s.end_dates), ("active", []))
end(s, today)
eq("and can be called off", (s.status(today), len(s.prices), s.due(D(2028, 1, 1))), ("ended", 1, []))
s = plan(V, None, "TRY", D(2026, 12, 1))
r, x = receipt(D(2026, 12, 1), 10000, "TRY"), line(D(2026, 12, 2), 12000)
record(s, r)
record(s, x)
decide(s, r, "pair", x)
correct(s, r, amount=9000)
eq("one line has one partner", (decide(s, r, "add"), month(s, 2026, 12)), ("counted", 22000))
s = plan(V, None, "TRY", D(2026, 12, 1))
r, x = receipt(D(2026, 12, 1), 10000, "TRY"), receipt(D(2026, 12, 3), 12000, "TRY")
record(s, r)
record(s, x)
x = correct(s, x, source="statement")
eq("the owner pairs them", decide(s, r, "pair", x), "counted")
remove(r)
correct(s, x, source="receipt")
decide(s, r, "add")
eq(
    "a pair is one receipt and one line, whatever was answered before",
    (sorted((c.receipt.amount, c.line) for c in s.charges()), month(s, 2026, 12)),
    ([(10000, None), (12000, None)], 22000),
)
s = plan(F, 10000, "TRY", D(2026, 12, 1))
r = receipt(D(2026, 12, 1), 10000, "TRY", "extra")
for entry in (receipt(D(2026, 12, 1), 10000, "TRY"), r, receipt(D(2026, 12, 2), 10000, "TRY", "extra")):
    record(s, entry)
eq("read as regular and extra", (month(s, 2026, 12), len(s.waiting())), (10000, 1))
decide(s, r, "dismiss")
eq("its second mail goes with it", (month(s, 2026, 12), len(s.waiting())), (10000, 0))
s = plan(amount=10000, cur="TRY", first=D(2026, 1, 24))
for entry in (
    line(D(2026, 1, 28), 10000),
    receipt(D(2026, 1, 29), 10000, "TRY", "extra"),
    line(D(2026, 1, 31), 10000, kind="extra"),
):
    record(s, entry)
eq("an extra of the same amount right after", month(s, 2026, 1, D(2026, 2, 1)), 20000)
s = plan(V, None, "TRY", D(2026, 12, 3))
r, x = receipt(D(2026, 12, 3), 1000, "USD"), line(D(2026, 12, 4), 50000, (2000, "USD"))
record(s, x)
record(s, r)
correct(s, x, original=None)
eq("a wrong printed amount is taken out", (month(s, 2026, 12), len(s.charges())), (50000, 1))
eq(
    "and stays out when the statement is read again",
    (record(s, line(D(2026, 12, 4), 50000, (2000, "USD"))), len(s.charges()), s.waiting()),
    (KNOWN, 1, []),
)
s = plan(F, 9990, "TRY", D(2025, 6, 5))
change_price(s, D(2026, 3, 20), move=True)
eq(
    "nothing is due on the old day before a planned move",
    [r[0] for r in upcoming(s, D(2026, 2, 10), 60)],
    [D(2026, 3, 20)],
)
s = fresh(1)
end(s, today)
resume(s, today)
resume(s, today)
eq("resumed twice", (month(s, 2026, 12), len(s.prices), s.end_dates), (28990, 2, []))

s = plan(amount=100, cur="TRY", first=D(2026, 1, 5))
change_price(s, D(2026, 6, 5), amount=200)
end(s, today, D(2026, 4, 5))
resume(s, today)
eq("an increase that never applied isn't the price to resume at", s.ordered()[-1].amount, 100)
s = plan(amount=100, cur="TRY", first=D(2026, 1, 5))
end(s, today, D(2027, 2, 5))
resume(s, D(2027, 5, 5))
eq("calling off a restart keeps the end date", end(s, today), D(2027, 2, 5))
resume(s, today)
eq("and a resumption then takes it back", (s.status(today), s.end_dates), ("active", []))

s = plan(amount=100, cur="TRY", first=D(2026, 1, 5), notice=30)
end(s, today, D(2026, 10, 5))
resume(s, D(2027, 1, 5))
eq("a restart is called off whatever the notice", end(s, today), D(2026, 10, 5))
eq("and nothing is charged any more", s.open_dates(today), [])
s = plan(amount=100, cur="TRY", first=D(2026, 1, 5))
end(s, today, D(2026, 4, 5))
resume(s, D(2026, 6, 5))
end(s, today, D(2026, 9, 5))
resume(s, D(2026, 6, 5))
eq("a resumption said again", (s.status(today), s.end_dates[-1]), ("ended", D(2026, 9, 5)))
s = plan(amount=1000, cur="TRY", first=D(2017, 1, 20), unit="year", count=10, notice=30)
eq("ten years with a notice", end(s, today), D(2037, 1, 20))
eq("still charged before", [on for on, _ in s.open_dates(today)], [D(2027, 1, 20)])
s = fresh(2)
record(s, line(D(2026, 12, 10), 1000, kind="refund"))
old = s.records[-1]
correct(s, correct(s, old, amount=1200), amount=1000)
record(s, line(D(2026, 12, 10), 1000, kind="refund"), 2)
eq("two refunds, one corrected twice", len([r for r in s.records if r.refund() and not r.removed]), 2)

s = plan(first=D(2025, 12, 10), unit="year")
change_price(s, D(2026, 12, 10), amount=1200)
record(s, receipt(D(2026, 11, 25), 1200))
eq("the new price is paid early", to_check([s], D(2026, 11, 28)), [])

# to check
n = fresh()
record(n[0], receipt(D(2026, 12, 5), 11990, "TRY"))
eq("differs", to_check(n, today), [("Spotify", "differs", "2026-12-05")])
z = copy.deepcopy(n)
z[0].records[0].amount = 0
eq("a free month is no difference", to_check(z, today), [])
record(z[0], receipt(D(2026, 11, 5), 11990, "TRY"))
eq("and hides no earlier one", to_check(z, today), [("Spotify", "differs", "2026-11-05")])
k = copy.deepcopy(n)
k[0].records[0].keep_price = True
eq("price kept", to_check(k, today), [])
change_price(n[0], D(2026, 12, 5), amount=11990)
eq("price changed", to_check(n, today), [])
f = fresh()
record(f[3], line(D(2026, 12, 11), 54200))
eq("card rate is not a difference", to_check(f, today), [])
g = plan(V, None, first=D(2026, 9, 3))
record(g, receipt(D(2026, 9, 3), 400))
record(g, receipt(D(2026, 10, 3), 400))
end(g, D(2026, 11, 20), D(2026, 12, 3))
eq(
    "ended plan keeps its missing bill",
    (g.ended(today), to_check([g], today)),
    (True, [("x", "missing", ["2026-11-03"])]),
)
eq(
    "final usage bill after the end",
    (record(g, receipt(D(2026, 12, 3), 120)), to_check([g], today)),
    (OK, [("x", "missing", ["2026-11-03"])]),
)
m = fresh()
m[2].records.pop()
eq(
    "missing after 10 days",
    (to_check(m, D(2026, 12, 12)), to_check(m, D(2026, 12, 13))),
    ([], [("AWS", "missing", ["2026-12-03"])]),
)
for s in m:
    s.paid_with = "Main card"
eq(
    "card 60 and 61 days before",
    [
        len(to_check(m[:2], today, {"Main card": e}))
        for e in (D(2027, 2, 26), D(2027, 2, 27))
    ],
    [1, 0],
)

# dates and currencies
eq(
    "29 February",
    [Price(D(2028, 2, 29), F, 1, "TRY", "year").at(i).isoformat() for i in range(5)],
    ["2028-02-29", "2029-02-28", "2030-02-28", "2031-02-28", "2032-02-29"],
)
eq(
    "31st added in February",
    [
        Price(D(2027, 2, 28), F, 1, "TRY", "month", day=31).at(i).isoformat()
        for i in range(3)
    ],
    ["2027-02-28", "2027-03-31", "2027-04-30"],
)
s = plan(F, 9990, "TRY", D(2026, 6, 5))
[record(s, receipt(D(2026, m, 1), 9990, "TRY")) for m in (10, 11, 12)]
eq(
    "entered as the 5th, billed on the 1st",
    [month(s, 2026, m) for m in (10, 11, 12)],
    [9990, 9990, 9990],
)
s = plan(first=D(2025, 12, 10), unit="year")
record(s, receipt(D(2026, 11, 25), 1000))
eq("yearly taken early", (month(s, 2026, 11), month(s, 2026, 12)), (50000, 0))
s = plan(first=D(2025, 12, 10), unit="year")
record(s, receipt(D(2026, 7, 1), 500))
eq(
    "a charge in July on a plan that bills in December waits",
    (month(s, 2026, 7), month(s, 2026, 12), len(s.waiting())),
    (0, 50000, 1),
)
decide(s, s.records[0], "add")
eq(
    "and counts once the owner adds it",
    (month(s, 2026, 7), month(s, 2026, 12)),
    (25000, 50000),
)
v = fresh(4)
record(v, receipt(D(2027, 1, 11), 9600))
eq(
    "two-yearly plan renewed 40 days early",
    (
        month(v, 2027, 1, D(2027, 3, 1)),
        month(v, 2027, 2, D(2027, 3, 1)),
        [r[0] for r in upcoming(v, D(2027, 1, 12))],
    ),
    (480000, 0, [D(2029, 2, 20)]),
)
s = plan(F, 30000, "TRY", D(2026, 9, 1), count=3)
record(s, receipt(D(2026, 11, 19), 30000, "TRY"))
eq("quarterly, 12 days early", (month(s, 2026, 11), month(s, 2026, 12)), (30000, 0))
s = plan(first=D(2025, 12, 10), unit="year")
record(s, receipt(D(2027, 1, 20), 1000))
eq(
    "yearly paid 41 days late",
    (month(s, 2026, 12, D(2027, 2, 1)), month(s, 2027, 1, D(2027, 2, 1))),
    (0, 50000),
)
s = plan(V, None, "TRY", D(2026, 12, 3))
seat = receipt(D(2026, 12, 6), 500, "TRY")
record(s, receipt(D(2026, 12, 3), 500, "TRY"))
eq(
    "a second seat billed three days later",
    (record(s, seat), decide(s, seat, "add"), month(s, 2026, 12)),
    (REPEAT, OK, 1000),
)
eq("1.000 JPY at 0,25", Charge(receipt(today, 1000, "JPY"), None).cost(), 25000)
s = plan(F, 100000, "TRY", D(2026, 12, 9))
record(s, line(D(2026, 12, 9), 101500))
eq(
    "dollar receipt for a lira price",
    (
        record(s, receipt(D(2026, 12, 9), 2000)),
        s.monthly_estimate(today),
        len(s.charges()),
    ),
    (OK, 100000, 1),
)
s = plan(F, 9990, "TRY", D(2026, 11, 5))
record(s, receipt(D(2026, 12, 5), 0, "TRY"))
eq("free month", month(s, 2026, 12), 0)
n = fresh(1)
change_price(n, D(2027, 1, 1), amount=30990)
eq("goes up in January", n.ordered()[-1].first, D(2027, 1, 14))

w = Subscription("weekly", [Price(D(2026, 12, 7), V, None, "TRY", "week")])
[record(w, receipt(D(2026, 12, n), 1000, "TRY")) for n in (7, 10, 13, 14)]
eq(
    "weekly plans have no repeats",
    (len(w.charges()), len(w.waiting()), len(w.sorted_out()[2])),
    (2, 2, 0),
)
w = Subscription("weekly", [Price(D(2026, 12, 7), V, None, "TRY", "week")])
[record(w, receipt(D(2026, 12, n), 1000, "TRY")) for n in (8, 14)]
eq("two weekly bills", len(w.charges()), 2)
eq(
    "a refund line read with and without its printed amount",
    orders(
        lambda: plan(V, None),
        [
            line(D(2026, 12, 21), 26800, (522, "USD"), "refund"),
            line(D(2026, 12, 21), 26800, None, "refund"),
        ],
        lambda s: (month(s, 2026, 12), s.charges()[0].line.original),
    ),
    {(-26800, (522, "USD"))},
)
s = plan(V, None, first=D(2026, 10, 3))
r = receipt(D(2026, 12, 31), 470)
record(s, r)
correct(s, r, on=D(2027, 1, 1))
eq(
    "a corrected date still counts",
    (month(s, 2027, 1, jan), s.waiting(), record(s, receipt(D(2026, 12, 31), 470))),
    (23500, [], "removed before"),
)
s = gap()
change_price(s, D(2027, 3, 5), amount=120)
s.ordered()[1].first = D(2027, 5, 5)
eq("a price moved into the pause", paid(s), [1, 2, 3, 7, 8, 9, 10, 11, 12])

# Random orders. The result, what waits included, must not depend on the order.

seed, runs = (int(a) for a in (sys.argv[1:] or ["11", "100"])[:2])
rng, total = random.Random(seed), 0
for n in range(runs):
    usd, count, kind, unit = (
        rng.random() < 0.7,
        rng.choice([1, 1, 3, 12]),
        rng.choice([F, V]),
        "week" if rng.random() < 0.1 else "month",
    )
    base = Subscription(
        "x",
        [
            Price(
                D(2026, rng.randint(1, 12), rng.randint(1, 28)),
                kind,
                1000,
                "USD" if usd else "TRY",
                unit,
                count,
            )
        ],
    )
    odd, entries, real, made, cur = (
        rng.random() < 0.5,
        [],
        0,
        0,
        "USD" if usd else "TRY",
    )
    for on, _p in base.billing_dates(today - day(10))[-3:]:
        for _again in range(2 if odd and rng.random() < 0.25 else 1):
            kinds = (
                rng.choice(["regular"] * 6 + ["refund", "extra"]) if odd else "regular"
            )
            amount = rng.choice([1000, 1040, rng.randint(200, 3000)])
            paid = on + day(rng.randint(-6 if odd else 0 if unit == "week" else -3, 2))
            posted = paid + day(rng.randint(0, 1 if unit == "week" else 3))
            lira = (
                round_half_up(
                    Fraction(amount * 50)
                    * Fraction(rng.randint(90 if odd else 97, 118 if odd else 106), 100)
                )
                if usd
                else amount
            )
            entries += [receipt(paid, amount, cur, kinds)] * (
                rng.random() < 0.9 or not odd
            ) + [
                line(
                    posted,
                    lira,
                    (amount, "USD") if usd and rng.random() < 0.3 else None,
                    "refund" if kinds == "refund" else "regular",
                )
            ] * (rng.random() < 0.9 or not odd)
            if odd and rng.random() < 0.2 and kinds != "refund" and unit != "week":
                entries.append(
                    receipt(paid + day(rng.randint(1, 5)), amount, cur, kinds)
                )
            real += (
                0
                if kinds == "refund"
                else max(lira, round_half_up(Fraction(amount) * (50 if usd else 1)))
            )
            made += kinds != "refund"
    outcomes = set()
    for order in [entries, entries[::-1]] + [
        rng.sample(entries, len(entries)) for _ in range(4)
    ]:
        s = copy.deepcopy(base)
        [record(s, copy.copy(e)) for e in order]
        total += 1
        once = state(s)
        assert (
            all(record(s, copy.copy(e)) in (KNOWN,) for e in entries)
            and state(s) == once
        ), (
            base,
            order,
        )
        bills = [x.cost() for x in s.charges() if x.kind != "refund"]
        assert len(bills) <= made and sum(bills) <= real * 1.1, (
            "more than was charged",
            seed,
            n,
        )
        outcomes.add(once)
    assert len(outcomes) == 1, ("order matters", seed, n)
    assert odd or not s.waiting(), (
        "charges on time have nothing waiting",
        base,
        entries,
    )

# Known real charges, some of them seen in a receipt, on a statement or in both. No month may
# differ from what was really charged unless something waits.


def history(what):
    """A subscription and its real charges: when, how much, whether the app can have seen them."""
    first, cur = (
        D(2026, rng.randint(1, 6), rng.randint(1, 28)),
        rng.choice(["TRY", "USD"]),
    )
    s, back = (
        Subscription(
            "x", [Price(first, F, 10000, cur, "week" if what == "weekly" else "month")]
        ),
        day(rng.randint(1, 100)),
    )
    at = s.prices[0].at(rng.randint(2, 6))
    if "trial" in what:
        s.prices.insert(
            0, Price(first - day(rng.choice([7, 14, 30, 60])), F, 0, cur, "month")
        )
        s.end_dates = [first] if "charged" in what else []
    elif what == "price change":
        change_price(s, at, amount=13000)
    elif what == "pause":
        s.end_dates = [at]
        s.prices.append(Price(at + back, F, 10000, cur, "month", resumes=True))
    elif what == "to yearly":
        s.prices.append(Price(at, F, 100000, cur, "year"))
    elif what == "day moved":
        change_price(s, at + day(rng.randint(4, 26)), move=True)
    elif what == "ended, charged again":
        s.end_dates = [at]
    real = [
        (
            on,
            on + day(rng.randint(-1, 3) if what != "weekly" else rng.randint(0, 1)),
            p.amount,
        )
        for on, p in s.due(jan)
        if p.amount
    ]
    if what == "charged twice":
        on = rng.choice(real)[1]
        real = [(d, at, n) for d, at, n in real if at != on] + [(None, on, 10000)]
        real.append((None, on + day(rng.randint(1, 5)), 10000))
    if "charged" in what and s.end_dates:
        real.append((None, s.end_dates[0] + day(rng.randint(0, 3)), 10000))
    return s, cur, real


HISTORIES = {  # what happens, and whether it has to wait
    "trial": False,
    "cancelled trial, charged": True,
    "price change": False,
    "to yearly": False,
    "pause": None,
    "ended, charged again": True,
    "charged twice": True,
    "weekly": False,
    "day moved": False,
}
for n in range(runs * 4):
    what = rng.choice(list(HISTORIES))
    s, cur, real = history(what)
    shown, truth, whole = {}, {}, 50 if cur == "USD" else 1
    for due, on, amount in real:
        seen = rng.choice(["both", "line"] + ["receipt", "none"] * bool(due))
        lira = round_half_up(
            Fraction(amount * whole * rng.randint(100, 104 if whole > 1 else 100), 100)
        )
        posted = on + day(rng.randint(0, 2))
        if seen in ("both", "receipt"):
            s.records.append(receipt(on, amount, cur))
        if seen in ("both", "line"):
            s.records.append(line(posted, lira))
        when, cost = {
            "none": (due, amount * whole),
            "receipt": (on, amount * whole),
        }.get(seen, (posted, lira))
        truth[when.year, when.month] = truth.get((when.year, when.month), 0) + cost
    waiting = bool(s.waiting())
    for on, cost, _ in s.timeline(jan)[0]:
        if cost:
            shown[on.year, on.month] = shown.get((on.year, on.month), 0) + cost
    assert waiting or shown == truth, (
        "a month is wrong and nothing waits",
        what,
        s,
        real,
    )
    assert HISTORIES[what] in (None, waiting), ("waits", waiting, what, s, real)
# Cancelling, resuming and removing prices: nothing may add a charge inside a gap or after an end.
for n in range(runs * 4):
    s = plan(
        F,
        100,
        "TRY",
        D(2026, rng.randint(1, 12), rng.randint(1, 28)),
        rng.choice(["month", "month", "year", "week"]),
    )
    now = D(2026, 6, 1)
    s.notice = rng.choice([None, 7, 30])
    for _step in range(rng.randint(1, 5)):
        now += day(rng.randint(5, 90))
        far = now + day(1500)
        was = {d for d, _ in s.billing_dates(far)}
        what = rng.choice(["end", "end", "resume", "change", "remove"])
        if what == "end":
            on = end(s, now)
            after = {d for d, _ in s.billing_dates(far)}
            assert (
                after <= was
                and (on is None or max(after, default=D(2000, 1, 1)) < on)
                and {d for d in was if d <= now} == {d for d in after if d <= now}
            ), ("cancelling added or dropped a past charge", seed, n)
        elif what == "resume" and s.status(now) in ("ended", "ending"):
            resume(s, now)
        elif (
            what == "change"
            and s.status(now) == "active"
            and s.running(now)
            and not s.end_date(now)
        ):
            change_price(s, now + day(rng.randint(0, 200)), amount=rng.randint(50, 500))
        elif what == "remove" and len(s.prices) > 1:
            gone = rng.choice(s.ordered())
            place = s.ordered().index(gone)
            cut_short = place == 0 or s.stop(s.ordered()[place - 1])[1]
            remove_price(s, gone)
            after = {d for d, _ in s.billing_dates(far)}
            if cut_short:
                assert after <= was, ("removing a price filled a gap", seed, n)
# A pause added to the past cuts out its own days only, whatever happened before and after it.
for n in range(runs * 4):
    now, unit = D(2026, 12, 28), rng.choice(["month", "month", "week", "year"])
    s = plan(F, 100, "TRY", D(2022, rng.randint(1, 12), rng.randint(1, 28)), unit)
    for _step in range(rng.randint(0, 3)):
        dates = [d for d, _ in s.billing_dates(now)]
        change_price(s, rng.choice(dates), amount=rng.randint(101, 900))
    if rng.random() < 0.5:
        dates = [d for d, _ in s.billing_dates(now)]
        end(s, now, rng.choice(dates[1:] or [now]))
    was = {d: p.amount for d, p in s.billing_dates(now)}
    runs_of = [[]]
    for d, p in s.billing_dates(now):
        if runs_of[-1] and p.amount != was[runs_of[-1][-1]]:
            runs_of.append([])
        runs_of[-1].append(d)
    same = rng.choice(runs_of)  # the gap lies within one price
    if len(same) < 3:
        continue
    low, high = sorted(rng.sample(range(1, len(same)), 2))
    first, back, last = same[low], same[high], list(s.end_dates)
    end(s, now, first)
    resume(s, back, now)
    for e in last:
        end(s, now, e)
    got = {d: p.amount for d, p in s.billing_dates(now)}
    want = {d: a for d, a in was.items() if not first <= d < back}
    assert got == want, ("a pause in the past changed other months", seed, n, first, back, last, s.prices, s.end_dates)
print(
    f"{done} figures and rules as designed. {total} random orders of receipts and statement lines: "
    "always the same result, never a charge too many, and reading them again changed nothing. "
    f"{runs * 4} histories of real charges: no month was wrong unless something waited. "
    f"{runs * 4} histories of cancelling, resuming and price changes: no charge in a pause or after an end."
)
