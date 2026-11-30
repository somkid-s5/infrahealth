import type { Page } from "@playwright/test";

const startedAt = "2026-09-18T07:00:00.000Z";
const completedAt = "2026-09-18T07:02:18.000Z";

const targets = [
  { id: "ref-memory", name: "memory-prod-01", checkerKey: "server.memory", endpoint: "memory-prod-01:22", enabled: true, configuration: { os: "linux" }, transport: { verifyTLS: true } },
  { id: "ref-ad", name: "ad-core-01", checkerKey: "active-directory", endpoint: "ad-core-01:389", enabled: true, configuration: { domain: "corp.example" }, transport: { verifyTLS: true } },
  { id: "ref-oracle", name: "oracle-prd-01", checkerKey: "oracle.database", endpoint: "oracle-prd-01:1521", enabled: true, configuration: { serviceName: "ORCL" }, transport: { verifyTLS: true } },
  { id: "ref-hardware", name: "hardware-rack-01", checkerKey: "hardware.management", endpoint: "https://hardware-rack-01", enabled: true, configuration: { platform: "redfish" }, transport: { verifyTLS: true } },
  { id: "ref-service", name: "service-checks-01", checkerKey: "service-checks", endpoint: "https://service-checks-01", enabled: true, configuration: { component: "http-health" }, transport: { verifyTLS: true } },
];

const results = [
  {
    runID: "reference-run-001", targetID: "ref-memory", checkerKey: "server.memory", status: "OK", startedAt, completedAt, durationMillis: 4200,
    summary: "Memory pressure is within the configured operating range.", collectionMethod: "SSH read-only", partial: false,
    findings: [], measurements: [
      { name: "total_gb", value: 64, unit: "GB" }, { name: "used_gb", value: 38.4, unit: "GB" },
      { name: "available_gb", value: 25.6, unit: "GB" }, { name: "free_gb", value: 18.2, unit: "GB" },
      { name: "used_percent", value: 60, unit: "%" }, { name: "available_percent", value: 40, unit: "%" }, { name: "free_percent", value: 28.4, unit: "%" },
    ], evidence: [{ label: "Kernel", value: "Linux 6.1" }],
  },
  {
    runID: "reference-run-001", targetID: "ref-ad", checkerKey: "active-directory", status: "WARNING", startedAt, completedAt, durationMillis: 7800,
    summary: "Replication is healthy with one partner approaching the warning age.", collectionMethod: "LDAP + RPC", partial: false,
    findings: [{ code: "AD-REPLICATION-AGE", title: "Replication age", detail: "One partner last replicated 42 minutes ago", severity: "WARNING" }], measurements: [
      { name: "controller", value: "ad-core-01" }, { name: "site", value: "Bangkok" }, { name: "global_catalog", value: "Yes" },
      { name: "ldap", value: "OK" }, { name: "smb", value: "OK" }, { name: "sysvol", value: "OK" }, { name: "netlogon", value: "OK" },
      { name: "replication_failures", value: 0 }, { name: "replication_age", value: 42, unit: "min" }, { name: "replication_partners", value: 4 },
    ], evidence: [{ label: "Domain", value: "corp.example" }],
  },
  {
    runID: "reference-run-001", targetID: "ref-oracle", checkerKey: "oracle.database", status: "WARNING", startedAt, completedAt, durationMillis: 6100,
    summary: "Oracle listener, database, tablespaces, FRA, accounts, and filesystems were collected.", collectionMethod: "Oracle SQL + pinned SSH", partial: false,
    findings: [
      { code: "tablespace.usage", title: "Tablespace usage is high", detail: "USERS is at 89.2%", severity: "WARNING" },
      { code: "account.password", title: "Database account requires attention", detail: "APP_OWNER has status EXPIRED", severity: "WARNING" },
      { code: "filesystem.usage", title: "Filesystem usage is high", detail: "/u02 is at 81.0%", severity: "WARNING" },
    ], measurements: [{ name: "oracle", value: {
      database: { databaseName: "ORCL", databaseState: "OPEN", databaseStatus: "ACTIVE", openMode: "READ WRITE" },
      tablespaces: [{ name: "SYSTEM", usedPercent: 42.5 }, { name: "USERS", usedPercent: 89.2 }],
      fra: { usedPercent: 44 },
      accounts: [{ username: "APP_OWNER", status: "EXPIRED" }],
      filesystems: [{ path: "/u01", usedPercent: 76 }, { path: "/u02", usedPercent: 81 }],
    } }], evidence: [
      { label: "listener:tcp", value: "reachable" },
      { label: "database:tablespaces", value: "tablespace usage" },
      { label: "database:accounts", value: "account status" },
      { label: "ssh:filesystem-usage-all", value: "all physical filesystems" },
    ],
  },
  {
    runID: "reference-run-001", targetID: "ref-hardware", checkerKey: "hardware.management", status: "CRITICAL", startedAt, completedAt, durationMillis: 9200,
    summary: "The management controller reported a degraded fan component.", collectionMethod: "Redfish", partial: true,
    findings: [{ code: "REDFISH-FAN", title: "Fan health", detail: "Fan 3 is degraded", severity: "CRITICAL" }], measurements: [
      { name: "asset_id", value: "SRV-RACK-01" }, { name: "vendor", value: "HPE" }, { name: "model", value: "ProLiant DL380" }, { name: "platform", value: "redfish" },
      { name: "reachability", value: "Reachable" }, { name: "component_count", value: 18 }, { name: "firmware_count", value: 12 }, { name: "evidence_count", value: 24 },
    ], evidence: [{ label: "Controller", value: "iLO 6" }],
  },
  {
    runID: "reference-run-001", targetID: "ref-service", checkerKey: "service-checks", status: "OK", startedAt, completedAt, durationMillis: 5300,
    summary: "HTTP endpoint returned status 200.", collectionMethod: "HTTPS", partial: false,
    findings: [], measurements: [{ name: "component", value: "http-health" }, { name: "component_type", value: "HTTP API Health" }], evidence: [{ label: "HTTP status", value: "200" }],
  },
];

