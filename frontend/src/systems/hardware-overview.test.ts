import { describe, expect, it } from "vitest";
import { hardwareOverview } from "./hardware-overview";
import type { PersistedResult } from "../shell/pages/types";

function result(): PersistedResult {
  return { targetID:"hardware",targetName:"Server",checkerKey:"hardware.management",status:"OK",summary:"raw technical summary",durationMillis:1,partial:false,measurements:[{name:"platform",value:"iLO Redfish"}],findings:[],evidence:[{label:"hardware.coverage",value:JSON.stringify(["processors","memory","storage","power","thermal","network"].map((id)=>({id,status:"OK"})))}] };
}
function add(value: PersistedResult, id: string, kind: string, name: string, status="OK", extra: Record<string,string>={}) {
  for (const [key,item] of Object.entries({kind,name,status,...extra})) value.evidence.push({label:`component.${id}.${key}`,value:item});
}

describe("friendly hardware overview",()=>{
  it("shows a healthy vendor verdict and retains a critical port in details", () => {
    const value = result();
    value.checkerVersion = "hardware/16";
    value.evidence.push({ label: "hardware.overall-source", value: "ssh:mapsdb --show" });
    add(value, "port11", "port", "Port 11", "CRITICAL", { state: "Laser_Flt" });
    expect(hardwareOverview(value)).toMatchObject({
      headline: "สุขภาพรวมที่อุปกรณ์รายงาน · ปกติ", overallSource: "ssh:mapsdb --show", componentFallback: false,
    });
    expect(hardwareOverview(value).problems.join(" ")).toContain("Laser_Flt");
    value.evidence = value.evidence.filter(entry => entry.label !== "hardware.overall-source");
    expect(hardwareOverview(value).componentFallback).toBe(true);
  });

  it("uses persisted coverage for overall completeness and storage controller health",()=>{
    const value=result();value.checkerVersion="hardware/14";
    add(value,"/redfish/v1/Systems/1/Storage/1/controller1","controller","Storage Controller 1");
    add(value,"/redfish/v1/Systems/1/Storage/1/controller2","controller","Storage Controller 2");
    const view=hardwareOverview(value);
    expect(view.incomplete).toBe(false);
    expect(view.groups.find(g=>g.key==="controller")?.status).toBe("OK");
  });
  it("shows incomplete coverage reasons and keeps laser and licensing distinct",()=>{
    const value=result();value.status="CRITICAL";value.partial=true;
    value.findings=[{code:"ilo-ams-not-detected",severity:"UNKNOWN",title:"iLO ไม่พบ AMS",detail:"Network ไม่ครบ"}];
    add(value,"port11","port","Port 11","CRITICAL",{state:"Laser_Flt",details:"Ports on Demand license not assigned or reserved yet",link_status:"LinkDown"});
    const view=hardwareOverview(value);
    expect(view.problems.join(" ")).toContain("iLO ไม่พบ AMS");
    expect(view.problems.join(" ")).toContain("Laser_Flt");
    expect(view.problems.join(" ")).toContain("Ports on Demand");
    expect(view.headline).toContain("ทันที");
  });
  it("shows scoped health without claiming skipped network health", () => {
    const value = result();
    const evidence = value.evidence.find(item => item.label === "hardware.coverage")!;
    const coverage: Array<{ id: string; status: string }> = JSON.parse(evidence.value ?? "[]");
    evidence.value = JSON.stringify(coverage.map(check => check.id === "network" ? { ...check, status: "UNKNOWN", skipped: true } : check));
    expect(hardwareOverview(value)).toMatchObject({
      headline: "ปกติ · ตรวจครบตามขอบเขต", incomplete: false, networkOutsideScope: true,
    });
    value.partial = true;
    expect(hardwareOverview(value).incomplete).toBe(true);
  });

  it("keeps an unreported iLO adapter and port visible without claiming individual health",()=>{
    const value=result();value.checkerVersion="hardware/12";
    for(const [id,kind,name] of [["cpu","cpu","CPU 1"],["ram","memory","RAM 1"],["disk","disk","Disk 1"],["power","power","Power 1"],["fan","fan","Fan 1"],["temp","temperature","Temp 1"]]) add(value,id,kind,name);
    add(value,"nic","controller","HP Ethernet Adapter","UNKNOWN",{informational:"true"});
    add(value,"port","port","Port 1","UNKNOWN",{informational:"true"});
    const view=hardwareOverview(value);
    expect(view.incomplete).toBe(false);
    expect(view.groups.find(g=>g.key==="network")?.parts[0].note).toContain("ไม่รายงานสุขภาพรายชิ้น");
    expect(view.groups.find(g=>g.key==="port")?.parts[0].note).toContain("ไม่รายงานสุขภาพรายพอร์ต");
    expect(view.headline).toBe("ไม่พบปัญหาจากข้อมูลสุขภาพที่อุปกรณ์รายงาน");
  });
  it("shows all 3PAR health report items and counts",()=>{
    const value=result();value.status="WARNING";value.checkerVersion="hardware/10";
    value.findings=[
      {code:"threepar-checkhealth-alert-1",title:"Alert: New alerts",detail:"Reported count: 4",severity:"WARNING"},
      {code:"threepar-checkhealth-file-2",title:"File: Filesystems which are over 90% full",detail:"Reported count: 1",severity:"WARNING"},
      {code:"threepar-checkhealth-port-3",title:"Port: Missing SFPs",detail:"Reported count: 1",severity:"WARNING"}
    ];
    const text=hardwareOverview(value).problems.join(" ");
    expect(text).toContain("แจ้งเตือนใหม่ 4");expect(text).toContain("เกิน 90% 1");expect(text).toContain("SFP 1");
  });
  it("shows device-reported port faults even when the link is down",()=>{
    const value=result();value.checkerVersion="hardware/8";value.status="WARNING";
    add(value,"port1","port","Port 1","WARNING",{link_status:"LinkDown"});
    const view=hardwareOverview(value);
    expect(view.headline).toBe("พบอุปกรณ์ที่ควรตรวจสอบ");
    expect(view.problems.join(" ")).toContain("อุปกรณ์แจ้งเตือน");
  });
  it("shows connectivity-only ports without claiming their individual health",()=>{
    const value=result();value.checkerVersion="hardware/8";
    for(const [id,kind,name] of [["cpu","cpu","CPU 1"],["ram","memory","RAM 1"],["disk","disk","Disk 1"],["power","power","Power 1"],["fan","fan","Fan 1"],["nic","controller","NIC 1"],["temp","temperature","Temp 1"]]) add(value,id,kind,name);
    add(value,"port1","port","Port 1","UNKNOWN",{link_status:"LinkDown",informational:"true"});
    const view=hardwareOverview(value);
    expect(view.incomplete).toBe(false);
    expect(view.groups.find((g)=>g.key==="port")?.parts[0].note).toContain("ไม่รายงานสุขภาพรายพอร์ต");
    expect(view.headline).toBe("ไม่พบปัญหาจากข้อมูลสุขภาพที่อุปกรณ์รายงาน");
  });
  it("says everything is normal only when the component lists and health checks are complete",()=>{
    const value=result();
    for(const [id,kind,name] of [["cpu1","cpu","CPU 1"],["ram1","memory","DIMM 1"],["disk1","disk","Disk 1"],["power1","power","Power Supply 1"],["fan1","fan","Fan 1"],["/NetworkAdapters/1","controller","NIC 1"],["port1","port","Port 1"],["temp1","temperature","Temperature 1"]]) add(value,id,kind,name);
    value.evidence.push({label:"component.port1.link_status",value:"LinkUp"});
    const overview=hardwareOverview(value);
    expect(overview.incomplete).toBe(false);
    expect(overview.headline).toBe("อุปกรณ์ที่ตรวจพบปกติทั้งหมด");
    expect(overview.total).toBe(6);
  });
  it("counts physical parts without health summaries, empty RAM slots, redundancy or CPU temperature sensors",()=>{
    const value=result();
    add(value,"/redfish/v1/Systems/1/Processors/1","cpu","Processor 1");
    add(value,"/redfish/v1/Systems/1/Processors/1/","cpu","Processor 1");
    add(value,"summary","cpu","ProcessorSummary");
    add(value,"ram1","memory","proc1dimm1");
    add(value,"ram2","memory","proc1dimm2","UNKNOWN",{state:"Absent"});
    add(value,"disk1","disk","Disk 1");
    add(value,"redundancy","power","PowerSupply Redundancy Group 1");
    add(value,"sensor1","temperature","02-CPU 1");
    const overview=hardwareOverview(value);
    expect(overview.groups.find((g)=>g.key==="cpu")?.count).toBe(1);
    expect(overview.groups.find((g)=>g.key==="memory")?.count).toBe(1);
    expect(overview.groups.find((g)=>g.key==="memory")?.parts[0].name).toBe("RAM ช่อง 1 (CPU 1)");
    expect(overview.groups.find((g)=>g.key==="power")?.count).toBeNull();
    expect(overview.total).toBe(3);
  });
  it("does not present unreadable disks as zero disks or an all-clear",()=>{
    const value=result();value.partial=true;
    const overview=hardwareOverview(value);
    expect(overview.groups.find((g)=>g.key==="disk")?.count).toBeNull();
    expect(overview.headline).toBe("ยังสรุปว่าปกติทั้งหมดไม่ได้");
  });
  it("does not count voltage sensors as extra power supplies",()=>{
    const value=result();
    add(value,"power-1","power","Power Supply 1");add(value,"power-2","power","Power Supply 2");
    add(value,"voltage-1","environment","SysBrd 12V");add(value,"voltage-2","environment","SysBrd 5V");
    expect(hardwareOverview(value).groups.find((group)=>group.key==="power")?.count).toBe(2);
  });
  it("keeps a fully read fan healthy when CPU collection is incomplete",()=>{
    const value=result();value.partial=true;value.status="UNKNOWN";
    add(value,"fan1","fan","Fan 1");
    const overview=hardwareOverview(value);
    expect(overview.groups.find((g)=>g.key==="fan")?.status).toBe("OK");
    expect(overview.groups.find((g)=>g.key==="fan")?.statusText).toBe("ปกติเท่าที่อ่านได้");
    expect(overview.incomplete).toBe(true);
  });
  it("uses plain language for a disconnected port and retains adapter warnings",()=>{
    const value=result();value.status="WARNING";
    add(value,"/redfish/v1/Systems/1/BaseNetworkAdapters/2","controller","HPE Ethernet Adapter","WARNING");
    add(value,"mac:11:22:33:44:55:66","port","11:22:33:44:55:66","WARNING",{link_status:"LinkDown"});
    const overview=hardwareOverview(value);
    expect(overview.groups.find((g)=>g.key==="network")?.count).toBe(1);
    expect(overview.problems.join(" ")).toContain("ไม่ได้เชื่อมต่อ");
    expect(overview.problems.join(" ")).not.toContain("LinkDown");
    expect(overview.groups.find((g)=>g.key==="port")?.parts[0].status).toBe("WARNING");
  });
  it("keeps legacy critical findings visible without inventing component counts",()=>{
    const value=result();value.evidence=[];value.status="CRITICAL";
    value.findings=[{code:"REDFISH-FAN",title:"Fan health",detail:"Fan 3 is degraded",severity:"CRITICAL"}];
    const overview=hardwareOverview(value);
    expect(overview.legacy).toBe(true);
    expect(overview.total).toBe(0);
    expect(overview.problems).toContain("พัดลมมีปัญหา ควรตรวจสอบทันที");
  });
  it("does not assume a SAN switch contains CPU, RAM and disks to inventory",()=>{
    const value=result();value.measurements=[{name:"platform",value:"Fabric OS"}];value.evidence=[];
    expect(hardwareOverview(value).groups).toEqual([]);
  });
  it("does not count repeated OEM battery health containers as physical batteries",()=>{
    const value=result();
    add(value,"redfish:/Chassis/1/Oem/Hpe/SmartStorageBattery/container","storage","Oem.Hpe.SmartStorageBattery");
    add(value,"redfish:/Chassis/1/Oem/Hpe/SmartStorageBattery/item","storage","Oem.Hpe.SmartStorageBattery");
    expect(hardwareOverview(value).groups.find((group)=>group.key==="battery")).toBeUndefined();
    add(value,"/redfish/v1/Chassis/1/Batteries/1","storage","Storage battery 1");
    expect(hardwareOverview(value).groups.find((group)=>group.key==="battery")?.count).toBe(1);
  });
  it("shows all 24 switch ports with 8 connected and 16 disconnected, and keeps nine sensors separate",()=>{
    const value=result();value.checkerVersion="hardware/3";value.collectionMethod="Fabric OS named SSH";value.status="WARNING";
    value.measurements=[{name:"platform",value:"Fabric OS"}];value.evidence=[{label:"hardware.coverage",value:JSON.stringify(["ports","switchshow","tempshow","fanshow","psshow"].map((id)=>({id,status:"OK"})))}];
    for(let i=0;i<24;i++) {const up=i>=1&&i<=8;add(value,`ssh:switchshow/Port ${i}`,"port",`Port ${i}`,up?"OK":"WARNING",{link_status:up?"LinkUp":"LinkDown",state:up?"Online":"No_Module",details:up?"":"No Ports on Demand license"});}
    for(let i=1;i<=9;i++) add(value,`ssh:tempshow/Sensor ${i}`,"temperature",`Sensor ${i}`);
    const view=hardwareOverview(value);const ports=view.groups.find((group)=>group.key==="port")!;
    expect(view.switchPorts).toEqual({total:24,connected:8,disconnected:16,unknown:0});
    expect(ports.parts).toHaveLength(24);
    expect(new Set(ports.parts.map((part)=>part.name)).size).toBe(24);
    expect(ports.parts[0].name).toBe("พอร์ต 0");expect(ports.parts[23].name).toBe("พอร์ต 23");
    expect(view.groups.find((group)=>group.key==="temperature")?.count).toBe(9);
    expect(view.problems).toHaveLength(1);
    expect(view.problems[0]).toContain("ไม่ได้เชื่อมต่อ 16 พอร์ต");
  });
  it("does not claim an exact port total from older snapshots that dropped empty switch ports",()=>{
    const value=result();value.checkerVersion="hardware/2";value.collectionMethod="Fabric OS named SSH";
    value.measurements=[{name:"platform",value:"Fabric OS"}];
    for(let i=1;i<=9;i++) {add(value,`ssh:switchshow/Port ${i}`,"port",`Port ${i}`);add(value,`ssh:tempshow/Port ${i}`,"port",`Port ${i}`);}
    const view=hardwareOverview(value);
    const ports=view.groups.find((group)=>group.key==="port")!;
    expect(ports.count).toBeNull();expect(ports.parts).toHaveLength(9);
    expect(ports.statusText).toContain("กรุณาตรวจใหม่");
    expect(view.groups.find((group)=>group.key==="temperature")?.count).toBe(9);
    expect(view.legacy).toBe(true);
  });
});
