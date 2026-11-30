export type HealthStatus = "OK" | "WARNING" | "CRITICAL" | "UNKNOWN";

export type ADCheckState = {
  status: HealthStatus;
  known: boolean;
  message?: string;
};

export type ADController = {
  hostname: string;
  ipAddress?: string;
  site?: string;
  isGlobalCatalog: boolean;
  enabled: boolean;
  operatingSystem?: string;
  operatingSystemVersion?: string;
  computerObjectDN?: string;
};

export type ADService = ADCheckState & {
  name: string;
  running: boolean;
  state?: string;
};

export type ADShare = ADCheckState & {
  name: string;
  available: boolean;
};

export type ADReplicationPartner = {
  sourceDSA?: string;
  sourceSite?: string;
  destinationDSA?: string;
  destinationSite?: string;
  namingContext?: string;
  failureCount: number;
  lastFailureTime?: string;
  lastSuccessTime?: string;
  lastFailureStatus?: string;
  ageMinutes?: number;
};

export type ADReplication = {
  available: boolean;
  partial: boolean;
  failures: number;
  partners: number;
  largestDeltaMinutes?: number;
  diagnostic?: string;
  details: ADReplicationPartner[];
};

export type ADFinding = {
  code: string;
  title: string;
  detail: string;
  severity: HealthStatus;
};

export type ADCollection = {
  method: string;
  startedAt?: string;
  completedAt?: string;
  durationMillis?: number;
  partial: boolean;
  capability?: string;
};

export type ADControllerResult = {
  schemaVersion: number;
  checkerVersion: string;
  controller: ADController;
  status: HealthStatus;
  summary: string;
  startedAt?: string;
  completedAt?: string;
  duration?: number | string;
  ldap: ADCheckState;
  smb: ADCheckState;
  services: Record<string, ADService>;
  shares: Record<string, ADShare>;
  replication: ADReplication;
  findings: ADFinding[];
  collectionMethod: string;
  partial: boolean;
};

export type ADCapabilityDiagnostics = {
  domainJoined: boolean;
  domain?: string;
  powerShellAvailable: boolean;
  activeDirectoryModuleAvailable: boolean;
  repadminAvailable: boolean;
  permissionReady: boolean;
  diagnostics: Array<{ code: string; stage: string; message: string; recoverable: boolean }>;
};

export type ADDomainIdentity = {
  dnsName?: string;
  forestName?: string;
  domainMode?: string;
  forestMode?: string;
  pdcEmulator?: string;
  ridMaster?: string;
  infrastructureMaster?: string;
  schemaMaster?: string;
  domainNamingMaster?: string;
  sites: string[];
};

export type ADDiscoveryResult = {
  domain: ADDomainIdentity;
  controllers: ADController[];
  capabilities: ADCapabilityDiagnostics;
  status: HealthStatus;
  partial: boolean;
};

export type ADRunResult = {
  schemaVersion: number;
  checkerVersion: string;
  domain: ADDomainIdentity;
  capabilities: ADCapabilityDiagnostics;
  controllers: ADControllerResult[];
  status: HealthStatus;
  summary: string;
  duration?: number | string;
  partial: boolean;
};

export type ADDetailRow = {
  label: string;
  value: string;
  status?: HealthStatus;
};

export type ADReportModel = {
  status: HealthStatus;
  summary: string;
  counts: Record<HealthStatus, number>;
  domain: ADDomainIdentity;
  capabilities: ADCapabilityDiagnostics;
  controllers: ADControllerResult[];
  partial: boolean;
};
