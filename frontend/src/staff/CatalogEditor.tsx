import { useCallback, useEffect, useMemo, useState } from "react";
import { api, type CatalogNode, type PriceItem } from "../lib/api";
import { priorityLabel } from "../lib/i18n";
import { priceLabel } from "../lib/format";
import { useAction } from "../components/common";
import { SPECS } from "./StaffAdmin";

const ZONES: Record<string, string> = {
  uk: "УК — общее имущество (бесплатно)",
  owner: "Собственник — внутри квартиры (платно)",
  supplier: "Поставщик — газ, свет, вода (контакты)",
};

type Form = {
  parentId: number | null;
  titleUz: string; titleRu: string;
  hintUz: string; hintRu: string;
  urgentQuestionUz: string; urgentQuestionRu: string;
  emergencyNoticeUz: string; emergencyNoticeRu: string;
  priority: string; slaReactH: string; slaResolveH: string;
  specialization: string; requiresPhoto: boolean;
  responsibility: string; serviceId: number | null;
  supplierContactUz: string; supplierContactRu: string;
  durationMin: number; sort: number; active: boolean;
  dedupeScope: string;
};

const emptyForm = (parentId: number | null): Form => ({
  parentId, titleUz: "", titleRu: "", hintUz: "", hintRu: "", urgentQuestionUz: "", urgentQuestionRu: "",
  emergencyNoticeUz: "", emergencyNoticeRu: "", priority: "normal", slaReactH: "24", slaResolveH: "72",
  specialization: "", requiresPhoto: false, responsibility: "uk", serviceId: null,
  supplierContactUz: "", supplierContactRu: "", durationMin: 60, sort: 0, active: true, dedupeScope: "none",
});

const toForm = (n: CatalogNode): Form => ({
  parentId: n.parentId, titleUz: n.titleUz, titleRu: n.titleRu, hintUz: n.hintUz ?? "", hintRu: n.hintRu ?? "",
  urgentQuestionUz: n.urgentQuestionUz ?? "", urgentQuestionRu: n.urgentQuestionRu ?? "",
  emergencyNoticeUz: n.emergencyNoticeUz ?? "", emergencyNoticeRu: n.emergencyNoticeRu ?? "",
  priority: n.priority, slaReactH: String(n.slaReactMin / 60), slaResolveH: String(n.slaResolveMin / 60),
  specialization: n.specialization ?? "", requiresPhoto: n.requiresPhoto, responsibility: n.responsibility,
  serviceId: n.serviceId, supplierContactUz: n.supplierContactUz ?? "", supplierContactRu: n.supplierContactRu ?? "",
  durationMin: n.durationMin, sort: n.sort, active: n.active, dedupeScope: n.dedupeScope,
});

