export const pageLabels: Record<string, string> = {
  Dashboard: "ภาพรวม",
  Monitor: "การทำงาน",
  Systems: "ระบบ",
  Activity: "กิจกรรม",
  History: "ประวัติ",
  Issues: "ประเด็นที่ต้องตรวจสอบ",
  Inventory: "รายการตรวจสอบ",
  Configuration: "ตั้งค่า",
};

export const checkerLabels: Record<string, string> = {
  "server.memory": "หน่วยความจำเซิร์ฟเวอร์",
  "active-directory": "Active Directory",
  "oracle.database": "ฐานข้อมูล Oracle",
  "hardware.management": "การจัดการฮาร์ดแวร์",
  "service-checks": "Service Checks",
};

export const statusLabels: Record<string, string> = {
  OK: "ปกติ",
  WARNING: "เฝ้าระวัง",
  CRITICAL: "วิกฤต",
  UNKNOWN: "ไม่ทราบสถานะ",
};

export const operationLabels: Record<string, string> = {
  Ready: "พร้อมใช้งาน",
  Running: "กำลังทำงาน",
  Cancelling: "กำลังยกเลิก",
  "Timed out": "หมดเวลา",
  Cancelled: "ยกเลิกแล้ว",
  "Capability error": "ความสามารถไม่พร้อม",
  Success: "สำเร็จ",
  Failed: "ล้มเหลว",
};

export const operationDetails: Record<string, string> = {
  Ready: "ยังไม่มีการทำงาน",
  Running: "Worker กำลังเก็บหลักฐาน",
  Cancelling: "ส่งคำขอยกเลิกแล้ว งานที่ยังไม่เสร็จจะเป็นไม่ทราบสถานะ",
  "Timed out": "การทำงานใช้เวลานานเกินกำหนด งานที่ยังไม่เสร็จจะเป็นไม่ทราบสถานะ",
  Cancelled: "ยกเลิกการทำงานแล้ว งานที่ยังไม่เสร็จจะเป็นไม่ทราบสถานะ",
  "Capability error": "เครื่องนี้ไม่สามารถเตรียมความสามารถที่จำเป็นได้",
  Success: "การทำงานเสร็จสิ้นและมีผลลัพธ์พร้อมใช้งาน",
  Failed: "ไม่สามารถทำงานให้เสร็จได้",
};

export const activityLabels: Record<string, string> = {
  "Morning Run completed": "การตรวจตอนเช้าเสร็จสิ้น",
  "Target saved": "บันทึก Target แล้ว",
  "Target updated": "อัปเดต Target แล้ว",
  "Credential Profile saved": "บันทึกโปรไฟล์ Credential แล้ว",
  "Credential Profile updated": "อัปเดตโปรไฟล์ Credential แล้ว",
  "Target configuration reviewed": "ตรวจทานการตั้งค่า Target แล้ว",
};

export const activityDetails: Record<string, string> = {
  "5 Targets checked · 1 critical · 1 warning": "ตรวจ 5 Target · วิกฤต 1 · เฝ้าระวัง 1",
  "Five Health Checker Targets are enabled": "เปิดใช้งาน Target ชุดตรวจสุขภาพ 5 รายการ",
};

const progressMessageMap: Array<[RegExp, string]> = [
  [/collecting reference evidence/i, "กำลังรวบรวมหลักฐานอ้างอิง"],
  [/reference run completed/i, "การตรวจอ้างอิงเสร็จสิ้น"],
  [/collecting|reading|probing|checking|running/i, "กำลังตรวจสอบข้อมูลแบบ read-only"],
  [/completed|finished|done/i, "การตรวจ Target เสร็จสิ้น"],
  [/failed|failure|error|unavailable/i, "การตรวจ Target พบข้อผิดพลาด"],
];

export function pageLabel(key: string): string { return pageLabels[key] ?? key; }
export function checkerLabel(key: string): string { return checkerLabels[key] ?? key; }
export function statusLabelTh(status: string): string { return statusLabels[status.toUpperCase()] ?? status; }
export function operationLabelTh(label: string): string { return operationLabels[label] ?? label; }
export function operationDetailTh(label: string, fallback = ""): string { return operationDetails[label] ?? fallback; }
export function activityLabelTh(value: string): string { return activityLabels[value] ?? value; }
export function activityDetailTh(value: string): string { return activityDetails[value] ?? value; }
export function progressMessageTh(value: unknown, phase = ""): string {
  const message = String(value ?? "").trim();
  if (message === "") return phase.toUpperCase() === "COMPLETED" ? "การตรวจ Target เสร็จสิ้น" : "กำลังตรวจสอบข้อมูลแบบ read-only";
  if (/[฀-๿]/.test(message)) return message;
  for (const [pattern, localized] of progressMessageMap) if (pattern.test(message)) return localized;
  if (phase.toUpperCase() === "COMPLETED") return "การตรวจ Target เสร็จสิ้น";
  if (["FAILED", "ERROR", "CANCELLED"].includes(phase.toUpperCase())) return "การตรวจ Target หยุดก่อนเสร็จสิ้น";
  return "กำลังตรวจสอบข้อมูลแบบ read-only";
}
