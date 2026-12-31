import assert from "node:assert/strict";
import { test } from "node:test";
import { editable, formatMinor, formatMoney, parseAmount, wholeLira } from "../src/data/amounts.ts";
import { axisTicks, estimate, firstMonth, isDue, matching, monthTotals } from "../src/data/costs.ts";
import { addMonths, dayNumber, distance, isLastOfMonth, longDate, nearDate, shortDate, timeText } from "../src/data/dates.ts";
import { edited } from "../src/data/edited.ts";
import { billNear, priceBefore, priceOn } from "../src/data/prices.ts";
import { follow, paidWith, seenIn, subIn } from "../src/data/seen.ts";
import type { Meaning } from "../src/data/seen.ts";
import { charge, coming, emptySnapshot, lira, subscription } from "./fixtures.ts";

test("amounts are written as in Turkey", () => {
  assert.equal(formatMinor(129990, "TRY", 2), "₺1.299,90");
  assert.equal(formatMinor(-24238, "TRY", 2), "-₺242,38");
  assert.equal(formatMinor(1234567, "KWD", 3), "1.234,567 KWD");
  assert.equal(formatMinor(1000, "JPY", 0), "¥1.000");
  assert.equal(formatMoney({ text: "96,00 USD", minor: 9600, currency: "USD" }), "$96,00");
  assert.equal(formatMoney({ text: "1.000 JPY", minor: 1000, currency: "JPY" }), "¥1.000");
  assert.equal(formatMoney({ text: "1.234,567 KWD", minor: 1234567, currency: "KWD" }), "1.234,567 KWD");
  assert.equal(wholeLira(540040), "₺5.400");
  assert.equal(editable({ text: "1.299,90 TRY", minor: 129990, currency: "TRY" }), "1299,90");
  assert.equal(editable({ text: "1.000 JPY", minor: 1000, currency: "JPY" }), "1000");
});

test("typed amounts become plain numbers", () => {
  for (const [input, decimals, want] of [
    ["99,90", 2, "99.90"], ["99.90", 2, "99.90"], ["1.299,90", 2, "1299.90"], ["1,299.90", 2, "1299.90"],
    ["1.299", 2, "1299"], ["1299", 2, "1299"], ["1.000.000", 2, "1000000"], ["0", 2, "0"], ["0,5", 2, "0.5"],
    ["1 299,90", 2, "1299.90"], ["1,299", 3, "1.299"], ["1.000", 0, "1000"], ["007", 2, "7"],
  ] as const) assert.equal(parseAmount(input, decimals), want, input);
  for (const [input, decimals] of [
    ["", 2], ["-5", 2], ["5,", 2], [",5", 2], ["1,299", 2], ["1.29.9", 2], ["12.34,5,6", 2], ["1.2345,00", 2], ["10,5", 0],
    ["5 TL", 2], ["1e3", 2],
  ] as const) assert.equal(parseAmount(input, decimals), null, input);
});

test("dates are counted without a time zone", () => {
  assert.equal(dayNumber("1970-01-01"), 0);
  assert.equal(dayNumber("2026-12-28"), 20815);
  assert.equal(dayNumber("2028-03-01") - dayNumber("2028-02-28"), 2);
  assert.equal(addMonths("2026-12", 1), "2027-01");
  assert.equal(addMonths("2026-01", -13), "2024-12");
  assert.equal(longDate("2026-12-14", "2026-12-28"), "14 December");
  assert.equal(longDate("2027-01-14", "2026-12-28"), "14 January 2027");
  assert.equal(nearDate("2027-01-14", "2026-12-28"), "14 January");
  assert.equal(nearDate("2027-12-10", "2026-12-28"), "10 December 2027");
  assert.equal(shortDate("2027-02-13"), "13 Feb");
  assert.equal(distance("2027-12-10", "2026-12-28"), "in 11 months");
  assert.equal(distance("2027-02-20", "2026-12-28"), "in 1 month");
  assert.equal(distance("2027-01-03", "2026-12-28"), "in 6 days");
  assert.equal(distance("2026-12-29", "2026-12-28"), "tomorrow");
  assert.equal(isLastOfMonth("2027-02-28"), true);
  assert.equal(isLastOfMonth("2028-02-28"), false);
  assert.equal(isLastOfMonth(""), false);
});

test("times are in the owner's time zone", () => {
  assert.equal(timeText("2026-12-28T06:02:00Z", "Europe/Istanbul", "2026-12-28"), "today 09:02");
  assert.equal(timeText("2026-12-27T21:30:00Z", "Europe/Istanbul", "2026-12-28"), "today 00:30");
  assert.equal(timeText("2026-12-27T20:30:00Z", "Europe/Istanbul", "2026-12-28"), "yesterday 23:30");
  assert.equal(timeText("2026-12-20T18:14:00Z", "Europe/Istanbul", "2026-12-28"), "20 December 21:14");
});

