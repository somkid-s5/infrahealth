import { describe, expect, it } from 'vitest';

import { mapOracleResult } from './report';
import type { OracleResult } from './types';

const result: OracleResult = {
  schemaVersion: 'oracle.result.v1',
  checkerVersion: 'oracle-checker/1.0',
  target: { id: 'ora-01', name: 'Oracle 01', host: '192.0.2.10', port: 1521 },
  status: 'WARNING',
  summary: 'Passwords 3 warn',
  startedAt: '2026-09-16T08:00:00Z',
  completedAt: '2026-09-16T08:01:00Z',
  duration: 60000,
  collection: { method: 'test', database: true, listener: true, hostFilesystem: false },
  partial: false,
  findings: [],
  diagnostics: [],
  evidence: [],
  measurements: {
    pdbs: [],
    tablespaces: [],
    accounts: [{
      username: 'APP_OWNER',
      status: 'OPEN',
      expiryDate: '2026-09-28',
      lockDate: '2026-09-16T08:00:00Z',
      daysUntilExpiry: 12,
      daysSinceLock: 0,
      profile: 'APP_PROFILE',
    }],
    filesystems: [],
  },
};

describe('Oracle report account policy fields', () => {
  it('preserves sanitized lock details in the display view-model', () => {
    const mapped = mapOracleResult(result);
    const account = mapped.result.measurements.accounts[0];

    expect(account.lockDate).toBe('2026-09-16T08:00:00Z');
    expect(account.daysSinceLock).toBe(0);
    expect(mapped.targetLabel).toBe('Oracle 01');
    expect(mapped.displayStatus).toBe('warning');
  });
});
