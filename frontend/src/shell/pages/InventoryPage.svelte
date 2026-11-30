<script lang="ts">
  import { createTable, FlexRender, tableFeatures, type ColumnDef } from "@tanstack/svelte-table";
  import { ChevronDown, Database, PackageOpen, Search } from "@lucide/svelte";
  import { Alert, Badge, Button, Input, RetryAlert, ScrollArea, Select, Skeleton } from "../../lib/components/ui";
  import { healthStatusTone } from "../../ui/status";
  import { statusLabelTh } from "../../ui/locale";
  import type { PersistedResult } from "./types";

  export let inventoryLoading = false;
  export let inventoryError = "";
  export let onRetry: () => void | Promise<void> = () => undefined;
  export let inventoryResults: PersistedResult[] = [];
  export let checkerName: (key: string) => string = (key) => key;
  export let normalizeStatus: (status: string) => string = (status) => status;
  export let formatDetailValue: (value: unknown) => string = (value) => String(value);
  export let resultHasTransportRisk: (result: Pick<PersistedResult, "targetID" | "transportWarning">) => boolean = () => false;
  export let resultTransportWarning: (result: Pick<PersistedResult, "targetID" | "transportWarning">) => string = () => "";

  let inventorySearch = "";
  let inventoryStatusFilter = "ALL";
  let expandedDetails = new Set<string>();

  function toggleDetails(targetID: string) {
    const next = new Set(expandedDetails);
    if (next.has(targetID)) next.delete(targetID);
    else next.add(targetID);
    expandedDetails = next;
  }

  $: filteredInventoryResults = inventoryResults.filter((result) => {
    const statusMatches = inventoryStatusFilter === "ALL" || normalizeStatus(result.status) === inventoryStatusFilter;
    const needle = inventorySearch.trim().toLowerCase();
    if (!needle) return statusMatches;
    const detailText = [
      result.targetName,
      checkerName(result.checkerKey),
      result.summary,
      ...result.measurements.map((measurement) => `${measurement.name ?? ""} ${formatDetailValue(measurement.value)}`),
      ...result.evidence.map((evidence) => `${evidence.label ?? ""} ${evidence.value ?? ""}`),
    ].join(" ").toLowerCase();
    return statusMatches && detailText.includes(needle);
  });

  $: inventorySummary = {
    records: inventoryResults.length,
    targets: new Set(inventoryResults.map((result) => result.targetID)).size,
    healthy: inventoryResults.filter((result) => result.status === "OK").length,
    attention: inventoryResults.filter((result) => result.status !== "OK").length,
  };

  const inventoryTableFeatures = tableFeatures({});
  const inventoryColumns: ColumnDef<typeof inventoryTableFeatures, PersistedResult>[] = [
    { accessorKey: "targetName", header: "Target" },
    { accessorKey: "checkerKey", header: "ชุดตรวจสุขภาพ" },
    { accessorKey: "status", header: "สถานะ" },
    { accessorKey: "summary", header: "สรุป" },
    { id: "details", header: "ค่าที่วัด / หลักฐาน" },
  ];
  const inventoryTable = createTable({
    features: inventoryTableFeatures,
    columns: inventoryColumns,
    get data() {
      return filteredInventoryResults ?? [];
    },
  });
  $: inventoryTable.setOptions((previous) => ({ ...previous, data: filteredInventoryResults ?? [] }));

</script>

