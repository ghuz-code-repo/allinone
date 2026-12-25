import { useCallback, useEffect, useState } from "react";
import { api, type House } from "../lib/api";
import { fmtDateTime, fmtPhone } from "../lib/format";
import { GuardButton, useAction } from "../components/common";
import { PremisePicker, type PremiseInfo } from "./PremisePicker";

interface Verification {
  id: number;
  accountInput: string;
  phone: string | null;
  residentName: string | null;
  premiseId: number | null;
  premise: string | null;
  owners: string | null;
  failedTries: number;
  createdAt: string;
}

// Typical refusal reasons: one click instead of typing; the resident sees the text.
const REASONS = [
  "Кадастровый номер не найден. Проверьте номер в документе на жильё и попробуйте ещё раз.",
  "Не удалось подтвердить собственность. Принесите документ о собственности в офис УК.",
  "Не дозвонились до вас. Позвоните, пожалуйста, в УК.",
];

export function Verifications() {
  const [list, setList] = useState<Verification[] | null>(null);
  const [error, setError] = useState("");
  const load = useCallback(() => {
    api<Verification[]>("staff", "/staff/verifications").then((l) => setList(l ?? [])).catch((e) => setError(e.message));
  }, []);
  useEffect(load, [load]);

  return (
    <div>
      <p className="hint">
        Жители, чей телефон не совпал с телефоном собственника в реестре. Кадастровый номер ничего не доказывает — его может узнать кто угодно.
        Сверьте документ о праве на жильё и личность, затем подтвердите или откажите.
      </p>
      {error && <p className="error">{error}</p>}
      {list?.length === 0 && <div className="card hint">Очередь пуста — все жители подтверждены.</div>}
      {list?.map((v) => <VerificationCard key={v.id} v={v} onDone={load} />)}
    </div>
  );
}

