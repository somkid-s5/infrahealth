import type {
  ADCapabilityDiagnostics,
  ADCheckState,
  ADController,
  ADControllerResult,
  ADDomainIdentity,
  ADFinding,
  ADReportModel,
  ADReplication,
  ADReplicationPartner,
  ADRunResult,
  ADService,
  ADShare,
  ADDetailRow,
  HealthStatus,
} from "./types";

const statuses: HealthStatus[] = ["OK", "WARNING", "CRITICAL", "UNKNOWN"];
const severity: Record<HealthStatus, number> = { OK: 0, UNKNOWN: 1, WARNING: 2, CRITICAL: 3 };

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

const value = (record: Record<string, unknown>, key: string): unknown => record[key];
const text = (input: unknown): string => (typeof input === "string" ? input : input == null ? "" : String(input));
const bool = (input: unknown, fallback = false): boolean =>
  typeof input === "boolean" ? input : typeof input === "string" ? ["true", "1", "yes"].includes(input.toLowerCase()) : fallback;
const number = (input: unknown, fallback = 0): number => {
  const result = typeof input === "number" ? input : Number(input);
  return Number.isFinite(result) ? result : fallback;
};

export function normalizeStatus(input: unknown): HealthStatus {
  switch (text(input).trim().toUpperCase()) {
    case "OK":
    case "HEALTHY":
    case "PASS":
      return "OK";
    case "WARNING":
    case "WARN":
    case "DEGRADED":
      return "WARNING";
    case "CRITICAL":
    case "CRIT":
    case "FAIL":
      return "CRITICAL";
    default:
      return "UNKNOWN";
  }
}

export function aggregateStatus(values: readonly HealthStatus[]): HealthStatus {
  if (values.length === 0) return "UNKNOWN";
  return values.reduce<HealthStatus>((worst, current) => {
    const normalized = normalizeStatus(current);
    return severity[normalized] > severity[worst] ? normalized : worst;
  }, "OK");
}

export function safeDisplayText(input: unknown, limit = 240): string {
  const redacted = text(input)
    .replace(/\b(password|passwd|pwd|token|secret|api[_ -]?key|authorization|cookie|private[_ -]?key)\b\s*[:=]\s*[^\s,;]+/gi, "$1=[REDACTED]")
    .replace(/\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]+/gi, "$1 [REDACTED]");
  const collapsed = redacted.replace(/[\u0000-\u001f\u007f\s]+/g, " ").trim();
  return collapsed.length > limit ? `${collapsed.slice(0, Math.max(0, limit))}…` : collapsed;
}

function checkState(input: unknown): ADCheckState {
  const record = isRecord(input) ? input : {};
  const known = bool(value(record, "known"));
  const reachable = bool(value(record, "reachable"), bool(value(record, "available")));
  const status = known ? normalizeStatus(value(record, "status")) : "UNKNOWN";
  return { status, known, message: safeDisplayText(value(record, "message")) || undefined, ...(reachable ? { reachable: true } : {}) } as ADCheckState;
}

function controller(input: unknown): ADController {
  const record = isRecord(input) ? input : {};
  return {
    hostname: safeDisplayText(value(record, "hostname"), 253),
    ipAddress: safeDisplayText(value(record, "ipAddress"), 64) || undefined,
    site: safeDisplayText(value(record, "site")) || undefined,
    isGlobalCatalog: bool(value(record, "isGlobalCatalog")),
    enabled: bool(value(record, "enabled"), true),
    operatingSystem: safeDisplayText(value(record, "operatingSystem")) || undefined,
    operatingSystemVersion: safeDisplayText(value(record, "operatingSystemVersion")) || undefined,
    computerObjectDN: safeDisplayText(value(record, "computerObjectDN")) || undefined,
  };
}

function replicationPartner(input: unknown): ADReplicationPartner {
  const record = isRecord(input) ? input : {};
  const age = value(record, "ageMinutes");
  return {
    sourceDSA: safeDisplayText(value(record, "sourceDSA")) || undefined,
    sourceSite: safeDisplayText(value(record, "sourceSite")) || undefined,
    destinationDSA: safeDisplayText(value(record, "destinationDSA")) || undefined,
    destinationSite: safeDisplayText(value(record, "destinationSite")) || undefined,
    namingContext: safeDisplayText(value(record, "namingContext")) || undefined,
    failureCount: number(value(record, "failureCount")),
    lastFailureTime: safeDisplayText(value(record, "lastFailureTime")) || undefined,
    lastSuccessTime: safeDisplayText(value(record, "lastSuccessTime")) || undefined,
    lastFailureStatus: safeDisplayText(value(record, "lastFailureStatus")) || undefined,
    ...(age == null ? {} : { ageMinutes: number(age) }),
  };
}

