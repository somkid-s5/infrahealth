import { expect, test } from "@playwright/test";
import { installReferenceFixture } from "./reference-fixture";

test("configures AD on a non-domain workstation without putting credentials in the Target", async ({ page }) => {
  await installReferenceFixture(page);
  await page.goto("/");
  await page.evaluate(() => {
    const state = window as unknown as { infraHealth: Record<string, unknown>; savedADTarget?: Record<string, unknown> };
    state.infraHealth.saveTarget = async (input: Record<string, unknown>) => {
      state.savedADTarget = input;
      return { target: { ...input, id: "ad-remote" }, validationErrors: [] };
    };
  });
  await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
    await page.getByRole("button", { name: "เพิ่ม Target", exact: true }).click();
  await page.getByLabel("ชุดตรวจสุขภาพ", { exact: true }).selectOption("active-directory");
  if (!(await page.getByLabel("ชื่อ Target", { exact: true }).isVisible())) await page.locator(".advanced-disclosure > summary").click();
  await page.getByLabel("ชื่อ Target", { exact: true }).fill("Remote domain health");
  await page.getByLabel("ปลายทาง", { exact: true }).fill("example.internal");
  await page.getByLabel("วิธียืนยันตัวตน AD", { exact: true }).selectOption("credential");
  await page.getByLabel("โดเมน", { exact: true }).fill("example.internal");
  await page.getByLabel("Domain Controller", { exact: true }).fill("dc01.example.internal");
  await page.getByRole("combobox", { name: "โปรไฟล์ Credential", exact: true }).selectOption("ref-profile-windows");
  await expect(page.getByText(/บัญชีนี้ใช้กับการตรวจ AD ทุกส่วน/)).toBeVisible();
  await page.getByRole("button", { name: "บันทึก Target", exact: true }).click();
  await expect.poll(async () => page.evaluate(() => (window as unknown as { savedADTarget?: unknown }).savedADTarget)).toMatchObject({
    checkerKey: "active-directory", credentialProfileID: "ref-profile-windows",
    configuration: { authenticationMode: "credential", domain: "example.internal", controller: "dc01.example.internal" },
  });
  const saved = await page.evaluate(() => JSON.stringify((window as unknown as { savedADTarget?: unknown }).savedADTarget));
  expect(saved).not.toMatch(/"(?:password|username|secret)"\s*:/i);
});

test("shows the missing AD domain, DC and profile next to their settings", async ({ page }) => {
  await installReferenceFixture(page);
  await page.goto("/");
  await page.evaluate(() => {
    const binding = (window as unknown as { infraHealth: Record<string, unknown> }).infraHealth;
    binding.saveTarget = async (input: Record<string, unknown>) => ({ target: { ...input, id: "invalid-ad" }, validationErrors: [
      { field: "configuration.domain", message: "A DNS domain is required for domain Credential Profile mode" },
      { field: "configuration.controller", message: "A Domain Controller hostname is required for domain Credential Profile mode" },
      { field: "credentialProfileID", message: "Select a domain username/password Credential Profile" },
    ] });
  });
  await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
    await page.getByRole("button", { name: "เพิ่ม Target", exact: true }).click();
  await page.getByLabel("ชุดตรวจสุขภาพ", { exact: true }).selectOption("active-directory");
  if (!(await page.getByLabel("ชื่อ Target", { exact: true }).isVisible())) await page.locator(".advanced-disclosure > summary").click();
  await page.getByLabel("ชื่อ Target", { exact: true }).fill("Incomplete remote AD");
  await page.getByLabel("ปลายทาง", { exact: true }).fill("example.internal");
  await page.getByLabel("วิธียืนยันตัวตน AD", { exact: true }).selectOption("credential");
  await page.getByRole("button", { name: "บันทึก Target", exact: true }).click();
  await expect(page.getByText("ต้องระบุชื่อ DNS ของโดเมนสำหรับโหมด Credential Profile", { exact: true })).toBeVisible();
  await expect(page.getByText("ต้องระบุชื่อ Domain Controller สำหรับโหมด Credential Profile", { exact: true })).toBeVisible();
  await expect(page.getByText("ต้องเลือก Credential Profile ที่มีชื่อผู้ใช้และรหัสผ่านของโดเมน", { exact: true })).toBeVisible();
});
