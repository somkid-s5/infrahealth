<script lang="ts">
  import { cn } from "../../../utils";

  export let className = "";
</script>

<div class={cn("ui-scroll-area", className)}>
  <slot />
</div>
