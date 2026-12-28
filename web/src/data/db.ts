import { openDB } from "idb";
import type { DBSchema, IDBPDatabase } from "idb";
import type { Snapshot } from "../types.ts";

export interface TrackerDBSchema extends DBSchema {
  meta: { key: string; value: { generation?: number; pendingLogout?: boolean } };
  snapshot: { key: string; value: Snapshot };
}

export type TrackerDB = IDBPDatabase<TrackerDBSchema>;

export interface LocalState {
  snapshot: Snapshot | null;
  generation: number;
  // Present only while a sign-out is unfinished. Nothing is stored or returned then.
  pendingLogout?: true;
}

const NAME = "subscription-tracker";
const KEY = "state";
const STORES = ["meta", "snapshot"] as const;

export function openTrackerDB(onClose?: () => void): Promise<TrackerDB> {
  return openDB<TrackerDBSchema>(NAME, 1, {
    upgrade(db) {
      db.createObjectStore("meta");
      db.createObjectStore("snapshot");
    },
    blocking(_current, _next, event) {
      (event.target as IDBDatabase).close();
      onClose?.();
    },
    terminated: onClose,
  });
}

export async function readLocal(db: TrackerDB): Promise<LocalState> {
  const tx = db.transaction(STORES, "readonly");
  const [meta, snapshot] = await Promise.all([tx.objectStore("meta").get(KEY), tx.objectStore("snapshot").get(KEY)]);
  await tx.done;
  const generation = meta?.generation ?? 0;
  if (meta?.pendingLogout) return { snapshot: null, generation, pendingLogout: true };
  return { snapshot: snapshot ?? null, generation };
}

/**
 * Stores what the server sent, unless a sign-out happened since the expected
 * generation or another tab stored something newer.
 */
export async function writeLocal(db: TrackerDB, snapshot: Snapshot, expectedGeneration?: number): Promise<LocalState> {
  const tx = db.transaction(STORES, "readwrite");
  const [meta, stored] = await Promise.all([tx.objectStore("meta").get(KEY), tx.objectStore("snapshot").get(KEY)]);
  const generation = meta?.generation ?? 0;
  let result: LocalState = { snapshot: stored ?? null, generation };
  if (meta?.pendingLogout) {
    result = { snapshot: null, generation, pendingLogout: true };
  } else if ((expectedGeneration ?? generation) === generation && (!stored || stored.generated_at <= snapshot.generated_at)) {
    await tx.objectStore("snapshot").put(snapshot, KEY);
    result = { snapshot, generation };
  }
  await tx.done;
  return result;
}

/**
 * Purges local data. Returns the new generation, which identifies this sign-out,
 * or undefined when `expectedGeneration` no longer matches: a newer session owns
 * the data and is left alone.
 */
export async function clearLocal(
  db: TrackerDB,
  options: { pendingLogout?: boolean; expectedGeneration?: number } = {},
): Promise<number | undefined> {
  const tx = db.transaction(STORES, "readwrite");
  const meta = tx.objectStore("meta");
  const previous = await meta.get(KEY);
  if (options.expectedGeneration !== undefined && (previous?.generation ?? 0) !== options.expectedGeneration) {
    await tx.done;
    return undefined;
  }
  const generation = (previous?.generation ?? 0) + 1;
  await Promise.all([
    // Reject writes from tabs that still hold state from before sign-out.
    // The marker is written with the purge, so a reload cannot see one without the other.
    meta.put({ generation, ...(options.pendingLogout ? { pendingLogout: true } : {}) }, KEY),
    tx.objectStore("snapshot").clear(),
  ]);
  await tx.done;
  return generation;
}

/** The generation of the unfinished sign-out, if any. */
export async function readPendingLogout(db: TrackerDB): Promise<number | undefined> {
  const meta = await db.get("meta", KEY);
  return meta?.pendingLogout ? (meta.generation ?? 0) : undefined;
}

/**
 * Removes the marker of one sign-out, never a newer one. Returns true while a
 * marker is still stored, which means another sign-out is pending.
 */
export async function finishPendingLogout(db: TrackerDB, generation: number): Promise<boolean> {
  const tx = db.transaction("meta", "readwrite");
  const meta = await tx.store.get(KEY);
  let remaining = !!meta?.pendingLogout;
  if (meta?.pendingLogout && (meta.generation ?? 0) === generation) {
    const { pendingLogout: _, ...rest } = meta;
    await tx.store.put(rest, KEY);
    remaining = false;
  }
  await tx.done;
  return remaining;
}
