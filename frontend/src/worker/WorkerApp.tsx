import { useCallback, useEffect, useState } from "react";
import { api, ApiError, type Holding, type Request, type RequestDetail, type ScanResult, type Staff, type Tool } from "../lib/api";
import { fmtQty } from "../staff/Inventory";
import { LangSwitch, priorityLabel, t, workerActionLabel, type Lang } from "../lib/i18n";
import { fmtDateTime, fmtPhone, premiseLabel, priceLabel, slaState, timeLeft } from "../lib/format";
import { GuardButton, Photos, ReasonChips, StatusBadge, Timeline, UsedMaterials, useAction, useReasons, useLatest } from "../components/common";
import { RoleRedirect, StaffLogin, TelegramLinkButton, useStaffSession } from "../components/StaffLogin";
import { UploadButton } from "../components/PhotoPicker";
import { Acts } from "../components/Acts";
import { Scanner } from "../components/Scanner";
import { LessonPanel, Lessons } from "../components/Lessons";

const ACTIVE = "assigned,in_progress,paused";
const DONE = "resident_review,returned,closed";
const JOB_LESSON: Record<Lang, string> = { ru: "6-выполнение-заявки-шаг-за-шагом", uz: "4-arizani-bosqichma-bosqich-bajarish" };

export function WorkerApp() {
  const { me, setMe, checking, logout, known, ended } = useStaffSession("worker");

  if (checking) return <div className="page">…</div>;
  if (!me) return <StaffLogin area="worker" title="workerTitle" known={known} ended={ended} onDone={setMe} />;
  if (me.role !== "worker") return <RoleRedirect to="/admin" />;
  return <WorkerHome me={me} onLogout={logout} onLang={(language) => setMe({ ...me, language })} />;
}

function WorkerHome({ me, onLogout, onLang }: { me: Staff; onLogout: () => void; onLang: (l: Lang) => void }) {
  const lang: Lang = me.language === "uz" ? "uz" : "ru";
  const [tab, setTab] = useState<"active" | "done" | "stock" | "manual">("active");
  const [list, setList] = useState<Request[]>([]);
  const initial = Number(new URLSearchParams(window.location.search).get("r"));
  const [openId, setOpenId] = useState<number | null>(initial || null);
  const [error, setError] = useState("");

  const latest = useLatest();
  const load = useCallback(() => {
    if (tab === "stock" || tab === "manual") return;
    const fresh = latest();
    api<Request[]>("worker", `/staff/requests?status=${tab === "active" ? ACTIVE : DONE}`)
      .then((l) => { if (fresh()) setList(l ?? []); })
      .catch((e) => !(e instanceof ApiError && e.status === 401) && setError(e.message)); // 401: the login form opens by itself
  }, [tab, onLogout, latest]);

  useEffect(() => {
    load();
    const timer = setInterval(load, 60_000);
    return () => clearInterval(timer);
  }, [load]);

  if (openId) return <WorkerRequest lang={lang} id={openId} onBack={() => { setOpenId(null); load(); }} />;

  return (
    <div className="page">
      <div className="row">
        <h1 className="spacer">{me.fullName}</h1>
        {!me.telegramLinked && <TelegramLinkButton area="worker" label={t(lang, "linkTelegram")} />}
        <LangSwitch lang={lang} onChange={(l) => { onLang(l); api("worker", "/staff/me/language", { body: { language: l } }).catch(() => {}); }} />
        <button className="small secondary" onClick={onLogout}>{t(lang, "logout")}</button>
      </div>
      <div className="tabs worker-tabs">
        <button className={tab === "active" ? "on" : ""} onClick={() => setTab("active")}>{t(lang, "active")}</button>
        <button className={tab === "done" ? "on" : ""} onClick={() => setTab("done")}>{t(lang, "done")}</button>
        <button className={tab === "stock" ? "on" : ""} onClick={() => setTab("stock")}>{t(lang, "myStock")}</button>
        <button className={tab === "manual" ? "on" : ""} onClick={() => setTab("manual")}>{t(lang, "manual")}</button>
      </div>
      {error && <p className="error">{error}</p>}
      {tab === "stock" && <MyStock lang={lang} />}
      {tab === "manual" && <Lessons lang={lang} role="worker" />}
      {(tab === "active" || tab === "done") && list.length === 0 && <p className="hint">{t(lang, "nothing")}</p>}
      {(tab === "active" || tab === "done") && list.map((r) => {
        const sla = slaState(r);
        return (
          <div key={r.id} className="card clickable" onClick={() => setOpenId(r.id)}>
            <div className="row">
              <b className="spacer">№{r.id} · {(lang === "uz" ? r.categoryUz : r.categoryRu) ?? r.description.slice(0, 40)}</b>
              {r.priority !== "normal" && <span className={`badge ${r.priority}`}>{priorityLabel[r.priority]?.[lang]}</span>}
            </div>
            <div>{premiseLabel(r, lang)}{r.entrance && `, ${r.entrance} ${t(lang, "entrance")}`}{r.floor != null && `, ${r.floor} ${t(lang, "floor")}`}</div>
            {r.visitAt && r.status !== "closed" && <div><b>{t(lang, "visit")}: {fmtDateTime(r.visitAt)}</b></div>}
            <div className="row hint">
              <StatusBadge status={r.status} lang={lang} staff />
              {sla === "ok" && <span className="hint">{timeLeft(r.resolveDeadline, lang)}</span>}
              {(sla === "warn" || sla === "late") && <span className={`badge sla-${sla}`}>{timeLeft(r.resolveDeadline, lang)}</span>}
            </div>
          </div>
        );
      })}
    </div>
  );
}

