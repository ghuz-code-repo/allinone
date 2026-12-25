import { useCallback, useEffect, useState } from "react";
import { api, type Dashboard as Data, type Request } from "../lib/api";
import { fmtDateTime, premiseLabel, slaState } from "../lib/format";
import { priorityLabel } from "../lib/i18n";
import { staffStatusLabel, statusTone } from "../components/common";
import { HBars, PairBars } from "../components/Charts";
import type { QueuePreset } from "./Queue";

const OPEN = ["new", "assigned", "in_progress", "paused", "returned"];
const isOpen = (r: Request) => OPEN.includes(r.status);

// Dashboard: what needs attention now. Every tile opens the queue already filtered.
export function Dashboard({ onQueue, onTab }: { onQueue: (p: QueuePreset) => void; onTab: (tab: "verify" | "incidents" | "calendar" | "control") => void }) {
  const [d, setD] = useState<Data | null>(null);
  const [error, setError] = useState("");
  const load = useCallback(() => {
    api<Data>("staff", "/staff/dashboard").then((x) => { setD(x); setError(""); }).catch((e) => setError(e.message));
  }, []);
  useEffect(() => {
    load();
    const timer = setInterval(load, 60_000);
    return () => clearInterval(timer);
  }, [load]);

  if (!d) return error ? <p className="error">{error}</p> : <p className="hint">Загрузка…</p>;

  const tiles: { value: number | string; label: string; tone?: "alert" | "warn"; go: () => void }[] = [
    { value: d.emergency, label: "аварий открыто", tone: d.emergency ? "alert" : undefined,
      go: () => onQueue({ label: "Аварийные", filter: "Активные", match: (r) => r.priority === "emergency" && isOpen(r) }) },
    { value: d.overdue, label: "просрочено", tone: d.overdue ? "alert" : undefined,
      go: () => onQueue({ label: "Просроченные", filter: "Активные", match: (r) => isOpen(r) && slaState(r) === "late" }) },
    { value: d.unassigned, label: "ждут исполнителя", tone: d.unassigned ? "warn" : undefined,
      go: () => onQueue({ label: "Без исполнителя", filter: "Новые и возвраты", match: (r) => !r.assigneeId }) },
    { value: d.returned, label: "возвращены жителями", tone: d.returned ? "warn" : undefined,
      go: () => onQueue({ label: "Возвращённые жителями", filter: "Новые и возвраты", match: (r) => r.status === "returned" }) },
    { value: d.paused, label: "на паузе",
      go: () => onQueue({ label: "На паузе", filter: "Активные", match: (r) => r.status === "paused" }) },
    { value: d.open, label: "всего открытых", go: () => onQueue({ label: "Открытые", filter: "Активные", match: isOpen }) },
    { value: d.unchecked, label: "закрытых ждут проверки", tone: d.unchecked ? "warn" : undefined, go: () => onTab("control") },
    { value: `${d.createdToday} / ${d.closedToday}`, label: "принято / выполнено сегодня",
      go: () => onQueue({ label: "Сегодня", filter: "Все", match: (r) => sameDay(r.createdAt) || (r.status === "closed" && sameDay(r.closedAt)) }) },
    { value: d.lowRatings, label: "оценок 1–2 за неделю", tone: d.lowRatings ? "warn" : undefined,
      go: () => onQueue({ label: "Низкие оценки", filter: "Все", match: (r) => r.rating != null && r.rating <= 2 }) },
    { value: d.verifications, label: "ждут верификации", tone: d.verifications ? "warn" : undefined, go: () => onTab("verify") },
    { value: d.incidents, label: "инцидентов и объявлений", go: () => onTab("incidents") },
    { value: d.onShift, label: "мастеров на смене по графику", go: () => onTab("calendar") },
  ];

  const days = d.days.map((x) => ({
    label: x.day.slice(8, 10),
    title: new Date(x.day + "T00:00:00").toLocaleDateString("ru-RU", { weekday: "short", day: "numeric", month: "long" }),
    a: x.created,
    b: x.closed,
  }));

  return (
    <div>
      <div className="kpis">
        {tiles.map((t) => (
          <button key={t.label} className={`kpi ${t.tone ?? ""}`} onClick={t.go}>
            <span className="kpi-val">{t.value}</span>
            <span className="kpi-label">{t.label}</span>
          </button>
        ))}
      </div>

      <h2>Требуют внимания</h2>
      {d.attention.length === 0 ? (
        <div className="card hint">Срочного нет: аварий, просрочек, возвратов и заявок для звонка жителю сейчас нет.</div>
      ) : (
        <table style={{ marginBottom: 16 }}>
          <thead><tr><th>№</th><th>Что</th><th>Где</th><th>Статус</th><th>Срок</th></tr></thead>
          <tbody>
            {d.attention.map((r) => {
              const sla = slaState(r);
              return (
                <tr key={r.id} className="clickable" onClick={() => onQueue({ label: `Заявка №${r.id}`, filter: "Все", open: r.id })}>
                  <td>{r.id}</td>
                  <td>
                    <div className="cell-title">{r.categoryRu ?? r.description.slice(0, 60)}</div>
                    {r.priority !== "normal" && <span className={`badge ${r.priority}`}>{priorityLabel[r.priority]?.ru}</span>}
                  </td>
                  <td className="hint">{premiseLabel(r)}</td>
                  <td>
                    <span className={`badge tone-${statusTone(r.status)}`}>{staffStatusLabel(r.status)}</span>
                    {r.status === "resident_review" && <div className="hint">житель не в Telegram — позвоните</div>}
                    <div className="hint">{r.assigneeName ?? "не назначен"}</div>
                  </td>
                  <td className="num">
                    {sla === "late" ? <span className="badge sla-late">просрочена</span> : fmtDateTime(r.resolveDeadline)}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}

      <div className="grid2">
        <PairBars caption="14 дней: принято и выполнено" aLabel="Принято" bLabel="Выполнено" data={days} />
        <HBars caption="Разделы за 30 дней" items={d.sections.map((x) => ({ name: x.name, value: x.count }))} />
      </div>
      <div className="grid2">
        <HBars caption="Открытые заявки по домам" items={d.houses.map((x) => ({ name: x.name, value: x.count }))} />
      </div>
    </div>
  );
}

function sameDay(iso: string | null) {
  if (!iso) return false;
  const f = (d: Date) => d.toLocaleDateString("ru-RU", { timeZone: "Asia/Tashkent" });
  return f(new Date(iso)) === f(new Date());
}
