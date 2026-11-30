<script lang="ts">
  import HardwareOverview from "../../systems/HardwareOverview.svelte";
  import { hardwareOverview } from "../../systems/hardware-overview";
	import { hardwareCoverageDetails } from "../../systems/hardware-evidence";
  import { tick } from "svelte";
  import ResultDetails from "../../systems/ResultDetails.svelte";
  import { flattenDisplayDetails } from "../../systems/common";
  import { hasMemoryEvidence } from "../../systems/workspace-view";
  import { Clock3, Eye, Search, LoaderCircle } from "@lucide/svelte";
  import { Alert, Badge, Button, Input, RetryAlert, ScrollArea, Select } from "../../lib/components/ui";
  import { healthStatusTone } from "../../ui/status";
  import { statusLabelTh } from "../../ui/locale";
  import { formatRelativeTime } from "../../ui/format";
  import type { HistoryRow } from "../../operations/operations";
  import type { HistoryDateOption } from "../history-view";
  import type { PersistedResult } from "./types";

  export let history: HistoryRow[] = [];
  export let filteredHistory: HistoryRow[] = [];
  export let historyDateOptions: HistoryDateOption[] = [];
  export let historyDateFilter = "";
  export let historySelectionRequired = true;
  export let historySearch = "";
  export let historyStatusFilter = "ALL";
  export let exportingRun = "";
  export let selectedHistory: HistoryRow | null = null;
  export let historyDrawerOpen = false;
  export let selectedHistoryResults: PersistedResult[] = [];
  export let historyDetailsLoading = "";
  export let historyDetailsErrorByRun: Record<string, string> = {};
  export let historyRowHasTransportRisk: (row: HistoryRow) => boolean = () => false;
  export let resultHasTransportRisk: (result: Pick<PersistedResult, "targetID" | "transportWarning">) => boolean = () => false;
  export let resultTransportWarning: (result: Pick<PersistedResult, "targetID" | "transportWarning">) => string = () => "";
  export let normalizeStatus: (status: string) => string = (status) => status;
  export let onOpenHistoryDetails: ((row: HistoryRow, trigger: EventTarget | null) => void) | undefined;
  export let onCloseHistoryDetails: (() => void) | undefined;
  export let onDownloadRun: ((row: HistoryRow, format: "json" | "html") => void) | undefined;
  export let onRetryDetails: ((row: HistoryRow) => void) | undefined;

  let historyDrawerCloseButton: HTMLButtonElement | null = null;
  let historyDrawerDialog: HTMLDivElement | null = null;
  let focusedHistoryRun = "";

  $: visibleHistory = filteredHistory;
  $: historySummary = {
    total: filteredHistory.length,
    healthy: filteredHistory.filter((row) => normalizeStatus(row.overallStatus) === "OK").length,
    attention: filteredHistory.filter((row) => normalizeStatus(row.overallStatus) !== "OK").length,
    targets: filteredHistory.reduce((total, row) => total + row.targetCount, 0),
  };

  $: if (!historyDrawerOpen) focusedHistoryRun = "";
  $: if (historyDrawerOpen && selectedHistory && focusedHistoryRun !== selectedHistory.runID) {
    focusedHistoryRun = selectedHistory.runID;
    void focusHistoryDrawer();
  }

  async function focusHistoryDrawer() {
    await tick();
    historyDrawerCloseButton?.focus();
  }

  function handleDrawerKeydown(event: KeyboardEvent) {
    if (event.key === "Escape") {
      event.preventDefault();
      onCloseHistoryDetails?.();
      return;
    }
    if (event.key !== "Tab") return;
    const focusable = Array.from(historyDrawerDialog?.querySelectorAll<HTMLElement>("button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex='-1'])") ?? []).filter((element) => element.offsetParent !== null);
    if (focusable.length === 0) return;
    const currentIndex = focusable.indexOf(document.activeElement as HTMLElement);
    if (event.shiftKey && (currentIndex <= 0 || currentIndex === -1)) {
      event.preventDefault();
      focusable[focusable.length - 1].focus();
    } else if (!event.shiftKey && (currentIndex === focusable.length - 1 || currentIndex === -1)) {
      event.preventDefault();
      focusable[0].focus();
    }
  }

  function formatTimestamp(value?: string): string {
    if (!value) return "—";
    const timestamp = Date.parse(value);
    if (!Number.isFinite(timestamp)) return value;
    return new Intl.DateTimeFormat("th-TH-u-ca-gregory", { dateStyle: "medium", timeStyle: "short" }).format(timestamp);
  }

  function formatDuration(durationMillis: number): string {
    if (durationMillis < 1000) return `${durationMillis} ms`;
    if (durationMillis < 60000) return `${(durationMillis / 1000).toFixed(1)} s`;
    const minutes = Math.floor(durationMillis / 60000);
    const seconds = Math.round((durationMillis % 60000) / 1000);
    return `${minutes}m ${seconds}s`;
  }

  function scopeLabel(scope: HistoryRow["scope"]): string {
    if (scope === "ALL") return "ทุก Target";
    if (scope === "CHECKER") return "ชุดตรวจสุขภาพ";
    return "Target";
  }

