import type { FindingContext, HealthStatus } from "../operations/operations";
import type { SystemsDetailRow } from "./common";
import type { HardwareOverview } from "./hardware-overview";

export type SystemWorkspaceRow = {
  hardware?: HardwareOverview;
  id: string;
  targetID: string;
  targetName: string;
  checkerKey: string;
  suite: string;
  status: HealthStatus;
  statusLabel: string;
  address: string;
  detail: string;
  duration: string;
  completedAt: string;
  finding: string;
  findingCode?: string;
  findingContext?: FindingContext;
  partial: boolean;
  transportWarning?: string;
  fields: Record<string, string>;
  details: SystemsDetailRow[];
};

export type SystemsSuite = {
  key: string;
  label: string;
  shortLabel: string;
  accent: string;
};

export type SystemsFieldColumn = {
  key: string;
  label: string;
};

/**
 * Suite colors are deliberately contextual. They identify the active checker
 * inside the Systems workspace and never replace the semantic health palette.
 */
export const systemsSuiteAccents = {
  "server.memory": "#e78db4",
  "active-directory": "#b59be9",
  "oracle.database": "#9db4ca",
  "hardware.management": "#8fd3b0",
  "service-checks": "#a9d9ee",
} as const;

export const systemsSuites: readonly SystemsSuite[] = [
  { key: "server.memory", label: "หน่วยความจำเซิร์ฟเวอร์", shortLabel: "หน่วยความจำ", accent: systemsSuiteAccents["server.memory"] },
  { key: "active-directory", label: "Active Directory", shortLabel: "Active Directory", accent: systemsSuiteAccents["active-directory"] },
  { key: "oracle.database", label: "ฐานข้อมูล Oracle", shortLabel: "Oracle", accent: systemsSuiteAccents["oracle.database"] },
  { key: "hardware.management", label: "การจัดการฮาร์ดแวร์", shortLabel: "ฮาร์ดแวร์", accent: systemsSuiteAccents["hardware.management"] },
  { key: "service-checks", label: "Service Checks", shortLabel: "Service Checks", accent: systemsSuiteAccents["service-checks"] },
];

export const systemsFieldColumns: Readonly<Record<string, readonly SystemsFieldColumn[]>> = {
  "server.memory": [
    { key: "Total", label: "ทั้งหมด" },
    { key: "Used", label: "ใช้แล้ว" },
    { key: "Available", label: "พร้อมใช้" },
    { key: "Free", label: "ว่าง" },
    { key: "Used %", label: "ใช้แล้ว %" },
    { key: "Available %", label: "พร้อมใช้ %" },
    { key: "Free %", label: "ว่าง %" },
  ],
  "active-directory": [
    { key: "Controller", label: "ตัวควบคุมโดเมน" },
    { key: "Enabled", label: "สถานะการเปิดใช้งาน" },
    { key: "GC", label: "GC" },
    { key: "Operating system", label: "ระบบปฏิบัติการ" },
    { key: "OS version", label: "เวอร์ชันระบบปฏิบัติการ" },
    { key: "LDAP", label: "LDAP" },
    { key: "SMB", label: "SMB" },
    { key: "SYSVOL", label: "SYSVOL" },
    { key: "NETLOGON", label: "NETLOGON" },
    { key: "Replication failures", label: "ความล้มเหลวการทำ Replication" },
    { key: "Replication age", label: "อายุการทำ Replication" },
    { key: "Replication partners", label: "คู่ Replication" },
  ],
  "oracle.database": [
    { key: "Listener", label: "Oracle Listener" },
    { key: "Database", label: "สถานะฐานข้อมูล" },
    { key: "Open mode", label: "โหมดเปิดฐานข้อมูล" },
    { key: "TS Max", label: "Tablespace ใช้สูงสุด" },
    { key: "TS Warn", label: "Tablespace เกินเกณฑ์ (จำนวน)" },
    { key: "FRA", label: "FRA ใช้ (%)" },
    { key: "PWD Warn", label: "บัญชีที่ต้องตรวจ (จำนวน)" },
    { key: "Disk Max", label: "Disk ใช้สูงสุด" },
    { key: "Disk Warn", label: "Disk เกินเกณฑ์ (จำนวน)" },
    { key: "Time", label: "ระยะเวลาตรวจ" },
    { key: "Finding", label: "ข้อค้นพบแรก" },
  ],
  "hardware.management": [
    { key: "Asset ID", label: "Asset ID" },
    { key: "Overall", label: "ภาพรวม" },
    { key: "Vendor", label: "ผู้ผลิต" },
    { key: "Model", label: "รุ่น" },
    { key: "Platform", label: "แพลตฟอร์ม" },
    { key: "Method", label: "วิธีการ" },
    { key: "Reachability", label: "การเข้าถึง" },
    { key: "Components", label: "ส่วนประกอบ" },
    { key: "Firmware", label: "เฟิร์มแวร์" },
    { key: "Evidence", label: "หลักฐาน" },
  ],
  "service-checks": [
    { key: "Component", label: "ส่วนประกอบ" },
    { key: "Detail", label: "รายละเอียด" },
  ],
};

export function systemsSuiteFields(checkerKey: string): readonly SystemsFieldColumn[] {
  return systemsFieldColumns[checkerKey] ?? [];
}

export function systemsSuite(checkerKey: string): SystemsSuite {
  return systemsSuites.find((suite) => suite.key === checkerKey) ?? {
    key: checkerKey,
    label: checkerKey,
    shortLabel: checkerKey,
    accent: "#b4bcc0",
  };
}

export type SystemsSummary = {
  total: number;
  healthy: number;
  attention: number;
  partial: number;
  latestCompletedAt: string;
};

/**
 * Summarize persisted statuses only. This intentionally does not evaluate
 * measurements or thresholds in the frontend.
 */
export function summarizeSystemRows(rows: readonly SystemWorkspaceRow[]): SystemsSummary {
  const timestamps = rows
    .map((row) => row.completedAt)
    .filter((value) => value !== "—")
    .sort((left, right) => right.localeCompare(left));

  return {
    total: rows.length,
    healthy: rows.filter((row) => row.status === "OK").length,
    attention: rows.filter((row) => row.status !== "OK").length,
    partial: rows.filter((row) => row.partial).length,
    latestCompletedAt: timestamps[0] ?? "—",
  };
}
