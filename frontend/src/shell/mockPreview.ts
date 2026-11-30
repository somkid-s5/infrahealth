import { mapHistorySnapshot, type ActivityEvent, type ActiveIssue, type HistoryRow, type ProgressPayload, type RunSnapshotPayload, type ResultPayload } from "../operations/operations";
import type { DesktopConsoleService, Target, TargetInput, CredentialProfile, CredentialProfileInput, ConnectionResult } from "./service";
import type { ValidationErrorPayload } from "../ui/errors";

const startedAt = "2026-09-21T08:00:00.000Z";
const completedAt = "2026-09-21T08:03:18.000Z";
const previousStartedAt = "2026-09-20T08:00:00.000Z";
const previousCompletedAt = "2026-09-20T08:03:04.000Z";
const mockFingerprint = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA";

const targets: Target[] = [
  target("mock-memory-01", "demo-memory-01", "server.memory", "demo-memory-01:22", { os: "linux", port: "22" }),
  target("mock-memory-02", "demo-memory-02", "server.memory", "demo-memory-02:22", { os: "windows", windowsProtocol: "wsman" }),
  target("mock-ad-01", "demo-ad-01", "active-directory", "demo-ad-01:389", { domain: "corp.example", controller: "demo-ad-01" }),
  target("mock-ad-02", "demo-ad-02", "active-directory", "demo-ad-02:389", { domain: "corp.example", controller: "demo-ad-02" }),
  target("mock-oracle-01", "demo-db-01", "oracle.database", "demo-db-01:1521", { serviceName: "ORCL", filesystemPaths: "/, /u01" }),
  target("mock-oracle-02", "demo-db-02", "oracle.database", "demo-db-02:1521", { serviceName: "DEMODB", filesystemPaths: "/u01, /u02" }),
  target("mock-hardware-01", "demo-rack-01", "hardware.management", "https://demo-rack-01", { platform: "redfish", protocol: "https" }),
  target("mock-hardware-02", "demo-rack-02", "hardware.management", "https://demo-rack-02", { platform: "ilo-redfish", protocol: "redfish" }),
  target("mock-service-01", "demo-file-arrival", "service-checks", "sftp.example:22", { component: "inbound", folder: "/drop/inbound", filenamePattern: "*.csv" }),
  target("mock-service-02", "demo-api", "service-checks", "https://demo-api", { component: "http-health", expectedStatus: "200" }),
];

const profiles: CredentialProfile[] = [
  { id: "mock-profile-windows", name: "Operations Windows", kind: "Windows Credential Manager", accountHint: "svc-infra" },
  { id: "mock-profile-ssh", name: "Linux SSH Read-only", kind: "SSH key", accountHint: "healthcheck" },
  { id: "mock-profile-oracle", name: "Oracle Read-only", kind: "SecretStore", accountHint: "monitoring" },
  { id: "mock-profile-hardware", name: "Hardware Controller", kind: "Windows Credential Manager", accountHint: "svc-hardware" },
];

const latestSnapshot = createSnapshot("mock-run-latest", startedAt, completedAt);
const previousSnapshot = createSnapshot("mock-run-previous", previousStartedAt, previousCompletedAt);

function target(id: string, name: string, checkerKey: string, endpoint: string, configuration: Record<string, string>): Target {
  return { id, name, checkerKey, endpoint, enabled: true, configuration, transport: { verifyTLS: true } };
}

function createSnapshot(runID: string, runStartedAt: string, runCompletedAt: string): RunSnapshotPayload {
  const results = targets.map((item) => createResult(runID, item, runStartedAt, runCompletedAt));
  const statuses = results.map((item) => item.status);
  const overallStatus = statuses.includes("CRITICAL") ? "CRITICAL" : statuses.includes("WARNING") ? "WARNING" : "OK";
  return {
    run: { id: runID, scope: "ALL", state: "COMPLETED", startedAt: runStartedAt, completedAt: runCompletedAt, overallStatus, targetIDs: targets.map((item) => item.id) },
    targets: targets.map((item) => ({ ...item })),
    results,
  };
}

