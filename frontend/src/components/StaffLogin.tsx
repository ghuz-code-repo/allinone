import { useCallback, useEffect, useState } from "react";
import { api, ApiError, clearToken, getToken, onSessionOver, setToken, type Area, type Staff } from "../lib/api";
import { getUiLang, LangSwitch, t, type Key, type Lang } from "../lib/i18n";
import { tg } from "../lib/telegram";
import { GuardButton, useAction } from "./common";

type Signed = { token: string; staff: Staff };

// useStaffSession restores the staff session: saved token first, then — inside Telegram — the account bound to this
// Telegram user: a worker gets in without a password, a dispatcher gets their login filled in.
export function useStaffSession(area: Area) {
  const [me, setMe] = useState<Staff | null>(null);
  const [checking, setChecking] = useState(true);
  const [known, setKnown] = useState(""); // the login of the person whose Telegram opened the app
  const [ended, setEnded] = useState(false);

  useEffect(() => onSessionOver(() => { setEnded(true); setMe(null); }), []);

  useEffect(() => {
    (async () => {
      if (getToken(area)) {
        try {
          setMe(await api<Staff>(area, "/staff/me"));
          return;
        } catch {
          /* expired: log in again */
        }
        clearToken(area);
      }
      const app = tg();
      if (!app) return;
      try {
        const r = await api<Signed | { step: "password"; login: string }>(area, "/auth/staff-telegram", { body: { initData: app.initData } });
        if ("step" in r) {
          setKnown(r.login);
          return;
        }
        setToken(area, r.token);
        setMe(r.staff);
      } catch {
        /* Telegram is not linked to staff: show the login form */
      }
    })().finally(() => setChecking(false));
  }, [area]);

  const logout = useCallback(() => {
    clearToken(area);
    setEnded(false);
    setMe(null);
  }, [area]);

  return { me, setMe, checking, logout, known, ended };
}

// RoleRedirect sends a staff member to the app of their role (worker app vs dispatcher cabinet).
export function RoleRedirect({ to }: { to: "/worker" | "/admin" }) {
  useEffect(() => {
    window.location.replace(to + window.location.search);
  }, [to]);
  return <div className="page">…</div>;
}

// SignIn is the site's front page: one login form for all staff, which then opens the app of the person's role.
export function SignIn() {
  const { me, setMe, checking, known, ended } = useStaffSession("staff");
  if (checking) return <div className="page">…</div>;
  if (!me) return <StaffLogin area="staff" title="signInTitle" known={known} ended={ended} onDone={setMe} />;
  return <RoleRedirect to={me.role === "worker" ? "/worker" : "/admin"} />;
}

type NextStep = { step: "code" | "link"; challenge: string; link?: string; qr?: string };

const LOGIN_ERRORS: Record<string, Key> = {
  bad_credentials: "errBadCredentials", bad_code: "errBadCode", code_expired: "errCodeExpired", link_first: "errLinkFirst", code_not_sent: "errCodeNotSent",
};

