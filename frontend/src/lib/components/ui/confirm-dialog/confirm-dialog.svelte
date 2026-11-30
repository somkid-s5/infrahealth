<script lang="ts">
  import { tick } from "svelte";
  import { cn } from "../../../utils";
  import Button from "../button/button.svelte";

  export let open = false;
  export let title = "ยืนยันการดำเนินการ";
  export let description = "โปรดตรวจสอบการดำเนินการนี้ก่อนยืนยัน";
  export let confirmLabel = "ยืนยัน";
  export let cancelLabel = "ยกเลิก";
  export let busy = false;
  export let className = "";
  export let onConfirm: () => void | Promise<void> = () => undefined;
  export let onCancel: () => void = () => undefined;

  let dialog: HTMLDivElement | null = null;
  let cancelButton: HTMLButtonElement | null = null;
  let wasOpen = false;
  let previousFocus: HTMLElement | null = null;

  $: if (open && !wasOpen) {
    wasOpen = true;
    previousFocus = typeof document !== "undefined" && document.activeElement instanceof HTMLElement ? document.activeElement : null;
    void focusDialog();
  }

  $: if (!open && wasOpen) {
    wasOpen = false;
    setTimeout(() => previousFocus?.focus(), 0);
    previousFocus = null;
  }

  async function focusDialog() {
    await tick();
    cancelButton?.focus();
  }

  function handleKeydown(event: KeyboardEvent) {
    if (event.key === "Escape" && !busy) {
      event.preventDefault();
      onCancel();
    }
    if (event.key !== "Tab") return;
    const focusable = dialog?.querySelectorAll<HTMLElement>("button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex='-1'])") ?? [];
    if (focusable.length === 0) return;
    const first = focusable[0];
    const last = focusable[focusable.length - 1];
    if (event.shiftKey && document.activeElement === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && document.activeElement === last) {
      event.preventDefault();
      first.focus();
    }
  }
</script>

{#if open}
  <div class="dialog-backdrop" role="presentation" on:click={() => !busy && onCancel()}>
    <div
      bind:this={dialog}
      class={cn("confirm-dialog", className)}
      role="alertdialog"
      aria-modal="true"
      aria-labelledby="confirm-dialog-title"
      aria-describedby="confirm-dialog-description"
      tabindex="-1"
      on:click|stopPropagation
      on:keydown={handleKeydown}
    >
      <div class="confirm-dialog-copy">
        <h2 id="confirm-dialog-title">{title}</h2>
        <p id="confirm-dialog-description">{description}</p>
      </div>
      <div class="confirm-dialog-actions">
        <Button bind:buttonRef={cancelButton} variant="outline" disabled={busy} on:click={onCancel}>{cancelLabel}</Button>
        <Button variant="destructive" disabled={busy} on:click={onConfirm}>{busy ? "กำลังดำเนินการ…" : confirmLabel}</Button>
      </div>
    </div>
  </div>
{/if}

<style>
  .dialog-backdrop { position: fixed; z-index: 30; inset: 0; display: grid; place-items: center; padding: 24px; background: rgba(0, 0, 0, .68); }
  .confirm-dialog { width: min(440px, 100%); display: grid; gap: 22px; padding: 22px; border: 1px solid var(--console-border-strong); border-radius: var(--radius-console-lg); background: var(--console-chrome); box-shadow: 0 24px 70px rgba(0, 0, 0, .45); }
  .confirm-dialog-copy { display: grid; gap: 8px; }
  .confirm-dialog h2 { color: var(--console-text); font-size: 18px; }
  .confirm-dialog p { color: var(--console-text-2); font-size: 13px; line-height: 1.55; }
  .confirm-dialog-actions { display: flex; justify-content: flex-end; gap: 8px; flex-wrap: wrap; }
</style>
