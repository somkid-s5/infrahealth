<script lang="ts">
  import { Separator as BitsSeparator } from "bits-ui";

  export let orientation: "horizontal" | "vertical" = "horizontal";
  export let className = "";
</script>

<BitsSeparator.Root class={`ui-separator ui-separator-${orientation} ${className}`} orientation={orientation} />
