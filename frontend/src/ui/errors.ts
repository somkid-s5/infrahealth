export type ValidationErrorPayload = {
  field?: string;
  code?: string;
  message?: string;
};

const messageMap: Array<[RegExp, string]> = [
  [/at least one filesystem path is required/i, "ต้องระบุเส้นทางระบบไฟล์อย่างน้อยหนึ่งรายการ เช่น / หรือ /u01"],
  [/filesystem path must be an absolute path/i, "เส้นทางระบบไฟล์ต้องขึ้นต้นด้วย /"],
  [/filesystem paths must be unique/i, "เส้นทางระบบไฟล์ต้องไม่ซ้ำกัน"],
  [/service name or sid is required/i, "ต้องระบุชื่อ Service หรือ SID ของฐานข้อมูล Oracle (ข้อความตัวอย่างในช่องยังไม่ใช่ค่าที่กรอก)"],
  [/service name contains unsupported characters/i, "ชื่อ Service ของ Oracle มีอักขระที่ไม่รองรับ"],
  [/sid contains unsupported characters/i, "SID ของ Oracle มีอักขระที่ไม่รองรับ"],
  [/database credential profile is required/i, "ต้องเลือกโปรไฟล์ Credential สำหรับฐานข้อมูล Oracle"],
  [/timeout must be greater than zero and no longer than 24 hours/i, "Timeout ต้องมากกว่า 0 และไม่เกิน 86400 วินาที"],

  [/a dns domain is required for domain credential profile mode/i, "ต้องระบุชื่อ DNS ของโดเมนสำหรับโหมด Credential Profile"],
  [/a domain controller hostname is required for domain credential profile mode/i, "ต้องระบุชื่อ Domain Controller สำหรับโหมด Credential Profile"],
  [/select a domain username\/password credential profile/i, "ต้องเลือก Credential Profile ที่มีชื่อผู้ใช้และรหัสผ่านของโดเมน"],
  [/select current windows identity or a domain credential profile/i, "เลือกบัญชี Windows ปัจจุบันหรือ Credential Profile ของโดเมน"],
  [/target name is required/i, "ต้องระบุชื่อ Target"],
  [/credential profile name is required/i, "ต้องระบุชื่อโปรไฟล์ Credential"],
  [/credential profile kind is required/i, "ต้องเลือกชนิด Credential"],
  [/credential profile kind is not supported/i, "ชนิด Credential นี้ยังไม่รองรับ"],
  [/credential username is required/i, "ต้องระบุชื่อผู้ใช้"],
  [/password is required for windows credential manager/i, "ต้องระบุรหัสผ่านสำหรับ Windows Credential Manager"],
  [/private key is required for ssh key credentials/i, "ต้องระบุคีย์ส่วนตัวสำหรับ Credential แบบ SSH key"],
  [/password or token is required for secretstore/i, "ต้องระบุรหัสผ่านหรือโทเคนสำหรับ SecretStore"],
  [/select a supported health checker/i, "โปรดเลือกชุดตรวจสุขภาพที่รองรับ"],
  [/endpoint is required/i, "ต้องระบุปลายทาง"],
  [/endpoint must not contain spaces/i, "ปลายทางต้องไม่มีช่องว่าง"],
  [/endpoint must be a valid host or url/i, "ปลายทางต้องเป็นชื่อเครื่องหรือ URL ที่ถูกต้อง"],
  [/credentials must be stored in a credential profile/i, "ให้เก็บข้อมูลยืนยันตัวตนไว้ในโปรไฟล์ Credential"],
  [/credential profile does not exist/i, "ไม่พบโปรไฟล์ Credential ที่เลือก"],
  [/target is participating in an active morning run/i, "Target นี้กำลังอยู่ในการตรวจตอนเช้า จึงยังดำเนินการไม่ได้"],
  [/credential profile was not found/i, "ไม่พบโปรไฟล์ Credential นี้"],
  [/target was not found/i, "ไม่พบ Target นี้"],
  [/a morning run is already active/i, "มีการตรวจตอนเช้าที่กำลังทำงานอยู่แล้ว"],
  [/no mock targets match the morning run/i, "ไม่พบ Target ที่ตรงกับการตรวจแบบจำลอง"],
  [/run snapshot was not found/i, "ไม่พบผลการตรวจที่ต้องการ"],
  [/write exported report/i, "ไม่สามารถบันทึกรายงานลงไฟล์ที่เลือกได้"],
  [/custom ca pem must be smaller than 1 mib/i, "ใบรับรอง Custom CA ต้องมีขนาดไม่เกิน 1 MiB"],
  [/custom ca pem must contain at least one certificate block/i, "Custom CA ต้องมีบล็อก CERTIFICATE อย่างน้อยหนึ่งบล็อก"],
  [/custom ca pem may contain only certificate blocks/i, "Custom CA ต้องมีเฉพาะบล็อก CERTIFICATE เท่านั้น"],
  [/custom ca pem contains an invalid certificate body/i, "เนื้อหาใบรับรอง Custom CA ไม่ถูกต้อง"],
];

export function localizeBackendMessage(value: unknown, fallback = "ไม่สามารถดำเนินการให้เสร็จได้"): string {
  const raw = value instanceof Error ? value.message : typeof value === "string" ? value : "";
  const trimmed = raw.trim();
  if (trimmed === "") return fallback;
  for (const [pattern, message] of messageMap) if (pattern.test(trimmed)) return message;
  if (/^[\u0E00-\u0E7F\s\d.,:;()'"“”‘’!?/%_-]+$/.test(trimmed)) return trimmed;
  return fallback;
}

export function localizeValidationMessage(error: ValidationErrorPayload, fallback = "ข้อมูลนี้ไม่ถูกต้อง"): string {
  return error.message ? localizeBackendMessage(error.message, fallback) : fallback;
}

export function validationErrorsByField(errors: readonly ValidationErrorPayload[]): Record<string, string> {
  return errors.reduce<Record<string, string>>((result, item) => {
    if (item.field) result[item.field] = localizeValidationMessage(item);
    return result;
  }, {});
}
