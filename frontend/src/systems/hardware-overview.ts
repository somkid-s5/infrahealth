import type { HealthStatus } from "../operations/operations";
import type { PersistedResult } from "../shell/pages/types";

type Component = { id: string; name: string; kind: string; status: HealthStatus; state: string; details: string; link_status: string; unused: boolean; missing: boolean; informational: boolean };
export type HardwarePart = { id: string; name: string; status: HealthStatus; note: string; informational: boolean };
export type HardwareGroup = { key: string; label: string; unit: string; count: number | null; status: HealthStatus; statusText: string; parts: HardwarePart[]; connections?: {connected: number; disconnected: number; unknown: number} };
export type HardwareOverview = { headline: string; overallSource?: string; componentFallback: boolean; total: number; incomplete: boolean; legacy: boolean; networkOutsideScope: boolean; groups: HardwareGroup[]; problems: string[]; switchPorts?: {total: number | null; connected: number; disconnected: number; unknown: number} };

const rank: Record<HealthStatus, number> = { OK: 0, UNKNOWN: 1, WARNING: 2, CRITICAL: 3 };
const status = (value: unknown): HealthStatus => ["OK", "WARNING", "CRITICAL", "UNKNOWN"].includes(String(value)) ? value as HealthStatus : "UNKNOWN";
export const hardwareStatusText = (value: HealthStatus): string => ({ OK: "ปกติ", WARNING: "ควรตรวจสอบ", CRITICAL: "มีปัญหา", UNKNOWN: "ยังตรวจไม่ได้" })[value];
const definitions = [
  { key: "cpu", label: "CPU", unit: "ตัว", coverage: ["processors"] },
  { key: "memory", label: "RAM", unit: "แถว", coverage: ["memory"] },
  { key: "disk", label: "Disk", unit: "ลูก", coverage: ["disks", "drives", "storage"] },
  { key: "power", label: "ชุดจ่ายไฟ (Power Supply)", unit: "ชุด", coverage: ["power", "psshow"] },
  { key: "fan", label: "พัดลม (Fan)", unit: "ตัว", coverage: ["thermal", "fans", "fanshow"] },
  { key: "network", label: "การ์ดเครือข่าย (NIC)", unit: "ใบ", coverage: ["network"] },
  { key: "controller", label: "ตัวควบคุมอุปกรณ์", unit: "ตัว", coverage: ["nodes", "controllers", "hardware"] },
  { key: "battery", label: "แบตเตอรี่สำรอง", unit: "ก้อน", coverage: ["storage"] },
  { key: "port", label: "พอร์ตเครือข่าย", unit: "พอร์ต", coverage: ["network", "ports", "switchshow"] },
  { key: "volume", label: "พื้นที่จัดเก็บ (Volume)", unit: "ชุด", coverage: ["volumes"] },
  { key: "temperature", label: "จุดตรวจอุณหภูมิ", unit: "จุด", coverage: ["thermal", "temperatures", "tempshow"] },
] as const;

function components(result: PersistedResult): Component[] {
  const records = new Map<string, Record<string, string>>();
  for (const entry of result.evidence) {
    const match = entry.label?.match(/^component\.(.+)\.(name|kind|status|state|details|link_status|unused|missing|informational)$/);
    if (!match) continue;
    const id = match[1].startsWith("/redfish/") ? match[1].replace(/\/$/, "") : match[1];
    const record = records.get(id) ?? {};
    if (match[2] !== "status" || !record.status || rank[status(entry.value)] >= rank[status(record.status)]) record[match[2]] = entry.value ?? "";
    records.set(id, record);
  }
  return [...records].map(([id, item]) => {
    let kind=item.kind || "other";let name=item.name || id;
    // Older snapshots incorrectly labelled numeric sensor rows as ports.
    if(kind==="port" && id.startsWith("ssh:") && !id.startsWith("ssh:switchshow/")) {
      kind=id.startsWith("ssh:tempshow/") ? "temperature" : id.startsWith("ssh:fanshow/") ? "fan" : id.startsWith("ssh:psshow/") ? "power" : "other";
      if(kind==="temperature") name=name.replace(/^Port\s*/i,"Sensor ");
    }
    return { id,name,kind,status:status(item.status),state:item.state||"",details:item.details||"",link_status:item.link_status||"",unused:item.unused==="true",missing:item.missing==="true"||/\b(absent|not present|notpresent|missing)\b/i.test(item.state||""),informational:item.informational==="true" };
  });
}

