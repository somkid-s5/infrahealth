export type MemoryStatus = "OK" | "WARNING" | "CRITICAL" | "UNKNOWN";

export type MemoryMeasurements = {
  total_bytes?: number;
  used_bytes?: number;
  available_bytes?: number;
  free_bytes?: number;
  total_gb?: number;
  used_gb?: number;
  available_gb?: number;
  free_gb?: number;
  used_percent?: number;
  available_percent?: number;
  free_percent?: number;
};

export type MemoryFinding = {
  code: string;
  status: MemoryStatus;
  message: string;
  details?: Record<string, unknown>;
};

export type MemoryResult = {
  schema_version: number;
  checker: string;
  checker_version: string;
  run_id?: string;
  target_id: string;
  target_name: string;
  host?: string;
  os?: string;
  status: MemoryStatus;
  summary: string;
  started_at?: string;
  completed_at?: string;
  duration_ms: number;
  measurements: MemoryMeasurements;
  has_measurements: boolean;
  findings?: MemoryFinding[];
  evidence?: Record<string, unknown>;
  collection_method?: string;
  partial?: boolean;
  error_code?: string;
};

export type MemoryRunSnapshot = {
  schema_version: number;
  id: string;
  checker: string;
  scope: string;
  started_at?: string;
  completed_at?: string;
  duration_ms: number;
  status: MemoryStatus;
  results: MemoryResult[];
  interrupted?: boolean;
};

export type MemoryHistoryRow = {
  id: string;
  scope: string;
  status: MemoryStatus;
  completed_at?: string;
  result_count: number;
  issue_count: number;
  duration_ms: number;
};

export type MemoryIssue = {
  target_id: string;
  target_name: string;
  host?: string;
  status: Exclude<MemoryStatus, "OK">;
  summary: string;
  findings?: MemoryFinding[];
  measurements: MemoryMeasurements;
  run_id?: string;
  completed_at?: string;
};

export type MemoryExportFormat = "json" | "html";

export type MemoryHistoryService = {
  listMemoryRuns(): Promise<MemoryRunSnapshot[]>;
  listMemoryIssues(): Promise<MemoryIssue[]>;
  exportMemorySnapshot(snapshotId: string, format: MemoryExportFormat): Promise<void>;
};
