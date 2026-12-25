import { useCallback, useEffect, useMemo, useState } from "react";
import { api, downloadFile, fetchBlob, type Cell, type Complex, type Staff, type TableReport } from "../lib/api";
import { DataTable } from "../components/DataTable";
import { useAction, useLatest } from "../components/common";
import { RequestPanel } from "./Queue";
import { DocView } from "./StockDocs";

export type ReportKind = "requests" | "works" | "timesheet" | "materials" | "finance" | "stock";

export const REPORT_HINT: Record<ReportKind, string> = {
  requests: "Все заявки, созданные за период: кто, где, что, срок, оценка. Нажмите на строку — откроется заявка.",
  works: "Заявки, закрытые за период: что сделано, кем, сколько времени и материалов ушло. Здесь же — выгрузка актов.",
  timesheet: "Часы по графику мастеров с учётом отпусков, больничных и праздников. Нажмите на день, чтобы исправить его.",
  materials: "Что списано со склада за период: количество, цена, сумма, на какие заявки.",
  finance: "Платные заявки, оплаты, долги, расходы на материалы и закупки.",
  stock: "Остатки на начало и конец периода, приход, выдача, перемещение, списание, пересорт. Ниже — все операции с номерами накладных.",
};

// TableReports shows one of the reports built by the server; the period and the house come from the page.
export function TableReports({ kind, query, workers, complexes }: { kind: ReportKind; query: string; workers: Staff[]; complexes: Complex[] }) {
  const [staffId, setStaffId] = useState("");
  const [warehouse, setWarehouse] = useState("");
  const [rep, setRep] = useState<TableReport | null>(null);
  const [part, setPart] = useState(0);
  const [openRequest, setOpenRequest] = useState(0);
  const [openDoc, setOpenDoc] = useState(0);
  const [mark, setMark] = useState<{ staffId: number; name: string; day: string; value: Cell } | null>(null);
  const a = useAction();

  const full = useMemo(() => {
    const p = new URLSearchParams(query);
    if (staffId) p.set("staffId", staffId);
    if (kind === "stock" && warehouse) p.set("warehouse", warehouse);
    return p.toString();
  }, [query, staffId, warehouse, kind]);
  const latest = useLatest();
  const load = useCallback(() => {
    const fresh = latest();
    a.run(async () => {
      const r = await api<TableReport>("staff", `/staff/reports/tables/${kind}?${full}`);
      if (fresh()) setRep(r);
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [kind, full]);
  useEffect(load, [load]);
  useEffect(() => { setPart(0); setRep(null); setMark(null); }, [kind]);

  const ready = rep?.kind === kind ? rep : null;
  const table = ready?.tables[Math.min(part, (ready?.tables.length ?? 1) - 1)];
  const byWorker = kind !== "finance" && (kind !== "stock" || warehouse === "hands");
  return (
    <div>
      <p className="hint">{REPORT_HINT[kind]}</p>
      <div className="filters">
        {kind === "stock" && (
          <div>
            <label>Склад</label>
            <select value={warehouse} onChange={(e) => { setWarehouse(e.target.value); setStaffId(""); }}>
              <option value="">Все склады</option><option value="0">Общий склад</option>
              {complexes.map((c) => <option key={c.id} value={c.id}>ЖК {c.name}</option>)}
              <option value="hands">На руках у мастеров</option>
            </select>
          </div>
        )}
        {byWorker && (
          <div>
            <label>Сотрудник</label>
            <select value={staffId} onChange={(e) => setStaffId(e.target.value)}>
              <option value="">Все</option>
              {workers.map((w) => <option key={w.id} value={w.id}>{w.fullName}</option>)}
            </select>
          </div>
        )}
        <button className="secondary" disabled={a.busy || !ready}
          onClick={() => a.run(() => downloadFile("staff", `/staff/reports/tables/${kind}.xlsx?${full}`, `${kind}_${ready!.from}_${ready!.to}.xlsx`, "GET"))}>
          ⬇ Excel
        </button>
        {kind === "works" && <ActsArchive query={full} from={ready?.from} to={ready?.to} />}
      </div>
      {a.error && <p className="error">{a.error}</p>}
      {!ready && !a.error && <p className="hint">Загрузка…</p>}
      {ready && (
        <>
          {ready.tables.length > 1 && (
            <div className="tabs" role="tablist">
              {ready.tables.map((x, i) => (
                <button key={x.title} role="tab" aria-selected={i === part} className={i === part ? "on" : ""} onClick={() => setPart(i)}>{x.title}</button>
              ))}
            </div>
          )}
          {mark && <DayForm key={mark.staffId + mark.day} {...mark} onClose={() => setMark(null)} onSaved={() => { setMark(null); load(); }} />}
          {table && (
            <DataTable key={kind + part} table={table} compact={kind === "timesheet" && part === 0}
              onRow={table.rowKind === "request" ? setOpenRequest : table.rowKind === "doc" ? setOpenDoc : undefined}
              onCell={kind === "timesheet" ? (id, col, value) => {
                const name = String(table.rows[table.rowIds?.indexOf(id) ?? 0]?.[0] ?? "");
                setMark({ staffId: id, name, day: col.slice(1), value });
              } : undefined} />
          )}
        </>
      )}
      {openRequest > 0 && (
        <div className="overlay" role="dialog" aria-modal="true" aria-label={`Заявка №${openRequest}`}>
          <div className="overlay-bar row"><b className="spacer">Заявка №{openRequest}</b><button className="small secondary" onClick={() => setOpenRequest(0)}>Закрыть</button></div>
          <div className="overlay-body"><RequestPanel id={openRequest} tick={0} onChanged={load} /></div>
        </div>
      )}
      {openDoc > 0 && <DocView id={openDoc} onClose={() => setOpenDoc(0)} />}
    </div>
  );
}

// ActsArchive downloads all acts of the period as Word files in one archive.
function ActsArchive({ query, from, to }: { query: string; from?: string; to?: string }) {
  const a = useAction();
  const get = (kind: string) => a.run(async () => {
    const url = URL.createObjectURL(await fetchBlob("staff", `/staff/reports/acts.zip?${query}&kind=${kind}`));
    const link = document.createElement("a");
    link.href = url;
    link.download = `${kind === "defect" ? "defect_acts" : "work_acts"}_${from}_${to}.zip`;
    link.click();
    URL.revokeObjectURL(url);
  });
  return (
    <>
      <button className="secondary" disabled={a.busy} onClick={() => get("completion")}>⬇ Акты работ (Word)</button>
      <button className="secondary" disabled={a.busy} onClick={() => get("defect")}>⬇ Дефектные акты</button>
      {a.busy && <span className="hint">Собираю архив…</span>}
      {a.error && <span className="error">{a.error}</span>}
    </>
  );
}

function DayForm({ staffId, name, day, value, onClose, onSaved }: { staffId: number; name: string; day: string; value: Cell; onClose: () => void; onSaved: () => void }) {
  const manual = String(value ?? "").endsWith("*");
  const [hours, setHours] = useState(typeof value === "number" ? String(value).replace(".", ",") : manual ? String(value).slice(0, -1) : "");
  const [comment, setComment] = useState("");
  const a = useAction();
  const save = (h: number | null) =>
    a.run(async () => { await api("staff", "/staff/reports/timesheet", { method: "PUT", body: { staffId, day, hours: h, comment } }); onSaved(); });
  return (
    <div className="card">
      <div className="row"><b className="spacer">{name} · {day.split("-").reverse().join(".")}</b><button className="small secondary" onClick={onClose}>Закрыть</button></div>
      <div className="row" style={{ alignItems: "end" }}>
        <div><label>Часов отработано</label><input value={hours} inputMode="decimal" style={{ width: 110 }} onChange={(e) => setHours(e.target.value)} autoFocus /></div>
        <div style={{ flex: 1, minWidth: 220 }}><label>Причина исправления</label><input value={comment} onChange={(e) => setComment(e.target.value)} placeholder="Например: авария ночью, отгул" /></div>
        <button disabled={a.busy || hours.trim() === ""} onClick={() => save(Number(hours.replace(",", ".")))}>Сохранить</button>
        {manual && <button className="secondary" disabled={a.busy} onClick={() => save(null)}>Вернуть по графику</button>}
      </div>
      <p className="hint">0 часов — не работал. Отпуск и больничный удобнее внести в «Графике мастеров».</p>
      {a.error && <p className="error">{a.error}</p>}
    </div>
  );
}
