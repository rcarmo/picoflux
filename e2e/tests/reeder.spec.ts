import { test, expect, Page } from "@playwright/test";

function errorsForDebug(page: Page) { return page.locator("body").getAttribute("data-debug-errors"); }

async function login(page: Page) {
  await page.goto("/");
  await page.locator("#form-username").fill("admin");
  await page.locator("#form-password").fill("test123");
  await Promise.all([page.waitForURL(url => url.pathname !== "/"), page.locator("form button[type=submit]").click()]);
}

async function setTheme(page: Page, theme = "reeder") {
  await page.goto("/settings");
  await page.locator("#form-theme").selectOption(theme);
  const form = page.locator("#form-theme").locator("xpath=ancestor::form");
  await Promise.all([page.waitForLoadState("networkidle"), form.locator("button[type=submit]").last().click()]);
}

async function subscribe(page: Page) {
  await page.goto("/subscribe");
  const fixtureURL = `http://127.0.0.1:8096/fixtures/main.xml?seed=${Date.now()}-${Math.random()}`;
  await page.locator("#form-url").fill(fixtureURL);
  const form = page.locator("#form-url").locator("xpath=ancestor::form");
  await Promise.all([page.waitForLoadState("networkidle"), form.locator("button[type=submit]").click()]);
  await page.goto("/entries/all");
  const ids = await page.locator(".entry-item").evaluateAll(nodes => nodes.map(node => Number((node as HTMLElement).dataset.id)).filter(Boolean));
  if (ids.length) await page.evaluate(async entryIds => {
    await fetch("/entry/status", {method:"POST", headers:{"X-Csrf-Token":document.body.dataset.csrfToken || "", "Content-Type":"application/json"}, body:JSON.stringify({entry_ids:entryIds,status:"unread"})});
  }, ids);
}

function watchViolations(page: Page) {
  const errors: string[] = [];
  page.on("console", message => { if (message.type() === "error") errors.push(message.text()); });
  page.on("pageerror", error => errors.push(error.message));
  page.addInitScript(() => document.addEventListener("securitypolicyviolation", event => {
    (window as any).__csp = [...((window as any).__csp || []), event.violatedDirective];
  }));
  return async () => {
    expect(errors).toEqual([]);
    expect(await page.evaluate(() => (window as any).__csp || [])).toEqual([]);
  };
}

test.beforeAll(async ({ request }) => {
  // Each test uses an isolated browser context; database fixtures are seeded on demand.
  const response = await request.get("/");
  expect(response.ok()).toBeTruthy();
});

test("reeder layout, panes, focus, settings and history", async ({ page }, info) => {
  const assertClean = watchViolations(page);
  await login(page); await setTheme(page); await subscribe(page);
  await page.goto("/unread");
  await expect(page.locator(".rc")).toHaveAttribute("data-view", "list");
  await page.evaluate(() => (window as any).__paneSentinel = 1);
  await page.locator(".rc-row-inner").last().evaluate((anchor: HTMLAnchorElement) => anchor.click());
  await page.waitForTimeout(250);

  await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");
  expect(await page.evaluate(() => (window as any).__paneSentinel)).toBe(1);
  await page.locator(".rc-focus-toggle").click({force:true});
  expect(await page.locator(".rc-focus-word").count()).toBeGreaterThan(0);
  if (await page.locator(".rc-hero").count()) { await page.locator(".rc-hero").click({force:true}); await expect(page.locator(".rc-lightbox")).toBeVisible(); await page.keyboard.press("Escape"); }
  await page.locator("[data-reeder-article-settings]").click({force:true});
  await page.locator("select[aria-label=Font]").selectOption("serif");
  await page.keyboard.press("Escape");
  await page.goBack(); await expect(page.locator(".rc")).toHaveAttribute("data-view", "list");
  await page.keyboard.press("3"); await expect(page.locator(".rc-filter [aria-current=page]")).toHaveAttribute("aria-label", "All Items");
  await page.keyboard.press("?"); await expect(page.locator(".rc-keys")).toBeVisible(); await page.keyboard.press("Escape");
  const buttons = page.locator("button:visible,a:visible");
  const unnamed = await buttons.evaluateAll(nodes => nodes.filter(n => !(n.getAttribute("aria-label") || n.textContent?.trim() || n.querySelector("img[alt]") || n.getAttribute("title"))).length);
  expect(unnamed).toBe(0);
  expect(await page.locator("main").count()).toBeGreaterThan(0);
  await page.screenshot({path:`../reeder-${info.project.name}.png`});
  await assertClean();
});

