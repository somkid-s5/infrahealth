import type { FindingContext, HistoryRow } from "../../operations/operations";

export type SavedTargetSortKey = "name" | "checkerKey" | "endpoint" | "enabled";
export type SavedTargetTableState = {
  search: string;
  checker: string;
  enabled: string;
  sort?: { key: SavedTargetSortKey; descending: boolean };
};

export type DisplayFinding = { code?: string; title?: string; detail?: string; severity?: string; context?: FindingContext };
export type DisplayMeasurement = { name?: string; value?: unknown; unit?: string };
export type DisplayEvidence = { label?: string; value?: string };

export type PersistedResult = HistoryRow["results"][number] & {
  checkerVersion?: string;
  findings: DisplayFinding[];
  measurements: DisplayMeasurement[];
  evidence: DisplayEvidence[];
  collectionMethod?: string;
};
