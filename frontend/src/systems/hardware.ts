import type { HardwareResult, HealthStatus } from "../hardware/types";
import { formatHardwareAddress } from "./workspace-view";
import {
  displayDurationNanos,
  displayNumber,
  displayText,
  firstFindingText,
  flattenDisplayDetails,
  systemsStatusLabel,
  type SystemsDetailRow,
} from "./common";

export type HardwareSystemRow = {
  id: string;
  vendor: string;
  model: string;
  platform: string;
  address: string;
  method: string;
  reachability: string;
  components: string;
  firmware: string;
  evidence: string;
  status: HealthStatus;
  statusLabel: string;
  completedAt: string;
  duration: string;
  finding: string;
  partial: boolean;
};

function reachabilityLabel(result: HardwareResult): string {
  if (result.failure?.kind === "timeout" || result.failure?.kind === "transport" || result.failure?.kind === "cancelled") return "Unavailable";
  if (result.collection.authenticated) return "Authenticated";
  if (result.collection.endpoint_count > 0) return "Collected";
  return "Unknown";
}

export function adaptHardwareResult(result: HardwareResult): HardwareSystemRow {
  return {
    id: displayText(result.target_id),
    vendor: displayText(result.vendor),
    model: displayText(result.model),
    platform: displayText(result.platform),
    address: formatHardwareAddress(result.address),
    method: displayText(result.collection.method),
    reachability: reachabilityLabel(result),
    components: displayNumber(result.components.length, "0"),
    firmware: displayNumber(result.firmware.length, "0"),
    evidence: displayNumber(result.evidence.length, "0"),
    status: result.status,
    statusLabel: systemsStatusLabel(result.status),
    completedAt: displayText(result.completed_at),
    duration: displayDurationNanos(result.duration_ns),
    finding: firstFindingText(result.findings),
    partial: result.partial,
  };
}

export function hardwareRows(results: readonly HardwareResult[]): HardwareSystemRow[] {
  return results.map(adaptHardwareResult);
}

export function hardwareDetails(result: HardwareResult): SystemsDetailRow[] {
  return flattenDisplayDetails({
	coverage: result.coverage,
	coverageNotice: result.coverage ? undefined : "ผลจากตัวตรวจรุ่นเดิม ต้องรันใหม่เพื่อยืนยันความครบถ้วน",
    collection: result.collection,
    inventory: result.inventory,
    components: result.components,
    firmware: result.firmware,
    evidence: result.evidence,
    findings: result.findings,
    missing: result.missing,
    unsupported: result.unsupported,
    failure: result.failure,
  });
}
