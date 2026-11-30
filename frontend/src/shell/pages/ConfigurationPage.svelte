<script lang="ts">
	import { unusedPorts, updateUnusedPortSelection } from "../../systems/hardware-evidence";
  import { ArrowDown, ArrowUp, ArrowUpDown } from "@lucide/svelte";
  import { tick } from "svelte";
import { Badge, Button, InlineFieldError, Input, Select, Textarea, Toggle, Tooltip } from "../../lib/components/ui";
import { credentialProfileKindOptions, type CredentialProfile, type CredentialProfileInput, type Target, type TargetInput } from "../service";
import { credentialFieldsForKind } from "../../ui/credential";
import type { OperationState } from "../../operations/operations";
import type { SavedTargetSortKey, SavedTargetTableState } from "./types";

  type ConfigField = {
    key: string;
    label: string;
    placeholder: string;
    type?: string;
    options?: Array<{ value: string; label: string }>;
    help?: string;
    checkbox?: boolean;
  };

  type ConfigurationSection = "targets" | "profiles" | "security";

  export let targets: Target[] = [];
	export let hardwarePortOptions: Array<{id: string; name: string; aliases?: string[]}> = [];
	$: selectedUnusedPorts = unusedPorts(targetForm.configuration?.unusedPortIds);
	$: availableHardwarePorts = [...hardwarePortOptions, ...selectedUnusedPorts.filter((id) => !hardwarePortOptions.some((port) => port.id === id || port.aliases?.includes(id))).map((id) => ({id, name:id, aliases: [] as string[]}))];
	function setUnusedPort(id: string, checked: boolean) {
		const port=hardwarePortOptions.find((item)=>item.id===id);
		setConfiguration("unusedPortIds", JSON.stringify(updateUnusedPortSelection(selectedUnusedPorts,id,port?.aliases || [],checked)));
	}
  export let targetEditorOpen = false;
  export let targetSaveError = "";
  export let savedTargetID = "";
  export let inlineProfileOpen = false;
  export let inlineProfileError = "";
  export let connectionStateByTarget: Record<string, OperationState> = {};
  export let connectionMessageByTarget: Record<string, string> = {};
  export let onAddInlineProfile: () => void = () => {};
  export let onCancelInlineProfile: () => void = () => {};
  export let onRunSavedTarget: (target: Target) => void = () => {};
  export let onAddTarget: () => void = () => {};
  export let running = false;
  export let deletingTarget = "";
  export let targetUsesSSH: (target: Pick<Target, "checkerKey" | "configuration" | "endpoint" | "transport">) => boolean = () => false;
  export let observedFingerprintByTarget: Record<string, string> = {};
  export let fingerprintStateByTarget: Record<string, OperationState> = {};
  export let fingerprintMessageByTarget: Record<string, string> = {};
  export let onEditTarget: (target: Target) => void = () => {};
  export let onDuplicateTarget: (target: Target) => void = () => {};
  export let onToggleTarget: (target: Target) => void = () => {};
  export let onDeleteTarget: (targetID: string) => void = () => {};
  export let onTestConnection: (targetID: string) => void = () => {};
  export let onObserveTargetFingerprint: (target: Target) => void = () => {};
  export let onConfirmTargetFingerprint: (target: Target) => void = () => {};
  export let targetForm: TargetInput;
  export let targetTableState: SavedTargetTableState;
  export let profileForm: CredentialProfileInput;
  export let profiles: CredentialProfile[] = [];
  export let checkerOptions: readonly (readonly [string, string])[] = [];
  export let checkerConfigFields: (checkerKey: string) => ConfigField[] = () => [];
  export let checkerName: (checkerKey: string) => string = (checkerKey) => checkerKey;
  export let checkerDescription: (checkerKey: string) => string = () => "";
  export let initialSection: ConfigurationSection = "targets";
  export let targetFieldErrors: Record<string, string> = {};
  export let profileFieldErrors: Record<string, string> = {};
  export let targetFormHasInsecureTransport = false;
  export let targetTransportWarning = "";
  export let targetUsesSSHForm = false;
  export let transportFlag: (key: string) => boolean = () => false;
  export let savingTarget = false;
  export let savingProfile = false;
  export let deletingProfile = "";
  export let customCAPEMValidationMessage = "";
  export let customCAFileName = "";
  export let customCAFileError = "";
  export let onSaveTarget: () => void;
  export let onSaveProfile: () => void;
  export let onCancelTarget: () => void;
  export let onCancelProfile: () => void;
  export let onEditProfile: (profile: CredentialProfile) => void;
  export let onDeleteProfile: (profileID: string, profileName: string) => void;
  export let onTargetFormChange: (next: TargetInput) => void;
  export let onProfileFormChange: (next: CredentialProfileInput) => void;
  export let onTargetConfiguration: (key: string, value: string) => void;
  export let onTargetConfigurationBoolean: (key: string, value: boolean) => void;
  export let onTargetTransport: (key: string, value: unknown) => void;
  export let onCustomCAPEM: (value: string) => void;
  export let onLoadCustomCAFile: (event: Event) => void;

  let activeSection: ConfigurationSection = "targets";
  let securityOpen = false;
  let advancedOpen = false;
  let detailTarget: Target | null = null;
  let detailDialog: HTMLDialogElement;

  const targetColumns = [
    { key: "name", label: "Target" },
    { key: "checkerKey", label: "ชุดตรวจสุขภาพ" },
    { key: "endpoint", label: "ปลายทาง" },
    { key: "enabled", label: "สถานะการใช้งาน" },
  ] as const;
  const targetCollator = new Intl.Collator(["th", "en"], { numeric: true, sensitivity: "base" });
  let sortedTargets: Target[] = [];

  $: savedTarget = targets.find((target) => target.id === savedTargetID);
  $: savedTargetNeedsSSH = Boolean(savedTarget && targetUsesSSH(savedTarget)
    && !savedTarget.transport?.sshFingerprint && !savedTarget.transport?.acceptUnknownSSHHostKeys);
  $: isURLCheck = targetForm.checkerKey === "service-checks" && targetForm.configuration?.component === "http-health";
  $: targetCheckerChoices = [...new Set(targets.map((target) => target.checkerKey))]
    .sort((left, right) => targetCollator.compare(checkerName(left), checkerName(right)));
  $: targetSearchTerm = targetTableState.search.trim().toLowerCase();
  $: targetFiltersActive = Boolean(targetSearchTerm || targetTableState.checker || targetTableState.enabled);
  $: visibleTargets = targets.filter((target) =>
    (!targetTableState.checker || target.checkerKey === targetTableState.checker) &&
    (!targetTableState.enabled || target.enabled === (targetTableState.enabled === "enabled")) &&
    (!targetSearchTerm || [target.name, target.endpoint, checkerName(target.checkerKey), target.checkerKey]
      .some((value) => value.toLowerCase().includes(targetSearchTerm))),
  );
  $: {
    const sort = targetTableState.sort;
    sortedTargets = sort
      ? [...visibleTargets].sort((left, right) => (sort.descending ? -1 : 1) * compareTargets(left, right, sort.key, checkerName))
      : visibleTargets;
  }

  function compareTargets(left: Target, right: Target, key: SavedTargetSortKey, nameForChecker: typeof checkerName): number {
    if (key === "enabled") return Number(right.enabled) - Number(left.enabled);
    if (key === "checkerKey") return targetCollator.compare(nameForChecker(left.checkerKey), nameForChecker(right.checkerKey));
    return targetCollator.compare(left[key], right[key]);
  }

  function sortTargets(key: SavedTargetSortKey) {
    const sort = targetTableState.sort;
    targetTableState = { ...targetTableState, sort: { key, descending: sort?.key === key && !sort.descending } };
  }

  function clearTargetFilters() {
    targetTableState = { ...targetTableState, search: "", checker: "", enabled: "" };
  }

  function isBasicField(field: ConfigField): boolean {
    if (targetForm.checkerKey === "service-checks" && field.key === "filesystemPaths") return true;
    return !/timeout|warning|critical|percent|passwordWarning|Capacities|sshHost|sshPort|sshCredential|maxAgeMinutes|expectedStatus/i.test(field.key)
      && !["port", "windowsProtocol", "filesystemPaths"].includes(field.key);
  }
  $: basicFields = checkerConfigFields(targetForm.checkerKey).filter(isBasicField);
  $: advancedFields = checkerConfigFields(targetForm.checkerKey).filter((field) => !isBasicField(field));
  $: if (Object.keys(targetFieldErrors).some((key) => key === "name" || key.startsWith("transport.") || advancedFields.some((field) => key === `configuration.${field.key}`))) advancedOpen = true;
  $: if (securityOpen) advancedOpen = true;
  $: if (targetEditorOpen && targetSaveError && (customCAPEMValidationMessage || targetFormHasInsecureTransport || Object.keys(targetFieldErrors).some((key) => key.startsWith("transport.") || key === "configuration.transportWarning"))) {
    advancedOpen = true;
    securityOpen = true;
  }
  $: if (detailDialog) {
    if (detailTarget && !detailDialog.open) detailDialog.showModal();
    else if (!detailTarget && detailDialog.open) detailDialog.close();
  }
  const hardwareAssetFields: ConfigField[] = [
    { key: "assetId", label: "Asset ID" },
    { key: "assetName", label: "ชื่ออุปกรณ์ในทะเบียน" },
    { key: "assetType", label: "ประเภทอุปกรณ์" },
    { key: "assetVendor", label: "Vendor" },
    { key: "assetModel", label: "Model" },
    { key: "assetSerial", label: "Serial Number" },
    { key: "assetOSVersion", label: "เวอร์ชันระบบปฏิบัติการ" },
    { key: "assetEnvironment", label: "สภาพแวดล้อม" },
    { key: "assetLocation", label: "สถานที่" },
    { key: "assetRack", label: "Rack" },
    { key: "assetOwner", label: "ผู้ดูแล" },
    { key: "assetDepartment", label: "หน่วยงาน" },
  ].map((field) => ({ ...field, placeholder: "" }));

  function detailConfiguration(target: Target) {
    return Object.entries(target.configuration ?? {}).filter(([key]) => !/password|secret|token|private.?key|community/i.test(key));
  }
  function configurationLabel(target: Target, key: string): string {
    if (target.checkerKey === "hardware.management") {
      const assetField = hardwareAssetFields.find((field) => field.key === key);
      if (assetField) return assetField.label;
    }
    return checkerConfigFields(target.checkerKey).find((field) => field.key === key)?.label ?? key;
  }

  let targetDialog: HTMLDialogElement;
  let previousInlineProfileOpen = false;
  $: if (inlineProfileOpen !== previousInlineProfileOpen) {
    previousInlineProfileOpen = inlineProfileOpen;
    if (targetEditorOpen) {
      void tick().then(() => document.getElementById(inlineProfileOpen ? "profile-name" : "target-profile")?.focus());
    }
  }
  let lastInitialSection = "";
  let touchedFields = new Set<string>();
  let acceptUnknownSSHHostKeys = false;

  $: if (initialSection !== lastInitialSection) {
    activeSection = initialSection;
    securityOpen = initialSection === "security";
    lastInitialSection = initialSection;
    touchedFields = new Set<string>();
    void focusSection(initialSection, "auto");
  }
  $: if (targetDialog) {
    if (targetEditorOpen && !targetDialog.open) {
      advancedOpen = securityOpen;
      targetDialog.showModal();
      touchedFields = new Set<string>();
      void tick().then(() => document.getElementById(targetForm.id ? "target-name" : "target-endpoint")?.focus());
    } else if (!targetEditorOpen && targetDialog.open) {
      targetDialog.close();
    }
  }

  function cancelTargetDialog(event?: Event) {
    event?.preventDefault();
    if (!savingTarget && !savingProfile) cancelTarget();
  }

  $: visibleProfileFields = credentialFieldsForKind(profileForm.kind);
  $: acceptUnknownSSHHostKeys = targetForm.transport?.acceptUnknownSSHHostKeys ?? false;

  let previousTargetErrors: Record<string, string> = {};
  $: if (targetFieldErrors !== previousTargetErrors) {
    previousTargetErrors = targetFieldErrors;
    const first = Object.keys(targetFieldErrors)[0];
    if (first && targetEditorOpen) void focusTargetError(first);
  }

  function errorFieldID(field: string): string {
    const ids: Record<string, string> = { name: "target-name", endpoint: "target-endpoint", checkerKey: "target-checker", credentialProfileID: "target-profile", "transport.customCAPEM": "custom-ca-pem", "transport.sshFingerprint": "ssh-fingerprint" };
    return ids[field] ?? (field.startsWith("configuration.") ? fieldID(field.slice("configuration.".length)) : "target-error-summary");
  }
  function errorFieldLabel(field: string): string {
    const labels: Record<string, string> = { name: "ชื่อ Target", endpoint: "ปลายทาง", checkerKey: "ชุดตรวจสุขภาพ", credentialProfileID: "โปรไฟล์ Credential", "transport.customCAPEM": "ใบรับรอง Custom CA", "transport.sshFingerprint": "ลายนิ้วมือ SSH" };
    return labels[field] ?? checkerConfigFields(targetForm.checkerKey).find((item) => `configuration.${item.key}` === field)?.label ?? "ข้อมูลการตั้งค่า";
  }
  async function focusTargetError(field: string) {
    await tick();
    const element = document.getElementById(errorFieldID(field));
    if (!element) return;
    for (let ancestor = element.parentElement; ancestor && ancestor !== targetDialog; ancestor = ancestor.parentElement) {
      if (ancestor instanceof HTMLDetailsElement) ancestor.open = true;
    }
    await tick();
    element.scrollIntoView({ block: "center", behavior: "auto" });
    element.focus({ preventScroll: true });
  }

  function inputValue(event: Event): string {
    return (event.currentTarget as HTMLInputElement).value;
  }

  function updateTarget(patch: Partial<TargetInput>) {
    onTargetFormChange({ ...targetForm, ...patch });
  }

  function updateProfile(key: keyof CredentialProfileInput, value: string) {
    onProfileFormChange({ ...profileForm, [key]: value } as CredentialProfileInput);
  }

  function updateProfileKind(value: string) {
    const nextKind = value as CredentialProfileInput["kind"];
    onProfileFormChange({
      ...profileForm,
      kind: nextKind,
      password: nextKind === "SSH key" ? "" : profileForm.password ?? "",
      token: nextKind === "SecretStore" ? profileForm.token ?? "" : "",
      privateKey: nextKind === "SSH key" ? profileForm.privateKey ?? "" : "",
    });
  }

  function touch(field: string) {
    touchedFields = new Set([...touchedFields, field]);
  }

  function targetLocalError(field: string, value: string): string {
    const trimmed = value.trim();
    if (field === "endpoint" && trimmed === "") return "ต้องระบุปลายทาง";
    if (field === "endpoint" && trimmed.includes(" ")) return "ปลายทางต้องไม่มีช่องว่าง";
    if (field === "endpoint" && trimmed.includes("://")) {
      try {
        const parsed = new URL(trimmed);
        if (!parsed.protocol || !parsed.hostname) return "ปลายทางต้องเป็นชื่อเครื่องหรือ URL ที่ถูกต้อง";
      } catch {
        return "ปลายทางต้องเป็นชื่อเครื่องหรือ URL ที่ถูกต้อง";
      }
    }
    return "";
  }

  function targetError(field: string, value: string, touched = touchedFields.has(`target.${field}`)): string {
    return targetFieldErrors[field] ?? (touched ? targetLocalError(field, value) : "");
  }

  function profileError(field: string, value: string, touched = touchedFields.has(`profile.${field}`)): string {
    if (profileFieldErrors[field]) return profileFieldErrors[field];
    if (!touched) return "";
    if (field === "name" && value.trim() === "") return "ต้องระบุชื่อโปรไฟล์ Credential";
    if (field === "kind" && value.trim() === "") return "ต้องเลือกชนิด Credential";
    if (!profileForm.id && field === "username" && value.trim() === "") return "ต้องระบุชื่อผู้ใช้";
    if (!profileForm.id && field === "password" && (profileForm.kind === "Windows Credential Manager" || profileForm.kind === "SecretStore") && value.trim() === "" && !profileForm.token?.trim()) return "ต้องระบุรหัสผ่านหรือโทเคน";
    if (!profileForm.id && field === "token" && profileForm.kind === "SecretStore" && value.trim() === "" && !profileForm.password?.trim()) return "ต้องระบุโทเคนหรือรหัสผ่าน";
    if (!profileForm.id && field === "privateKey" && profileForm.kind === "SSH key" && value.trim() === "") return "ต้องระบุคีย์ส่วนตัว SSH";
    return "";
  }

  function setConfiguration(key: string, value: string) {
    onTargetConfiguration(key, value);
  }

  function setTransport(key: string, value: unknown) {
    onTargetTransport(key, value);
  }

  function fieldID(key: string): string {
    return `checker-config-${key.replace(/[^a-zA-Z0-9_-]/g, "-")}`;
  }

  function profileLabel(profileID: string | undefined): string {
    if (!profileID) return "ไม่ใช้โปรไฟล์ Credential";
    const profile = profiles.find((item) => item.id === profileID);
    return profile ? `${profile.name} · ${profile.kind}` : "ไม่พบโปรไฟล์ Credential";
  }

  function supportsLegacyFabricSSH(target: Pick<Target, "checkerKey" | "configuration">): boolean {
    const configuration = target.configuration ?? {};
    return target.checkerKey === "hardware.management"
      && ["fabric-os", "fabric"].includes((configuration.platform ?? "").trim().toLowerCase())
      && (configuration.protocol ?? "").trim().toLowerCase() === "ssh";
  }

  function selectSection(section: ConfigurationSection) {
    activeSection = section;
    if (section === "security") { securityOpen = true; targetEditorOpen = true; }
    void focusSection(section, "smooth");
  }

  async function focusSection(section: ConfigurationSection, behavior: ScrollBehavior) {
    await tick();
    if (typeof document === "undefined") return;
    const sectionID = section === "targets" ? "target-list-overview" : section === "profiles" ? "profile-form-panel" : "transport-security-panel";
    const element = document.getElementById(sectionID);
    element?.scrollIntoView({ behavior, block: "nearest" });
    if (element instanceof HTMLElement) element.focus({ preventScroll: true });
  }

  function editProfile(profile: CredentialProfile) {
    activeSection = "profiles";
    onEditProfile(profile);
  }

  function cancelTarget() {
    activeSection = "targets";
    targetEditorOpen = false;
    if (inlineProfileOpen) onCancelInlineProfile();
    onCancelTarget();
  }

  function changeChecker(event: Event) {
    const checkerKey = inputValue(event);
    if (checkerKey === targetForm.checkerKey) return;
    onTargetFormChange({ ...targetForm, checkerKey, credentialProfileID: "", configuration: {}, transport: { verifyTLS: true } });
  }

  function cancelProfile() {
    activeSection = "profiles";
    onCancelProfile();
  }