test("months add up what the server calculated", () => {
  const snapshot = emptySnapshot();
  snapshot.subscriptions = [
    subscription("Spotify", {
      tags: ["family"], members: ["me", "Mom"], charges: [charge("2026-12-05", 9990), charge("2026-11-05", 9990)],
      scheduled: [coming("2027-01-05", 9990)],
    }),
    subscription("AWS", {
      tags: ["homelab"], estimated_monthly: null,
      charges: [
        charge("2026-12-04", 24238, { state: "counted" }), charge("2026-12-09", 5160, { state: "waiting" }),
        charge("2026-12-20", -1000, { state: "counted", kind: "refund" }),
        charge("2026-12-21", null, { state: "counted", kind: "refund", amount: { text: "", minor: 500, currency: "EUR" } }),
      ],
      missing: [{ subscription_id: "AWS", name: "AWS", billing_date: "2026-11-03", about: lira(100) }],
    }),
  ];
  const [november, december, january] = monthTotals(snapshot.subscriptions, "2026-11", 3);
  assert.equal(november.actual, 9990);
  assert.deepEqual(november.missing.map(missing => missing.name), ["AWS"]);
  assert.equal(december.actual, 9990 + 24238 - 1000);
  assert.deepEqual(december.actualLines.map(line => [line.name, line.minor, line.count]), [["AWS", 23238, 2], ["Spotify", 9990, 1]]);
  assert.deepEqual(december.notConverted, { EUR: -500 });
  assert.equal(january.scheduled, 9990);

  assert.deepEqual(matching(snapshot, { tag: "family" }).map(sub => sub.name), ["Spotify"]);
  assert.deepEqual(matching(snapshot, { member: "Mom", paidWith: "x" }), []);
  assert.deepEqual(estimate(snapshot.subscriptions), { minor: 100, unknown: [{ id: "AWS", name: "AWS" }] });
  assert.equal(firstMonth(snapshot), "2026-11");
});

test("Costs can go back to a missing bill before the first recorded payment", () => {
  const snapshot = emptySnapshot();
  assert.equal(firstMonth(snapshot), "2026-12");

  const plan = subscription("Plan", {
    missing: [{ subscription_id: "Plan", name: "Plan", billing_date: "2025-10-05", about: null }],
  });
  plan.price.kind = "variable";
  plan.price.amount = null;
  plan.price.first_charge_on = "2025-10-05";
  snapshot.subscriptions = [plan];
  assert.equal(firstMonth(snapshot), "2025-10");

  plan.charges = [charge("2026-12-05", 100, { state: "counted" })];
  assert.equal(firstMonth(snapshot), "2025-10");
  assert.equal(monthTotals(snapshot.subscriptions, firstMonth(snapshot), 1)[0].missing.length, 1);
});

test("a month says how often a plan was charged then", () => {
  const { price } = subscription("Editor");
  const sub = subscription("Editor", {
    prices: [{ ...price, id: "new", first_charge_on: "2026-12-05", interval_unit: "year", every: "yearly" }, price],
    charges: [charge("2026-11-05", 5000), charge("2026-12-05", 40000)],
  });
  sub.price = sub.prices[0];
  const lines = monthTotals([sub], "2026-11", 2).map(total => total.actualLines[0].every);
  assert.deepEqual(lines, ["", "yearly"]);
});

test("the axis has round numbers", () => {
  assert.deepEqual(axisTicks(540000), [0, 200000, 400000, 600000]);
  assert.deepEqual(axisTicks(114680), [0, 50000, 100000, 150000]);
  assert.deepEqual(axisTicks(0), [0, 10000]);
  assert.deepEqual(axisTicks(100000, -30000), [-50000, 0, 50000, 100000]);
  assert.deepEqual(axisTicks(0, -30000), [-30000, -20000, -10000, 0]);
});

test("a month names what is due without a known amount", () => {
  const due = (more: object) => ({ ...coming("2026-12-30", 0), cost: null, ...more });
  const [december, january] = monthTotals([
    subscription("Water", { scheduled: [due({ amount: null }), due({ amount: null })] }),
    subscription("Cloud", { scheduled: [due({ amount: { text: "", minor: 500, currency: "EUR" } })] }),
  ], "2026-12", 2);
  assert.deepEqual(december.dueUnknown, [{ id: "Water", name: "Water" }]);
  assert.deepEqual(december.dueNotConverted, { EUR: 500 });
  assert.deepEqual(december.notConverted, {});
  assert.equal(isDue(december), true);
  assert.equal(isDue(january), false);
});