// StaffLogin is shared by the worker app and the dispatcher cabinet. Workers need a password; dispatchers and
// administrators also a code from Telegram, or the cabinet opened from their own Telegram.
export function StaffLogin({ area, title, known, ended, onDone }: {
  area: Area; title: Key; known?: string; ended?: boolean; onDone: (s: Staff) => void;
}) {
  const [lang, setLang] = useState<Lang>(getUiLang());
  const [login, setLogin] = useState(known ?? "");
  const [password, setPassword] = useState("");
  const [next, setNext] = useState<NextStep | null>(null);
  const [code, setCode] = useState("");
  const a = useAction();

  const call = (path: string, body: unknown) => a.run(async () => {
    try {
      const r = await api<Signed | NextStep>(area, path, { body });
      if ("step" in r) {
        setNext(r);
        setCode("");
        return;
      }
      setToken(area, r.token);
      onDone(r.staff);
    } catch (e) {
      const data = e instanceof ApiError ? e.data : {};
      if (data.code === "locked") throw new Error(`${t(lang, "errLocked")} ${data.minutes ?? 15}`);
      const key = LOGIN_ERRORS[data.code ?? ""];
      throw key ? new Error(t(lang, key)) : e;
    }
  });
  const enter = () => call("/auth/staff", { login, password, initData: tg()?.initData });
  const digits = code.replace(/\D/g, "");

  const head = (text: Key) => (
    <div className="row">
      <h1 className="spacer">{t(lang, text)}</h1>
      <LangSwitch lang={lang} onChange={setLang} />
    </div>
  );

  if (next)
    return (
      <form className="page narrow login" onSubmit={(e) => { e.preventDefault(); call("/auth/staff/code", { challenge: next.challenge, code: digits }); }}>
        {head(next.step === "link" ? "linkStepTitle" : title)}
        {next.step === "link" ? (
          <>
            <p>{t(lang, "linkStepWhy")}</p>
            <h3>1. {t(lang, "linkStep1")}</h3>
            {next.link?.startsWith("http") ? (
              <>
                <a className="btn" href={next.link} target="_blank" rel="noreferrer">{t(lang, "openBot")} ↗</a>
                {next.qr && !tg() && <><p className="hint">{t(lang, "linkStep1Phone")}</p><img className="login-qr" src={next.qr} alt="QR" /></>}
              </>
            ) : <p>{t(lang, "sendToBot")} <code>{next.link}</code></p>}
            <h3>2. {t(lang, "linkStep2")}</h3>
          </>
        ) : <p>{t(lang, "codeSent")}</p>}
        <label htmlFor="login-code">{t(lang, "code")}</label>
        <input id="login-code" className="login-code tnum" value={code} onChange={(e) => setCode(e.target.value.replace(/[^\d ]/g, "").slice(0, 7))}
          inputMode="numeric" autoComplete="one-time-code" autoFocus={next.step === "code"} />
        {a.error && <p className="error" role="alert">{a.error}</p>}
        <div className="stack" style={{ marginTop: 12 }}>
          <GuardButton type="submit" className="block" busy={a.busy} missing={digits.length !== 6 && t(lang, "needCode")}>{t(lang, "enter")}</GuardButton>
          <button type="button" className="block secondary" disabled={a.busy} onClick={enter}>{t(lang, "codeAgain")}</button>
          <button type="button" className="block secondary" disabled={a.busy} onClick={() => { setNext(null); setPassword(""); a.setError(""); }}>← {t(lang, "back")}</button>
        </div>
      </form>
    );

  return (
    <form className="page narrow login" onSubmit={(e) => { e.preventDefault(); enter(); }}>
      {head(title)}
      {ended && <div className="notice">{t(lang, "sessionOver")}</div>}
      {known && login === known && <p className="hint">{t(lang, "telegramKnown")}</p>}
      <label>{t(lang, "login")}</label>
      <input value={login} onChange={(e) => setLogin(e.target.value)} autoComplete="username" autoCapitalize="off" />
      <label>{t(lang, "password")}</label>
      <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" />
      {a.error && <p className="error" role="alert">{a.error}</p>}
      <p className="row"><GuardButton type="submit" className="block" busy={a.busy} missing={(!login || !password) && t(lang, "needLogin")}>{t(lang, "enter")}</GuardButton></p>
    </form>
  );
}

export function TelegramLinkButton({ area, label }: { area: Area; label: string }) {
  const [link, setLink] = useState("");
  const a = useAction();
  if (link)
    return link.startsWith("http") ? (
      <a className="btn" href={link} target="_blank" rel="noreferrer">{label} ↗</a>
    ) : (
      <code title="Отправьте эту команду боту">{link}</code>
    );
  return (
    <button className="small secondary" disabled={a.busy}
      onClick={() => a.run(async () => setLink((await api<{ link: string }>(area, "/staff/me/telegram-link", { body: {} })).link))}>
      {label}
    </button>
  );
}
