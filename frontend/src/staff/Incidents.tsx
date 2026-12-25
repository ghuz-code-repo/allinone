import { useCallback, useEffect, useState } from "react";
import { api, type CatalogNode, type FAQItem, type House, type Incident } from "../lib/api";
import { fmtDateFull, fmtDateTime } from "../lib/format";
import { GuardButton, useAction } from "../components/common";
import { MediaEditor, uploadQueued } from "../components/Media";

const scopeLabel = (i: Incident) =>
  i.houseName ? `${i.houseName}${i.entrance ? `, подъезд ${i.entrance}` : ""}` : i.complexName ? `весь ЖК ${i.complexName}` : "все дома всех ЖК";

// Incidents: outages and announcements for a house or an entrance. Residents of the scope see them
// before creating a request, can ask to be notified, and receive a broadcast in their language.
export function Incidents({ admin }: { admin: boolean }) {
  const [list, setList] = useState<Incident[]>([]);
  const [showResolved, setShowResolved] = useState(false);
  const [creating, setCreating] = useState(false);
  const a = useAction();
  const load = useCallback(() => {
    api<Incident[]>("staff", `/staff/incidents${showResolved ? "?all=1" : ""}`).then((l) => setList(l ?? [])).catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [showResolved]);
  useEffect(load, [load]);

  return (
    <div className="split">
      <div>
        <p className="row">
          <button className="small" onClick={() => setCreating(true)}>+ Инцидент или объявление</button>
          <label className="row" style={{ color: "inherit" }}>
            <input type="checkbox" checked={showResolved} onChange={(e) => setShowResolved(e.target.checked)} />
            Показать закрытые за 30 дней
          </label>
        </p>
        {a.error && <p className="error">{a.error}</p>}
        {list.length === 0 && <p className="hint">Активных инцидентов и объявлений нет</p>}
        {list.map((i) => <IncidentCard key={i.id} i={i} onChanged={load} />)}
      </div>
      <div>{creating && <IncidentForm admin={admin} onDone={() => { setCreating(false); load(); }} onCancel={() => setCreating(false)} />}</div>
    </div>
  );
}

function IncidentCard({ i, onChanged }: { i: Incident; onChanged: () => void }) {
  const [resolving, setResolving] = useState(false);
  const [res, setRes] = useState({ resolutionRu: "", resolutionUz: "" });
  const a = useAction();
  return (
    <div className="card" style={{ opacity: i.status === "active" ? 1 : 0.6 }}>
      <div className="row">
        <b className="spacer">{i.kind === "incident" ? "⚠️" : "📢"} #{i.id} {i.titleRu}</b>
        <span className="badge">{i.status === "active" ? "активен" : "закрыт"}</span>
      </div>
      <div className="hint">{i.titleUz}</div>
      {i.bodyRu && <p>{i.bodyRu}</p>}
      <div className="hint">
        {scopeLabel(i)}{i.categoryRu ? ` · проблема: ${i.categoryRu}` : ""} · создан {fmtDateTime(i.createdAt)}
        {i.endsAt ? ` · до ${fmtDateFull(i.endsAt)}` : ""}
      </div>
      <div className="hint">
        Заявок привязано: {i.requests} · ждут сообщения: {i.followers} · {i.notified ? "рассылка отправлена" : "без рассылки"}
      </div>
      {i.status === "resolved" && <p>Устранено {fmtDateTime(i.resolvedAt)}{i.resolutionRu ? `: ${i.resolutionRu}` : ""}</p>}
      {i.status === "active" && !resolving && (
        <p><button className="small" onClick={() => setResolving(true)}>{i.kind === "incident" ? "Устранено" : "Снять объявление"}</button></p>
      )}
      {resolving && (
        <div>
          <label>Что сделано (ru), увидят жители</label>
          <input value={res.resolutionRu} onChange={(e) => setRes({ ...res, resolutionRu: e.target.value })} placeholder="Водоснабжение восстановлено" />
          <label>Что сделано (uz)</label>
          <input value={res.resolutionUz} onChange={(e) => setRes({ ...res, resolutionUz: e.target.value })} placeholder="Suv ta’minoti tiklandi" />
          <p className="hint">Привязанные открытые заявки закроются; их авторы, подписавшиеся жители{i.notified ? " и все жители зоны" : ""} получат сообщение.</p>
          <p className="row">
            <button disabled={a.busy} onClick={() => a.run(async () => { await api("staff", `/staff/incidents/${i.id}/resolve`, { body: res }); onChanged(); })}>
              Подтвердить
            </button>
            <button className="secondary" onClick={() => setResolving(false)}>Отмена</button>
          </p>
        </div>
      )}
      {a.error && <p className="error">{a.error}</p>}
    </div>
  );
}

function leafOptions(nodes: CatalogNode[], prefix = ""): { id: number; path: string }[] {
  return nodes.flatMap((n) => {
    const path = prefix ? `${prefix} › ${n.titleRu}` : n.titleRu;
    return [{ id: n.id, path }, ...leafOptions(n.children ?? [], path)];
  });
}

function IncidentForm({ admin, onDone, onCancel }: { admin: boolean; onDone: () => void; onCancel: () => void }) {
  const [houses, setHouses] = useState<House[]>([]);
  const [catalog, setCatalog] = useState<CatalogNode[]>([]);
  // where: "" — every house of every complex (administrator), "c:ID" — a whole complex, "h:ID" — one house
  const [where, setWhere] = useState("");
  const [f, setF] = useState({
    kind: "incident", entrance: "", catalogNodeId: 0, titleRu: "", titleUz: "", bodyRu: "", bodyUz: "", endsAt: "", notify: true,
  });
  const a = useAction();
  useEffect(() => {
    api<House[]>("staff", "/staff/houses").then((h) => {
      setHouses(h ?? []);
      if (!admin && h?.length) setWhere(`c:${h[0].complexId}`); // a dispatcher writes to their own complex
    }).catch(() => {});
    api<CatalogNode[]>("staff", "/catalog").then((c) => setCatalog(c ?? [])).catch(() => {});
  }, [admin]);
  const complexes = [...new Map(houses.map((h) => [h.complexId, h.complexName])).entries()];
  const houseId = where.startsWith("h:") ? Number(where.slice(2)) : 0;
  const complexId = where.startsWith("c:") ? Number(where.slice(2)) : 0;
  const house = houses.find((h) => h.id === houseId);
  const set = (k: keyof typeof f, v: string | number | boolean) => setF({ ...f, [k]: v });

  return (
    <div className="panel">
      <h2>Новое событие</h2>
      <div className="row">
        <label className="row" style={{ color: "inherit" }}>
          <input type="radio" checked={f.kind === "incident"} onChange={() => set("kind", "incident")} style={{ width: "auto" }} />
          Инцидент / отключение
        </label>
        <label className="row" style={{ color: "inherit" }}>
          <input type="radio" checked={f.kind === "announcement"} onChange={() => set("kind", "announcement")} style={{ width: "auto" }} />
          Объявление
        </label>
      </div>
      <div className="row">
        <div style={{ flex: 2 }}>
          <label>Кому: ЖК или дом</label>
          <select value={where} onChange={(e) => { setWhere(e.target.value); setF({ ...f, entrance: "" }); }}>
            {admin && <option value="">Все дома всех ЖК</option>}
            {complexes.map(([id, name]) => (
              <optgroup key={id} label={`ЖК ${name}`}>
                <option value={`c:${id}`}>Весь ЖК {name}</option>
                {houses.filter((h) => h.complexId === id).map((h) => <option key={h.id} value={`h:${h.id}`}>{h.name}</option>)}
              </optgroup>
            ))}
          </select>
        </div>
        <div style={{ flex: 1 }}>
          <label>Подъезд</label>
          <select value={f.entrance} disabled={!house} onChange={(e) => set("entrance", e.target.value)}>
            <option value="">весь дом</option>
            {house?.entrances.map((en) => <option key={en} value={en}>{en}</option>)}
          </select>
        </div>
      </div>
      {f.kind === "incident" && (
        <>
          <label>Проблема из каталога — жители, выбравшие её, увидят инцидент вместо новой заявки</label>
          <select value={f.catalogNodeId} onChange={(e) => set("catalogNodeId", Number(e.target.value))}>
            <option value={0}>— не связывать —</option>
            {leafOptions(catalog).map((o) => <option key={o.id} value={o.id}>{o.path}</option>)}
          </select>
        </>
      )}
      <label>Заголовок (ru)</label>
      <input value={f.titleRu} onChange={(e) => set("titleRu", e.target.value)} placeholder="Отключена холодная вода в подъезде 1" />
      <label>Заголовок (uz)</label>
      <input value={f.titleUz} onChange={(e) => set("titleUz", e.target.value)} placeholder="1-podyezdda sovuq suv o‘chirilgan" />
      <label>Подробности (ru)</label>
      <textarea value={f.bodyRu} onChange={(e) => set("bodyRu", e.target.value)} rows={2} />
      <label>Подробности (uz)</label>
      <textarea value={f.bodyUz} onChange={(e) => set("bodyUz", e.target.value)} rows={2} />
      <label>Ожидаемое окончание</label>
      <input type="datetime-local" value={f.endsAt} onChange={(e) => set("endsAt", e.target.value)} />
      <label className="row" style={{ color: "inherit" }}>
        <input type="checkbox" checked={f.notify} onChange={(e) => set("notify", e.target.checked)} />
        Разослать жителям зоны в Telegram (каждому на его языке)
      </label>
      {a.error && <p className="error">{a.error}</p>}
      <p className="row">
        <GuardButton busy={a.busy} missing={(!f.titleRu.trim() || !f.titleUz.trim()) && "Укажите заголовок на русском и узбекском"}
          onClick={() => a.run(async () => {
            await api("staff", "/staff/incidents", {
              body: {
                ...f,
                houseId: houseId || null,
                complexId: complexId || null,
                catalogNodeId: f.kind === "incident" && f.catalogNodeId ? f.catalogNodeId : null,
                endsAt: f.endsAt ? `${f.endsAt}:00+05:00` : null,
              },
            });
            onDone();
          })}>
          Опубликовать
        </GuardButton>
        <button className="secondary" onClick={onCancel}>Отмена</button>
      </p>
    </div>
  );
}

// FAQEditor: questions and answers shown to residents in the Mini App.
export function FAQEditor() {
  const [list, setList] = useState<FAQItem[]>([]);
  const [editing, setEditingRaw] = useState<FAQItem | null>(null);
  const [queued, setQueued] = useState<File[]>([]);
  const setEditing = (q: FAQItem | null) => { setEditingRaw(q); setQueued([]); };
  const a = useAction();
  const load = useCallback(() => {
    api<FAQItem[]>("staff", "/staff/admin/faq").then((l) => setList(l ?? [])).catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(load, [load]);
  const empty: FAQItem = { id: 0, questionUz: "", questionRu: "", answerUz: "", answerRu: "", sort: (list.length + 1) * 10, active: true, media: [] };
  const set = (k: keyof FAQItem, v: string | number | boolean) => editing && setEditingRaw({ ...editing, [k]: v });
  return (
    <div className="split">
      <div>
        <p className="hint">Ответы на частые вопросы жителей — раздел «Частые вопросы» в Mini App. Снимают часть звонков диспетчеру.</p>
        <p><button className="small" onClick={() => setEditing(empty)}>+ Вопрос</button></p>
        <table>
          <tbody>
            {list.map((q) => (
              <tr key={q.id} className={`clickable ${editing?.id === q.id ? "selected" : ""}`} style={{ opacity: q.active ? 1 : 0.45 }}
                onClick={() => setEditing(q)}>
                <td>{q.questionRu}{q.media?.length ? <span className="hint"> · 📎 {q.media.length}</span> : null}<div className="hint">{q.questionUz}</div></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div>
        {editing && (
          <div className="panel">
            <h2>{editing.id ? "Вопрос" : "Новый вопрос"}</h2>
            <label>Вопрос (ru)</label><input value={editing.questionRu} onChange={(e) => set("questionRu", e.target.value)} />
            <label>Ответ (ru)</label><textarea value={editing.answerRu} onChange={(e) => set("answerRu", e.target.value)} rows={4} />
            <label>Вопрос (uz)</label><input value={editing.questionUz} onChange={(e) => set("questionUz", e.target.value)} />
            <label>Ответ (uz)</label><textarea value={editing.answerUz} onChange={(e) => set("answerUz", e.target.value)} rows={4} />
            <div className="row">
              <div style={{ flex: 1 }}><label>Порядок</label><input type="number" value={editing.sort} onChange={(e) => set("sort", Number(e.target.value))} /></div>
              <label className="row" style={{ color: "inherit", flex: 1 }}>
                <input type="checkbox" checked={editing.active} onChange={(e) => set("active", e.target.checked)} /> Показывать
              </label>
            </div>
            <MediaEditor owner="faq" ownerId={editing.id} items={editing.media ?? []} queued={queued} onQueued={setQueued}
              onChange={(media) => {
                setEditingRaw({ ...editing, media });
                setList(list.map((x) => (x.id === editing.id ? { ...x, media } : x)));
              }} />
            {a.error && <p className="error">{a.error}</p>}
            <p className="row">
              <button disabled={a.busy} onClick={() => a.run(async () => {
                let id = editing.id;
                if (id) await api("staff", `/staff/admin/faq/${id}`, { method: "PUT", body: editing });
                else {
                  id = (await api<{ id: number }>("staff", "/staff/admin/faq", { body: editing })).id;
                  setEditingRaw({ ...editing, id }); // a failed upload below must not create the question twice
                }
                if (queued.length) await uploadQueued("faq", id, queued, (f) => setQueued((q) => q.filter((x) => x !== f)));
                setEditing(null);
                load();
              })}>Сохранить</button>
              <button className="secondary" onClick={() => setEditing(null)}>Закрыть</button>
            </p>
          </div>
        )}
      </div>
    </div>
  );
}