</script>

<section class="secondary-page history-page">

  {#if !historySelectionRequired || historyDateFilter}
  <div class="page-summary-strip" aria-label="สรุปประวัติการตรวจ">
    <div class="page-summary-cell"><span>{historySelectionRequired ? "รายการในวันที่เลือก" : "รายการทั้งหมด"}</span><strong>{historySummary.total}</strong><small>{historySelectionRequired ? "ผลตรวจของวันที่เลือก" : "บันทึกไว้ในเครื่อง"}</small></div>
    <div class="page-summary-cell"><span>การตรวจที่ปกติ</span><strong>{historySummary.healthy}</strong><small>สถานะรวมเป็น OK</small></div>
    <div class="page-summary-cell"><span>ต้องตรวจสอบ</span><strong>{historySummary.attention}</strong><small>เฝ้าระวัง วิกฤต หรือไม่ทราบ</small></div>
    <div class="page-summary-cell"><span>Target ที่ตรวจ</span><strong>{historySummary.targets}</strong><small>จากการตรวจที่บันทึกไว้</small></div>
  </div>
  {/if}

  <section class="panel history-panel" aria-labelledby="history-table-title">
    <div class="history-toolbar-row">
      <div class="toolbar-title">
        <h3 id="history-table-title">การตรวจตอนเช้าที่เสร็จสิ้น</h3>
      </div>
      <div class="history-toolbar" role="group" aria-label="ตัวกรองประวัติการตรวจ">
        <label class="history-filter history-date-filter">
          <span class="sr-only">เลือกวันที่เพื่อดูผลย้อนหลัง</span>
          <Select aria-label="เลือกวันที่เพื่อดูผลย้อนหลัง" bind:value={historyDateFilter}>
            <option value="">เลือกวันที่…</option>
            {#each historyDateOptions as option}
              <option value={option.value}>{option.label}</option>
            {/each}
          </Select>
        </label>
        <label class="history-filter">
          <span class="sr-only">ค้นหาประวัติ</span>
          <Search size={13} aria-hidden="true" />
          <Input type="search" className="history-filter-input" placeholder="ค้นหาการตรวจ Target หรือชุดตรวจ" aria-label="ค้นหาประวัติ" bind:value={historySearch} />
        </label>
        <label class="history-filter history-status-filter">
          <span class="sr-only">กรองประวัติตามสถานะ</span>
          <Select aria-label="กรองประวัติตามสถานะ" bind:value={historyStatusFilter}>
            <option value="ALL">ทุกสถานะ</option>
            <option value="OK">ปกติ</option>
            <option value="WARNING">เฝ้าระวัง</option>
            <option value="CRITICAL">วิกฤต</option>
            <option value="UNKNOWN">ไม่ทราบสถานะ</option>
          </Select>
        </label>
      </div>
    </div>

    {#if history.length === 0}
      <Alert tone="info" title="ยังไม่มีผลการตรวจที่เสร็จสิ้น">ผลการตรวจตอนเช้าจะแสดงที่นี่</Alert>
    {:else if historySelectionRequired && !historyDateFilter}
      <Alert tone="info" title="เลือกวันที่เพื่อดูผลย้อนหลัง">มีผลตรวจ {history.length} รอบใน {historyDateOptions.length} วัน เลือกวันที่ที่ต้องการเพื่อเปิดดูข้อมูลเก่า</Alert>
    {:else if filteredHistory.length === 0}
      <Alert tone="info" title="ไม่พบผลการตรวจตามตัวกรอง">ไม่มีผลการตรวจที่ตรงกับตัวกรองปัจจุบัน</Alert>
    {:else}
      <div class="history-table-frame" role="region" aria-label="รายการผลการตรวจ">
        <ScrollArea className="history-scroll">
          <table class="standard-table history-table">
            <caption class="sr-only">รายการผลการตรวจที่แก้ไขย้อนหลังไม่ได้</caption>
            <thead>
              <tr><th>การตรวจ</th><th>เสร็จสิ้น</th><th>ขอบเขต</th><th>ผลลัพธ์</th><th>สถานะ</th><th>ระยะเวลา</th><th><span class="sr-only">การทำงาน</span></th></tr>
            </thead>
            <tbody>
              {#each visibleHistory as row}
                <tr>
                  <td class="history-run-cell">
                    <div class="history-run-id"><span class="history-row-marker" aria-hidden="true"></span><strong>{row.runID}</strong></div>
                    {#if historyRowHasTransportRisk(row)}<span class="transport-risk-badge" data-testid={`history-transport-risk-${row.runID}`} role="status"><span aria-hidden="true">⚠</span> คำเตือนการเชื่อมต่อ</span>{/if}
                  </td>
                  <td><time datetime={row.completedAt ?? row.startedAt ?? undefined} title={formatTimestamp(row.completedAt ?? row.startedAt)}>{formatRelativeTime(row.completedAt ?? row.startedAt)}</time></td>
                  <td>{scopeLabel(row.scope)}<small>{row.targetCount} Target</small></td>
                  <td><strong>{row.resultCount}</strong><small>ผลลัพธ์ · วิกฤต {row.counts.critical} · เฝ้าระวัง {row.counts.warning}</small></td>
                  <td><Badge tone={healthStatusTone(row.overallStatus)} className={`status-chip ${normalizeStatus(row.overallStatus)}`}>{statusLabelTh(row.overallStatus)}</Badge></td>
                  <td title={`${row.durationMillis} ms`}>{formatDuration(row.durationMillis)}</td>
                  <td class="table-actions history-actions">
                    <Button variant="outline" size="sm" title={`ดูรายละเอียด ${row.runID}`} on:click={(event) => onOpenHistoryDetails?.(row, event.currentTarget)}><Eye size={13} aria-hidden="true" /> ดูรายละเอียด</Button>
                    <Button variant="outline" size="sm" title={`ส่งออก ${row.runID} เป็น JSON`} disabled={exportingRun !== ""} on:click={() => onDownloadRun?.(row, "json")}>{exportingRun === `${row.runID}:json` ? "กำลังส่งออก…" : "JSON"}</Button>
                    <Button variant="outline" size="sm" title={`ส่งออก ${row.runID} เป็น HTML`} disabled={exportingRun !== ""} on:click={() => onDownloadRun?.(row, "html")}>{exportingRun === `${row.runID}:html` ? "กำลังส่งออก…" : "HTML"}</Button>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </ScrollArea>
      </div>
    {/if}
  </section>
</section>

{#if historyDrawerOpen && selectedHistory}
  <div class="drawer-backdrop" role="presentation" on:click={() => onCloseHistoryDetails?.()}>
    <div bind:this={historyDrawerDialog} class="details-drawer history-detail-drawer" role="dialog" aria-modal="true" aria-labelledby="history-drawer-title" tabindex="-1" on:click|stopPropagation on:keydown={handleDrawerKeydown}>
      <div class="drawer-heading">
        <div><div class="eyebrow">ผลการตรวจที่บันทึกไว้</div><h2 id="history-drawer-title">{selectedHistory.runID}</h2><p class="muted">รายละเอียดจากข้อมูลในเครื่อง</p></div>
        <Button variant="outline" size="sm" bind:buttonRef={historyDrawerCloseButton} ariaLabel="ปิดรายละเอียดผลการตรวจ" on:click={() => onCloseHistoryDetails?.()}>ปิด</Button>
      </div>
      <div class="drawer-summary"><Badge tone={healthStatusTone(selectedHistory.overallStatus)} className={`status-chip ${normalizeStatus(selectedHistory.overallStatus)}`}>{statusLabelTh(selectedHistory.overallStatus)}</Badge><span class="muted">{scopeLabel(selectedHistory.scope)} · {selectedHistory.resultCount} ผลลัพธ์</span></div>
      <div class="history-detail-summary" aria-label="Run snapshot summary">
        <div><span>เสร็จสิ้น</span><strong title={formatTimestamp(selectedHistory.completedAt ?? selectedHistory.startedAt)}>{formatRelativeTime(selectedHistory.completedAt ?? selectedHistory.startedAt)}</strong></div>
        <div><span>Target</span><strong>{selectedHistory.targetCount}</strong></div>
        <div><span>ระยะเวลา</span><strong>{formatDuration(selectedHistory.durationMillis)}</strong></div>
      </div>
      {#if selectedHistoryResults.some((result) => resultHasTransportRisk(result))}<div class="transport-risk-panel" data-testid="report-transport-warnings" role="note"><strong>รายงานนี้มีข้อยกเว้นการเชื่อมต่อ</strong><span>ตรวจสอบ Target ที่ทำเครื่องหมายก่อนใช้อ้างอิงผลลัพธ์</span></div>{/if}
      {#if historyDetailsLoading === selectedHistory.runID}
        <div class="panel-empty" aria-busy="true"><LoaderCircle class="activity-spinner" size={20} aria-hidden="true" /><p>กำลังโหลดรายละเอียดผลลัพธ์ที่บันทึกไว้…</p></div>
      {:else}
        {#if historyDetailsErrorByRun[selectedHistory.runID]}<RetryAlert tone="warning" title="โหลดรายละเอียดผลตรวจไม่สำเร็จ" onRetry={() => onRetryDetails?.(selectedHistory!)}>ไม่สามารถโหลดรายละเอียดที่บันทึกไว้ จะแสดงเฉพาะสรุปที่เก็บไว้</RetryAlert>{/if}
        {#if selectedHistoryResults.length === 0}
          <Alert tone="info" title="ไม่มีรายละเอียดผลลัพธ์ที่บันทึกไว้">ผลการตรวจนี้ไม่มีรายละเอียดที่ปลอดภัยสำหรับแสดง</Alert>
        {:else}
          <ScrollArea className="history-scroll history-detail-scroll">
            <div class="drawer-results">
              {#each selectedHistoryResults as result}
                <article class="drawer-result">
                  <div>
                    <div class="drawer-result-heading"><strong>{result.targetName}</strong><Badge tone={healthStatusTone(result.status)} className={`status-chip ${normalizeStatus(result.status)}`}>{statusLabelTh(result.status)}</Badge></div>
                    {#if resultHasTransportRisk(result)}<span class="transport-risk-badge" data-testid={`report-transport-risk-${result.targetID}`} role="status"><span aria-hidden="true">⚠</span> {resultTransportWarning(result)}</span>{/if}
                      {#if result.checkerKey === "hardware.management"}
                        {@const overview = hardwareOverview(result)}
                        <p>{overview.headline}</p>
                        <HardwareOverview {overview} />
                        <details><summary>ข้อมูลทางเทคนิค (สำหรับผู้ดูแล)</summary>
                          <ResultDetails details={flattenDisplayDetails({ ...hardwareCoverageDetails(result), findings: result.findings, measurements: result.measurements, evidence: result.evidence })} />
                        </details>
                      {:else}
                      <span>{result.checkerKey}{result.collectionMethod ? ` · ${result.collectionMethod}` : ""}</span>
                      <small>{result.summary}</small>
                    <ResultDetails details={flattenDisplayDetails({ ...hardwareCoverageDetails(result), findings: result.findings, measurements: result.checkerKey === "server.memory" && !hasMemoryEvidence(result.measurements) ? [] : result.measurements, evidence: result.evidence })} />
                      {/if}
                  </div>
                </article>
              {/each}
            </div>
          </ScrollArea>
        {/if}
      {/if}
      <p class="drawer-footnote">หน้านี้แสดงเฉพาะผลการตรวจที่บันทึกไว้ ไม่มีการ acknowledge หรือเพิ่มข้อมูลตัวอย่าง</p>
    </div>
  </div>
{/if}

<style>
  .secondary-page { display: grid; gap: 14px; }
  .page-summary-strip { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 1px; overflow: hidden; border: 1px solid var(--console-border); border-radius: var(--radius-console-md); background: var(--console-border); }
  .page-summary-cell { display: grid; gap: 4px; min-height: 78px; padding: 13px 15px; background: var(--console-surface); }
  .page-summary-cell span, .page-summary-cell small { color: var(--console-muted); font-size: 10px; }
  .page-summary-cell strong { color: var(--console-text); font-size: 20px; font-weight: 600; line-height: 1; }
  .history-panel { display: grid; gap: 10px; }
  .history-toolbar-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding-bottom: 10px; border-bottom: 1px solid var(--console-border-soft); }
  .toolbar-title { display: grid; gap: 4px; min-width: 0; }
  .toolbar-title h3 { font-size: 14px; font-weight: 600; }
  .history-toolbar { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
  .history-filter { display: flex; align-items: center; gap: 6px; min-height: 30px; min-width: 220px; padding: 0 7px; border: 1px solid var(--console-border); border-radius: 7px; background: #111213; color: var(--console-muted); }
  .history-filter :global(.ui-input) { min-width: 0; min-height: 28px; border: 0; background: transparent; font-size: 10px; }
  .history-status-filter { min-width: 148px; padding: 0; }
  .history-status-filter :global(.ui-select) { width: 100%; min-height: 30px; border: 0; background: transparent; }
  .history-date-filter { min-width: 190px; padding: 0; }
  .history-date-filter :global(.ui-select) { width: 100%; min-height: 30px; border: 0; background: transparent; }
  .history-table-frame { min-width: 0; overflow: hidden; border: 1px solid var(--console-border-soft); border-radius: 8px; background: #111213; }
  .history-table { min-width: 860px; }
  .history-table th, .history-table td { padding-block: 6px; }
  .history-table td { vertical-align: middle; }
  .history-run-cell { min-width: 145px; }
  .history-run-id { display: flex; align-items: center; gap: 8px; }
  .history-row-marker { width: 6px; height: 6px; flex: 0 0 auto; border-radius: 50%; background: var(--console-primary-strong); box-shadow: 0 0 0 3px rgba(101, 195, 233, .12); }
  .history-table td small { white-space: nowrap; }
  .history-actions { min-width: 215px !important; }
  .history-actions :global(.ui-button) { gap: 5px; }
  .history-detail-drawer { gap: 14px; }
  .drawer-heading { align-items: flex-start; }
  .drawer-heading h2 { margin-top: 5px; }
  .drawer-heading p { margin-top: 4px; }
  .history-detail-summary { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 7px; }
  .history-detail-summary > div { display: grid; gap: 4px; min-width: 0; padding: 9px 10px; border: 1px solid var(--console-border-soft); border-radius: 6px; background: #151719; }
  .history-detail-summary span { color: var(--console-muted); font-size: 10px; }
  .history-detail-summary strong { overflow-wrap: anywhere; color: var(--console-text-2); font-size: 11px; font-weight: 500; }
  :global(.history-detail-scroll) { min-height: 0; }
  .drawer-result-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; }
  .drawer-result-heading :global(.ui-badge) { flex: 0 0 auto; }
  .history-page .sr-only { position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px; overflow: hidden; clip: rect(0, 0, 0, 0); white-space: nowrap; border: 0; }
  @container app-content (max-width: 1240px) {
    .history-toolbar-row { align-items: stretch; flex-direction: column; gap: 8px; padding-bottom: 8px; }
    .page-summary-strip { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .history-toolbar { display: grid; width: 100%; grid-template-columns: minmax(150px, .8fr) minmax(180px, 1.4fr) minmax(125px, .7fr); }
    .history-filter { min-width: 0; min-height: 28px; }
    .history-status-filter, .history-date-filter { min-width: 0; }
  }
  @container app-content (max-width: 900px) {
    .history-toolbar { grid-template-columns: minmax(130px, .8fr) minmax(150px, 1.3fr) minmax(110px, .7fr); }
    .history-status-filter :global(.ui-select), .history-date-filter :global(.ui-select) { min-height: 26px; font-size: 9px; }
  }
  @container app-content (max-width: 680px) {
    .history-toolbar { grid-template-columns: 1fr; }
    .history-filter { width: 100%; }
    .history-table { min-width: 760px; }
    .history-run-cell { min-width: 120px; }
    .history-actions { min-width: 180px !important; }
  }
  @container app-content (max-width: 560px) {
    .history-table { min-width: 700px; }
    .history-actions { min-width: 165px !important; }
  }
</style>