// CatalogEditor: the admin edits the problem graph without a programmer.
// Changes apply to new requests only: existing requests keep their category and price.
export function CatalogEditor() {
  const [nodes, setNodes] = useState<CatalogNode[]>([]);
  const [prices, setPrices] = useState<PriceItem[]>([]);
  const [editing, setEditing] = useState<{ id: number | null; form: Form } | null>(null);
  const [showDisabled, setShowDisabled] = useState(false);
  const a = useAction();

  const load = useCallback(() => {
    api<CatalogNode[]>("staff", "/staff/admin/catalog").then((n) => setNodes(n ?? [])).catch((e) => a.setError(e.message));
    api<PriceItem[]>("staff", "/staff/admin/prices").then((p) => setPrices(p ?? [])).catch(() => {});
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(load, [load]);

  // depth-first order with nesting level
  const tree = useMemo(() => {
    const kids = new Map<number | null, CatalogNode[]>();
    nodes.forEach((n) => kids.set(n.parentId, [...(kids.get(n.parentId) ?? []), n]));
    const out: { node: CatalogNode; depth: number; leaf: boolean }[] = [];
    const walk = (parent: number | null, depth: number) =>
      (kids.get(parent) ?? []).filter((n) => showDisabled || n.active).forEach((n) => {
        out.push({ node: n, depth, leaf: !kids.has(n.id) });
        walk(n.id, depth + 1);
      });
    walk(null, 0);
    return out;
  }, [nodes, showDisabled]);

  const save = () =>
    a.run(async () => {
      if (!editing) return;
      const f = editing.form;
      const body = {
        ...f,
        slaReactMin: Math.round(Number(f.slaReactH.replace(",", ".")) * 60),
        slaResolveMin: Math.round(Number(f.slaResolveH.replace(",", ".")) * 60),
      };
      if (editing.id) {
        await api("staff", `/staff/admin/catalog/${editing.id}`, { method: "PUT", body });
      } else {
        const r = await api<{ id: number }>("staff", "/staff/admin/catalog", { body });
        setEditing({ id: r.id, form: f });
      }
      load();
    });

  const f = editing?.form;
  const set = <K extends keyof Form>(k: K, v: Form[K]) => editing && setEditing({ ...editing, form: { ...editing.form, [k]: v } });
  const text = (k: keyof Form, label: string, area = false) => (
    <div style={{ flex: 1 }}>
      <label>{label}</label>
      {area ? (
        <textarea value={String(f?.[k] ?? "")} onChange={(e) => set(k, e.target.value as never)} rows={2} />
      ) : (
        <input value={String(f?.[k] ?? "")} onChange={(e) => set(k, e.target.value as never)} />
      )}
    </div>
  );

  return (
    <div className="split">
      <div>
        <p className="hint">
          Дерево вопросов, по которому житель выбирает проблему. Изменения действуют для новых заявок; уже созданные
          сохраняют свою категорию и цену. Отключённый узел скрывается у жителей вместе с веткой.
        </p>
        <p className="row">
          <button className="small" onClick={() => setEditing({ id: null, form: emptyForm(null) })}>+ Корневой раздел</button>
          <label className="row" style={{ color: "inherit" }}>
            <input type="checkbox" checked={showDisabled} onChange={(e) => setShowDisabled(e.target.checked)} />
            Показать отключённые
          </label>
        </p>
        <table>
          <tbody>
            {tree.map(({ node, depth, leaf }) => (
              <tr key={node.id} className={`clickable ${editing?.id === node.id ? "selected" : ""}`}
                style={{ opacity: node.active ? 1 : 0.45 }} onClick={() => setEditing({ id: node.id, form: toForm(node) })}>
                <td style={{ paddingLeft: 8 + depth * 22 }}>
                  {leaf ? "• " : "▸ "}{node.titleRu}
                  <span className="hint"> / {node.titleUz}</span>
                </td>
                <td className="hint" style={{ whiteSpace: "nowrap" }}>
                  {leaf && node.priority !== "normal" && <span className={`badge ${node.priority}`}>{priorityLabel[node.priority]?.ru}</span>}{" "}
                  {node.responsibility === "owner" && <span className="badge">{priceLabel(node.priceType ?? "estimate", node.price, node.unit)}</span>}
                  {node.responsibility === "supplier" && <span className="badge">поставщик</span>}
                  {!node.active && " отключён"}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <div>
        {!f ? (
          <p className="hint">Выберите узел или создайте новый</p>
        ) : (
          <div className="panel">
            <h2>{editing?.id ? `Узел #${editing.id}` : "Новый узел"}</h2>
            {editing?.id && (
              <p><button className="small secondary" onClick={() => setEditing({ id: null, form: emptyForm(editing.id) })}>+ Вложенный узел</button></p>
            )}
            <div className="row">{text("titleRu", "Название (ru)")}{text("titleUz", "Название (uz)")}</div>
            <div className="row">
              <div style={{ flex: 2 }}>
                <label>Родитель</label>
                <select value={f.parentId ?? 0} onChange={(e) => set("parentId", Number(e.target.value) || null)}>
                  <option value={0}>— корень —</option>
                  {tree.filter((t) => t.node.id !== editing?.id).map((t) => (
                    <option key={t.node.id} value={t.node.id}>{"  ".repeat(t.depth)}{t.node.titleRu}</option>
                  ))}
                </select>
              </div>
              <div style={{ flex: 1 }}>
                <label>Порядок</label>
                <input type="number" value={f.sort} onChange={(e) => set("sort", Number(e.target.value))} />
              </div>
            </div>
            <label className="row" style={{ color: "inherit" }}>
              <input type="checkbox" checked={f.active} onChange={(e) => set("active", e.target.checked)} />
              Активен (виден жителям)
            </label>

            <h3>Для конечной проблемы</h3>
            <div className="row">
              <div style={{ flex: 1 }}>
                <label>Приоритет</label>
                <select value={f.priority} onChange={(e) => set("priority", e.target.value)}>
                  {Object.entries(priorityLabel).map(([k, v]) => <option key={k} value={k}>{v.ru}</option>)}
                </select>
              </div>
              {text("slaReactH", "Реакция, ч")}
              {text("slaResolveH", "Выполнение, ч")}
            </div>
            <div className="row">
              <div style={{ flex: 1 }}>
                <label>Специализация</label>
                <select value={f.specialization} onChange={(e) => set("specialization", e.target.value)}>
                  {Object.entries(SPECS).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
                </select>
              </div>
              <div style={{ flex: 1 }}>
                <label>Норматив, мин</label>
                <input type="number" value={f.durationMin} onChange={(e) => set("durationMin", Number(e.target.value))} />
              </div>
            </div>
            <label className="row" style={{ color: "inherit" }}>
              <input type="checkbox" checked={f.requiresPhoto} onChange={(e) => set("requiresPhoto", e.target.checked)} />
              Фото от жителя обязательно
            </label>

            <label>Общая проблема: показывать жителям уже открытые заявки соседей (вместо дублей)</label>
            <select value={f.dedupeScope} onChange={(e) => set("dedupeScope", e.target.value)}>
              <option value="none">Нет — проблема внутри квартиры</option>
              <option value="entrance">Да, в том же подъезде (лифт, свет в подъезде)</option>
              <option value="house">Да, во всём доме (двор, шлагбаум, мусор)</option>
            </select>

            <label>Зона ответственности</label>
            <select value={f.responsibility} onChange={(e) => set("responsibility", e.target.value)}>
              {Object.entries(ZONES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
            </select>
            {f.responsibility === "owner" && (
              <>
                <label>Услуга из прайса</label>
                <select value={f.serviceId ?? 0} onChange={(e) => set("serviceId", Number(e.target.value) || null)}>
                  <option value={0}>— без прайса: цена по смете мастера —</option>
                  {prices.filter((p) => p.active || p.id === f.serviceId).map((p) => (
                    <option key={p.id} value={p.id}>{p.titleRu} — {priceLabel(p.priceType, p.price, p.unit)}</option>
                  ))}
                </select>
              </>
            )}
            {f.responsibility === "supplier" && (
              <div className="row">{text("supplierContactRu", "Куда обращаться (ru)", true)}{text("supplierContactUz", "Куда обращаться (uz)", true)}</div>
            )}

            <div className="row">{text("hintRu", "Подсказка «сделайте сами» (ru)", true)}{text("hintUz", "Подсказка (uz)", true)}</div>
            <div className="row">{text("urgentQuestionRu", "Вопрос «да» = авария (ru)")}{text("urgentQuestionUz", "Вопрос (uz)")}</div>
            <div className="row">{text("emergencyNoticeRu", "Предупреждение перед заявкой (ru)", true)}{text("emergencyNoticeUz", "Предупреждение (uz)", true)}</div>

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