function replication(input: unknown): ADReplication {
  const record = isRecord(input) ? input : {};
  const rawDetails = value(record, "details");
  const details = Array.isArray(rawDetails) ? rawDetails.map(replicationPartner) : [];
  const age = value(record, "largestDeltaMinutes");
  return {
    available: bool(value(record, "available")),
    partial: bool(value(record, "partial")),
    failures: number(value(record, "failures")),
    partners: number(value(record, "partners"), details.length),
    ...(age == null ? {} : { largestDeltaMinutes: number(age) }),
    diagnostic: safeDisplayText(value(record, "diagnostic")) || undefined,
    details,
  };
}

function namedServices(input: unknown): Record<string, ADService> {
  if (!isRecord(input)) return {};
  return Object.fromEntries(Object.entries(input).map(([name, raw]) => {
    const record = isRecord(raw) ? raw : {};
    return [name, { ...checkState(record), name: safeDisplayText(value(record, "name")) || name, running: bool(value(record, "running")), state: safeDisplayText(value(record, "state")) || undefined } as ADService];
  }));
}

function namedShares(input: unknown): Record<string, ADShare> {
  if (!isRecord(input)) return {};
  return Object.fromEntries(Object.entries(input).map(([name, raw]) => {
    const record = isRecord(raw) ? raw : {};
    return [name, { ...checkState(record), name: safeDisplayText(value(record, "name")) || name, available: bool(value(record, "available")) } as ADShare];
  }));
}

function findings(input: unknown): ADFinding[] {
  if (!Array.isArray(input)) return [];
  return input.filter(isRecord).map((record) => ({
    code: safeDisplayText(value(record, "code"), 64) || "unknown",
    title: safeDisplayText(value(record, "title"), 120) || "Evidence unavailable",
    detail: safeDisplayText(value(record, "detail")) || "No display-safe detail was provided",
    severity: normalizeStatus(value(record, "severity")),
  }));
}

export function normalizeControllerResult(input: unknown): ADControllerResult {
  const record = isRecord(input) ? input : {};
  const status = normalizeStatus(value(record, "status"));
  const collection = value(record, "collection");
  return {
    schemaVersion: number(value(record, "schemaVersion"), 1),
    checkerVersion: safeDisplayText(value(record, "checkerVersion"), 64) || "ad-1",
    controller: controller(value(record, "controller")),
    status,
    summary: safeDisplayText(value(record, "summary")) || "No health conclusion was reached",
    startedAt: safeDisplayText(value(record, "startedAt")) || undefined,
    completedAt: safeDisplayText(value(record, "completedAt")) || undefined,
    duration: typeof value(record, "duration") === "string" ? safeDisplayText(value(record, "duration")) : number(value(record, "duration")),
    ldap: checkState(value(record, "ldap")),
    smb: checkState(value(record, "smb")),
    services: namedServices(value(record, "services")),
    shares: namedShares(value(record, "shares")),
    replication: replication(value(record, "replication")),
    findings: findings(value(record, "findings")),
    collectionMethod: safeDisplayText(value(record, "collectionMethod")) || (isRecord(collection) ? safeDisplayText(value(collection, "method")) : "read-only"),
    partial: bool(value(record, "partial")),
  };
}

function domain(input: unknown): ADDomainIdentity {
  const record = isRecord(input) ? input : {};
  const rawSites = value(record, "sites");
  const sites = Array.isArray(rawSites) ? rawSites.map((item) => safeDisplayText(item)).filter(Boolean) : [];
  return {
    dnsName: safeDisplayText(value(record, "dnsName"), 253) || undefined,
    forestName: safeDisplayText(value(record, "forestName")) || undefined,
    domainMode: safeDisplayText(value(record, "domainMode")) || undefined,
    forestMode: safeDisplayText(value(record, "forestMode")) || undefined,
    pdcEmulator: safeDisplayText(value(record, "pdcEmulator")) || undefined,
    ridMaster: safeDisplayText(value(record, "ridMaster")) || undefined,
    infrastructureMaster: safeDisplayText(value(record, "infrastructureMaster")) || undefined,
    schemaMaster: safeDisplayText(value(record, "schemaMaster")) || undefined,
    domainNamingMaster: safeDisplayText(value(record, "domainNamingMaster")) || undefined,
    sites,
  };
}

