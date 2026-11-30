import { appendProgress, emptyProgressAccumulator, progressFromAccumulator } from "./progress";
export { appendProgress, emptyProgressAccumulator, progressFromAccumulator } from "./progress";
export type { ProgressAccumulator, ProgressPayload, ProgressView } from "./progress";
import type { ProgressPayload, ProgressView } from "./progress";

export type HealthStatus = "OK" | "WARNING" | "CRITICAL" | "UNKNOWN";
export type RunState = "QUEUED" | "RUNNING" | "PERSISTING" | "COMPLETED" | "CANCELLED" | "FAILED" | "INTERRUPTED";

export type ResultPayload = {
  schemaVersion?: number;
  checkerVersion?: string;
  runID: string;
  targetID: string;
  checkerKey: string;
  status: string;
  startedAt?: string;
  completedAt?: string;
  durationMillis?: number;
  summary?: string;
  findings?: Array<{ code?: string; title?: string; detail?: string; severity?: string; context?: FindingContext }>;
  measurements?: Array<{ name?: string; value?: unknown; unit?: string }>;
  evidence?: Array<{ label?: string; value?: string }>;
  collectionMethod?: string;
  partial?: boolean;
};

export type FindingContext = {
  actual?: unknown;
  threshold?: unknown;
  unit?: string;
  comparison?: string;
};

export type TargetPayload = {
  id: string;
  name: string;
  checkerKey: string;
  endpoint: string;
  enabled?: boolean;
  configuration?: Record<string, string>;
  transport?: Record<string, unknown>;
};

export type RunSnapshotPayload = {
  run: {
    id: string;
    scope: "TARGET" | "CHECKER" | "ALL";
    state: RunState;
    startedAt?: string;
    completedAt?: string;
    overallStatus: string;
    targetIDs?: string[];
  };
  targets: TargetPayload[];
  results: ResultPayload[];
};

export type HistoryRow = {
  runID: string;
  scope: RunSnapshotPayload["run"]["scope"];
  state: RunState;
  overallStatus: HealthStatus;
  startedAt?: string;
  completedAt?: string;
  durationMillis: number;
  targetCount: number;
  resultCount: number;
  partial: boolean;
  counts: { ok: number; warning: number; critical: number; unknown: number };
  results: Array<{
    targetID: string;
    targetName: string;
    checkerKey: string;
    status: HealthStatus;
    summary: string;
    transportWarning?: string;
    startedAt?: string;
    completedAt?: string;
    durationMillis: number;
    partial: boolean;
  }>;
};

export type ActiveIssue = {
  targetID: string;
  targetName: string;
  checkerKey: string;
  runID: string;
  status: Exclude<HealthStatus, "OK">;
  summary: string;
  finding?: string;
  findingCode?: string;
  findingContext?: FindingContext;
  occurredAt?: string;
  partial: boolean;
};

export type ActivityEvent = {
  id: string;
  kind: string;
  title: string;
  detail?: string;
  runID?: string;
  targetID?: string;
  at: string;
};

export type OperationState =
  | "idle"
  | "running"
  | "cancelling"
  | "timeout"
  | "cancelled"
  | "capability-error"
  | "success"
  | "failure";

type OperationText = {
  state: OperationState;
  label: string;
  detail: string;
};

const operationText: Record<OperationState, OperationText> = {
  idle: { state: "idle", label: "Ready", detail: "No operation is running." },
  running: { state: "running", label: "Running", detail: "The worker is collecting evidence." },
  cancelling: { state: "cancelling", label: "Cancelling", detail: "Cancellation was requested; unfinished Targets will be UNKNOWN." },
  timeout: { state: "timeout", label: "Timed out", detail: "The operation reached its time limit. Unfinished work is UNKNOWN." },
  cancelled: { state: "cancelled", label: "Cancelled", detail: "The operation was cancelled. Unfinished work is UNKNOWN." },
  "capability-error": { state: "capability-error", label: "Capability error", detail: "The host could not establish a required capability." },
  success: { state: "success", label: "Success", detail: "The operation completed and its result is available." },
  failure: { state: "failure", label: "Failed", detail: "The operation could not complete." },
};

