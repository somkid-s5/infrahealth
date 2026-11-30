import { expect, test } from "@playwright/test";
import { captureReference, installReferenceFixture } from "./reference-fixture";

test.describe("mock-faithful production-like reference views", () => {
  test.beforeEach(async ({ page }, testInfo) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await installReferenceFixture(page, { memoryUnavailable: testInfo.title.startsWith("shows unavailable memory") });
    await page.goto("/");
    await expect(page.getByRole("heading", { name: "สวัสดีตอนเช้า", exact: true })).toBeVisible();
  });

  test("captures the principal reference pages with deterministic service state", async ({ page }) => {
    await expect(page.getByText("ตั้งค่าในเครื่อง", { exact: true })).toBeVisible();
    await captureReference(page, "dashboard-reference-1440x900");

    await page.getByRole("button", { name: "ทำงาน หน่วยความจำเซิร์ฟเวอร์", exact: true }).click();
    await expect(page.getByRole("alert").filter({ hasText: "ตรวจสุขภาพเรียบร้อยแล้ว" }).last()).toBeVisible();

    const navigateTo = async (label: string, heading: string, screenshotName: string) => {
      const labels: Record<string, string> = { Systems: "ระบบ", Configuration: "ตั้งค่า", History: "ประวัติ", Issues: "ประเด็นที่ต้องตรวจสอบ", Activity: "กิจกรรม", Inventory: "รายการตรวจสอบ" };
      if (label === "Activity") {
        await page.getByRole("button", { name: "ภาพรวม", exact: true }).click();
        await page.getByRole("button", { name: "ดูกิจกรรม", exact: true }).click();
      } else {
        await page.getByRole("button", { name: new RegExp(`^${labels[label] ?? label}(?:\\s|$)`) }).click();
      }
      await expect(page.locator("h1")).toHaveText(labels[heading] ?? heading);
      await captureReference(page, screenshotName);
    };

    await navigateTo("Systems", "Systems", "systems-reference-1440x900");
    await expect(page.getByRole("tab", { name: /หน่วยความจำ/ })).toBeVisible();
    await expect(page.locator('[data-testid^="systems-row-"]').filter({ hasText: "memory-prod-01" })).toBeVisible();
    await page.getByRole("tab", { name: /Oracle/ }).click();
    const oracleRow = page.locator('[data-testid^="systems-row-"]').filter({ hasText: "oracle-prd-01" });
    await expect(oracleRow).toBeVisible();
    await expect(oracleRow.getByRole("cell").nth(3)).toHaveText("OK");
    await expect(oracleRow.getByRole("cell")).toHaveCount(10);
    await expect(oracleRow.getByRole("cell").nth(4)).toHaveText("OPEN / READ WRITE");
    await expect(oracleRow.getByRole("cell").nth(5)).toHaveText("89.2%");
    await expect(oracleRow.getByRole("cell").nth(6)).toHaveText("44.0%");
    await expect(oracleRow.getByRole("cell").nth(7)).toHaveText("1 บัญชี");
    await expect(oracleRow.getByRole("cell").nth(8)).toHaveText("81.0%");
    await expect(oracleRow.getByRole("cell").nth(9)).toContainText("USERS is at 89.2%");
    await captureReference(page, "oracle-systems-reference-1440x900");

    await navigateTo("Configuration", "Configuration", "configuration-reference-1440x900");
    await expect(page.getByRole("button", { name: "เพิ่ม Target", exact: true })).toBeVisible();

    await navigateTo("History", "History", "history-reference-1440x900");
    await expect(page.getByRole("heading", { name: "การตรวจตอนเช้าที่เสร็จสิ้น", exact: true })).toBeVisible();
    await page.getByRole("combobox", { name: "เลือกวันที่เพื่อดูผลย้อนหลัง" }).selectOption("2026-09-18");
    await expect(page.getByText("reference-run-001", { exact: true })).toBeVisible();

    await navigateTo("Issues", "Issues", "issues-reference-1440x900");
    await expect(page.getByText("hardware-rack-01", { exact: true })).toBeVisible();

    await navigateTo("Activity", "Activity", "activity-reference-1440x900");
    await expect(page.getByText("การตรวจตอนเช้าเสร็จสิ้น", { exact: true })).toBeVisible();

    await navigateTo("Systems", "Systems", "inventory-reference-1440x900");
    await page.getByRole("tab", { name: /Oracle/ }).click();
    await expect(page.locator('[data-testid^="systems-row-"]').filter({ hasText: "oracle-prd-01" })).toBeVisible();
  });

  test("shows unavailable memory as dashes for historical failed collection with zero measurements", async ({ page }) => {
    await page.getByRole("button", { name: "ทำงาน หน่วยความจำเซิร์ฟเวอร์", exact: true }).click();
    await expect(page.getByRole("alert").filter({ hasText: "ตรวจสุขภาพเรียบร้อยแล้ว" }).last()).toBeVisible();
    await page.getByRole("button", { name: /^ระบบ(?:\s|$)/ }).click();
    const row = page.locator('[data-testid^="systems-row-"]').filter({ hasText: "memory-prod-01" });
    await expect(row).toBeVisible();
    for (let index = 3; index <= 6; index++) await expect(row.getByRole("cell").nth(index)).toHaveText("—");
    await expect(row).not.toContainText("0.00 GB");
    await expect(row).not.toContainText(/\b0%/);
    await row.getByRole("button").click();
    await expect(page.getByText("Memory evidence could not be collected", { exact: true }).first()).toBeVisible();
    await page.getByRole("button", { name: "ดูข้อมูลทั้งหมด", exact: true }).click();
    const fields = page.locator("#systems-result-inspector .systems-inspector-list dd");
    for (let index = 0; index < 7; index++) await expect(fields.nth(index)).toHaveText("—");
    await expect(page.getByText("0.00 GB", { exact: true })).toHaveCount(0);
    await expect(page.getByText("0%", { exact: true })).toHaveCount(0);
    await page.getByRole("button", { name: "ล้างผลลัพธ์ที่เลือก", exact: true }).click();
    await page.getByRole("button", { name: /^ประวัติ(?:\s|$)/ }).click();
    await page.getByRole("combobox", { name: "เลือกวันที่เพื่อดูผลย้อนหลัง" }).selectOption("2026-09-18");
    await page.getByRole("button", { name: "ดูรายละเอียด", exact: true }).click();
    const memoryHistory = page.locator(".history-detail-drawer article").filter({ hasText: "memory-prod-01" });
    await expect(memoryHistory).toContainText("Memory evidence could not be collected");
    await expect(memoryHistory).not.toContainText(/\b0\s*(?:GB|bytes|%)/);
  });

  test("keeps shell and Systems reachable at the minimum desktop window", async ({ page }) => {
    await page.setViewportSize({ width: 1120, height: 720 });
    await page.goto("/");
    await expect(page.locator("h1")).toHaveText("สวัสดีตอนเช้า");
    await captureReference(page, "dashboard-reference-minimum-window");
    await page.getByRole("button", { name: /^ระบบ(?:\s|$)/ }).click();
    await expect(page.locator("h1")).toHaveText("ระบบ");
    await expect(page.getByRole("tab", { name: /หน่วยความจำ/ })).toBeVisible();
    await expect(page.locator('[data-testid^="systems-row-"]')).toHaveCount(0);
    await captureReference(page, "systems-reference-minimum-window");
  });

  test("hides stored results at startup and reveals history only for a selected date", async ({ page }) => {
    await expect(page.getByText("reference-run-001", { exact: true })).toHaveCount(0);

    await page.getByRole("button", { name: /^ระบบ(?:\s|$)/ }).click();
    await expect(page.locator('[data-testid^="systems-row-"]')).toHaveCount(0);

    await page.getByRole("button", { name: /^ประเด็นที่ต้องตรวจสอบ(?:\s|$)/ }).click();
    await expect(page.getByRole("heading", { name: "ยังไม่มีผลตรวจในรอบนี้", exact: true })).toBeVisible();
    await expect(page.getByText("hardware-rack-01", { exact: true })).toHaveCount(0);

    await page.getByRole("button", { name: "ภาพรวม", exact: true }).click();
    await page.getByRole("button", { name: "ดูกิจกรรม", exact: true }).click();
    await expect(page.getByText("ยังไม่มีกิจกรรมในเครื่อง", { exact: true })).toBeVisible();
    await expect(page.getByText("การตรวจตอนเช้าเสร็จสิ้น", { exact: true })).toHaveCount(0);

    await page.getByRole("button", { name: "ภาพรวม", exact: true }).click();
    await page.getByRole("button", { name: /^ประวัติ(?:\s|$)/ }).click();
    await expect(page.getByText("เลือกวันที่เพื่อดูผลย้อนหลัง", { exact: true }).last()).toBeVisible();
    await expect(page.getByText("reference-run-001", { exact: true })).toHaveCount(0);
    const datePicker = page.getByRole("combobox", { name: "เลือกวันที่เพื่อดูผลย้อนหลัง" });
    await datePicker.selectOption("2026-09-18");
    await expect(page.getByText("reference-run-001", { exact: true })).toBeVisible();

    await datePicker.selectOption("");
    await expect(page.getByText("reference-run-001", { exact: true })).toHaveCount(0);

    await page.getByRole("button", { name: "ภาพรวม", exact: true }).click();
    await page.getByRole("button", { name: "ทำงาน หน่วยความจำเซิร์ฟเวอร์", exact: true }).click();
    await expect(page.getByRole("alert").filter({ hasText: "ตรวจสุขภาพเรียบร้อยแล้ว" }).last()).toBeVisible();
    await expect(page.getByText("memory-prod-01", { exact: true })).toBeVisible();
  });

  test("shows a single contextual progress bar while a run is active", async ({ page }) => {
    await installReferenceFixture(page, { runDelayMs: 800 });
    await page.goto("/");
    await page.getByRole("button", { name: /^ระบบ(?:\s|$)/ }).click();
    await page.getByRole("button", { name: "ตรวจทั้งหมดทุกระบบ", exact: true }).click();

    await expect(page.getByTestId("systems-progress")).toBeVisible();
    await expect(page.locator(".global-progress-bar")).toHaveCount(0);
    await expect(page.locator(".systems-progress [role='progressbar']")).toHaveCount(1);
    await expect(page.getByRole("alert").filter({ hasText: "ตรวจสุขภาพเรียบร้อยแล้ว" }).last()).toBeVisible();

    await page.getByRole("button", { name: "ภาพรวม", exact: true }).click();
    await page.getByRole("button", { name: "ทำงาน หน่วยความจำเซิร์ฟเวอร์", exact: true }).click();
    await expect(page.locator(".run-telemetry")).toBeVisible();
    await expect(page.locator(".global-progress-bar")).toHaveCount(0);
    await expect(page.locator(".run-telemetry [role='progressbar']")).toHaveCount(1);
  });
});
