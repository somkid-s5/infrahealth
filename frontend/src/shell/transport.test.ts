import { describe, expect, it } from "vitest";
import { hasInsecureTransport, normalizeTargetTransport, transportRiskLabels, validateCustomCAPEM } from "./transport";

describe("Target transport policy", () => {
  it("accepts certificate-only PEM and keeps TLS verification enabled", () => {
    const pem = "-----BEGIN CERTIFICATE-----\nAQIDBA==\n-----END CERTIFICATE-----";

    expect(validateCustomCAPEM(pem)).toBe("");
    expect(normalizeTargetTransport({ verifyTLS: false, customCAPEM: pem })).toMatchObject({ verifyTLS: true, customCAPEM: pem });
  });

  it("rejects non-certificate PEM content", () => {
    expect(validateCustomCAPEM("-----BEGIN PRIVATE KEY-----\nAQIDBA==\n-----END PRIVATE KEY-----")).toContain("CERTIFICATE");
  });

  it("exposes every insecure exception as a persistent risk", () => {
    const transport = { allowInsecureHTTP: true, allowInsecureTLS: true };

    expect(hasInsecureTransport(transport)).toBe(true);
    expect(transportRiskLabels(transport)).toEqual(["Insecure HTTP", "Relaxed TLS verification"]);
  });

  it("marks legacy unknown SSH host-key acceptance as an insecure exception", () => {
    const transport = { acceptUnknownSSHHostKeys: true };

    expect(hasInsecureTransport(transport)).toBe(true);
    expect(transportRiskLabels(transport)).toEqual(["Legacy SSH: accepts unknown host keys"]);
  });
});
