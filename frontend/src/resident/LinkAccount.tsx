import { useState, type ChangeEvent } from "react";
import { api } from "../lib/api";
import { cadastreComplete, cadastreDigits, formatCadastre } from "../lib/cadastre";
import { t, type Lang } from "../lib/i18n";
import { haptic } from "../lib/telegram";
import { GuardButton, RichText, useAction } from "../components/common";

type LinkStatus = "linked" | "failed" | "rate_limited" | "bad_format";

// LinkAccount: the resident enters the cadastral number of the premise (the new form or the old one).
// The number only names the premise; the proof is the phone from Telegram. If it is not the owner's phone, the dispatcher checks.
export function LinkAccount({ lang, canGoBack, pending = 0, onBack, onDone }: {
  lang: Lang;
  canGoBack: boolean;
  pending?: number; // requests waiting for the dispatcher's check
  onBack: () => void;
  onDone: () => void;
}) {
  const [cadastre, setCadastre] = useState("");
  const [step, setStep] = useState<"number" | "failed" | "rate_limited" | "sent">("number");
  const [bad, setBad] = useState("");
  const a = useAction();
  const digits = cadastreDigits(cadastre).length;

  const change = (e: ChangeEvent<HTMLInputElement>) => {
    const v = e.target.value;
    // colons appear by themselves while typing at the end; an edit in the middle keeps the cursor where it is
    const atEnd = e.target.selectionStart === v.length;
    setCadastre(atEnd ? formatCadastre(v) : v);
    setStep("number");
    setBad("");
  };

  const submit = () =>
    a.run(async () => {
      const r = await api<{ status: LinkStatus; message?: string }>("res", "/resident/link", {
        body: { cadastre },
      });
      if (r.status === "linked") {
        haptic("success");
        onDone();
        return;
      }
      if (r.status === "bad_format") {
        haptic("error");
        setBad(t(lang, r.message === "no_flat" ? "cadastreNoFlat" : r.message === "empty" ? "needCadastre" : "cadastreFormat"));
        return;
      }
      haptic("error");
      setStep(r.status);
    });

  const sendToDispatcher = () =>
    a.run(async () => {
      await api("res", "/resident/verification", { body: { cadastre } });
      setStep("sent");
    });

  return (
    <div className="page narrow">
      {canGoBack && <button className="small secondary" onClick={onBack}>← {t(lang, "back")}</button>}
      <h1>{t(lang, "linkTitle")}</h1>
      {pending > 0 && step === "number" && <div className="notice">{t(lang, "verificationPending")}</div>}
      <div className="hint"><RichText text={t(lang, "linkHint")} /></div>

      <label>{t(lang, "cadastre")}</label>
      <input value={cadastre} onChange={change} autoComplete="off" inputMode="numeric" placeholder="10:01:01:01:01:00012:045" className="tnum" />
      {digits > 0 && !cadastreComplete(cadastre) && !bad && <p className="hint">{digits} {t(lang, "cadastreDigits")}</p>}
      {bad && <p className="error">{bad}</p>}

      {step === "failed" && <p className="error">{t(lang, "linkFailed")}</p>}
      {step === "rate_limited" && <p className="error">{t(lang, "rateLimited")}</p>}
      {step === "sent" && <p className="success">{t(lang, "verificationSent")}</p>}
      {a.error && <p className="error">{a.error}</p>}

      {step !== "sent" && (
        <div className="stack" style={{ marginTop: 12 }}>
          {step === "number" ? (
            <GuardButton className="block" busy={a.busy} onClick={submit} missing={digits === 0 && t(lang, "needCadastre")}>
              {t(lang, "next")}
            </GuardButton>
          ) : (
            <button className="block" disabled={a.busy} onClick={sendToDispatcher}>{t(lang, "sendToDispatcher")}</button>
          )}
        </div>
      )}
      {step === "sent" && <button className="block" onClick={onDone}>OK</button>}
      {step !== "sent" && <InviteCode lang={lang} onDone={onDone} />}
    </div>
  );
}

// InviteCode: a family member or tenant pastes the owner's invite link instead of a cadastral number.
function InviteCode({ lang, onDone }: { lang: Lang; onDone: () => void }) {
  const [code, setCode] = useState("");
  const a = useAction();
  return (
    <details className="card" style={{ marginTop: 16 }}>
      <summary className="hint">{t(lang, "haveInvite")}</summary>
      <input value={code} onChange={(e) => setCode(e.target.value)} placeholder="https://t.me/…?start=inv_…" style={{ marginTop: 8 }} />
      {a.error && <p className="error">{a.error === "invite_invalid" ? t(lang, "inviteInvalid") : a.error}</p>}
      <p>
        <GuardButton className="block secondary" busy={a.busy} missing={!code.trim() && t(lang, "haveInvite")}
          onClick={() => a.run(async () => {
            await api("res", "/resident/invites/accept", { body: { code } });
            haptic("success");
            onDone();
          })}>
          {t(lang, "next")}
        </GuardButton>
      </p>
    </details>
  );
}
