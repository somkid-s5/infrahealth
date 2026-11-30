import { mkdirSync } from "node:fs";
import { resolve } from "node:path";
import { expect, test, type Page } from "@playwright/test";

test.describe("fresh Desktop Console preview", () => {
  async function expectNoDemoData(page: Page) {
    await expect(page.getByText(/Demo Target|Acme Corp|sample-run|fixture-token/i)).toHaveCount(0);
  }

  async function captureReference(page: Page, name: string) {
    if (!process.env.UPDATE_REFERENCE_SCREENSHOTS) return;
    const directory = resolve(process.cwd(), "..", ".tooling", "visual-reference", "mock-inspired-ui-system", "screenshots");
    mkdirSync(directory, { recursive: true });
    await page.screenshot({ path: resolve(directory, `${name}.png`), fullPage: true });
  }

  test("shows an unconfigured shell without demo data", async ({ page }) => {
    await page.goto("/");

    await expect(page).toHaveTitle(/Infra Health · คอนโซลเดสก์ท็อป/);
    await expect(page.getByTestId("titlebar-state")).toHaveText("พร้อมใช้งาน");
    await expect(page.getByRole("heading", { name: "ยังไม่ได้ตั้งค่าคอนโซล", exact: true })).toBeVisible();
    await expect(page.getByText("ยังไม่มี Target, โปรไฟล์ Credential หรือผลการทำงานที่บันทึกไว้", { exact: true })).toBeVisible();
    await captureReference(page, "dashboard-unconfigured");

    const renderedText = await page.locator("body").innerText();
    expect(renderedText).not.toMatch(/Demo Target|Acme Corp|sample-run|fixture-token/i);
    await expect(page.getByRole("button", { name: "ทำงานทั้งหมด", exact: true })).toHaveCount(0);
  });

  test("can collapse and expand the primary sidebar", async ({ page }) => {
    await page.goto("/");

    const shell = page.locator(".app-shell");
    const collapse = page.getByRole("button", { name: "ยุบเมนูด้านข้าง", exact: true });
    await expect(page.getByRole("button", { name: "ภาพรวม", exact: true })).toHaveCSS("justify-content", "flex-start");
    await expect(collapse).toHaveAttribute("aria-expanded", "true");
    await collapse.click();
    await expect(shell).toHaveClass(/sidebar-collapsed/);

    const expand = page.getByRole("button", { name: "ขยายเมนูด้านข้าง", exact: true });
    await expect(expand).toHaveAttribute("aria-expanded", "false");
    await expand.click();
    await expect(shell).not.toHaveClass(/sidebar-collapsed/);
    await expect(page.getByRole("button", { name: "ยุบเมนูด้านข้าง", exact: true })).toBeVisible();
  });

  test("moves through keyboard-accessible navigation and keeps preview states honest", async ({ page }) => {
    await page.goto("/");

    const systems = page.getByRole("button", { name: "ระบบ", exact: true });
    await systems.focus();
    await expect(systems).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(systems).toHaveAttribute("aria-current", "page");
    await expect(page.getByRole("heading", { name: "ระบบ", exact: true })).toBeVisible();
    await expect(page.getByText("ยังไม่มีผลลัพธ์ หน่วยความจำเซิร์ฟเวอร์", { exact: true })).toBeVisible();

    const dashboard = page.getByRole("button", { name: "ภาพรวม", exact: true });
    await dashboard.click();
    await expect(page.getByRole("heading", { name: "ยังไม่ได้ตั้งค่าคอนโซล", exact: true })).toBeVisible();
    // A browser preview has no native Wails binding, so backend-dependent run
    // and connection flows are intentionally not faked by this test.
    await expect(page.getByRole("button", { name: "ทำงานทั้งหมด", exact: true })).toHaveCount(0);
  });

  test("renders the shared Systems workspace without inventing result data", async ({ page }) => {
    await page.goto("/");

    await page.getByRole("button", { name: "ระบบ", exact: true }).click();
    await expect(page.getByRole("heading", { name: "พื้นที่ทำงานชุดตรวจสุขภาพ", exact: true })).toBeVisible();
    await expect(page.getByRole("tab", { name: /หน่วยความจำ/ })).toBeVisible();
    await expect(page.getByRole("tab", { name: /Service Checks/ })).toBeVisible();
    await expect(page.getByRole("tab", { name: /Oracle/ })).toBeVisible();
    await expect(page.getByRole("tab", { name: /ฮาร์ดแวร์/ })).toBeVisible();
    await expect(page.getByRole("tab", { name: /Active Directory/ })).toBeVisible();
    await expect(page.getByText("ยังไม่มีผลลัพธ์ หน่วยความจำเซิร์ฟเวอร์", { exact: true })).toBeVisible();
    await captureReference(page, "systems-server-memory-empty");
    await expect(page.getByText(/Demo Target|Acme Corp|sample-run|fixture-token/i)).toHaveCount(0);
  });

  test("navigates through empty Configuration, History, and Issues views", async ({ page }) => {
    await page.goto("/");
    await expect(page.getByRole("heading", { name: "ยังไม่ได้ตั้งค่าคอนโซล", exact: true })).toBeVisible();

    const navigateTo = async (label: string) => {
      const labels: Record<string, string> = { Configuration: "ตั้งค่า", History: "ประวัติ", Issues: "ประเด็นที่ต้องตรวจสอบ" };
      const navigationItem = page.getByRole("button", { name: labels[label] ?? label, exact: true });
      await navigationItem.click();
      await expect(navigationItem).toHaveAttribute("aria-current", "page");
      const headings: Record<string, string> = { Configuration: "ตั้งค่า", History: "ประวัติ", Issues: "ประเด็นที่ต้องตรวจสอบ" };
      await expect(page.getByRole("heading", { name: headings[label] ?? label, exact: true, level: 1 })).toBeVisible();
      await expectNoDemoData(page);
    };

    await navigateTo("Configuration");
    await page.getByRole("button", { name: "เพิ่ม Target", exact: true }).click();
    await expect(page.getByRole("heading", { name: "สร้าง Target ใหม่", exact: true })).toBeVisible();

    await expect(page.getByLabel("ชื่อ Target", { exact: true })).toHaveValue("");
    await expect(page.getByRole("textbox", { name: "ปลายทาง" })).toHaveValue("");
    await page.getByRole("button", { name: "ยกเลิก", exact: true }).click();
    await expect(page.getByRole("dialog")).not.toBeVisible();
    await captureReference(page, "configuration-empty");

    await navigateTo("History");
    await expect(page.getByRole("heading", { name: "การตรวจตอนเช้าที่เสร็จสิ้น", exact: true })).toBeVisible();
    await expect(page.getByText("ยังไม่มีผลการตรวจที่เสร็จสิ้น", { exact: true })).toBeVisible();
    await captureReference(page, "history-empty");

    await navigateTo("Issues");
    await expect(page.getByRole("heading", { name: "ยังไม่มีผลตรวจในรอบนี้", exact: true })).toBeVisible();
    await expect(page.getByText("กด Run เพื่อเริ่มตรวจ", { exact: true })).toBeVisible();

  });

  test("opens the credential deep link and reveals only fields for the selected kind", async ({ page }) => {
    await page.goto("/");

    await page.getByRole("button", { name: "เพิ่มโปรไฟล์ Credential", exact: true }).click();
    await expect(page.getByRole("button", { name: "โปรไฟล์ Credential", exact: true })).toHaveAttribute("aria-current", "page");
    await expect(page.locator("#profile-form-panel")).toBeVisible();
    const profileForm = page.locator("#profile-form-panel");
    await expect(profileForm.getByLabel("รหัสผ่าน", { exact: true })).toBeVisible();

    await page.getByRole("combobox", { name: "ชนิด Credential" }).selectOption("SSH key");
    await expect(profileForm.getByLabel("รหัสผ่าน", { exact: true })).toHaveCount(0);
    await expect(page.getByRole("textbox", { name: "คีย์ส่วนตัว" })).toBeVisible();

    await page.getByRole("combobox", { name: "ชนิด Credential" }).selectOption("SecretStore");
    await expect(profileForm.getByLabel("รหัสผ่าน", { exact: true })).toBeVisible();
    await expect(page.getByRole("textbox", { name: "โทเคน" })).toBeVisible();
    await expect(page.getByRole("textbox", { name: "คีย์ส่วนตัว" })).toHaveCount(0);

    const profileName = page.getByRole("textbox", { name: "ชื่อโปรไฟล์" });
    await profileName.click();
    await page.getByRole("textbox", { name: "คำอธิบายบัญชี" }).click();
    await expect(page.getByText("ต้องระบุชื่อโปรไฟล์ Credential", { exact: true })).toBeVisible();
  });
});

