<script lang="ts">
  import { cn } from "../../../utils";

  export let variant: "default" | "secondary" | "ghost" | "destructive" | "outline" = "default";
  export let size: "sm" | "default" | "lg" | "icon" = "default";
  export let type: "button" | "submit" | "reset" = "button";
  export let disabled = false;
  export let className = "";
  export let ariaLabel: string | undefined = undefined;
  export let buttonRef: HTMLButtonElement | null = null;
</script>

<button
  bind:this={buttonRef}
  class={cn("ui-button", `ui-button-${variant}`, `ui-button-${size}`, className)}
  {type}
  {disabled}
  aria-label={ariaLabel}
  {...$$restProps}
  on:click
  on:focus
  on:blur
  on:keydown
>
  <slot />
</button>
