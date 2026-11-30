import { expect, test } from "@playwright/test";
import { installReferenceFixture } from "./reference-fixture";

test("exports and imports one encrypted config through Settings", async ({ page }) => {
  await installReferenceFixture(page);
  await page.goto("/");
  await page.evaluate(() => {
    const binding = (window as unknown as { infraHealth: Record<string, unknown> }).infraHealth;
    binding.saveConfigurationExport = async (password: string) => {
      if (password !== "test-passphrase") throw new Error("unexpected password");
      return { status: "saved", path: "infrahealth-config.json" };
    };
    binding.importConfiguration = async (content: string, password: string) => {
      if (password !== "test-passphrase" || !content.includes("encrypted")) throw new Error("configuration password is incorrect or file is damaged");
      return { targetsAdded: 53, targetsSkipped: 0, profilesAdded: 26, profilesNeedingCredentials: 0 };
    };
  });
  await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
  const transfer = page.getByRole("region", { name: "นำเข้าและส่งออก Config" });
  await transfer.getByLabel("รหัสผ่านไฟล์ Config", { exact: true }).fill("test-passphrase");
  await transfer.getByLabel("ยืนยันรหัสผ่านสำหรับ Export").fill("test-passphrase");
  await transfer.getByRole("button", { name: "Export Config ทั้งชุด" }).click();
  await expect(transfer).toContainText("ส่งออก Config พร้อม Targets และ Credentials แล้ว");
  await transfer.getByLabel("ไฟล์ที่จะ Import").setInputFiles({ name: "config.json", mimeType: "application/json", buffer: Buffer.from('{"format":"encrypted"}') });
  await transfer.getByLabel("รหัสผ่านไฟล์ Config", { exact: true }).fill("wrong-password");
  await transfer.getByRole("button", { name: "Import Config ทั้งชุด" }).click();
  await expect(transfer.getByRole("alert")).toContainText("รหัสผ่านไม่ถูกต้อง");
  await transfer.getByLabel("รหัสผ่านไฟล์ Config", { exact: true }).fill("test-passphrase");
  await transfer.getByRole("button", { name: "Import Config ทั้งชุด" }).click();
  await expect(transfer).toContainText("นำเข้า 53 Targets และ 26 Credential Profiles");
  await expect(transfer.getByLabel("รหัสผ่านไฟล์ Config", { exact: true })).toHaveValue("");
});

