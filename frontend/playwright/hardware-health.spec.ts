import { expect, test } from "@playwright/test";
import { installReferenceFixture } from "./reference-fixture";

test("saves Hardware asset fields and shows when the device reports different values", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 1000 });
  await installReferenceFixture(page);
  await page.goto("/");
  await page.evaluate(() => {
    type SavedTarget = { id: string; configuration: Record<string, string> };
    const bridge = (window as unknown as { infraHealth: {
      listTargets: () => Promise<SavedTarget[]>;
      saveTarget: (target: SavedTarget) => Promise<{ target: SavedTarget; validationErrors: [] }>;
    } }).infraHealth;
    const originalTargets = bridge.listTargets;
    let saved: SavedTarget | undefined;
    bridge.listTargets = async () => (await originalTargets()).map((target) => saved?.id === target.id ? saved : target);
    bridge.saveTarget = async (target) => {
      saved = target;
      return { target, validationErrors: [] };
    };
  });
  await page.getByRole("button", { name: "ทำงาน การจัดการฮาร์ดแวร์", exact: true }).click();
  await page.getByRole("button", { name: "ตั้งค่า", exact: true }).click();
  const target = page.locator("#stored-targets-panel tr").filter({ hasText: "hardware-rack-01" });
  await target.getByRole("button", { name: "แก้ไข", exact: true }).click();
  await page.getByLabel("Asset ID", { exact: true }).fill("ASSET-123");
  await page.getByLabel("Vendor", { exact: true }).fill("Registered vendor");
  await page.getByLabel("Model", { exact: true }).fill("Registered model");
  await page.getByLabel("Serial Number", { exact: true }).fill("SERIAL-123");
  await page.getByRole("button", { name: "อัปเดต Target", exact: true }).click();
  await expect(page.getByLabel("Asset ID", { exact: true })).toBeHidden();
  await target.getByRole("button", { name: "แก้ไข", exact: true }).click();
  await expect(page.getByLabel("Serial Number", { exact: true })).toHaveValue("SERIAL-123");
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "ระบบ", exact: true }).click();
  await expect(page.getByRole("tab", { name: /ฮาร์ดแวร์/ })).toHaveAttribute("aria-selected", "true");
  const row = page.getByRole("row").filter({ hasText: "ASSET-123" });
  await expect(row).toContainText("Registered vendor");
  await expect(row).toContainText("อุปกรณ์รายงาน HPE");
  await expect(row).toContainText("Registered model");
  await expect(row).toContainText("อุปกรณ์รายงาน ProLiant DL380");
});

test("saves the optional Network scope only from an HPE iLO Target", async ({page}) => {
  await installReferenceFixture(page);
  await page.goto("/");
  await page.evaluate(() => {
    const state = window as unknown as { infraHealth: Record<string, unknown>; savedHardware?: Record<string, unknown> };
    state.infraHealth.saveTarget = async (input: Record<string, unknown>) => {
      state.savedHardware = input;
      return { target: input, validationErrors: [] };
    };
  });
  await page.getByRole("button", {name:"ตั้งค่า", exact:true}).click();
  await page.locator("#stored-targets-panel tr").filter({hasText:"hardware-rack-01"}).getByRole("button", {name:"แก้ไข", exact:true}).click();
  await page.getByText("ตั้งค่าขั้นสูง", {exact:false}).first().click();
  const option = page.getByRole("switch", {name:"Network เป็นข้อมูลเสริมเมื่อ iLO ไม่พบ AMS", exact:true});
  await expect(option).toHaveCount(0);
  await page.getByLabel("แพลตฟอร์ม", {exact:true}).fill("ilo-redfish");
  await expect(option).toHaveAttribute("aria-checked", "false");
  await option.click();
  await page.getByRole("button", {name:"อัปเดต Target", exact:true}).click();
  await expect.poll(() => page.evaluate(() => (window as unknown as {savedHardware?: {configuration?: Record<string, string>}}).savedHardware?.configuration?.optionalNetworkWithoutAMS)).toBe("true");
});

