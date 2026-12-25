import { useCallback, useEffect, useMemo, useState, type DragEvent } from "react";
import { api, type PlanItem, type Schedule, type ScheduleWorker } from "../lib/api";
import { priorityLabel, statusLabel } from "../lib/i18n";
import { fmtDateTime, fmtWindow } from "../lib/format";
import { useAction, useLatest } from "../components/common";
import { RequestPanel } from "./Queue";
import { SPECS } from "./StaffAdmin";

// Board geometry: 07:00–21:00, 72 px per hour, 30-minute snapping.
const DAY_START = 7;
const DAY_END = 21;
const HOUR_PX = 72;
const SNAP = 30;
const TZ_OFFSET = "+05:00"; // Asia/Tashkent, no daylight saving time

export const ABSENCE: Record<string, string> = { vacation: "отпуск", sick: "больничный", training: "обучение", other: "отсутствует" };

const toMin = (hhmm: string) => {
  const [h, m] = hhmm.split(":").map(Number);
  return h * 60 + m;
};
// minutes from midnight in Tashkent for an ISO timestamp
const minOfDay = (iso: string) => {
  const t = new Date(iso).toLocaleTimeString("ru-RU", { timeZone: "Asia/Tashkent", hour: "2-digit", minute: "2-digit", hour12: false });
  return toMin(t);
};
const pad = (n: number) => String(n).padStart(2, "0");
const hhmm = (min: number) => `${pad(Math.floor(min / 60))}:${pad(min % 60)}`;
const x = (min: number) => ((min - DAY_START * 60) / 60) * HOUR_PX;
const shiftDate = (date: string, days: number) => {
  const d = new Date(`${date}T12:00:00${TZ_OFFSET}`);
  d.setUTCDate(d.getUTCDate() + days);
  return d.toISOString().slice(0, 10);
};
const today = () => new Date().toLocaleDateString("sv-SE", { timeZone: "Asia/Tashkent" });

type Ghost = { workerId: number; start: number };

// Calendar: the dispatcher's schedule board. New requests are placed by the planner (if switched on in the settings);
// the dispatcher moves them: drag a block, or press "Choose time" and click the time on a worker's row.
// While dragging, a preview of the visit with its real length follows the pointer.
// serves: the worker serves the residential complex of the request (otherwise the server refuses the visit).
const serves = (w: ScheduleWorker, item: PlanItem) => !w.complexIds || w.complexIds.includes(item.complexId);

