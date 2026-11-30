import { describe, expect, it } from "vitest";
import { createConsoleService } from "./service";

describe("empty Desktop Console service seam", () => {
  it("starts with no Targets or simulated runs", async () => {
    const service = createConsoleService();

    await expect(service.getDashboard()).resolves.toEqual({
      configured: false,
      targetCount: 0,
      credentialCount: 0,
      activeRun: false,
    });
    await expect(service.listTargets()).resolves.toEqual([]);
  });
});