const runSnapshot = {
  run: { id: "reference-run-001", scope: "ALL" as const, state: "COMPLETED" as const, startedAt, completedAt, overallStatus: "CRITICAL" as const, targetIDs: targets.map((target) => target.id) },
  targets,
  results,
};

const history = [{
  runID: runSnapshot.run.id, scope: runSnapshot.run.scope, state: runSnapshot.run.state, overallStatus: "CRITICAL" as const,
  startedAt, completedAt, durationMillis: 138000, targetCount: targets.length, resultCount: results.length, partial: true,
  counts: { ok: 2, warning: 2, critical: 1, unknown: 0 },
  results: results.map((result) => ({ targetID: result.targetID, targetName: result.targetID === "ref-hardware" ? `Asset. ${targets.find((target) => target.id === result.targetID)?.name ?? result.targetID}` : targets.find((target) => target.id === result.targetID)?.name ?? result.targetID, checkerKey: result.checkerKey, status: result.status as "OK" | "WARNING" | "CRITICAL" | "UNKNOWN", summary: result.summary, startedAt, completedAt, durationMillis: result.durationMillis, partial: result.partial })),
}];

const fixture = {
  dashboard: { configured: true, targetCount: targets.length, credentialCount: 3, activeRun: false },
  targets,
  profiles: [
    { id: "ref-profile-windows", name: "Operations Windows", kind: "Windows Credential Manager", accountHint: "svc-infra" },
    { id: "ref-profile-db", name: "Oracle Read Only", kind: "SecretStore", accountHint: "monitoring" },
    { id: "ref-profile-ssh", name: "Linux SSH", kind: "SSH key", accountHint: "healthcheck" },
  ],
  history,
  issues: [
    { targetID: "ref-hardware", targetName: "hardware-rack-01", checkerKey: "hardware.management", runID: runSnapshot.run.id, status: "CRITICAL" as const, summary: "The management controller reported a degraded fan component.", finding: "Fan 3 is degraded", occurredAt: completedAt, partial: true },
    { targetID: "ref-ad", targetName: "ad-core-01", checkerKey: "active-directory", runID: runSnapshot.run.id, status: "WARNING" as const, summary: "Replication is healthy with one partner approaching the warning age.", finding: "One partner last replicated 42 minutes ago", occurredAt: completedAt, partial: false },
  ],
  activity: [
    { id: "ref-event-1", kind: "run.completed", title: "Morning Run completed", detail: "5 Targets checked · 1 critical · 1 warning", runID: runSnapshot.run.id, at: completedAt },
    { id: "ref-event-2", kind: "configuration.saved", title: "Target configuration reviewed", detail: "Five Health Checker Targets are enabled", at: "2026-09-18T06:52:00.000Z" },
  ],
  report: { schemaVersion: 1, reportType: "morning-run", generatedAt: completedAt, run: runSnapshot.run, results },
};

