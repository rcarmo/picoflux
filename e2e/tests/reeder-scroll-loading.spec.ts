import { expect, Page, test } from "@playwright/test";

const prefix = process.env.REEDER_BASE_PATH_TEST ? "/reader-app" : "";
const list = (page: Page) => page.locator("[data-pane=list]");
const rows = (page: Page) => list(page).locator(".rc-row");
const nextLink = (page: Page) => list(page).locator(".rc-pagination a[rel=next]");
const scroll = (page: Page) => list(page).locator(".rc-scroll");
const ids = (page: Page) => rows(page).evaluateAll(items => items.map(row => row.getAttribute("data-entry-id")));

async function login(page: Page, username: string) {
  await page.goto(prefix + "/");
  await page.locator("#form-username").fill(username);
  await page.locator("#form-password").fill("test123");
  await Promise.all([page.waitForNavigation(), page.locator("form button[type=submit]").click()]);
}

async function setup(page: Page) {
  await login(page, "admin");
  const username = `scroll-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
  await page.goto(prefix + "/user/create");
  await page.locator("#form-username").fill(username);
  await page.locator("#form-password").fill("test123");
  await page.locator("#form-confirmation").fill("test123");
  await Promise.all([
    page.waitForURL(prefix + "/users"),
    page.locator('form[action$="/user/save"] button[type=submit]').click(),
  ]);
  const csrf = await page.locator("body").getAttribute("data-csrf-token") || "";
  await page.request.post(prefix + "/logout", {form:{csrf}, maxRedirects:0});
  await login(page, username);
  await page.goto(prefix + "/settings");
  await page.locator("#form-theme").selectOption("reeder");
  const size = page.locator("#form-entries-per-page");
  await size.fill("5");
  await Promise.all([
    page.waitForNavigation(),
    size.locator("xpath=ancestor::form").locator("button[type=submit]").last().click(),
  ]);
  await page.goto(prefix + "/subscribe");
  await page.locator("#form-url").fill(`http://127.0.0.1:8096/fixtures/main.xml?scroll=${username}`);
  await Promise.all([
    page.waitForURL(/\/feed\/\d+\/entries$/),
    page.locator("#form-url").locator("xpath=ancestor::form").locator("button[type=submit]").click(),
  ]);
  await expect(page.locator(".rc")).toHaveClass(/rc-enhanced/);
  await expect(rows(page)).toHaveCount(5);
  return new URL(page.url()).pathname;
}

async function scrollDown(page: Page) {
  const box = await scroll(page).boundingBox();
  if (!box) throw new Error("Missing list scroll pane");
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.wheel(0, 2000);
}

test("scroll loads the scoped search with its query, unread filter, and base path", async ({ page }) => {
  await setup(page);
  await page.goto(prefix + "/search?q=Extra+story&unread=1");
  const start = page.url();
  const first = await ids(page);
  const loaded = page.waitForResponse(resp => resp.request().headers()["x-reeder-panes"] === "list");
  await scrollDown(page);
  const response = await loaded;
  expect(response.ok()).toBeTruthy();
  const url = new URL(response.url());
  expect(url.pathname).toBe(prefix + "/search");
  expect(Object.fromEntries(url.searchParams)).toEqual({offset:"5", q:"Extra story", unread:"1"});
  await expect(rows(page)).toHaveCount(10);
  expect((await ids(page)).slice(0, 5)).toEqual(first);
  await expect(page).toHaveURL(start);
  await expect(nextLink(page)).toHaveAttribute("href", /offset=10/);
});

