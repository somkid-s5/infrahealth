import { normalizeStatus, statusLabel, type HealthStatus } from "../operations/operations";

export type SystemsHealthStatus = HealthStatus;

export type SystemsDetailRow = {
  path: string;
  label: string;
  value: string;
};

const secretKey = /(password|passwd|pwd|token|secret|authorization|cookie|private.?key|passphrase|credential|api.?key)/i;
const secretText = /(Bearer\s+[^\s,;]+|Basic\s+[A-Za-z0-9+/=]+|-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z0-9 ]*PRIVATE KEY-----)/gi;

export function normalizeSystemsStatus(value: unknown): SystemsHealthStatus {
  const normalized = String(value ?? "").trim().toUpperCase();
  if (normalized === "NORMAL") return "OK";
  return normalized === "FAULT" || normalized === "ERROR" ? "CRITICAL" : normalizeStatus(value);
}

export function systemsStatusLabel(value: unknown): string {
  return statusLabel(normalizeSystemsStatus(value));
}

export function displayText(value: unknown, fallback = "—"): string {
  if (value === undefined || value === null || value === "") return fallback;
  const text = typeof value === "string" ? value : String(value);
  const sanitized = text.replace(/[\u0000-\u001f\u007f]/g, " ").replace(secretText, "[REDACTED]").trim();
  return sanitized || fallback;
}

export function displayNumber(value: number | undefined | null, fallback = "—"): string {
  return value === undefined || value === null || !Number.isFinite(value) ? fallback : String(value);
}

export function displayPercent(value: number | undefined | null, digits = 1): string {
  return value === undefined || value === null || !Number.isFinite(value) ? "—" : `${value.toFixed(digits)}%`;
}

export function displayBytes(value: number | undefined | null): string {
  if (value === undefined || value === null || !Number.isFinite(value)) return "—";
  if (Math.abs(value) < 1024) return `${Math.round(value)} B`;
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let scaled = Math.abs(value);
  let unit = 0;
  while (scaled >= 1024 && unit < units.length - 1) {
    scaled /= 1024;
    unit += 1;
  }
  return `${value < 0 ? "-" : ""}${scaled.toFixed(2)} ${units[unit]}`;
}

export function displayDurationNanos(value: number | string | undefined | null): string {
  if (typeof value === "string") return displayText(value);
  if (value === undefined || value === null || !Number.isFinite(value)) return "—";
  if (value < 1_000) return `${Math.round(value)} ns`;
  if (value < 1_000_000) return `${(value / 1_000).toFixed(2)} µs`;
  if (value < 1_000_000_000) return `${(value / 1_000_000).toFixed(2)} ms`;
  return `${(value / 1_000_000_000).toFixed(2)} s`;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function labelForPath(path: string): string {
  const last = path.split(".").pop() ?? path;
  return last.replace(/\[(\d+)\]/g, " $1").replace(/[-_]/g, " ").replace(/\s+/g, " ").trim() || path;
}

function safeLeaf(value: unknown, key?: string): string {
  if (key && secretKey.test(key)) return "[REDACTED]";
  if (typeof value === "string") return displayText(value);
  if (typeof value === "number" || typeof value === "boolean" || typeof value === "bigint") return displayText(value);
  return displayText(value);
}

function visit(value: unknown, path: string, rows: SystemsDetailRow[], key?: string): void {
  if (key && secretKey.test(key)) {
    rows.push({ path, label: labelForPath(path), value: "[REDACTED]" });
    return;
  }
  if (Array.isArray(value)) {
    if (value.length === 0) rows.push({ path, label: labelForPath(path), value: "—" });
    value.forEach((item, index) => visit(item, `${path}[${index}]`, rows));
    return;
  }
  if (isRecord(value)) {
    const keys = Object.keys(value).sort((left, right) => left.localeCompare(right));
    if (keys.length === 0) rows.push({ path, label: labelForPath(path), value: "—" });
    keys.forEach((childKey) => {
      const childPath = path ? `${path}.${childKey}` : childKey;
      visit(value[childKey], childPath, rows, childKey);
    });
    return;
  }
  rows.push({ path, label: labelForPath(path), value: safeLeaf(value, key) });
}

export function flattenDisplayDetails(value: unknown, prefix = "details"): SystemsDetailRow[] {
  const rows: SystemsDetailRow[] = [];
  visit(value, prefix, rows);
  return rows;
}

export function firstFindingText(findings: readonly unknown[] | undefined): string {
  if (!findings) return "—";
  for (const finding of findings) {
    if (!isRecord(finding)) continue;
    const text = finding.title ?? finding.summary ?? finding.message ?? finding.detail;
    if (typeof text === "string" && text.trim()) return displayText(text);
  }
  return "—";
}

export function stableTimestamp(value: string | undefined): number {
  if (!value) return 0;
  const parsed = Date.parse(value);
  return Number.isNaN(parsed) ? 0 : parsed;
}