function category(component: Component): string | undefined {
  const text = `${component.id} ${component.name}`;
  if (component.informational && component.kind !== "port" && component.kind !== "controller") return undefined;
  // Aggregate health, redundancy groups and empty slots are not installed parts.
  if (component.missing || /AggregateHealthStatus|Summary|Redundancy|firmware/i.test(text) || /^(overall|system|systems|switch|switchstate|switchstatus|cluster|nodes|disks|volumes|controllers|storage|cpgs|ports|hardware|environment|capacity|node)$/i.test(component.name)) return undefined;
  if (/battery/i.test(text)) {
    // OEM container health can repeat at several levels without identifying
    // individual batteries. Count only records with an actual part identity.
    if (component.id.startsWith("redfish:") && /^Oem\./i.test(component.name)) return undefined;
    return "battery";
  }
  if (component.kind === "controller" && /networkadapter|ethernet|\bNIC\b|\bHBA\b/i.test(text)) return "network";
  if (definitions.some((definition) => definition.key === component.kind)) return component.kind;
  return undefined;
}

function partName(component: Component, key: string, index: number): string {
  const ram = component.name.match(/^proc(\d+)dimm(\d+)$/i);
  if (key === "memory" && ram) return `RAM ช่อง ${ram[2]} (CPU ${ram[1]})`;
  if (key === "cpu") return component.name.replace(/^Processor\s*/i, "CPU ");
  if (key === "memory") return component.name.replace(/^DIMM\s*/i, "RAM ช่อง ");
  if (key === "battery" && /Oem\.|SmartStorageBattery/i.test(component.name)) return `แบตเตอรี่สำรอง ${index + 1}`;
  if (key === "power" && /HpeServerPowerSupply|^power supply$/i.test(component.name)) return `ชุดจ่ายไฟ ${index + 1}`;
  if (key === "fan") return component.name.replace(/^Fan\s*/i, "พัดลม ");
  if (key === "temperature") return component.name.replace(/^(?:Sensor|Temperature)\s*/i, "จุดตรวจอุณหภูมิ ");
  if (key === "port" && /^Port\s/i.test(component.name)) return component.name.replace(/^Port\s*/i,"พอร์ต ");
  if (key === "port" && /^([\da-f]{2}:){5}[\da-f]{2}$/i.test(component.name)) return `พอร์ต ${component.name}`;
  return component.name;
}

