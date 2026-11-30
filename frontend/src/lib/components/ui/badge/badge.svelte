<script lang="ts">
  import { cn } from "../../../utils";

  export let tone: "neutral" | "info" | "positive" | "warning" | "critical" = "neutral";
  export let className = "";
</script>

<span class={cn("ui-badge", `ui-badge-${tone}`, className)} {...$$restProps}>
  <slot />
</span>
