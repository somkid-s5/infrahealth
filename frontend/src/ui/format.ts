import type { ProgressView } from "../operations/operations";
import { getHealthStatusMetadata } from "./status";

export function formatCount(value: number | null | undefined, empty = "—"): string {
  return typeof value === "number" && Number.isFinite(value) ? new Intl.NumberFormat("th-TH").format(value) : empty;
}

export function formatPercent(value: number | null | undefined, digits = 0, empty = "—"): string {
  if (typeof value !== "number" || !Number.isFinite(value)) return empty;
  const bounded = Math.min(100, Math.max(0, value));
  return `${bounded.toFixed(Math.max(0, digits))}%`;
}

export function formatDuration(durationMillis: number | null | undefined, empty = "—"): string {
  if (typeof durationMillis !== "number" || !Number.isFinite(durationMillis) || durationMillis < 0) return empty;
  if (durationMillis < 1000) return `${Math.round(durationMillis)} ms`;
  const seconds = durationMillis / 1000;
  if (seconds < 60) return `${seconds.toFixed(seconds < 10 ? 1 : 0)} s`;
  const minutes = Math.floor(seconds / 60);
  const remainder = Math.round(seconds % 60);
  return `${minutes}m ${String(remainder).padStart(2, "0")}s`;
}

export type ProgressDisplay = {
  completed: string;
  total: string;
  percent: string;
  label: string;
};

export function formatProgress(progress: Pick<ProgressView, "completed" | "total" | "percent">): ProgressDisplay {
  const completed = Math.max(0, Math.floor(progress.completed));
  const total = Math.max(0, Math.floor(progress.total));
  const percent = total === 0 ? 0 : Math.min(100, Math.max(0, progress.percent));
  return {
    completed: formatCount(completed),
    total: formatCount(total),
    percent: formatPercent(percent),
    label: `${formatCount(completed)} จาก ${formatCount(total)} เสร็จแล้ว`,
  };
}

export function formatRelativeTime(value?: string, now = Date.now()): string {
  if (!value) return "ไม่มีข้อมูลเวลา";
  const timestamp = Date.parse(value);
  if (!Number.isFinite(timestamp)) return "ไม่ทราบเวลา";
  const deltaSeconds = Math.round((timestamp - now) / 1000);
  const absolute = Math.abs(deltaSeconds);
  if (absolute < 45) return "เมื่อสักครู่นี้";
  if (absolute < 3600) return deltaSeconds < 0 ? `เมื่อ ${Math.round(absolute / 60)} นาทีที่แล้ว` : `อีก ${Math.round(absolute / 60)} นาที`;
  if (absolute < 86400) return deltaSeconds < 0 ? `เมื่อ ${Math.round(absolute / 3600)} ชั่วโมงที่แล้ว` : `อีก ${Math.round(absolute / 3600)} ชั่วโมง`;
  if (absolute < 2592000) return deltaSeconds < 0 ? `เมื่อ ${Math.round(absolute / 86400)} วันที่แล้ว` : `อีก ${Math.round(absolute / 86400)} วัน`;
  return new Intl.DateTimeFormat("th-TH-u-ca-gregory", { dateStyle: "medium", timeStyle: "short" }).format(timestamp);
}

export function formatHealthStatus(value: unknown): string {
  return getHealthStatusMetadata(value).label;
}
