import type { PersistedResult } from "../shell/pages/types";

export function unusedPorts(raw: string | undefined): string[] {
  try { const value: unknown = JSON.parse(raw || "[]"); return Array.isArray(value) ? value.filter((id): id is string => typeof id === "string") : []; }
  catch { return []; }
}

export function updateUnusedPortSelection(selected: string[], id: string, aliases: string[], checked: boolean): string[] {
  const equivalents = [id, ...aliases];
  const remaining = selected.filter((value) => !equivalents.includes(value));
  return checked ? [...remaining, id] : remaining;
}

export function hardwarePorts(result: PersistedResult | undefined): Array<{ id: string; name: string; aliases: string[] }> {
  if (!result || result.checkerKey !== "hardware.management") return [];
  return result.evidence.filter((entry) => entry.label?.startsWith("component.") && entry.label.endsWith(".kind") && entry.value === "port").map((entry) => {
    const id = entry.label!.slice("component.".length, -".kind".length);
    const aliases = unusedPorts(result.evidence.find((item) => item.label === `component.${id}.aliases`)?.value);
    return { id, name: result.evidence.find((item) => item.label === `component.${id}.name`)?.value || id, aliases };
  }).filter((port) => !port.id.startsWith("ssh:") || port.id.startsWith("ssh:switchshow/"));
}

export function hardwareCoverageDetails(result: PersistedResult): Record<string, unknown> {
  if (result.checkerKey !== "hardware.management") return {};
  const raw = result.evidence.find((entry) => entry.label === "hardware.coverage")?.value;
  if (raw) { try { return { coverage: JSON.parse(raw) }; } catch { /* display missing coverage explicitly */ } }
  return { coverageNotice: "ผลจากตัวตรวจรุ่นเดิมหรือไม่มีข้อมูลความครบถ้วน ต้องรันใหม่เพื่อยืนยันสุขภาพ" };
}