<section class="secondary-page inventory-page">

  <div class="inventory-summary-strip" aria-label="สรุปรายการตรวจสอบ">
    <div class="inventory-summary-cell"><span>Target</span><strong>{inventorySummary.targets}</strong><small>ที่มีผลลัพธ์บันทึกไว้</small></div>
    <div class="inventory-summary-cell"><span>รายการทั้งหมด</span><strong>{inventorySummary.records}</strong><small>ผลลัพธ์ล่าสุดต่อ Target</small></div>
    <div class="inventory-summary-cell"><span>ปกติ</span><strong style="color: var(--health-ok);">{inventorySummary.healthy}</strong><small>สถานะพร้อมใช้งาน</small></div>
    <div class="inventory-summary-cell"><span>ต้องตรวจสอบ</span><strong style="color: var(--health-warning);">{inventorySummary.attention}</strong><small>เฝ้าระวังหรือวิกฤต</small></div>
  </div>

  <section class="panel inventory-panel" aria-labelledby="inventory-table-title">
    <div class="inventory-toolbar-row">
      <div class="inventory-toolbar-title"><h3 id="inventory-table-title">รายละเอียดที่เก็บล่าสุด</h3></div>
      <div class="inventory-toolbar" role="group" aria-label="ตัวกรองรายการตรวจสอบ">
        <label class="inventory-filter">
          <span class="sr-only">ค้นหารายการตรวจสอบ</span>
          <Search size={13} aria-hidden="true" />
          <Input type="search" placeholder="ค้นหา Target ชุดตรวจ หรือหลักฐาน" aria-label="ค้นหารายการตรวจสอบ" bind:value={inventorySearch} />
        </label>
        <label class="inventory-status-filter">
          <span class="sr-only">กรองรายการตรวจสอบตามสถานะ</span>
          <Select aria-label="กรองรายการตรวจสอบตามสถานะ" bind:value={inventoryStatusFilter}>
            <option value="ALL">ทุกสถานะ</option>
            <option value="OK">ปกติ</option>
            <option value="WARNING">เฝ้าระวัง</option>
            <option value="CRITICAL">วิกฤต</option>
            <option value="UNKNOWN">ไม่ทราบสถานะ</option>
          </Select>
        </label>
      </div>
    </div>

    {#if inventoryError}
      <RetryAlert title="โหลดรายการตรวจสอบไม่สำเร็จ" onRetry={onRetry}>{inventoryError}</RetryAlert>
    {:else if inventoryLoading}
      <div class="panel-empty inventory-loading" aria-busy="true"><Skeleton className="loading-skeleton" /><p>กำลังโหลดรายการที่บันทึกไว้…</p></div>
    {:else if inventoryResults.length === 0}
      <Alert tone="info" title="ยังไม่มีข้อมูลรายการตรวจสอบ">เริ่ม Health Checker ที่บันทึกค่าหรือหลักฐานเพื่อแสดงข้อมูลหน้านี้</Alert>
    {:else if filteredInventoryResults.length === 0}
      <Alert tone="info" title="ไม่พบรายการตามตัวกรอง">ไม่มีข้อมูลรายการที่บันทึกไว้ตรงกับตัวกรองปัจจุบัน</Alert>
    {:else}
      <div class="inventory-table-frame" role="region" aria-label="ผลรายการตรวจสอบที่บันทึกไว้">
        <ScrollArea className="inventory-scroll">
          <table class="standard-table inventory-table">
            <caption class="sr-only">ค่าที่วัดและหลักฐานล่าสุดแยกตาม Target</caption>
            <thead>{#each inventoryTable.getHeaderGroups() as group (group.id)}<tr>{#each group.headers as header (header.id)}<th><FlexRender {header} /></th>{/each}</tr>{/each}</thead>
            <tbody>
              {#each inventoryTable.getRowModel().rows as row (row.id)}
                {@const result = row.original}
                {@const normalized = normalizeStatus(result.status)}
                {@const detailCount = result.measurements.length + result.evidence.length}
                <tr>
                  <td class="inventory-target-cell">
                    <strong>{result.targetName}</strong>
                    {#if resultHasTransportRisk(result)}<span class="transport-risk-badge" data-testid={`inventory-transport-risk-${result.targetID}`} role="status"><span aria-hidden="true">⚠</span> {resultTransportWarning(result)}</span>{/if}
                  </td>
                  <td>{checkerName(result.checkerKey)}{#if result.partial}<small><Badge tone="warning">ผลลัพธ์บางส่วน</Badge></small>{/if}</td>
                  <td><Badge tone={healthStatusTone(result.status)} className={`status-chip ${normalized}`} aria-label={`${statusLabelTh(result.status)} สถานะ`}>{statusLabelTh(result.status)}</Badge></td>
                  <td class="inventory-summary-cell-text">{result.summary}</td>
                  <td class="inventory-details-cell">
                    {#if detailCount > 0}
                      <div class="inventory-detail-count"><Database size={13} aria-hidden="true" /><strong>{detailCount}</strong> ฟิลด์ที่เก็บได้</div>
                      <div class="inventory-detail">
                        <Button
                          variant="ghost"
                          size="sm"
                          className="inventory-disclosure"
                          aria-expanded={expandedDetails.has(result.targetID)}
                          aria-controls={`inventory-detail-${result.targetID}`}
                          on:click={() => toggleDetails(result.targetID)}
                        >
                          <ChevronDown size={13} aria-hidden="true" class={expandedDetails.has(result.targetID) ? "expanded" : ""} />
                          {expandedDetails.has(result.targetID) ? "ซ่อนค่าที่วัดและหลักฐาน" : "ดูค่าที่วัดและหลักฐาน"}
                        </Button>
                        {#if expandedDetails.has(result.targetID)}
                        <div id={`inventory-detail-${result.targetID}`} class="inventory-detail-body">
                          {#if result.measurements.length > 0}<div><span>ค่าที่วัด</span>{#each result.measurements as measurement}<p>{measurement.name ?? "ค่าที่วัด"}: {formatDetailValue(measurement.value)}{measurement.unit ? ` ${measurement.unit}` : ""}</p>{/each}</div>{/if}
                          {#if result.evidence.length > 0}<div><span>หลักฐาน</span>{#each result.evidence as evidence}<p>{evidence.label ?? "หลักฐาน"}: {evidence.value ?? "—"}</p>{/each}</div>{/if}
                        </div>
                        {/if}
                      </div>
                    {:else}
                      <span class="inventory-no-detail">ไม่มีค่าที่วัดหรือหลักฐาน</span>
                    {/if}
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

<style>
  .secondary-page { display: grid; gap: 14px; }
  .inventory-summary-strip { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 1px; overflow: hidden; border: 1px solid var(--console-border); border-radius: var(--radius-console-md); background: var(--console-border); }
  .inventory-summary-cell { display: grid; gap: 4px; min-height: 78px; padding: 13px 15px; background: var(--console-surface); }
  .inventory-summary-cell span, .inventory-summary-cell small { color: var(--console-muted); font-size: 10px; }
  .inventory-summary-cell strong { color: var(--console-text); font-size: 20px; font-weight: 600; line-height: 1; }
  .inventory-panel { display: grid; gap: 10px; }
  .inventory-toolbar-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding-bottom: 10px; border-bottom: 1px solid var(--console-border-soft); }
  .inventory-toolbar-title { display: grid; gap: 4px; min-width: 0; }
  .inventory-toolbar-title h3 { font-size: 14px; font-weight: 600; }
  .inventory-toolbar { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
  .inventory-filter { display: flex; align-items: center; gap: 6px; min-height: 30px; min-width: 235px; padding: 0 7px; border: 1px solid var(--console-border); border-radius: 7px; background: #111213; color: var(--console-muted); }
  .inventory-filter :global(.ui-input) { min-width: 0; min-height: 28px; border: 0; background: transparent; font-size: 10px; }
  .inventory-status-filter { min-width: 148px; }
  .inventory-status-filter :global(.ui-select) { width: 100%; min-height: 32px; }
  .inventory-table-frame { min-width: 0; overflow: hidden; border: 1px solid var(--console-border-soft); border-radius: 8px; background: #111213; }
  .inventory-table { min-width: 820px; }
  .inventory-table th, .inventory-table td { padding-block: 6px; }
  .inventory-table td { vertical-align: top; }
  .inventory-target-cell { min-width: 150px; }
  .inventory-target-cell strong { display: block; }
  .inventory-target-cell .transport-risk-badge { margin-top: 6px; }
  .inventory-summary-cell-text { min-width: 210px; max-width: 340px; line-height: 1.45; }
  .inventory-details-cell { min-width: 260px; }
  .inventory-detail-count { display: flex; align-items: center; gap: 5px; color: var(--console-text-2); font-size: 11px; }
  .inventory-detail-count :global(svg) { color: var(--console-primary-strong); }
  .inventory-detail { display: grid; gap: 7px; margin-top: 7px; color: var(--console-text-2); font-size: 11px; }
  :global(.ui-button.inventory-disclosure) { width: max-content; min-height: 26px; padding: 0 4px; color: var(--console-muted); font-size: 10px; }
  :global(.ui-button.inventory-disclosure:hover), :global(.ui-button.inventory-disclosure:focus-visible) { color: var(--console-text); }
  :global(.ui-button.inventory-disclosure svg) { transition: transform .15s ease; }
  :global(.ui-button.inventory-disclosure svg.expanded) { transform: rotate(180deg); }
  .inventory-detail-body { display: grid; gap: 8px; margin-top: 8px; padding: 8px 9px; border: 1px solid var(--console-border-soft); border-radius: 6px; background: #151719; }
  .inventory-detail-body > div { display: grid; gap: 3px; }
  .inventory-detail-body span { color: var(--console-muted); font-size: 10px; text-transform: uppercase; letter-spacing: .06em; }
  .inventory-detail-body p { color: var(--console-text-2); line-height: 1.4; }
  .inventory-no-detail { color: var(--console-muted); font-size: 11px; }
  .inventory-loading { min-height: 160px; }
  .inventory-page .sr-only { position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px; overflow: hidden; clip: rect(0, 0, 0, 0); white-space: nowrap; border: 0; }
  @container app-content (max-width: 1240px) {
    .inventory-toolbar-row { align-items: stretch; flex-direction: column; gap: 8px; padding-bottom: 8px; }
    .inventory-summary-strip { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .inventory-toolbar { display: grid; width: 100%; grid-template-columns: minmax(180px, 1fr) minmax(130px, .5fr); }
    .inventory-filter { min-width: 0; min-height: 28px; }
    .inventory-status-filter { min-width: 0; }
  }
  @container app-content (max-width: 680px) {
    .inventory-toolbar { grid-template-columns: 1fr; }
  }
  @container app-content (max-width: 560px) {
    .inventory-table { min-width: 720px; }
    .inventory-target-cell { min-width: 120px; }
    .inventory-summary-cell-text { min-width: 160px; }
    .inventory-details-cell { min-width: 210px; }
  }
</style>
