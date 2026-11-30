export type OracleHealthStatus = 'OK' | 'WARNING' | 'CRITICAL' | 'UNKNOWN';

export interface OracleTargetSummary {
  id: string;
  name: string;
  host: string;
  port: number;
  serviceName?: string;
  sid?: string;
  sshHost?: string;
  sshPort?: number;
}

export interface OracleFinding {
  code: string;
  severity: OracleHealthStatus;
  title: string;
  detail: string;
  source?: string;
}

export interface OracleDiagnostic {
  stage: string;
  code: string;
  message: string;
  recoverable: boolean;
}

export interface OracleEvidence {
  source: string;
  kind: string;
  name: string;
  value: string;
}

export interface OracleDatabaseMeasurement {
  version?: string;
  instanceName?: string;
  hostName?: string;
  databaseName?: string;
  databaseState?: string;
  databaseStatus?: string;
  openMode?: string;
  databaseRole?: string;
  cdb: boolean;
}

export interface OraclePdbMeasurement {
  containerID: number;
  name: string;
  openMode?: string;
  restricted?: string;
  openTime?: string;
}

export interface OracleTablespaceMeasurement {
  name: string;
  usedPercent: number;
  status?: string;
  contents?: string;
  extentManagement?: string;
}

export interface OracleFraMeasurement {
  name?: string;
  spaceLimitBytes: number;
  spaceUsedBytes: number;
  spaceReclaimableBytes: number;
  usedPercent: number;
  fileCount: number;
}

export interface OracleAccountMeasurement {
  username: string;
  status: string;
  expiryDate?: string;
  lockDate?: string;
  daysUntilExpiry?: number;
  daysSinceLock?: number;
  profile?: string;
}

export interface OracleFilesystemMeasurement {
  path: string;
  filesystem?: string;
  mountedOn?: string;
  totalBytes: number;
  usedBytes: number;
  availableBytes: number;
  usedPercent: number;
  capacityGB: number;
  configuredCapacityGB: number;
}

export interface OracleMeasurements {
  database?: OracleDatabaseMeasurement;
  pdbs: OraclePdbMeasurement[];
  tablespaces: OracleTablespaceMeasurement[];
  fra?: OracleFraMeasurement;
  accounts: OracleAccountMeasurement[];
  filesystems: OracleFilesystemMeasurement[];
}

export interface OracleCollection {
  method: string;
  database: boolean;
  listener: boolean;
  hostFilesystem: boolean;
}

export interface OracleResult {
  schemaVersion: string;
  checkerVersion: string;
  target: OracleTargetSummary;
  status: OracleHealthStatus;
  summary: string;
  startedAt: string;
  completedAt: string;
  duration: number;
  collection: OracleCollection;
  partial: boolean;
  findings: OracleFinding[];
  diagnostics: OracleDiagnostic[];
  evidence: OracleEvidence[];
  measurements: OracleMeasurements;
}

export interface OracleDisplayModel {
  persistedStatus: OracleHealthStatus;
  displayStatus: 'healthy' | 'warning' | 'critical' | 'unknown';
  targetLabel: string;
  addressLabel: string;
  summary: string;
  findings: OracleFinding[];
  diagnostics: OracleDiagnostic[];
  result: OracleResult;
}
