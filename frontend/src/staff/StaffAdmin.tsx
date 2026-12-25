import { useCallback, useEffect, useState, type ChangeEvent } from "react";
import { api, type Complex, type Staff } from "../lib/api";
import { ComplexChecks, GuardButton, useAction, useComplexes } from "../components/common";

const ROLES: Record<string, string> = { admin: "Администратор", dispatcher: "Диспетчер", worker: "Исполнитель" };
export const SPECS: Record<string, string> = {
  "": "—", plumber: "Сантехник", electrician: "Электрик", carpenter: "Плотник", intercom: "Домофоны",
  lift: "Лифты", cleaner: "Уборка", gas: "Газ",
};

export function StaffAdmin({ me }: { me: Staff }) {
  const [list, setList] = useState<Staff[]>([]);
  const [form, setForm] = useState({ fullName: "", login: "", password: "", role: "worker", specialization: "", phone: "", language: "ru" });
  const complexes = useComplexes().list;
  const [formComplexes, setFormComplexes] = useState<number[]>([]);
  useEffect(() => { if (complexes.length === 1) setFormComplexes([complexes[0].id]); }, [complexes]); // one ЖК: chosen already
  const [showOff, setShowOff] = useState(false);
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<number | null>(null);
  const a = useAction();

  const load = useCallback(() => {
    api<Staff[]>("staff", "/staff/admin/staff").then(setList).catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(load, [load]);

  const set = (k: keyof typeof form) => (e: ChangeEvent<HTMLInputElement | HTMLSelectElement>) =>
    setForm({ ...form, [k]: e.target.value });

  const off = list.filter((s) => !s.active).length;
  const shown = list.filter((s) => s.active || showOff);

  return (
    <div className="stack-lg">
      <div className="row">
        <button className="small" onClick={() => setAdding(!adding)} aria-expanded={adding}>{adding ? "Скрыть форму" : "+ Сотрудник"}</button>
        <span className="spacer" />
        {off > 0 && (
          <label className="row nowrap" style={{ margin: 0, color: "inherit", fontSize: 14 }}>
            <input type="checkbox" checked={showOff} onChange={(e) => setShowOff(e.target.checked)} /> показать отключённых ({off})
          </label>
        )}
      </div>
      {adding && (
      <section className="card">
        <h3 style={{ marginTop: 0 }}>Новый сотрудник</h3>
        <div className="staff-form">
          <div><label>ФИО</label><input value={form.fullName} onChange={set("fullName")} /></div>
          <div><label>Логин</label><input value={form.login} onChange={set("login")} autoComplete="off" /></div>
          <div><label>Пароль (от 8 символов)</label><input type="password" value={form.password} onChange={set("password")} autoComplete="new-password" /></div>
          <div><label>Телефон</label><input value={form.phone} onChange={set("phone")} placeholder="+998" /></div>
          <div><label>Роль</label>
            <select value={form.role} onChange={set("role")}>{Object.entries(ROLES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
          </div>
          <div><label>Специализация</label>
            <select value={form.specialization} onChange={set("specialization")}>{Object.entries(SPECS).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
          </div>
          <div><label>Язык</label>
            <select value={form.language} onChange={set("language")}><option value="ru">Русский</option><option value="uz">O‘zbekcha</option></select>
          </div>
          <div style={{ alignSelf: "end" }}>
            <GuardButton busy={a.busy}
              missing={form.role !== "admin" && !formComplexes.length && "Выберите ЖК, которые обслуживает сотрудник"}
              onClick={() => a.run(async () => {
                await api("staff", "/staff/admin/staff", { body: { ...form, complexIds: form.role === "admin" ? [] : formComplexes } });
                setForm({ ...form, fullName: "", login: "", password: "", phone: "" });
                load();
              })}>
              Создать
            </GuardButton>
          </div>
        </div>
        <label>ЖК, которые обслуживает</label>
        {form.role === "admin"
          ? <p className="hint">Администратор видит все ЖК.</p>
          : <ComplexChecks all={complexes} value={formComplexes} onChange={setFormComplexes} />}
        {a.error && <p className="error">{a.error}</p>}
      </section>
      )}
      <table>
        <thead><tr><th>ФИО</th><th>Логин</th><th>Роль</th><th>Специализация</th><th>ЖК</th><th>Telegram</th><th>В работе</th><th></th></tr></thead>
        <tbody>
          {shown.map((s) => (
            <tr key={s.id} style={{ opacity: s.active ? 1 : 0.5 }}>
              <td>{s.fullName}{s.lockedUntil && <LockBadge staff={s} onChanged={load} />}</td>
              <td>{s.login}</td>
              <td>{ROLES[s.role]}</td>
              <td>{SPECS[s.specialization ?? ""] ?? s.specialization}</td>
              <td><ComplexNames staff={s} all={complexes} /></td>
              <td><TelegramCell staff={s} onChanged={load} /></td>
              <td>{s.openRequests}</td>
              <td className="nowrap">
                <button className="small secondary" style={{ marginRight: 6 }} onClick={() => setEditing(editing === s.id ? null : s.id)}>
                  Изменить
                </button>
                {s.id !== me.id && (
                  <button className="small secondary" disabled={a.busy}
                    onClick={() => {
                      const left = [
                        s.openRequests > 0 && `заявок в работе: ${s.openRequests} — передайте их другим мастерам в «Очереди заявок»`,
                        s.itemsOnHands > 0 && `позиций на руках: ${s.itemsOnHands} — оформите возврат («Склад» → «На руках»)`,
                      ].filter(Boolean);
                      if (s.active && left.length &&
                        !window.confirm(`У сотрудника «${s.fullName}» осталось:\n• ${left.join("\n• ")}\n\nВсё равно отключить?`))
                        return;
                      a.run(async () => { await api("staff", `/staff/admin/staff/${s.id}/active`, { body: { active: !s.active } }); load(); });
                    }}>
                    {s.active ? "Отключить" : "Включить"}
                  </button>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {editing && list.find((s) => s.id === editing) && (
        <EditStaff key={editing} staff={list.find((s) => s.id === editing)!} self={editing === me.id} complexes={complexes}
          onClose={() => setEditing(null)} onSaved={() => { setEditing(null); load(); }} />
      )}

    </div>
  );
}

// LockBadge: five wrong passwords or codes closed the login; the administrator may open it at once.
function LockBadge({ staff, onChanged }: { staff: Staff; onChanged: () => void }) {
  const a = useAction();
  const until = new Date(staff.lockedUntil!).toLocaleTimeString("ru-RU", { timeZone: "Asia/Tashkent", hour: "2-digit", minute: "2-digit" });
  return (
    <div>
      <span className="badge tone-danger">вход закрыт до {until}: много ошибок</span>{" "}
      <button className="small secondary" disabled={a.busy}
        onClick={() => a.run(async () => { await api("staff", `/staff/admin/staff/${staff.id}/unlock`, { body: {} }); onChanged(); })}>
        Снять блокировку
      </button>
      {a.error && <p className="error">{a.error}</p>}
    </div>
  );
}

// ComplexNames: the complexes a staff member serves; a dispatcher or worker without any gets nothing to do.
function ComplexNames({ staff, all }: { staff: Staff; all: Complex[] }) {
  if (staff.role === "admin") return <span className="hint">все</span>;
  const names = all.filter((c) => staff.complexIds?.includes(c.id)).map((c) => c.name);
  if (!names.length) return <span className="badge tone-danger">не выбраны</span>;
  return <span>{names.join(", ")}</span>;
}

// TelegramCell: the admin sends a staff member a binding link or detaches their Telegram.
function TelegramCell({ staff, onChanged }: { staff: Staff; onChanged: () => void }) {
  const [link, setLink] = useState("");
  const a = useAction();
  if (staff.telegramLinked)
    return (
      <span className="row">
        привязан
        <button className="small secondary" disabled={a.busy} title="Человек снова увидит в боте меню жителя"
          onClick={() => window.confirm(`Отвязать Telegram от «${staff.fullName}»? Сотрудник выйдет на всех устройствах.${staff.role === "worker" ? "" : " При следующем входе привяжет новый."}`) &&
            a.run(async () => { await api("staff", `/staff/admin/staff/${staff.id}/telegram-unlink`, { body: {} }); onChanged(); })}>
          Отвязать
        </button>
      </span>
    );
  if (link)
    return (
      <span>
        <input readOnly value={link} onFocus={(e) => e.target.select()} style={{ minWidth: 260 }} />
        <span className="hint">Отправьте лично сотруднику: кто откроет ссылку, того Telegram и привяжется. Действует сутки.</span>
      </span>
    );
  return (
    <button className="small secondary" disabled={a.busy || !staff.active}
      onClick={() => a.run(async () => setLink((await api<{ link: string }>("staff", `/staff/admin/staff/${staff.id}/telegram-link`, { body: {} })).link))}>
      Ссылка для Telegram
    </button>
  );
}

// EditStaff: name, role, specialization, phone, language and a new password (empty = keep the current one).
function EditStaff({ staff, self, complexes, onClose, onSaved }: {
  staff: Staff; self: boolean; complexes: Complex[]; onClose: () => void; onSaved: () => void;
}) {
  const [ids, setIds] = useState<number[]>(staff.complexIds ?? []);
  const [f, setF] = useState({
    fullName: staff.fullName, role: staff.role as string, specialization: staff.specialization ?? "", phone: staff.phone ? `+${staff.phone}` : "",
    language: staff.language, password: "",
  });
  const a = useAction();
  const set = (k: keyof typeof f) => (e: ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setF({ ...f, [k]: e.target.value });
  return (
    <section className="card">
      <h3 style={{ marginTop: 0 }}>{staff.fullName} · {staff.login}</h3>
      <div className="staff-form">
        <div><label>ФИО</label><input value={f.fullName} onChange={set("fullName")} /></div>
        <div><label>Телефон</label><input value={f.phone} onChange={set("phone")} placeholder="+998" /></div>
        <div><label>Роль</label>
          <select value={f.role} onChange={set("role")} disabled={self} title={self ? "Свою роль сменить нельзя" : undefined}>
            {Object.entries(ROLES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
          </select>
        </div>
        {f.role === "worker" && (
          <div><label>Специализация</label>
            <select value={f.specialization} onChange={set("specialization")}>{Object.entries(SPECS).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
          </div>
        )}
        <div><label>Язык уведомлений</label>
          <select value={f.language} onChange={set("language")}><option value="ru">Русский</option><option value="uz">O‘zbekcha</option></select>
        </div>
        <div><label>Новый пароль (пусто — не менять)</label>
          <input type="password" value={f.password} onChange={set("password")} autoComplete="new-password" />
        </div>
      </div>
      <label>ЖК, которые обслуживает</label>
      {f.role === "admin"
        ? <p className="hint">Администратор видит все ЖК.</p>
        : <ComplexChecks all={complexes} value={ids} onChange={setIds} />}
      {(f.role !== staff.role || f.password !== "") && <p className="hint">После сохранения {self ? "вы выйдете" : "сотрудник выйдет"} на всех устройствах и {self ? "войдёте" : "войдёт"} заново.</p>}
      {a.error && <p className="error">{a.error}</p>}
      <div className="row" style={{ marginTop: 10 }}>
        <GuardButton busy={a.busy}
          missing={!f.fullName.trim() ? "Укажите ФИО" : f.password !== "" && f.password.length < 8 ? "Пароль — от 8 символов"
            : f.role !== "admin" && !ids.length && "Выберите ЖК, которые обслуживает сотрудник"}
          onClick={() => a.run(async () => {
            await api("staff", `/staff/admin/staff/${staff.id}`, { method: "PUT", body: { ...f, complexIds: f.role === "admin" ? [] : ids } });
            onSaved();
          })}>
          Сохранить
        </GuardButton>
        <button className="secondary" onClick={onClose}>Отмена</button>
        <span className="spacer" />
        <button className="secondary" disabled={a.busy} title="Например, потерян телефон или забыт выход на чужом компьютере"
          onClick={() => window.confirm(`Завершить все сеансы «${staff.fullName}»?`) &&
            a.run(async () => { await api("staff", `/staff/admin/staff/${staff.id}/end-sessions`, { body: {} }); onClose(); })}>
          Выйти на всех устройствах
        </button>
      </div>
    </section>
  );
}
