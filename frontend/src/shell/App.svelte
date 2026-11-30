<script lang="ts">
  import { hardwareOverview } from "../systems/hardware-overview";
	import { hardwareCoverageDetails, hardwarePorts } from "../systems/hardware-evidence";
  import { onMount } from "svelte";
  import type { Component } from "svelte";
  import {
    Activity,
    AlertCircle,
    AlertTriangle,
    Boxes,
    CheckCircle2,
    Clock3,
    EllipsisVertical,
    HardDrive,
    Info,
    LayoutDashboard,
    LoaderCircle,
    MonitorPlay,
    PackageOpen,
    PanelLeftClose,
    PanelLeftOpen,
    Settings2,
    ShieldCheck,
    X,
  } from "@lucide/svelte";
  import { Alert, Button, ConfirmDialog, Progress, RetryAlert, Separator, Skeleton, Tooltip } from "../lib/components/ui";
  import appLogo from "../assets/logo.png";
  import SystemsWorkspace from "../systems/SystemsWorkspace.svelte";
  import { omitActiveDirectorySiteFields } from "../systems/active-directory";
  import { oracleWorkspaceSummary } from "../systems/oracle";
  import ActivityPage from "./pages/ActivityPage.svelte";
  import ConfigurationPage from "./pages/ConfigurationPage.svelte";
  import ConfigurationTransfer from "./ConfigurationTransfer.svelte";
  import DashboardPage from "./pages/DashboardPage.svelte";
  import HistoryPage from "./pages/HistoryPage.svelte";
  import InventoryPage from "./pages/InventoryPage.svelte";
  import IssuesPage from "./pages/IssuesPage.svelte";
  import type { PersistedResult, SavedTargetTableState } from "./pages/types";
  import { buildHistoryDateOptions, filterHistoryByDate, historyDateKey, type HistoryDateOption } from "./history-view";
  import { displayText, flattenDisplayDetails, systemsStatusLabel, type SystemsDetailRow } from "../systems/common";
  import type { SystemWorkspaceRow } from "../systems/workspace";
  import { displaySystemTargetName, formatHardwareAddress, formatMemoryCapacity, formatMemoryPercent, hasMemoryEvidence } from "../systems/workspace-view";
  import { formatDuration, formatRelativeTime } from "../ui/format";
  import {
    classifyConnectionResult,
    classifyError,
    classifyRunSnapshot,
    appendProgress,
    emptyProgressAccumulator,
    normalizeStatus,
    operationStateText,
    progressFromAccumulator,
    type ActiveIssue,
    type ActivityEvent,
    type HistoryRow,
    type OperationState,
    type ProgressPayload,
    type ProgressAccumulator,
  } from "../operations/operations";
  import { createConsoleService, type ConnectionResult, type CredentialProfile, type CredentialProfileInput, type Dashboard, type DesktopConsoleService, type ResultRef, type RunPlan, type Target, type TargetInput } from "./service";
  import type { ResultPayload } from "../operations/operations";
  import { hasInsecureTransport, isTransportFlag, normalizeCustomCAPEM, normalizeTargetTransport, transportRiskMessage, validateCustomCAPEM } from "./transport";
  import { operationDetailTh, operationLabelTh, pageLabel, statusLabelTh } from "../ui/locale";
  import { localizeBackendMessage, validationErrorsByField } from "../ui/errors";

  const service = createConsoleService();
  const navigation: Array<{ label: string; icon: Component }> = [
    { label: "Dashboard", icon: LayoutDashboard },
    { label: "Systems", icon: Boxes },
    { label: "Issues", icon: AlertTriangle },
    { label: "History", icon: Clock3 },
    { label: "Configuration", icon: Settings2 },
  ];

  type ToastItem = {
    id: string;
    tone: "positive" | "warning" | "critical" | "info";
    title: string;
    message?: string;
  };
  let toasts: ToastItem[] = [];

  function showToast(tone: ToastItem["tone"], title: string, message?: string, durationMs = 4500) {
    const id = Math.random().toString(36).substring(2, 9);
    toasts = [...toasts, { id, tone, title, message }];
    if (durationMs > 0) {
      setTimeout(() => {
        dismissToast(id);
      }, durationMs);
    }
  }

  function dismissToast(id: string) {
    toasts = toasts.filter((t) => t.id !== id);
  }
  const checkerOptions = [
    ["server.memory", "หน่วยความจำเซิร์ฟเวอร์"],
    ["active-directory", "Active Directory"],
    ["oracle.database", "ฐานข้อมูล Oracle"],
    ["hardware.management", "การจัดการฮาร์ดแวร์"],
    ["service-checks", "Service Checks"],
  ] as const;
  const uiMode = import.meta.env.VITE_UI_MODE === "mock" ? "mock" : "production";

  type NativeWindowRuntime = {
    WindowMinimise?: () => void;
    WindowToggleMaximise?: () => void;
    Quit?: () => void;
  };

  type ConfigurationSection = "targets" | "profiles" | "security";
  type PendingDelete =
    | { kind: "target"; id: string; name: string }
    | { kind: "profile"; id: string; name: string }
    | null;

  let activePage = "Dashboard";
  let sidebarCollapsed = false;
  let selectedSystemsSuite = "server.memory";
  let requestedSystemsTargetID = "";
  let savedTargetID = "";
  let inlineProfileOpen = false;
  let inlineProfileError = "";
  let configurationSection: ConfigurationSection = "targets";
  let targetEditorOpen = false;
  let dashboard: Dashboard = { configured: false, targetCount: 0, credentialCount: 0, activeRun: false };
  let targets: Target[] = [];
  let profiles: CredentialProfile[] = [];
  let history: HistoryRow[] = [];
  let sessionRunIDs: string[] = [];
  let historyDateFilter = "";
  let historyDateOptions: HistoryDateOption[] = [];
  let dashboardHistory: HistoryRow[] = [];
  let dashboardIssues: ActiveIssue[] = [];
  let dashboardActivity: ActivityEvent[] = [];
  let issues: ActiveIssue[] = [];
  let activity: ActivityEvent[] = [];
  let loading = true;
  let dataState: "loading" | "ready" | "partial" = "loading";
  let runState: OperationState = "idle";
  let runInFlight = false;
  let cancelRequested = false;
  let runMessage = operationDetailTh(operationStateText("idle").label, operationStateText("idle").detail);
  let activeRunID = "";
  let progressAccumulator: ProgressAccumulator = emptyProgressAccumulator();
  let connectionByTarget: Record<string, ConnectionResult> = {};
  let connectionStateByTarget: Record<string, OperationState> = {};
  let connectionMessageByTarget: Record<string, string> = {};
  let errorMessage = "";
  let notice = "";
  let deletingProfile = "";
  let deletingTarget = "";
  let openMenuTargetId = "";
  let pendingDelete: PendingDelete = null;
  let targetFieldErrors: Record<string, string> = {};
  let profileFieldErrors: Record<string, string> = {};
  let retrying = false;
  let observedFingerprintByTarget: Record<string, string> = {};
  let fingerprintStateByTarget: Record<string, OperationState> = {};
  let fingerprintMessageByTarget: Record<string, string> = {};

  let historyDetailsByRun: Record<string, PersistedResult[]> = {};
  let historyDetailsErrorByRun: Record<string, string> = {};
  let historyDetailsLoading = "";
  let inventoryResults: PersistedResult[] = [];
	let hardwarePortsByTarget: Record<string, Array<{id: string; name: string}>> = {};
  let inventoryLoading = false;
  let inventoryLoaded = false;
  let inventoryError = "";
  let workspaceRows: SystemWorkspaceRow[] = [];
  const workspaceRowsCache = new WeakMap<PersistedResult, { target: Target | undefined; rows: SystemWorkspaceRow[] }>();
  let refreshGeneration = 0;
  type ReportSection = "history" | "issues" | "activity";
  let sectionState: Partial<Record<ReportSection, "ready" | "error">> = {};
  const sectionsInFlight = new Map<ReportSection, Promise<void>>();
  const detailsInFlight = new Map<string, Promise<ResultPayload | undefined>>();

  let selectedHistory: HistoryRow | null = null;
  let historyDrawerOpen = false;
  let historyDrawerTrigger: HTMLElement | null = null;

  let targetForm: TargetInput = emptyTargetForm();
  let targetTableState: SavedTargetTableState = { search: "", checker: "", enabled: "" };
  let profileForm: CredentialProfileInput = emptyProfileForm();
  let savingTarget = false;
  let savingProfile = false;
  let customCAFileName = "";
  let customCAFileError = "";
  let historyStatusFilter = "ALL";
  let historySearch = "";
  let exportingRun = "";

  $: progressView = progressFromAccumulator(progressAccumulator);
  $: hasProgress = progressAccumulator.hasEvents;
  $: activeTargetIDs = progressView.active.map((item) => item.targetID);
  $: running = runInFlight;
  $: runStateInfo = operationStateText(runState);
  $: runStateLabelTh = operationLabelTh(runStateInfo.label);
  $: runStateMessageTh = operationDetailTh(runStateInfo.label, runMessage);
  $: insecureTargets = targets.filter((target) => hasInsecureTransport(target.transport));
  $: targetFormHasInsecureTransport = hasInsecureTransport(targetForm.transport);
  $: customCAPEMValidationMessage = validateCustomCAPEM(targetForm.transport?.customCAPEM);
  $: if (!loading) void loadPage(activePage);
  $: historyDateOptions = activePage === "History" ? buildHistoryDateOptions(history) : [];
  $: sessionRuns = new Set(sessionRunIDs);
  $: dashboardHistory = uiMode === "mock" ? history : history.filter((row) => sessionRuns.has(row.runID));
  $: dashboardIssues = uiMode === "mock" ? issues : issues.filter((issue) => sessionRuns.has(issue.runID));
  $: dashboardActivity = uiMode === "mock" ? activity : activity.filter((event) => event.runID && sessionRuns.has(event.runID));
  $: filteredHistory = (activePage !== "History" ? [] : uiMode === "mock" && !historyDateFilter ? history : filterHistoryByDate(history, historyDateFilter)).filter((row) => {
    const matchesStatus = historyStatusFilter === "ALL" || normalizeStatus(row.overallStatus) === historyStatusFilter;
    const needle = historySearch.trim().toLowerCase();
    const matchesSearch = needle === "" || row.runID.toLowerCase().includes(needle) || row.results.some((result) => result.targetName.toLowerCase().includes(needle) || result.checkerKey.toLowerCase().includes(needle));
    return matchesStatus && matchesSearch;
  });
  $: selectedHistoryResults = selectedHistory ? historyDetailsByRun[selectedHistory.runID] ?? selectedHistory.results.map(withoutPersistedDetails) : [];
  $: targetsByID = new Map(targets.map((target) => [target.id, target]));
  $: workspaceRows = activePage === "Systems" ? inventoryResults.flatMap((result) => cachedWorkspaceRows(result, targetsByID.get(result.targetID))) : [];

  function rememberSessionRun(runID: string) {
    if (runID && !sessionRunIDs.includes(runID)) sessionRunIDs = [...sessionRunIDs, runID];
  }

  async function refresh() {
    const generation = ++refreshGeneration;
    sectionsInFlight.clear();
    detailsInFlight.clear();
    sectionState = {};
    loading = true;
    dataState = "loading";
    errorMessage = "";
    historyDetailsByRun = {};
    historyDetailsErrorByRun = {};
    historyDetailsLoading = "";
    hardwarePortsByTarget = {};
    inventoryResults = [];
    inventoryLoaded = false;
    inventoryLoading = false;
    inventoryError = "";
    try {
      const primary = await Promise.all([
        service.getDashboard(),
        service.listTargets(),
        service.listCredentialProfiles(),
      ]);
      if (generation !== refreshGeneration) return;
      [dashboard, targets, profiles] = primary;
      dataState = "ready";
    } catch (error) {
      if (generation !== refreshGeneration) return;
      dataState = "partial";
      errorMessage = safeError(error);
    } finally {
      if (generation === refreshGeneration) loading = false;
    }
  }

  function loadSection(section: ReportSection): Promise<void> {
    if (sectionState[section] === "ready") return Promise.resolve();
    const pending = sectionsInFlight.get(section);
    if (pending) return pending;
    const generation = refreshGeneration;
    const work = (async () => {
      try {
        if (section === "history") {
          const rows = await service.listHistory();
          if (generation === refreshGeneration) history = rows;
        } else if (section === "issues") {
          const rows = await service.listIssues();
          if (generation === refreshGeneration) issues = rows;
        } else {
          const events = await service.listActivity();
          if (generation === refreshGeneration) activity = events;
        }
        if (generation === refreshGeneration) sectionState = { ...sectionState, [section]: "ready" };
      } catch (error) {
        if (generation === refreshGeneration) sectionState = { ...sectionState, [section]: "error" };
        throw error;
      } finally {
        if (generation === refreshGeneration) sectionsInFlight.delete(section);
      }
    })();
    sectionsInFlight.set(section, work);
    return work;
  }

  async function loadPage(page: string) {
    const generation = refreshGeneration;
    try {
      if (page === "Dashboard" && (uiMode === "mock" || sessionRunIDs.length > 0)) {
        await Promise.all([loadSection("history"), loadSection("issues"), loadSection("activity")]);
      } else if (page === "History") {
        await loadSection("history");
        if (generation === refreshGeneration && activePage === page && selectedHistory && historyDrawerOpen) {
          void loadHistoryDetails(selectedHistory);
        }
      } else if (page === "Issues") {
        await loadSection("issues");
      } else if (page === "Activity") {
        await loadSection("activity");
      } else if (page === "Systems" || page === "Inventory") {
        await loadInventory();
      }
    } catch (error) {
      if (generation === refreshGeneration && activePage === page) {
        dataState = "partial";
        errorMessage = safeError(error);
      }
    }
  }

  function syncDesktopScale() {
    const scale = window.innerWidth / 1440;
    document.documentElement.style.setProperty("--desktop-scale", String(scale));
    document.documentElement.style.setProperty("--desktop-height", `${window.innerHeight / scale}px`);
  }

  onMount(() => {
    syncDesktopScale();
    void refresh();
  });

  async function retryRefresh() {
    retrying = true;
    try {
      await refresh();
    } finally {
      retrying = false;
    }
  }

  function configure(section: ConfigurationSection = "targets") {
    activePage = "Configuration";
    configurationSection = section;
    targetEditorOpen = section === "security";
    targetFieldErrors = {};
    targetForm = emptyTargetForm();
    savedTargetID = "";
    if (inlineProfileOpen) closeInlineProfile();
    if (section === "profiles") profileForm = emptyProfileForm();
    customCAFileName = "";
    customCAFileError = "";
    notice = "";
    errorMessage = "";
    service.openConfiguration();
  }

  function configureURL() {
    configure();
    targetForm = { ...targetForm, checkerKey: "service-checks", configuration: { component: "http-health" } };
    targetEditorOpen = true;
  }

  function openInlineProfile() {
    profileForm = emptyProfileForm();
    profileFieldErrors = {};
    inlineProfileError = "";
    inlineProfileOpen = true;
  }

  function closeInlineProfile() {
    profileForm = emptyProfileForm();
    profileFieldErrors = {};
    inlineProfileError = "";
    inlineProfileOpen = false;
  }

  async function runConfiguredTarget(target: Target) {
    const snapshot = await run({ scope: "TARGET", targetIDs: [target.id] });
    if (activePage === "Configuration" && savedTargetID === target.id &&
        snapshot?.results?.some((result) => result.targetID === target.id)) {
      openSystemsSuite(target.checkerKey, target.id);
    }
  }

  function selectPage(page: string) {
    activePage = page;
  }

  function toggleSidebar() {
    sidebarCollapsed = !sidebarCollapsed;
  }

  function nativeWindowRuntime(): NativeWindowRuntime | undefined {
    if (typeof window === "undefined") return undefined;
    return (window as Window & { runtime?: NativeWindowRuntime }).runtime;
  }

  function minimizeWindow() {
    nativeWindowRuntime()?.WindowMinimise?.();
  }

  function toggleWindowMaximize() {
    nativeWindowRuntime()?.WindowToggleMaximise?.();
  }

  function closeWindow() {
    nativeWindowRuntime()?.Quit?.();
  }

  function openSystemsSuite(checkerKey: string, targetID = "") {
    selectedSystemsSuite = checkerKey;
    requestedSystemsTargetID = targetID;
    activePage = "Systems";
  }

  function openIssue(issue: ActiveIssue) {
    openSystemsSuite(issue.checkerKey, issue.targetID);
  }

  function rerunIssue(issue: ActiveIssue) {
    void run({ scope: "TARGET", targetIDs: [issue.targetID] });
  }

  function editIssueTarget(issue: ActiveIssue) {
    const target = targets.find((item) => item.id === issue.targetID);
    if (target) {
      editTarget(target);
      return;
    }
    configure("targets");
    notice = "ไม่พบ Target เดิมแล้ว โปรดเลือก Target ที่ต้องการตั้งค่าใหม่";
  }

  function openActivityRun(runID: string) {
    const row = dashboardHistory.find((item) => item.runID === runID);
    if (row) {
      activePage = "History";
      openHistoryDetails(row, null);
      return;
    }
    selectPage("History");
  }

  function openActivityTarget(targetID: string) {
    const target = targets.find((item) => item.id === targetID);
    openSystemsSuite(target?.checkerKey ?? selectedSystemsSuite, targetID);
  }

  function editTarget(target: Target) {
	if (target.checkerKey === "hardware.management") void loadHardwarePorts(target.id);
    targetEditorOpen = true;
    targetFieldErrors = {};
    const configuredTarget = target as Target & { credentialProfileID?: string };
    targetForm = {
      id: target.id,
      name: target.name,
      checkerKey: target.checkerKey,
      endpoint: target.endpoint,
      enabled: target.enabled,
      configuration: { ...(target.configuration ?? {}) },
      credentialProfileID: configuredTarget.credentialProfileID ?? "",
      transport: { ...(target.transport ?? {}) },
    };
    customCAFileName = target.transport?.customCAPEM ? "โหลดใบรับรอง CA ที่บันทึกไว้แล้ว" : "";
    customCAFileError = "";
    configurationSection = "targets";
    savedTargetID = "";
    activePage = "Configuration";
    notice = "กำลังแก้ไข Target ที่เลือก กดบันทึกเพื่อใช้การตั้งค่าใหม่";
    errorMessage = "";
    service.openConfiguration();
  }

  function duplicateTarget(target: Target) {
    targetEditorOpen = true;
    const configuredTarget = target as Target & { credentialProfileID?: string };
    targetForm = {
      name: `${target.name} (สำเนา)`,
      checkerKey: target.checkerKey,
      endpoint: target.endpoint,
      enabled: target.enabled,
      configuration: { ...(target.configuration ?? {}) },
      credentialProfileID: configuredTarget.credentialProfileID ?? "",
      transport: { ...(target.transport ?? {}) },
    };
    customCAFileName = target.transport?.customCAPEM ? "โหลดใบรับรอง CA ที่บันทึกไว้แล้ว" : "";
    customCAFileError = "";
    targetFieldErrors = {};
    savedTargetID = "";
    configurationSection = "targets";
    activePage = "Configuration";
    notice = `สร้างแบบฟอร์มจาก Target ${target.name} แล้ว แก้ชื่อและปลายทางก่อนบันทึก`;
    errorMessage = "";
    service.openConfiguration();
  }

  async function run(plan: RunPlan) {
    if (runInFlight) return;
    runInFlight = true;
    runState = "running";
    runMessage = operationDetailTh(operationStateText("running").label, operationStateText("running").detail);
    cancelRequested = false;
    activeRunID = "pending";
    progressAccumulator = emptyProgressAccumulator();
    errorMessage = "";
    notice = "";
    try {
      const snapshot = await service.startRun(plan, (event) => {
        activeRunID = event.runID;
        rememberSessionRun(event.runID);
        progressAccumulator = appendProgress(progressAccumulator, event);
        const phase = event.phase.toUpperCase();
        if (phase === "CANCELLED") {
          runState = "cancelled";
          runMessage = operationDetailTh(operationStateText("cancelled").label, operationStateText("cancelled").detail);
        } else if (phase === "TIMEOUT" || phase === "TIMED_OUT") {
          runState = "timeout";
          runMessage = operationDetailTh(operationStateText("timeout").label, operationStateText("timeout").detail);
        } else if (phase === "RUNNING" && !cancelRequested) {
          runState = "running";
          runMessage = operationDetailTh(operationStateText("running").label, operationStateText("running").detail);
        }
      });
      activeRunID = snapshot.run.id;
      rememberSessionRun(snapshot.run.id);
      const completedRunDate = historyDateKey(snapshot.run.completedAt || snapshot.run.startedAt);
      if (completedRunDate) historyDateFilter = completedRunDate;
      const outcome = classifyRunSnapshot(snapshot);
      runState = outcome === "running" ? "failure" : outcome;
      runMessage = runCompletionMessage(snapshot, runState);
      notice = "";
      if (runState === "success") {
        showToast("positive", "ตรวจสุขภาพเรียบร้อยแล้ว", runMessage || "การทำงานเสร็จสิ้นและมีผลลัพธ์พร้อมใช้งาน");
      } else if (runState === "failure") {
        showToast("critical", "การตรวจไม่สำเร็จ", runMessage);
      } else if (runState === "cancelled") {
        showToast("warning", "ยกเลิกการตรวจแล้ว", "การทำงานถูกยกเลิกเรียบร้อย");
      } else {
        showToast("info", operationLabelTh(runStateLabelTh), runMessage);
      }
      return snapshot;
    } catch (error) {
      const outcome = cancelRequested ? "cancelled" : classifyError(error);
      runState = outcome;
      runMessage = `${operationDetailTh(operationStateText(outcome).label, operationStateText(outcome).detail)} ${safeError(error)}`.trim();
      showToast("critical", "เกิดข้อผิดพลาดในการตรวจ", runMessage);
      notice = "";
    } finally {
      runInFlight = false;
      cancelRequested = false;
      setTimeout(() => {
        if (runState === "success" || runState === "cancelled") {
          runState = "idle";
        }
      }, 1200);
      await refresh();
    }
  }

  async function cancelRun() {
    if (!runInFlight || runState === "cancelling") return;
    cancelRequested = true;
    runState = "cancelling";
    runMessage = operationDetailTh(operationStateText("cancelling").label, operationStateText("cancelling").detail);
    showToast("warning", "กำลังยกเลิกการตรวจ…", "ส่งคำขอยกเลิกไปยัง Worker แล้ว");
    try {
      await service.cancelRun(activeRunID === "pending" ? undefined : activeRunID);
    } catch (error) {
      cancelRequested = false;
      runState = "failure";
      runMessage = `ไม่สามารถส่งคำขอยกเลิกได้ ${safeError(error)}`;
      showToast("critical", "ยกเลิกไม่สำเร็จ", runMessage);
    }
  }

  async function testConnection(targetID: string) {
    if (connectionStateByTarget[targetID] === "running") return;
    connectionStateByTarget = { ...connectionStateByTarget, [targetID]: "running" };
    connectionMessageByTarget = { ...connectionMessageByTarget, [targetID]: operationDetailTh(operationStateText("running").label, operationStateText("running").detail) };
    try {
      const result = await service.testConnection(targetID);
      const outcome = classifyConnectionResult(result);
      connectionByTarget = { ...connectionByTarget, [targetID]: result };
      connectionStateByTarget = { ...connectionStateByTarget, [targetID]: outcome };
      connectionMessageByTarget = { ...connectionMessageByTarget, [targetID]: connectionMessage(outcome, result) };
      if (outcome === "success") {
        showToast("positive", "ทดสอบการเชื่อมต่อสำเร็จ", result.summary);
      } else if (outcome === "failure") {
        showToast("critical", "ทดสอบการเชื่อมต่อไม่สำเร็จ", result.summary);
      }
    } catch (error) {
      const outcome = classifyError(error);
      connectionStateByTarget = { ...connectionStateByTarget, [targetID]: outcome };
      connectionMessageByTarget = { ...connectionMessageByTarget, [targetID]: safeError(error) };
      showToast("critical", "ข้อผิดพลาดในการเชื่อมต่อ", safeError(error));
    }
  }

  async function observeTargetFingerprint(target: Target) {
    if (fingerprintStateByTarget[target.id] === "running") return;
    fingerprintStateByTarget = { ...fingerprintStateByTarget, [target.id]: "running" };
    fingerprintMessageByTarget = { ...fingerprintMessageByTarget, [target.id]: "กำลังอ่าน SSH host key โดยไม่ส่ง Credential หรือรันคำสั่ง" };
    try {
      const observed = await service.observeTargetSSHFingerprint(target.id);
      observedFingerprintByTarget = { ...observedFingerprintByTarget, [target.id]: observed };
      fingerprintStateByTarget = { ...fingerprintStateByTarget, [target.id]: "success" };
      if (target.transport?.sshFingerprint && target.transport.sshFingerprint !== observed) {
        fingerprintMessageByTarget = { ...fingerprintMessageByTarget, [target.id]: "host key ที่พบไม่ตรงกับค่าที่ผูกไว้ ระบบยังบล็อกการเก็บข้อมูล" };
      } else if (target.transport?.sshFingerprint) {
        fingerprintMessageByTarget = { ...fingerprintMessageByTarget, [target.id]: "ลายนิ้วมือที่พบตรงกับค่าที่ผูกไว้" };
      } else {
        fingerprintMessageByTarget = { ...fingerprintMessageByTarget, [target.id]: "ตรวจสอบลายนิ้วมือนี้ แล้วกดยืนยันเพื่อบันทึกการผูก" };
      }
    } catch (error) {
      fingerprintStateByTarget = { ...fingerprintStateByTarget, [target.id]: classifyError(error) };
      fingerprintMessageByTarget = { ...fingerprintMessageByTarget, [target.id]: safeError(error) };
    }
  }

  async function confirmTargetFingerprint(target: Target) {
    const observed = observedFingerprintByTarget[target.id];
    if (!observed || fingerprintStateByTarget[target.id] === "running") return;
    fingerprintStateByTarget = { ...fingerprintStateByTarget, [target.id]: "running" };
    try {
      const saved = await service.confirmTargetSSHFingerprint(target.id, observed);
      targets = [...targets.filter((item) => item.id !== saved.id), saved].sort((left, right) => left.name.localeCompare(right.name));
      const nextObserved = { ...observedFingerprintByTarget };
      delete nextObserved[target.id];
      observedFingerprintByTarget = nextObserved;
      fingerprintStateByTarget = { ...fingerprintStateByTarget, [target.id]: "success" };
      fingerprintMessageByTarget = { ...fingerprintMessageByTarget, [target.id]: "ผูกลายนิ้วมือ SSH สำหรับ Target นี้แล้ว" };
      notice = `ผูกลายนิ้วมือ SSH สำหรับ ${target.name} แล้ว`;
    } catch (error) {
      fingerprintStateByTarget = { ...fingerprintStateByTarget, [target.id]: classifyError(error) };
      fingerprintMessageByTarget = { ...fingerprintMessageByTarget, [target.id]: safeError(error) };
    }
  }

  async function saveTarget() {
    if (savingTarget || inlineProfileOpen) return;
    savingTarget = true;
    errorMessage = "";
    targetFieldErrors = {};
    if (!targetForm.endpoint.trim()) {
      targetFieldErrors = { endpoint: "ต้องระบุปลายทาง" };
      errorMessage = "ต้องระบุปลายทาง";
      savingTarget = false;
      return;
    }
    const editing = Boolean(targetForm.id);
    const transport = normalizeTargetTransport(targetForm.transport);
    const customCAError = validateCustomCAPEM(transport.customCAPEM);
    if (customCAError) {
      errorMessage = customCAError;
      savingTarget = false;
      return;
    }
    if (hasInsecureTransport(transport) && !String(targetForm.configuration?.transportWarning ?? "").trim()) {
      errorMessage = "ต้องระบุคำเตือนที่มองเห็นได้ เมื่อเปิด HTTP ที่ไม่ปลอดภัยหรือผ่อนปรน TLS";
      savingTarget = false;
      return;
    }
    try {
      const response = await service.saveTarget({ ...targetForm, configuration: { ...targetForm.configuration }, transport });
      if (response.validationErrors && response.validationErrors.length > 0) {
        targetFieldErrors = validationErrorsByField(response.validationErrors);
        errorMessage = "โปรดแก้ไขข้อมูลที่ทำเครื่องหมายไว้ก่อนบันทึกอีกครั้ง";
        return;
      }
      const saved = response.target;
      targets = [...targets.filter((target) => target.id !== saved.id), saved].sort((left, right) => left.name.localeCompare(right.name));
      targetEditorOpen = false;
      targetForm = emptyTargetForm();
      customCAFileName = "";
      customCAFileError = "";
      notice = editing ? "อัปเดต Target ในเครื่องแล้ว" : "บันทึก Target ในเครื่องแล้ว";
      requestedSystemsTargetID = saved.id;
      savedTargetID = saved.id;
      connectionStateByTarget = { ...connectionStateByTarget, [saved.id]: "idle" };
      connectionMessageByTarget = { ...connectionMessageByTarget, [saved.id]: "" };
      observedFingerprintByTarget = { ...observedFingerprintByTarget, [saved.id]: "" };
      fingerprintStateByTarget = { ...fingerprintStateByTarget, [saved.id]: "idle" };
      fingerprintMessageByTarget = { ...fingerprintMessageByTarget, [saved.id]: "" };
      selectedSystemsSuite = saved.checkerKey;
      activePage = "Configuration";
      await refresh();
    } catch (error) {
      dataState = "partial";
      errorMessage = safeError(error);
    } finally {
      savingTarget = false;
    }
  }

  async function saveProfile() {
    if (savingProfile) return;
    savingProfile = true;
    errorMessage = "";
    inlineProfileError = "";
    const inline = inlineProfileOpen;
    const editing = Boolean(profileForm.id);
    const input = { ...profileForm };
    let keepSecretsForCorrection = false;
    try {
      const response = await service.saveCredentialProfile(input);
      if (response.validationErrors && response.validationErrors.length > 0) {
        keepSecretsForCorrection = true;
        profileFieldErrors = validationErrorsByField(response.validationErrors);
        const message = "โปรดแก้ไขข้อมูลที่ทำเครื่องหมายไว้ก่อนบันทึกอีกครั้ง";
        if (inline) inlineProfileError = message;
        else errorMessage = message;
        return;
      }
      const saved = response.profile;
      profiles = [...profiles.filter((profile) => profile.id !== saved.id), saved].sort((left, right) => left.name.localeCompare(right.name));
      notice = editing
        ? "อัปเดตโปรไฟล์ Credential แล้ว ช่อง Secret ที่เว้นว่างจะคงข้อมูลเดิมไว้"
        : "บันทึกโปรไฟล์ Credential แล้ว และล้างช่อง Secret ออกจากฟอร์มแล้ว";
      profileForm = emptyProfileForm();
      profileFieldErrors = {};
      if (inline) {
        targetForm = { ...targetForm, credentialProfileID: saved.id };
        inlineProfileOpen = false;
      } else {
        configurationSection = "profiles";
      }
      await refresh();
    } catch (error) {
      dataState = "partial";
      if (inline) inlineProfileError = safeError(error);
      else errorMessage = safeError(error);
    } finally {
      // Keep secrets only when the host returned field-level validation so the
      // operator can correct another field without re-entering credentials.
      if (!keepSecretsForCorrection) {
        profileForm = { ...profileForm, password: "", token: "", privateKey: "" };
      }
      savingProfile = false;
    }
  }

  async function toggleTarget(target: Target) {
    try {
      await service.saveTarget({ ...target, enabled: !target.enabled });
      await refresh();
    } catch (error) {
      dataState = "partial";
      errorMessage = safeError(error);
    }
  }

  function requestDeleteTarget(targetID: string) {
    const target = targets.find((item) => item.id === targetID);
    if (target) pendingDelete = { kind: "target", id: target.id, name: target.name };
  }

  function requestDeleteCredentialProfile(profileID: string, profileName: string) {
    pendingDelete = { kind: "profile", id: profileID, name: profileName };
  }

  async function confirmDelete() {
    if (!pendingDelete) return;
    const request = pendingDelete;
    pendingDelete = null;
    if (request.kind === "target") {
      deletingTarget = request.id;
      try {
        await service.deleteTarget(request.id);
        notice = `ลบ Target “${request.name}” แล้ว`;
        await refresh();
      } catch (error) {
        dataState = "partial";
        errorMessage = safeError(error, "ไม่สามารถลบ Target ได้");
      } finally {
        deletingTarget = "";
      }
      return;
    }
    deletingProfile = request.id;
    errorMessage = "";
    notice = "";
    try {
      await service.deleteCredentialProfile(request.id);
      profiles = profiles.filter((profile) => profile.id !== request.id);
      notice = `ลบโปรไฟล์ Credential “${request.name}” แล้ว`;
      await refresh();
    } catch (error) {
      dataState = "partial";
      errorMessage = safeError(error, "ไม่สามารถลบโปรไฟล์ Credential ได้");
    } finally {
      deletingProfile = "";
    }
  }

  function deleteCredentialProfile(profileID: string, profileName: string) {
    if (!deletingProfile) requestDeleteCredentialProfile(profileID, profileName);
  }

  function editCredentialProfile(profile: CredentialProfile) {
    profileForm = {
      id: profile.id,
      name: profile.name,
      kind: profile.kind,
      accountHint: profile.accountHint ?? "",
      username: "",
      password: "",
      token: "",
      privateKey: "",
    };
    activePage = "Configuration";
    configurationSection = "profiles";
    notice = "กำลังแก้ไขโปรไฟล์ Credential ที่เลือก เว้นช่อง Secret ว่างไว้เพื่อคงข้อมูลเดิม";
    errorMessage = "";
    service.openConfiguration();
  }

  function cancelProfileEdit() {
    profileForm = emptyProfileForm();
    notice = "ยกเลิกการแก้ไขโปรไฟล์ Credential แล้ว";
    errorMessage = "";
  }

  function safeError(error: unknown, fallback = "ไม่สามารถดำเนินการให้เสร็จได้"): string {
    return localizeBackendMessage(error, fallback);
  }

  function runCompletionMessage(snapshot: Awaited<ReturnType<DesktopConsoleService["startRun"]>>, outcome: OperationState): string {
    if (outcome === "success") return `การตรวจตอนเช้าเสร็จสิ้น สถานะสุขภาพ: ${statusLabelTh(snapshot.run.overallStatus)}`;
    return operationDetailTh(operationStateText(outcome).label, operationStateText(outcome).detail);
  }

  function connectionMessage(outcome: OperationState, result: ConnectionResult): string {
    const summary = safeError(result.summary, "ตรวจสอบการเชื่อมต่อแล้ว");
    if (outcome === "success") return `ทดสอบการเชื่อมต่อเสร็จสิ้น ${summary}`;
    return `${operationDetailTh(operationStateText(outcome).label, operationStateText(outcome).detail)} ${summary}`.trim();
  }

  function openHistoryDetails(row: HistoryRow, trigger: EventTarget | null) {
    historyDateFilter = historyDateKey(row.completedAt || row.startedAt);
    selectedHistory = row;
    historyDrawerTrigger = trigger instanceof HTMLElement ? trigger : null;
    historyDrawerOpen = true;
    void loadHistoryDetails(row);
  }

  function retryHistoryDetails(row: HistoryRow) {
    void loadHistoryDetails(row);
  }

  function inspectLatestDashboardRun() {
    const latest = dashboardHistory[0];
    activePage = "History";
    if (latest) openHistoryDetails(latest, null);
  }

  function closeHistoryDetails() {
    const trigger = historyDrawerTrigger;
    historyDrawerOpen = false;
    selectedHistory = null;
    historyDrawerTrigger = null;
    setTimeout(() => trigger?.focus(), 0);
  }

  function handleWindowKeydown(event: KeyboardEvent) {
    if (event.key === "Escape" && historyDrawerOpen) {
      event.preventDefault();
      closeHistoryDetails();
    }
  }

  function checkerName(key: string): string {
    return checkerOptions.find(([value]) => value === key)?.[1] ?? key;
  }

  function checkerDescription(key: string): string {
    const descriptions: Record<string, string> = {
      "server.memory": "อ่านการใช้และหน่วยความจำคงเหลือของเครื่อง เพื่อแจ้งเตือนเมื่อความจุใกล้หมด",
      "active-directory": "ตรวจการค้นพบ Domain Controller ความสามารถพื้นฐาน และอายุ Replication",
      "oracle.database": "ตรวจ Listener, สถานะฐานข้อมูล, Tablespace, FRA, บัญชี และระบบไฟล์แบบอ่านอย่างเดียว",
      "hardware.management": "อ่านสุขภาพส่วนประกอบของอุปกรณ์ผ่านตัวควบคุมที่รองรับ โดยไม่ส่งคำสั่งแก้ไข",
      "service-checks": "ตรวจ Host / Filesystem, SFTP File Arrival หรือ HTTP API Health ตามประเภทที่เลือก",
    };
    return descriptions[key] ?? "เลือกชุดตรวจสุขภาพเพื่อแสดงการตั้งค่าที่เกี่ยวข้อง";
  }

  function normalizedDetailKey(value: string | undefined): string {
    return (value ?? "").trim().toLowerCase().replace(/[^a-z0-9]/g, "");
  }

  function workspaceMeasurement(result: PersistedResult, ...keys: string[]): string {
    const wanted = keys.map(normalizedDetailKey);
    const match = result.measurements.find((measurement) => wanted.includes(normalizedDetailKey(measurement.name)));
    if (!match) return "—";
    const formatted = formatDetailValue(match.value);
    if (formatted === "—") return "—";
    return match.unit && !formatted.endsWith(match.unit) ? `${formatted} ${match.unit}` : formatted;
  }

  function workspaceMemoryMeasurement(result: PersistedResult, ...keys: string[]): string {
    if (!hasMemoryEvidence(result.measurements)) return "—";
    const wanted = keys.map(normalizedDetailKey);
    const match = result.measurements.find((measurement) => wanted.includes(normalizedDetailKey(measurement.name)));
    return match ? formatMemoryCapacity(match.value, match.name, match.unit) : "—";
  }

  function workspaceMemoryPercent(result: PersistedResult, ...keys: string[]): string {
    if (!hasMemoryEvidence(result.measurements)) return "—";
    const wanted = keys.map(normalizedDetailKey);
    const match = result.measurements.find((measurement) => wanted.includes(normalizedDetailKey(measurement.name)));
    return match ? formatMemoryPercent(match.value, match.unit) : "—";
  }

  function displayMeasurements(result: PersistedResult): PersistedResult["measurements"] {
    if (result.checkerKey !== "server.memory") return result.measurements;
    if (!hasMemoryEvidence(result.measurements)) return [];
    return result.measurements.map((measurement) => {
      const normalizedName = normalizedDetailKey(measurement.name);
      const normalizedUnit = (measurement.unit ?? "").trim().toLowerCase();
      const isPercent = normalizedName.endsWith("percent") || normalizedUnit === "%" || normalizedUnit === "percent";
      if (isPercent) return { name: measurement.name, value: formatMemoryPercent(measurement.value, measurement.unit) };
      const isCapacity = normalizedName.endsWith("bytes") || normalizedName.endsWith("gb") || normalizedUnit === "byte" || normalizedUnit === "bytes" || normalizedUnit === "b" || normalizedUnit === "gb" || normalizedUnit === "gib";
      if (!isCapacity) return measurement;
      return { name: measurement.name?.replace(/_bytes$/i, "_gb"), value: formatMemoryCapacity(measurement.value, measurement.name, measurement.unit) };
    });
  }

  function workspaceFinding(result: PersistedResult): string {
    const finding = result.findings.find((item) => item.detail || item.title || item.code);
    return displayText(finding?.detail ?? finding?.title ?? finding?.code ?? "—");
  }

  function workspaceFindingContext(result: PersistedResult) {
    return result.findings.find((item) => item.context)?.context;
  }

  function workspaceFields(result: PersistedResult, target?: Target): Record<string, string> {
    const common = { Summary: result.summary, "Collection method": result.collectionMethod ?? "—" };
    switch (result.checkerKey) {
      case "server.memory":
        return {
          Total: workspaceMemoryMeasurement(result, "total_gb", "total_bytes", "total"),
          Used: workspaceMemoryMeasurement(result, "used_gb", "used_bytes", "used"),
          Available: workspaceMemoryMeasurement(result, "available_gb", "available_bytes", "available"),
          Free: workspaceMemoryMeasurement(result, "free_gb", "free_bytes", "free"),
          "Used %": workspaceMemoryPercent(result, "used_percent", "used%"),
          "Available %": workspaceMemoryPercent(result, "available_percent", "available%"),
          "Free %": workspaceMemoryPercent(result, "free_percent", "free%"),
          ...common,
        };
      case "service-checks":
        return {
          Component: workspaceMeasurement(result, "component", "component_type"),
          Address: targetForResult(result.targetID)?.endpoint ?? "—",
          Detail: result.summary,
          ...common,
        };
      case "oracle.database":
        const oracle = oracleWorkspaceSummary(result);
        const compactSummary = (value: string, warnings: string): string => value === "—"
          ? "—"
          : warnings === "—" ? value : `${value} (${warnings} warn)`;
        return {
          Listener: oracle.listener,
          Database: oracle.databaseState,
          "Open mode": oracle.openMode,
          "TS Max": oracle.tablespaceMax,
          "TS Warn": oracle.tablespaceWarnings,
          FRA: oracle.fra,
          "PWD Warn": oracle.passwordWarnings,
          "Disk Max": oracle.diskMax,
          "Disk Warn": oracle.diskWarnings,
          Time: formatDuration(result.durationMillis),
          Finding: workspaceFinding(result),
          Tablespaces: compactSummary(oracle.tablespaceMax, oracle.tablespaceWarnings),
          Accounts: oracle.passwordWarnings === "—" ? "—" : `${oracle.passwordWarnings} warn`,
          Disk: compactSummary(oracle.diskMax, oracle.diskWarnings),
          ...common,
        };
      case "hardware.management":
        const asset = target?.configuration;
        const measuredAssetID = workspaceMeasurement(result, "asset_id", "inventory.asset_id", "asset_tag", "inventory.asset_tag", "asset_identifier", "inventory.asset_identifier");
        const measuredVendor = workspaceMeasurement(result, "vendor");
        const measuredModel = workspaceMeasurement(result, "model");
        return {
          "Asset ID": asset?.assetId || measuredAssetID,
          Overall: workspaceMeasurement(result, "overall", "overall_status", "health") !== "—" ? workspaceMeasurement(result, "overall", "overall_status", "health") : (result.status === "OK" ? "OK" : result.status),
          Address: formatHardwareAddress(targetForResult(result.targetID)?.endpoint),
          Vendor: asset?.assetVendor || measuredVendor,
          Model: asset?.assetModel || measuredModel,
          "Reported Vendor": measuredVendor,
          "Reported Model": measuredModel,
          Platform: workspaceMeasurement(result, "platform"),
          Method: result.collectionMethod ?? "—",
          Reachability: workspaceMeasurement(result, "reachability", "reachable", "connection"),
          Components: workspaceMeasurement(result, "components", "component_count"),
          Firmware: workspaceMeasurement(result, "firmware", "firmware_count"),
          Evidence: workspaceMeasurement(result, "evidence", "evidence_count"),
          ...common,
        };
      case "active-directory":
        return {
          Controller: workspaceMeasurement(result, "controller", "hostname"),
          Address: workspaceMeasurement(result, "ip_address", "address"),
          Enabled: workspaceMeasurement(result, "enabled"),
          GC: workspaceMeasurement(result, "global_catalog", "gc"),
          "Operating system": workspaceMeasurement(result, "operating_system", "os"),
          "OS version": workspaceMeasurement(result, "operating_system_version", "os_version"),
          LDAP: workspaceMeasurement(result, "ldap"),
          SMB: workspaceMeasurement(result, "smb"),
          SYSVOL: workspaceMeasurement(result, "sysvol"),
          NETLOGON: workspaceMeasurement(result, "netlogon"),
          "Replication failures": workspaceMeasurement(result, "replication_failures", "replication_failures_count", "replication"),
          "Replication age": workspaceMeasurement(result, "replication_age", "replication_age_minutes", "last_replication"),
          "Replication partners": workspaceMeasurement(result, "replication_partners", "partners"),
          ...common,
        };
      default:
        return common;
    }
  }

  function toWorkspaceRow(result: PersistedResult, target?: Target): SystemWorkspaceRow {
    const hardware = result.checkerKey === "hardware.management" ? hardwareOverview(result) : undefined;
    const detailSource = {
	  ...hardwareCoverageDetails(result),
      measurements: displayMeasurements(result),
      evidence: result.evidence,
      findings: result.findings,
      collectionMethod: result.collectionMethod,
      transportWarning: result.transportWarning,
    };
    let details: SystemsDetailRow[] | undefined;
    const fields = workspaceFields(result, target);
    const measuredAddress = fields.Address;
    const hostname = result.checkerKey === "server.memory"
      ? result.evidence?.find((item) => normalizedDetailKey(item.label) === "hostname")?.value?.trim()
      : undefined;
    return {
      hardware,
      id: `${result.targetID}:${result.checkerKey}:${result.completedAt ?? "latest"}`,
      targetID: result.targetID,
      targetName: displaySystemTargetName({
        checkerKey: result.checkerKey,
        targetName: result.checkerKey === "server.memory" ? hostname || target?.name || result.targetName : result.targetName,
      }),
      checkerKey: result.checkerKey,
      suite: checkerName(result.checkerKey),
      status: normalizeStatus(result.status),
      statusLabel: systemsStatusLabel(result.status),
      address: result.checkerKey === "hardware.management"
        ? formatHardwareAddress(target?.endpoint)
        : result.checkerKey === "active-directory" && measuredAddress && measuredAddress !== "—"
          ? measuredAddress
          : target?.endpoint ?? "—",
      detail: hardware?.headline ?? result.summary,
      duration: formatDuration(result.durationMillis),
      completedAt: formatDisplayTimestamp(result.completedAt),
      finding: hardware ? (hardware.problems[0] ?? hardware.headline) : workspaceFinding(result),
      findingCode: result.findings.find((item) => item.detail || item.title || item.code)?.code,
      findingContext: workspaceFindingContext(result),
      partial: result.partial,
      transportWarning: result.transportWarning || transportRiskMessage(target?.transport),
      fields,
      get details() {
        return details ??= flattenDisplayDetails(result.checkerKey === "active-directory"
          ? omitActiveDirectorySiteFields(detailSource)
          : detailSource);
      },
    };
  }

  function cachedWorkspaceRows(result: PersistedResult, target?: Target): SystemWorkspaceRow[] {
    const cached = workspaceRowsCache.get(result);
    if (cached && cached.target === target) return cached.rows;
    const rows = toWorkspaceRows(result, target);
    workspaceRowsCache.set(result, { target, rows });
    return rows;
  }

  function toWorkspaceRows(result: PersistedResult, target?: Target): SystemWorkspaceRow[] {
    if (result.checkerKey !== "active-directory") return [toWorkspaceRow(result, target)];
    const controllerFindings = result.findings.filter((finding) => finding.title === "Active Directory controller");
    const rows = controllerFindings.flatMap((finding, index) => {
      const evidence = recordValue(finding.context?.actual);
      if (!evidence) return [];
      const contextText = (key: string): string => {
        const value = evidence[key];
        return value === undefined || value === null || value === "" ? "—" : formatDetailValue(value);
      };
      const contextStatus = (key: string): string => {
        const value = contextText(key);
        return value === "—" ? value : systemsStatusLabel(value);
      };
      const controller = contextText("controller");
      const address = contextText("address");
      const globalCatalog = evidence.globalCatalog === true ? "Yes" : evidence.globalCatalog === false ? "No" : "—";
      const enabled = evidence.enabled === true ? "Yes" : evidence.enabled === false ? "No" : "—";
      const age = typeof evidence.replicationAgeMinutes === "number" && Number.isFinite(evidence.replicationAgeMinutes) ? `${evidence.replicationAgeMinutes.toFixed(0)} min` : "—";
      const rawServices = recordValue(evidence.services) ?? {};
      const serviceChecks = Object.values(rawServices).map(recordValue).filter((service): service is Record<string, unknown> => service !== undefined);
      const serviceKnown = serviceChecks.filter((service) => service.known === true);
      const serviceRunning = serviceKnown.filter((service) => service.running === true).length;
      const serviceStopped = serviceKnown.length - serviceRunning;
      const serviceUnknown = serviceChecks.length - serviceKnown.length;
      const services = serviceChecks.length === 0
        ? "ไม่ได้ตรวจ"
        : [serviceRunning > 0 ? `${serviceRunning} ปกติ` : "", serviceStopped > 0 ? `${serviceStopped} ผิดปกติ` : "", serviceUnknown > 0 ? `${serviceUnknown} ไม่ทราบ` : ""].filter(Boolean).join(" · ");
      const replicationFailures = contextText("replicationFailures");
      const replication = replicationFailures === "—"
        ? (age === "—" ? "ไม่ได้ตรวจ" : `อายุ ${age}`)
        : `${replicationFailures} ล้มเหลว${age === "—" ? "" : ` · ${age}`}`;
      const visibleEvidence = omitActiveDirectorySiteFields(evidence) as Record<string, unknown>;
      const dns = recordValue(evidence.dnsCheck);
      const timeSync = recordValue(evidence.timeSync);
      const dnsLabel = dns ? systemsStatusLabel(dns.status) : "ไม่ได้ตรวจ";
      const offset = timeSync?.offsetSeconds;
      const timeLabel = timeSync ? `${systemsStatusLabel(timeSync.status)}${typeof offset === "number" ? ` · ${offset.toFixed(2)} วินาที` : ""}` : "ไม่ได้ตรวจ";
      delete visibleEvidence.dnsCheck;
      delete visibleEvidence.timeSync;
      if (dns) visibleEvidence["DNS"] = {
        "สถานะ": dnsLabel,
        "DNS ที่ใช้": "DNS ของเครื่องที่รันแอป",
        "ชื่อเครื่อง": systemsStatusLabel(dns.host),
        "LDAP SRV": systemsStatusLabel(dns.ldap),
        "Kerberos SRV": systemsStatusLabel(dns.kerberos),
      };
      if (timeSync) visibleEvidence["เวลา"] = {
        "สถานะ": systemsStatusLabel(timeSync.status),
        "เทียบกับ": "นาฬิกาของเครื่องที่รันแอป",
        "ความคลาดเคลื่อน (วินาที)": typeof offset === "number" ? offset.toFixed(2) : "ไม่ทราบ",
        "แหล่งเวลา": timeSync.source || "ไม่ทราบ",
        "ซิงก์ล่าสุด": timeSync.lastSync || "ไม่ทราบ",
        "Windows Time": timeSync.service || "ไม่ทราบ",
      };
      const fields = {
        Controller: controller,
        Address: address,
        DNS: contextText("domainDNSName"),
        Enabled: enabled,
        GC: globalCatalog,
        "Operating system": contextText("operatingSystem"),
        "OS version": contextText("operatingSystemVersion"),
        LDAP: contextStatus("ldap"),
        SMB: contextStatus("smb"),
        Services: services,
        SYSVOL: contextStatus("sysvol"),
        NETLOGON: contextStatus("netlogon"),
        "Replication failures": contextText("replicationFailures"),
        "Replication age": age,
        "Replication partners": contextText("replicationPartners"),
        Replication: replication,
        "DNS check": dnsLabel,
        "Time sync": timeLabel,
        Summary: finding.detail ?? result.summary,
        "Collection method": result.collectionMethod ?? "—",
      };
      let details: SystemsDetailRow[] | undefined;
      return [{
        id: `${result.targetID}:active-directory:${finding.code || controller}:${index}`,
        targetID: result.targetID,
        targetName: controller === "—" ? finding.code ?? result.targetName : controller,
        checkerKey: result.checkerKey,
        suite: checkerName(result.checkerKey),
        status: normalizeStatus(finding.severity),
        statusLabel: systemsStatusLabel(finding.severity),
        address: address === "—" ? target?.endpoint ?? "—" : address,
        detail: finding.detail ?? result.summary,
        duration: formatDuration(result.durationMillis),
        completedAt: formatDisplayTimestamp(result.completedAt),
        finding: finding.detail ?? finding.title ?? "—",
        findingCode: finding.code,
        findingContext: finding.context,
        partial: result.partial || evidence.partial === true,
        transportWarning: result.transportWarning || transportRiskMessage(target?.transport),
        fields,
        get details() {
          return details ??= flattenDisplayDetails({ controller: visibleEvidence, finding: finding.detail }, "details");
        },
      } satisfies SystemWorkspaceRow];
    });
    return rows.length > 0 ? rows : [toWorkspaceRow(result, target)];
  }

  function targetUsesSSH(target: Pick<Target, "checkerKey" | "configuration" | "endpoint" | "transport">): boolean {
    if (target.transport?.sshFingerprint) return true;
    const configuration = target.configuration ?? {};
    switch (target.checkerKey) {
      case "server.memory":
        return (configuration.os ?? configuration.platform ?? "").trim().toLowerCase() === "linux";
      case "oracle.database":
        return Boolean((configuration.sshHost ?? configuration.sshAddress ?? configuration.filesystemPaths ?? configuration.filesystems ?? configuration.paths ?? "").trim());
      case "service-checks": {
        const component = (configuration.component ?? "").trim().toLowerCase();
        return ["host", "host-resource", "host-capacity", "zfs", "inbound", "inbound-file", "sftp", "file"].includes(component);
      }
      case "hardware.management":
        return ["hpe-primera", "hpe-3par"].includes((configuration.platform ?? "").trim().toLowerCase()) || (["fabric-os", "fabric"].includes((configuration.platform ?? "").trim().toLowerCase()) && (configuration.protocol ?? "").trim().toLowerCase() === "ssh");
      default:
        return false;
    }
  }

  function targetConnectionState(targetID: string): OperationState {
    return connectionStateByTarget[targetID] ?? "idle";
  }

  function canRunTarget(target: Target): boolean {
    return !running && target.enabled && !activeTargetIDs.includes(target.id);
  }

  function emptyTargetForm(): TargetInput {
    return { name: "", checkerKey: "server.memory", endpoint: "", enabled: true, configuration: {}, credentialProfileID: "", transport: { verifyTLS: true } };
  }

  function emptyProfileForm(): CredentialProfileInput {
    return { name: "", kind: "Windows Credential Manager", accountHint: "", username: "", password: "", token: "", privateKey: "" };
  }

  function withoutPersistedDetails(result: HistoryRow["results"][number]): PersistedResult {
    return { ...result, findings: [], measurements: [], evidence: [] };
  }

  function recordValue(value: unknown): Record<string, unknown> | undefined {
    return value !== null && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : undefined;
  }

  type ResultSelection = ResultRef & { summary: HistoryRow["results"][number] };

  function resultSelection(row: HistoryRow): ResultSelection[] {
    return row.results.map((summary) => ({ runID: row.runID, targetID: summary.targetID, summary }));
  }

  function detailKey(ref: ResultRef): string {
    return JSON.stringify([ref.runID, ref.targetID]);
  }

  async function readResultDetails(selection: ResultSelection[]): Promise<PersistedResult[]> {
    const missing = new Map<string, ResultRef>();
    for (const { runID, targetID } of selection) {
      const ref = { runID, targetID };
      const key = detailKey(ref);
      if (!detailsInFlight.has(key)) missing.set(key, ref);
    }

    // Keep both the IPC request size and the number of concurrent batches bounded.
    const entries = [...missing];
    let previous: Promise<unknown> = Promise.resolve();
    for (let offset = 0; offset < entries.length; offset += 128) {
      const batch = entries.slice(offset, offset + 128);
      const response = previous.then(() => service.listResultDetails(batch.map(([, ref]) => ref)))
        .then((results) => new Map(results.map((result) => [detailKey(result), result])));
      previous = response;
      for (const [key] of batch) {
        const request = response.then((results) => results.get(key)).finally(() => {
          if (detailsInFlight.get(key) === request) detailsInFlight.delete(key);
        });
        detailsInFlight.set(key, request);
      }
    }

    return Promise.all(selection.map(async (ref) => {
      const detail = await detailsInFlight.get(detailKey(ref));
      if (!detail) throw new Error("Run result details were not found");
      return {
        ...ref.summary,
        checkerVersion: detail.checkerVersion,
        collectionMethod: detail.collectionMethod,
        findings: detail.findings ?? [],
        measurements: detail.measurements ?? [],
        evidence: detail.evidence ?? [],
      };
    }));
  }

  async function loadHistoryDetails(row: HistoryRow) {
    if (historyDetailsByRun[row.runID] || historyDetailsLoading === row.runID) return;
    const generation = refreshGeneration;
    historyDetailsLoading = row.runID;
    historyDetailsErrorByRun = {};
    const isCurrent = () => generation === refreshGeneration && activePage === "History" &&
      historyDrawerOpen && selectedHistory?.runID === row.runID;
    try {
      const selection = resultSelection(row).sort((left, right) =>
        left.summary.checkerKey.localeCompare(right.summary.checkerKey) || left.targetID.localeCompare(right.targetID));
      const results = await readResultDetails(selection);
      if (isCurrent()) historyDetailsByRun = { [row.runID]: results };
    } catch (error) {
      if (isCurrent()) historyDetailsErrorByRun = { [row.runID]: safeError(error) };
    } finally {
      if (generation === refreshGeneration && historyDetailsLoading === row.runID) historyDetailsLoading = "";
    }
  }

  async function loadInventory() {
    if (inventoryLoading || inventoryLoaded) return;
    if (uiMode !== "mock" && sessionRunIDs.length === 0) return;
    const generation = refreshGeneration;
    const isCurrent = () => generation === refreshGeneration && (activePage === "Systems" || activePage === "Inventory");
    inventoryLoading = true;
    inventoryError = "";
    let selection: ResultSelection[] = [];
    let discarded = false;
    try {
      await loadSection("history");
      if (!isCurrent()) { discarded = true; return; }
      const allowed = new Set(sessionRunIDs);
      const latest = new Map<string, ResultSelection>();
      for (const row of history) {
        if (uiMode !== "mock" && !allowed.has(row.runID)) continue;
        for (const summary of row.results) {
          if (summary.targetID && !latest.has(summary.targetID)) {
            latest.set(summary.targetID, { runID: row.runID, targetID: summary.targetID, summary });
          }
        }
      }
      selection = [...latest.values()].sort((left, right) => {
        const leftSelected = left.summary.checkerKey === selectedSystemsSuite;
        const rightSelected = right.summary.checkerKey === selectedSystemsSuite;
        return Number(rightSelected) - Number(leftSelected) || left.summary.targetName.localeCompare(right.summary.targetName);
      });
      const loaded: PersistedResult[] = [];
      for (let offset = 0; offset < selection.length; offset += 8) {
        const batch = selection.slice(offset, offset + 8);
        const results = await readResultDetails(batch);
        if (!isCurrent()) { discarded = true; return; }
        loaded.push(...results);
        inventoryResults = [...loaded];
      }
      if (isCurrent()) inventoryLoaded = true;
    } catch (error) {
      if (isCurrent()) {
        if (inventoryResults.length === 0) inventoryResults = selection.map(({ summary }) => withoutPersistedDetails(summary));
        inventoryError = safeError(error, "ไม่สามารถโหลดรายการตรวจสอบได้");
      }
    } finally {
      if (generation === refreshGeneration) {
        inventoryLoading = false;
        if (discarded && (activePage === "Systems" || activePage === "Inventory")) void loadInventory();
      }
    }
  }

  async function loadHardwarePorts(targetID: string) {
    const generation = refreshGeneration;
    try {
      await loadSection("history");
      if (generation !== refreshGeneration || activePage !== "Configuration" || targetForm.id !== targetID) return;
      const row = [...history].sort((a, b) => (b.completedAt ?? b.startedAt ?? "").localeCompare(a.completedAt ?? a.startedAt ?? ""))
        .find((item) => item.results.some((result) => result.targetID === targetID && result.checkerKey === "hardware.management"));
      const selection = row && resultSelection(row).find((result) => result.targetID === targetID);
      if (!selection) return;
      const [result] = await readResultDetails([selection]);
      if (generation === refreshGeneration && activePage === "Configuration" && targetForm.id === targetID) {
        hardwarePortsByTarget = { ...hardwarePortsByTarget, [targetID]: hardwarePorts(result) };
      }
    } catch {
      // The saved port settings remain usable when discovery details are unavailable.
    }
  }

  function formatDetailValue(value: unknown): string {
    if (value === undefined || value === null || value === "") return "—";
    if (typeof value === "string") return value;
    try {
      return JSON.stringify(value);
    } catch {
      return String(value);
    }
  }

  function formatDisplayTimestamp(value?: string): string {
    if (!value) return "—";
    const timestamp = Date.parse(value);
    if (!Number.isFinite(timestamp)) return value;
    return new Intl.DateTimeFormat("th-TH-u-ca-gregory", { dateStyle: "medium", timeStyle: "short" }).format(timestamp);
  }

  type ConfigField = { key: string; label: string; placeholder: string; type?: string; options?: Array<{ value: string; label: string }>; help?: string; checkbox?: boolean };

  const serviceComponentOptions = [
    { value: "host", label: "Host / Filesystem (SSH)" },
    { value: "inbound", label: "SFTP File Arrival" },
    { value: "http-health", label: "HTTP API Health" },
  ];

  const serviceProtocolOptions = [
    { value: "ssh", label: "SSH / SFTP" },
    { value: "https", label: "HTTPS API" },
  ];

  function serviceChecksConfigFields(): ConfigField[] {
    const component = (targetForm.configuration?.component ?? "").trim().toLowerCase();
    const shared: ConfigField[] = [
      { key: "component", label: "ส่วนประกอบ", placeholder: "เลือกส่วนประกอบของ Service Checks", options: serviceComponentOptions },
    ];

    if (component === "host" || component === "host-resource") {
      return [
        ...shared,
        { key: "address", label: "ที่อยู่ SSH ของเครื่อง", placeholder: "server.example.com:22", help: "ใช้ host:port เมื่อ SSH ไม่ได้ใช้พอร์ต 22" },
        { key: "filesystemPaths", label: "เส้นทางระบบไฟล์", placeholder: "/, /u01, /var", help: "คั่นเส้นทางแบบ absolute ด้วยจุลภาค" },
        { key: "cpuWarningPercent", label: "CPU ระดับเฝ้าระวัง (%)", placeholder: "80", type: "number" },
        { key: "cpuCriticalPercent", label: "CPU ระดับวิกฤต (%)", placeholder: "90", type: "number" },
        { key: "memoryAvailableWarningPercent", label: "หน่วยความจำว่างระดับเฝ้าระวัง (%)", placeholder: "35", type: "number" },
        { key: "memoryAvailableCriticalPercent", label: "หน่วยความจำว่างระดับวิกฤต (%)", placeholder: "20", type: "number" },
        { key: "filesystemWarningPercent", label: "ระบบไฟล์ระดับเฝ้าระวัง (%)", placeholder: "80", type: "number" },
        { key: "filesystemCriticalPercent", label: "ระบบไฟล์ระดับวิกฤต (%)", placeholder: "95", type: "number" },
        { key: "protocol", label: "โปรโตคอล", placeholder: "ssh", options: serviceProtocolOptions },
        { key: "timeoutSeconds", label: "หมดเวลา (วินาที)", placeholder: "20", type: "number" },
      ];
    }

    if (component === "inbound" || component === "inbound-file") {
      return [
        ...shared,
        { key: "host", label: "เครื่อง SFTP ขาเข้า", placeholder: "sftp.example.com:22" },
        { key: "folder", label: "โฟลเดอร์ขาเข้า", placeholder: "/drop/inbound", help: "ใช้เส้นทางโฟลเดอร์ระยะไกลแบบ absolute" },
        { key: "filenamePattern", label: "รูปแบบชื่อไฟล์", placeholder: "*.csv", help: "ใช้ glob เช่น *.csv หรือเว้นว่างเพื่อเลือกทุกชื่อไฟล์" },
        { key: "maxAgeMinutes", label: "อายุไฟล์สูงสุด (นาที)", placeholder: "1440", type: "number" },
        { key: "protocol", label: "โปรโตคอล", placeholder: "ssh", options: serviceProtocolOptions },
        { key: "timeoutSeconds", label: "หมดเวลา (วินาที)", placeholder: "20", type: "number" },
      ];
    }

    if (component === "http-health") {
      return [
        ...shared,
        { key: "expectedStatus", label: "รหัส HTTP ที่คาดไว้", placeholder: "2xx (ค่าเริ่มต้น)", type: "number" },
        { key: "timeoutSeconds", label: "หมดเวลา (วินาที)", placeholder: "20", type: "number" },
      ];
    }
    return shared;
  }

  function checkerConfigFields(checkerKey: string): ConfigField[] {
    switch (checkerKey) {
      case "server.memory":
        return [
          { key: "os", label: "ระบบปฏิบัติการ", placeholder: "windows หรือ linux", help: "เลือกให้ตรงกับวิธีเชื่อมต่อที่เตรียมไว้" },
          { key: "port", label: "พอร์ต", placeholder: "22 หรือพอร์ต WinRM/DCOM ที่ตั้งไว้", type: "number", help: "ใช้พอร์ตที่เครื่องปลายทางเปิดให้การตรวจแบบอ่านอย่างเดียว" },
          { key: "windowsProtocol", label: "โปรโตคอล Windows", placeholder: "auto, dcom หรือ wsman" },
          { key: "timeoutSeconds", label: "หมดเวลา (วินาที)", placeholder: "30", type: "number" },
        ];
      case "active-directory":
        return [
          { key: "authenticationMode", label: "วิธียืนยันตัวตน AD", placeholder: "ใช้บัญชี Windows ปัจจุบัน", options: [
            { value: "current", label: "บัญชี Windows ปัจจุบัน (เครื่อง join domain)" },
            { value: "credential", label: "Credential Profile ของโดเมน (ไม่ต้อง join domain)" },
          ], help: "เลือก Credential Profile ของโดเมนเมื่อตรวจจากเครื่องที่ไม่ได้ join domain โดยต้องมี RSAT และเข้าถึง DNS/Domain Controller ได้" },
          { key: "domain", label: "โดเมน", placeholder: "example.com", help: "โหมด Credential Profile ต้องระบุชื่อ DNS ของโดเมน" },
          { key: "controller", label: "Domain Controller", placeholder: "dc01.example.com", help: "โหมด Credential Profile ต้องระบุ DC ที่เข้าถึงได้ ควรใช้ชื่อ FQDN ที่ DNS ของบริษัทค้นหาได้" },
          { key: "warningReplicationAgeMinutes", label: "อายุ Replication ระดับเฝ้าระวัง (นาที)", placeholder: "60", type: "number", help: "แจ้งเตือนเมื่อ Partner ไม่สำเร็จหรือไม่อัปเดตเกินค่านี้" },
          { key: "criticalReplicationAgeMinutes", label: "อายุ Replication ระดับวิกฤต (นาที)", placeholder: "180", type: "number", help: "ควรมากกว่าค่าเฝ้าระวังและใช้สำหรับการส่งต่อเร่งด่วน" },
          { key: "timeoutSeconds", label: "หมดเวลา (วินาที)", placeholder: "300", type: "number" },
        ];
      case "oracle.database":
        return [
          { key: "serviceName", label: "ชื่อ Service", placeholder: "ตัวอย่าง ORCL — ต้องกรอกชื่อจริง", help: "จำเป็นต้องกรอก Service name หรือ SID อย่างใดอย่างหนึ่ง ขอชื่อนี้จาก DBA หรือข้อมูลการเชื่อมต่อฐานข้อมูลเดิม" },
          { key: "sid", label: "SID", placeholder: "ใช้ชื่อ Service หรือ SID" },
          { key: "port", label: "พอร์ต Listener", placeholder: "1521", type: "number" },
          { key: "sshHost", label: "เครื่อง SSH ของ Oracle", placeholder: "db.example.com", help: "ระบุเมื่อต้องการตรวจระบบไฟล์แบบอ่านอย่างเดียว หากเว้นว่างจะใช้เครื่อง Oracle เมื่อกำหนดเส้นทางไว้" },
          { key: "sshPort", label: "พอร์ต SSH ของ Oracle", placeholder: "22", type: "number", help: "พอร์ต SSH สำหรับเชื่อมต่อระบบไฟล์ของ Oracle" },
          { key: "sshCredentialProfileID", label: "โปรไฟล์ Credential SSH ของ Oracle", placeholder: "ใช้โปรไฟล์ฐานข้อมูลเดียวกัน", options: [{ value: "", label: "ใช้โปรไฟล์ฐานข้อมูลเดียวกัน" }, ...profiles.map((profile) => ({ value: profile.id, label: `${profile.name} · ${profile.kind}` }))], help: "ใช้โปรไฟล์ Credential แยกเมื่อบัญชี SSH ของเครื่องไม่เหมือนบัญชีฐานข้อมูล" },
          { key: "filesystemPaths", label: "เส้นทางระบบไฟล์", placeholder: "/, /u01, /u02", help: "คั่นเส้นทางแบบ absolute ด้วยจุลภาค ระบบจะตรวจด้วย df -P แบบอ่านอย่างเดียว" },
          { key: "filesystemCapacitiesGB", label: "ความจุระบบไฟล์ (GB)", placeholder: "512, 1024, 1024", help: "คั่นความจุด้วยจุลภาคให้ตรงกับลำดับเส้นทางระบบไฟล์" },
          { key: "tablespaceWarningPercent", label: "Tablespace ระดับเฝ้าระวัง (%)", placeholder: "80", type: "number", help: "แสดง warning เมื่อพื้นที่ Tablespace ถูกใช้ถึงค่านี้" },
          { key: "tablespaceCriticalPercent", label: "Tablespace ระดับวิกฤต (%)", placeholder: "90", type: "number", help: "แสดง critical เมื่อพื้นที่ Tablespace ถูกใช้ถึงค่านี้" },
          { key: "fraWarningPercent", label: "FRA ระดับเฝ้าระวัง (%)", placeholder: "80", type: "number", help: "เกณฑ์ warning สำหรับ Fast Recovery Area" },
          { key: "fraCriticalPercent", label: "FRA ระดับวิกฤต (%)", placeholder: "90", type: "number", help: "เกณฑ์ critical สำหรับ Fast Recovery Area" },
          { key: "filesystemWarningPercent", label: "ระบบไฟล์ระดับเฝ้าระวัง (%)", placeholder: "80", type: "number", help: "แสดง warning เมื่อระบบไฟล์ถูกใช้ถึงค่านี้" },
          { key: "filesystemCriticalPercent", label: "ระบบไฟล์ระดับวิกฤต (%)", placeholder: "90", type: "number", help: "แสดง critical เมื่อระบบไฟล์ถูกใช้ถึงค่านี้" },
          { key: "passwordWarningDays", label: "เตือนรหัสผ่าน (วัน)", placeholder: "15", type: "number" },
          { key: "timeoutSeconds", label: "หมดเวลา (วินาที)", placeholder: "30", type: "number" },
        ];
      case "hardware.management":
        return [
          { key: "platform", label: "แพลตฟอร์ม", placeholder: "redfish, ilo-redfish, xcc-redfish", help: "เลือกชนิด controller ให้ตรงกับอุปกรณ์ที่ต้องการอ่าน" },
          { key: "protocol", label: "โปรโตคอล", placeholder: "redfish", help: "ใช้โปรโตคอลที่อุปกรณ์อนุญาตสำหรับการอ่านข้อมูล" },
          { key: "timeoutSeconds", label: "หมดเวลา (วินาที)", placeholder: "20", type: "number" },
        ];
      case "service-checks":
        return serviceChecksConfigFields();
      default:
        return [];
    }
  }

  function setTargetConfiguration(key: string, value: string) {
    targetForm = { ...targetForm, configuration: { ...(targetForm.configuration ?? {}), [key]: value } };
  }

  function setTargetConfigurationBoolean(key: string, value: boolean) {
    setTargetConfiguration(key, value ? "true" : "false");
  }

  function inputValue(event: Event): string {
    return (event.currentTarget as HTMLInputElement).value;
  }

  function setTargetTransport(key: string, value: unknown) {
    targetForm = { ...targetForm, transport: { ...(targetForm.transport ?? {}), [key]: value } };
  }

  function transportFlag(key: string): boolean {
    return isTransportFlag(targetForm.transport?.[key]);
  }

  function setCustomCAPEM(value: string) {
    setTargetTransport("customCAPEM", value);
    if (value.trim() !== "") setTargetTransport("verifyTLS", true);
    customCAFileName = "";
    customCAFileError = validateCustomCAPEM(value);
  }

  async function loadCustomCAFile(event: Event) {
    const input = event.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;
    if (file.size > 1024 * 1024) {
      customCAFileError = "ใบรับรอง Custom CA ต้องมีขนาดไม่เกิน 1 MiB";
      return;
    }
    try {
      const value = normalizeCustomCAPEM(await file.text());
      const validation = validateCustomCAPEM(value);
      if (validation) {
        customCAFileError = validation;
        return;
      }
      targetForm = { ...targetForm, transport: { ...(targetForm.transport ?? {}), customCAPEM: value, verifyTLS: true } };
      customCAFileName = file.name;
      customCAFileError = "";
      notice = `โหลดใบรับรอง Custom CA จาก ${file.name} แล้ว ระบบยังตรวจสอบใบรับรอง TLS ต่อไป`;
    } catch {
      customCAFileError = "ไม่สามารถอ่านไฟล์ใบรับรอง Custom CA ที่เลือกได้";
    }
  }

  function targetForResult(targetID: string): Target | undefined {
    return targets.find((target) => target.id === targetID);
  }

  function historyRowHasTransportRisk(row: HistoryRow): boolean {
    return row.results.some((result) => Boolean(result.transportWarning) || hasInsecureTransport(targetForResult(result.targetID)?.transport));
  }

  function resultHasTransportRisk(result: Pick<PersistedResult, "targetID" | "transportWarning">): boolean {
    return Boolean(result.transportWarning) || hasInsecureTransport(targetForResult(result.targetID)?.transport);
  }

  function resultTransportWarning(result: Pick<PersistedResult, "targetID" | "transportWarning">): string {
    return result.transportWarning || transportRiskMessage(targetForResult(result.targetID)?.transport);
  }

  async function downloadRun(row: HistoryRow, format: "json" | "html") {
    const operationID = `${row.runID}:${format}`;
    exportingRun = operationID;
    errorMessage = "";
    try {
      const result = await service.saveRunExport(row.runID, format);
      if (result.status === "saved") notice = `บันทึกรายงาน ${format.toUpperCase()} แล้ว${result.path ? `: ${result.path}` : ""}`;
    } catch (error) {
      errorMessage = safeError(error);
    } finally {
      exportingRun = "";
    }
  }
