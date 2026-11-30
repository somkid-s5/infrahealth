import { progressMessageTh } from "../ui/locale";

export type ProgressPayload = {
  runID: string;
  phase: string;
  checkerKey?: string;
  targetID?: string;
  targetName?: string;
  total: number;
  completed: number;
  remaining: number;
  status?: string;
  partialFailures: number;
  message: string;
  at?: string;
  percent?: number;
};

export type ProgressView = {
  runID: string;
  phase: string;
  total: number;
  completed: number;
  remaining: number;
  percent: number;
  partialFailures: number;
  active: Array<{ checkerKey: string; targetID: string; targetName: string; message: string }>;
  cancelled: boolean;
  finished: boolean;
};

export type ProgressAccumulator = {
  runID: string;
  last?: ProgressPayload;
  latestByTarget: Map<string, ProgressPayload>;
  hasEvents: boolean;
};

export function emptyProgressAccumulator(): ProgressAccumulator {
  return { runID: "", latestByTarget: new Map(), hasEvents: false };
}

export function appendProgress(accumulator: ProgressAccumulator, event: ProgressPayload): ProgressAccumulator {
  const next = event.runID && event.runID !== accumulator.runID
    ? emptyProgressAccumulator()
    : accumulator;
  if (event.targetID) next.latestByTarget.set(event.targetID, event);
  return { ...next, runID: event.runID || next.runID, last: event, hasEvents: true };
}

export function progressFromAccumulator(accumulator: ProgressAccumulator): ProgressView {
  const last = accumulator.last;
  const total = Math.max(0, last?.total ?? 0);
  const completed = Math.min(total, Math.max(0, last?.completed ?? 0));
  const remaining = Math.max(0, total - completed);
  const phase = last?.phase ?? "IDLE";
  const active = [...accumulator.latestByTarget.values()]
    .filter((event) => event.phase === "RUNNING")
    .sort((left, right) => `${left.checkerKey ?? ""}:${left.targetID ?? ""}`.localeCompare(`${right.checkerKey ?? ""}:${right.targetID ?? ""}`))
    .map((event) => ({ checkerKey: event.checkerKey ?? "", targetID: event.targetID ?? "", targetName: event.targetName ?? event.targetID ?? "", message: progressMessageTh(event.message, event.phase) }));
  return {
    runID: last?.runID ?? "",
    phase,
    total,
    completed,
    remaining,
    percent: total === 0 ? 0 : Math.round((completed / total) * 100),
    partialFailures: Math.max(0, last?.partialFailures ?? 0),
    active,
    cancelled: phase === "CANCELLED",
    finished: phase === "COMPLETED" || phase === "CANCELLED" || phase === "FAILED",
  };
}
