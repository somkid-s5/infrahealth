import { describe, expect, it } from "vitest";
import { errorMessage, resolveViewState } from "./state";

describe("shared UI data states", () => {
  it("maps service lifecycle states to loading, empty, partial, error, and success", () => {
    expect(resolveViewState("loading", undefined)).toMatchObject({ kind: "loading" });
    expect(resolveViewState("ready", [], { isEmpty: (value) => value.length === 0 })).toMatchObject({ kind: "empty" });
    expect(resolveViewState("partial", ["one"], { failureCount: 2 })).toMatchObject({ kind: "partial", data: ["one"], failureCount: 2 });
    expect(resolveViewState("failure", undefined, { error: new Error("backend unavailable") })).toMatchObject({ kind: "error", message: "backend unavailable" });
    expect(resolveViewState("success", { count: 1 })).toEqual({ kind: "success", data: { count: 1 } });
  });

  it("uses safe fallback text for unknown errors", () => {
    expect(errorMessage(undefined)).toBe("The operation could not complete");
    expect(errorMessage("connection refused")).toBe("connection refused");
  });
});
