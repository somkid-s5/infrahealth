export type TargetTransport = {
  verifyTLS?: boolean;
  allowInsecureHTTP?: boolean;
  allowInsecureTLS?: boolean;
  customCAPEM?: string;
  sshFingerprint?: string;
  acceptUnknownSSHHostKeys?: boolean;
  [key: string]: unknown;
};

export const MAX_CUSTOM_CA_PEM_LENGTH = 1024 * 1024;

const certificateBlockPattern = /-----BEGIN CERTIFICATE-----\s*([A-Za-z0-9+/=\s]+?)\s*-----END CERTIFICATE-----/g;

export function normalizeCustomCAPEM(value: unknown): string {
  return typeof value === "string" ? value.replace(/\r\n?/g, "\n").trim() : "";
}

export function validateCustomCAPEM(value: unknown): string {
  const pem = normalizeCustomCAPEM(value);
  if (pem === "") return "";
  if (pem.length > MAX_CUSTOM_CA_PEM_LENGTH) return "ใบรับรอง Custom CA ต้องมีขนาดไม่เกิน 1 MiB";

  const blocks = [...pem.matchAll(certificateBlockPattern)];
  if (blocks.length === 0) return "Custom CA ต้องมีบล็อก CERTIFICATE อย่างน้อยหนึ่งบล็อก";

  const remainder = pem.replace(/-----BEGIN CERTIFICATE-----\s*([A-Za-z0-9+/=\s]+?)\s*-----END CERTIFICATE-----/g, "").trim();
  if (remainder !== "") return "Custom CA ต้องมีเฉพาะบล็อก CERTIFICATE เท่านั้น";

  for (const block of blocks) {
    const body = block[1].replace(/\s/g, "");
    if (body === "" || body.length % 4 !== 0 || !/^[A-Za-z0-9+/]+={0,2}$/.test(body)) {
      return "เนื้อหาใบรับรอง Custom CA ไม่ถูกต้อง";
    }
  }
  return "";
}

export function isTransportFlag(value: unknown): boolean {
  return value === true || value === "true";
}

export function hasInsecureTransport(transport?: TargetTransport): boolean {
  return isTransportFlag(transport?.allowInsecureHTTP) || isTransportFlag(transport?.allowInsecureTLS) || isTransportFlag(transport?.acceptUnknownSSHHostKeys);
}

export function transportRiskLabels(transport?: TargetTransport): string[] {
  const labels: string[] = [];
  if (isTransportFlag(transport?.allowInsecureHTTP)) labels.push("Insecure HTTP");
  if (isTransportFlag(transport?.allowInsecureTLS)) labels.push("Relaxed TLS verification");
  if (isTransportFlag(transport?.acceptUnknownSSHHostKeys)) labels.push("Legacy SSH: accepts unknown host keys");
  return labels;
}

export function transportRiskMessage(transport?: TargetTransport): string {
  return transportRiskLabels(transport).join(" · ");
}

export function normalizeTargetTransport(transport?: TargetTransport): TargetTransport {
  const normalized: TargetTransport = { ...(transport ?? {}), verifyTLS: true };
  const customCA = normalizeCustomCAPEM(normalized.customCAPEM);
  if (customCA !== "") normalized.customCAPEM = customCA;
  return normalized;
}
