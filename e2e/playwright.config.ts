import { defineConfig } from "@playwright/test";

const projects = [
  { name: "ipad-land-light", viewport: { width: 1180, height: 820 }, colorScheme: "light", touch: false },
  { name: "ipad-land-dark", viewport: { width: 1180, height: 820 }, colorScheme: "dark", touch: false },
  { name: "ipad-port-light", viewport: { width: 820, height: 1180 }, colorScheme: "light", touch: true },
  { name: "ipad-port-dark", viewport: { width: 820, height: 1180 }, colorScheme: "dark", touch: true },
  { name: "iphone-light", viewport: { width: 393, height: 852 }, colorScheme: "light", touch: true, mobile: true },
  { name: "iphone-dark", viewport: { width: 393, height: 852 }, colorScheme: "dark", touch: true, mobile: true },
  { name: "pixel-light", viewport: { width: 412, height: 915 }, colorScheme: "light", touch: true, mobile: true },
  { name: "pixel-dark", viewport: { width: 412, height: 915 }, colorScheme: "dark", touch: true, mobile: true },
];

export default defineConfig({
  testDir: "./tests",
  timeout: 45_000,
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: [["list"]],
  outputDir: process.env.PLAYWRIGHT_OUTPUT_DIR || "test-results",
  use: {
    baseURL: "http://127.0.0.1:8095",
    headless: true,
    browserName: "chromium",
    launchOptions: { executablePath: "/ms-playwright/chromium_headless_shell-1248/chrome-headless-shell-linux64/chrome-headless-shell" },
  },
  projects: projects.map(p => ({
    name: p.name,
    use: { viewport: p.viewport, colorScheme: p.colorScheme as "light" | "dark", hasTouch: p.touch, isMobile: p.mobile || false },
  })),
});
