import type { ActiveIssue, ActivityEvent, HistoryRow, ProgressPayload, ResultPayload, RunSnapshotPayload } from "../operations/operations";
import type { TargetTransport } from "./transport";
import type { ValidationErrorPayload } from "../ui/errors";

export type HealthStatus = "OK" | "WARNING" | "CRITICAL" | "UNKNOWN";

export type Dashboard = {
  configured: boolean;
  targetCount: number;
  credentialCount: number;
  activeRun: boolean;
};

export type Target = {
  id: string;
  name: string;
  checkerKey: string;
  endpoint: string;
  enabled: boolean;
  configuration?: Record<string, string>;
  transport?: TargetTransport;
};

export const credentialProfileKindOptions = [
  { value: "Windows Credential Manager", label: "Windows Credential Manager", description: "ใช้กับบัญชีบนเครื่อง Windows" },
  { value: "SSH key", label: "SSH key", description: "ใช้กับการเชื่อมต่อ SSH หรือ SFTP" },
  { value: "SecretStore", label: "SecretStore", description: "ใช้เก็บข้อมูลลับของฐานข้อมูลหรือ API" },
] as const;

export type CredentialProfileKind = typeof credentialProfileKindOptions[number]["value"];

export type CredentialProfile = {
  id: string;
  name: string;
  kind: CredentialProfileKind;
  accountHint?: string;
};

export type TargetInput = Omit<Target, "id"> & { id?: string; credentialProfileID?: string };

export type CredentialProfileInput = {
  id?: string;
  name: string;
  kind: CredentialProfileKind;
  accountHint?: string;
  username?: string;
  password?: string;
  token?: string;
  privateKey?: string;
};

export type SaveTargetResponse = {
  target: Target;
  validationErrors?: ValidationErrorPayload[];
};

export type SaveCredentialProfileResponse = {
  profile: CredentialProfile;
  validationErrors?: ValidationErrorPayload[];
};

export type SaveRunExportResponse = {
  status: "saved" | "cancelled";
  path?: string;
};

export type ConnectionResult = {
  status: HealthStatus;
  summary: string;
  capabilityCode?: string;
  collectionMethod?: string;
  checkedAt?: string;
};

export type RunPlan = {
  scope: "TARGET" | "CHECKER" | "ALL";
  targetIDs?: string[];
  checkerKey?: string;
  timeoutMillis?: number;
};

export type ServiceState = "loading" | "ready" | "partial" | "timeout" | "cancelled" | "capability-error" | "success" | "failure";
export type ResultRef = Pick<ResultPayload, "runID" | "targetID">;

export interface DesktopConsoleService {
  saveConfigurationExport(password: string): Promise<SaveRunExportResponse>;
  importConfiguration(content: string, password: string): Promise<{ targetsAdded: number; targetsSkipped: number; profilesAdded: number; profilesNeedingCredentials: number }>;
  getDashboard(): Promise<Dashboard>;
  listTargets(): Promise<Target[]>;
  listCredentialProfiles(): Promise<CredentialProfile[]>;
  listHistory(): Promise<HistoryRow[]>;
  listResultDetails(refs: ResultRef[]): Promise<ResultPayload[]>;
  listIssues(): Promise<ActiveIssue[]>;
  listActivity(): Promise<ActivityEvent[]>;
  observeTargetSSHFingerprint(targetID: string): Promise<string>;
  confirmTargetSSHFingerprint(targetID: string, fingerprint: string): Promise<Target>;
  saveTarget(input: TargetInput): Promise<SaveTargetResponse>;
  deleteTarget(targetID: string): Promise<void>;
  saveCredentialProfile(input: CredentialProfileInput): Promise<SaveCredentialProfileResponse>;
  deleteCredentialProfile(profileID: string): Promise<void>;
  testConnection(targetID: string): Promise<ConnectionResult>;
  startRun(plan: RunPlan, onProgress?: (event: ProgressPayload) => void): Promise<RunSnapshotPayload>;
  cancelRun(runID?: string): Promise<void>;
  exportRun(runID: string, format: "json" | "html"): Promise<string>;
  saveRunExport(runID: string, format: "json" | "html"): Promise<SaveRunExportResponse>;
  openConfiguration(): void;
}

const emptyDashboard: Dashboard = {
  configured: false,
  targetCount: 0,
  credentialCount: 0,
  activeRun: false,
};

function unavailable(operation: string): never {
  throw new Error(`${operation} is unavailable until the Desktop host binding is connected`);
}