</script>

<svelte:head>
  <title>Infra Health · คอนโซลเดสก์ท็อป</title>
</svelte:head>

<svelte:window on:keydown={handleWindowKeydown} on:resize={syncDesktopScale} />

<div class:sidebar-collapsed={sidebarCollapsed} class="app-shell">
  <header class="titlebar">
    <div class="titlebar-brand" aria-label="Infrastructure Health Desktop">
      <Tooltip content="Infrastructure Health Desktop"><span class="brand-mark" aria-hidden="true"><img src={appLogo} alt="Infra Health Logo" class="brand-logo-img" /></span></Tooltip>
      <strong>Infra Health</strong>
      <span class="titlebar-separator">·</span>
      <span>คอนโซลตรวจสุขภาพ</span>
      {#if uiMode === "mock"}<span class="titlebar-mode-badge">DEMO</span>{/if}
    </div>
    <div class="titlebar-right">
      <span class="titlebar-state" data-testid="titlebar-state">{#if loading || runInFlight}<LoaderCircle size={13} class="activity-spinner" aria-hidden="true" />{/if}{loading ? "กำลังโหลดข้อมูลในเครื่อง…" : dataState === "partial" ? "ข้อมูลในเครื่องบางส่วน" : runStateLabelTh}</span>
      <div class="window-controls" aria-label="การควบคุมหน้าต่าง">
        <button type="button" class="window-control" aria-label="ย่อหน้าต่าง" title="ย่อหน้าต่าง" data-testid="window-minimize" on:click={minimizeWindow}>—</button>
        <button type="button" class="window-control" aria-label="ขยายหรือคืนค่าหน้าต่าง" title="ขยายหรือคืนค่าหน้าต่าง" data-testid="window-maximize" on:click={toggleWindowMaximize}>□</button>
        <button type="button" class="window-control window-control-close" aria-label="ปิดหน้าต่าง" title="ปิดหน้าต่าง" data-testid="window-close" on:click={closeWindow}>×</button>
      </div>
    </div>
  </header>

  <div class="body">
    <aside class="sidebar" aria-label="เมนูหลัก">
      <div class="sidebar-heading-row">
        <div class="sidebar-heading">เมนูหลัก</div>
        <Button
          variant="ghost"
          size="icon"
          className="sidebar-toggle"
          ariaLabel={sidebarCollapsed ? "ขยายเมนูด้านข้าง" : "ยุบเมนูด้านข้าง"}
          aria-expanded={!sidebarCollapsed}
          title={sidebarCollapsed ? "ขยายเมนูด้านข้าง" : "ยุบเมนูด้านข้าง"}
          on:click={toggleSidebar}
        >
          {#if sidebarCollapsed}<PanelLeftOpen size={15} strokeWidth={1.8} />{:else}<PanelLeftClose size={15} strokeWidth={1.8} />{/if}
        </Button>
      </div>
      <Separator />
      {#each navigation as item}
        {@const Icon = item.icon}
        <Button variant="ghost" size="sm" className={`nav-item ${activePage === item.label ? "active" : ""}`} ariaLabel={pageLabel(item.label)} aria-current={activePage === item.label ? "page" : undefined} on:click={() => selectPage(item.label)}>
          <span class="nav-icon" aria-hidden="true"><Icon size={15} strokeWidth={1.8} /></span>
          <span class="nav-label">{pageLabel(item.label)}</span>
          {#if item.label === "Systems" && targets.length > 0}<span class="nav-count">{targets.length}</span>{/if}
          {#if item.label === "Issues" && dashboardIssues.length > 0}<span class="nav-count issue-count">{dashboardIssues.length}</span>{/if}
        </Button>
      {/each}
      <div class="sidebar-footer">
        <img src={appLogo} alt="" class="sidebar-footer-logo" aria-hidden="true" />
        <span class="sidebar-footer-label">ทำงานในเครื่อง · อ่านอย่างเดียว</span>
      </div>
    </aside>

    <div class="main-area">
      {#if runInFlight && activePage !== "Dashboard" && activePage !== "Systems"}
        <div class="global-progress-bar" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow={progressView.percent}>
          <div class="global-progress-fill" style="width: {Math.max(progressView.percent, 8)}%"></div>
        </div>
      {/if}
      <header class="workspace-topbar">
        <div class="breadcrumb"><span>Infra Health</span><span>/</span><strong>{pageLabel(activePage)}</strong></div>
        <div class="workspace-topbar-status"><span class="status-dot" aria-hidden="true"></span>เครื่องนี้ · อ่านอย่างเดียว</div>
      </header>
    <main class="content" aria-live="polite">
      {#if activePage === "Dashboard"}
        <DashboardPage
          dashboard={dashboard}
          targets={targets}
          history={dashboardHistory}
          issues={dashboardIssues}
          activity={dashboardActivity}
          loading={loading}
          dataState={dataState}
          runState={runState}
          runStateLabel={runStateInfo.label}
          runMessage={runMessage}
          runInFlight={runInFlight}
          hasProgress={hasProgress}
          progressView={progressView}
          errorMessage={errorMessage}
          notice={notice}
          onConfigure={configure}
          onConfigureURL={configureURL}
          onNavigate={selectPage}
          onOpenSystemsSuite={openSystemsSuite}
          onRun={async (plan) => { await run(plan); }}
          onCancelRun={cancelRun}
          onInspectLatestRun={inspectLatestDashboardRun}
          onRetry={retryRefresh}
          retrying={retrying}
        />
      {:else}
        {#if activePage !== "Dashboard"}
          <div class="content-heading">
            <div>
              <div class="eyebrow">{activePage.toUpperCase()}</div>
              <h1>{pageLabel(activePage)}</h1>
              {#if activePage === "Monitor"}<p class="subtitle">ภาพรวมการตรวจสุขภาพโครงสร้างพื้นฐานของคุณ</p>{/if}
            </div>
          </div>
        {/if}

        {#if errorMessage}
          {#if activePage === "Configuration"}
            <Alert tone="warning" title="โปรดตรวจสอบข้อมูลที่กรอก">{errorMessage}</Alert>
          {:else}
            <RetryAlert title="ไม่สามารถโหลดข้อมูลได้" retrying={retrying} onRetry={retryRefresh}>{errorMessage}</RetryAlert>
          {/if}
        {/if}
        {#if notice}<Alert tone="info">{notice}</Alert>{/if}
        {#if runState === "failure"}
          <div class="state-banner operation operation-failure" data-testid="run-state-failure" role="alert">
            <strong>{runStateLabelTh}</strong><span>{runStateMessageTh}</span>
          </div>
        {/if}

        {#if loading || (activePage === "History" && !sectionState.history) || (activePage === "Issues" && !sectionState.issues) || (activePage === "Activity" && !sectionState.activity)}
          <section class="empty-card" aria-busy="true"><Skeleton className="loading-skeleton" /><p>กำลังโหลดข้อมูลจากเครื่องนี้…</p></section>
      {:else if activePage === "Monitor"}
        <section class="panel">
          <div class="panel-heading"><div><h2>การตรวจตอนเช้าแบบสด</h2><span class="muted">เหตุการณ์จาก Worker · ไม่มีการ polling ฐานข้อมูล</span></div><div class="heading-actions"><span class={`status-chip operation-chip operation-${runState}`}>{runStateLabelTh}</span>{#if running}<Button variant="destructive" size="sm" disabled={runState === "cancelling"} on:click={cancelRun}>{runState === "cancelling" ? "กำลังยกเลิก…" : "ยกเลิกการตรวจ"}</Button>{/if}</div></div>
          {#if insecureTargets.length > 0}
            <div class="transport-risk-panel" data-testid="monitor-transport-warnings" role="note" aria-labelledby="monitor-transport-warning-title">
              <div><strong id="monitor-transport-warning-title">มีข้อยกเว้นการเชื่อมต่อ</strong><span>Target เหล่านี้กำลังทำงานด้วยนโยบายการเชื่อมต่อที่ไม่ปลอดภัยโดยระบุไว้</span></div>
              <div class="transport-risk-list">{#each insecureTargets as target}<div class="transport-risk-item"><strong>{target.name}</strong><span>{transportRiskMessage(target.transport)}</span></div>{/each}</div>
            </div>
          {/if}
          {#if running || hasProgress}
            <div class="progress-summary" aria-live="polite"><strong>{progressView.percent}%</strong><span>เสร็จ {progressView.completed} จาก {progressView.total} Target</span><span class="muted">ผิดพลาดบางส่วน {progressView.partialFailures} รายการ</span></div>
            <Progress value={progressView.percent} label={`ความคืบหน้าการตรวจตอนเช้า ${progressView.percent}%`} />
            {#if progressView.active.length > 0}<div class="event-list">{#each progressView.active as event}<div class="event-row"><span class="live-dot" aria-hidden="true"></span><span><strong>{event.targetName}</strong> · {checkerName(event.checkerKey)}</span><span class="muted">{event.message}</span></div>{/each}</div>{/if}
            <div class={`operation-card operation-${runState}`} data-testid="monitor-operation-state" role="status"><strong>{runStateLabelTh}</strong><span>{runStateMessageTh}</span></div>
          {:else if runState !== "idle"}
            <div class={`panel-empty operation-card operation-${runState}`} data-testid="monitor-operation-state" role="status"><strong>{runStateLabelTh}</strong><p>{runStateMessageTh}</p></div>
          {:else}
            <div class="panel-empty"><p>ไม่มีการตรวจตอนเช้าที่กำลังทำงาน</p><p class="muted">เริ่มจากภาพรวมหรือ Target ที่ตั้งค่าไว้</p></div>
          {/if}
        </section>
      {:else if activePage === "Systems"}
        <SystemsWorkspace
          selectedSuite={selectedSystemsSuite}
          requestedSuite={selectedSystemsSuite}
          onSuiteChange={(checkerKey) => (selectedSystemsSuite = checkerKey)}
          rows={workspaceRows}
          running={running}
          requestedTargetID={requestedSystemsTargetID}
          progressView={progressView}
          viewState={inventoryError || dataState === "partial" ? "partial" : inventoryLoading && inventoryResults.length === 0 ? "loading" : "ready"}
          loadingMore={inventoryLoading && inventoryResults.length > 0}
          stateMessage={inventoryError || errorMessage}
          operationState={runState}
          operationMessage={runStateMessageTh}
          onRunAll={() => run({ scope: "ALL" })}
          onRunChecker={(checkerKey) => run({ scope: "CHECKER", checkerKey })}
          onRunTarget={(targetID) => run({ scope: "TARGET", targetIDs: [targetID] })}
          onTestConnection={testConnection}
          onRetry={() => loadInventory()}
        />
      {:else if activePage === "Configuration"}
        <ConfigurationTransfer {service} {running} onImported={async () => {
          const updated = await Promise.all([service.getDashboard(), service.listTargets(), service.listCredentialProfiles()]);
          dashboard = updated[0]; targets = updated[1]; profiles = updated[2];
        }} />
        <ConfigurationPage
          bind:targetEditorOpen
          targetSaveError={errorMessage}
          {savedTargetID}
          {inlineProfileOpen}
          {inlineProfileError}
          {connectionStateByTarget}
          {connectionMessageByTarget}
          onAddInlineProfile={openInlineProfile}
          onCancelInlineProfile={closeInlineProfile}
          onRunSavedTarget={runConfiguredTarget}
          onAddTarget={() => { configure(); targetEditorOpen = true; }}
          bind:targetForm
          bind:targetTableState
          bind:profileForm
          targets={targets}
          profiles={profiles}
          running={running}
          deletingTarget={deletingTarget}
          targetUsesSSH={targetUsesSSH}
          observedFingerprintByTarget={observedFingerprintByTarget}
          fingerprintStateByTarget={fingerprintStateByTarget}
          fingerprintMessageByTarget={fingerprintMessageByTarget}
          checkerOptions={checkerOptions}
          checkerConfigFields={checkerConfigFields}
	      hardwarePortOptions={hardwarePortsByTarget[targetForm.id ?? ""] ?? hardwarePorts(inventoryResults.find((result) => result.targetID === targetForm.id))}
          checkerName={checkerName}
          checkerDescription={checkerDescription}
          initialSection={configurationSection}
          targetFieldErrors={targetFieldErrors}
          profileFieldErrors={profileFieldErrors}
          targetFormHasInsecureTransport={targetFormHasInsecureTransport}
          targetTransportWarning={transportRiskMessage(targetForm.transport)}
          targetUsesSSHForm={targetUsesSSH(targetForm)}
          transportFlag={transportFlag}
          savingTarget={savingTarget}
          savingProfile={savingProfile}
          deletingProfile={deletingProfile}
          customCAPEMValidationMessage={customCAPEMValidationMessage}
          customCAFileName={customCAFileName}
          customCAFileError={customCAFileError}
          onSaveTarget={saveTarget}
          onSaveProfile={saveProfile}
          onCancelTarget={configure}
          onCancelProfile={cancelProfileEdit}
          onEditProfile={editCredentialProfile}
          onDeleteProfile={deleteCredentialProfile}
          onEditTarget={editTarget}
          onDuplicateTarget={duplicateTarget}
          onToggleTarget={toggleTarget}
          onDeleteTarget={requestDeleteTarget}
          onTestConnection={testConnection}
          onObserveTargetFingerprint={observeTargetFingerprint}
          onConfirmTargetFingerprint={confirmTargetFingerprint}
          onTargetFormChange={(next) => (targetForm = next)}
          onProfileFormChange={(next) => (profileForm = next)}
          onTargetConfiguration={setTargetConfiguration}
          onTargetConfigurationBoolean={setTargetConfigurationBoolean}
          onTargetTransport={setTargetTransport}
          onCustomCAPEM={setCustomCAPEM}
          onLoadCustomCAFile={loadCustomCAFile}
        />
       {:else if activePage === "History"}
         <HistoryPage
           history={history}
           filteredHistory={filteredHistory}
           historyDateOptions={historyDateOptions}
           bind:historyDateFilter
           historySelectionRequired={uiMode !== "mock"}
           bind:historySearch
           bind:historyStatusFilter
           exportingRun={exportingRun}
           selectedHistory={selectedHistory}
           historyDrawerOpen={historyDrawerOpen}
           selectedHistoryResults={selectedHistoryResults}
           historyDetailsLoading={historyDetailsLoading}
           historyDetailsErrorByRun={historyDetailsErrorByRun}
           historyRowHasTransportRisk={historyRowHasTransportRisk}
           resultHasTransportRisk={resultHasTransportRisk}
           resultTransportWarning={resultTransportWarning}
           normalizeStatus={normalizeStatus}
           onOpenHistoryDetails={openHistoryDetails}
           onCloseHistoryDetails={closeHistoryDetails}
           onDownloadRun={downloadRun}
           onRetryDetails={retryHistoryDetails}
         />
       {:else if activePage === "Issues"}
         <IssuesPage
           issues={dashboardIssues}
           hasSessionResults={dashboardHistory.length > 0}
           checkerName={checkerName}
           normalizeStatus={normalizeStatus}
           running={running}
           onOpenIssue={openIssue}
           onRunIssue={rerunIssue}
           onEditTarget={editIssueTarget}
         />
      {:else if activePage === "Activity"}
         <ActivityPage activity={dashboardActivity} onOpenRun={openActivityRun} onOpenTarget={openActivityTarget} />
      {:else if activePage === "Inventory"}
         <InventoryPage
           inventoryLoading={inventoryLoading}
           inventoryError={inventoryError}
           onRetry={() => loadInventory()}
           inventoryResults={inventoryResults}
           checkerName={checkerName}
           normalizeStatus={normalizeStatus}
           formatDetailValue={formatDetailValue}
           resultHasTransportRisk={resultHasTransportRisk}
           resultTransportWarning={resultTransportWarning}
         />
      {:else}
        <section class="empty-card compact"><h2>{pageLabel(activePage)}</h2><p>หน้านี้พร้อมแสดงข้อมูลจากบริการในเครื่อง</p></section>
        {/if}
      {/if}
    </main>
    </div>
  </div>
</div>

{#if pendingDelete}
  <ConfirmDialog
    open={Boolean(pendingDelete)}
    title={pendingDelete.kind === "target" ? "ลบ Target นี้หรือไม่" : "ลบโปรไฟล์ Credential นี้หรือไม่"}
    description={pendingDelete.kind === "target"
      ? `Target “${pendingDelete.name}” จะถูกลบจากการตั้งค่าในเครื่อง และจะไม่สามารถใช้ตรวจซ้ำได้จนกว่าจะเพิ่มใหม่`
      : `โปรไฟล์ Credential “${pendingDelete.name}” และข้อมูลลับที่ผูกไว้จะถูกลบจากเครื่องนี้`}
    confirmLabel="ลบข้อมูล"
    busy={Boolean(deletingTarget || deletingProfile)}
    onConfirm={confirmDelete}
    onCancel={() => (pendingDelete = null)}
  />
{/if}

{#if toasts.length > 0}
  <div class="toast-stack" aria-live="polite" aria-atomic="true">
    {#each toasts as toast (toast.id)}
      <div class="toast-item toast-{toast.tone}" role="alert">
        <div class="toast-icon">
          {#if toast.tone === "positive"}
            <CheckCircle2 size={18} />
          {:else if toast.tone === "critical"}
            <AlertCircle size={18} />
          {:else if toast.tone === "warning"}
            <AlertTriangle size={18} />
          {:else}
            <Info size={18} />
          {/if}
        </div>
        <div class="toast-content">
          <strong class="toast-title">{toast.title}</strong>
          {#if toast.message}
            <p class="toast-message">{toast.message}</p>
          {/if}
        </div>
        <button class="toast-close" type="button" aria-label="ปิดการแจ้งเตือน" on:click={() => dismissToast(toast.id)}>
          <X size={14} />
        </button>
      </div>
    {/each}
  </div>
{/if}
