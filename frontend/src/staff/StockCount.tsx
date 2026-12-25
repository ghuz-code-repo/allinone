import { useEffect, useMemo, useState } from "react";
import { api, type Complex, type Holding, type Material, type ScanResult, type Staff } from "../lib/api";
import { GuardButton, useAction, useLatest } from "../components/common";
import { Scanner } from "../components/Scanner";
import { fmtQty, materialText, num } from "./Inventory";

interface Result {
  regrades: { fromId: number; toId: number; qty: number }[];
  adjusts: { materialId: number; book: number; fact: number; diff: number }[];
  matched: number;
  docs: { id: number; number: string }[];
}

// StockCount: type or scan what is really on the shelf. A shortage of one maker covered by a surplus of another
// becomes a regrade; only the rest is a real shortage or surplus.
export function StockCount({ workers, complexes, materials, onChanged }: { workers: Staff[]; complexes: Complex[]; materials: Material[]; onChanged: () => void }) {
  const [place, setPlace] = useState("0"); // "N" — a warehouse, "w:N" — a worker's hands
  const [hands, setHands] = useState<Holding[]>([]);
  const [fact, setFact] = useState<Record<number, string>>({});
  const [comment, setComment] = useState("");
  const [preview, setPreview] = useState<Result | null>(null);
  const [scanning, setScanning] = useState(false);
  const [note, setNote] = useState("");
  const a = useAction();
  const holderId = place.startsWith("w:") ? Number(place.slice(2)) : 0;
  const complexId = holderId ? 0 : Number(place);
  const latest = useLatest();
  useEffect(() => {
    const fresh = latest();
    if (holderId) api<Holding[]>("staff", `/staff/inventory/holdings?staffId=${holderId}`).then((l) => { if (fresh()) setHands(l ?? []); }).catch(() => {});
  }, [holderId, materials, latest]);

  const book = (m: Material) => holderId ? hands.find((h) => h.materialId === m.id)?.qty ?? 0
    : complexId ? m.complexes.find((c) => c.complexId === complexId)?.qty ?? 0 : m.warehouseQty;
  const byId = new Map(materials.map((m) => [m.id, m]));
  const rows = useMemo(() => {
    const here = materials.filter((m) => m.active && (book(m) !== 0 || fact[m.id] !== undefined));
    const groups = new Set(here.map((m) => m.groupId).filter(Boolean));
    // makers of the same goods stand together: that is where a mix-up happens
    return materials.filter((m) => m.active && (here.includes(m) || (m.groupId && groups.has(m.groupId))))
      .sort((x, y) => (x.groupName ?? x.nameRu).localeCompare(y.groupName ?? y.nameRu, "ru") || x.brand.localeCompare(y.brand));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [materials, hands, place, fact]);
  const others = materials.filter((m) => m.active && !rows.includes(m));

  const reset = (p: string) => { setPlace(p); setHands([]); setFact({}); setPreview(null); };
  const setQty = (id: number, v: string) => { setFact((x) => ({ ...x, [id]: v })); setPreview(null); };
  const onCode = (code: string) => a.run(async () => {
    const r = await api<ScanResult>("staff", "/staff/scan", { body: { code } });
    if (!r.material) {
      setNote(r.tool ? `Это инструмент: ${r.tool.invNumber} · ${r.tool.name}` : `Код ${r.code} не опознан — сохранён, привяжите его во вкладке «Коды и QR».`);
      return;
    }
    const id = r.material.id;
    setFact((x) => ({ ...x, [id]: fmtQty(num(x[id] ?? "0") + 1) }));
    setPreview(null);
    setNote(`✓ ${materialText(r.material)} +1`);
  });
  const lines = Object.entries(fact).filter(([, v]) => v.trim() !== "").map(([id, v]) => ({ materialId: Number(id), qty: num(v) }));
  const send = (apply: boolean) => a.run(async () => {
    const r = await api<Result>("staff", "/staff/inventory/count", { body: { complexId, holderId, lines, comment, apply } });
    setPreview(r);
    if (apply) {
      setFact({});
      onChanged();
    }
  });
  const name = (id: number) => (byId.has(id) ? materialText(byId.get(id)!) : `#${id}`);

  return (
    <div>
      <p className="hint">
        Введите, сколько есть на самом деле, — руками или сканером (каждый скан добавляет одну штуку). Пустые строки не считаются.
        Если одной фирмы не хватает, а другой такой же лишний, система оформит пересорт, а не недостачу.
      </p>
      <div className="filters">
        <div style={{ minWidth: 240 }}>
          <label>Что считаем</label>
          <select value={place} onChange={(e) => reset(e.target.value)}>
            <option value="0">Общий склад</option>
            {complexes.map((c) => <option key={c.id} value={c.id}>Склад ЖК {c.name}</option>)}
            <optgroup label="На руках у мастера">{workers.map((w) => <option key={w.id} value={`w:${w.id}`}>{w.fullName}</option>)}</optgroup>
          </select>
        </div>
        {!scanning && <button className="secondary" onClick={() => setScanning(true)}>▦ Считать сканером</button>}
      </div>
      {scanning && <Scanner busy={a.busy} onCode={onCode} onClose={() => { setScanning(false); setNote(""); }} />}
      {note && <p className="notice">{note}</p>}
      <table>
        <thead><tr><th>Товар</th><th className="num">По учёту</th><th style={{ width: 130 }}>По факту</th><th>Разница</th></tr></thead>
        <tbody>
          {rows.map((m) => {
            const v = fact[m.id];
            const diff = v !== undefined && v.trim() !== "" ? num(v) - book(m) : null;
            return (
              <tr key={m.id}>
                <td>{materialText(m)}{m.groupName && <div className="group-tag">аналоги: {m.groupName}</div>}</td>
                <td className="num">{fmtQty(book(m))} {m.unit}</td>
                <td><input value={v ?? ""} inputMode="decimal" aria-label={`Факт: ${materialText(m)}`} onChange={(e) => setQty(m.id, e.target.value)} /></td>
                <td>{diff == null ? "" : diff === 0 ? <span className="success">сходится</span> : <span className={diff < 0 ? "error" : ""}>{diff > 0 ? "+" : ""}{fmtQty(diff)}</span>}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
      {others.length > 0 && (
        <p>
          <select value={0} aria-label="Добавить товар" onChange={(e) => setQty(Number(e.target.value), "")}>
            <option value={0}>+ товар, которого по учёту здесь нет…</option>
            {others.map((m) => <option key={m.id} value={m.id}>{materialText(m)}</option>)}
          </select>
        </p>
      )}
      <label>Комментарий</label>
      <input value={comment} onChange={(e) => setComment(e.target.value)} placeholder="Например: инвентаризация за декабрь" />
      {a.error && <p className="error">{a.error}</p>}
      <p><GuardButton className="secondary" busy={a.busy} missing={!lines.length && "Введите хотя бы одно количество"} onClick={() => send(false)}>Проверить</GuardButton></p>
      {preview && (
        <div className="card">
          {preview.docs.length > 0 && <p className="success">✓ Проведено: {preview.docs.map((d) => d.number).join(", ")}. Документы — во вкладке «Накладные».</p>}
          <p>Сходится: <b>{preview.matched}</b></p>
          {preview.regrades.length > 0 && (
            <>
              <b>Пересорт</b>
              <ul>{preview.regrades.map((r, i) => <li key={i}>{name(r.fromId)} → {name(r.toId)}: {fmtQty(r.qty)}</li>)}</ul>
            </>
          )}
          {preview.adjusts.length > 0 && (
            <>
              <b>Недостача и излишек</b>
              <ul>{preview.adjusts.map((r) => <li key={r.materialId} className={r.diff < 0 ? "error" : ""}>{name(r.materialId)}: {r.diff > 0 ? "+" : ""}{fmtQty(r.diff)}</li>)}</ul>
            </>
          )}
          {!preview.regrades.length && !preview.adjusts.length && <p>Расхождений нет.</p>}
          {preview.docs.length === 0 && (preview.regrades.length > 0 || preview.adjusts.length > 0) && (
            <button disabled={a.busy} onClick={() => send(true)}>Провести и исправить остатки</button>
          )}
        </div>
      )}
    </div>
  );
}