function partNote(component: Component, vendorHealth: boolean): string {
  const down = /^(linkdown|down|offline|nolink)$/i.test(component.link_status.replace(/\s/g, ""));
  if (component.informational && component.status === "UNKNOWN") {
    const connection = down ? "ไม่ได้เชื่อมต่อ · " : /^(linkup|up|online)$/i.test(component.link_status) ? "เชื่อมต่อแล้ว · " : "";
    return `${connection}อุปกรณ์ไม่รายงานสุขภาพราย${component.kind === "port" ? "พอร์ต" : "ชิ้น"}`;
  }
  if (/laser_flt/i.test(`${component.state} ${component.details}`)) return `Laser_Flt: อุปกรณ์แจ้งปัญหา ควรตรวจสอบทันที${/no ports on demand license|ports on demand license not assigned/i.test(component.details) ? " · พอร์ตยังไม่ได้รับสิทธิ์ Ports on Demand" : ""}`;
  if (component.status === "CRITICAL") return down ? "ไม่ได้เชื่อมต่อและอุปกรณ์แจ้งปัญหา ควรตรวจสอบทันที" : "อุปกรณ์แจ้งปัญหา ควรตรวจสอบทันที";
  if (vendorHealth && component.status === "WARNING") return down ? "ไม่ได้เชื่อมต่อ และอุปกรณ์แจ้งเตือน ควรตรวจสอบเพิ่มเติม" : "อุปกรณ์แจ้งเตือน ควรตรวจสอบเพิ่มเติม";
  if (component.unused && down) return component.status === "OK" ? "ตั้งไว้ว่าไม่ได้ใช้งาน" : "ตั้งไว้ว่าไม่ได้ใช้งาน แต่อุปกรณ์ยังแจ้งเตือน";
  if (down && /no ports on demand license/i.test(component.details)) return "ไม่ได้เชื่อมต่อ พอร์ตนี้ยังไม่ได้เปิดสิทธิ์ใช้งาน";
  if (down && /no_module/i.test(component.state)) return "ไม่ได้เชื่อมต่อ ยังไม่ได้ใส่โมดูลรับส่งสัญญาณ";
  if (down) return "ไม่ได้เชื่อมต่อ ตรวจสอบว่าพอร์ตนี้เป็นพอร์ตที่ต้องใช้งานหรือไม่";
  if (component.status === "UNKNOWN") return "ยังอ่านสถานะของชิ้นนี้ไม่ได้";
  if (component.status === "WARNING") return "อุปกรณ์แจ้งเตือน ควรตรวจสอบเพิ่มเติม";
  if (/^(linkup|up|online)$/i.test(component.link_status)) return "เชื่อมต่อแล้ว";
  return "";
}

