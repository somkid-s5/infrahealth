<script lang="ts">
  import {
    formatDuration,
    formatTimestamp,
    historyRows,
    statusClass,
    statusLabel,
  } from "./view-model";
  import type { MemoryRunSnapshot } from "./types";

  export let snapshots: MemoryRunSnapshot[] = [];
  export let onExportJSON: ((snapshotId: string) => void) | undefined;
  export let onExportHTML: ((snapshotId: string) => void) | undefined;

  $: rows = historyRows(snapshots);
</script>

<section class="memory-history" aria-labelledby="memory-history-title">
  <header class="panel-heading">
    <div>
      <p class="eyebrow">Server Memory</p>
      <h2 id="memory-history-title">Recent Morning Runs</h2>
      <p class="muted">Display-safe Run Snapshots. Passwords, tokens, and private keys are never shown here.</p>
    </div>
    <span class="count" aria-label={`${rows.length} snapshots`}>{rows.length} snapshots</span>
  </header>

  {#if rows.length === 0}
    <div class="empty" role="status">
      <strong>No Server Memory snapshots yet</strong>
      <span>Run the checker to create the first immutable history record.</span>
    </div>
  {:else}
    <div class="table-wrap">
      <table>
        <thead>
          <tr><th>Time</th><th>Scope</th><th>Overall</th><th>Results</th><th>Issues</th><th>Duration</th><th><span class="sr-only">Export</span></th></tr>
        </thead>
        <tbody>
          {#each rows as row}
            <tr>
              <td>{formatTimestamp(row.completed_at)}</td>
              <td>{row.scope}</td>
              <td><span class={`status ${statusClass(row.status)}`}>{statusLabel(row.status)}</span></td>
              <td>{row.result_count}</td>
              <td class:has-issues={row.issue_count > 0}>{row.issue_count}</td>
              <td>{formatDuration(row.duration_ms)}</td>
              <td class="exports">
                <button type="button" on:click={() => onExportJSON?.(row.id)} aria-label={`Export ${row.id} as JSON`}>JSON</button>
                <button type="button" on:click={() => onExportHTML?.(row.id)} aria-label={`Export ${row.id} as HTML`}>HTML</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</section>

<style>
  .memory-history { display: grid; gap: 16px; }
  .panel-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; }
  h2, p { margin: 0; }
  h2 { font-size: 20px; }
  .eyebrow { margin-bottom: 4px; color: #6b7280; font-size: 11px; letter-spacing: .08em; text-transform: uppercase; }
  .muted { margin-top: 4px; color: #667085; font-size: 13px; }
  .count { color: #667085; font-size: 12px; white-space: nowrap; }
  .empty { display: grid; gap: 5px; padding: 28px; border: 1px dashed #ccd5e3; border-radius: 9px; color: #667085; }
  .empty strong { color: #172033; }
  .table-wrap { overflow-x: auto; border: 1px solid #e1e7f0; border-radius: 9px; }
  table { width: 100%; border-collapse: collapse; min-width: 760px; }
  th, td { padding: 11px 12px; border-bottom: 1px solid #e1e7f0; text-align: left; white-space: nowrap; }
  th { color: #667085; font-size: 11px; letter-spacing: .05em; text-transform: uppercase; }
  tr:last-child td { border-bottom: 0; }
  .status { font-size: 11px; font-weight: 700; letter-spacing: .04em; }
  .ok { color: #137a45; }
  .warning { color: #9a5a00; }
  .critical { color: #b42318; }
  .unknown { color: #5f4a9d; }
  .has-issues { color: #9a5a00; font-weight: 700; }
  .exports { display: flex; gap: 6px; }
  .exports button { border: 1px solid #ccd5e3; border-radius: 5px; background: white; color: #344054; cursor: pointer; padding: 4px 7px; font-size: 11px; }
  .exports button:hover, .exports button:focus-visible { border-color: #4263eb; color: #2947ba; }
  .sr-only { position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px; overflow: hidden; clip: rect(0, 0, 0, 0); white-space: nowrap; border: 0; }
</style>
