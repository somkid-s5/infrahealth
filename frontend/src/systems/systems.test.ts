import { describe, expect, it } from "vitest";
import type { ADRunResult } from "../activedirectory/types";
import type { HardwareResult } from "../hardware/types";
import type { MemoryRunSnapshot } from "../memory/types";
import type { OracleResult } from "../oracle/types";
import type { ServiceChecksResult } from "../servicechecks/types";
import { activeDirectoryDetails, activeDirectoryRows, omitActiveDirectorySiteFields } from "./active-directory";
import { flattenDisplayDetails, systemsStatusLabel } from "./common";
import { adaptHardwareResult } from "./hardware";
import { memoryDetails, memoryRows } from "./memory";
import { adaptOracleResult, oracleWorkspaceSummary } from "./oracle";
import { adaptServiceChecksComponent, serviceChecksDetails } from "./service-checks";
import { systemsSuiteFields, systemsSuites, summarizeSystemRows, type SystemWorkspaceRow } from "./workspace";

describe("Systems sidecar adaptors", () => {
  it("unwraps persisted Oracle measurements into the values shown by the legacy table", () => {
    expect(oracleWorkspaceSummary({
      measurements: [{
        name: "oracle",
        value: {
          database: { databaseState: "OPEN", databaseStatus: "ACTIVE", openMode: "READ WRITE" },
          tablespaces: [{ name: "SYSTEM", usedPercent: 51.25 }, { name: "USERS", usedPercent: 89.2 }],
          fra: { usedPercent: 0 },
          accounts: [{ username: "APP_OWNER", status: "OPEN" }],
          filesystems: [{ path: "/u01", usedPercent: 76 }, { path: "/u02", usedPercent: 91 }],
        },
      }],
      evidence: [
        { label: "listener:tcp", value: "reachable" },
        { label: "database:tablespaces_fallback", value: "tablespace usage" },
        { label: "database:accounts", value: "account status" },
        { label: "ssh:filesystem-usage-all", value: "all filesystems" },
      ],
      findings: [
        { code: "tablespace.usage", severity: "WARNING" },
        { code: "account.password", severity: "WARNING" },
        { code: "filesystem.usage", severity: "CRITICAL" },
      ],
    })).toEqual({
      listener: "OK",
      databaseState: "OPEN",
      openMode: "READ WRITE",
      tablespaceMax: "89.2%",
      tablespaceWarnings: "1",
      fra: "0.0%",
      passwordWarnings: "1",
      diskMax: "91.0%",
      diskWarnings: "1",
    });
  });

  it("keeps uncollected Oracle measurements distinct from zero-valued metrics", () => {
    expect(oracleWorkspaceSummary({
      measurements: [{ name: "oracle", value: { database: { databaseState: "OPEN" } } }],
      evidence: [{ label: "listener:tcp", value: "unreachable" }],
      findings: [],
    })).toEqual({
      listener: "FAIL",
      databaseState: "OPEN",
      openMode: "—",
      tablespaceMax: "—",
      tablespaceWarnings: "—",
      fra: "—",
      passwordWarnings: "—",
      diskMax: "—",
      diskWarnings: "—",
    });
  });

  it("builds stable memory rows from persisted snapshots without mutating them", () => {
    const snapshot: MemoryRunSnapshot = {
      schema_version: 1,
      id: "run-1",
      checker: "server-memory",
      scope: "ALL",
      completed_at: "2026-09-18T01:00:00Z",
      duration_ms: 12,
      status: "WARNING",
      results: [{
        schema_version: 1,
        checker: "server-memory",
        checker_version: "1",
        target_id: "srv-1",
        target_name: "Server 1",
        host: "10.0.0.1",
        status: "WARNING",
        summary: "Low available memory",
        duration_ms: 12,
        measurements: { total_bytes: 8 * 1024 ** 3, used_percent: 75.4 },
        has_measurements: true,
        findings: [{ code: "memory.low", status: "WARNING", message: "Low available memory" }],
        evidence: { source: "ssh" },
      }],
    };
    const original = JSON.stringify(snapshot);
    const rows = memoryRows([snapshot]);
    expect(rows[0]).toMatchObject({ id: "run-1:srv-1", total: "8.00 GB", usedPercent: "75%", statusLabel: "เฝ้าระวัง" });
    expect(rows[0].finding).toBe("Low available memory");
    expect(JSON.stringify(snapshot)).toBe(original);
    expect(memoryDetails(snapshot.results[0])).toEqual(expect.arrayContaining([
      expect.objectContaining({ path: "details.measurements.total_bytes" }),
      expect.objectContaining({ path: "details.evidence.source", value: "ssh" }),
    ]));
  });

  it("adapts SERVICE-CHECKS components and flattens persisted evidence", () => {
    const result: ServiceChecksResult = {
      schemaVersion: 1,
      checkerVersion: "service/1",
      checkerKey: "service-checks",
      startedAt: "2026-09-18T01:00:00Z",
      completedAt: "2026-09-18T01:00:01Z",
      durationMillis: 1000,
      status: "WARNING",
      summary: "Partial evidence",
      partial: true,
      collectionMethod: "read-only",
      components: [{
        schemaVersion: 1,
        checkerVersion: "service/1",
        componentId: "web-1",
        componentType: "weblogic-runtime",
        targetAddress: "https://example.test:7002",
        status: "WARNING",
        startedAt: "2026-09-18T01:00:00Z",
        completedAt: "2026-09-18T01:00:01Z",
        durationMillis: 1000,
        summary: "Runtime warning",
        collectionMethod: "https",
        partial: true,
        measurements: { state: "RUNNING" },
        evidence: [{ label: "version", value: "14" }],
      }],
    };
    expect(adaptServiceChecksComponent(result.components[0])).toMatchObject({ component: "WebLogic Runtime", statusLabel: "เฝ้าระวัง", partial: true });
    expect(serviceChecksDetails(result.components[0])).toEqual(expect.arrayContaining([
      expect.objectContaining({ path: "details.evidence[0].label", value: "version" }),
      expect.objectContaining({ path: "details.measurements.state", value: "RUNNING" }),
    ]));
  });

  it("preserves Oracle collection facts and does not manufacture thresholds", () => {
    const result: OracleResult = {
      schemaVersion: "oracle.result.v1",
      checkerVersion: "oracle/1",
      target: { id: "ora-1", name: "Oracle 1", host: "db.test", port: 1521 },
      status: "OK",
      summary: "Collected",
      startedAt: "2026-09-18T01:00:00Z",
      completedAt: "2026-09-18T01:00:01Z",
      duration: 1_000_000_000,
      collection: { method: "sql+ssh", database: true, listener: true, hostFilesystem: true },
      partial: false,
      findings: [],
      diagnostics: [],
      evidence: [],
      measurements: {
        database: { cdb: true, databaseStatus: "OPEN", openMode: "READ WRITE" },
        pdbs: [], tablespaces: [{ name: "USERS", usedPercent: 99 }], fra: { spaceLimitBytes: 1, spaceUsedBytes: 1, spaceReclaimableBytes: 0, usedPercent: 99, fileCount: 1 },
        accounts: [{ username: "APP", status: "OPEN" }], filesystems: [],
      },
    };
    expect(adaptOracleResult(result)).toMatchObject({ listener: "Collected", database: "OPEN", openMode: "READ WRITE", tablespaces: "1 tablespace collected", fra: "99.0% used" });
  });

  it("maps hardware evidence and makes transport failure visible", () => {
    const result: HardwareResult = {
      schema_version: "hardware.v1", checker_version: "hardware/1", target_id: "hw-1", target_name: "Chassis 1", address: "https://192.0.2.1:443/redfish/v1", vendor: "Vendor", model: "Model", platform: "redfish", status: "UNKNOWN", summary: "Timed out", findings: [], components: [], inventory: {}, firmware: [], evidence: [],
      collection: { method: "redfish", protocol: "redfish", endpoint_count: 0, page_count: 0, response_bytes: 0, truncated: false, authenticated: false, tls_verified: true, insecure_transport: false }, partial: true, missing: [], unsupported: [], failure: { kind: "timeout", code: "timeout", message: "Timed out", retryable: true }, started_at: "2026-09-18T01:00:00Z", completed_at: "2026-09-18T01:00:01Z", duration_ns: 1_000_000,
    };
    expect(adaptHardwareResult(result)).toMatchObject({ address: "192.0.2.1", reachability: "Unavailable", statusLabel: "ไม่ทราบสถานะ", partial: true });
  });

  it("maps AD capability states, controller details, and redacts secret-shaped detail keys", () => {
    const run: ADRunResult = {
      schemaVersion: 1, checkerVersion: "ad/1", domain: { dnsName: "corp.test", sites: [] }, capabilities: { domainJoined: true, powerShellAvailable: true, activeDirectoryModuleAvailable: true, repadminAvailable: true, permissionReady: true, diagnostics: [] }, status: "OK", summary: "Collected", partial: false, duration: 1_000_000_000,
      controllers: [{ schemaVersion: 1, checkerVersion: "ad/1", controller: { hostname: "dc-1", ipAddress: "10.0.0.2", isGlobalCatalog: true, enabled: true }, status: "OK", summary: "Healthy", ldap: { status: "OK", known: true }, smb: { status: "OK", known: true }, services: {}, shares: { SYSVOL: { name: "SYSVOL", status: "OK", known: true, available: true }, NETLOGON: { name: "NETLOGON", status: "OK", known: true, available: true } }, replication: { available: true, partial: false, failures: 0, partners: 2, details: [{ sourceDSA: "dc-1", sourceSite: "HQ", destinationDSA: "dc-2", destinationSite: "DR", failureCount: 0 }] }, findings: [], collectionMethod: "PowerShell", partial: false, completedAt: "2026-09-18T01:00:01Z", duration: 1_000_000_000 }],
    };
    expect(activeDirectoryRows(run)[0]).toMatchObject({ controller: "dc-1", ldap: "ปกติ", smb: "ปกติ", sysvol: "ปกติ", replication: "0 failures · 2 partners" });
    expect(activeDirectoryDetails(run, run.controllers[0])).toEqual(expect.arrayContaining([
      expect.objectContaining({ path: "details.controller[0].Domain", value: "corp.test" }),
    ]));
    expect(activeDirectoryDetails(run, run.controllers[0]).some((row) => /site/i.test(row.path))).toBe(false);
    expect(flattenDisplayDetails({ password: "secret", nested: { token: "abc" } })).toEqual(expect.arrayContaining([
      expect.objectContaining({ path: "details.password", value: "[REDACTED]" }),
      expect.objectContaining({ path: "details.nested.token", value: "[REDACTED]" }),
    ]));
    expect(systemsStatusLabel("degraded")).toBe("เฝ้าระวัง");
  });

  it("removes Site data at every level from Active Directory evidence", () => {
    expect(omitActiveDirectorySiteFields({
      controller: { site: "HQ", enabled: true },
      replication: [{ sourceSite: "HQ", destination_site: "DR", failures: 0 }],
      sites: ["HQ", "DR"],
    })).toEqual({
      controller: { enabled: true },
      replication: [{ failures: 0 }],
    });
  });

  it("keeps suite identity contextual and exposes the real field contract for every suite", () => {
    expect(systemsSuites.map((suite) => suite.key)).toEqual([
      "server.memory",
      "active-directory",
      "oracle.database",
      "hardware.management",
      "service-checks",
    ]);
    expect(systemsSuites.map((suite) => suite.accent)).toEqual([
      "#e78db4",
      "#b59be9",
      "#9db4ca",
      "#8fd3b0",
      "#a9d9ee",
    ]);
    expect(systemsSuiteFields("server.memory").map((field) => field.key)).toEqual([
      "Total",
      "Used",
      "Available",
      "Free",
      "Used %",
      "Available %",
      "Free %",
    ]);
    const adFields = systemsSuiteFields("active-directory").map((field) => field.key);
    expect(adFields).toContain("Enabled");
    expect(adFields).toContain("Operating system");
    expect(adFields).toContain("OS version");
    expect(adFields).toContain("Replication partners");
    expect(adFields).not.toContain("Site");
    expect(systemsSuiteFields("oracle.database").map((field) => field.key)).toEqual([
      "Listener",
      "Database",
      "Open mode",
      "TS Max",
      "TS Warn",
      "FRA",
      "PWD Warn",
      "Disk Max",
      "Disk Warn",
      "Time",
      "Finding",
    ]);
    expect(systemsSuiteFields("hardware.management").map((field) => field.key)).toContain("Reachability");
    expect(systemsSuiteFields("hardware.management").map((field) => field.key)).toContain("Asset ID");
    expect(systemsSuiteFields("service-checks").map((field) => field.key)).toEqual(["Component", "Detail"]);
  });

  it("summarizes persisted statuses without deriving health from measurements", () => {
    const base = {
      targetID: "target",
      targetName: "Target",
      checkerKey: "server.memory",
      suite: "Server Memory",
      address: "host",
      detail: "Persisted summary",
      duration: "1s",
      finding: "—",
      fields: {},
      details: [],
      transportWarning: undefined,
    } satisfies Omit<SystemWorkspaceRow, "id" | "status" | "statusLabel" | "completedAt" | "partial">;
    const rows: SystemWorkspaceRow[] = [
      { ...base, id: "healthy", status: "OK", statusLabel: "ปกติ", completedAt: "2026-09-18T02:00:00Z", partial: false },
      { ...base, id: "warning", status: "WARNING", statusLabel: "เฝ้าระวัง", completedAt: "2026-09-18T01:00:00Z", partial: true },
      { ...base, id: "unknown", status: "UNKNOWN", statusLabel: "ไม่ทราบสถานะ", completedAt: "—", partial: false },
    ];

    expect(summarizeSystemRows(rows)).toEqual({
      total: 3,
      healthy: 1,
      attention: 2,
      partial: 1,
      latestCompletedAt: "2026-09-18T02:00:00Z",
    });
  });
});
