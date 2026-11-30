import { describe, expect, it } from "vitest";
import { getHealthStatusMetadata, getOperationStatusMetadata, getServiceStateMetadata, isHealthIssue } from "./status";

describe("shared UI status metadata", () => {
  it("normalizes domain health statuses without changing their severity", () => {
    expect(getHealthStatusMetadata("healthy")).toMatchObject({ status: "OK", label: "ปกติ", tone: "positive", isIssue: false });
    expect(getHealthStatusMetadata("degraded")).toMatchObject({ status: "WARNING", rank: 2, isIssue: true });
    expect(getHealthStatusMetadata("not-a-status")).toMatchObject({ status: "UNKNOWN", tone: "neutral" });
    expect(isHealthIssue("CRITICAL")).toBe(true);
  });

  it("describes operation lifecycle states for badges and announcements", () => {
    expect(getOperationStatusMetadata("running")).toMatchObject({ label: "กำลังทำงาน", tone: "info", active: true, terminal: false });
    expect(getOperationStatusMetadata("success")).toMatchObject({ label: "สำเร็จ", tone: "positive", active: false, terminal: true });
  });

  it("keeps service lifecycle states typed and renderable", () => {
    expect(getServiceStateMetadata("partial")).toEqual({ state: "partial", label: "ผลลัพธ์บางส่วน", tone: "warning", terminal: true });
  });
});
