import { readFile } from "node:fs/promises";
import { addExample, change, expect, openTab, row, snapshot, test } from "./fixtures.ts";

test("shows the worked example of the design", async ({ page, signIn }) => {
  await signIn();
  await addExample(page);
  const soFar = page.getByTestId("so-far");
  const estimate = page.getByTestId("estimate");
  await expect(soFar).toContainText("₺1.146,80");
  await expect(soFar).toContainText("nothing more due");
  await expect(estimate).toContainText("₺843,30");
  await expect(estimate).toContainText("₺10.119,60 a year");
  const subs = page.getByTestId("subscriptions").getByRole("listitem");
  await expect(subs).toHaveText([/^AWS.*₺210,00/, /^Spotify.*₺99,90/, /^Netflix.*₺289,90/, /^VPN.*₺200,00/, /^Domain.*₺43,50/]);

  const coming = page.getByRole("region", { name: "Coming up" });
  await expect(coming.getByRole("listitem")).toHaveText([
    /20Feb.*VPN.*every 2 years, cancel by 13 Feb.*₺4\.800,00\$96,00/, /10Dec.*Domain.*yearly.*₺522,00\$10,44/, /3 monthly charges in the next 30 days.*₺599,80/,
  ]);
  await coming.getByRole("button", { name: /3 monthly charges/ }).click();
  await expect(coming.getByRole("listitem").filter({ hasText: "AWS" })).toContainText("about ₺210,00");

  await page.getByRole("button", { name: "homelab", exact: true }).click();
  await expect(estimate).toContainText("₺453,50");
  await expect(subs).toHaveCount(3);

  await openTab(page, "Costs");
  await page.getByRole("button", { name: "All", exact: true }).click();
  const month = page.getByTestId("month");
  await expect(month.getByRole("listitem")).toHaveText([
    "Domain, yearly₺522,00", "Netflix₺289,90", "AWS₺235,00", "Spotify₺99,90", "Total₺1.146,80",
  ]);
  await page.getByRole("button", { name: /^November 2026/ }).click();
  await expect(month).toContainText("Total₺519,80");
  await page.getByRole("button", { name: /^February 2027, scheduled/ }).click();
  await expect(month).toContainText("VPN, every 2 years₺4.800,00");
  await page.getByLabel("Used by").selectOption("Mom");
  await expect(month).toContainText("Total₺389,80");
  await page.getByRole("button", { name: "A year earlier" }).click();
  await expect(page.getByRole("heading", { name: "February 2026, actual" })).toBeVisible();
  await expect(month).toContainText("Total₺99,90");
});

test("adds a subscription and offers what is there already", async ({ page, signIn }) => {
  await signIn();
  await page.getByRole("button", { name: "Add", exact: true }).click();
  const add = page.getByRole("dialog", { name: "Add subscription" });
  await add.getByLabel("Name", { exact: true }).fill("Music");
  await add.getByLabel("Amount").fill("1.299,9");
  await add.getByRole("button", { name: "Yearly" }).click();
  await add.getByLabel("First charge date").fill("2026-02-28");
  await add.getByLabel("Bills on day").selectOption("31");
  await add.getByText("Trial, end date and more").click();
  await add.getByLabel("Tags").fill("family, music");
  await add.getByLabel("Notes").fill("https://music.example.com/plan");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Music" })).toBeVisible();
  await expect(page.getByTestId("lead")).toContainText("₺108,33");
  await expect(page.getByTestId("lead")).toContainText("₺1.299,90 per year");
  await expect(page.getByRole("link", { name: "https://music.example.com/plan" })).toBeVisible();
  const [music] = (await snapshot(page)).subscriptions;
  expect(music).toMatchObject({ name: "Music", tags: ["family", "music"], price: { interval_unit: "year", billing_day: 31, first_charge_on: "2026-02-28" } });

  await page.getByRole("button", { name: "Back" }).click();
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await add.getByLabel("Name", { exact: true }).fill("Music Student");
  await expect(add.getByText("Similar: Music")).toBeVisible();
  await add.getByLabel("Amount").fill("twelve");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await expect(add.getByRole("alert")).toContainText("“twelve” is not an amount in TRY");
  await add.getByLabel("Amount").fill("12");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await expect(add.getByRole("alert")).toContainText("There is a similar one");
  await add.getByLabel("This is a second one").check();
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Music Student" })).toBeVisible();
  expect((await snapshot(page)).subscriptions).toHaveLength(2);
});

