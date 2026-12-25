import { useCallback, useEffect, useMemo, useState } from "react";
import { api, downloadFile, type House, type Table } from "../lib/api";
import { cadastreComplete, formatCadastre } from "../lib/cadastre";
import { DataTable } from "../components/DataTable";
import { useAction, useLatest } from "../components/common";
import { AccessPanel } from "./PremiseAccess";

const EMPTY = {
  q: "", where: "", entrance: "", floorFrom: "", floorTo: "", number: "", kind: "", areaFrom: "", areaTo: "", role: "", language: "",
  inBot: "", verified: "", blocked: "", consent: "", hasCadastre: "", hasPhone: "", hasOpen: "", hasDebt: "", registeredFrom: "", registeredTo: "", requestsFrom: "", sort: "",
};
type Filter = typeof EMPTY;

const YESNO: [keyof Filter, string, string, string][] = [
  ["inBot", "В боте", "зарегистрирован", "не зарегистрирован"],
  ["verified", "Подтверждён", "да", "нет"],
  ["blocked", "Заблокирован", "да", "нет"],
  ["consent", "Согласие на обработку данных", "есть", "нет"],
  ["hasCadastre", "Кадастровый номер", "заполнен", "не заполнен"],
  ["hasPhone", "Телефон", "есть", "нет"],
  ["hasOpen", "Открытые заявки", "есть", "нет"],
  ["hasDebt", "Долг за услуги", "есть", "нет"],
];

