<script lang="ts">
  import { cn } from "../../../utils";

  export let value: number | undefined = 0;
  export let max = 100;
  export let label = "Progress";
  export let className = "";

  $: percentage = value === undefined ? undefined : Math.min(100, Math.max(0, (value / max) * 100));
</script>

<div
  class={cn("ui-progress", className)}
  role="progressbar"
  aria-label={label}
  aria-valuemin="0"
  aria-valuemax={max}
  aria-valuenow={value}
>
  <span class="ui-progress-value" class:ui-progress-indeterminate={percentage === undefined} style={percentage === undefined ? undefined : `width: ${percentage}%`}></span>
</div>
