import type { MemoryResult, MemoryRunSnapshot, MemoryStatus } from "../memory/types";
import {
  displayDurationNanos,
  displayPercent,
  displayText,
  firstFindingText,
  flattenDisplayDetails,
  stableTimestamp,
  systemsStatusLabel,
  type SystemsDetailRow,
} from "./common";

export type MemorySystemRow = {
  id: string;
  runId: string;
  targetId: string;
  targetName: string;
  host: string;
  total: string;
  used: string;
  available: string;
  free: string;
  usedPercent: string;
  availablePercent: string;
  freePercent: string;
  status: MemoryStatus;
  statusLabel: string;
  completedAt: string;
  duration: string;
  finding: string;
  partial: boolean;
};

function memorySize(gb: number | undefined, bytes: number | undefined): string {
  if (gb !== undefined && Number.isFinite(gb)) return `${gb.toFixed(2)} GB`;
  return bytes !== undefined && Number.isFinite(bytes) ? `${(bytes / 1024 ** 3).toFixed(2)} GB` : "—";
}

export function adaptMemoryResult(result: MemoryResult, runId = result.run_id ?? ""): MemorySystemRow {
  const measurements = result.measurements;
  return {
    id: `${runId || "run"}:${result.target_id}`,
    runId: runId || "—",
    targetId: displayText(result.target_id),
    targetName: displayText(result.target_name),
    host: displayText(result.host),
    total: memorySize(measurements.total_gb, measurements.total_bytes),
    used: memorySize(measurements.used_gb, measurements.used_bytes),
    available: memorySize(measurements.available_gb, measurements.available_bytes),
    free: memorySize(measurements.free_gb, measurements.free_bytes),
    usedPercent: displayPercent(measurements.used_percent, 0),
    availablePercent: displayPercent(measurements.available_percent, 0),
    freePercent: displayPercent(measurements.free_percent, 0),
    status: result.status,
    statusLabel: systemsStatusLabel(result.status),
    completedAt: displayText(result.completed_at),
    duration: displayDurationNanos(result.duration_ms * 1_000_000),
    finding: firstFindingText(result.findings),
    partial: result.partial === true,
  };
}

export function memoryRows(snapshots: readonly MemoryRunSnapshot[]): MemorySystemRow[] {
  return snapshots
    .flatMap((snapshot) => snapshot.results.map((result) => ({ result, runId: result.run_id ?? snapshot.id, timestamp: stableTimestamp(result.completed_at ?? snapshot.completed_at ?? snapshot.started_at) })))
    .sort((left, right) => right.timestamp - left.timestamp || left.runId.localeCompare(right.runId) || left.result.target_id.localeCompare(right.result.target_id))
    .map(({ result, runId }) => adaptMemoryResult(result, runId));
}

export function memoryDetails(result: MemoryResult): SystemsDetailRow[] {
  return flattenDisplayDetails({
    measurements: result.measurements,
    evidence: result.evidence ?? {},
    findings: result.findings ?? [],
    collectionMethod: result.collection_method,
    errorCode: result.error_code,
  });
}
