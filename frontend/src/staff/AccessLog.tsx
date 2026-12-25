import { useCallback, useEffect, useState } from "react";
import { api, type BlockedResident, type Table } from "../lib/api";
import { fmtDateTime, fmtPhone } from "../lib/format";
import { DataTable } from "../components/DataTable";
import { useAction, useLatest } from "../components/common";

const GROUPS: [string, string][] = [
  ["", "все события"], ["logins", "входы сотрудников"], ["failures", "неудачные входы"], ["staff", "учётные записи сотрудников"], ["residents", "доступ жителей"],
];

// AccessLog: who signed in, who opened or closed access to a premise and on what grounds. Nothing here can be edited.
export function AccessLog() {
  const [f, setF] = useState({ q: "", group: "", from: "", to: "" });
  const [offset, setOffset] = useState(0);
  const [data, setData] = useState<{ total: number; limit: number; table: Table } | null>(null);
  const a = useAction();
  const latest = useLatest();
  const load = useCallback(() => a.run(async () => {
    const fresh = latest();
    const p = new URLSearchParams({ offset: String(offset) });
    for (const [k, v] of Object.entries(f)) if (v.trim()) p.set(k, v.trim());
    const d = await api<{ total: number; limit: number; table: Table }>("staff", `/staff/admin/access-log?${p}`);
    if (fresh()) setData(d);
  }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [f, offset]);
  useEffect(() => {
    const timer = setTimeout(load, 300);
    return () => clearTimeout(timer);
  }, [load]);
  const set = (k: keyof typeof f, v: string) => { setF({ ...f, [k]: v }); setOffset(0); };

  return (
    <div>
      <Blocked onChanged={load} />
      <div className="filters">
        <div style={{ flex: 1, minWidth: 240 }}><label>Поиск</label><input value={f.q} aria-label="Поиск по журналу" onChange={(e) => set("q", e.target.value)} placeholder="ФИО, логин, телефон, адрес, IP" /></div>
        <div><label>События</label>
          <select value={f.group} aria-label="События" onChange={(e) => set("group", e.target.value)}>{GROUPS.map(([k, l]) => <option key={k} value={k}>{l}</option>)}</select>
        </div>
        <div><label>С</label><input type="date" value={f.from} aria-label="С даты" onChange={(e) => set("from", e.target.value)} /></div>
        <div><label>По</label><input type="date" value={f.to} aria-label="По дату" onChange={(e) => set("to", e.target.value)} /></div>
      </div>
      {a.error && <p className="error">{a.error}</p>}
      {data && (data.total === 0 ? <p className="hint">Событий нет.</p> : <DataTable table={data.table} />)}
      {data && data.total > data.limit && (
        <p className="row">
          <button className="small secondary" disabled={offset === 0 || a.busy} onClick={() => setOffset(Math.max(0, offset - data.limit))}>← Новее</button>
          <span className="hint">{offset + 1}–{Math.min(offset + data.limit, data.total)} из {data.total}</span>
          <button className="small secondary" disabled={offset + data.limit >= data.total || a.busy} onClick={() => setOffset(offset + data.limit)}>Раньше →</button>
        </p>
      )}
    </div>
  );
}

// Blocked: residents to whom the bot is closed, including those who no longer have any premise.
function Blocked({ onChanged }: { onChanged: () => void }) {
  const [list, setList] = useState<BlockedResident[]>([]);
  const a = useAction();
  const load = useCallback(async () => setList((await api<BlockedResident[]>("staff", "/staff/admin/blocked-residents")) ?? []), []);
  useEffect(() => { load().catch(() => {}); }, [load]);
  if (!list.length) return null;
  return (
    <details className="card">
      <summary>Заблокированные жители: {list.length}</summary>
      {list.map((r) => (
        <div key={r.id} className="person-row">
          <div className="spacer">
            <b>{r.name}</b> {r.username && `@${r.username} `}{r.phone && fmtPhone(r.phone)}
            <div className="hint">{fmtDateTime(r.at)}{r.by && `, ${r.by}`}{r.reason && ` · ${r.reason}`}</div>
          </div>
          <button className="small secondary" disabled={a.busy}
            onClick={() => a.run(async () => { await api("staff", `/staff/residents/${r.id}/blocked`, { body: { blocked: false } }); await load(); onChanged(); })}>
            Разблокировать
          </button>
        </div>
      ))}
      {a.error && <p className="error">{a.error}</p>}
    </details>
  );
}
