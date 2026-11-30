import type { ServiceChecksResult, ServiceComponentResult, ServiceHealthStatus } from './types';

const severity: Record<ServiceHealthStatus, number> = {
  OK: 0,
  UNKNOWN: 1,
  WARNING: 2,
  CRITICAL: 3,
};

export function aggregateStatus(statuses: ServiceHealthStatus[]): ServiceHealthStatus {
  if (statuses.length === 0) return 'UNKNOWN';
  return statuses.reduce<ServiceHealthStatus>(
    (worst, current) => (severity[current] > severity[worst] ? current : worst),
    'OK',
  );
}

export function statusLabel(status: ServiceHealthStatus): string {
  return status === 'OK' ? 'Healthy' : status[0] + status.slice(1).toLowerCase();
}

export function statusClass(status: ServiceHealthStatus): string {
  return `service-status-${status.toLowerCase()}`;
}

export function componentLabel(component: ServiceComponentResult): string {
  if (component.targetName?.trim()) return component.targetName;
  switch (component.componentType) {
    case 'weblogic-runtime':
      return 'WebLogic Runtime';
    case 'host-capacity-zfs':
      return 'Host Capacity / ZFS';
    case 'inbound-file':
      return 'Inbound File';
    case 'bank-api-data':
      return 'Bank API Data';
    default:
      return 'Service Checks Component';
  }
}

export function componentRows(result: ServiceChecksResult): Array<{
  id: string;
  label: string;
  address: string;
  status: ServiceHealthStatus;
  summary: string;
  partial: boolean;
  risk: string | undefined;
}> {
  return result.components.map((component) => ({
    id: component.componentId,
    label: componentLabel(component),
    address: component.targetAddress ?? '',
    status: component.status,
    summary: component.summary,
    partial: component.partial,
    risk: component.transportRisk?.warning,
  }));
}

export function resultState(result: ServiceChecksResult | null | undefined): 'empty' | 'loading' | 'partial' | 'ready' {
  if (!result) return 'empty';
  if (result.components.length === 0) return 'loading';
  return result.partial ? 'partial' : 'ready';
}
