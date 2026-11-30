import { expect, test } from "@playwright/test";

test.describe("mock Systems workspace", () => {
  test("renders mock result rows and opens the selected result inspector", async ({ page }) => {
    await page.goto("/");
    await page.getByRole("button", { name: "ระบบ", exact: true }).click();

    await expect(page.getByRole("heading", { name: "พื้นที่ทำงานชุดตรวจสุขภาพ", exact: true })).toBeVisible();

    const rows = page.locator('[data-testid^="systems-row-"]');
    await expect(rows).toHaveCount(2);
    await expect(rows.filter({ hasText: "demo-memory-01" })).toBeVisible();
    await expect(rows.filter({ hasText: "demo-memory-02" })).toBeVisible();

    const warningRow = rows.filter({ hasText: "demo-memory-02" });
    await warningRow.getByRole("button", { name: "ตรวจสอบ demo-memory-02", exact: true }).first().click();

    const inspector = page.locator("#systems-result-inspector");
    await expect(inspector.getByText("การใช้งานหน่วยความจำอยู่ที่ 82% ในข้อมูลจำลอง", { exact: true }).first()).toBeVisible();
    await expect(inspector.getByText("ใช้ 82% · เกณฑ์มากกว่า 80%", { exact: true })).toBeVisible();
  });

  test("keeps checker-specific findings attached to the correct Target", async ({ page }) => {
    await page.goto("/");
    await page.getByRole("button", { name: "ระบบ", exact: true }).click();

    await page.getByRole("tab", { name: /Active Directory/ }).click();
    const adTable = page.locator(".systems-table");
    await expect(adTable.getByRole("columnheader", { name: "LDAP / SMB", exact: true })).toBeVisible();
    await expect(adTable.getByRole("columnheader", { name: "Replication", exact: true })).toBeVisible();
    await expect(adTable.getByRole("columnheader", { name: /site/i })).toHaveCount(0);
    const adRow = page.locator('[data-testid^="systems-row-"]').filter({ hasText: "demo-ad-01" });
    await expect(adRow).toContainText("192.0.2.11");
    await expect(adRow).toContainText("LDAP OK · SMB OK");
    await expect(adRow).toContainText("SYSVOL OK · NETLOGON OK");
    expect(await adRow.locator("td").count()).toBe(await adTable.locator("thead th").count());
    await adRow.getByRole("button", { name: "ตรวจสอบ demo-ad-01", exact: true }).first().click();
    const adInspector = page.locator("#systems-result-inspector");
    await expect(adInspector).not.toContainText("Demo Site");
    await adInspector.getByRole("button", { name: "ล้างผลลัพธ์ที่เลือก", exact: true }).click();

    const suites = [
      { tab: /Active Directory/, target: "demo-ad-01", detail: "Partner หนึ่งตัวทำ Replication ล่าสุดเมื่อ 42 นาทีที่แล้ว" },
      { tab: /Oracle/, target: "demo-db-01" },
      { tab: /ฮาร์ดแวร์/, target: "demo-rack-01", detail: "พัดลมมีปัญหา ควรตรวจสอบทันที" },
      { tab: /Service Checks/, target: "demo-file-arrival" },
    ];

    for (const suite of suites) {
      await page.getByRole("tab", { name: suite.tab }).click();
      const rows = page.locator('[data-testid^="systems-row-"]');
      const targetRow = rows.filter({ hasText: suite.target });
      await expect(targetRow).toHaveCount(1);
      if (suite.detail) {
        await targetRow.getByRole("button", { name: `ตรวจสอบ ${suite.target}`, exact: true }).first().click();
        const inspector = page.locator("#systems-result-inspector");
        await expect(inspector.getByText(suite.detail, { exact: true }).first()).toBeVisible();
        await inspector.getByRole("button", { name: "ล้างผลลัพธ์ที่เลือก", exact: true }).click();
      }
    }
  });

  test("connects an Issue to its Target and supports a target-only re-check", async ({ page }) => {
    await page.goto("/");
    await page.getByRole("button", { name: "ประเด็นที่ต้องตรวจสอบ", exact: true }).click();

    const issue = page.getByRole("listitem").filter({ hasText: "demo-rack-01" });
    await issue.getByRole("button", { name: "ดูในระบบ", exact: true }).click();

    await expect(page.locator("#systems-result-inspector")).toContainText("demo-rack-01");
    await expect(page.locator('tr[aria-selected="true"]')).toContainText("demo-rack-01");

    await page.locator("#systems-result-inspector").getByRole("button", { name: "ตรวจเป้าหมาย", exact: true }).click();
    await expect(page.getByRole("alert").filter({ hasText: "ตรวจสุขภาพเรียบร้อยแล้ว" })).toBeVisible();
  });

  test("keeps the confirmation dialog keyboard accessible", async ({ page }) => {
    await page.goto("/");
    await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
    await page.getByRole("button", { name: "โปรไฟล์ Credential", exact: true }).click();
    await page.getByRole("button", { name: "ลบ", exact: true }).first().click();

    const dialog = page.getByRole("alertdialog");
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole("button", { name: "ยกเลิก", exact: true })).toBeFocused();
    await page.keyboard.press("Tab");
    await expect(dialog.getByRole("button", { name: "ลบข้อมูล", exact: true })).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(dialog).toHaveCount(0);
  });

  test("lets an operator observe and confirm a first-use SSH host key", async ({ page }) => {
    await page.goto("/");
    await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();

    const trust = page.getByTestId("ssh-trust-mock-memory-01");
    await expect(trust.getByText("ยังไม่ได้ผูก SSH key", { exact: true })).toBeVisible();
    await trust.getByRole("button", { name: "อ่าน SSH host key สำหรับ demo-memory-01", exact: true }).click();
    await expect(trust.getByText("SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", { exact: true })).toBeVisible();
    await expect(trust.getByText("เทียบ fingerprint กับรายการที่องค์กรอนุมัติก่อนยืนยัน", { exact: true })).toBeVisible();

    await trust.getByRole("button", { name: "ยืนยัน SSH fingerprint สำหรับ demo-memory-01", exact: true }).click();
    await expect(trust.getByText("ผูก SSH key แล้ว", { exact: true })).toBeVisible();
    await expect(trust.getByText("ผูกลายนิ้วมือ SSH สำหรับ Target นี้แล้ว", { exact: true })).toBeVisible();
  });

  test("does not create page-level horizontal overflow at the minimum desktop viewport", async ({ page }) => {
    await page.setViewportSize({ width: 1120, height: 720 });
    await page.goto("/");
    await page.getByRole("button", { name: "ระบบ", exact: true }).click();
    await expect(page.locator('[data-testid^="systems-row-"]').first()).toBeVisible();

    const metrics = await page.evaluate(() => ({
      viewportWidth: document.documentElement.clientWidth,
      pageWidth: document.documentElement.scrollWidth,
    }));
    expect(metrics.pageWidth).toBeLessThanOrEqual(metrics.viewportWidth + 1);
  });
});

