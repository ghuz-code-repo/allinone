import { useCallback, useEffect, useState } from "react";
import { api, type HouseAddress, type HouseInfo, type Media } from "../lib/api";
import { GuardButton, RichText, useAction } from "../components/common";
import { MediaEditor, MediaGallery, uploadQueued } from "../components/Media";

type Form = Omit<HouseInfo, "id" | "houseId" | "updatedAt" | "media">;

const ICONS = ["ℹ️", "📍", "↕️", "🔐", "🚗", "🗑", "📞", "🕘", "📜", "🧯", "💧", "⚡", "🌳", "🏢"];

// Templates: a quick start the admin fills in with the specifics of the house.
const TEMPLATES: (Form & { label: string })[] = [
  { label: "Подъезды и вход", icon: "📍", titleRu: "Подъезды и вход", titleUz: "Podyezdlar va kirish", sort: 10, active: true,
    bodyRu: "- Подъезд 1: квартиры 1–60\n- Подъезд 2: квартиры 61–120\n\nВход во двор — с улицы …", bodyUz: "- 1-podyezd: 1–60 xonadonlar\n- 2-podyezd: 61–120 xonadonlar\n\nHovliga kirish — … ko‘chasidan" },
  { label: "Лифты", icon: "↕️", titleRu: "Лифты", titleUz: "Liftlar", sort: 20, active: true,
    bodyRu: "В каждом подъезде 2 пассажирских лифта и 1 грузовой.\nЗастряли в лифте — нажмите кнопку вызова в кабине или позвоните: +998 …\n\nГрузовой лифт для переезда — по записи у диспетчера.",
    bodyUz: "Har bir podyezdda 2 ta yo‘lovchi va 1 ta yuk lifti bor.\nLiftda qolib ketsangiz — kabinadagi chaqiruv tugmasini bosing yoki qo‘ng‘iroq qiling: +998 …\n\nKo‘chish uchun yuk lifti — dispetcher orqali yoziling." },
  { label: "Охрана и доступ", icon: "🔐", titleRu: "Охрана и доступ", titleUz: "Qo‘riqlash va kirish", sort: 30, active: true,
    bodyRu: "Пост охраны: подъезд 1, круглосуточно, +998 …\nКлюч от домофона и брелок — в офисе УК.", bodyUz: "Qo‘riqlash posti: 1-podyezd, kecha-kunduz, +998 …\nDomofon kaliti va brelok — boshqaruv kompaniyasi ofisida." },
  { label: "Парковка", icon: "🚗", titleRu: "Парковка", titleUz: "Avtoturargoh", sort: 40, active: true,
    bodyRu: "Подземный паркинг — въезд с улицы …\nГостевые места во дворе — до 2 часов.", bodyUz: "Yer osti avtoturargohi — … ko‘chasidan kirish\nHovlidagi mehmonlar uchun joylar — 2 soatgacha." },
  { label: "Вывоз мусора", icon: "🗑", titleRu: "Вывоз мусора", titleUz: "Chiqindilarni olib ketish", sort: 50, active: true,
    bodyRu: "Контейнерная площадка — за домом.\nВывоз: ежедневно в 7:00.\nКрупногабаритный мусор — по субботам.", bodyUz: "Konteyner maydonchasi — uy orqasida.\nOlib ketish: har kuni soat 7:00 da.\nYirik chiqindilar — shanba kunlari." },
  { label: "Правила проживания", icon: "📜", titleRu: "Правила проживания", titleUz: "Yashash qoidalari", sort: 60, active: true,
    bodyRu: "- Шумные работы: будни 9:00–19:00, выходные — нельзя\n- Тишина: с 22:00 до 7:00\n- Ремонт — предупредите УК заранее", bodyUz: "- Shovqinli ishlar: ish kunlari 9:00–19:00, dam olish kunlari — mumkin emas\n- Sokinlik: 22:00 dan 7:00 gacha\n- Ta’mir — boshqaruv kompaniyasini oldindan ogohlantiring" },
  { label: "Полезные телефоны", icon: "📞", titleRu: "Полезные телефоны", titleUz: "Foydali telefonlar", sort: 70, active: true,
    bodyRu: "- Диспетчерская УК: +998 …\n- Охрана: +998 …\n- Пожарная служба: 101\n- Скорая помощь: 103\n- Газовая служба: 104", bodyUz: "- Boshqaruv kompaniyasi dispetcherlik xizmati: +998 …\n- Qo‘riqlash: +998 …\n- Yong‘in xizmati: 101\n- Tez yordam: 103\n- Gaz xizmati: 104" },
  { label: "Офис УК", icon: "🕘", titleRu: "Офис управляющей компании", titleUz: "Boshqaruv kompaniyasi ofisi", sort: 80, active: true,
    bodyRu: "Адрес: …\nЧасы работы: пн–пт 9:00–18:00, сб 10:00–14:00", bodyUz: "Manzil: …\nIsh vaqti: du–ju 9:00–18:00, sh 10:00–14:00" },
];

