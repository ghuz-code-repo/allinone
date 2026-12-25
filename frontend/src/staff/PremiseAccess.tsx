import { useCallback, useEffect, useState } from "react";
import { api, type PremiseAccess } from "../lib/api";
import { fmtDateTime, fmtPhone } from "../lib/format";
import { GuardButton, useAction } from "../components/common";

type Owner = PremiseAccess["owners"][number];
type Person = PremiseAccess["people"][number];

const ROLE: Record<Person["role"], string> = { owner: "собственник", family: "член семьи", tenant: "арендатор" };
const METHOD: Record<string, string> = {
  phone: "телефон совпал с реестром", dispatcher: "проверил диспетчер", invite: "приглашение", question: "по площади, старый способ — проверьте документы",
};

// AccessPanel: who owns the premise in the registry and who sees it in the bot. The registry phone opens the access,
// so after a sale the former owner is taken off here and the new one is added.
export function AccessPanel({ premiseId, onChanged }: { premiseId: number; onChanged: () => void }) {
  const [data, setData] = useState<PremiseAccess | null>(null);
  const [edit, setEdit] = useState<Owner | "new" | null>(null);
  const [block, setBlock] = useState<Person | null>(null);
  const a = useAction();
  const base = `/staff/premises/${premiseId}`;
  const load = useCallback(async () => setData(await api<PremiseAccess>("staff", `/staff/premises/${premiseId}/access`)), [premiseId]);
  useEffect(() => {
    a.run(load);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [load]);
  const act = (fn: () => Promise<unknown>) => a.run(async () => { await fn(); setEdit(null); setBlock(null); await load(); onChanged(); });

  if (!data) return a.error ? <p className="error">{a.error}</p> : <p className="hint">Загрузка…</p>;
  return (
    <div>
      <h3>Собственники по реестру</h3>
      <p className="hint">Житель с таким же телефоном в Telegram входит сам. Если телефон другой, решает диспетчер в «Верификации жителей».</p>
      {data.owners.length === 0 && <p className="hint">Собственник не указан.</p>}
      {data.owners.map((o) => edit !== "new" && edit?.id === o.id ? (
        <OwnerForm key={o.id} owner={o} busy={a.busy} onCancel={() => setEdit(null)}
          onSave={(b) => act(() => api("staff", `${base}/owners`, { body: { ownerId: o.id, ...b } }))} />
      ) : (
        <div key={o.id} className="person-row">
          <div className="spacer"><b>{o.name}</b> <span className={o.phone ? "" : "hint"}>{o.phone ? fmtPhone(o.phone) : "телефона нет"}</span></div>
          <button className="small secondary" disabled={a.busy} onClick={() => setEdit(o)}>Изменить</button>
          <button className="small secondary" disabled={a.busy}
            onClick={() => window.confirm(`Снять собственника «${o.name}» с этого помещения? Доступ закроется ему, его семье и арендаторам. Другие его помещения не изменятся.`) &&
              act(() => api("staff", `${base}/owners/${o.id}`, { method: "DELETE" }))}>
            Снять: продал
          </button>
        </div>
      ))}
      {edit === "new" ? (
        <OwnerForm busy={a.busy} onCancel={() => setEdit(null)} onSave={(b) => act(() => api("staff", `${base}/owners`, { body: b }))} />
      ) : <p><button className="small secondary" disabled={a.busy} onClick={() => setEdit("new")}>+ Собственник</button></p>}

      <h3>Доступ в боте</h3>
      {data.people.length === 0 && <p className="hint">В боте это помещение пока никто не открыл.</p>}
      {data.people.map((p) => (
        <div key={p.residentId}>
          <div className="person-row">
            <div className="spacer">
              <b>{p.name}</b> {p.username && `@${p.username} `}{p.phone && fmtPhone(p.phone)} · {ROLE[p.role]}{" "}
              {!p.verified && <span className="badge tone-warning">ждёт проверки</span>}{" "}
              {p.blocked && <span className="badge tone-danger">заблокирован</span>}
              <div className="hint">
                {p.verified && `${METHOD[p.method ?? ""] ?? "основание не записано"}${p.invitedBy ? `: ${p.invitedBy}` : ""}, `}{fmtDateTime(p.since)}
                {p.blocked && p.blockedReason && ` · причина блокировки: ${p.blockedReason}`}
              </div>
            </div>
            <button className="small secondary" disabled={a.busy}
              onClick={() => window.confirm(`Закрыть «${p.name}» доступ к этому помещению?${p.role === "owner" ? " Вместе с ним доступ потеряют те, кого он пригласил." : ""}${p.owner ? " Его телефон есть в реестре, поэтому он сможет войти снова. Если квартира продана, снимите собственника." : ""}`) &&
                act(() => api("staff", `${base}/access/${p.residentId}`, { method: "DELETE" }))}>
              Закрыть доступ
            </button>
            {p.blocked ? (
              <button className="small secondary" disabled={a.busy} onClick={() => act(() => api("staff", `/staff/residents/${p.residentId}/blocked`, { body: { blocked: false } }))}>Разблокировать</button>
            ) : (
              <button className="small secondary" disabled={a.busy} onClick={() => setBlock(p)}>Заблокировать</button>
            )}
          </div>
          {block?.residentId === p.residentId && (
            <BlockForm name={p.name} busy={a.busy} onCancel={() => setBlock(null)}
              onBlock={(reason) => act(() => api("staff", `/staff/residents/${p.residentId}/blocked`, { body: { blocked: true, reason } }))} />
          )}
        </div>
      ))}
      <p className="hint">«Закрыть доступ» — только к этому помещению; свои прежние заявки человек видит. «Заблокировать» — закрыть бота и приложение совсем.</p>
      {a.error && <p className="error">{a.error}</p>}
    </div>
  );
}

function OwnerForm({ owner, busy, onSave, onCancel }: {
  owner?: Owner; busy: boolean; onSave: (b: { fullName: string; phone: string }) => void; onCancel: () => void;
}) {
  const [fullName, setName] = useState(owner?.name ?? "");
  const [phone, setPhone] = useState(owner?.phone ? `+${owner.phone}` : "");
  return (
    <div className="person-form">
      <div className="row">
        <div style={{ flex: 2, minWidth: 200 }}><label>ФИО собственника</label><input value={fullName} aria-label="ФИО собственника" onChange={(e) => setName(e.target.value)} /></div>
        <div style={{ flex: 1, minWidth: 160 }}><label>Телефон</label><input value={phone} aria-label="Телефон собственника" inputMode="tel" placeholder="+998" onChange={(e) => setPhone(e.target.value)} /></div>
      </div>
      <p className="hint">Телефон — это ключ к входу: сверьте ФИО и номер с документами.</p>
      <div className="row">
        <GuardButton busy={busy} missing={!fullName.trim() && "Укажите ФИО"} onClick={() => onSave({ fullName, phone })}>Сохранить</GuardButton>
        <button className="secondary" onClick={onCancel}>Отмена</button>
      </div>
    </div>
  );
}

function BlockForm({ name, busy, onBlock, onCancel }: { name: string; busy: boolean; onBlock: (reason: string) => void; onCancel: () => void }) {
  const [reason, setReason] = useState("");
  return (
    <div className="person-form">
      <label>Почему блокируете «{name}»</label>
      <input value={reason} aria-label="Причина блокировки" onChange={(e) => setReason(e.target.value)} placeholder="Причину увидят сотрудники, жителю она не отправляется" />
      <div className="row" style={{ marginTop: 8 }}>
        <GuardButton busy={busy} className="danger" missing={!reason.trim() && "Укажите причину"} onClick={() => onBlock(reason)}>Заблокировать</GuardButton>
        <button className="secondary" onClick={onCancel}>Отмена</button>
      </div>
    </div>
  );
}