function WorkerRequest({ lang, id, onBack }: { lang: Lang; id: number; onBack: () => void }) {
  const [data, setData] = useState<{ request: RequestDetail; workerActions: string[] } | null>(null);
  const [comment, setComment] = useState("");
  const [reason, setReason] = useState<string[]>([]);
  const pauseReasons = useReasons("worker", "pause");
  const declineReasons = useReasons("worker", "decline");
  const [mode, setMode] = useState<"" | "decline" | "pause" | "report">("");
  const [amount, setAmount] = useState("");
  const [stock, setStock] = useState<Holding[]>([]);
  const [used, setUsed] = useState<Record<number, string>>({});
  const [swaps, setSwaps] = useState<Swap[]>([]); // goods of another maker than the one written on the worker
  const [uploading, setUploading] = useState<"" | "before" | "after">("");
  const [lesson, setLesson] = useState(false);
  const a = useAction();

  const load = useCallback(() => {
    api<{ request: RequestDetail; workerActions: string[] }>("worker", `/staff/requests/${id}`)
      .then(setData)
      .catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);
  useEffect(load, [load]);

  if (!data) return <div className="page">{a.error ? <p className="error">{a.error}</p> : t(lang, "loading")}</div>;
  const r = data.request;
  const workerActions = data.workerActions ?? [];

  const act = (action: string, extra: Record<string, unknown> = {}) =>
    a.run(async () => {
      await api("worker", `/staff/requests/${id}/action`, { body: { action, ...extra } });
      setMode("");
      setComment("");
      setReason([]);
      load();
    });

  const upload = (kind: "before" | "after", files: FileList | null) =>
    a.run(async () => {
      if (!files?.length) return;
      const form = new FormData();
      form.set("kind", kind);
      Array.from(files).slice(0, 5).forEach((f) => form.append("photos", f));
      setUploading(kind);
      try {
        await api("worker", `/staff/requests/${id}/photos`, { body: form });
      } finally {
        setUploading("");
      }
      load();
    });

  const phone = r.contactPhone ?? r.residentPhone;
  const after = r.attachments.filter((x) => x.kind === "after");
  const isOpen = ["assigned", "in_progress", "paused"].includes(r.status);

  return (
    <div className="page">
      <div className="row">
        <button className="small secondary" onClick={onBack}>← {t(lang, "back")}</button>
        <span className="spacer" />
        <button className="small secondary" onClick={() => setLesson(true)}>? {t(lang, "lesson")}</button>
      </div>
      {lesson && <LessonPanel lang={lang} role="worker" slug={JOB_LESSON[lang]} onClose={() => setLesson(false)} />}
      <h1>№{r.id} · {(lang === "uz" ? r.categoryUz : r.categoryRu) ?? ""}</h1>
      <div className="row">
        <StatusBadge status={r.status} lang={lang} staff />
        {r.priority !== "normal" && <span className={`badge ${r.priority}`}>{priorityLabel[r.priority]?.[lang]}</span>}
        {r.unverified && <span className="badge">{t(lang, "unverified")}</span>}
      </div>
      <p>
        <b>{premiseLabel(r, lang)}</b>
        {r.entrance && `, ${r.entrance} ${t(lang, "entrance")}`}
        {r.floor != null && `, ${r.floor} ${t(lang, "floor")}`}
      </p>
      {phone && <p>{r.residentName} · <a href={`tel:+${phone}`}>{fmtPhone(phone)}</a></p>}
      {isOpen && r.visitAt && <p><b>{t(lang, "visit")}: {fmtDateTime(r.visitAt)}</b> ({r.visitDurationMin} {t(lang, "minutes")})</p>}
      {isOpen && <p className="hint">{t(lang, "deadline")}: {fmtDateTime(r.resolveDeadline)} ({timeLeft(r.resolveDeadline, lang)})</p>}
      {r.description && <div className="card">{r.description}</div>}
      {r.paid && (
        <div className="notice">
          {t(lang, "paidService")}: {(lang === "uz" ? r.serviceTitleUz : r.serviceTitleRu) ?? ""}{" "}
          <b>{priceLabel(r.finalPrice != null ? "fixed" : r.priceType, r.finalPrice ?? r.agreedPrice, null, lang)}</b>
        </div>
      )}
      <Photos area="worker" items={r.attachments.filter((x) => x.kind === "resident")} />
      {r.status === "paused" && r.pauseReason && (
        <div className="notice warning">{(lang === "uz" ? r.pauseReasonUz : r.pauseReasonRu) ?? r.pauseReason}</div>
      )}
      {r.checkRemark && <div className="notice warning">{t(lang, "checkRemark")}: {r.checkRemark}</div>}

      {isOpen && (
        <>
          <h3>{t(lang, "photosBefore")}</h3>
          <Photos area="worker" items={r.attachments.filter((x) => x.kind === "before")} />
          <UploadButton lang={lang} busy={uploading === "before"} onFiles={(f) => upload("before", f)} />
          <h3>{t(lang, "photosAfter")}</h3>
          <Photos area="worker" items={after} />
          <UploadButton lang={lang} busy={uploading === "after"} onFiles={(f) => upload("after", f)} />
        </>
      )}
      {!isOpen && <Photos area="worker" items={r.attachments.filter((x) => x.kind !== "resident")} />}

      {a.error && <p className="error">{a.error}</p>}

      {mode === "" && workerActions.length > 0 && (
        <div className="stack" style={{ marginTop: 16 }}>
          {workerActions.map((act_, i) => {
            const needsInput = act_ === "decline" || act_ === "pause" || act_ === "report";
            return (
              // the next step is the main button; pausing and declining are secondary
              <button key={act_} className={`block ${i === 0 && act_ !== "decline" && act_ !== "pause" ? "" : "secondary"}`} disabled={a.busy}
                onClick={() => {
                  if (act_ === "report") {
                    setAmount(String(r.finalPrice ?? r.agreedPrice ?? ""));
                    setUsed({});
                    setSwaps([]);
                    api<{ materials: Holding[] }>("worker", "/staff/me/inventory").then((x) => setStock(x.materials ?? [])).catch(() => {});
                  }
                  if (needsInput) setMode(act_ as "decline" | "pause" | "report");
                  else act(act_);
                }}>
                {workerActionLabel[act_]?.[lang] ?? act_}
              </button>
            );
          })}
        </div>
      )}

      {mode === "decline" && (
        <div className="card">
          <label>{t(lang, "declineReason")}</label>
          <ReasonChips reasons={declineReasons} value={reason} onChange={setReason} lang={lang} />
          <textarea value={comment} onChange={(e) => setComment(e.target.value)} placeholder={t(lang, "comment")} />
          <div className="row">
            <GuardButton busy={a.busy} missing={!reason.length && !comment.trim() && t(lang, "needReason")}
              onClick={() => act("decline", { comment, reason: reason[0] ?? "" })}>{workerActionLabel.decline[lang]}</GuardButton>
            <button className="secondary" onClick={() => setMode("")}>{t(lang, "back")}</button>
          </div>
        </div>
      )}
      {mode === "pause" && (
        <div className="card">
          <label>{t(lang, "pauseReason")}</label>
          <ReasonChips reasons={pauseReasons} value={reason} onChange={setReason} lang={lang} />
          {pauseReasons.find((x) => x.code === reason[0])?.pausesSla && <p className="hint">{t(lang, "slaStops")}</p>}
          <label>{t(lang, "comment")}</label>
          <textarea value={comment} onChange={(e) => setComment(e.target.value)} />
          <div className="row">
            <GuardButton busy={a.busy} missing={!reason.length && t(lang, "needReason")}
              onClick={() => act("pause", { reason: reason[0], comment })}>{workerActionLabel.pause[lang]}</GuardButton>
            <button className="secondary" onClick={() => setMode("")}>{t(lang, "back")}</button>
          </div>
        </div>
      )}
      {mode === "report" && (
        <div className="card">
          {after.length === 0 && <p className="error">{t(lang, "needAfterPhoto")}</p>}
          {r.paid && (
            <>
              <label>{t(lang, "finalAmount")}</label>
              <input value={amount} onChange={(e) => setAmount(e.target.value.replace(/[^0-9]/g, ""))} inputMode="numeric" />
              {!amount && <p className="hint">{t(lang, "amountRequired")}</p>}
            </>
          )}
          {stock.length > 0 && (
            <>
              <label>{t(lang, "materials")}</label>
              <p className="hint">{t(lang, "materialsHint")}</p>
              {stock.map((h) => (
                <div key={h.materialId} className="row">
                  <span className="spacer">{lang === "uz" ? h.nameUz : h.nameRu}{h.brand && <b> {h.brand}</b>} <span className="hint">({fmtQty(h.qty)} {h.unit})</span></span>
                  <input value={used[h.materialId] ?? ""} inputMode="decimal" placeholder="0" style={{ width: 80 }}
                    onChange={(e) => setUsed({ ...used, [h.materialId]: e.target.value })} />
                </div>
              ))}
              {swaps.map((s, i) => (
                <div key={s.id} className="row">
                  <span className="spacer">{s.name} <span className="hint">({t(lang, "insteadOf")} {s.insteadName})</span></span>
                  <input value={s.qty} inputMode="decimal" style={{ width: 80 }}
                    onChange={(e) => setSwaps(swaps.map((x, j) => (j === i ? { ...x, qty: e.target.value } : x)))} />
                </div>
              ))}
              <ScanGoods lang={lang}
                onUsed={(id) => setUsed((u) => ({ ...u, [id]: fmtQty((Number((u[id] ?? "0").replace(",", ".")) || 0) + 1) }))}
                onSwap={(s) => setSwaps((l) => (l.some((x) => x.id === s.id)
                  ? l.map((x) => (x.id === s.id ? { ...x, qty: fmtQty((Number(x.qty.replace(",", ".")) || 0) + 1) } : x)) : [...l, s]))} />
            </>
          )}
          <label>{t(lang, "reportComment")}</label>
          <textarea value={comment} onChange={(e) => setComment(e.target.value)} />
          <div className="row">
            <GuardButton busy={a.busy} missing={after.length === 0 ? t(lang, "needAfterPhoto") : r.paid && !amount && t(lang, "amountRequired")}
              onClick={() => act("report", {
                comment,
                amount: Number(amount) || 0,
                materials: [
                  // the analogue first: it needs what is on hands before the rest is written off
                  ...swaps.map((s) => ({ materialId: s.id, qty: Number(s.qty.replace(",", ".")) || 0, insteadOf: s.insteadOf })),
                  ...Object.entries(used).map(([id, q]) => ({ materialId: Number(id), qty: Number(q.replace(",", ".")) || 0 })),
                ].filter((m) => m.qty > 0),
              })}>{workerActionLabel.report[lang]}</GuardButton>
            <button className="secondary" onClick={() => setMode("")}>{t(lang, "back")}</button>
          </div>
        </div>
      )}

      <UsedMaterials items={r.materials} lang={lang} />
      <Acts area="worker" requestId={r.id} acts={r.acts} lang={lang} onSaved={load} />
      <h2>{t(lang, "history")}</h2>
      <Timeline events={r.events} lang={lang} />
    </div>
  );
}

interface Swap { id: number; name: string; qty: string; insteadOf: number; insteadName: string }

const brandName = (m: { nameUz: string; nameRu: string; brand: string }, lang: Lang) =>
  [lang === "uz" ? m.nameUz : m.nameRu, m.brand].filter(Boolean).join(" ");

// ScanGoods: each scan adds one piece of the material to the report. When the scanned maker is not written on the
// worker but an analogue is, the worker confirms the swap — the warehouse then records a regrade by itself.
function ScanGoods({ lang, onUsed, onSwap }: { lang: Lang; onUsed: (id: number) => void; onSwap: (s: Swap) => void }) {
  const [open, setOpen] = useState(false);
  const [note, setNote] = useState("");
  const [ask, setAsk] = useState<NonNullable<ScanResult["material"]> | null>(null);
  const a = useAction();
  const scan = (code: string) =>
    a.run(async () => {
      setNote("");
      setAsk(null);
      const x = await api<ScanResult>("worker", "/staff/scan", { body: { code } });
      if (x.material && x.material.onHands > 0) {
        onUsed(x.material.id);
        setNote(`✓ ${brandName(x.material, lang)} +1`);
      } else if (x.material?.analogue) setAsk(x.material);
      else if (x.material) setNote(`${brandName(x.material, lang)}. ${t(lang, "scanNotOnHands")}`);
      else if (x.tool) setNote(`🔧 ${x.tool.invNumber} · ${x.tool.name}`);
      else setNote(t(lang, "scanUnknown"));
    });
  return (
    <div style={{ margin: "8px 0" }}>
      {!open && <button type="button" className="secondary" onClick={() => setOpen(true)}>▦ {t(lang, "scanGoods")}</button>}
      {open && <Scanner lang={lang} busy={a.busy} onCode={scan} onClose={() => { setOpen(false); setNote(""); }} />}
      {note && <p className="notice">{note}</p>}
      {ask?.analogue && (
        <div className="notice warning">
          <b>{brandName(ask, lang)}</b>. {t(lang, "regradeAsk")} {ask.analogue.name} {ask.analogue.brand} ({fmtQty(ask.analogue.qty)} {ask.unit})
          <p className="row">
            <button type="button" className="small" onClick={() => {
              onSwap({ id: ask.id, name: brandName(ask, lang), qty: "1", insteadOf: ask.analogue!.id, insteadName: ask.analogue!.brand || ask.analogue!.name });
              setAsk(null);
            }}>{t(lang, "regradeYes")}</button>
            <button type="button" className="small secondary" onClick={() => setAsk(null)}>{t(lang, "no")}</button>
          </p>
        </div>
      )}
      {a.error && <p className="error">{a.error}</p>}
    </div>
  );
}

// ScanInfo: "what is this?" — the name, the maker and where it is written.
function ScanInfo({ lang }: { lang: Lang }) {
  const [open, setOpen] = useState(false);
  const [res, setRes] = useState<ScanResult | null>(null);
  const a = useAction();
  return (
    <div style={{ marginBottom: 12 }}>
      {!open && <button className="block secondary" onClick={() => setOpen(true)}>▦ {t(lang, "scan")}</button>}
      {open && <Scanner lang={lang} busy={a.busy} onClose={() => { setOpen(false); setRes(null); }}
        onCode={(code) => a.run(async () => setRes(await api<ScanResult>("worker", "/staff/scan", { body: { code } })))} />}
      {a.error && <p className="error">{a.error}</p>}
      {res?.material && (
        <div className="notice">
          <b>{brandName(res.material, lang)}</b>{res.material.article && ` · ${res.material.article}`}
          <div>{t(lang, "onHands")}: {fmtQty(res.material.onHands)} {res.material.unit}</div>
          {res.material.onHands === 0 && res.material.analogue && (
            <div className="hint">{t(lang, "regradeAsk")} {res.material.analogue.brand || res.material.analogue.name} — {fmtQty(res.material.analogue.qty)} {res.material.unit}</div>
          )}
        </div>
      )}
      {res?.tool && (
        <div className="notice">
          🔧 <b>{res.tool.invNumber} · {res.tool.name} {res.tool.brand}</b>
          {res.tool.serial && <div className="hint">S/N {res.tool.serial}</div>}
          <div>{t(lang, "holder")}: {res.tool.holderName ?? t(lang, "warehouse")}</div>
        </div>
      )}
      {res?.status === "unknown" && <div className="notice warning"><code>{res.code}</code>. {t(lang, "scanUnknown")}</div>}
    </div>
  );
}

function MyStock({ lang }: { lang: Lang }) {
  const [data, setData] = useState<{ materials: Holding[]; tools: Tool[] } | null>(null);
  useEffect(() => {
    api<{ materials: Holding[]; tools: Tool[] }>("worker", "/staff/me/inventory").then(setData).catch(() => setData({ materials: [], tools: [] }));
  }, []);
  if (!data) return <p>{t(lang, "loading")}</p>;
  return (
    <div>
      <ScanInfo lang={lang} />
      {!data.materials?.length && !data.tools?.length && <p className="hint">{t(lang, "nothingOnHands")}</p>}
      {data.materials?.length > 0 && <h3>{t(lang, "materials")}</h3>}
      {data.materials?.map((h) => (
        <div key={h.materialId} className="row card">
          <span className="spacer">{brandName(h, lang)}</span>
          <b>{fmtQty(h.qty)} {h.unit}</b>
        </div>
      ))}
      {data.tools?.length > 0 && <h3>{t(lang, "tools")}</h3>}
      {data.tools?.map((tl) => (
        <div key={tl.id} className="card">🔧 {tl.invNumber} · {tl.name} {tl.brand}{tl.serial && <div className="hint">S/N {tl.serial}</div>}</div>
      ))}
    </div>
  );
}