const timeoutText = /\b(timeout|timed[ -]?out|deadline)\b/i;
const capabilityText = /\b(capability|unsupported|not configured|not available|permission|credential|module|domain joined|transport)\b/i;

export function operationStateText(state: OperationState): OperationText {
  return operationText[state];
}

export function classifyError(error: unknown): Exclude<OperationState, "idle" | "running" | "cancelling" | "success"> {
  const message = error instanceof Error ? error.message : String(error ?? "");
  if (timeoutText.test(message)) return "timeout";
  if (capabilityText.test(message)) return "capability-error";
  if (/\bcancel(?:led|lation)?\b/i.test(message)) return "cancelled";
  return "failure";
}

export function classifyConnectionResult(result: { status?: unknown; summary?: string; capabilityCode?: string }): Exclude<OperationState, "idle" | "running" | "cancelling" | "cancelled" | "success"> | "success" {
  if (normalizeStatus(result.status) === "OK") return "success";
  if (timeoutText.test(result.summary ?? "")) return "timeout";
  if (result.capabilityCode || capabilityText.test(result.summary ?? "") || normalizeStatus(result.status) === "UNKNOWN") return "capability-error";
  return "failure";
}

export function classifyRunSnapshot(snapshot: RunSnapshotPayload): Exclude<OperationState, "idle" | "cancelling"> {
  const text = snapshot.results.map((result) => result.summary ?? "").join(" ");
  if (snapshot.run.state === "CANCELLED") return "cancelled";
  if (timeoutText.test(text)) return "timeout";
  if (capabilityText.test(text) && snapshot.results.some((result) => normalizeStatus(result.status) === "UNKNOWN")) return "capability-error";
  if (snapshot.run.state === "FAILED" || snapshot.run.state === "INTERRUPTED") return "failure";
  if (snapshot.run.state === "COMPLETED") return "success";
  return "running";
}

const severity: Record<HealthStatus, number> = { OK: 0, UNKNOWN: 1, WARNING: 2, CRITICAL: 3 };

export function normalizeStatus(value: unknown): HealthStatus {
  switch (String(value ?? "").trim().toUpperCase()) {
    case "OK":
    case "HEALTHY":
    case "PASS":
    case "PASSED":
      return "OK";
    case "WARNING":
    case "WARN":
    case "DEGRADED":
      return "WARNING";
    case "CRITICAL":
    case "CRIT":
    case "FAIL":
    case "FAILED":
      return "CRITICAL";
    default:
      return "UNKNOWN";
  }
}

export function statusLabel(status: unknown): string {
  const normalized = normalizeStatus(status);
  return ({ OK: "ปกติ", WARNING: "เฝ้าระวัง", CRITICAL: "วิกฤต", UNKNOWN: "ไม่ทราบสถานะ" } as Record<HealthStatus, string>)[normalized];
}

export function aggregateStatus(statuses: readonly unknown[]): HealthStatus {
  return statuses.reduce<HealthStatus>((worst, status) => {
    const next = normalizeStatus(status);
    return severity[next] > severity[worst] ? next : worst;
  }, "OK");
}

export function reduceProgress(events: readonly ProgressPayload[]): ProgressView {
  let accumulator = emptyProgressAccumulator();
  for (const event of events) {
    accumulator = appendProgress(accumulator, event);
  }
  return progressFromAccumulator(accumulator);
}

export function isRunControlDisabled(targetID: string | undefined, activeTargetIDs: readonly string[], activeRun: boolean, scope: "TARGET" | "CHECKER" | "ALL"): boolean {
  if (scope === "ALL" && activeRun) return true;
  if (scope !== "TARGET" && activeRun) return true;
  return targetID !== undefined && activeTargetIDs.includes(targetID);
}