function createResult(runID: string, item: Target, runStartedAt: string, runCompletedAt: string): ResultPayload {
  let status = "OK";
  let summary = "การตรวจแบบอ่านอย่างเดียวอยู่ในเกณฑ์ปกติ";
  let durationMillis = 4200;
  let partial = false;
  let findings: ResultPayload["findings"] = [];
  let measurements: ResultPayload["measurements"] = [];
  let evidence: ResultPayload["evidence"] = [{ label: "แหล่งข้อมูล", value: "ข้อมูลจำลองเพื่อสาธิต UI" }];
  switch (item.id) {
    case "mock-memory-01":
      status = "OK";
      summary = "หน่วยความจำใช้งานปกติ พร้อมใช้งาน 25.6 GB";
      durationMillis = 4200;
      measurements = [{ name: "total_gb", value: 64, unit: "GB" }, { name: "used_gb", value: 38.4, unit: "GB" }, { name: "available_gb", value: 25.6, unit: "GB" }, { name: "free_gb", value: 18.2, unit: "GB" }, { name: "used_percent", value: 60, unit: "%" }, { name: "available_percent", value: 40, unit: "%" }, { name: "free_percent", value: 28.4, unit: "%" }];
      break;
    case "mock-memory-02":
      status = "WARNING";
      summary = "หน่วยความจำใช้งานสูงกว่าค่าเฝ้าระวังเล็กน้อย";
      durationMillis = 6100;
      findings = [{ code: "MEMORY-PRESSURE", title: "หน่วยความจำใกล้ระดับเฝ้าระวัง", detail: "การใช้งานหน่วยความจำอยู่ที่ 82% ในข้อมูลจำลอง", severity: "WARNING", context: { actual: 82, threshold: 80, unit: "%", comparison: "gt" } }];
      measurements = [{ name: "total_gb", value: 64, unit: "GB" }, { name: "used_gb", value: 52.5, unit: "GB" }, { name: "available_gb", value: 11.5, unit: "GB" }, { name: "free_gb", value: 2.1, unit: "GB" }, { name: "used_percent", value: 82, unit: "%" }, { name: "available_percent", value: 18, unit: "%" }, { name: "free_percent", value: 3.2, unit: "%" }];
      break;
    case "mock-ad-01":
      status = "WARNING";
      summary = "Replication ทำงานได้ แต่มี Partner หนึ่งตัวล่าช้า";
      durationMillis = 7800;
      findings = [{ code: "AD-REPLICATION-AGE", title: "อายุ Replication", detail: "Partner หนึ่งตัวทำ Replication ล่าสุดเมื่อ 42 นาทีที่แล้ว", severity: "WARNING", context: { actual: 42, threshold: 30, unit: "นาที", comparison: "gt" } }];
      measurements = [{ name: "controller", value: "demo-ad-01" }, { name: "ip_address", value: "192.0.2.11" }, { name: "site", value: "Demo Site" }, { name: "enabled", value: "Yes" }, { name: "global_catalog", value: "Yes" }, { name: "operating_system", value: "Windows Server 2022" }, { name: "operating_system_version", value: "10.0.20348" }, { name: "ldap", value: "OK" }, { name: "gc", value: "OK" }, { name: "smb", value: "OK" }, { name: "sysvol", value: "OK" }, { name: "netlogon", value: "OK" }, { name: "replication_failures", value: 0 }, { name: "replication_age", value: "42 min" }, { name: "replication_partners", value: 4 }];
      break;
    case "mock-ad-02":
      status = "OK";
      summary = "บริการ AD และการทำ Replication ทำงานปกติ";
      durationMillis = 4100;
      measurements = [{ name: "controller", value: "demo-ad-02" }, { name: "ip_address", value: "192.0.2.12" }, { name: "site", value: "Demo Site" }, { name: "enabled", value: "Yes" }, { name: "global_catalog", value: "Yes" }, { name: "operating_system", value: "Windows Server 2022" }, { name: "operating_system_version", value: "10.0.20348" }, { name: "ldap", value: "OK" }, { name: "gc", value: "OK" }, { name: "smb", value: "OK" }, { name: "sysvol", value: "OK" }, { name: "netlogon", value: "OK" }, { name: "replication_failures", value: 0 }, { name: "replication_age", value: "4 min" }, { name: "replication_partners", value: 4 }];
      break;
    case "mock-oracle-01":
      status = "OK";
      summary = "Listener และฐานข้อมูลพร้อมใช้งาน Tablespace ปกติ";
      durationMillis = 6100;
      measurements = [{ name: "oracle", value: {
        database: { databaseName: "ORCL", databaseState: "OPEN", databaseStatus: "ACTIVE", openMode: "READ WRITE" },
        tablespaces: [{ name: "SYSTEM", usedPercent: 42.5 }, { name: "USERS_DATA", usedPercent: 68 }],
        fra: { usedPercent: 44 },
        accounts: [{ username: "APP_OWNER", status: "OPEN" }],
        filesystems: [{ path: "/", usedPercent: 52 }, { path: "/u01", usedPercent: 46 }],
      } }];
      evidence = [
        { label: "listener:tcp", value: "reachable" },
        { label: "database:tablespaces", value: "tablespace usage" },
        { label: "database:accounts", value: "account status" },
        { label: "ssh:filesystem-usage-all", value: "all physical filesystems" },
      ];
      break;
    case "mock-oracle-02":
      status = "WARNING";
      summary = "Tablespace USERS_DATA ใช้งาน 88% ใกล้เกณฑ์เฝ้าระวัง";
      durationMillis = 5900;
      findings = [
        { code: "tablespace.usage", title: "Tablespace เกินเกณฑ์เฝ้าระวัง", detail: "USERS_DATA ใช้ไปแล้ว 88% (เกณฑ์เฝ้าระวัง 85%)", severity: "WARNING" },
        { code: "filesystem.usage", title: "ระบบไฟล์เกินเกณฑ์เฝ้าระวัง", detail: "/u02 ใช้ไปแล้ว 86% (เกณฑ์เฝ้าระวัง 80%)", severity: "WARNING" },
      ];
      measurements = [{ name: "oracle", value: {
        database: { databaseName: "DEMODB", databaseState: "OPEN", databaseStatus: "ACTIVE", openMode: "READ WRITE" },
        tablespaces: [{ name: "SYSTEM", usedPercent: 58 }, { name: "USERS_DATA", usedPercent: 88 }],
        fra: { usedPercent: 72 },
        accounts: [{ username: "APP_OWNER", status: "OPEN" }],
        filesystems: [{ path: "/u01", usedPercent: 64 }, { path: "/u02", usedPercent: 86 }],
      } }];
      evidence = [
        { label: "listener:tcp", value: "reachable" },
        { label: "database:tablespaces", value: "tablespace usage" },
        { label: "database:accounts", value: "account status" },
        { label: "ssh:filesystem-usage-all", value: "all physical filesystems" },
      ];
      break;
    case "mock-hardware-01":
      status = "CRITICAL";
      summary = "Controller รายงานพัดลมตัวที่ 3 ผิดปกติ";
      durationMillis = 9200;
      partial = true;
      findings = [{ code: "REDFISH-FAN", title: "สุขภาพพัดลม", detail: "Fan 3 อยู่ในสถานะ degraded", severity: "CRITICAL" }];
      measurements = [{ name: "asset_id", value: "SRV-RACK-01" }, { name: "overall", value: "CRITICAL" }, { name: "vendor", value: "HPE" }, { name: "model", value: "ProLiant DL380" }, { name: "platform", value: "redfish" }, { name: "reachability", value: "Reachable" }, { name: "component_count", value: 18 }, { name: "firmware_count", value: 12 }];
      break;
    case "mock-hardware-02":
      status = "WARNING";
      summary = "Controller พร้อมใช้งาน แต่มี Firmware ที่ควรทบทวน";
      durationMillis = 7200;
      findings = [{ code: "FIRMWARE-REVIEW", title: "Firmware review", detail: "มี Firmware 2 รายการที่เก่ากว่า baseline จำลอง", severity: "WARNING" }];
      measurements = [{ name: "asset_id", value: "SRV-RACK-02" }, { name: "overall", value: "WARNING" }, { name: "vendor", value: "HPE" }, { name: "model", value: "ProLiant DL360" }, { name: "platform", value: "ilo-redfish" }, { name: "reachability", value: "Reachable" }, { name: "component_count", value: 22 }, { name: "firmware_count", value: 14 }, { name: "firmware_review", value: 2 }];
      break;
    case "mock-service-01":
      measurements = [{ name: "component", value: "inbound-file" }, { name: "component_type", value: "SFTP File Arrival" }, { name: "latest_age_minutes", value: 18 }];
      break;
    case "mock-service-02":
      durationMillis = 5300;
      measurements = [{ name: "component", value: "http-health" }, { name: "component_type", value: "HTTP API Health" }, { name: "response_code", value: 200 }, { name: "business_date", value: "2026-09-21" }];
      break;
    default:
      measurements = [{ name: "total_gb", value: 64, unit: "GB" }, { name: "used_gb", value: 38.4, unit: "GB" }, { name: "available_gb", value: 25.6, unit: "GB" }, { name: "used_percent", value: 60, unit: "%" }, { name: "free_percent", value: 28.4, unit: "%" }];
  }
  return { schemaVersion: 1, checkerVersion: "mock-1.0", runID, targetID: item.id, checkerKey: item.checkerKey, status, startedAt: runStartedAt, completedAt: runCompletedAt, durationMillis, summary, findings, measurements, evidence, collectionMethod: "Mock read-only adapter", partial };
}

