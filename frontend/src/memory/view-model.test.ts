import { describe, expect, it } from "vitest";
import { formatPercent, historyRows, latestMemoryIssues, memoryMetrics, normalizeMemoryStatus, statusLabel } from "./view-model";
import type { MemoryRunSnapshot } from "./types";

const result = (targetId: string, status: "OK" | "WARNING" | "CRITICAL" | "UNKNOWN", summary: string) => ({
  schema_version: 1,
  checker: "server-memory",
  checker_version: "1",
  target_id: targetId,
  target_name: targetId,
  host: "192.0.2.20",
  status,
  summary,
  duration_ms: 100,
  measurements: { available_gb: 8, available_percent: 20, free_gb: 4, free_percent: 10 },
  has_measurements: true,
});

describe("memory view model", () => {
  it("rounds memory percentages to whole numbers", () => {
    expect(formatPercent(42.7)).toBe("43%");
    expect(formatPercent(42.2)).toBe("42%");
  });

  it("normalizes persisted statuses while rendering OK as Healthy", () => {
    expect(normalizeMemoryStatus("healthy")).toBe("OK");
    expect(statusLabel("OK")).toBe("Healthy");
    expect(normalizeMemoryStatus("new-vendor-state")).toBe("UNKNOWN");
  });

  it("sorts history newest first and counts issues", () => {
    const snapshots: MemoryRunSnapshot[] = [
      { schema_version: 1, id: "old", checker: "server-memory", scope: "TARGET", completed_at: "2026-09-15T09:00:00Z", duration_ms: 100, status: "OK", results: [result("a", "OK", "healthy")] },
      { schema_version: 1, id: "new", checker: "server-memory", scope: "ALL", completed_at: "2026-09-16T09:00:00Z", duration_ms: 200, status: "WARNING", results: [result("a", "WARNING", "low available")] },
    ];
    expect(historyRows(snapshots).map((row) => row.id)).toEqual(["new", "old"]);
    expect(historyRows(snapshots)[0].issue_count).toBe(1);
  });

  it("keeps only the latest non-OK Target issue", () => {
    const snapshots: MemoryRunSnapshot[] = [
      { schema_version: 1, id: "old", checker: "server-memory", scope: "TARGET", completed_at: "2026-09-15T09:00:00Z", duration_ms: 100, status: "CRITICAL", results: [result("a", "CRITICAL", "old critical")] },
      { schema_version: 1, id: "new", checker: "server-memory", scope: "TARGET", completed_at: "2026-09-16T09:00:00Z", duration_ms: 100, status: "UNKNOWN", results: [result("a", "UNKNOWN", "cannot collect"), result("b", "OK", "healthy")] },
    ];
    expect(latestMemoryIssues(snapshots).map((issue) => [issue.target_id, issue.status, issue.summary])).toEqual([["a", "UNKNOWN", "cannot collect"]]);
  });

  it("exposes operational memory metrics without secret-bearing fields", () => {
    const values = memoryMetrics(result("a", "OK", "healthy"));
    expect(values.map((item) => item.label)).toEqual(["Total memory", "Used memory", "Available memory", "Free memory"]);
    expect(JSON.stringify(values)).not.toContain("password");
  });
});
