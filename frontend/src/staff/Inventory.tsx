import { useCallback, useEffect, useState, type ChangeEvent } from "react";
import { api, type Complex, type Holding, type Material, type Staff, type Tool } from "../lib/api";
import { fmtDay, fmtSum, today } from "../lib/format";
import { GuardButton, useAction, useComplexes } from "../components/common";
import { Codes } from "./Codes";
import { monthDays } from "./Reports";
import { StockCount } from "./StockCount";
import { StockDocs } from "./StockDocs";
import { TableReports } from "./TableReports";

type Sub = "materials" | "hands" | "tools" | "docs" | "month" | "count" | "codes";
const SUBS: [Sub, string][] = [["materials", "Остатки"], ["hands", "На руках"], ["tools", "Инструмент"], ["docs", "Накладные"], ["month", "Отчёт за месяц"],
  ["count", "Пересчёт и пересорт"], ["codes", "Коды и QR"]];

export const fmtQty = (v: number) => String(Math.round(v * 1000) / 1000).replace(".", ",");
export const num = (v: string) => Number(v.replace(",", ".")) || 0;
// materialText: "Герметик силиконовый · Ceresit · CS25" — the maker is a part of the name everywhere.
export const materialText = (m: { nameRu: string; brand: string; article: string }) => [m.nameRu, m.brand, m.article].filter(Boolean).join(" · ");

// Inventory: consumables (counted, written off to requests by workers) and tools (single items).
export function Inventory() {
  const [sub, setSub] = useState<Sub>("materials");
  const [staff, setStaff] = useState<Staff[]>([]);
  const [materials, setMaterials] = useState<Material[]>([]);
  const [error, setError] = useState("");
  const complexes = useComplexes().list;
  const load = useCallback(() => {
    api<Material[]>("staff", "/staff/inventory/materials").then((l) => { setMaterials(l ?? []); setError(""); }).catch((e) => setError(e.message));
  }, []);
  useEffect(load, [load, sub]);
  useEffect(() => {
    api<Staff[]>("staff", "/staff/workers").then((w) => setStaff((w ?? []).filter((x) => x.active))).catch(() => {});
  }, []);
  return (
    <div>
      <div className="tabs" role="tablist" aria-label="Склад">
        {SUBS.map(([k, l]) => <button key={k} role="tab" aria-selected={sub === k} className={sub === k ? "on" : ""} onClick={() => setSub(k)}>{l}</button>)}
      </div>
      {error && <p className="error">{error}</p>}
      {sub === "materials" && <Materials workers={staff} list={materials} load={load} />}
      {sub === "hands" && <OnHands />}
      {sub === "tools" && <Tools workers={staff} />}
      {sub === "docs" && <StockDocs workers={staff} complexes={complexes} materials={materials} onChanged={load} />}
      {sub === "month" && <StockMonth workers={staff} complexes={complexes} />}
      {sub === "count" && <StockCount workers={staff} complexes={complexes} materials={materials} onChanged={load} />}
      {sub === "codes" && <Codes materials={materials} onChanged={load} />}
    </div>
  );
}

// StockMonth: the monthly report of the warehouses.
function StockMonth({ workers, complexes }: { workers: Staff[]; complexes: Complex[] }) {
  const [month, setMonth] = useState(today().slice(0, 7));
  const [from, to] = monthDays(`${month}-01`);
  return (
    <div>
      <div className="filters">
        <div><label>Месяц</label><input type="month" value={month} max={today().slice(0, 7)} onChange={(e) => e.target.value && setMonth(e.target.value)} /></div>
      </div>
      <TableReports kind="stock" query={`range=custom&from=${from}&to=${to}`} workers={workers} complexes={complexes} />
    </div>
  );
}

// Warehouses: 0 — the common warehouse of the management company, otherwise the warehouse of a residential complex.
const COMMON = "Общий склад";
const whName = (id: number, m: Material | null, all: { complexId: number; complexName: string }[]) =>
  id === 0 ? COMMON : `Склад ЖК ${(m?.complexes ?? all).find((c) => c.complexId === id)?.complexName ?? ""}`;