test("only what was edited is sent, with what belongs to it", () => {
  const before = { amount: "10", currency: "TRY", tags: ["a"], first_charge_on: "2026-01-31", billing_day: 31 };
  const along = { amount: ["currency"], first_charge_on: ["billing_day"] };
  assert.deepEqual(edited({ ...before }, before, along), {});
  assert.deepEqual(edited({ ...before, amount: "12" }, before, along), { amount: "12", currency: "TRY" });
  assert.deepEqual(edited({ ...before, tags: ["a", "b"] }, before, along), { tags: ["a", "b"] });
  assert.deepEqual(edited({ amount: "10", first_charge_on: "2026-01-15" }, before, along), { first_charge_on: "2026-01-15" });
});

test("a price form starts from the price in effect on the chosen day", () => {
  const [price] = subscription("x").prices;
  const at = (id: string, first: string, more: object = {}) => ({ ...price, id, first_charge_on: first, ...more });
  const sub = subscription("x", { prices: [at("yearly", "2027-01-05"), at("off", "2026-12-20", { applies: false }), at("now", "2026-03-05"), at("trial", "2026-02-05", { amount: lira(0) })] });
  assert.deepEqual(["2026-01-01", "2026-02-10", "2026-12-28", "2027-01-05"].map(day => priceOn(sub, day).id), ["trial", "trial", "now", "yearly"]);
  assert.equal(priceBefore(sub, "2026-02-10").id, "now");
  assert.equal(priceBefore(sub, "2026-12-28").id, "now");
});

test("a change names what it is based on", () => {
  const card = { id: "card", name: "Card", last_digits: null, expires: null, label: "Card" };
  const sub = subscription("App", { paid_with: card });
  const snapshot = { ...emptySnapshot(), subscriptions: [sub, subscription("Other")], revs: { App: "a1" } };
  assert.deepEqual(seenIn(snapshot, ["App", "gone"]), { App: "a1", gone: "" });
  // A copy that an older version of the app stored has none.
  assert.deepEqual(seenIn({ ...snapshot, revs: undefined } as never, ["App"]), { App: "" });
  assert.deepEqual(paidWith(snapshot, "card"), ["App"]);
  assert.equal(subIn(snapshot, subscription("App")), sub);
});

test("a typed amount is cleared when it would mean something else", () => {
  const meaning = { amount: { unit: "currency", parts: ["every"] } } satisfies Meaning<Record<"amount" | "currency" | "every" | "notes", string>>;
  const before = { amount: "10", currency: "USD", every: "month", notes: "" };
  const go = (typed: Partial<typeof before>, stored: Partial<typeof before>) => {
    const next = follow({ stored: before, typed, cleared: [] }, { ...before, ...stored }, meaning);
    return [next.typed, next.cleared];
  };
  assert.deepEqual(go({ amount: "12", notes: "x" }, { amount: "11" }), [{ amount: "12", notes: "x" }, []]);
  assert.deepEqual(go({ amount: "12", notes: "x" }, { currency: "TRY" }), [{ amount: "", notes: "x" }, ["amount"]]);
  assert.deepEqual(go({ amount: "12" }, { every: "year" }), [{ amount: "" }, ["amount"]]);
  // What was typed counts, also when it is what was there.
  assert.deepEqual(go({ amount: "10" }, { amount: "20" }), [{ amount: "10" }, []]);
  // Another currency was chosen for 10, not for 20.
  assert.deepEqual(go({ currency: "EUR" }, { amount: "20" }), [{ currency: "EUR", amount: "" }, ["amount"]]);
  assert.deepEqual(go({ currency: "EUR" }, { notes: "x" }), [{ currency: "EUR" }, []]);
  // It stays so until the amount is typed again.
  const cleared = follow({ stored: before, typed: { amount: "12" }, cleared: [] }, { ...before, currency: "TRY" }, meaning);
  assert.deepEqual(follow(cleared, { ...cleared.stored, notes: "x" }, meaning).cleared, ["amount"]);
});

test("a payment is for the nearest billing date", () => {
  const sub = subscription("Editor", {
    charges: [charge("2026-11-05", 5000)], scheduled: [coming("2027-01-05", 5000)],
    missing: [{ subscription_id: "Editor", name: "Editor", billing_date: "2026-12-05", about: null }],
  });
  assert.deepEqual(["2026-11-19", "2026-11-28", "2026-12-28", ""].map(day => billNear(sub, day)), ["2026-11-05", "2026-12-05", "2027-01-05", ""]);
  assert.equal(billNear(subscription("New"), "2026-12-01"), "2026-12-01");
});

test("two intervals in one month are named by neither", () => {
  const { price } = subscription("Editor");
  const sub = subscription("Editor", {
    prices: [{ ...price, id: "new", first_charge_on: "2026-12-20", interval_unit: "year", every: "yearly" }, price],
    charges: [charge("2026-12-20", 40000), charge("2026-12-05", 5000)],
  });
  const [line] = monthTotals([sub], "2026-12", 1)[0].actualLines;
  assert.deepEqual([line.every, line.count], ["", 2]);
});
