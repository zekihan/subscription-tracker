import { addExample, change, expect, openTab, row, snapshot, test } from "./fixtures.ts";
import type { Page } from "@playwright/test";

async function installed(page: Page): Promise<void> {
  await expect.poll(() => page.evaluate(() => navigator.serviceWorker.controller !== null)).toBe(true);
}

test("shows the stored copy offline, read-only, and catches up afterwards", async ({ page, context, signIn }) => {
  await signIn();
  const ids = await addExample(page);
  await installed(page);
  await context.setOffline(true);
  const reload = await page.reload();
  expect(reload?.fromServiceWorker()).toBe(true);
  await expect(page.getByTestId("offline")).toHaveText("You are offline. This is from today 09:00.");
  await page.clock.setFixedTime("2027-01-20T10:00:00+03:00");
  await page.reload();
  await expect(page.getByTestId("offline")).toHaveText("You are offline. This is from 28 December 2026 09:00.");
  await expect(page.getByTestId("estimate")).toContainText("₺843,30");
  await expect(page.getByRole("button", { name: "Add", exact: true })).toBeDisabled();
  await expect(page.getByRole("button", { name: "Move" })).toBeDisabled();
  await row(page, "Netflix").click();
  for (const name of ["Edit", "Change price", "Record charge", "Mark as cancelled", "Remove"]) {
    await expect(page.getByRole("button", { name, exact: true })).toBeDisabled();
  }
  await page.getByRole("button", { name: "Back" }).click();
  await openTab(page, "Settings");
  await expect(page.getByTestId("sign-out")).toBeDisabled();
  await openTab(page, "Costs");
  await expect(page.getByTestId("month")).toContainText("Total₺1.146,80");

  await change(page, "end_subscription", { id: ids.Spotify, ends_on: "2026-12-01" });
  await context.setOffline(false);
  await expect(page.getByTestId("month")).toContainText("Total₺1.046,90");
  await expect(page.getByTestId("offline")).toHaveCount(0);
});

test("saves once when the answer to a change is lost", async ({ page, signIn }) => {
  await signIn();
  const ids = await addExample(page);
  await row(page, "Domain").click();
  await page.getByRole("button", { name: "Record charge" }).click();
  const record = page.getByRole("dialog");
  await record.getByRole("button", { name: "Extra" }).click();
  await record.getByLabel("Date", { exact: true }).fill("2026-12-12");
  await record.getByLabel("Amount").fill("2");

  const sent: string[] = [];
  let lose = 2;
  await page.route("**/api/ops", async route => {
    sent.push((route.request().postDataJSON() as { op_id: string }).op_id);
    lose -= 1;
    if (lose === 1) await route.fetch(); // Applied, but the answer never arrives.
    if (lose >= 0) await route.abort("connectionreset");
    else await route.continue();
  });
  await record.getByRole("button", { name: "Record", exact: true }).click();
  await expect(record.getByRole("alert")).toContainText("may or may not be saved");
  await expect(record.getByLabel("Amount")).toBeDisabled();
  await record.getByRole("button", { name: "Try again" }).click();
  await expect(record.getByRole("alert")).toContainText("may or may not be saved");
  await record.getByRole("button", { name: "Try again" }).click();
  await expect(record).toHaveCount(0);
  expect(new Set(sent).size).toBe(1);
  expect(sent).toHaveLength(3);
  const domain = (await snapshot(page)).subscriptions.find(sub => sub.id === ids.Domain);
  expect(domain?.charges.filter(charge => charge.kind === "extra")).toHaveLength(1);
});

