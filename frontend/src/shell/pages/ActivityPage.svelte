<script lang="ts">
  import { Activity as ActivityIcon, Clock3, ExternalLink, PlayCircle, Server } from "@lucide/svelte";
  import { Alert, Badge, Button, ScrollArea } from "../../lib/components/ui";
  import { activityDetailTh, activityLabelTh } from "../../ui/locale";
  import { formatRelativeTime } from "../../ui/format";
  import type { ActivityEvent } from "../../operations/operations";

  export let activity: ActivityEvent[] = [];
  export let onOpenRun: (runID: string) => void = () => undefined;
  export let onOpenTarget: (targetID: string) => void = () => undefined;

  $: activitySummary = {
    total: activity.length,
    runEvents: activity.filter((event) => Boolean(event.runID)).length,
  };

  function formatKind(kind: string): string {
    const labels: Record<string, string> = {
      "run.completed": "การตรวจเสร็จสิ้น",
      "configuration.saved": "บันทึกการตั้งค่า",
      "fingerprint.confirmed": "ยืนยัน SSH fingerprint",
      "report.exported": "ส่งออกรายงาน",
      "connection.tested": "ทดสอบการเชื่อมต่อ",
    };
    return labels[kind] ?? "เหตุการณ์ในเครื่อง";
  }

  function formatTimestamp(value: string): string {
    const timestamp = Date.parse(value);
    if (!Number.isFinite(timestamp)) return value;
    return new Intl.DateTimeFormat("th-TH-u-ca-gregory", { dateStyle: "medium", timeStyle: "short" }).format(timestamp);
  }
</script>

<section class="secondary-page activity-page">

  <div class="activity-summary-strip" aria-label="สรุปกิจกรรม">
    <div class="activity-summary-cell"><span>เหตุการณ์ที่บันทึก</span><strong>{activitySummary.total}</strong><small>เก็บไว้ในเครื่องนี้</small></div>
    <div class="activity-summary-cell"><span>เหตุการณ์จากการตรวจ</span><strong>{activitySummary.runEvents}</strong><small>เชื่อมโยงกับการตรวจตอนเช้า</small></div>
  </div>

  <section class="panel activity-panel" aria-labelledby="activity-timeline-title">
    <div class="activity-panel-heading">
      <div><h3 id="activity-timeline-title">กิจกรรมล่าสุดในเครื่อง</h3></div>
      <span class="muted">เหตุการณ์ใหม่สุดอยู่ด้านบน</span>
    </div>
    {#if activity.length === 0}
      <Alert tone="info" title="ยังไม่มีกิจกรรมในเครื่อง">การเปลี่ยนแปลงการตั้งค่าและการตรวจที่เริ่มโดยผู้ปฏิบัติงานจะแสดงที่นี่</Alert>
    {:else}
      <div role="region" aria-label="เหตุการณ์กิจกรรม">
        <ScrollArea className="activity-scroll">
          <ol class="activity-timeline" aria-label="เหตุการณ์กิจกรรม">
            {#each activity as event, index}
              <li class="activity-timeline-item">
                <div class="activity-rail" aria-hidden="true"><span class="activity-marker">{#if event.runID}<PlayCircle size={12} strokeWidth={1.9} />{:else}<Clock3 size={12} strokeWidth={1.9} />{/if}</span>{#if index < activity.length - 1}<span class="activity-line"></span>{/if}</div>
                <article class="activity-event-card" aria-labelledby={`activity-event-${index}`}>
                  <header class="activity-event-heading">
                    <div>
                      <Badge tone={event.runID ? "info" : "neutral"}>{formatKind(event.kind)}</Badge>
                      <h4 id={`activity-event-${index}`}>{activityLabelTh(event.title)}</h4>
                    </div>
                    <time datetime={event.at} title={formatTimestamp(event.at)}>{formatRelativeTime(event.at)}</time>
                  </header>
                  <p class="activity-event-detail">{event.detail ? activityDetailTh(event.detail) : "เหตุการณ์จากการทำงานในเครื่อง"}</p>
                  {#if event.runID || event.targetID}
                    <div class="activity-event-meta">
                      {#if event.runID}<Button variant="outline" size="sm" on:click={() => onOpenRun(event.runID ?? "")}><ExternalLink size={12} aria-hidden="true" /> เปิดประวัติการตรวจ</Button>{/if}
                      {#if event.targetID}<Button variant="ghost" size="sm" on:click={() => onOpenTarget(event.targetID ?? "")}><Server size={12} aria-hidden="true" /> เปิด Target</Button>{/if}
                    </div>
                  {/if}
                </article>
              </li>
            {/each}
          </ol>
        </ScrollArea>
      </div>
    {/if}
  </section>
</section>

<style>
  .secondary-page { display: grid; gap: 14px; }
  .activity-summary-strip { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 1px; overflow: hidden; border: 1px solid var(--console-border); border-radius: var(--radius-console-md); background: var(--console-border); }
  .activity-summary-cell { display: grid; gap: 4px; min-height: 78px; padding: 13px 15px; background: var(--console-surface); }
  .activity-summary-cell span, .activity-summary-cell small { color: var(--console-muted); font-size: 10px; }
  .activity-summary-cell strong { color: var(--console-text); font-size: 20px; font-weight: 600; line-height: 1; }
  .activity-panel { display: grid; gap: 14px; }
  .activity-panel-heading { display: flex; align-items: flex-end; justify-content: space-between; gap: 12px; padding-bottom: 14px; border-bottom: 1px solid var(--console-border-soft); }
  .activity-panel-heading h3 { margin-top: 4px; font-size: 15px; font-weight: 600; }
  :global(.activity-scroll) { min-width: 0; }
  .activity-timeline { display: grid; gap: 0; margin: 0; padding: 2px 0 4px; list-style: none; }
  .activity-timeline-item { display: grid; grid-template-columns: 30px minmax(0, 1fr); gap: 11px; min-width: 0; }
  .activity-rail { position: relative; display: flex; justify-content: center; }
  .activity-marker { z-index: 1; display: grid; width: 26px; height: 26px; place-items: center; border: 1px solid var(--console-border); border-radius: 7px; background: var(--console-surface-2); color: var(--console-primary-strong); }
  .activity-line { position: absolute; top: 26px; bottom: -8px; width: 1px; background: var(--console-border); }
  .activity-event-card { display: grid; gap: 8px; min-width: 0; margin-bottom: 9px; padding: 12px 14px; border: 1px solid var(--console-border-soft); border-radius: 8px; background: #171819; }
  .activity-event-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 14px; }
  .activity-event-heading > div { display: grid; gap: 6px; min-width: 0; }
  .activity-event-heading h4 { overflow-wrap: anywhere; color: var(--console-text); font-size: 13px; font-weight: 600; }
  .activity-event-heading time { flex: 0 0 auto; color: var(--console-muted); font-size: 10px; text-align: right; }
  .activity-event-detail { color: var(--console-text-2); font-size: 12px; line-height: 1.45; }
  .activity-event-meta { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; color: var(--console-muted); font-size: 10px; }
  @container app-content (max-width: 900px) {
    .activity-panel-heading { align-items: stretch; flex-direction: column; }
    .activity-event-heading { align-items: stretch; flex-direction: column; }
    .activity-event-heading time { text-align: left; }
  }
</style>
