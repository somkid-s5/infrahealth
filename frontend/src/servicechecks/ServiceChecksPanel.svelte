<script lang="ts">
  import type { ServiceChecksResult } from './types';
  import { componentLabel, componentRows, resultState, statusClass, statusLabel } from './view-model';

  export let result: ServiceChecksResult | null = null;
  export let running = false;
  export let onRun: (() => void) | undefined;
  export let onTestConnection: ((componentId: string) => void) | undefined;

  $: state = resultState(result);
  $: rows = result ? componentRows(result) : [];
</script>

<section class="service-checks-panel" aria-labelledby="service-checks-title">
  <header class="service-checks-header">
    <div>
      <p class="eyebrow">Health Checker</p>
      <h2 id="service-checks-title">Service Checks Morning Check</h2>
      <p class="subtitle">WebLogic, host capacity/ZFS, inbound files, and bank API data.</p>
    </div>
    <div class="actions">
      <button type="button" class="secondary" on:click={() => onRun?.()} disabled={running} aria-label="Run Service Checks checker">
        {running ? 'Running…' : 'Run Service Checks'}
      </button>
    </div>
  </header>

  {#if state === 'empty'}
    <div class="state empty" role="status">
      <strong>No Service Checks result yet</strong>
      <span>Configure a component and run a read-only morning check.</span>
    </div>
  {:else if state === 'loading'}
    <div class="state loading" role="status" aria-live="polite">Collecting Service Checks evidence…</div>
  {:else}
    <div class="summary" aria-live="polite">
      <span class:partial={result?.partial} class={`status ${statusClass(result?.status ?? 'UNKNOWN')}`}>
        {statusLabel(result?.status ?? 'UNKNOWN')}
      </span>
      <span>{result?.summary}</span>
      {#if result?.partial}<span class="partial-note">Partial evidence — inspect each component.</span>{/if}
    </div>

    <div class="component-list">
      {#each rows as row}
        <article class="component-card" class:partial={row.partial}>
          <div class="component-main">
            <div class="component-heading">
              <h3>{row.label}</h3>
              <span class={`status ${statusClass(row.status)}`}>{statusLabel(row.status)}</span>
            </div>
            <p class="address">{row.address || 'Address not provided'}</p>
            <p class="summary-text">{row.summary}</p>
            {#if row.risk}<p class="transport-warning" role="note">{row.risk}</p>{/if}
          </div>
          <button type="button" class="link-button" on:click={() => onTestConnection?.(row.id)} disabled={running}>
            Test connection
          </button>
        </article>
      {/each}
    </div>
  {/if}
</section>

<style>
  .service-checks-panel { display: grid; gap: 16px; }
  .service-checks-header, .component-heading, .summary, .component-card { display: flex; align-items: center; }
  .service-checks-header { justify-content: space-between; gap: 16px; }
  .eyebrow { margin: 0 0 4px; font-size: 11px; text-transform: uppercase; letter-spacing: .08em; color: #6b7280; }
  h2, h3, p { margin: 0; }
  h2 { font-size: 20px; }
  h3 { font-size: 14px; }
  .subtitle, .address, .summary-text { color: #667085; font-size: 13px; }
  .subtitle { margin-top: 4px; }
  .actions button, .link-button { cursor: pointer; }
  .secondary { border: 1px solid #ccd5e3; border-radius: 7px; padding: 8px 12px; background: white; }
  .state { border: 1px dashed #ccd5e3; border-radius: 9px; padding: 28px; display: grid; gap: 6px; color: #667085; }
  .state strong { color: #172033; }
  .summary { gap: 10px; flex-wrap: wrap; padding: 12px 14px; background: #f7f9fc; border-radius: 8px; }
  .status { font-size: 11px; font-weight: 700; letter-spacing: .04em; }
  .service-status-ok { color: #137a45; }
  .service-status-warning { color: #9a5a00; }
  .service-status-critical { color: #b42318; }
  .service-status-unknown { color: #5f4a9d; }
  .partial-note, .transport-warning { color: #9a5a00; font-size: 12px; }
  .component-list { display: grid; gap: 8px; }
  .component-card { justify-content: space-between; gap: 14px; border: 1px solid #e1e7f0; border-radius: 9px; padding: 14px; }
  .component-card.partial { border-color: #efc98d; }
  .component-main { min-width: 0; display: grid; gap: 5px; }
  .component-heading { gap: 10px; }
  .address { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .link-button { border: 0; background: transparent; color: #4263eb; white-space: nowrap; }
  button:disabled { cursor: not-allowed; opacity: .55; }
</style>
