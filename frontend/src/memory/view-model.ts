import type {
  MemoryHistoryRow,
  MemoryIssue,
  MemoryResult,
  MemoryRunSnapshot,
  MemoryStatus,
} from "./types";

const statusLabels: Record<MemoryStatus, string> = {
  OK: "Healthy",
  WARNING: "Warning",
  CRITICAL: "Critical",
  UNKNOWN: "Unknown",
};

const statusRank: Record<MemoryStatus, number> = {
  OK: 1,
  UNKNOWN: 2,
  WARNING: 3,
  CRITICAL: 4,
};

export function normalizeMemoryStatus(value: string | null | undefined): MemoryStatus {
  switch ((value ?? "").trim().toUpperCase()) {
    case "OK":
    case "HEALTHY":
      return "OK";
    case "WARNING":
    case "WARN":
      return "WARNING";
    case "CRITICAL":
    case "CRIT":
      return "CRITICAL";
    default:
      return "UNKNOWN";
  }
}

export function statusLabel(status: string | null | undefined): string {
  return statusLabels[normalizeMemoryStatus(status)];
}

export function statusClass(status: string | null | undefined): string {
  return normalizeMemoryStatus(status).toLowerCase();
}

export function isMemoryIssue(status: string | null | undefined): boolean {
  return normalizeMemoryStatus(status) !== "OK";
}

export function formatMemoryGB(value: number | null | undefined): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return "—";
  return `${value.toFixed(2)} GB`;
}

export function formatPercent(value: number | null | undefined): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return "—";
  return `${Math.round(value)}%`;
}

export function formatDuration(durationMs: number | null | undefined): string {
  if (durationMs === null || durationMs === undefined || !Number.isFinite(durationMs) || durationMs < 0) return "—";
  if (durationMs < 1000) return `${Math.round(durationMs)} ms`;
  const seconds = durationMs / 1000;
  if (seconds < 60) return `${seconds.toFixed(1)} s`;
  const minutes = Math.floor(seconds / 60);
  return `${minutes}m ${Math.round(seconds % 60)}s`;
}

export function formatTimestamp(value: string | null | undefined): string {
  if (!value) return "—";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "—";
  return date.toLocaleString();
}

export function historyRows(snapshots: readonly MemoryRunSnapshot[]): MemoryHistoryRow[] {
  return [...snapshots]
    .sort((left, right) => timestamp(right) - timestamp(left) || right.id.localeCompare(left.id))
    .map((snapshot) => ({
      id: snapshot.id,
      scope: snapshot.scope,
      status: normalizeMemoryStatus(snapshot.status),
      completed_at: snapshot.completed_at,
      result_count: snapshot.results.length,
      issue_count: snapshot.results.filter((result) => isMemoryIssue(result.status)).length,
      duration_ms: snapshot.duration_ms,
    }));
}

export function latestMemoryIssues(snapshots: readonly MemoryRunSnapshot[]): MemoryIssue[] {
  const latest = new Map<string, MemoryResult>();
  const ordered = [...snapshots].sort((left, right) => timestamp(left) - timestamp(right) || left.id.localeCompare(right.id));
  for (const snapshot of ordered) {
    for (const result of snapshot.results) {
      const key = result.target_id || `${result.target_name}\u0000${result.host ?? ""}`;
      latest.set(key, result);
    }
  }
  return [...latest.values()]
    .filter((result) => isMemoryIssue(result.status))
    .map((result) => ({
      target_id: result.target_id,
      target_name: result.target_name,
      host: result.host,
      status: normalizeMemoryStatus(result.status) as Exclude<MemoryStatus, "OK">,
      summary: result.summary,
      findings: result.findings,
      measurements: result.measurements,
      run_id: result.run_id,
      completed_at: result.completed_at,
    }))
    .sort((left, right) => statusRank[right.status] - statusRank[left.status] || left.target_name.localeCompare(right.target_name));
}

export function resultFinding(result: MemoryResult): string {
  return result.findings?.find((finding) => finding.message.trim())?.message ?? "—";
}

export function memoryMetrics(result: MemoryResult): Array<{ label: string; value: string }> {
  return [
    { label: "Total memory", value: formatMemoryGB(result.measurements.total_gb) },
    { label: "Used memory", value: `${formatMemoryGB(result.measurements.used_gb)} (${formatPercent(result.measurements.used_percent)})` },
    { label: "Available memory", value: `${formatMemoryGB(result.measurements.available_gb)} (${formatPercent(result.measurements.available_percent)})` },
    { label: "Free memory", value: `${formatMemoryGB(result.measurements.free_gb)} (${formatPercent(result.measurements.free_percent)})` },
  ];
}

function timestamp(snapshot: MemoryRunSnapshot): number {
  const parsed = Date.parse(snapshot.completed_at ?? snapshot.started_at ?? "");
  return Number.isNaN(parsed) ? 0 : parsed;
}
