import { expect, test } from "@playwright/test";
import { captureReference, installReferenceFixture } from "./reference-fixture";

test.describe("Dashboard mock composition", () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await installReferenceFixture(page);
    await page.goto("/");
    await expect(page.getByRole("heading", { name: "สวัสดีตอนเช้า", exact: true })).toBeVisible();
  });

  test("filters and sorts saved Targets without losing their row actions", async ({ page }) => {
    await page.evaluate(() => {
      type SavedTarget = { id: string; enabled: boolean };
      const api = (window as unknown as { infraHealth: {
        listTargets: () => Promise<SavedTarget[]>;
        saveTarget: (target: SavedTarget) => Promise<unknown>;
      } }).infraHealth;
      const listTargets = api.listTargets;
      const enabledByID = new Map<string, boolean>();
      api.listTargets = async () => (await listTargets()).map(target => ({
        ...target, enabled: enabledByID.get(target.id) ?? target.enabled,
      }));
      api.saveTarget = async target => {
        enabledByID.set(target.id, target.enabled);
        return { target, validationErrors: [] };
      };
    });

    await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
    const panel = page.getByRole("region", { name: "Target ที่บันทึกไว้" });
    const names = panel.locator("tbody tr td:first-child > strong");
    const search = panel.getByRole("searchbox", { name: "ค้นหา Target" });
    const checker = panel.getByRole("combobox", { name: "กรองตามชุดตรวจ", exact: true });
    const enabled = panel.getByRole("combobox", { name: "กรองตามสถานะการใช้งาน", exact: true });
    const sortName = panel.getByRole("button", { name: "Target", exact: true });

    await sortName.click();
    await expect(panel.getByRole("columnheader", { name: "Target", exact: true })).toHaveAttribute("aria-sort", "ascending");
    await expect(names).toHaveText(["ad-core-01", "hardware-rack-01", "memory-prod-01", "oracle-prd-01", "service-checks-01"]);
    await sortName.click();
    await expect(names.first()).toHaveText("service-checks-01");

    const service = panel.getByRole("row").filter({ hasText: "service-checks-01" });
    await service.getByRole("button", { name: "ปิด", exact: true }).click();
    await expect(service).toContainText("ปิดใช้งาน");
    await enabled.selectOption("disabled");
    await checker.selectOption("service-checks");
    await search.fill("  HTTPS://SERVICE-CHECKS  ");
    await expect(names).toHaveText(["service-checks-01"]);
    await expect(service.getByRole("button", { name: "แก้ไข", exact: true })).toBeVisible();
    await expect(panel.getByText("1 จาก 5 รายการ", { exact: true })).toBeVisible();
    await checker.selectOption("hardware.management");
    await expect(panel.getByText("ไม่พบ Target ที่ตรงกับตัวกรอง")).toBeVisible();
    await panel.getByRole("button", { name: "ล้างตัวกรอง" }).click();
    await expect(names).toHaveCount(5);
    await expect(names.first()).toHaveText("service-checks-01");
  });

  test("presents real summary, health distribution, suite cards, and supporting regions", async ({ page }) => {
    await page.getByRole("button", { name: "ทำงาน หน่วยความจำเซิร์ฟเวอร์", exact: true }).click();
    await expect(page.getByRole("alert").filter({ hasText: "ตรวจสุขภาพเรียบร้อยแล้ว" }).last()).toBeVisible();
    await expect(page.getByRole("region", { name: "สรุปภาพรวม" })).toBeVisible();
    await expect(page.getByRole("heading", { name: "ภาพรวมสุขภาพ", exact: true })).toBeVisible();
    await expect(page.getByRole("heading", { name: "สุขภาพระบบแยกตามชุดตรวจ", exact: true })).toBeVisible();
    await expect(page.getByRole("heading", { name: "การตรวจตอนเช้า", exact: true })).toBeVisible();
    await expect(page.getByRole("heading", { name: "ผลลัพธ์ล่าสุด", exact: true })).toBeVisible();
    await expect(page.getByRole("heading", { name: "กิจกรรมล่าสุด", exact: true })).toBeVisible();
    await expect(page.getByRole("heading", { name: "ประเด็นที่ต้องตรวจสอบ", exact: true }).last()).toBeVisible();

    await expect(page.getByText("ปกติ", { exact: true }).first()).toBeVisible();
    await expect(page.getByText("วิกฤต", { exact: true }).first()).toBeVisible();
    const health = page.locator(".kpi-health strong");
    await expect(health).toHaveText("วิกฤต");
    await expect(health).toHaveClass(/health-critical/);
    await expect(page.locator(".suite-card").first().getByRole("button", { name: "ดูชุดตรวจ" })).toBeVisible();
    await expect(page.locator(".suite-card").nth(1).getByRole("button", { name: "ดูชุดตรวจ" })).toBeVisible();
    await expect(page.getByText("การตรวจตอนเช้าเสร็จสิ้น", { exact: true })).toBeVisible();
    await expect(page.getByText("hardware-rack-01", { exact: true }).first()).toBeVisible();
    await page.getByRole("button", { name: "ตรวจสอบ Asset. hardware-rack-01 ในประวัติ", exact: true }).click();
    await expect(page.getByRole("dialog", { name: /reference-run-001/ }).getByRole("heading", { name: "reference-run-001", exact: true })).toBeVisible();
    await page.getByRole("button", { name: "ปิดรายละเอียดผลการตรวจ" }).click();
    await page.getByRole("button", { name: "ภาพรวม", exact: true }).click();
    await page.getByRole("button", { name: "ดูกิจกรรม", exact: true }).click();
    await expect(page.locator("h1")).toHaveText("กิจกรรม");
    await expect(page.getByText("การตรวจเสร็จสิ้น", { exact: true }).first()).toBeVisible();
    await page.getByRole("button", { name: "ภาพรวม", exact: true }).click();
    await expect(page.getByText(/Demo Target|Acme Corp|sample-run|fixture-token/i)).toHaveCount(0);
    await captureReference(page, "dashboard-ticket-05-reference-1440x900");
  });

  test("keeps dashboard suite runs connected to the service and Systems", async ({ page }) => {
    await page.getByRole("button", { name: "ทำงาน หน่วยความจำเซิร์ฟเวอร์", exact: true }).click();
    await expect(page.getByRole("alert").filter({ hasText: "ตรวจสุขภาพเรียบร้อยแล้ว" }).last()).toBeVisible();

    await page.getByRole("button", { name: "เปิดระบบ", exact: true }).click();
    await expect(page.locator("h1")).toHaveText("ระบบ");
    await page.getByRole("button", { name: "ตรวจทั้งหมดทุกระบบ", exact: true }).click();
    await expect(page.getByRole("alert").filter({ hasText: "ตรวจสุขภาพเรียบร้อยแล้ว" }).last()).toBeVisible();
  });

  test("shares pending result details across Systems and History without exporting", async ({ page }) => {
    await page.evaluate(() => {
      type Ref = { runID: string; targetID: string };
      const host = window as unknown as {
        infraHealth: { listResultDetails: (refs: Ref[]) => Promise<unknown[]>; exportRun: () => Promise<string> };
        detailCalls: Ref[][];
        releaseDetails: () => void;
      };
      const read = host.infraHealth.listResultDetails;
      const blocked = new Promise<void>((resolve) => { host.releaseDetails = resolve; });
      host.detailCalls = [];
      host.infraHealth.listResultDetails = async (refs) => {
        host.detailCalls.push(refs);
        await blocked;
        return read(refs);
      };
      host.infraHealth.exportRun = async () => { throw new Error("Opening details must not use export"); };
    });
    await page.getByRole("button", { name: "ระบบ", exact: true }).click();
    await page.getByRole("button", { name: "ตรวจทั้งหมดทุกระบบ", exact: true }).click();
    const calls = () => page.evaluate(() => (window as unknown as { detailCalls: unknown[] }).detailCalls.length);
    await expect.poll(calls).toBe(1);
    await page.getByRole("button", { name: "ประวัติ", exact: true }).click();
    await page.getByRole("button", { name: "ดูรายละเอียด", exact: true }).first().click();
    await expect(page.getByRole("dialog")).toBeVisible();
    await expect.poll(calls).toBe(1);
    await page.getByRole("button", { name: "ปิดรายละเอียดผลการตรวจ" }).click();
    await page.getByRole("button", { name: "ระบบ", exact: true }).click();
    await page.evaluate(() => (window as unknown as { releaseDetails: () => void }).releaseDetails());
    await expect(page.getByTestId(/^systems-row-/).first()).toBeVisible();
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect.poll(calls).toBe(1);
  });

  test("shows the first results while later result details are loading", async ({ page }) => {
    await page.evaluate(() => {
      type Ref = { runID: string; targetID: string };
      const host = window as unknown as {
        infraHealth: { listResultDetails: (refs: Ref[]) => Promise<Array<Record<string, unknown>>>; listHistory: () => Promise<Array<{ results: Array<Record<string, unknown>> }>> };
        detailCalls: number;
        releaseLaterDetails: () => void;
      };
      const read = host.infraHealth.listResultDetails;
      const listHistory = host.infraHealth.listHistory;
      host.infraHealth.listHistory = async () => (await listHistory()).map((row) => ({
        ...row,
        results: [...row.results, ...row.results.map((result) => ({ ...result, targetID: `${result.targetID}-extra` }))],
      }));
      const blocked = new Promise<void>((resolve) => { host.releaseLaterDetails = resolve; });
      host.detailCalls = 0;
      host.infraHealth.listResultDetails = async (refs) => {
        host.detailCalls += 1;
        if (host.detailCalls > 1) await blocked;
        const originals = refs.map((ref) => ({ ...ref, targetID: ref.targetID.replace(/-extra$/, "") }));
        const results = await read(originals);
        return results.map((result, index) => ({ ...result, targetID: refs[index].targetID }));
      };
    });
    await page.getByRole("button", { name: "ระบบ", exact: true }).click();
    await page.getByRole("button", { name: "ตรวจทั้งหมดทุกระบบ", exact: true }).click();
    await expect.poll(() => page.evaluate(() => (window as unknown as { detailCalls: number }).detailCalls)).toBe(2);
    await expect(page.getByTestId(/^systems-row-/).first()).toBeVisible();
    await expect(page.getByText(/กำลังโหลดเพิ่มเติม/)).toBeVisible();
    await page.evaluate(() => (window as unknown as { releaseLaterDetails: () => void }).releaseLaterDetails());
    await expect(page.getByText(/กำลังโหลดเพิ่มเติม/)).toHaveCount(0);
  });

  test("opens the selected suite and keeps Systems visible for suite operations", async ({ page }) => {
    const oracleSuite = page.locator(".suite-card").filter({ has: page.getByRole("heading", { name: "ฐานข้อมูล Oracle", exact: true }) });
    await oracleSuite.getByRole("button", { name: "ดูชุดตรวจ" }).click();
    await expect(page.locator("h1")).toHaveText("ระบบ");
    await expect(page.getByRole("tab", { name: /Oracle/ })).toHaveAttribute("aria-selected", "true");

    await page.getByRole("button", { name: "ตรวจเฉพาะ ฐานข้อมูล Oracle", exact: true }).click();
    await expect(page.locator("h1")).toHaveText("ระบบ");
    await expect(page.getByRole("alert").filter({ hasText: "ตรวจสุขภาพเรียบร้อยแล้ว" })).toBeVisible();
  });

  test("brings an existing Target into view and saves a renamed Target with a previously empty setting", async ({ page }) => {
    await page.evaluate(async () => {
      const host = window as unknown as { infraHealth: Record<string, unknown>; editedTarget?: Record<string, unknown> };
      const listTargets = host.infraHealth.listTargets as () => Promise<Array<Record<string, unknown>>>;
      const target = (await listTargets()).find((item) => item.id === "ref-ad")!;
      target.configuration = { ...(target.configuration as Record<string, string>), timeoutSeconds: "97", warningReplicationAgeMinutes: "75", legacySetting: "preserved" };
      host.infraHealth.saveTarget = async (input: Record<string, unknown>) => {
        host.editedTarget = input;
        const targets = await listTargets();
        host.infraHealth.listTargets = async () => targets.map((target) => target.id === input.id ? input : target);
        return { target: input, validationErrors: [] };
      };
    });
    await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
    const row = page.locator("#stored-targets-panel tbody tr").filter({ hasText: "ad-core-01" });
    await row.getByRole("button", { name: "แก้ไข", exact: true }).click();
    const name = page.getByRole("textbox", { name: "ชื่อ Target", exact: true });
    await expect(name).toBeFocused();
    await expect(name).toBeInViewport();
    await expect(page.getByRole("button", { name: "อัปเดต Target", exact: true })).toBeInViewport();
    await expect(page.getByRole("dialog")).toBeVisible();
    await name.fill("AD production");
    await page.getByLabel("Domain Controller", { exact: true }).fill("dc01.corp.example");
    await page.getByRole("button", { name: "อัปเดต Target", exact: true }).click();
    await expect.poll(() => page.evaluate(() => (window as unknown as { editedTarget?: unknown }).editedTarget)).toMatchObject({
      id: "ref-ad", name: "AD production", endpoint: "ad-core-01:389",
      configuration: { domain: "corp.example", controller: "dc01.corp.example", timeoutSeconds: "97", warningReplicationAgeMinutes: "75", legacySetting: "preserved" }, transport: { verifyTLS: true },
    });
    await expect(page.getByRole("dialog")).not.toBeVisible();
    const savedRow = page.locator("#stored-targets-panel tbody tr").filter({ hasText: "AD production" });
    await expect(savedRow).toHaveCount(1);
    await savedRow.getByRole("button", { name: "ดูรายละเอียด", exact: true }).click();
    const details = page.getByRole("dialog", { name: "รายละเอียด Target: AD production" });
    await expect(details.locator("dd").filter({ hasText: /^97$/ })).toHaveCount(1);
    await expect(details.locator("dd").filter({ hasText: /^75$/ })).toHaveCount(1);
    await expect(details.locator("dd").filter({ hasText: /^preserved$/ })).toHaveCount(1);
  });

  test("cancels add and edit popups without saving and restores focus to the list", async ({ page }) => {
    await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
    const add = page.getByRole("button", { name: "เพิ่ม Target", exact: true });
    await expect(page.getByRole("dialog")).not.toBeVisible();
    await add.click();
    const dialog = page.getByRole("dialog");
    await expect(dialog).toBeVisible();
    if (!(await page.getByLabel("ชื่อ Target", { exact: true }).isVisible())) await page.locator(".advanced-disclosure > summary").click();
    await page.getByLabel("ชื่อ Target", { exact: true }).fill("Unsaved draft");
    await page.keyboard.press("Escape");
    await expect(dialog).not.toBeVisible();
    await expect(add).toBeFocused();
    await add.click();
    await expect(page.getByLabel("ชื่อ Target", { exact: true })).toHaveValue("");
    await page.getByRole("button", { name: "ยกเลิก", exact: true }).click();
    const row = page.locator("#stored-targets-panel tbody tr").filter({ hasText: "ad-core-01" });
    const edit = row.getByRole("button", { name: "แก้ไข", exact: true });
    await edit.click();
    if (!(await page.getByLabel("ชื่อ Target", { exact: true }).isVisible())) await page.locator(".advanced-disclosure > summary").click();
    await page.getByLabel("ชื่อ Target", { exact: true }).fill("Unsaved rename");
    await page.getByRole("button", { name: "ยกเลิก", exact: true }).click();
    await expect(edit).toBeFocused();
    await expect(row).toContainText("ad-core-01");
    await edit.click();
    await expect(page.getByLabel("ชื่อ Target", { exact: true })).toHaveValue("ad-core-01");
    const bounds = await dialog.boundingBox();
    expect(bounds).not.toBeNull();
    expect(Math.abs(bounds!.x - (1440 - bounds!.width) / 2)).toBeLessThan(2);
    await page.screenshot({ path: "test-results/target-edit-popup.png" });
    await page.setViewportSize({ width: 900, height: 600 });
    const smallBounds = await dialog.boundingBox();
    expect(smallBounds!.width).toBeLessThanOrEqual(900);
    expect(smallBounds!.height).toBeLessThanOrEqual(600);
    await expect(page.getByRole("button", { name: "ยกเลิก", exact: true })).toBeInViewport();
  });

  test("adds a Target without typing a name and displays the name resolved by the service", async ({ page }) => {
    await page.evaluate(() => {
      const host = window as unknown as { infraHealth: Record<string, unknown>; automaticTargetInput?: Record<string, unknown> };
      const list = host.infraHealth.listTargets as () => Promise<Array<Record<string, unknown>>>;
      host.infraHealth.saveTarget = async (input: Record<string, unknown>) => {
        host.automaticTargetInput = input;
        const target = { ...input, id: "auto-name", name: "server.example.internal" };
        const targets = await list();
        host.infraHealth.listTargets = async () => [...targets, target];
        return { target, validationErrors: [] };
      };
    });
    await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
    await page.getByRole("button", { name: "เพิ่ม Target", exact: true }).click();
    await expect(page.getByLabel("ปลายทาง", { exact: true })).toBeFocused();
    await page.getByLabel("ปลายทาง", { exact: true }).fill("192.0.2.117");
    await page.getByRole("button", { name: "บันทึก Target", exact: true }).click();
    await expect(page.getByRole("dialog")).not.toBeVisible();
    await expect.poll(() => page.evaluate(() => (window as unknown as { automaticTargetInput?: unknown }).automaticTargetInput)).toMatchObject({ name: "", endpoint: "192.0.2.117" });
    await expect(page.locator("#stored-targets-panel tbody tr").filter({ hasText: "server.example.internal" })).toHaveCount(1);
  });

  test("keeps Add concise and shows saved settings in details before editing", async ({ page }) => {
    await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
    await page.getByRole("button", { name: "เพิ่ม Target", exact: true }).click();
    const editor = page.getByRole("dialog");
    await expect(page.getByLabel("ปลายทาง", { exact: true })).toBeVisible();
    await expect(page.getByLabel("หมดเวลา (วินาที)", { exact: true })).not.toBeVisible();
    await expect(page.getByLabel("ชื่อ Target", { exact: true })).not.toBeVisible();
    await editor.screenshot({ path: "test-results/target-simple-add.png" });
    await page.locator(".advanced-disclosure > summary").click();
    await expect(page.getByLabel("หมดเวลา (วินาที)", { exact: true })).toBeVisible();
    await page.getByRole("button", { name: "ยกเลิก", exact: true }).click();
    const row = page.locator("#stored-targets-panel tbody tr").filter({ hasText: "ad-core-01" });
    await row.getByRole("button", { name: "ดูรายละเอียด", exact: true }).click();
    const details = page.getByRole("dialog", { name: "รายละเอียด Target: ad-core-01" });
    await expect(details).toBeVisible();
    await expect(details.locator("dd").filter({ hasText: /^corp.example$/ })).toHaveCount(1);
    await expect(details.locator("dd").filter({ hasText: /^ad-core-01:389$/ })).toHaveCount(1);
    await expect(details.getByRole("textbox")).toHaveCount(0);
    await details.getByRole("button", { name: "แก้ไข Target นี้", exact: true }).click();
    await expect(details).not.toBeVisible();
    await expect(page.getByLabel("ชื่อ Target", { exact: true })).toHaveValue("ad-core-01");
    await expect(page.getByLabel("โดเมน", { exact: true })).toHaveValue("corp.example");
    await expect(page.getByLabel("หมดเวลา (วินาที)", { exact: true })).not.toBeVisible();
    await page.getByRole("button", { name: "ยกเลิก", exact: true }).click();
  });

  test("reveals advanced settings when saving reports an error in a hidden field", async ({ page }) => {
    await page.evaluate(() => {
      const host = window as unknown as { infraHealth: Record<string, unknown> };
      host.infraHealth.saveTarget = async (input: Record<string, unknown>) => ({ target: { ...input, id: "invalid-settings" }, validationErrors: [{ field: "configuration.timeoutSeconds", code: "invalid", message: "Timeout must be positive" }] });
    });
    await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
    await page.getByRole("button", { name: "เพิ่ม Target", exact: true }).click();
    await page.getByLabel("ปลายทาง", { exact: true }).fill("server.example");
    await page.getByRole("button", { name: "บันทึก Target", exact: true }).click();
    await expect(page.getByRole("dialog")).toBeVisible();
    await expect(page.getByLabel("หมดเวลา (วินาที)", { exact: true })).toBeVisible();
    await expect(page.locator(".advanced-disclosure")).toHaveAttribute("open", "");
  });

  test("points Oracle validation to the real Service field and opens an invalid advanced timeout", async ({ page }) => {
    await page.evaluate(() => {
      const binding = (window as unknown as { infraHealth: Record<string, unknown> }).infraHealth;
      binding.saveTarget = async (input: Record<string, unknown>) => ({ target: { ...input, id: "oracle-invalid" }, validationErrors: [
        { field: "configuration.serviceName", code: "required", message: "service name or SID is required" },
        { field: "configuration.timeoutSeconds", code: "range", message: "timeout must be greater than zero and no longer than 24 hours" },
      ] });
    });
    await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
    await page.getByRole("button", { name: "เพิ่ม Target", exact: true }).click();
    await page.getByLabel("ชุดตรวจสุขภาพ", { exact: true }).selectOption("oracle.database");
    await page.getByLabel("ปลายทาง", { exact: true }).fill("192.0.2.216");
    await page.getByRole("button", { name: "บันทึก Target", exact: true }).click();
    const summary = page.getByRole("alert", { name: "ช่องที่ต้องแก้ไข" });
    await expect(summary).toContainText("ชื่อ Service");
    await expect(summary).toContainText("หมดเวลา (วินาที)");
    await expect(page.getByLabel("ชื่อ Service", { exact: true })).toHaveAttribute("aria-invalid", "true");
    await expect(page.getByLabel("ชื่อ Service", { exact: true })).toBeFocused();
    await summary.getByRole("button", { name: "ไปที่ช่อง หมดเวลา (วินาที)", exact: true }).click();
    await expect(page.getByLabel("หมดเวลา (วินาที)", { exact: true })).toBeFocused();
    await expect(page.getByText(/ต้องระบุชื่อ Service หรือ SID ของฐานข้อมูล Oracle/)).toBeVisible();
    await expect(page.getByText("Timeout ต้องมากกว่า 0 และไม่เกิน 86400 วินาที", { exact: true })).toBeVisible();
    await expect(page.getByLabel("หมดเวลา (วินาที)", { exact: true })).toBeVisible();
  });

  test("names and focuses the missing endpoint when submitting an empty Target", async ({ page }) => {
    await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
    await page.getByRole("button", { name: "เพิ่ม Target", exact: true }).click();
    await page.getByRole("button", { name: "บันทึก Target", exact: true }).click();
    await expect(page.getByRole("alert", { name: "ช่องที่ต้องแก้ไข" })).toContainText("ปลายทาง");
    const endpoint = page.getByLabel("ปลายทาง", { exact: true });
    await expect(endpoint).toBeFocused();
    await expect(endpoint).toHaveAttribute("aria-invalid", "true");
    await expect(page.getByText("ต้องระบุปลายทาง", { exact: true })).toBeVisible();
  });

  test("duplicates a Target into an editable configuration draft", async ({ page }) => {
    await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
    await page.getByRole("button", { name: "ทำซ้ำ", exact: true }).first().click();
    await expect(page.locator("h1")).toHaveText("ตั้งค่า");
    await expect(page.getByLabel("ชื่อ Target", { exact: true })).toHaveValue(/\(สำเนา\)$/);
    await expect(page.getByRole("textbox", { name: "ปลายทาง" })).not.toHaveValue("");
    await expect(page.getByText(/สร้างแบบฟอร์มจาก Target/)).toBeVisible();
  });

  test("connects an issue to Systems and exports a history run through the service seam", async ({ page }) => {
    await page.getByRole("button", { name: "ทำงาน หน่วยความจำเซิร์ฟเวอร์", exact: true }).click();
    await expect(page.getByRole("alert").filter({ hasText: "ตรวจสุขภาพเรียบร้อยแล้ว" }).last()).toBeVisible();
    await page.getByRole("button", { name: "ประเด็นที่ต้องตรวจสอบ", exact: true }).click();
    await expect(page.getByRole("heading", { name: "ผลลัพธ์ล่าสุดที่ต้องตรวจสอบ", exact: true })).toBeVisible();
    await page.getByRole("button", { name: "ดูในระบบ" }).first().click();
    await expect(page.locator("h1")).toHaveText("ระบบ");
    await expect(page.getByText("hardware-rack-01", { exact: true }).first()).toBeVisible();
    await page.getByRole("button", { name: "ล้างผลลัพธ์ที่เลือก", exact: true }).click();

    await page.getByRole("button", { name: "ประวัติ", exact: true }).click();
    await expect(page.getByRole("heading", { name: "การตรวจตอนเช้าที่เสร็จสิ้น", exact: true })).toBeVisible();
    await page.getByRole("combobox", { name: "เลือกวันที่เพื่อดูผลย้อนหลัง" }).selectOption("2026-09-18");
    await page.getByRole("button", { name: "JSON", exact: true }).click();
    await expect(page.getByText(/บันทึกรายงาน JSON แล้ว: reference-run-001\.json/)).toBeVisible();
  });
});

test("keeps the empty Dashboard composition honest without service data", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/");

  await expect(page.getByRole("heading", { name: "ยังไม่ได้ตั้งค่าคอนโซล", exact: true })).toBeVisible();
  await expect(page.getByText("ยังไม่มี Target, โปรไฟล์ Credential หรือผลการทำงานที่บันทึกไว้", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "ทำงานทั้งหมด", exact: true })).toHaveCount(0);
  await expect(page.getByText(/Demo Target|Acme Corp|sample-run|fixture-token/i)).toHaveCount(0);
});
