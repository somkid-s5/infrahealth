<script lang="ts">
  import { AlertTriangle, CircleAlert, Clock3, ExternalLink, Play, Settings2 } from "@lucide/svelte";
  import { Alert, Badge, Button, ScrollArea } from "../../lib/components/ui";
  import { healthStatusTone } from "../../ui/status";
  import { statusLabelTh } from "../../ui/locale";
  import { formatRelativeTime } from "../../ui/format";
  import { findingGuidance, findingMeasurement } from "../../ui/finding";
  import type { ActiveIssue } from "../../operations/operations";

  export let issues: ActiveIssue[] = [];
  export let hasSessionResults = false;
  export let checkerName: (key: string) => string = (key) => key;
  export let normalizeStatus: (status: string) => string = (status) => status;
  export let running = false;
  export let onOpenIssue: (issue: ActiveIssue) => void = () => undefined;
  export let onRunIssue: (issue: ActiveIssue) => void = () => undefined;
  export let onEditTarget: (issue: ActiveIssue) => void = () => undefined;

  $: issueSummary = {
    total: issues.length,
    critical: issues.filter((issue) => normalizeStatus(issue.status) === "CRITICAL").length,
    warning: issues.filter((issue) => normalizeStatus(issue.status) === "WARNING").length,
    unknown: issues.filter((issue) => normalizeStatus(issue.status) === "UNKNOWN").length,
  };

  function issueAlertTone(): "info" | "warning" | "critical" {
    if (issueSummary.critical > 0) return "critical";
    if (issueSummary.warning > 0 || issueSummary.unknown > 0) return "warning";
    return "info";
  }

  function issueAlertTitle(): string {
    if (issueSummary.critical > 0) return `มีประเด็นวิกฤต ${issueSummary.critical} รายการที่ต้องตรวจสอบ`;
    if (issueSummary.warning > 0) return `มีประเด็นที่ต้องตรวจสอบ ${issueSummary.total} รายการ`;
    return `มีประเด็นที่ต้องตรวจสอบ ${issueSummary.total} รายการ`;
  }

  function formatTimestamp(value?: string): string {
    if (!value) return "ไม่มีข้อมูลเวลา";
    const timestamp = Date.parse(value);
    if (!Number.isFinite(timestamp)) return value;
    return new Intl.DateTimeFormat("th-TH-u-ca-gregory", { dateStyle: "medium", timeStyle: "short" }).format(timestamp);
  }
</script>

