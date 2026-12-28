import assert from "node:assert/strict";
import { beforeEach, test } from "node:test";
import "fake-indexeddb/auto";
import { ApiError, newOp, ulid } from "../src/data/api.ts";
import { clearLocal, openTrackerDB, readLocal, writeLocal } from "../src/data/db.ts";
import { canChange, Store } from "../src/data/store.ts";
import type { OpResponse, Snapshot } from "../src/types.ts";
import { emptySnapshot } from "./fixtures.ts";

const first = emptySnapshot("2026-12-28T09:00:00Z");
const later = emptySnapshot("2026-12-28T09:05:00Z");

beforeEach(async () => {
  Object.defineProperty(globalThis, "navigator", { value: { onLine: true }, configurable: true });
  const db = await openTrackerDB();
  await clearLocal(db);
  db.close();
});

type Mock = { mock: { method: typeof import("node:test").mock.method } };

function answers(t: Mock, answer: (url: string, options?: RequestInit) => Response | Promise<Response>) {
  return t.mock.method(globalThis, "fetch", async (url: string, options?: RequestInit) => answer(url, options));
}

async function stored(): Promise<Snapshot | null> {
  const db = await openTrackerDB();
  const { snapshot } = await readLocal(db);
  db.close();
  return snapshot;
}

function response(snapshot: Snapshot): OpResponse {
  return { ok: true, result: { change_id: "c", changed: true }, error: null, snapshot };
}

test("shows and stores what the server sends", async t => {
  answers(t, () => Response.json(first));
  const store = new Store();
  await store.startup();
  assert.deepEqual(store.getState().snapshot, first);
  assert.deepEqual(await stored(), first);
  assert.equal(canChange(store.getState()), true);
});

test("opens the stored copy without a connection and turns changes off", async t => {
  const db = await openTrackerDB();
  await writeLocal(db, first);
  db.close();
  Object.defineProperty(globalThis, "navigator", { value: { onLine: false }, configurable: true });
  const calls = answers(t, () => { throw new TypeError("offline"); });
  const store = new Store();
  await store.startup();
  assert.deepEqual(store.getState().snapshot, first);
  assert.equal(canChange(store.getState()), false);
  assert.equal(calls.mock.callCount(), 0);
});

test("the end of the session is noticed by every request", async t => {
  let ended = false;
  answers(t, () => (ended ? new Response(null, { status: 401 }) : Response.json(first)));
  for (const ask of [
    (store: Store) => store.fetchMe(), (store: Store) => store.fetchHistory(""), (store: Store) => store.fetchSimilar("x"),
    (store: Store) => store.exportJSON(),
  ]) {
    ended = false;
    const store = new Store();
    await store.startup();
    assert.deepEqual(await stored(), first);
    ended = true;
    await ask(store).catch(() => undefined);
    assert.equal(store.getState().signedOut, true, String(ask));
    assert.equal(store.getState().snapshot, null);
    assert.deepEqual(store.getState().toasts, []);
    assert.equal(await stored(), null);
  }
});

test("shows the stored copy when the server can't be reached, and recovers", async t => {
  const db = await openTrackerDB();
  await writeLocal(db, first);
  db.close();
  let down = true;
  answers(t, () => {
    if (down) throw new TypeError("Failed to fetch");
    return Response.json(later);
  });
  const store = new Store();
  await store.startup();
  assert.deepEqual(store.getState().snapshot, first);
  assert.equal(store.getState().reachable, false);
  down = false;
  await store.refresh();
  assert.equal(store.getState().reachable, true);
  assert.deepEqual(store.getState().snapshot, later);
});

test("deletes the copy when the session has ended", async t => {
  const db = await openTrackerDB();
  await writeLocal(db, first);
  db.close();
  answers(t, () => new Response(null, { status: 401 }));
  const store = new Store();
  await store.startup();
  assert.equal(store.getState().signedOut, true);
  assert.equal(store.getState().logoutPending, false);
  assert.equal(store.getState().snapshot, null);
  assert.equal(await stored(), null);
});

