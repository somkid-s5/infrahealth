import { describe, expect, it } from "vitest";
import { localizeBackendMessage, validationErrorsByField } from "./errors";

describe("localized backend errors", () => {
  it("explains the required settings for a non-domain AD workstation", () => {
    expect(validationErrorsByField([
      { field: "configuration.domain", message: "A DNS domain is required for domain Credential Profile mode" },
      { field: "configuration.controller", message: "A Domain Controller hostname is required for domain Credential Profile mode" },
      { field: "credentialProfileID", message: "Select a domain username/password Credential Profile" },
    ])).toEqual({
      "configuration.domain": "ต้องระบุชื่อ DNS ของโดเมนสำหรับโหมด Credential Profile",
      "configuration.controller": "ต้องระบุชื่อ Domain Controller สำหรับโหมด Credential Profile",
      credentialProfileID: "ต้องเลือก Credential Profile ที่มีชื่อผู้ใช้และรหัสผ่านของโดเมน",
    });
  });
  it("maps credential validation without exposing raw backend text", () => {
    expect(localizeBackendMessage("Private key is required for SSH key credentials")).toContain("คีย์ส่วนตัว");
    expect(validationErrorsByField([{ field: "kind", code: "unsupported", message: "Credential Profile kind is not supported" }])).toEqual({ kind: "ชนิด Credential นี้ยังไม่รองรับ" });
    expect(localizeBackendMessage("unexpected internal stack trace")).toBe("ไม่สามารถดำเนินการให้เสร็จได้");
  });
  it("explains filesystem validation errors", () => {
    expect(localizeBackendMessage("At least one filesystem path is required")).toContain("ต้องระบุเส้นทางระบบไฟล์");
    expect(localizeBackendMessage("Filesystem path must be an absolute path")).toContain("ขึ้นต้นด้วย /");
    expect(localizeBackendMessage("Filesystem paths must be unique")).toContain("ไม่ซ้ำกัน");
  });
});

it("explains Oracle fields without hiding the required Service or SID", () => {
 expect(validationErrorsByField([{field:"configuration.serviceName",message:"service name or SID is required"}])["configuration.serviceName"]).toContain("ต้องระบุชื่อ Service หรือ SID");
 expect(validationErrorsByField([{field:"configuration.timeoutSeconds",message:"timeout must be greater than zero and no longer than 24 hours"}])["configuration.timeoutSeconds"]).toContain("86400");
});
