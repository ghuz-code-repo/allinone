import { useState } from "react";
import { api, type Complex } from "../lib/api";
import { GuardButton, useAction, useComplexes } from "../components/common";

// Complexes: residential complexes (ЖК) and their houses. A dispatcher sees and a worker is assigned only within
// the complexes chosen for them in «Сотрудники»; the administrator sees everything.
export function Complexes({ onStaff }: { onStaff: () => void }) {
  const { list, reload } = useComplexes();
  const [name, setName] = useState("");
  const a = useAction();

  return (
    <div className="stack-lg">
      <p className="hint" style={{ marginTop: 0 }}>
        Диспетчер видит заявки, жителей, инциденты и мастеров только своих ЖК; мастер получает заявки только из своих ЖК.
        Кто какие ЖК обслуживает — в разделе <button className="linklike" onClick={onStaff}>«Сотрудники»</button>.
        Новый дом из импорта реестра попадает в ЖК по названию («Yunusobod 4-kvartal, 12-uy» → «Yunusobod 4-kvartal») или по колонке <code>complex</code>.
      </p>
      <div className="row">
        <input value={name} onChange={(e) => setName(e.target.value)} placeholder="Название нового ЖК" style={{ maxWidth: 320 }} />
        <GuardButton busy={a.busy} missing={!name.trim() && "Укажите название ЖК"}
          onClick={() => a.run(async () => { await api("staff", "/staff/admin/complexes", { body: { name } }); setName(""); reload(); })}>
          + ЖК
        </GuardButton>
        {a.error && <span className="error">{a.error}</span>}
      </div>
      {list.map((c) => <ComplexCard key={c.id} c={c} all={list} onChanged={reload} />)}
    </div>
  );
}

function ComplexCard({ c, all, onChanged }: { c: Complex; all: Complex[]; onChanged: () => void }) {
  const [renaming, setRenaming] = useState(false);
  const [name, setName] = useState(c.name);
  const a = useAction();
  const others = all.filter((x) => x.id !== c.id);

  return (
    <section className="card">
      <div className="row">
        {renaming ? (
          <>
            <input value={name} onChange={(e) => setName(e.target.value)} style={{ maxWidth: 320 }} aria-label="Название ЖК" />
            <GuardButton busy={a.busy} missing={!name.trim() && "Укажите название"}
              onClick={() => a.run(async () => {
                await api("staff", `/staff/admin/complexes/${c.id}`, { method: "PUT", body: { name } });
                setRenaming(false);
                onChanged();
              })}>
              Сохранить
            </GuardButton>
            <button className="small secondary" onClick={() => { setRenaming(false); setName(c.name); }}>Отмена</button>
          </>
        ) : (
          <>
            <h3 style={{ margin: 0 }} className="spacer">ЖК {c.name}</h3>
            <button className="small secondary" onClick={() => setRenaming(true)}>Переименовать</button>
            {c.houses.length === 0 && (
              <button className="small secondary" disabled={a.busy}
                onClick={() => window.confirm(`Удалить пустой ЖК «${c.name}»?`) &&
                  a.run(async () => { await api("staff", `/staff/admin/complexes/${c.id}`, { method: "DELETE" }); onChanged(); })}>
                Удалить
              </button>
            )}
          </>
        )}
      </div>

      <p style={{ margin: "8px 0" }}>
        Диспетчеры: {c.dispatchers.length ? c.dispatchers.join(", ") : <span className="badge tone-danger">нет — заявки видит только администратор</span>}
        <span className="hint"> · </span>
        Мастеров: {c.workers ? <b>{c.workers}</b> : <span className="badge tone-danger">0 — заявки некому назначить</span>}
      </p>

      {c.houses.length === 0 ? (
        <p className="hint">Домов нет. Перенесите дом из другого ЖК или загрузите реестр с колонкой <code>complex</code>.</p>
      ) : (
        <table>
          <thead><tr><th>Дом</th><th>Помещений</th><th>Перенести в ЖК</th></tr></thead>
          <tbody>
            {c.houses.map((h) => (
              <tr key={h.id}>
                <td>{h.name}</td>
                <td className="num">{h.premises}</td>
                <td>
                  <select value={c.id} disabled={a.busy || !others.length} style={{ width: "auto" }} aria-label={`ЖК дома ${h.name}`}
                    onChange={(e) => {
                      const to = all.find((x) => x.id === Number(e.target.value));
                      if (to && window.confirm(`Перенести «${h.name}» в ЖК «${to.name}»? Его заявки увидят диспетчеры ЖК «${to.name}».`))
                        a.run(async () => { await api("staff", `/staff/admin/houses/${h.id}/complex`, { method: "PUT", body: { complexId: to.id } }); onChanged(); });
                    }}>
                    {all.map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}
                  </select>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {a.error && <p className="error">{a.error}</p>}
    </section>
  );
}