test("changes a price, records a statement line, ends and resumes, each with undo", async ({ page, signIn }) => {
  await signIn();
  await addExample(page);
  const soFar = page.getByTestId("so-far");
  const estimate = page.getByTestId("estimate");
  const back = () => page.getByRole("button", { name: "Back" }).click();
  const undo = async () => {
    await page.locator(".toast").getByRole("button", { name: "Undo" }).last().click();
    await expect(page.locator(".toast").filter({ hasText: "Undone" })).toBeVisible();
  };

  await row(page, "AWS").click();
  await page.getByRole("button", { name: "Record charge" }).click();
  const record = page.getByRole("dialog", { name: "AWS: record charge" });
  await record.getByRole("button", { name: "Card statement" }).click();
  await record.getByLabel("Date", { exact: true }).fill("2026-12-29");
  await record.getByLabel("Amount", { exact: true }).fill("242,38");
  await record.getByRole("button", { name: "Record", exact: true }).click();
  await expect(record.getByRole("alert")).toHaveText("Date must not be in the future.");
  await record.getByLabel("Date", { exact: true }).fill("2026-12-04");
  await record.getByRole("button", { name: "Record", exact: true }).click();
  await expect(page.getByTestId("charges").getByRole("listitem").first()).toHaveText("4 Decemberon the card statement, $4,70₺242,38");
  await back();
  await expect(soFar).toContainText("₺1.154,18");
  await expect(estimate).toContainText("₺843,30");
  await undo();
  await expect(soFar).toContainText("₺1.146,80");

  await row(page, "Netflix").click();
  await page.getByRole("button", { name: "Mark as cancelled" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Mark as cancelled" }).click();
  await expect(page.getByTestId("lead")).toContainText("until it ends on 14 January");
  await page.getByRole("button", { name: "Resume" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Resume" }).click();
  await expect(page.getByTestId("lead")).toContainText("next charge 14 January");
  await undo();
  await expect(page.getByTestId("lead")).toContainText("until it ends on 14 January");

  await back();
  await row(page, "Spotify").click();
  await page.getByRole("button", { name: "Change price" }).click();
  const price = page.getByRole("dialog", { name: "Spotify: change price" });
  await price.getByLabel("Amount").fill("119,90");
  await price.getByLabel("From", { exact: true }).fill("2026-11-20");
  await price.getByRole("button", { name: "Save" }).click();
  await expect(page.getByTestId("lead")).toContainText("Since 5 December 2026₺119,90");
  await back();
  await expect(soFar).toContainText("₺1.166,80");
  await expect(estimate).toContainText("₺863,30");

  await openTab(page, "Settings");
  await page.getByRole("button", { name: /^History/ }).click();
  const history = page.getByTestId("history").getByRole("listitem");
  await expect(history.first()).toContainText("Spotify: ₺119,90, monthly from 5 December");
  await history.first().getByRole("button", { name: "Undo" }).click();
  await expect(history.first()).toContainText(/undone|undid/i);
  await back();
  await openTab(page, "Home");
  await expect(estimate).toContainText("₺843,30");
});

test("clears the lines to check", async ({ page, signIn }) => {
  await signIn();
  const ids = await addExample(page);
  await change(page, "record_charges", { id: ids.Domain, charges: [{ date: "2026-07-01", amount: "10.44", currency: "USD" }] });
  await change(page, "record_charges", { id: ids.Spotify, charges: [{ date: "2026-12-05", amount: "109.90", currency: "TRY" }] });
  await page.reload();
  const list = page.getByTestId("to-check");
  await expect(list.getByRole("listitem")).toHaveCount(3);

  await list.getByRole("button", { name: "Dismiss" }).click();
  await expect(list.getByRole("listitem")).toHaveCount(2);
  await list.getByRole("button", { name: "Keep price" }).click();
  await expect(list.getByRole("listitem")).toHaveCount(1);
  await row(page, "Spotify").click();
  await page.getByTestId("charges").getByRole("button", { name: /^5 December/ }).click();
  await page.getByRole("dialog").getByRole("button", { name: /price kept/ }).click();
  await page.getByLabel("The price stays").uncheck();
  await page.getByRole("button", { name: "Correct" }).click();
  await page.getByRole("button", { name: "Back" }).click();
  await expect(list.getByRole("listitem")).toHaveCount(2);
  await list.getByRole("button", { name: "Change price" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Save" }).click();
  await expect(row(page, "Spotify")).toContainText("₺109,90");
  await expect(list.getByRole("listitem")).toHaveCount(1);

  await list.getByRole("button", { name: "Move" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Add a new card" }).click();
  const added = page.getByRole("dialog", { name: "Add payment method" });
  await added.getByLabel("Name").fill("New card");
  await added.getByLabel("Last four digits").fill("5678");
  await added.getByRole("button", { name: "Add" }).click();
  await page.getByRole("dialog", { name: "Move subscriptions" }).getByRole("button", { name: "Move" }).click();
  await expect(list).toHaveCount(0);

  await row(page, "Domain").click();
  await page.getByText("Removed charges").click();
  await page.getByRole("button", { name: "Count it" }).click();
  await expect(page.getByTestId("charges").getByRole("listitem")).toHaveCount(3);
});

test("exports everything and opens pages by their address", async ({ page, signIn }) => {
  await signIn();
  const ids = await addExample(page);
  await openTab(page, "Settings");
  const [download] = await Promise.all([page.waitForEvent("download"), page.getByTestId("export").click()]);
  expect(download.suggestedFilename()).toMatch(/^subscription-tracker.*\.json$/);
  const exported = JSON.parse(await readFile(await download.path(), "utf8")) as { subscriptions: unknown[] };
  expect(exported.subscriptions).toHaveLength(5);
  await page.goto(`/subscriptions/${ids.VPN}`);
  await expect(page.getByRole("heading", { name: "VPN" })).toBeVisible();
  await expect(page.getByTestId("lead")).toContainText("Cancel by 13 February to avoid the charge on 20 February");
  await page.goto("/costs");
  await expect(page.getByTestId("month")).toContainText("Total₺1.146,80");
});

test("resumes a paused plan that never stopped", async ({ page, signIn }) => {
  await signIn();
  const { subscription } = await change(page, "add_subscription", {
    name: "Gym", amount: "500", interval_unit: "month", first_charge_on: "2026-08-05", ends_on: "2026-10-05",
  });
  await change(page, "resume_subscription", { id: subscription!.id, first_charge_on: "2027-03-05" });
  await page.goto(`/subscriptions/${subscription!.id}`);
  await page.getByRole("button", { name: "Resume" }).click();
  const sheet = page.getByRole("dialog");
  await expect(sheet).toContainText("It ended on 5 October.");
  await sheet.getByLabel("It never stopped").check();
  await sheet.getByRole("button", { name: "Resume" }).click();
  await expect(page.getByTestId("charges").getByRole("listitem")).toHaveCount(5);
});

test("edits only what was changed", async ({ page, signIn }) => {
  await signIn();
  const { subscription } = await change(page, "add_subscription", {
    name: "Plan", amount: "10", interval_unit: "month", first_charge_on: "2026-02-28", billing_day: 31,
    statement_names: ["EXAMPLE, INC"], tags: ["homelab"],
  });
  await page.goto(`/subscriptions/${subscription!.id}`);
  await page.getByRole("button", { name: "Edit" }).click();
  await page.getByLabel("Notes").fill("Yearly is cheaper");
  await page.getByLabel("Names on receipts").fill("EXAMPLE, INC\nPLAN");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Yearly is cheaper")).toBeVisible();
  await page.getByRole("button", { name: /^Since 28 February/ }).click();
  await page.getByLabel("Bills on day").selectOption("28");
  await page.getByRole("button", { name: "Correct" }).click();
  await expect(page.getByTestId("charges").getByRole("listitem").first()).toContainText("28 December");
  expect((await snapshot(page)).subscriptions[0]).toMatchObject({
    statement_names: ["EXAMPLE, INC", "PLAN"], tags: ["homelab"], price: { billing_day: 28 },
  });
});

test("says no bill again after it was undone", async ({ page, signIn }) => {
  await signIn();
  await change(page, "add_subscription", {
    name: "Water", kind: "variable", currency: "TRY", interval_unit: "month", first_charge_on: "2026-11-20",
  });
  await page.reload();
  const list = page.getByTestId("to-check");
  await list.getByRole("button", { name: "No bill" }).click();
  await expect(list).toHaveCount(0);
  await page.locator(".toast").getByRole("button", { name: "Undo" }).click();
  await list.getByRole("button", { name: "No bill" }).click();
  await expect(list).toHaveCount(0);
});

const OUTDATED = /^This was changed elsewhere meanwhile, so nothing is saved yet/;

test("an open form writes nothing back over a newer correction", async ({ page, signIn }) => {
  await signIn();
  const save = async (label: string) => {
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("button", { name: label, exact: true }).click();
    await expect(dialog.getByRole("alert")).toHaveText(OUTDATED);
  };
  const ids = await addExample(page);
  const spotify = async () => (await snapshot(page)).subscriptions.find(sub => sub.id === ids.Spotify)!;

  await page.goto(`/subscriptions/${ids.Spotify}`);
  await page.getByRole("button", { name: /^Since 5 June/ }).click();
  await change(page, "update_price", { price_id: (await spotify()).price.id, amount: "109.90" });
  await page.getByRole("dialog").getByRole("button", { name: "Yearly" }).click();
  await save("Correct");
  await expect(page.getByLabel("Amount")).toHaveValue("109,90");
  await expect(page.getByRole("button", { name: "Yearly" })).toHaveAttribute("aria-pressed", "true");
  expect((await spotify()).price.interval_unit).toBe("month");
  await page.getByRole("dialog").getByRole("button", { name: "Correct" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect((await spotify()).price).toMatchObject({ amount: { minor: 10990 }, interval_unit: "year" });

  await page.goto(`/subscriptions/${ids.AWS}`);
  await page.getByTestId("charges").getByRole("button", { name: /^3 December/ }).click();
  await page.getByRole("dialog").getByRole("button", { name: /^3 December/ }).click();
  const bill = (await snapshot(page)).subscriptions.find(sub => sub.id === ids.AWS)!.charges[0].receipt!;
  await change(page, "update_charge", { charge_id: bill.id, amount: "4.90" });
  await page.getByRole("dialog").getByText("More", { exact: true }).click();
  await page.getByLabel("Note").fill("two servers");
  await save("Correct");
  await expect(page.getByLabel("Amount", { exact: true })).toHaveValue("4,90");
  await page.getByRole("dialog").getByRole("button", { name: "Correct" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect((await snapshot(page)).subscriptions.find(sub => sub.id === ids.AWS)!.charges[0].receipt)
    .toMatchObject({ amount: { minor: 490 }, note: "two servers" });

  await page.goto("/payment-methods");
  await page.getByRole("button", { name: "Edit" }).click();
  const [card] = (await snapshot(page)).payment_methods;
  await change(page, "save_payment_method", { id: card.id, expires: "2031-01" });
  await page.getByRole("dialog").getByLabel("Name").fill("Old card");
  await save("Save");
  await expect(page.getByLabel("Year")).toHaveValue("2031");
  await page.getByRole("dialog").getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Old card 1234")).toBeVisible();
  expect((await snapshot(page)).payment_methods[0]).toMatchObject({ name: "Old card", expires: "2031-01" });
});

test("names what is due without a known amount, and draws a month below zero", async ({ page, signIn }) => {
  await signIn();
  await change(page, "add_subscription", {
    name: "Water", kind: "variable", currency: "TRY", interval_unit: "month", first_charge_on: "2026-12-30",
  });
  // No rate is known for this one.
  await change(page, "add_subscription", {
    name: "Paper", amount: "5", currency: "GBP", interval_unit: "month", first_charge_on: "2026-12-31",
  });
  const { subscription } = await change(page, "add_subscription", {
    name: "Hotel", amount: "100", interval_unit: "year", first_charge_on: "2026-10-05",
  });
  await change(page, "record_charges", { id: subscription!.id, charges: [
    { source: "statement", kind: "refund", date: "2026-11-10", amount: "300", currency: "TRY" },
  ] });
  await page.reload();
  const soFar = page.getByTestId("so-far");
  await expect(soFar).toContainText("Water still due, amount unknown");
  await expect(soFar).toContainText("£5,00 still due, not converted yet");
  await expect(soFar).not.toContainText("nothing more due");

  await openTab(page, "Costs");
  const month = page.getByTestId("month");
  await expect(month).toContainText("Water, still dueunknown");
  await expect(month).toContainText("Still due, not converted yet£5,00");
  const november = page.getByRole("button", { name: /^November 2026, actual -₺300,00/ });
  await november.click();
  await expect(month).toContainText("Total-₺300,00");
  const bar = await page.locator(".col", { has: november }).locator("path.b").boundingBox();
  const zero = await page.locator("svg.plot g", { has: page.getByText("0", { exact: true }) }).locator("line").boundingBox();
  expect(bar!.height).toBeGreaterThan(10);
  expect(Math.abs(bar!.y - zero!.y)).toBeLessThan(2);
});

test("the price form follows the chosen day and says what became of the old one", async ({ page, signIn }) => {
  await signIn();
  const { subscription } = await change(page, "add_subscription", {
    name: "Plan", amount: "100", interval_unit: "month", first_charge_on: "2026-01-05",
  });
  const id = subscription!.id;
  await change(page, "change_price", { id, from: "2027-01-05", interval_unit: "year", amount: "1000" });
  await page.goto(`/subscriptions/${id}`);
  await page.getByRole("button", { name: "Change price" }).click();
  const sheet = page.getByRole("dialog");
  const chosen = (name: string) => sheet.getByRole("button", { name, exact: true });
  await expect(sheet.getByLabel("From", { exact: true })).toHaveValue("2027-01-05");
  await expect(chosen("Yearly")).toHaveAttribute("aria-pressed", "true");
  await expect(sheet).toContainText("From 5 January on ₺1.000,00 yearly");
  await sheet.getByLabel("From", { exact: true }).fill("2026-12-05");
  await expect(chosen("Monthly")).toHaveAttribute("aria-pressed", "true");
  await sheet.getByLabel("From", { exact: true }).fill("2027-01-05");
  await chosen("Monthly").click();
  await sheet.getByLabel("Amount").fill("110");
  await sheet.getByRole("button", { name: "Save" }).click();
  await expect(sheet).toHaveCount(0);
  expect((await snapshot(page)).subscriptions[0].prices[0])
    .toMatchObject({ first_charge_on: "2027-01-05", interval_unit: "month", amount: { minor: 11000 } });

  await change(page, "change_price", { id, from: "2027-01-05", amount: "100" });
  await page.reload();
  await page.getByRole("button", { name: "Change price" }).click();
  await sheet.getByLabel("It also bills on another day").check();
  await sheet.getByLabel("First charge on the new day").fill("2026-12-15");
  await sheet.getByRole("button", { name: "Save" }).click();
  await expect(page.locator(".toast")).toContainText("Plan: price changed. 5 December is no longer a billing date.");
});

test("an amount keeps the currency and interval that it was typed with", async ({ page, signIn }) => {
  await signIn();
  const { subscription } = await change(page, "add_subscription", {
    name: "Plan", amount: "500", interval_unit: "month", first_charge_on: "2026-01-05",
  });
  const id = subscription!.id;
  await change(page, "change_price", { id, first_charge_on: "2027-02-05", currency: "USD", interval_unit: "year", amount: "100" });
  await page.goto(`/subscriptions/${id}`);
  await page.getByRole("button", { name: "Change price" }).click();
  const sheet = page.getByRole("dialog");
  await sheet.getByLabel("From", { exact: true }).fill("2027-02-05");
  await expect(sheet.getByLabel("Currency")).toHaveValue("USD");
  await sheet.getByLabel("From", { exact: true }).fill("2027-01-05");
  await expect(sheet.getByLabel("Currency")).toHaveValue("TRY");
  await sheet.getByLabel("Amount").fill("600");
  await sheet.getByLabel("From", { exact: true }).fill("2027-02-05");
  await expect(sheet.getByLabel("Currency")).toHaveValue("TRY");
  await expect(sheet.getByRole("button", { name: "Monthly" })).toHaveAttribute("aria-pressed", "true");
  await sheet.getByRole("button", { name: "Save" }).click();
  await expect(sheet).toHaveCount(0);
  expect((await snapshot(page)).subscriptions[0].prices[0])
    .toMatchObject({ first_charge_on: "2027-02-05", interval_unit: "month", amount: { minor: 60000, currency: "TRY" } });

  // The same when it is resumed, where the day also decides on the price.
  const { subscription: old } = await change(page, "add_subscription", {
    name: "Old", amount: "50", interval_unit: "month", first_charge_on: "2026-01-05",
  });
  await change(page, "end_subscription", { id: old!.id, ends_on: "2026-04-05" });
  await change(page, "resume_subscription", { id: old!.id, first_charge_on: "2026-05-05", currency: "EUR", amount: "7" });
  await change(page, "end_subscription", { id: old!.id, ends_on: "2026-08-05" });
  await page.goto(`/subscriptions/${old!.id}`);
  await page.getByRole("button", { name: "Resume" }).click();
  await expect(sheet).toContainText("It starts again at €7,00.");
  await sheet.getByText("Another price than before").click();
  await sheet.getByLabel("Amount").fill("60");
  await sheet.getByLabel("First charge").fill("2026-04-20");
  await expect(sheet.getByLabel("Currency")).toHaveValue("EUR");
  await sheet.getByLabel("First charge").fill("2026-10-05");
  await sheet.getByRole("button", { name: "Resume" }).click();
  await expect(sheet).toHaveCount(0);
  const resumed = (await snapshot(page)).subscriptions.find(sub => sub.id === old!.id);
  expect(resumed!.price).toMatchObject({ amount: { minor: 6000, currency: "EUR" }, first_charge_on: "2026-10-05" });

  // A dollar amount doesn't become liras on a statement.
  await change(page, "add_subscription", { name: "Cloud", amount: "96", currency: "USD", interval_unit: "month", first_charge_on: "2026-12-05" });
  await page.goto("/");
  await row(page, "Cloud").click();
  await page.getByRole("button", { name: "Record charge" }).click();
  await expect(sheet.getByLabel("Amount", { exact: true })).toHaveValue("96,00");
  await sheet.getByRole("button", { name: "Card statement" }).click();
  await expect(sheet.getByLabel("Amount", { exact: true })).toHaveValue("");
});

test("a form that is out of date shows what is there now and keeps what was typed", async ({ page, signIn }) => {
  await signIn();
  const ids = await addExample(page);
  const spotify = async () => (await snapshot(page)).subscriptions.find(sub => sub.id === ids.Spotify)!;
  const dialog = page.getByRole("dialog");
  const alert = dialog.getByRole("alert");
  await page.goto(`/subscriptions/${ids.Spotify}`);

  // Only the amount is typed, and the interval was corrected meanwhile.
  await page.getByRole("button", { name: /^Since 5 June/ }).click();
  await change(page, "update_price", { price_id: (await spotify()).price.id, interval_unit: "year" });
  await dialog.getByLabel("Amount").fill("119,90");
  await dialog.getByRole("button", { name: "Correct" }).click();
  await expect(alert).toHaveText(OUTDATED);
  await expect(dialog.getByRole("button", { name: "Yearly" })).toHaveAttribute("aria-pressed", "true");
  await expect(alert).toContainText("The price is now ₺99,90 yearly, so enter the amount again.");
  await expect(dialog.getByLabel("Amount")).toHaveValue("");
  await dialog.getByRole("button", { name: "Correct" }).click();
  await expect(alert).toHaveText("The price is now ₺99,90 yearly, so enter the amount again.");
  expect((await spotify()).price).toMatchObject({ amount: { minor: 9990 }, interval_unit: "year" });
  await dialog.getByLabel("Amount").fill("119,90");
  await dialog.getByRole("button", { name: "Correct" }).click();
  await expect(dialog).toHaveCount(0);
  expect((await spotify()).price).toMatchObject({ amount: { minor: 11990 }, interval_unit: "year" });
  await change(page, "update_price", { price_id: (await spotify()).price.id, interval_unit: "month" });

  // The amount was typed in another currency.
  await page.reload();
  await page.getByRole("button", { name: /^Since 5 June/ }).click();
  await dialog.getByLabel("Amount").fill("99,90");
  await change(page, "update_price", { price_id: (await spotify()).price.id, amount: "9.99", currency: "USD" });
  await dialog.getByRole("button", { name: "Correct" }).click();
  await expect(alert).toContainText("The price is now $9,99 monthly, so enter the amount again.");
  await dialog.getByRole("button", { name: "Correct" }).click();
  await expect(dialog.getByLabel("Amount")).toHaveValue("");
  await expect(dialog.getByLabel("Currency")).toHaveValue("USD");
  expect((await spotify()).price.amount).toMatchObject({ minor: 999, currency: "USD" });
  await change(page, "update_price", { price_id: (await spotify()).price.id, amount: "119.90", currency: "TRY" });
  await page.reload();

  // A new charge changes nothing that the form shows.
  await page.getByRole("button", { name: /^Since 5 June/ }).click();
  await change(page, "record_charges", { id: ids.Spotify, charges: [{ kind: "refund", date: "2026-12-20", amount: "5", currency: "TRY" }] });
  await dialog.getByLabel("Amount").fill("99,90");
  await dialog.getByRole("button", { name: "Correct" }).click();
  await expect(alert).toHaveText(OUTDATED);
  await expect(dialog.getByLabel("Amount")).toHaveValue("99,90");
  await dialog.getByRole("button", { name: "Correct" }).click();
  await expect(dialog).toHaveCount(0);

  // Another price was added after the one that the new price starts from.
  await page.getByRole("button", { name: "Change price" }).click();
  await change(page, "change_price", { id: ids.Spotify, interval_unit: "year", from: "2027-01-05" });
  await dialog.getByLabel("Amount").fill("129,90");
  await dialog.getByRole("textbox", { name: "From" }).fill("2027-02-05");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(alert).toHaveText(OUTDATED);
  await expect(dialog.getByRole("button", { name: "Yearly" })).toHaveAttribute("aria-pressed", "true");
  await expect(dialog.getByRole("textbox", { name: "From" })).toHaveValue("2027-02-05");
  await expect(alert).toContainText("The price is now ₺99,90 yearly, so enter the amount again.");
  await dialog.getByLabel("Amount").fill("129,90");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog).toHaveCount(0);
  expect((await spotify()).prices[0]).toMatchObject({ amount: { minor: 12990 }, interval_unit: "year" });

  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await change(page, "update_subscription", { id: ids.Spotify, tags: ["music"], notes: "elsewhere" });
  await dialog.getByLabel("Notes").fill("typed");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(alert).toHaveText(OUTDATED);
  await expect(dialog.getByLabel("Tags")).toHaveValue("music");
  await expect(dialog.getByLabel("Notes")).toHaveValue("typed");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog).toHaveCount(0);
  expect(await spotify()).toMatchObject({ tags: ["music"], notes: "typed" });

  await page.getByRole("button", { name: "Mark as cancelled" }).click();
  await change(page, "end_subscription", { id: ids.Spotify, ends_on: "2027-04-05" });
  await dialog.getByRole("button", { name: "Mark as cancelled" }).click();
  await expect(alert).toHaveText(OUTDATED);
  await expect(dialog.getByLabel("Ends on")).toHaveValue("2027-04-05");
  await change(page, "remove_subscription", { id: ids.Spotify });
  await dialog.getByLabel("Ends on").fill("2027-05-05");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(alert).toHaveText("This was removed elsewhere meanwhile.");
});

test("a button that is out of date changes nothing", async ({ page, signIn }) => {
  await signIn();
  const hosting = await change(page, "add_subscription", {
    name: "Hosting", kind: "variable", currency: "USD", interval_unit: "month", first_charge_on: "2026-12-10",
  });
  const id = hosting.subscription!.id;
  await page.reload();
  const list = page.getByTestId("to-check");
  await expect(list.getByRole("button", { name: "No bill" })).toBeVisible();
  await change(page, "record_charges", { id, charges: [{ date: "2026-12-10", amount: "7", currency: "USD" }] });
  await list.getByRole("button", { name: "No bill" }).click();
  await expect(page.getByText("This was changed elsewhere meanwhile, so nothing was saved. Look at it again.")).toBeVisible();
  await expect(list.getByRole("button", { name: "No bill" })).toHaveCount(0);
  const { subscriptions } = await snapshot(page);
  expect(subscriptions.find(sub => sub.id === id)!.charges.map(({ amount }) => amount.minor)).toEqual([700]);
});

test("a plan that ends can be resumed, also with a new price before the end", async ({ page, signIn }) => {
  await signIn();
  const ids = await addExample(page);
  await change(page, "end_subscription", { id: ids.Spotify, ends_on: "2027-03-05" });
  await change(page, "change_price", { id: ids.Spotify, amount: "119.90", from: "2027-01-05" });
  await page.goto(`/subscriptions/${ids.Spotify}`);
  await expect(page.getByTestId("lead")).toContainText("until it ends on 5 March");
  await page.getByRole("button", { name: "Resume" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Resume" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Mark as cancelled" })).toBeVisible();
  expect((await snapshot(page)).subscriptions.find(sub => sub.id === ids.Spotify)).toMatchObject({ status: "active", ends_on: null });
});

test("dismissing doesn't remove what has become a pair meanwhile", async ({ page, signIn }) => {
  await signIn();
  const id = (await change(page, "add_subscription", {
    name: "Plan", amount: "100", currency: "TRY", interval_unit: "week", first_charge_on: "2026-11-02",
  })).subscription!.id;
  await change(page, "record_charges", { id, charges: [
    { source: "statement", amount: "60", currency: "TRY", date: "2026-12-08" },
    { source: "statement", amount: "100", currency: "TRY", date: "2026-12-05" },
    { amount: "60", currency: "TRY", date: "2026-12-02" },
  ] });
  await page.reload();
  const waiting = page.getByTestId("waiting");
  await expect(waiting).toHaveCount(2);
  const plan = async () => (await snapshot(page)).subscriptions.find(sub => sub.id === id)!;
  await change(page, "update_price", { price_id: (await plan()).price.id, interval_unit: "month" });
  await waiting.first().getByRole("button", { name: "Dismiss" }).click();
  await expect(page.getByText("This was changed elsewhere meanwhile, so nothing was saved. Look at it again.")).toBeVisible();
  await expect(waiting).toHaveCount(1);
  expect((await plan()).removed).toEqual([]);
});

test("a charge form asks again for an amount in another currency", async ({ page, signIn }) => {
  await signIn();
  const ids = await addExample(page);
  const dialog = page.getByRole("dialog");
  const aws = async () => (await snapshot(page)).subscriptions.find(sub => sub.id === ids.AWS)!;
  await page.goto(`/subscriptions/${ids.AWS}`);
  await page.getByTestId("charges").getByRole("button", { name: /^3 December/ }).click();
  await dialog.getByRole("button", { name: /^3 December/ }).click();
  await dialog.getByLabel("Amount").fill("5");
  await change(page, "update_charge", { charge_id: (await aws()).charges[0].receipt!.id, amount: "240", currency: "TRY" });
  await dialog.getByRole("button", { name: "Correct" }).click();
  await expect(dialog.getByRole("alert")).toContainText("The charge is now ₺240,00, so enter the amount again.");
  await dialog.getByRole("button", { name: "Correct" }).click();
  await expect(dialog.getByLabel("Amount")).toHaveValue("");
  expect((await aws()).charges[0].amount).toMatchObject({ minor: 24000, currency: "TRY" });
});

test("a trial with a paid month before its end can be resumed", async ({ page, signIn }) => {
  await signIn();
  const id = (await change(page, "add_subscription", {
    name: "Editor", amount: "20", currency: "USD", interval_unit: "month",
    trial_started_on: "2026-12-20", first_charge_on: "2027-01-10", ends_on: "2027-02-10",
  })).subscription!.id;
  await page.goto(`/subscriptions/${id}`);
  await expect(page.getByTestId("lead")).toContainText("after the free trial");
  await page.getByRole("button", { name: "Resume" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Resume" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Resume" })).toHaveCount(0);
  expect((await snapshot(page)).subscriptions.find(sub => sub.id === id)).toMatchObject({ status: "trial", ends_on: null });
});

test("a charge form suggests the price of its date", async ({ page, signIn }) => {
  await signIn();
  const id = (await change(page, "add_subscription", {
    name: "Editor", amount: "50", currency: "TRY", interval_unit: "month", first_charge_on: "2026-08-05",
  })).subscription!.id;
  await change(page, "change_price", { id, amount: "100", from: "2026-12-05" });
  await change(page, "change_price", { id, amount: "9", currency: "USD", from: "2026-10-05" });
  await change(page, "change_price", { id, amount: "50", currency: "TRY", from: "2026-11-05" });
  await change(page, "change_price", { id, kind: "variable", amount: null, currency: "USD", from: "2026-09-05" });
  await page.goto(`/subscriptions/${id}`);
  const dialog = page.getByRole("dialog");
  const amount = dialog.getByLabel("Amount", { exact: true });
  const currency = dialog.getByLabel("Currency");
  const date = dialog.getByLabel("Date", { exact: true });
  await page.getByTestId("charges").getByRole("button", { name: /^5 November/ }).click();
  await expect(amount).toHaveValue("50,00");
  await expect(dialog.getByText("The fixed price counts by itself.")).toBeVisible();
  await date.fill("2026-12-05");
  await expect(amount).toHaveValue("100,00");
  await date.fill("2026-10-05");
  await expect(amount).toHaveValue("9,00");
  await expect(currency).toHaveValue("USD");
  // A statement line is in lira, whatever the price is in.
  await dialog.getByRole("button", { name: "Card statement" }).click();
  await expect(amount).toHaveValue("");
  await dialog.getByRole("button", { name: "Receipt" }).click();
  await expect(amount).toHaveValue("9,00");
  await date.fill("2026-09-05");
  await expect(amount).toHaveValue("");
  await expect(dialog.getByText("The fixed price counts by itself.")).toHaveCount(0);
  // From here on it is the owner's amount, and it keeps its currency.
  await date.fill("2026-12-05");
  await amount.fill("60");
  await date.fill("2026-10-05");
  await expect(amount).toHaveValue("60");
  await expect(currency).toHaveValue("TRY");
  await date.fill("2026-11-05");
  await dialog.getByRole("button", { name: "Record", exact: true }).click();
  await expect(dialog).toHaveCount(0);

  // The price that can stay is that of the charge.
  await page.getByTestId("charges").getByRole("button", { name: /^5 November/ }).click();
  await dialog.getByRole("button", { name: /^5 November/ }).click();
  await expect(dialog.getByLabel("The price stays")).toBeVisible();
  await date.fill("2026-09-05");
  await expect(dialog.getByLabel("The price stays")).toHaveCount(0);
  await dialog.getByRole("button", { name: "Close" }).click();

  await page.getByTestId("charges").getByRole("listitem").filter({ hasText: "5 September" }).getByRole("button", { name: "No bill" }).click();
  await expect(page.getByTestId("charges").getByRole("button", { name: "No bill" })).toHaveCount(0);
  const { charges } = (await snapshot(page)).subscriptions.find(sub => sub.id === id)!;
  expect(charges.find(charge => charge.date === "2026-09-05")?.amount).toMatchObject({ minor: 0, currency: "USD" });
  expect(charges.find(charge => charge.date === "2026-11-05")?.amount).toMatchObject({ minor: 6000, currency: "TRY" });
});

test("a charge form fits the source that was corrected elsewhere", async ({ page, signIn }) => {
  await signIn();
  const ids = await addExample(page);
  const dialog = page.getByRole("dialog");
  const aws = async () => (await snapshot(page)).subscriptions.find(sub => sub.id === ids.AWS)!;
  await change(page, "record_charges", { id: ids.AWS, charges: [
    { source: "statement", kind: "extra", date: "2026-12-20", amount: "100", currency: "TRY", original_amount: "2", original_currency: "EUR" },
  ] });
  await page.goto(`/subscriptions/${ids.AWS}`);
  const extra = async () => (await aws()).charges.find(charge => charge.kind === "extra")!;
  const edit = async () => {
    await page.getByTestId("charges").getByRole("button", { name: /^20 December/ }).click();
    await dialog.getByRole("button", { name: /^20 December/ }).click();
  };
  const charge_id = (await extra()).statement!.id;

  // The foreign amount that was typed has no field any more.
  await edit();
  await dialog.getByLabel("Foreign amount it prints").fill("3");
  await dialog.getByText("More", { exact: true }).click();
  await dialog.getByLabel("Note").fill("first");
  await change(page, "update_charge", { charge_id, source: "receipt", amount: "2", currency: "EUR", original_amount: null, original_currency: null });
  await dialog.getByRole("button", { name: "Correct" }).click();
  await expect(dialog.getByRole("alert")).toHaveText(OUTDATED);
  await expect(dialog.getByLabel("Foreign amount it prints")).toHaveCount(0);
  await expect(dialog.getByRole("alert")).not.toContainText("enter the amount again");
  await dialog.getByRole("button", { name: "Correct" }).click();
  await expect(dialog).toHaveCount(0);
  expect((await extra()).receipt).toMatchObject({ amount: { minor: 200, currency: "EUR" }, original: null, note: "first" });

  // The other way round, the currency that was typed can't be that of a statement line.
  await page.reload();
  await edit();
  await dialog.getByLabel("Currency").selectOption("USD");
  await dialog.getByLabel("Amount").fill("3");
  await change(page, "update_charge", { charge_id, source: "statement", amount: "110", currency: "TRY" });
  await dialog.getByRole("button", { name: "Correct" }).click();
  await expect(dialog.getByRole("alert")).toContainText("The charge is now an extra of ₺110,00, so enter the amount again.");
  await expect(dialog.getByLabel("Currency").first()).toHaveValue("TRY");
  await dialog.getByLabel("Amount", { exact: true }).fill("120");
  await dialog.getByRole("button", { name: "Correct" }).click();
  await expect(dialog).toHaveCount(0);
  expect((await extra()).statement).toMatchObject({ amount: { minor: 12000, currency: "TRY" }, note: "first" });
});

test("moving asks again when the chosen card was removed", async ({ page, signIn }) => {
  await signIn();
  const ids = await addExample(page);
  const added = await change(page, "save_payment_method", { name: "Chosen" });
  await change(page, "save_payment_method", { name: "Another" });
  await page.goto("/payment-methods");
  const dialog = page.getByRole("dialog");
  const move = dialog.getByRole("button", { name: "Move", exact: true });
  await page.getByRole("button", { name: "Move subscriptions" }).click();
  const target = dialog.getByLabel("Move them to");
  await target.selectOption("Chosen");
  await change(page, "remove_payment_method", { id: added.payment_method!.id });
  await move.click();
  await expect(dialog.getByRole("alert")).toContainText("The chosen one was removed. Choose where to move them.");
  await expect(target).toHaveValue("");
  await move.click();
  await expect(target).toHaveValue("");
  const spotify = async () => (await snapshot(page)).subscriptions.find(sub => sub.id === ids.Spotify)!.paid_with?.name;
  expect(await spotify()).toBe("Main card");
  await target.selectOption("Another");
  await move.click();
  await expect(dialog).toHaveCount(0);
  expect(await spotify()).toBe("Another");
});

test("a chosen currency isn't kept for another amount", async ({ page, signIn }) => {
  await signIn();
  const id = (await change(page, "add_subscription", {
    name: "Editor", amount: "10", currency: "USD", interval_unit: "month", first_charge_on: "2026-08-05",
  })).subscription!.id;
  const editor = async () => (await snapshot(page)).subscriptions.find(sub => sub.id === id)!;
  const { price } = await editor();
  await page.goto(`/subscriptions/${id}`);
  const dialog = page.getByRole("dialog");
  for (const typed of [true, false]) {
    await page.getByRole("button", { name: "Record charge" }).click();
    await expect(dialog.getByLabel("Amount")).toHaveValue("10,00");
    await dialog.getByLabel("Currency").selectOption("EUR");
    if (typed) await dialog.getByLabel("Amount").fill("10,00");
    await change(page, "update_price", { price_id: price.id, amount: "20", currency: "TRY" });
    await dialog.getByRole("button", { name: "Record", exact: true }).click();
    await expect(dialog.getByRole("alert")).toContainText("The price is now ₺20,00 monthly, so enter the amount again.");
    await expect(dialog.getByLabel("Amount")).toHaveValue("");
    await expect(dialog.getByLabel("Currency")).toHaveValue("EUR");
    await dialog.getByRole("button", { name: "Close" }).click();
    await change(page, "update_price", { price_id: price.id, amount: "10", currency: "USD" });
    await page.reload();
  }
  expect((await editor()).charges.every(charge => charge.state === "assumed")).toBe(true);
});

test("the price can stay for an early payment whose date is corrected", async ({ page, signIn }) => {
  await signIn();
  const id = (await change(page, "add_subscription", {
    name: "Editor", kind: "variable", currency: "TRY", interval_unit: "month", first_charge_on: "2026-09-10",
  })).subscription!.id;
  await change(page, "change_price", { id, kind: "fixed", amount: "100", from: "2026-12-10" });
  await change(page, "record_charges", { id, charges: [{ date: "2026-12-08", amount: "110", currency: "TRY" }] });
  await page.goto(`/subscriptions/${id}`);
  const dialog = page.getByRole("dialog");
  await page.getByTestId("charges").getByRole("button", { name: /^8 December/ }).click();
  await dialog.getByRole("button", { name: /^8 December/ }).click();
  const stays = dialog.getByLabel("The price stays");
  await expect(stays).toBeVisible();
  await dialog.getByLabel("Date", { exact: true }).fill("2026-12-07");
  await expect(stays).toBeVisible();
  await stays.check();
  await dialog.getByRole("button", { name: "Correct" }).click();
  await expect(dialog).toHaveCount(0);
  const { charges } = (await snapshot(page)).subscriptions.find(sub => sub.id === id)!;
  expect(charges.find(charge => charge.receipt)).toMatchObject({ billing_date: "2026-12-10", receipt: { date: "2026-12-07", keep_price: true } });
});

test("a pause can be added to the past", async ({ page, signIn }) => {
  await signIn();
  const id = (await change(page, "add_subscription", {
    name: "Editor", amount: "100", currency: "TRY", interval_unit: "month", first_charge_on: "2026-01-05",
  })).subscription!.id;
  await change(page, "change_price", { id, amount: "200", from: "2026-09-05" });
  await page.goto(`/subscriptions/${id}`);
  const dialog = page.getByRole("dialog");
  await page.getByRole("button", { name: "Mark as cancelled" }).click();
  await dialog.getByLabel("Ends on").fill("2026-03-05");
  await dialog.getByRole("button", { name: "Mark as cancelled" }).click();
  await page.getByRole("button", { name: "Resume" }).click();
  await dialog.getByLabel("First charge").fill("2026-06-05");
  await dialog.getByRole("button", { name: "Resume" }).click();
  await expect(page.locator(".toast").last()).toContainText("The price from 5 September 2026 (₺200,00, monthly) applies again.");
  const { charges } = (await snapshot(page)).subscriptions.find(sub => sub.id === id)!;
  expect(charges.map(({ date, amount }) => [date.slice(5, 7), amount.minor / 100])).toEqual([
    ["12", 200], ["11", 200], ["10", 200], ["09", 200], ["08", 100], ["07", 100], ["06", 100], ["02", 100], ["01", 100],
  ]);
});

test("no line runs through the label in the chart", async ({ page, signIn }) => {
  await signIn();
  await addExample(page);
  await openTab(page, "Costs");
  const label = page.locator("svg.plot .lab");
  await expect(label).toHaveText("₺5.400 in February");
  const [order, halo, behind] = await label.evaluate(node => {
    const style = getComputedStyle(node);
    return [style.paintOrder, style.stroke, getComputedStyle(node.closest(".card")!).backgroundColor];
  });
  expect(order).toContain("stroke");
  expect(halo).toBe(behind);
});