const empty: Form = { icon: "ℹ️", titleRu: "", titleUz: "", bodyRu: "", bodyUz: "", sort: 100, active: true };

// HouseInfoEditor: the admin writes what residents see in "My house", for each house or for all houses at once.
export function HouseInfoEditor() {
  const [houses, setHouses] = useState<HouseAddress[]>([]);
  const [houseId, setHouseId] = useState(0);
  const [list, setList] = useState<HouseInfo[] | null>(null);
  // key keeps the form mounted when a new section gets its id (queued files must survive that)
  const [editing, setEditingRaw] = useState<{ id: number | null; form: Form; media: Media[]; key: number } | null>(null);
  const setEditing = (e: { id: number | null; form: Form; media?: Media[] } | null) =>
    setEditingRaw(e && { ...e, media: e.media ?? [], key: Date.now() });
  const a = useAction();

  useEffect(() => {
    api<HouseAddress[]>("staff", "/staff/admin/houses").then((h) => {
      setHouses(h ?? []);
      if (h?.length) setHouseId((x) => x || h[0].id);
    }).catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const load = useCallback(() => {
    api<HouseInfo[]>("staff", `/staff/admin/house-info?houseId=${houseId}`).then((l) => setList(l ?? [])).catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [houseId]);
  useEffect(() => { setEditing(null); load(); }, [load]);

  const house = houses.find((h) => h.id === houseId);
  const usedTitles = new Set((list ?? []).map((x) => x.titleRu));

  return (
    <div>
      <p className="hint">
        Жители видят это в приложении: плитка «Мой дом» — адрес и разделы их дома, затем разделы «для всех домов».
        Видят только жители с подтверждённым помещением, поэтому сюда можно писать коды и телефоны сотрудников.
      </p>
      <div className="filters">
        <div style={{ minWidth: 280 }}>
          <label>Дом</label>
          <select value={houseId} onChange={(e) => setHouseId(Number(e.target.value))}>
            {houses.map((h) => <option key={h.id} value={h.id}>{h.name}</option>)}
            <option value={0}>Все дома — общая информация</option>
          </select>
        </div>
      </div>
      {a.error && <p className="error">{a.error}</p>}

      {house && <AddressCard key={house.id} house={house} onSaved={(h) => setHouses(houses.map((x) => (x.id === h.id ? h : x)))} />}

      <div className="row" style={{ margin: "14px 0 8px" }}>
        <h2 className="spacer" style={{ margin: 0 }}>Разделы {houseId ? `· ${house?.name ?? ""}` : "· для всех домов"}</h2>
        <button onClick={() => setEditing({ id: null, form: { ...empty, sort: ((list ?? [])[(list ?? []).length - 1]?.sort ?? 0) + 10 } })}>+ Раздел</button>
      </div>
      <div className="chips" aria-label="Шаблоны">
        <span className="hint" style={{ alignSelf: "center" }}>Шаблоны:</span>
        {TEMPLATES.filter((tp) => !usedTitles.has(tp.titleRu)).map(({ label, ...tp }) => (
          <button key={label} type="button" className="chip" onClick={() => setEditing({ id: null, form: tp })}>{tp.icon} {label}</button>
        ))}
      </div>

      {editing && (
        <SectionForm key={editing.key} initial={editing.form} isNew={editing.id === null}
          id={editing.id ?? 0} initialMedia={editing.media} onMediaChange={load}
          onCancel={() => setEditing(null)}
          onSave={(f, queued, sent) => a.run(async () => {
            let id = editing.id;
            if (id) await api("staff", `/staff/admin/house-info/${id}`, { method: "PUT", body: { ...f, houseId } });
            else {
              id = (await api<{ id: number }>("staff", "/staff/admin/house-info", { body: { ...f, houseId } })).id;
              setEditingRaw({ ...editing, id, form: f }); // a failed upload below must not create the section twice
            }
            if (queued.length) await uploadQueued("house_info", id, queued, sent);
            setEditing(null);
            load();
          })}
          busy={a.busy} />
      )}

      {list?.length === 0 && !editing && <div className="card hint">Разделов пока нет — начните с шаблона или «+ Раздел».</div>}
      {list?.map((s) => (
        <div key={s.id} className={`card house-admin ${s.active ? "" : "off"}`}>
          <div className="row">
            <span className="house-icon">{s.icon}</span>
            <b className="spacer">{s.titleRu}<span className="hint"> · {s.titleUz}</span></b>
            {!s.active && <span className="badge tone-neutral">скрыт</span>}
            <span className="hint">порядок {s.sort}</span>
            <button className="small secondary" onClick={() => setEditing({ id: s.id, form: s, media: s.media })}>Изменить</button>
            <button className="small secondary" disabled={a.busy}
              onClick={() => window.confirm(`Удалить раздел «${s.titleRu}»?`) &&
                a.run(async () => { await api("staff", `/staff/admin/house-info/${s.id}`, { method: "DELETE" }); load(); })}>
              Удалить
            </button>
          </div>
          <RichText text={s.bodyRu} />
          {s.media?.length ? <p className="hint" style={{ margin: "4px 0 0" }}>📎 файлов: {s.media.length}</p> : null}
        </div>
      ))}
    </div>
  );
}

function AddressCard({ house, onSaved }: { house: HouseAddress; onSaved: (h: HouseAddress) => void }) {
  const [f, setF] = useState({ name: house.name, city: house.city ?? "", street: house.street ?? "", building: house.building ?? "" });
  const [ok, setOk] = useState(false);
  const a = useAction();
  const dirty = f.name !== house.name || f.city !== (house.city ?? "") || f.street !== (house.street ?? "") || f.building !== (house.building ?? "");
  return (
    <div className="card">
      <b>Название и адрес дома</b> <span className="hint">— показываются жителям вверху «Мой дом»</span>
      <div style={{ marginTop: 8 }}>
        <label>Название дома</label>
        <input value={f.name} onChange={(e) => { setF({ ...f, name: e.target.value }); setOk(false); }} placeholder="Allinone Residence, 1-uy" />
        <p className="hint" style={{ margin: "4px 0 0" }}>
          Новое название сразу появится в заявках, отчётах и у жителей. В файлах для «Импорта реестра» пишите в колонке house уже его.
        </p>
      </div>
      <div className="row" style={{ marginTop: 8 }}>
        <div style={{ flex: 1 }}><label>Город</label><input value={f.city} onChange={(e) => { setF({ ...f, city: e.target.value }); setOk(false); }} placeholder="Ташкент" /></div>
        <div style={{ flex: 2 }}><label>Улица</label><input value={f.street} onChange={(e) => { setF({ ...f, street: e.target.value }); setOk(false); }} placeholder="ул. Амира Темура" /></div>
        <div style={{ flex: 1 }}><label>Дом</label><input value={f.building} onChange={(e) => { setF({ ...f, building: e.target.value }); setOk(false); }} placeholder="12А" /></div>
      </div>
      {a.error && <p className="error">{a.error}</p>}
      <div className="row" style={{ marginTop: 8 }}>
        <GuardButton className={`small ${dirty ? "" : "secondary"}`} busy={a.busy} missing={!f.name.trim() ? "Укажите название дома" : !dirty && "Нет изменений"}
          onClick={() => a.run(async () => {
            await api("staff", `/staff/admin/houses/${house.id}/address`, { method: "PUT", body: f });
            const name = f.name.trim().replace(/\s+/g, " "); // as the server stores it
            setF({ ...f, name });
            onSaved({ ...house, name, city: f.city || null, street: f.street || null, building: f.building || null });
            setOk(true);
          })}>
          Сохранить
        </GuardButton>
        {ok && !dirty && <span className="success">✓ Сохранено</span>}
      </div>
    </div>
  );
}

function SectionForm({ initial, isNew, id, initialMedia, onMediaChange, onSave, onCancel, busy }: {
  initial: Form; isNew: boolean; id: number; initialMedia: Media[]; onMediaChange: () => void;
  onSave: (f: Form, queued: File[], sent: (f: File) => void) => void; onCancel: () => void; busy: boolean;
}) {
  const [f, setF] = useState<Form>(initial);
  const [media, setMedia] = useState<Media[]>(initialMedia);
  const [queued, setQueued] = useState<File[]>([]);
  const [preview, setPreview] = useState<"" | "ru" | "uz">("");
  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF({ ...f, [k]: v });
  return (
    <div className="panel" style={{ marginBottom: 12 }}>
      <h3 style={{ marginTop: 0 }}>{isNew ? "Новый раздел" : "Раздел"}</h3>
      <label>Значок</label>
      <div className="chips">
        {ICONS.map((i) => (
          <button key={i} type="button" className={`chip ${f.icon === i ? "on" : ""}`} onClick={() => set("icon", i)} aria-pressed={f.icon === i}>{i}</button>
        ))}
      </div>
      <div className="row">
        <div style={{ flex: 1 }}><label>Заголовок (ru)</label><input value={f.titleRu} onChange={(e) => set("titleRu", e.target.value)} /></div>
        <div style={{ flex: 1 }}><label>Sarlavha (uz)</label><input value={f.titleUz} onChange={(e) => set("titleUz", e.target.value)} /></div>
      </div>
      <div className="grid2" style={{ marginBottom: 0 }}>
        <div><label>Текст (ru)</label><textarea rows={8} value={f.bodyRu} onChange={(e) => set("bodyRu", e.target.value)} /></div>
        <div><label>Matn (uz)</label><textarea rows={8} value={f.bodyUz} onChange={(e) => set("bodyUz", e.target.value)} /></div>
      </div>
      <p className="hint">Пустая строка — новый абзац. Строки, начинающиеся с «- », станут списком. Ссылки (https://…) и телефоны (+998 …) будут кликабельными.</p>
      <MediaEditor owner="house_info" ownerId={id} items={media} queued={queued} onQueued={setQueued}
        onChange={(m) => { setMedia(m); onMediaChange(); }} />
      <div className="row">
        <div><label>Порядок</label><input type="number" value={f.sort} style={{ width: 100 }} onChange={(e) => set("sort", Number(e.target.value))} /></div>
        <label className="row nowrap" style={{ alignSelf: "end", marginBottom: 10 }}>
          <input type="checkbox" checked={f.active} onChange={(e) => set("active", e.target.checked)} /> показывать жителям
        </label>
      </div>
      <div className="row" style={{ marginTop: 8 }}>
        <GuardButton busy={busy}
          missing={!f.titleRu.trim() || !f.titleUz.trim() ? "Укажите заголовок на обоих языках" : (!f.bodyRu.trim() || !f.bodyUz.trim()) && "Напишите текст на обоих языках"}
          onClick={() => onSave(f, queued, (sent) => setQueued((q) => q.filter((x) => x !== sent)))}>
          Сохранить
        </GuardButton>
        <button className="secondary" onClick={onCancel}>Отмена</button>
        <span className="spacer" />
        <button className="small secondary" onClick={() => setPreview(preview === "ru" ? "" : "ru")}>Как увидит житель (ru)</button>
        <button className="small secondary" onClick={() => setPreview(preview === "uz" ? "" : "uz")}>(uz)</button>
      </div>
      {preview && (
        <div className="phone-preview">
          <details className="card house-section" open>
            <summary>
              <span className="house-icon">{f.icon}</span>
              <b className="spacer">{preview === "uz" ? f.titleUz : f.titleRu}</b>
            </summary>
            <RichText text={preview === "uz" ? f.bodyUz : f.bodyRu} />
            <MediaGallery area="staff" items={media} lang={preview} />
          </details>
        </div>
      )}
    </div>
  );
}
