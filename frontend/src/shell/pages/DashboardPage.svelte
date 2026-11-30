<script lang="ts">
  import { createTable, FlexRender, tableFeatures, type ColumnDef } from "@tanstack/svelte-table";
  import type { Component } from "svelte";
  import {
    Activity,
    ArrowRight,
    CheckCircle2,
    CircleHelp,
    Clock3,
    Database,
    ExternalLink,
    Gauge,
    HardDrive,
    MonitorPlay,
    Settings2,
    ShieldCheck,
    TriangleAlert,
  } from "@lucide/svelte";
  import { Alert, Badge, Button, Progress, RetryAlert, Separator, Skeleton } from "../../lib/components/ui";
  import appLogo from "../../assets/logo.png";
import type { ActiveIssue, ActivityEvent, HealthStatus, HistoryRow, OperationState, ProgressView } from "../../operations/operations";
  import { normalizeStatus } from "../../operations/operations";
  import { formatDuration, formatRelativeTime } from "../../ui/format";
  import { healthStatusTone } from "../../ui/status";
  import { activityDetailTh, activityLabelTh, operationDetailTh, operationLabelTh, statusLabelTh } from "../../ui/locale";
  import { systemsSuiteAccents } from "../../systems/workspace";
  import type { Dashboard, RunPlan, Target } from "../service";

  export let dashboard: Dashboard = { configured: false, targetCount: 0, credentialCount: 0, activeRun: false };
  export let targets: Target[] = [];
  export let history: HistoryRow[] = [];
  export let issues: ActiveIssue[] = [];
  export let activity: ActivityEvent[] = [];
  export let loading = false;
  export let dataState: "loading" | "ready" | "partial" = "ready";
  export let runState: OperationState = "idle";
  export let runStateLabel = "Ready";
  export let runMessage = "No operation is running.";
  export let runInFlight = false;
  export let hasProgress = false;
  export let progressView: ProgressView = {
    runID: "",
    phase: "IDLE",
    total: 0,
    completed: 0,
    remaining: 0,
    percent: 0,
    partialFailures: 0,
    active: [],
    cancelled: false,
    finished: false,
  };
  export let errorMessage = "";
  export let notice = "";
  export let onConfigureURL: () => void = () => undefined;
  export let onConfigure: (section?: "targets" | "profiles" | "security") => void = () => undefined;
  export let onNavigate: (page: string) => void = () => undefined;
  export let onOpenSystemsSuite: (checkerKey: string) => void = () => undefined;
  export let onRun: (plan: RunPlan) => void | Promise<void> = () => undefined;
  export let onCancelRun: () => void | Promise<void> = () => undefined;
  export let onInspectLatestRun: () => void = () => undefined;
  export let onRetry: () => void | Promise<void> = () => undefined;
  export let retrying = false;

  type SuiteDefinition = {
    key: string;
    label: string;
    shortLabel: string;
    accent: string;
    icon: Component;
    description: string;
  };

  type DistributionItem = {
    key: HealthStatus;
    label: string;
    count: number;
    tone: "positive" | "warning" | "critical" | "neutral";
  };

  const suites: readonly SuiteDefinition[] = [
    {
      key: "server.memory",
      label: "หน่วยความจำเซิร์ฟเวอร์",
      shortLabel: "หน่วยความจำ",
      accent: systemsSuiteAccents["server.memory"],
      icon: Gauge,
      description: "ความหนาแน่นและความจุหน่วยความจำ",
    },
    {
      key: "active-directory",
      label: "Active Directory",
      shortLabel: "Active Directory",
      accent: systemsSuiteAccents["active-directory"],
      icon: ShieldCheck,
      description: "บริการไดเรกทอรีและการทำ Replication",
    },
    {
      key: "oracle.database",
      label: "ฐานข้อมูล Oracle",
      shortLabel: "Oracle",
      accent: systemsSuiteAccents["oracle.database"],
      icon: Database,
      description: "Listener ฐานข้อมูล และพื้นที่จัดเก็บ",
    },
    {
      key: "hardware.management",
      label: "การจัดการฮาร์ดแวร์",
      shortLabel: "ฮาร์ดแวร์",
      accent: systemsSuiteAccents["hardware.management"],
      icon: HardDrive,
      description: "สุขภาพ Controller และอุปกรณ์ย่อย",
    },
    {
      key: "service-checks",
      label: "Service Checks",
      shortLabel: "Service Checks",
      accent: systemsSuiteAccents["service-checks"],
      icon: MonitorPlay,
      description: "การตรวจ Runtime และ API",
    },
  ];

  $: latestRun = history[0];
  $: latestResults = latestRun?.results ?? [];
  $: latestStatus = latestRun ? statusLabelTh(latestRun.overallStatus) : "ยังไม่มีการทำงาน";
  $: latestStatusKey = latestRun ? normalizeStatus(latestRun.overallStatus) : "UNKNOWN";
  $: resultTotal = latestRun?.resultCount ?? 0;
  $: distribution = createDistribution(latestRun);
  $: suiteCards = suites.map((suite) => ({
    ...suite,
    configuredTargets: targets.filter((target) => target.checkerKey === suite.key).length,
    enabledTargets: targets.filter((target) => target.checkerKey === suite.key && target.enabled).length,
    results: latestResults.filter((result) => result.checkerKey === suite.key),
  }));
  $: latestRunTime = latestRun?.completedAt ?? latestRun?.startedAt;
  $: latestResultRows = latestResults.slice(0, 6);
  $: runStatusLabel = operationLabelTh(runInFlight || dashboard.activeRun ? runStateLabel === "Ready" ? "Running" : runStateLabel : runState !== "idle" ? runStateLabel : "Ready");

  const resultTableFeatures = tableFeatures({});
  const resultColumns: ColumnDef<typeof resultTableFeatures, HistoryRow["results"][number]>[] = [
    { accessorKey: "targetName", header: "Target" },
    { accessorKey: "checkerKey", header: "ชุดตรวจสุขภาพ" },
    { accessorKey: "status", header: "สถานะ" },
    { accessorKey: "summary", header: "สรุป" },
    { id: "actions", header: "การทำงาน" },
  ];
  const resultTable = createTable({
    features: resultTableFeatures,
    columns: resultColumns,
    get data() {
      return latestResultRows ?? [];
    },
  });
  $: resultTable.setOptions((previous) => ({ ...previous, data: latestResultRows ?? [] }));

  function createDistribution(run: HistoryRow | undefined): DistributionItem[] {
    return [
      { key: "OK", label: "ปกติ", count: run?.counts.ok ?? 0, tone: "positive" },
      { key: "WARNING", label: "เฝ้าระวัง", count: run?.counts.warning ?? 0, tone: "warning" },
      { key: "CRITICAL", label: "วิกฤต", count: run?.counts.critical ?? 0, tone: "critical" },
      { key: "UNKNOWN", label: "ไม่ทราบสถานะ", count: run?.counts.unknown ?? 0, tone: "neutral" },
    ];
  }

  function distributionWidth(item: DistributionItem): string {
    if (resultTotal === 0 || item.count === 0) return "0%";
    return `${Math.max(8, Math.round((item.count / resultTotal) * 100))}%`;
  }

  function suiteStatus(results: HistoryRow["results"]): string {
    if (results.length === 0) return "ยังไม่มีผลลัพธ์";
    if (results.length === 1) return statusLabelTh(results[0].status);
    return `${results.length} ผลลัพธ์`;
  }

  function formatTimestamp(value?: string): string {
    if (!value) return "—";
    const parsed = new Date(value);
    if (Number.isNaN(parsed.getTime())) return value;
    return new Intl.DateTimeFormat("th-TH-u-ca-gregory", { dateStyle: "medium", timeStyle: "short" }).format(parsed);
  }

  function openSystems(checkerKey = "server.memory"): void {
    onOpenSystemsSuite(checkerKey);
  }

  function suiteLabel(checkerKey: string): string {
    return suites.find((suite) => suite.key === checkerKey)?.shortLabel ?? checkerKey;
  }
