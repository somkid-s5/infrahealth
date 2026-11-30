import { describe, expect, it } from "vitest";
import { createTableView, filterRows, paginateRows, sortRows } from "./table";

type Row = { name: string; status: string; used: number };
const rows: Row[] = [
  { name: "db-02", status: "WARNING", used: 80 },
  { name: "db-01", status: "OK", used: 20 },
  { name: "app-01", status: "CRITICAL", used: 95 },
];

describe("shared table utilities", () => {
  it("filters only the declared fields and does not mutate input", () => {
    expect(filterRows(rows, { query: "db", fields: ["name"] }).map((row) => row.name)).toEqual(["db-02", "db-01"]);
    expect(rows.map((row) => row.name)).toEqual(["db-02", "db-01", "app-01"]);
  });

  it("sorts stably and supports typed custom comparisons", () => {
    expect(sortRows(rows, [{ key: "used", direction: "desc" }]).map((row) => row.name)).toEqual(["app-01", "db-02", "db-01"]);
    expect(sortRows(rows, [{ key: "status", compare: (left, right) => String(left).localeCompare(String(right)) }]).map((row) => row.status)).toEqual(["CRITICAL", "OK", "WARNING"]);
  });

  it("clamps pages and composes filtering, sorting, and pagination", () => {
    expect(paginateRows(rows, { pageIndex: 99, pageSize: 2 })).toMatchObject({ pageIndex: 1, pageCount: 2, rows: [{ name: "app-01" }] });
    expect(createTableView(rows, { filter: { query: "db", fields: ["name"] }, sort: [{ key: "name" }], page: { pageSize: 1 } })).toMatchObject({
      totalRows: 2,
      pageCount: 2,
      rows: [{ name: "db-01" }],
    });
  });
});