export function hardwareOverview(result: PersistedResult): HardwareOverview {
  const records = components(result);
  const grouped = new Map<string, Component[]>();
  for (const component of records) {
    const key = category(component);
    if (key) grouped.set(key, [...(grouped.get(key) ?? []), component]);
  }
  let coverage: Array<{ id: string; status: string; skipped?: boolean }> = [];
  try {
    const parsed: unknown = JSON.parse(result.evidence.find((item) => item.label === "hardware.coverage")?.value || "null");
    if (Array.isArray(parsed)) coverage = parsed.filter((item) => item !== null && typeof item === "object" && typeof item.id === "string" && typeof item.status === "string");
  } catch { /* Historical or incomplete evidence stays explicitly unverified. */ }
  const networkOutsideScope = coverage.some((check) => check.id === "network" && check.skipped === true);
  const platform = result.measurements.find((item) => item.name === "platform")?.value;
  const storageOrSwitch = /ontap|primera|3par|thinksystem|lenovo de|fabric/i.test(String(platform ?? ""));
  const isSwitch = /fabric/i.test(String(platform ?? ""));
  const isFabricSSH=isSwitch && (/ssh/i.test(result.collectionMethod ?? "") || records.some((item)=>item.id.startsWith("ssh:")));
  const version = Number(result.checkerVersion?.match(/^hardware\/(\d+)$/)?.[1]);
  const vendorHealth = version >= 8;
  const overallSource = result.evidence.find((entry) => entry.label === "hardware.overall-source")?.value;
  const componentFallback = version >= 16 && !overallSource;
  const oldFabricInventory=isFabricSSH && !(Number(result.checkerVersion?.match(/^hardware\/(\d+)$/)?.[1])>=3);
  const groups: HardwareGroup[] = definitions.flatMap((definition) => {
    const items = (grouped.get(definition.key) ?? []).sort((a, b) => a.id.localeCompare(b.id, undefined, { numeric: true }));
    const relevant = coverage.filter((check) => definition.coverage.some((id: string) => id === check.id) || (definition.key === "controller" && !storageOrSwitch && check.id === "storage"));
    const expected = (definition.key === "disk" && !isSwitch) || (!storageOrSwitch && ["cpu", "memory"].includes(definition.key)) || (definition.key !== "battery" && relevant.length > 0);
    if (items.length === 0 && !expected) return [];
    const parts = items.map((item, index) => ({ id: item.id, name: partName(item, definition.key, index), status: item.status, note: partNote(item, vendorHealth), informational: item.informational }));
    let severity: HealthStatus = items.length ? "OK" : "UNKNOWN";
    for (const part of parts) if (rank[part.status] > rank[severity]) severity = part.status;
    const complete = relevant.length > 0 && relevant.every((check) => check.status === "OK");
    if (!complete && severity === "OK") severity = "UNKNOWN";
    const problems = parts.filter((part) => part.status === "WARNING" || part.status === "CRITICAL").length;
    const unknown = parts.filter((part) => part.status === "UNKNOWN" && !part.informational).length;
    const unreported = parts.filter((part) => part.status === "UNKNOWN" && part.informational).length;
    let text = problems ? `มีปัญหา ${problems} ${definition.unit}${unknown ? ` · ยังตรวจไม่ได้ ${unknown} ${definition.unit}` : ""}`
      : severity === "OK" ? (result.partial ? "ปกติเท่าที่อ่านได้" : "ปกติทุกชิ้น") : unknown ? `ยังตรวจไม่ได้ ${unknown} ${definition.unit}` : "ยังตรวจไม่ครบ";
    if (unreported && !unknown && !problems) text = `ไม่มีสถานะรายชิ้น ${unreported} ${definition.unit}`;
    let connections: HardwareGroup["connections"];
    if (definition.key==="port" && items.length>0) {
      const connected=items.filter((item)=>/^(linkup|up|online)$/i.test(item.link_status)).length;
      const disconnected=items.filter((item)=>/^(linkdown|down|offline|nolink)$/i.test(item.link_status)).length;
      connections={connected,disconnected,unknown:items.length-connected-disconnected};
      if(connections.unknown>0 && severity==="OK") severity="UNKNOWN";
      text=`เชื่อมต่อ ${connected} · ไม่ได้เชื่อมต่อ ${disconnected}${connections.unknown ? ` · ไม่ระบุการเชื่อมต่อ ${connections.unknown}` : ""}`;
      if(unreported) text+=` · ไม่มีสถานะรายชิ้น ${unreported}`;
      if (severity==="CRITICAL") text+=" · มีพอร์ตที่ต้องตรวจสอบทันที";
      else if(unknown>connections.unknown) text+=` · ยังอ่านสถานะอุปกรณ์ไม่ได้ ${unknown}`;
    }
    const legacyPorts=definition.key==="port" && oldFabricInventory;
    if(legacyPorts) {text="ผลตรวจเดิมนับพอร์ตไม่ครบ กรุณาตรวจใหม่";severity="UNKNOWN";connections=undefined;}
    return [{ key: definition.key, label: definition.label, unit: definition.unit, count: legacyPorts ? null : parts.length || null, status: severity, statusText: text, parts,connections }];
  });
  const legacy = coverage.length === 0 || oldFabricInventory;
  if(isSwitch) groups.sort((a,b)=>(a.key==="port"?-1:b.key==="port"?1:0));
  const incomplete = result.partial || legacy || coverage.some((check) => check.status !== "OK" && !(check.id === "network" && check.skipped === true));
  const problems = groups.flatMap((group) => {
    const disconnected=vendorHealth ? [] : group.parts.filter((part)=>part.status==="WARNING" && part.note.startsWith("ไม่ได้เชื่อมต่อ"));
    const individual=group.parts.filter((part)=>(part.status==="WARNING"||part.status==="CRITICAL")&&!disconnected.includes(part)).map((part)=>`${group.label} · ${part.name}: ${part.note||hardwareStatusText(part.status)}`);
    return group.key==="port" && disconnected.length>0 ? [...individual,`พอร์ตที่ไม่ได้เชื่อมต่อ ${disconnected.length} พอร์ต — ตรวจสอบว่าเป็นพอร์ตที่ตั้งใจไม่ได้ใช้งานหรือไม่`] : [...individual,...disconnected.map((part)=>`${group.label} · ${part.name}: ${part.note}`)];
  });
  for (const finding of result.findings.filter((item) => item.severity === "UNKNOWN" && (item.code === "ilo-ams-not-detected" || item.code?.startsWith("threepar-checkhealth-") || item.code?.startsWith("primera-hardware-")))) {
    const message = finding.code?.startsWith("primera-hardware-") ? "ไม่มีผลสุขภาพ hardware หรือ checkhealth: ตรวจสอบ SSH fingerprint ในหน้าตั้งค่า Target แล้วตรวจใหม่" : [finding.title, finding.detail].filter(Boolean).join(" — ");
    if (message && !problems.includes(message)) problems.push(message);
  }
  for (const finding of result.findings.filter((item) => item.code?.startsWith("threepar-checkhealth-") && (item.severity === "WARNING" || item.severity === "CRITICAL"))) {
    const count = finding.detail?.match(/Reported count:\s*(\d+)/)?.[1];
    const title = finding.title ?? "";
    const description = /New alerts/i.test(title) ? `แจ้งเตือนใหม่ ${count ?? "ไม่ทราบจำนวน"} รายการ` : /Filesystems which are over 90% full/i.test(title) ? `พื้นที่ระบบไฟล์เกิน 90% ${count ?? "ไม่ทราบจำนวน"} รายการ` : /Missing SFPs/i.test(title) ? `ไม่พบ SFP ${count ?? "ไม่ทราบจำนวน"} จุด` : `${title}${count ? ` (${count} รายการ)` : ""}`;
    if (!problems.includes(description)) problems.push(description);
  }
  if (problems.length === 0) {
    for (const finding of result.findings.filter((item) => item.severity === "WARNING" || item.severity === "CRITICAL")) {
      const text = `${finding.code ?? ""} ${finding.title ?? ""} ${finding.detail ?? ""}`;
      const label = /fan/i.test(text) ? "พัดลม" : /memory|dimm|\bram\b/i.test(text) ? "RAM" : /processor|\bcpu\b/i.test(text) ? "CPU" : /disk|drive|storage/i.test(text) ? "อุปกรณ์จัดเก็บข้อมูล" : /power|supply/i.test(text) ? "ชุดจ่ายไฟ" : /network|nic|ethernet|link/i.test(text) ? "เครือข่าย" : "อุปกรณ์";
      const message = /link.?down/i.test(text) ? `${label}: มีพอร์ตที่ไม่ได้เชื่อมต่อ` : `${label}${finding.severity === "CRITICAL" ? "มีปัญหา ควรตรวจสอบทันที" : "แจ้งเตือน ควรตรวจสอบ"}`;
      if (!problems.includes(message)) problems.push(message);
    }
  }
  const persistedStatus = status(result.status);
  const warnings=records.filter((item)=>item.status==="WARNING"||item.status==="CRITICAL");
  const onlyDisconnectedPorts=!vendorHealth && warnings.length>0 && warnings.every((item)=>item.kind==="port" && item.status==="WARNING" && /^(linkdown|down|offline|nolink)$/i.test(item.link_status));
  const headline = overallSource ? `สุขภาพรวมที่อุปกรณ์รายงาน · ${hardwareStatusText(persistedStatus)}` : persistedStatus === "CRITICAL" ? "พบอุปกรณ์มีปัญหา ควรตรวจสอบทันที" : persistedStatus === "WARNING" ? (onlyDisconnectedPorts ? "มีพอร์ตที่ยังไม่ได้เชื่อมต่อ" : "พบอุปกรณ์ที่ควรตรวจสอบ") : incomplete || persistedStatus === "UNKNOWN" ? "ยังสรุปว่าปกติทั้งหมดไม่ได้" : networkOutsideScope ? "ปกติ · ตรวจครบตามขอบเขต" : vendorHealth ? "ไม่พบปัญหาจากข้อมูลสุขภาพที่อุปกรณ์รายงาน" : "อุปกรณ์ที่ตรวจพบปกติทั้งหมด";
  const portGroup=groups.find((group)=>group.key==="port");
  const switchPorts=isSwitch && portGroup ? {total:portGroup.count,connected:portGroup.connections?.connected??0,disconnected:portGroup.connections?.disconnected??0,unknown:portGroup.connections?.unknown??(portGroup.count??0)} : undefined;
  return { headline, overallSource, componentFallback, total: groups.filter((group) => !["port", "temperature", "volume"].includes(group.key)).reduce((total, group) => total + (group.count ?? 0), 0), incomplete, legacy, networkOutsideScope, groups, problems,switchPorts };
}
