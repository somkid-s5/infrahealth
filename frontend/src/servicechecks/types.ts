export type ServiceHealthStatus = 'OK' | 'WARNING' | 'CRITICAL' | 'UNKNOWN';

export type ServiceComponentType =
  | 'weblogic-runtime'
  | 'host-capacity-zfs'
  | 'inbound-file'
  | 'bank-api-data';

export interface ServiceFinding {
  code: string;
  title: string;
  detail: string;
  severity: ServiceHealthStatus;
}

export interface ServiceEvidence {
  label: string;
  value: string;
}

export interface TransportRisk {
  insecureHTTP?: boolean;
  relaxedTLS?: boolean;
  warning?: string;
}

export interface ServiceComponentResult {
  schemaVersion: number;
  checkerVersion: string;
  componentId: string;
  componentType: ServiceComponentType | string;
  targetName?: string;
  targetAddress?: string;
  status: ServiceHealthStatus;
  startedAt: string;
  completedAt: string;
  durationMillis: number;
  summary: string;
  findings?: ServiceFinding[];
  measurements?: Record<string, unknown>;
  evidence?: ServiceEvidence[];
  collectionMethod: string;
  partial: boolean;
  errorCode?: string;
  transportRisk?: TransportRisk;
}

export interface ServiceChecksResult {
  schemaVersion: number;
  checkerVersion: string;
  checkerKey: 'service-checks' | string;
  startedAt: string;
  completedAt: string;
  durationMillis: number;
  status: ServiceHealthStatus;
  summary: string;
  components: ServiceComponentResult[];
  partial: boolean;
  collectionMethod: string;
}

export interface ServiceTransportPolicy {
  verifyTLS: boolean;
  allowInsecureHTTP: boolean;
  allowInsecureTLS: boolean;
  customCAPEM?: string;
}

export interface WebLogicTargetForm {
  id: string;
  name: string;
  endpoint: string;
  runtimeName: string;
  credentialProfileId: string;
  timeoutMillis: number;
  transport: ServiceTransportPolicy;
}

export interface HostTargetForm {
  id: string;
  name: string;
  address: string;
  credentialProfileId: string;
  pinnedSshFingerprint?: string;
  trustOnFirstUse: boolean;
  timeoutMillis: number;
  filesystems: string[];
  transport: ServiceTransportPolicy;
}

export interface InboundTargetForm {
  id: string;
  label: string;
  host: string;
  folder: string;
  credentialProfileId: string;
  timezone: string;
  timeoutMillis: number;
}

export interface BankApiTargetForm {
  id: string;
  name: string;
  endpoint: string;
  bankId: string;
  credentialProfileId: string;
  dateBehavior: 'none' | 'business_date' | 'arrival_date' | 'run_date';
  dateQueryParameter?: string;
  timeoutMillis: number;
  transport: ServiceTransportPolicy;
}