// Subscribers: everybody the company knows — owners from the registry and residents of the bot — with filters on every field.
export function Subscribers() {
  const [f, setF] = useState<Filter>(EMPTY);
  const [houses, setHouses] = useState<House[]>([]);
  const [data, setData] = useState<{ total: number; limit: number; table: Table } | null>(null);
  const [offset, setOffset] = useState(0);
  const [edit, setEdit] = useState<{ id: number; title: string; numbers: string[] } | null>(null);
  const a = useAction();
  useEffect(() => { api<House[]>("staff", "/staff/houses").then((h) => setHouses(h ?? [])).catch(() => {}); }, []);

  const query = useMemo(() => {
    const p = new URLSearchParams();
    for (const [k, v] of Object.entries(f)) if (v.trim() && k !== "where") p.set(k, v.trim());
    if (f.where.startsWith("h:")) p.set("houseId", f.where.slice(2));
    if (f.where.startsWith("c:")) p.set("complexId", f.where.slice(2));
    return p.toString();
  }, [f]);
  const latest = useLatest();
  const load = useCallback(() => a.run(async () => {
    const fresh = latest();
    const d = await api<{ total: number; limit: number; table: Table }>("staff", `/staff/subscribers?${query}&offset=${offset}`);
    if (fresh()) setData(d);
  }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [query, offset]);
  useEffect(() => {
    const timer = setTimeout(load, 300); // typing in a filter does not send a request per letter
    return () => clearTimeout(timer);
  }, [load]);

  const set = (k: keyof Filter, v: string) => { setF({ ...f, [k]: v }); setOffset(0); };
  const text = (k: keyof Filter, label: string, mode: "text" | "numeric" | "decimal" = "text") => (
    <div><label>{label}</label><input value={f[k]} inputMode={mode} aria-label={label} onChange={(e) => set(k, e.target.value)} /></div>
  );
  const pair = (from: keyof Filter, to: keyof Filter, label: string, type = "text") => (
    <div>
      <label>{label}</label>
      <div className="pair">
        <input type={type} value={f[from]} placeholder="от" inputMode="decimal" aria-label={`${label}, от`} onChange={(e) => set(from, e.target.value)} />
        <input type={type} value={f[to]} placeholder="до" inputMode="decimal" aria-label={`${label}, до`} onChange={(e) => set(to, e.target.value)} />
      </div>
    </div>
  );
  const select = (k: keyof Filter, label: string, options: [string, string][]) => (
    <div>
      <label>{label}</label>
      <select value={f[k]} aria-label={label} onChange={(e) => set(k, e.target.value)}>
        <option value="">все</option>
        {options.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
      </select>
    </div>
  );
  const active = Object.entries(f).filter(([k, v]) => v && !["q", "where", "sort"].includes(k)).length;

  const openCadastre = (id: number) => {
    if (!data) return;
    const row = data.table.rows[data.table.rowIds?.indexOf(id) ?? -1];
    const cell = (k: string) => String(row?.[data.table.columns.findIndex((c) => c.key === k)] ?? "");
    setEdit({ id, title: `${cell("house")}, ${cell("kind")} ${cell("number")}`, numbers: cell("cadastre") ? cell("cadastre").split(", ") : [""] });
  };

  return (
    <div>
      <div className="filters">
        <div style={{ flex: 1, minWidth: 260 }}>
          <label>Поиск</label>
          <input value={f.q} onChange={(e) => set("q", e.target.value)} placeholder="ФИО, @username, телефон, кадастровый номер, лицевой счёт" />
        </div>
        <div>
          <label>ЖК или дом</label>
          <select value={f.where} onChange={(e) => set("where", e.target.value)}>
            <option value="">все</option>
            {[...new Map(houses.map((h) => [h.complexId, h.complexName])).entries()].map(([id, name]) => (
              <optgroup key={id} label={`ЖК ${name}`}>
                <option value={`c:${id}`}>Весь ЖК {name}</option>
                {houses.filter((h) => h.complexId === id).map((h) => <option key={h.id} value={`h:${h.id}`}>{h.name}</option>)}
              </optgroup>
            ))}
          </select>
        </div>
        <div>
          <label>Порядок</label>
          <select value={f.sort} onChange={(e) => set("sort", e.target.value)}>
            <option value="">по адресу</option><option value="name">по имени</option><option value="registered">новые в боте</option><option value="requests">по числу заявок</option>
          </select>
        </div>
        <button className="secondary" disabled={a.busy} onClick={() => a.run(() => downloadFile("staff", `/staff/subscribers.xlsx?${query}`, "subscribers.xlsx", "GET"))}>
          ⬇ Excel
        </button>
      </div>
      <details className="card">
        <summary>Все фильтры{active > 0 && <> · включено: {active} <button className="small secondary" onClick={(e) => { e.preventDefault(); setF(EMPTY); setOffset(0); }}>Сбросить</button></>}</summary>
        <div className="filter-grid">
          {text("entrance", "Подъезд")}
          {pair("floorFrom", "floorTo", "Этаж")}
          {text("number", "Номер помещения")}
          {select("kind", "Тип помещения", [["apartment", "квартира"], ["commercial", "нежилое"], ["parking", "машиноместо"], ["storage", "кладовка"]])}
          {pair("areaFrom", "areaTo", "Площадь, м²")}
          {select("role", "Кто", [["owner", "собственник"], ["family", "член семьи"], ["tenant", "арендатор"], ["none", "нет данных о собственнике"]])}
          {select("language", "Язык", [["uz", "узбекский"], ["ru", "русский"]])}
          {YESNO.map(([k, label, yes, no]) => <div key={k} style={{ display: "contents" }}>{select(k, label, [["yes", yes], ["no", no]])}</div>)}
          {pair("registeredFrom", "registeredTo", "Дата регистрации в боте", "date")}
          {text("requestsFrom", "Заявок не меньше", "numeric")}
        </div>
      </details>
      {a.error && <p className="error">{a.error}</p>}
      {data && (
        <>
          <p className="hint">
            Найдено: <b>{data.total}</b>. Строка — человек и его помещение; нажмите на неё, чтобы открыть кадастровый номер, собственников и доступ в боте.
            Члены семьи и арендаторы видны, когда вошли в бота по приглашению.
          </p>
          {edit && (
            <div className="card" key={edit.id}>
              <div className="row"><b className="spacer">{edit.title}</b><button className="small secondary" onClick={() => setEdit(null)}>Закрыть</button></div>
              <CadastreForm id={edit.id} numbers={edit.numbers} onSaved={() => { setEdit(null); load(); }} />
              <AccessPanel premiseId={edit.id} onChanged={load} />
            </div>
          )}
          {data.total === 0 ? <p>Никого не нашлось — ослабьте фильтры.</p> : <DataTable table={data.table} onRow={openCadastre} />}
          {data.total > data.limit && (
            <p className="row">
              <button className="small secondary" disabled={offset === 0 || a.busy} onClick={() => setOffset(Math.max(0, offset - data.limit))}>← Назад</button>
              <span className="hint">{offset + 1}–{Math.min(offset + data.limit, data.total)} из {data.total}</span>
              <button className="small secondary" disabled={offset + data.limit >= data.total || a.busy} onClick={() => setOffset(offset + data.limit)}>Дальше →</button>
            </p>
          )}
        </>
      )}
    </div>
  );
}

// CadastreForm: the numbers a resident can sign in with — the new form and, if the papers are old, the old one.
function CadastreForm({ id, numbers, onSaved }: { id: number; numbers: string[]; onSaved: () => void }) {
  const [list, setList] = useState(numbers.length < 2 ? [...numbers, ""] : numbers);
  const a = useAction();
  const wrong = list.some((n) => n.trim() && !cadastreComplete(n));
  return (
    <div>
      <h3>Кадастровый номер</h3>
      <p className="hint">Житель вводит его при входе в бота. Новый вид — 18 цифр, старый — 21; если в документах жителя старый номер, запишите оба.</p>
      {list.map((n, i) => (
        <input key={i} value={n} placeholder={i === 0 ? "10:01:01:01:01:00012:045" : "старый номер, если есть"} style={{ marginBottom: 6, maxWidth: 360, display: "block" }}
          onChange={(e) => setList(list.map((x, j) => (j === i ? e.target.value : x)))}
          onBlur={() => setList(list.map((x, j) => (j === i && !x.includes("/") ? formatCadastre(x) : x)))} />
      ))}
      {wrong && <p className="hint">В номере должно быть 18 или 21 цифра.</p>}
      {a.error && <p className="error">{a.error}</p>}
      <button disabled={a.busy || wrong}
        onClick={() => a.run(async () => { await api("staff", `/staff/premises/${id}/cadastre`, { method: "PUT", body: { numbers: list.filter((x) => x.trim()) } }); onSaved(); })}>
        Сохранить номер
      </button>
    </div>
  );
}
