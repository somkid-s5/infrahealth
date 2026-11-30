import { describe, expect, it } from "vitest";
import { flattenDisplayDetails } from "./common";
import { detailSections } from "./detail-sections";

describe("readable result details", () => {
  it("keeps each tablespace name paired with its percentage and separates accounts", () => {
    const sections = detailSections(flattenDisplayDetails({ measurements: [{ name: "oracle", value: {
      tablespaces: [{ name: "SYSTEM", usedPercent: 42.5 }, { name: "USERS", usedPercent: 89.2 }],
      accounts: [{ username: "APP", status: "OPEN" }],
    } }] }));
    expect(sections.find((s) => s.title === "Tablespaces")?.rows).toEqual([
      { name: "SYSTEM", usedPercent: "42.5" }, { name: "USERS", usedPercent: "89.2" },
    ]);
    expect(sections.find((s) => s.title === "บัญชีฐานข้อมูล")?.rows).toEqual([{ status: "OPEN", username: "APP" }]);
  });
  it("preserves redaction when grouping a finding's secret context", () => {
    const sections = detailSections(flattenDisplayDetails({ findings: [{ title: "Failed", context: { password: "secret-marker" } }] }));
    expect(JSON.stringify(sections)).not.toContain("secret-marker");
    expect(JSON.stringify(sections)).toContain("[REDACTED]");
  });
});
