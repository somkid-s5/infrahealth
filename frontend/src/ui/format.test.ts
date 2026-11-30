import { describe, expect, it } from "vitest";
import { formatCount, formatDuration, formatPercent, formatProgress, formatRelativeTime } from "./format";
import { progressMessageTh } from "./locale";

describe("shared UI formatting", () => {
  it("formats bounded numeric values and preserves missing values", () => {
    expect(formatCount(1234)).toBe("1,234");
    expect(formatCount(undefined)).toBe("—");
    expect(formatPercent(105)).toBe("100%");
    expect(formatPercent(12.345, 2)).toBe("12.35%");
  });

  it("formats durations and operation progress consistently", () => {
    expect(formatDuration(850)).toBe("850 ms");
    expect(formatDuration(1250)).toBe("1.3 s");
    expect(formatDuration(65000)).toBe("1m 05s");
    expect(formatProgress({ completed: 2, total: 4, percent: 50 })).toEqual({ completed: "2", total: "4", percent: "50%", label: "2 จาก 4 เสร็จแล้ว" });
  });

  it("shows relative Thai time with a full timestamp fallback", () => {
    const now = Date.parse("2026-09-21T12:05:00+07:00");
    expect(formatRelativeTime("2026-09-21T12:00:00+07:00", now)).toBe("เมื่อ 5 นาทีที่แล้ว");
    expect(formatRelativeTime("2026-09-20T12:05:00+07:00", now)).toBe("เมื่อ 1 วันที่แล้ว");
    expect(formatRelativeTime("not-a-date", now)).toBe("ไม่ทราบเวลา");
  });

  it("keeps worker progress messages actionable and Thai", () => {
    expect(progressMessageTh("Collecting reference evidence", "RUNNING")).toBe("กำลังรวบรวมหลักฐานอ้างอิง");
    expect(progressMessageTh("unexpected backend progress", "RUNNING")).toBe("กำลังตรวจสอบข้อมูลแบบ read-only");
    expect(progressMessageTh("การอ่านข้อมูลเสร็จแล้ว", "COMPLETED")).toBe("การอ่านข้อมูลเสร็จแล้ว");
  });
});
