<script lang="ts">
  import Button from "../button/button.svelte";

  export let checked = false;
  export let label = "";
  export let description = "";
  export let onChange: (next: boolean) => void = () => undefined;

  function toggle() {
    onChange(!checked);
  }
</script>

<Button
  type="button"
  variant="ghost"
  className={`ui-toggle ${checked ? "ui-toggle-checked" : ""}`}
  role="switch"
  aria-checked={checked}
  aria-label={label}
  on:click={toggle}
>
  <span class="ui-toggle-track" aria-hidden="true"><span class="ui-toggle-thumb"></span></span>
  <span class="ui-toggle-copy"><strong>{label}</strong>{#if description}<small>{description}</small>{/if}</span>
</Button>
