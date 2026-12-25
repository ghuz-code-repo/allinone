import { useCallback, useEffect, useState } from "react";
import { api, type Complex, type Material, type ScanResult, type Staff } from "../lib/api";
import { fmtDay, fmtSum, today } from "../lib/format";
import { GuardButton, useAction, useLatest } from "../components/common";
import { PaperView, type Paper } from "../components/PaperView";
import { Scanner } from "../components/Scanner";
import { fmtQty, materialText, num } from "./Inventory";

export type DocKind = "receipt" | "issue" | "return" | "transfer" | "writeoff" | "adjust" | "regrade";

export const DOC_KINDS: Record<DocKind, string> = {
  receipt: "Приход", issue: "Расход: выдача мастеру", return: "Возврат от мастера", transfer: "Перемещение", writeoff: "Списание",
  adjust: "Инвентаризация", regrade: "Пересорт",
};

interface Places {
  kind: DocKind; complexName: string | null; toComplexName: string | null; holderName: string | null; counterparty?: string | null; date: string; sum: number;
}
interface Doc extends Places { id: number; number: string; comment: string | null; basis: string | null; createdBy: string | null; lines: number }
interface Pending extends Places { moves: number }
interface DocDetail extends Doc {
  counterpartyStir: string | null;
  items: { materialId: number; nameRu: string; brand: string; article: string; unit: string; qty: number; price: number | null; sum: number; pairRu: string | null; requests: string | null }[];
}

const wh = (name: string | null) => (name ? `склад ЖК ${name}` : "общий склад");
function route(d: Places) {
  switch (d.kind) {
    case "receipt": return `${d.counterparty || "поставщик не указан"} → ${wh(d.complexName)}`;
    case "issue": return `${wh(d.complexName)} → ${d.holderName ?? "—"}`;
    case "return": return `${d.holderName ?? "—"} → ${wh(d.complexName)}`;
    case "transfer": return `${wh(d.complexName)} → ${wh(d.toComplexName)}`;
    default: return d.holderName ?? wh(d.complexName);
  }
}