test("Service Checks offers only the remaining components", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
  await page.getByRole("button", { name: "เพิ่ม Target", exact: true }).click();
  await page.getByRole("combobox", { name: "ชุดตรวจสุขภาพ" }).selectOption("service-checks");
  const components = page.getByRole("combobox", { name: "ส่วนประกอบ" });
  await expect(components.locator('option[value="host"]')).toHaveCount(1);
  await expect(components.locator('option[value="inbound"]')).toHaveCount(1);
  await expect(components.locator('option[value="http-health"]')).toHaveCount(1);
  await expect(components.locator('option[value*="weblogic"]')).toHaveCount(0);
});

test("starts an HTTPS check from the dashboard without requiring a credential", async ({ page }) => {
  await page.addInitScript(() => {
    let saved: Record<string, unknown> | undefined;
    const calls: string[] = [];
    Object.assign(window, { setupCalls: calls, infraHealth: {
      getDashboard: async () => ({ configured: Boolean(saved), targetCount: saved ? 1 : 0, credentialCount: 0, activeRun: false }),
      listTargets: async () => saved ? [saved] : [],
      listHistory: async () => [],
      listIssues: async () => [],
      listActivity: async () => [],
      listCredentialProfiles: async () => [],
      saveTarget: async (input: { endpoint: string; checkerKey: string; credentialProfileID: string; configuration: { component: string } }) => {
        if (input.endpoint !== "https://example.com/health" || input.checkerKey !== "service-checks" || input.configuration.component !== "http-health" || input.credentialProfileID) {
          throw new Error("Unexpected HTTP target");
        }
        calls.push("save");
        saved = { ...input, id: "first-url", name: "example.com" };
        return { target: saved };
      },
      testConnection: async (id: string) => {
        calls.push("test:" + id);
        return { status: "OK", summary: "ปลายทางตอบกลับ 200" };
      },
      startRun: async (plan: { targetIDs: string[] }) => {
        calls.push("run:" + plan.targetIDs[0]);
        return {
          run: { id: "run-one", scope: "TARGET", state: "COMPLETED", overallStatus: "OK" },
          targets: [saved],
          results: [{ runID: "run-one", targetID: "first-url", checkerKey: "service-checks", status: "OK" }],
        };
      },
    } });
  });
  await page.goto("/");
  await page.getByRole("button", { name: "ตรวจ URL", exact: true }).click();
  const editor = page.getByRole("dialog");
  await expect(editor.getByRole("combobox", { name: "ส่วนประกอบ" })).toHaveValue("http-health");
  await expect(editor.getByText("URL ที่ไม่ต้องล็อกอินไม่ต้องเลือกโปรไฟล์")).toBeVisible();
  await editor.getByLabel("ปลายทาง", { exact: true }).fill("https://example.com/health");
  await editor.getByRole("button", { name: "บันทึก Target", exact: true }).click();
  const next = page.getByTestId("saved-target-next");
  await next.getByRole("button", { name: "ทดสอบการเชื่อมต่อ", exact: true }).click();
  await expect(next.getByRole("status")).toContainText("ปลายทางตอบกลับ 200");
  await next.getByRole("button", { name: "ตรวจเลย", exact: true }).click();
  await expect(page.getByRole("heading", { name: "พื้นที่ทำงานชุดตรวจสุขภาพ" })).toBeVisible();
  expect(await page.evaluate(() => (window as Window & { setupCalls?: string[] }).setupCalls)).toEqual(["save", "test:first-url", "run:first-url"]);
});

