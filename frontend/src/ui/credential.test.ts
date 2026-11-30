import { describe, expect, it } from "vitest";
import { credentialFieldsForKind } from "./credential";

describe("credential field visibility", () => {
  it("exposes only the material needed by each supported kind", () => {
    expect(credentialFieldsForKind("Windows Credential Manager")).toEqual(["username", "password"]);
    expect(credentialFieldsForKind("SSH key")).toEqual(["username", "privateKey"]);
    expect(credentialFieldsForKind("SecretStore")).toEqual(["username", "password", "token"]);
  });

  it("keeps an unknown kind safe and minimally visible", () => {
    expect(credentialFieldsForKind("unsupported")).toEqual(["username"]);
  });
});
