<script lang="ts">
  import { RefreshCw } from "@lucide/svelte";
  import { cn } from "../../../utils";
  import Alert from "../alert/alert.svelte";
  import Button from "../button/button.svelte";

  export let tone: "info" | "warning" | "critical" = "critical";
  export let title = "ไม่สามารถโหลดข้อมูลได้";
  export let retrying = false;
  export let className = "";
  export let onRetry: () => void | Promise<void> = () => undefined;
</script>

<Alert {tone} {title} className={cn("retry-alert", className)}>
  <div class="retry-alert-content">
    <div class="retry-alert-message"><slot /></div>
    <Button variant="outline" size="sm" disabled={retrying} on:click={onRetry}>
      <RefreshCw size={13} aria-hidden="true" class={retrying ? "retrying" : ""} />
      {retrying ? "กำลังลองอีกครั้ง…" : "ลองอีกครั้ง"}
    </Button>
  </div>
</Alert>

<style>
  .retry-alert-content { display: flex; align-items: center; justify-content: space-between; gap: 14px; }
  .retry-alert-message { min-width: 0; }
  :global(.retrying) { animation: retry-spin .8s linear infinite; }
  @keyframes retry-spin { to { transform: rotate(360deg); } }
  @container app-content (max-width: 620px) { .retry-alert-content { align-items: stretch; flex-direction: column; } }
</style>
