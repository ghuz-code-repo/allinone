import { useCallback, useEffect, useState } from "react";
import { api, type Material, type ScanResult, type Tool } from "../lib/api";
import { fmtDateTime } from "../lib/format";
import { GuardButton, useAction } from "../components/common";
import { PaperView, type Paper } from "../components/PaperView";
import { Scanner } from "../components/Scanner";
import { materialText } from "./Inventory";

interface ItemCode {
  id: number; code: string; barcode: boolean; materialId: number | null; materialName: string | null; toolId: number | null; toolName: string | null;
  scans: number; lastSeen: string; seenBy: string | null;
}

// Codes: what the scanners have read. An unknown code is bound to goods once — after that it is recognised everywhere.
export function Codes({ materials, onChanged }: { materials: Material[]; onChanged: () => void }) {
  const [list, setList] = useState<ItemCode[]>([]);
  const [tools, setTools] = useState<Tool[]>([]);
  const [scanning, setScanning] = useState(false);
  const [found, setFound] = useState<ScanResult | null>(null);
  const [q, setQ] = useState("");
  const a = useAction();
  const load = useCallback(() => {
    api<ItemCode[]>("staff", "/staff/inventory/codes").then((l) => setList(l ?? [])).catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(() => {
    load();
    api<Tool[]>("staff", "/staff/inventory/tools").then((l) => setTools(l ?? [])).catch(() => {});
  }, [load]);

  const bind = (code: string, target: string) => a.run(async () => {
    const id = Number(target.slice(2));
    await api("staff", "/staff/inventory/codes", { body: { code, materialId: target.startsWith("m:") ? id : 0, toolId: target.startsWith("t:") ? id : 0 } });
    setFound(null);
    load();
    onChanged();
  });
  const unbound = list.filter((c) => !c.materialId && !c.toolId);
  const bound = list.filter((c) => (c.materialId || c.toolId) && (!q.trim() || `${c.code} ${c.materialName ?? ""} ${c.toolName ?? ""}`.toLowerCase().includes(q.trim().toLowerCase())));

  return (
    <div>
      <p className="hint">Штрихкоды товаров, серийные номера инструмента и свои QR-этикетки. Новый код привязывается один раз — дальше он узнаётся при приёмке, пересчёте и в отчёте мастера.</p>
      {!scanning && <p><button onClick={() => setScanning(true)}>▦ Сканировать</button></p>}
      {scanning && <Scanner busy={a.busy} onClose={() => { setScanning(false); setFound(null); }}
        onCode={(code) => a.run(async () => { setFound(await api<ScanResult>("staff", "/staff/scan", { body: { code } })); load(); })} />}
      {a.error && <p className="error">{a.error}</p>}
      {found && (
        <div className="card">
          <code>{found.code}</code>
          {found.material && <p>Товар: <b>{materialText(found.material)}</b></p>}
          {found.tool && <p>Инструмент: <b>{found.tool.invNumber} · {found.tool.name}</b> — {found.tool.holderName ?? "на складе"}</p>}
          {found.status === "unknown" && (
            <>
              <p>Код новый.{found.brandHint && <> Судя по началу штрихкода, производитель — <b>{found.brandHint}</b>.</>}</p>
              <Bind code={found.code} materials={materials} tools={tools} suggest={found.suggest} busy={a.busy} onBind={bind} />
            </>
          )}
        </div>
      )}

      <h2>Не привязаны{unbound.length > 0 && ` · ${unbound.length}`}</h2>
      {unbound.length === 0 && <p className="hint">Все считанные коды известны.</p>}
      {unbound.map((c) => (
        <div key={c.id} className="card">
          <div className="row">
            <code className="spacer">{c.code}</code>
            <span className="hint">{c.barcode ? "штрихкод" : "номер"} · считан {c.scans} раз, {fmtDateTime(c.lastSeen)}{c.seenBy && ` · ${c.seenBy}`}</span>
            <button className="small secondary" disabled={a.busy} onClick={() => a.run(async () => { await api("staff", `/staff/inventory/codes/${c.id}`, { method: "DELETE" }); load(); })}>Удалить</button>
          </div>
          <Bind code={c.code} materials={materials} tools={tools} busy={a.busy} onBind={bind} />
        </div>
      ))}

      <h2>Привязанные коды · {list.length - unbound.length}</h2>
      <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Найти код или товар" style={{ maxWidth: 360 }} />
      <table style={{ marginTop: 10 }}>
        <thead><tr><th>Код</th><th>Что это</th><th /></tr></thead>
        <tbody>
          {bound.slice(0, 200).map((c) => (
            <tr key={c.id}>
              <td><code>{c.code}</code></td><td>{c.materialName || `🔧 ${c.toolName}`}</td>
              <td className="num"><button className="small secondary" disabled={a.busy} onClick={() => a.run(async () => { await api("staff", `/staff/inventory/codes/${c.id}`, { method: "DELETE" }); load(); onChanged(); })}>Отвязать</button></td>
            </tr>
          ))}
        </tbody>
      </table>

      <Labels materials={materials} tools={tools} />
    </div>
  );
}

function Bind({ code, materials, tools, suggest, busy, onBind }: { code: string; materials: Material[]; tools: Tool[]; suggest?: number[]; busy: boolean; onBind: (code: string, target: string) => void }) {
  const [target, setTarget] = useState(suggest?.length === 1 ? `m:${suggest[0]}` : "");
  const list = materials.filter((m) => m.active);
  const first = list.filter((m) => suggest?.includes(m.id));
  return (
    <div className="row" style={{ marginTop: 8 }}>
      <select value={target} onChange={(e) => setTarget(e.target.value)} style={{ flex: 1, minWidth: 220 }} aria-label="Привязать к">
        <option value="">— к чему привязать —</option>
        {first.length > 0 && <optgroup label="Похоже на">{first.map((m) => <option key={m.id} value={`m:${m.id}`}>{materialText(m)}</option>)}</optgroup>}
        <optgroup label="Товары">{list.filter((m) => !first.includes(m)).map((m) => <option key={m.id} value={`m:${m.id}`}>{materialText(m)}</option>)}</optgroup>
        <optgroup label="Инструмент (серийный номер)">{tools.map((x) => <option key={x.id} value={`t:${x.id}`}>{x.invNumber} · {x.name}</option>)}</optgroup>
      </select>
      <GuardButton className="small" busy={busy} missing={!target && "Выберите товар или инструмент"} onClick={() => onBind(code, target)}>Привязать</GuardButton>
    </div>
  );
}

// Labels: a sheet of QR stickers for goods without a bar code and for tools.
function Labels({ materials, tools }: { materials: Material[]; tools: Tool[] }) {
  const [m, setM] = useState<number[]>([]);
  const [tl, setT] = useState<number[]>([]);
  const [copies, setCopies] = useState("1");
  const [paper, setPaper] = useState<Paper | null>(null);
  const toggle = (l: number[], id: number) => (l.includes(id) ? l.filter((x) => x !== id) : [...l, id]);
  const chips = <T extends { id: number }>(all: T[], on: number[], set: (v: number[]) => void, text: (x: T) => string) => (
    <div className="chips">
      <button type="button" className="chip" onClick={() => set(on.length === all.length ? [] : all.map((x) => x.id))}>{on.length === all.length && all.length ? "снять все" : "выбрать все"}</button>
      {all.map((x) => <button key={x.id} type="button" className={`chip ${on.includes(x.id) ? "on" : ""}`} aria-pressed={on.includes(x.id)} onClick={() => set(toggle(on, x.id))}>{text(x)}</button>)}
    </div>
  );
  return (
    <>
      <h2>Печать QR-этикеток</h2>
      <p className="hint">Лист A4, 3 этикетки в ряд. Наклейте на полку, коробку или инструмент — сканер узнает их сразу, привязывать ничего не нужно.</p>
      <label>Товары</label>{chips(materials.filter((x) => x.active), m, setM, materialText)}
      <label>Инструмент</label>{chips(tools, tl, setT, (x) => `${x.invNumber} · ${x.name}`)}
      <div className="row" style={{ alignItems: "end" }}>
        <div><label>Копий каждой</label><input type="number" min={1} max={50} value={copies} onChange={(e) => setCopies(e.target.value)} style={{ width: 90 }} /></div>
        <GuardButton missing={!m.length && !tl.length && "Выберите товары или инструмент"}
          onClick={() => setPaper({ title: "QR-этикетки", path: "/staff/inventory/labels", body: { materials: m, tools: tl, copies: Number(copies) || 1 } })}>
          Показать этикетки
        </GuardButton>
      </div>
      {paper && <PaperView area="staff" paper={paper} onClose={() => setPaper(null)} />}
    </>
  );
}