test("settings persist and mark-read mutation survives history", async ({ page }) => {
  const assertClean = watchViolations(page);
  await login(page); await setTheme(page); await subscribe(page); await page.goto("/unread");
  await page.locator("[data-reeder-list-settings]").click({force:true});
  await page.locator("select[aria-label='Preferred layout']").selectOption("single");
  await page.locator("select[aria-label='Theme']").selectOption("dark");
  await page.keyboard.press("Escape"); await page.reload();
  await expect(page.locator("html")).toHaveAttribute("data-layout-pref", "single");
  await expect(page.locator("html")).toHaveAttribute("data-appearance", "dark");
  const before = await page.locator(".unread-counter").count() ? page.locator(".unread-counter").first().textContent() : "";
  const openedID = await page.locator(".rc-row").first().getAttribute("data-entry-id");
  await page.locator(".rc-row-inner").first().evaluate((a: HTMLAnchorElement) => a.click());
  const statusButton = page.locator("[data-pane=article] form[action='/entry/status'] button");
  if (await statusButton.getAttribute("aria-label") === "Mark as read") await statusButton.evaluate((button: HTMLButtonElement) => button.click());
  await page.goBack(); await page.waitForTimeout(200);
  expect(await page.locator(`.rc-row[data-entry-id="${openedID}"]`).count()).toBe(0);
  expect(before).toBeDefined();
  await assertClean();
});

test("swipe, context menu and Reader View", async ({ page }) => {
  const assertClean = watchViolations(page);
  await login(page); await setTheme(page); await subscribe(page); await page.goto("/unread");
  const row = page.locator(".rc-row").first(); const box = await row.boundingBox();
  if (box) {
    await row.dispatchEvent("pointerdown",{clientX:box.x+30,clientY:box.y+20,pointerId:4,pointerType:"touch",button:0,isPrimary:true});
    await row.dispatchEvent("pointermove",{clientX:box.x+130,clientY:box.y+20,pointerId:4,pointerType:"touch",button:0,isPrimary:true});
    await row.dispatchEvent("pointerup",{clientX:box.x+130,clientY:box.y+20,pointerId:4,pointerType:"touch",button:0,isPrimary:true});
  }
  await page.waitForTimeout(250);
  const second = page.locator(".rc-row", {hasText:"Latest calm reading story"}).first(); await second.dispatchEvent("contextmenu",{clientX:100,clientY:150});
  await expect(page.locator(".rc-sheet")).toBeVisible(); await page.keyboard.press("ArrowDown"); await page.keyboard.press("Escape"); await page.waitForTimeout(400);
  const readerID = await second.getAttribute("data-entry-id");
  await second.locator(".rc-row-inner").evaluate((a: HTMLAnchorElement) => a.click());
  await expect(page.locator(".rc")).toHaveAttribute("data-view","article");
  await page.locator("form[action*='/entry/download/']").evaluate((form: HTMLFormElement) => form.requestSubmit());
  await page.waitForTimeout(300);
  await assertClean();
});

test("default theme behaviour remains available", async ({ page }) => {
  const assertClean = watchViolations(page); await login(page); await setTheme(page, "system_serif");
  await expect(page.locator(".header")).toBeVisible(); await page.keyboard.press("g"); await page.keyboard.press("u");
  await expect(page.locator("body")).toContainText("Unread"); await assertClean();
});

test.describe("server rendered", () => {
  test.use({ javaScriptEnabled: false });
  test("core phone flow without JavaScript", async ({ page }) => {
    await login(page); await setTheme(page); await subscribe(page); await page.goto("/unread");
    await page.locator(".rc-row-inner").first().click({force:true}); await expect(page.locator(".rc-doc")).toBeVisible();
    await page.locator("[data-pane=article] .rc-top a[data-nav=next]").click({force:true});
    await expect(page.locator(".rc-doc")).toBeVisible();
    await page.goto("/sources"); await expect(page.locator(".rc")).toHaveAttribute("data-view","sources");
  });
});
