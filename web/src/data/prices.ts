import type { Price, Subscription } from "../types.ts";
import { dayNumber } from "./dates.ts";

/** The price that a change from a day on starts from: the one in effect on it, or the first one. */
export function priceOn(sub: Subscription, day: string): Price {
  return sub.prices.find(price => price.applies && price.first_charge_on <= day) ?? sub.prices[sub.prices.length - 1];
}

/** The price to resume at: the last one that applied, or the one after a trial that ended before it cost anything. */
export function priceBefore(sub: Subscription, day: string): Price {
  const last = priceOn(sub, day);
  const free = last.kind === "fixed" && last.amount?.minor === 0;
  return free ? sub.prices[sub.prices.indexOf(last) - 1] ?? last : last;
}

/** The billing date that a payment on a day is for, as far as it is known here. */
export function billNear(sub: Subscription, day: string): string {
  if (!day) return day;
  const dates = [
    ...sub.charges.flatMap(charge => charge.billing_date ?? []), ...sub.missing.map(missing => missing.billing_date), ...sub.scheduled.map(({ date }) => date),
  ];
  const away = (date: string) => Math.abs(dayNumber(date) - dayNumber(day));
  return dates.sort().reduce<string | undefined>((best, date) => (best && away(best) <= away(date) ? best : date), undefined) ?? day;
}