function VerificationCard({ v, onDone }: { v: Verification; onDone: () => void }) {
  const [premise, setPremise] = useState<PremiseInfo | null>(null);
  const [adding, setAdding] = useState(false);
  const [role, setRole] = useState<"" | "owner" | "family" | "tenant">("");
  const [needRole, setNeedRole] = useState(false);
  const [savePhone, setSavePhone] = useState(true);
  const [saveCadastre, setSaveCadastre] = useState(true);
  const [comment, setComment] = useState("");
  const [needPremise, setNeedPremise] = useState(false);
  const [needReason, setNeedReason] = useState(false);
  const reasonId = `reason-${v.id}`;
  const a = useAction();
  const searchId = `premise-search-${v.id}`;

  const hasPremise = !!v.premiseId || !!premise;
  const resolve = (approve: boolean) =>
    a.run(async () => {
      await api("staff", `/staff/verifications/${v.id}`, {
        body: { approve, premiseId: premise?.id ?? 0, role, savePhone: savePhone && role === "owner", saveCadastre: saveCadastre && !v.premiseId, comment },
      });
      onDone();
    });

  return (
    <div className="card">
      <div className="row">
        <b className="spacer">Введённый кадастровый номер: {v.accountInput}</b>
        <span className="hint">{fmtDateTime(v.createdAt)}</span>
      </div>
      <div>
        Житель: {v.residentName ?? "—"}{" "}
        {v.phone ? <a href={`tel:+${v.phone}`}>{fmtPhone(v.phone)}</a> : <span className="hint">телефон не указан</span>}
      </div>
      <div className="hint">Неудачных попыток входа: {v.failedTries}</div>

      <h3>1. Помещение</h3>
      {v.premise ? (
        <div>Найдено по номеру: <b>{v.premise}</b> · собственники по реестру: {v.owners ?? "—"}</div>
      ) : adding ? (
        <AddPremise cadastre={v.accountInput} onCancel={() => setAdding(false)}
          onAdded={(p) => { setPremise(p); setAdding(false); }} />
      ) : (
        <>
          <div className="notice warning">Номера нет в реестре. Найдите помещение по номеру квартиры, ФИО или телефону собственника.</div>
          <PremisePicker value={premise} onChange={(p) => { setPremise(p); setNeedPremise(false); }} inputId={searchId} autoFocus={false} />
          {!premise && (
            <p>
              <button className="small secondary" onClick={() => setAdding(true)}>Помещения нет в реестре — добавить</button>
            </p>
          )}
        </>
      )}

      <h3>2. Кто это по документам</h3>
      <div className="chips" role="group" aria-label="Кто это по документам">
        {([["owner", "Собственник"], ["family", "Член семьи"], ["tenant", "Арендатор"]] as const).map(([k, l]) => (
          <button key={k} type="button" className={`chip ${role === k ? "on" : ""}`} aria-pressed={role === k} onClick={() => { setRole(k); setNeedRole(false); }}>{l}</button>
        ))}
      </div>
      <p className="hint">Собственник и семья видят все заявки и оплаты квартиры, собственник приглашает других. Арендатор видит только свои заявки.</p>

      <h3>3. Решение</h3>
      {role === "owner" && (
        <label className="row">
          <input type="checkbox" checked={savePhone} onChange={(e) => setSavePhone(e.target.checked)} />
          Сохранить телефон жителя в карточку собственника (если у него нет телефона)
        </label>
      )}
      {!v.premiseId && (
        <label className="row">
          <input type="checkbox" checked={saveCadastre} onChange={(e) => setSaveCadastre(e.target.checked)} />
          Записать этот кадастровый номер за выбранным помещением (вы сверили его с документом)
        </label>
      )}
      <div className="row" style={{ marginTop: 10 }}>
        <button disabled={a.busy}
          onClick={() => {
            if (hasPremise && role) return resolve(true);
            if (hasPremise) return setNeedRole(true);
            setNeedPremise(true); // never a silent grey button: say what is missing and put the cursor there
            document.getElementById(searchId)?.focus();
          }}>
          Подтвердить
        </button>
        {hasPremise && needRole && <span className="error" style={{ margin: 0 }}>Выберите, кто это по документам</span>}
        {!hasPremise && (
          <span className={needPremise ? "error" : "hint"} style={{ margin: 0 }}>
            Сначала выберите помещение в поиске выше или добавьте его в реестр
          </span>
        )}
      </div>

      <details style={{ marginTop: 12 }}>
        <summary className="hint">Отказать</summary>
        <div className="stack" style={{ marginTop: 8 }}>
          {REASONS.map((r) => (
            <button key={r} className={`choice ${comment === r ? "selected" : ""}`} style={{ fontSize: 14, minHeight: 0, padding: "10px 12px" }}
              onClick={() => { setComment(r); setNeedReason(false); }}>
              {r}
            </button>
          ))}
        </div>
        <label>Причина (увидит житель)</label>
        <input id={reasonId} value={comment} onChange={(e) => { setComment(e.target.value); setNeedReason(false); }}
          placeholder="Выберите причину выше или напишите свою" />
        <div className="row" style={{ marginTop: 10 }}>
          <button className="danger" disabled={a.busy}
            onClick={() => {
              if (comment.trim()) return resolve(false);
              setNeedReason(true);
              document.getElementById(reasonId)?.focus();
            }}>
            Отказать
          </button>
          {!comment.trim() && <span className={needReason ? "error" : "hint"} style={{ margin: 0 }}>Выберите или напишите причину</span>}
        </div>
      </details>
      {a.error && <p className="error">{a.error}</p>}
    </div>
  );
}

const KINDS: Record<string, string> = { apartment: "Квартира", parking: "Машиноместо", storage: "Кладовка", commercial: "Коммерческое" };

