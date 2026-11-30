import type { OracleResult, OracleHealthStatus } from "../oracle/types";
import {
  displayDurationNanos,
  displayNumber,
  displayPercent,
  displayText,
  firstFindingText,
  flattenDisplayDetails,
  systemsStatusLabel,
  type SystemsDetailRow,
} from "./common";

export type PersistedOracleSummary = {
  measurements?: readonly { name?: string; value?: unknown }[];
  evidence?: readonly { label?: string; value?: string }[];
  findings?: readonly { code?: string; severity?: string }[];
};

export type OracleWorkspaceSummaryFields = {
  listener: string;
  databaseState: string;
  openMode: string;
  tablespaceMax: string;
  tablespaceWarnings: string;
  fra: string;
  passwordWarnings: string;
  diskMax: string;
  diskWarnings: string;
};

const unavailable = "—";

function record(value: unknown): Record<string, unknown> | undefined {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? value as Record<string, unknown>
    : undefined;
}

function records(value: unknown): Record<string, unknown>[] | undefined {
  if (!Array.isArray(value)) return undefined;
  return value.flatMap((item) => {
    const itemRecord = record(item);
    return itemRecord ? [itemRecord] : [];
  });
}

function finiteNumber(value: unknown): number | undefined {
  if (typeof value === "number" && Number.isFinite(value)) return value;
  if (typeof value === "string" && value.trim() !== "") {
    const parsed = Number(value);
    if (Number.isFinite(parsed)) return parsed;
  }
  return undefined;
}

function maximumPercent(items: readonly Record<string, unknown>[] | undefined): string {
  if (!items || items.length === 0) return unavailable;
  const values = items.map((item) => finiteNumber(item.usedPercent)).filter((value): value is number => value !== undefined);
  return values.length === 0 ? unavailable : displayPercent(Math.max(...values));
}

function evidenceAvailable(evidence: PersistedOracleSummary["evidence"], prefixes: readonly string[]): boolean {
  return (evidence ?? []).some((item) => prefixes.some((prefix) => (item.label ?? "").toLowerCase().startsWith(prefix)));
}

function findingCount(findings: PersistedOracleSummary["findings"], code: string): number {
  return (findings ?? []).filter((item) => item.code === code).length;
}

function availableCount(available: boolean, count: number): string {
  return available ? String(count) : unavailable;
}

/**
 * Oracle's worker bridge stores its checker-specific measurements as one
 * nested `oracle` measurement. Convert that persisted envelope into the
 * compact facts needed by the Systems table without exposing account names.
 */
export function oracleWorkspaceSummary(result: PersistedOracleSummary): OracleWorkspaceSummaryFields {
  const payload = record((result.measurements ?? []).find((item) => item.name?.trim().toLowerCase() === "oracle")?.value);
  const database = record(payload?.database);
  const tablespaces = records(payload?.tablespaces);
  const fra = record(payload?.fra);
  const accounts = records(payload?.accounts);
  const filesystems = records(payload?.filesystems);
  const evidence = result.evidence ?? [];
  const listenerEvidence = evidence.find((item) => (item.label ?? "").toLowerCase() === "listener:tcp");
  let listener = unavailable;
  if (listenerEvidence) {
    const state = (listenerEvidence.value ?? "").toLowerCase();
    listener = /unreachable|failed|error|false/.test(state)
      ? "FAIL"
      : /reachable|success|listening|true|\bok\b/.test(state)
        ? "OK"
        : "UNKNOWN";
  }

  const tablespacesAvailable = Boolean(tablespaces && (tablespaces.length > 0 || evidenceAvailable(evidence, ["database:tablespaces"])));
  const accountsAvailable = Boolean(accounts && (accounts.length > 0 || evidenceAvailable(evidence, ["database:accounts"])));
  const filesystemsAvailable = Boolean(filesystems && (filesystems.length > 0 || evidenceAvailable(evidence, ["ssh:filesystem-usage"])));
  const fraPercent = finiteNumber(fra?.usedPercent);

  return {
    listener,
    databaseState: displayText(database?.databaseState),
    openMode: displayText(database?.openMode),
    tablespaceMax: maximumPercent(tablespaces),
    tablespaceWarnings: availableCount(tablespacesAvailable, findingCount(result.findings, "tablespace.usage")),
    fra: fraPercent === undefined ? unavailable : displayPercent(fraPercent),
    passwordWarnings: availableCount(accountsAvailable, findingCount(result.findings, "account.password")),
    diskMax: maximumPercent(filesystems),
    diskWarnings: availableCount(filesystemsAvailable, findingCount(result.findings, "filesystem.usage")),
  };
}

export type OracleSystemRow = {
  id: string;
  target: string;
  address: string;
  listener: string;
  database: string;
  openMode: string;
  tablespaces: string;
  fra: string;
  accounts: string;
  disks: string;
  status: OracleHealthStatus;
  statusLabel: string;
  completedAt: string;
  duration: string;
  finding: string;
  partial: boolean;
};

const collectedCount = (count: number, label: string): string => `${count} ${label}${count === 1 ? "" : "s"} collected`;

export function adaptOracleResult(result: OracleResult): OracleSystemRow {
  const database = result.measurements.database;
  const fra = result.measurements.fra;
  const filesystems = result.measurements.filesystems;
  return {
    id: displayText(result.target.id),
    target: displayText(result.target.name || result.target.id),
    address: `${displayText(result.target.host)}:${displayNumber(result.target.port)}`,
    listener: result.collection.listener ? "Collected" : "Not collected",
    database: displayText(database?.databaseStatus ?? database?.databaseState),
    openMode: displayText(database?.openMode),
    tablespaces: collectedCount(result.measurements.tablespaces.length, "tablespace"),
    fra: fra ? `${displayPercent(fra.usedPercent)} used` : "—",
    accounts: collectedCount(result.measurements.accounts.length, "account"),
    disks: collectedCount(filesystems.length, "filesystem"),
    status: result.status,
    statusLabel: systemsStatusLabel(result.status),
    completedAt: displayText(result.completedAt),
    duration: displayDurationNanos(result.duration),
    finding: firstFindingText(result.findings),
    partial: result.partial,
  };
}

export function oracleRows(results: readonly OracleResult[]): OracleSystemRow[] {
  return results.map(adaptOracleResult);
}

export function oracleDetails(result: OracleResult): SystemsDetailRow[] {
  return flattenDisplayDetails({
    target: result.target,
    collection: result.collection,
    measurements: result.measurements,
    findings: result.findings,
    diagnostics: result.diagnostics,
    evidence: result.evidence,
    partial: result.partial,
  });
}