test("shows the required filesystem path next to the field", async ({ page }) => {
  await page.addInitScript(() => {
    Object.assign(window, { infraHealth: {
      getDashboard: async () => ({ configured: false, targetCount: 0, credentialCount: 0, activeRun: false }),
      listTargets: async () => [], listHistory: async () => [], listIssues: async () => [],
      listActivity: async () => [], listCredentialProfiles: async () => [],
      saveTarget: async () => ({ validationErrors: [{ field: "configuration.filesystemPaths", code: "required", message: "At least one filesystem path is required" }] }),
    } });
  });
  await page.goto("/");
  await page.getByRole("button", { name: "ตั้งค่า Target" }).click();
  await page.getByRole("button", { name: "เพิ่ม Target", exact: true }).click();
  const editor = page.getByRole("dialog");
  await editor.getByLabel("ชุดตรวจสุขภาพ").selectOption("service-checks");
  await editor.getByLabel("ปลายทาง", { exact: true }).fill("host.example");
  await editor.getByLabel("ส่วนประกอบ").selectOption("host");
  await editor.getByRole("button", { name: "บันทึก Target", exact: true }).click();
  await expect(editor.getByLabel("เส้นทางระบบไฟล์", { exact: true })).toBeVisible();
  await expect(editor.getByText("ต้องระบุเส้นทางระบบไฟล์อย่างน้อยหนึ่งรายการ เช่น / หรือ /u01")).toBeVisible();
  await expect(editor.getByRole("button", { name: "ไปที่ช่อง เส้นทางระบบไฟล์" })).toBeVisible();
});

