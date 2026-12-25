import { useEffect, useState } from "react";
import { api } from "../lib/api";
import { premiseLabel } from "../lib/format";
import { useLatest } from "../components/common";

export interface PremiseInfo {
  id: number;
  house: string;
  number: string;
  kind: string;
  entrance: string | null;
  floor: number | null;
  area: number | null;
  accounts: string | null;
  cadastre: string | null;
  owners: string | null;
}

export const premiseText = (p: PremiseInfo) => premiseLabel({ houseName: p.house, premiseNumber: p.number, premiseKind: p.kind });

// PremisePicker searches premises by cadastral number, account number, phone, owner name or apartment number.
export function PremisePicker({ value, onChange, inputId, autoFocus = true }: {
  value: PremiseInfo | null;
  onChange: (p: PremiseInfo | null) => void;
  inputId?: string;
  autoFocus?: boolean;
}) {
  const [q, setQ] = useState("");
  const [results, setResults] = useState<PremiseInfo[]>([]);

  const latest = useLatest();

  useEffect(() => {
    const fresh = latest(); // a new letter also cancels the search still on its way
    if (q.trim().length < 1) {
      setResults([]);
      return;
    }
    const timer = setTimeout(() => {
      api<PremiseInfo[]>("staff", `/staff/premises?q=${encodeURIComponent(q.trim())}`).then((l) => fresh() && setResults(l)).catch(() => fresh() && setResults([]));
    }, 300);
    return () => clearTimeout(timer);
  }, [q, latest]);

  if (value)
    return (
      <div className="card row">
        <div className="spacer">
          <b>{premiseText(value)}</b>
          <div className="hint">кадастр: {value.cadastre ?? "—"} · ЛС: {value.accounts ?? "—"} · собственники: {value.owners ?? "—"}</div>
        </div>
        <button className="small secondary" onClick={() => onChange(null)}>Изменить</button>
      </div>
    );

  return (
    <div>
      <input id={inputId} placeholder="Кадастровый номер, ЛС, телефон, ФИО собственника или номер квартиры" value={q}
        onChange={(e) => setQ(e.target.value)} autoFocus={autoFocus} />
      {q.trim() === "" && <p className="hint">Например: «кв 12», «Allinone 12», кадастровый номер, номер ЛС, фамилия или телефон собственника</p>}
      {results.map((p) => (
        <div key={p.id} className="card clickable" onClick={() => onChange(p)}>
          <b>{premiseText(p)}</b>
          {p.entrance && <span className="hint"> · подъезд {p.entrance}</span>}
          <div className="hint">кадастр: {p.cadastre ?? "—"} · ЛС: {p.accounts ?? "—"} · {p.owners ?? "собственник не указан"}</div>
        </div>
      ))}
      {q.trim().length >= 1 && results.length === 0 && <p className="hint">Ничего не найдено — уточните запрос или добавьте помещение в реестр</p>}
    </div>
  );
}
