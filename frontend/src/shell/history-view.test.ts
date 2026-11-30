import { describe, expect, it } from "vitest";
import type { HistoryRow } from "../operations/operations";
import { buildHistoryDateOptions, filterHistoryByDate, historyDateKey } from "./history-view";

function row(runID: string, completedAt?: string, startedAt?: string): HistoryRow {
  return {
    runID,
    scope: "ALL",
    state: "COMPLETED",
    overallStatus: "OK",
    startedAt,
    completedAt,
    durationMillis: 1000,
    targetCount: 1,
    resultCount: 1,
    partial: false,
    counts: { ok: 1, warning: 0, critical: 0, unknown: 0 },
    results: [],
  };
}

describe("history date selection", () => {
  it("groups completed runs by their local calendar date, newest first", () => {
    const sep21 = new Date(2026, 8, 21, 12).toISOString();
    const sep20 = new Date(2026, 8, 20, 12).toISOString();
    const options = buildHistoryDateOptions([
      row("run-1", sep20),
      row("run-2", sep21),
      row("run-3", sep21),
    ]);

    expect(options.map(({ value }) => value)).toEqual(["2026-09-21", "2026-09-20"]);
    expect(options[0].label).toContain("2 รอบ");
    expect(options[1].label).toContain("1 รอบ");
  });

  it("filters to a selected day and falls back to the start time when completion is empty", () => {
    const sep21 = new Date(2026, 8, 21, 12).toISOString();
    const sep20 = new Date(2026, 8, 20, 12).toISOString();
    const rows = [row("run-1", sep21), row("run-2", "", sep21), row("run-3", sep20)];

    expect(filterHistoryByDate(rows, "2026-09-21").map(({ runID }) => runID)).toEqual(["run-1", "run-2"]);
    expect(filterHistoryByDate(rows, "")).toEqual([]);
  });

  it("ignores invalid dates", () => {
    expect(historyDateKey("not-a-date")).toBe("");
    expect(buildHistoryDateOptions([row("invalid", "not-a-date")])).toEqual([]);
  });
});
