<script lang="ts">
  import type { SystemsDetailRow } from "./common";
  import { detailLabel, detailSections } from "./detail-sections";
  export let details: readonly SystemsDetailRow[] = [];
  $: sections = detailSections(details);
</script>

<div class="result-details" data-testid="structured-result-details">
  {#each sections as section (section.key)}
    <section class="detail-section">
      <h4>{section.title}</h4>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex (Scrollable tables need keyboard focus for arrow-key scrolling.) -->
      <div class="detail-table-scroll" role="region" aria-label={section.title} tabindex="0">
        <table>
          <thead><tr>{#each section.columns as column}<th>{detailLabel(column)}</th>{/each}</tr></thead>
          <tbody>{#each section.rows as row}<tr>{#each section.columns as column}
            <td class:healthy={/^(OK|OPEN|READ WRITE|ONLINE|NORMAL)$/i.test(row[column] ?? "")} class:attention={/^(WARNING|CRITICAL|UNKNOWN|FAIL|DEGRADED|EXPIRED|LOCKED)$/i.test(row[column] ?? "")}>{row[column] ?? "—"}</td>
          {/each}</tr>{/each}</tbody>
        </table>
      </div>
    </section>
  {/each}
</div>

<style>
  .result-details { display: grid; gap: 10px; min-width: 0; }
  .detail-section { min-width: 0; }
  h4 { margin: 0 0 5px; font-size: 12px; color: var(--console-info); }
  .detail-table-scroll { min-width: 0; overflow: auto; border: 1px solid var(--console-border-soft); border-radius: 5px; }
  table { width: 100%; border-collapse: collapse; font-size: 11px; text-align: left; }
  th, td { padding: 5px 7px; border-bottom: 1px solid var(--console-border-soft); vertical-align: top; }
  th { color: var(--console-muted); font-size: 10px; white-space: nowrap; }
  td { color: var(--console-text-2); overflow-wrap: anywhere; line-height: 1.5; }
  tbody tr:last-child td { border-bottom: 0; }
  td.healthy { color: var(--health-ok); font-weight: 700; }
  td.attention { color: var(--health-warning); font-weight: 700; }
</style>
