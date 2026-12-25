import { useCallback, useEffect, useState } from "react";
import { api, type RequestDetail } from "../lib/api";
import { priorityLabel, t, type Lang } from "../lib/i18n";
import { fmtDateTime, fmtSum, fmtWindow, premiseLabel, priceLabel } from "../lib/format";
import { haptic } from "../lib/telegram";
import { GuardButton, Photos, ReasonChips, Stars, StatusBadge, Timeline, useAction, useReasons } from "../components/common";

export function RequestView({ lang, id, onBack }: { lang: Lang; id: number; onBack: () => void }) {
  const [r, setR] = useState<RequestDetail | null>(null);
  const [rating, setRating] = useState(5);
  const [comment, setComment] = useState("");
  const [remark, setRemark] = useState(""); // apart from the comment: "Back" must not carry it into the acceptance
  const [rejecting, setRejecting] = useState(false);
  const a = useAction();

  const load = useCallback(() => {
    api<RequestDetail>("res", `/resident/requests/${id}`).then(setR).catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);
  useEffect(load, [load]);

  if (!r) return <div className="page">{a.error ? <p className="error">{a.error}</p> : t(lang, "loading")}</div>;

  const act = (path: string, body?: unknown) =>
    a.run(async () => {
      await api("res", `/resident/requests/${id}/${path}`, { body: body ?? {} });
      haptic("success");
      setRejecting(false);
      setComment("");
      setRemark("");
      load();
    });

  // where the worker is now: shown while the job is in progress
  const stage = r.status === "in_progress"
    ? ({ en_route: "stageEnRoute", on_site: "stageOnSite", working: "stageWorking" } as const)[r.workStage ?? ""] ?? "stageWorking"
    : r.status === "assigned" && r.workStage === "accepted" ? "stageAccepted" : null;
  const residentPhotos = r.attachments.filter((x) => x.kind === "resident");
  const workPhotos = r.attachments.filter((x) => x.kind !== "resident");
  const canCancel = !r.readOnly && (r.status === "new" || r.status === "assigned");

  return (
    <div className="page">
      <button className="small secondary" onClick={onBack}>← {t(lang, "back")}</button>
      <h1>№{r.id} · {(lang === "uz" ? r.categoryUz : r.categoryRu) ?? ""}</h1>
      <div className="row">
        <StatusBadge status={r.status} lang={lang} />
        {r.priority !== "normal" && <span className={`badge ${r.priority}`}>{priorityLabel[r.priority]?.[lang]}</span>}
      </div>
      <p className="hint">{premiseLabel(r, lang)} · {fmtDateTime(r.createdAt)}</p>
      {r.description && <p>{r.description}</p>}
      <Photos area="res" items={residentPhotos} />

      {r.assigneeName && <p>{t(lang, "master")}: <b>{r.assigneeName}</b></p>}
      {stage && <div className="notice"><b>{t(lang, stage)}</b></div>}
      {r.visitAt && (r.status === "assigned" || r.status === "paused") && (
        <div className="notice">{t(lang, "masterComes")}: <b>{fmtDateTime(r.visitAt)}</b></div>
      )}
      {r.status === "paused" && r.pauseReason && (
        <div className="notice warning">{(lang === "uz" ? r.pauseReasonUz : r.pauseReasonRu) ?? ""}</div>
      )}
      {["new", "assigned", "in_progress", "paused", "returned"].includes(r.status) && (
        <p className="hint">{t(lang, "deadline")}: {fmtDateTime(r.resolveDeadline)}</p>
      )}

      {workPhotos.length > 0 && <Photos area="res" items={workPhotos} />}
      {r.paid && <PaymentCard r={r} lang={lang} />}

      {r.readOnly && <div className="notice">{t(lang, "followingNote")}</div>}
      {!r.readOnly && ["new", "assigned", "returned"].includes(r.status) && <VisitWindow r={r} lang={lang} onChanged={load} />}
      {r.incidentId && <div className="notice warning">{t(lang, "partOfIncident")}: {lang === "uz" ? r.incidentTitleUz : r.incidentTitleRu}</div>}
      {r.status === "resident_review" && !r.readOnly && (
        <div className="card">
          {!rejecting ? (
            <>
              <label>{t(lang, "rate")}</label>
              <Stars value={rating} onChange={setRating} />
              <label>{t(lang, "comment")}</label>
              <textarea value={comment} onChange={(e) => setComment(e.target.value)} />
              <div className="stack">
                <button className="block" disabled={a.busy} onClick={() => act("accept", { rating, comment })}>{t(lang, "accept")}</button>
                <button className="block secondary" onClick={() => setRejecting(true)}>{t(lang, "reject")}</button>
              </div>
            </>
          ) : (
            <>
              <label>{t(lang, "rejectPh")}</label>
              <textarea value={remark} onChange={(e) => setRemark(e.target.value)} autoFocus />
              <div className="stack">
                <GuardButton className="block danger" busy={a.busy} missing={!remark.trim() && t(lang, "needComment")}
                  onClick={() => act("reject", { comment: remark })}>{t(lang, "submit")}</GuardButton>
                <button className="block secondary" onClick={() => setRejecting(false)}>{t(lang, "back")}</button>
              </div>
            </>
          )}
        </div>
      )}

      {r.status === "closed" && r.rating && <p>{t(lang, "rate")}: {"★".repeat(r.rating)}</p>}
      {r.status === "closed" && !r.readOnly && r.rating != null && r.rating <= 2 && !r.ratingReasons && (
        <LowRating id={r.id} lang={lang} onDone={load} />
      )}
      {a.error && <p className="error">{a.error === "comment_required" ? t(lang, "rejectPh") : a.error}</p>}

      <h2>{t(lang, "history")}</h2>
      <Timeline events={r.events} lang={lang} />

      {canCancel && (
        <p>
          <button className="small secondary" disabled={a.busy}
            onClick={() => window.confirm(t(lang, "confirmCancel")) && act("cancel")}>
            {t(lang, "cancelRequest")}
          </button>
        </p>
      )}
    </div>
  );
}

function PaymentCard({ r, lang }: { r: RequestDetail; lang: Lang }) {
  const service = lang === "uz" ? r.serviceTitleUz ?? r.serviceTitleRu : r.serviceTitleRu ?? r.serviceTitleUz;
  const links = r.paymentLinks ?? [];
  return (
    <div className="card">
      <div>{t(lang, "paidService")}{service ? `: ${service}` : ""}</div>
      {r.finalPrice != null ? (
        <b>{t(lang, "toPay")}: {fmtSum(r.finalPrice, lang)}</b>
      ) : (
        <div>{t(lang, "agreedPrice")}: {priceLabel(r.priceType, r.agreedPrice, null, lang)}</div>
      )}
      {r.paymentStatus === "paid" && <p className="success">✓ {t(lang, "paidOk")}</p>}
      {r.paymentStatus === "pending" &&
        (links.length > 0 ? (
          <div className="stack" style={{ marginTop: 8 }}>
            {links.map((l) => (
              <a key={l.provider} className="btn block" href={l.url} target="_blank" rel="noreferrer">
                {t(lang, l.provider === "payme" ? "payPayme" : "payClick")}
              </a>
            ))}
          </div>
        ) : (
          <p className="hint">{t(lang, "paymentOffline")}</p>
        ))}
    </div>
  );
}

// VisitWindow: the resident picks a convenient 2-hour window among really free ones.
// LowRating: after 1–2 stars the resident says what went wrong; some reasons send the request back to work.
function LowRating({ id, lang, onDone }: { id: number; lang: Lang; onDone: () => void }) {
  const reasons = useReasons("res", "low_rating");
  const [picked, setPicked] = useState<string[]>([]);
  const [comment, setComment] = useState("");
  const [result, setResult] = useState<"" | "reopened" | "sent">("");
  const a = useAction();
  if (result)
    return (
      <div className="notice">
        <b>{t(lang, result === "reopened" ? "lowRatingReopened" : "lowRatingSent")}</b>
        <p><button className="small secondary" onClick={onDone}>OK</button></p>
      </div>
    );
  return (
    <div className="card">
      <b>{t(lang, "lowRatingAsk")}</b>
      <ReasonChips reasons={reasons} value={picked} onChange={setPicked} lang={lang} multiple />
      <textarea value={comment} onChange={(e) => setComment(e.target.value)} placeholder={t(lang, "comment")} />
      {a.error && <p className="error">{a.error}</p>}
      <p>
        <GuardButton className="block" busy={a.busy} missing={!picked.length && !comment.trim() && t(lang, "lowRatingNeed")}
          onClick={() => a.run(async () => {
            const res = await api<{ reopened: boolean }>("res", `/resident/requests/${id}/feedback`, { body: { reasons: picked, comment } });
            haptic("success");
            setResult(res.reopened ? "reopened" : "sent");
          })}>
          {t(lang, "submit")}
        </GuardButton>
      </p>
    </div>
  );
}

function VisitWindow({ r, lang, onChanged }: { r: RequestDetail; lang: Lang; onChanged: () => void }) {
  const [slots, setSlots] = useState<{ from: string; to: string }[] | null>(null);
  const a = useAction();
  const open = () => a.run(async () => setSlots((await api<{ from: string; to: string }[]>("res", `/resident/requests/${r.id}/slots`)) ?? []));
  const choose = (from: string) =>
    a.run(async () => {
      try {
        await api("res", `/resident/requests/${r.id}/slot`, { body: { from } });
      } catch (e) {
        if (e instanceof Error && e.message === "slot_taken") {
          setSlots((await api<{ from: string; to: string }[]>("res", `/resident/requests/${r.id}/slots`)) ?? []);
          throw new Error(t(lang, "slotTaken"));
        }
        throw e;
      }
      haptic("success");
      setSlots(null);
      onChanged();
    });
  const asap = () =>
    a.run(async () => {
      await api("res", `/resident/requests/${r.id}/asap`, { body: {} });
      haptic("success");
      setSlots(null);
      onChanged();
    });
  return (
    <div className="card">
      {r.visitAsap && !r.visitAt && <p>{t(lang, "preferredTime")}: <b>{t(lang, "asap")}</b></p>}
      {r.preferredFrom && r.preferredTo && !r.visitAt && (
        <p>{t(lang, "preferredTime")}: <b>{fmtWindow(r.preferredFrom, r.preferredTo, lang)}</b></p>
      )}
      {!slots && (
        <button className="block" disabled={a.busy} onClick={open}>
          {t(lang, r.preferredFrom || r.visitAt ? "changeTime" : "chooseTime")}
        </button>
      )}
      {slots && !r.visitAsap && (
        <button className="choice choice-asap" disabled={a.busy} onClick={asap}>
          ⚡ {t(lang, "asap")}
          <span className="hint">{t(lang, "asapHint")}</span>
        </button>
      )}
      {slots && slots.length === 0 && <p className="hint">{t(lang, "noSlots")}</p>}
      {slots && slots.length > 0 && (
        <>
          <p className="hint">{t(lang, "slotHint")}</p>
          <div className="stack">
            {slots.map((s) => (
              <button key={s.from} className="choice" disabled={a.busy} onClick={() => choose(s.from)}>{fmtWindow(s.from, s.to, lang)}</button>
            ))}
          </div>
        </>
      )}
      {a.error && <p className="error">{a.error}</p>}
    </div>
  );
}
