<script lang="ts">
  import { cn } from "../../../utils";

  export let value = "";
  export let className = "";
  export let blurHandler: ((event: FocusEvent) => void) | undefined = undefined;
</script>

<select class={cn("ui-select", className)} bind:value {...$$restProps} on:change on:focus on:blur={blurHandler} on:keydown>
  <slot />
</select>
