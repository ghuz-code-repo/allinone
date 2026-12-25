import { useCallback, useEffect, useRef, useState } from "react";
import { api, type ControlList } from "../lib/api";
import { fmtDateTime, premiseLabel } from "../lib/format";
import { RequestPanel } from "./Queue";
import { useLatest } from "../components/common";

// How the request got closed, from the last event that closed it.
const CLOSED_BY: Record<string, string> = {
  resident_accept: "житель принял",
  auto_close: "автоматически: житель не ответил",
  close: "диспетчер после звонка",
  incident_resolved: "вместе с инцидентом",
};

const TZ = "Asia/Tashkent";
const today = () => new Date().toLocaleDateString("sv-SE", { timeZone: TZ }); // YYYY-MM-DD
const shiftDay = (day: string, by: number) => new Date(Date.parse(day + "T00:00:00Z") + by * 86_400_000).toISOString().slice(0, 10);
const fmtTime = (iso: string | null) =>
  iso ? new Date(iso).toLocaleTimeString("ru-RU", { timeZone: TZ, hour: "2-digit", minute: "2-digit" }) : "";

// Control: every closed request of the day passes the dispatcher's review. The resident has already accepted the
// work (or the request closed on its own) and does not wait for this; a remark goes to the worker.
export function Control() {
  const [day, setDay] = useState(today);
  const [all, setAll] = useState(false); // every unchecked request, of any day
  const [data, setData] = useState<ControlList | null>(null);
  const [selected, setSelected] = useState<number | null>(null);
  const [tick, setTick] = useState(0);
  const [error, setError] = useState("");
  const advanceFrom = useRef<number | null>(null); // the request just checked: open the next unchecked one

  const latest = useLatest();
  const load = useCallback(() => {
    const fresh = latest();
    api<ControlList>("staff", `/staff/control?${all ? "unchecked=1" : `day=${day}`}`)
      .then((d) => {
        if (!fresh()) return;
        setData(d);
        setError("");
        setTick((t) => t + 1);
        const from = advanceFrom.current;
        advanceFrom.current = null;
        if (from && d.items.find((r) => r.id === from)?.checkedAt !== null) {
          const at = d.items.findIndex((r) => r.id === from);
          const next = [...d.items.slice(at + 1), ...d.items.slice(0, Math.max(at, 0))].find((r) => !r.checkedAt);
          if (next) setSelected(next.id);
        }
      })
      .catch((e) => setError(e.message));
  }, [day, all]);

  useEffect(() => {
    load();
    const timer = setInterval(load, 60_000);
    return () => clearInterval(timer);
  }, [load]);

  const items = data?.items ?? [];
  const left = items.filter((r) => !r.checkedAt).length;
  const remarks = items.filter((r) => r.checkRemark).length;
  const isToday = day === today();

  return (
    <div className={`split ${selected ? "has-selected" : ""}`}>
      <div>
        <div className="row" style={{ marginBottom: 8 }}>
          <button className={`chip ${!all ? "on" : ""}`} onClick={() => setAll(false)}>За день</button>
          <button className={`chip ${all ? "on" : ""}`} onClick={() => setAll(true)}>
            Все непроверенные{data ? ` · ${data.unchecked}` : ""}
          </button>
          {!all && (
            <>
              <button className="small secondary" aria-label="Предыдущий день" onClick={() => setDay((d) => shiftDay(d, -1))}>←</button>
              <input type="date" value={day} max={today()} onChange={(e) => e.target.value && setDay(e.target.value)} style={{ width: "auto" }} />
              <button className="small secondary" aria-label="Следующий день" disabled={isToday} onClick={() => setDay((d) => shiftDay(d, 1))}>→</button>
              {!isToday && <button className="small secondary" onClick={() => setDay(today())}>Сегодня</button>}
            </>
          )}
        </div>

        {data && (
          <p className="hint" style={{ margin: "4px 0 10px" }}>
            {all ? `Не проверено: ${items.length}` : `Закрыто ${isToday ? "сегодня" : "за день"}: ${items.length} · проверено: ${items.length - left} · осталось: ${left}`}
            {remarks > 0 && ` · с замечаниями: ${remarks}`}
          </p>
        )}
        {!all && data && data.uncheckedBefore > 0 && (
          <div className="notice warning row">
            <span className="spacer">За прошлые дни не проверено: <b>{data.uncheckedBefore}</b></span>
            <button className="small" onClick={() => setAll(true)}>Показать</button>
          </div>
        )}
        {error && <p className="error">{error}</p>}

        {data && items.length === 0 ? (
          <div className="card hint">{all ? "Все закрытые заявки проверены." : "За этот день закрытых заявок нет."}</div>
        ) : (
          <table>
            <thead>
              <tr><th>№</th><th>Закрыта</th><th>Проблема · адрес</th><th>Мастер</th><th>Как закрыта</th><th>Проверка</th></tr>
            </thead>
            <tbody>
              {items.map((r) => (
                <tr key={r.id} className={`clickable ${selected === r.id ? "selected" : ""} ${r.checkedAt ? "row-checked" : ""}`}
                  onClick={() => { setSelected(r.id); setTick((t) => t + 1); if (window.innerWidth <= 1000) window.scrollTo(0, 0); }}>
                  <td>{r.id}</td>
                  <td className="num" style={{ whiteSpace: "nowrap" }}>{all ? fmtDateTime(r.closedAt) : fmtTime(r.closedAt)}</td>
                  <td>
                    <div className="cell-title">{r.categoryRu ?? r.description.slice(0, 60)}</div>
                    <div className="hint">{premiseLabel(r)}</div>
                  </td>
                  <td className="hint">{r.assigneeName ?? "—"}</td>
                  <td>
                    <div>{CLOSED_BY[r.closedBy] ?? r.closedBy ?? "—"}</div>
                    <div className="row" style={{ gap: 4, marginTop: 4 }}>
                      {r.rating != null && <span className={`badge ${r.rating <= 2 ? "tone-danger" : "tone-neutral"}`}>{r.rating}★</span>}
                      {r.afterPhotos === 0 && <span className="badge tone-warning">нет фото</span>}
                      {r.reopenCount > 0 && <span className="badge tone-warning">возвратов: {r.reopenCount}</span>}
                    </div>
                  </td>
                  <td>
                    {!r.checkedAt ? <span className="badge tone-warning">ждёт</span>
                      : r.checkRemark ? <span className="badge tone-warning" title={r.checkRemark}>замечание</span>
                      : <span className="badge tone-success">✓</span>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
      <div>
        {selected && <button className="small secondary mobile-only" style={{ marginBottom: 8 }} onClick={() => setSelected(null)}>← К списку</button>}
        {selected
          ? <RequestPanel id={selected} tick={tick} onChanged={() => { advanceFrom.current = selected; load(); }} />
          : <p className="hint">Выберите заявку: фото «после», оценка жителя и история — справа. Проверенная заявка сменится следующей.</p>}
      </div>
    </div>
  );
}
