import { useCallback, useEffect, useState } from "react";
import { api, downloadFile } from "../lib/api";
import { fmtDateTime, fmtSum, paymentMethods } from "../lib/format";
import { useAction } from "../components/common";

interface Summary {
  pendingJournal: number;
  journal: { id: number; kind: string; account: string | null; premise: string; requestId: number | null; amount: number; method: string | null; createdAt: string; exportedAt: string | null }[];
}

// Billing: the accounting system is not connected yet (adapter stub). Charges for paid services and payments
// are collected here and exported as CSV for import into the accounting system (e.g. 1C).
export function Billing() {
  const [s, setS] = useState<Summary | null>(null);
  const a = useAction();
  const load = useCallback(() => {
    api<Summary>("staff", "/staff/admin/billing").then(setS).catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useEffect(load, [load]);
  const stamp = new Date().toISOString().slice(0, 10);
  return (
    <div>
      <div className="notice">
        Учётная система УК пока не подключена (адаптер-заглушка). Начисления за платные услуги и отметки об оплате
        копятся здесь — выгрузите их в CSV и загрузите в учётную систему. Каждая выгрузка содержит только новые записи.
      </div>
      <div className="row" style={{ margin: "12px 0" }}>
        <button disabled={a.busy} onClick={() => a.run(async () => { await downloadFile("staff", "/staff/admin/billing/journal.csv", `allinone_journal_${stamp}.csv`); load(); })}>
          Начисления и оплаты (новых: {s?.pendingJournal ?? "…"})
        </button>
      </div>
      {a.error && <p className="error">{a.error}</p>}
      <h3>Последние записи журнала</h3>
      <table>
        <thead><tr><th>Дата</th><th>Операция</th><th>ЛС</th><th>Помещение</th><th>Заявка</th><th>Сумма</th><th>Выгружено</th></tr></thead>
        <tbody>
          {s?.journal.map((j) => (
            <tr key={j.id}>
              <td>{fmtDateTime(j.createdAt)}</td>
              <td>{j.kind === "charge" ? "начисление" : `оплата (${paymentMethods[j.method ?? ""] ?? j.method})`}</td>
              <td>{j.account ?? "—"}</td>
              <td>{j.premise}</td>
              <td>{j.requestId ? `№${j.requestId}` : "—"}</td>
              <td>{fmtSum(j.amount)}</td>
              <td className="hint">{j.exportedAt ? fmtDateTime(j.exportedAt) : "нет"}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
