import { expect, test, type Page } from "@playwright/test";
import { captureReference, installReferenceFixture } from "./reference-fixture";

const viewports = [
  { name: "wide", width: 1920, height: 1080 },
  { name: "desktop", width: 1440, height: 900 },
  { name: "low-height", width: 1430, height: 720 },
  { name: "compact", width: 1120, height: 720 },
  { name: "minimum", width: 900, height: 600 },
];

async function expectNoHorizontalOverflow(page: Page, width: number) {
  const dimensions = await page.evaluate(() => {
    const shell = document.querySelector<HTMLElement>(".app-shell");
    const content = document.querySelector<HTMLElement>(".content");
    if (!shell || !content) throw new Error("Application shell is missing");
    return {
      documentWidth: document.documentElement.scrollWidth,
      shellWidth: shell.scrollWidth,
      shellClientWidth: shell.clientWidth,
      contentWidth: content.scrollWidth,
      contentClientWidth: content.clientWidth,
    };
  });

  expect(dimensions.documentWidth).toBeLessThanOrEqual(width + 1);
  expect(dimensions.shellWidth).toBeLessThanOrEqual(dimensions.shellClientWidth + 1);
  expect(dimensions.contentWidth).toBeLessThanOrEqual(dimensions.contentClientWidth + 1);
}

