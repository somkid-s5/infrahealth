import { componentLabel } from "../servicechecks/view-model";
import type { ServiceChecksResult, ServiceComponentResult, ServiceHealthStatus } from "../servicechecks/types";
import {
  displayDurationNanos,
  displayText,
  firstFindingText,
  flattenDisplayDetails,
  systemsStatusLabel,
  type SystemsDetailRow,
} from "./common";

export type ServiceChecksSystemRow = {
  id: string;
  component: string;
  address: string;
  status: ServiceHealthStatus;
  statusLabel: string;
  summary: string;
  duration: string;
  completedAt: string;
  finding: string;
  transportRisk: string;
  partial: boolean;
};

export function adaptServiceChecksComponent(component: ServiceComponentResult): ServiceChecksSystemRow {
  return {
    id: displayText(component.componentId),
    component: displayText(componentLabel(component)),
    address: displayText(component.targetAddress),
    status: component.status,
    statusLabel: systemsStatusLabel(component.status),
    summary: displayText(component.summary),
    duration: displayDurationNanos(Date.parse(component.completedAt) - Date.parse(component.startedAt)),
    completedAt: displayText(component.completedAt),
    finding: firstFindingText(component.findings),
    transportRisk: displayText(component.transportRisk?.warning),
    partial: component.partial,
  };
}

export function serviceChecksRows(result: ServiceChecksResult): ServiceChecksSystemRow[] {
  return result.components.map(adaptServiceChecksComponent);
}

export function serviceChecksDetails(component: ServiceComponentResult): SystemsDetailRow[] {
  return flattenDisplayDetails({
    measurements: component.measurements ?? {},
    evidence: component.evidence ?? [],
    findings: component.findings ?? [],
    transportRisk: component.transportRisk ?? {},
    collectionMethod: component.collectionMethod,
    errorCode: component.errorCode,
  });
}

export function serviceChecksResultDetails(result: ServiceChecksResult): SystemsDetailRow[] {
  return flattenDisplayDetails({
    status: result.status,
    summary: result.summary,
    collectionMethod: result.collectionMethod,
    partial: result.partial,
    components: result.components.map((component) => ({
      id: component.componentId,
      status: component.status,
      summary: component.summary,
    })),
  });
}