export function mapHistorySnapshots(snapshots: readonly RunSnapshotPayload[], targetID?: string, checkerKey?: string): HistoryRow[] {
  return [...snapshots]
    .sort((left, right) => `${right.run.startedAt ?? ""}:${right.run.id}`.localeCompare(`${left.run.startedAt ?? ""}:${left.run.id}`))
    .map((snapshot) => mapHistorySnapshot(snapshot, targetID, checkerKey))
    .filter((row): row is HistoryRow => row !== undefined);
}

export function mapHistorySnapshot(snapshot: RunSnapshotPayload, targetID?: string, checkerKey?: string): HistoryRow | undefined {
  const targetByID = new Map(snapshot.targets.map((target) => [target.id, target]));
  const results = snapshot.results
    .filter((result) => (targetID === undefined || result.targetID === targetID) && (checkerKey === undefined || result.checkerKey === checkerKey))
    .sort((left, right) => `${left.checkerKey}:${left.targetID}`.localeCompare(`${right.checkerKey}:${right.targetID}`));
  if ((targetID !== undefined || checkerKey !== undefined) && results.length === 0) return undefined;
  const statuses = results.map((result) => normalizeStatus(result.status));
  const counts = { ok: 0, warning: 0, critical: 0, unknown: 0 };
  for (const status of statuses) counts[status.toLowerCase() as keyof typeof counts] += 1;
  const mappedResults = results.map((result) => ({
    targetID: result.targetID,
    targetName: targetByID.get(result.targetID)?.name ?? result.targetID,
    checkerKey: result.checkerKey,
    status: normalizeStatus(result.status),
    summary: result.summary ?? "No summary provided",
    startedAt: result.startedAt,
    completedAt: result.completedAt,
    durationMillis: result.durationMillis ?? 0,
    partial: result.partial === true,
  }));
  return {
    runID: snapshot.run.id,
    scope: snapshot.run.scope,
    state: snapshot.run.state,
    overallStatus: aggregateStatus(statuses.length > 0 ? statuses : [snapshot.run.overallStatus]),
    startedAt: snapshot.run.startedAt,
    completedAt: snapshot.run.completedAt,
    durationMillis: elapsed(snapshot.run.startedAt, snapshot.run.completedAt),
    targetCount: targetID === undefined && checkerKey === undefined ? snapshot.targets.length : new Set(results.map((result) => result.targetID)).size,
    resultCount: mappedResults.length,
    partial: mappedResults.some((result) => result.partial),
    counts,
    results: mappedResults,
  };
}

export function mapActiveIssues(snapshots: readonly RunSnapshotPayload[]): ActiveIssue[] {
  const targetByID = new Map<string, TargetPayload>();
  const latest = new Map<string, { result: ResultPayload; snapshot: RunSnapshotPayload; at: string | undefined }>();
  for (const snapshot of snapshots) {
    for (const target of snapshot.targets) targetByID.set(target.id, target);
    if (["QUEUED", "RUNNING", "PERSISTING"].includes(snapshot.run.state)) continue;
    for (const result of snapshot.results) {
      const at = result.completedAt ?? snapshot.run.completedAt ?? result.startedAt ?? snapshot.run.startedAt;
      const previous = latest.get(result.targetID);
      if (!previous || compareDates(at, previous.at) > 0 || (compareDates(at, previous.at) === 0 && snapshot.run.id > previous.snapshot.run.id)) {
        latest.set(result.targetID, { result, snapshot, at });
      }
    }
  }
  return [...latest.values()]
    .map(({ result, snapshot, at }) => ({ result, snapshot, at, status: normalizeStatus(result.status) }))
    .filter((item): item is { result: ResultPayload; snapshot: RunSnapshotPayload; at: string | undefined; status: Exclude<HealthStatus, "OK"> } => item.status !== "OK")
    .map(({ result, snapshot, at, status }) => ({
      targetID: result.targetID,
      targetName: targetByID.get(result.targetID)?.name ?? result.targetID,
      checkerKey: result.checkerKey,
      runID: snapshot.run.id,
      status,
      summary: result.summary ?? "No summary provided",
      finding: result.findings?.[0]?.detail ?? result.findings?.[0]?.title,
      findingCode: result.findings?.[0]?.code,
      findingContext: result.findings?.[0]?.context,
      occurredAt: at,
      partial: result.partial === true,
    }))
    .sort((left, right) => severity[right.status] - severity[left.status] || left.targetID.localeCompare(right.targetID));
}