test.describe("Reeder scroll loading", () => {
  test.skip(Boolean(prefix), "uses the unprefixed server");

  test("appends distinct pages in place, keeps focus and scroll on Back, and stops at the end", async ({ page }) => {
    const feed = await setup(page);
    const all = feed + "/all";
    await page.goto(all);
    const before = await ids(page);
    const first = rows(page).first().locator("a");
    await first.focus();
    await scrollDown(page);
    await expect(rows(page)).toHaveCount(10);
    await expect(first).toBeFocused();
    expect((await ids(page)).slice(0, 5)).toEqual(before);
    await expect(page).toHaveURL(all);

    const opened = rows(page).nth(5).locator(".rc-row-inner");
    const article = await opened.getAttribute("href");
    await opened.click();
    await expect(page).toHaveURL(article!);
    await page.goBack();
    await expect(page).toHaveURL(all);
    await expect(rows(page)).toHaveCount(10);
    await expect(opened).toBeFocused();
    await expect(opened).toBeInViewport();
    await page.goForward();
    await expect(page).toHaveURL(article!);
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");
    await page.goBack();
    await expect(opened).toBeFocused();
    await expect(rows(page)).toHaveCount(10);
    await scrollDown(page);
    await expect(rows(page)).toHaveCount(15);
    expect(new Set(await ids(page)).size).toBe(15);
    await expect(list(page).locator(".rc-day")).toHaveCount(1);
    await expect(nextLink(page)).toHaveCount(0);
    await expect(list(page).getByRole("link", {name:"Next", exact:true})).toHaveAttribute("aria-disabled", "true");
    await scrollDown(page);
    await expect(rows(page)).toHaveCount(15);
    await expect(page).toHaveURL(all);
  });

  test("reconciles shifted unread offsets before appending", async ({ page }) => {
    const feed = await setup(page);
    const csrf = await page.locator("body").getAttribute("data-csrf-token") || "";
    const first = await ids(page);
    const changed = await page.request.post("/entry/status", {
      headers:{"X-Csrf-Token":csrf}, data:{entry_ids:[Number(first[0])], status:"read"},
    });
    expect(changed.ok()).toBeTruthy();
    await scrollDown(page);
    await expect(rows(page)).toHaveCount(10);
    const after = await ids(page);
    expect(after.slice(0, 4)).toEqual(first.slice(1));
    expect(after).not.toContain(first[0]);
    expect(new Set(after).size).toBe(10);
    await scrollDown(page);
    await expect(rows(page)).toHaveCount(14);
    await expect(page).toHaveURL(feed);
  });

  test("keeps an extended Unread list across Back and Forward after marking an article read", async ({ page }) => {
    const feed = await setup(page);
    const csrf = await page.locator("body").getAttribute("data-csrf-token") || "";
    const preferences = await page.request.post("/reeder/preferences", {form:{csrf, mark_read_on_view:"on"}});
    expect(preferences.ok()).toBeTruthy();
    await page.reload();
    await scrollDown(page);
    await expect(rows(page)).toHaveCount(10);
    const row = rows(page).nth(5);
    const id = await row.getAttribute("data-entry-id");
    const opened = row.locator(".rc-row-inner");
    const article = await opened.getAttribute("href");
    await opened.click();
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");
    await page.goBack();
    await expect(page).toHaveURL(feed);
    await expect(list(page).locator(`[data-entry-id="${id}"]`)).toHaveCount(0);
    await expect(rows(page)).toHaveCount(10);
    await page.goForward();
    await expect(page).toHaveURL(article!);
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");
    await expect(rows(page)).toHaveCount(10);
    await page.goBack();
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "list");
    await expect(rows(page)).toHaveCount(10);
  });

  test("keeps the normal Next link usable after an automatic request fails", async ({ page }) => {
    const feed = await setup(page);
    const next = await nextLink(page).getAttribute("href");
    await page.route(url => url.pathname + url.search === next, async route => {
      if (route.request().headers()["x-reeder-panes"] === "list") await route.fulfill({status:503});
      else await route.continue();
    });
    const failure = page.waitForResponse(resp => resp.status() === 503);
    await scrollDown(page);
    await failure;
    await expect(list(page).locator(".rc-pagination")).not.toHaveAttribute("aria-busy", "true");
    await expect(rows(page)).toHaveCount(5);
    await expect(page).toHaveURL(feed);
    await nextLink(page).focus();
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(next!);
    await expect(rows(page)).toHaveCount(5);
  });

  test("does not append a delayed response after changing the filter", async ({ page }) => {
    await setup(page);
    const next = await nextLink(page).getAttribute("href");
    let release!: () => void;
    let captured!: () => void;
    let finished!: () => void;
    const gate = new Promise<void>(resolve => { release = resolve; });
    const pending = new Promise<void>(resolve => { captured = resolve; });
    const done = new Promise<void>(resolve => { finished = resolve; });
    await page.route(url => url.pathname + url.search === next, async route => {
      const response = await route.fetch();
      captured();
      await gate;
      try { await route.fulfill({response}); }
      finally { finished(); }
    });
    try {
      await scrollDown(page);
      await pending;
      const starred = list(page).locator("[data-filter=starred]");
      const target = await starred.getAttribute("href");
      await starred.click();
      await expect(page).toHaveURL(target!);
      release();
      await done;
      await expect(rows(page)).toHaveCount(0);
    } finally { release(); }
  });

  test("touch can load more even when a short page already fits", async ({ page }, info) => {
    test.skip(!info.project.use.hasTouch, "requires a touch viewport");
    const feed = await setup(page);
    if ((page.viewportSize()?.height || 0) < 1180) await page.setViewportSize({width:820, height:1180});
    await page.goto(feed);
    await expect(page.locator(".rc")).toHaveClass(/rc-enhanced/);
    await expect.poll(() => scroll(page).evaluate(el => el.scrollHeight - el.clientHeight)).toBe(0);
    const box = (await scroll(page).boundingBox())!;
    const cdp = await page.context().newCDPSession(page);
    try {
      const x = box.x + box.width / 2, y = box.y + 240;
      await cdp.send("Input.dispatchTouchEvent", {type:"touchStart", touchPoints:[{x, y, id:1}]});
      for (let dy = 30; dy <= 180; dy += 30) {
        await cdp.send("Input.dispatchTouchEvent", {type:"touchMove", touchPoints:[{x, y:y - dy, id:1}]});
      }
      await cdp.send("Input.dispatchTouchEvent", {type:"touchEnd", touchPoints:[]});
      await expect(rows(page)).toHaveCount(10);
      await expect(page.locator(".rc-sheet")).toHaveCount(0);
    } finally { await cdp.detach(); }
  });
});
