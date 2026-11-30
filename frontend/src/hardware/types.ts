export type HealthStatus = 'OK' | 'WARNING' | 'CRITICAL' | 'UNKNOWN';

export type HardwarePlatform =
  | 'redfish'
  | 'ilo-redfish'
  | 'xcc-redfish'
  | 'ontap'
  | 'lenovo-de'
  | 'lenovo-thinksystem'
  | 'hpe-primera'
  | 'hpe-3par'
  | 'oracle-ilom'
  | 'fabric-os';

export type HardwareProtocol = 'redfish' | 'rest' | 'ssh';

export type ComponentKind =
  | 'overall'
  | 'cpu'
  | 'memory'
  | 'power'
  | 'fan'
  | 'temperature'
  | 'storage'
  | 'firmware'
  | 'controller'
  | 'volume'
  | 'disk'
  | 'port'
  | 'fabric'
  | 'environment'
  | 'other';

export interface HardwareFinding {
  code: string;
  severity: HealthStatus;
  summary: string;
  detail?: string;
  source?: string;
}

export interface HardwareComponent {
	link_status?: string;
	unused?: boolean;
  id: string;
  name: string;
  kind: ComponentKind;
  status: HealthStatus;
  state?: string;
  details?: string;
  source?: string;
  missing?: boolean;
  optional?: boolean;
  supported: boolean;
}

export interface FirmwareRecord {
  name: string;
  version: string;
  status: HealthStatus;
  source?: string;
}

export interface HardwareCollection {
  method: string;
  protocol: HardwareProtocol;
  endpoint_count: number;
  page_count: number;
  response_bytes: number;
  truncated: boolean;
  authenticated: boolean;
  tls_verified: boolean;
  insecure_transport: boolean;
  fingerprint?: string;
}

export interface HardwareFailure {
  kind: 'authentication' | 'timeout' | 'transport' | 'malformed' | 'unsupported' | 'missing' | 'policy' | 'fingerprint' | 'cancelled';
  code: string;
  message: string;
  retryable: boolean;
}

export interface HardwareResult {
	device_health?: { status: HealthStatus; source: string };
	coverage?: Array<{ id: string; status: HealthStatus; reason?: string; source?: string; skipped?: boolean }>;
  schema_version: 'hardware.v1';
  checker_version: string;
  target_id: string;
  target_name: string;
  address: string;
  vendor?: string;
  model?: string;
  platform?: string;
  management?: string;
  status: HealthStatus;
  summary: string;
  findings: HardwareFinding[];
  components: HardwareComponent[];
  inventory: Record<string, string>;
  firmware: FirmwareRecord[];
  evidence: Array<{ key: string; value: string; source?: string }>;
  collection: HardwareCollection;
  partial: boolean;
  missing: string[];
  unsupported: string[];
  failure?: HardwareFailure;
  started_at: string;
  completed_at: string;
  duration_ns: number;
}

export interface HTTPPolicy {
  allow_insecure_http: boolean;
  allow_insecure_tls: boolean;
  custom_ca_pem?: string;
  warning?: string;
}

export interface SSHPolicy {
  expected_fingerprint?: string;
  first_use_confirmed: boolean;
}

export interface HardwareTargetConfig {
	unusedPortIds?: string[];
  id: string;
  name: string;
  address: string;
  platform: HardwarePlatform;
  protocol: HardwareProtocol;
  credential_profile_id?: string;
  timeout_ms: number;
  max_pages: number;
  max_response_size: number;
  max_items: number;
  http: HTTPPolicy;
  ssh: SSHPolicy;
  enabled: boolean;
}
