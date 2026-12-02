import { test, expect } from "@playwright/test";

const baseURL = "http://127.0.0.1:8095";
const basePath = "/reader-app";

async function prefixed(page: import("@playwright/test").Page, path: string) {
  await page.goto(baseURL + basePath + path);
}

test.describe("non-root Reeder BASE_URL", () => {
  test.skip(!process.env.REEDER_BASE_PATH_TEST, "requires the subpath e2e server");

  test("filters, actions, keyboard URLs and tag routes preserve the base path", async ({ page }) => {
    await prefixed(page, "/");
    await page.locator("#form-username").fill("admin");
    await page.locator("#form-password").fill("test123");
    await Promise.all([
      page.waitForURL(url => url.pathname.startsWith(basePath)),
      page.locator("form button[type=submit]").click(),
    ]);

    await prefixed(page, "/settings");
    await page.locator("#form-theme").selectOption("reeder");
    await Promise.all([
      page.waitForURL(url => url.pathname.endsWith("/settings")),
      page.locator("#form-theme").locator("xpath=ancestor::form").locator("button[type=submit]").last().click(),
    ]);

    await prefixed(page, "/subscribe");
    await page.locator("#form-url").fill(`http://127.0.0.1:8096/fixtures/main.xml?basepath=${Date.now()}`);
    await Promise.all([
      page.waitForURL(url => url.pathname.startsWith(basePath + "/")),
      page.locator("#form-url").locator("xpath=ancestor::form").locator("button[type=submit]").click(),
    ]);

    const integration = await page.request.post(baseURL + basePath + "/integration", {form:{csrf:(await page.locator("body").getAttribute("data-csrf-token")) || "", archiveorg_enabled:"1"}});
    expect([200, 301, 302, 303]).toContain(integration.status());

    await prefixed(page, "/unread");
    await page.locator(".rc-filter [data-filter=starred]").click();
    await expect(page).toHaveURL(baseURL + basePath + "/starred");
    await expect(page.locator(".rc-source-list")).toHaveAttribute("data-filter", "starred");
    await page.keyboard.press("2");
    await expect(page).toHaveURL(baseURL + basePath + "/unread");
    await expect(page.locator(".rc-source-list")).toHaveAttribute("data-filter", "unread");

    const categoryHref = await page.locator(".rc-source-list .rc-src[href*='/category/']").first().getAttribute("href");
    if (!categoryHref) throw new Error("category URL missing");
    await page.goto(baseURL + categoryHref);
    const categoryRefresh = page.waitForResponse(response => response.request().method() === "POST" && response.url().endsWith("/category/1/entries/refresh"));
    await page.keyboard.press("R");
    expect((await categoryRefresh).status()).toBeLessThan(400);
    await prefixed(page, "/unread");

    const tagEntry = page.locator(".rc-row").first();
    await tagEntry.locator(".rc-row-inner").click();
    await expect(page).toHaveURL(new RegExp(`${basePath}/unread/entry/\\d+$`));
    const star = page.locator("[data-pane=article] form[action*='/entry/star/'] button");
    const wasStarred = (await star.getAttribute("aria-label"))?.match(/Unstar/i);
    await star.click();
    await expect(star).toHaveAttribute("aria-label", wasStarred ? /Star/i : /Unstar/i);

    const saveRequest = page.waitForRequest(request => request.method() === "POST" && request.url().includes(basePath + "/entry/save/"));
    await page.route("**" + basePath + "/entry/save/**", route => route.fulfill({status:200, body:"{}", contentType:"application/json"}));
    await page.keyboard.press("Shift+L");
    expect((await saveRequest).url()).toContain(basePath + "/entry/save/");

    const before = await page.locator(".rc-doc .body").innerHTML();
    const readerResponse = page.waitForResponse(response => response.request().method() === "POST" && response.url().includes(basePath + "/entry/download/"));
    await page.locator("form[action*='/entry/download/'] button").click();
    expect((await readerResponse).status()).toBe(200);
    await expect.poll(() => page.locator(".rc-doc .body").innerHTML()).not.toBe(before);
    await expect(page.locator(".rc-doc .body")).toContainText("Fetched article");

    const refreshResponse = page.waitForResponse(response => response.request().method() === "POST" && response.url() === baseURL + basePath + "/feeds/refresh");
    await page.keyboard.press("R");
    expect([200, 301, 302, 303]).toContain((await refreshResponse).status());
    await expect(page).toHaveURL(new RegExp(`${basePath}/unread/entry/\\d+$`));

    const shareResponse = page.waitForResponse(response => response.request().method() === "POST" && response.url().includes(basePath + "/entry/share/"));
    await page.locator("form[action*='/entry/share/'] button").click();
    expect([200, 301, 302, 303]).toContain((await shareResponse).status());
    await expect(page).toHaveURL(new RegExp(`${basePath}/share/`));
    await page.goBack();
    await expect(page).toHaveURL(new RegExp(`${basePath}/unread/entry/\\d+$`));

    await page.keyboard.press("u");
    await expect(page).toHaveURL(baseURL + basePath + "/sources");
    await page.keyboard.press("+");
    await expect(page).toHaveURL(baseURL + basePath + "/subscribe");
    const back = page.locator('[data-view="management"] .rc-top').getByRole("link", {name:"Feeds", exact:true});
    await expect(back).toHaveAttribute("href", basePath + "/sources");
    await back.click();
    await expect(page).toHaveURL(baseURL + basePath + "/sources");

    await prefixed(page, "/tags/entries/entries/all");
    await expect(page.locator(".rc-source-list")).toHaveAttribute("data-filter", "all");
    const tagRow = page.locator(".rc-row-inner").first();
    await expect(tagRow).toHaveAttribute("href", new RegExp(`${basePath}/tags/entries/entry/\\d+$`));
    await tagRow.click();
    await expect(page.locator(".rc-source-list")).toHaveAttribute("data-filter", "all");
    await expect(page).toHaveURL(new RegExp(`${basePath}/tags/entries/entry/\\d+$`));
    await page.keyboard.press("Escape");
    await expect(page).toHaveURL(baseURL + basePath + "/tags/entries/entries/all");

    await prefixed(page, "/unread");
    const unreadHref = await page.locator(".rc-row-inner").first().getAttribute("href");
    const nextUnread = page.waitForResponse(resp => new URL(resp.url()).pathname === basePath + "/reeder/next-unread");
    await page.keyboard.press("Space");
    expect((await nextUnread).ok()).toBeTruthy();
    await expect(page).toHaveURL(baseURL + unreadHref);

    const csrf = await page.locator("body").getAttribute("data-csrf-token");
    const logout = await page.request.post(baseURL + basePath + "/logout", {form:{csrf:csrf || ""}, maxRedirects:0});
    expect([301, 302, 303]).toContain(logout.status());
    await page.goto(baseURL + basePath + "/unread");
    await expect(page).toHaveURL(new RegExp(`^${baseURL}${basePath}/\\?redirect_url=`));
  });
});