test("asks again after an undo without an answer", async ({ page, signIn }) => {
  await signIn();
  await addExample(page);
  await page.goto("/history");
  const first = page.getByTestId("history").getByRole("listitem").first();
  await page.route("**/api/ops", route => route.abort("connectionreset"), { times: 1 });
  await first.getByRole("button", { name: "Undo" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Try again" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  const aws = (await snapshot(page)).subscriptions.find(sub => sub.name === "AWS");
  expect(aws?.charges).toEqual([]);
});

test("signing out clears every tab and the stored copy", async ({ page, context, signIn }) => {
  await signIn();
  await addExample(page);
  await installed(page);
  const other = await context.newPage();
  await other.goto(page.url());
  await expect(row(other, "Netflix")).toBeVisible();
  await openTab(page, "Settings");
  await page.getByTestId("sign-out").click();
  await expect(page.getByRole("link", { name: "Sign in" })).toBeVisible();
  await expect(other.getByText("Netflix")).toHaveCount(0);
  await expect(other.getByRole("link", { name: "Sign in" })).toBeVisible();
  await context.setOffline(true);
  await other.reload();
  await expect(other.getByText("there is no copy on this device yet")).toBeVisible();
  await expect(other.getByText("Netflix")).toHaveCount(0);
});

test("deletes the copy when the history finds that the session has ended", async ({ page, context, signIn }) => {
  await signIn();
  await addExample(page);
  await row(page, "Spotify").click();
  await context.clearCookies();
  await page.getByRole("button", { name: "History" }).click();
  await expect(page.getByRole("link", { name: "Sign in" })).toBeVisible();
  const stored = await page.evaluate(() => new Promise(resolve => {
    const opening = indexedDB.open("subscription-tracker");
    opening.onsuccess = () => {
      const reading = opening.result.transaction("snapshot").objectStore("snapshot").getAll();
      reading.onsuccess = () => resolve(reading.result.length);
    };
  }));
  expect(stored).toBe(0);
});

test("deletes the copy when the session has ended on the server", async ({ page, context, signIn }) => {
  await signIn();
  await addExample(page);
  await installed(page);
  await context.clearCookies();
  await page.reload();
  await expect(page.getByRole("link", { name: "Sign in" })).toBeVisible();
  await context.setOffline(true);
  await page.reload();
  await expect(page.getByText("there is no copy on this device yet")).toBeVisible();
});

test("other tabs hide everything while a sign-out can't reach the server", async ({ page, context, signIn }) => {
  await signIn();
  await addExample(page);
  const other = await context.newPage();
  await other.goto(page.url());
  await expect(row(other, "Netflix")).toBeVisible();
  await context.route("**/auth/logout", route => route.abort("connectionreset"));
  await openTab(page, "Settings");
  await page.getByTestId("sign-out").click();
  for (const tab of [page, other]) {
    await expect(tab.getByTestId("logout-pending")).toBeVisible();
    await expect(tab.getByText("Netflix")).toHaveCount(0);
  }
  await context.unroute("**/auth/logout");
  await other.getByRole("button", { name: "Retry sign-out" }).click();
  for (const tab of [page, other]) await expect(tab.getByRole("link", { name: "Sign in" })).toBeVisible();
});

test("goes on with the second step of an answer that was lost", async ({ page, signIn }) => {
  await signIn();
  await change(page, "add_subscription", {
    name: "Water", kind: "variable", currency: "TRY", interval_unit: "month", first_charge_on: "2026-11-20",
  });
  await page.reload();
  const list = page.getByTestId("to-check");
  await list.getByRole("button", { name: "No bill" }).click();
  await page.locator(".toast").getByRole("button", { name: "Undo" }).click();
  await expect(list).toBeVisible();
  // Neither the first nor the second step gets an answer at once.
  const lose = [true, false, true, false];
  await page.route("**/api/ops", route => lose.shift() ? route.abort("connectionreset") : route.continue());
  await list.getByRole("button", { name: "No bill" }).click();
  const retry = page.getByRole("dialog").getByRole("button", { name: "Try again" });
  await retry.click();
  await expect.poll(() => lose.length).toBe(1);
  await retry.click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(list).toHaveCount(0);
});

test("no bill stays out when the bill came before the lost answer was asked for again", async ({ page, signIn }) => {
  await signIn();
  const id = (await change(page, "add_subscription", {
    name: "Water", kind: "variable", currency: "TRY", interval_unit: "month", first_charge_on: "2026-11-20",
  })).subscription!.id;
  await page.reload();
  const list = page.getByTestId("to-check");
  await list.getByRole("button", { name: "No bill" }).click();
  await page.locator(".toast").getByRole("button", { name: "Undo" }).click();
  await expect(list).toBeVisible();
  // The answer says that the 0 was removed before. It is lost, and then the bill arrives.
  await page.route("**/api/ops", async route => {
    await route.fetch();
    await route.abort("connectionreset");
  }, { times: 1 });
  await list.getByRole("button", { name: "No bill" }).click();
  const retry = page.getByRole("dialog").getByRole("button", { name: "Try again" });
  await expect(retry).toBeVisible();
  await change(page, "record_charges", { id, charges: [{ date: "2026-11-20", amount: "70", currency: "TRY" }] });
  await retry.click();
  await expect(page.getByText("This was changed elsewhere meanwhile, so nothing was saved. Look at it again.")).toBeVisible();
  const water = (await snapshot(page)).subscriptions.find(sub => sub.id === id)!;
  expect(water.charges.map(({ amount }) => amount.minor)).toEqual([7000]);
});