// AddPremise: adds the missing premise with its cadastral number to the registry right from the card.
function AddPremise({ cadastre, onAdded, onCancel }: { cadastre: string; onAdded: (p: PremiseInfo) => void; onCancel: () => void }) {
  const [houses, setHouses] = useState<House[]>([]);
  const [f, setF] = useState({
    houseId: 0, entrance: "", floor: "", number: "", kind: "apartment", area: "", cadastre, accountKind: "uk", account: "", ownerName: "", ownerPhone: "",
  });
  const a = useAction();
  useEffect(() => {
    api<House[]>("staff", "/staff/houses").then((h) => {
      setHouses(h ?? []);
      if (h?.length === 1) setF((x) => ({ ...x, houseId: h[0].id }));
    }).catch(() => {});
  }, []);
  const house = houses.find((h) => h.id === f.houseId);
  const set = (k: keyof typeof f, v: string | number) => setF({ ...f, [k]: v });
  return (
    <div className="card">
      <b>Новое помещение в реестре</b>
      <p className="hint">Добавляйте, только если проверили документ о собственности. Регулярный импорт реестра потом дополнит данные.</p>
      <div className="row">
        <div style={{ flex: 2 }}>
          <label>Дом</label>
          <select value={f.houseId} onChange={(e) => set("houseId", Number(e.target.value))}>
            <option value={0}>— выберите —</option>
            {houses.map((h) => <option key={h.id} value={h.id}>{h.name}</option>)}
          </select>
        </div>
        <div style={{ flex: 1 }}>
          <label>Тип</label>
          <select value={f.kind} onChange={(e) => set("kind", e.target.value)}>
            {Object.entries(KINDS).map(([k, l]) => <option key={k} value={k}>{l}</option>)}
          </select>
        </div>
      </div>
      <div className="row">
        <div style={{ flex: 1 }}><label>Номер</label><input value={f.number} onChange={(e) => set("number", e.target.value)} /></div>
        <div style={{ flex: 1 }}>
          <label>Подъезд</label>
          <input value={f.entrance} onChange={(e) => set("entrance", e.target.value)} list={`entr-${f.houseId}`} />
          <datalist id={`entr-${f.houseId}`}>{house?.entrances.map((e) => <option key={e} value={e} />)}</datalist>
        </div>
        <div style={{ flex: 1 }}><label>Этаж</label><input value={f.floor} onChange={(e) => set("floor", e.target.value)} inputMode="numeric" /></div>
        <div style={{ flex: 1 }}><label>Площадь, м²</label><input value={f.area} onChange={(e) => set("area", e.target.value)} inputMode="decimal" /></div>
      </div>
      <label>Кадастровый номер</label>
      <input value={f.cadastre} onChange={(e) => set("cadastre", e.target.value)} placeholder="10:01:01:01:01:00012:045" />
      <div className="row">
        <div style={{ flex: 1 }}>
          <label>Тип ЛС</label>
          <select value={f.accountKind} onChange={(e) => set("accountKind", e.target.value)}>
            <option value="uk">ЛС УК</option><option value="supplier">ЛС поставщика</option><option value="contract">Договор</option>
          </select>
        </div>
        <div style={{ flex: 2 }}><label>Лицевой счёт (для бухгалтерии, необязательно)</label><input value={f.account} onChange={(e) => set("account", e.target.value)} /></div>
      </div>
      <div className="row">
        <div style={{ flex: 2 }}><label>Собственник (ФИО)</label><input value={f.ownerName} onChange={(e) => set("ownerName", e.target.value)} /></div>
        <div style={{ flex: 1 }}><label>Телефон собственника</label><input value={f.ownerPhone} onChange={(e) => set("ownerPhone", e.target.value)} placeholder="+998" /></div>
      </div>
      {a.error && <p className="error">{a.error}</p>}
      <div className="row" style={{ marginTop: 12 }}>
        <GuardButton busy={a.busy}
          missing={!f.houseId ? "Выберите дом" : !f.number.trim() ? "Укажите номер помещения" : !f.cadastre.trim() && "Укажите кадастровый номер"}
          onClick={() => a.run(async () => onAdded(await api<PremiseInfo>("staff", "/staff/premises", { body: f })))}>
          Добавить и выбрать
        </GuardButton>
        <button className="secondary" onClick={onCancel}>Отмена</button>
      </div>
    </div>
  );
}