test("root Reeder routes still use the app helpers", async ({ page }) => {
  test.skip(Boolean(process.env.REEDER_BASE_PATH_TEST), "root smoke runs in the ordinary e2e server");
  await page.goto("/");
  await page.locator("#form-username").fill("admin");
  await page.locator("#form-password").fill("test123");
  await Promise.all([page.waitForURL(url => url.pathname !== "/"), page.locator("form button[type=submit]").click()]);
  await page.goto("/settings");
  await page.locator("#form-theme").selectOption("reeder");
  await Promise.all([
    page.waitForURL("**/settings"),
    page.locator("#form-theme").locator("xpath=ancestor::form").locator("button[type=submit]").last().click(),
  ]);
  await page.goto("/subscribe");
  await page.locator("#form-url").fill(`http://127.0.0.1:8096/fixtures/main.xml?root=${Date.now()}`);
  await Promise.all([
    page.waitForURL(/\/(unread|feeds|feed\/)/),
    page.locator("#form-url").locator("xpath=ancestor::form").locator("button[type=submit]").click(),
  ]);
  await page.goto("/unread");
  await page.locator(".rc-filter [data-filter=starred]").click();
  await expect(page).toHaveURL(baseURL + "/starred");
  await expect(page.locator(".rc-source-list")).toHaveAttribute("data-filter", "starred");
  await page.goto("/category/1/entries");
  const categoryRefresh = page.waitForResponse(response => response.request().method() === "POST" && response.url().endsWith("/category/1/entries/refresh"));
  await page.keyboard.press("R");
  expect((await categoryRefresh).status()).toBeLessThan(400);
  await page.keyboard.press("u");
  await expect(page).toHaveURL(baseURL + "/sources");
});
