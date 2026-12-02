import { test, expect, Page } from "@playwright/test";

async function login(page: Page) {
  await page.goto("/");
  await page.locator("#form-username").fill("admin");
  await page.locator("#form-password").fill("test123");
  await Promise.all([page.waitForURL(url => url.pathname !== "/"), page.locator("form button[type=submit]").click()]);
}

async function configure(page: Page) {
  await login(page);
  await page.goto("/settings");
  await page.locator("#form-theme").selectOption("reeder");
  await Promise.all([
    page.waitForURL("**/settings"),
    page.locator("#form-theme").locator("xpath=ancestor::form").locator("button[type=submit]").last().click(),
  ]);
  await page.goto("/subscribe");
  await page.locator("#form-url").fill(`http://127.0.0.1:8096/fixtures/main.xml?shortcuts=${Date.now()}`);
  await Promise.all([
    page.waitForURL(/\/(unread|feeds|feed\/)/),
    page.locator("#form-url").locator("xpath=ancestor::form").locator("button[type=submit]").click(),
  ]);
  const feedID = Number(page.url().match(/\/feed\/(\d+)\//)?.[1]);
  if (!feedID) throw new Error(`fresh feed ID missing from ${page.url()}`);
  return feedID;
}

async function postJSON(page: Page, path: string, body: unknown) {
  const csrf = await page.locator("body").getAttribute("data-csrf-token") || "";
  return page.request.post(path, {headers:{"X-Csrf-Token":csrf, "Content-Type":"application/json"}, data:body});
}

test("article shortcuts target the rendered article when the retained list differs", async ({ page }) => {
  const feedID = await configure(page);
  await page.goto(`/feed/${feedID}/entries/all`);
  const companionID = Number(await page.locator(".rc-row").first().getAttribute("data-entry-id"));
  const targetID = Number(await page.locator(".rc-row").nth(1).getAttribute("data-entry-id"));
  expect(companionID).not.toBe(targetID);
  const initialRead = await postJSON(page, "/entry/status", {entry_ids:[targetID], status:"read"});
  expect(initialRead.ok()).toBeTruthy();
  const companionStar = await postJSON(page, `/entry/star/${companionID}`, {});
  expect(await companionStar.json()).toEqual({starred:true});
  await page.goto(`/feed/${feedID}/entries/starred`);
  await expect(page.locator(`.rc-row[data-entry-id="${companionID}"]`)).toHaveCount(1);
  await expect(page.locator(`.rc-row[data-entry-id="${targetID}"]`)).toHaveCount(0);
  await page.evaluate(url => (window as any).picofluxReederNavigate(url), `/starred/feed/${feedID}/entry/${targetID}`);
  await expect(page).toHaveURL(new RegExp(`/starred/feed/${feedID}/entry/${targetID}$`));
  await expect(page.locator(".rc-doc")).toBeVisible();
  await expect(page.locator(`.rc-row[data-entry-id="${companionID}"]`)).toHaveCount(1);
  await expect(page.locator(`.rc-row[data-entry-id="${targetID}"]`)).toHaveCount(0);
  await expect(page.locator(`form[action$='/entry/star/${targetID}'] button`)).toHaveAttribute("aria-label", /Star/i);

  const starResponse = page.waitForResponse(response => response.url().includes(`/entry/star/${targetID}`) && response.request().method() === "POST");
  await page.keyboard.press("s");
  expect(await (await starResponse).json()).toEqual({starred:true});
  await expect(page.locator(`form[action$='/entry/star/${targetID}'] button`)).toHaveAttribute("aria-label", /Unstar/i);

  const readResponse = page.waitForResponse(response => response.url().endsWith("/entry/status") && response.request().method() === "POST");
  await page.keyboard.press("m");
  const readRequest = await readResponse;
  const readPayload = readRequest.request().postDataJSON();
  expect(readPayload.entry_ids).toBe(String(targetID));
  expect(readPayload.status).toBe("unread");

  const companionRead = await postJSON(page, `/entry/status`, {entry_ids:[companionID], status:"read"});
  expect(companionRead.ok()).toBeTruthy();
  await page.goto(`/feed/${feedID}/entries/all`);
  const listStar = page.locator(`.rc-row[data-entry-id="${targetID}"]`);
  await expect(listStar).toHaveCount(1);
  await listStar.evaluate(row => {
    document.querySelectorAll(".rc-row.selected").forEach(selected => selected.classList.remove("selected"));
    row.classList.add("selected");
  });
  const listResponse = page.waitForResponse(response => response.url().includes(`/entry/star/${targetID}`) && response.request().method() === "POST");
  await page.keyboard.press("s");
  expect(await (await listResponse).json()).toEqual({starred:false});
});

test("article save shortcut uses its rendered form and respects a disabled button", async ({ page }) => {
  const feedID = await configure(page);
  const csrf = await page.locator("body").getAttribute("data-csrf-token") || "";
  const integration = await page.request.post("/integration", {form:{csrf, archiveorg_enabled:"1"}});
  expect([200, 301, 302, 303]).toContain(integration.status());
  await page.goto(`/feed/${feedID}/entries/all`);
  const id = Number(await page.locator(".rc-row").first().getAttribute("data-entry-id"));
  await page.goto(`/feed/${feedID}/entry/${id}`);
  const form = page.locator(`[data-pane=article] form[action$='/entry/save/${id}']`);
  await expect(form).toHaveCount(1);
  let saves = 0;
  await page.route(`**/entry/save/${id}`, async route => { saves++; await route.fulfill({status:200, body:"{}", contentType:"application/json"}); });
  const button = form.locator("button[type=submit]");
  await button.evaluate((element: HTMLButtonElement) => element.disabled = true);
  await page.keyboard.press("Shift+L");
  await page.waitForTimeout(150);
  expect(saves).toBe(0);
  await button.evaluate((element: HTMLButtonElement) => element.disabled = false);
  const saveRequest = page.waitForRequest(request => request.method() === "POST" && request.url().endsWith(`/entry/save/${id}`));
  await page.keyboard.press("Shift+L");
  await saveRequest;
  await expect.poll(() => saves).toBe(1);
});

test("article save shortcut is inert when no save action is rendered", async ({ page }) => {
  const feedID = await configure(page);
  const csrf = await page.locator("body").getAttribute("data-csrf-token") || "";
  const integration = await page.request.post("/integration", {form:{csrf}});
  expect([200, 301, 302, 303]).toContain(integration.status());
  await page.goto(`/feed/${feedID}/entries/all`);
  const id = Number(await page.locator(".rc-row").first().getAttribute("data-entry-id"));
  await page.goto(`/feed/${feedID}/entry/${id}`);
  await expect(page.locator("[data-pane=article] form[action*='/entry/save/']")).toHaveCount(0);
  let saves = 0;
  page.on("request", request => { if (request.method() === "POST" && /\/entry\/save\//.test(request.url())) saves++; });
  await page.keyboard.press("Shift+L");
  await page.waitForTimeout(200);
  expect(saves).toBe(0);
});
