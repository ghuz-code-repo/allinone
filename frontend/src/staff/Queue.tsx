import { useCallback, useEffect, useRef, useState } from "react";
import { api, type Incident, type Request, type RequestDetail, type Staff } from "../lib/api";
import { priorityLabel } from "../lib/i18n";
import { fmtDateTime, fmtPhone, fmtSum, fmtWindow, paymentMethods, premiseLabel, priceLabel, slaState, timeLeft } from "../lib/format";
import { Acts } from "../components/Acts";
import { GuardButton, Photos, ReasonChips, staffStatusLabel as staffStatus, statusTone, Timeline, UsedMaterials, useAction, useComplexes, useReasons, useLatest } from "../components/common";

const FILTERS: Record<string, string> = {
  "Активные": "new,assigned,in_progress,paused,returned,resident_review",
  "Новые и возвраты": "new,returned",
  "У жителя на приёмке": "resident_review",
  "Закрытые": "closed,cancelled",
  "Все": "",
};

const specLabel: Record<string, string> = {
  plumber: "сантехник", electrician: "электрик", carpenter: "плотник", intercom: "домофоны",
  lift: "лифты", cleaner: "уборка", gas: "газ",
};

// QueuePreset narrows the queue from a dashboard tile: "overdue", "emergency", "waiting for a worker"…
export interface QueuePreset {
  label: string;
  filter?: string; // a key of FILTERS
  match?: (r: Request) => boolean;
  open?: number; // request to open at once
}

