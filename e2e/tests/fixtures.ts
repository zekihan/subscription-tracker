import { spawn } from "node:child_process";
import { mkdtemp, rm } from "node:fs/promises";
import { createServer as createHTTPServer } from "node:http";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { test as base, expect } from "@playwright/test";
import type { Page } from "@playwright/test";
import type { OpResponse, OpResult, Snapshot } from "../../web/src/types.ts";

const bin = fileURLToPath(new URL("../.bin/", import.meta.url));

const RATES: Record<string, number> = { USD: 50, EUR: 60, JPY: 0.25 };

type Provider = { issuer: string; clientId: string; clientSecret: string; subject: string };

function start(binary: string, env = process.env) {
  const child = spawn(join(bin, binary), [], { env, stdio: ["ignore", "pipe", "pipe"] });
  let stdout = "";
  let stderr = "";
  let stopped = "";
  child.stdout.setEncoding("utf8").on("data", chunk => { stdout += chunk; });
  child.stderr.setEncoding("utf8").on("data", chunk => { stderr += chunk; });
  child.once("error", error => { stopped = error.message; });
  const closed = new Promise<void>(resolve => child.once("close", (code, signal) => {
    stopped ||= `Exited with ${signal ?? code}`;
    resolve();
  }));

  return {
    stdout: () => stdout,
    assertRunning() {
      if (stopped) throw new Error(`${binary}: ${stopped}\n${stderr}`);
    },
    async stop() {
      if (!stopped) child.kill();
      const deadline = setTimeout(() => child.kill("SIGKILL"), 3_000);
      try { await closed; } finally { clearTimeout(deadline); }
    },
  };
}

async function availablePort(): Promise<number> {
  const listener = createServer();
  await new Promise<void>((resolve, reject) => {
    listener.once("error", reject);
    listener.listen(0, "127.0.0.1", resolve);
  });
  const address = listener.address();
  await new Promise<void>((resolve, reject) => listener.close(error => error ? reject(error) : resolve()));
  if (!address || typeof address === "string") throw new Error("No loopback port was allocated");
  return address.port;
}

/** Answers like the exchange rate service, with the same rate on every day. */
async function startRates(): Promise<{ url: string; stop: () => Promise<void> }> {
  const server = createHTTPServer((request, response) => {
    const query = new URL(request.url ?? "/", "http://127.0.0.1").searchParams;
    const base = query.get("base") ?? "";
    const days = [];
    const last = query.get("to") ?? "";
    for (let day = query.get("from") ?? ""; day && day <= last; day = dayAfter(day)) {
      if (RATES[base]) days.push({ date: day, base, quote: "TRY", rate: RATES[base] });
    }
    response.setHeader("Content-Type", "application/json");
    response.end(JSON.stringify(days));
  });
  const port = await availablePort();
  await new Promise<void>(resolve => server.listen(port, "127.0.0.1", resolve));
  return {
    url: `http://127.0.0.1:${port}`,
    stop: () => new Promise(resolve => {
      server.close(() => resolve());
      server.closeAllConnections();
    }),
  };
}

function dayAfter(day: string): string {
  return new Date(Date.parse(`${day}T00:00:00Z`) + 86_400_000).toISOString().slice(0, 10);
}