for (const viewport of viewports) {
  test(`keeps page layouts usable at ${viewport.width} × ${viewport.height}`, async ({ page }) => {
    await installReferenceFixture(page);
    await page.setViewportSize({ width: viewport.width, height: viewport.height });
    await page.goto("/");
    await expect(page.locator(".app-shell")).toBeVisible();

    const sidebarWidth = await page.locator(".sidebar").evaluate((element) => element.getBoundingClientRect().width);
    expect(sidebarWidth / viewport.width).toBeCloseTo(212 / 1440, 2);
    await expect(page.locator(".nav-label").filter({ hasText: "ประวัติ" })).toBeVisible();

    await page.getByRole("button", { name: "ทำงาน หน่วยความจำเซิร์ฟเวอร์", exact: true }).click();
    await expect(page.getByRole("alert").filter({ hasText: "ตรวจสุขภาพเรียบร้อยแล้ว" }).last()).toBeVisible();

    await page.getByRole("button", { name: "ประวัติ", exact: true }).click();
    await expect(page.getByRole("heading", { name: "การตรวจตอนเช้าที่เสร็จสิ้น", exact: true })).toBeVisible();
    const historyToolbar = page.locator(".history-toolbar");
    await expect(historyToolbar).toBeVisible();
    const toolbarLayout = await historyToolbar.evaluate((element) => ({
      display: getComputedStyle(element).display,
      contentWidth: document.querySelector<HTMLElement>(".content")?.getBoundingClientRect().width ?? 0,
    }));
    expect(toolbarLayout.display).toBe("grid");
    const toolbarBounds = await historyToolbar.evaluate((element) => {
      const rect = element.getBoundingClientRect();
      return { left: rect.left, right: rect.right };
    });
    const panelBounds = await page.locator(".history-panel").evaluate((element) => {
      const rect = element.getBoundingClientRect();
      return { left: rect.left, right: rect.right };
    });
    expect(toolbarBounds.left).toBeGreaterThanOrEqual(panelBounds.left);
    expect(toolbarBounds.right).toBeLessThanOrEqual(panelBounds.right + 1);
    await page.getByRole("combobox", { name: "เลือกวันที่เพื่อดูผลย้อนหลัง" }).selectOption("2026-09-18");
    await expect(page.getByText("reference-run-001", { exact: true })).toBeVisible();
    await expectNoHorizontalOverflow(page, viewport.width);
    if (viewport.width <= 1120 || viewport.width === 1430) await captureReference(page, `responsive-history-${viewport.name}`);

    await page.getByRole("button", { name: "ระบบ", exact: true }).click();
    await page.getByRole("tab", { name: /Oracle/ }).click();
    await expect(page.locator('[data-testid^="systems-row-"]').filter({ hasText: "oracle-prd-01" })).toBeVisible();
    await expect(page.locator(".systems-oracle-table")).toBeVisible();
    await expect(page.locator(".systems-oracle-cards")).toHaveCount(0);
    const oracleHeaders = page.locator(".systems-oracle-table thead th");
    await expect(oracleHeaders.nth(5)).toHaveText("TS สูงสุด");
    await expect(oracleHeaders.nth(8)).toHaveText("Disk สูงสุด");
    const oracleOverflow = await page.locator(".systems-table-shell").evaluate((element) => ({
      scrollWidth: element.scrollWidth,
      clientWidth: element.clientWidth,
    }));
    expect(oracleOverflow.scrollWidth).toBeLessThanOrEqual(oracleOverflow.clientWidth + 1);
    const oracleSummaryRow = page.locator('[data-testid^="systems-row-"]').filter({ hasText: "oracle-prd-01" });
    await expect(oracleSummaryRow.locator("td")).toHaveCount(10);
    await expect(oracleSummaryRow.locator("td").nth(5)).toHaveText("89.2%");
    await expect(oracleSummaryRow.locator("td").nth(5).locator(".systems-oracle-max-warning")).toBeVisible();
    await expect(oracleSummaryRow.locator("td").nth(8)).toHaveText("81.0%");
    await expect(oracleSummaryRow.locator("td").nth(8).locator(".systems-oracle-max-warning")).toBeVisible();
    await expectNoHorizontalOverflow(page, viewport.width);
    if (viewport.width <= 1120 || viewport.width === 1430) await captureReference(page, `responsive-systems-${viewport.name}`);

    const oracleRow = page.locator('[data-testid^="systems-row-"]').filter({ hasText: "oracle-prd-01" });
    await expect(oracleRow.getByRole("button", { name: "ดูรายละเอียด" })).toHaveCount(0);
    await oracleRow.getByRole("button", { name: "ตรวจสอบ oracle-prd-01" }).click();
    await page.getByRole("button", { name: "ดูข้อมูลทั้งหมด" }).click();
    const details = page.getByTestId("structured-result-details");
    await expect(details.getByRole("row").filter({ has: page.getByRole("cell", { name: "USERS", exact: true }) })).toContainText("89.2");
    await expect(details.getByRole("row").filter({ has: page.getByRole("cell", { name: "SYSTEM", exact: true }) })).toContainText("42.5");
    await expect.poll(async () => {
      const drawer = await page.locator(".systems-inspector-drawer").boundingBox();
      return drawer!.x + drawer!.width;
    }).toBeLessThanOrEqual(viewport.width + 1);
    if (viewport.width === 900) await captureReference(page, "responsive-detail-uniform-20261007");
    await page.getByRole("button", { name: "ล้างผลลัพธ์ที่เลือก" }).click();

    await page.getByRole("tab", { name: /ฮาร์ดแวร์/ }).click();
    const hardwareRow = page.locator('[data-testid^="systems-row-"]').filter({ hasText: "hardware-rack-01" });
    await expect(hardwareRow).toBeVisible();
    await expect(hardwareRow.getByRole("button", { name: "ตรวจสอบ hardware-rack-01" })).toBeVisible();
    await expect(page.locator(".systems-table thead th").nth(1)).toContainText("Asset ID");
    await expect(page.locator(".systems-table thead th").nth(2)).toContainText("ชื่อเครื่อง");
    await expect(page.locator(".systems-table thead th").nth(3)).toContainText("IP");
    await expect(page.locator(".systems-table thead th").nth(4)).toContainText("ยี่ห้อ");
    await expect(page.locator(".systems-table thead th").nth(5)).toContainText("รุ่น");
    await expect(hardwareRow.locator("td").nth(1)).toHaveText("SRV-RACK-01");
    await expect(hardwareRow.locator("td").nth(3)).toContainText("hardware-rack-01");
    await expect(hardwareRow.locator("td").nth(4)).toHaveText("HPE");
    await expect(hardwareRow.locator("td").nth(5)).toHaveText("ProLiant DL380");
    await expect(hardwareRow.locator(".systems-sticky-identity")).not.toContainText("ข้อมูลบางส่วน");
    const hardwareOverflow = await page.locator(".systems-hardware-table-shell").evaluate((element) => ({ scrollWidth: element.scrollWidth, clientWidth: element.clientWidth }));
    expect(hardwareOverflow.scrollWidth).toBeLessThanOrEqual(hardwareOverflow.clientWidth + 1);
    await expectNoHorizontalOverflow(page, viewport.width);

    await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
    await expect(page.getByRole("button", { name: "เพิ่ม Target", exact: true })).toBeVisible();
    await expectNoHorizontalOverflow(page, viewport.width);

    await page.getByRole("button", { name: "ประเด็นที่ต้องตรวจสอบ", exact: true }).click();
    await expect(page.getByText("hardware-rack-01", { exact: true })).toBeVisible();
    await expectNoHorizontalOverflow(page, viewport.width);

    await page.getByRole("button", { name: "ภาพรวม", exact: true }).click();
    await page.getByRole("button", { name: "ดูกิจกรรม", exact: true }).click();
    await expect(page.getByText("การตรวจตอนเช้าเสร็จสิ้น", { exact: true })).toBeVisible();
    await expectNoHorizontalOverflow(page, viewport.width);
  });
}

test("shows animated feedback while a live run is collecting data", async ({ page }) => {
  await installReferenceFixture(page, { runDelayMs: 4000 });
  await page.goto("/");
  await page.getByRole("button", { name: "ระบบ", exact: true }).click();
  await page.getByRole("button", { name: "ตรวจทั้งหมดทุกระบบ", exact: true }).click();
  await expect(page.getByTestId("systems-progress").locator(".systems-spin")).toBeVisible();
  await expect(page.getByTestId("titlebar-state").locator(".activity-spinner")).toBeVisible();
  await expect(page.getByTestId("systems-progress")).toContainText("Target");
});






