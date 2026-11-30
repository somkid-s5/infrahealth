import type { ServiceState } from "../shell/service";

export type SharedViewState<T> =
  | { kind: "loading"; message?: string }
  | { kind: "empty"; message?: string }
  | { kind: "partial"; data?: T; message?: string; failureCount: number }
  | { kind: "error"; error: unknown; message: string }
  | { kind: "success"; data: T };

export type ViewStateKind = SharedViewState<unknown>["kind"];

export function loadingState(message = "Loading"): SharedViewState<never> {
  return { kind: "loading", message };
}

export function emptyState(message = "No data available"): SharedViewState<never> {
  return { kind: "empty", message };
}

export function successState<T>(data: T): SharedViewState<T> {
  return { kind: "success", data };
}

export function partialState<T>(data: T | undefined, failureCount = 1, message = "Some data could not be collected"): SharedViewState<T> {
  return { kind: "partial", data, failureCount: Math.max(0, Math.floor(failureCount)), message };
}

export function errorState(error: unknown, message = errorMessage(error)): SharedViewState<never> {
  return { kind: "error", error, message };
}

export function errorMessage(error: unknown, fallback = "The operation could not complete"): string {
  if (error instanceof Error && error.message.trim()) return error.message;
  if (typeof error === "string" && error.trim()) return error;
  return fallback;
}

export type ResolveViewStateOptions<T> = {
  isEmpty?: (data: T) => boolean;
  message?: string;
  emptyMessage?: string;
  partialMessage?: string;
  failureCount?: number;
  error?: unknown;
};

/** Maps the service's existing lifecycle states into a render-friendly state. */
export function resolveViewState<T>(state: ServiceState, data: T | undefined, options: ResolveViewStateOptions<T> = {}): SharedViewState<T> {
  if (state === "loading") return { kind: "loading", message: options.message ?? "Loading" };
  if (state === "partial") return partialState(data, options.failureCount ?? 1, options.partialMessage);
  if (["timeout", "cancelled", "capability-error", "failure"].includes(state)) {
    return errorState(options.error, options.message);
  }
  if (data === undefined || options.isEmpty?.(data)) return { kind: "empty", message: options.emptyMessage ?? "No data available" };
  return successState(data);
}
