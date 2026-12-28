import { ApiError, downloadExport, getHistory, getMe, getSimilar, getSnapshot, postLogout, postOp } from "./api.ts";
import type { Op } from "./api.ts";
import { clearLocal, finishPendingLogout, openTrackerDB, readLocal, readPendingLogout, writeLocal } from "./db.ts";
import type { LocalState, TrackerDB } from "./db.ts";
import type { HistoryPage, Me, OpResponse, Snapshot, Subscription } from "../types.ts";

export interface Toast {
  id: string;
  message: string;
  undo?: string;
}

export interface StoreState {
  snapshot: Snapshot | null;
  online: boolean;
  // False after a request that got no answer. What is shown is the stored copy then.
  reachable: boolean;
  signedOut: boolean;
  logoutPending: boolean;
  syncBlocked: boolean;
  loading: boolean;
  toasts: Toast[];
}

const TOAST_MS = 6000;
const MS_PER_CHARACTER = 120;

/** What one tab tells the others: a sign-out began or is finished, or the session has ended. */
interface TabMessage {
  type: "signing-out" | "signed-out";
  generation?: number;
}

export class Store {
  private dbPromise: Promise<TrackerDB> | null = null;
  private state: StoreState;
  private listeners = new Set<() => void>();
  private refreshing: Promise<void> | null = null;
  private refreshAgain = false;
  private retryTimer: ReturnType<typeof setTimeout> | null = null;
  private backoffMs = 1000;
  private logoutTimer: ReturnType<typeof setTimeout> | null = null;
  private logoutBackoffMs = 1000;
  private loggingOut: Promise<void> | null = null;
  private confirmedGeneration: number | undefined;
  private purgePending = false;
  private purgeGeneration: number | undefined;
  private logoutTimeoutMs: number;
  private lastToastId = 0;
  private generation: number | undefined;
  // Requests are numbered as they start, so that a slow answer never replaces a later one.
  private tabs: BroadcastChannel | null = null;
  private started = 0;
  private shown = 0;

  constructor(options: { logoutTimeoutMs?: number } = {}) {
    this.logoutTimeoutMs = options.logoutTimeoutMs ?? 10000;
    this.state = {
      snapshot: null,
      online: typeof navigator === "undefined" ? true : navigator.onLine,
      reachable: true,
      signedOut: false,
      logoutPending: false,
      syncBlocked: false,
      loading: false,
      toasts: [],
    };
    if (typeof window !== "undefined") {
      if (typeof BroadcastChannel !== "undefined") this.tabs = new BroadcastChannel("subscription-tracker");
      if (this.tabs) this.tabs.onmessage = ({ data }: MessageEvent<TabMessage>) => this.hear(data);
      window.addEventListener("online", () => this.handleOnline());
      window.addEventListener("offline", () => this.setState({ online: false }));
      document.addEventListener("visibilitychange", () => {
        if (document.visibilityState !== "visible") return;
        if (this.state.logoutPending) {
          void this.finishLogout();
          return;
        }
        // Another tab may have signed out: look at the shared state even when offline.
        void this.readStored().then(() => this.refresh());
      });
    }
  }

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  getState = (): StoreState => this.state;

  private setState(patch: Partial<StoreState>): void {
    this.state = { ...this.state, ...patch };
    for (const listener of this.listeners) listener();
  }

  private db(): Promise<TrackerDB> {
    if (!this.dbPromise) {
      // A closed or failed connection must not stay cached: a later attempt reopens it.
      const forget = () => {
        if (this.dbPromise === promise) this.dbPromise = null;
      };
      const promise: Promise<TrackerDB> = openTrackerDB(forget).catch(error => {
        forget();
        throw error;
      });
      this.dbPromise = promise;
    }
    return this.dbPromise;
  }

  /** Drops the cached connection after a transaction failed, so the next attempt opens a fresh one. */
  private resetDb(): void {
    const old = this.dbPromise;
    this.dbPromise = null;
    void old?.then(db => db.close(), () => undefined);
  }

  /** Reads the stored copy and whether a sign-out is unfinished. Returns false when nothing may be loaded. */
  private async readStored(): Promise<boolean> {
    if (this.state.signedOut) return false;
    let local: LocalState;
    try {
      local = await readLocal(await this.db());
    } catch {
      this.resetDb();
      // The sign-out marker cannot be checked: fail closed until it can be.
      if (!this.state.signedOut) this.setState({ syncBlocked: true });
      return false;
    }
    if (this.state.signedOut || !this.accept(local)) return false;
    if (this.state.syncBlocked) this.setState({ syncBlocked: false });
    if (local.snapshot && (!this.state.snapshot || local.snapshot.generated_at > this.state.snapshot.generated_at)) {
      this.setState({ snapshot: local.snapshot });
    }
    return true;
  }

