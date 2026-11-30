<script lang="ts">
  export let message = "";
</script>

{#if message}
  <p class="inline-field-error" role="alert">{message}</p>
{/if}

<style>
  .inline-field-error { margin: 0; color: var(--health-critical) !important; font-size: 11px; line-height: 1.45; }
</style>
