import { useCallback, useEffect, useRef, useState } from "react";
import { api, type Schedule, type ScheduleWorker, type Staff, type Week } from "../lib/api";
import { GuardButton, useAction } from "../components/common";
import { fmtDay } from "../lib/format";
import { ABSENCE } from "./Calendar";
import { SPECS } from "./StaffAdmin";

const DAYS = ["пн", "вт", "ср", "чт", "пт", "сб", "вс"];

const week = (from: string, to: string, days: number[], extra: Record<number, [string, string]> = {}): Week =>
  DAYS.map((_, i) => extra[i] ?? (days.includes(i) ? [from, to] : null));

// Ready-made weeks: one click fills the row, then single days can be adjusted.
const PRESETS: [string, Week][] = [
  ["пн–пт 9–18", week("09:00", "18:00", [0, 1, 2, 3, 4])],
  ["пн–сб 9–18", week("09:00", "18:00", [0, 1, 2, 3, 4, 5])],
  ["пн–пт 9–18, сб 9–14", week("09:00", "18:00", [0, 1, 2, 3, 4], { 5: ["09:00", "14:00"] })],
  ["пн–пт 8–17", week("08:00", "17:00", [0, 1, 2, 3, 4])],
  ["ежедневно 9–18", week("09:00", "18:00", [0, 1, 2, 3, 4, 5, 6])],
  ["ежедневно 8–20", week("08:00", "20:00", [0, 1, 2, 3, 4, 5, 6])],
];

// "09:00" -> "9", "09:30" -> "9:30"
const short = (t: string) => {
  const [h, m] = t.split(":");
  return m === "00" ? String(Number(h)) : `${Number(h)}:${m}`;
};
const same = (a: Week, b: Week) => JSON.stringify(a) === JSON.stringify(b);

interface Absence { id: number; staffId: number; fullName: string; dateFrom: string; dateTo: string; kind: string; comment: string | null }
interface Holiday { day: string; title: string }