function historyRow(snapshot: RunSnapshotPayload): HistoryRow {
  return mapHistorySnapshot(snapshot) as HistoryRow;
}

function issuesFor(snapshot: RunSnapshotPayload): ActiveIssue[] {
  const names = new Map(snapshot.targets.map((item) => [item.id, item.name]));
  return snapshot.results.filter((item) => item.status !== "OK").map((item) => ({ targetID: item.targetID, targetName: names.get(item.targetID) ?? item.targetID, checkerKey: item.checkerKey, runID: snapshot.run.id, status: item.status as ActiveIssue["status"], summary: item.summary ?? "", finding: item.findings?.[0]?.detail, findingCode: item.findings?.[0]?.code, findingContext: item.findings?.[0]?.context, occurredAt: item.completedAt, partial: item.partial === true }));
}

function activities(): ActivityEvent[] {
  return [
    { id: "mock-event-run", kind: "run.completed", title: "การตรวจตอนเช้าเสร็จสิ้น", detail: "8 Targets checked · 1 critical · 3 warning", runID: latestSnapshot.run.id, at: completedAt },
    { id: "mock-event-config", kind: "configuration.saved", title: "ทบทวนการตั้งค่า Target", detail: "8 Health Checker Targets เปิดใช้งาน", at: "2026-09-21T06:52:00.000Z" },
    { id: "mock-event-fingerprint", kind: "fingerprint.confirmed", title: "ยืนยัน SSH fingerprint แล้ว", detail: "demo-memory-01", targetID: "mock-memory-01", at: "2026-09-21T05:40:00.000Z" },
    { id: "mock-event-export", kind: "report.exported", title: "ส่งออกรายงานแล้ว", detail: "mock-run-previous.json", runID: previousSnapshot.run.id, at: "2026-09-20T09:15:00.000Z" },
    { id: "mock-event-connection", kind: "connection.tested", title: "ทดสอบการเชื่อมต่อสำเร็จ", detail: "demo-db-01", targetID: "mock-oracle-01", at: "2026-09-21T07:20:00.000Z" },
  ];
}

