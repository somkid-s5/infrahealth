import type {
  OracleDisplayModel,
  OracleHealthStatus,
  OracleResult,
} from './types';

const secretAssignment = /\b(password|passwd|pwd|secret|token|authorization|private[_ -]?key)\s*[:=]\s*[^\s,;]+/gi;
const secretUserInfo = /([a-z][a-z0-9+.-]*:\/\/)?[^\s/@:]+:[^\s/@]+@/gi;

function safeText(value: unknown): string {
  return String(value ?? '')
    .replace(/[\u0000-\u0008\u000B\u000C\u000E-\u001F\u007F]/g, ' ')
    .replace(secretAssignment, '$1=[redacted]')
    .replace(secretUserInfo, '[redacted]@')
    .trim();
}

function safeStatus(value: unknown): OracleHealthStatus {
  const status = String(value ?? '').toUpperCase();
  return status === 'OK' || status === 'WARNING' || status === 'CRITICAL' || status === 'UNKNOWN'
    ? status
    : 'UNKNOWN';
}

function safeNumber(value: unknown): number {
  const number = typeof value === 'number' ? value : Number(value);
  return Number.isFinite(number) ? number : 0;
}

export function displayStatus(status: OracleHealthStatus): OracleDisplayModel['displayStatus'] {
  switch (status) {
    case 'OK':
      return 'healthy';
    case 'WARNING':
      return 'warning';
    case 'CRITICAL':
      return 'critical';
    default:
      return 'unknown';
  }
}

export function mapOracleResult(input: OracleResult): OracleDisplayModel {
  const result = sanitizeOracleResult(input);
  return {
    persistedStatus: result.status,
    displayStatus: displayStatus(result.status),
    targetLabel: result.target.name || result.target.id || 'Oracle target',
    addressLabel: `${result.target.host}:${result.target.port}`,
    summary: result.summary,
    findings: result.findings,
    diagnostics: result.diagnostics,
    result,
  };
}

// This module is a browser view-model adapter, not an export renderer. The
// host application owns the canonical JSON/HTML export in internal/report;
// browser-side sanitization remains necessary because IPC payloads are not a
// trusted DOM input even when they came from a display-safe checker result.
function sanitizeOracleResult(input: OracleResult): OracleResult {
  // The mapping is intentionally explicit. Spreading an arbitrary backend
  // object here would make a future secret-bearing field reportable by
  // accident.
  const target = {
    id: safeText(input.target.id),
    name: safeText(input.target.name),
    host: safeText(input.target.host),
    port: safeNumber(input.target.port),
    ...(input.target.serviceName ? { serviceName: safeText(input.target.serviceName) } : {}),
    ...(input.target.sid ? { sid: safeText(input.target.sid) } : {}),
    ...(input.target.sshHost ? { sshHost: safeText(input.target.sshHost) } : {}),
    ...(input.target.sshPort ? { sshPort: safeNumber(input.target.sshPort) } : {}),
  };
  return {
    schemaVersion: safeText(input.schemaVersion),
    checkerVersion: safeText(input.checkerVersion),
    target,
    status: safeStatus(input.status),
    summary: safeText(input.summary),
    startedAt: safeText(input.startedAt),
    completedAt: safeText(input.completedAt),
    duration: safeNumber(input.duration),
    collection: {
      method: safeText(input.collection.method),
      database: Boolean(input.collection.database),
      listener: Boolean(input.collection.listener),
      hostFilesystem: Boolean(input.collection.hostFilesystem),
    },
    partial: Boolean(input.partial),
    findings: (input.findings ?? []).map((finding) => ({
      code: safeText(finding.code),
      severity: safeStatus(finding.severity),
      title: safeText(finding.title),
      detail: safeText(finding.detail),
      ...(finding.source ? { source: safeText(finding.source) } : {}),
    })),
    diagnostics: (input.diagnostics ?? []).map((diagnostic) => ({
      stage: safeText(diagnostic.stage),
      code: safeText(diagnostic.code),
      message: safeText(diagnostic.message),
      recoverable: Boolean(diagnostic.recoverable),
    })),
    evidence: (input.evidence ?? []).map((evidence) => ({
      source: safeText(evidence.source),
      kind: safeText(evidence.kind),
      name: safeText(evidence.name),
      value: safeText(evidence.value),
    })),
    measurements: {
      database: input.measurements.database
        ? {
            version: safeText(input.measurements.database.version),
            instanceName: safeText(input.measurements.database.instanceName),
            hostName: safeText(input.measurements.database.hostName),
            databaseName: safeText(input.measurements.database.databaseName),
            databaseState: safeText(input.measurements.database.databaseState),
            databaseStatus: safeText(input.measurements.database.databaseStatus),
            openMode: safeText(input.measurements.database.openMode),
            databaseRole: safeText(input.measurements.database.databaseRole),
            cdb: Boolean(input.measurements.database.cdb),
          }
        : undefined,
      pdbs: (input.measurements.pdbs ?? []).map((pdb) => ({
        containerID: safeNumber(pdb.containerID),
        name: safeText(pdb.name),
        openMode: safeText(pdb.openMode),
        restricted: safeText(pdb.restricted),
        openTime: safeText(pdb.openTime),
      })),
      tablespaces: (input.measurements.tablespaces ?? []).map((tablespace) => ({
        name: safeText(tablespace.name),
        usedPercent: safeNumber(tablespace.usedPercent),
        status: safeText(tablespace.status),
        contents: safeText(tablespace.contents),
        extentManagement: safeText(tablespace.extentManagement),
      })),
      fra: input.measurements.fra
        ? {
            name: safeText(input.measurements.fra.name),
            spaceLimitBytes: safeNumber(input.measurements.fra.spaceLimitBytes),
            spaceUsedBytes: safeNumber(input.measurements.fra.spaceUsedBytes),
            spaceReclaimableBytes: safeNumber(input.measurements.fra.spaceReclaimableBytes),
            usedPercent: safeNumber(input.measurements.fra.usedPercent),
            fileCount: safeNumber(input.measurements.fra.fileCount),
          }
        : undefined,
      accounts: (input.measurements.accounts ?? []).map((account) => ({
        username: safeText(account.username),
        status: safeText(account.status),
        expiryDate: safeText(account.expiryDate),
        lockDate: safeText(account.lockDate),
        daysUntilExpiry: account.daysUntilExpiry === undefined ? undefined : safeNumber(account.daysUntilExpiry),
        daysSinceLock: account.daysSinceLock === undefined ? undefined : safeNumber(account.daysSinceLock),
        profile: safeText(account.profile),
      })),
      filesystems: (input.measurements.filesystems ?? []).map((filesystem) => ({
        path: safeText(filesystem.path),
        filesystem: safeText(filesystem.filesystem),
        mountedOn: safeText(filesystem.mountedOn),
        totalBytes: safeNumber(filesystem.totalBytes),
        usedBytes: safeNumber(filesystem.usedBytes),
        availableBytes: safeNumber(filesystem.availableBytes),
        usedPercent: safeNumber(filesystem.usedPercent),
        capacityGB: safeNumber(filesystem.capacityGB),
        configuredCapacityGB: safeNumber(filesystem.configuredCapacityGB),
      })),
    },
  };
}
