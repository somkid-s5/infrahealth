import { chromium } from "playwright";
import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import { resolve, sep, extname } from "node:path";

const root = resolve(process.argv[2] ?? "frontend/dist");
const media = resolve(process.argv[3] ?? "../InfraHealth-Showcase/media");
if ((await readFile(resolve(root, "ui-mode.txt"), "utf8")).trim() !== "mock") {
  throw new Error("Capture requires a mock frontend build");
}
const types = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".woff2": "font/woff2", ".png": "image/png", ".ico": "image/x-icon" };
const server = createServer(async (request, response) => {
  const path = resolve(root, "." + new URL(request.url, "http://localhost").pathname.replace(/\/$/, "/index.html"));
  if (!path.startsWith(root + sep)) return response.writeHead(403).end();
  try {
    const file = await readFile(path);
    response.setHeader("Content-Type", types[extname(path)] ?? "application/octet-stream");
    response.end(file);
  } catch {
    response.writeHead(404).end();
  }
});
await new Promise((ready) => server.listen(0, "127.0.0.1", ready));
const browser = await chromium.launch();
try {
  const page = await browser.newPage({ viewport: { width: 1440, height: 960 } });
  const origin = `http://127.0.0.1:${server.address().port}`;
  await page.route("**/*", (route) => new URL(route.request().url()).origin === origin ? route.continue() : route.abort());
  await page.goto(origin);
  await page.getByText(/demo-memory-01|demo-rack-01|demo-db-01/).first().waitFor({ timeout: 4500 }).catch(() => {});
  await page.evaluate(() => document.fonts.ready);
  console.log(await page.getByRole("button").allTextContents());
  await page.screenshot({ path: resolve(media, "dashboard.png"), animations: "disabled" });
  await page.getByRole("button", { name: "ระบบ", exact: true }).click();
  await page.locator('[data-testid^="systems-row-"]').first().waitFor();
  await page.screenshot({ path: resolve(media, "systems.png"), animations: "disabled" });
  await page.getByRole("button", { name: /ประวัติ/ }).first().click();
  await page.locator("main").getByText(/2026/).first().waitFor({ timeout: 5000 }).catch(() => {});
  await page.screenshot({ path: resolve(media, "history.png"), animations: "disabled" });
} finally {
  await browser.close();
  server.close();
}
