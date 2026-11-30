import { describe, expect, it } from "vitest";
import { hardwareCoverageDetails, hardwarePorts, unusedPorts, updateUnusedPortSelection } from "./hardware-evidence";
import type { PersistedResult } from "../shell/pages/types";

function result(): PersistedResult {
  return { targetID: "hardware-1", targetName: "Server", checkerKey: "hardware.management", status: "UNKNOWN", summary:"", durationMillis:0, partial:false, findings: [], measurements: [], evidence: [] };
}
describe("hardware health evidence", () => {
  it("does not offer old temperature rows as unused switch ports",()=>{
    const value=result();
    value.evidence=[{label:"component.ssh:tempshow/Port 1.kind",value:"port"},{label:"component.ssh:tempshow/Port 1.name",value:"Port 1"},{label:"component.ssh:switchshow/Port 1.kind",value:"port"},{label:"component.ssh:switchshow/Port 1.name",value:"Port 1"}];
    expect(hardwarePorts(value)).toEqual([{id:"ssh:switchshow/Port 1",name:"Port 1",aliases:[]}]);
  });
  it("marks historical results without coverage without changing their status", () => {
    const value = result(); value.status = "OK";
    expect(hardwareCoverageDetails(value).coverageNotice).toContain("ต้องรันใหม่");
    expect(value.status).toBe("OK");
    value.evidence.push({label:"hardware.coverage",value:JSON.stringify([{id:"network",status:"UNKNOWN",reason:"403"}])});
    expect(hardwareCoverageDetails(value).coverage).toEqual([{id:"network",status:"UNKNOWN",reason:"403"}]);
  });
  it("selects ports using full stable IDs including dots and slashes", () => {
    const value = result(); const id = "/redfish/v1/Chassis/A/NetworkAdapters/1/NetworkPorts/2.1";
    value.evidence = [{label:`component.${id}.kind`,value:"port"},{label:`component.${id}.name`,value:"Port 2"},{label:"component.controller.kind",value:"controller"}];
    expect(hardwarePorts(value)).toEqual([{id,name:"Port 2",aliases:[]}]);
    expect(unusedPorts(JSON.stringify([id]))).toEqual([id]);
    expect(unusedPorts("bad input")).toEqual([]);
  });
  it("keeps previous port identities when the same physical port has multiple API paths",()=>{
    const value=result();const id="mac:04:32:01:ee:95:83";const aliases=["/redfish/v1/Chassis/1/NetworkAdapters/slot-9/Ports/2","/redfish/v1/Chassis/1/NetworkAdapters/slot-9/NetworkPorts/2"];
    value.evidence=[{label:`component.${id}.kind`,value:"port"},{label:`component.${id}.name`,value:"Port 2"},{label:`component.${id}.aliases`,value:JSON.stringify(aliases)}];
    expect(hardwarePorts(value)).toEqual([{id,name:"Port 2",aliases}]);
    expect(updateUnusedPortSelection([aliases[1],"another"],id,aliases,false)).toEqual(["another"]);
    expect(updateUnusedPortSelection([aliases[1],"another"],id,aliases,true)).toEqual(["another",id]);
  });
  it("leaves other checkers unchanged", () => {
    const value = result(); value.checkerKey = "server.memory";
    expect(hardwareCoverageDetails(value)).toEqual({});
    expect(hardwarePorts(value)).toEqual([]);
  });
});