export const test = base.extend<{ signIn: () => Promise<void> }, { provider: Provider; rates: string }>({
  rates: [async ({}, use) => {
    const rates = await startRates();
    try { await use(rates.url); } finally { await rates.stop(); }
  }, { scope: "worker" }],

  provider: [async ({}, use) => {
    const provider = start("mockidp");
    try {
      await expect.poll(() => {
        provider.assertRunning();
        return provider.stdout();
      }).toContain("\n");
      await use(JSON.parse(provider.stdout()) as Provider);
    } finally {
      await provider.stop();
    }
  }, { scope: "worker" }],

  baseURL: async ({ provider, rates }, use) => {
    const address = `127.0.0.1:${await availablePort()}`;
    const url = `http://${address}`;
    const directory = await mkdtemp(join(tmpdir(), "subscription-tracker-e2e-"));
    const server = start("subscription-tracker", {
      ...process.env,
      PUBLIC_URL: url,
      LISTEN_ADDR: address,
      METRICS_ADDR: "",
      COOKIE_INSECURE: "true",
      DB_PATH: join(directory, "subscription-tracker.db"),
      BACKUP_DIR: "",
      OIDC_ISSUER: provider.issuer,
      OIDC_CLIENT_ID: provider.clientId,
      OIDC_CLIENT_SECRET: provider.clientSecret,
      OWNER_SUBJECT: provider.subject,
      MCP_CLIENT_ID: "",
      EXCHANGE_RATES_URL: rates,
      TIME_ZONE: "Europe/Istanbul",
    });
    try {
      await expect.poll(async () => {
        server.assertRunning();
        const response = await fetch(`${url}/healthz`).catch(() => null);
        await response?.body?.cancel();
        return response?.status;
      }).toBe(200);
      await use(url);
    } finally {
      await server.stop();
      await rm(directory, { recursive: true, force: true });
    }
  },

  signIn: async ({ page }, use) => {
    await use(async () => {
      // The day of the server.
      await page.clock.setFixedTime("2026-12-28T09:00:00+03:00");
      await page.goto("/");
      await page.getByRole("link", { name: "Sign in" }).click();
      await expect(page.getByRole("navigation", { name: "Screens" })).toBeVisible();
    });
  },
});

export async function snapshot(page: Page): Promise<Snapshot> {
  const response = await page.request.get("/api/snapshot");
  await expect(response).toBeOK();
  return await response.json() as Snapshot;
}

let ops = 0;

/** Makes a change as another tab would. */
export async function change(page: Page, type: string, input: object): Promise<OpResult> {
  ops += 1;
  const { revs: seen } = await snapshot(page);
  const response = await page.request.post("/api/ops", {
    headers: { "X-Subscription-Tracker-Request": "1" },
    data: { op_id: `01ARZ3NDEKTSV4RRFFQ6${String(ops).padStart(6, "0")}`, type, input, seen },
  });
  const body = await response.json() as OpResponse;
  expect(body.error).toBeNull();
  if (!body.result) throw new Error("no result");
  return body.result;
}

/** The worked example of the design. Everything in it is made up. */
export async function addExample(page: Page): Promise<Record<string, string>> {
  const card = await change(page, "save_payment_method", { name: "Main card", last_digits: "1234", expires: "2027-01" });
  const family = { tags: ["family"], members: ["me", "Mom", "Sister"], paid_with: card.payment_method!.id, account: "me@example.com" };
  const homelab = { tags: ["homelab"], currency: "USD" };
  const subs: Record<string, object> = {
    Spotify: { ...family, amount: "99.90", currency: "TRY", interval_unit: "month", first_charge_on: "2025-06-05" },
    Netflix: { ...family, seats: 4, amount: "229.90", currency: "TRY", interval_unit: "month", first_charge_on: "2026-03-14" },
    AWS: { ...homelab, kind: "variable", interval_unit: "month", first_charge_on: "2026-10-03" },
    Domain: { ...homelab, amount: "10.44", interval_unit: "year", first_charge_on: "2025-12-10" },
    VPN: { ...homelab, amount: "96", interval_unit: "year", interval_count: 2, first_charge_on: "2025-02-20", notice_days: 7 },
  };
  const ids: Record<string, string> = {};
  for (const [name, input] of Object.entries(subs)) {
    ids[name] = (await change(page, "add_subscription", { name, ...input })).subscription!.id;
  }
  await change(page, "change_price", { id: ids.Netflix, amount: "289.90", from: "2026-12-14" });
  await change(page, "record_charges", { id: ids.AWS, charges: [
    { date: "2026-10-03", amount: "4.10", currency: "USD" },
    { date: "2026-11-03", amount: "3.80", currency: "USD" },
    { date: "2026-12-03", amount: "4.70", currency: "USD" },
  ] });
  await page.reload();
  await expect(row(page, "AWS")).toBeVisible();
  return ids;
}

/** One subscription in the list on Home. */
export function row(page: Page, name: string) {
  return page.getByTestId("subscriptions").getByRole("button", { name: new RegExp(`^${name}`) });
}

export async function openTab(page: Page, name: string): Promise<void> {
  await page.getByRole("navigation", { name: "Screens" }).getByRole("button", { name }).click();
}

export { expect };
