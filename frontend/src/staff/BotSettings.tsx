import { useCallback, useEffect, useMemo, useState } from "react";
import { api, type BotText, type Reason, type ReasonKind } from "../lib/api";
import { appTexts } from "../lib/i18n";
import { GuardButton, useAction } from "../components/common";
import { PrivacyEditor } from "./PrivacyEditor";

const KINDS: { kind: ReasonKind; title: string; hint: string; flag?: ["pausesSla" | "reopens", string] }[] = [
  { kind: "cancel", title: "Отмена и отклонение заявки", hint: "Диспетчер отменяет или отклоняет заявку — житель видит выбранную причину." },
  { kind: "pause", title: "Пауза работ", hint: "Исполнитель приостанавливает работу. «Срок стоит» — пока заявка на паузе по этой причине, срок выполнения не идёт (не по вине УК).",
    flag: ["pausesSla", "срок стоит"] },
  { kind: "decline", title: "Отказ исполнителя от заявки", hint: "Исполнитель отказывается от назначенной заявки — заявка возвращается диспетчеру." },
  { kind: "low_rating", title: "Что не так (оценка 1–2)", hint: "Житель поставил низкую оценку. «Вернуть в работу» — заявка открывается снова, иначе жалоба уходит диспетчеру и руководству.",
    flag: ["reopens", "вернуть в работу"] },
];

// BotSettings: reasons offered as one-tap choices, and the texts of the bot and the resident app.
export function BotSettings() {
  const [tab, setTab] = useState<"reasons" | "texts" | "privacy">("reasons");
  return (
    <div>
      <div className="tabs" role="tablist">
        <button role="tab" aria-selected={tab === "reasons"} className={tab === "reasons" ? "on" : ""} onClick={() => setTab("reasons")}>Причины</button>
        <button role="tab" aria-selected={tab === "texts"} className={tab === "texts" ? "on" : ""} onClick={() => setTab("texts")}>Тексты и кнопки</button>
        <button role="tab" aria-selected={tab === "privacy"} className={tab === "privacy" ? "on" : ""} onClick={() => setTab("privacy")}>Политика конфиденциальности</button>
      </div>
      {tab === "reasons" ? <Reasons /> : tab === "texts" ? <Texts /> : <PrivacyEditor />}
    </div>
  );
}