function capabilities(input: unknown): ADCapabilityDiagnostics {
  const record = isRecord(input) ? input : {};
  const rawDiagnostics = value(record, "diagnostics");
  const diagnostics = Array.isArray(rawDiagnostics) ? rawDiagnostics.filter(isRecord).map((item) => ({
    code: safeDisplayText(value(item, "code"), 64),
    stage: safeDisplayText(value(item, "stage"), 64),
    message: safeDisplayText(value(item, "message")),
    recoverable: bool(value(item, "recoverable")),
  })) : [];
  return {
    domainJoined: bool(value(record, "domainJoined")),
    domain: safeDisplayText(value(record, "domain"), 253) || undefined,
    powerShellAvailable: bool(value(record, "powerShellAvailable")),
    activeDirectoryModuleAvailable: bool(value(record, "activeDirectoryModuleAvailable")),
    repadminAvailable: bool(value(record, "repadminAvailable")),
    permissionReady: bool(value(record, "permissionReady")),
    diagnostics,
  };
}

export function normalizeRunResult(input: unknown): ADRunResult {
  const record = isRecord(input) ? input : {};
  const rawControllers = value(record, "controllers");
  const controllers = Array.isArray(rawControllers) ? rawControllers.map(normalizeControllerResult) : [];
  return {
    schemaVersion: number(value(record, "schemaVersion"), 1),
    checkerVersion: safeDisplayText(value(record, "checkerVersion"), 64) || "ad-1",
    domain: domain(value(record, "domain")),
    capabilities: capabilities(value(record, "capabilities")),
    controllers,
    status: normalizeStatus(value(record, "status")),
    summary: safeDisplayText(value(record, "summary")) || "No health conclusion was reached",
    duration: typeof value(record, "duration") === "string" ? safeDisplayText(value(record, "duration")) : number(value(record, "duration")),
    partial: bool(value(record, "partial")) || controllers.some((item) => item.partial),
  };
}

export function buildReportModel(input: unknown): ADReportModel {
  const run = normalizeRunResult(input);
  const counts: Record<HealthStatus, number> = { OK: 0, WARNING: 0, CRITICAL: 0, UNKNOWN: 0 };
  run.controllers.forEach((item) => { counts[item.status] += 1; });
  return { status: run.status, summary: run.summary, counts, domain: run.domain, capabilities: run.capabilities, controllers: run.controllers, partial: run.partial };
}

export function buildControllerDetailRows(run: ADRunResult, result: ADControllerResult): ADDetailRow[] {
  const rawRows: Array<[string, string | undefined]> = [
    ["Domain", run.domain.dnsName],
    ["Controller", result.controller.hostname],
    ["Address", result.controller.ipAddress],
    ["Enabled", result.controller.enabled ? "Yes" : "No"],
    ["Global catalog", result.controller.isGlobalCatalog ? "Yes" : "No"],
    ["Operating system", result.controller.operatingSystem],
    ["Operating system version", result.controller.operatingSystemVersion],
    ["Computer object DN", result.controller.computerObjectDN],
    ["LDAP 389", result.ldap.status],
    ["SMB 445", result.smb.status],
    ["SYSVOL", result.shares.SYSVOL?.status ?? "Unknown"],
    ["NETLOGON", result.shares.NETLOGON?.status ?? "Unknown"],
    ["Replication failures", String(result.replication.failures)],
    ["Replication age", formatReplicationAge(result.replication.largestDeltaMinutes)],
    ["Replication partners", String(result.replication.partners)],
    ["Collection", result.collectionMethod],
  ];
  return rawRows.map(([label, raw]) => ({ label, value: safeDisplayText(raw) || "Unknown" }));
}

export function formatReplicationAge(minutes: number | undefined): string {
  return minutes == null || !Number.isFinite(minutes) ? "Unknown" : `${minutes.toFixed(1)} min`;
}

export function capabilityMessage(capability: ADCapabilityDiagnostics): string {
  if (capability.domainJoined && capability.powerShellAvailable && capability.activeDirectoryModuleAvailable && capability.permissionReady) {
    return "Current Windows identity is ready for read-only Active Directory discovery.";
  }
  return capability.diagnostics.map((item) => item.message).filter(Boolean).join(" ") || "Active Directory capability evidence is unavailable.";
}

export function statusLabel(status: HealthStatus): string {
  return status === "OK" ? "Healthy" : status[0] + status.slice(1).toLowerCase();
}
