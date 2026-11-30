<script lang="ts">
  import { Tooltip as BitsTooltip } from "bits-ui";
  import type { Snippet } from "svelte";

  let { content = "", children: triggerContent }: { content?: string; children?: Snippet } = $props();
</script>

<BitsTooltip.Provider delayDuration={500}>
  <BitsTooltip.Root>
    {#snippet children()}
      <BitsTooltip.Trigger class="ui-tooltip-trigger">
        {#if triggerContent}{@render triggerContent()}{/if}
      </BitsTooltip.Trigger>
      <BitsTooltip.Content class="ui-tooltip-content">{content}</BitsTooltip.Content>
    {/snippet}
  </BitsTooltip.Root>
</BitsTooltip.Provider>
