import { test, expect, Page } from "@playwright/test";

async function login(page: Page, username = "admin") {
  await page.goto("/");
  await page.locator("#form-username").fill(username);
  await page.locator("#form-password").fill("test123");
  await Promise.all([
    page.waitForURL(url => url.pathname !== "/"),
    page.locator("form button[type=submit]").click(),
  ]);
}

async function setTheme(page: Page, theme = "reeder") {
  await page.goto("/settings");
  await page.locator("#form-theme").selectOption(theme);
  await Promise.all([
    page.waitForURL("**/settings"),
    page.locator("#form-theme").locator("xpath=ancestor::form").locator("button[type=submit]").last().click(),
  ]);
}

async function setPageSize(page: Page, size = "5") {
  await page.goto("/settings");
  const field = page.locator("#form-entries-per-page");
  await field.fill(size);
  await Promise.all([
    page.waitForNavigation(),
    field.locator("xpath=ancestor::form").locator("button[type=submit]").last().click(),
  ]);
}

async function subscribe(page: Page) {
  await page.goto("/subscribe");
  await page.locator("#form-url").fill(`http://127.0.0.1:8096/fixtures/main.xml?keyboard=${Date.now()}-${Math.random()}`);
  await Promise.all([
    page.waitForURL(/\/(unread|feeds|feed\/)/),
    page.locator("#form-url").locator("xpath=ancestor::form").locator("button[type=submit]").click(),
  ]);
  return new URL(page.url()).pathname;
}

