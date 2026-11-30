import {
  normalizeStatus,
  operationStateText,
  type HealthStatus,
  type OperationState,
} from "../operations/operations";
import type { ServiceState } from "../shell/service";
import { operationDetailTh, operationLabelTh, statusLabelTh } from "./locale";

export type UiTone = "neutral" | "info" | "positive" | "warning" | "critical";

export type HealthStatusMetadata = {
  status: HealthStatus;
  label: string;
  tone: UiTone;
  rank: number;
  isIssue: boolean;
};

const healthMetadata: Record<HealthStatus, Omit<HealthStatusMetadata, "status">> = {
  OK: { label: "ปกติ", tone: "positive", rank: 0, isIssue: false },
  WARNING: { label: "เฝ้าระวัง", tone: "warning", rank: 2, isIssue: true },
  CRITICAL: { label: "วิกฤต", tone: "critical", rank: 3, isIssue: true },
  UNKNOWN: { label: "ไม่ทราบสถานะ", tone: "neutral", rank: 1, isIssue: true },
};

export function getHealthStatusMetadata(value: unknown): HealthStatusMetadata {
  const status = normalizeStatus(value);
  return { status, ...healthMetadata[status] };
}

export type HealthStatusTone = "neutral" | "positive" | "warning" | "critical";

export function healthStatusTone(value: unknown): HealthStatusTone {
  const tone = getHealthStatusMetadata(value).tone;
  return tone === "info" ? "neutral" : tone;
}

export function healthStatusLabel(value: unknown): string {
  return statusLabelTh(String(value ?? ""));
}

export function isHealthIssue(value: unknown): boolean {
  return getHealthStatusMetadata(value).isIssue;
}

export type OperationStatusMetadata = {
  state: OperationState;
  label: string;
  detail: string;
  tone: UiTone;
  active: boolean;
  terminal: boolean;
};

const operationTones: Record<OperationState, UiTone> = {
  idle: "neutral",
  running: "info",
  cancelling: "warning",
  timeout: "warning",
  cancelled: "warning",
  "capability-error": "warning",
  success: "positive",
  failure: "critical",
};

export function getOperationStatusMetadata(state: OperationState): OperationStatusMetadata {
  const text = operationStateText(state);
  return {
    ...text,
    label: operationLabelTh(text.label),
    detail: operationDetailTh(text.label, text.detail),
    tone: operationTones[state],
    active: state === "running" || state === "cancelling",
    terminal: state !== "idle" && state !== "running" && state !== "cancelling",
  };
}

export type ServiceStateMetadata = {
  state: ServiceState;
  label: string;
  tone: UiTone;
  terminal: boolean;
};

const serviceMetadata: Record<ServiceState, Omit<ServiceStateMetadata, "state">> = {
  loading: { label: "กำลังโหลด", tone: "info", terminal: false },
  ready: { label: "พร้อมใช้งาน", tone: "neutral", terminal: true },
  partial: { label: "ผลลัพธ์บางส่วน", tone: "warning", terminal: true },
  timeout: { label: "หมดเวลา", tone: "warning", terminal: true },
  cancelled: { label: "ยกเลิกแล้ว", tone: "warning", terminal: true },
  "capability-error": { label: "ความสามารถไม่พร้อม", tone: "warning", terminal: true },
  success: { label: "สำเร็จ", tone: "positive", terminal: true },
  failure: { label: "ล้มเหลว", tone: "critical", terminal: true },
};

export function getServiceStateMetadata(state: ServiceState): ServiceStateMetadata {
  return { state, ...serviceMetadata[state] };
}