function Reasons() {
  const [list, setList] = useState<Reason[]>([]);
  const a = useAction();
  const load = useCallback(() => {
    api<Reason[]>("staff", "/staff/reasons?all=1").then((l) => setList(l ?? [])).catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(load, [load]);
  return (
    <>
      <p className="hint">Причины — кнопки, которые жители и сотрудники выбирают одним нажатием. Изменения применяются сразу.</p>
      {a.error && <p className="error">{a.error}</p>}
      {KINDS.map((k) => (
        <section key={k.kind} className="card">
          <h3>{k.title}</h3>
          <p className="hint">{k.hint}</p>
          {list.filter((r) => r.kind === k.kind && r.active).map((r) => <ReasonRow key={r.id} r={r} flag={k.flag} onSaved={load} />)}
          {list.some((r) => r.kind === k.kind && !r.active) && (
            <details>
              <summary className="hint">Скрытые ({list.filter((r) => r.kind === k.kind && !r.active).length})</summary>
              {list.filter((r) => r.kind === k.kind && !r.active).map((r) => <ReasonRow key={r.id} r={r} flag={k.flag} onSaved={load} />)}
            </details>
          )}
          <NewReason kind={k.kind} flag={k.flag} onSaved={load} />
        </section>
      ))}
    </>
  );
}

function ReasonRow({ r, flag, onSaved }: { r: Reason; flag?: ["pausesSla" | "reopens", string]; onSaved: () => void }) {
  const [f, setF] = useState(r);
  const a = useAction();
  useEffect(() => setF(r), [r]);
  const dirty = JSON.stringify(f) !== JSON.stringify(r);
  return (
    <div className={`reason-row ${f.active ? "" : "off"}`}>
      <input type="number" value={f.sort} title="Порядок" onChange={(e) => setF({ ...f, sort: Number(e.target.value) })} />
      <input value={f.titleRu} onChange={(e) => setF({ ...f, titleRu: e.target.value })} aria-label="RU" />
      <input value={f.titleUz} onChange={(e) => setF({ ...f, titleUz: e.target.value })} aria-label="UZ" />
      <label className="row nowrap"><input type="checkbox" checked={f.active} onChange={(e) => setF({ ...f, active: e.target.checked })} /> показывать</label>
      {flag && (
        <label className="row nowrap">
          <input type="checkbox" checked={f[flag[0]]} onChange={(e) => setF({ ...f, [flag[0]]: e.target.checked })} /> {flag[1]}
        </label>
      )}
      <GuardButton className={`small ${dirty ? "" : "secondary"}`} busy={a.busy} missing={!dirty && "Нет изменений"}
        onClick={() => a.run(async () => { await api("staff", `/staff/admin/reasons/${r.id}`, { method: "PUT", body: f }); onSaved(); })}>
        Сохранить
      </GuardButton>
      {r.builtin && <span className="hint small-note">встроенная · {r.code}</span>}
      {a.error && <span className="error">{a.error}</span>}
    </div>
  );
}

function NewReason({ kind, flag, onSaved }: { kind: ReasonKind; flag?: ["pausesSla" | "reopens", string]; onSaved: () => void }) {
  const empty = { titleRu: "", titleUz: "", sort: 80, pausesSla: false, reopens: false };
  const [f, setF] = useState(empty);
  const a = useAction();
  return (
    <div className="reason-row new">
      <input type="number" value={f.sort} title="Порядок" onChange={(e) => setF({ ...f, sort: Number(e.target.value) })} />
      <input value={f.titleRu} placeholder="Новая причина по-русски" onChange={(e) => setF({ ...f, titleRu: e.target.value })} />
      <input value={f.titleUz} placeholder="Yangi sabab o‘zbekcha" onChange={(e) => setF({ ...f, titleUz: e.target.value })} />
      <span />
      {flag && (
        <label className="row nowrap">
          <input type="checkbox" checked={f[flag[0]]} onChange={(e) => setF({ ...f, [flag[0]]: e.target.checked })} /> {flag[1]}
        </label>
      )}
      <GuardButton className="small secondary" busy={a.busy}
        missing={!f.titleRu.trim() ? "Напишите причину по-русски" : !f.titleUz.trim() && "Напишите причину по-узбекски"}
        onClick={() => a.run(async () => {
          await api("staff", "/staff/admin/reasons", { body: { ...f, kind, active: true } });
          setF(empty);
          onSaved();
        })}>
        Добавить
      </GuardButton>
      {a.error && <span className="error">{a.error}</span>}
    </div>
  );
}

interface TextItem { key: string; source: "bot" | "app"; group: string; defaultRu: string; defaultUz: string; ru: string; uz: string }

// botGroup sorts bot messages by who reads them.
function botGroup(key: string) {
  if (key.startsWith("btn_")) return "Кнопки";
  if (key.startsWith("staff_")) return "Сотрудникам";
  if (/invalid|failed|not_own|_err/.test(key)) return "Ошибки и отказы";
  return "Жителям";
}

const PAGE = 30;

function Texts() {
  const [items, setItems] = useState<TextItem[] | null>(null);
  const [source, setSource] = useState<"" | "bot" | "app">("");
  const [group, setGroup] = useState("");
  const [q, setQ] = useState("");
  const [onlyChanged, setOnlyChanged] = useState(false);
  const [limit, setLimit] = useState(PAGE);
  const a = useAction();

  const load = useCallback(() => {
    a.run(async () => {
      const [bot, app] = await Promise.all([
        api<BotText[]>("staff", "/staff/admin/texts/bot"),
        fetch("/api/texts").then((r) => r.json() as Promise<Record<string, { uz?: string; ru?: string }>>),
      ]);
      setItems([
        ...bot.map((b) => ({ key: b.key, source: "bot" as const, group: botGroup(b.key), defaultRu: b.defaultRu, defaultUz: b.defaultUz,
          ru: b.ru ?? "", uz: b.uz ?? "" })),
        ...appTexts().map((x) => ({ key: x.key, source: "app" as const, group: "Приложение жителя", defaultRu: x.ru, defaultUz: x.uz,
          ru: app[x.key]?.ru ?? "", uz: app[x.key]?.uz ?? "" })),
      ]);
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(load, [load]);

  const groups = useMemo(() => [...new Set((items ?? []).map((x) => x.group))], [items]);
  const changed = (items ?? []).filter((x) => x.ru || x.uz).length;
  const needle = q.trim().toLowerCase();
  const shown = (items ?? []).filter((x) =>
    (!source || x.source === source) && (!group || x.group === group) && (!onlyChanged || x.ru || x.uz) &&
    (!needle || [x.key, x.defaultRu, x.defaultUz, x.ru, x.uz].some((s) => s.toLowerCase().includes(needle))));

  return (
    <>
      <p className="hint">
        Пустое поле — исходный текст. Подстановки бота (%d — номер, %s — текст) оставьте на месте и в том же порядке: иначе сообщение не сохранится.
        Тексты приложения жителя обновятся при следующем открытии приложения.
      </p>
      <div className="filters">
        <div><label>Поиск</label><input value={q} onChange={(e) => { setQ(e.target.value); setLimit(PAGE); }} placeholder="слово из текста или ключ" /></div>
        <div>
          <label>Где</label>
          <select value={source} onChange={(e) => { setSource(e.target.value as typeof source); setLimit(PAGE); }}>
            <option value="">Бот и приложение</option><option value="bot">Бот</option><option value="app">Приложение жителя</option>
          </select>
        </div>
        <div>
          <label>Раздел</label>
          <select value={group} onChange={(e) => { setGroup(e.target.value); setLimit(PAGE); }}>
            <option value="">Все</option>
            {groups.map((g) => <option key={g}>{g}</option>)}
          </select>
        </div>
        <label className="row nowrap" style={{ color: "inherit", alignSelf: "center" }}>
          <input type="checkbox" checked={onlyChanged} onChange={(e) => setOnlyChanged(e.target.checked)} /> только изменённые ({changed})
        </label>
      </div>
      {a.error && <p className="error">{a.error}</p>}
      {!items && <p className="hint">Загрузка…</p>}
      {items && shown.length === 0 && <p className="hint">Ничего не найдено.</p>}
      {shown.slice(0, limit).map((x) => <TextRow key={`${x.source}:${x.key}`} item={x} onSaved={load} />)}
      {shown.length > limit && <button className="secondary" onClick={() => setLimit(limit + PAGE)}>Показать ещё ({shown.length - limit})</button>}
    </>
  );
}

function TextRow({ item, onSaved }: { item: TextItem; onSaved: () => void }) {
  const [ru, setRu] = useState(item.ru);
  const [uz, setUz] = useState(item.uz);
  const a = useAction();
  useEffect(() => { setRu(item.ru); setUz(item.uz); }, [item]);
  const dirty = ru !== item.ru || uz !== item.uz;
  const save = (r: string, u: string) => a.run(async () => {
    await api("staff", "/staff/admin/texts", { body: { key: `${item.source}:${item.key}`, ru: r, uz: u } });
    onSaved();
  });
  return (
    <div className={`card text-row ${item.ru || item.uz ? "changed" : ""}`}>
      <div className="row">
        <code className="spacer">{item.key}</code>
        <span className="badge tone-neutral">{item.group}</span>
        {(item.ru || item.uz) && <span className="badge tone-info">изменён</span>}
      </div>
      <div className="grid2" style={{ marginBottom: 0 }}>
        <div>
          <label>RU</label>
          <textarea rows={2} value={ru} placeholder={item.defaultRu} onChange={(e) => setRu(e.target.value)} />
          <div className="hint">исходный: {item.defaultRu}</div>
        </div>
        <div>
          <label>UZ</label>
          <textarea rows={2} value={uz} placeholder={item.defaultUz} onChange={(e) => setUz(e.target.value)} />
          <div className="hint">исходный: {item.defaultUz}</div>
        </div>
      </div>
      {a.error && <p className="error">{a.error}</p>}
      <div className="row" style={{ marginTop: 8 }}>
        <GuardButton className={`small ${dirty ? "" : "secondary"}`} busy={a.busy} missing={!dirty && "Нет изменений"} onClick={() => save(ru, uz)}>Сохранить</GuardButton>
        {(item.ru || item.uz) && <button className="small secondary" disabled={a.busy} onClick={() => save("", "")}>Сбросить к исходному</button>}
      </div>
    </div>
  );
}
