export type CredentialFieldKey = "username" | "password" | "token" | "privateKey";

const fieldsByKind: Record<string, readonly CredentialFieldKey[]> = {
  "Windows Credential Manager": ["username", "password"],
  "SSH key": ["username", "privateKey"],
  SecretStore: ["username", "password", "token"],
};

export function credentialFieldsForKind(kind: string): readonly CredentialFieldKey[] {
  return fieldsByKind[kind] ?? ["username"];
}
