import { useCallback, useEffect, useState } from "react";
import { api, downloadFile, type House, type Report, type Staff } from "../lib/api";
import { today as todayInTashkent } from "../lib/format";
import { statusLabel } from "../lib/i18n";
import { HBars, PairBars } from "../components/Charts";
import { useAction, useComplexes, useLatest } from "../components/common";
import { Subscribers } from "./Subscribers";
import { TableReports, type ReportKind } from "./TableReports";

const RANGES: [string, string][] = [["month", "Этот месяц"], ["prev", "Прошлый месяц"], ["7", "7 дней"], ["30", "30 дней"], ["90", "90 дней"], ["quarter", "Квартал"], ["custom", "Свои даты"]];

type Tab = "summary" | ReportKind | "subscribers";
const TABS: [Tab, string][] = [["summary", "Сводка"], ["requests", "Заявки"], ["works", "Выполненные работы"], ["timesheet", "Табель"], ["materials", "Расходники"],
  ["stock", "Склад"], ["finance", "Финансы"], ["subscribers", "Абоненты"]];

// monthDays: first and last day of the month shifted by n from the month of a day.
export function monthDays(day: string, n = 0) {
  const [y, m] = day.split("-").map(Number);
  const iso = (d: Date) => d.toISOString().slice(0, 10);
  return [iso(new Date(Date.UTC(y, m - 1 + n, 1))), iso(new Date(Date.UTC(y, m + n, 0)))] as const;
}
const SOURCES: Record<string, string> = { telegram: "Telegram", phone: "Звонок", staff: "Внутренняя" };

const pct = (v: number | null) => (v == null ? "—" : `${String(v).replace(".", ",")}%`);
const rating = (v: number | null) => (v == null ? "—" : v.toFixed(1).replace(".", ","));
function dur(min: number | null) {
  if (min == null) return "—";
  const m = Math.round(min);
  if (m < 60) return `${m} мин`;
  const h = Math.floor(m / 60);
  if (h < 48) return `${h} ч ${m % 60} мин`;
  return `${Math.floor(h / 24)} дн ${h % 24} ч`;
}