test.describe("mock Configuration workspace", () => {
  test("creates a Target through the UI and shows the saved row", async ({ page }) => {
    const name = "e2e-target-create-01";
    const endpoint = "e2e-host-01:22";

    await page.goto("/");
    await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
    await page.getByRole("button", { name: "เพิ่ม Target", exact: true }).click();
    await expect(page.getByRole("heading", { name: "สร้าง Target ใหม่", exact: true })).toBeVisible();

    if (!(await page.getByLabel("ชื่อ Target", { exact: true }).isVisible())) await page.locator(".advanced-disclosure > summary").click();
    await page.getByLabel("ชื่อ Target", { exact: true }).fill(name);
    await page.getByRole("combobox", { name: "ชุดตรวจสุขภาพ" }).selectOption("server.memory");
    await page.getByRole("textbox", { name: "ปลายทาง" }).fill(endpoint);
    await page.getByRole("button", { name: "บันทึก Target", exact: true }).click();

    await expect(page.getByRole("status").filter({ hasText: "บันทึก Target ในเครื่องแล้ว" })).toBeVisible();
    const savedRow = page.locator("#stored-targets-panel tbody tr").filter({ hasText: name });
    await expect(savedRow).toHaveCount(1);
    await expect(savedRow).toContainText(endpoint);
    await expect(savedRow).toContainText("เปิดใช้งาน");
  });

  test("can opt a Fabric OS SSH Target into the legacy unknown-key behavior with a visible warning", async ({ page }) => {
    const name = "e2e-fabric-legacy-01";

    await page.goto("/");
    await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
    await page.getByRole("button", { name: "เพิ่ม Target", exact: true }).click();
    if (!(await page.getByLabel("ชื่อ Target", { exact: true }).isVisible())) await page.locator(".advanced-disclosure > summary").click();
    await page.getByLabel("ชื่อ Target", { exact: true }).fill(name);
    await page.getByRole("combobox", { name: "ชุดตรวจสุขภาพ" }).selectOption("hardware.management");
    await page.getByRole("textbox", { name: "ปลายทาง" }).fill("192.0.2.10:22");
    await page.getByRole("textbox", { name: "แพลตฟอร์ม" }).fill("fabric-os");
    await page.getByRole("textbox", { name: "โปรโตคอล" }).fill("ssh");

    if (!(await page.locator("#transport-security-panel summary").isVisible())) await page.locator(".advanced-disclosure > summary").click();
    await page.locator("#transport-security-panel summary").click();
    const legacyMode = page.getByRole("switch", { name: "ทำงานแบบโปรเจ็กต์เดิมสำหรับ SSH" });
    await expect(legacyMode).toBeVisible();
    await expect(legacyMode).toHaveAttribute("aria-checked", "false");
    await legacyMode.click();
    await expect(legacyMode).toHaveAttribute("aria-checked", "true");
    await expect(page.getByTestId("legacy-ssh-warning")).toBeVisible();
    await page.getByRole("textbox", { name: "คำเตือนข้อยกเว้นการเชื่อมต่อ" }).fill("Approved legacy SSH behavior for this test target");
    await page.getByRole("button", { name: "บันทึก Target", exact: true }).click();

    const savedRow = page.locator("#stored-targets-panel tbody tr").filter({ hasText: name });
    await expect(savedRow).toHaveCount(1);
    await expect(savedRow).toContainText("โหมดเดิม: รับ SSH key ที่ยังไม่มี pin");
  });
});
