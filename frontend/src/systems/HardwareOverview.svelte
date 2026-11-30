<script lang="ts">
  import type { HardwareOverview } from "./hardware-overview";
  import { hardwareStatusText } from "./hardware-overview";
  export let overview: HardwareOverview;
</script>

<section class="hardware-overview" data-testid="hardware-overview" aria-label="อุปกรณ์ภายในเครื่อง">
  <header>
    <h4>อุปกรณ์ภายในเครื่อง</h4>
    {#if overview.switchPorts}
      <p>{overview.switchPorts.total===null ? "ยังยืนยันจำนวนพอร์ตไม่ได้ กรุณาตรวจอีกครั้ง" : `${overview.incomplete ? "อ่านได้" : "ทั้งหมด"} ${overview.switchPorts.total} พอร์ต`}</p>
      {#if overview.switchPorts.total!==null}<p>เชื่อมต่อ {overview.switchPorts.connected} · ไม่ได้เชื่อมต่อ {overview.switchPorts.disconnected}{overview.switchPorts.unknown ? ` · ยังตรวจไม่ได้ ${overview.switchPorts.unknown}` : ""}</p>{/if}
    {:else}<p>{overview.total > 0 ? `พบอุปกรณ์ ${overview.total} ชิ้นจากข้อมูลที่อ่านได้` : "ยังอ่านรายการอุปกรณ์ภายในได้ไม่ครบ"}</p>{/if}
    <small>ดูจำนวนและสถานะของแต่ละประเภทด้านล่าง กดเพื่อดูรายชิ้น</small>
  </header>
  {#if overview.overallSource}
    <p class="coverage-note">แหล่งสุขภาพรวมจากอุปกรณ์ · {overview.overallSource}</p>
  {:else if overview.componentFallback}
    <p class="coverage-note">ไม่มีผลสุขภาพรวมจากอุปกรณ์ในรอบนี้ ใช้ข้อมูลรายชิ้นที่อ่านได้ในการสรุป</p>
  {/if}
  {#if overview.incomplete}
    <p class="coverage-note" role="status">{overview.overallSource ? "อ่านรายละเอียดรายชิ้นได้บางส่วน" : overview.legacy ? "ผลตรวจเดิมไม่มีข้อมูลความครบถ้วน กรุณาตรวจอีกครั้งเพื่อยืนยัน" : "บางส่วนยังตรวจไม่ได้ จึงยังยืนยันไม่ได้ว่าทุกชิ้นปกติ"}</p>
  {/if}
  {#if overview.networkOutsideScope}
    <p class="coverage-note">iLO ไม่พบ AMS และไม่รายงานสุขภาพ Network รวม ส่วนนี้อยู่นอกขอบเขตของผลตรวจรอบนี้</p>
  {/if}
  {#if overview.problems.length > 0}
    <section class="problems" aria-label="สิ่งที่ควรตรวจสอบ">
      <h5>{overview.overallSource ? "สิ่งที่ควรตรวจสอบในรายละเอียด" : "สิ่งที่ควรตรวจสอบ"}</h5>
      <ul>{#each overview.problems as problem}<li>{problem}</li>{/each}</ul>
    </section>
  {/if}
  <div class="groups">
    {#each overview.groups as group (group.key)}
      <details class="part-group" data-testid={`hardware-group-${group.key}`}>
        <summary>
          <span class="group-name">{group.label}<small>{group.count === null ? "ยังระบุจำนวนไม่ได้" : `พบ ${group.count} ${group.unit}`}</small></span>
          <span class="group-status" class:healthy={group.status === "OK"} class:warning={group.status === "WARNING"} class:critical={group.status === "CRITICAL"}>{group.statusText}</span>
        </summary>
        {#if group.parts.length > 0}
          <ul class="part-list">{#each group.parts as part (part.id)}
            <li><div><strong>{part.name}</strong>{#if part.note}<small>{part.note}</small>{/if}</div><span class="part-status" class:healthy={part.status === "OK"} class:warning={part.status === "WARNING"} class:critical={part.status === "CRITICAL"}>{part.informational && part.status === "UNKNOWN" ? "ไม่มีสถานะรายชิ้น" : hardwareStatusText(part.status)}</span></li>
          {/each}</ul>
        {:else}<p class="empty-parts">ยังอ่านรายการ{group.label}ไม่ได้ กรุณาตรวจอีกครั้ง</p>{/if}
      </details>
    {/each}
  </div>
  <p class="count-note">จำนวนข้างต้นไม่นับช่องว่าง พอร์ตและจุดตรวจอุณหภูมิแสดงแยกจากจำนวนชิ้นอุปกรณ์</p>
</section>

<style>
  .hardware-overview { display: grid; gap: 12px; min-width: 0; }
  h4, h5, p { margin: 0; }
  header { display: grid; gap: 5px; }
  h4 { font-size: 14px; color: var(--console-text); }
  header p { font-size: 12px; color: var(--console-text-2); }
  small, .count-note { font-size: 11px; color: var(--console-muted); line-height: 1.6; }
  .coverage-note { padding: 10px; border: 1px solid var(--console-border-soft); border-radius: 7px; font-size: 12px; line-height: 1.6; color: var(--console-muted); }
  .problems { padding: 10px; border-left: 3px solid var(--health-warning); background: var(--console-surface); border-radius: 5px; }
  h5 { font-size: 12px; color: var(--health-warning); }
  .problems ul { margin: 7px 0 0; padding-left: 17px; font-size: 12px; line-height: 1.7; overflow-wrap: anywhere; }
  .groups { display: grid; gap: 7px; }
  .part-group { border: 1px solid var(--console-border-soft); border-radius: 7px; overflow: hidden; }
  summary { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 11px; cursor: pointer; list-style: none; }
  summary::-webkit-details-marker { display: none; }
  summary:focus-visible { outline: 2px solid var(--console-info); outline-offset: -2px; }
  .group-name { display: grid; gap: 3px; font-size: 12px; font-weight: 600; }
  .group-name small { font-weight: 400; }
  .group-status, .part-status { font-size: 11px; color: var(--console-muted); text-align: right; flex-shrink: 0; max-width: 48%; }
  .healthy { color: var(--health-ok); }
  .warning { color: var(--health-warning); }
  .critical { color: var(--health-critical); }
  .part-list { margin: 0; padding: 0 11px; list-style: none; border-top: 1px solid var(--console-border-soft); }
  .part-list li { display: flex; justify-content: space-between; gap: 12px; padding: 9px 0; border-bottom: 1px solid var(--console-border-soft); }
  .part-list li:last-child { border: 0; }
  .part-list li div { display: grid; gap: 4px; min-width: 0; }
  .part-list strong { font-size: 12px; font-weight: 500; overflow-wrap: anywhere; }
  .part-list small { overflow-wrap: anywhere; }
  .empty-parts { padding: 0 11px 11px; font-size: 12px; color: var(--console-muted); }
  .count-note { margin-top: 2px; }
</style>
