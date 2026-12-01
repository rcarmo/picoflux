import { test, expect, Page } from "@playwright/test";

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
  await Promise.all([page.waitForURL("**/settings"), form.locator("button[type=submit]").last().click()]);
}

async function subscribe(page: Page, fixture = "main.xml") {
  await page.goto("/subscribe");
  await page.locator("#form-url").fill(`http://127.0.0.1:8096/fixtures/${fixture}?audit=${Date.now()}-${Math.random()}`);
  const form = page.locator("#form-url").locator("xpath=ancestor::form");
  await Promise.all([page.waitForURL(/\/(unread|feeds|feed\/)/), form.locator("button[type=submit]").click()]);
  return page.url();
}

async function setup(page: Page) {
  await login(page);
  await setTheme(page);
  const subscribedURL = await subscribe(page);
  await page.goto("/unread");
  return subscribedURL;
}

async function setEntryStarred(page: Page, id: number, wanted: boolean) {
  const csrf = await page.locator("body").getAttribute("data-csrf-token") || "";
  let response = await page.request.post(`/entry/star/${id}`, {headers:{"X-Csrf-Token":csrf, "Content-Type":"application/json"}, data:{}});
  let state = await response.json();
  if (state.starred !== wanted) {
    response = await page.request.post(`/entry/star/${id}`, {headers:{"X-Csrf-Token":csrf, "Content-Type":"application/json"}, data:{}});
    state = await response.json();
  }
  expect(state.starred).toBe(wanted);
}

async function uniqueFeedRows(page: Page) {
  const feedURL = await setup(page);
  const feedAllURL = feedURL.replace("/entries", "/entries/all");
  await page.goto(feedAllURL);
  const rows = page.locator(".rc-row");
  await expect(rows.first()).toBeVisible();
  return rows;
}

async function touch(page: Page, selector: string, startY: number, endY: number) {
  const box = await page.locator(selector).boundingBox();
  if (!box) throw new Error("missing touch target");
  const session = await page.context().newCDPSession(page);
  const x = box.x + box.width / 2;
  await session.send("Input.dispatchTouchEvent", {type:"touchStart", touchPoints:[{x, y:startY, id:1}]});
  for (let step = 1; step <= 6; step++) {
    const y = startY + (endY - startY) * step / 6;
    await session.send("Input.dispatchTouchEvent", {type:"touchMove", touchPoints:[{x, y, id:1}]});
  }
  await session.send("Input.dispatchTouchEvent", {type:"touchEnd", touchPoints:[]});
  await session.detach();
}

async function touchLongPress(page: Page, selector: string) {
  const box = await page.locator(selector).first().boundingBox();
  if (!box) throw new Error("missing touch target");
  const session = await page.context().newCDPSession(page);
  const point = {x:box.x + Math.min(30, box.width / 2), y:box.y + 24, id:1};
  await session.send("Input.dispatchTouchEvent", {type:"touchStart", touchPoints:[point]});
  await expect(page.locator(".rc-sheet[role=menu]")).toBeVisible();
  await session.send("Input.dispatchTouchEvent", {type:"touchEnd", touchPoints:[]});
  await session.detach();
}

async function entryID(page: Page, row = 0) { return Number(await page.locator(".rc-row").nth(row).getAttribute("data-entry-id")); }

async function serverListContains(page: Page, path: string, id: number) {
  const response = await page.request.get(path);
  expect(response.ok()).toBeTruthy();
  return (await response.text()).includes(`data-entry-id="${id}"`);
}

async function watchCSP(page: Page) {
  const violations: string[] = [];
  const errors: string[] = [];
  await page.exposeBinding("__reederCSP", (_source, value) => violations.push(String(value)));
  await page.addInitScript(() => document.addEventListener("securitypolicyviolation", event => {
    (window as any).__reederCSP(`${event.violatedDirective}:${event.blockedURI}`);
  }));
  page.on("console", message => { if (message.type() === "error") errors.push(message.text()); });
  page.on("pageerror", error => errors.push(error.message));
  return () => {
    expect(violations).toEqual([]);
    expect(errors).toEqual([]);
  };
}

async function articleURL(page: Page, listURL = "/entries/all") {
  await page.goto(listURL);
  const row = page.locator(".rc-row").nth(1);
  const href = await row.locator(".rc-row-inner").getAttribute("href");
  if (!href) throw new Error("article link missing");
  await page.goto(href);
  return page.url();
}

