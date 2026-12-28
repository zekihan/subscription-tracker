import { formatMinor, formatMoney } from "../data/amounts.ts";
import type { Price } from "../types.ts";

export function joined(names: string[]): string {
  if (names.length < 2) return names.join("");
  return `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
}

export function formatUnconverted(amounts: Record<string, number>, currencies: Record<string, number>): string {
  return joined(Object.entries(amounts).map(([currency, minor]) => formatMinor(minor, currency, currencies[currency] ?? 2)));
}

/** "₺289,90", "$96,00 every 2 years", "varies" */
export function priceText(price: Price): string {
  const amount = price.amount ? formatMoney(price.amount) : `varies in ${price.currency}`;
  const text = price.kind === "variable" && price.amount ? `about ${amount}` : amount;
  if (price.kind === "fixed" && price.amount?.minor === 0) return "free";
  return price.every === "monthly" ? text : `${text} ${price.every}`;
}
