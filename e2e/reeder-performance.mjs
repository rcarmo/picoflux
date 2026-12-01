import { chromium } from "@playwright/test";
import { mkdir, writeFile } from "node:fs/promises";
import { existsSync, readdirSync } from "node:fs";
import { join } from "node:path";

const outputPath = process.env.REEDER_PERF_RESULT || "/tmp/reeder-performance.json";
const cpuRate = 4;
const samples = Number(process.env.REEDER_PERF_SAMPLES || 7);
const launchOptions = {headless:true};
if (process.env.REEDER_CHROMIUM_EXECUTABLE) {
  launchOptions.executablePath = process.env.REEDER_CHROMIUM_EXECUTABLE;
} else {
  const expected = chromium.executablePath();
  if (existsSync(expected)) launchOptions.executablePath = expected;
  else if (process.env.PLAYWRIGHT_BROWSERS_PATH) {
    const candidates = readdirSync(process.env.PLAYWRIGHT_BROWSERS_PATH, {withFileTypes:true})
      .filter(entry => entry.isDirectory() && entry.name.startsWith("chromium_headless_shell-"))
      .sort((a,b) => b.name.localeCompare(a.name, undefined, {numeric:true}))
      .map(entry => [
        join(process.env.PLAYWRIGHT_BROWSERS_PATH, entry.name, "chrome-headless-shell-linux64", "chrome-headless-shell"),
        join(process.env.PLAYWRIGHT_BROWSERS_PATH, entry.name, "chrome-linux", "headless_shell"),
      ]).flat();
    const executable = candidates.find(existsSync);
    if (executable) launchOptions.executablePath = executable;
  }
}
const browser = await chromium.launch(launchOptions);

async function login(page) {
  await page.goto("http://127.0.0.1:8095/");
  await page.locator("#form-username").fill("admin");
  await page.locator("#form-password").fill("test123");
  await Promise.all([
    page.waitForURL(url => url.pathname !== "/"),
    page.locator("form button[type=submit]").click(),
  ]);
}

async function prepare(page) {
  await login(page);
  await page.goto("http://127.0.0.1:8095/settings");
  await page.locator("#form-theme").selectOption("reeder");
  const form = page.locator("#form-theme").locator("xpath=ancestor::form");
  await Promise.all([page.waitForLoadState("networkidle"), form.locator("button[type=submit]").last().click()]);
  await page.goto("http://127.0.0.1:8095/subscribe");
  const fixture = `http://127.0.0.1:8096/fixtures/perf.xml?run=${Date.now()}`;
  await page.locator("#form-url").fill(fixture);
  const subscription = page.locator("#form-url").locator("xpath=ancestor::form");
  await Promise.all([page.waitForURL(/\/(unread|feeds|feed\/)/), subscription.locator("button[type=submit]").click()]);
  const feed = page.url().match(/\/feed\/(\d+)\//);
  if (!feed) throw new Error(`subscription did not reach a feed URL: ${page.url()}`);
  await page.goto(`http://127.0.0.1:8095/feed/${feed[1]}/entries/all`);
  await page.evaluate(() => localStorage.setItem("picoflux:reeder:settings", JSON.stringify({layout:"auto", markOnScroll:false})));
  await page.reload();
  const rows = await page.locator(".rc-row").count();
  if (rows < 100) throw new Error(`performance fixture rendered only ${rows} rows`);
  return rows;
}

async function measureTransition(page, targetView, trigger) {
  return page.evaluate(async ({targetView, trigger}) => {
    const root = document.querySelector(".rc");
    if (!root) throw new Error("Reeder root missing");
    let stopped = false;
    let longTaskTotal = 0;
    let longTasks = 0;
    let cls = 0;
    const frameGaps = [];
    const observers = [];
    const observe = (type, callback) => {
      try {
        const observer = new PerformanceObserver(callback);
        observer.observe({type, buffered:false});
        observers.push(observer);
      } catch { /* unsupported entry type */ }
    };
    const collectLongTasks = list => {
      for (const entry of list.getEntries()) { longTasks += 1; longTaskTotal += entry.duration; }
    };
    const collectLayoutShifts = list => {
      for (const entry of list.getEntries()) if (!entry.hadRecentInput) cls += entry.value;
    };
    observe("longtask", collectLongTasks);
    observe("layout-shift", collectLayoutShifts);
    const start = performance.now();
    let previous = start;
    let settledFrames = 0;
    let deadline;
    const finish = () => {
      stopped = true;
      clearTimeout(deadline);
      for (const observer of observers) {
        observer.takeRecords().forEach(entry => {
          if (entry.entryType === "longtask") collectLongTasks({getEntries:() => [entry]});
          if (entry.entryType === "layout-shift") collectLayoutShifts({getEntries:() => [entry]});
        });
        observer.disconnect();
      }
    };
    const frame = time => {
      if (stopped) return;
      frameGaps.push(time - previous);
      previous = time;
      if (root.dataset.view === targetView) settledFrames += 1;
      else settledFrames = 0;
      if (settledFrames >= 2 && !stopped) {
        finish();
        const droppedFrames = frameGaps.reduce((count, gap) => count + Math.max(0, Math.round(gap / 16.667) - 1), 0);
        resolve({
          twoRAF: performance.now() - start,
          longTasks,
          longTaskTotal,
          droppedFrames,
          worstGap: frameGaps.length ? Math.max(...frameGaps) : 0,
          cls,
        });
        return;
      }
      requestAnimationFrame(frame);
    };
    let resolve, reject;
    const result = new Promise((done, fail) => { resolve = done; reject = fail; });
    deadline = setTimeout(() => {
      if (stopped) return;
      finish();
      reject(new Error(`transition to ${targetView} did not settle within 15s`));
    }, 15000);
    requestAnimationFrame(frame);
    if (trigger === "open") {
      const row = document.querySelector(".rc-row:nth-of-type(76) .rc-row-inner, .rc-row:nth-of-type(41) .rc-row-inner") || document.querySelector(".rc-row-inner");
      if (!row) throw new Error("performance row missing");
      row.click();
    } else history.back();
    return result;
  }, {targetView, trigger});
}

async function profile(name, viewport, isMobile) {
  const context = await browser.newContext({viewport, isMobile, hasTouch:isMobile, colorScheme:"light", reducedMotion:"no-preference"});
  const page = await context.newPage();
  const cdp = await context.newCDPSession(page);
  await cdp.send("Emulation.setCPUThrottlingRate", {rate:cpuRate});
  const rows = await prepare(page);
  await measureTransition(page, "article", "open");
  await measureTransition(page, "list", "back");
  const pane = [];
  const back = [];
  for (let index = 0; index < samples; index += 1) {
    pane.push(await measureTransition(page, "article", "open"));
    back.push(await measureTransition(page, "list", "back"));
  }
  await context.close();
  return {name, viewport, cpuRate, rows, samples, pane, back};
}

try {
  const profiles = [];
  profiles.push(await profile("phone", {width:393,height:852}, true));
  profiles.push(await profile("tablet", {width:834,height:900}, false));
  const result = {schema:1, browser:"chromium-headless-shell", cpuRate, samples, profiles};
  await mkdir(outputPath.slice(0, Math.max(outputPath.lastIndexOf("/"), 0)), {recursive:true});
  await writeFile(outputPath, `${JSON.stringify(result, null, 2)}\n`);
  console.log(JSON.stringify(result));
} finally {
  await browser.close();
}
