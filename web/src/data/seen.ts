import type { ChargeRecord, Snapshot, Subscription } from "../types.ts";

/** The names of the revs that the prices and the charges of a subscription have together. */
export const pricesOf = (id: string): string => `${id}/prices`;
export const chargesOf = (id: string): string => `${id}/charges`;

/** The revs that a change is based on. One that isn't known fits nothing, so that the change is refused. */
export function seenIn(snapshot: Snapshot, names: string[]): Record<string, string> {
  return Object.fromEntries(names.map(name => [name, snapshot.revs?.[name] ?? ""]));
}

/** Whether a record was removed. A removed charge is kept, so it still has a rev. */
export function isGone(snapshot: Snapshot, name: string): boolean {
  return !snapshot.revs[name] || snapshot.subscriptions.some(sub => sub.removed.some(({ id }) => id === name));
}

/** The subscription as a snapshot has it. */
export function subIn(snapshot: Snapshot, sub: Subscription): Subscription {
  return snapshot.subscriptions.find(({ id }) => id === sub.id) ?? sub;
}

export function recordIn(sub: Subscription, record: ChargeRecord): ChargeRecord {
  return sub.charges.flatMap(charge => [charge.receipt, charge.statement, ...charge.repeats]).find(other => other?.id === record.id)
    ?? sub.removed.find(({ id }) => id === record.id) ?? record;
}

/** The fields that differ from what was there. */
export function differing<T extends object>(typed: Partial<T>, stored: T): Partial<T> {
  return Object.fromEntries(Object.entries(typed).filter(([key, value]) => value !== stored[key as keyof T])) as Partial<T>;
}
