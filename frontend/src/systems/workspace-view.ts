import type { HealthStatus } from "../operations/operations";
import { summarizeSystemRows, systemsSuiteFields, type SystemWorkspaceRow } from "./workspace";

export type SystemsSortKey = "targetName" | "status" | "address" | "completedAt";

export function hasMemoryEvidence(measurements: readonly { name?: string; value?: unknown }[]): boolean {
  return measurements.some((measurement) => {
    const name = (measurement.name ?? "").toLowerCase().replace(/[^a-z0-9]/g, "");
    if (!["total", "totalgb", "totalbytes"].includes(name)) return false;
    const value = measurement.value;
    const numeric = typeof value === "number" ? value : typeof value === "string" && value.trim() ? Number(value) : Number.NaN;
    return Number.isFinite(numeric) && numeric > 0;
  });
}

export function displaySystemTargetName(row: Pick<SystemWorkspaceRow, "checkerKey" | "targetName">): string {
  if (row.checkerKey !== "hardware.management") return row.targetName;
  const cleanName = row.targetName
    .replace(/^[\s.·•]+/, "")
    .replace(/^asset[\s:._·•#-]+/i, "")
    .replace(/^[\s.:_·•#-]+/, "")
    .trim();
  return cleanName || row.targetName;
}

export function compareSystemRows(left: SystemWorkspaceRow, right: SystemWorkspaceRow, key: SystemsSortKey): number {
  if (key === "status") {
    const order: Record<HealthStatus, number> = { OK: 0, UNKNOWN: 1, WARNING: 2, CRITICAL: 3 };
    return order[left.status] - order[right.status] || left.targetName.localeCompare(right.targetName);
  }
  if (key === "completedAt") return left.completedAt.localeCompare(right.completedAt);
  return String(left[key]).localeCompare(String(right[key]), undefined, { numeric: true, sensitivity: "base" });
}

export function formatMetricWithPercent(value?: string, percent?: string): string {
  const valueText = value && value !== "—" ? value.trim() : "";
  const percentText = percent && percent !== "—" ? percent.trim() : "";
  if (valueText && percentText) {
    const percentDisplay = percentText.endsWith("%") ? percentText : `${percentText}%`;
    return `${valueText} (${percentDisplay})`;
  }
  if (valueText) return valueText;
  if (percentText) return percentText.endsWith("%") ? percentText : `${percentText}%`;
  return "—";
}

export function formatMemoryPercent(value: unknown, unit = ""): string {
  if (typeof value === "number") return Number.isFinite(value) ? `${Math.round(value)}%` : "—";
  if (typeof value !== "string") return "—";
  const normalizedUnit = unit.trim().toLowerCase();
  const text = value.trim();
  const match = text.match(/^(-?\d+(?:\.\d+)?)\s*(?:%|percent)?$/i);
  if (!match || (normalizedUnit && normalizedUnit !== "%" && normalizedUnit !== "percent")) return "—";
  const numeric = Number(match[1]);
  return Number.isFinite(numeric) ? `${Math.round(numeric)}%` : "—";
}

export function formatHardwareAddress(value: string | undefined | null): string {
  const text = value?.trim();
  if (!text || text === "—") return "—";
  try {
    const url = new URL(/^[a-z][a-z0-9+.-]*:\/\//i.test(text) ? text : `https://${text}`);
    return url.hostname.replace(/^\[|\]$/g, "") || "—";
  } catch {
    return text.replace(/^[a-z][a-z0-9+.-]*:\/\//i, "").split(/[/?#]/, 1)[0].replace(/:\d+$/, "") || "—";
  }
}

export function formatMemoryCapacity(value: unknown, name = "", unit = ""): string {
  const numeric = typeof value === "number" ? value : typeof value === "string" ? Number(value) : Number.NaN;
  const normalizedName = name.trim().toLowerCase().replace(/[^a-z0-9]/g, "");
  const normalizedUnit = unit.trim().toLowerCase();
  const isBytes = normalizedName.endsWith("bytes") || normalizedUnit === "byte" || normalizedUnit === "bytes" || normalizedUnit === "b";
  const isGigabytes = normalizedName.endsWith("gb") || normalizedUnit === "gb" || normalizedUnit === "gib";

  if (isBytes && Number.isFinite(numeric)) return `${(numeric / 1024 ** 3).toFixed(2)} GB`;
  if (isGigabytes && Number.isFinite(numeric)) return `${numeric.toFixed(2)} GB`;
  if (typeof value === "string" && /\bGiB\b/i.test(value)) return value.replace(/\bGiB\b/gi, "GB");
  if (typeof value === "number" && Number.isFinite(value) && normalizedUnit === "gb") return `${value.toFixed(2)} GB`;
  return value === undefined || value === null || value === "" ? "—" : String(value);
}

export function getSuiteHealthLabel(checkerKey: string, rows: readonly SystemWorkspaceRow[]): string {
  const suiteRows = checkerKey === "all" ? rows : rows.filter((row) => row.checkerKey === checkerKey);
  const summary = summarizeSystemRows(suiteRows);
  if (summary.total === 0) return "ยังไม่มีผลลัพธ์";
  return summary.attention > 0 ? "ต้องติดตาม" : "ปกติ";
}

export function getSystemInspectorEntries(row: SystemWorkspaceRow): Array<{ label: string; value: string }> {
  const preferredKeys = systemsSuiteFields(row.checkerKey).map((field) => field.key);
  const remainingKeys = Object.keys(row.fields).filter((key) => !preferredKeys.includes(key));
  return [...preferredKeys, ...remainingKeys].map((key) => ({ label: systemsSuiteFields(row.checkerKey).find((field) => field.key === key)?.label ?? key, value: row.fields[key] ?? "—" }));
}
