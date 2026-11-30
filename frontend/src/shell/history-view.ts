import type { HistoryRow } from "../operations/operations";

export type HistoryDateOption = {
  value: string;
  label: string;
};

export function historyDateKey(value?: string): string {
  if (!value) return "";
  const date = new Date(value);
  if (!Number.isFinite(date.getTime())) return "";
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${year}-${month}-${day}`;
}

export function filterHistoryByDate(rows: readonly HistoryRow[], selectedDate: string): HistoryRow[] {
  if (!selectedDate) return [];
  return rows.filter((row) => historyDateKey(row.completedAt || row.startedAt) === selectedDate);
}

export function buildHistoryDateOptions(rows: readonly HistoryRow[]): HistoryDateOption[] {
  const counts = new Map<string, number>();
  for (const row of rows) {
    const dateKey = historyDateKey(row.completedAt || row.startedAt);
    if (dateKey) counts.set(dateKey, (counts.get(dateKey) ?? 0) + 1);
  }

  const formatter = new Intl.DateTimeFormat("th-TH-u-ca-gregory", { dateStyle: "medium" });
  return [...counts.entries()]
    .sort(([left], [right]) => right.localeCompare(left))
    .map(([value, count]) => {
      const [year, month, day] = value.split("-").map(Number);
      const date = new Date(year, month - 1, day, 12);
      return { value, label: `${formatter.format(date)} · ${count} รอบ` };
    });
}
