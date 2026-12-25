import { useState } from "react";
import { api } from "../lib/api";
import { GuardButton, useAction } from "../components/common";

interface ImportResult {
  rows: number;
  imported: number;
  errors: { line: number; message: string }[];
}

const TEMPLATE =
  "complex;house;entrance;floor;number;kind;area;cadastre;account_kind;account;owner_name;owner_phone\n" +
  "Allinone Residence;Allinone Residence, 1-uy;1;3;12;apartment;64.5;10:08:01:01:01:00001:012;uk;100012;Karimov Aziz;+998901112233\n" +
  "Allinone Residence;Allinone Residence, 1-uy;1;3;12;apartment;64.5;10:08:01:01:01:5001:0001:012;;;;\n" +
  "Allinone Residence;Allinone Residence, 1-uy;;-1;P-40;parking;13.25;10:08:01:01:01:00001/140;uk;100140;Karimov Aziz;\n";

export function ImportRegistry() {
  const [file, setFile] = useState<File | null>(null);
  const [result, setResult] = useState<ImportResult | null>(null);
  const a = useAction();

  const downloadTemplate = () => {
    const url = URL.createObjectURL(new Blob([String.fromCharCode(0xfeff) + TEMPLATE], { type: "text/csv;charset=utf-8" }));
    const link = document.createElement("a");
    link.href = url;
    link.download = "registry_template.csv";
    link.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div>
      <p>
        Загрузите выгрузку реестра в CSV (разделитель «;» или «,»). Одна строка — одно помещение.
        По кадастровому номеру житель входит в бота, поэтому заполните его у всех помещений: новый (18 цифр), старый (21 цифра) или оба — двумя строками.
        Повторная загрузка дополняет данные, а не дублирует их: можно загрузить файл только с колонками house, number, cadastre.
      </p>
      <p className="hint">
        Колонки: complex (ЖК — для новых домов; без неё ЖК берётся из названия дома: «X, 3-uy» → «X»), house, entrance, floor, number, kind (apartment / storage / parking / commercial), area,
        cadastre (кадастровый номер), account_kind (uk / supplier / contract), account (лицевой счёт — для бухгалтерии), owner_name, owner_phone.
        Обязательные: house, number и хотя бы один из cadastre и account. Номер, который уже записан за другим помещением, не переносится — строка попадёт в ошибки.
      </p>
      <p><button className="secondary small" onClick={downloadTemplate}>Скачать шаблон CSV</button></p>
      <input type="file" accept=".csv,text/csv" onChange={(e) => setFile(e.target.files?.[0] ?? null)} />
      <p>
        <GuardButton busy={a.busy} missing={!file && "Выберите CSV-файл"}
          onClick={() => a.run(async () => {
            const form = new FormData();
            form.set("file", file!);
            setResult(await api<ImportResult>("staff", "/staff/admin/import", { body: form }));
          })}>
          Импортировать
        </GuardButton>
      </p>
      {a.error && <p className="error">{a.error}</p>}
      {result && (
        <div className="card">
          <p>Строк: {result.rows} · импортировано: <b>{result.imported}</b> · с ошибками: <b>{result.errors.length}</b></p>
          {result.errors.length > 0 && (
            <table>
              <thead><tr><th>Строка</th><th>Ошибка</th></tr></thead>
              <tbody>{result.errors.map((e) => <tr key={e.line}><td>{e.line}</td><td>{e.message}</td></tr>)}</tbody>
            </table>
          )}
        </div>
      )}
    </div>
  );
}