export async function installReferenceFixture(page: Page, options: { runDelayMs?: number; memoryUnavailable?: boolean; hardwarePorts?: boolean; hardwareSummary?: boolean; fabricPorts?: boolean } = {}): Promise<void> {
  await page.addInitScript((reference) => {
    if(reference.fabricPorts){
      const result=reference.runSnapshot.results.find((item)=>item.checkerKey==="hardware.management")!;
      Object.assign(result,{checkerVersion:"hardware/3",status:"WARNING",partial:false,collectionMethod:"Fabric OS named SSH"});
      result.evidence=[];result.findings=[];result.measurements=[{name:"platform",value:"Fabric OS"},{name:"vendor",value:"Brocade"}];
      const add=(id:string,kind:string,name:string,status="OK",extra:Record<string,string>={})=>{for(const[key,value]of Object.entries({kind,name,status,...extra}))result.evidence.push({label:`component.${id}.${key}`,value});};
      for(let i=0;i<24;i++){const up=i>=1&&i<=8;add(`ssh:switchshow/Port ${i}`,"port",`Port ${i}`,up?"OK":"WARNING",{state:up?"Online":"No_Module",link_status:up?"LinkUp":"LinkDown",details:up?"":"No Ports on Demand license"});}
      for(let i=1;i<=9;i++)add(`ssh:tempshow/Sensor ${i}`,"temperature",`Sensor ${i}`);
      for(let i=1;i<=4;i++)add(`ssh:fanshow/${i}`,"fan",`Fan ${i}`);
      add("ssh:psshow/1","power","Power Supply 1");
      result.evidence.push({label:"hardware.coverage",value:JSON.stringify(["ports","switchshow","fanshow","psshow","tempshow"].map((id)=>({id,status:"OK"})))});
      reference.report.results=reference.runSnapshot.results;
      const row=reference.history[0].results.find((item)=>item.targetID===result.targetID)!;row.status="WARNING";row.partial=false;
    }
    if (reference.hardwareSummary) {
      const result=reference.runSnapshot.results.find((item)=>item.checkerKey==="hardware.management")!;
      result.evidence=[];
      const add=(id:string,kind:string,name:string,status="OK",extra:Record<string,string>={})=>{
        for(const [key,value] of Object.entries({kind,name,status,...extra})) result.evidence.push({label:`component.${id}.${key}`,value});
      };
      for(let i=1;i<=2;i++) add(`cpu${i}`,"cpu",`Processor ${i}`);
      for(let i=1;i<=8;i++) add(`ram${i}`,"memory",`proc1dimm${i}`);
      for(let i=1;i<=4;i++) add(`disk${i}`,"disk",`Disk ${i}`);
      for(let i=1;i<=2;i++) add(`power${i}`,"power",`Power Supply ${i}`);
      for(let i=1;i<=3;i++) add(`fan${i}`,"fan",`Fan ${i}`);
      add("/redfish/v1/Systems/1/BaseNetworkAdapters/2","controller","HPE Ethernet Adapter","WARNING");
      add("port1","port","Port 1","OK",{link_status:"LinkUp"});
      add("port2","port","Port 2","WARNING",{link_status:"LinkDown"});
      add("temp1","temperature","CPU temperature 1");
      add("aggregate","cpu","ProcessorSummary");
      add("empty","memory","proc1dimm9","UNKNOWN",{state:"Absent"});
      result.evidence.push({label:"hardware.coverage",value:JSON.stringify(["processors","memory","storage","power","thermal","network"].map((id)=>({id,status:"OK"})))});
      result.status="WARNING";result.partial=false;
      result.findings=[{code:"HARDWARE_INTERNAL",title:"Adapter health",detail:"NIC_STATE_INTERNAL_DETAIL",severity:"WARNING"}];
      reference.report.results=reference.runSnapshot.results;
      const historyResult=reference.history[0].results.find((item)=>item.targetID===result.targetID)!;
      historyResult.status="WARNING";historyResult.partial=false;
    }
	if (reference.hardwarePorts) {
		const result=reference.runSnapshot.results.find((item)=>item.checkerKey==="hardware.management")!;
		const id="/redfish/v1/Chassis/rack/NetworkAdapters/nic/NetworkPorts/2";
		result.evidence.push({label:`component.${id}.kind`,value:"port"},{label:`component.${id}.name`,value:"NIC Port 2"},{label:"hardware.coverage",value:JSON.stringify([{id:"network",status:"OK"}])});
		reference.report.results=reference.runSnapshot.results;
	}
    if (reference.memoryUnavailable) {
      const result = reference.runSnapshot.results.find((item) => item.checkerKey === "server.memory")!;
      result.status = "UNKNOWN";
      result.summary = "Memory evidence could not be collected";
      result.findings = [{ code: "COLLECTION", title: "CIM timeout", detail: "New-CimSession : Timed out", severity: "UNKNOWN" }];
      result.measurements = result.measurements.map((item) => ({ ...item, value: 0 }));
      reference.report.results = reference.runSnapshot.results;
      const historyResult = reference.history[0].results.find((item) => item.targetID === result.targetID)!;
      historyResult.status = "UNKNOWN";
      historyResult.summary = result.summary;
    }
    const host = globalThis as typeof globalThis & { infraHealth?: Record<string, unknown> };
    host.infraHealth = {
      getDashboard: async () => reference.dashboard,
      listTargets: async () => reference.targets,
      listCredentialProfiles: async () => reference.profiles,
      listHistory: async () => reference.history,
      listIssues: async () => reference.issues,
      listActivity: async () => reference.activity,
      observeTargetSSHFingerprint: async () => "SHA256:reference-fingerprint",
      confirmTargetSSHFingerprint: async (targetID: string) => reference.targets.find((target: { id: string }) => target.id === targetID),
      saveTarget: async (input: Record<string, unknown>) => ({ target: { ...input, id: input.id ?? "reference-target" }, validationErrors: [] }),
      deleteTarget: async () => undefined,
      saveCredentialProfile: async (input: Record<string, unknown>) => ({ profile: { id: input.id ?? "reference-profile", name: input.name, kind: input.kind, accountHint: input.accountHint }, validationErrors: [] }),
      deleteCredentialProfile: async () => undefined,
      testConnection: async () => ({ status: "OK", summary: "Connection verified by the deterministic reference fixture.", collectionMethod: "fixture" }),
      startRun: async (_plan: unknown, onProgress?: (event: Record<string, unknown>) => void) => {
        onProgress?.({ runID: reference.runSnapshot.run.id, phase: "RUNNING", total: reference.targets.length, completed: 0, remaining: reference.targets.length, partialFailures: 0, message: "Collecting reference evidence" });
        if (reference.runDelayMs > 0) await new Promise((resolve) => setTimeout(resolve, reference.runDelayMs));
        onProgress?.({ runID: reference.runSnapshot.run.id, phase: "COMPLETED", total: reference.targets.length, completed: reference.targets.length, remaining: 0, partialFailures: 1, message: "Reference run completed" });
        return reference.runSnapshot;
      },
      cancelRun: async () => undefined,
      listResultDetails: async (refs: Array<{runID: string; targetID: string}>) => refs.flatMap(({runID, targetID}) => {
        const result = reference.report.results.find((item) => item.targetID === targetID);
        return result ? [{ ...result, runID }] : [];
      }),
      exportRun: async (_runID: string, format: "json" | "html") => format === "json" ? JSON.stringify(reference.report) : "<html><body>Reference report</body></html>",
      saveRunExport: async (runID: string, format: "json" | "html") => ({ status: "saved", path: `${runID}.${format}` }),
      openConfiguration: () => undefined,
    };
  }, { ...fixture, runSnapshot, runDelayMs: options.runDelayMs ?? 0, memoryUnavailable: options.memoryUnavailable ?? false, hardwarePorts: options.hardwarePorts ?? false, hardwareSummary: options.hardwareSummary ?? false, fabricPorts: options.fabricPorts ?? false });
}

export async function captureReference(page: Page, name: string): Promise<void> {
  if (!process.env.UPDATE_REFERENCE_SCREENSHOTS) return;
  const { mkdirSync } = await import("node:fs");
  const { resolve } = await import("node:path");
  const directory = resolve(process.cwd(), "..", ".tooling", "visual-reference", "mock-faithful-ui-correction", "screenshots");
  mkdirSync(directory, { recursive: true });
  // Keep the reference artifact at the exact viewport contract. Long pages
  // remain scrollable in the browser; they are not silently converted into a
  // different full-page canvas during visual review.
  await page.screenshot({ path: resolve(directory, `${name}.png`), fullPage: false });
}