// Reports: one period and house filter for every report. The summary is for reading, the others are tables for Excel.
export function Reports() {
  const today = todayInTashkent();
  const [tab, setTab] = useState<Tab>("summary");
  const [range, setRange] = useState("30");
  const [workers, setWorkers] = useState<Staff[]>([]);
  const complexes = useComplexes().list;
  const [from, setFrom] = useState(today.slice(0, 8) + "01");
  const [to, setTo] = useState(today);
  const [where, setWhere] = useState(""); // "" — everything, "c:ID" — one complex (ЖК), "h:ID" — one house
  const [houses, setHouses] = useState<House[]>([]);
  const [rep, setRep] = useState<Report | null>(null);
  const a = useAction();

  const query = useCallback(() => {
    const p = new URLSearchParams({ range });
    if (where.startsWith("h:")) p.set("houseId", where.slice(2));
    if (where.startsWith("c:")) p.set("complexId", where.slice(2));
    if (range === "custom") { p.set("from", from); p.set("to", to); }
    if (range === "month" || range === "prev") {
      const [a, b] = monthDays(today, range === "prev" ? -1 : 0);
      p.set("range", "custom"); p.set("from", a); p.set("to", b);
    }
    return p.toString();
  }, [range, from, to, where, today]);

  const latest = useLatest();
  const load = useCallback(() => {
    if (tab !== "summary") return;
    const fresh = latest();
    a.run(async () => {
      const r = await api<Report>("staff", `/staff/reports?${query()}`);
      if (fresh()) setRep(r);
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [query, tab]);
  useEffect(load, [load]);
  useEffect(() => {
    api<House[]>("staff", "/staff/houses").then((h) => setHouses(h ?? [])).catch(() => {});
    api<Staff[]>("staff", "/staff/workers").then((w) => setWorkers(w ?? [])).catch(() => {});
  }, []);

  const year = new Date().getFullYear();
  const q = Math.floor(new Date().getMonth() / 3) + 1;
  const quarters = [[year, q], q > 1 ? [year, q - 1] : [year - 1, 4]] as const;

  const tabs = (
    <div className="tabs" role="tablist" aria-label="Отчёт">
      {TABS.map(([k, l]) => (
        <button key={k} role="tab" aria-selected={tab === k} className={tab === k ? "on" : ""}
          onClick={() => { setTab(k); if (k === "timesheet" && !["prev", "custom"].includes(range)) setRange("month"); }}>{l}</button>
      ))}
    </div>
  );
  if (tab === "subscribers") return <div>{tabs}<Subscribers /></div>;

  return (
    <div>
      {tabs}
      <div className="filters">
        <div>
          <label>Период</label>
          <select value={range} onChange={(e) => setRange(e.target.value)}>
            {RANGES.map(([k, l]) => <option key={k} value={k}>{l}</option>)}
          </select>
        </div>
        {range === "custom" && (
          <>
            <div><label>С</label><input type="date" value={from} onChange={(e) => setFrom(e.target.value)} /></div>
            <div><label>По</label><input type="date" value={to} onChange={(e) => setTo(e.target.value)} /></div>
          </>
        )}
        <div>
          <label>ЖК или дом</label>
          <select value={where} onChange={(e) => setWhere(e.target.value)}>
            <option value="">Все мои ЖК</option>
            {[...new Map(houses.map((h) => [h.complexId, h.complexName])).entries()].map(([id, name]) => (
              <optgroup key={id} label={`ЖК ${name}`}>
                <option value={`c:${id}`}>Весь ЖК {name}</option>
                {houses.filter((h) => h.complexId === id).map((h) => <option key={h.id} value={`h:${h.id}`}>{h.name}</option>)}
              </optgroup>
            ))}
          </select>
        </div>
        {tab === "summary" && <button className="secondary" disabled={a.busy}
          onClick={() => a.run(() => downloadFile("staff", `/staff/reports/export.csv?${query()}`, `report_${rep?.from}_${rep?.to}.csv`, "GET"))}>
          ⬇ Скачать для Excel
        </button>}
      </div>
      {tab !== "summary" && <TableReports kind={tab} query={query()} workers={workers} complexes={complexes} />}
      {a.error && <p className="error">{a.error}</p>}
      {tab === "summary" && (!rep ? <p className="hint">Загрузка…</p> : <ReportBody rep={rep} />)}

      {tab === "summary" && rep && (
        <>
          <h2>Дома</h2>
          <table>
            <thead>
              <tr>
                <th>Дом</th><th className="num">Принято</th><th className="num">Выполнено</th><th className="num">Открыто</th>
                <th className="num">Просрочено</th><th className="num">В срок</th><th className="num">Оценка</th><th>Работы за квартал</th>
              </tr>
            </thead>
            <tbody>
              {rep.houses.filter((h) => h.created || h.openNow || h.closed).map((h) => (
                <tr key={h.id}>
                  <td>{h.name}</td><td className="num">{h.created}</td><td className="num">{h.closed}</td><td className="num">{h.openNow}</td>
                  <td className="num">{h.overdueNow}</td><td className="num">{pct(h.doneInTime)}</td><td className="num">{rating(h.avgRating)}</td>
                  <td>
                    <div className="row" style={{ gap: 6 }}>
                      {quarters.map(([y, qq]) => (
                        <button key={`${y}-${qq}`} className="small secondary" disabled={a.busy}
                          onClick={() => a.run(() => downloadFile("staff", `/staff/reports/house-works.csv?houseId=${h.id}&year=${y}&q=${qq}`,
                            `works_${h.name}_${y}_Q${qq}.csv`, "GET"))}>
                          ⬇ Q{qq} {y}
                        </button>
                      ))}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <p className="hint">Дома без заявок за период и без открытых заявок не показаны. «Работы за квартал» — все выполненные заявки дома: дата, работа, исполнитель, фото «после», срок, оценка жителя. Для отчёта собственникам.</p>
        </>
      )}
    </div>
  );
}

function ReportBody({ rep }: { rep: Report }) {
  const totalStars = rep.stars.reduce((x, y) => x + y, 0);
  const maxStar = Math.max(1, ...rep.stars);
  const kpis: [string, string, string?][] = [
    [String(rep.created), "принято заявок", `${rep.from.split("-").reverse().join(".")} — ${rep.to.split("-").reverse().join(".")}`],
    [String(rep.closed), "выполнено", rep.cancelled ? `отменено ${rep.cancelled}` : undefined],
    [pct(rep.reactedInTime), "реакция в срок", `медиана ${dur(rep.reactMedianMin)}`],
    [pct(rep.doneInTime), "выполнено в срок", `медиана ${dur(rep.doneMedianMin)}`],
    [rating(rep.avgRating), "средняя оценка", `оценок: ${rep.ratings}`],
    [String(rep.reopened), "возвращено жителями"],
    [dur(rep.emergencyArrive), "аварии: до мастера на месте", `аварий: ${rep.emergencies}`],
    [`${rep.overdueNow} / ${rep.openNow}`, "просрочено / открыто сейчас"],
  ];
  const weeks = rep.weeks.map((w) => ({
    label: w.week.slice(8, 10) + "." + w.week.slice(5, 7),
    title: "неделя с " + new Date(w.week + "T00:00:00").toLocaleDateString("ru-RU", { day: "numeric", month: "long" }),
    a: w.created,
    b: w.closed,
  }));
  return (
    <>
      <div className="kpis">
        {kpis.map(([v, l, sub]) => (
          <div key={l} className="kpi">
            <span className="kpi-val">{v}</span>
            <span className="kpi-label">{l}</span>
            {sub && <span className="kpi-sub">{sub}</span>}
          </div>
        ))}
      </div>
      <div className="grid2">
        <PairBars caption="По неделям: принято и выполнено" aLabel="Принято" bLabel="Выполнено" data={weeks} />
        <figure className="viz">
          <figcaption className="viz-head"><b>Оценки жителей</b><span className="hint">всего {totalStars}</span></figcaption>
          <div className="hbars">
            {[5, 4, 3, 2, 1].map((n) => (
              <div key={n} className="stars-row">
                <span aria-label={`${n} из 5`}>{"★".repeat(n)}</span>
                <span className="hbar-track"><span className="hbar-fill" style={{ width: `${(rep.stars[n - 1] / maxStar) * 100}%` }} /></span>
                <b className="hbar-val">{rep.stars[n - 1]}</b>
              </div>
            ))}
          </div>
        </figure>
      </div>
      <div className="grid2">
        <HBars caption="Откуда заявки" items={rep.sources.map((x) => ({ name: SOURCES[x.name] ?? x.name, value: x.count }))} />
        <HBars caption="Статусы сейчас (заявки периода)" items={rep.statuses.map((x) => ({ name: x.name === "resident_review" ? "Приёмка жителем" : statusLabel[x.name]?.ru ?? x.name, value: x.count }))} />
      </div>

      <h2>Разделы</h2>
      <table>
        <thead>
          <tr><th>Раздел</th><th className="num">Принято</th><th className="num">Выполнено</th><th className="num">Выполнение, медиана</th><th className="num">В срок</th><th className="num">Оценка</th></tr>
        </thead>
        <tbody>
          {rep.sections.map((x) => (
            <tr key={x.name}>
              <td>{x.name}</td><td className="num">{x.created}</td><td className="num">{x.closed}</td>
              <td className="num">{dur(x.doneMedianMin)}</td><td className="num">{pct(x.doneInTime)}</td><td className="num">{rating(x.avgRating)}</td>
            </tr>
          ))}
        </tbody>
      </table>

      <h2>Исполнители</h2>
      <table>
        <thead>
          <tr>
            <th>Исполнитель</th><th className="num">Назначено</th><th className="num">Принял</th><th className="num">Отказы</th>
            <th className="num">Выполнено</th><th className="num">До прибытия</th><th className="num">В срок</th><th className="num">Оценка</th>
            <th className="num">Оценок 1–2</th><th className="num">Возвраты</th><th className="num">Сейчас</th>
          </tr>
        </thead>
        <tbody>
          {rep.workers.filter((w) => w.assigned || w.accepted || w.declined || w.closed || w.openNow).map((w) => (
            <tr key={w.id}>
              <td>{w.name}</td><td className="num">{w.assigned}</td><td className="num">{w.accepted}</td><td className="num">{w.declined}</td>
              <td className="num">{w.closed}</td><td className="num">{dur(w.arriveMedianMin)}</td><td className="num">{pct(w.doneInTime)}</td>
              <td className="num">{rating(w.avgRating)}{w.ratings ? <span className="hint"> ({w.ratings})</span> : null}</td>
              <td className="num">{w.lowRatings || "—"}</td><td className="num">{w.reopened || "—"}</td><td className="num">{w.openNow}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <p className="hint">«До прибытия» — медиана от «принял» до «на месте». «Возвраты» — житель вернул заявку в работу после низкой оценки.</p>
    </>
  );
}
