import type { ChargeRecord, Snapshot, Subscription } from "../types.ts";

/**
 * The revs of the subscriptions and payment methods that a change is based on.
 * One that isn't known fits nothing, so that the change is refused.
 */
export function seenIn(snapshot: Snapshot, ids: string[]): Record<string, string> {
  return Object.fromEntries(ids.map(id => [id, snapshot.revs?.[id] ?? ""]));
}

/** The subscription as a snapshot has it. */
export function subIn(snapshot: Snapshot, sub: Subscription): Subscription {
  return snapshot.subscriptions.find(({ id }) => id === sub.id) ?? sub;
}

export function recordIn(sub: Subscription, record: ChargeRecord): ChargeRecord {
  return sub.charges.flatMap(charge => [charge.receipt, charge.statement, ...charge.repeats]).find(other => other?.id === record.id)
    ?? sub.removed.find(({ id }) => id === record.id) ?? record;
}

/** The subscriptions that a payment method pays for, also ended ones. */
export function paidWith(snapshot: Snapshot, methodId: string): string[] {
  return snapshot.subscriptions.filter(sub => sub.paid_with?.id === methodId).map(({ id }) => id);
}

/** For each amount, the field with its currency and the others that give it its meaning. */
export type Meaning<T> = Partial<Record<keyof T, { unit: keyof T; parts: (keyof T)[] }>>;

/** What the owner typed over what is stored, and which amounts have to be typed again. */
export interface Typed<T> {
  stored: T;
  typed: Partial<T>;
  cleared: (keyof T)[];
}

/**
 * Goes on with what is stored now. What was typed stays, also when it is the
 * same as what was stored. An amount is cleared when its currency, or anything
 * else that gives it its meaning, was changed. So is one that only the
 * currency was typed for, when it is another amount now.
 */
export function follow<T extends object>(state: Typed<T>, stored: T, meaning: Meaning<T>): Typed<T> {
  const changed = (field: keyof T) => state.stored[field] !== stored[field];
  const cleared = (Object.keys(meaning) as (keyof T)[]).filter(field => {
    const { unit, parts } = meaning[field]!;
    if (field in state.typed) return state.typed[field] !== "" && [unit, ...parts].some(changed);
    return unit in state.typed && state.stored[field] !== "" && (changed(field) || changed(unit));
  });
  return {
    stored,
    typed: { ...state.typed, ...Object.fromEntries(cleared.map(field => [field, ""])) },
    cleared: [...new Set([...state.cleared, ...cleared])],
  };
}