function mockTargetValidation(input: TargetInput): ValidationErrorPayload[] {
  const errors: ValidationErrorPayload[] = [];
  
  if (!new Set(["server.memory", "active-directory", "oracle.database", "hardware.management", "service-checks"]).has(input.checkerKey)) errors.push({ field: "checkerKey", code: "unsupported", message: "Select a supported Health Checker" });
  if (!input.endpoint.trim()) errors.push({ field: "endpoint", code: "required", message: "Endpoint is required" });
  return errors;
}

function mockProfileValidation(input: CredentialProfileInput, existingKind?: CredentialProfile["kind"]): ValidationErrorPayload[] {
  const errors: ValidationErrorPayload[] = [];
  if (!input.name.trim()) errors.push({ field: "name", code: "required", message: "Credential Profile name is required" });
  if (!input.kind) errors.push({ field: "kind", code: "required", message: "Credential Profile kind is required" });
  else if (!["Windows Credential Manager", "SSH key", "SecretStore"].includes(input.kind)) errors.push({ field: "kind", code: "unsupported", message: "Credential Profile kind is not supported" });
  const requiresMaterial = !input.id || (existingKind !== undefined && existingKind !== input.kind);
  const supportedKind = ["Windows Credential Manager", "SSH key", "SecretStore"].includes(input.kind);
  if (requiresMaterial && supportedKind) {
    if (!input.username?.trim()) errors.push({ field: "username", code: "required", message: "Credential username is required" });
    if (input.kind === "Windows Credential Manager" && !input.password?.trim()) errors.push({ field: "password", code: "required", message: "Password is required for Windows Credential Manager" });
    if (input.kind === "SSH key" && !input.privateKey?.trim()) errors.push({ field: "privateKey", code: "required", message: "Private key is required for SSH key credentials" });
    if (input.kind === "SecretStore" && !input.password?.trim() && !input.token?.trim()) errors.push({ field: "password", code: "required_one_of", message: "Password or token is required for SecretStore" });
  }
  return errors;
}