test.describe("audit regressions", () => {
  test("sidebar scope and filter follow partial navigation", async ({ page }) => {
    const feedURL = await setup(page);
    const feedID = feedURL.match(/\/feed\/(\d+)/)?.[1];
    expect(feedID).toBeTruthy();
    await page.evaluate(url => (window as any).picofluxReederNavigate(url), `/feed/${feedID}/entries`);
    await expect(page).toHaveURL(`/feed/${feedID}/entries`);
    await expect(page.locator(".rc-source-list")).toHaveAttribute("data-filter", "unread");
    await expect(page.locator(".rc-source-list")).toHaveAttribute("data-scope", `feed:${feedID}`);
    await expect(page.locator(`.rc-src[href="/feed/${feedID}/entries"]`).first()).toHaveClass(/selected/);
    await page.locator(`[data-pane=list] [data-filter=starred]`).click();
    await expect(page).toHaveURL(`/feed/${feedID}/entries/starred`);
    await expect(page.locator(".rc-source-list")).toHaveAttribute("data-filter", "starred");
    await expect(page.locator(`.rc-src[href="/feed/${feedID}/entries/starred"]`).first()).toHaveClass(/selected/);
    await page.goBack();
    await expect(page.locator(".rc-source-list")).toHaveAttribute("data-filter", "unread");
    await expect(page.locator(".rc-source-list")).toHaveAttribute("data-scope", `feed:${feedID}`);
    await expect(page.locator(`.rc-src[href="/feed/${feedID}/entries"]`).first()).toHaveClass(/selected/);
    await page.goForward();
    await expect(page.locator(".rc-source-list")).toHaveAttribute("data-filter", "starred");
    await expect(page.locator(`.rc-src[href="/feed/${feedID}/entries/starred"]`).first()).toHaveClass(/selected/);
  });

  test("browser cache isolates source fragments after an account switch", async ({ page }) => {
    const feedURL = await setup(page);
    const feedID = feedURL.match(/\/feed\/(\d+)/)?.[1];
    expect(feedID).toBeTruthy();
    const first = await page.evaluate(async () => {
      const response = await fetch("/reeder/sources?filter=history&scope=all");
      return {status:response.status, etag:response.headers.get("ETag"), body:await response.text()};
    });
    expect(first.status).toBe(200);
    expect(first.etag).toBeTruthy();
    expect(first.body).toContain("Design Feed");

    const username = `reeder-isolation-${Date.now()}`;
    await page.goto("/user/create");
    await page.locator("#form-username").fill(username);
    await page.locator("#form-password").fill("test123");
    await page.locator("#form-confirmation").fill("test123");
    await Promise.all([page.waitForURL("/users"), page.locator('form[action="/user/save"] button[type=submit]').click()]);
    const csrf = await page.locator("body").getAttribute("data-csrf-token") || "";
    await page.request.post("/logout", {form:{csrf}, maxRedirects:0});
    await page.goto("/");
    await page.locator("#form-username").fill(username);
    await page.locator("#form-password").fill("test123");
    await Promise.all([page.waitForURL(url => url.pathname !== "/"), page.locator("form button[type=submit]").click()]);
    await setTheme(page);

    const second = await page.evaluate(async () => {
      const response = await fetch("/reeder/sources?filter=history&scope=all");
      return {status:response.status, etag:response.headers.get("ETag"), body:await response.text()};
    });
    expect(second.status).toBe(200);
    expect(second.etag).not.toBe(first.etag);
    expect(second.body).not.toContain("Design Feed");

    const foreign = await page.evaluate(async ({feedID, etag}) => {
      const response = await fetch(`/reeder/sources?filter=history&scope=feed:${feedID}`, {headers:{"If-None-Match":etag}});
      return {status:response.status, body:await response.text()};
    }, {feedID:feedID!, etag:first.etag!});
    expect(foreign.status).toBe(404);
    expect(foreign.body).not.toContain("Design Feed");
  });

  test("pending star after Back is reconciled into the visible list", async ({ page }) => {
    await setup(page);
    await page.goto("/entries/all");
    const row = page.locator(".rc-row").first();
    const id = Number(await row.getAttribute("data-entry-id"));
    if ((await row.locator(".rc-row-time").textContent())?.includes("★")) {
      await page.request.post(`/entry/star/${id}`, {headers:{"X-Csrf-Token":await page.locator("body").getAttribute("data-csrf-token") || "", "Content-Type":"application/json"}, data:{}});
      await page.reload();
    }
    await page.locator(`.rc-row[data-entry-id="${id}"] .rc-row-inner`).click();
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");

    let release!: () => void;
    const gate = new Promise<void>(resolve => release = resolve);
    let started!: () => void;
    const startedGate = new Promise<void>(resolve => started = resolve);
    await page.route(`**/entry/star/${id}`, async route => {
      started();
      await gate;
      try { await route.continue(); } catch {}
    });
    await page.keyboard.press("s");
    await startedGate;
    await page.goBack();
    await expect(page.locator(`.rc-row[data-entry-id="${id}"]`)).toBeVisible();
    release();
    await expect(page.locator(`.rc-row[data-entry-id="${id}"] .rc-row-time`)).toContainText("★");
  });

  test("lost accepted toolbar response reconciles without relying on acknowledgement", async ({ page }) => {
    const rows = await uniqueFeedRows(page);
    const row = rows.first();
    const id = Number(await row.getAttribute("data-entry-id"));
    const article = await row.locator(".rc-row-inner").getAttribute("href");
    if (!article || !id) throw new Error("fresh feed article is missing");
    await setEntryStarred(page, id, false);
    await page.goto(article);
    const form = page.locator(`.rc-article form[action$="/entry/star/${id}"]`);
    await expect(form).toHaveCount(1);

    let committed = false;
    await page.route(`**/entry/star/${id}`, async route => {
      const response = await route.fetch({timeout:5000});
      committed = response.ok() && (await response.json()).starred === true;
      await route.abort("failed");
    });
    const failed = page.waitForEvent("requestfailed", {predicate:request => request.method() === "POST" && request.url().endsWith(`/entry/star/${id}`), timeout:5000});
    await form.evaluate((element: HTMLFormElement) => element.requestSubmit());
    await failed;
    await expect.poll(() => committed, {timeout:5000}).toBe(true);
    expect(await serverListContains(page, "/starred", id)).toBe(true);

    await page.evaluate(() => history.back());
    await expect(page).toHaveURL(/\/feed\/\d+\/entries\/all$/);
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "list");
    const listRow = page.locator(`.rc-row[data-entry-id="${id}"]`);
    await expect(listRow).toBeVisible();
    await expect(listRow.locator(".rc-row-time")).toContainText("★");
  });

  test("direct article write reconciles a newly committed cross-scope list", async ({ page }) => {
    const rows = await uniqueFeedRows(page);
    const row = rows.first();
    const id = Number(await row.getAttribute("data-entry-id"));
    const article = await row.locator(".rc-row-inner").getAttribute("href");
    if (!article) throw new Error("article URL missing");
    await setEntryStarred(page, id, false);
    await page.goto("/starred");
    const initialBadge = Number((await page.locator(".rc-source-list .rc-src.smart .rc-count").textContent())?.trim());
    await page.goto(article);

    let release!: () => void;
    const gate = new Promise<void>(resolve => release = resolve);
    let started!: () => void;
    const startedGate = new Promise<void>(resolve => started = resolve);
    await page.route(`**/entry/star/${id}`, async route => {
      started();
      await gate;
      try { await route.continue(); } catch {}
    });
    await page.keyboard.press("s");
    await startedGate;
    await page.evaluate(() => (window as any).picofluxReederNavigate("/starred"));
    await expect(page).toHaveURL("/starred");
    release();
    await expect(page.locator(`.rc-row[data-entry-id="${id}"]`)).toHaveCount(1);
    await expect(page.locator(".rc-source-list .rc-src.smart .rc-count")).toHaveText(String(initialBadge + 1));
    expect(await serverListContains(page, "/starred", id)).toBe(true);
  });

  test("write settlement invalidates an already-started cross-scope navigation", async ({ page }) => {
    const rows = await uniqueFeedRows(page);
    const row = rows.first();
    const id = Number(await row.getAttribute("data-entry-id"));
    const article = await row.locator(".rc-row-inner").getAttribute("href");
    if (!article) throw new Error("article URL missing");
    await setEntryStarred(page, id, false);
    await page.goto("/starred");
    const initialBadge = Number((await page.locator(".rc-source-list .rc-src.smart .rc-count").textContent())?.trim());
    await page.goto(article);

    let postRelease!: () => void;
    const postGate = new Promise<void>(resolve => postRelease = resolve);
    let postStarted!: () => void;
    const postStartedGate = new Promise<void>(resolve => postStarted = resolve);
    await page.route(`**/entry/star/${id}`, async route => {
      postStarted();
      await postGate;
      try { await route.continue(); } catch {}
    });

    let listPayload!: Awaited<ReturnType<typeof page.request.fetch>>;
    let listCaptured!: () => void;
    const listCapturedGate = new Promise<void>(resolve => listCaptured = resolve);
    let listRelease!: () => void;
    const listReleaseGate = new Promise<void>(resolve => listRelease = resolve);
    await page.route("**/starred", async route => {
      if (route.request().headers()["x-reeder-panes"] !== "list,article") return route.continue();
      listPayload = await route.fetch();
      listCaptured();
      await listReleaseGate;
      await route.fulfill({response:listPayload});
    });

    await page.keyboard.press("s");
    await postStartedGate;
    void page.evaluate(() => { void (window as any).picofluxReederNavigate("/starred"); });
    await listCapturedGate;
    const postSettled = page.waitForResponse(response => response.url().endsWith(`/entry/star/${id}`) && response.status() === 200);
    postRelease();
    await postSettled;
    listRelease();
    await expect(page).toHaveURL("/starred");
    await expect(page.locator(`.rc-row[data-entry-id="${id}"]`)).toHaveCount(1);
    await expect(page.locator(".rc-source-list .rc-src.smart .rc-count")).toHaveText(String(initialBadge + 1));
    expect(await serverListContains(page, "/starred", id)).toBe(true);
  });

  test("newer same-view write retries a superseded corrective list", async ({ page }) => {
    const feedURL = await setup(page);
    const feedAllURL = feedURL.replace("/entries", "/entries/all");
    await page.goto(feedAllURL);
    const rows = page.locator(".rc-row");
    expect(await rows.count()).toBeGreaterThan(1);
    const a = Number(await rows.nth(0).getAttribute("data-entry-id"));
    const b = Number(await rows.nth(1).getAttribute("data-entry-id"));
    const articleA = await rows.nth(0).locator(".rc-row-inner").getAttribute("href");
    if (!articleA || !a || !b || a === b) throw new Error(`invalid feed fixture rows a=${a} b=${b}`);
    await setEntryStarred(page, a, false);
    await setEntryStarred(page, b, true);
    await page.goto("/starred");
    await expect(page.locator(`.rc-row[data-entry-id="${a}"]`)).toHaveCount(0);
    await expect(page.locator(`.rc-row[data-entry-id="${b}"]`)).toHaveCount(1);
    const initialBadge = Number((await page.locator(".rc-source-list .rc-src.smart .rc-count").textContent())?.trim());
    expect(initialBadge).toBeGreaterThan(0);
    await page.goto(articleA);
    await expect(page.locator(`.rc-article form[action$="/entry/star/${a}"]`)).toHaveCount(1);

    let releaseA!: () => void;
    const gateA = new Promise<void>(resolve => releaseA = resolve);
    let startedA!: () => void;
    const startedAGate = new Promise<void>(resolve => startedA = resolve);
    await page.route(`**/entry/star/${a}`, async route => {
      startedA();
      await gateA;
      try { await route.continue(); } catch {}
    });
    await page.keyboard.press("s");
    await startedAGate;
    void page.evaluate(() => { void (window as any).picofluxReederNavigate("/starred"); });
    await expect(page.locator(`.rc-row[data-entry-id="${b}"]`)).toHaveCount(1);

    let correctiveReleased = false;
    let correctiveCaptured!: () => void;
    const correctiveCapturedGate = new Promise<void>(resolve => correctiveCaptured = resolve);
    let releaseCorrective!: () => void;
    const correctiveGate = new Promise<void>(resolve => releaseCorrective = resolve);
    let heldCorrective = false;
    let correctiveRequests = 0;
    await page.route("**/starred", async route => {
      if (route.request().headers()["x-reeder-panes"] !== "list") return route.continue();
      correctiveRequests++;
      if (heldCorrective) return route.continue();
      heldCorrective = true;
      const response = await route.fetch();
      correctiveCaptured();
      await correctiveGate;
      correctiveReleased = true;
      await route.fulfill({response});
    });
    releaseA();
    await correctiveCapturedGate;

    const bRow = page.locator(`.rc-row[data-entry-id="${b}"]`);
    await bRow.evaluate(row => {
      document.querySelectorAll(".rc-row.selected").forEach(item => item.classList.remove("selected"));
      row.classList.add("selected");
    });
    const unstarB = page.waitForResponse(response => response.url().endsWith(`/entry/star/${b}`) && response.status() === 200);
    await page.keyboard.press("s");
    await unstarB;
    await expect(bRow).toHaveCount(0);
    releaseCorrective();
    await expect.poll(() => correctiveReleased).toBe(true);
    await expect.poll(() => correctiveRequests, {timeout:5000}).toBeGreaterThanOrEqual(2);
    await expect(page.locator(`.rc-row[data-entry-id="${a}"]`)).toHaveCount(1);
    await expect(page.locator(`.rc-row[data-entry-id="${b}"]`)).toHaveCount(0);
    await expect(page.locator(".rc-source-list .rc-src.smart .rc-count")).toHaveText(String(initialBadge));
    expect(await serverListContains(page, "/starred", a)).toBe(true);
    expect(await serverListContains(page, "/starred", b)).toBe(false);
  });

  test("pre-mutation retained payload cannot erase an acknowledged star", async ({ page }) => {
    await setup(page);
    await page.goto("/entries/all");
    const row = page.locator(".rc-row").first();
    const id = Number(await row.getAttribute("data-entry-id"));
    if ((await row.locator(".rc-row-time").textContent())?.includes("★")) {
      await page.request.post(`/entry/star/${id}`, {headers:{"X-Csrf-Token":await page.locator("body").getAttribute("data-csrf-token") || "", "Content-Type":"application/json"}, data:{}});
      await page.reload();
    }
    await page.locator(`.rc-row[data-entry-id="${id}"] .rc-row-inner`).click();
    const readAction = page.locator(".rc-article form[action$='/entry/status']");
    await Promise.all([page.waitForResponse(response => response.url().endsWith("/entry/status") && response.request().method() === "POST"), readAction.evaluate((form: HTMLFormElement) => form.requestSubmit())]);

    let payload!: Awaited<ReturnType<typeof page.request.fetch>>;
    let captured!: () => void;
    const capturedGate = new Promise<void>(resolve => captured = resolve);
    let release!: () => void;
    const releaseGate = new Promise<void>(resolve => release = resolve);
    await page.route("**/entries/all", async route => {
      if (route.request().headers()["x-reeder-panes"] !== "list") return route.continue();
      payload = await route.fetch();
      captured();
      await releaseGate;
      await route.fulfill({response:payload});
    });

    void page.goBack();
    await capturedGate;
    await page.keyboard.press("s");
    await expect(page.locator(`.rc-row[data-entry-id="${id}"] .rc-row-time`)).toContainText("★");
    release();
    await page.waitForTimeout(300);
    await expect(page.locator(`.rc-row[data-entry-id="${id}"] .rc-row-time`)).toContainText("★");
  });

  test("source-only refresh does not bless the retained list validator", async ({ page }) => {
    await setup(page);
    await page.goto("/entries/all");
    const initialValidator = await page.locator(".rc").getAttribute("data-list-validator");
    expect(initialValidator).toBeTruthy();
    await page.locator(".rc-row-inner").first().click();
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");

    let sourceResponses = 0;
    let conditionalValidator = "";
    await page.route("**/reeder/sources?**", async route => {
      sourceResponses++;
      if (sourceResponses === 1) {
        const response = await route.fetch();
        await route.fulfill({response, headers:{...response.headers(), etag:'"source-only-newer"'}});
        return;
      }
      conditionalValidator = route.request().headers()["if-none-match"] || "";
      await route.continue();
    });

    await page.evaluate(() => window.dispatchEvent(new CustomEvent("picoflux:reeder:refresh-sources")));
    await expect.poll(() => sourceResponses).toBe(1);
    await page.goBack();
    await expect.poll(() => conditionalValidator).not.toBe("");
    expect(conditionalValidator).toBe(`"${initialValidator}"`);
  });

  test("delayed retained revalidation cannot replace another scope's sources", async ({ page }) => {
    await setup(page);
    await page.goto("/unread");
    await page.locator(".rc-row-inner").first().click();
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");

    let delayed = false;
    let release!: () => void;
    const gate = new Promise<void>(resolve => release = resolve);
    let started!: () => void;
    const startedGate = new Promise<void>(resolve => started = resolve);
    await page.route("**/reeder/sources?**", async route => {
      const url = new URL(route.request().url());
      if (!delayed && url.searchParams.get("filter") === "unread") {
        delayed = true;
        started();
        await gate;
        try { await route.continue(); } catch {}
        return;
      }
      await route.continue();
    });

    await page.goBack();
    await startedGate;
    await page.locator("[data-pane=list] [data-filter=starred]").click();
    await expect(page).toHaveURL("/starred");
    await expect(page.locator(".rc-source-list")).toHaveAttribute("data-filter", "starred");
    release();
    await page.waitForTimeout(500);
    await expect(page.locator(".rc-source-list")).toHaveAttribute("data-filter", "starred");
  });

  test("incomplete pane response falls back without mutating rendered state", async ({ page }) => {
    await setup(page);
    await page.evaluate(() => (window as any).__oldList = document.querySelector("[data-pane=list]"));
    let forged = false;
    await page.route("**/entries/all", async route => {
      if (!forged) {
        forged = true;
        await route.fulfill({status:200, contentType:"text/html", body:'<!doctype html><html><head></head><body><main class="rc" data-view="list" data-panes="sources"><aside class="rc-pane" data-pane="sources"></aside></main></body></html>'});
      } else await route.continue();
    });
    await page.locator("[data-filter=all]").click();
    await expect(page).toHaveURL(/\/entries\/all$/);
    expect(await page.evaluate(() => (window as any).__oldList === document.querySelector("[data-pane=list]"))).toBe(false);
    await expect(page.locator(".rc-source-list")).toHaveAttribute("data-filter", "all");
  });

  test("aborted slow navigation cannot leave the loader visible", async ({ page }) => {
    await setup(page);
    const firstHref = await page.locator(".rc-row-inner").first().getAttribute("href");
    const secondHref = await page.locator(".rc-row-inner").nth(1).getAttribute("href");
    await page.route(`**${firstHref}`, async route => { await new Promise(resolve => setTimeout(resolve, 350)); try { await route.continue(); } catch {} });
    await page.evaluate(async href => { void (window as any).picofluxReederNavigate(href); }, firstHref);
    await page.waitForTimeout(160);
    await page.evaluate(async href => { await (window as any).picofluxReederNavigate(href); }, secondHref);
    await expect(page).toHaveURL(new RegExp(`${secondHref}$`));
    await page.waitForTimeout(400);
    await expect(page.locator(".rc")).not.toHaveClass(/rc-loading/);
  });

  test("whole row opens article from padding, excerpt and thumbnail", async ({ page }) => {
    const feedURL = await setup(page);
    const feedID = feedURL.match(/\/feed\/(\d+)/)?.[1];
    expect(feedID).toBeTruthy();
    await page.goto(`/feed/${feedID}/entries/all`);
    const row = page.locator(".rc-row:has(.rc-thumb)").first();
    await row.scrollIntoViewIfNeeded();
    await expect(row).toBeVisible();
    const targets = ["padding", "excerpt", "thumbnail"];
    for (const target of targets) {
      const href = await row.locator(".rc-row-inner").getAttribute("href");
      expect(href).toBeTruthy();
      if (target === "padding") {
        const box = await row.boundingBox();
        if (!box) throw new Error("row missing");
        if (test.info().project.use.hasTouch) await page.touchscreen.tap(box.x + 12, box.y + 8);
        else await page.mouse.click(box.x + 12, box.y + 8);
      } else {
        const point = row.locator(target === "excerpt" ? ".rc-row-excerpt" : ".rc-thumb");
        if (test.info().project.use.hasTouch) await point.tap();
        else await point.click();
      }
      await expect(page).toHaveURL(new RegExp(`${href}$`));
      await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");
      await page.goBack();
      await expect(page.locator(".rc")).toHaveAttribute("data-view", "list");
    }
  });

  test("short article pull direction chooses neighbour from signed touch", async ({ page }) => {
    test.skip(!test.info().project.use.hasTouch, "real touch requires a touch project");
    const feedURL = await setup(page);
    const originalURL = await articleURL(page, feedURL);
    const scroll = page.locator("[data-pane=article] .rc-scroll");
    await scroll.evaluate(el => el.scrollTop = 0);
    const box = await scroll.boundingBox(); if (!box) throw new Error("article scroll missing");
    const previous = await page.locator("[data-pane=article] [data-nav=prev]").first().getAttribute("href");
    const next = await page.locator("[data-pane=article] [data-nav=next]").first().getAttribute("href");
    expect(previous).toBeTruthy(); expect(next).toBeTruthy();

    await touch(page, "[data-pane=article] .rc-scroll", box.y + 80, box.y + 260);
    await expect(page).toHaveURL(new RegExp(`${previous}$`));
    await page.goto(originalURL);
    const shortAgain = await scroll.boundingBox(); if (!shortAgain) throw new Error("article scroll missing");
    await touch(page, "[data-pane=article] .rc-scroll", shortAgain.y + 260, shortAgain.y + 80);
    await expect(page).toHaveURL(new RegExp(`${next}$`));
  });

  test("server preferences reconcile on reopen and select arrows stay native", async ({ page }) => {
    await setup(page);
    await page.locator("[data-reeder-list-settings]").click();
    const mark = page.locator("input[aria-label='Mark article as read on open']");
    await mark.uncheck();
    await expect.poll(() => page.locator("body").getAttribute("data-reeder-mark-read-on-view")).toBe("false");
    await page.keyboard.press("Escape");
    await page.locator("[data-reeder-list-settings]").click();
    await expect(mark).not.toBeChecked();
    await page.keyboard.press("Escape");
    await page.reload();
    await page.locator("[data-reeder-list-settings]").click();
    await expect(mark).not.toBeChecked();
    await page.keyboard.press("Escape");
    await page.evaluate(() => {
      (window as any).__heldRAF = [];
      window.requestAnimationFrame = callback => { (window as any).__heldRAF.push(callback); return (window as any).__heldRAF.length; };
    });
    await page.locator("[data-reeder-list-settings]").click();

    const theme = page.locator("select[aria-label=Theme]");
    await theme.focus();
    await page.evaluate(() => {
      const callbacks = (window as any).__heldRAF.splice(0);
      for (const callback of callbacks) callback(performance.now());
    });
    await expect(theme).toBeFocused();
    const before = await theme.inputValue();
    await page.keyboard.press("ArrowDown");
    const after = await theme.inputValue();
    await expect(theme).toBeFocused();
    expect(after !== before || await theme.evaluate(el => el === document.activeElement)).toBeTruthy();
  });

  test("real touch long press focuses menu and Escape restores invoking row", async ({ page }) => {
    test.skip(!test.info().project.use.hasTouch, "real touch requires a touch project");
    await setup(page);
    const row = page.locator(".rc-row").first();
    await touchLongPress(page, ".rc-row");
    const items = page.locator(".rc-sheet [role=menuitem]");
    await expect(items.first()).toBeFocused();
    await page.keyboard.press("ArrowDown");
    await expect(items.nth(1)).toBeFocused();
    await page.keyboard.press("ArrowUp");
    await expect(items.first()).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(row.locator(".rc-row-inner")).toBeFocused();
  });

  test("Back restores the rendered list scroll position", async ({ page }) => {
    await setup(page);
    const listScroll = page.locator("[data-pane=list] .rc-scroll");
    const target = 437;
    await listScroll.evaluate((el, top) => el.scrollTop = top, target);
    await expect.poll(() => listScroll.evaluate(el => el.scrollTop)).toBeCloseTo(target, 0);
    await page.locator(".rc-row").nth(5).locator(".rc-row-inner").evaluate((link: HTMLAnchorElement) => link.click());
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");
    await page.goBack();
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "list");
    await expect.poll(() => listScroll.evaluate(el => el.scrollTop)).toBeCloseTo(target, 0);
  });

  test("deep article Back and print retain full content", async ({ page }) => {
    await setup(page);
    const row = page.locator(".rc-row").first();
    await row.locator(".rc-row-inner").click();
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");
    const fetchPromise = page.waitForResponse(response => response.url().includes("/entry/download/") && response.request().method() === "POST");
    await page.locator("form[action*='/entry/download/']").evaluate((form: HTMLFormElement) => form.requestSubmit());
    await fetchPromise;
    await expect.poll(() => page.locator(".rc-doc .body").evaluate(el => el.childElementCount)).toBeGreaterThan(75);
    const scroll = page.locator("[data-pane=article] .rc-scroll");
    const bodyCount = await page.locator(".rc-doc .body").evaluate(el => el.childNodes.length);
    await scroll.evaluate(el => el.scrollTop = Math.min(30000, el.scrollHeight * .8));
    const deep = await scroll.evaluate(el => el.scrollTop);
    await page.goBack();
    await page.goForward();
    await expect.poll(() => scroll.evaluate(el => el.scrollTop)).toBeCloseTo(deep, 0);
    await page.emulateMedia({media:"print"});
    expect(await page.locator(".rc-doc .body").evaluate(el => el.childNodes.length)).toBe(bodyCount);
  });

  test("forced layout keeps list inside tablet viewport", async ({ page }) => {
    await setup(page);
    await page.setViewportSize({width:834,height:900});
    await page.evaluate(() => localStorage.setItem("picoflux:reeder:settings", JSON.stringify({layout:"single"})));
    await page.reload();
    const list = await page.locator("[data-pane=list]").boundingBox();
    expect(list?.x).toBe(0);
    expect((list?.x || 0) + (list?.width || 0)).toBeLessThanOrEqual(834);
  });

  test("history article renders from a hidden feed with no unread entries", async ({ page }) => {
    const feedURL = await setup(page);
    const ids = await page.locator(".rc-row").evaluateAll(rows => rows.map(row => Number((row as HTMLElement).dataset.entryId)).filter(Boolean));
    const statusResponse = await page.request.post("/entry/status", {headers:{"X-Csrf-Token":await page.locator("body").getAttribute("data-csrf-token") || "", "Content-Type":"application/json"}, data:{entry_ids:ids, status:"read"}});
    expect(statusResponse.ok()).toBeTruthy();
    const feedID = feedURL.match(/\/feed\/(\d+)/)?.[1];
    expect(feedID).toBeTruthy();
    await page.goto(`/feed/${feedID}/edit`);
    await page.locator("input[name=hide_globally]").check();
    const form = page.locator("form[action$='/feed/" + feedID + "/update']");
    await Promise.all([page.waitForURL(/\/feed\/\d+\/entries/), form.locator("button[type=submit]").first().click()]);
    await page.goto("/history");
    const historyLink = page.locator(".rc-row-inner").first();
    await expect(historyLink).toBeVisible();
    const href = await historyLink.getAttribute("href");
    expect(href).toMatch(/^\/history\/entry\//);
    const response = await page.goto(href!);
    expect(response?.status()).toBe(200);
    await expect(page.locator(".rc-doc")).toBeVisible();
    await expect(page.locator("[data-pane=list] .rc-row.selected")).toHaveCount(1);
    await expect(page.locator("[data-pane=list] .rc-top-title")).toHaveText("History");
  });

  test("signed-in Reeder viewer gets a public shared article", async ({ page }) => {
    const feedURL = await setup(page);
    await articleURL(page, feedURL);
    const responsePromise = page.waitForResponse(response => response.url().includes("/entry/share/") && response.request().method() === "POST");
    await page.locator("form[action*='/entry/share/']").evaluate((form: HTMLFormElement) => form.requestSubmit());
    const response = await responsePromise;
    expect([200, 301, 302, 303]).toContain(response.status());
    await expect(page).toHaveURL(/\/share\//);
    await expect(page.locator(".entry-content")).toBeVisible();
    await expect(page.locator(".rc")).toHaveCount(0);
    await expect(page.locator("body")).not.toHaveAttribute("data-csrf-token");
  });

  test("article-only response patches selected and read row state", async ({ page }) => {
    await setup(page);
    await page.request.post("/reeder/preferences", {form:{csrf:await page.locator("body").getAttribute("data-csrf-token") || "", mark_read_on_view:"on"}});
    await page.reload();
    const row = page.locator(".rc-row").first();
    const id = await row.getAttribute("data-entry-id");
    await row.locator(".rc-row-inner").click();
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");
    const updated = page.locator(`.rc-row[data-entry-id="${id}"]`);
    await expect(updated).toHaveClass(/selected/);
    await expect(updated).toHaveClass(/read/);
  });

  test("Reeder article neighbours follow tied list order", async ({ page }) => {
    await login(page);
    await setTheme(page);
    await subscribe(page, "tied.xml");
    await page.evaluate(async () => {
      await fetch("/reeder/preferences", {method:"POST", headers:{"Content-Type":"application/x-www-form-urlencoded", "X-Csrf-Token":document.body.dataset.csrfToken || ""}, body:new URLSearchParams({csrf:document.body.dataset.csrfToken || "", entry_direction:"desc"})});
    });
    await page.goto("/unread");
    const hrefs = await page.locator(".rc-row-inner").evaluateAll(links => links.slice(0, 3).map(link => link.getAttribute("href")));
    expect(hrefs).toHaveLength(3);
    await page.locator(".rc-row-inner").nth(1).evaluate((link: HTMLAnchorElement) => link.click());
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");
    await expect(page.locator("[data-pane=article] [data-nav=next]").first()).toHaveAttribute("href", hrefs[2]!);
  });

  test("theme switch refreshes offline fallback markup", async ({ page, context }) => {
    await login(page);
    await subscribe(page);
    await setTheme(page, "system_serif");
    await page.evaluate(async () => navigator.serviceWorker.ready);
    await setTheme(page, "reeder");
    await page.reload();
    await page.evaluate(async () => navigator.serviceWorker.ready);
    await expect(page.locator("body")).toHaveAttribute("data-offline-cache-ready", "true");
    const cachedTheme = await page.evaluate(async () => {
      const cache = await caches.open("offline-2");
      const response = await cache.match("/offline");
      const html = await response?.text();
      return html?.match(/data-theme="([^"]+)"/)?.[1];
    });
    expect(cachedTheme).toBe("reeder");
    await context.setOffline(true);
    await page.goto("/unread?offline=audit");
    await expect(page.locator("html")).toHaveAttribute("data-theme", "reeder");
    await expect(page.locator("body")).toContainText("offline");
  });

  test("star history mutation reaches server and survives navigation", async ({ page }) => {
    const assertCSP = await watchCSP(page);
    const feedURL = await setup(page);
    await page.goto(feedURL);
    const id = await entryID(page);
    const row = page.locator(`.rc-row[data-entry-id="${id}"]`);
    await row.locator(".rc-row-inner").evaluate((link: HTMLAnchorElement) => link.focus());
    await page.keyboard.press("s");
    await expect.poll(async () => serverListContains(page, "/starred", id)).toBe(true);
    await row.locator(".rc-row-inner").evaluate((link: HTMLAnchorElement) => link.click());
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");
    await page.goBack();
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "list");
    expect(await serverListContains(page, "/starred", id)).toBe(true);
    assertCSP();
  });

  test("Reader View response changes article body", async ({ page }) => {
    const assertCSP = await watchCSP(page);
    const feedURL = await setup(page); await articleURL(page, feedURL);
    const before = await page.locator(".rc-doc .body").innerHTML();
    const responsePromise = page.waitForResponse(response => response.url().includes("/entry/download/") && response.request().method() === "POST");
    await page.locator("form[action*='/entry/download/']").evaluate((form: HTMLFormElement) => form.requestSubmit());
    const response = await responsePromise;
    expect(response.status()).toBe(200);
    const json = await response.json();
    expect(json).toHaveProperty("content");
    await expect.poll(() => page.locator(".rc-doc .body").innerHTML()).not.toBe(before);
    assertCSP();
  });

  test("swipe mutation reaches server state", async ({ page }) => {
    test.skip(!test.info().project.use.hasTouch, "real touch requires a touch project");
    const feedURL = await setup(page);
    await page.goto(feedURL);
    const id = await entryID(page);
    const row = page.locator(`.rc-row[data-entry-id="${id}"]`);
    await row.scrollIntoViewIfNeeded();
    const box = await row.boundingBox(); if (!box) throw new Error("row missing");
    const session = await page.context().newCDPSession(page);
    const y = box.y + box.height / 2;
    await session.send("Input.dispatchTouchEvent", {type:"touchStart", touchPoints:[{x:box.x + 35, y, id:1}]});
    await session.send("Input.dispatchTouchEvent", {type:"touchMove", touchPoints:[{x:box.x + 145, y, id:1}]});
    await session.send("Input.dispatchTouchEvent", {type:"touchEnd", touchPoints:[]});
    await session.detach();
    await expect(row).toHaveClass(/read/);
    const response = await page.request.get("/entries/all");
    expect(await response.text()).toMatch(new RegExp(`class="rc-row[^\"]*read[^\"]*"[^>]*data-entry-id="${id}"`));
  });

  test("article star label, original URL and reduced-motion Space stay correct", async ({ page }) => {
    const assertCSP = await watchCSP(page);
    await page.emulateMedia({reducedMotion:"reduce"});
    const feedURL = await setup(page); await articleURL(page, feedURL);
    const star = page.locator("form[action*='/entry/star/'] button");
    const starResponse = page.waitForResponse(response => response.url().includes("/entry/star/") && response.request().method() === "POST");
    await star.click();
    expect(await (await starResponse).json()).toEqual({starred:true});
    await expect(star).toHaveAttribute("aria-label", /Unstar/i);
    const unstarResponse = page.waitForResponse(response => response.url().includes("/entry/star/") && response.request().method() === "POST");
    await star.click();
    expect(await (await unstarResponse).json()).toEqual({starred:false});
    await expect(star).toHaveAttribute("aria-label", /Star/i);

    const original = await page.locator(".rc-doc").getAttribute("data-original-url");
    expect(original).toMatch(/^http:\/\/127\.0\.0\.1:8096/);
    await page.locator("[data-reeder-article-settings]").click();
    const popupPromise = page.waitForEvent("popup");
    await page.getByRole("button", {name:"Open in Browser"}).click();
    const popup = await popupPromise;
    await expect(popup).toHaveURL(original!);
    await popup.close();

    await page.evaluate(() => {
      const scroll = document.querySelector("[data-pane=article] .rc-scroll") as HTMLElement;
      const originalScroll = scroll.scrollBy.bind(scroll);
      (window as any).__spaceBehavior = "unset";
      scroll.scrollBy = ((options: ScrollToOptions) => {
        (window as any).__spaceBehavior = options.behavior;
        originalScroll(options);
      }) as typeof scroll.scrollBy;
    });
    await page.evaluate(() => (document.activeElement as HTMLElement)?.blur());
    await page.keyboard.press("Space");
    await expect.poll(() => page.evaluate(() => (window as any).__spaceBehavior)).toBe("auto");
    assertCSP();
  });

  test("acknowledged article mutations patch retained list membership", async ({ page }) => {
    await setup(page);
    await page.goto("/entries/all");
    const id = await entryID(page);
    if (await serverListContains(page, "/starred", id)) {
      await page.request.post(`/entry/star/${id}`, {headers:{"X-Csrf-Token":await page.locator("body").getAttribute("data-csrf-token") || "", "Content-Type":"application/json"}, data:{}});
    }
    await page.locator(`.rc-row[data-entry-id="${id}"] .rc-row-inner`).click();
    const star = page.locator("form[action*='/entry/star/'] button");
    await star.click();
    await expect(star).toHaveAttribute("aria-label", /Unstar/i);
    await page.goBack();
    await expect(page.locator(`.rc-row[data-entry-id="${id}"] .rc-row-time`)).toContainText("★");

    await page.goto("/starred");
    await expect(page.locator(`.rc-row[data-entry-id="${id}"]`)).toHaveCount(1);
    await page.locator(`.rc-row[data-entry-id="${id}"] .rc-row-inner`).click();
    await page.locator("form[action*='/entry/star/'] button").click();
    await page.goBack();
    await expect(page.locator(`.rc-row[data-entry-id="${id}"]`)).toHaveCount(0);
  });

  test("retained list picks up a real feed refresh insertion", async ({ page }) => {
    await login(page); await setTheme(page);
    await subscribe(page, "refresh.xml");
    const source = page.locator(`.rc-source-list .rc-src[href*='/feed/']`).filter({hasText:"Refresh Feed"}).first();
    const href = await source.getAttribute("href");
    expect(href).toBeTruthy();
    const allHref = href!.replace("/entries", "/entries/all");
    await page.goto(allHref);
    const ids = await page.locator(".rc-row").evaluateAll(rows => rows.map(row => Number((row as HTMLElement).dataset.entryId)).filter(Boolean));
    if (ids.length) expect((await page.request.post("/entry/status", {headers:{"X-Csrf-Token":await page.locator("body").getAttribute("data-csrf-token") || "", "Content-Type":"application/json"}, data:{entry_ids:ids, status:"unread"}})).ok()).toBeTruthy();
    await page.goto(href!);
    await page.locator(".rc-row-inner").first().click();
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");
    const refresh = page.waitForResponse(response => response.url().endsWith("/refresh") && response.request().method() === "POST");
    await page.keyboard.press("R");
    expect([200, 301, 302, 303]).toContain((await refresh).status());
    await expect(page.locator(".rc")).toHaveAttribute("data-view", "article");
    await page.goBack();
    await expect(page.locator(".rc-row-title").filter({hasText:"Inserted by refresh"})).toHaveCount(1);
  });

  test("second page mutation revalidates a retained list on Back", async ({ page, context }) => {
    await setup(page);
    await page.goto("/entries/all");
    const id = await entryID(page);
    await page.locator(`.rc-row[data-entry-id="${id}"] .rc-row-inner`).click();
    const other = await context.newPage();
    await other.goto("/entries/all");
    const response = await other.request.post(`/entry/star/${id}`, {headers:{"X-Csrf-Token":await other.locator("body").getAttribute("data-csrf-token") || "", "Content-Type":"application/json"}, data:{}});
    expect(await response.json()).toEqual({starred:true});
    await page.goBack();
    await expect(page.locator(`.rc-row[data-entry-id="${id}"] .rc-row-time`)).toContainText("★");
    await other.close();
  });

  for (const trigger of ["shortcut", "button"] as const) {
    test(`mark all ${trigger} replaces an article URL with fresh list content`, async ({ page }) => {
      await setup(page);
      await page.goto("/unread");
      await page.evaluate(() => localStorage.setItem("picoflux:reeder:settings", JSON.stringify({askBefore:false,openNext:false})));
      await page.reload();
      await page.locator(".rc-row-inner").first().click();
      await expect(page).toHaveURL(/\/unread\/entry\/\d+$/);
      let listDownloads = 0;
      await page.route("**/unread", async route => {
        if (route.request().headers()["x-reeder-panes"] === "list,article") listDownloads++;
        await route.continue();
      });
      if (trigger === "shortcut") await page.keyboard.press("a");
      else await page.locator(".rc-list form[action$='mark-all-as-read']").evaluate((form: HTMLFormElement) => form.requestSubmit());
      await expect(page).toHaveURL("/unread");
      await expect(page.locator(".rc")).toHaveAttribute("data-view", "list");
      await expect(page.locator(".rc-row")).toHaveCount(0);
      await expect(page.locator(".rc-source-list .rc-src.smart .rc-count")).toHaveText("0");
      expect(listDownloads).toBe(1);
      const fresh = await page.request.get("/unread");
      expect(await fresh.text()).not.toContain('class="rc-row');
      await page.goBack();
      await expect(page).toHaveURL("/unread");
      await expect(page.locator(".rc-row")).toHaveCount(0);
    });
  }

  test("preferred layouts resolve to gap-free viewport geometry", async ({ page }) => {
    test.skip(test.info().project.name !== "ipad-land-light", "matrix uses one desktop Chromium context");
    await setup(page);
    const widths = [390, 834, 1180];
    const preferences = ["auto", "single", "regular", "full"] as const;
    for (const width of widths) for (const preference of preferences) {
      const expected = preference === "single" || width < 700 ? "single" : preference === "full" && width < 1100 ? "regular" : preference === "auto" ? width >= 1100 ? "full" : width >= 700 ? "regular" : "single" : preference;
      await page.setViewportSize({width,height:900});
      await page.evaluate(layout => localStorage.setItem("picoflux:reeder:settings", JSON.stringify({layout})), preference);
      for (const view of ["list", "article"] as const) {
        await page.goto(view === "list" ? "/entries/all" : `/entries/all/entry/${await entryID(page)}`);
        await expect(page.locator(".rc")).toHaveAttribute("data-effective-layout", expected);
        const geometry = await page.evaluate(y => [...document.querySelectorAll<HTMLElement>(".rc-pane.rc-pane-active")].map(pane => {
          const box = pane.getBoundingClientRect();
          const hit = document.elementFromPoint(Math.max(1, Math.min(innerWidth - 1, box.x + box.width / 2)), y)?.closest<HTMLElement>(".rc-pane");
          return {name:pane.dataset.pane, left:box.left, right:box.right, hit:hit?.dataset.pane};
        }).sort((a,b) => a.left - b.left), 240);
        expect(geometry[0]?.left).toBeCloseTo(0, 0);
        expect(geometry.at(-1)?.right).toBeCloseTo(width, 0);
        for (let index = 0; index < geometry.length; index++) {
          expect(geometry[index].hit).toBe(geometry[index].name);
          if (index) expect(geometry[index].left).toBeCloseTo(geometry[index - 1].right, 0);
        }
      }
    }
  });

  test("pull refresh uses one request while ordinary scroll does not", async ({ page }) => {
    test.skip(!test.info().project.use.hasTouch, "real touch requires a touch project");
    await setup(page);
    let refreshes = 0;
    page.on("request", request => { if (request.method() === "POST" && /\/refresh/.test(request.url())) refreshes++; });
    const scroll = page.locator("[data-pane=list] .rc-scroll");
    await scroll.evaluate(el => el.scrollTop = 0);
    const box = await scroll.boundingBox(); if (!box) throw new Error("scroll missing");
    await touch(page, "[data-pane=list] .rc-scroll", box.y + 60, box.y + 240);
    await expect.poll(() => refreshes).toBe(1);
    await scroll.evaluate(el => el.scrollTop = 0);
    await touch(page, "[data-pane=list] .rc-scroll", box.y + 240, box.y + 80);
    expect(refreshes).toBe(1);
  });
});
