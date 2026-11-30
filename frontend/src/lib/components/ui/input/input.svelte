<script lang="ts">
  import { cn } from "../../../utils";

  export let value = "";
  export let type = "text";
  export let className = "";
  export let blurHandler: ((event: FocusEvent) => void) | undefined = undefined;
</script>

<input class={cn("ui-input", className)} bind:value {...$$restProps} {type} on:input on:change on:focus on:blur={blurHandler} on:keydown />
