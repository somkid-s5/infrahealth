import type { FindingContext, HealthStatus } from "../operations/operations";

function hasValue(value: unknown): boolean {
  return value !== undefined && value !== null && value !== "" && typeof value !== "object";
}

function displayValue(value: unknown): string {
  if (!hasValue(value)) return "—";
  if (typeof value === "number") return new Intl.NumberFormat("th-TH", { maximumFractionDigits: 2 }).format(value);
  if (typeof value === "boolean") return value ? "ใช่" : "ไม่ใช่";
  return String(value);
}

function comparisonLabel(comparison?: string): string {
  switch (comparison?.trim().toLowerCase()) {
    case "gt":
    case ">": return "มากกว่า";
    case "gte":
    case ">=": return "ตั้งแต่";
    case "lt":
    case "<": return "น้อยกว่า";
    case "lte":
    case "<=": return "ไม่เกิน";
    case "eq":
    case "=": return "เท่ากับ";
    default: return "ตามเกณฑ์";
  }
}

export function findingMeasurement(context?: FindingContext): string | undefined {
  if (!context || (!hasValue(context.actual) && !hasValue(context.threshold))) return undefined;
  const unit = context.unit ? context.unit === "%" ? "%" : ` ${context.unit}` : "";
  if (hasValue(context.actual) && hasValue(context.threshold)) {
    return `ใช้ ${displayValue(context.actual)}${unit} · เกณฑ์${comparisonLabel(context.comparison)} ${displayValue(context.threshold)}${unit}`;
  }
  if (hasValue(context.actual)) return `ค่าที่พบ ${displayValue(context.actual)}${unit}`;
  return `เกณฑ์ ${displayValue(context.threshold)}${unit}`;
}

export function findingGuidance(checkerKey: string, findingCode?: string, status: HealthStatus = "UNKNOWN"): string {
  const key = `${checkerKey} ${findingCode ?? ""}`.toLowerCase();
  if (key.includes("credential") || key.includes("auth") || key.includes("account")) {
    return "ตรวจสอบบัญชีและโปรไฟล์ Credential ที่ผูกกับ Target แล้วทดสอบการเชื่อมต่ออีกครั้ง";
  }
  if (key.includes("memory") || key.includes("capacity") || key.includes("disk") || key.includes("filesystem")) {
    return "ตรวจสอบความจุที่เหลือและ threshold ของ Target ก่อนส่งต่อให้ทีมที่รับผิดชอบเมื่อยังเกินเกณฑ์";
  }
  if (key.includes("service") || key.includes("listener") || key.includes("connection") || key.includes("network")) {
    return "ตรวจสอบชื่อบริการ ปลายทาง และการเชื่อมต่อจากเครื่องนี้ แล้วทดสอบ Target ซ้ำ";
  }
  if (key.includes("replication") || key.includes("database") || key.includes("oracle")) {
    return "ตรวจสอบสถานะระบบต้นทางและหลักฐานล่าสุด หากยังผิดปกติให้ส่งต่อทีมฐานข้อมูล";
  }
  if (status === "CRITICAL") return "ตรวจสอบ Target นี้ทันที และส่งต่อทีมที่รับผิดชอบหากยังไม่กลับสู่สถานะปกติ";
  if (status === "WARNING") return "ตรวจสอบรายละเอียดใน Systems และติดตามผลด้วยการตรวจซ้ำเมื่อพร้อม";
  return "เปิดรายละเอียดผลตรวจเพื่อดูหลักฐานเพิ่มเติม แล้วตรวจ Target นี้ซ้ำเมื่อพร้อม";
}
