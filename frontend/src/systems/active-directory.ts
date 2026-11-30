import { buildControllerDetailRows } from "../activedirectory/normalize";
import type { ADControllerResult, ADRunResult, HealthStatus } from "../activedirectory/types";
import {
  displayDurationNanos,
  displayText,
  firstFindingText,
  flattenDisplayDetails,
  systemsStatusLabel,
  type SystemsDetailRow,
} from "./common";

const activeDirectorySiteKeys = new Set(["site", "sites", "sourcesite", "destinationsite"]);

/** Remove location fields from AD evidence before showing it in the UI. */
export function omitActiveDirectorySiteFields(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(omitActiveDirectorySiteFields);
  if (value === null || typeof value !== "object") return value;

  return Object.fromEntries(
    Object.entries(value as Record<string, unknown>)
      .filter(([key]) => !activeDirectorySiteKeys.has(key.replace(/[\s_-]/g, "").toLowerCase()))
      .map(([key, nested]) => [key, omitActiveDirectorySiteFields(nested)]),
  );
}

export type ActiveDirectorySystemRow = {
  id: string;
  controller: string;
  address: string;
  enabled: string;
  globalCatalog: string;
  operatingSystem: string;
  operatingSystemVersion: string;
  computerObjectDN: string;
  ldap: string;
  smb: string;
  sysvol: string;
  netlogon: string;
  replication: string;
  completedAt: string;
  duration: string;
  status: HealthStatus;
  statusLabel: string;
  finding: string;
  partial: boolean;
};

function checkLabel(status: HealthStatus | undefined): string {
  return status ? systemsStatusLabel(status) : "Unknown";
}

export function adaptActiveDirectoryController(run: ADRunResult, result: ADControllerResult): ActiveDirectorySystemRow {
  return {
    id: displayText(result.controller.hostname),
    controller: displayText(result.controller.hostname),
    address: displayText(result.controller.ipAddress),
    enabled: result.controller.enabled ? "Yes" : "No",
    globalCatalog: result.controller.isGlobalCatalog ? "Yes" : "No",
    operatingSystem: displayText(result.controller.operatingSystem),
    operatingSystemVersion: displayText(result.controller.operatingSystemVersion),
    computerObjectDN: displayText(result.controller.computerObjectDN),
    ldap: checkLabel(result.ldap.status),
    smb: checkLabel(result.smb.status),
    sysvol: checkLabel(result.shares.SYSVOL?.status),
    netlogon: checkLabel(result.shares.NETLOGON?.status),
    replication: `${result.replication.failures} failures · ${result.replication.partners} partners`,
    completedAt: displayText(result.completedAt),
    duration: displayDurationNanos(result.duration),
    status: result.status,
    statusLabel: systemsStatusLabel(result.status),
    finding: firstFindingText(result.findings),
    partial: result.partial || run.partial,
  };
}

export function activeDirectoryRows(run: ADRunResult): ActiveDirectorySystemRow[] {
  return run.controllers.map((result) => adaptActiveDirectoryController(run, result));
}

export function activeDirectoryDetails(run: ADRunResult, result: ADControllerResult): SystemsDetailRow[] {
  const summaryRows = buildControllerDetailRows(run, result).map((row) => ({ [row.label]: row.value }));
  return flattenDisplayDetails(omitActiveDirectorySiteFields({
    controller: summaryRows,
    ldap: result.ldap,
    smb: result.smb,
    services: result.services,
    shares: result.shares,
    replication: result.replication,
    findings: result.findings,
    collectionMethod: result.collectionMethod,
    partial: result.partial,
  }));
}