test("a lost answer can be asked for again with the same request", async t => {
  const sent: string[] = [];
  let lost = true;
  answers(t, (url, options) => {
    if (url !== "/api/ops") return Response.json(first);
    sent.push(String(options?.body));
    if (lost) throw new TypeError("Failed to fetch");
    return Response.json(response(later));
  });
  const store = new Store();
  await store.startup();
  const op = newOp("undo", { change_id: "c" });
  await assert.rejects(store.change(op));
  lost = false;
  const result = await store.change(op);
  assert.equal(result.ok, true);
  assert.equal(sent.length, 2);
  assert.equal(sent[0], sent[1]);
  assert.equal(JSON.parse(sent[0]).op_id, op.op_id);
  assert.deepEqual(store.getState().snapshot, later);
});

test("a server error leaves the outcome open, and a refusal is final", async t => {
  let status = 502;
  answers(t, url => url === "/api/ops"
    ? Response.json({ error: { code: "invalid", message: "type is not a known change" } }, { status })
    : Response.json(first));
  const store = new Store();
  await store.startup();
  await assert.rejects(store.change(newOp("x", {})), ApiError);
  status = 400;
  const refused = await store.change(newOp("x", {}));
  assert.equal(refused.ok, false);
  assert.equal(refused.error?.message, "type is not a known change");
});

test("a slow load never replaces the answer of a later change", async t => {
  let release!: () => void;
  const held = new Promise<void>(resolve => { release = resolve; });
  let loads = 0;
  answers(t, async url => {
    if (url === "/api/ops") return Response.json(response(later));
    loads += 1;
    if (loads === 2) await held;
    return Response.json(first);
  });
  const store = new Store();
  await store.startup();
  const slow = store.refresh();
  await new Promise(resolve => setTimeout(resolve, 10));
  await store.change(newOp("undo", {}));
  release();
  await slow;
  assert.deepEqual(store.getState().snapshot, later);
  assert.deepEqual(await stored(), later);
});

test("loads again when a load that began later was answered before a change", async t => {
  let changed = false;
  let answer = (): void => undefined;
  answers(t, url => {
    if (!url.endsWith("/api/ops")) return Response.json(changed ? later : first);
    return new Promise(resolve => {
      answer = () => {
        changed = true;
        resolve(Response.json(response(later)));
      };
    });
  });
  const store = new Store();
  await store.startup();
  const change = store.change(newOp("add_subscription", { name: "Music" }));
  await store.refresh();
  answer();
  await change;
  for (let wait = 0; store.getState().snapshot?.generated_at !== later.generated_at && wait < 100; wait += 1) {
    await new Promise(resolve => setTimeout(resolve, 5));
  }
  assert.deepEqual(store.getState().snapshot, later);
});

test("shows what another tab stored when an answer is older", async t => {
  answers(t, () => Response.json(first));
  const store = new Store();
  await store.startup();
  const db = await openTrackerDB();
  await writeLocal(db, later);
  db.close();
  await store.refresh();
  assert.deepEqual(store.getState().snapshot, later);
  assert.deepEqual(await stored(), later);
});

test("an answer that arrives after a sign-out is neither shown nor stored", async t => {
  let release!: () => void;
  const held = new Promise<void>(resolve => { release = resolve; });
  answers(t, async url => {
    if (url === "/auth/logout") return new Response(null, { status: 204 });
    if (url === "/api/ops") {
      await held;
      return Response.json(response(later));
    }
    return Response.json(first);
  });
  const store = new Store();
  await store.startup();
  const change = store.change(newOp("undo", {}));
  await store.signOut();
  release();
  await change;
  assert.equal(store.getState().snapshot, null);
  assert.equal(await stored(), null);
});

test("another tab's sign-out also stops a late answer", async t => {
  answers(t, url => (url === "/auth/logout" ? new Response(null, { status: 204 }) : Response.json(first)));
  const peer = new Store();
  await peer.startup();
  const tab = new Store();
  await tab.startup();
  await tab.signOut();
  await peer.refresh();
  assert.equal(peer.getState().signedOut, true);
  assert.equal(peer.getState().snapshot, null);
  assert.equal(await stored(), null);
});

test("op IDs are valid ULIDs", () => {
  assert.match(ulid(), /^[0-7][0-9A-HJKMNP-TV-Z]{25}$/);
  assert.equal(ulid(1469918176385).slice(0, 10), "01ARYZ6S41");
});
