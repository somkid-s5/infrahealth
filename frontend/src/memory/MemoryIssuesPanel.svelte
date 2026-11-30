<script lang="ts">
  import { formatMemoryGB, formatPercent, statusClass, statusLabel } from "./view-model";
  import type { MemoryIssue } from "./types";

  export let issues: MemoryIssue[] = [];
</script>

<section class="memory-issues" aria-labelledby="memory-issues-title">
  <header>
    <p class="eyebrow">Server Memory</p>
    <h2 id="memory-issues-title">Active Issues</h2>
    <p class="muted">Latest WARNING, CRITICAL, and UNKNOWN result per Target. There is no acknowledgement workflow.</p>
  </header>

  {#if issues.length === 0}
    <div class="empty" role="status"><strong>No active memory issues</strong><span>The latest applicable result for every Target is OK.</span></div>
  {:else}
    <div class="issue-list">
      {#each issues as issue}
        <article class={`issue ${statusClass(issue.status)}`}>
          <div class="issue-top"><span class={`status ${statusClass(issue.status)}`}>{statusLabel(issue.status)}</span><strong>{issue.target_name}</strong></div>
          {#if issue.host}<span class="host">{issue.host}</span>{/if}
          <p>{issue.summary}</p>
          <div class="metrics">
            <span>Available: {formatMemoryGB(issue.measurements.available_gb)} ({formatPercent(issue.measurements.available_percent)})</span>
            <span>Free: {formatMemoryGB(issue.measurements.free_gb)} ({formatPercent(issue.measurements.free_percent)})</span>
          </div>
          {#if issue.findings?.length}<p class="finding">{issue.findings[0].message}</p>{/if}
        </article>
      {/each}
    </div>
  {/if}
</section>

<style>
  .memory-issues { display: grid; gap: 16px; }
  h2, p { margin: 0; }
  h2 { font-size: 20px; }
  .eyebrow { margin-bottom: 4px; color: #6b7280; font-size: 11px; letter-spacing: .08em; text-transform: uppercase; }
  .muted, .host { color: #667085; font-size: 13px; }
  .muted { margin-top: 4px; }
  .empty { display: grid; gap: 5px; padding: 28px; border: 1px dashed #ccd5e3; border-radius: 9px; color: #667085; }
  .empty strong { color: #172033; }
  .issue-list { display: grid; gap: 9px; }
  .issue { display: grid; gap: 6px; padding: 14px; border: 1px solid #e1e7f0; border-left-width: 4px; border-radius: 9px; }
  .issue.warning { border-left-color: #d69219; }
  .issue.critical { border-left-color: #d92d20; }
  .issue.unknown { border-left-color: #7f56d9; }
  .issue-top { display: flex; align-items: center; gap: 10px; }
  .status { font-size: 11px; font-weight: 700; letter-spacing: .04em; }
  .ok { color: #137a45; }
  .warning { color: #9a5a00; }
  .critical { color: #b42318; }
  .unknown { color: #5f4a9d; }
  .metrics { display: flex; flex-wrap: wrap; gap: 12px; color: #475467; font-size: 12px; }
  .finding { color: #9a5a00; font-size: 12px; }
</style>
