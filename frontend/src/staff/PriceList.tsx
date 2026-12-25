import { useCallback, useEffect, useState } from "react";
import { api, type PriceItem } from "../lib/api";
import { priceLabel } from "../lib/format";
import { useAction } from "../components/common";

const PRICE_TYPES: Record<string, string> = {
  fixed: "Фиксированная", from: "«От» (итог по смете)", per_unit: "За единицу", free: "Бесплатно",
};

type Form = Omit<PriceItem, "id" | "ikpu" | "price"> & { ikpu: string; price: string };

const empty: Form = {
  titleUz: "", titleRu: "", category: "", categoryUz: "", priceType: "fixed", price: "", unit: "шт", ikpu: "", vatPercent: 0, durationMin: 60, active: true,
};

// PriceList: paid services. A request keeps the price agreed with the resident, so edits do not change open requests.
export function PriceList() {
  const [list, setList] = useState<PriceItem[]>([]);
  const [editing, setEditing] = useState<{ id: number | null; form: Form } | null>(null);
  const a = useAction();

  const load = useCallback(() => {
    api<PriceItem[]>("staff", "/staff/admin/prices").then((l) => setList(l ?? [])).catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(load, [load]);

  const f = editing?.form;
  const set = <K extends keyof Form>(k: K, v: Form[K]) => editing && setEditing({ ...editing, form: { ...editing.form, [k]: v } });

  const save = () =>
    a.run(async () => {
      if (!editing) return;
      const body = { ...editing.form, price: Number(editing.form.price.replace(/[^0-9]/g, "")) || 0 };
      if (editing.id) await api("staff", `/staff/admin/prices/${editing.id}`, { method: "PUT", body });
      else await api("staff", "/staff/admin/prices", { body });
      setEditing(null);
      load();
    });

  return (
    <div className="split">
      <div>
        <p className="hint">
          Цены в сумах. Код ИКПУ (MXIK, 17 цифр) нужен для фискального чека — возьмите его на tasnif.soliq.uz.
          Новая цена действует для новых заявок; уже согласованные заявки сохраняют свою цену.
        </p>
        <p><button className="small" onClick={() => setEditing({ id: null, form: empty })}>+ Услуга</button></p>
        <table>
          <thead><tr><th>Услуга</th><th>Категория</th><th>Цена</th><th>ИКПУ</th><th>НДС</th></tr></thead>
          <tbody>
            {list.map((p) => (
              <tr key={p.id} className={`clickable ${editing?.id === p.id ? "selected" : ""}`} style={{ opacity: p.active ? 1 : 0.45 }}
                onClick={() => setEditing({ id: p.id, form: { ...p, ikpu: p.ikpu ?? "", price: String(p.price) } })}>
                <td>{p.titleRu}<div className="hint">{p.titleUz}</div></td>
                <td>{p.category}</td>
                <td style={{ whiteSpace: "nowrap" }}>{priceLabel(p.priceType, p.price, p.unit)}</td>
                <td className="hint">{p.ikpu ?? "—"}</td>
                <td>{p.vatPercent}%</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div>
        {f && (
          <div className="panel">
            <h2>{editing?.id ? "Услуга" : "Новая услуга"}</h2>
            <label>Название (ru)</label><input value={f.titleRu} onChange={(e) => set("titleRu", e.target.value)} />
            <label>Название (uz)</label><input value={f.titleUz} onChange={(e) => set("titleUz", e.target.value)} />
            <div className="row">
              <div style={{ flex: 1 }}><label>Категория (ru)</label><input value={f.category} onChange={(e) => set("category", e.target.value)} /></div>
              <div style={{ flex: 1 }}><label>Категория (uz)</label><input value={f.categoryUz} onChange={(e) => set("categoryUz", e.target.value)} /></div>
            </div>
            <p className="hint">Активные услуги видны жителям в разделе «Прайс на услуги» в Telegram, с кнопкой «Заказать».</p>
            <div className="row">
              <div style={{ flex: 1 }}>
                <label>Тип цены</label>
                <select value={f.priceType} onChange={(e) => set("priceType", e.target.value as Form["priceType"])}>
                  {Object.entries(PRICE_TYPES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
                </select>
              </div>
              <div style={{ flex: 1 }}>
                <label>Цена, сум</label>
                <input value={f.price} disabled={f.priceType === "free"} inputMode="numeric"
                  onChange={(e) => set("price", e.target.value.replace(/[^0-9]/g, ""))} />
              </div>
              <div style={{ flex: 1 }}>
                <label>Единица</label><input value={f.unit} onChange={(e) => set("unit", e.target.value)} />
              </div>
            </div>
            <div className="row">
              <div style={{ flex: 2 }}>
                <label>Код ИКПУ (MXIK)</label>
                <input value={f.ikpu} onChange={(e) => set("ikpu", e.target.value.replace(/[^0-9]/g, ""))} placeholder="17 цифр" />
              </div>
              <div style={{ flex: 1 }}>
                <label>НДС</label>
                <select value={f.vatPercent} onChange={(e) => set("vatPercent", Number(e.target.value))}>
                  <option value={0}>без НДС</option><option value={12}>12%</option>
                </select>
              </div>
              <div style={{ flex: 1 }}>
                <label>Норматив, мин</label>
                <input type="number" value={f.durationMin} onChange={(e) => set("durationMin", Number(e.target.value))} />
              </div>
            </div>
            <label className="row" style={{ color: "inherit" }}>
              <input type="checkbox" checked={f.active} onChange={(e) => set("active", e.target.checked)} />
              Действует
            </label>
            {a.error && <p className="error">{a.error}</p>}
            <p className="row">
              <button disabled={a.busy} onClick={save}>Сохранить</button>
              <button className="secondary" onClick={() => setEditing(null)}>Закрыть</button>
            </p>
          </div>
        )}
      </div>
    </div>
  );
}
