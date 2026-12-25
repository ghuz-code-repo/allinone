import { useEffect, useState } from "react";
import { api, type PrivacyPolicy } from "../lib/api";
import { fmtDateFull } from "../lib/format";
import { GuardButton, RichText, useAction } from "../components/common";

// PrivacyEditor: versions of the privacy policy. Publishing makes a new version, and every resident is asked to accept it again.
export function PrivacyEditor() {
  const [list, setList] = useState<(PrivacyPolicy & { accepted: number })[]>([]);
  const [f, setF] = useState({ ru: "", uz: "" });
  const [asking, setAsking] = useState(false);
  const a = useAction();
  const load = () => a.run(async () => {
    const l = await api<(PrivacyPolicy & { accepted: number })[]>("staff", "/staff/admin/privacy");
    setList(l);
    if (l[0]) setF({ ru: l[0].ru, uz: l[0].uz });
  });
  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const now = list[0];
  if (!now) return a.error ? <p className="error">{a.error}</p> : <p className="hint">Загрузка…</p>;
  const changed = f.ru !== now.ru || f.uz !== now.uz;
  return (
    <div>
      <p className="hint">
        Житель принимает этот текст до регистрации — в боте и в приложении; без согласия ничего другого не открывается.
        Действует версия {now.version} от {fmtDateFull(now.publishedAt)}, приняли: {now.accepted}.
      </p>
      <div className="notice warning">Стартовый текст — заготовка. Перед запуском покажите его юристу и заполните реквизиты компании в «Настройках системы».</div>
      <p className="hint">Подставятся сами: {"{company} {address} {stir} {phone}"} — из настроек. **Жирный** — двойные звёздочки, пункт списка — строка с «- ».</p>
      <div className="grid2">
        {(["ru", "uz"] as const).map((l) => (
          <div key={l}>
            <label>{l === "ru" ? "Русский" : "O‘zbekcha"}</label>
            <textarea value={f[l]} rows={22} onChange={(e) => { setF({ ...f, [l]: e.target.value }); setAsking(false); }} />
            <details><summary className="hint">Как увидит житель</summary><div className="phone-preview"><RichText text={f[l]} /></div></details>
          </div>
        ))}
      </div>
      {a.error && <p className="error">{a.error}</p>}
      {!asking && <GuardButton busy={a.busy} missing={!changed && "Текст не изменён"} onClick={() => setAsking(true)}>Опубликовать новую версию</GuardButton>}
      {asking && (
        <div className="card">
          <p>Все жители увидят новый текст при следующем входе и должны будут принять его ещё раз. До этого заявки в приложении им недоступны.</p>
          <div className="row">
            <button disabled={a.busy} onClick={() => a.run(async () => { await api("staff", "/staff/admin/privacy", { body: f }); setAsking(false); await load(); })}>Да, опубликовать версию {now.version + 1}</button>
            <button className="secondary" onClick={() => setAsking(false)}>Отмена</button>
          </div>
        </div>
      )}
      {list.length > 1 && (
        <>
          <h3>Прошлые версии</h3>
          {list.slice(1).map((v) => (
            <details key={v.version} className="card">
              <summary>Версия {v.version} от {fmtDateFull(v.publishedAt)} · приняли: {v.accepted}</summary>
              <RichText text={v.ru} />
            </details>
          ))}
        </>
      )}
    </div>
  );
}