</script>


{#snippet credentialForm(inline: boolean)}
          <form aria-label={inline ? "เพิ่มบัญชีสำหรับ Target นี้" : undefined} on:submit|preventDefault={onSaveProfile} class="form-stack compact-form" aria-busy={savingProfile}>
            <div class="configuration-field">
              <label for="profile-name">ชื่อโปรไฟล์</label>
              <Input id="profile-name" required value={profileForm.name} autocomplete="off" aria-invalid={Boolean(profileError("name", profileForm.name, touchedFields.has("profile.name")))} on:input={(event) => updateProfile("name", inputValue(event))} blurHandler={() => touch("profile.name")} />
              <InlineFieldError message={profileError("name", profileForm.name, touchedFields.has("profile.name"))} />
            </div>
            <div class="configuration-field">
              <label for="profile-kind">ชนิด Credential</label>
              <Select id="profile-kind" required value={profileForm.kind} aria-invalid={Boolean(profileError("kind", profileForm.kind, touchedFields.has("profile.kind")))} on:change={(event) => updateProfileKind(inputValue(event))} blurHandler={() => touch("profile.kind")}>
                <option value="">เลือกชนิด Credential</option>
                {#each credentialProfileKindOptions as option}
                  <option value={option.value}>{option.label}</option>
                {/each}
              </Select>
              <small class="muted">{credentialProfileKindOptions.find((option) => option.value === profileForm.kind)?.description ?? "เลือกชนิดที่ตรงกับระบบปลายทาง"}</small>
              <InlineFieldError message={profileError("kind", profileForm.kind, touchedFields.has("profile.kind"))} />
            </div>
            <div class="configuration-field">
              <label for="profile-account-hint">คำอธิบายบัญชี</label>
              <Input id="profile-account-hint" value={profileForm.accountHint ?? ""} autocomplete="off" on:input={(event) => updateProfile("accountHint", inputValue(event))} />
            </div>
            {#if visibleProfileFields.includes("username")}
            <div class="configuration-field">
              <label for="profile-username">ชื่อผู้ใช้</label>
              <Input id="profile-username" value={profileForm.username ?? ""} autocomplete="username" aria-invalid={Boolean(profileError("username", profileForm.username ?? "", touchedFields.has("profile.username")))} on:input={(event) => updateProfile("username", inputValue(event))} blurHandler={() => touch("profile.username")} />
              <InlineFieldError message={profileError("username", profileForm.username ?? "", touchedFields.has("profile.username"))} />
            </div>
            {/if}
            {#if visibleProfileFields.includes("password")}
              <div class="configuration-field">
                <label for="profile-password">รหัสผ่าน</label>
                <Input id="profile-password" type="password" value={profileForm.password ?? ""} autocomplete="new-password" aria-invalid={Boolean(profileError("password", profileForm.password ?? "", touchedFields.has("profile.password")))} on:input={(event) => updateProfile("password", inputValue(event))} blurHandler={() => touch("profile.password")} />
                <InlineFieldError message={profileError("password", profileForm.password ?? "", touchedFields.has("profile.password"))} />
              </div>
            {/if}
            {#if visibleProfileFields.includes("token")}
              <div class="configuration-field">
                <label for="profile-token">โทเคน</label>
                <Input id="profile-token" type="password" value={profileForm.token ?? ""} autocomplete="off" aria-invalid={Boolean(profileError("token", profileForm.token ?? "", touchedFields.has("profile.token")))} on:input={(event) => updateProfile("token", inputValue(event))} blurHandler={() => touch("profile.token")} />
                <InlineFieldError message={profileError("token", profileForm.token ?? "", touchedFields.has("profile.token"))} />
              </div>
            {/if}
            {#if visibleProfileFields.includes("privateKey")}
              <div class="configuration-field configuration-field-wide">
                <label for="profile-private-key">คีย์ส่วนตัว</label>
                <Textarea id="profile-private-key" value={profileForm.privateKey ?? ""} rows="3" autocomplete="off" aria-invalid={Boolean(profileError("privateKey", profileForm.privateKey ?? "", touchedFields.has("profile.privateKey")))} blurHandler={() => touch("profile.privateKey")}></Textarea>
                <InlineFieldError message={profileError("privateKey", profileForm.privateKey ?? "", touchedFields.has("profile.privateKey"))} />
              </div>
            {/if}
            <div class="secret-handling-note" role="note"><strong>การจัดการ Secret</strong><span>ค่าที่จัดเก็บจะไม่ถูกส่งกลับมายังฟอร์ม ช่อง replacement ที่ว่างจะคงข้อมูลเดิมไว้</span></div>
            {#if inline && inlineProfileError}<p class="target-save-error" role="alert">{inlineProfileError}</p>{/if}
            <div class="button-row configuration-actions">
              <Button type="submit" disabled={savingProfile}>{savingProfile ? "กำลังบันทึก…" : profileForm.id ? "อัปเดตโปรไฟล์ Credential" : "บันทึกโปรไฟล์ Credential"}</Button>
              {#if inline}<Button type="button" variant="outline" disabled={savingProfile} on:click={onCancelInlineProfile}>กลับไปตั้งค่า Target</Button>
              {:else if profileForm.id}<Button type="button" variant="outline" on:click={cancelProfile}>ยกเลิกการแก้ไขโปรไฟล์</Button>{/if}
            </div>
          </form>
{/snippet}

{#snippet sshTrust(target: Target, forSetup: boolean)}
                    <div class="ssh-trust-actions" data-testid={forSetup ? "setup-ssh-trust" : `ssh-trust-${target.id}`}>
                      <small class="muted">{target.transport?.sshFingerprint ? "ผูก SSH key แล้ว" : target.transport?.acceptUnknownSSHHostKeys ? "โหมดเดิม: รับ SSH key ที่ยังไม่มี pin" : "ยังไม่ได้ผูก SSH key"}</small>
                      <Button
                        variant="ghost"
                        size="sm"
                        disabled={running || fingerprintStateByTarget[target.id] === "running"}
                        ariaLabel={`อ่าน SSH host key สำหรับ ${target.name}`}
                        on:click={() => onObserveTargetFingerprint(target)}
                      >
                        {fingerprintStateByTarget[target.id] === "running" ? "กำลังอ่าน…" : target.transport?.sshFingerprint ? "ตรวจ host key" : "อ่าน fingerprint"}
                      </Button>
                      {#if observedFingerprintByTarget[target.id]}
                        <code class="ssh-trust-fingerprint">{observedFingerprintByTarget[target.id]}</code>
                        {#if !target.transport?.sshFingerprint}
                          <small class="muted">เทียบ fingerprint กับรายการที่องค์กรอนุมัติก่อนยืนยัน</small>
                          <Button
                            variant="outline"
                            size="sm"
                            disabled={running || fingerprintStateByTarget[target.id] === "running"}
                            ariaLabel={`ยืนยัน SSH fingerprint สำหรับ ${target.name}`}
                            on:click={() => onConfirmTargetFingerprint(target)}
                          >ยืนยัน fingerprint</Button>
                        {:else if observedFingerprintByTarget[target.id] === target.transport.sshFingerprint}
                          <Badge tone="positive">ตรงกับ fingerprint ที่ผูกไว้</Badge>
                        {:else}
                          <small class="field-error" role="alert">Fingerprint ไม่ตรงกับค่าที่ผูกไว้ ระบบบล็อกการเก็บข้อมูล</small>
                        {/if}
                      {/if}
                      {#if fingerprintMessageByTarget[target.id]}
                        <small class="muted" role="status">{fingerprintMessageByTarget[target.id]}</small>
                      {/if}
                    </div>
{/snippet}

{#snippet targetNameField()}
            <div class="configuration-field">
              <label for="target-name">ชื่อ Target</label>
              <Input id="target-name" placeholder="อัตโนมัติจากปลายทาง (ไม่ต้องกรอก)" bind:value={targetForm.name} autocomplete="off" aria-invalid={Boolean(targetError("name", targetForm.name, touchedFields.has("target.name")))} aria-describedby="target-name-error" blurHandler={() => touch("target.name")} />
              <small class="muted">เว้นว่างเพื่อใช้ชื่อปลายทาง หากเป็น IP จะลองดึงชื่อจาก DNS ถ้าไม่พบจะใช้ IP แทน หรือกรอกชื่อที่ต้องการเองได้</small>
              <div id="target-name-error"><InlineFieldError message={targetError("name", targetForm.name, touchedFields.has("target.name"))} /></div>
            </div>
{/snippet}

{#snippet checkerFields(fields: ConfigField[])}
  {#each fields as field (field.key)}
    {@const id = fieldID(field.key)}
    <div class:configuration-field-wide={!field.checkbox} class="configuration-field">
      {#if field.checkbox}
        <Toggle checked={targetForm.configuration?.[field.key] === "true"} label={field.label} description={field.help ?? ""} onChange={(checked) => onTargetConfigurationBoolean(field.key, checked)} />
      {:else if field.options}
        <label for={id}>{field.label}</label>
        <Select id={id} aria-invalid={Boolean(targetFieldErrors[`configuration.${field.key}`])} value={targetForm.configuration?.[field.key] ?? ""} aria-describedby={[field.help ? `${id}-help` : "", targetFieldErrors[`configuration.${field.key}`] ? `${id}-error` : ""].filter(Boolean).join(" ") || undefined} on:change={(event) => setConfiguration(field.key, inputValue(event))}>
          <option value="">{field.placeholder}</option>
          {#each field.options as option}<option value={option.value}>{option.label}</option>{/each}
        </Select>
      {:else}
        <label for={id}>{field.label}</label>
        <Input id={id} aria-invalid={Boolean(targetFieldErrors[`configuration.${field.key}`])} type={field.type ?? "text"} value={targetForm.configuration?.[field.key] ?? ""} placeholder={field.placeholder} autocomplete="off" aria-describedby={[field.help ? `${id}-help` : "", targetFieldErrors[`configuration.${field.key}`] ? `${id}-error` : ""].filter(Boolean).join(" ") || undefined} on:input={(event) => setConfiguration(field.key, inputValue(event))} />
      {/if}
      {#if field.help}<small id={`${id}-help`} class="muted">{field.help}</small>{/if}
      <div id={`${id}-error`}><InlineFieldError message={targetFieldErrors[`configuration.${field.key}`] ?? ""} /></div>
    </div>
  {/each}
{/snippet}

<div class="configuration-page">

  <section class="panel configuration-panel" aria-label="พื้นที่ตั้งค่า">
    <nav class="config-tabs" aria-label="ส่วนการตั้งค่า">
      <Button
        type="button"
        variant="ghost"
        className={`config-tab ${activeSection === "targets" ? "active" : ""}`}
        aria-current={activeSection === "targets" ? "page" : undefined}
        aria-controls="target-list-overview"
        on:click={() => selectSection("targets")}
      >
        Target
      </Button>
      <Button
        type="button"
        variant="ghost"
        className={`config-tab ${activeSection === "profiles" ? "active" : ""}`}
        aria-current={activeSection === "profiles" ? "page" : undefined}
        aria-controls="profile-form-panel"
        on:click={() => selectSection("profiles")}
      >
        โปรไฟล์ Credential
      </Button>
      <Button
        type="button"
        variant="ghost"
        className={`config-tab ${activeSection === "security" ? "active" : ""}`}
        aria-current={activeSection === "security" ? "page" : undefined}
        aria-controls="transport-security-panel"
        on:click={() => selectSection("security")}
      >
        ความปลอดภัยและความน่าเชื่อถือ
      </Button>
    </nav>

    {#if activeSection === "targets"}
      <section class="target-list-overview" id="target-list-overview" tabindex="-1">
        <div><h2>จัดการ Target</h2><p class="muted">เพิ่มปลายทางใหม่ หรือกดแก้ไขที่รายการด้านล่าง</p></div>
        <Button on:click={onAddTarget}>เพิ่ม Target</Button>
      </section>
      {#if savedTarget && !targetEditorOpen}
        <section class="panel saved-target-next" aria-label="ทำงานกับ Target ที่เพิ่งบันทึก" data-testid="saved-target-next">
          <div>
            <h2>บันทึก {savedTarget.name} แล้ว</h2>
            <p class="muted">{savedTarget.enabled ? savedTargetNeedsSSH ? "ยืนยันลายนิ้วมือ SSH ก่อนทดสอบหรือสั่งตรวจ" : "ทดสอบการเชื่อมต่อหรือสั่งตรวจเป้าหมายนี้ได้เลย" : "เปิดใช้งาน Target จากรายการก่อนเริ่มตรวจ"}</p>
          </div>
          {#if targetUsesSSH(savedTarget)}{@render sshTrust(savedTarget, true)}{/if}
          {#if connectionMessageByTarget[savedTarget.id]}
            <p class="saved-target-connection" role="status">{connectionMessageByTarget[savedTarget.id]}</p>
          {/if}
          <div class="button-row">
            <Button variant="outline" disabled={running || !savedTarget.enabled || savedTargetNeedsSSH || connectionStateByTarget[savedTarget.id] === "running"} on:click={() => savedTarget && onTestConnection(savedTarget.id)}>{connectionStateByTarget[savedTarget.id] === "running" ? "กำลังทดสอบ…" : "ทดสอบการเชื่อมต่อ"}</Button>
            <Button disabled={running || !savedTarget.enabled || savedTargetNeedsSSH || connectionStateByTarget[savedTarget.id] === "running"} on:click={() => savedTarget && onRunSavedTarget(savedTarget)}>ตรวจเลย</Button>
          </div>
        </section>
      {/if}
    {/if}
    <dialog bind:this={targetDialog} class="target-dialog" aria-labelledby="target-configuration-title" on:cancel={cancelTargetDialog}>
      <section class="config-section configuration-target-section" id="target-configuration-panel" aria-labelledby="target-configuration-title" tabindex="-1">
        <div class="config-section-head">
          <div>
            <div class="eyebrow">รายการ Target</div>
            <h2 id="target-configuration-title">{targetForm.id ? `แก้ไข Target: ${targetForm.name}` : "สร้าง Target ใหม่"}</h2>
            <p>จัดการปลายทางที่ใช้โดยแต่ละ Health Checker</p>
          </div>
          <div class="configuration-section-status">
            <Badge tone={targetForm.id ? "info" : "neutral"}>{targetForm.id ? "กำลังแก้ไข" : "ฉบับร่าง"}</Badge>
            {#if targetFormHasInsecureTransport}
              <Badge tone="warning" className="transport-risk-badge" data-testid="target-transport-warning" role="status"><span aria-hidden="true">⚠</span> {targetTransportWarning}</Badge>
            {/if}
          </div>
        </div>

        <form novalidate on:submit|preventDefault={onSaveTarget} class="form-stack configuration-form" aria-busy={savingTarget}>
            <div class="button-row configuration-actions target-edit-actions">
              <Button type="submit" disabled={savingTarget || inlineProfileOpen}>{savingTarget ? "กำลังบันทึก…" : targetForm.id ? "อัปเดต Target" : "บันทึก Target"}</Button>
              <Button type="button" variant="outline" disabled={savingTarget || savingProfile} on:click={cancelTarget}>ยกเลิก</Button>
            </div>
            {#if Object.keys(targetFieldErrors).length > 0}
              <div id="target-error-summary" class="target-error-summary" role="alert" aria-label="ช่องที่ต้องแก้ไข" tabindex="-1">
                <strong>ยังบันทึกไม่ได้ กรุณาแก้ไข {Object.keys(targetFieldErrors).length} ช่องต่อไปนี้</strong>
                <ul>{#each Object.keys(targetFieldErrors) as field}<li><button type="button" aria-label={`ไปที่ช่อง ${errorFieldLabel(field)}`} on:click={() => focusTargetError(field)}>{errorFieldLabel(field)}</button></li>{/each}</ul>
              </div>
            {:else if targetSaveError}<p role="alert" class="target-save-error">{targetSaveError}</p>{/if}
          <div class="configuration-field-grid">
            {#if targetForm.id}{@render targetNameField()}{/if}
            <div class="configuration-field">
              <label for="target-checker">ชุดตรวจสุขภาพ</label>
              <Select id="target-checker" value={targetForm.checkerKey} on:change={changeChecker}>
                {#each checkerOptions as [value, label]}
                  <option value={value}>{label}</option>
                {/each}
              </Select>
            </div>
            <div class="configuration-field configuration-field-wide">
              <label for="target-endpoint">ปลายทาง</label>
              <Input id="target-endpoint" required bind:value={targetForm.endpoint} placeholder={isURLCheck ? "https://example.com/health" : "ชื่อเครื่อง หรือ URL ของระบบที่คุณดูแล"} autocomplete="off" aria-invalid={Boolean(targetError("endpoint", targetForm.endpoint, touchedFields.has("target.endpoint")))} aria-describedby="target-endpoint-error" blurHandler={() => touch("target.endpoint")} />
              <div id="target-endpoint-error"><InlineFieldError message={targetError("endpoint", targetForm.endpoint, touchedFields.has("target.endpoint"))} /></div>
            </div>
            <div class="configuration-field configuration-field-wide">
              <label for="target-profile">โปรไฟล์ Credential</label>
              <Select id="target-profile" aria-invalid={Boolean(targetFieldErrors.credentialProfileID)} aria-describedby="target-profile-error" bind:value={targetForm.credentialProfileID}>
                <option value="">ไม่ใช้โปรไฟล์ Credential</option>
                {#each profiles as profile}
                  <option value={profile.id}>{profile.name} · {profile.kind}</option>
                {/each}
              </Select>
              {#if targetForm.checkerKey === "active-directory"}
                <small class="muted">{targetForm.configuration?.authenticationMode === "credential" ? "เลือกโปรไฟล์ชื่อผู้ใช้และรหัสผ่านของโดเมน เช่น DOMAIN\\user หรือ user@example.com บัญชีนี้ใช้กับการตรวจ AD ทุกส่วน" : "โหมดบัญชี Windows ปัจจุบันใช้บัญชีที่เปิดโปรแกรม หากต้องการใช้โปรไฟล์นี้ ให้เปลี่ยนวิธียืนยันตัวตน AD เป็น Credential Profile ของโดเมน"}</small>
              {/if}
              {#if isURLCheck}<small class="muted">URL ที่ไม่ต้องล็อกอินไม่ต้องเลือกโปรไฟล์</small>{/if}
              <div id="target-profile-error"><InlineFieldError message={targetFieldErrors.credentialProfileID ?? ""} /></div>
              {#if !inlineProfileOpen}
                <Button type="button" size="sm" variant="outline" disabled={savingTarget} on:click={onAddInlineProfile}>เพิ่มบัญชีจากหน้านี้</Button>
              {/if}
            </div>
          </div>

          {#if targetForm.checkerKey === "hardware.management"}
            <fieldset class="configuration-fieldset">
              <legend>ทะเบียนอุปกรณ์</legend>
              <div class="configuration-field-grid">{@render checkerFields(hardwareAssetFields)}</div>
            </fieldset>
          {/if}

          {#if checkerDescription(targetForm.checkerKey)}
            <div class="checker-description" role="note">
              <strong>{checkerName(targetForm.checkerKey)} ใช้ตรวจอะไร</strong>
              <span>{checkerDescription(targetForm.checkerKey)}</span>
            </div>
          {/if}

          {#if basicFields.length > 0}
            <fieldset class="configuration-fieldset"><legend>ข้อมูลการเชื่อมต่อ</legend>
              <div class="configuration-field-grid">{@render checkerFields(basicFields)}</div>
            </fieldset>
          {/if}
          <details class="advanced-disclosure" open={advancedOpen} on:toggle={(event) => (advancedOpen = (event.currentTarget as HTMLDetailsElement).open)}>
            <summary>ตั้งค่าขั้นสูง <small>ชื่อที่แสดง · พอร์ต · Timeout · เกณฑ์แจ้งเตือน · ความปลอดภัย</small></summary>
            <div class="advanced-content">
              {#if !targetForm.id}{@render targetNameField()}{/if}
              {#if targetForm.checkerKey === "hardware.management" && (targetForm.configuration?.platform ?? "").trim().toLowerCase() === "ilo-redfish"}
                <fieldset class="configuration-fieldset"><legend>ขอบเขตการตรวจ HPE iLO</legend>
                  <Toggle checked={targetForm.configuration?.optionalNetworkWithoutAMS === "true"} label="Network เป็นข้อมูลเสริมเมื่อ iLO ไม่พบ AMS" description="หาก iLO ไม่รายงานสุขภาพ Network ให้สรุปผลจากชุดตรวจหลัก คำเตือน Network ที่ iLO รายงานยังแสดงตามปกติ" onChange={(checked) => onTargetConfigurationBoolean("optionalNetworkWithoutAMS", checked)} />
                </fieldset>
              {/if}
			  {#if targetForm.checkerKey === "hardware.management"}
				<fieldset class="configuration-fieldset"><legend>พอร์ตที่ไม่ได้ใช้งาน</legend>
				  <p class="muted">ระบุพอร์ตที่ไม่ได้ใช้งานเพื่อใช้ประกอบข้อมูล พอร์ต Link Down เพียงอย่างเดียวไม่ถือว่าฮาร์ดแวร์เสีย และยังแสดงสถานะผิดปกติที่อุปกรณ์รายงาน</p>
				  {#each availableHardwarePorts as port (port.id)}
					<Toggle checked={[port.id,...(port.aliases || [])].some((id)=>selectedUnusedPorts.includes(id))} label={port.name} description={port.id} onChange={(checked) => setUnusedPort(port.id,checked)} />
				  {:else}<p class="muted">รันตรวจ Target ก่อนเพื่อค้นหารายการพอร์ต แล้วเปิดตั้งค่าอีกครั้ง</p>{/each}
				</fieldset>
			  {/if}
              {#if advancedFields.length > 0}
                <fieldset class="configuration-fieldset"><legend>ตัวเลือกเพิ่มเติมของชุดตรวจ</legend>
                  <div class="configuration-field-grid">{@render checkerFields(advancedFields)}</div>
                </fieldset>
              {/if}
          <details class="security-disclosure" id="transport-security-panel" open={securityOpen} on:toggle={(event) => (securityOpen = (event.currentTarget as HTMLDetailsElement).open)} tabindex="-1">
            <summary><span><strong>ความปลอดภัยและความน่าเชื่อถือ</strong><small>ตัวเลือกขั้นสูงสำหรับ Transport และ SSH trust</small></span><Badge tone={targetFormHasInsecureTransport ? "warning" : "positive"}>{targetFormHasInsecureTransport ? "มีข้อยกเว้น" : "TLS ปลอดภัย"}</Badge></summary>
            <fieldset class="configuration-fieldset security-fieldset" aria-labelledby="transport-policy-title">
            <legend id="transport-policy-title" class="sr-only">ความปลอดภัยและความน่าเชื่อถือ</legend>
            <div class="config-section-head compact-section-head">
              <div>
                <div class="eyebrow">นโยบายการเชื่อมต่อ</div>
                <p>ตัวเลือกด้านความปลอดภัยจะแสดงชัดเจนและบันทึกไปกับ Target นี้</p>
              </div>
              <Badge tone={targetFormHasInsecureTransport ? "warning" : "positive"}>{targetFormHasInsecureTransport ? "มีข้อยกเว้น" : "TLS ปลอดภัย"}</Badge>
            </div>

            <div class="security-flag-grid">
              <Toggle
                checked={transportFlag("allowInsecureHTTP")}
                label="อนุญาต HTTP ที่ไม่ปลอดภัยสำหรับ Target นี้"
                description="ใช้เฉพาะกรณีที่ได้รับอนุมัติเป็นข้อยกเว้น"
                onChange={(checked) => setTransport("allowInsecureHTTP", checked)}
              />
              <Toggle
                checked={transportFlag("allowInsecureTLS")}
                label="ผ่อนปรนการตรวจสอบ TLS"
                description="คงการตรวจสอบใบรับรองไว้ เว้นแต่ได้รับอนุมัติ"
                onChange={(checked) => setTransport("allowInsecureTLS", checked)}
              />
            </div>

            {#if targetFormHasInsecureTransport}
              <div class="transport-exception" data-testid="target-transport-exception" role="status" aria-live="polite">
                <strong>ข้อยกเว้นการเชื่อมต่อต้องมีคำเตือนผู้ปฏิบัติงาน</strong>
                <span>{targetTransportWarning || "ข้อยกเว้นนี้จะแสดงทุกที่ที่มี Target นี้"}</span>
              </div>
              <div class="configuration-field">
                <label for="transport-warning">คำเตือนข้อยกเว้นการเชื่อมต่อ</label>
                <Input id="transport-warning" required value={targetForm.configuration?.transportWarning ?? ""} aria-describedby="transport-warning-help" placeholder="ระบุเหตุผลที่อนุมัติข้อยกเว้นนี้" autocomplete="off" on:input={(event) => setConfiguration("transportWarning", inputValue(event))} />
                <small id="transport-warning-help" class="muted">คำเตือนนี้จะบันทึกไปกับ Target และแสดงทุกที่ที่มี Target นี้</small>
              </div>
            {/if}

            <div class="configuration-field-grid security-field-grid">
              <div class="configuration-field configuration-field-wide">
                <label for="custom-ca-pem">ใบรับรอง CA แบบ PEM</label>
                <Textarea id="custom-ca-pem" value={(targetForm.transport?.customCAPEM as string) ?? ""} aria-describedby="custom-ca-help" rows="5" spellcheck="false" placeholder="-----BEGIN CERTIFICATE-----" autocomplete="off" on:input={(event) => onCustomCAPEM(inputValue(event))}></Textarea>
                {#if customCAPEMValidationMessage}<small id="custom-ca-help" class="field-error" role="alert">{customCAPEMValidationMessage}</small>{:else}<small id="custom-ca-help" class="muted">ใส่สายใบรับรอง CA ภายในหรือส่วนตัว (ถ้ามี) ระบบจะยังตรวจสอบใบรับรอง TLS ต่อไป</small>{/if}
              </div>
              <div class="configuration-field">
                <label for="custom-ca-file">ไฟล์ใบรับรอง CA</label>
                <Input id="custom-ca-file" type="file" accept=".pem,.crt,.cer,application/x-pem-file,text/plain" aria-describedby="custom-ca-file-help" on:change={onLoadCustomCAFile} />
                {#if customCAFileName}<small id="custom-ca-file-help" class="muted">เลือกแล้ว: {customCAFileName}</small>{:else}<small id="custom-ca-file-help" class="muted">เลือกไฟล์ PEM/CRT เพื่อโหลดลงในช่องใบรับรองที่บันทึกไว้</small>{/if}
                {#if customCAFileError}<small class="field-error" role="alert">{customCAFileError}</small>{/if}
              </div>
            </div>

            {#if targetUsesSSHForm}
              <div class="ssh-trust-card" data-testid="ssh-trust-form">
                <div class="ssh-trust-heading">
                  <div>
                    <label for="ssh-fingerprint">ลายนิ้วมือ SSH (ข้อมูลความน่าเชื่อถือของแอป)</label>
                    <small class="muted">หลังบันทึก Target สามารถอ่านและยืนยันลายนิ้วมือจากส่วนทดสอบในหน้าตั้งค่านี้ได้</small>
                  </div>
                  <Badge tone={targetForm.transport?.sshFingerprint ? "positive" : "warning"}>{targetForm.transport?.sshFingerprint ? "ผูกแล้ว" : acceptUnknownSSHHostKeys ? "โหมดเดิม · รับ key ที่ไม่รู้จัก" : "ยังไม่ผูก"}</Badge>
                </div>
                <Input id="ssh-fingerprint" readonly value={(targetForm.transport?.sshFingerprint as string) ?? ""} placeholder="ยังไม่มีการผูกลายนิ้วมือ" autocomplete="off" aria-readonly="true" />
                <small class="muted">ไม่สามารถกรอกลายนิ้วมือเองได้ หากไม่มีหรือมีการเปลี่ยนแปลง ระบบจะตรวจตามนโยบาย SSH ของ Target นี้</small>
                {#if supportsLegacyFabricSSH(targetForm)}
                  <Toggle
                    checked={acceptUnknownSSHHostKeys}
                    label="ทำงานแบบโปรเจ็กต์เดิมสำหรับ SSH"
                    description="ยอมรับ host key ที่ยังไม่มี pin ระหว่างเชื่อมต่อ โดยไม่บันทึก key อัตโนมัติ"
                    onChange={(checked) => setTransport("acceptUnknownSSHHostKeys", checked)}
                  />
                  {#if acceptUnknownSSHHostKeys}
                    <div class="transport-exception" role="note" data-testid="legacy-ssh-warning">
                      <strong>SSH host key จะไม่ถูกตรวจยืนยันหาก Target ยังไม่มี pin</strong>
                      <span>พฤติกรรมนี้เหมือน AutoAddPolicy ของโปรเจ็กต์เดิม และแสดงเป็นคำเตือนของ Target</span>
                    </div>
                  {/if}
                {/if}
              </div>
            {/if}

            <small class="muted security-footnote">ระบบเปิดการตรวจสอบ TLS ไว้เป็นค่าเริ่มต้น ควรผ่อนปรน TLS เฉพาะเมื่อได้รับอนุมัติข้อยกเว้นด้านบนแล้ว</small>
            </fieldset>
          </details>

          <Toggle
            checked={targetForm.enabled}
            label="เปิดใช้ในการตรวจตอนเช้า"
            description="เฉพาะ Target ที่เปิดใช้จะถูกรวมในการตรวจ"
            onChange={(checked) => updateTarget({ enabled: checked })}
          />

            </div>
          </details>
        </form>

        {#if inlineProfileOpen}
          <section class="configuration-fieldset inline-profile" aria-label="ตั้งค่าบัญชี">
            <h3>เพิ่มบัญชีสำหรับ Target นี้</h3>
            <p class="muted">เมื่อบันทึก แอปจะเลือกโปรไฟล์นี้ให้ในฟอร์ม โดยใช้ปลายทางเดิม</p>
            {@render credentialForm(true)}
          </section>
        {/if}
        <details class="target-draft-section" aria-labelledby="target-draft-title">
          <summary id="target-draft-title">สรุปข้อมูลก่อนบันทึก</summary>
          <div class="config-section-head compact-section-head">
            <div>
              <p>แสดงเฉพาะค่าที่ปลอดภัย ข้อมูลยืนยันตัวตนและ secret จะไม่แสดงที่นี่</p>
            </div>
            <Badge tone={targetForm.enabled ? "positive" : "neutral"}>{targetForm.enabled ? "Enabled" : "Disabled"}</Badge>
          </div>
          <div class="table-wrap configuration-table-wrap">
            <table class="standard-table target-config-table">
              <caption class="sr-only">Current Target configuration summary</caption>
              <thead><tr><th>Target</th><th>ชุดตรวจ</th><th>ปลายทาง</th><th>โปรไฟล์ Credential</th></tr></thead>
              <tbody><tr>
                <td><strong>{targetForm.name || "ตั้งชื่อจากปลายทางเมื่อบันทึก"}</strong><small>{targetForm.id ? "Target เดิม" : "Target ใหม่ในเครื่อง"}</small></td>
                <td>{checkerName(targetForm.checkerKey)}</td>
                <td><span class="table-mono">{targetForm.endpoint || "—"}</span></td>
                <td>{profileLabel(targetForm.credentialProfileID)}</td>
              </tr></tbody>
            </table>
          </div>
        </details>
      </section>
    </dialog>

    <div class="configuration-grid" class:target-list-active={activeSection === "targets"}>
      <aside class="configuration-support" aria-label="Configuration support panels">
        <section class="panel support-panel profile-form-panel" id="profile-form-panel" aria-labelledby="profile-form-title" tabindex="-1">
          <div class="panel-heading">
            <div>
              <div class="eyebrow">Secret อยู่ในเครื่อง</div>
              <h2 id="profile-form-title">{profileForm.id ? "แก้ไขโปรไฟล์ Credential" : "โปรไฟล์ Credential"}</h2>
              <span class="muted">ส่งค่า Secret ครั้งเดียว ช่องที่เว้นว่างจะคงข้อมูลเดิมไว้</span>
            </div>
            <Tooltip content="หลังบันทึกแล้วจะไม่ส่งค่า Secret กลับมายังหน้าจอ"><span class="field-help" aria-label="การจัดการ Secret ของ Credential">?</span></Tooltip>
          </div>
          {#if !inlineProfileOpen}{@render credentialForm(false)}{/if}
        </section>

        <section class="panel support-panel" id="configuration-safety-panel" aria-labelledby="safety-title">
          <div class="panel-heading">
            <div><div class="eyebrow">เกราะป้องกันการทำงาน</div><h2 id="safety-title">การป้องกันความปลอดภัย</h2><span class="muted">เปิดใช้งานเสมอสำหรับแอปนี้</span></div>
            <Badge tone="positive">ป้องกันแล้ว</Badge>
          </div>
          <div class="settings-list">
            <div class="setting-row"><div class="setting-copy"><strong>การตรวจแบบอ่านอย่างเดียว</strong><span>ตรวจสอบเท่านั้น ไม่มีคำสั่งแก้ไขระบบ</span></div><Badge tone="positive">เปิด</Badge></div>
            <div class="setting-row"><div class="setting-copy"><strong>ปกปิด Credential</strong><span>Secret จะถูกปิดบังในประวัติและรายละเอียด</span></div><Badge tone="positive">เปิด</Badge></div>
            <div class="setting-row"><div class="setting-copy"><strong>แยกการทำงานของชุดตรวจ</strong><span>แพ็กเกจที่ไม่พร้อมจะแสดงเป็นไม่ทราบสถานะ</span></div><Badge tone="positive">เปิด</Badge></div>
          </div>
        </section>

        <section class="panel support-panel" aria-labelledby="connection-title">
          <div class="panel-heading">
            <div><div class="eyebrow">การทำงานของ Target ที่บันทึกไว้</div><h2 id="connection-title">ทดสอบการเชื่อมต่อ</h2><span class="muted">สถานะกำลังทำงาน สำเร็จ บางส่วน และล้มเหลวจะแสดงในหน้าระบบ</span></div>
            <Badge tone="info">ไม่สร้างการตรวจตอนเช้า</Badge>
          </div>
          <p class="support-copy">ใช้ทดสอบการเชื่อมต่อจาก Target ที่บันทึกไว้ในหน้าระบบ เพื่อตรวจสอบการเข้าถึงและความสามารถ ระบบจะตรวจการเชื่อมต่อเท่านั้น ไม่สร้างการตรวจตอนเช้าและไม่บันทึก Secret</p>
        </section>
      </aside>
    </div>
  </section>

  {#if activeSection === "targets" && targets.length > 0}
    <section class="panel target-panel stored-target-panel" id="stored-targets-panel" aria-labelledby="stored-targets-title">
      <div class="panel-heading">
        <div>
          <h2 id="stored-targets-title">Target ที่บันทึกไว้</h2>
          <span class="muted">รายการปลายทางทั้งหมดที่ตั้งค่าไว้ในเครื่องนี้</span>
        </div>
        <span role="status"><Badge tone="neutral">{targetFiltersActive ? `${visibleTargets.length} จาก ${targets.length} รายการ` : `${targets.length} รายการ`}</Badge></span>
      </div>
      <div class="target-filters" role="group" aria-label="ตัวกรอง Target ที่บันทึกไว้">
        <label class="target-filter-search">
          <span>ค้นหา Target</span>
          <Input type="search" placeholder="ชื่อ Target หรือปลายทาง" bind:value={targetTableState.search} />
        </label>
        <label>
          <span>กรองตามชุดตรวจ</span>
          <Select bind:value={targetTableState.checker}>
            <option value="">ทุกชุดตรวจ</option>
            {#each targetCheckerChoices as checkerKey (checkerKey)}
              <option value={checkerKey}>{checkerName(checkerKey)}</option>
            {/each}
          </Select>
        </label>
        <label>
          <span>กรองตามสถานะการใช้งาน</span>
          <Select bind:value={targetTableState.enabled}>
            <option value="">ทุกสถานะ</option>
            <option value="enabled">เปิดใช้งาน</option>
            <option value="disabled">ปิดใช้งาน</option>
          </Select>
        </label>
        <Button variant="outline" disabled={!targetFiltersActive && !targetTableState.search} on:click={clearTargetFilters}>ล้างตัวกรอง</Button>
      </div>
      <div class="table-wrap configuration-table-wrap">
        <table class="standard-table target-table">
          <caption class="sr-only">Target ที่บันทึกไว้</caption>
          <thead>
            <tr>
              {#each targetColumns as column (column.key)}
                <th scope="col" aria-sort={targetTableState.sort?.key === column.key ? (targetTableState.sort.descending ? "descending" : "ascending") : undefined}>
                  <Button variant="ghost" size="sm" className="target-sort" on:click={() => sortTargets(column.key)}>
                    {column.label}
                    {#if targetTableState.sort?.key !== column.key}
                      <ArrowUpDown size={12} aria-hidden="true" />
                    {:else if targetTableState.sort.descending}
                      <ArrowDown size={12} aria-hidden="true" />
                    {:else}
                      <ArrowUp size={12} aria-hidden="true" />
                    {/if}
                  </Button>
                </th>
              {/each}
              <th scope="col">การทำงาน</th>
            </tr>
          </thead>
          <tbody>
            {#each sortedTargets as target (target.id)}
              <tr>
                <td>
                  <strong>{target.name}</strong>
                  {#if targetUsesSSH(target)}
                    {@render sshTrust(target, false)}
                  {/if}
                </td>
                <td>{checkerName(target.checkerKey)}</td>
                <td><span class="table-mono">{target.endpoint}</span></td>
                <td>
                  <span class="status-chip {target.enabled ? 'OK' : 'UNKNOWN'}">{target.enabled ? "เปิดใช้งาน" : "ปิดใช้งาน"}</span>
                </td>
                <td>
                  <div class="row-actions table-actions">
                    <Button variant="outline" size="sm" on:click={() => (detailTarget = target)}>ดูรายละเอียด</Button>
                    <Button variant="outline" size="sm" on:click={() => onEditTarget(target)}>แก้ไข</Button>
                    <Button variant="outline" size="sm" on:click={() => onDuplicateTarget(target)}>ทำซ้ำ</Button>
                    <Button variant="outline" size="sm" disabled={!target.enabled || running} on:click={() => onTestConnection(target.id)}>ทดสอบ</Button>
                    <Button variant="outline" size="sm" disabled={running} on:click={() => onToggleTarget(target)}>{target.enabled ? "ปิด" : "เปิด"}</Button>
                    <Button variant="destructive" size="sm" disabled={running || deletingTarget === target.id} on:click={() => onDeleteTarget(target.id)}>{deletingTarget === target.id ? "กำลังลบ…" : "ลบ"}</Button>
                  </div>
                </td>
              </tr>
            {:else}
              <tr><td colspan="5" class="target-filter-empty">ไม่พบ Target ที่ตรงกับตัวกรอง</td></tr>
            {/each}
          </tbody>
        </table>
      </div>
    </section>
  {/if}

  {#if activeSection === "profiles" && profiles.length > 0}
    <section class="panel profile-panel stored-profile-panel" id="stored-profiles-panel" aria-labelledby="stored-profiles-title">
      <div class="panel-heading">
        <div><div class="eyebrow">ข้อมูลอ้างอิงในเครื่อง</div><h2 id="stored-profiles-title">โปรไฟล์ Credential ที่บันทึกไว้</h2><span class="muted">ข้อมูลได้รับการปกป้องโดยผู้ใช้ Windows ปัจจุบัน แสดงเฉพาะ metadata ที่ปลอดภัย</span></div>
        <Badge tone="neutral">{profiles.length} โปรไฟล์</Badge>
      </div>
      <div class="table-wrap configuration-table-wrap">
        <table class="standard-table profile-table">
          <caption class="sr-only">โปรไฟล์ Credential ที่บันทึกไว้</caption>
          <thead><tr><th>โปรไฟล์</th><th>ชนิด</th><th>คำอธิบายบัญชี</th><th>Secret</th><th>การทำงาน</th></tr></thead>
          <tbody>
            {#each profiles as profile (profile.id)}
              <tr>
                <td><strong>{profile.name}</strong><small>แสดงเป็นข้อมูลอ้างอิงเท่านั้น</small></td>
                <td>{profile.kind}</td>
                <td>{profile.accountHint || "—"}</td>
                <td><Badge tone="positive">ปกป้องแล้ว</Badge></td>
                <td>
                  <div class="row-actions table-actions">
                    <Button variant="outline" size="sm" disabled={deletingProfile !== ""} ariaLabel={`แก้ไขโปรไฟล์ Credential ${profile.name}`} on:click={() => editProfile(profile)}>แก้ไข</Button>
                    <Button variant="destructive" size="sm" disabled={deletingProfile !== ""} on:click={() => onDeleteProfile(profile.id, profile.name)}>{deletingProfile === profile.id ? "กำลังลบ…" : "ลบ"}</Button>
                  </div>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </section>
  {/if}
</div>

<dialog bind:this={detailDialog} class="target-dialog target-details-dialog" aria-labelledby="target-details-title" on:cancel={(event) => { event.preventDefault(); detailTarget = null; }}>
  {#if detailTarget}
    <section class="config-section">
      <div class="config-section-head"><div><h2 id="target-details-title">รายละเอียด Target: {detailTarget.name}</h2><p>ข้อมูลที่บันทึกไว้ในรายการนี้</p></div><Button variant="outline" on:click={() => (detailTarget = null)}>ปิดรายละเอียด</Button></div>
      <dl class="saved-target-details">
        <dt>ชื่อ Target</dt><dd>{detailTarget.name}</dd>
        <dt>ชุดตรวจสุขภาพ</dt><dd>{checkerName(detailTarget.checkerKey)}</dd>
        <dt>ปลายทาง</dt><dd>{detailTarget.endpoint}</dd>
        <dt>โปรไฟล์ Credential</dt><dd>{profileLabel((detailTarget as Target & { credentialProfileID?: string }).credentialProfileID)}</dd>
        <dt>สถานะ</dt><dd>{detailTarget.enabled ? "เปิดใช้งาน" : "ปิดใช้งาน"}</dd>
        {#each detailConfiguration(detailTarget) as [key, value]}
          <dt>{configurationLabel(detailTarget, key)}</dt><dd>{value || "ไม่ได้กำหนด (ใช้พฤติกรรมเริ่มต้นของชุดตรวจ)"}</dd>
        {/each}
        <dt>ตรวจสอบใบรับรอง TLS</dt><dd>{detailTarget.transport?.verifyTLS === undefined ? "ไม่ได้กำหนด (ใช้ค่าเริ่มต้น)" : detailTarget.transport.verifyTLS ? "เปิดการตรวจสอบ" : "ปิดการตรวจสอบ"}</dd>
        <dt>ผ่อนปรน TLS</dt><dd>{detailTarget.transport?.allowInsecureTLS ? "อนุญาต" : "ไม่อนุญาต"}</dd>
        <dt>อนุญาต HTTP</dt><dd>{detailTarget.transport?.allowInsecureHTTP ? "อนุญาต" : "ไม่อนุญาต"}</dd>
        <dt>Custom CA</dt><dd>{detailTarget.transport?.customCAPEM ? "กำหนดแล้ว" : "ไม่ได้กำหนด"}</dd>
        <dt>SSH fingerprint</dt><dd>{detailTarget.transport?.sshFingerprint || "ไม่ได้กำหนด"}</dd>
        <dt>รับ SSH key ที่ยังไม่มี pin</dt><dd>{detailTarget.transport?.acceptUnknownSSHHostKeys ? "อนุญาต" : "ไม่อนุญาต"}</dd>
      </dl>
      <p class="muted">ค่าที่ไม่ได้กำหนดจะใช้พฤติกรรมเริ่มต้นของชุดตรวจ ไม่แสดงรหัสผ่านหรือ Secret</p>
      <Button on:click={() => { const target = detailTarget; detailTarget = null; if (target) onEditTarget(target); }}>แก้ไข Target นี้</Button>
    </section>
  {/if}
</dialog>

<style>
  .saved-target-next { display: grid; gap: 10px; padding: 14px; margin-bottom: 12px; }
  .saved-target-next h2, .saved-target-next p, .inline-profile h3 { margin: 0; }
  .saved-target-connection { padding: 8px 10px; border-left: 2px solid var(--console-border-strong); }
  .inline-profile { margin-top: 12px; padding: 14px; }
  .inline-profile .compact-form { margin-top: 10px; }
  .configuration-page {
    display: grid;
    gap: 16px;
  }

  .configuration-panel {
    padding: 0;
    overflow: hidden;
  }

  .config-tabs {
    display: flex;
    gap: 4px;
    padding: 14px 18px 12px;
    overflow-x: auto;
    border-bottom: 1px solid var(--console-border-soft, #282b2e);
  }

  .config-tabs :global(.config-tab) {
    min-height: 30px;
    padding-inline: 10px;
    border: 1px solid transparent;
    border-radius: 6px;
    color: var(--console-muted, #7e858a);
    font-size: 12px;
    white-space: nowrap;
  }

  .config-tabs :global(.config-tab:hover),
  .config-tabs :global(.config-tab.active) {
    border-color: var(--console-border, #363a3d);
    background: var(--console-surface-3, #252729);
    color: var(--console-text, #f2f4f5);
  }

  .configuration-grid {
    display: grid;
    grid-template-columns: minmax(0, 1.55fr) minmax(300px, .75fr);
    gap: 0;
    align-items: start;
  }

  .configuration-target-section {
    min-width: 0;
    border-right: 1px solid var(--console-border-soft, #282b2e);
  }

  .configuration-support {
    display: grid;
    gap: 14px;
    min-width: 0;
    padding: 18px;
  }

  .config-section,
  .target-draft-section { padding: 18px; }

  .target-list-overview { display: flex; align-items: center; justify-content: space-between; gap: 16px; padding: 20px; }
  .target-list-overview h2 { margin: 0 0 6px; }
  .target-list-overview p { margin: 0; }
  .configuration-grid { grid-template-columns: minmax(0, 1fr); }
  .target-list-active { display: none; }
  .target-dialog { margin: auto; width: min(850px, calc(100vw - 32px)); max-height: calc(100dvh - 40px); padding: 0; color: var(--console-text, #f2f4f5); background: var(--console-chrome, #17191c); border: 1px solid var(--console-border-strong, #363a3d); border-radius: 12px; box-shadow: 0 24px 80px #0008; overflow: auto; }
  .target-dialog::backdrop { background: #000a; }
  .target-edit-actions { position: sticky; top: -18px; z-index: 2; padding: 12px 0; background: var(--console-chrome, #17191c); justify-content: flex-end; border-bottom: 1px solid var(--console-border-soft, #282b2e); }
  .advanced-disclosure { border: 1px solid var(--console-border-soft, #282b2e); border-radius: 8px; }
  .advanced-disclosure > summary { padding: 14px; cursor: pointer; font-weight: 600; }
  .advanced-disclosure > summary small { display: block; font-weight: 400; color: var(--console-muted); margin-top: 5px; }
  .advanced-content { display: grid; gap: 16px; padding: 14px; }
  .saved-target-details { display: grid; grid-template-columns: minmax(120px, 1fr) minmax(0, 2fr); gap: 10px 18px; }
  .saved-target-details dt { color: var(--console-muted); }
  .saved-target-details dd { margin: 0; overflow-wrap: anywhere; white-space: pre-wrap; }
  .target-error-summary { padding: 14px; border: 1px solid var(--health-critical, #ef4444); border-radius: 8px; color: var(--health-critical, #ef4444); }
  .target-error-summary ul { margin: 8px 0 0; padding-left: 20px; }
  .target-error-summary button { color: inherit; text-decoration: underline; cursor: pointer; background: transparent; border: 0; padding: 4px 0; text-align: left; }
  .target-dialog :global(input[aria-invalid="true"]), .target-dialog :global(select[aria-invalid="true"]), .target-dialog :global(textarea[aria-invalid="true"]) { border-color: var(--health-critical, #ef4444); box-shadow: 0 0 0 1px var(--health-critical, #ef4444); }
  .target-save-error { color: var(--console-danger, #fb7185); }

  .target-draft-section {
    border-top: 1px solid var(--console-border-soft, #282b2e);
  }

  .config-section-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 14px;
    margin-bottom: 14px;
  }

  .config-section-head h2 {
    margin: 3px 0 0;
  }


  .config-section-head p {
    margin-top: 4px;
    color: var(--console-muted, #7e858a);
    font-size: 12px;
  }

  .compact-section-head {
    margin-bottom: 10px;
  }

  .configuration-section-status,
  .ssh-trust-heading,
  .configuration-actions,
  .table-actions {
    display: flex;
    align-items: center;
    gap: 7px;
    flex-wrap: wrap;
  }

  .configuration-section-status {
    justify-content: flex-end;
  }

  .configuration-form,
  .compact-form {
    margin-top: 0;
  }

  .configuration-field-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 12px;
  }

  .configuration-field {
    display: grid;
    min-width: 0;
    gap: 6px;
  }

  .configuration-field-wide {
    grid-column: 1 / -1;
  }

  .configuration-field > label,
  .ssh-trust-heading label {
    color: var(--console-text-2, #b5babd);
    font-size: 12px;
    font-weight: 600;
  }

  .configuration-fieldset {
    display: grid;
    gap: 12px;
    margin: 0;
    padding: 13px;
    border: 1px solid var(--console-border, #363a3d);
    border-radius: 8px;
    background: rgba(17, 18, 19, .32);
  }

  .configuration-fieldset legend {
    padding: 0 5px;
    color: var(--console-muted, #7e858a);
    font-size: 11px;
    font-weight: 700;
  }

  .security-fieldset {
    border-color: color-mix(in srgb, var(--console-primary, #3299d3) 32%, var(--console-border, #363a3d));
    background: color-mix(in srgb, var(--console-surface-2, #202224) 62%, transparent);
  }

  .security-flag-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px;
  }

  .configuration-field small,
  .ssh-trust-card small,
  .secret-handling-note span {
    color: var(--console-muted, #7e858a);
    font-size: 11px;
    line-height: 1.45;
  }

  .checker-description { display: grid; gap: 4px; padding: 10px 11px; border: 1px solid color-mix(in srgb, var(--console-info) 28%, var(--console-border)); border-radius: 7px; background: color-mix(in srgb, var(--console-info) 7%, transparent); color: var(--console-text-2); font-size: 12px; line-height: 1.45; }
  .checker-description strong { color: var(--console-text); font-size: 12px; }
  .security-disclosure { border: 1px solid var(--console-border); border-radius: 8px; background: rgba(17, 18, 19, .32); }
  .security-disclosure > summary { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 12px 13px; color: var(--console-text); cursor: pointer; list-style: none; }
  .security-disclosure > summary::-webkit-details-marker { display: none; }
  .security-disclosure > summary::before { content: "›"; color: var(--console-primary-strong); font-size: 20px; line-height: 1; transform: rotate(0deg); transition: transform .15s ease; }
  .security-disclosure[open] > summary::before { transform: rotate(90deg); }
  .security-disclosure > summary > span { display: grid; gap: 3px; min-width: 0; }
  .security-disclosure > summary strong { font-size: 13px; }
  .security-disclosure > summary small { color: var(--console-muted); font-size: 11px; }
  .security-disclosure > summary :global(.ui-badge) { flex: 0 0 auto; }
  .security-disclosure .security-fieldset { border: 0; border-top: 1px solid var(--console-border-soft); border-radius: 0; }

  .transport-exception,
  .secret-handling-note {
    display: grid;
    gap: 3px;
    padding: 10px 11px;
    border: 1px solid color-mix(in srgb, var(--health-warning) 35%, transparent);
    border-radius: 7px;
    background: color-mix(in srgb, var(--health-warning) 8%, transparent);
    color: var(--health-warning);
    font-size: 11px;
  }

  .transport-exception strong,
  .secret-handling-note strong {
    color: var(--health-warning);
    font-size: 12px;
  }

  .field-error {
    color: var(--health-critical) !important;
  }

  .ssh-trust-card {
    display: grid;
    gap: 8px;
    padding: 11px;
    border: 1px solid var(--console-border, #363a3d);
    border-radius: 7px;
    background: rgba(32, 34, 36, .7);
  }

  .ssh-trust-heading {
    align-items: flex-start;
    justify-content: space-between;
  }

  .ssh-trust-heading > div {
    display: grid;
    gap: 4px;
    min-width: 0;
  }

  .security-footnote {
    display: block;
    line-height: 1.45;
  }

  .configuration-actions {
    justify-content: flex-end;
  }

  .target-draft-section {
    padding-top: 16px;
  }

  .table-wrap {
    min-width: 0;
    overflow-x: auto;
  }

  .configuration-table-wrap {
    border: 1px solid var(--console-border-soft, #282b2e);
    border-radius: 7px;
    background: rgba(17, 18, 19, .42);
  }

  .target-filters {
    display: flex;
    flex-wrap: wrap;
    align-items: end;
    gap: 8px 12px;
    margin: 10px 0;
  }

  .target-filters label {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 4px;
    flex: 1 1 150px;
    min-width: 0;
    color: var(--console-muted);
    font-size: 11px;
  }

  .target-filters .target-filter-search { flex-basis: 220px; }
  .target-table :global(.target-sort) { padding-inline: 0; font: inherit; color: inherit; }
  .target-filter-empty { text-align: center; color: var(--console-muted); }

  .target-config-table,
  .profile-table {
    min-width: 650px;
  }

  .target-config-table th,
  .target-config-table td,
  .profile-table th,
  .profile-table td {
    padding-inline: 11px;
  }

  .target-config-table th:first-child,
  .target-config-table td:first-child,
  .profile-table th:first-child,
  .profile-table td:first-child {
    padding-left: 12px;
  }

  .target-config-table th:last-child,
  .target-config-table td:last-child,
  .profile-table th:last-child,
  .profile-table td:last-child {
    padding-right: 12px;
  }

  .target-config-table td small,
  .profile-table td small {
    display: block;
    margin-top: 3px;
    color: var(--console-muted, #7e858a);
    font-size: 10px;
  }

  .table-mono {
    overflow-wrap: anywhere;
    color: var(--console-text-2, #b5babd);
    font-family: Consolas, "Cascadia Mono", monospace;
    font-size: 10px;
  }

  .ssh-trust-actions {
    display: grid;
    justify-items: start;
    gap: 4px;
    max-width: 290px;
    margin-top: 5px;
  }

  .ssh-trust-fingerprint {
    overflow-wrap: anywhere;
    color: var(--console-text-2, #b5babd);
    font-family: Consolas, "Cascadia Mono", monospace;
    font-size: 9px;
  }

  .support-panel {
    min-width: 0;
  }

  .support-panel .panel-heading {
    align-items: flex-start;
  }

  .support-panel .panel-heading h2 {
    margin-top: 3px;
  }

  .support-panel .panel-heading .muted {
    display: block;
    max-width: 270px;
    margin-top: 4px;
    line-height: 1.45;
  }

  .settings-list {
    display: grid;
    gap: 0;
  }

  .setting-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 12px 0;
    border-top: 1px solid var(--console-border-soft, #282b2e);
  }

  .setting-row:first-child {
    padding-top: 0;
    border-top: 0;
  }

  .setting-row:last-child {
    padding-bottom: 0;
  }

  .setting-copy {
    display: grid;
    gap: 3px;
    min-width: 0;
  }

  .setting-copy strong {
    color: var(--console-text, #f2f4f5);
    font-size: 12px;
  }

  .setting-copy span {
    color: var(--console-muted, #7e858a);
    font-size: 11px;
    line-height: 1.4;
  }

  .support-copy {
    color: var(--console-text-2, #b5babd);
    font-size: 12px;
    line-height: 1.55;
  }

  .stored-profile-panel {
    min-width: 0;
  }

  .stored-profile-panel .panel-heading {
    align-items: flex-start;
  }

  .stored-profile-panel .panel-heading .muted {
    display: block;
    margin-top: 4px;
  }

  .profile-table .table-actions {
    min-width: 150px;
  }

  @container app-content (max-width: 1240px) {
    .configuration-grid {
      grid-template-columns: minmax(0, 1fr);
    }
  }

  @container app-content (max-width: 980px) {
    .configuration-grid {
      grid-template-columns: 1fr;
    }

    .configuration-target-section {
      border-right: 0;
      border-bottom: 1px solid var(--console-border-soft, #282b2e);
    }

    .configuration-support {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }

    .profile-form-panel {
      grid-column: 1 / -1;
    }
  }

  @container app-content (max-width: 680px) {
    .configuration-field-grid,
    .security-flag-grid,
    .configuration-support {
      grid-template-columns: 1fr;
    }

    .configuration-section-status {
      align-items: flex-end;
      flex-direction: column;
    }
  }
</style>