  /** Follows a sign-out in another tab. Returns false after one. */
  private accept(local: LocalState): boolean {
    if (local.pendingLogout) {
      this.enterPendingLogout();
      return false;
    }
    if (this.generation !== undefined && this.generation !== local.generation) {
      this.setState({ snapshot: null, signedOut: true, toasts: [] });
      return false;
    }
    this.generation = local.generation;
    return true;
  }

  /** Shows an answer of the server and stores it, unless the session ended meanwhile. */
  private async show(snapshot: Snapshot, number: number): Promise<void> {
    if (this.state.signedOut) return;
    if (number < this.shown) {
      // The later answer can still be from before this one.
      void this.refresh();
      return;
    }
    let local: LocalState | null = null;
    try {
      local = await writeLocal(await this.db(), snapshot, this.generation);
    } catch {
      // Without a stored copy the app still works while it is online, as long as no sign-out happened.
      this.resetDb();
      if (!await this.readStored()) return;
    }
    if (this.state.signedOut || (local && !this.accept(local))) return;
    if (number < this.shown) {
      void this.refresh();
      return;
    }
    this.shown = number;
    // Another tab may have stored something newer than this answer.
    const newest = local?.snapshot ?? snapshot;
    if (!this.state.snapshot || this.state.snapshot.generated_at <= newest.generated_at) this.setState({ snapshot: newest });
  }

  async startup(): Promise<void> {
    // The first local read also checks for an unfinished sign-out, which wins over
    // everything else: no snapshot is shown or fetched while it is pending.
    if (await this.readStored()) await this.refresh();
  }

  private handleOnline(): void {
    this.setState({ online: true });
    if (this.state.logoutPending) {
      this.logoutBackoffMs = 1000;
      void this.finishLogout();
      return;
    }
    this.backoffMs = 1000;
    void this.refresh();
  }

  private tell(type: TabMessage["type"]): void {
    this.tabs?.postMessage({ type, generation: this.generation } satisfies TabMessage);
  }

  /** Follows a sign-out in another tab at once, unless this tab has a newer session. */
  private hear({ type, generation }: TabMessage): void {
    if (this.generation !== undefined && generation !== undefined && generation < this.generation) return;
    if (type === "signing-out") this.enterPendingLogout(false);
    else this.setState({ signedOut: true, logoutPending: false, snapshot: null, toasts: [] });
  }

  /** Loads everything again. */
  refresh(): Promise<void> {
    if (this.refreshing) {
      this.refreshAgain = true;
      return this.refreshing;
    }
    this.refreshing = this.load().finally(() => {
      this.refreshing = null;
      if (!this.refreshAgain) return;
      this.refreshAgain = false;
      void this.refresh();
    });
    return this.refreshing;
  }

  private async load(): Promise<void> {
    if (this.retryTimer) clearTimeout(this.retryTimer);
    this.retryTimer = null;
    if (this.state.signedOut || !this.state.online || !await this.readStored()) return;
    this.setState({ loading: true });
    const number = ++this.started;
    try {
      const snapshot = await getSnapshot();
      this.reached();
      await this.show(snapshot, number);
    } catch (error) {
      if (this.state.signedOut) return;
      if (await this.isSignedOut(error)) return;
      this.setState({ reachable: false });
      this.retryTimer = setTimeout(() => void this.refresh(), this.backoffMs);
      this.backoffMs = Math.min(this.backoffMs * 2, 60000);
    } finally {
      this.setState({ loading: false });
    }
  }

  private reached(): void {
    this.backoffMs = 1000;
    if (!this.state.reachable) this.setState({ reachable: true });
  }

  /** Deletes the copy when the server says that the session has ended. */
  private async isSignedOut(error: unknown): Promise<boolean> {
    if (!(error instanceof ApiError) || error.status !== 401) return false;
    const generation = this.generation;
    this.setState({ signedOut: true, snapshot: null, toasts: [] });
    this.tell("signed-out");
    await this.deleteCopy(generation);
    return true;
  }

  /** Deletes the copy of an ended session, again and again until it is gone, like a sign-out does. */
  private async deleteCopy(generation: number | undefined, delay = 1000): Promise<void> {
    try {
      await clearLocal(await this.db(), { expectedGeneration: generation });
    } catch {
      this.resetDb();
      setTimeout(() => void this.deleteCopy(generation, Math.min(delay * 2, 30000)), delay);
    }
  }

  /**
   * Sends one change. Throws when there was no answer: it may have been applied,
   * and sending the same op again is safe.
   */
  async change(op: Op): Promise<OpResponse> {
    const number = ++this.started;
    let response: OpResponse;
    try {
      response = await postOp(op);
    } catch (error) {
      if (await this.isSignedOut(error)) throw error;
      if (!(error instanceof ApiError) || error.status >= 500) {
        void this.refresh();
        throw error;
      }
      return { ok: false, result: null, error: { code: "invalid", message: error.message }, snapshot: this.state.snapshot! };
    }
    this.reached();
    await this.show(response.snapshot, number);
    return response;
  }

