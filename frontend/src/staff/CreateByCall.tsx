import { useEffect, useMemo, useState } from "react";
import { api, type CatalogNode } from "../lib/api";
import { priorityLabel } from "../lib/i18n";
import { priceLabel } from "../lib/format";
import { GuardButton, useAction } from "../components/common";
import { PremisePicker, type PremiseInfo } from "./PremisePicker";

interface Leaf {
  key: string;
  id: number;
  path: string;
  priority: string;
  node: CatalogNode;
  other: boolean; // "Other" inside a branch: the description is required
}

// leaves lists every concrete problem plus "<branch> › Другое" for each branch.
function leaves(nodes: CatalogNode[], prefix = ""): Leaf[] {
  return nodes.flatMap((n) => {
    const path = prefix ? `${prefix} › ${n.titleRu}` : n.titleRu;
    if (!n.children?.length) return [{ key: `${n.id}`, id: n.id, path, priority: n.priority, node: n, other: false }];
    return [...leaves(n.children, path), { key: `${n.id}:other`, id: n.id, path: `${path} › Другое`, priority: n.priority, node: n, other: true }];
  });
}

// CreateByCall: the dispatcher registers a request from a phone call in under a minute.
export function CreateByCall({ onCreated }: { onCreated: () => void }) {
  const [catalog, setCatalog] = useState<CatalogNode[]>([]);
  const [premise, setPremise] = useState<PremiseInfo | null>(null);
  const [choice, setChoice] = useState("");
  const [description, setDescription] = useState("");
  const [phone, setPhone] = useState("");
  const [priority, setPriority] = useState("");
  const a = useAction();

  useEffect(() => {
    api<CatalogNode[]>("staff", "/catalog").then(setCatalog).catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const options = useMemo(() => leaves(catalog), [catalog]);
  const picked = options.find((o) => o.key === choice);
  const leaf = picked && !picked.other ? picked.node : undefined;
  const needText = (!picked || picked.other) && !description.trim();

  const submit = () =>
    a.run(async () => {
      await api("staff", "/staff/requests", {
        body: { premiseId: premise?.id, catalogNodeId: picked?.id ?? 0, other: !!picked?.other, description, contactPhone: phone, priority },
      });
      onCreated();
    });

  return (
    <div>
      <label>Помещение</label>
      <PremisePicker value={premise} onChange={setPremise} />

      <label>Проблема</label>
      <select value={choice} onChange={(e) => setChoice(e.target.value)}>
        <option value="">— без категории (только описание) —</option>
        {options.map((o) => (
          <option key={o.key} value={o.key}>{o.path}{o.priority !== "normal" ? ` (${priorityLabel[o.priority]?.ru})` : ""}</option>
        ))}
      </select>

      {leaf?.responsibility === "owner" && leaf.priceType !== "free" && (
        <div className="notice">
          Платная услуга: {leaf.serviceTitleRu ?? leaf.titleRu} — <b>{priceLabel(leaf.priceType ?? "estimate", leaf.price, leaf.unit)}</b>.
          Согласуйте цену с жителем по телефону: заявка создаётся с принятой офертой.
        </div>
      )}
      {leaf?.responsibility === "supplier" && (
        <div className="notice">Зона поставщика: {leaf.supplierContactRu}. Заявка сохранится для статистики.</div>
      )}

      <label>Описание со слов жителя</label>
      <textarea value={description} onChange={(e) => setDescription(e.target.value)} />

      <div className="row">
        <div style={{ flex: 1 }}>
          <label>Телефон для связи</label>
          <input value={phone} onChange={(e) => setPhone(e.target.value)} placeholder="+998 90 123-45-67" />
        </div>
        <div style={{ flex: 1 }}>
          <label>Приоритет</label>
          <select value={priority} onChange={(e) => setPriority(e.target.value)}>
            <option value="">По каталогу</option>
            {Object.entries(priorityLabel).map(([k, v]) => <option key={k} value={k}>{v.ru}</option>)}
          </select>
        </div>
      </div>

      {a.error && <p className="error">{a.error}</p>}
      <p className="row">
        <GuardButton busy={a.busy} onClick={submit}
          missing={!premise ? "Выберите помещение" : needText && (picked ? "Опишите проблему со слов жителя" : "Выберите проблему или опишите её")}>
          Создать заявку
        </GuardButton>
      </p>
    </div>
  );
}