export function mapActivityEvents(events: readonly ActivityEvent[]): ActivityEvent[] {
  return [...events]
    .map((event) => safeValue(event) as ActivityEvent)
    .sort((left, right) => `${right.at}:${right.id}`.localeCompare(`${left.at}:${left.id}`));
}

export function mapExport(snapshot: RunSnapshotPayload, generatedAt: string): Record<string, unknown> {
  const targetByID = new Map(snapshot.targets.map((target) => [target.id, target]));
  return safeValue({
    schemaVersion: 1,
    reportType: "morning-run",
    generatedAt,
    run: {
      id: snapshot.run.id,
      scope: snapshot.run.scope,
      state: snapshot.run.state,
      overallStatus: normalizeStatus(snapshot.run.overallStatus),
      startedAt: snapshot.run.startedAt,
      completedAt: snapshot.run.completedAt,
      targetCount: snapshot.targets.length,
      resultCount: snapshot.results.length,
    },
    results: snapshot.results
      .slice()
      .sort((left, right) => `${left.checkerKey}:${left.targetID}`.localeCompare(`${right.checkerKey}:${right.targetID}`))
      .map((result) => ({
        schemaVersion: result.schemaVersion ?? 1,
        checkerVersion: result.checkerVersion ?? "1",
        runID: result.runID,
        targetID: result.targetID,
        targetName: targetByID.get(result.targetID)?.name ?? result.targetID,
        endpoint: targetByID.get(result.targetID)?.endpoint,
        checkerKey: result.checkerKey,
        status: normalizeStatus(result.status),
        startedAt: result.startedAt,
        completedAt: result.completedAt,
        durationMillis: result.durationMillis ?? 0,
        summary: result.summary ?? "No summary provided",
        findings: result.findings ?? [],
        measurements: result.measurements ?? [],
        evidence: result.evidence ?? [],
        collectionMethod: result.collectionMethod,
        partial: result.partial === true,
        checkerPayload: { version: result.checkerVersion ?? "1", data: { measurements: result.measurements ?? [], evidence: result.evidence ?? [] } },
      })),
  }) as Record<string, unknown>;
}

function elapsed(startedAt?: string, completedAt?: string): number {
  if (!startedAt || !completedAt) return 0;
  const value = Date.parse(completedAt) - Date.parse(startedAt);
  return Number.isFinite(value) && value >= 0 ? value : 0;
}

function compareDates(left?: string, right?: string): number {
  const leftTime = left ? Date.parse(left) : 0;
  const rightTime = right ? Date.parse(right) : 0;
  return leftTime === rightTime ? 0 : leftTime > rightTime ? 1 : -1;
}

const secretKey = /(password|passwd|pwd|token|secret|authorization|cookie|private.?key|passphrase|credential|api.?key)/i;
const secretText = /(Bearer\s+[^\s,;]+|Basic\s+[A-Za-z0-9+/=]+|-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z0-9 ]*PRIVATE KEY-----)/gi;

function safeValue(value: unknown): unknown {
  if (typeof value === "string") return value.replace(secretText, "[REDACTED]");
  if (Array.isArray(value)) return value.map((item) => safeValue(item));
  if (value && typeof value === "object") {
    return Object.fromEntries(Object.entries(value).map(([key, nested]) => [key, secretKey.test(key) ? "[REDACTED]" : safeValue(nested)]));
  }
  return value;
}
