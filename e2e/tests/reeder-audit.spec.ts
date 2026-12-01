import { test, expect, Page } from "@playwright/test";

async function setup(page: Page) {
  await page.goto("/");
  await page.locator("#form-username").fill("admin");
  await page.locator("#form-password").fill("test123");
  await Promise.all([page.waitForURL(url => url.pathname !== "/"), page.locator("form button[type=submit]").click()]);
  await page.goto("/settings");
  await page.locator("#form-theme").selectOption("reeder");
  const form = page.locator("#form-theme").locator("xpath=ancestor::form");
  await Promise.all([page.waitForLoadState("networkidle"), form.locator("button[type=submit]").last().click()]);
  await page.goto("/subscribe");
  await page.locator("#form-url").fill(`http://127.0.0.1:8096/fixtures/main.xml?audit=${Date.now()}`);
  const subscribe = page.locator("#form-url").locator("xpath=ancestor::form");
  await Promise.all([page.waitForLoadState("networkidle"), subscribe.locator("button[type=submit]").click()]);
  await page.goto("/unread");
}

async function touch(page: Page, selector: string, startY: number, endY: number) {
  const box = await page.locator(selector).boundingBox();
  if (!box) throw new Error("missing touch target");
  const session = await page.context().newCDPSession(page);
  const x = box.x + box.width / 2;
  await session.send("Input.dispatchTouchEvent", {type:"touchStart",touchPoints:[{x,y:startY,id:1}]});
  for (let step = 1; step <= 6; step++) {
    const y = startY + (endY - startY) * step / 6;
    await session.send("Input.dispatchTouchEvent", {type:"touchMove",touchPoints:[{x,y,id:1}]});
  }
  await session.send("Input.dispatchTouchEvent", {type:"touchEnd",touchPoints:[]});
}

test.describe("audit regressions", () => {
  test("pull refresh and ordinary scroll", async ({ page }) => {
    await setup(page);
    let refreshes = 0;
    page.on("request", request => { if (request.method() === "POST" && /\/refresh/.test(request.url())) refreshes++; });
    const scroll = page.locator("[data-pane=list] .rc-scroll");
    await page.evaluate(() => { (window as any).__touches=[]; for (const type of ["touchstart","touchmove","touchend","pointerdown","pointermove","pointerup","pointercancel"]) document.querySelector("[data-pane=list] .rc-scroll")?.addEventListener(type,(event:any)=> (window as any).__touches.push([type,event.clientY,event.touches?.[0]?.clientY]),true); });
    await scroll.evaluate(el => el.scrollTop = 0);
    const box = await scroll.boundingBox(); if (!box) throw new Error("scroll missing");
    await touch(page, "[data-pane=list] .rc-scroll", box.y + 60, box.y + 240);
    await expect.poll(() => refreshes).toBe(1);
    await scroll.evaluate(el => el.scrollTop = 0);
    await touch(page, "[data-pane=list] .rc-scroll", box.y + 240, box.y + 80);
    await page.waitForTimeout(200);
    expect(refreshes).toBe(1);
  });

  test("settings use server values and native select keys", async ({ page }) => {
    await setup(page);
    await page.locator("[data-reeder-list-settings]").click();
    const sort = page.locator("select[aria-label='Sort unread items']");
    await expect(sort).toHaveValue(await page.locator("body").getAttribute("data-reeder-entry-direction") || "desc");
    const mark = page.locator("input[aria-label='Mark article as read on open']");
    await expect(mark).toBeChecked();
    const theme = page.locator("select[aria-label=Theme]");
    await theme.focus(); await page.keyboard.press("ArrowDown");
    await expect(page.locator(".rc-settings-sheet")).toBeVisible();
    await expect(page.locator(".rc-settings-sheet")).toContainText("Display");
  });

  test("long press focuses menu and restores row", async ({ page }) => {
    await setup(page);
    const row = page.locator(".rc-row").first();
    const box = await row.boundingBox(); if (!box) throw new Error("row missing");
    await row.dispatchEvent("pointerdown",{clientX:box.x+30,clientY:box.y+20,pointerId:7,pointerType:"touch",button:0,isPrimary:true});
    await page.waitForTimeout(500);
    await row.dispatchEvent("pointerup",{clientX:box.x+30,clientY:box.y+20,pointerId:7,pointerType:"touch",button:0,isPrimary:true});
    await expect(page.locator(".rc-sheet button").first()).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(row.locator(".rc-row-inner")).toBeFocused();
  });

  test("offline navigation uses reeder fallback", async ({ page, context }) => {
    await setup(page);
    await page.evaluate(async () => navigator.serviceWorker.ready);
    await context.setOffline(true);
    await page.reload();
    await expect(page.locator("body")).toContainText("Refresh");
  });

  test("reduced motion and data-view hit targets", async ({ page }) => {
    await page.emulateMedia({reducedMotion:"reduce"});
    await setup(page);
    await page.evaluate(() => localStorage.setItem("picoflux:reeder:settings", JSON.stringify({layout:"regular"})));
    await page.reload();
    await expect(page.locator(".rc-list")).toBeVisible();
    const reduced = await page.locator(".rc-loading").count(); expect(reduced).toBe(0);
    const hit = await page.locator(".rc-list").evaluate(el => {
      const r=el.getBoundingClientRect();return document.elementFromPoint(r.left+20,r.top+100)?.closest("[data-pane]")?.getAttribute("data-pane");
    });
    expect(hit).toBe("list");
  });
});