async function setup(page: Page, theme = "reeder") {
  await login(page);
  const username = `keyboard-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
  await page.goto("/user/create");
  await page.locator("#form-username").fill(username);
  await page.locator("#form-password").fill("test123");
  await page.locator("#form-confirmation").fill("test123");
  await Promise.all([
    page.waitForURL("/users"),
    page.locator('form[action="/user/save"] button[type=submit]').click(),
  ]);
  const csrf = await page.locator("body").getAttribute("data-csrf-token") || "";
  await page.request.post("/logout", {form:{csrf}, maxRedirects:0});
  await login(page, username);
  await setTheme(page, theme);
  await setPageSize(page);
  return subscribe(page);
}

async function blur(page: Page) {
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
}

const activeLabel = (page: Page) => page.evaluate(() => {
  const element = document.activeElement as HTMLElement | null;
  return {
    id: element?.id || "",
    label: element?.getAttribute("aria-label") || "",
    className: element?.className || "",
    tag: element?.tagName || "",
  };
});

const articleScroll = (page: Page) => page.locator('[data-pane="article"] .rc-scroll');
const goToArticleBottom = (page: Page) => articleScroll(page).evaluate(el => { el.scrollTop = el.scrollHeight; });

test("Reeder Space pages through an open article before advancing", async ({ page }) => {
  await page.emulateMedia({reducedMotion:"reduce"});
  const feed = await setup(page);
  await page.goto(feed);
  const links = page.locator(".rc-row-inner");
  const nextURL = await links.nth(1).getAttribute("href");
  await links.first().click();
  const heading = page.locator(".rc-doc h1");
  await heading.focus();
  await page.keyboard.press("g");
  await expect.poll(() => page.locator(".rc-doc .body").evaluate(el => el.childElementCount)).toBeGreaterThan(75);
  const reading = page.url();
  const scroll = articleScroll(page);

  // The article still owns Space when a mouse click leaves focus in the list.
  if (await links.first().isVisible()) await links.first().focus();
  let unreadRequests = 0;
  page.on("request", r => { if (new URL(r.url()).pathname === "/reeder/next-unread") unreadRequests++; });
  const position = () => scroll.evaluate(el => el.scrollTop);
  const remaining = () => scroll.evaluate(el => el.scrollHeight - el.clientHeight - el.scrollTop);

  await page.keyboard.press("Space");
  await expect.poll(position).toBeGreaterThan(0);
  await expect.poll(remaining).toBeGreaterThan(4);
  await expect(page).toHaveURL(reading);
  const firstScroll = await position();
  await page.keyboard.down("Space");
  await expect.poll(position).toBeGreaterThan(firstScroll);
  await goToArticleBottom(page);
  await expect.poll(remaining).toBeLessThan(4);
  await page.keyboard.down("Space"); // a repeating key may scroll, but may not open another article
  await page.keyboard.up("Space");
  expect(unreadRequests).toBe(0);
  await expect(page).toHaveURL(reading);

  const lookup = page.waitForResponse(r => new URL(r.url()).pathname === "/reeder/next-unread");
  await page.keyboard.press("Space");
  expect((await lookup).ok()).toBeTruthy();
  await expect(page).toHaveURL(nextURL!);
  await expect(heading).toBeFocused();
  await expect(heading).toHaveCSS("outline-style", "none");
});

test("Reeder Space skips read articles and continues into another feed", async ({ page }) => {
  const firstPath = await setup(page);
  const secondPath = await subscribe(page);
  const firstID = firstPath.match(/\/feed\/(\d+)\/entries$/)?.[1];
  const secondID = secondPath.match(/\/feed\/(\d+)\/entries$/)?.[1];
  expect(firstID).toBeTruthy();
  expect(secondID).toBeTruthy();
  const csrf = await page.locator("body").getAttribute("data-csrf-token") || "";
  const preference = await page.request.post("/reeder/preferences", {form:{csrf, mark_read_on_view:"on"}});
  expect(preference.ok()).toBeTruthy();
  const rows = page.locator(".rc-row");
  const keepUnread = async (feedPath: string, feedID: string, indexes: number[]) => {
    await page.goto(feedPath + "/all");
    const ids = await Promise.all(indexes.map(index => rows.nth(index).getAttribute("data-entry-id")));
    const markFeed = await page.request.post(`/feed/${feedID}/mark-all-as-read`, {form:{csrf}, maxRedirects:0});
    expect(markFeed.status()).toBe(302);
    const restore = await page.request.post("/entry/status", {
      headers:{"X-Csrf-Token":csrf}, data:{entry_ids:ids.map(Number), status:"unread"},
    });
    expect(restore.ok()).toBeTruthy();
    return ids;
  };
  const [a, b] = await keepUnread(firstPath, firstID!, [0, 2]);
  const [c] = await keepUnread(secondPath, secondID!, [0]);

  await page.goto(firstPath + "/all");
  await blur(page);
  await page.keyboard.press("Space");
  await expect(page).toHaveURL(`/unread/feed/${firstID}/entry/${a}`);
  const heading = page.locator(".rc-doc h1");
  await expect(heading).toBeFocused();
  await goToArticleBottom(page);
  await page.keyboard.press("Space");
  await expect(page).toHaveURL(`/unread/feed/${firstID}/entry/${b}`);
  await expect(heading).toBeFocused();
  await goToArticleBottom(page);
  await page.keyboard.press("Space");
  await expect(page).toHaveURL(`/unread/feed/${secondID}/entry/${c}`);
  await expect(heading).toBeFocused();
  await expect(page.locator('[data-pane="article"] [data-nav="close"]')).toHaveAttribute("href", secondPath);
  await expect(page.locator(`[data-pane="list"] .rc-row[data-entry-id="${c}"]`)).toHaveCount(1);
  await goToArticleBottom(page);
  await page.keyboard.press("Space");
  await expect(page.getByRole("status")).toContainText("There are no unread entries");
  await expect(page).toHaveURL(`/unread/feed/${secondID}/entry/${c}`);

  await page.goBack();
  await expect(page).toHaveURL(`/unread/feed/${firstID}/entry/${b}`);
  await expect(page.locator(`[data-pane="list"] .rc-row[data-entry-id="${b}"]`)).toHaveCount(1);
  await page.goForward();
  await expect(page).toHaveURL(`/unread/feed/${secondID}/entry/${c}`);
  await expect(page.locator(`[data-pane="list"] .rc-row[data-entry-id="${c}"]`)).toHaveCount(1);
});

test("Reeder R updates entries and folders without changing the selected filter", async ({ page }) => {
  const feed = await setup(page);
  const csrf = await page.locator("body").getAttribute("data-csrf-token") || "";
  const created = await page.request.post("/category/save", {
    form:{csrf, title:"Empty refresh-test folder"}, maxRedirects:0,
  });
  expect(created.status()).toBe(302);
  await page.goto(feed);
  const list = page.locator('[data-pane="list"]');
  const sources = page.locator(".rc-source-list");
  const folderId = await sources.locator(".rc-folder").filter({has:page.locator(`a[href="${feed}"]`)})
    .getAttribute("data-reeder-folder");
  const feedFolder = sources.locator(`[data-reeder-folder="${folderId}"]`);
  const emptyFolder = sources.locator(".rc-folder").filter({hasText:"Empty refresh-test folder"});
  await expect(feedFolder).toHaveCount(1);
  await expect(emptyFolder).toHaveCount(0);
  const id = await list.locator(".rc-row").first().getAttribute("data-entry-id");
  const row = list.locator(`.rc-row[data-entry-id="${id}"]`);
  let release!: () => void;
  let received!: () => void;
  const gate = new Promise<void>(resolve => { release = resolve; });
  const pendingWrite = new Promise<void>(resolve => { received = resolve; });
  await page.route("**/entry/status", async route => {
    received();
    await gate;
    await route.continue();
  });
  const refresh = () => page.waitForResponse(r => r.request().method() === "POST" &&
    new URL(r.url()).pathname === feed.replace(/\/entries$/, "/refresh"));
  try {
    await row.locator("a").focus();
    await page.keyboard.press("m");
    await pendingWrite;
    const refreshed = refresh();
    await page.keyboard.press("R");
    expect((await refreshed).status()).toBeLessThan(400);
    await expect(row).toHaveCount(1);
    release();
    await expect(row).toHaveCount(0);
    await expect(page).toHaveURL(feed);
  } finally { release(); }

  const marked = await page.request.post(feed.replace(/\/entries$/, "/mark-all-as-read"), {form:{csrf}, maxRedirects:0});
  expect(marked.status()).toBe(302);
  const unreadRefreshed = refresh();
  await page.keyboard.press("R");
  expect((await unreadRefreshed).status()).toBeLessThan(400);
  await expect(list.locator(".rc-row")).toHaveCount(0);
  await expect(feedFolder).toHaveCount(0);
  await expect(emptyFolder).toHaveCount(0);
  await expect(page).toHaveURL(feed);

  await list.locator('[data-filter="all"]').click();
  await expect(page).toHaveURL(feed + "/all");
  await expect(row).toHaveClass(/read/);
  await expect(feedFolder).toHaveCount(1);
  await expect(emptyFolder).toHaveCount(1);
  const allRefreshed = page.waitForResponse(r => new URL(r.url()).pathname === feed + "/all" &&
    r.request().headers()["x-reeder-panes"] === "list");
  await page.keyboard.press("R");
  expect((await allRefreshed).ok()).toBe(true);
  await expect(page).toHaveURL(feed + "/all");
  await expect(list.locator('[data-filter="all"]')).toHaveAttribute("aria-current", "page");
  await expect(row).toHaveClass(/read/);
  await expect(feedFolder).toHaveCount(1);
  await expect(emptyFolder).toHaveCount(1);
});

test("Reeder list navigation keeps cursor focus, read rows, paging and Shift+Space in agreement", async ({ page }) => {
  await setup(page);
  await page.goto("/unread");
  await expect(page.locator(".rc-row")).toHaveCount(5);

  const control = page.locator("[data-reeder-list-settings]:visible, [data-pane=sources] a[aria-label=Settings]:visible").first();
  await control.focus();
  const originalFocus = await activeLabel(page);
  await page.keyboard.press("ArrowDown");
  expect(await activeLabel(page)).toEqual(originalFocus);
  await expect(page.locator(".rc-row.selected")).toHaveCount(0);

  await blur(page);
  await page.keyboard.press("j");
  const rows = page.locator(".rc-row");
  await expect(rows.nth(0)).toHaveClass(/selected/);
  await expect(rows.nth(0).locator(".rc-row-inner")).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(rows.nth(1)).toHaveClass(/selected/);
  await page.keyboard.press("ArrowUp");
  await expect(rows.nth(0).locator(".rc-row-inner")).toBeFocused();

  await page.keyboard.press("m");
  await expect(rows.nth(0)).toHaveClass(/read/);
  await page.keyboard.press("j");
  await page.keyboard.press("k");
  await expect(rows.nth(0)).toHaveClass(/selected/);
  await expect(rows.nth(0)).toHaveClass(/read/);
  await expect(rows.nth(0).locator(".rc-row-inner")).toBeFocused();

  const unreadFilter = page.locator('.rc-filter [data-filter="unread"]');
  await unreadFilter.focus();
  await page.keyboard.press("3");
  await expect(page.locator('.rc-filter [data-filter="all"]')).toBeFocused();
  await page.keyboard.press("2");
  await expect(unreadFilter).toBeFocused();
  await page.keyboard.press("j");
  await expect(rows.first().locator(".rc-row-inner")).toBeFocused();

  const firstURL = page.url();
  await page.keyboard.press("l");
  await expect(page).toHaveURL(/offset=5$/);
  await expect(page.locator(".rc-row-inner").first()).toBeFocused();
  await page.keyboard.press("h");
  await expect(page).toHaveURL(firstURL);
  await expect(page.locator(".rc-row-inner").first()).toBeFocused();

  const scroll = page.locator("[data-pane=list] .rc-scroll");
  const viewport = page.viewportSize();
  if (viewport && (viewport.height > 500)) await page.setViewportSize({width:viewport.width,height:500});
  await scroll.evaluate(element => element.scrollTop = 120);
  await expect.poll(() => scroll.evaluate(element => element.scrollTop)).toBeGreaterThan(0);
  await page.keyboard.press("Shift+Space");
  await expect.poll(() => scroll.evaluate(element => element.scrollTop)).toBeLessThan(10);
  if (viewport) await page.setViewportSize(viewport);

  await control.focus();
  const listURL = page.url();
  await page.keyboard.press("l");
  await expect(page).toHaveURL(listURL);
  await expect(control).toBeFocused();

  const search = page.locator(".rc-search-inline input");
  await search.fill("");
  await search.focus();
  await page.keyboard.type("hjkl ");
  await expect(search).toHaveValue("hjkl ");
  await page.keyboard.press("Tab");
  await expect(search).not.toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(search).toBeFocused();
});

test("Reeder article, panes, menus and native controls retain keyboard focus", async ({ page }) => {
  await setup(page);
  await page.goto("/entries/all");
  await blur(page);
  await page.keyboard.press("j");
  await page.keyboard.press("Enter");
  await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");
  await expect(page.locator(".rc-doc > header h1")).toBeFocused();
  await expect(page.locator("[data-pane=article] .rc-top [data-nav=prev]")).toBeHidden();

  const initialArticle = page.url();
  const originalResponse = page.waitForResponse(response => response.url().includes("/entry/download/") && response.request().method() === "POST");
  await page.keyboard.press("g");
  await originalResponse;
  await expect.poll(() => page.locator(".rc-doc .body").evaluate(element => element.childElementCount)).toBeGreaterThan(75);
  const articleScroll = page.locator("[data-pane=article] .rc-scroll");
  await articleScroll.evaluate(element => element.scrollTop = 250);
  await expect.poll(() => articleScroll.evaluate(element => element.scrollTop)).toBeGreaterThan(0);
  await page.keyboard.press("Shift+Space");
  await expect.poll(() => articleScroll.evaluate(element => element.scrollTop)).toBeLessThan(10);

  await page.keyboard.press("ArrowDown");
  await expect(page).not.toHaveURL(initialArticle);
  await expect(page.locator(".rc-doc > header h1")).toBeFocused();
  await expect(page.locator(".rc-doc > header h1")).toHaveCSS("outline-style", "none");
  await page.keyboard.press("Tab");
  await expect(page.locator(".rc-doc .byline a")).toBeFocused();
  await expect(page.locator(".rc-doc .byline a")).toHaveCSS("outline-style", "solid");
  await page.locator(".rc-doc > header h1").focus();
  await page.keyboard.press("ArrowUp");
  await expect(page).toHaveURL(initialArticle);
  await expect(page.locator(".rc-doc > header h1")).toBeFocused();

  const action = page.locator("[data-pane=article] .rc-bar form[action$='/entry/status'] button");
  await action.focus();
  await page.keyboard.press("ArrowDown");
  await expect(page).toHaveURL(initialArticle);
  await expect(action).toBeFocused();
  const originalAction = await action.elementHandle();
  const articleURL = page.url();
  const refresh = page.waitForResponse(response => response.request().method() === "POST" && response.url().endsWith("/feeds/refresh"));
  const refreshNavigation = page.waitForResponse(response => response.url() === articleURL && response.request().headers()["x-reeder-panes"] === "article");
  await page.keyboard.press("r");
  await refresh;
  await refreshNavigation;
  await expect.poll(() => originalAction?.evaluate(element => element.isConnected) ?? false).toBe(false);
  await expect(page.locator("[data-pane=article] .rc-bar form[action$='/entry/status'] button")).toBeFocused();
  const status = await action.getAttribute("aria-label");
  const statusUpdate = page.waitForResponse(response => response.request().method() === "POST" && response.url().endsWith("/entry/status"));
  await page.keyboard.press("Space");
  await statusUpdate;
  await expect.poll(() => action.getAttribute("aria-label")).not.toBe(status);

  await page.locator(".rc-doc .body").evaluate(body => {
    const media = document.createElement("audio");
    media.controls = true;
    media.tabIndex = 0;
    media.setAttribute("aria-label", "keyboard media test");
    body.prepend(media);
  });
  const media = page.locator("audio[aria-label='keyboard media test']");
  await media.focus();
  const mediaURL = page.url();
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Space");
  await expect(page).toHaveURL(mediaURL);
  await expect(media).toBeFocused();

  await page.locator(".rc-doc > header h1").focus();
  await page.keyboard.press("?");
  await expect(page.locator(".rc-keys")).toBeVisible();
  const close = page.locator(".rc-sheet-close");
  await expect(close).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(close).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(close).toBeFocused();
  const focusInHelp = await activeLabel(page);
  await page.keyboard.press("j");
  expect(await activeLabel(page)).toEqual(focusInHelp);
  await page.keyboard.press("Space");
  await expect(page.locator(".rc-keys")).toHaveCount(0);
  await expect(page.locator(".rc-doc > header h1")).toBeFocused();

  await page.keyboard.press("h");
  await expect(page.locator(".rc")).toHaveAttribute("data-view", "list");
  await expect(page.locator(".rc-row.selected .rc-row-inner")).toBeFocused();
});

test("Reeder source and management panes leave Tab, fields and disabled shortcuts native", async ({ page }) => {
  await setup(page);
  await page.goto("/sources");
  const sourceList = page.locator(".rc-source-list");
  await blur(page);
  await page.keyboard.press("j");
  await expect(sourceList.locator(".rc-src").nth(1)).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(sourceList.locator(".rc-src").nth(2)).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await expect(sourceList.locator(".rc-src").nth(1)).toBeFocused();

  await page.goto("/subscribe");
  const url = page.locator("#form-url");
  await url.fill("");
  await url.focus();
  await page.keyboard.type("hjkl ");
  await expect(url).toHaveValue("hjkl ");
  await page.keyboard.press("Tab");
  await expect(url).not.toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(url).toBeFocused();

  await page.goto("/settings");
  await page.locator("input[name=keyboard_shortcuts]").uncheck();
  await Promise.all([
    page.waitForNavigation(),
    page.locator("input[name=keyboard_shortcuts]").locator("xpath=ancestor::form").locator("button[type=submit]").last().click(),
  ]);
  await page.goto("/entries/all");
  await blur(page);
  const active = await activeLabel(page);
  await page.keyboard.press("j");
  expect(await activeLabel(page)).toEqual(active);
  await expect(page.locator(".rc-row.selected")).toHaveCount(0);

  await page.goto("/settings");
  await page.locator("input[name=keyboard_shortcuts]").check();
  await Promise.all([
    page.waitForNavigation(),
    page.locator("input[name=keyboard_shortcuts]").locator("xpath=ancestor::form").locator("button[type=submit]").last().click(),
  ]);
});

test("retained Reeder order returns from B to a just-read A and preserves the list page", async ({ page }) => {
  await setup(page);
  const csrf = await page.locator("body").getAttribute("data-csrf-token") || "";
  const preference = await page.request.post("/reeder/preferences", {form:{csrf, mark_read_on_view:"on"}});
  expect(preference.ok()).toBeTruthy();

  await page.goto("/unread?offset=5");
  const rows = page.locator(".rc-row");
  await expect(rows).toHaveCount(5);
  const firstID = await rows.first().getAttribute("data-entry-id");
  const secondID = await rows.nth(1).getAttribute("data-entry-id");
  const listURL = page.url();
  await rows.first().locator(".rc-row-inner").focus();
  await page.keyboard.press("Enter");
  await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");
  await expect(page).toHaveURL(new RegExp(`/entry/${firstID}$`));
  const firstArticle = page.url();
  await expect(page.locator(`.rc-row[data-entry-id="${firstID}"]`)).toHaveClass(/read/);
  await page.keyboard.press("ArrowDown");
  await expect(page).toHaveURL(new RegExp(`/entry/${secondID}$`));
  const secondArticle = page.url();
  expect(secondArticle).not.toBe(firstArticle);
  await page.keyboard.press("ArrowUp");
  await expect(page).toHaveURL(firstArticle);
  await expect(page.locator(".rc-doc > header h1")).toBeFocused();
  const freshUnread = await page.request.get("/unread?offset=5");
  expect(await freshUnread.text()).not.toContain(`data-entry-id="${firstID}"`);

  await page.keyboard.press("ArrowLeft");
  await expect(page).toHaveURL(listURL);
  await expect(page.locator(`.rc-row[data-entry-id="${firstID}"] .rc-row-inner`)).toBeFocused();
  await expect(page.locator(`.rc-row[data-entry-id="${firstID}"]`)).toHaveClass(/read/);
});

test("focused Reeder rows own their actions while article identity remains separate", async ({ page }) => {
  test.skip((page.viewportSize()?.width || 0) < 1100, "multi-pane focus is meaningful only in the full layout");
  await setup(page);
  await page.goto("/entries/all");
  const article = Number(await page.locator(".rc-row").first().getAttribute("data-entry-id"));
  await page.locator(".rc-row-inner").first().focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(new RegExp(`/entry/${article}$`));
  const row = page.locator(".rc-row").nth(1);
  const rowID = Number(await row.getAttribute("data-entry-id"));
  expect(rowID).not.toBe(article);
  await row.locator(".rc-row-inner").focus();

  const readRequest = page.waitForRequest(request => request.method() === "POST" && request.url().endsWith("/entry/status"));
  await page.keyboard.press("m");
  expect((await readRequest).postDataJSON().entry_ids).toEqual([rowID]);
  await expect(row).toHaveClass(/read/);
  await page.locator('.rc-filter [data-filter="all"]').focus();
  const starRequest = page.waitForRequest(request => request.method() === "POST" && request.url().endsWith(`/entry/star/${rowID}`));
  await page.keyboard.press("s");
  await starRequest;
  await expect(page).toHaveURL(new RegExp(`/entry/${article}$`));

  await page.keyboard.press("k");
  await expect(page.locator(".rc-row.selected .rc-row-inner")).toBeFocused();
  await expect(page).toHaveURL(new RegExp(`/entry/${article}$`));
});

test("retained Reeder neighbors span a pagination edge and update rendered Previous", async ({ page }) => {
  await setup(page);
  const csrf = await page.locator("body").getAttribute("data-csrf-token") || "";
  await page.request.post("/reeder/preferences", {form:{csrf, mark_read_on_view:"on"}});
  await page.goto("/unread?offset=5");
  const last = page.locator(".rc-row").last();
  const firstID = await last.getAttribute("data-entry-id");
  await last.locator(".rc-row-inner").focus();
  await page.keyboard.press("Enter");
  await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");
  await expect(page).toHaveURL(new RegExp(`/entry/${firstID}$`));
  const articleA = page.url();
  await page.keyboard.press("ArrowDown");
  await expect(page).not.toHaveURL(articleA);
  const previous = page.locator("[data-pane=article] .rc-top [data-nav=prev]");
  await expect(previous).toHaveAttribute("href", new URL(articleA).pathname);
  await previous.click();
  await expect(page).toHaveURL(articleA);
  await page.locator(".rc-doc > header h1").focus();
  await page.keyboard.press("l");
  await expect(page).not.toHaveURL(articleA);
});

test("Reeder retargets article Back to the matching source scope", async ({ page }) => {
  test.skip((page.viewportSize()?.width || 0) < 1100, "the stale retained-list case requires simultaneous list and Sources panes");
  await setup(page);
  const feedURL = await page.locator('.rc-source-list .rc-src[href*="/feed/"]').first().getAttribute("href");
  expect(feedURL).toBeTruthy();
  await page.goto(feedURL!);
  await page.keyboard.press("u");
  await expect(page).toHaveURL(/\/sources$/);
  await page.locator(".rc-row-inner").first().focus();
  await page.keyboard.press("Enter");
  await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");
  await page.keyboard.press("h");
  await expect(page).toHaveURL(/\/unread$/);
});

test("a superseding Tab focus beats a delayed Reeder filter focus request", async ({ page }) => {
  await setup(page);
  await page.goto("/unread");
  let release: (() => void) | undefined;
  const gate = new Promise<void>(resolve => { release = resolve; });
  await page.route("**/entries/all", async route => { await gate; await route.continue(); });
  await page.locator('.rc-filter [data-filter="unread"]').focus();
  await page.keyboard.press("3");
  await page.keyboard.press("Tab");
  await page.keyboard.press("Tab");
  await expect(page.locator('.rc-filter [data-filter="starred"]')).toBeFocused();
  release?.();
  await expect(page).toHaveURL(/\/entries\/all$/);
  await expect(page.locator('.rc-filter [data-filter="starred"]')).toBeFocused();
});

test("compact Reeder n and p navigate non-visible source data without collapsed folders", async ({ page }) => {
  await setup(page);
  await page.goto("/unread");
  await blur(page);
  const before = page.url();
  await page.keyboard.press("n");
  await expect(page).not.toHaveURL(before);
  const afterNext = page.url();
  await page.keyboard.press("p");
  await expect(page).not.toHaveURL(afterNext);
});

test("legacy themes mirror cursor and hjkl directions without stealing native focus or Tab", async ({ page }) => {
  await setup(page, "system_serif");
  await page.goto("/entries/all");
  const headerControl = page.locator(".header :is(a, [role=button]):visible").first();
  await headerControl.focus();
  await page.keyboard.press("ArrowDown");
  await expect(headerControl).toBeFocused();
  await expect(page.locator(".current-item")).toHaveCount(0);

  await blur(page);
  await page.keyboard.press("j");
  await expect(page.locator(".entry-item").nth(0)).toHaveClass(/current-item/);
  await expect(page.locator(".entry-item").nth(0)).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(page.locator(".entry-item").nth(1)).toHaveClass(/current-item/);
  await page.keyboard.press("ArrowUp");
  await expect(page.locator(".entry-item").nth(0)).toHaveClass(/current-item/);

  await page.keyboard.press("l");
  await expect(page).toHaveURL(/offset=5$/);
  await page.keyboard.press("h");
  await expect(page).toHaveURL(/\/entries\/all$/);
  await page.keyboard.press("ArrowRight");
  await expect(page).toHaveURL(/offset=5$/);
  await page.keyboard.press("ArrowLeft");
  await expect(page).toHaveURL(/\/entries\/all$/);

  await blur(page);
  await page.keyboard.press("g");
  await page.keyboard.press("Tab");
  await expect(page.locator("#keyboard-shortcuts-modal")).not.toBeVisible();
  const tabLabel = await activeLabel(page);
  await page.keyboard.press("j");
  expect(await activeLabel(page)).toEqual(tabLabel);

  await page.goto("/settings");
  const theme = page.locator("#form-theme");
  await theme.focus();
  await page.keyboard.press("j");
  await expect(theme).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(theme).not.toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(theme).toBeFocused();

  await blur(page);
  await page.keyboard.press("?");
  await expect(page.locator("#keyboard-shortcuts-modal")).toBeVisible();
  const modalClose = page.locator("#keyboard-shortcuts-modal .btn-close-modal");
  await expect(modalClose).toBeFocused();
  await page.keyboard.press("j");
  await expect(modalClose).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(page.locator("#keyboard-shortcuts-modal")).not.toBeVisible();

  const prevented = await page.evaluate(() => {
    const results: Record<string, boolean> = {};
    for (const key of ["h", "l", "ArrowLeft", "ArrowRight", " "]) {
      const event = new KeyboardEvent("keydown", {key, bubbles:true, cancelable:true});
      document.body.dispatchEvent(event);
      results[key] = event.defaultPrevented;
    }
    return results;
  });
  expect(prevented).toEqual({h:false, l:false, ArrowLeft:false, ArrowRight:false, " ":false});
});

test("server-rendered Reeder keeps a 320px keyboard path", async ({ page, browser }) => {
  await setup(page);
  const context = await browser.newContext({
    storageState: await page.context().storageState(),
    javaScriptEnabled:false,
    viewport:{width:320,height:640},
    baseURL:new URL(page.url()).origin,
  });
  try {
    const screen = await context.newPage();
    await screen.goto("/unread");
    for (let step = 0; step < 40 && !(await screen.locator(".rc-row-inner:focus").count()); step++) await screen.keyboard.press("Tab");
    await expect(screen.locator(".rc-row-inner:focus")).toHaveCount(1);
    await screen.keyboard.press("Enter");
    await expect(screen.locator(".rc")).toHaveAttribute("data-view", "article");
    await expect(screen.locator(".rc-doc")).toBeVisible();
    await expect(screen.locator("[data-pane=article] .rc-top [data-nav=prev]")).toBeHidden();
    await screen.keyboard.press("Tab");
    await expect(screen.locator("body")).not.toBeFocused();
    await screen.keyboard.press("Shift+Tab");
  } finally {
    await context.close();
  }
});
