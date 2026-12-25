import { useState } from "react";
import type { Cell, CellType, Table } from "../lib/api";

const TZ = "Asia/Tashkent";
const nf = new Intl.NumberFormat("ru-RU", { maximumFractionDigits: 3 });
const isNum = (t: CellType) => t === "int" || t === "qty" || t === "sum";

export function fmtCell(v: Cell, type: CellType) {
  if (v == null || v === "") return "";
  if (typeof v === "number") return nf.format(v);
  if (type === "date") return new Date(v).toLocaleDateString("ru-RU", { timeZone: TZ });
  if (type === "datetime") return new Date(v).toLocaleString("ru-RU", { timeZone: TZ, day: "2-digit", month: "2-digit", year: "2-digit", hour: "2-digit", minute: "2-digit" });
  return v;
}

const PAGE = 100;

// DataTable shows a table of a report: numbers on the right, totals below, long lists in portions.
export function DataTable({ table, onRow, onCell, compact }: {
  table: Table;
  onRow?: (id: number) => void;
  onCell?: (rowId: number, column: string, value: Cell) => void; // only for the columns of days
  compact?: boolean;
}) {
  const [limit, setLimit] = useState(PAGE);
  if (!table.rows.length) return <p className="hint">Нет данных за этот период.</p>;
  return (
    <>
      <div className="data-table">
        <table className={compact ? "compact" : undefined}>
          <thead>
            <tr>{table.columns.map((c) => <th key={c.key} className={isNum(c.type) ? "num" : undefined}>{c.title}</th>)}</tr>
          </thead>
          <tbody>
            {table.rows.slice(0, limit).map((r, i) => {
              const id = table.rowIds?.[i] ?? 0;
              const open = onRow && id ? () => onRow(id) : undefined;
              return (
                <tr key={i} className={open ? "clickable" : undefined} onClick={open}>
                  {r.map((v, j) => {
                    const c = table.columns[j];
                    const edit = onCell && id && c.key.startsWith("d20") ? () => onCell(id, c.key, v) : undefined;
                    return (
                      <td key={c.key} className={`${isNum(c.type) ? "num" : ""} ${edit ? "day" : ""}`} onClick={edit}>
                        {fmtCell(v, c.type)}
                      </td>
                    );
                  })}
                </tr>
              );
            })}
          </tbody>
          {table.totals && (
            <tfoot>
              <tr>{table.totals.map((v, j) => <td key={j} className={isNum(table.columns[j].type) ? "num" : undefined}>{fmtCell(v, table.columns[j].type)}</td>)}</tr>
            </tfoot>
          )}
        </table>
      </div>
      {table.rows.length > limit && (
        <p className="row">
          <button className="small secondary" onClick={() => setLimit(limit + 5 * PAGE)}>Показать ещё</button>
          <span className="hint">показано {limit} из {table.rows.length}; в Excel — все</span>
        </p>
      )}
      {table.note && <p className="hint">{table.note}</p>}
    </>
  );
}