export function Queue({ preset, onClearPreset }: { preset?: QueuePreset | null; onClearPreset?: () => void }) {
  const [filter, setFilter] = useState(preset?.filter ?? "Активные");
  const [q, setQ] = useState("");
  const complexes = useComplexes().list;
  const [complexId, setComplexId] = useState(0); // 0: every complex the dispatcher serves
  const [list, setList] = useState<Request[]>([]);
  const [selected, setSelected] = useState<number | null>(preset?.open ?? null);
  const [checked, setChecked] = useState<number[]>([]);
  const [tick, setTick] = useState(0); // bumps on every queue refresh so the open card refreshes too
  const [error, setError] = useState("");

  const latest = useLatest();
  const load = useCallback(() => {
    const fresh = latest();
    const params = new URLSearchParams();
    if (FILTERS[filter]) params.set("status", FILTERS[filter]);
    if (q.trim()) params.set("q", q.trim());
    if (complexId) params.set("complexId", String(complexId));
    api<Request[]>("staff", `/staff/requests?${params}`)
      .then((l) => {
        if (!fresh()) return;
        setList(l ?? []);
        setError("");
        setTick((t) => t + 1);
      })
      .catch((e) => setError(e.message));
  }, [filter, q, complexId, latest]);

  useEffect(() => {
    load();
    const timer = setInterval(load, 30_000);
    return () => clearInterval(timer);
  }, [load]);

  const shown = preset?.match ? list.filter(preset.match) : list;

  return (
    <div className={`split ${selected ? "has-selected" : ""}`}>
      <div>
        <div className="row" style={{ marginBottom: 8 }}>
          <select value={filter} onChange={(e) => setFilter(e.target.value)} style={{ width: "auto" }}>
            {Object.keys(FILTERS).map((f) => <option key={f}>{f}</option>)}
          </select>
          {complexes.length > 1 && (
            <select value={complexId} onChange={(e) => setComplexId(Number(e.target.value))} style={{ width: "auto" }} aria-label="ЖК">
              <option value={0}>Все ЖК</option>
              {complexes.map((c) => <option key={c.id} value={c.id}>ЖК {c.name}</option>)}
            </select>
          )}
          <input placeholder="Поиск: №, адрес, текст" value={q} onChange={(e) => setQ(e.target.value)} style={{ maxWidth: 280 }} />
          <span className="hint">{shown.length} заявок</span>
        </div>
        {preset?.match && (
          <div className="row" style={{ marginBottom: 8 }}>
            <span className="chip on" style={{ cursor: "default" }}>{preset.label}</span>
            <button className="small secondary" onClick={onClearPreset}>Показать все</button>
          </div>
        )}
        {error && <p className="error">{error}</p>}
        {checked.length > 0 && <BulkBar ids={checked} onDone={() => { setChecked([]); load(); }} />}
        <table>
          <thead>
            <tr>
              <th>
                <input type="checkbox" title="Выбрать все"
                  checked={shown.length > 0 && checked.length === shown.length}
                  onChange={(e) => setChecked(e.target.checked ? shown.map((r) => r.id) : [])} />
              </th>
              <th>№</th><th>Срок</th><th>Проблема</th><th>Адрес</th><th>Статус · исполнитель</th>
            </tr>
          </thead>
          <tbody>
            {shown.map((r) => {
              const sla = slaState(r);
              return (
                <tr key={r.id} className={`clickable ${selected === r.id ? "selected" : ""}`}
                  onClick={() => { setSelected(r.id); setTick((t) => t + 1); if (window.innerWidth <= 1000) window.scrollTo(0, 0); }}>
                  <td onClick={(e) => e.stopPropagation()}>
                    <input type="checkbox" checked={checked.includes(r.id)}
                      onChange={(e) => setChecked(e.target.checked ? [...checked, r.id] : checked.filter((x) => x !== r.id))} />
                  </td>
                  <td>{r.id}</td>
                  <td style={{ whiteSpace: "nowrap" }}>
                    {sla === "done" ? <span className="hint">—</span>
                      : sla === "ok" ? <span title={timeLeft(r.resolveDeadline)}>{fmtDateTime(r.resolveDeadline)}</span>
                      : <span className={`badge sla-${sla}`} title={timeLeft(r.resolveDeadline)}>{fmtDateTime(r.resolveDeadline)}</span>}
                  </td>
                  <td>
                    <div className="cell-title">{r.categoryRu ?? r.description.slice(0, 60)}</div>
                    {r.categoryRu && r.description && <div className="hint clamp">{r.description}</div>}
                    {r.unverified && <div className="hint">житель не верифицирован</div>}
                    <div className="row" style={{ gap: 4, marginTop: 4 }}>
                      {r.priority !== "normal" && <span className={`badge ${r.priority}`}>{priorityLabel[r.priority]?.ru}</span>}
                      {r.visitAsap && r.status !== "closed" && r.status !== "cancelled" && <span className="badge tone-info">как можно скорее</span>}
                      {r.rating != null && r.rating <= 2 && <span className="badge tone-danger">оценка {r.rating}★</span>}
                      {r.incidentId && <span className="badge tone-warning" title={r.incidentTitleRu ?? ""}>инцидент #{r.incidentId}</span>}
                      {r.paid && <span className={`badge ${r.paymentStatus === "paid" ? "tone-success" : "tone-neutral"}`}>{r.paymentStatus === "paid" ? "оплачено" : r.paymentStatus === "pending" ? "ждёт оплаты" : "платная"}</span>}
                    </div>
                  </td>
                  <td className="hint" style={{ minWidth: 120 }}>{premiseLabel(r)}</td>
                  <td>
                    <span className={`badge tone-${statusTone(r.status)}`}>{staffStatus(r.status)}</span>
                    <div className="hint">{r.assigneeName ?? "не назначен"}{r.status === "assigned" && r.workStage === "accepted" && " · принял"}</div>
                    {r.reopenCount > 0 && <div className="hint">возвратов: {r.reopenCount}</div>}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <div>
        {selected && <button className="small secondary mobile-only" style={{ marginBottom: 8 }} onClick={() => setSelected(null)}>← К списку</button>}
        {selected ? <RequestPanel id={selected} tick={tick} onChanged={load} /> : <p className="hint">Выберите заявку</p>}
      </div>
    </div>
  );
}

export function RequestPanel({ id, tick, onChanged }: { id: number; tick: number; onChanged: () => void }) {
  const [r, setR] = useState<RequestDetail | null>(null);
  const [workers, setWorkers] = useState<Staff[]>([]);
  const [assignee, setAssignee] = useState(0);
  const [comment, setComment] = useState("");
  const [cancelReason, setCancelReason] = useState<string[]>([]);
  const cancelReasons = useReasons("staff", "cancel");
  const shownId = useRef(0);
  const a = useAction();

  const latest = useLatest();
  const load = useCallback(() => {
    const fresh = latest();
    api<{ request: RequestDetail }>("staff", `/staff/requests/${id}`)
      .then((d) => {
        if (!fresh()) return;
        setR(d.request);
        // keep the dispatcher's unsaved choice on background refreshes of the same request
        if (shownId.current !== d.request.id) setAssignee(d.request.assigneeId ?? 0);
        shownId.current = d.request.id;
      })
      .catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);

  useEffect(() => {
    load();
  }, [load, tick]);

  useEffect(() => setComment(""), [load]);
  // only the workers who serve the complex of this request can take it
  const complexOfRequest = r?.complexId;
  useEffect(() => {
    if (!complexOfRequest) return;
    api<Staff[]>("staff", `/staff/workers?complexId=${complexOfRequest}`).then((w) => setWorkers(w.filter((x) => x.active))).catch(() => {});
  }, [complexOfRequest]);

  if (!r) return <div className="panel">{a.error ? <p className="error">{a.error}</p> : "Загрузка…"}</div>;

  const act = (action: string, extra: Record<string, unknown> = {}) =>
    a.run(async () => {
      await api("staff", `/staff/requests/${id}/action`, { body: { action, ...extra } });
      setComment("");
      setCancelReason([]);
      load();
      onChanged();
    });

  const phone = r.contactPhone ?? r.residentPhone;
  const started = r.status === "in_progress" || r.status === "paused"; // the work can be handed over to another worker
  const canAssign = started || ["new", "assigned", "returned"].includes(r.status);
  const canCancel = !["closed", "cancelled", "resident_review"].includes(r.status);

  return (
    <div className="panel">
      <h2>№{r.id} · {r.categoryRu ?? "Без категории"}</h2>
      <div className="row">
        <span className={`badge tone-${statusTone(r.status)}`}>{staffStatus(r.status)}</span>
        <span className={`badge ${r.priority}`}>{priorityLabel[r.priority]?.ru}</span>
        <span className="hint">источник: {r.source === "telegram" ? "Telegram" : "телефон"} · язык: {r.language}</span>
      </div>
      <p><b>{premiseLabel(r)}</b>{r.entrance && `, подъезд ${r.entrance}`}{r.floor != null && `, этаж ${r.floor}`}
        <span className="hint"> · ЖК {r.complexName}</span></p>
      <p>{r.residentName ?? "—"} {phone && <a href={`tel:+${phone}`}>{fmtPhone(phone)}</a>}</p>
      {r.unverified && <div className="notice warning">Житель не верифицирован — при необходимости перезвоните.</div>}
      {r.description && <div className="card">{r.description}</div>}
      <p className="hint">
        Создана {fmtDateTime(r.createdAt)} · реакция до {fmtDateTime(r.reactDeadline)} · выполнение до {fmtDateTime(r.resolveDeadline)}
      </p>
      {r.status === "paused" && r.pauseReason && <div className="notice warning">Пауза: {r.pauseReasonRu ?? r.pauseReason}</div>}
      {r.visitAsap && !["closed", "cancelled"].includes(r.status) && (
        <div className="notice">Житель просит прийти <b>как можно скорее</b> — без конкретного окна.</div>
      )}
      {r.visitAt && <p>Визит: <b>{fmtDateTime(r.visitAt)}</b> ({r.visitDurationMin} мин)</p>}
      {r.preferredFrom && r.preferredTo && !r.visitAt && !["closed", "cancelled"].includes(r.status) && (
        <div className="notice">Житель просит время: <b>{fmtWindow(r.preferredFrom, r.preferredTo)}</b> — поставьте визит в «Календаре»</div>
      )}
      <Photos area="staff" items={r.attachments} />
      {r.paid && <PaymentBlock r={r} onPaid={() => { load(); onChanged(); }} />}
      {r.incidentId && (
        <div className="notice">
          ⚠️ Часть инцидента #{r.incidentId}: {r.incidentTitleRu}. Закроется вместе с инцидентом.{" "}
          <button className="small secondary" disabled={a.busy}
            onClick={() => a.run(async () => { await api("staff", `/staff/requests/${r.id}/incident`, { method: "DELETE" }); load(); onChanged(); })}>
            Отвязать
          </button>
        </div>
      )}
      <UsedMaterials items={r.materials} lang="ru" />
      <Acts area="staff" requestId={r.id} acts={r.acts} lang="ru" onSaved={load} />

      {canAssign && (
        <div className="card">
          <label>Исполнитель</label>
          <div className="row">
            <select value={assignee} onChange={(e) => setAssignee(Number(e.target.value))} style={{ flex: 1 }}>
              <option value={0}>{workers.length ? "— выберите —" : "— в этом ЖК нет мастеров —"}</option>
              {workers.map((w) => (
                <option key={w.id} value={w.id}>
                  {w.fullName} ({specLabel[w.specialization ?? ""] ?? w.specialization ?? "—"}, в работе: {w.openRequests})
                </option>
              ))}
            </select>
            <GuardButton busy={a.busy}
              onClick={() => (!started || window.confirm(`${r.assigneeName ?? "Мастер"} уже начал работу. Передать заявку другому мастеру? Оба получат сообщение.`)) &&
                act("assign", { assigneeId: assignee })}
              missing={!assignee ? "Выберите исполнителя"
                : assignee === r.assigneeId && r.status !== "returned" && "Этот исполнитель уже назначен — выберите другого"}>
              {r.status === "returned" && assignee === r.assigneeId ? "Вернуть мастеру" : started ? "Передать" : r.assigneeId ? "Переназначить" : "Назначить"}
            </GuardButton>
          </div>
          {started && (
            <p className="hint" style={{ marginBottom: 0 }}>
              Мастер не может закончить? Передайте заявку другому: фото и история сохранятся, время визита поставьте в «Календаре».
            </p>
          )}
          {r.status === "returned" && (
            <p className="hint" style={{ marginBottom: 0 }}>
              Житель вернул заявку. Отправьте её тому же мастеру на доработку или назначьте другого — мастер получит уведомление.
            </p>
          )}
        </div>
      )}

      {r.status === "resident_review" && (
        <div className={`card ${r.residentInTelegram ? "" : "control-pending"}`}>
          <b>Ждёт приёмки жителем</b>
          <p className="hint" style={{ marginTop: 4 }}>
            {r.residentInTelegram
              ? "Отчёт мастера ушёл жителю в Telegram с кнопками «Принять» и «Есть замечания». Вернёт — заявка придёт вам; не ответит — закроется автоматически (срок — в «Настройках системы»). Ждать вас житель не будет: закрытую заявку проверите в «Контроле закрытых»."
              : "Житель не в Telegram и не получит кнопку «Принять». Позвоните: принял работу — закройте заявку, есть замечания — верните мастеру."}
          </p>
          <label>Комментарий</label>
          <input value={comment} onChange={(e) => setComment(e.target.value)} placeholder="Житель подтвердил по телефону · или что доработать" />
          <p className="row">
            <button disabled={a.busy} onClick={() => act("close", { comment: comment.trim() || "Житель подтвердил по телефону" })}>
              Закрыть заявку
            </button>
            <GuardButton className="secondary" busy={a.busy} missing={!comment.trim() && "Напишите, что доработать"}
              onClick={() => act("rework", { comment })}>
              Вернуть мастеру
            </GuardButton>
          </p>
        </div>
      )}

      {r.status === "closed" && <ControlBlock r={r} onDone={() => { load(); onChanged(); }} />}

      {canCancel && (
        <details>
          <summary className="hint">Отменить или отклонить заявку</summary>
          <label>Причина (увидит житель)</label>
          <ReasonChips reasons={cancelReasons} value={cancelReason} onChange={setCancelReason} lang="ru" />
          <input value={comment} onChange={(e) => setComment(e.target.value)} placeholder="Комментарий (необязательно, если выбрана причина)" />
          <p className="row">
            <GuardButton className="danger small" busy={a.busy} missing={!cancelReason.length && !comment.trim() && "Выберите причину или напишите её"}
              onClick={() => act("cancel", { comment, reason: cancelReason[0] ?? "" })}>Отменить</GuardButton>
          </p>
        </details>
      )}

      {r.rating && (
        <p className={r.rating <= 2 ? "error" : undefined}>Оценка жителя: {"★".repeat(r.rating)}{"☆".repeat(5 - r.rating)} {r.ratingComment}</p>
      )}
      {a.error && <p className="error">{a.error}</p>}
      <h3>История</h3>
      <Timeline events={r.events} lang="ru" />
    </div>
  );
}

// ControlBlock: the dispatcher reviews a closed request (the resident has already accepted it and does not wait).
function ControlBlock({ r, onDone }: { r: RequestDetail; onDone: () => void }) {
  const [remark, setRemark] = useState("");
  const a = useAction();
  const text = remark.trim();
  const form = (
    <>
      <textarea value={remark} onChange={(e) => setRemark(e.target.value)} rows={2}
        placeholder="Замечание мастеру — необязательно. Уйдёт ему в Telegram, житель не увидит" />
      <p className="row">
        <button disabled={a.busy}
          onClick={() => a.run(async () => {
            await api("staff", `/staff/requests/${r.id}/check`, { body: { remark: text } });
            setRemark("");
            onDone();
          })}>
          {text ? "Проверено — отправить замечание" : "Проверено, замечаний нет"}
        </button>
      </p>
    </>
  );
  return (
    <div className={`card ${r.checkedAt ? "" : "control-pending"}`}>
      <b>Контроль диспетчера</b>
      {r.checkedAt ? (
        <>
          <p style={{ margin: "4px 0" }}>
            <span className={`badge ${r.checkRemark ? "tone-warning" : "tone-success"}`}>{r.checkRemark ? "есть замечание" : "проверено"}</span>{" "}
            <span className="hint">{fmtDateTime(r.checkedAt)}{r.checkedByName && ` · ${r.checkedByName}`}</span>
          </p>
          {r.checkRemark && <div>{r.checkRemark}</div>}
          <details>
            <summary className="hint">Изменить результат</summary>
            {form}
          </details>
        </>
      ) : (
        <>
          <p className="hint" style={{ marginTop: 4 }}>Заявка закрыта, житель уже не ждёт. Проверьте фото «после», оценку и историю.</p>
          {form}
        </>
      )}
      {a.error && <p className="error">{a.error}</p>}
    </div>
  );
}

function PaymentBlock({ r, onPaid }: { r: RequestDetail; onPaid: () => void }) {
  const [method, setMethod] = useState("cash");
  const a = useAction();
  const status =
    r.paymentStatus === "paid"
      ? `оплачено (${paymentMethods[r.paymentMethod ?? ""] ?? r.paymentMethod}, ${fmtDateTime(r.paidAt)})`
      : r.paymentStatus === "pending"
        ? "ждёт оплаты"
        : "счёт после приёмки жителем";
  return (
    <div className="card">
      <b>Платная услуга</b>{r.serviceTitleRu && `: ${r.serviceTitleRu}`}
      <div>
        Согласовано: {priceLabel(r.priceType, r.agreedPrice, null)}
        {r.offerAcceptedAt && <span className="hint"> · оферта принята {fmtDateTime(r.offerAcceptedAt)}</span>}
      </div>
      {r.finalPrice != null && <div>Итог по отчёту исполнителя: <b>{fmtSum(r.finalPrice)}</b></div>}
      <div>Оплата: {status}</div>
      {r.paymentStatus === "pending" && (
        <div className="row" style={{ marginTop: 8 }}>
          <select value={method} onChange={(e) => setMethod(e.target.value)} style={{ width: "auto" }}>
            {Object.entries(paymentMethods).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
          </select>
          <button disabled={a.busy}
            onClick={() => a.run(async () => { await api("staff", `/staff/requests/${r.id}/payment`, { body: { method } }); onPaid(); })}>
            Отметить оплату
          </button>
        </div>
      )}
      {a.error && <p className="error">{a.error}</p>}
    </div>
  );
}

// BulkBar: mass action on the selected requests — merge them into a mass incident.
function BulkBar({ ids, onDone }: { ids: number[]; onDone: () => void }) {
  const [incidents, setIncidents] = useState<Incident[]>([]);
  const [incidentId, setIncidentId] = useState(0);
  const [result, setResult] = useState("");
  const a = useAction();
  useEffect(() => {
    api<Incident[]>("staff", "/staff/incidents").then((l) => setIncidents((l ?? []).filter((i) => i.kind === "incident"))).catch(() => {});
  }, []);
  return (
    <div className="card row">
      <b>Выбрано: {ids.length}</b>
      <select value={incidentId} onChange={(e) => setIncidentId(Number(e.target.value))} style={{ width: "auto", flex: 1 }}>
        <option value={0}>— инцидент (создаётся во вкладке «Инциденты») —</option>
        {incidents.map((i) => <option key={i.id} value={i.id}>#{i.id} {i.titleRu}</option>)}
      </select>
      <GuardButton busy={a.busy} missing={!incidentId && "Выберите инцидент (создаётся во вкладке «Инциденты»)"}
        onClick={() => a.run(async () => {
          const r = await api<{ attached: number }>("staff", `/staff/incidents/${incidentId}/requests`, { body: { requestIds: ids } });
          setResult(`Привязано заявок: ${r.attached}`);
          onDone();
        })}>
        Объединить в инцидент
      </GuardButton>
      {result && <span className="hint">{result}</span>}
      {a.error && <span className="error">{a.error}</span>}
    </div>
  );
}
