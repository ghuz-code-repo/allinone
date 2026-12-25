import { useEffect, useState } from "react";
import { api, type PrivacyPolicy } from "../lib/api";
import { LangSwitch, t, type Lang } from "../lib/i18n";
import { haptic } from "../lib/telegram";
import { GuardButton, RichText, useAction } from "../components/common";

// PrivacyStep: the first screen — nothing else opens until the current privacy policy is accepted.
export function PrivacyStep({ lang, onLang, onDone }: { lang: Lang; onLang: (l: Lang) => void; onDone: () => void }) {
  const [policy, setPolicy] = useState<PrivacyPolicy | null>(null);
  const [updated, setUpdated] = useState(false);
  const a = useAction();
  const load = async () => setPolicy(await api<PrivacyPolicy>("res", "/privacy"));
  useEffect(() => {
    a.run(load);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return (
    <div className="page">
      <div className="row">
        <h1 className="spacer">{t(lang, "privacyTitle")}</h1>
        <LangSwitch lang={lang} onChange={onLang} />
      </div>
      <p>{t(lang, updated ? "privacyUpdated" : "privacyIntro")}</p>
      {!policy && !a.error && <p className="hint">{t(lang, "loading")}</p>}
      {policy && <div className="card policy"><RichText text={lang === "ru" ? policy.ru : policy.uz} /></div>}
      {a.error && <p className="error">{a.error}</p>}
      {policy && (
        <div className="policy-accept">
          <GuardButton className="block" busy={a.busy} onClick={() => a.run(async () => {
            try {
              await api("res", "/resident/privacy/accept", { body: { version: policy.version } });
            } catch (e) {
              const now = await api<PrivacyPolicy>("res", "/privacy");
              if (now.version === policy.version) throw e;
              setPolicy(now); // a new version was published while this one was being read
              setUpdated(true);
              return;
            }
            haptic("success");
            onDone();
          })}>
            {t(lang, "privacyAccept")}
          </GuardButton>
        </div>
      )}
    </div>
  );
}

// PrivacyPage: the accepted policy, readable any time, and the way to withdraw the consent.
export function PrivacyPage({ lang, onBack, onRevoked }: { lang: Lang; onBack: () => void; onRevoked: () => void }) {
  const [policy, setPolicy] = useState<PrivacyPolicy | null>(null);
  const [asking, setAsking] = useState(false);
  const a = useAction();
  useEffect(() => {
    a.run(async () => setPolicy(await api<PrivacyPolicy>("res", "/privacy")));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return (
    <div className="page">
      <button className="small secondary" onClick={onBack}>← {t(lang, "back")}</button>
      <h1>{t(lang, "privacyTitle")}</h1>
      <p className="hint">{t(lang, "privacyAccepted")}</p>
      {policy && <div className="card"><RichText text={lang === "ru" ? policy.ru : policy.uz} /></div>}
      {a.error && <p className="error">{a.error}</p>}
      {!asking && <button className="block secondary" onClick={() => setAsking(true)}>{t(lang, "privacyRevoke")}</button>}
      {asking && (
        <div className="card">
          <p>{t(lang, "privacyRevokeAsk")}</p>
          <div className="row">
            <button className="danger" disabled={a.busy}
              onClick={() => a.run(async () => { await api("res", "/resident/privacy/revoke", { method: "POST" }); onRevoked(); })}>{t(lang, "privacyRevoke")}</button>
            <button className="secondary" onClick={() => setAsking(false)}>{t(lang, "back")}</button>
          </div>
        </div>
      )}
    </div>
  );
}
