import { useCallback, useEffect, useState } from "react";
import { api, type PremiseMember } from "../lib/api";
import { t, type Lang } from "../lib/i18n";
import { fmtDateFull, fmtPhone, premiseLabel } from "../lib/format";
import { tg } from "../lib/telegram";
import { useAction } from "../components/common";
import type { Premise } from "./ResidentApp";

const ROLE_KEY = { owner: "roleOwner", family: "roleFamily", tenant: "roleTenant" } as const;

// Members: the owner invites family members and tenants with a one-time bot link and closes access.
export function Members({ lang, premises, onBack }: { lang: Lang; premises: Premise[]; onBack: () => void }) {
  const [premiseId, setPremiseId] = useState(premises[0]?.id ?? 0);
  const [members, setMembers] = useState<PremiseMember[] | null>(null);
  const [invite, setInvite] = useState<{ link: string; role: string; expiresAt: string } | null>(null);
  const [copied, setCopied] = useState(false);
  const a = useAction();

  const load = useCallback(() => {
    if (!premiseId) return;
    api<PremiseMember[]>("res", `/resident/premises/${premiseId}/members`).then((l) => setMembers(l ?? [])).catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [premiseId]);
  useEffect(() => { setInvite(null); load(); }, [load]);

  const create = (role: "family" | "tenant") =>
    a.run(async () => {
      setCopied(false);
      setInvite(await api("res", `/resident/premises/${premiseId}/invites`, { body: { role } }));
    });

  const share = (link: string) => {
    const url = `https://t.me/share/url?url=${encodeURIComponent(link)}&text=${encodeURIComponent(t(lang, "inviteReady"))}`;
    const app = tg();
    if (app?.openTelegramLink) app.openTelegramLink(url);
    else window.open(url, "_blank");
  };

  const errorText = a.error === "only_owner" ? t(lang, "onlyOwner") : a.error;

  return (
    <div className="page">
      <button className="small secondary" onClick={onBack}>← {t(lang, "back")}</button>
      <h1>{t(lang, "residents")}</h1>
      <p className="hint">{t(lang, "residentsHint")}</p>

      {premises.length > 1 && (
        <select value={premiseId} onChange={(e) => setPremiseId(Number(e.target.value))}>
          {premises.map((p) => (
            <option key={p.id} value={p.id}>{premiseLabel({ houseName: p.house, premiseNumber: p.number, premiseKind: p.kind }, lang)}</option>
          ))}
        </select>
      )}

      <div className="stack" style={{ marginTop: 10 }}>
        <button className="block" disabled={a.busy} onClick={() => create("family")}>👨‍👩‍👧 {t(lang, "inviteFamily")}</button>
        <button className="block secondary" disabled={a.busy} onClick={() => create("tenant")}>🔑 {t(lang, "inviteTenant")}</button>
      </div>

      {invite && (
        <div className="notice">
          <b>{t(lang, "inviteReady")} ({t(lang, ROLE_KEY[invite.role as "family" | "tenant"])})</b>
          <div className="invite-link">{invite.link}</div>
          <div className="hint">{t(lang, "inviteValid")}: {fmtDateFull(invite.expiresAt, lang)}</div>
          <div className="row" style={{ marginTop: 8 }}>
            <button onClick={() => share(invite.link)}>{t(lang, "share")}</button>
            <button className="secondary" onClick={() => navigator.clipboard?.writeText(invite.link).then(() => setCopied(true))}>
              {copied ? `✓ ${t(lang, "copied")}` : t(lang, "copy")}
            </button>
          </div>
        </div>
      )}

      <h2>{t(lang, "whoHasAccess")}</h2>
      {members?.map((m) => (
        <div key={m.residentId} className="card row">
          <div className="spacer">
            <b>{m.name}</b>{m.me && <span className="hint"> ({t(lang, "you")})</span>}
            <div className="hint">{t(lang, ROLE_KEY[m.role])}{m.phone ? ` · ${fmtPhone(m.phone)}` : ""}</div>
          </div>
          {m.role !== "owner" && (
            <button className="small secondary" disabled={a.busy}
              onClick={() => window.confirm(`${t(lang, "confirmRevoke")} ${m.name}`) &&
                a.run(async () => { await api("res", `/resident/premises/${premiseId}/members/${m.residentId}`, { method: "DELETE" }); load(); })}>
              {t(lang, "revoke")}
            </button>
          )}
        </div>
      ))}
      {errorText && <p className="error">{errorText}</p>}
    </div>
  );
}
