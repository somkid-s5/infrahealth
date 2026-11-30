<script lang="ts">
  import { cn } from "../../../utils";

  export let tone: "neutral" | "info" | "positive" | "warning" | "critical" = "neutral";
  export let title = "";
  export let className = "";
</script>

<div class={cn("ui-alert", `ui-alert-${tone}`, className)} role={tone === "critical" ? "alert" : "status"}>
  {#if title}<strong>{title}</strong>{/if}
  <slot />
</div>
