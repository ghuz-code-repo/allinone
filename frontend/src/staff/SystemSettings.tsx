import { useEffect, useState } from "react";
import { api, type Settings } from "../lib/api";
import { useAction } from "../components/common";

// SystemSettings: plain fields instead of JSON. Each block explains what it changes for residents and staff.
export function SystemSettings() {
  const [saved, setSaved] = useState<Settings | null>(null);
  const [f, setF] = useState<Settings | null>(null);
  const [ok, setOk] = useState(false);
  const a = useAction();
  useEffect(() => {
    api<Settings>("staff", "/staff/admin/settings").then((s) => { setSaved(s); setF(s); }).catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  if (!f || !saved) return a.error ? <p className="error">{a.error}</p> : <p className="hint">Загрузка…</p>;

  const set = <K extends keyof Settings>(k: K, v: Settings[K]) => { setF({ ...f, [k]: v }); setOk(false); };
  const dirty = JSON.stringify(f) !== JSON.stringify(saved);
  const save = () => a.run(async () => {
    const s = await api<Settings>("staff", "/staff/admin/settings", { method: "PUT", body: f });
    setSaved(s); setF(s); setOk(true);
  });
  const int = (v: string) => (v === "" ? 0 : Math.max(0, Math.round(Number(v)) || 0));

  return (
    <div className="cards-2">
      <section className="card">
        <h3>Реквизиты компании</h3>
        {([["name", "Название", "ООО «Управляющая компания»"], ["address", "Адрес", ""], ["stir", "СТИР (ИНН)", "9 цифр"], ["director", "Руководитель", "Фамилия И. О."]] as const).map(([k, label, ph]) => (
          <div key={k}>
            <label>{label}</label>
            <input value={f.company[k]} placeholder={ph} inputMode={k === "stir" ? "numeric" : undefined} onChange={(e) => set("company", { ...f.company, [k]: e.target.value })} />
          </div>
        ))}
        <p className="hint">Печатаются в актах и накладных, подставляются в политику конфиденциальности.</p>
      </section>

      <section className="card">
        <h3>Табель</h3>
        <label>Перерыв в смене, мин</label>
        <input type="number" min={0} max={180} step={15} value={f.breakMin} style={{ maxWidth: 160 }} onChange={(e) => set("breakMin", int(e.target.value))} />
        <p className="hint">Вычитается из смены длиннее 6 часов.</p>
      </section>

      <section className="card">
        <h3>Связь с диспетчерской</h3>
        <label>Телефон диспетчерской</label>
        <input value={f.dispatcherPhone} onChange={(e) => set("dispatcherPhone", e.target.value)} placeholder="+998 71 200-00-00" inputMode="tel" />
        <p className="hint">Житель видит кнопку «Позвонить в диспетчерскую» на главном экране приложения. Пусто — кнопки нет.</p>
      </section>

      <section className="card">
        <h3>Автопланирование</h3>
        <label className="row" style={{ color: "inherit", fontSize: 15 }}>
          <input type="checkbox" checked={f.autoPlan} onChange={(e) => set("autoPlan", e.target.checked)} />
          Новые заявки сами получают мастера и время визита
        </label>
        <p className="hint">
          Планировщик берёт свободного мастера нужной специализации по его графику (смена, рабочие дни, отсутствия, праздники):
          в окно, которое выбрал житель, иначе — в ближайшее свободное время; при равенстве — менее загруженного.
          Мастер и житель сразу получают сообщение. Диспетчер правит план в «Календаре» — об изменении тоже сообщается обоим.
          Заявку, снятую с календаря вручную, планировщик больше не трогает.
        </p>
        <div className="row">
          <div style={{ flex: 1 }}>
            <label>Ждать, пока житель выберет окно, мин</label>
            <input type="number" min={0} value={f.autoPlanWaitMin} disabled={!f.autoPlan} onChange={(e) => set("autoPlanWaitMin", int(e.target.value))} />
            <p className="hint">Потом — ближайшее время. Аварийные и заявки по звонку планируются сразу.</p>
          </div>
          <div style={{ flex: 1 }}>
            <label>Дорога между визитами, мин</label>
            <input type="number" min={0} max={180} step={5} value={f.travelMin} onChange={(e) => set("travelMin", int(e.target.value))} />
            <p className="hint">Запас между двумя визитами одного мастера. Учитывается и в окнах, которые видит житель.</p>
          </div>
        </div>
      </section>

      <section className="card">
        <h3>Окна визита мастера</h3>
        <p className="hint">Житель выбирает удобное окно в заявке; самая первая кнопка — «Как можно скорее».</p>
        {f.visitWindows.map((w, i) => (
          <div key={i} className="row" style={{ marginBottom: 6 }}>
            <span className="hint" style={{ width: 70 }}>Окно {i + 1}</span>
            <input type="number" min={6} max={23} value={w[0]} style={{ width: 90 }}
              onChange={(e) => set("visitWindows", f.visitWindows.map((x, j) => (j === i ? [int(e.target.value), x[1]] : x)) as [number, number][])} />
            <span>—</span>
            <input type="number" min={6} max={23} value={w[1]} style={{ width: 90 }}
              onChange={(e) => set("visitWindows", f.visitWindows.map((x, j) => (j === i ? [x[0], int(e.target.value)] : x)) as [number, number][])} />
            <span className="hint">ч</span>
            {f.visitWindows.length > 1 && (
              <button className="small secondary" onClick={() => set("visitWindows", f.visitWindows.filter((_, j) => j !== i))}>Убрать</button>
            )}
          </div>
        ))}
        <button className="small secondary" onClick={() => set("visitWindows", [...f.visitWindows, [18, 20]])}>+ Окно</button>
        <div className="row" style={{ marginTop: 10 }}>
          <div style={{ flex: 1 }}>
            <label>Сколько дней вперёд показывать</label>
            <input type="number" min={1} max={30} value={f.visitDaysAhead} onChange={(e) => set("visitDaysAhead", int(e.target.value))} />
          </div>
          <div style={{ flex: 1 }}>
            <label>Окно не раньше чем через, мин</label>
            <input type="number" min={0} step={30} value={f.visitLeadMinutes} onChange={(e) => set("visitLeadMinutes", int(e.target.value))} />
          </div>
        </div>
      </section>

      <section className="card">
        <h3>Сроки</h3>
        <div className="row">
          <div style={{ flex: 1 }}>
            <label>Автозакрытие без ответа жителя, ч</label>
            <input type="number" min={1} value={f.autoCloseHours} onChange={(e) => set("autoCloseHours", int(e.target.value))} />
            <p className="hint">Выполненная заявка закрывается сама, если житель не принял её и не оставил замечаний.</p>
          </div>
          <div style={{ flex: 1 }}>
            <label>Вернуть в работу по низкой оценке — в течение, дней</label>
            <input type="number" min={0} max={90} value={f.reopenDays} onChange={(e) => set("reopenDays", int(e.target.value))} />
            <p className="hint">При оценке 1–2 и причине «вернуть в работу» заявка открывается снова.</p>
          </div>
        </div>
      </section>

      <section className="card">
        <h3>Тихие часы</h3>
        <div className="row">
          <div><label>С, ч</label><input type="number" min={0} max={23} value={f.quietFrom} style={{ width: 90 }} onChange={(e) => set("quietFrom", int(e.target.value))} /></div>
          <div><label>До, ч</label><input type="number" min={0} max={23} value={f.quietTo} style={{ width: 90 }} onChange={(e) => set("quietTo", int(e.target.value))} /></div>
        </div>
        <p className="hint">Объявления о плановых работах, опубликованные ночью, уйдут жителям утром. Аварии рассылаются сразу. Одинаковые часы — без тишины.</p>
      </section>

      <section className="card">
        <h3>Жильцы и арендаторы</h3>
        <label>Ссылка-приглашение действует, ч</label>
        <input type="number" min={1} value={f.inviteHours} style={{ maxWidth: 160 }} onChange={(e) => set("inviteHours", int(e.target.value))} />
        <p className="hint">Владелец приглашает членов семьи и арендаторов одноразовой ссылкой в бота (меню «Добавить жильцов»).</p>
      </section>

      <section className="card">
        <h3>Коммунальные услуги</h3>
        <label>Полезные ссылки для жителей</label>
        <p className="hint">Сайты поставщиков, страницы оплаты по лицевому счёту, официальные боты. Житель увидит их в разделе «Коммунальные услуги».</p>
        {f.usefulLinks.map((l, i) => (
          <div key={i} className="card" style={{ padding: 10 }}>
            <div className="row">
              <input value={l.titleRu} placeholder="Название (ru)" style={{ flex: 1 }}
                onChange={(e) => set("usefulLinks", f.usefulLinks.map((x, j) => (j === i ? { ...x, titleRu: e.target.value } : x)))} />
              <input value={l.titleUz} placeholder="Nomi (uz)" style={{ flex: 1 }}
                onChange={(e) => set("usefulLinks", f.usefulLinks.map((x, j) => (j === i ? { ...x, titleUz: e.target.value } : x)))} />
            </div>
            <div className="row" style={{ marginTop: 6 }}>
              <input value={l.url} placeholder="https://…" style={{ flex: 1 }}
                onChange={(e) => set("usefulLinks", f.usefulLinks.map((x, j) => (j === i ? { ...x, url: e.target.value } : x)))} />
              <button className="small secondary" onClick={() => set("usefulLinks", f.usefulLinks.filter((_, j) => j !== i))}>Убрать</button>
            </div>
          </div>
        ))}
        <button className="small secondary" onClick={() => set("usefulLinks", [...f.usefulLinks, { titleRu: "", titleUz: "", url: "" }])}>+ Ссылка</button>
      </section>

      {a.error && <p className="error span-all">{a.error}</p>}
      <div className="row span-all save-bar">
        <button disabled={!dirty || a.busy} onClick={save}>Сохранить</button>
        {dirty && <button className="secondary" onClick={() => { setF(saved); a.setError(""); }}>Отменить изменения</button>}
        {ok && !dirty && <span className="success">✓ Сохранено</span>}
      </div>
    </div>
  );
}
