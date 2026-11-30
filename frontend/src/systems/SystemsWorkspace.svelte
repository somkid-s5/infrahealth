<script lang="ts">
  import HardwareOverview from "./HardwareOverview.svelte";
  import { hardwareStatusText } from "./hardware-overview";
  import { viewportLayer } from "./viewport-layer";
  import { onMount, onDestroy } from "svelte";
  import { createTable, FlexRender, tableFeatures, type ColumnDef } from "@tanstack/svelte-table";
  import {
    ArrowDown,
    ArrowUp,
    Boxes,
    CircleHelp,
    Database,
    Filter,
    Gauge,
    HardDrive,
    LoaderCircle,
    MonitorPlay,
    PanelRight,
    Play,
    Search,
    ShieldCheck,
    SlidersHorizontal,
    TestTube2,
    X,
  } from "@lucide/svelte";
  import { Alert, Badge, Button, Input, Progress, RetryAlert, Select } from "../lib/components/ui";
  import type { OperationState, ProgressView } from "../operations/operations";
  import { getHealthStatusMetadata, getOperationStatusMetadata } from "../ui/status";
  import { operationDetailTh, operationLabelTh, statusLabelTh } from "../ui/locale";
  import { findingGuidance, findingMeasurement } from "../ui/finding";
  import ResultDetails from "./ResultDetails.svelte";
  import { createTableView } from "../ui/table";
  import {
    systemsSuite,
    systemsSuites,
    summarizeSystemRows,
    type SystemsSuite,
    type SystemWorkspaceRow,
  } from "./workspace";
  import {
    compareSystemRows,
    displaySystemTargetName,
    formatMetricWithPercent,
    getSuiteHealthLabel,
    getSystemInspectorEntries,
    type SystemsSortKey,
  } from "./workspace-view";

  export let selectedSuite = systemsSuites[0]?.key ?? "server.memory";
  export let requestedSuite = systemsSuites[0]?.key ?? "server.memory";
  export let rows: SystemWorkspaceRow[] = [];
  export let running = false;
  export let viewState: "ready" | "partial" | "loading" | "error" = "ready";
  export let loadingMore = false;
  export let stateMessage = "";
  export let operationState: OperationState = "idle";
  export let operationMessage = "";
  export let progressView: ProgressView = {
    runID: "", phase: "IDLE", total: 0, completed: 0, remaining: 0, percent: 0, partialFailures: 0, active: [], cancelled: false, finished: false,
  };
  export let requestedTargetID = "";
  export let onRunAll: (() => void) | undefined = undefined;
  export let onRunChecker: ((checkerKey: string) => void) | undefined;
  export let onRunTarget: ((targetID: string) => void) | undefined;
  export let onTestConnection: ((targetID: string) => void) | undefined;
  export let onSuiteChange: ((checkerKey: string) => void) | undefined;
  export let onRetry: () => void | Promise<void> = () => undefined;

  type SortKey = SystemsSortKey;

  const allSuite: SystemsSuite = {
    key: "all",
    label: "ทุกระบบ",
    shortLabel: "ทั้งหมด",
    accent: "#38bdf8",
  };

  function suiteIcon(checkerKey: string) {
    switch (checkerKey) {
      case "all":
        return Boxes;
      case "server.memory":
        return Gauge;
      case "active-directory":
        return ShieldCheck;
      case "oracle.database":
        return Database;
      case "hardware.management":
        return HardDrive;
      case "service-checks":
        return MonitorPlay;
      default:
        return Boxes;
    }
  }

  let appliedRequestedSuite = "";
  let appliedRequestedTargetID = "";
  let query = "";
  let statusFilter = "ALL";
  let sortKey: SortKey = "status";
  let sortDescending = true;
  let selectedRowId = "";
  let showFullDetails = false;
  let detailsRowId = "";
  $: if (detailsRowId !== selectedRowId) { detailsRowId = selectedRowId; showFullDetails = false; }

  $: if (requestedSuite !== appliedRequestedSuite) {
    selectedSuite = requestedSuite === "all" || systemsSuites.some((item) => item.key === requestedSuite) ? requestedSuite : systemsSuites[0]?.key ?? "server.memory";
    appliedRequestedSuite = requestedSuite;
    selectedRowId = "";
  }
  $: suite = selectedSuite === "all" ? allSuite : systemsSuite(selectedSuite);
  $: suiteRows = selectedSuite === "all" ? rows : rows.filter((row) => row.checkerKey === selectedSuite);
  $: tableView = createTableView(suiteRows, {
    filter: {
      query,
      predicate: (row, normalizedQuery) => {
        const matchesStatus = statusFilter === "ALL" || row.status === statusFilter;
        const matchesQuery =
          normalizedQuery === "" ||
          [
            row.targetName,
            row.address,
            row.detail,
            row.finding,
            row.suite,
            ...Object.values(row.fields),
          ]
            .join(" ")
            .toLocaleLowerCase()
            .includes(normalizedQuery);
        return matchesStatus && matchesQuery;
      },
    },
    sort: [
      {
        key: sortKey,
        direction: sortDescending ? "desc" : "asc",
        compare: (_left, _right, leftRow, rightRow) => compareSystemRows(leftRow, rightRow, sortKey),
      },
    ],
  });
  $: filteredRows = tableView.filteredRows;
  $: visibleRows = tableView.rows;
  $: if (selectedRowId && !suiteRows.some((row) => row.id === selectedRowId)) selectedRowId = "";
  $: selectedRow = suiteRows.find((row) => row.id === selectedRowId);
  $: if (requestedTargetID !== appliedRequestedTargetID) {
    const requestedRow = suiteRows.find((row) => row.targetID === requestedTargetID);
    if (requestedRow) {
      appliedRequestedTargetID = requestedTargetID;
      selectedRowId = requestedRow.id;
    }
  }
  $: summary = summarizeSystemRows(suiteRows);
  $: operationMetadata = getOperationStatusMetadata(operationState);
  $: operationActive = operationState === "running" || operationState === "cancelling";
  $: workspaceStateLabel = getWorkspaceStateLabel();
  $: workspaceStateMessage = getWorkspaceStateMessage();
  $: workspaceStateTone = getWorkspaceStateTone();

  const features = tableFeatures({});

  function getColumnKey(col: any): string {
    return (col && (col.accessorKey ?? col.id)) || "";
  }

  function getColumnHelp(suiteKey: string, columnKey: string): string {
    if (suiteKey !== "oracle.database") return "";
    const help: Record<string, string> = {
      listener: "สถานะการเชื่อมต่อ Oracle Listener: OK คือเชื่อมต่อได้, FAIL คือเชื่อมต่อไม่ได้",
      database: "สถานะฐานข้อมูลและ Open Mode ที่อ่านได้จาก Oracle",
      tsMax: "เปอร์เซ็นต์การใช้ Tablespace สูงสุด สีเหลืองหมายถึงมีรายการเกินเกณฑ์; — หมายถึงไม่มีข้อมูล",
      fra: "เปอร์เซ็นต์การใช้พื้นที่ Flash Recovery Area",
      pwdWarn: "จำนวนบัญชีฐานข้อมูลที่สถานะเข้าข่ายต้องตรวจสอบ ไม่แสดงชื่อบัญชี; — หมายถึงไม่มีข้อมูล",
      diskMax: "เปอร์เซ็นต์การใช้ filesystem สูงสุด สีเหลืองหมายถึงมีรายการเกินเกณฑ์; — หมายถึงไม่มีข้อมูล",
      finding: "ข้อค้นพบแรกจากการตรวจ; คลิกชื่อฐานข้อมูลเพื่อดูข้อค้นพบและหลักฐานทั้งหมด",
    };
    return help[columnKey] ?? "";
  }

  function hasOracleThresholdWarning(maximum: string | undefined, warnings: string | undefined): boolean {
    const warningCount = Number(warnings);
    return maximum !== undefined && maximum !== "—" && Number.isFinite(warningCount) && warningCount > 0;
  }

  function formatAccountWarningCount(value: string | undefined): string {
    return value && value !== "—" ? `${value} บัญชี` : "—";
  }

  function getSuiteColumns(suiteKey: string): ColumnDef<typeof features, SystemWorkspaceRow>[] {
    switch (suiteKey) {
      case "all":
        return [
          { accessorKey: "status", header: "สถานะ" },
          { accessorKey: "suite", header: "ชุดตรวจ" },
          { accessorKey: "targetName", header: "เป้าหมาย" },
          { accessorKey: "address", header: "ที่อยู่" },
          { accessorKey: "detail", header: "ข้อค้นพบ" },
        ];
      case "server.memory":
        return [
          { accessorKey: "status", header: "สถานะ" },
          { accessorKey: "targetName", header: "เครื่อง" },
          { accessorKey: "address", header: "ที่อยู่" },
          { id: "total", header: "ทั้งหมด" },
          { id: "used", header: "ใช้แล้ว" },
          { id: "available", header: "พร้อมใช้" },
          { id: "free", header: "ว่าง" },
        ];
      case "oracle.database":
        return [
          { accessorKey: "status", header: "สถานะ" },
          { accessorKey: "targetName", header: "ฐานข้อมูล" },
          { accessorKey: "address", header: "ที่อยู่" },
          { id: "listener", header: "Listener" },
          { id: "database", header: "สถานะ DB / โหมด" },
          { id: "tsMax", header: "TS สูงสุด" },
          { id: "fra", header: "FRA" },
          { id: "pwdWarn", header: "บัญชีที่ต้องตรวจ" },
          { id: "diskMax", header: "Disk สูงสุด" },
          { id: "finding", header: "ข้อค้นพบแรก" },
        ];
      case "active-directory":
        return [
          { accessorKey: "status", header: "สถานะ" },
          { accessorKey: "targetName", header: "DC / Domain" },
          { accessorKey: "address", header: "IP" },
          { id: "ldapSmb", header: "LDAP / SMB" },
          { id: "services", header: "บริการ AD" },
          { id: "shares", header: "SYSVOL / NETLOGON" },
          { id: "replication", header: "Replication" },
          { id: "dnsCheck", header: "DNS" },
          { id: "timeSync", header: "เวลา" },
          { id: "finding", header: "ปัญหาที่พบ" },
        ];
      case "hardware.management":
        return [
          { accessorKey: "status", header: "สถานะ" },
          { id: "assetID", header: "Asset ID" },
          { accessorKey: "targetName", header: "ชื่อเครื่อง" },
          { accessorKey: "address", header: "IP" },
          { id: "vendor", header: "ยี่ห้อ" },
          { id: "model", header: "รุ่น" },
          { id: "overall", header: "ภาพรวม" },
        ];
      case "service-checks":
        return [
          { accessorKey: "status", header: "สถานะ" },
          { accessorKey: "targetName", header: "ส่วนประกอบ" },
          { accessorKey: "address", header: "Endpoint" },
          { accessorKey: "detail", header: "รายละเอียด" },
        ];
      default:
        return [
          { accessorKey: "status", header: "สถานะ" },
          { accessorKey: "targetName", header: "เป้าหมาย" },
          { accessorKey: "address", header: "ที่อยู่" },
          { accessorKey: "detail", header: "ข้อค้นพบ" },
        ];
    }
  }

  $: currentColumns = getSuiteColumns(selectedSuite);

  const table = createTable({
    features,
    get columns() {
      return getSuiteColumns(selectedSuite);
    },
    get data() {
      return visibleRows;
    },
  });
  $: table.setOptions((previous) => ({ ...previous, columns: currentColumns, data: visibleRows ?? [] }));

  function changeSuite(key: string) {
    selectedSuite = key;
    onSuiteChange?.(key);
    query = "";
    statusFilter = "ALL";
    selectedRowId = "";
  }

  function changeSort(key: SortKey) {
    if (sortKey === key) {
      sortDescending = !sortDescending;
      return;
    }
    sortKey = key;
    sortDescending = key === "status" || key === "completedAt";
  }

  function changeSortForColumn(columnID: string) {
    const key = sortKeyForColumn(columnID);
    if (key) changeSort(key);
  }

  function selectRow(row: SystemWorkspaceRow) {
    selectedRowId = row.id;
  }

  function clearSelection() {
    selectedRowId = "";
  }

  function statusTone(row: SystemWorkspaceRow): "neutral" | "positive" | "warning" | "critical" {
    const tone = getHealthStatusMetadata(row.status).tone;
    return tone === "info" ? "neutral" : tone;
  }

  function isTableColumnVisible(columnID: string): boolean {
    return !columnID.startsWith("field:");
  }

  function sortKeyForColumn(columnID?: string): SortKey | undefined {
    if (!columnID) return undefined;
    if (columnID === "targetName" || columnID === "status" || columnID === "address" || columnID === "completedAt") return columnID;
    return undefined;
  }

  function sortAriaValue(columnID?: string): "ascending" | "descending" | "none" {
    const key = sortKeyForColumn(columnID);
    if (!key || sortKey !== key) return "none";
    return sortDescending ? "descending" : "ascending";
  }

  function getWorkspaceStateLabel(): string {
    if (viewState === "loading") return "กำลังโหลด";
    if (viewState === "error") return "ไม่พร้อมใช้งาน";
    if (operationState !== "idle") return operationLabelTh(operationMetadata.label);
    if (viewState === "partial") return "บางส่วน";
    if (summary.total === 0) return "รอผลลัพธ์";
    return "พร้อมใช้งาน";
  }

  function getWorkspaceStateMessage(): string {
    if (stateMessage) return stateMessage;
    if (operationState !== "idle") return operationMessage || operationDetailTh(operationMetadata.label, operationMetadata.detail);
    if (viewState === "loading") return "กำลังอ่านข้อมูลที่บันทึกไว้จากบริการในเครื่อง";
    if (viewState === "error") return "ไม่สามารถโหลดข้อมูลระบบได้";
    if (viewState === "partial") return "ไม่สามารถโหลดรายละเอียดผลลัพธ์ได้ครบ";
    if (summary.total === 0) return "ตั้งค่าเป้าหมายแล้วเริ่มชุดตรวจสุขภาพนี้เพื่อเก็บผลลัพธ์";
    return "กำลังแสดงข้อมูลล่าสุดที่บันทึกไว้";
  }

  function getWorkspaceStateTone(): "neutral" | "info" | "positive" | "warning" | "critical" {
    if (viewState === "error" || operationState === "failure") return "critical";
    if (viewState === "partial" || operationState === "cancelling" || operationState === "timeout" || operationState === "cancelled" || operationState === "capability-error") return "warning";
    if (viewState === "loading" || operationActive) return "info";
    if (summary.attention > 0) return "warning";
    return "positive";
  }

  function jumpToInspector() {
    if (typeof document === "undefined") return;
    document.getElementById("systems-result-inspector")?.scrollIntoView({ behavior: "smooth", block: "start" });
  }

  onMount(() => {
    const handleKeydown = (e: KeyboardEvent) => {
      if (e.key === "Escape" && selectedRowId) {
        clearSelection();
      }
    };
    document.addEventListener("keydown", handleKeydown);
    return () => {
      document.removeEventListener("keydown", handleKeydown);
    };
  });
