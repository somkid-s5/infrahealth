import { describe, expect, it } from "vitest";
import {
  aggregateStatus,
  appendProgress,
  classifyConnectionResult,
  classifyError,
  classifyRunSnapshot,
  emptyProgressAccumulator,
  isRunControlDisabled,
  mapActiveIssues,
  mapExport,
  mapHistorySnapshot,
  normalizeStatus,
  operationStateText,
  progressFromAccumulator,
  reduceProgress,
} from "./operations";

const target = (id: string, checkerKey: string) => ({ id, name: id.toUpperCase(), checkerKey, endpoint: `192.0.2.${id.length}`, enabled: true });

function snapshot(runID: string, state: "COMPLETED" | "RUNNING", resultStatus: string, completedAt: string) {
  return {
    run: { id: runID, scope: "ALL" as const, state, startedAt: "2026-09-16T01:00:00Z", completedAt, overallStatus: resultStatus, targetIDs: ["target-1"] },
    targets: [target("target-1", "server.memory")],
    results: [{ runID, targetID: "target-1", checkerKey: "server.memory", status: resultStatus, summary: "summary", completedAt, durationMillis: 10 }],
  };
}

describe("integration operations mapping", () => {
  it("keeps persisted statuses closed while rendering OK as Healthy", () => {
    expect(normalizeStatus("healthy")).toBe("OK");
    expect(aggregateStatus(["OK", "UNKNOWN", "WARNING"])).toBe("WARNING");
  });

  it("reduces unified progress and exposes active targets", () => {
    const progress = reduceProgress([
      { runID: "run-1", phase: "QUEUED", total: 2, completed: 0, remaining: 2, partialFailures: 0, message: "queued" },
      { runID: "run-1", phase: "RUNNING", checkerKey: "server.memory", targetID: "one", targetName: "One", total: 2, completed: 0, remaining: 2, partialFailures: 0, message: "reading" },
      { runID: "run-1", phase: "COMPLETED", checkerKey: "server.memory", targetID: "one", targetName: "One", total: 2, completed: 1, remaining: 1, partialFailures: 0, message: "done" },
    ]);
    expect(progress.percent).toBe(50);
    expect(progress.remaining).toBe(1);
    expect(progress.active).toEqual([]);
  });

  it("keeps only the latest progress event per target across long runs", () => {
    let accumulator = emptyProgressAccumulator();
    for (let index = 0; index < 20_000; index += 1) {
      const targetID = `target-${index % 7}`;
      accumulator = appendProgress(accumulator, {
        runID: "run-large",
        phase: index % 2 === 0 ? "RUNNING" : "COMPLETED",
        targetID,
        targetName: targetID,
        checkerKey: "server.memory",
        total: 7,
        completed: Math.min(7, Math.floor(index / 2)),
        remaining: 0,
        partialFailures: 0,
        message: `event-${index}`,
      });
    }
    expect(accumulator.latestByTarget.size).toBe(7);
    expect(progressFromAccumulator(accumulator).runID).toBe("run-large");
  });

  it("resets target state when a new run starts", () => {
    let accumulator = emptyProgressAccumulator();
    accumulator = appendProgress(accumulator, {
      runID: "run-one", phase: "RUNNING", targetID: "old", total: 1, completed: 0, remaining: 1, partialFailures: 0, message: "reading",
    });
    accumulator = appendProgress(accumulator, {
      runID: "run-two", phase: "QUEUED", total: 2, completed: 0, remaining: 2, partialFailures: 0, message: "queued",
    });
    expect(progressFromAccumulator(accumulator).active).toEqual([]);
    expect(accumulator.latestByTarget.size).toBe(0);
  });

  it("derives Issues from the latest result and lets a later OK clear it", () => {
    const warning = snapshot("run-1", "COMPLETED", "WARNING", "2026-09-16T01:02:00Z");
    const healthy = snapshot("run-2", "COMPLETED", "OK", "2026-09-16T02:02:00Z");
    expect(mapActiveIssues([warning])).toHaveLength(1);
    expect(mapActiveIssues([warning, healthy])).toEqual([]);
  });

  it("maps scoped history and preserves checker keys in export", () => {
    const mixed = {
      ...snapshot("run-1", "COMPLETED", "WARNING", "2026-09-16T01:02:00Z"),
      targets: [target("target-1", "server.memory"), target("target-2", "oracle.database")],
      results: [
        { runID: "run-1", targetID: "target-1", checkerKey: "server.memory", status: "OK", summary: "ok", durationMillis: 5 },
        { runID: "run-1", targetID: "target-2", checkerKey: "oracle.database", status: "CRITICAL", summary: "critical", durationMillis: 7 },
      ],
    };
    const history = mapHistorySnapshot(mixed, undefined, "oracle.database");
    expect(history?.resultCount).toBe(1);
    expect(history?.overallStatus).toBe("CRITICAL");
    const exported = JSON.stringify(mapExport(mixed, "2026-09-16T03:00:00Z"));
    expect(exported).toContain("oracle.database");
    expect(exported).not.toContain("HEALTHY");
  });

  it("disables only conflicting run controls", () => {
    expect(isRunControlDisabled("target-1", ["target-1"], false, "TARGET")).toBe(true);
    expect(isRunControlDisabled(undefined, ["target-1"], false, "ALL")).toBe(false);
    expect(isRunControlDisabled(undefined, ["target-1"], true, "ALL")).toBe(true);
  });

  it("keeps operational outcomes distinct from health severity", () => {
    expect(classifyError(new Error("worker deadline timed out"))).toBe("timeout");
    expect(classifyError(new Error("PowerShell capability is unavailable"))).toBe("capability-error");
    expect(classifyError(new Error("worker exited unexpectedly"))).toBe("failure");
    expect(operationStateText("cancelled").label).toBe("Cancelled");
  });

  it("classifies connection and run terminal states honestly", () => {
    expect(classifyConnectionResult({ status: "UNKNOWN", summary: "RSAT capability is unavailable", capabilityCode: "missing-rsat" })).toBe("capability-error");
    expect(classifyConnectionResult({ status: "OK", summary: "Connected" })).toBe("success");
    expect(classifyConnectionResult({ status: "OK", summary: "Windows CIM capability and authentication check succeeded" })).toBe("success");
    expect(classifyConnectionResult({ status: "CRITICAL", summary: "Connection refused" })).toBe("failure");
    expect(classifyRunSnapshot({ ...snapshot("run-timeout", "COMPLETED", "UNKNOWN", "2026-09-16T01:02:00Z"), results: [{ runID: "run-timeout", targetID: "target-1", checkerKey: "server.memory", status: "UNKNOWN", summary: "Timed out while collecting memory", completedAt: "2026-09-16T01:02:00Z", durationMillis: 10 }] })).toBe("timeout");
    expect(classifyRunSnapshot({ ...snapshot("run-cancelled", "COMPLETED", "UNKNOWN", "2026-09-16T01:02:00Z"), run: { ...snapshot("run-cancelled", "COMPLETED", "UNKNOWN", "2026-09-16T01:02:00Z").run, state: "CANCELLED" } })).toBe("cancelled");
  });
});
