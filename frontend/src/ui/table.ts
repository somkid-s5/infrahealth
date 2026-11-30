export type TableDirection = "asc" | "desc";

export type TableFilter<T> = {
  query?: string;
  fields?: readonly (keyof T)[];
  predicate?: (row: T, normalizedQuery: string) => boolean;
};

export type TableSort<T> = {
  key: keyof T;
  direction?: TableDirection;
  compare?: (left: T[keyof T], right: T[keyof T], leftRow: T, rightRow: T) => number;
};

export type TablePage = {
  pageIndex?: number;
  pageSize: number;
};

export type TablePageResult<T> = {
  rows: T[];
  pageIndex: number;
  pageSize: number;
  pageCount: number;
  totalRows: number;
};

export type TableViewOptions<T> = {
  filter?: TableFilter<T>;
  sort?: readonly TableSort<T>[];
  page?: TablePage;
};

export type TableView<T> = TablePageResult<T> & {
  filteredRows: T[];
  sortedRows: T[];
};

export function filterRows<T>(rows: readonly T[], filter: TableFilter<T> = {}): T[] {
  const query = filter.query?.trim().toLocaleLowerCase() ?? "";
  if (!query) return [...rows];
  return rows.filter((row) => {
    if (filter.predicate) return filter.predicate(row, query);
    const values = filter.fields?.length
      ? filter.fields.map((field) => row[field])
      : Object.values(row as Record<string, unknown>);
    return values.some((value) => String(value ?? "").toLocaleLowerCase().includes(query));
  });
}

export function sortRows<T>(rows: readonly T[], sorts: readonly TableSort<T>[] = []): T[] {
  if (!sorts.length) return [...rows];
  return rows
    .map((row, index) => ({ row, index }))
    .sort((left, right) => {
      for (const sort of sorts) {
        const result = sort.compare
          ? sort.compare(left.row[sort.key], right.row[sort.key], left.row, right.row)
          : compareTableValues(left.row[sort.key], right.row[sort.key]);
        if (result !== 0) return (sort.direction ?? "asc") === "desc" ? -result : result;
      }
      return left.index - right.index;
    })
    .map(({ row }) => row);
}

export function paginateRows<T>(rows: readonly T[], page: TablePage): TablePageResult<T> {
  const pageSize = Math.max(1, Math.floor(page.pageSize));
  const pageCount = Math.ceil(rows.length / pageSize);
  const pageIndex = pageCount === 0 ? 0 : Math.min(Math.max(0, Math.floor(page.pageIndex ?? 0)), pageCount - 1);
  const start = pageIndex * pageSize;
  return {
    rows: rows.slice(start, start + pageSize),
    pageIndex,
    pageSize,
    pageCount,
    totalRows: rows.length,
  };
}

export function createTableView<T>(rows: readonly T[], options: TableViewOptions<T> = {}): TableView<T> {
  const filteredRows = filterRows(rows, options.filter);
  const sortedRows = sortRows(filteredRows, options.sort);
  const page = paginateRows(sortedRows, options.page ?? { pageSize: sortedRows.length || 1 });
  return { ...page, filteredRows, sortedRows };
}

export function compareTableValues(left: unknown, right: unknown): number {
  if (left === right) return 0;
  if (left === null || left === undefined) return -1;
  if (right === null || right === undefined) return 1;
  if (typeof left === "number" && typeof right === "number") return left - right;
  if (typeof left === "boolean" && typeof right === "boolean") return Number(left) - Number(right);
  return String(left).localeCompare(String(right), undefined, { numeric: true, sensitivity: "base" });
}