</script>

<div class="systems-page">
<section class="systems-workspace" style={"--systems-suite-accent: " + suite.accent} aria-labelledby="systems-workspace-title">
  <header class="systems-heading">
    <div class="systems-heading-left">
      <h2 id="systems-workspace-title">พื้นที่ทำงานชุดตรวจสุขภาพ</h2>
      <span class="systems-context-chip" style={"--systems-context-accent: " + suite.accent}>
        <svelte:component this={suiteIcon(selectedSuite)} size={13} aria-hidden="true" />
        {suite.label} ({suiteRows.length})
      </span>
    </div>
    <div class="systems-heading-actions">
      <Button size="sm" disabled={running} aria-label="ตรวจทั้งหมดทุกระบบ" on:click={() => onRunAll?.()}>
        <MonitorPlay size={13} aria-hidden="true" />
        ตรวจทั้งหมด
      </Button>
      {#if selectedSuite !== "all"}
        <Button variant="outline" className="systems-run-button" size="sm" disabled={running} aria-label={"ตรวจเฉพาะ " + suite.label} on:click={() => onRunChecker?.(selectedSuite)}>
          <Play size={13} aria-hidden="true" />
          ตรวจเฉพาะ {suite.shortLabel}
        </Button>
      {/if}
    </div>
  </header>

  {#if viewState === "error" || operationState === "failure"}
    <div class="systems-state-bar systems-state-critical" role="alert" data-testid="systems-workspace-state">
      <strong>ข้อผิดพลาด</strong>
      <span>{stateMessage || workspaceStateMessage}</span>
    </div>
  {/if}

  {#if operationActive}
    <div class="systems-progress" role="status" aria-live="polite" data-testid="systems-progress">
      <div class="systems-progress-copy"><LoaderCircle class="systems-spin" size={16} aria-hidden="true" /><strong>{progressView.percent}%</strong><span>ตรวจแล้ว {progressView.completed} จาก {progressView.total} Target</span><span class="systems-progress-muted">ผิดพลาดบางส่วน {progressView.partialFailures} รายการ</span></div>
      <Progress value={progressView.percent} label={`ความคืบหน้าการตรวจ ${progressView.percent}%`} />
      {#if progressView.active.length > 0}<div class="systems-progress-active">{#each progressView.active as event}<span><i aria-hidden="true"></i><strong>{event.targetName}</strong> · {event.message}</span>{/each}</div>{/if}
    </div>
  {/if}

  {#if operationState === "failure"}
    <div data-testid="systems-operation-state">
      <Alert tone="critical" title="การตรวจไม่สำเร็จ" className="systems-operation-alert">
        {operationMessage || operationDetailTh(operationMetadata.label, operationMetadata.detail)}
      </Alert>
    </div>
  {/if}
  {#if viewState === "partial"}
    <div data-testid="systems-partial-state">
      <RetryAlert tone="warning" title="ข้อมูลในเครื่องบางส่วน" onRetry={onRetry}>{stateMessage || "ไม่สามารถโหลดรายละเอียดผลลัพธ์ได้ครบ"}</RetryAlert>
    </div>
  {:else if viewState === "error"}
    <div data-testid="systems-error-state"><RetryAlert title="โหลดข้อมูลระบบไม่สำเร็จ" onRetry={onRetry}>{stateMessage || "ไม่สามารถโหลดข้อมูลระบบได้"}</RetryAlert></div>
  {/if}

  <div class="systems-suite-picker" role="tablist" aria-label="ชุดตรวจสุขภาพ">
    <Button
      className={"systems-suite-pill" + (selectedSuite === "all" ? " systems-suite-pill-active" : "")}
      variant="ghost"
      size="sm"
      type="button"
      role="tab"
      aria-selected={selectedSuite === "all"}
      aria-controls="systems-results-panel"
      aria-label={"ทุกระบบ, " + rows.length + " ผลลัพธ์, " + getSuiteHealthLabel("all", rows)}
      style="--systems-tab-accent: #38bdf8"
      on:click={() => changeSuite("all")}
    >
      <Boxes size={14} aria-hidden="true" />
      <span>ทั้งหมด ({rows.length})</span>
    </Button>
    {#each systemsSuites as item}
      {@const itemSummary = summarizeSystemRows(rows.filter((row) => row.checkerKey === item.key))}
      {@const resultCount = itemSummary.total}
      <Button
        className={"systems-suite-pill" + (selectedSuite === item.key ? " systems-suite-pill-active" : "")}
        variant="ghost"
        size="sm"
        type="button"
        role="tab"
        aria-selected={selectedSuite === item.key}
        aria-controls="systems-results-panel"
        aria-label={item.label + ", " + resultCount + " ผลลัพธ์, " + getSuiteHealthLabel(item.key, rows)}
        style={"--systems-tab-accent: " + item.accent}
        on:click={() => changeSuite(item.key)}
      >
        <svelte:component this={suiteIcon(item.key)} size={14} aria-hidden="true" />
        <span>{item.label} ({resultCount})</span>
      </Button>
    {/each}
  </div>

  <div class="systems-toolbar">
    <label class="systems-search">
      <Search size={14} aria-hidden="true" />
      <span class="sr-only">ค้นหาผลลัพธ์ {suite.label}</span>
      <Input className="systems-search-input" type="search" placeholder={"ค้นหาผลลัพธ์ " + suite.shortLabel} aria-label={"ค้นหาผลลัพธ์ " + suite.label} bind:value={query} />
    </label>
    <label class="systems-filter">
      <Filter size={13} aria-hidden="true" />
      <span class="sr-only">กรองสถานะ {suite.label}</span>
      <Select aria-label={"กรองสถานะ " + suite.label} bind:value={statusFilter}>
        <option value="ALL">ทุกสถานะ</option>
        <option value="OK">ปกติ</option>
        <option value="WARNING">เฝ้าระวัง</option>
        <option value="CRITICAL">วิกฤต</option>
        <option value="UNKNOWN">ไม่ทราบสถานะ</option>
      </Select>
    </label>
    <span class="systems-result-count">{filteredRows.length} จาก {suiteRows.length} ผลลัพธ์{loadingMore ? " · กำลังโหลดเพิ่มเติม…" : ""}</span>
  </div>

  <div class="systems-layout">
    <div class="systems-results" id="systems-results-panel" role="tabpanel" aria-label={suite.label + " ผลลัพธ์"}>
      {#if viewState === "loading" || (operationActive && suiteRows.length === 0)}
        <div class="systems-state-panel" role="status" aria-busy="true" data-testid="systems-loading-state">
          <LoaderCircle class="systems-spin" size={18} aria-hidden="true" />
          <strong>{operationActive ? "กำลังตรวจระบบ" : "กำลังโหลดผลลัพธ์"} {suite.label}…</strong>
          <span>{operationActive ? "กำลังเชื่อมต่อและอ่านข้อมูลจาก Target กรุณารอผลตรวจ" : "กำลังอ่านข้อมูลที่บันทึกไว้จากบริการในเครื่อง"}</span>
        </div>
      {:else if viewState === "error"}
        <div class="systems-state-panel systems-state-panel-error" role="alert" data-testid="systems-results-error">
          <CircleHelp size={22} aria-hidden="true" />
          <strong>ไม่มีข้อมูลระบบ</strong>
          <span>{stateMessage || "ลองโหลดใหม่หรือตรวจสอบสถานะบริการในเครื่อง"}</span>
        </div>
      {:else if suiteRows.length === 0}
        <div class="systems-state-panel" role="status" data-testid="systems-empty-state">
          <CircleHelp size={22} aria-hidden="true" />
          <strong>ยังไม่มีผลลัพธ์ {suite.label}</strong>
          <span>ตั้งค่าเป้าหมายแล้วเริ่มชุดตรวจสุขภาพนี้เพื่อแสดงข้อมูลจริง</span>
        </div>
      {:else if filteredRows.length === 0}
        <div class="systems-state-panel" role="status" data-testid="systems-filtered-empty-state">
          <SlidersHorizontal size={22} aria-hidden="true" />
          <strong>ไม่พบผลลัพธ์ตามตัวกรอง</strong>
          <span>ล้างคำค้นหาหรือตัวกรองสถานะเพื่อดูข้อมูลที่บันทึกไว้</span>
        </div>
      {:else}
        <div class="systems-table-shell" class:systems-compact-table-shell={selectedSuite !== "all"} class:systems-ad-table-shell={selectedSuite === "active-directory"} class:systems-oracle-table-shell={selectedSuite === "oracle.database"} class:systems-hardware-table-shell={selectedSuite === "hardware.management"} role="region" aria-label={suite.label + " ตารางผลลัพธ์ข้อมูลหลัก"}>
          <table
            class="systems-table"
            class:systems-compact-table={selectedSuite !== "all"}
            class:systems-oracle-table={selectedSuite === "oracle.database"}
            class:systems-ad-table={selectedSuite === "active-directory"}
            class:systems-hardware-table={selectedSuite === "hardware.management"}
          >
            <thead>
              <tr>
                {#each currentColumns as col (getColumnKey(col))}
                  {@const colKey = getColumnKey(col)}
                  <th scope="col" class:systems-sticky-identity={colKey === "targetName"} aria-sort={sortAriaValue(colKey)} title={getColumnHelp(selectedSuite, colKey)}>
                    {#if sortKeyForColumn(colKey)}
                      <Button className="systems-table-sort" variant="ghost" size="sm" on:click={() => changeSortForColumn(colKey)}>
                        {col.header}
                        {#if sortKey === sortKeyForColumn(colKey)}
                          {#if sortDescending}<ArrowDown size={12} aria-hidden="true" />{:else}<ArrowUp size={12} aria-hidden="true" />{/if}
                        {/if}
                      </Button>
                    {:else}
                      {col.header}
                    {/if}
                  </th>
                {/each}
              </tr>
            </thead>
            <tbody>
              {#each visibleRows as record (record.id)}
                <tr class:selected={selectedRowId === record.id} aria-selected={selectedRowId === record.id} data-testid={"systems-row-" + record.id}>
                  {#if selectedSuite === "server.memory"}
                    <td><Badge tone={statusTone(record)} className={"systems-status-badge systems-status-" + record.status.toLowerCase()}>{statusLabelTh(record.status)}</Badge></td>
                    <td><Button className="systems-table-primary" variant="ghost" size="sm" ariaLabel={"ตรวจสอบ " + record.targetName} on:click={() => selectRow(record)}>{record.targetName}</Button></td>
                    <td><span class="systems-mono">{record.address}</span></td>
                    <td><span class="systems-mono">{record.fields["Total"] ?? "—"}</span></td>
                    <td>
                      {#if record.fields["Used"] && record.fields["Used"] !== "—"}
                        <span class="systems-mono" class:systems-metric-warn={record.fields["Used %"] && parseFloat(record.fields["Used %"]) >= 80}>
                          {formatMetricWithPercent(record.fields["Used"], record.fields["Used %"])}
                        </span>
                      {:else}
                        <span class="systems-muted">—</span>
                      {/if}
                    </td>
                    <td>
                      {#if record.fields["Available"] && record.fields["Available"] !== "—"}
                        <strong class="systems-metric-available">{formatMetricWithPercent(record.fields["Available"], record.fields["Available %"])}</strong>
                      {:else}
                        <span class="systems-muted">—</span>
                      {/if}
                    </td>
                    <td>
                      <span class="systems-mono">
                        {formatMetricWithPercent(record.fields["Free"], record.fields["Free %"])}
                      </span>
                    </td>

                  {:else if selectedSuite === "oracle.database"}
                    <td><Badge tone={statusTone(record)} className={"systems-status-badge systems-status-" + record.status.toLowerCase()}>{statusLabelTh(record.status)}</Badge></td>
                    <td class="systems-sticky-identity">
                      <div class="systems-identity-cell">
                        <Button
                          className="systems-table-primary systems-oracle-target"
                          variant="ghost"
                          size="sm"
                          ariaLabel={"ตรวจสอบ " + record.targetName}
                          aria-pressed={selectedRowId === record.id}
                          on:click={() => selectRow(record)}
                        >
                          {record.targetName}
                        </Button>
                        {#if record.partial}<em>ข้อมูลบางส่วน</em>{/if}
                      </div>
                    </td>
                    <td><span class="systems-mono">{record.address}</span></td>
                    <td>
                      <span class="systems-pill-chip" class:systems-pill-ok={record.fields["Listener"] === "OK"} class:systems-pill-fail={record.fields["Listener"] === "FAIL"}>
                        {record.fields["Listener"] ?? "—"}
                      </span>
                    </td>
                    <td><span class="systems-mono">{record.fields["Database"] ?? "—"} / {record.fields["Open mode"] ?? "—"}</span></td>
                    <td title={getColumnHelp(selectedSuite, "tsMax")}><span class="systems-mono systems-oracle-max" class:systems-oracle-max-warning={hasOracleThresholdWarning(record.fields["TS Max"], record.fields["TS Warn"])}>{record.fields["TS Max"] ?? "—"}</span></td>
                    <td><span class="systems-mono">{record.fields["FRA"] ?? "—"}</span></td>
                    <td title={getColumnHelp(selectedSuite, "pwdWarn")}><span class="systems-mono">{formatAccountWarningCount(record.fields["PWD Warn"])}</span></td>
                    <td title={getColumnHelp(selectedSuite, "diskMax")}><span class="systems-mono systems-oracle-max" class:systems-oracle-max-warning={hasOracleThresholdWarning(record.fields["Disk Max"], record.fields["Disk Warn"])}>{record.fields["Disk Max"] ?? "—"}</span></td>
                    <td class="systems-oracle-finding" title={getColumnHelp(selectedSuite, "finding")}>
                      <div class="systems-detail-cell"><span title={record.finding}>{record.finding}</span></div>
                    </td>

                  {:else if selectedSuite === "active-directory"}
                    <td><Badge tone={statusTone(record)} className={"systems-status-badge systems-status-" + record.status.toLowerCase()}>{statusLabelTh(record.status)}</Badge></td>
                    <td class="systems-sticky-identity">
                      <div class="systems-identity-cell">
                        <Button
                          className="systems-table-primary"
                          variant="ghost"
                          size="sm"
                          ariaLabel={"ตรวจสอบ " + record.targetName}
                          aria-pressed={selectedRowId === record.id}
                          on:click={() => selectRow(record)}
                        >
                          {record.targetName}
                        </Button>
                        <small class="systems-inline-meta">{record.fields["DNS"] ?? "—"}</small>
                        {#if record.partial}<em>ข้อมูลบางส่วน</em>{/if}
                      </div>
                    </td>
                    <td><span class="systems-mono">{record.address}</span></td>
                    <td><span class="systems-mono">LDAP {record.fields["LDAP"] ?? "—"} · SMB {record.fields["SMB"] ?? "—"}</span></td>
                    <td><span class="systems-mono">{record.fields["Services"] ?? "ไม่ได้ตรวจ"}</span></td>
                    <td><span class="systems-mono">SYSVOL {record.fields["SYSVOL"] ?? "—"} · NETLOGON {record.fields["NETLOGON"] ?? "—"}</span></td>
                    <td><span class="systems-mono">{record.fields["Replication"] ?? "ไม่ได้ตรวจ"}</span></td>
                    <td><span class="systems-mono">{record.fields["DNS check"] ?? "ไม่ได้ตรวจ"}</span></td>
                    <td><span class="systems-mono">{record.fields["Time sync"] ?? "ไม่ได้ตรวจ"}</span></td>
                    <td class="systems-compact-finding" title={record.finding}>{record.status === "OK" ? "—" : record.finding}</td>

                  {:else if selectedSuite === "hardware.management"}
                    <td><Badge tone={statusTone(record)} className={"systems-status-badge systems-status-" + record.status.toLowerCase()}>{statusLabelTh(record.status)}</Badge></td>
                    <td><span class="systems-mono">{record.fields["Asset ID"] ?? "—"}</span></td>
                    <td class="systems-sticky-identity">
                      <div class="systems-identity-cell">
                        <Button
                          className="systems-table-primary"
                          variant="ghost"
                          size="sm"
                          ariaLabel={"ตรวจสอบ " + displaySystemTargetName(record)}
                          aria-pressed={selectedRowId === record.id}
                          on:click={() => selectRow(record)}
                        >
                          {displaySystemTargetName(record)}
                        </Button>
                      </div>
                    </td>
                    <td><span class="systems-mono">{record.address}</span></td>
                    {#each ["Vendor", "Model"] as field}
                      {@const reported = record.fields[`Reported ${field}`]}
                      <td>
                        <span class="systems-mono">{record.fields[field] ?? "—"}</span>
                        {#if reported && reported !== "—" && reported !== record.fields[field]}
                          <small class="systems-inline-meta">อุปกรณ์รายงาน {reported}</small>
                        {/if}
                      </td>
                    {/each}
                    <td>
                      <span class="systems-pill-chip" class:systems-pill-ok={record.status === "OK"}>
                        {hardwareStatusText(record.status)}
                      </span>
                    </td>

                  {:else if selectedSuite === "service-checks"}
                    <td><Badge tone={statusTone(record)} className={"systems-status-badge systems-status-" + record.status.toLowerCase()}>{statusLabelTh(record.status)}</Badge></td>
                    <td class="systems-sticky-identity">
                      <div class="systems-identity-cell">
                        <Button
                          className="systems-table-primary"
                          variant="ghost"
                          size="sm"
                          ariaLabel={"ตรวจสอบ " + record.targetName}
                          aria-pressed={selectedRowId === record.id}
                          on:click={() => selectRow(record)}
                        >
                          {record.targetName}
                        </Button>
                        {#if record.partial}<em>ข้อมูลบางส่วน</em>{/if}
                      </div>
                    </td>
                    <td><span class="systems-mono">{record.address}</span></td>
                    <td>
                      <div class="systems-detail-cell">
                        <span>{record.finding !== "—" ? record.finding : record.detail}</span>
                        {#if record.transportWarning}<small>{record.transportWarning}</small>{/if}
                      </div>
                    </td>

                  {:else if selectedSuite === "all"}
                    <td><Badge tone={statusTone(record)} className={"systems-status-badge systems-status-" + record.status.toLowerCase()}>{statusLabelTh(record.status)}</Badge></td>
                    <td>
                      <span class="systems-pill-chip" style={"border-color: " + systemsSuite(record.checkerKey).accent + "55; color: " + systemsSuite(record.checkerKey).accent}>
                        {record.suite}
                      </span>
                    </td>
                    <td class="systems-sticky-identity">
                      <div class="systems-identity-cell">
                        <Button
                          className="systems-table-primary"
                          variant="ghost"
                          size="sm"
                          ariaLabel={"ตรวจสอบ " + record.targetName}
                          aria-pressed={selectedRowId === record.id}
                          on:click={() => selectRow(record)}
                        >
                          {record.targetName}
                        </Button>
                        {#if record.partial}<em>ข้อมูลบางส่วน</em>{/if}
                      </div>
                    </td>
                    <td><span class="systems-mono">{record.address}</span></td>
                    <td>
                      <div class="systems-detail-cell">
                        <span>{record.finding !== "—" ? record.finding : record.detail}</span>
                        {#if record.transportWarning}<small>{record.transportWarning}</small>{/if}
                      </div>
                    </td>

                  {:else}
                    <td><Badge tone={statusTone(record)} className={"systems-status-badge systems-status-" + record.status.toLowerCase()}>{statusLabelTh(record.status)}</Badge></td>
                    <td class="systems-sticky-identity">
                      <div class="systems-identity-cell">
                        <Button
                          className="systems-table-primary"
                          variant="ghost"
                          size="sm"
                          ariaLabel={"ตรวจสอบ " + record.targetName}
                          aria-pressed={selectedRowId === record.id}
                          on:click={() => selectRow(record)}
                        >
                          {record.targetName}
                        </Button>
                        {#if record.partial}<em>ข้อมูลบางส่วน</em>{/if}
                      </div>
                    </td>
                    <td><span class="systems-mono">{record.address}</span></td>
                    <td>
                      <div class="systems-detail-cell">
                        <span>{record.finding !== "—" ? record.finding : record.detail}</span>
                        {#if record.transportWarning}<small>{record.transportWarning}</small>{/if}
                      </div>
                    </td>
                  {/if}
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </div>

    {#if selectedRow}
      {@const inspector = selectedRow}
      <!-- svelte-ignore a11y-click-events-have-key-events -->
      <!-- svelte-ignore a11y-no-static-element-interactions -->
      <div use:viewportLayer class="systems-inspector-backdrop" on:click={clearSelection}></div>
      <aside use:viewportLayer class="systems-inspector systems-inspector-drawer" id="systems-result-inspector" aria-label={suite.label + " รายละเอียดผลลัพธ์"} aria-live="polite">
        <div class="systems-inspector-heading">
          <div>
            <div class="systems-kicker">รายละเอียดผลลัพธ์</div>
            <h3>{displaySystemTargetName(inspector)}</h3>
            <p>{suite.label} · {inspector.address}</p>
          </div>
          <Button className="systems-inspector-clear" variant="ghost" size="icon" ariaLabel="ล้างผลลัพธ์ที่เลือก" on:click={clearSelection}>
            <X size={15} aria-hidden="true" />
          </Button>
        </div>
        <div class="systems-inspector-status">
          <Badge tone={statusTone(inspector)}>{inspector.hardware ? hardwareStatusText(inspector.status) : statusLabelTh(inspector.status)}</Badge>
          <span>{inspector.detail}</span>
        </div>
        {#if !inspector.hardware && findingMeasurement(inspector.findingContext)}
          <div class="systems-inspector-measurement" role="status"><strong>{findingMeasurement(inspector.findingContext)}</strong></div>
        {/if}
        {#if !inspector.hardware}<div class="systems-inspector-guidance" role="note"><span>ขั้นตอนถัดไป</span><strong>{findingGuidance(inspector.checkerKey, inspector.findingCode, inspector.status)}</strong></div>{/if}
        {#if inspector.transportWarning}
          <div class="systems-inspector-warning" role="status">{inspector.transportWarning}</div>
        {/if}
        {#if inspector.partial && !inspector.hardware}
          <div class="systems-inspector-note" role="status">ข้อมูลบางส่วน: ตรวจสอบรายละเอียดด้านล่างก่อนใช้งานผลลัพธ์นี้</div>
        {/if}
        <dl class="systems-inspector-facts">
          <div><dt>เสร็จเมื่อ</dt><dd class="systems-mono">{inspector.completedAt}</dd></div>
          <div><dt>ระยะเวลา</dt><dd>{inspector.duration}</dd></div>
          {#if !inspector.hardware}<div><dt>ข้อค้นพบ</dt><dd>{inspector.finding}</dd></div>{/if}
        </dl>
        {#if inspector.hardware}
          <HardwareOverview overview={inspector.hardware} />
          <details class="systems-inspector-section">
            <summary>ข้อมูลทางเทคนิค (สำหรับผู้ดูแล)</summary>
            <ResultDetails details={inspector.details} />
          </details>
        {:else}
        {#if showFullDetails && getSystemInspectorEntries(inspector).length > 0}
          <div class="systems-inspector-section">
            <h4>ฟิลด์ของชุดตรวจ</h4>
            <dl class="systems-inspector-list">
              {#each getSystemInspectorEntries(inspector) as detail (detail.label)}
                <div><dt>{detail.label}</dt><dd>{detail.value}</dd></div>
              {/each}
            </dl>
          </div>
        {/if}
        <Button variant="outline" size="sm" aria-expanded={showFullDetails} on:click={() => showFullDetails = !showFullDetails}>{showFullDetails ? "แสดงเฉพาะปัญหา" : "ดูข้อมูลทั้งหมด"}</Button>
        {#if inspector.details.length > 0}
          <div class="systems-inspector-section">
            {#if showFullDetails}
              <ResultDetails details={inspector.details} />
            {:else if inspector.details.some((item) => /(^|\.)(findings?|findingcontext)(?:\.|\[|$)/i.test(item.path))}
              <ResultDetails details={inspector.details.filter((item) => /(^|\.)(findings?|findingcontext)(?:\.|\[|$)/i.test(item.path))} />
            {:else}
              <p class="systems-no-findings">ไม่มีข้อค้นพบเพิ่มเติม</p>
            {/if}
          </div>
        {/if}
        {/if}
        <div class="systems-inspector-actions">
          <Button size="sm" disabled={running} on:click={() => onRunTarget?.(inspector.targetID)}>
            <Play size={13} aria-hidden="true" />
            ตรวจเป้าหมาย
          </Button>
          <Button variant="outline" size="sm" disabled={running} on:click={() => onTestConnection?.(inspector.targetID)}>
            <TestTube2 size={13} aria-hidden="true" />
           ทดสอบการเชื่อมต่อ
          </Button>
        </div>
      </aside>
    {/if}
  </div>
</section>
</div>

<style>
  .systems-workspace {
    --systems-surface: #17191b;
    --systems-surface-raised: #1d2023;
    --systems-surface-deep: #111315;
    --systems-border: var(--console-border, #303438);
    --systems-border-soft: var(--console-border-soft, #272b2f);
    --systems-text: var(--console-text, #f1f3f4);
    --systems-text-2: var(--console-text-2, #c8cdd1);
    --systems-muted: var(--console-muted, #899198);
    display: grid;
    gap: 10px;
    margin-bottom: 12px;
    padding: 14px;
    border: 1px solid var(--systems-border);
    border-top: 2px solid var(--systems-suite-accent);
    border-radius: 12px;
    background: var(--systems-surface);
    color: var(--systems-text);
    box-shadow: var(--console-shadow, 0 16px 36px rgba(0, 0, 0, 0.2));
  }

  .systems-heading,
  .systems-heading-actions,
  .systems-toolbar,
  .systems-inspector-heading,
  .systems-inspector-status,
  .systems-inspector-actions {
    display: flex;
    align-items: center;
    gap: 12px;
  }

  .systems-heading {
    display: flex;
    align-items: center;
    justify-content: space-between;
    width: 100%;
    gap: 16px;
  }

  .systems-heading-left {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  .systems-heading-actions {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-left: auto;
  }

  .systems-context-chip {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    min-height: 27px;
    padding: 0 8px;
    border: 1px solid color-mix(in srgb, var(--systems-context-accent) 48%, var(--systems-border));
    border-radius: 999px;
    background: color-mix(in srgb, var(--systems-context-accent) 10%, transparent);
    color: var(--systems-text-2);
    font-size: 11px;
    font-weight: 650;
    white-space: nowrap;
  }

  .systems-context-chip :global(svg) {
    color: var(--systems-context-accent);
    flex-shrink: 0;
  }

  :global(.ui-button.systems-suite-pill svg) {
    color: var(--systems-tab-accent);
    flex-shrink: 0;
  }

  .systems-state-bar {
    display: flex;
    align-items: center;
    min-width: 0;
    gap: 8px;
    min-height: 30px;
    padding: 0 10px;
    border: 1px solid var(--systems-border-soft);
    border-radius: 7px;
    background: var(--systems-surface-deep);
    color: var(--systems-muted);
    font-size: 11px;
  }

  .systems-state-bar strong {
    color: var(--systems-text-2);
    font-size: 11px;
  }

  .systems-state-bar span:last-child {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .systems-state-critical {
    border-color: color-mix(in srgb, var(--health-critical) 40%, var(--systems-border-soft));
  }

  :global(.systems-state-critical .systems-state-icon) {
    color: var(--health-critical);
  }

  .systems-progress { display: grid; gap: 8px; padding: 10px 11px; border: 1px solid color-mix(in srgb, var(--console-info, #becbd0) 32%, var(--systems-border-soft)); border-radius: 7px; background: color-mix(in srgb, var(--console-info, #becbd0) 5%, var(--systems-surface-deep)); }
  .systems-progress-copy { display: flex; align-items: baseline; flex-wrap: wrap; gap: 9px; color: var(--systems-text-2); font-size: 11px; }
  .systems-progress-copy strong { color: var(--systems-text); font-size: 15px; }
  .systems-progress-muted { color: var(--systems-muted); }
  .systems-progress-active { display: grid; gap: 4px; color: var(--systems-muted); font-size: 10px; }
  .systems-progress-active span { display: flex; align-items: center; gap: 6px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .systems-progress-active i { width: 6px; height: 6px; flex: 0 0 auto; border-radius: 50%; background: var(--console-info, #becbd0); box-shadow: 0 0 0 3px color-mix(in srgb, var(--console-info, #becbd0) 16%, transparent); }
  .systems-progress-active strong { color: var(--systems-text-2); }

  :global(.systems-spin) {
    animation: systems-spin 1s linear infinite;
  }

  @keyframes systems-spin {
    to { transform: rotate(360deg); }
  }

  .systems-suite-picker {
    display: flex;
    flex-wrap: nowrap;
    overflow-x: auto;
    min-width: 0;
    gap: 5px;
    padding-bottom: 2px;
    scrollbar-width: none;
  }
  .systems-suite-picker::-webkit-scrollbar {
    display: none;
  }

  :global(.ui-button.systems-suite-pill) {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    min-height: 28px;
    padding: 3px 9px;
    border: 1px solid transparent;
    border-bottom: 2px solid transparent;
    border-radius: 99px;
    background: var(--systems-surface-deep);
    color: var(--systems-muted);
    white-space: nowrap;
    flex-shrink: 0;
  }

  :global(.ui-button.systems-suite-pill:hover),
  :global(.ui-button.systems-suite-pill:focus-visible) {
    background: color-mix(in srgb, var(--systems-tab-accent) 15%, var(--systems-surface-deep));
    color: var(--systems-text-2);
  }

  :global(.ui-button.systems-suite-pill-active) {
    border-bottom: 2px solid var(--systems-tab-accent);
    background: color-mix(in srgb, var(--systems-tab-accent) 11%, var(--systems-surface-deep));
    color: var(--systems-text);
  }

  .systems-toolbar {
    flex-wrap: wrap;
    justify-content: flex-start;
  }

  .systems-search,
  .systems-filter {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
    color: var(--systems-muted);
  }

  .systems-search {
    flex: 1 1 240px;
  }

  .systems-filter {
    flex: 0 1 170px;
  }

  :global(.ui-input.systems-search-input),
  .systems-filter :global(.ui-select) {
    min-width: 0;
    height: 28px;
    border-color: var(--systems-border);
    background: var(--systems-surface-deep);
  }

  .systems-result-count {
    margin-left: auto;
    color: var(--systems-muted);
    font-size: 11px;
    white-space: nowrap;
  }

  :global(.ui-button.systems-jump-button) {
    display: none;
  }

  .systems-layout {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-items: start;
    gap: 10px;
    min-width: 0;
  }

  .systems-results {
    display: grid;
    min-width: 0;
    gap: 10px;
  }

  .systems-state-panel {
    display: grid;
    justify-items: center;
    gap: 7px;
    min-height: 96px;
    align-content: center;
    padding: 14px 12px;
    border: 1px dashed var(--systems-border);
    border-radius: 8px;
    background: var(--systems-surface-deep);
    color: var(--systems-muted);
    text-align: center;
  }

  :global(.systems-state-panel svg) {
    color: var(--systems-suite-accent);
  }

  .systems-state-panel strong {
    color: var(--systems-text-2);
    font-size: 13px;
  }

  .systems-state-panel span {
    max-width: 520px;
    font-size: 11px;
    line-height: 1.45;
  }

  :global(.systems-state-panel-error svg) {
    color: var(--health-critical);
  }

  .systems-table-shell {
    min-width: 0;
    overflow: auto;
    scroll-padding: 8px;
    border: 1px solid var(--systems-border-soft);
    border-radius: 8px;
    background: var(--systems-surface-deep);
    outline: none;
  }

  .systems-compact-table-shell { overflow: hidden; }

  .systems-table-shell:focus-visible {
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--systems-suite-accent) 50%, transparent);
  }

  .systems-table {
    width: 100%;
    min-width: 760px;
    border-collapse: separate;
    border-spacing: 0;
    color: var(--systems-text-2);
    font-size: 10px;
  }

  .systems-compact-table {
    min-width: 0;
    table-layout: fixed;
    font-size: 9px;
  }

  .systems-compact-table th,
  .systems-compact-table td {
    height: auto;
    min-height: 30px;
    padding: 4px 5px;
    overflow: hidden;
    overflow-wrap: anywhere;
    text-overflow: clip;
    white-space: normal;
    line-height: 1.25;
  }

  .systems-compact-table th { font-size: 8px; letter-spacing: 0.03em; }

  .systems-compact-table .systems-sticky-identity {
    position: static;
    max-width: none;
  }

  .systems-ad-table-shell { overflow-x: auto; }
  .systems-ad-table { min-width: 1100px; table-layout: auto; }

  .systems-compact-table .systems-mono,
  .systems-compact-table .systems-identity-cell {
    min-width: 0;
    overflow: hidden;
    overflow-wrap: anywhere;
    text-overflow: clip;
    white-space: normal;
  }

  .systems-compact-table :global(.ui-button.systems-table-primary) {
    max-width: 100%;
    overflow: hidden;
    overflow-wrap: anywhere;
    font-size: 9px;
    white-space: normal;
  }

  .systems-compact-table :global(.ui-badge.systems-status-badge) { max-width: 100%; padding: 2px 4px; font-size: 8px; white-space: normal; }

  .systems-compact-finding {
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .systems-no-findings {
    margin: 0;
    color: var(--systems-muted);
    font-size: 10px;
  }

  .systems-table th,
  .systems-table td {
    height: 36px;
    padding: 5px 8px;
    border-bottom: 1px solid var(--systems-border-soft);
    text-align: left;
    vertical-align: middle;
    white-space: nowrap;
  }

  .systems-table th {
    position: sticky;
    top: 0;
    z-index: 2;
    height: 32px;
    background: #171a1d;
    color: var(--systems-muted);
    font-size: 10px;
    font-weight: 750;
    letter-spacing: 0.09em;
    text-transform: uppercase;
  }

  /* Keep suite tables compact after the shared table defaults are applied. */
  .systems-compact-table th,
  .systems-compact-table td {
    height: auto;
    min-height: 30px;
    padding: 4px 5px;
    overflow: hidden;
    overflow-wrap: anywhere;
    text-overflow: clip;
    white-space: normal;
    line-height: 1.25;
  }

  .systems-compact-table th {
    height: auto;
    font-size: 8px;
    letter-spacing: 0.03em;
  }

  .systems-ad-table th,
  .systems-ad-table td {
    white-space: nowrap;
    overflow-wrap: normal;
  }

  .systems-table tbody tr:last-child td {
    border-bottom: 0;
  }

  .systems-table tbody tr {
    transition: background 0.14s ease;
  }

  .systems-table tbody tr:hover,
  .systems-table tbody tr.selected {
    background: color-mix(in srgb, var(--systems-suite-accent) 7%, transparent);
  }

  .systems-table th.systems-sticky-identity,
  .systems-table td.systems-sticky-identity {
    min-width: 120px;
    max-width: 220px;
  }

  :global(.ui-button.systems-table-sort) {
    display: inline-flex;
    min-height: 0;
    gap: 4px;
    padding: 0;
    border: 0;
    background: transparent;
    color: inherit;
    font-size: inherit;
    font-weight: inherit;
    letter-spacing: inherit;
    text-transform: inherit;
  }

  :global(.ui-button.systems-table-sort:hover) {
    color: var(--systems-text);
  }

  .systems-identity-cell,
  .systems-detail-cell {
    display: grid;
    min-width: 0;
    gap: 1px;
  }

  .systems-inline-meta { color: var(--systems-muted); font-size: 9px; line-height: 1.2; }

  .systems-detail-cell small {
    overflow: hidden;
    max-width: 200px;
    color: var(--systems-muted);
    font-size: 10px;
    font-style: normal;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  :global(.ui-button.systems-table-primary) {
    justify-content: flex-start;
    min-width: 0;
    max-width: 205px;
    min-height: 0;
    overflow: hidden;
    padding: 0;
    border: 0;
    background: transparent;
    color: var(--systems-text);
    font-size: 11px;
    font-weight: 700;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  :global(.ui-button.systems-table-primary:hover),
  :global(.ui-button.systems-table-primary[aria-pressed="true"]) {
    color: var(--systems-suite-accent);
  }

  .systems-mono {
    color: #b3c3cc;
    font-family: ui-monospace, SFMono-Regular, Consolas, monospace;
    font-size: 10px;
  }

  .systems-metric-available {
    font-family: ui-monospace, SFMono-Regular, Consolas, monospace;
    font-size: 11px;
    font-weight: 700;
    color: #34d399;
  }

  .systems-metric-warn {
    color: var(--health-warning) !important;
    font-weight: 700;
  }

  .systems-pill-chip {
    display: inline-flex;
    align-items: center;
    padding: 2px 7px;
    border-radius: 4px;
    font-size: 10px;
    font-weight: 600;
    border: 1px solid var(--systems-border-soft);
    background: var(--systems-surface-muted, rgba(255, 255, 255, 0.03));
    color: var(--systems-muted);
  }

  .systems-pill-ok {
    border-color: color-mix(in srgb, var(--health-ok) 40%, transparent);
    color: var(--health-ok);
    background: color-mix(in srgb, var(--health-ok) 10%, transparent);
  }

  .systems-pill-fail {
    border-color: color-mix(in srgb, var(--health-critical) 40%, transparent);
    color: var(--health-critical);
    background: color-mix(in srgb, var(--health-critical) 10%, transparent);
  }

  .systems-detail-cell small {
    color: var(--health-warning);
  }

  :global(.ui-badge.systems-status-badge) {
    font-size: 10px;
    letter-spacing: 0.03em;
  }

  .systems-inspector-backdrop {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.5);
    z-index: 40;
  }

  .systems-inspector-drawer {
    position: fixed;
    top: 0;
    right: 0;
    bottom: 0;
    width: 680px;
    max-width: 100vw;
    z-index: 50;
    display: grid;
    align-content: start;
    gap: 13px;
    overflow: auto;
    padding: 20px;
    border-left: 1px solid var(--systems-border);
    background: var(--systems-surface-raised, #1d2023);
    box-shadow: 0 0 40px rgba(0, 0, 0, 0.5);
    transform: translateX(0);
    animation: slideIn 0.25s cubic-bezier(0.4, 0, 0.2, 1);
  }

  @keyframes slideIn {
    from { transform: translateX(100%); }
    to { transform: translateX(0); }
  }

  .systems-inspector-heading {
    align-items: flex-start;
    justify-content: space-between;
    padding-bottom: 11px;
    border-bottom: 1px solid var(--systems-border-soft);
  }

  .systems-inspector-heading h3 {
    max-width: 245px;
    margin: 5px 0 0;
    overflow: hidden;
    color: var(--systems-text);
    font-size: 16px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .systems-inspector-heading p {
    margin: 4px 0 0;
    color: var(--systems-muted);
    font-size: 10px;
  }

  :global(.ui-button.systems-inspector-clear) {
    min-width: 28px;
    min-height: 28px;
    padding: 0;
  }

  .systems-inspector-status {
    align-items: flex-start;
    color: var(--systems-text-2);
    font-size: 11px;
    line-height: 1.4;
  }

  .systems-inspector-status > span {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .systems-inspector-measurement,
  .systems-inspector-guidance {
    display: grid;
    gap: 3px;
    padding: 8px 9px;
    border: 1px solid color-mix(in srgb, var(--systems-suite-accent) 38%, var(--systems-border-soft));
    border-radius: 6px;
    background: color-mix(in srgb, var(--systems-suite-accent) 7%, transparent);
    color: var(--systems-text-2);
    font-size: 11px;
    line-height: 1.4;
  }

  .systems-inspector-guidance { border-color: var(--systems-border-soft); background: var(--systems-surface-deep); }
  .systems-inspector-guidance span { color: var(--systems-muted); font-size: 10px; }
  .systems-inspector-guidance strong { font-weight: 500; }

  .systems-inspector-warning,
  .systems-inspector-note {
    padding: 8px 9px;
    border: 1px solid rgba(239, 199, 103, 0.32);
    border-radius: 6px;
    background: rgba(239, 199, 103, 0.08);
    color: var(--health-warning);
    font-size: 10px;
    line-height: 1.4;
  }

  .systems-inspector-note {
    border-color: color-mix(in srgb, var(--systems-suite-accent) 38%, var(--systems-border-soft));
    background: color-mix(in srgb, var(--systems-suite-accent) 7%, transparent);
    color: var(--systems-text-2);
  }

  .systems-inspector-facts,
  .systems-inspector-list {
    display: grid;
    gap: 7px;
    margin: 0;
  }

  .systems-inspector-facts {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }

  .systems-inspector-facts > div,
  .systems-inspector-list > div {
    min-width: 0;
  }

  .systems-inspector-facts dt,
  .systems-inspector-list dt {
    color: var(--systems-muted);
    font-size: 10px;
    letter-spacing: 0.03em;
    text-transform: uppercase;
  }

  .systems-inspector-facts dd,
  .systems-inspector-list dd {
    margin: 3px 0 0;
    overflow-wrap: anywhere;
    color: var(--systems-text-2);
    font-size: 10px;
    line-height: 1.35;
  }

  :global(.ui-button.systems-evidence-toggle) { width: max-content; min-height: 26px; padding: 0 4px; color: var(--systems-muted); font-size: 10px; }

  .systems-inspector-section {
    display: grid;
    gap: 7px;
    padding-top: 11px;
    border-top: 1px solid var(--systems-border-soft);
  }

  .systems-inspector-section h4 {
    margin: 0;
    color: var(--systems-text);
    font-size: 11px;
  }

  .systems-inspector-list > div {
    display: grid;
    grid-template-columns: minmax(90px, 0.7fr) minmax(0, 1.3fr);
    gap: 8px;
    padding-bottom: 5px;
    border-bottom: 1px solid color-mix(in srgb, var(--systems-border-soft) 70%, transparent);
  }

  .systems-inspector-list dd {
    margin: 0;
    text-align: right;
  }

  .systems-inspector-actions {
    flex-wrap: wrap;
    padding-top: 2px;
  }

  @container app-content (max-width: 1240px) {
    .systems-layout {
      grid-template-columns: minmax(0, 1fr);
    }
  }

  @container app-content (max-width: 860px) {
    .systems-heading {
      flex-direction: column;
    }

    .systems-heading-actions {
      width: 100%;
      justify-content: flex-start;
    }

    .systems-workspace { padding: 11px; gap: 8px; }
    .systems-table { font-size: 9px; }
    .systems-table th, .systems-table td { height: 32px; padding: 4px 6px; }
    .systems-table th { font-size: 8px; letter-spacing: 0.04em; }
    .systems-compact-table { font-size: 8px; }
    .systems-compact-table th, .systems-compact-table td { min-height: 28px; padding: 3px 3px; }
    .systems-compact-table th { font-size: 7px; letter-spacing: 0.02em; }
    .systems-compact-table :global(.ui-button.systems-table-primary),
    .systems-compact-table .systems-mono { font-size: 8px; }
    .systems-compact-table :global(.ui-badge.systems-status-badge) { padding: 2px 3px; font-size: 7px; }
    .systems-heading-actions :global(.ui-button) { min-height: 25px; padding-inline: 7px; font-size: 9px; }
    .systems-context-chip { min-height: 24px; gap: 5px; padding-inline: 7px; font-size: 9px; }
    :global(.ui-button.systems-suite-pill) { min-height: 25px; padding: 2px 7px; font-size: 9px; }
    :global(.ui-input.systems-search-input), .systems-filter :global(.ui-select) { height: 25px; font-size: 9px; }
  }

  @container app-content (max-width: 560px) {
    .systems-workspace {
      padding: 9px;
    }

    .systems-result-count {
      width: 100%;
      margin-left: 0;
    }

    .systems-filter {
      flex: 1 1 150px;
    }

    .systems-inspector-facts {
      grid-template-columns: 1fr;
    }

    .systems-heading-left { align-items: flex-start; flex-direction: column; gap: 5px; }
    .systems-heading-actions { gap: 5px; }
    .systems-heading-actions :global(.ui-button) { min-height: 24px; padding-inline: 6px; font-size: 8px; }
    .systems-suite-picker { gap: 3px; }
    :global(.ui-button.systems-suite-pill) { min-height: 23px; padding: 1px 6px; font-size: 8px; }
    .systems-state-panel { min-height: 76px; padding: 10px 8px; }
    .systems-state-panel strong { font-size: 11px; }
    .systems-state-panel span { font-size: 9px; }
    .systems-result-count { font-size: 9px; }
    .systems-table { min-width: 680px; font-size: 8px; }
    .systems-compact-table { min-width: 0; font-size: 7px; }
    .systems-table th, .systems-table td { height: 29px; padding: 3px 5px; }
    .systems-table th { font-size: 7px; }
    .systems-compact-table th, .systems-compact-table td { min-height: 25px; padding: 2px 1px; }
    .systems-compact-table th { font-size: 6px; letter-spacing: 0; }
    .systems-compact-table :global(.ui-button.systems-table-primary),
    .systems-compact-table .systems-mono { font-size: 7px; }
    .systems-compact-table :global(.ui-badge.systems-status-badge) { padding: 1px 2px; font-size: 6px; }
    :global(.ui-button.systems-table-primary) { font-size: 8px; }
    .systems-mono { font-size: 8px; }
    .systems-inspector-drawer { padding: 13px; }
    .systems-inspector-actions :global(.ui-button) { min-height: 25px; padding-inline: 7px; font-size: 9px; }
  }

  .systems-oracle-table-shell { overflow: hidden; }

  .systems-oracle-table {
    width: 100%;
    table-layout: fixed;
  }

  .systems-oracle-table th:nth-child(1) { width: 8%; }
  .systems-oracle-table th:nth-child(2) { width: 12%; }
  .systems-oracle-table th:nth-child(3) { width: 11%; }
  .systems-oracle-table th:nth-child(4) { width: 7%; }
  .systems-oracle-table th:nth-child(5) { width: 10%; }
  .systems-oracle-table th:nth-child(6) { width: 13%; }
  .systems-oracle-table th:nth-child(7) { width: 6%; }
  .systems-oracle-table th:nth-child(8) { width: 8%; }
  .systems-oracle-table th:nth-child(9) { width: 14%; }
  .systems-oracle-table th:nth-child(10) { width: 11%; }
  .systems-oracle-table .systems-mono,
  .systems-oracle-table .systems-identity-cell,
  .systems-oracle-table .systems-detail-cell { min-width: 0; overflow: hidden; overflow-wrap: anywhere; text-overflow: clip; white-space: normal; }
  .systems-oracle-table :global(.ui-button.systems-oracle-target) {
    max-width: 100%;
    overflow: hidden;
    overflow-wrap: anywhere;
    font-size: inherit;
    line-height: 1.2;
    text-align: left;
    white-space: normal;
  }
  .systems-oracle-table .systems-oracle-finding { overflow-wrap: anywhere; }
  .systems-oracle-table .systems-pill-chip { max-width: 100%; padding: 1px 3px; overflow-wrap: anywhere; white-space: normal; }
  .systems-oracle-table .systems-oracle-max-warning { color: var(--health-warning); font-weight: 750; }

  .systems-hardware-table-shell { overflow: hidden; }
  .systems-hardware-table { width: 100%; table-layout: fixed; }
  .systems-hardware-table th:nth-child(1) { width: 8%; }
  .systems-hardware-table th:nth-child(2) { width: 14%; }
  .systems-hardware-table th:nth-child(3) { width: 18%; }
  .systems-hardware-table th:nth-child(4) { width: 17%; }
  .systems-hardware-table th:nth-child(5) { width: 13%; }
  .systems-hardware-table th:nth-child(6) { width: 20%; }
  .systems-hardware-table th:nth-child(7) { width: 10%; }
</style>