// WorkSchedule: working hours of each worker for every day of the week, absences and public holidays.
// The planner and the residents' visit windows follow it; the calendar shades the time outside the hours.
export function WorkSchedule() {
  const [board, setBoard] = useState<ScheduleWorker[]>([]);
  const [draft, setDraft] = useState<Record<number, Week>>({});
  const [editing, setEditing] = useState<{ id: number; day: number } | null>(null);
  const [saved, setSaved] = useState(false);
  const a = useAction();

  const load = useCallback(() => {
    const today = new Date().toLocaleDateString("sv-SE", { timeZone: "Asia/Tashkent" });
    api<Schedule>("staff", `/staff/schedule?date=${today}`).then((s) => setBoard(s.workers)).catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(load, [load]);

  const weekOf = (w: ScheduleWorker) => draft[w.id] ?? w.week;
  const setWeek = (w: ScheduleWorker, wk: Week) => {
    setSaved(false);
    setDraft((d) => {
      const next = { ...d };
      if (same(wk, w.week)) delete next[w.id];
      else next[w.id] = wk;
      return next;
    });
  };
  const changed = board.filter((w) => draft[w.id]);

  const save = () => a.run(async () => {
    for (const w of changed) await api("staff", `/staff/staff/${w.id}/shift`, { method: "PUT", body: { week: draft[w.id] } });
    setDraft({});
    setSaved(true);
    load();
  });

  return (
    <div className="stack-lg">
      <section className="card">
        <div className="row" style={{ marginBottom: 6 }}>
          <h3 className="spacer" style={{ margin: 0 }}>Часы работы</h3>
          <select className="compact" value="" aria-label="Шаблон для всех мастеров"
            onChange={(e) => { const p = PRESETS[Number(e.target.value)]; if (p) board.forEach((w) => setWeek(w, p[1])); }}>
            <option value="">Шаблон для всех…</option>
            {PRESETS.map(([label], i) => <option key={label} value={i}>{label}</option>)}
          </select>
        </div>
        <p className="hint" style={{ marginTop: 0 }}>
          Щёлкните по дню, чтобы изменить часы. Мастер получает заявки только в свои часы — и в календаре, и у планировщика.
        </p>
        {board.length === 0 && <p className="hint">Нет активных исполнителей — добавьте их в «Сотрудниках».</p>}
        {board.length > 0 && (
          <div className="week-table" role="table" aria-label="Часы работы мастеров">
            <div className="week-row week-head" role="row">
              <span role="columnheader">Мастер</span>
              {DAYS.map((d, i) => <span key={d} role="columnheader" className={i >= 5 ? "weekend" : ""}>{d}</span>)}
              <span role="columnheader" />
            </div>
            {board.map((w) => {
              const wk = weekOf(w);
              const hours = wk.reduce((s, h) => s + (h ? (toMin(h[1]) - toMin(h[0])) / 60 : 0), 0);
              return (
                <div key={w.id} className={`week-row ${draft[w.id] ? "dirty" : ""}`} role="row">
                  <span className="week-name" role="cell">
                    <b>{w.fullName}</b>
                    <span className="hint">{SPECS[w.specialization ?? ""] ?? "—"} · {Math.round(hours)} ч/нед</span>
                  </span>
                  {wk.map((h, i) => (
                    <span key={i} role="cell" className="week-cell-wrap">
                      <button type="button" className={`week-cell ${h ? "" : "off"} ${i >= 5 ? "weekend" : ""} ${JSON.stringify(h) !== JSON.stringify(w.week[i]) ? "changed" : ""}`}
                        aria-label={`${w.fullName}, ${DAYS[i]}: ${h ? `${h[0]}–${h[1]}` : "выходной"}`}
                        onClick={() => setEditing(editing?.id === w.id && editing.day === i ? null : { id: w.id, day: i })}>
                        {h ? `${short(h[0])}–${short(h[1])}` : "—"}
                      </button>
                      {editing?.id === w.id && editing.day === i && (
                        <DayEditor day={i} value={h} onClose={() => setEditing(null)}
                          onChange={(v) => setWeek(w, wk.map((x, j) => (j === i ? v : x)))}
                          onAllWorkdays={(v) => setWeek(w, wk.map((x) => (x ? v : x)))} />
                      )}
                    </span>
                  ))}
                  <span role="cell">
                    <select className="compact" value="" aria-label={`Шаблон для ${w.fullName}`}
                      onChange={(e) => {
                        const v = e.target.value;
                        if (v.startsWith("p")) setWeek(w, PRESETS[Number(v.slice(1))][1]);
                        if (v.startsWith("w")) { const src = board.find((x) => x.id === Number(v.slice(1))); if (src) setWeek(w, weekOf(src)); }
                      }}>
                      <option value="">Шаблон…</option>
                      {PRESETS.map(([label], i) => <option key={label} value={`p${i}`}>{label}</option>)}
                      {board.filter((x) => x.id !== w.id).map((x) => <option key={x.id} value={`w${x.id}`}>как у {x.fullName}</option>)}
                    </select>
                  </span>
                </div>
              );
            })}
          </div>
        )}
        {a.error && <p className="error">{a.error}</p>}
        {(changed.length > 0 || saved) && (
          <div className="row" style={{ marginTop: 10 }}>
            {changed.length > 0 && (
              <>
                <button className="small" disabled={a.busy} onClick={save}>Сохранить ({changed.length})</button>
                <button className="small secondary" disabled={a.busy} onClick={() => { setDraft({}); setEditing(null); }}>Отменить</button>
              </>
            )}
            {saved && changed.length === 0 && <span className="success">✓ Сохранено</span>}
          </div>
        )}
      </section>

      <div className="grid2 align-start">
        <Absences />
        <Holidays />
      </div>
    </div>
  );
}

const toMin = (t: string) => {
  const [h, m] = t.split(":").map(Number);
  return h * 60 + m;
};

// DayEditor: a small popover under the day — hours, day off, the same hours for all working days.
function DayEditor({ day, value, onChange, onAllWorkdays, onClose }: {
  day: number; value: [string, string] | null; onChange: (v: [string, string] | null) => void;
  onAllWorkdays: (v: [string, string]) => void; onClose: () => void;
}) {
  const [from, setFrom] = useState(value?.[0] ?? "09:00");
  const [to, setTo] = useState(value?.[1] ?? "18:00");
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const out = (e: MouseEvent) => ref.current && !ref.current.contains(e.target as Node) && !(e.target as HTMLElement).closest(".week-cell") && onClose();
    const esc = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    document.addEventListener("mousedown", out);
    document.addEventListener("keydown", esc);
    return () => { document.removeEventListener("mousedown", out); document.removeEventListener("keydown", esc); };
  }, [onClose]);
  const bad = toMin(to) <= toMin(from);
  const apply = () => { if (!bad) { onChange([from, to]); onClose(); } };
  return (
    <div className="day-pop" ref={ref} role="dialog" aria-label={`Часы: ${DAYS[day]}`}>
      <div className="row nowrap">
        <input type="time" value={from} step={1800} onChange={(e) => setFrom(e.target.value)} aria-label="Начало" autoFocus />
        <span>–</span>
        <input type="time" value={to} step={1800} onChange={(e) => setTo(e.target.value)} aria-label="Конец"
          onKeyDown={(e) => e.key === "Enter" && apply()} />
      </div>
      {bad && <p className="error" style={{ margin: "6px 0 0", fontSize: 13 }}>Конец позже начала</p>}
      <div className="row" style={{ marginTop: 8 }}>
        <button type="button" className="small" disabled={bad} onClick={apply}>Готово</button>
        <button type="button" className="small secondary" onClick={() => { onChange(null); onClose(); }}>Выходной</button>
      </div>
      <button type="button" className="linklike" disabled={bad} onClick={() => { onAllWorkdays([from, to]); onClose(); }}>
        Эти часы — на все рабочие дни
      </button>
    </div>
  );
}

