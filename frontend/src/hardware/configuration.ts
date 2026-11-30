import type { HardwarePlatform, HardwareProtocol, HardwareTargetConfig } from './types';

export const HARDWARE_PLATFORMS: readonly HardwarePlatform[] = [
  'ilo-redfish',
  'xcc-redfish',
  'redfish',
  'ontap',
  'lenovo-de',
  'lenovo-thinksystem',
  'hpe-primera',
  'hpe-3par',
  'oracle-ilom',
  'fabric-os',
];

export const FABRIC_SSH_COMMANDS = [
  'switchshow',
  'fabricshow',
  'portshow',
  'chassisshow',
  'tempshow',
  'fanshow',
  'psshow',
  'firmwareshow',
] as const;

export const REVIEWED_ENDPOINT_GROUPS: Record<HardwarePlatform, readonly string[]> = {
  'ilo-redfish': ['/redfish/v1/', '/redfish/v1/Systems/1', '/redfish/v1/Chassis/1/Thermal', '/redfish/v1/Chassis/1/Power'],
  'xcc-redfish': ['/redfish/v1/', '/redfish/v1/Systems/1', '/redfish/v1/Chassis/1/Thermal', '/redfish/v1/Chassis/1/Power'],
  redfish: ['/redfish/v1/', '/redfish/v1/Systems/1', '/redfish/v1/Chassis/1/Thermal', '/redfish/v1/Chassis/1/Power'],
  ontap: ['/api/cluster', '/api/cluster/nodes', '/api/storage/aggregates', '/api/storage/volumes', '/api/storage/disks'],
  'lenovo-de': ['/devmgr/v2/storage-systems', '/devmgr/v2/storage-systems/1/health', '/devmgr/v2/storage-systems/1/drives'],
  'lenovo-thinksystem': ['/devmgr/v2/storage-systems', '/devmgr/v2/storage-systems/1/health', '/devmgr/v2/storage-systems/1/volumes'],
  'hpe-primera': ['/api/v1/system', '/api/v1/hardware', '/api/v1/ports', '/api/v1/volumes', '/api/v1/alerts'],
  'hpe-3par': ['/api/v1/system', '/api/v1/hardware', '/api/v1/ports', '/api/v1/volumes', '/api/v1/alerts'],
  'oracle-ilom': ['/rest/v1/System', '/rest/v1/System/Processors', '/rest/v1/System/Memory', '/rest/v1/System/Power'],
  'fabric-os': ['/rest/running/brocade-fabric/fabric-switch', '/rest/running/brocade-fabric/fabric', '/rest/running/brocade-interface/fibrechannel'],
};

export function defaultHardwareTarget(platform: HardwarePlatform): HardwareTargetConfig {
  const protocol: HardwareProtocol = platform === 'fabric-os' ? 'rest' : platform.includes('redfish') || platform === 'redfish' ? 'redfish' : 'rest';
  return {
    id: '',
    name: '',
    address: '',
    platform,
    protocol,
    timeout_ms: 20_000,
    max_pages: 4,
    max_response_size: 1_048_576,
    max_items: 256,
    http: { allow_insecure_http: false, allow_insecure_tls: false },
    ssh: { first_use_confirmed: false },
    enabled: true,
  };
}

export function validateHardwareTarget(target: HardwareTargetConfig): string[] {
  const errors: string[] = [];
  if (!target.id.trim()) errors.push('Target ID is required.');
  if (!target.name.trim()) errors.push('Target name is required.');
  if (!target.address.trim()) errors.push('Management address is required.');
  if (!HARDWARE_PLATFORMS.includes(target.platform)) errors.push('Platform is not supported.');
  if (target.max_pages < 1 || target.max_pages > 32) errors.push('Page limit must be between 1 and 32.');
  if (target.max_response_size < 1024 || target.max_response_size > 16 * 1024 * 1024) errors.push('Response limit is outside the safe range.');
  if (target.max_items < 1 || target.max_items > 4096) errors.push('Item limit is outside the safe range.');
  if (target.protocol === 'ssh' && target.platform !== 'fabric-os') errors.push('SSH is only supported for Fabric OS.');
  if (target.platform === 'fabric-os' && target.protocol !== 'rest' && target.protocol !== 'ssh') errors.push('Fabric OS must explicitly select REST or SSH.');
  if (target.protocol !== 'ssh') {
    try {
      const address = new URL(target.address);
      if (address.protocol === 'http:' && !target.http.allow_insecure_http) errors.push('HTTP requires an explicit per-Target exception.');
      if (address.protocol !== 'http:' && address.protocol !== 'https:') errors.push('Management address must use HTTP or HTTPS.');
    } catch {
      errors.push('Management address must be a valid HTTP(S) URL.');
    }
  }
  const insecure = target.http.allow_insecure_http || target.http.allow_insecure_tls;
  if (insecure && !target.http.warning?.trim()) errors.push('An insecure transport exception requires a visible warning.');
  if (target.protocol === 'ssh' && target.ssh.expected_fingerprint && target.ssh.expected_fingerprint.trim().length < 8) errors.push('SSH fingerprint is too short.');
  return errors;
}