test("selects and removes a discovered unused port without changing the platform", async ({page}) => {
  await installReferenceFixture(page,{hardwarePorts:true});
  await page.goto("/");
  await page.evaluate(() => {
    const state=window as unknown as {infraHealth:Record<string,unknown>;savedHardware?:Record<string,unknown>};
    state.infraHealth.saveTarget=async (input:Record<string,unknown>)=>{
      state.savedHardware=input;
      return {target:input,validationErrors:[]};
    };
  });
  await page.getByRole("button",{name:"ตั้งค่า",exact:true}).click();
  await page.locator("#stored-targets-panel tr").filter({hasText:"hardware-rack-01"}).getByRole("button",{name:"แก้ไข",exact:true}).click();
  await page.getByText("ตั้งค่าขั้นสูง",{exact:false}).first().click();
  const port=page.getByRole("switch",{name:"NIC Port 2",exact:true});
  await expect(port).toBeVisible();
  await port.click();
  await expect(port).toHaveAttribute("aria-checked","true");
  await port.click();
  await expect(port).toHaveAttribute("aria-checked","false");
  await port.click();
  await page.getByRole("button",{name:"อัปเดต Target",exact:true}).click();
  await expect.poll(()=>page.evaluate(()=>(window as unknown as {savedHardware?:{configuration?:Record<string,string>}}).savedHardware?.configuration?.unusedPortIds)).toBe('["/redfish/v1/Chassis/rack/NetworkAdapters/nic/NetworkPorts/2"]');
});

test("shows simple device counts and readable problems before technical details", async ({page})=>{
  await page.setViewportSize({width:1440,height:1000});
  await installReferenceFixture(page,{hardwareSummary:true});
  await page.goto("/");
  await page.getByRole("button",{name:"ทำงาน การจัดการฮาร์ดแวร์",exact:true}).click();
  await page.getByRole("button",{name:"ระบบ",exact:true}).click();
  await page.getByRole("tab",{name:/ฮาร์ดแวร์/}).click();
  await page.getByRole("button",{name:"ตรวจสอบ hardware-rack-01",exact:true}).click();
  const inspector=page.locator("#systems-result-inspector");
  const overview=inspector.getByTestId("hardware-overview");
  await expect(overview).toContainText("พบอุปกรณ์ 20 ชิ้น");
  await expect(overview.getByTestId("hardware-group-cpu")).toContainText("2 ตัว");
  await expect(overview.getByTestId("hardware-group-memory")).toContainText("8 แถว");
  await expect(overview.getByTestId("hardware-group-disk")).toContainText("4 ลูก");
  await expect(overview.getByRole("region",{name:"สิ่งที่ควรตรวจสอบ"})).toContainText("ไม่ได้เชื่อมต่อ");
  await expect(inspector.getByTestId("structured-result-details")).not.toBeVisible();
  await expect(inspector.getByText("NIC_STATE_INTERNAL_DETAIL",{exact:true})).not.toBeVisible();
  await inspector.screenshot({path:"../.tooling/diagnostics/friendly-hardware-details.png"});
  await overview.getByTestId("hardware-group-memory").locator("summary").click();
  await expect(overview.getByText("RAM ช่อง 1 (CPU 1)",{exact:true})).toBeVisible();
  await inspector.getByText("ข้อมูลทางเทคนิค (สำหรับผู้ดูแล)",{exact:true}).click();
  await expect(inspector.getByText("NIC_STATE_INTERNAL_DETAIL",{exact:true})).toBeVisible();
});

test("shows 24 unique SAN ports, 8 connected and 16 disconnected, separately from nine temperature sensors",async({page})=>{
  await page.setViewportSize({width:1440,height:1000});
  await installReferenceFixture(page,{fabricPorts:true});
  await page.goto("/");
  await page.getByRole("button",{name:"ทำงาน การจัดการฮาร์ดแวร์",exact:true}).click();
  await page.getByRole("button",{name:"ระบบ",exact:true}).click();
  await page.getByRole("tab",{name:/ฮาร์ดแวร์/}).click();
  await page.getByRole("button",{name:"ตรวจสอบ hardware-rack-01",exact:true}).click();
  const inspector=page.locator("#systems-result-inspector");
  const overview=inspector.getByTestId("hardware-overview");
  await expect(overview.getByText("ทั้งหมด 24 พอร์ต",{exact:true})).toBeVisible();
  await expect(overview.getByText("เชื่อมต่อ 8 · ไม่ได้เชื่อมต่อ 16",{exact:true}).first()).toBeVisible();
  await expect(overview.getByTestId("hardware-group-temperature")).toContainText("9 จุด");
  await expect(overview.getByTestId("hardware-group-fan")).toContainText("4 ตัว");
  await expect(overview.getByTestId("hardware-group-power")).toContainText("1 ชุด");
  await inspector.screenshot({path:"../.tooling/diagnostics/fabric-port-summary.png"});
  const ports=overview.getByTestId("hardware-group-port");
  await ports.locator("summary").click();
  await expect(ports.locator(".part-list > li")).toHaveCount(24);
  expect(await ports.locator(".part-list strong").allTextContents()).toEqual(Array.from({length:24},(_,index)=>`พอร์ต ${index}`));
  await expect(ports).not.toContainText("Sensor");
});
