import { useState } from "react";
import { api, type Area, type RequestAct } from "../lib/api";
import { t, type Lang } from "../lib/i18n";
import { fmtDay } from "../lib/format";
import { useAction } from "./common";
import { PaperView, type Paper } from "./PaperView";

const TITLE = { defect: "actDefect", completion: "actCompletion" } as const;

const localDay = (iso: string) => fmtDay(new Date(iso).toLocaleDateString("sv-SE", { timeZone: "Asia/Tashkent" }));

// Acts: the papers of a request — open, print, save as Word, fill in what the system cannot know (what was found, why).
export function Acts({ area, requestId, acts, lang, onSaved }: {
  area: Area; requestId: number; acts: RequestAct[] | null | undefined; lang: Lang; onSaved: () => void;
}) {
  const [paper, setPaper] = useState<Paper | null>(null);
  const [edit, setEdit] = useState<"" | RequestAct["kind"]>("");
  if (!acts?.length) return null;
  const path = (kind: string) => `/staff/requests/${requestId}/acts/${kind}`;
  return (
    <div className="card" style={{ marginTop: 12 }}>
      <b>{t(lang, "acts")}</b>
      {acts.map((x) => (
        <div key={x.kind} style={{ marginTop: 10 }}>
          <div className="row">
            <span className="spacer">{t(lang, TITLE[x.kind])}<div className="hint">{x.number} · {localDay(x.date)}</div></span>
            <button className="small secondary" onClick={() => setPaper({
              title: `${t(lang, TITLE[x.kind])} ${x.number}`, path: path(x.kind),
              word: { path: `${path(x.kind)}?format=docx`, filename: `${x.number}.docx` },
            })}>{t(lang, "actOpen")}</button>
            <button className="small secondary" aria-expanded={edit === x.kind} onClick={() => setEdit(edit === x.kind ? "" : x.kind)}>{t(lang, "actEdit")}</button>
          </div>
          {edit === x.kind && <ActForm area={area} path={path(x.kind)} act={x} lang={lang} onDone={() => { setEdit(""); onSaved(); }} />}
        </div>
      ))}
      {acts.length === 1 && <p className="hint" style={{ marginBottom: 0 }}>{t(lang, "actLater")}</p>}
      {paper && <PaperView area={area} paper={paper} lang={lang} onClose={() => setPaper(null)} />}
    </div>
  );
}

function ActForm({ area, path, act, lang, onDone }: { area: Area; path: string; act: RequestAct; lang: Lang; onDone: () => void }) {
  const [f, setF] = useState({ findings: act.findings, cause: act.cause, works: act.works });
  const a = useAction();
  const field = (k: keyof typeof f, label: string) => (
    <>
      <label>{label}</label>
      <textarea rows={2} style={{ minHeight: 56 }} value={f[k]} onChange={(e) => setF({ ...f, [k]: e.target.value })} />
    </>
  );
  return (
    <div>
      {act.kind === "defect" && field("findings", t(lang, "actFindings"))}
      {act.kind === "defect" && field("cause", t(lang, "actCause"))}
      {field("works", t(lang, act.kind === "defect" ? "actTodo" : "actDone"))}
      {a.error && <p className="error">{a.error}</p>}
      <p>
        <button className="small" disabled={a.busy}
          onClick={() => a.run(async () => { await api(area, path, { method: "PUT", body: f }); onDone(); })}>{t(lang, "save")}</button>
      </p>
    </div>
  );
}