test("creates a credential inline and waits for explicit SSH trust before testing a new target", async ({ page }) => {
  await page.addInitScript(() => {
    let saved: Record<string, unknown> | undefined;
    let profile: Record<string, unknown> | undefined;
    const fingerprint = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA";
    Object.assign(window, { infraHealth: {
      getDashboard: async () => ({ configured: false, targetCount: 0, credentialCount: 0, activeRun: false }),
      listTargets: async () => saved ? [saved] : [],
      listHistory: async () => [],
      listIssues: async () => [],
      listActivity: async () => [],
      listCredentialProfiles: async () => profile ? [profile] : [],
      saveCredentialProfile: async (input: { name: string; kind: string }) => {
        profile = { id: "test-account", name: input.name, kind: input.kind };
        return { profile };
      },
      saveTarget: async (input: { endpoint: string; credentialProfileID: string; configuration: { os: string } }) => {
        if (input.endpoint !== "linux.example" || input.credentialProfileID !== "test-account" || input.configuration.os !== "linux") throw new Error("Lost target draft");
        saved = { ...input, id: "new-linux", name: "Linux lab" };
        return { target: saved };
      },
      observeTargetSSHFingerprint: async () => fingerprint,
      confirmTargetSSHFingerprint: async (_id: string, supplied: string) => {
        if (supplied !== fingerprint) throw new Error("Fingerprint mismatch");
        saved = { ...saved, transport: { verifyTLS: true, sshFingerprint: supplied } };
        return saved;
      },
      testConnection: async () => ({ status: "OK", summary: "ยืนยันการเชื่อมต่อแล้ว" }),
    } });
  });
  await page.goto("/");
  await page.getByRole("button", { name: "ตั้งค่า Target", exact: true }).click();
  await page.getByRole("button", { name: "เพิ่ม Target", exact: true }).click();
  const editor = page.getByRole("dialog");
  await editor.getByLabel("ปลายทาง", { exact: true }).fill("linux.example");
  await editor.getByLabel("ระบบปฏิบัติการ").fill("linux");
  await editor.getByRole("button", { name: "เพิ่มบัญชีจากหน้านี้" }).click();
  const credential = editor.getByRole("form", { name: "เพิ่มบัญชีสำหรับ Target นี้" });
  await expect(credential.getByLabel("ชื่อโปรไฟล์", { exact: true })).toBeFocused();
  await credential.getByLabel("ชื่อโปรไฟล์", { exact: true }).fill("บัญชีทดสอบ");
  await credential.getByLabel("ชื่อผู้ใช้", { exact: true }).fill("demo-user");
  await credential.getByLabel("รหัสผ่าน", { exact: true }).fill("fixture-value");
  await credential.getByRole("button", { name: "บันทึกโปรไฟล์ Credential" }).click();
  await expect(editor.getByLabel("โปรไฟล์ Credential", { exact: true })).toHaveValue("test-account");
  await expect(editor.getByLabel("ปลายทาง", { exact: true })).toHaveValue("linux.example");
  await editor.getByRole("button", { name: "บันทึก Target", exact: true }).click();
  const next = page.getByTestId("saved-target-next");
  const testConnection = next.getByRole("button", { name: "ทดสอบการเชื่อมต่อ", exact: true });
  await expect(testConnection).toBeDisabled();
  await expect(next.getByRole("button", { name: "ตรวจเลย", exact: true })).toBeDisabled();
  const trust = next.getByTestId("setup-ssh-trust");
  await trust.getByRole("button", { name: "อ่าน SSH host key สำหรับ Linux lab" }).click();
  await expect(trust.getByText(/เทียบ fingerprint/)).toBeVisible();
  await trust.getByRole("button", { name: "ยืนยัน SSH fingerprint สำหรับ Linux lab" }).click();
  await expect(testConnection).toBeEnabled();
  await testConnection.click();
  await expect(next.getByText("ยืนยันการเชื่อมต่อแล้ว")).toBeVisible();
});