function WarehouseSelect({ value, onChange, list, label }: {
  value: number; onChange: (v: number) => void; list: { complexId: number; complexName: string }[]; label: string;
}) {
  return (
    <select value={value} onChange={(e) => onChange(Number(e.target.value))} aria-label={label} style={{ flex: 1 }}>
      <option value={0}>{COMMON}</option>
      {list.map((c) => <option key={c.complexId} value={c.complexId}>ЖК {c.complexName}</option>)}
    </select>
  );
}

const qtyCell = (qty: number, low: boolean, unit: string, min: number) => (
  <>
    {low ? <span className="badge emergency">{fmtQty(qty)} {unit}</span> : `${fmtQty(qty)} ${unit}`}
    {min > 0 && <div className="hint">мин {fmtQty(min)}</div>}
  </>
);

function Materials({ workers, list, load }: { workers: Staff[]; list: Material[]; load: () => void }) {
  const [open, setOpen] = useState<number | "new" | null>(null);
  const [analogOf, setAnalogOf] = useState<Material | null>(null); // a new item of another maker
  const [q, setQ] = useState("");
  const selected = open === "new" ? "new" : list.find((m) => m.id === open) ?? null;
  const complexes = list[0]?.complexes ?? [];
  const words = q.toLowerCase().split(/\s+/).filter(Boolean);
  // makers of the same goods stand next to each other
  const shown = list.filter((m) => words.every((w) => `${m.nameRu} ${m.nameUz} ${m.brand} ${m.article} ${m.codes.join(" ")}`.toLowerCase().includes(w)))
    .sort((x, y) => Number(y.active) - Number(x.active) || (x.groupName ?? x.nameRu).localeCompare(y.groupName ?? y.nameRu, "ru") || x.brand.localeCompare(y.brand));
  const pick = (m: Material) => { setOpen(m.id); setAnalogOf(null); };

  return (
    <div className="split roomy">
      <div>
        <p className="row">
          <button className="small" onClick={() => { setOpen("new"); setAnalogOf(null); }}>+ Материал</button>
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Название, фирма, артикул, штрихкод" style={{ maxWidth: 280 }} aria-label="Поиск по складу" />
          <span className="hint">Общий склад УК — для всех диспетчеров; склад ЖК — для диспетчеров этого ЖК. Перемещение — в карточке материала.</span>
        </p>
        <table>
          <thead>
            <tr>
              <th>Материал</th><th>{COMMON}</th>
              {complexes.map((c) => <th key={c.complexId}>ЖК {c.complexName}</th>)}
              <th>На руках</th><th>Закупка / продажа</th>
            </tr>
          </thead>
          <tbody>
            {shown.map((m) => (
              <tr key={m.id} className={`clickable ${selected !== "new" && selected?.id === m.id ? "selected" : ""}`}
                style={{ opacity: m.active ? 1 : 0.45 }} onClick={() => pick(m)}>
                <td>
                  {m.nameRu}{m.brand && <b> · {m.brand}</b>}
                  <div className="hint">{[m.nameUz, m.article && `арт. ${m.article}`].filter(Boolean).join(" · ")}</div>
                  {m.groupId && <div className="group-tag">есть аналоги других фирм</div>}
                </td>
                <td>{qtyCell(m.warehouseQty, m.low, m.unit, m.minQty)}</td>
                {m.complexes.map((c) => <td key={c.complexId}>{qtyCell(c.qty, c.low, m.unit, c.minQty)}</td>)}
                <td>{fmtQty(m.onHandsQty)} {m.unit}</td>
                <td className="hint">{m.cost != null ? fmtSum(m.cost) : "—"}<div>{m.price != null ? fmtSum(m.price) : "—"}</div></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div>
        {selected && (
          <div className="panel">
            {selected !== "new" && <StockOps m={selected} workers={workers} onDone={load} />}
            {selected !== "new" && selected.complexes.length > 0 && <ComplexMins m={selected} onDone={load} />}
            <MaterialForm key={selected === "new" ? `new${analogOf?.id ?? ""}` : selected.id} m={selected === "new" ? null : selected} like={analogOf} all={list}
              onAnalogue={(m) => { setAnalogOf(m); setOpen("new"); }}
              onSaved={() => { if (selected === "new") setOpen(null); load(); }} />
          </div>
        )}
      </div>
    </div>
  );
}

const OPS: Record<string, string> = {
  receipt: "Приход на склад",
  issue: "Выдать исполнителю",
  return: "Возврат от исполнителя на склад",
  transfer: "Переместить между складами",
  adjust: "Инвентаризация склада (фактический остаток)",
};

function StockOps({ m, workers, onDone }: { m: Material; workers: Staff[]; onDone: () => void }) {
  const [kind, setKind] = useState("receipt");
  const [qty, setQty] = useState("");
  const [holderId, setHolderId] = useState(0);
  const [complexId, setComplexId] = useState(0); // the warehouse (transfer: from)
  const [toComplexId, setToComplexId] = useState(m.complexes[0]?.complexId ?? 0);
  const [comment, setComment] = useState("");
  const a = useAction();
  const needsWorker = kind === "issue" || kind === "return";
  // a complex warehouse supplies the workers of that complex
  const choosable = kind === "issue" && complexId ? workers.filter((w) => w.complexIds?.includes(complexId)) : workers;
  const balance = complexId ? m.complexes.find((c) => c.complexId === complexId)?.qty ?? 0 : m.warehouseQty;
  return (
    <div className="card">
      <h2>{materialText(m)}</h2>
      <p>
        {COMMON}: <b>{fmtQty(m.warehouseQty)} {m.unit}</b>
        {m.complexes.map((c) => <span key={c.complexId}> · ЖК {c.complexName}: <b>{fmtQty(c.qty)}</b></span>)}
        {" "}· на руках: {fmtQty(m.onHandsQty)} {m.unit}
      </p>
      <select value={kind} onChange={(e) => setKind(e.target.value)}>
        {Object.entries(OPS).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
      </select>
      {kind === "transfer" && (
        <div className="row">
          <WarehouseSelect value={complexId} onChange={setComplexId} list={m.complexes} label="Откуда" />
          <span>→</span>
          <WarehouseSelect value={toComplexId} onChange={setToComplexId} list={m.complexes} label="Куда" />
        </div>
      )}
      <div className="row">
        {kind !== "transfer" && (
          <WarehouseSelect value={complexId} onChange={(v) => { setComplexId(v); setHolderId(0); }} list={m.complexes} label="Склад" />
        )}
        <input value={qty} onChange={(e) => setQty(e.target.value)} placeholder={kind === "adjust" ? "факт" : "кол-во"}
          inputMode="decimal" style={{ flex: 1, maxWidth: 120 }} />
      </div>
      {kind !== "receipt" && kind !== "adjust" && kind !== "return" && (
        <p className="hint" style={{ margin: "2px 0" }}>На складе «{whName(complexId, m, [])}»: {fmtQty(balance)} {m.unit}</p>
      )}
      {needsWorker && (
        <select value={holderId} onChange={(e) => setHolderId(Number(e.target.value))}>
          <option value={0}>{choosable.length ? "— исполнитель —" : "— нет исполнителей этого ЖК —"}</option>
          {choosable.map((w) => <option key={w.id} value={w.id}>{w.fullName}</option>)}
        </select>
      )}
      <input value={comment} onChange={(e) => setComment(e.target.value)} placeholder="Комментарий (накладная, причина)" />
      {a.error && <p className="error">{a.error}</p>}
      <p>
        <GuardButton busy={a.busy}
          missing={qty === "" ? "Укажите количество" : needsWorker && !holderId ? "Выберите исполнителя"
            : kind === "transfer" && complexId === toComplexId && "Склад «откуда» и «куда» совпадают"}
          onClick={() => a.run(async () => {
            await api("staff", "/staff/inventory/moves", {
              body: { kind, materialId: m.id, qty: num(qty), holderId: needsWorker ? holderId : 0, complexId, toComplexId, comment },
            });
            setQty("");
            setComment("");
            onDone();
          })}>
          Провести
        </GuardButton>
      </p>
    </div>
  );
}

// ComplexMins: the minimum of the material in each complex warehouse; below it the dispatchers of that complex are told.
function ComplexMins({ m, onDone }: { m: Material; onDone: () => void }) {
  const [values, setValues] = useState<Record<number, string>>(() => Object.fromEntries(m.complexes.map((c) => [c.complexId, fmtQty(c.minQty)])));
  const a = useAction();
  return (
    <div className="card">
      <b>Минимум на складах ЖК</b>
      <p className="hint" style={{ marginTop: 4 }}>Ниже минимума — уведомление диспетчерам этого ЖК. Минимум общего склада — в карточке ниже.</p>
      {m.complexes.map((c) => (
        <div key={c.complexId} className="row" style={{ marginBottom: 6 }}>
          <span className="spacer">ЖК {c.complexName}</span>
          <input value={values[c.complexId] ?? ""} inputMode="decimal" style={{ width: 90 }} aria-label={`Минимум ЖК ${c.complexName}`}
            onChange={(e) => setValues({ ...values, [c.complexId]: e.target.value })} />
          <button className="small secondary" disabled={a.busy || num(values[c.complexId] ?? "") === c.minQty}
            onClick={() => a.run(async () => {
              await api("staff", `/staff/inventory/materials/${m.id}/min`, { method: "PUT", body: { complexId: c.complexId, minQty: num(values[c.complexId] ?? "") } });
              onDone();
            })}>
            Сохранить
          </button>
        </div>
      ))}
      {a.error && <p className="error">{a.error}</p>}
    </div>
  );
}

function MaterialForm({ m, like, all, onAnalogue, onSaved }: { m: Material | null; like: Material | null; all: Material[]; onAnalogue: (m: Material) => void; onSaved: () => void }) {
  const base = m ?? like; // an analogue starts as a copy: only the maker, the article and the price differ
  const [f, setF] = useState({
    nameRu: base?.nameRu ?? "", nameUz: base?.nameUz ?? "", unit: base?.unit ?? "шт", ikpu: base?.ikpu ?? "", brand: m?.brand ?? "", article: m?.article ?? "", code: "",
    price: base?.price != null ? String(base.price) : "", cost: m?.cost != null ? String(m.cost) : "", minQty: m ? fmtQty(m.minQty) : "0", active: m?.active ?? true,
  });
  const [analogOf, setAnalogOf] = useState(like?.id ?? 0);
  const twins = m?.groupId ? all.filter((x) => x.groupId === m.groupId && x.id !== m.id) : [];
  const money = (v: string) => (v === "" ? null : Number(v.replace(/[^0-9]/g, "")));
  const a = useAction();
  const set = (k: keyof typeof f) => (e: ChangeEvent<HTMLInputElement>) =>
    setF({ ...f, [k]: e.target.type === "checkbox" ? e.target.checked : e.target.value });
  return (
    <div>
      <h3>{m ? "Карточка материала" : like ? "Такой же товар другой фирмы" : "Новый материал"}</h3>
      {like && <p className="hint">Аналог для «{materialText(like)}». Остатки у каждой фирмы свои; при пересчёте система увидит пересорт между ними.</p>}
      <label>Название (ru)</label><input value={f.nameRu} onChange={set("nameRu")} />
      <label>Название (uz)</label><input value={f.nameUz} onChange={set("nameUz")} />
      <div className="row">
        <div style={{ flex: 1 }}><label>Фирма-производитель</label><input value={f.brand} onChange={set("brand")} list="brands" placeholder="Ceresit" autoFocus={!!like} /></div>
        <div style={{ flex: 1 }}><label>Артикул</label><input value={f.article} onChange={set("article")} /></div>
      </div>
      <datalist id="brands">{[...new Set(all.map((x) => x.brand).filter(Boolean))].sort().map((b) => <option key={b} value={b} />)}</datalist>
      <div className="row">
        <div style={{ flex: 1 }}><label>Единица</label><input value={f.unit} onChange={set("unit")} /></div>
        <div style={{ flex: 1 }}><label>Минимум на общем складе</label><input value={f.minQty} onChange={set("minQty")} inputMode="decimal" /></div>
      </div>
      <div className="row">
        <div style={{ flex: 1 }}><label>Цена закупки, сум</label><input value={f.cost} onChange={set("cost")} inputMode="numeric" placeholder="из последнего прихода" /></div>
        <div style={{ flex: 1 }}><label>Цена продажи, сум</label><input value={f.price} onChange={set("price")} inputMode="numeric" /></div>
      </div>
      <label>{m?.codes.length ? "Добавить штрихкод" : "Штрихкод"}</label>
      <input value={f.code} onChange={set("code")} placeholder="Поставьте сюда курсор и просканируйте" />
      {!!m?.codes.length && <p className="hint">Известные коды: {m.codes.join(", ")}</p>}
      {m && (twins.length > 0
        ? <p className="hint">Аналоги: {twins.map((x) => x.brand || x.nameRu).join(", ")}. <button type="button" className="small secondary" onClick={() => setAnalogOf(analogOf === -1 ? 0 : -1)}>{analogOf === -1 ? "Оставить в группе" : "Убрать из группы"}</button>{analogOf === -1 && " — после сохранения"}</p>
        : (
          <>
            <label>Это аналог товара</label>
            <select value={analogOf} onChange={(e) => setAnalogOf(Number(e.target.value))}>
              <option value={0}>— нет —</option>
              {all.filter((x) => x.id !== m.id && x.active && x.unit === f.unit).map((x) => <option key={x.id} value={x.id}>{materialText(x)}</option>)}
            </select>
          </>
        ))}
      <label>Код ИКПУ (MXIK)</label><input value={f.ikpu} onChange={set("ikpu")} placeholder="17 цифр, для платных заявок" />
      <label className="row" style={{ color: "inherit" }}>
        <input type="checkbox" checked={f.active} onChange={set("active")} /> Используется
      </label>
      {a.error && <p className="error">{a.error}</p>}
      <p className="row">
        <button className="secondary" disabled={a.busy}
          onClick={() => a.run(async () => {
            const body = { ...f, minQty: num(f.minQty), price: money(f.price), cost: money(f.cost), analogOf };
            if (m) await api("staff", `/staff/inventory/materials/${m.id}`, { method: "PUT", body });
            else await api("staff", "/staff/inventory/materials", { body });
            setF((x) => ({ ...x, code: "" }));
            onSaved();
          })}>
          Сохранить карточку
        </button>
        {m && <button className="secondary" onClick={() => onAnalogue(m)}>+ Такой же другой фирмы</button>}
      </p>
    </div>
  );
}

function OnHands() {
  const [list, setList] = useState<Holding[]>([]);
  const [tools, setTools] = useState<Tool[]>([]);
  useEffect(() => {
    api<Holding[]>("staff", "/staff/inventory/holdings").then((l) => setList(l ?? [])).catch(() => {});
    api<Tool[]>("staff", "/staff/inventory/tools").then((l) => setTools((l ?? []).filter((t) => t.holderId))).catch(() => {});
  }, []);
  const people = [...new Set([...list.map((h) => h.holderName), ...tools.map((t) => t.holderName ?? "")])].sort();
  return (
    <div>
      <p className="hint">Подотчёт исполнителей ваших ЖК. При увольнении это обходной лист: всё из списка нужно вернуть на склад.</p>
      {people.length === 0 && <p>У исполнителей ничего нет на руках.</p>}
      {people.map((name) => (
        <div key={name} className="card">
          <b>{name}</b>
          <ul>
            {list.filter((h) => h.holderName === name).map((h) => <li key={h.materialId}>{h.nameRu}{h.brand && ` · ${h.brand}`} — {fmtQty(h.qty)} {h.unit}</li>)}
            {tools.filter((t) => t.holderName === name).map((t) => <li key={t.id}>🔧 {t.invNumber} · {t.name} {t.brand}{t.serial && ` · S/N ${t.serial}`}</li>)}
          </ul>
        </div>
      ))}
    </div>
  );
}

const TOOL_STATUS: Record<string, string> = { ok: "исправен", repair: "в ремонте", written_off: "списан" };

function Tools({ workers }: { workers: Staff[] }) {
  const [list, setList] = useState<Tool[]>([]);
  const [selected, setSelected] = useState<Tool | null>(null);
  const [creating, setCreating] = useState(false);
  const load = useCallback(() => {
    api<Tool[]>("staff", "/staff/inventory/tools").then((l) => {
      setList(l ?? []);
      setSelected((s) => (s ? (l ?? []).find((t) => t.id === s.id) ?? null : null));
    }).catch(() => {});
  }, []);
  useEffect(load, [load]);
  return (
    <div className="split roomy">
      <div>
        <p><button className="small" onClick={() => { setCreating(true); setSelected(null); }}>+ Инструмент</button></p>
        <table>
          <thead><tr><th>Инв. №</th><th>Название</th><th>Серийный №</th><th>Где</th><th>Поверка / ТО</th></tr></thead>
          <tbody>
            {list.map((t) => (
              <tr key={t.id} className={`clickable ${selected?.id === t.id ? "selected" : ""}`} onClick={() => { setSelected(t); setCreating(false); }}>
                <td>{t.invNumber}</td>
                <td>{t.name}{t.brand && <b> · {t.brand}</b>}</td>
                <td className="hint">{t.serial || "—"}</td>
                <td>{t.status !== "ok" ? TOOL_STATUS[t.status] : t.holderName ?? toolPlace(t)}</td>
                <td>{t.nextCheck ? <span className={t.checkDue ? "badge urgent" : "hint"}>{fmtDay(t.nextCheck)}</span> : "—"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div>
        {creating && <ToolForm t={null} onSaved={() => { setCreating(false); load(); }} />}
        {selected && <ToolOps t={selected} workers={workers} onDone={load} />}
        {selected && <ToolForm key={selected.id} t={selected} onSaved={load} />}
      </div>
    </div>
  );
}

const toolPlace = (t: Tool) => (t.complexName ? `склад ЖК ${t.complexName}` : "общий склад");

function ToolOps({ t, workers, onDone }: { t: Tool; workers: Staff[]; onDone: () => void }) {
  const [toId, setToId] = useState(0);
  const [toComplexId, setToComplexId] = useState(0);
  const [comment, setComment] = useState("");
  const complexes = useComplexes().list.map((c) => ({ complexId: c.id, complexName: c.name }));
  const a = useAction();
  const move = (kind: string) =>
    a.run(async () => {
      await api("staff", `/staff/inventory/tools/${t.id}/move`, { body: { kind, toId, toComplexId, comment } });
      setComment("");
      setToId(0);
      onDone();
    });
  // a tool from a complex warehouse goes to the workers of that complex
  const choosable = workers.filter((w) => w.id !== t.holderId && (t.holderId || !t.complexId || w.complexIds?.includes(t.complexId)));
  const here = t.complexId ?? 0;
  return (
    <div className="panel">
      <h2>{t.invNumber} · {t.name}</h2>
      <p>{TOOL_STATUS[t.status]} · {t.holderName ? `на руках: ${t.holderName}` : toolPlace(t)}</p>
      {t.status === "ok" && (
        <div className="row">
          <select value={toId} onChange={(e) => setToId(Number(e.target.value))} style={{ flex: 1 }}>
            <option value={0}>{choosable.length ? "— кому —" : "— нет исполнителей этого ЖК —"}</option>
            {choosable.map((w) => <option key={w.id} value={w.id}>{w.fullName}</option>)}
          </select>
          <GuardButton busy={a.busy} missing={!toId && "Выберите, кому"} onClick={() => move(t.holderId ? "transfer" : "issue")}>{t.holderId ? "Передать" : "Выдать"}</GuardButton>
        </div>
      )}
      {(t.holderId || t.status !== "written_off") && (
        <div className="row">
          <WarehouseSelect value={toComplexId} onChange={setToComplexId} list={complexes} label="На какой склад" />
          {t.holderId
            ? <button className="secondary" disabled={a.busy} onClick={() => move("return")}>Вернуть на склад</button>
            : <GuardButton className="secondary" busy={a.busy} missing={toComplexId === here && "Инструмент уже на этом складе"} onClick={() => move("relocate")}>Переместить</GuardButton>}
        </div>
      )}
      <input value={comment} onChange={(e) => setComment(e.target.value)} placeholder="Комментарий (для списания обязателен)" />
      <p className="row">
        {t.status === "ok" && <button className="secondary" disabled={a.busy} onClick={() => move("repair")}>В ремонт</button>}
        {t.status === "repair" && <button className="secondary" disabled={a.busy} onClick={() => move("repaired")}>Из ремонта</button>}
        {t.status !== "written_off" && (
          <GuardButton className="danger" busy={a.busy} missing={!comment.trim() && "Укажите причину списания в комментарии"} onClick={() => move("writeoff")}>Списать</GuardButton>
        )}
      </p>
      {a.error && <p className="error">{a.error}</p>}
    </div>
  );
}

function ToolForm({ t, onSaved }: { t: Tool | null; onSaved: () => void }) {
  const [f, setF] = useState({ invNumber: t?.invNumber ?? "", name: t?.name ?? "", brand: t?.brand ?? "", serial: t?.serial ?? "", nextCheck: t?.nextCheck ?? "", comment: t?.comment ?? "" });
  const [ok, setOk] = useState(false);
  const [complexId, setComplexId] = useState(0);
  const complexes = useComplexes().list.map((c) => ({ complexId: c.id, complexName: c.name }));
  const a = useAction();
  const set = (k: keyof typeof f) => (e: ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value });
  return (
    <div className="panel">
      <h2>{t ? "Карточка инструмента" : "Новый инструмент"}</h2>
      <label>Инвентарный номер</label><input value={f.invNumber} onChange={set("invNumber")} placeholder="INV-0005" />
      <label>Название</label><input value={f.name} onChange={set("name")} />
      <div className="row">
        <div style={{ flex: 1 }}><label>Фирма</label><input value={f.brand} onChange={set("brand")} placeholder="Makita" /></div>
        <div style={{ flex: 1 }}><label>Серийный номер</label><input value={f.serial} onChange={set("serial")} placeholder="введите или просканируйте" /></div>
      </div>
      <label>Следующая поверка / ТО</label><input type="date" value={f.nextCheck} onChange={set("nextCheck")} />
      <label>Комментарий</label><input value={f.comment} onChange={set("comment")} />
      {!t && <><label>Склад</label><div className="row"><WarehouseSelect value={complexId} onChange={setComplexId} list={complexes} label="Склад" /></div></>}
      {a.error && <p className="error">{a.error}</p>}
      <p className="row">
        <button className={t ? "secondary" : ""} disabled={a.busy} onClick={() => a.run(async () => {
          if (t) await api("staff", `/staff/inventory/tools/${t.id}`, { method: "PUT", body: f });
          else await api("staff", "/staff/inventory/tools", { body: { ...f, complexId } });
          setOk(true);
          onSaved();
        })}>{t ? "Сохранить карточку" : "Добавить"}</button>
        {ok && t && <span className="success">✓ Сохранено</span>}
      </p>
    </div>
  );
}