// A Wails host can provide a typed binding on window.infraHealth. The shell
// remains useful in a browser preview with an honest, empty service instead.
export function createConsoleService(): DesktopConsoleService {
  const binding = (globalThis as typeof globalThis & {
    infraHealth?: Partial<DesktopConsoleService>;
  }).infraHealth;
  // Mock data is available only in development or in an explicitly built mock
  // UI. A production bundle without its Wails binding must stay empty.
  const isMockMode =
    import.meta.env.VITE_UI_MODE === "mock" ||
    (import.meta.env.DEV &&
      typeof window !== "undefined" &&
      !binding &&
      !window.location.search.includes("empty"));

  const mockPreview = isMockMode && !binding
    ? import("./mockPreview").then(({ createMockPreviewService }) => createMockPreviewService())
    : undefined;

  async function previewService(): Promise<DesktopConsoleService | undefined> {
    return mockPreview ? mockPreview : undefined;
  }

  return {
    async saveConfigurationExport(password) {
      if (!binding?.saveConfigurationExport) unavailable("Exporting configuration");
      return binding.saveConfigurationExport(password);
    },
    async importConfiguration(content, password) {
      if (!binding?.importConfiguration) unavailable("Importing configuration");
      return binding.importConfiguration(content, password);
    },
    async getDashboard() {
      const preview = await previewService();
      if (preview) return preview.getDashboard();
      return (await binding?.getDashboard?.()) ?? emptyDashboard;
    },
    async listTargets() {
      const preview = await previewService();
      if (preview) return preview.listTargets();
      return (await binding?.listTargets?.()) ?? [];
    },
    async listCredentialProfiles() {
      const preview = await previewService();
      if (preview) return preview.listCredentialProfiles();
      return (await binding?.listCredentialProfiles?.()) ?? [];
    },
    async listHistory() {
      const preview = await previewService();
      if (preview) return preview.listHistory();
      return (await binding?.listHistory?.()) ?? [];
    },
    async listResultDetails(refs) {
      const preview = await previewService();
      if (preview) return preview.listResultDetails(refs);
      if (!binding?.listResultDetails) unavailable("Loading result details");
      return (await binding.listResultDetails(refs)) ?? [];
    },
    async listIssues() {
      const preview = await previewService();
      if (preview) return preview.listIssues();
      return (await binding?.listIssues?.()) ?? [];
    },
    async listActivity() {
      const preview = await previewService();
      if (preview) return preview.listActivity();
      return (await binding?.listActivity?.()) ?? [];
    },
    async observeTargetSSHFingerprint(targetID) {
      const preview = await previewService();
      if (preview) return preview.observeTargetSSHFingerprint(targetID);
      if (!binding?.observeTargetSSHFingerprint) unavailable("Observing an SSH host fingerprint");
      return binding.observeTargetSSHFingerprint(targetID) as Promise<string>;
    },
    async confirmTargetSSHFingerprint(targetID, fingerprint) {
      const preview = await previewService();
      if (preview) return preview.confirmTargetSSHFingerprint(targetID, fingerprint);
      if (!binding?.confirmTargetSSHFingerprint) unavailable("Confirming an SSH host fingerprint");
      return binding.confirmTargetSSHFingerprint(targetID, fingerprint) as Promise<Target>;
    },
    async saveTarget(input) {
      const preview = await previewService();
      if (preview) return preview.saveTarget(input);
      if (!binding?.saveTarget) unavailable("Saving a Target");
      return binding.saveTarget(input) as Promise<SaveTargetResponse>;
    },
    async deleteTarget(targetID) {
      const preview = await previewService();
      if (preview) return preview.deleteTarget(targetID);
      if (!binding?.deleteTarget) unavailable("Deleting a Target");
      await binding.deleteTarget(targetID);
    },
    async saveCredentialProfile(input) {
      const preview = await previewService();
      if (preview) return preview.saveCredentialProfile(input);
      if (!binding?.saveCredentialProfile) unavailable("Saving a Credential Profile");
      return binding.saveCredentialProfile(input) as Promise<SaveCredentialProfileResponse>;
    },
    async deleteCredentialProfile(profileID) {
      const preview = await previewService();
      if (preview) return preview.deleteCredentialProfile(profileID);
      if (!binding?.deleteCredentialProfile) unavailable("Deleting a Credential Profile");
      await binding.deleteCredentialProfile(profileID);
    },
    async testConnection(targetID) {
      const preview = await previewService();
      if (preview) return preview.testConnection(targetID);
      if (!binding?.testConnection) unavailable("Testing a connection");
      return binding.testConnection(targetID) as Promise<ConnectionResult>;
    },
    async startRun(plan, onProgress) {
      const preview = await previewService();
      if (preview) return preview.startRun(plan, onProgress);
      if (!binding?.startRun) unavailable("Starting a Morning Run");
      return binding.startRun(plan, onProgress) as Promise<RunSnapshotPayload>;
    },
    async cancelRun(runID) {
      const preview = await previewService();
      if (preview) return preview.cancelRun(runID);
      if (!binding?.cancelRun) unavailable("Cancelling a Morning Run");
      await binding.cancelRun(runID);
    },
    async exportRun(runID, format) {
      const preview = await previewService();
      if (preview) return preview.exportRun(runID, format);
      if (!binding?.exportRun) unavailable("Exporting a Run Snapshot");
      return binding.exportRun(runID, format) as Promise<string>;
    },
    async saveRunExport(runID, format) {
      const preview = await previewService();
      if (preview) return preview.saveRunExport(runID, format);
      if (!binding?.saveRunExport) unavailable("Saving an exported report");
      return binding.saveRunExport(runID, format) as Promise<SaveRunExportResponse>;
    },
    openConfiguration() {
      binding?.openConfiguration?.();
      if (typeof window !== "undefined") window.dispatchEvent(new CustomEvent("infrahealth:configure"));
    },
  };
}