export function createMockPreviewService(): DesktopConsoleService {
  let current = cloneSnapshot(latestSnapshot);
  let snapshotList = [cloneSnapshot(latestSnapshot), cloneSnapshot(previousSnapshot)];
  let currentTargets: Target[] = targets.map((item) => ({ ...item, configuration: { ...(item.configuration ?? {}) }, transport: { ...(item.transport ?? {}) } }));
  let currentProfiles = profiles.map((item) => ({ ...item }));
  let currentHistory = snapshotList.map(historyRow);
  let currentIssues = issuesFor(current);
  let currentActivity = activities();
  const snapshots = new Map(snapshotList.map((snapshot) => [snapshot.run.id, snapshot]));

  function snapshotFor(runID: string): RunSnapshotPayload | undefined {
    return snapshots.get(runID);
  }

  return {
    async saveConfigurationExport() { throw new Error("Config transfer requires the desktop application"); },
    async importConfiguration() { throw new Error("Config transfer requires the desktop application"); },
    async getDashboard() { return { configured: true, targetCount: currentTargets.length, credentialCount: currentProfiles.length, activeRun: false }; },
    async listTargets() { return currentTargets.map((item) => ({ ...item, configuration: { ...(item.configuration ?? {}) }, transport: { ...(item.transport ?? {}) } })); },
    async listCredentialProfiles() { return currentProfiles.map((item) => ({ ...item })); },
    async listHistory() { return currentHistory.map((item) => ({ ...item, counts: { ...item.counts }, results: item.results.map((result) => ({ ...result })) })); },
    async listIssues() { return currentIssues.map((item) => ({ ...item })); },
    async listActivity() { return currentActivity.map((item) => ({ ...item })); },
    async observeTargetSSHFingerprint() { return mockFingerprint; },
    async confirmTargetSSHFingerprint(targetID, fingerprint) {
      const item = currentTargets.find((targetItem) => targetItem.id === targetID);
      if (!item || fingerprint !== mockFingerprint) throw new Error("Mock fingerprint does not match the observed host key");
      item.transport = { ...(item.transport ?? {}), sshFingerprint: fingerprint };
      return { ...item };
    },
    async saveTarget(input: TargetInput) {
      if (!input.name.trim()) {
        let name = input.endpoint.trim();
        try { name = new URL(name.includes("://") ? name : `http://${name}`).hostname.replace(/^\[|\]$/g, ""); } catch { /* Validation reports invalid endpoints below. */ }
        input = { ...input, name };
      }
      const saved: Target = { ...input, id: input.id ?? `mock-target-${Date.now()}`, configuration: { ...(input.configuration ?? {}) }, transport: { ...(input.transport ?? {}) } };
      const validationErrors = mockTargetValidation(input);
      if (validationErrors.length > 0) return { target: { ...saved }, validationErrors };
      const index = currentTargets.findIndex((item) => item.id === saved.id);
      if (index >= 0) currentTargets[index] = saved;
      else currentTargets = [...currentTargets, saved];
      return { target: { ...saved }, validationErrors: [] };
    },
    async deleteTarget(targetID) { currentTargets = currentTargets.filter((item) => item.id !== targetID); },
    async saveCredentialProfile(input: CredentialProfileInput) {
      const saved: CredentialProfile = { id: input.id ?? `mock-profile-${Date.now()}`, name: input.name, kind: input.kind, accountHint: input.accountHint };
      const existing = currentProfiles.find((item) => item.id === input.id);
      if (input.id && !existing) {
        return { profile: { ...saved }, validationErrors: [{ field: "id", code: "not_found", message: "Credential Profile was not found" }] };
      }
      const validationErrors = mockProfileValidation(input, existing?.kind);
      if (validationErrors.length > 0) return { profile: { ...saved }, validationErrors };
      const index = currentProfiles.findIndex((item) => item.id === saved.id);
      if (index >= 0) currentProfiles[index] = saved;
      else currentProfiles = [...currentProfiles, saved];
      return { profile: { ...saved }, validationErrors: [] };
    },
    async deleteCredentialProfile(profileID) { currentProfiles = currentProfiles.filter((item) => item.id !== profileID); },
    async testConnection(targetID): Promise<ConnectionResult> {
      const item = currentTargets.find((targetItem) => targetItem.id === targetID);
      if (!item) throw new Error("Target was not found");
      return { status: item.id === "mock-hardware-01" ? "WARNING" : "OK", summary: "ทดสอบการเชื่อมต่อแบบจำลอง read-only สำเร็จ", collectionMethod: "Mock read-only adapter", checkedAt: new Date().toISOString() };
    },
    async startRun(plan, onProgress) {
      const scope = plan.scope || "TARGET";
      switch (scope) {
        case "TARGET":
          if (plan.targetIDs?.length !== 1 || !plan.targetIDs[0]?.trim()) throw new Error("Exactly one Target ID is required for a Target Morning Run");
          if (plan.checkerKey) throw new Error("A Target Morning Run cannot include a Health Checker selector");
          break;
        case "CHECKER":
          if (
            !plan.checkerKey ||
            !["server.memory", "active-directory", "oracle.database", "hardware.management", "service-checks"].includes(plan.checkerKey)
          ) {
            throw new Error("A supported Health Checker is required for a Checker Morning Run");
          }
          if (plan.targetIDs?.length) throw new Error("A Checker Morning Run cannot include Target IDs");
          break;
        case "ALL":
          if (plan.targetIDs?.length || plan.checkerKey) throw new Error("An All Targets Morning Run cannot include Target or Health Checker selectors");
          break;
        default:
          throw new Error(`Unsupported Morning Run scope ${String(plan.scope)}`);
      }
      const selected = currentTargets.filter((item) => item.enabled && (scope !== "TARGET" || plan.targetIDs?.includes(item.id)) && (scope !== "CHECKER" || item.checkerKey === plan.checkerKey));
      const sourceResults = current.results.filter((result) => selected.some((item) => item.id === result.targetID));
      if (selected.length === 0 || sourceResults.length === 0) throw new Error("No mock Targets match the Morning Run");
      const runID = `mock-run-${Date.now()}`;
      const runStarted = new Date().toISOString();
      const results: ResultPayload[] = [];
      for (let index = 0; index < sourceResults.length; index += 1) {
        const source = sourceResults[index];
        const item = selected.find((targetItem) => targetItem.id === source.targetID) ?? selected[0];
        onProgress?.({ runID, targetID: item.id, targetName: item.name, checkerKey: item.checkerKey, phase: "RUNNING", total: sourceResults.length, completed: index, remaining: sourceResults.length - index, partialFailures: 0, percent: Math.round((index / sourceResults.length) * 100), message: "กำลังอ่านข้อมูลจำลองแบบ read-only", at: new Date().toISOString() });
        await new Promise((resolve) => setTimeout(resolve, 35));
        const result = { ...source, runID, startedAt: runStarted, completedAt: new Date().toISOString() };
        results.push(result);
        onProgress?.({ runID, targetID: item.id, targetName: item.name, checkerKey: item.checkerKey, phase: "COMPLETED", total: sourceResults.length, completed: index + 1, remaining: sourceResults.length - index - 1, partialFailures: result.partial ? 1 : 0, percent: Math.round(((index + 1) / sourceResults.length) * 100), status: result.status, message: "อ่านข้อมูลจำลองเสร็จแล้ว", at: new Date().toISOString() });
      }
      const finished = new Date().toISOString();
      const snapshot: RunSnapshotPayload = { run: { id: runID, scope, state: "COMPLETED", startedAt: runStarted, completedAt: finished, overallStatus: results.some((result) => result.status === "CRITICAL") ? "CRITICAL" : results.some((result) => result.status === "WARNING") ? "WARNING" : "OK", targetIDs: selected.map((item) => item.id) }, targets: selected.map((item) => ({ ...item })), results };
      current = snapshot;
      snapshots.set(runID, snapshot);
      snapshotList = [snapshot, ...snapshotList];
      currentHistory = snapshotList.map(historyRow);
      currentIssues = issuesFor(snapshot);
      currentActivity = [{ id: `${runID}-event`, kind: "run.completed", title: "การตรวจตอนเช้าเสร็จสิ้น", detail: `${results.length} Targets checked · mock data`, runID, at: finished }, ...currentActivity];
      return cloneSnapshot(snapshot);
    },
    async cancelRun() {},
    async listResultDetails(refs) {
      return refs.flatMap(({ runID, targetID }) => {
        const result = snapshotFor(runID)?.results.find((item) => item.targetID === targetID);
        return result ? [{ ...result, runID }] : [];
      });
    },
    async exportRun(runID, format) {
      const snapshot = snapshotFor(runID);
      if (!snapshot) throw new Error("Run Snapshot was not found");
      const payload = { schemaVersion: 1, reportType: "morning-run", generatedAt: new Date().toISOString(), run: snapshot.run, results: snapshot.results.map((result) => ({ ...result, targetName: snapshot.targets.find((item) => item.id === result.targetID)?.name ?? result.targetID, endpoint: snapshot.targets.find((item) => item.id === result.targetID)?.endpoint })) };
      const json = JSON.stringify(payload, null, 2);
      if (format === "json") return json;
      return `<!doctype html><meta charset="utf-8"><title>Infra Health Mock Report</title><pre>${json.replaceAll("&", "&amp;").replaceAll("<", "&lt;")}</pre>`;
    },
    async saveRunExport(runID, format) {
      const content = await this.exportRun(runID, format);
      const blob = new Blob([content], { type: format === "json" ? "application/json" : "text/html" });
      const url = URL.createObjectURL(blob);
      const anchor = document.createElement("a");
      anchor.href = url;
      anchor.download = `infrahealth-${runID}.${format}`;
      anchor.click();
      URL.revokeObjectURL(url);
      return { status: "saved", path: `infrahealth-${runID}.${format}` };
    },
    openConfiguration() { window.dispatchEvent(new CustomEvent("infrahealth:configure")); },
  };
}

function cloneSnapshot(snapshot: RunSnapshotPayload): RunSnapshotPayload {
  return JSON.parse(JSON.stringify(snapshot)) as RunSnapshotPayload;
}