// StockDocs: waybills of a month. Quick operations made without a document are listed on top and get their waybills in one click.
export function StockDocs({ workers, complexes, materials, onChanged }: { workers: Staff[]; complexes: Complex[]; materials: Material[]; onChanged: () => void }) {
  const [month, setMonth] = useState(today().slice(0, 7));
  const [kind, setKind] = useState("");
  const [warehouse, setWarehouse] = useState("");
  const [q, setQ] = useState("");
  const [data, setData] = useState<{ docs: Doc[]; pending: Pending[] } | null>(null);
  const [open, setOpen] = useState(0);
  const [creating, setCreating] = useState(false);
  const [made, setMade] = useState("");
  const a = useAction();
  const latest = useLatest();
  const load = useCallback(() => {
    const p = new URLSearchParams({ month, kind, warehouse, q });
    const fresh = latest();
    a.run(async () => {
      const d = await api<{ docs: Doc[]; pending: Pending[] }>("staff", `/staff/inventory/docs?${p}`);
      if (fresh()) setData(d);
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [month, kind, warehouse, q]);
  useEffect(() => {
    const timer = setTimeout(load, 200);
    return () => clearTimeout(timer);
  }, [load]);

  const document = () => a.run(async () => {
    const list = await api<{ id: number; number: string }[]>("staff", `/staff/inventory/docs/from-moves?month=${month}`, { method: "POST" });
    setMade(`Создано накладных: ${list.length} (${list.map((x) => x.number).join(", ")})`);
    load();
  });

  return (
    <div>
      <div className="filters">
        <div><label>Месяц</label><input type="month" value={month} max={today().slice(0, 7)} onChange={(e) => { if (e.target.value) { setMonth(e.target.value); setMade(""); } }} /></div>
        <div>
          <label>Вид</label>
          <select value={kind} onChange={(e) => setKind(e.target.value)}>
            <option value="">Все</option>
            {Object.entries(DOC_KINDS).map(([k, l]) => <option key={k} value={k}>{l}</option>)}
          </select>
        </div>
        <div>
          <label>Склад</label>
          <select value={warehouse} onChange={(e) => setWarehouse(e.target.value)}>
            <option value="">Все</option><option value="0">Общий склад</option>
            {complexes.map((c) => <option key={c.id} value={c.id}>ЖК {c.name}</option>)}
          </select>
        </div>
        <div style={{ flex: 1 }}><label>Поиск</label><input value={q} onChange={(e) => setQ(e.target.value)} placeholder="номер, поставщик, основание" /></div>
        <button onClick={() => setCreating(true)}>+ Накладная</button>
      </div>
      {a.error && <p className="error">{a.error}</p>}
      {made && <p className="success">{made}</p>}
      {creating && (
        <DocForm workers={workers} complexes={complexes} materials={materials} onClose={() => setCreating(false)}
          onCreated={(id) => { setCreating(false); load(); onChanged(); setOpen(id); }} />
      )}
      {data && data.pending.length > 0 && !kind && !warehouse && !q && (
        <div className="card control-pending">
          <b>Операции без накладных</b>
          <p className="hint">Быстрые операции и списания мастеров за месяц. Система соберёт их в накладные: одна на вид операции, склад и мастера.</p>
          <ul>{data.pending.map((p, i) => <li key={i}>{DOC_KINDS[p.kind]}: {route(p)} — операций {p.moves}, {fmtSum(p.sum)}</li>)}</ul>
          <button disabled={a.busy} onClick={document}>Создать накладные за месяц</button>
        </div>
      )}
      {data && (data.docs.length === 0 ? <p className="hint">Накладных за этот месяц нет.</p> : (
        <table>
          <thead><tr><th>Номер</th><th>Дата</th><th>Вид</th><th>Откуда → куда</th><th className="num">Позиций</th><th className="num">Сумма</th></tr></thead>
          <tbody>
            {data.docs.map((d) => (
              <tr key={d.id} className="clickable" onClick={() => setOpen(d.id)}>
                <td className="nowrap">{d.number}</td><td>{fmtDay(d.date)}</td><td>{DOC_KINDS[d.kind]}</td>
                <td>{route(d)}{(d.basis || d.comment) && <div className="hint">{[d.basis, d.comment].filter(Boolean).join(" · ")}</div>}</td>
                <td className="num">{d.lines}</td><td className="num">{fmtSum(d.sum)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ))}
      {open > 0 && <DocView id={open} onClose={() => setOpen(0)} />}
    </div>
  );
}

// DocView: one waybill with its lines; prints and saves as Word.
export function DocView({ id, onClose }: { id: number; onClose: () => void }) {
  const [d, setD] = useState<DocDetail | null>(null);
  const [paper, setPaper] = useState<Paper | null>(null);
  const a = useAction();
  useEffect(() => {
    a.run(async () => setD(await api<DocDetail>("staff", `/staff/inventory/docs/${id}`)));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);
  if (paper) return <PaperView area="staff" paper={paper} onClose={() => setPaper(null)} />;
  return (
    <div className="overlay" role="dialog" aria-modal="true" aria-label="Накладная">
      <div className="overlay-bar row">
        <b className="spacer">{d ? `${DOC_KINDS[d.kind]} № ${d.number}` : "Накладная"}</b>
        {d && <button className="small" onClick={() => setPaper({
          title: `Накладная № ${d.number}`, path: `/staff/inventory/docs/${id}/paper`,
          word: { path: `/staff/inventory/docs/${id}/paper?format=docx`, filename: `${d.number}.docx` },
        })}>Печать / Word</button>}
        <button className="small secondary" onClick={onClose}>Закрыть</button>
      </div>
      <div className="overlay-body">
        {a.error && <p className="error">{a.error}</p>}
        {d && (
          <>
            <p><b>{fmtDay(d.date)}</b> · {route(d)}</p>
            <p className="hint">
              {[d.counterpartyStir && `СТИР ${d.counterpartyStir}`, d.basis && `Основание: ${d.basis}`, d.comment, d.createdBy && `Оформил: ${d.createdBy}`].filter(Boolean).join(" · ")}
            </p>
            <table>
              <thead><tr><th>Наименование</th><th className="num">Количество</th><th className="num">Цена</th><th className="num">Сумма</th></tr></thead>
              <tbody>
                {d.items.map((x, i) => (
                  <tr key={i}>
                    <td>{materialText(x)}{d.kind === "regrade" && x.pairRu && <div className="hint">→ {x.pairRu}</div>}{x.requests && <div className="hint">заявки {x.requests}</div>}</td>
                    <td className="num">{fmtQty(x.qty)} {x.unit}</td><td className="num">{x.price != null ? fmtSum(x.price) : "—"}</td><td className="num">{fmtSum(x.sum)}</td>
                  </tr>
                ))}
              </tbody>
              <tfoot><tr><td colSpan={3}><b>Итого</b></td><td className="num"><b>{fmtSum(d.sum)}</b></td></tr></tfoot>
            </table>
          </>
        )}
      </div>
    </div>
  );
}

interface Line { materialId: number; toMaterialId: number; qty: string; price: string }
const NEW_KINDS: DocKind[] = ["receipt", "issue", "return", "transfer", "writeoff", "regrade"];

// DocForm: a new waybill. Lines are picked from the list or scanned; every scan of the same goods adds one.
function DocForm({ workers, complexes, materials, onClose, onCreated }: {
  workers: Staff[]; complexes: Complex[]; materials: Material[]; onClose: () => void; onCreated: (id: number) => void;
}) {
  const [f, setF] = useState({ kind: "receipt" as DocKind, date: today(), complexId: 0, toComplexId: complexes[0]?.id ?? 0, holderId: 0, counterparty: "", counterpartyStir: "", basis: "", comment: "" });
  const [lines, setLines] = useState<Line[]>([]);
  const [scanning, setScanning] = useState(false);
  const [note, setNote] = useState("");
  const a = useAction();
  const set = (k: keyof typeof f, v: string | number) => setF({ ...f, [k]: v });
  const worker = f.kind === "issue" || f.kind === "return";
  const priced = f.kind === "receipt";
  const active = materials.filter((m) => m.active);
  const byId = new Map(materials.map((m) => [m.id, m]));
  const change = (i: number, x: Partial<Line>) => setLines((l) => l.map((y, j) => (j === i ? { ...y, ...x } : y)));
  const add = (id: number, qty = "1") => setLines((l) => {
    const i = l.findIndex((x) => x.materialId === id);
    if (i >= 0) return l.map((x, j) => (j === i ? { ...x, qty: fmtQty(num(x.qty) + 1) } : x));
    return [...l, { materialId: id, toMaterialId: 0, qty, price: priced && byId.get(id)?.cost != null ? String(byId.get(id)!.cost) : "" }];
  });
  const onCode = (code: string) => a.run(async () => {
    const r = await api<ScanResult>("staff", "/staff/scan", { body: { code } });
    if (r.material) {
      add(r.material.id);
      setNote(`✓ ${materialText(r.material)}`);
    } else if (r.tool) setNote(`Это инструмент ${r.tool.invNumber} · ${r.tool.name}: его выдают во вкладке «Инструмент».`);
    else setNote(`Код ${r.code} не опознан — сохранён, привяжите его к товару во вкладке «Коды и QR».${r.brandHint ? ` Похоже на ${r.brandHint}.` : ""}`);
  });
  const sum = lines.reduce((s, l) => s + num(l.qty) * (Number(l.price.replace(/\D/g, "")) || 0), 0);
  const choosable = f.kind === "issue" && f.complexId ? workers.filter((w) => w.complexIds?.includes(f.complexId)) : workers;
  const place = (v: number, onChange: (v: number) => void, label: string) => (
    <div style={{ flex: 1, minWidth: 160 }}>
      <label>{label}</label>
      <select value={v} onChange={(e) => onChange(Number(e.target.value))}>
        <option value={0}>Общий склад</option>
        {complexes.map((c) => <option key={c.id} value={c.id}>ЖК {c.name}</option>)}
      </select>
    </div>
  );
  return (
    <div className="card">
      <div className="row"><h3 className="spacer" style={{ margin: 0 }}>Новая накладная</h3><button className="small secondary" onClick={onClose}>Отмена</button></div>
      <div className="row">
        <div style={{ flex: 1, minWidth: 180 }}>
          <label>Вид</label>
          <select value={f.kind} onChange={(e) => set("kind", e.target.value)}>{NEW_KINDS.map((k) => <option key={k} value={k}>{DOC_KINDS[k]}</option>)}</select>
        </div>
        <div><label>Дата</label><input type="date" value={f.date} max={today()} onChange={(e) => set("date", e.target.value)} /></div>
        {place(f.complexId, (v) => set("complexId", v), f.kind === "transfer" ? "Откуда" : "Склад")}
        {f.kind === "transfer" && place(f.toComplexId, (v) => set("toComplexId", v), "Куда")}
        {worker && (
          <div style={{ flex: 1, minWidth: 180 }}>
            <label>Мастер</label>
            <select value={f.holderId} onChange={(e) => set("holderId", Number(e.target.value))}>
              <option value={0}>— выберите —</option>
              {choosable.map((w) => <option key={w.id} value={w.id}>{w.fullName}</option>)}
            </select>
          </div>
        )}
      </div>
      {f.kind === "receipt" && (
        <div className="row">
          <div style={{ flex: 2, minWidth: 200 }}><label>Поставщик</label><input value={f.counterparty} onChange={(e) => set("counterparty", e.target.value)} /></div>
          <div style={{ flex: 1, minWidth: 130 }}><label>СТИР поставщика</label><input value={f.counterpartyStir} inputMode="numeric" placeholder="9 цифр" onChange={(e) => set("counterpartyStir", e.target.value)} /></div>
          <div style={{ flex: 2, minWidth: 200 }}><label>Основание</label><input value={f.basis} placeholder="договор, счёт-фактура" onChange={(e) => set("basis", e.target.value)} /></div>
        </div>
      )}
      <label>{f.kind === "writeoff" ? "Причина списания" : "Комментарий"}</label>
      <input value={f.comment} onChange={(e) => set("comment", e.target.value)} />

      <h3>Товары</h3>
      {lines.length > 0 && (
        <table className="doc-lines">
          <tbody>
            {lines.map((l, i) => {
              const m = byId.get(l.materialId);
              return (
                <tr key={i}>
                  <td>
                    {m ? materialText(m) : "?"}
                    {f.kind === "regrade" && (
                      <div className="row"><span>→</span>
                        <select value={l.toMaterialId} aria-label="На что заменить" onChange={(e) => change(i, { toMaterialId: Number(e.target.value) })}>
                          <option value={0}>— на какую фирму —</option>
                          {active.filter((x) => x.id !== l.materialId && (m?.groupId ? x.groupId === m.groupId : x.unit === m?.unit)).map((x) => <option key={x.id} value={x.id}>{materialText(x)}</option>)}
                        </select>
                      </div>
                    )}
                  </td>
                  <td style={{ width: 110 }}><input value={l.qty} inputMode="decimal" aria-label="Количество" onChange={(e) => change(i, { qty: e.target.value })} /></td>
                  <td className="hint">{m?.unit}</td>
                  {priced && <td style={{ width: 130 }}><input value={l.price} inputMode="numeric" placeholder="цена, сум" aria-label="Цена" onChange={(e) => change(i, { price: e.target.value })} /></td>}
                  <td><button className="small secondary" aria-label="Убрать" onClick={() => setLines(lines.filter((_, j) => j !== i))}>×</button></td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
      <div className="row">
        <select value={0} aria-label="Добавить товар" onChange={(e) => add(Number(e.target.value), "")} style={{ flex: 1, minWidth: 220 }}>
          <option value={0}>+ добавить товар…</option>
          {active.filter((m) => !lines.some((l) => l.materialId === m.id)).map((m) => <option key={m.id} value={m.id}>{materialText(m)}</option>)}
        </select>
        {!scanning && <button className="secondary" onClick={() => setScanning(true)}>▦ Сканировать</button>}
      </div>
      {scanning && <Scanner busy={a.busy} onCode={onCode} onClose={() => { setScanning(false); setNote(""); }} />}
      {note && <p className="notice">{note}</p>}
      {priced && sum > 0 && <p>Итого: <b>{fmtSum(sum)}</b></p>}
      {a.error && <p className="error">{a.error}</p>}
      <p className="row">
        <GuardButton busy={a.busy}
          missing={!lines.length ? "Добавьте хотя бы один товар" : lines.some((l) => num(l.qty) <= 0) ? "Укажите количество в каждой строке"
            : worker && !f.holderId ? "Выберите мастера" : f.kind === "regrade" && lines.some((l) => !l.toMaterialId) && "Выберите, на какую фирму заменить"}
          onClick={() => a.run(async () => {
            const doc = await api<{ id: number }>("staff", "/staff/inventory/docs", { body: {
              ...f, holderId: worker ? f.holderId : 0, toComplexId: f.kind === "transfer" ? f.toComplexId : 0,
              lines: lines.map((l) => ({ materialId: l.materialId, toMaterialId: l.toMaterialId, qty: num(l.qty), price: priced && l.price.trim() ? Number(l.price.replace(/\D/g, "")) : null })),
            } });
            onCreated(doc.id);
          })}>
          Провести накладную
        </GuardButton>
        <span className="hint">Остатки изменятся сразу.</span>
      </p>
    </div>
  );
}
