<script lang="ts">
  import { Button, Input } from "../lib/components/ui";
  import type { DesktopConsoleService } from "./service";
  export let service: DesktopConsoleService;
  export let running = false;
  export let onImported: () => Promise<void>;
  let password = "";
  let confirmation = "";
  let file: File | undefined;
  let busy = false;
  let message = "";
  let error = "";
  async function transfer(mode: "export" | "import") {
    busy = true; message = ""; error = "";
    try {
      if (mode === "export") {
        if (password !== confirmation) throw new Error("รหัสผ่านยืนยันไม่ตรงกัน");
        const result = await service.saveConfigurationExport(password);
        if (result.status === "saved") message = "ส่งออก Config พร้อม Targets และ Credentials แล้ว: " + result.path;
      } else {
        if (!file) throw new Error("กรุณาเลือกไฟล์ Config");
        if (file.size > 4 * 1024 * 1024) throw new Error("ไฟล์ Config ต้องไม่เกิน 4 MB");
        const result = await service.importConfiguration(await file.text(), password);
        message = `นำเข้า ${result.targetsAdded} Targets และ ${result.profilesAdded} Credential Profiles · มีอยู่แล้ว ${result.targetsSkipped} Targets`;
        await onImported();
      }
      password = ""; confirmation = "";
    } catch (cause) {
      const detail = cause instanceof Error ? cause.message : String(cause);
      error = /password is incorrect|file is damaged/.test(detail) ? "รหัสผ่านไม่ถูกต้อง หรือไฟล์เสียหาย" : /conflict/.test(detail) ? "Config หรือ Credentials ขัดแย้งกับข้อมูลเดิม กรุณาตรวจชื่อรายการก่อนนำเข้า" : /credential profile is unavailable/.test(detail) ? "มี Credential Profile ที่ยังไม่มีข้อมูล กรุณาใส่ Credentials ให้ครบก่อนส่งออก" : /invalid|unsupported|missing/.test(detail) ? "ไฟล์ Config หรือข้อมูลภายในไม่ถูกต้อง" : /active run/.test(detail) ? "กรุณารอการตรวจเสร็จก่อนนำเข้า Config" : /password must/.test(detail) ? "รหัสผ่านต้องมีอย่างน้อย 8 ตัวอักษร" : "ดำเนินการไม่สำเร็จ " + detail;
    } finally { busy = false; }
  }
</script>

<section class="panel transfer-panel" aria-label="นำเข้าและส่งออก Config">
  <div><strong>นำเข้า / ส่งออก Config ทั้งชุด</strong><p>รวม Targets, Credentials และ SSH fingerprints ที่เชื่อถือไว้ ไฟล์เข้ารหัสด้วยรหัสผ่าน รับไฟล์จากผู้ดูแลที่เชื่อถือได้เท่านั้น</p></div>
  <div class="transfer-fields">
    <label>รหัสผ่านไฟล์ Config<Input type="password" autocomplete="new-password" bind:value={password} placeholder="อย่างน้อย 8 ตัวอักษร" /></label>
    <label>ยืนยันรหัสผ่านสำหรับ Export<Input type="password" autocomplete="new-password" bind:value={confirmation} /></label>
    <label>ไฟล์ที่จะ Import<Input type="file" accept=".json,application/json" on:change={(event) => { file = (event.currentTarget as HTMLInputElement).files?.[0]; error = ""; }} /></label>
  </div>
  <div class="transfer-actions">
    <Button size="sm" disabled={busy || running || [...password].length < 8 || password !== confirmation} on:click={() => transfer("export")}>Export Config ทั้งชุด</Button>
    <Button size="sm" variant="outline" disabled={busy || running || !file || !password} on:click={() => transfer("import")}>Import Config ทั้งชุด</Button>
    {#if busy}<span role="status">กำลังดำเนินการ…</span>{/if}
  </div>
  <small>Import เพิ่มรายการที่ยังไม่มี ข้อมูลซ้ำจะข้าม หากขัดแย้งจะหยุดทั้งชุด · ส่งรหัสผ่านแยกจากไฟล์</small>
  {#if error}<p class="transfer-error" role="alert">{error}</p>{/if}
  {#if message}<p role="status">{message}</p>{/if}
</section>

<style>
  .transfer-panel { padding: 12px; display: grid; gap: 9px; margin-bottom: 12px; }
  p { margin: 4px 0 0; font-size: 11px; overflow-wrap: anywhere; }
  .transfer-fields { display: grid; grid-template-columns: 1fr 1fr 1.4fr; gap: 10px; }
  label { display: grid; min-width: 0; gap: 4px; font-size: 11px; }
  .transfer-actions { display: flex; align-items: center; gap: 8px; }
  small { font-size: 10px; color: var(--console-muted); }
  .transfer-error { color: var(--health-critical); }
</style>