<section class="secondary-page issues-page">

  {#if hasSessionResults}
  <div class="issue-summary-strip" aria-label="สรุปประเด็นที่ต้องตรวจสอบ">
    <div class="issue-summary-cell issue-summary-critical"><span>วิกฤต</span><strong>{issueSummary.critical}</strong><small>ควรตรวจสอบทันที</small></div>
    <div class="issue-summary-cell issue-summary-warning"><span>เฝ้าระวัง</span><strong>{issueSummary.warning}</strong><small>มีความเสี่ยงหรือต้องติดตาม</small></div>
    <div class="issue-summary-cell issue-summary-unknown"><span>ไม่ทราบสถานะ</span><strong>{issueSummary.unknown}</strong><small>ข้อมูลหรือความสามารถไม่ครบ</small></div>
  </div>
  {/if}

  {#if issues.length === 0}
    <section class="panel issue-panel" aria-labelledby="issues-list-title">
      {#if hasSessionResults}
        <div class="issue-panel-heading"><div><h3 id="issues-list-title">ไม่พบประเด็นที่ต้องติดตาม</h3></div></div>
        <Alert tone="info" title="ไม่พบประเด็นที่ต้องตรวจสอบ">ระบบสุขภาพทำงานปกติ ไม่พบข้อผิดพลาดจากการตรวจรอบนี้</Alert>
      {:else}
        <div class="issue-panel-heading"><div><h3 id="issues-list-title">ยังไม่มีผลตรวจในรอบนี้</h3></div></div>
        <Alert tone="info" title="กด Run เพื่อเริ่มตรวจ">เมื่อการตรวจเสร็จ ประเด็นที่พบจะแสดงที่นี่</Alert>
      {/if}
    </section>
  {:else}
    <Alert tone={issueAlertTone()} title={issueAlertTitle()}>
      พบ {issueSummary.total} ประเด็นที่ต้องได้รับการตรวจสอบหรือแก้ไขตามรายการด้านล่าง
    </Alert>
    <section class="panel issue-panel" aria-labelledby="issues-list-title">
      <div class="issue-panel-heading">
        <div><h3 id="issues-list-title">ผลลัพธ์ล่าสุดที่ต้องตรวจสอบ</h3></div>
        <span class="muted">{issueSummary.total} ผลลัพธ์</span>
      </div>
          <div role="region" aria-label="ประเด็นที่กำลังเกิดขึ้น">
          <ScrollArea className="issue-scroll">
          <div class="issue-list" role="list" aria-label="ประเด็นโครงสร้างพื้นฐานที่กำลังเกิดขึ้น">
            {#each issues as issue, index}
              {@const normalized = normalizeStatus(issue.status)}
              <article class={`issue-card issue-${normalized}`} role="listitem" aria-labelledby={`issue-title-${index}`} data-status={normalized}>
                <div class="issue-card-marker" aria-hidden="true"><AlertTriangle size={15} strokeWidth={1.8} /></div>
                <div class="issue-card-body">
                  <div class="issue-card-heading">
                    <div class="issue-target"><strong id={`issue-title-${index}`}>{issue.targetName}</strong><span>{checkerName(issue.checkerKey)}</span></div>
                    <Badge tone={healthStatusTone(issue.status)} className={`status-chip ${normalized}`} aria-label={`${statusLabelTh(issue.status)} สถานะ`}>{statusLabelTh(issue.status)}</Badge>
                  </div>
                  <p class="issue-summary">{issue.summary}</p>
                  {#if issue.finding}<div class="issue-finding"><span>ข้อค้นพบ</span><strong>{issue.finding}</strong></div>{/if}
                  <div class="issue-card-meta">
                    <span><Clock3 size={12} aria-hidden="true" /> <time datetime={issue.occurredAt ?? undefined} title={formatTimestamp(issue.occurredAt)}>{formatRelativeTime(issue.occurredAt)}</time></span>
                    {#if issue.partial}<Badge tone="warning">ผลลัพธ์บางส่วน</Badge>{/if}
                  </div>
                  {#if findingMeasurement(issue.findingContext)}
                    <div class="issue-measurement"><span>ข้อมูลเชิงปริมาณ</span><strong>{findingMeasurement(issue.findingContext)}</strong></div>
                  {/if}
                  <div class="issue-guidance"><span>ขั้นตอนถัดไป</span><strong>{findingGuidance(issue.checkerKey, issue.findingCode, issue.status)}</strong></div>
                  <div class="issue-actions" aria-label={`การทำงานต่อสำหรับ ${issue.targetName}`}>
                    <Button size="sm" on:click={() => onOpenIssue(issue)}><ExternalLink size={13} aria-hidden="true" /> ดูในระบบ</Button>
                    <Button variant="outline" size="sm" disabled={running} on:click={() => onRunIssue(issue)}><Play size={13} aria-hidden="true" /> {running ? "กำลังตรวจ…" : "ตรวจอีกครั้ง"}</Button>
                    <Button variant="ghost" size="sm" on:click={() => onEditTarget(issue)}><Settings2 size={13} aria-hidden="true" /> แก้ไขการตั้งค่า</Button>
                  </div>
                </div>
              </article>
            {/each}
          </div>
        </ScrollArea>
      </div>
    </section>
  {/if}
</section>

<style>
  .secondary-page { display: grid; gap: 14px; }
  .issue-summary-strip { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 1px; overflow: hidden; border: 1px solid var(--console-border); border-radius: var(--radius-console-md); background: var(--console-border); }
  .issue-summary-cell { display: grid; gap: 4px; min-height: 78px; padding: 13px 15px; border-top: 2px solid transparent; background: var(--console-surface); }
  .issue-summary-cell span, .issue-summary-cell small { color: var(--console-muted); font-size: 10px; }
  .issue-summary-cell strong { color: var(--console-text); font-size: 20px; font-weight: 600; line-height: 1; }
  .issue-summary-critical { border-top-color: var(--health-critical); }
  .issue-summary-warning { border-top-color: var(--health-warning); }
  .issue-summary-unknown { border-top-color: var(--health-unknown); }
  .issue-panel { display: grid; gap: 14px; }
  .issue-panel-heading { display: flex; align-items: flex-end; justify-content: space-between; gap: 12px; padding-bottom: 14px; border-bottom: 1px solid var(--console-border-soft); }
  .issue-panel-heading h3 { margin-top: 4px; font-size: 15px; font-weight: 600; }
  .issue-scroll { min-width: 0; }
  .issue-list { display: grid; gap: 8px; }
  .issue-card { display: grid; grid-template-columns: 30px minmax(0, 1fr); gap: 10px; padding: 13px 14px; border: 1px solid var(--console-border-soft); border-left: 3px solid var(--console-border); border-radius: 8px; background: #171819; }
  .issue-card.issue-CRITICAL { border-left-color: var(--health-critical); }
  .issue-card.issue-WARNING { border-left-color: var(--health-warning); }
  .issue-card.issue-UNKNOWN { border-left-color: var(--health-unknown); }
  .issue-card-marker { display: grid; width: 28px; height: 28px; place-items: center; border: 1px solid var(--console-border); border-radius: 7px; color: var(--console-muted); background: var(--console-surface-2); }
  .issue-CRITICAL .issue-card-marker { border-color: color-mix(in srgb, var(--health-critical) 42%, transparent); color: var(--health-critical); }
  .issue-WARNING .issue-card-marker { border-color: color-mix(in srgb, var(--health-warning) 42%, transparent); color: var(--health-warning); }
  .issue-UNKNOWN .issue-card-marker { border-color: color-mix(in srgb, var(--health-unknown) 42%, transparent); color: var(--health-unknown); }
  .issue-card-body { display: grid; gap: 8px; min-width: 0; }
  .issue-card-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; }
  .issue-target { display: grid; gap: 3px; min-width: 0; }
  .issue-target strong { overflow-wrap: anywhere; color: var(--console-text); font-size: 13px; }
  .issue-target span { color: var(--console-muted); font-size: 11px; }
  .issue-summary { color: var(--console-text-2); font-size: 12px; line-height: 1.45; }
  .issue-finding { display: grid; gap: 3px; padding: 8px 9px; border: 1px solid var(--console-border-soft); border-radius: 6px; background: #151719; }
  .issue-finding span { color: var(--console-muted); font-size: 10px; text-transform: uppercase; letter-spacing: .06em; }
  .issue-finding strong { color: var(--console-text-2); font-size: 11px; font-weight: 500; line-height: 1.45; }
  .issue-card-meta { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; color: var(--console-muted); font-size: 10px; }
  .issue-card-meta > span { display: inline-flex; align-items: center; gap: 4px; }
  .issue-measurement, .issue-guidance { display: grid; gap: 3px; padding: 8px 9px; border: 1px solid var(--console-border-soft); border-radius: 6px; background: #151719; }
  .issue-guidance { border-color: color-mix(in srgb, var(--console-primary-strong) 35%, var(--console-border-soft)); background: color-mix(in srgb, var(--console-primary) 5%, #151719); }
  .issue-measurement span, .issue-guidance span { color: var(--console-muted); font-size: 10px; }
  .issue-measurement strong, .issue-guidance strong { color: var(--console-text-2); font-size: 11px; font-weight: 500; line-height: 1.45; }
  .issue-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 7px; padding-top: 2px; }
  @container app-content (max-width: 900px) {
    .secondary-page-heading { align-items: stretch; flex-direction: column; }
    .issue-card-heading, .issue-panel-heading { align-items: stretch; flex-direction: column; }
  }
</style>
