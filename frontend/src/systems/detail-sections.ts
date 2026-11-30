import type { SystemsDetailRow } from "./common";

const labels: Record<string, string> = {
	coverage: "ความครบถ้วนของการตรวจ", coverageNotice: "ความครบถ้วนของการตรวจ", reason: "สาเหตุ", source: "แหล่งข้อมูล", link_status: "สถานะลิงก์", unused: "ไม่ใช้งาน",
  tablespaces: "Tablespaces", filesystems: "พื้นที่ดิสก์", accounts: "บัญชีฐานข้อมูล",
  pdbs: "PDB", components: "ส่วนประกอบ", firmware: "Firmware", findings: "ข้อค้นพบ / สาเหตุ",
  evidence: "หลักฐานการตรวจ", measurements: "ค่าที่วัด", database: "ข้อมูลฐานข้อมูล", fra: "FRA",
  name: "ชื่อ", path: "ตำแหน่ง", usedPercent: "ใช้แล้ว (%)", username: "บัญชี", status: "สถานะ",
  accountStatus: "สถานะบัญชี", expiryDate: "วันหมดอายุ", daysUntilExpiry: "เหลือ (วัน)", profile: "Profile",
  title: "ประเด็น", detail: "รายละเอียด", severity: "สถานะ", code: "รหัส", label: "รายการ", value: "ค่า", unit: "หน่วย",
  databaseName: "ชื่อฐานข้อมูล", databaseState: "DB State", databaseStatus: "DB Status", openMode: "Open Mode",
  databaseRole: "DB Role", instanceName: "Instance", version: "Version", hostName: "Host",
  spaceLimitBytes: "ความจุ (bytes)", spaceUsedBytes: "ใช้แล้ว (bytes)", collectionMethod: "วิธีการตรวจ",
};
export const detailLabel = (key: string) => labels[key] ?? key.replace(/([a-z])([A-Z])/g, "$1 $2").replace(/[_-]/g, " ");

export type DetailSection = { key: string; title: string; columns: string[]; rows: Record<string, string>[] };
export function detailSections(details: readonly SystemsDetailRow[]): DetailSection[] {
  const sections = new Map<string, { title: string; rows: Map<string, Record<string, string>> }>();
  for (const item of details) {
    const match = item.path.match(/^(.*)\[(\d+)\]\.([^\.\[\]]+)$/);
    const fact = item.path.match(/^(.*)\.(database|fra)\.([^\.\[\]]+)$/);
    const arrayName = match?.[1].split(".").pop();
    // Keep values from the same record together; never flatten all names and
    // percentages into an unrelated stream of repeated labels.
    const key = match ? match[1] : fact ? `${fact[1]}.${fact[2]}` : "facts";
    let section = sections.get(key);
    if (!section) {
      section = { title: match ? detailLabel(arrayName ?? key) : fact ? detailLabel(fact[2]) : "ข้อมูลระบบ", rows: new Map() };
      sections.set(key, section);
    }
    const rowKey = match ? match[2] : item.path;
    const row = section.rows.get(rowKey) ?? {};
    if (match) row[match[3]] = item.value;
    else { row.label = fact ? detailLabel(fact[3]) : detailLabel(item.path.split(".").slice(-2).join(" · ")); row.value = item.value; }
    section.rows.set(rowKey, row);
  }
  return [...sections].map(([key, section]) => ({
    key, title: section.title, rows: [...section.rows.values()],
    columns: [...new Set([...section.rows.values()].flatMap((row) => Object.keys(row)))],
  }));
}
