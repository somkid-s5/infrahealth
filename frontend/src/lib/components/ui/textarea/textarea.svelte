<script lang="ts">
  import { cn } from "../../../utils";

  export let value = "";
  export let className = "";
  export let blurHandler: ((event: FocusEvent) => void) | undefined = undefined;
</script>

<textarea class={cn("ui-textarea", className)} bind:value {...$$restProps} on:input on:change on:focus on:blur={blurHandler} on:keydown></textarea>
