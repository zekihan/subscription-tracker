import type { Money } from "../types.ts";

export const HOME = "TRY";
const SYMBOLS: Record<string, string> = { TRY: "₺", USD: "$", EUR: "€", GBP: "£", JPY: "¥" };

function group(digits: string): string {
  return digits.replace(/\B(?=(\d{3})+$)/g, ".");
}

/** Writes an amount as in Turkey, with its symbol: "₺1.299,90". */
export function formatMinor(minor: number, currency: string, decimals: number, short = false): string {
  const digits = String(Math.abs(minor)).padStart(decimals + 1, "0");
  const whole = group(digits.slice(0, digits.length - decimals));
  const fraction = decimals > 0 && !short ? `,${digits.slice(-decimals)}` : "";
  const sign = minor < 0 ? "-" : "";
  const symbol = SYMBOLS[currency];
  return symbol ? `${sign}${symbol}${whole}${fraction}` : `${sign}${whole}${fraction} ${currency}`;
}

/** Writes an amount from the server. Its text already has the right number of decimals. */
export function formatMoney(money: Money): string {
  const comma = money.text.indexOf(",");
  const decimals = comma < 0 ? 0 : money.text.indexOf(" ", comma) - comma - 1;
  return formatMinor(money.minor, money.currency, decimals);
}

export function lira(minor: number): string {
  return formatMinor(minor, HOME, 2);
}

/** Whole liras, for the chart. */
export function wholeLira(minor: number): string {
  return formatMinor(Math.round(minor / 100) * 100, HOME, 2, true);
}

/**
 * Reads what the owner typed, "1.299,90" or "1299.90", and returns the plain
 * number that the server takes, or null. One dot counts as the decimal point
 * only when at most two digits follow; a comma always is one.
 */
export function parseAmount(input: string, decimals: number): string | null {
  const text = input.replace(/\s/g, "");
  if (!/^[\d.,]+$/.test(text)) return null;
  const comma = text.lastIndexOf(",");
  const dot = text.lastIndexOf(".");
  let decimal = "";
  if (comma >= 0 && dot >= 0) decimal = comma > dot ? "," : ".";
  else if (comma >= 0) decimal = ",";
  else if (dot >= 0 && text.indexOf(".") === dot && text.length - dot - 1 <= 2) decimal = ".";

  let whole = text;
  let fraction = "";
  if (decimal) {
    const parts = text.split(decimal);
    if (parts.length !== 2) return null;
    [whole, fraction] = parts;
    if (fraction === "" || !/^\d+$/.test(fraction)) return null;
  }
  if (!/^\d+$/.test(whole)) {
    if (!/^[1-9]\d{0,2}([.,]\d{3})+$/.test(whole) || (whole.includes(".") && whole.includes(","))) return null;
    whole = whole.replace(/[.,]/g, "");
  }
  if (fraction.length > decimals) return null;
  whole = whole.replace(/^0+(?=\d)/, "");
  return fraction ? `${whole}.${fraction}` : whole;
}

/** An amount for an input field: "1299,90". */
export function editable(money: Money | null): string {
  if (!money) return "";
  return money.text.slice(0, money.text.lastIndexOf(" ")).replaceAll(".", "");
}