function Absences() {
  const [list, setList] = useState<Absence[]>([]);
  const [workers, setWorkers] = useState<Staff[]>([]);
  const [f, setF] = useState({ staffId: 0, dateFrom: "", dateTo: "", kind: "vacation", comment: "" });
  const a = useAction();
  const load = useCallback(() => {
    api<Absence[]>("staff", "/staff/absences").then((l) => setList(l ?? [])).catch(() => {});
    api<Staff[]>("staff", "/staff/workers").then((w) => setWorkers((w ?? []).filter((x) => x.active))).catch(() => {});
  }, []);
  useEffect(load, [load]);
  return (
    <section className="card">
      <h3 style={{ marginTop: 0 }}>Отпуска и больничные</h3>
      {list.length === 0 && <p className="hint">Нет запланированных отсутствий</p>}
      {list.map((x) => (
        <div key={x.id} className="row list-line">
          <span className="spacer">{x.fullName} · {ABSENCE[x.kind]} · {fmtDay(x.dateFrom)} — {fmtDay(x.dateTo)}</span>
          <button className="small secondary" aria-label="Удалить отсутствие"
            onClick={() => a.run(async () => { await api("staff", `/staff/absences/${x.id}`, { method: "DELETE" }); load(); })}>✕</button>
        </div>
      ))}
      <div className="form-grid" style={{ marginTop: 10 }}>
        <select value={f.staffId} onChange={(e) => setF({ ...f, staffId: Number(e.target.value) })} aria-label="Исполнитель">
          <option value={0}>Исполнитель…</option>
          {workers.map((w) => <option key={w.id} value={w.id}>{w.fullName}</option>)}
        </select>
        <select value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value })} aria-label="Причина">
          {Object.entries(ABSENCE).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
        </select>
        <input type="date" value={f.dateFrom} onChange={(e) => setF({ ...f, dateFrom: e.target.value })} aria-label="С" />
        <input type="date" value={f.dateTo} onChange={(e) => setF({ ...f, dateTo: e.target.value })} aria-label="По" />
      </div>
      <div className="row" style={{ marginTop: 8 }}>
        <GuardButton className="small" busy={a.busy}
          missing={!f.staffId ? "Выберите исполнителя" : (!f.dateFrom || !f.dateTo) && "Укажите даты"}
          onClick={() => a.run(async () => { await api("staff", "/staff/absences", { body: f }); setF({ ...f, dateFrom: "", dateTo: "" }); load(); })}>
          Добавить
        </GuardButton>
      </div>
      {a.error && <p className="error">{a.error}</p>}
    </section>
  );
}

function Holidays() {
  const [list, setList] = useState<Holiday[]>([]);
  const [f, setF] = useState({ day: "", title: "" });
  const a = useAction();
  const load = useCallback(() => {
    api<Holiday[]>("staff", "/staff/holidays").then((l) => setList(l ?? [])).catch(() => {});
  }, []);
  useEffect(load, [load]);
  return (
    <section className="card">
      <h3 style={{ marginTop: 0 }}>Праздники</h3>
      <p className="hint" style={{ marginTop: 0 }}>Нерабочие дни: визиты не ставятся, обычные сроки сдвигаются. Рамазан и Курбан хайит — после объявления.</p>
      <div className="scroll-list">
        {list.map((h) => (
          <div key={h.day} className="row list-line">
            <span className="hint" style={{ width: 88 }}>{fmtDay(h.day)}</span>
            <span className="spacer">{h.title}</span>
            <button className="small secondary" aria-label={`Удалить праздник ${h.title}`}
              onClick={() => a.run(async () => { await api("staff", `/staff/holidays/${h.day.slice(0, 10)}`, { method: "DELETE" }); load(); })}>✕</button>
          </div>
        ))}
      </div>
      <div className="row" style={{ marginTop: 10 }}>
        <input type="date" value={f.day} onChange={(e) => setF({ ...f, day: e.target.value })} style={{ width: 160 }} aria-label="Дата" />
        <input value={f.title} onChange={(e) => setF({ ...f, title: e.target.value })} placeholder="Ramazon hayiti / Рамазан хайит" className="spacer" aria-label="Название" />
        <GuardButton className="small" busy={a.busy} missing={!f.day ? "Укажите дату" : !f.title.trim() && "Укажите название"}
          onClick={() => a.run(async () => { await api("staff", "/staff/holidays", { body: f }); setF({ day: "", title: "" }); load(); })}>
          Добавить
        </GuardButton>
      </div>
      {a.error && <p className="error">{a.error}</p>}
    </section>
  );
}