  pushToast(message: string, undo?: string): void {
    this.lastToastId += 1;
    const id = `t${this.lastToastId}`;
    this.setState({ toasts: [...this.state.toasts.slice(-1), { id, message, undo }] });
    setTimeout(() => this.dismissToast(id), Math.max(TOAST_MS, message.length * MS_PER_CHARACTER));
  }

  dismissToast(id: string): void {
    this.setState({ toasts: this.state.toasts.filter(toast => toast.id !== id) });
  }

  async signOut(): Promise<void> {
    this.enterPendingLogout(false);
    this.tell("signing-out");
    // The purge is retried with the logout until it is confirmed.
    this.purgePending = true;
    this.purgeGeneration = this.generation;
    await this.finishLogout();
  }

  private enterPendingLogout(retry = true): void {
    if (this.retryTimer) clearTimeout(this.retryTimer);
    this.retryTimer = null;
    this.setState({ signedOut: true, logoutPending: true, syncBlocked: false, snapshot: null, toasts: [] });
    if (retry && this.state.online) void this.finishLogout();
  }

  /** Retries an unfinished sign-out. Resolves once the server has ended the session. */
  finishLogout(): Promise<void> {
    if (!this.state.logoutPending) return Promise.resolve();
    this.loggingOut ??= this.attemptLogout().finally(() => {
      this.loggingOut = null;
    });
    return this.loggingOut;
  }

  /** Checks the sign-out marker again after it could not be read. */
  async recheck(): Promise<void> {
    // syncBlocked stays set until a read succeeds, so nothing private shows meanwhile.
    await this.startup();
  }

  private async attemptLogout(): Promise<void> {
    if (this.logoutTimer) clearTimeout(this.logoutTimer);
    this.logoutTimer = null;
    try {
      if (this.purgePending) {
        // Purge and mark the sign-out unfinished in one transaction, so a reload
        // never sees the session as ended while the server cookie is still valid.
        // Skipped when a newer session has taken over the data since this sign-out began.
        await clearLocal(await this.db(), { pendingLogout: true, expectedGeneration: this.purgeGeneration });
        this.purgePending = false;
      }
      // One attempt at a time across tabs, so a stale retry cannot end a newer session.
      const locks = typeof navigator === "undefined" ? undefined : navigator.locks;
      if (locks) await locks.request("subscription-tracker-logout", () => this.runLogout());
      else await this.runLogout();
    } catch {
      this.resetDb();
      const delay = this.logoutBackoffMs;
      this.logoutBackoffMs = Math.min(this.logoutBackoffMs * 2, 30000);
      this.logoutTimer = setTimeout(() => {
        this.logoutTimer = null;
        void this.finishLogout();
      }, delay);
      return;
    }
    this.logoutBackoffMs = 1000;
    this.setState({ logoutPending: false });
    this.tell("signed-out");
  }

  private async runLogout(): Promise<void> {
    const db = await this.db();
    // Another tab may have finished this sign-out already; the marker is the only truth.
    const generation = await readPendingLogout(db);
    if (generation === undefined) return;
    if (this.confirmedGeneration !== generation) {
      await postLogout(this.logoutTimeoutMs);
      this.confirmedGeneration = generation;
    }
    // Sign-in stays unavailable until the marker is confirmed gone, so a later
    // startup cannot log a fresh session out. A failure here retries only this step,
    // and a newer sign-out's marker is never removed.
    if (await finishPendingLogout(db, generation)) throw new Error("another sign-out is pending");
  }

  /** Asks for something beside the snapshot. The end of the session ends it here too. */
  private async ask<T>(request: () => Promise<T>): Promise<T> {
    try {
      return await request();
    } catch (error) {
      await this.isSignedOut(error);
      throw error;
    }
  }

  async exportJSON(): Promise<void> {
    try {
      await this.ask(downloadExport);
    } catch {
      if (!this.state.signedOut) this.pushToast("The export could not be downloaded.");
    }
  }

  fetchMe(): Promise<Me> {
    return this.ask(getMe);
  }

  fetchHistory(cursor: string, subscriptionId?: string): Promise<HistoryPage> {
    return this.ask(() => getHistory(cursor, subscriptionId));
  }

  async fetchSimilar(name: string): Promise<Subscription[]> {
    try {
      return this.state.online ? await this.ask(() => getSimilar(name)) : [];
    } catch {
      return [];
    }
  }
}

export type Gate = "logout-pending" | "sign-in" | "check-failed" | null;

/** What replaces the app, if anything. Nothing private shows while the sign-out state is unknown. */
export function gateFor(state: StoreState): Gate {
  if (state.signedOut) return state.logoutPending ? "logout-pending" : "sign-in";
  return state.syncBlocked ? "check-failed" : null;
}

/** Whether changes can be saved now. */
export function canChange(state: StoreState): boolean {
  return state.online && state.reachable;
}

let shared: Store | null = null;

export function getStore(): Store {
  shared ??= new Store();
  return shared;
}
