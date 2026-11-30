import { describe, expect, it } from "vitest";
import { compareSystemRows, displaySystemTargetName, formatHardwareAddress, formatMemoryCapacity, formatMemoryPercent, formatMetricWithPercent, getSuiteHealthLabel, getSystemInspectorEntries, hasMemoryEvidence } from "./workspace-view";
import type { SystemWorkspaceRow } from "./workspace";

function row(overrides: Partial<SystemWorkspaceRow> = {}): SystemWorkspaceRow {
  return {
    id: "row-1", targetID: "target-1", targetName: "Host 1", checkerKey: "server.memory", suite: "Memory",
    status: "OK", statusLabel: "ปกติ", address: "host-1", detail: "healthy", duration: "1s",
    completedAt: "2026-01-01T00:00:00Z", finding: "", partial: false, fields: {}, details: [], ...overrides,
  };
}

describe("Systems workspace view model", () => {
  it("requires real total memory while preserving valid zero free memory", () => {
    expect(hasMemoryEvidence([{ name: "total_bytes", value: 0 }, { name: "used_percent", value: 0 }])).toBe(false);
    expect(hasMemoryEvidence([])).toBe(false);
    expect(hasMemoryEvidence([{ name: "total_bytes", value: 1024 }, { name: "free_bytes", value: 0 }])).toBe(true);
    expect(hasMemoryEvidence([{ name: "total_gb", value: "8" }])).toBe(true);
    expect(formatMemoryCapacity(0, "free_bytes", "bytes")).toBe("0.00 GB");
    expect(formatMemoryPercent(0)).toBe("0%");
  });
  it("formats metrics without duplicating percent signs or placeholders", () => {
    expect(formatMetricWithPercent("8 GiB", "40")).toBe("8 GiB (40%)");
    expect(formatMetricWithPercent("—", "12%")).toBe("12%");
    expect(formatMetricWithPercent()).toBe("—");
  });

  it("formats server memory capacities as GB for byte and legacy GiB measurements", () => {
    expect(formatMemoryCapacity(8 * 1024 ** 3, "total_bytes", "bytes")).toBe("8.00 GB");
    expect(formatMemoryCapacity(16, "total_gb", "GB")).toBe("16.00 GB");
    expect(formatMemoryCapacity("8.00 GiB")).toBe("8.00 GB");
  });

  it("rounds server memory percentages and emits one percent sign", () => {
    expect(formatMemoryPercent(42.7, "%")).toBe("43%");
    expect(formatMemoryPercent("42.4 percent", "percent")).toBe("42%");
    expect(formatMemoryPercent("not available", "%")).toBe("—");
  });

  it("shows only the host address for hardware endpoints", () => {
    expect(formatHardwareAddress("https://192.0.2.10:443/redfish/v1")).toBe("192.0.2.10");
    expect(formatHardwareAddress("192.0.2.11:443")).toBe("192.0.2.11");
    expect(formatHardwareAddress("[2001:db8::10]:443/redfish/v1")).toBe("2001:db8::10");
  });

  it("removes only an Asset prefix from hardware target names", () => {
    expect(displaySystemTargetName(row({ checkerKey: "hardware.management", targetName: "Asset: SRV-RACK-01" }))).toBe("SRV-RACK-01");
    expect(displaySystemTargetName(row({ checkerKey: "hardware.management", targetName: "Asset-SRV-RACK-02" }))).toBe("SRV-RACK-02");
    expect(displaySystemTargetName(row({ checkerKey: "hardware.management", targetName: "Asset. SRV-RACK-03" }))).toBe("SRV-RACK-03");
    expect(displaySystemTargetName(row({ checkerKey: "hardware.management", targetName: ". Asset SRV-RACK-04" }))).toBe("SRV-RACK-04");
    expect(displaySystemTargetName(row({ checkerKey: "hardware.management", targetName: "AssetID-42" }))).toBe("AssetID-42");
    expect(displaySystemTargetName(row({ checkerKey: "server.memory", targetName: "Asset host" }))).toBe("Asset host");
  });

  it("orders health statuses by severity and uses names as a stable tie-breaker", () => {
    expect(compareSystemRows(row({ targetName: "Zulu", status: "WARNING" }), row({ targetName: "Alpha", status: "WARNING" }), "status")).toBeGreaterThan(0);
    expect(compareSystemRows(row({ status: "OK" }), row({ status: "CRITICAL" }), "status")).toBeLessThan(0);
  });

  it("summarizes a suite and lists preferred metrics before extra details", () => {
    const memory = row({ fields: { "Used %": "40", Custom: "extra", Total: "8 GiB" } });
    const oracle = row({ id: "row-2", checkerKey: "oracle.database", status: "WARNING" });
    expect(getSuiteHealthLabel("server.memory", [memory, oracle])).toBe("ปกติ");
    expect(getSuiteHealthLabel("all", [memory, oracle])).toBe("ต้องติดตาม");
    expect(getSystemInspectorEntries(memory).map((entry) => entry.label)).toEqual([
      "ทั้งหมด", "ใช้แล้ว", "พร้อมใช้", "ว่าง", "ใช้แล้ว %", "พร้อมใช้ %", "ว่าง %", "Custom",
    ]);
  });
});
