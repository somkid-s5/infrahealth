import type { HardwareComponent, HardwareFinding, HardwareResult, HealthStatus } from './types';

const statusRank: Record<HealthStatus, number> = {
  OK: 1,
  UNKNOWN: 2,
  WARNING: 3,
  CRITICAL: 4,
};

export function normalizeStatus(value: unknown): HealthStatus {
  const normalized = String(value ?? '').trim().toUpperCase();
  if (normalized === 'HEALTHY' || normalized === 'NORMAL' || normalized === 'PASS') return 'OK';
  if (normalized === 'WARN' || normalized === 'DEGRADED') return 'WARNING';
  if (normalized === 'FAILED' || normalized === 'FAULT' || normalized === 'ERROR') return 'CRITICAL';
  if (normalized === 'OK' || normalized === 'WARNING' || normalized === 'CRITICAL' || normalized === 'UNKNOWN') return normalized;
  return 'UNKNOWN';
}

export function worstStatus(statuses: readonly HealthStatus[]): HealthStatus {
  if (!statuses.length) return 'UNKNOWN';
  return statuses.reduce<HealthStatus>((worst, current) => (statusRank[current] > statusRank[worst] ? current : worst), 'OK');
}

export function statusLabel(status: HealthStatus): string {
  return status === 'OK' ? 'Healthy' : status.charAt(0) + status.slice(1).toLowerCase();
}

export function isActiveIssue(status: HealthStatus): boolean {
  return status === 'WARNING' || status === 'CRITICAL' || status === 'UNKNOWN';
}

export function normalizeComponent(component: Partial<HardwareComponent>): HardwareComponent {
  return {
    id: String(component.id ?? component.name ?? 'component'),
    name: String(component.name ?? component.id ?? 'Component'),
    kind: component.kind ?? 'other',
    status: normalizeStatus(component.status),
    state: component.state,
    details: component.details,
    source: component.source,
    missing: Boolean(component.missing),
    optional: Boolean(component.optional),
    supported: component.supported !== false,
  };
}

export function normalizeFinding(finding: Partial<HardwareFinding>): HardwareFinding {
  return {
    code: String(finding.code ?? 'hardware-finding'),
    severity: normalizeStatus(finding.severity),
    summary: String(finding.summary ?? 'Hardware health could not be determined'),
    detail: finding.detail,
    source: finding.source,
  };
}

export function normalizeHardwareResult(input: Partial<HardwareResult>): HardwareResult {
  const components = (input.components ?? []).map(normalizeComponent);
  const status = input.failure ? 'UNKNOWN' : normalizeStatus(input.status ?? worstStatus(components.map((component) => component.status)));
  return {
    schema_version: 'hardware.v1',
    checker_version: String(input.checker_version ?? 'hardware/1'),
    target_id: String(input.target_id ?? ''),
    target_name: String(input.target_name ?? 'Hardware Target'),
    address: String(input.address ?? ''),
    vendor: input.vendor,
    model: input.model,
    platform: input.platform,
    management: input.management,
    status,
    summary: String(input.summary ?? `${statusLabel(status)} hardware result`),
    findings: (input.findings ?? []).map(normalizeFinding),
    components,
    inventory: { ...(input.inventory ?? {}) },
    firmware: (input.firmware ?? []).map((record) => ({ ...record, status: normalizeStatus(record.status) })),
    evidence: [...(input.evidence ?? [])],
    collection: {
      method: String(input.collection?.method ?? 'Hardware checker'),
      protocol: input.collection?.protocol ?? 'rest',
      endpoint_count: Number(input.collection?.endpoint_count ?? 0),
      page_count: Number(input.collection?.page_count ?? 0),
      response_bytes: Number(input.collection?.response_bytes ?? 0),
      truncated: Boolean(input.collection?.truncated),
      authenticated: Boolean(input.collection?.authenticated),
      tls_verified: input.collection?.tls_verified !== false,
      insecure_transport: Boolean(input.collection?.insecure_transport),
      fingerprint: input.collection?.fingerprint,
    },
    partial: Boolean(input.partial),
    missing: [...(input.missing ?? [])],
    unsupported: [...(input.unsupported ?? [])],
    failure: input.failure,
    started_at: String(input.started_at ?? ''),
    completed_at: String(input.completed_at ?? ''),
    duration_ns: Number(input.duration_ns ?? 0),
  };
}

export function componentStatus(result: HardwareResult, kind: HardwareComponent['kind']): HealthStatus {
  const matching = result.components.filter((component) => component.kind === kind && !component.missing);
  return matching.length ? worstStatus(matching.map((component) => component.status)) : 'UNKNOWN';
}