export function Calendar({ onShifts }: { onShifts?: () => void }) {
  const [date, setDate] = useState(today());
  const [sc, setSc] = useState<Schedule | null>(null);
  const [selected, setSelected] = useState<number | null>(null);
  const [tick, setTick] = useState(0);
  const [moving, setMoving] = useState<number | null>(null); // request being dragged or placed by clicks
  const [ghost, setGhost] = useState<Ghost | null>(null);
  const [placing, setPlacing] = useState(false); // click-to-place mode (works without a mouse too)
  const [filter, setFilter] = useState("");
  const a = useAction();

  const latest = useLatest();
  const load = useCallback(() => {
    const fresh = latest();
    api<Schedule>("staff", `/staff/schedule?date=${date}`)
      .then((s) => {
        if (!fresh()) return;
        setSc(s);
        setTick((t) => t + 1);
      })
      .catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [date]);
  useEffect(() => {
    load();
    const timer = setInterval(load, 60_000);
    return () => clearInterval(timer);
  }, [load]);
  useEffect(() => {
    const esc = (e: KeyboardEvent) => e.key === "Escape" && stopMoving();
    window.addEventListener("keydown", esc);
    return () => window.removeEventListener("keydown", esc);
  }, []);

  const items = useMemo(() => new Map([...(sc?.visits ?? []), ...(sc?.unscheduled ?? [])].map((i) => [i.requestId, i])), [sc]);
  const movingItem = moving !== null ? items.get(moving) : undefined;

  // overlapping visits of the same worker
  const conflicts = useMemo(() => {
    const out = new Set<number>();
    const visits = sc?.visits ?? [];
    for (const v of visits)
      for (const w of visits) {
        if (v === w || v.assigneeId !== w.assigneeId || !v.visitAt || !w.visitAt) continue;
        const a1 = minOfDay(v.visitAt), b1 = minOfDay(w.visitAt);
        if (a1 < b1 + w.durationMin && b1 < a1 + v.durationMin) out.add(v.requestId);
      }
    return out;
  }, [sc]);

  function stopMoving() {
    setMoving(null);
    setGhost(null);
    setPlacing(false);
  }

  // the visit starts in the half-hour cell under the pointer (as in Outlook) and stays inside the board
  const minuteAt = (clientX: number, track: HTMLElement, duration: number) => {
    const rect = track.getBoundingClientRect();
    const raw = DAY_START * 60 + ((clientX - rect.left) / HOUR_PX) * 60;
    return Math.min(DAY_END * 60 - duration, Math.max(DAY_START * 60, Math.floor(raw / SNAP) * SNAP));
  };

  const problems = (worker: ScheduleWorker, item: PlanItem, start: number) => {
    const out: string[] = [];
    const visitAt = `${sc!.date}T${hhmm(start)}:00${TZ_OFFSET}`;
    if (!serves(worker, item)) out.push(`${worker.fullName} не обслуживает ЖК этой заявки`);
    if (item.assigneeId && item.assigneeId !== worker.id && ["in_progress", "paused"].includes(item.status))
      out.push(`${item.assigneeName ?? "мастер"} уже начал работу — заявка перейдёт к другому мастеру`);
    if (worker.absence) out.push(`${worker.fullName}: ${ABSENCE[worker.absence]}`);
    else if (!worker.worksToday) out.push(`${worker.fullName} в этот день не работает`);
    else if (start < toMin(worker.shiftStart) || start + item.durationMin > toMin(worker.shiftEnd))
      out.push(`визит вне смены (${worker.shiftStart}–${worker.shiftEnd})`);
    if (item.specialization && worker.specialization && item.specialization !== worker.specialization)
      out.push(`нужен ${SPECS[item.specialization] ?? item.specialization}, а у исполнителя — ${SPECS[worker.specialization] ?? worker.specialization}`);
    if (item.preferredFrom && item.preferredTo &&
      (new Date(visitAt) < new Date(item.preferredFrom) || new Date(visitAt).getTime() + item.durationMin * 60_000 > new Date(item.preferredTo).getTime()))
      out.push(`житель просил ${fmtWindow(item.preferredFrom, item.preferredTo)}`);
    if (new Date(visitAt).getTime() + item.durationMin * 60_000 > new Date(item.resolveDeadline).getTime())
      out.push(`визит позже срока SLA (${fmtDateTime(item.resolveDeadline)})`);
    const busy = (sc?.visits ?? []).some((v) => v.assigneeId === worker.id && v.requestId !== item.requestId && v.visitAt &&
      minOfDay(v.visitAt) < start + item.durationMin && start < minOfDay(v.visitAt) + v.durationMin);
    if (busy) out.push("пересекается с другим визитом мастера");
    return out;
  };

  const place = (worker: ScheduleWorker, item: PlanItem, start: number) => {
    stopMoving();
    if (!serves(worker, item)) {
      window.alert(`${worker.fullName} не обслуживает ЖК этой заявки. Выберите мастера этого ЖК или добавьте ему ЖК в «Сотрудниках».`);
      return;
    }
    const warnings = problems(worker, item, start);
    const moved = item.visitAt ? `\n\nМастер${item.assigneeId !== worker.id ? "а" : ""} и житель получат сообщение о переносе.` : "";
    if (warnings.length && !window.confirm(`Внимание:\n• ${warnings.join("\n• ")}${moved}\n\nВсё равно поставить?`)) return;
    a.run(async () => {
      await api("staff", `/staff/requests/${item.requestId}/visit`, {
        body: { assigneeId: worker.id, visitAt: `${sc!.date}T${hhmm(start)}:00${TZ_OFFSET}`, durationMin: item.durationMin },
      });
      load();
    });
  };

  const dragStart = (id: number) => (e: DragEvent) => {
    e.dataTransfer.setData("text/plain", String(id));
    e.dataTransfer.effectAllowed = "move";
    const empty = document.createElement("canvas"); // the preview on the board replaces the browser's drag picture
    empty.width = empty.height = 1;
    e.dataTransfer.setDragImage(empty, 0, 0);
    setMoving(id);
  };

  const toggle = (id: number) => setSelected((cur) => (cur === id ? null : id));
  useEffect(() => {
    if (placing) return; // Esc then cancels choosing the time (handled above)
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setSelected(null);
    window.addEventListener("keydown", esc);
    return () => window.removeEventListener("keydown", esc);
  }, [placing]);

  const startPlacing = (id: number) => {
    setMoving(id);
    setPlacing(true);
  };

  const hours = Array.from({ length: DAY_END - DAY_START }, (_, i) => DAY_START + i);
  const width = (DAY_END - DAY_START) * HOUR_PX;

  return (
    <div>
      <div className="row" style={{ marginBottom: 8 }}>
        <button className="small secondary" onClick={() => setDate(shiftDate(date, -1))} aria-label="Предыдущий день">←</button>
        <input type="date" value={date} onChange={(e) => e.target.value && setDate(e.target.value)} style={{ width: "auto" }} />
        <button className="small secondary" onClick={() => setDate(shiftDate(date, 1))} aria-label="Следующий день">→</button>
        <button className="small secondary" onClick={() => setDate(today())}>Сегодня</button>
        {sc?.holiday && <span className="badge urgent">Праздник: {sc.holiday}</span>}
        <span className="spacer" />
        {onShifts && <button className="small secondary" onClick={onShifts}>График мастеров</button>}
      </div>
      <p className="hint" style={{ marginTop: 0 }}>
        Перетащите визит на другое время или другому мастеру — или нажмите «Выбрать время» и щёлкните по строке мастера.
        Блок показывает реальную длительность визита. Мастер и житель получают сообщение о любом изменении.
      </p>
      {placing && movingItem && (
        <div className="notice row">
          <span className="spacer">Щёлкните по строке мастера в нужное время, чтобы поставить №{movingItem.requestId} ({movingItem.durationMin} мин).</span>
          <button className="small secondary" onClick={stopMoving}>Отмена</button>
        </div>
      )}
      {a.error && <p className="error">{a.error}</p>}

      {/* The request card floats over the board on the right, only after a click on a request (list or board).
          The board stays usable; while a time is being chosen the card steps aside. ✕, Esc or a second click closes it. */}
      {selected && items.get(selected) && !placing && (
        <aside className="cal-detail" role="dialog" aria-label={`Заявка №${selected}`}>
          <div className="cal-detail-head">
            <b className="spacer">Заявка №{selected}</b>
            <button className="small secondary" onClick={() => setSelected(null)} aria-label="Закрыть карточку заявки">✕ Закрыть</button>
          </div>
          <div className="cal-detail-body">
            <VisitControls item={items.get(selected)!} onChanged={load} onPlace={() => startPlacing(selected)} />
            <RequestPanel id={selected} tick={tick} onChanged={load} />
          </div>
        </aside>
      )}

      <div className="cal-layout">
        <div className="cal-side">
          <h3>Без времени визита ({sc?.unscheduled.length ?? 0})</h3>
          <input placeholder="Фильтр: №, адрес, текст" value={filter} onChange={(e) => setFilter(e.target.value)} />
          {sc?.unscheduled.length === 0 && <p className="hint">Все открытые заявки распланированы</p>}
          {sc?.unscheduled.filter((u) => {
            const q = filter.trim().toLowerCase();
            return !q || `${u.requestId} ${u.categoryRu ?? ""} ${u.description} ${u.address}`.toLowerCase().includes(q);
          }).map((u) => (
            <UnscheduledCard key={u.requestId} u={u} selected={selected === u.requestId} onSelect={() => toggle(u.requestId)}
              onDragStart={dragStart(u.requestId)} onDragEnd={stopMoving} onPlace={() => startPlacing(u.requestId)} onPlanned={load} />
          ))}
        </div>

        <div className="cal">
          <div className="cal-row" style={{ minHeight: 24 }}>
            <div className="cal-name hint">Исполнитель · загрузка</div>
            <div className="cal-track" style={{ width }}>
              {hours.map((h) => <div key={h} className="cal-hour" style={{ left: x(h * 60) }}>{pad(h)}:00</div>)}
            </div>
          </div>
          {sc?.workers.length === 0 && <p className="hint" style={{ padding: 12 }}>Нет активных исполнителей</p>}
          {sc?.workers.map((w) => {
            const visits = sc.visits.filter((v) => v.assigneeId === w.id);
            const shift = toMin(w.shiftEnd) - toMin(w.shiftStart);
            const booked = visits.filter((v) => v.status !== "cancelled").reduce((s, v) => s + v.durationMin, 0);
            const off = w.absence ? ABSENCE[w.absence] : !w.worksToday ? (sc.holiday ? "праздник" : "выходной") : null;
            const g = ghost?.workerId === w.id && movingItem ? ghost : null;
            const gBad = g && movingItem ? problems(w, movingItem, g.start).length > 0 : false;
            return (
              <div key={w.id} className="cal-row">
                <div className="cal-name">
                  <b>{w.fullName}</b>
                  <div className="hint">
                    {SPECS[w.specialization ?? ""] ?? "—"} · {w.shiftStart ? `${w.shiftStart}–${w.shiftEnd}` : "выходной"}
                    {!off && <> · <span className={booked > shift ? "error" : ""}>{Math.round((booked / Math.max(shift, 1)) * 100)}%</span></>}
                  </div>
                </div>
                <div className={`cal-track ${placing ? "placing" : ""}`} style={{ width }} data-worker={w.id}
                  onDragOver={(e) => {
                    if (!movingItem) return;
                    e.preventDefault();
                    const start = minuteAt(e.clientX, e.currentTarget, movingItem.durationMin);
                    if (ghost?.workerId !== w.id || ghost.start !== start) setGhost({ workerId: w.id, start });
                  }}
                  onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setGhost(null); }}
                  onDrop={(e) => {
                    e.preventDefault();
                    if (movingItem) place(w, movingItem, minuteAt(e.clientX, e.currentTarget, movingItem.durationMin));
                  }}
                  onMouseMove={(e) => {
                    if (!placing || !movingItem) return;
                    const start = minuteAt(e.clientX, e.currentTarget, movingItem.durationMin);
                    if (ghost?.workerId !== w.id || ghost.start !== start) setGhost({ workerId: w.id, start });
                  }}
                  onMouseLeave={() => placing && setGhost(null)}
                  onClick={(e) => {
                    if (placing && movingItem) place(w, movingItem, minuteAt(e.clientX, e.currentTarget, movingItem.durationMin));
                  }}>
                  {!off && <div className="cal-shift" style={{ left: x(toMin(w.shiftStart)), width: x(toMin(w.shiftEnd)) - x(toMin(w.shiftStart)) }} />}
                  {hours.map((h) => <div key={h} className="cal-hour" style={{ left: x(h * 60) }} />)}
                  {off && <div className="cal-off">{off}</div>}
                  {visits.map((v) => {
                    const start = minOfDay(v.visitAt!);
                    const done = ["closed", "resident_review"].includes(v.status);
                    if (v.foreign) // the worker is busy in another complex: time only
                      return (
                        <div key={v.requestId} className="cal-block foreign" title={`${hhmm(start)}–${hhmm(start + v.durationMin)} · визит в другом ЖК`}
                          style={{ left: x(start), width: Math.max(18, (v.durationMin / 60) * HOUR_PX - 2) }}>
                          {hhmm(start)} другой ЖК
                        </div>
                      );
                    return (
                      <div key={v.requestId} draggable={!done} onDragStart={dragStart(v.requestId)} onDragEnd={stopMoving}
                        className={`cal-block ${v.priority} ${done ? "done" : ""} ${conflicts.has(v.requestId) ? "conflict" : ""} ${selected === v.requestId ? "selected" : ""} ${moving === v.requestId ? "moving" : ""}`}
                        style={{ left: x(start), width: Math.max(18, (v.durationMin / 60) * HOUR_PX - 2) }}
                        title={`№${v.requestId} ${hhmm(start)}–${hhmm(start + v.durationMin)} · ${v.categoryRu ?? v.description} · ${v.address} · ${statusLabel[v.status]?.ru ?? v.status}${v.visitAuto ? " · поставлено автоматически" : ""}`}
                        onClick={(e) => { if (!placing) { e.stopPropagation(); toggle(v.requestId); } }}>
                        {v.visitAuto && <span className="cal-auto" aria-label="поставлено автоматически">авто</span>}
                        {hhmm(start)} №{v.requestId} {v.categoryRu ?? v.description}
                      </div>
                    );
                  })}
                  {g && movingItem && (
                    <div className={`cal-ghost ${gBad ? "bad" : ""}`} aria-hidden
                      style={{ left: x(g.start), width: Math.max(18, (movingItem.durationMin / 60) * HOUR_PX - 2) }}>
                      {hhmm(g.start)}–{hhmm(g.start + movingItem.durationMin)}
                    </div>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      </div>

    </div>
  );
}

function UnscheduledCard({ u, selected, onSelect, onDragStart, onDragEnd, onPlace, onPlanned }: {
  u: PlanItem; selected: boolean; onSelect: () => void; onDragStart: (e: DragEvent) => void; onDragEnd: () => void;
  onPlace: () => void; onPlanned: () => void;
}) {
  const a = useAction();
  const [note, setNote] = useState("");
  const waiting = u.autoplan && !u.autoplanNote && u.status === "new" && !u.assigneeId;
  return (
    <div className={`card cal-card ${selected ? "selected" : ""}`} draggable onDragStart={onDragStart} onDragEnd={onDragEnd} onClick={onSelect}>
      <div className="row">
        <b className="spacer">№{u.requestId} · {u.categoryRu ?? u.description.slice(0, 40)}</b>
        {u.priority !== "normal" && <span className={`badge ${u.priority}`}>{priorityLabel[u.priority]?.ru}</span>}
      </div>
      {u.categoryRu && u.description && <div className="hint">{u.description.slice(0, 80)}</div>}
      <div className="hint">{u.address} · {u.durationMin} мин{u.specialization ? ` · ${SPECS[u.specialization] ?? u.specialization}` : ""}</div>
      <div className="hint">срок {fmtDateTime(u.resolveDeadline)}{u.assigneeName ? ` · ${u.assigneeName}` : ""}</div>
      {u.preferredFrom && u.preferredTo && <div><b>Житель просит: {fmtWindow(u.preferredFrom, u.preferredTo)}</b></div>}
      {u.visitAsap && <div><b>Житель просит: как можно скорее</b></div>}
      {u.autoplanNote && <div className="error" style={{ fontSize: 13 }}>Автоплан: {u.autoplanNote}</div>}
      {waiting && <div className="hint">Ждёт автопланирования{u.preferredFrom || u.visitAsap ? "" : " (житель ещё может выбрать окно)"}</div>}
      {note && <div className="error" style={{ fontSize: 13 }}>{note}</div>}
      {a.error && <div className="error" style={{ fontSize: 13 }}>{a.error}</div>}
      <div className="row" style={{ marginTop: 6 }} onClick={(e) => e.stopPropagation()}>
        <button className="small secondary" onClick={onPlace}>Выбрать время</button>
        {u.status === "new" && !u.assigneeId && (
          <button className="small secondary" disabled={a.busy}
            onClick={() => a.run(async () => {
              setNote("");
              const r = await api<{ planned: boolean; note: string }>("staff", `/staff/requests/${u.requestId}/autoplan`, { method: "POST" });
              if (!r.planned) setNote(r.note || "Не удалось запланировать");
              onPlanned();
            })}>
            Запланировать автоматически
          </button>
        )}
      </div>
    </div>
  );
}

function VisitControls({ item, onChanged, onPlace }: { item: PlanItem; onChanged: () => void; onPlace: () => void }) {
  const [duration, setDuration] = useState(item.durationMin);
  const a = useAction();
  useEffect(() => setDuration(item.durationMin), [item]);
  if (!item.visitAt || !item.assigneeId)
    return (
      <div className="card">
        №{item.requestId}: перетащите заявку на строку исполнителя или <button className="small secondary" onClick={onPlace}>выберите время</button>
      </div>
    );
  return (
    <div className="card">
      <b>Визит №{item.requestId}</b>: {fmtDateTime(item.visitAt)}, {item.assigneeName}
      {item.visitAuto && <span className="badge tone-info" style={{ marginLeft: 8 }}>поставлено автоматически</span>}
      <div className="row" style={{ marginTop: 8 }}>
        <select value={duration} onChange={(e) => setDuration(Number(e.target.value))} style={{ width: "auto" }}>
          {[30, 60, 90, 120, 180, 240].map((m) => <option key={m} value={m}>{m} мин</option>)}
        </select>
        <button className="small" disabled={a.busy || duration === item.durationMin}
          onClick={() => a.run(async () => {
            await api("staff", `/staff/requests/${item.requestId}/visit`, { body: { assigneeId: item.assigneeId, visitAt: item.visitAt, durationMin: duration } });
            onChanged();
          })}>Изменить длительность</button>
        <button className="small secondary" onClick={onPlace}>Перенести</button>
        <button className="small secondary" disabled={a.busy}
          onClick={() => window.confirm("Снять визит с календаря? Мастер и житель получат сообщение, заявка останется без времени, автопланирование её больше не тронет.") &&
            a.run(async () => { await api("staff", `/staff/requests/${item.requestId}/visit`, { method: "DELETE" }); onChanged(); })}>
          Снять с календаря
        </button>
      </div>
      {a.error && <p className="error">{a.error}</p>}
    </div>
  );
}
