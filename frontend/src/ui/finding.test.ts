import { describe, expect, it } from "vitest";
import { findingGuidance, findingMeasurement } from "./finding";

describe("finding context and guidance", () => {
  it("renders quantitative evidence in operator language", () => {
    expect(findingMeasurement({ actual: 82, threshold: 80, unit: "%", comparison: "gt" })).toBe("ใช้ 82% · เกณฑ์มากกว่า 80%");
  });

  it("leaves structured evidence to the detailed results instead of rendering object placeholders", () => {
    expect(findingMeasurement({ actual: { controller: "dc.example.test", ldap: { status: "OK" } } })).toBeUndefined();
    expect(findingMeasurement({ actual: { value: 82 }, threshold: 80, unit: "%" })).toBe("เกณฑ์ 80%");
  });

  it("selects read-only guidance from checker and finding", () => {
    expect(findingGuidance("server.memory", "MEMORY-PRESSURE", "WARNING")).toContain("ความจุ");
    expect(findingGuidance("oracle.database", "CREDENTIAL_MISSING", "CRITICAL")).toContain("Credential");
  });
});