</script>

<section class="dashboard-page">

  {#if errorMessage}
    <RetryAlert title="ไม่สามารถโหลดข้อมูลภาพรวมได้" retrying={retrying} onRetry={onRetry}>{errorMessage}</RetryAlert>
  {/if}
  {#if dataState === "partial"}
    <RetryAlert tone="warning" title="ข้อมูลในเครื่องบางส่วน" retrying={retrying} onRetry={onRetry}>ไม่สามารถโหลดข้อมูลภาพรวมได้ครบ ข้อมูลที่แสดงอาจไม่สมบูรณ์</RetryAlert>
  {/if}
  {#if notice}<Alert tone="info">{notice}</Alert>{/if}
  {#if runState !== "idle" && (runInFlight || runState === "failure")}
    <div class={`dashboard-operation operation-${runState}`} data-testid={`run-state-${runState}`} role={runState === "failure" ? "alert" : "status"}>
      <div class="operation-copy"><strong>{operationLabelTh(runStateLabel)}</strong><span>{operationDetailTh(runStateLabel, runMessage)}</span></div>
      {#if runInFlight}<Button variant="outline" size="sm" disabled={runState === "cancelling"} on:click={onCancelRun}>{runState === "cancelling" ? "กำลังยกเลิก…" : "ยกเลิกการตรวจ"}</Button>{/if}
    </div>
  {/if}

  {#if loading}
    <section class="dashboard-loading" aria-busy="true" aria-label="กำลังโหลดภาพรวม">
      <div class="dashboard-loading-kpis">{#each Array(4) as _}<Skeleton className="dashboard-loading-card" />{/each}</div>
      <div class="dashboard-loading-main"><Skeleton className="dashboard-loading-panel" /><Skeleton className="dashboard-loading-panel" /></div>
      <p>กำลังโหลดข้อมูลจากเครื่องนี้…</p>
    </section>
  {:else if !dashboard.configured}
    <section class="dashboard-empty" data-testid="dashboard-empty-state">
      <div class="empty-visual" aria-hidden="true"><img src={appLogo} alt="Infra Health" class="empty-mascot-img" /></div>
      <div class="eyebrow">เริ่มต้นใช้งาน</div>
      <h2>ยังไม่ได้ตั้งค่าคอนโซล</h2>
      <p>ยังไม่มี Target, โปรไฟล์ Credential หรือผลการทำงานที่บันทึกไว้</p>
      <div class="empty-actions">
        <Button on:click={onConfigureURL}>ตรวจ URL</Button>
        <Button variant="outline" on:click={() => onConfigure("targets")}>ตั้งค่า Target</Button>
        <Button variant="ghost" on:click={() => onConfigure("profiles")}><ShieldCheck size={14} aria-hidden="true" /> เพิ่มโปรไฟล์ Credential</Button>
      </div>
      <span class="empty-hint">การตั้งค่าจะถูกเก็บไว้ในเครื่องนี้เท่านั้น</span>
      <div class="empty-steps" aria-label="ขั้นตอนการตั้งค่า">
        <div><span>01</span><strong>เลือกชุดตรวจ</strong><small>ระบุ URL หรือปลายทางที่ต้องการตรวจ</small></div>
        <div><span>02</span><strong>เลือกบัญชีเมื่อจำเป็น</strong><small>URL สาธารณะที่ไม่ต้องล็อกอินใช้ได้ทันที</small></div>
        <div><span>03</span><strong>เริ่มการตรวจตอนเช้า</strong><small>ทำงานกับ Target ที่เปิดใช้งานเมื่อพร้อม</small></div>
      </div>
    </section>
  {:else}
    <header class="dashboard-heading">
      <div>
        <div class="eyebrow">ภาพรวม</div>
        <h1>สวัสดีตอนเช้า</h1>
      </div>
    </header>

    <section class="kpi-strip" aria-label="สรุปภาพรวม">
      <article class="kpi-card kpi-targets">
        <div class="kpi-heading"><span class="kpi-label">Target</span><HardDrive size={15} aria-hidden="true" /></div>
        <strong>{dashboard.targetCount}</strong>
        <span>ตั้งค่าในเครื่อง</span>
      </article>
      <article class="kpi-card kpi-profiles">
        <div class="kpi-heading"><span class="kpi-label">โปรไฟล์ Credential</span><ShieldCheck size={15} aria-hidden="true" /></div>
        <strong>{dashboard.credentialCount}</strong>
        <span>พร้อมใช้กับการเชื่อมต่อที่บันทึกไว้</span>
      </article>
      <article class="kpi-card kpi-health">
        <div class="kpi-heading"><span class="kpi-label">สุขภาพล่าสุด</span><Gauge size={15} aria-hidden="true" /></div>
        <strong class:health-ok={latestStatusKey === "OK"} class:health-warning={latestStatusKey === "WARNING"} class:health-critical={latestStatusKey === "CRITICAL"}>{latestStatus}</strong>
        <span>{latestRun ? `${resultTotal} ผลลัพธ์จากการตรวจล่าสุด` : "ยังไม่มีผลการตรวจที่เสร็จสิ้น"}</span>
      </article>
      <article class="kpi-card kpi-issues">
        <div class="kpi-heading"><span class="kpi-label">ประเด็นที่ต้องตรวจสอบ</span><TriangleAlert size={15} aria-hidden="true" /></div>
        <strong>{latestRun ? issues.length : "—"}</strong>
        <span>{latestRun ? "ประเด็นจากรอบนี้" : "กด Run เพื่อดูผลตรวจ"}</span>
      </article>
    </section>

    <div class="dashboard-main-grid">
      <section class="dashboard-panel health-panel" aria-labelledby="health-overview-title">
        <div class="panel-heading dashboard-panel-heading">
          <div><h2 id="health-overview-title">ภาพรวมสุขภาพ</h2></div>
          <Badge tone={healthStatusTone(latestStatusKey)}>{latestStatus}</Badge>
        </div>
        {#if latestRun}
          <div class="health-overview">
            <div class="health-total"><span class="health-total-value">{resultTotal}</span><span>ผลลัพธ์ที่ตรวจแล้ว</span><small>จาก {latestRun.targetCount} Target</small></div>
            <div class="distribution" aria-label="สัดส่วนสถานะสุขภาพ">
              {#each distribution as item}
                <div class="distribution-item">
                  <div class="distribution-label"><span class={`status-dot status-${item.key}`} aria-hidden="true"></span><span>{item.label}</span><strong>{item.count}</strong></div>
                  <div class="distribution-track"><span class={`distribution-value status-${item.key}`} style={`width: ${distributionWidth(item)}`}></span></div>
                </div>
              {/each}
            </div>
          </div>
          <Separator />
          <div class="health-meta">
            <div><span>เสร็จล่าสุด</span><strong title={formatTimestamp(latestRunTime)}>{formatRelativeTime(latestRunTime)}</strong></div>
            <div><span>ระยะเวลา</span><strong>{formatDuration(latestRun.durationMillis)}</strong></div>
            <div><span>ข้อมูลบางส่วน</span><strong>{latestRun.partial ? "ต้องตรวจสอบ" : "ไม่พบ"}</strong></div>
          </div>
        {:else}
          <div class="dashboard-subempty"><CircleHelp size={18} aria-hidden="true" /><span>ยังไม่มีผลตรวจในรอบนี้ กด Run เพื่อเริ่มตรวจ</span></div>
        {/if}
      </section>

      <section class="dashboard-panel morning-panel" aria-labelledby="morning-run-title">
        <div class="panel-heading dashboard-panel-heading">
          <div><h2 id="morning-run-title">การตรวจตอนเช้า</h2></div>
          <Badge tone={runInFlight || dashboard.activeRun ? "info" : runState === "failure" ? "critical" : "positive"}>{runStatusLabel}</Badge>
        </div>
        <p class="panel-copy">ตรวจ Target เดียว, Health Checker เดียว หรือ Target ที่เปิดใช้งานทั้งหมด ผลลัพธ์จะใช้สถานะจาก backend เดิม</p>
        {#if runInFlight || hasProgress}
          <div class="run-telemetry" aria-live="polite">
            <div class="telemetry-top"><strong>{progressView.percent}%</strong><span>เสร็จ {progressView.completed} จาก {progressView.total} Target</span><span class="telemetry-muted">ผิดพลาดบางส่วน {progressView.partialFailures} รายการ</span></div>
            <Progress value={progressView.percent} label={`ความคืบหน้าการตรวจตอนเช้า ${progressView.percent}%`} />
            {#if progressView.active.length > 0}
              <div class="telemetry-events">{#each progressView.active as event}<div class="telemetry-event"><span class="live-dot" aria-hidden="true"></span><span><strong>{event.targetName}</strong> · {suiteLabel(event.checkerKey)}</span><small>{event.message}</small></div>{/each}</div>
            {:else if runState !== "running"}
              <div class={`run-result-note operation-${runState}`} role="status"><strong>{operationLabelTh(runStateLabel)}</strong><span>{operationDetailTh(runStateLabel, runMessage)}</span></div>
            {/if}
          </div>
        {:else}
          <div class="run-ready"><div class="run-ready-icon" aria-hidden="true"><Activity size={18} /></div><div><strong>{runState === "idle" ? "พร้อมสำหรับการตรวจครั้งถัดไป" : operationLabelTh(runStateLabel)}</strong><span>{runState === "idle" ? "เริ่มการตรวจจากภาพรวม หรือดูผลลัพธ์ล่าสุดด้านล่าง" : operationDetailTh(runStateLabel, runMessage)}</span></div></div>
        {/if}
        <div class="morning-actions"><Button variant="outline" size="sm" on:click={() => openSystems()}><ExternalLink size={13} aria-hidden="true" /> ดูในระบบ</Button>{#if issues.length > 0}<Button variant="ghost" size="sm" on:click={() => onNavigate("Issues")}>ตรวจสอบ {issues.length} ประเด็น</Button>{/if}</div>
      </section>
    </div>

    <section class="dashboard-panel suite-panel" aria-labelledby="suite-health-title">
      <div class="panel-heading dashboard-panel-heading">
        <div><h2 id="suite-health-title">สุขภาพระบบแยกตามชุดตรวจ</h2></div>
        <Button variant="ghost" size="sm" on:click={() => openSystems()}>เปิดระบบ <ArrowRight size={14} aria-hidden="true" /></Button>
      </div>
      <div class="suite-grid">
        {#each suiteCards as suite}
          {@const Icon = suite.icon}
          <article class="suite-card" style={`--suite-accent: ${suite.accent}`}>
            <div class="suite-card-top"><span class="suite-icon" aria-hidden="true"><Icon size={16} strokeWidth={1.8} /></span><span class="suite-target-count">{suite.configuredTargets} Target</span></div>
            <h3>{suite.label}</h3>
            <p>{suite.description}</p>
            <div class="suite-card-status"><span class="suite-result-count">{suite.results.length} ผลลัพธ์</span><span class:has-result={suite.results.length > 0}>{suiteStatus(suite.results)}</span></div>
            {#if suite.results.length > 0}
              <div class="suite-status-list" aria-label={`${suite.label} สถานะผลลัพธ์`}>{#each suite.results.slice(0, 3) as result}<Badge tone={healthStatusTone(result.status)}>{result.targetName} · {statusLabelTh(result.status)}</Badge>{/each}{#if suite.results.length > 3}<span class="suite-more">+{suite.results.length - 3} รายการ</span>{/if}</div>
            {:else}
              <div class="suite-empty">{latestRun ? "ไม่มีผลในชุดตรวจนี้ของรอบล่าสุด" : "ยังไม่มีผลตรวจในรอบนี้"}</div>
            {/if}
            <div class="suite-actions">
              <Button variant="ghost" size="sm" on:click={() => openSystems(suite.key)}>ดูชุดตรวจ <ArrowRight size={13} aria-hidden="true" /></Button>
              <Button variant="outline" size="sm" ariaLabel={`ทำงาน ${suite.label}`} disabled={runInFlight || suite.enabledTargets === 0} on:click={() => onRun({ scope: "CHECKER", checkerKey: suite.key })}><MonitorPlay size={13} aria-hidden="true" /> ทำงานชุดนี้</Button>
            </div>
          </article>
        {/each}
      </div>
    </section>

    <section class="dashboard-panel results-panel" aria-labelledby="latest-results-title">
      <div class="panel-heading dashboard-panel-heading"><div><h2 id="latest-results-title">ผลลัพธ์ล่าสุด</h2></div>{#if latestRun}<Button variant="ghost" size="sm" on:click={() => onNavigate("History")}>ดูประวัติ <ArrowRight size={14} aria-hidden="true" /></Button>{/if}</div>
      {#if latestResults.length === 0}
        <div class="dashboard-subempty"><CircleHelp size={18} aria-hidden="true" /><span>ยังไม่มีผลตรวจในรอบนี้ กด Run เพื่อเริ่มตรวจ</span><Button variant="outline" size="sm" on:click={() => openSystems()}>เปิดระบบ</Button></div>
      {:else}
        <div class="results-table-frame">
          <table class="dashboard-results-table"><caption class="sr-only">ผลการตรวจตอนเช้าล่าสุด</caption><thead>
            {#each resultTable.getHeaderGroups() as group (group.id)}<tr>{#each group.headers as header (header.id)}<th>{#if header.column.id === "actions"}<span class="sr-only">การทำงาน</span>{:else}<FlexRender {header} />{/if}</th>{/each}</tr>{/each}
          </thead><tbody>
            {#each resultTable.getRowModel().rows as row (row.id)}
              {@const result = row.original}
              <tr><td><strong>{result.targetName}</strong></td><td>{suites.find((suite) => suite.key === result.checkerKey)?.label ?? result.checkerKey}</td><td><Badge tone={healthStatusTone(result.status)}>{statusLabelTh(result.status)}</Badge></td><td>{result.summary}</td><td class="result-actions"><Button variant="ghost" size="sm" ariaLabel={`ตรวจสอบ ${result.targetName} ในประวัติ`} on:click={onInspectLatestRun}>ตรวจสอบ</Button></td></tr>
            {/each}
          </tbody></table>
        </div>
        {#if latestResults.length > 6}<div class="table-footnote">แสดง 6 จาก {latestResults.length} ผลลัพธ์ <Button variant="ghost" size="sm" on:click={() => onNavigate("History")}>ดูผลลัพธ์ทั้งหมด</Button></div>{/if}
      {/if}
    </section>

    <div class="dashboard-secondary-grid bottom-grid">
      <section class="dashboard-panel activity-panel" aria-labelledby="dashboard-activity-title">
        <div class="panel-heading dashboard-panel-heading"><div><h2 id="dashboard-activity-title">กิจกรรมล่าสุด</h2></div><Button variant="ghost" size="sm" on:click={() => onNavigate("Activity")}>ดูกิจกรรม <ArrowRight size={14} aria-hidden="true" /></Button></div>
        {#if activity.length === 0}
          <div class="dashboard-subempty"><Activity size={18} aria-hidden="true" /><span>ยังไม่มีกิจกรรมในเครื่อง</span></div>
        {:else}
          <div class="activity-list">{#each activity.slice(0, 4) as event}<div class="activity-item"><span class="activity-marker" aria-hidden="true"></span><div><strong>{activityLabelTh(event.title)}</strong><span>{event.detail ? activityDetailTh(event.detail) : event.kind}</span></div><time>{formatTimestamp(event.at)}</time></div>{/each}</div>
        {/if}
      </section>

      <section class="dashboard-panel issues-panel" aria-labelledby="dashboard-issues-title">
        <div class="panel-heading dashboard-panel-heading"><div><h2 id="dashboard-issues-title">ประเด็นที่ต้องตรวจสอบ</h2></div><Button variant="ghost" size="sm" on:click={() => onNavigate("Issues")}>ดูประเด็น <ArrowRight size={14} aria-hidden="true" /></Button></div>
        {#if issues.length === 0}
          <div class="dashboard-subempty">{#if latestRun}<CheckCircle2 size={18} aria-hidden="true" /><span>ไม่พบประเด็นจากผลตรวจรอบนี้</span>{:else}<CircleHelp size={18} aria-hidden="true" /><span>ยังไม่มีผลตรวจในรอบนี้</span>{/if}</div>
        {:else}
          <div class="issue-list">{#each issues.slice(0, 4) as issue}<div class="issue-item"><span class={`status-dot status-${normalizeStatus(issue.status)}`} aria-hidden="true"></span><div><strong>{issue.targetName}</strong><span>{issue.summary}</span></div><Badge tone={healthStatusTone(issue.status)}>{statusLabelTh(issue.status)}</Badge></div>{/each}</div>
        {/if}
      </section>
    </div>
  {/if}
</section>

<style>
  .dashboard-page {
    --dashboard-text: #f0f1f2;
    --dashboard-text-soft: #c1c6ca;
    --dashboard-muted: #828b91;
    --dashboard-border: #30363a;
    --dashboard-border-soft: #272c30;
    --dashboard-surface: #181b1e;
    --dashboard-surface-raised: #1d2124;
    --dashboard-shadow: 0 18px 50px rgba(0, 0, 0, .2);
    display: grid;
    gap: 16px;
    color: var(--dashboard-text);
  }

  .dashboard-heading, .dashboard-panel-heading, .kpi-heading, .suite-card-top, .suite-card-status, .telemetry-top, .health-meta, .morning-actions, .activity-item, .issue-item, .run-ready, .dashboard-operation, .table-footnote {
    display: flex;
    align-items: center;
  }

  .dashboard-panel-heading { justify-content: space-between; gap: 18px; }
  .dashboard-actions, .morning-actions { display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: 8px; }
  .dashboard-actions :global(.ui-button), .morning-actions :global(.ui-button) { gap: 7px; }
  .eyebrow { color: #778187; font-size: 10px; font-weight: 700; letter-spacing: .14em; line-height: 1.2; }

  .dashboard-page :global(.ui-alert) { border-color: var(--dashboard-border); background: var(--dashboard-surface); }
  .dashboard-operation { justify-content: space-between; gap: 14px; min-height: 44px; padding: 10px 13px; border: 1px solid var(--dashboard-border); border-radius: 8px; background: #1b2023; }
  .dashboard-operation.operation-success { border-color: color-mix(in srgb, var(--health-ok) 42%, var(--dashboard-border)); }
  .dashboard-operation.operation-failure { border-color: color-mix(in srgb, var(--health-critical) 48%, var(--dashboard-border)); }
  .dashboard-operation.operation-cancelling, .dashboard-operation.operation-warning { border-color: color-mix(in srgb, var(--health-warning) 46%, var(--dashboard-border)); }
  .operation-copy { display: grid; gap: 3px; min-width: 0; }
  .operation-copy strong { font-size: 12px; }
  .operation-copy span { color: var(--dashboard-muted); font-size: 12px; }

  .kpi-strip { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 10px; }
  .kpi-card, .dashboard-panel, .dashboard-empty, .dashboard-loading { border: 1px solid var(--dashboard-border); border-radius: 10px; background: var(--dashboard-surface); box-shadow: var(--dashboard-shadow); }
  .kpi-card { min-height: 105px; padding: 14px 15px; }
  .kpi-card strong { display: block; margin-top: 13px; color: var(--dashboard-text); font-family: var(--font-heading); font-size: 23px; font-weight: 500; line-height: 1; }
  .kpi-card > span:last-child { display: block; margin-top: 8px; color: var(--dashboard-muted); font-size: 11px; line-height: 1.35; }
  .kpi-heading { justify-content: space-between; color: var(--dashboard-muted); }
  .kpi-heading :global(svg) { color: #9da5aa; }
  .kpi-label { font-size: 10px; font-weight: 700; letter-spacing: .08em; text-transform: uppercase; }
  .kpi-health strong.health-ok { color: var(--health-ok); }
  .kpi-health strong.health-warning { color: var(--health-warning); }
  .kpi-health strong.health-critical { color: var(--health-critical); }
  .kpi-issues strong { color: var(--health-warning); }

  .dashboard-main-grid, .dashboard-secondary-grid { display: grid; grid-template-columns: minmax(0, 1.35fr) minmax(330px, .85fr); gap: 16px; }
  .dashboard-panel { min-width: 0; padding: 18px; }
  .dashboard-panel-heading { align-items: flex-start; padding-bottom: 14px; border-bottom: 1px solid var(--dashboard-border-soft); }
  .dashboard-panel-heading h2 { margin: 5px 0 0; color: var(--dashboard-text); font-family: "Mitr", "Segoe UI", sans-serif; font-size: 17px; font-weight: 500; letter-spacing: -.01em; }
  .dashboard-panel-heading :global(> svg) { color: var(--dashboard-muted); }
  .dashboard-page :global(.ui-badge) { border-radius: 999px; font-size: 10px; }
  .panel-copy { margin: 15px 0; color: var(--dashboard-text-soft); font-size: 12px; line-height: 1.55; }
  .dashboard-page :global(.ui-separator) { margin: 16px 0; background: var(--dashboard-border-soft); }

  .health-overview { display: grid; grid-template-columns: minmax(130px, .65fr) minmax(0, 1.35fr); gap: 18px; align-items: center; padding: 19px 0 4px; }
  .health-total { display: grid; gap: 4px; padding: 8px 0; }
  .health-total-value { color: var(--dashboard-text); font-family: "Mitr", "Segoe UI", sans-serif; font-size: 42px; font-weight: 500; line-height: 1; }
  .health-total > span:not(.health-total-value) { color: var(--dashboard-text-soft); font-size: 12px; }
  .health-total small { overflow: hidden; color: var(--dashboard-muted); font-size: 10px; text-overflow: ellipsis; white-space: nowrap; }
  .distribution { display: grid; gap: 11px; }
  .distribution-item { display: grid; gap: 5px; }
  .distribution-label { display: grid; grid-template-columns: auto 1fr auto; align-items: center; gap: 7px; color: var(--dashboard-text-soft); font-size: 11px; }
  .distribution-label strong { color: var(--dashboard-text); font-weight: 600; }
  .distribution-track { height: 5px; overflow: hidden; border-radius: 999px; background: #2a3033; }
  .distribution-value { display: block; height: 100%; min-width: 0; border-radius: inherit; transition: width .25s ease; }
  .health-meta { flex-wrap: wrap; gap: 15px 28px; }
  .health-meta > div { display: grid; gap: 4px; min-width: 110px; }
  .health-meta span, .telemetry-list span { color: var(--dashboard-muted); font-size: 10px; }
  .health-meta strong, .telemetry-list strong { color: var(--dashboard-text-soft); font-size: 11px; font-weight: 600; }

  .status-dot { display: inline-block; width: 7px; height: 7px; flex: 0 0 auto; border-radius: 50%; }
  .status-OK { background: var(--health-ok); }
  .status-WARNING { background: var(--health-warning); }
  .status-CRITICAL { background: var(--health-critical); }
  .status-UNKNOWN { background: var(--health-unknown); }
  .distribution-value.status-OK { background: var(--health-ok); }
  .distribution-value.status-WARNING { background: var(--health-warning); }
  .distribution-value.status-CRITICAL { background: var(--health-critical); }
  .distribution-value.status-UNKNOWN { background: var(--health-unknown); }

  .run-telemetry { display: grid; gap: 12px; margin-top: 17px; padding: 12px; border: 1px solid var(--dashboard-border-soft); border-radius: 8px; background: #15181a; }
  .telemetry-top { flex-wrap: wrap; gap: 7px; color: var(--dashboard-text-soft); font-size: 11px; }
  .telemetry-top strong { color: var(--dashboard-text); font-family: "Mitr", "Segoe UI", sans-serif; font-size: 22px; font-weight: 500; line-height: 1; }
  .telemetry-muted { margin-left: auto; color: var(--dashboard-muted); }
  .dashboard-page :global(.ui-progress) { height: 6px; overflow: hidden; border: 0; background: #293033; }
  .dashboard-page :global(.ui-progress-value) { background: #9da5aa; }
  .telemetry-events { display: grid; gap: 8px; }
  .telemetry-event { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 7px; align-items: center; color: var(--dashboard-text-soft); font-size: 11px; }
  .telemetry-event small { grid-column: 2; color: var(--dashboard-muted); }
  .live-dot { width: 6px; height: 6px; border-radius: 50%; background: #8fd8bf; box-shadow: 0 0 0 3px rgba(143, 216, 191, .12); }
  .run-result-note { display: grid; gap: 3px; padding-top: 4px; font-size: 11px; }
  .run-result-note span { color: var(--dashboard-muted); }
  .run-ready { gap: 10px; margin-top: 17px; padding: 13px; border: 1px dashed #394145; border-radius: 8px; background: #16191b; }
  .run-ready-icon { display: grid; width: 30px; height: 30px; flex: 0 0 auto; place-items: center; border-radius: 7px; color: #aab3b7; background: #252b2e; }
  .run-ready > div:last-child { display: grid; gap: 3px; }
  .run-ready strong { font-size: 12px; font-weight: 600; }
  .run-ready span { color: var(--dashboard-muted); font-size: 11px; line-height: 1.4; }
  .morning-actions { margin-top: 14px; }

  .suite-panel { padding-bottom: 16px; }
  .suite-grid { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: 9px; margin-top: 16px; }
  .suite-card { display: grid; min-width: 0; gap: 9px; padding: 13px; border: 1px solid var(--dashboard-border); border-top: 2px solid var(--suite-accent); border-radius: 8px; background: var(--dashboard-surface-raised); }
  .suite-card-top { justify-content: space-between; gap: 7px; }
  .suite-icon { display: grid; width: 28px; height: 28px; place-items: center; border: 1px solid color-mix(in srgb, var(--suite-accent) 50%, var(--dashboard-border)); border-radius: 7px; color: var(--suite-accent); background: color-mix(in srgb, var(--suite-accent) 11%, transparent); }
  .suite-target-count { color: var(--dashboard-muted); font-size: 10px; text-align: right; }
  .suite-card h3 { margin: 1px 0 0; color: var(--dashboard-text); font-family: var(--font-heading); font-size: 13px; font-weight: 500; line-height: 1.25; }
  .suite-card p { min-height: 29px; margin: 0; color: var(--dashboard-muted); font-size: 10px; line-height: 1.4; }
  .suite-card-status { justify-content: space-between; gap: 5px; color: var(--dashboard-muted); font-size: 10px; }
  .suite-card-status .has-result { color: var(--dashboard-text-soft); }
  .suite-result-count { white-space: nowrap; }
  .suite-status-list { display: flex; min-height: 22px; flex-wrap: wrap; gap: 4px; align-content: flex-start; }
  .suite-status-list :global(.ui-badge) { max-width: 100%; overflow: hidden; padding: 3px 6px; text-overflow: ellipsis; white-space: nowrap; }
  .suite-more, .suite-empty { align-self: center; color: var(--dashboard-muted); font-size: 10px; }
  .suite-card-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; margin-top: 3px; }
  .suite-card :global(.ui-button) { justify-content: flex-start; gap: 5px; padding-inline: 0; color: var(--dashboard-text-soft); }
  .suite-card :global(.ui-button-outline) { padding-inline: 7px; }
  .suite-card :global(.ui-button:hover) { color: var(--suite-accent); }

  .dashboard-secondary-grid { grid-template-columns: minmax(0, 1.4fr) minmax(280px, .8fr); }
  .results-table-frame { overflow-x: auto; margin: 15px -2px 0; }
  .dashboard-results-table { width: 100%; min-width: 620px; border-collapse: collapse; font-size: 11px; text-align: left; }
  .dashboard-results-table th, .dashboard-results-table td { padding: 10px 8px; border-bottom: 1px solid var(--dashboard-border-soft); vertical-align: top; }
  .dashboard-results-table th { color: var(--dashboard-muted); font-size: 10px; font-weight: 700; letter-spacing: .09em; text-transform: uppercase; white-space: nowrap; }
  .dashboard-results-table td { color: var(--dashboard-text-soft); line-height: 1.45; }
  .dashboard-results-table td:first-child { color: var(--dashboard-text); white-space: nowrap; }
  .dashboard-results-table tbody tr:hover { background: rgba(255, 255, 255, .025); }
  .dashboard-results-table .result-actions { padding-right: 2px; text-align: right; white-space: nowrap; }
  .dashboard-results-table .result-actions :global(.ui-button) { padding-inline: 6px; }
  .dashboard-subempty { display: flex; min-height: 120px; flex-wrap: wrap; align-items: center; justify-content: center; gap: 10px; color: var(--dashboard-muted); font-size: 12px; text-align: center; }
  .dashboard-subempty :global(svg) { color: #9da5aa; }
  .table-footnote { justify-content: flex-end; gap: 4px; padding-top: 9px; color: var(--dashboard-muted); font-size: 10px; }
  .table-footnote :global(.ui-button) { padding: 0; color: var(--dashboard-text-soft); }

  .telemetry-list { display: grid; gap: 12px; margin-top: 17px; }
  .telemetry-list > div { display: flex; justify-content: space-between; gap: 12px; }
  .telemetry-list strong { max-width: 60%; overflow: hidden; text-align: right; text-overflow: ellipsis; white-space: nowrap; }
  .telemetry-note { display: flex; align-items: center; gap: 8px; color: var(--dashboard-muted); font-size: 10px; line-height: 1.45; }
  .bottom-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .activity-list, .issue-list { display: grid; gap: 0; margin-top: 9px; }
  .activity-item, .issue-item { align-items: flex-start; gap: 9px; padding: 11px 0; border-bottom: 1px solid var(--dashboard-border-soft); }
  .activity-item:last-child, .issue-item:last-child { border-bottom: 0; }
  .activity-marker { width: 7px; height: 7px; flex: 0 0 auto; margin-top: 5px; border: 2px solid #9da5aa; border-radius: 50%; }
  .activity-item > div, .issue-item > div { display: grid; min-width: 0; flex: 1; gap: 3px; }
  .activity-item strong, .issue-item strong { color: var(--dashboard-text-soft); font-size: 11px; font-weight: 600; }
  .activity-item span:not(.activity-marker), .issue-item span:not(.status-dot) { overflow: hidden; color: var(--dashboard-muted); font-size: 10px; line-height: 1.4; text-overflow: ellipsis; }
  .activity-item time { flex: 0 0 auto; color: var(--dashboard-muted); font-size: 10px; }
  .issue-item :global(.ui-badge) { flex: 0 0 auto; }

  .dashboard-empty { display: grid; min-height: 450px; place-items: center; align-content: center; padding: 38px 30px; text-align: center; }
  .empty-visual { display: flex; align-items: center; justify-content: center; width: 72px; height: 72px; margin-bottom: 17px; border: 1px solid rgba(255, 255, 255, .08); border-radius: 18px; color: #aab3b7; background: #22282b; overflow: hidden; padding: 6px; }
  .empty-mascot-img { width: 100%; height: 100%; object-fit: contain; display: block; }
  .dashboard-empty h2 { margin: 7px 0 0; color: var(--dashboard-text); font-family: "Mitr", "Segoe UI", sans-serif; font-size: 22px; font-weight: 500; }
  .dashboard-empty > p { margin: 8px 0 0; color: var(--dashboard-muted); font-size: 12px; }
  .empty-actions { margin-top: 20px; }
  .empty-hint { max-width: 390px; margin-top: 12px; color: #667075; font-size: 10px; line-height: 1.45; }
  .empty-steps { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); width: min(680px, 100%); gap: 8px; margin-top: 30px; text-align: left; }
  .empty-steps > div { display: grid; gap: 4px; padding: 11px; border: 1px solid var(--dashboard-border-soft); border-radius: 7px; background: #15181a; }
  .empty-steps span { color: #8fd8bf; font-size: 10px; font-weight: 700; letter-spacing: .1em; }
  .empty-steps strong { color: var(--dashboard-text-soft); font-size: 11px; font-weight: 600; }
  .empty-steps small { color: var(--dashboard-muted); font-size: 10px; line-height: 1.4; }

  .dashboard-loading { display: grid; gap: 15px; padding: 18px; }
  .dashboard-loading-kpis { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 10px; }
  .dashboard-loading-main { display: grid; grid-template-columns: 1.35fr .85fr; gap: 15px; }
  .dashboard-loading-card { height: 106px; }
  .dashboard-loading-panel { min-height: 300px; }
  .dashboard-loading > p { margin: 0; color: var(--dashboard-muted); font-size: 12px; text-align: center; }

  @container app-content (max-width: 1180px) {
    .suite-grid { grid-template-columns: repeat(3, minmax(0, 1fr)); }
    .suite-card:last-child { grid-column: span 1; }
  }

  @container app-content (max-width: 900px) {
    .kpi-strip, .dashboard-loading-kpis { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .dashboard-main-grid, .dashboard-secondary-grid, .dashboard-loading-main { grid-template-columns: 1fr; }
  }

  @container app-content (max-width: 640px) {
    .dashboard-heading, .dashboard-panel-heading { align-items: flex-start; flex-direction: column; }
    .dashboard-actions { width: 100%; }
    .dashboard-actions :global(.ui-button) { flex: 1; justify-content: center; }
    .health-overview { grid-template-columns: 1fr; }
    .suite-grid, .bottom-grid { grid-template-columns: 1fr; }
    .empty-steps { grid-template-columns: 1fr; }
    .dashboard-empty { padding-inline: 18px; }
  }
</style>
