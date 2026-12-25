import { useCallback, useEffect, useState } from "react";
import { api, ApiError, clearToken, getToken, setToken, type FAQItem, type Incident, type Request, type UsefulLink } from "../lib/api";
import { getUiLang, LangSwitch, statusLabel, t, type Lang } from "../lib/i18n";
import { tg } from "../lib/telegram";
import { fmtDateTime, fmtSum, premiseLabel, priceLabel } from "../lib/format";
import { RichText, StatusBadge, useAction } from "../components/common";
import { MediaGallery } from "../components/Media";
import { LinkAccount } from "./LinkAccount";
import { NewRequest } from "./NewRequest";
import { RequestView } from "./RequestView";
import { IncidentList } from "./IncidentNotice";
import { Members } from "./Members";
import { MyHouse } from "./MyHouse";
import { PrivacyPage, PrivacyStep } from "./Privacy";

export interface Premise {
  id: number;
  houseId: number;
  house: string;
  number: string;
  kind: string;
  entrance: string | null;
  floor: number | null;
  verified: boolean;
  role: "owner" | "family" | "tenant";
}

export interface Profile {
  id: number;
  firstName: string;
  phone: string | null;
  language: Lang;
  premises: Premise[];
  pendingVerifications: number;
  privacyAccepted: boolean;
}

export interface PublicPrice {
  id: number;
  titleUz: string;
  titleRu: string;
  category: string;
  categoryUz: string;
  priceType: string;
  price: number;
  unit: string;
  durationMin: number;
  nodeId: number; // catalog problem that orders the service; 0 = order the service directly
}

type Screen = { name: "home" } | { name: "link" } | { name: "new"; service?: PublicPrice } | { name: "faq" } | { name: "payments" }
  | { name: "prices" } | { name: "house" } | { name: "utilities" } | { name: "members" } | { name: "privacy" } | { name: "request"; id: number };

interface MeResponse {
  profile: Profile;
  devAuth: boolean;
  dispatcherPhone: string;
  usefulLinks: UsefulLink[];
}

export function ResidentApp() {
  const [authed, setAuthed] = useState(!!getToken("res"));
  const [authError, setAuthError] = useState("");

  // Inside Telegram: exchange signed initData for a session token on every launch.
  useEffect(() => {
    const app = tg();
    if (!app) return;
    api<{ token: string }>("res", "/auth/telegram", { body: { initData: app.initData } })
      .then((r) => {
        setToken("res", r.token);
        setAuthed(true);
      })
      .catch((e) => setAuthError(e.message));
  }, []);

  const logout = useCallback(() => {
    clearToken("res");
    setAuthed(false);
  }, []);

  if (!authed) return <DevLogin onDone={() => setAuthed(true)} error={authError} />;
  return <ResidentHome onLogout={logout} />;
}

// DevLogin is shown outside Telegram. Works only when the backend runs with DEV_AUTH=true.
function DevLogin({ onDone, error }: { onDone: () => void; error: string }) {
  const [lang, setLang] = useState<Lang>(getUiLang());
  const [id, setId] = useState("1001");
  const [name, setName] = useState("Test");
  const a = useAction();
  if (error === "blocked") return <Blocked lang={lang} />;
  if (tg()) return <div className="page">{error ? <p className="error">{error}</p> : t(lang, "loading")}</div>;
  return (
    <div className="page narrow">
      <div className="row">
        <p className="spacer">{t(lang, "openInTelegram")}</p>
        <LangSwitch lang={lang} onChange={setLang} />
      </div>
      <h2>{t(lang, "devLogin")}</h2>
      <label>{t(lang, "devId")}</label>
      <input value={id} onChange={(e) => setId(e.target.value)} inputMode="numeric" />
      <label>{t(lang, "name")}</label>
      <input value={name} onChange={(e) => setName(e.target.value)} />
      {a.error && <p className="error">{a.error}</p>}
      <p>
        <button
          className="block"
          disabled={a.busy}
          onClick={() =>
            a.run(async () => {
              const r = await api<{ token: string }>("res", "/auth/telegram", {
                body: { devUser: { id: Number(id), first_name: name, language_code: lang } },
              });
              setToken("res", r.token);
              onDone();
            })
          }
        >
          {t(lang, "enter")}
        </button>
      </p>
    </div>
  );
}

// Blocked: the management company closed the app to this person.
function Blocked({ lang }: { lang: Lang }) {
  return <div className="page narrow"><div className="notice warning">{t(lang, "accountBlocked")}</div></div>;
}

function ResidentHome({ onLogout }: { onLogout: () => void }) {
  const [profile, setProfile] = useState<Profile | null>(null);
  const [devAuth, setDevAuth] = useState(false);
  const [extra, setExtra] = useState<Omit<MeResponse, "profile" | "devAuth">>({ dispatcherPhone: "", usefulLinks: [] });
  const [requests, setRequests] = useState<Request[]>([]);
  const [incidents, setIncidents] = useState<Incident[]>([]);
  const [error, setError] = useState("");
  const initialRequest = Number(new URLSearchParams(window.location.search).get("r"));
  const [screen, setScreen] = useState<Screen>(initialRequest ? { name: "request", id: initialRequest } : { name: "home" });

  const load = useCallback(async () => {
    try {
      const me = await api<MeResponse>("res", "/resident/me");
      setProfile(me.profile);
      setDevAuth(me.devAuth);
      setExtra({ dispatcherPhone: me.dispatcherPhone ?? "", usefulLinks: me.usefulLinks ?? [] });
      if (!me.profile.privacyAccepted) return; // the rest of the API is closed until then
      setRequests(await api<Request[]>("res", "/resident/requests"));
      setIncidents((await api<Incident[]>("res", "/resident/incidents")) ?? []);
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) onLogout();
      else if (e instanceof ApiError && e.message === "privacy_required") setProfile((p) => p && { ...p, privacyAccepted: false });
      else setError(e instanceof Error ? e.message : String(e));
    }
  }, [onLogout]);

  useEffect(() => {
    load();
  }, [load]);

  // following an incident updates the shared list, so the state is the same on every screen
  const followIncident = async (id: number) => {
    await api("res", `/resident/incidents/${id}/follow`, { body: {} });
    setIncidents((l) => l.map((i) => (i.id === id ? { ...i, following: true } : i)));
  };

  if (error === "blocked") return <Blocked lang={profile?.language ?? getUiLang()} />;
  if (error) return <div className="page"><p className="error">{error}</p></div>;
  if (!profile) return <div className="page">…</div>;
  const lang: Lang = profile.language === "ru" ? "ru" : "uz";

  const switchLang = async (l: Lang) => {
    await api("res", "/resident/language", { body: { language: l } });
    load();
  };

  if (!profile.privacyAccepted) return <PrivacyStep lang={lang} onLang={switchLang} onDone={load} />;
  if (!profile.phone) return <PhoneStep lang={lang} devAuth={devAuth} onDone={load} />;
  if (profile.premises.length === 0 || screen.name === "link")
    return (
      <LinkAccount
        lang={lang}
        canGoBack={profile.premises.length > 0}
        pending={profile.pendingVerifications}
        onBack={() => setScreen({ name: "home" })}
        onDone={() => {
          setScreen({ name: "home" });
          load();
        }}
      />
    );
  if (screen.name === "new")
    return (
      <NewRequest
        lang={lang}
        premises={profile.premises}
        incidents={incidents}
        onFollowIncident={followIncident}
        service={screen.service}
        onBack={() => setScreen(screen.service ? { name: "prices" } : { name: "home" })}
        onCreated={(id) => {
          load();
          setScreen({ name: "request", id });
        }}
      />
    );
  if (screen.name === "privacy")
    return <PrivacyPage lang={lang} onBack={() => setScreen({ name: "home" })} onRevoked={() => { setScreen({ name: "home" }); load(); }} />;
  if (screen.name === "house") return <MyHouse lang={lang} onBack={() => setScreen({ name: "home" })} />;
  if (screen.name === "utilities")
    return <Utilities lang={lang} links={extra.usefulLinks} onBack={() => setScreen({ name: "home" })} />;
  if (screen.name === "members")
    return <Members lang={lang} premises={profile.premises.filter((p) => p.verified && p.role === "owner")} onBack={() => setScreen({ name: "home" })} />;
  if (screen.name === "prices")
    return <Prices lang={lang} onBack={() => setScreen({ name: "home" })} onOrder={(service) => setScreen({ name: "new", service })} />;
  if (screen.name === "faq") return <FAQ lang={lang} onBack={() => setScreen({ name: "home" })} />;
  if (screen.name === "payments")
    return <Payments lang={lang} onBack={() => setScreen({ name: "home" })} onOpen={(id) => setScreen({ name: "request", id })} />;
  if (screen.name === "request")
    return <RequestView lang={lang} id={screen.id} onBack={() => { setScreen({ name: "home" }); load(); }} />;

  const finished = (r: Request) => r.status === "closed" || r.status === "cancelled";
  const open = requests.filter((r) => !finished(r));
  const done = requests.filter(finished);
  const card = (r: Request) => (
    <div key={r.id} className="card clickable" onClick={() => setScreen({ name: "request", id: r.id })}>
      <div className="row">
        <b className="spacer">№{r.id} · {(lang === "uz" ? r.categoryUz : r.categoryRu) ?? r.description.slice(0, 40)}</b>
        <StatusBadge status={r.status} lang={lang} />
      </div>
      <div className="hint">{premiseLabel(r, lang)} · {fmtDateTime(r.createdAt)}</div>
    </div>
  );

  return (
    <div className="page">
      <div className="row">
        <h1 className="spacer">Allinone</h1>
        <button className="small secondary" onClick={() => switchLang(lang === "uz" ? "ru" : "uz")}>
          {lang === "uz" ? "RU" : "UZ"}
        </button>
      </div>

      {profile.premises.map((p) => (
        <div key={p.id} className="hint">
          {premiseLabel({ houseName: p.house, premiseNumber: p.number, premiseKind: p.kind }, lang)}
          {!p.verified && <> · <b>{t(lang, "notVerified")}</b></>}
        </div>
      ))}
      <IncidentList list={incidents} lang={lang} onFollow={followIncident} />
      <button className="block" style={{ marginTop: 12 }} onClick={() => setScreen({ name: "new" })}>{t(lang, "newRequest")}</button>
      {extra.dispatcherPhone && (
        <a className="btn block secondary" style={{ marginTop: 8 }} href={`tel:${extra.dispatcherPhone.replace(/[^+\d]/g, "")}`}>
          📞 {t(lang, "callDispatcher")}
        </a>
      )}
      <div className="tiles">
        {profile.premises.some((p) => p.verified) && <button onClick={() => setScreen({ name: "house" })}>🏠 {t(lang, "myHouse")}</button>}
        <button onClick={() => setScreen({ name: "prices" })}>{t(lang, "prices")}</button>
        <button onClick={() => setScreen({ name: "payments" })}>{t(lang, "payments")}</button>
        {extra.usefulLinks.length > 0 && <button onClick={() => setScreen({ name: "utilities" })}>{t(lang, "utilities")}</button>}
        <button onClick={() => setScreen({ name: "faq" })}>{t(lang, "faq")}</button>
        {profile.premises.some((p) => p.verified && p.role === "owner") && (
          <button onClick={() => setScreen({ name: "members" })}>{t(lang, "residents")}</button>
        )}
        <button onClick={() => setScreen({ name: "link" })}>{t(lang, "addPremise")}</button>
      </div>

      <h2>{t(lang, "myRequests")}</h2>
      {requests.length === 0 && <p className="hint">{t(lang, "noRequests")}</p>}
      {open.map(card)}
      {open.length === 0 && done.length > 0 && <p className="hint">{t(lang, "noActive")}</p>}
      {done.length > 0 && (
        <details>
          <summary className="hint">{t(lang, "finished")} ({done.length})</summary>
          {done.slice(0, 20).map(card)}
        </details>
      )}
      <p><button className="small secondary" onClick={() => setScreen({ name: "privacy" })}>{t(lang, "privacyTitle")}</button></p>
    </div>
  );
}

// PhoneStep: the first visit. Inside Telegram the phone is shared right here (the contact goes to the bot,
// which saves it); the app then waits until the number is known and goes on to the cadastral number.
function PhoneStep({ lang, devAuth, onDone }: { lang: Lang; devAuth: boolean; onDone: () => void }) {
  const [phone, setPhone] = useState("+998");
  const [state, setState] = useState<"" | "waiting" | "denied">("");
  const a = useAction();
  const app = tg();
  const canAsk = !!app?.requestContact && (app.isVersionAtLeast?.("6.9") ?? true);

  const share = () => {
    app?.requestContact?.((shared) => {
      if (!shared) {
        setState("denied");
        return;
      }
      setState("waiting");
      let tries = 0;
      const poll = async () => {
        tries++;
        try {
          const me = await api<MeResponse>("res", "/resident/me");
          if (me.profile.phone) return onDone();
        } catch {
          /* try again */
        }
        if (tries < 20) setTimeout(poll, 1000);
        else setState("denied");
      };
      setTimeout(poll, 800);
    });
  };

  return (
    <div className="page narrow">
      <h1>{t(lang, "phoneTitle")}</h1>
      <p>{t(lang, "phoneNeeded")}</p>
      {canAsk && state !== "waiting" && <button className="block" onClick={share}>{t(lang, "phoneShare")}</button>}
      {state === "waiting" && <p className="hint">{t(lang, "phoneWaiting")}</p>}
      {(state === "denied" || (app && !canAsk)) && (
        <>
          <p className="hint">{t(lang, "phoneDenied")}</p>
          <button className="block secondary" onClick={() => app?.close()}>{t(lang, "openBotChat")}</button>
        </>
      )}
      {devAuth && (
        <>
          <label>{t(lang, "phoneDev")}</label>
          <input value={phone} onChange={(e) => setPhone(e.target.value)} inputMode="tel" />
          {a.error && <p className="error">{a.error}</p>}
          <p>
            <button className="block" disabled={a.busy}
              onClick={() => a.run(async () => { await api("res", "/resident/phone", { body: { phone } }); onDone(); })}>
              {t(lang, "save")}
            </button>
          </p>
        </>
      )}
    </div>
  );
}

// Utilities: links the admin set up (supplier sites, payment pages by personal account, official bots).
function Utilities({ lang, links, onBack }: { lang: Lang; links: UsefulLink[]; onBack: () => void }) {
  return (
    <div className="page">
      <button className="small secondary" onClick={onBack}>← {t(lang, "back")}</button>
      <h1>{t(lang, "utilities")}</h1>
      <p className="hint">{t(lang, "utilitiesHint")}</p>
      {links.map((l) => (
        <a key={l.url} className="card clickable link-card" href={l.url} target="_blank" rel="noreferrer">
          <b>{lang === "uz" ? l.titleUz : l.titleRu}</b>
          <span className="hint">{l.url.replace(/^https?:\/\//, "").replace(/\/$/, "")}</span>
        </a>
      ))}
    </div>
  );
}

function FAQ({ lang, onBack }: { lang: Lang; onBack: () => void }) {
  const [items, setItems] = useState<FAQItem[] | null>(null);
  useEffect(() => {
    api<FAQItem[]>("res", "/resident/faq").then((l) => setItems(l ?? [])).catch(() => setItems([]));
  }, []);
  return (
    <div className="page">
      <button className="small secondary" onClick={onBack}>← {t(lang, "back")}</button>
      <h1>{t(lang, "faq")}</h1>
      {!items && <p>{t(lang, "loading")}</p>}
      {items?.map((f) => (
        <details key={f.id} className="card">
          <summary><b>{lang === "uz" ? f.questionUz : f.questionRu}</b></summary>
          <RichText text={lang === "uz" ? f.answerUz : f.answerRu} />
          <MediaGallery area="res" items={f.media} lang={lang} />
        </details>
      ))}
    </div>
  );
}

// Prices: the public price list grouped by category; "Order" opens a request for the service.
function Prices({ lang, onBack, onOrder }: { lang: Lang; onBack: () => void; onOrder: (p: PublicPrice) => void }) {
  const [items, setItems] = useState<PublicPrice[] | null>(null);
  useEffect(() => {
    api<PublicPrice[]>("res", "/resident/prices").then((l) => setItems(l ?? [])).catch(() => setItems([]));
  }, []);
  const cat = (p: PublicPrice) => (lang === "uz" && p.categoryUz ? p.categoryUz : p.category);
  const groups = [...new Set((items ?? []).map(cat))];
  return (
    <div className="page">
      <button className="small secondary" onClick={onBack}>← {t(lang, "back")}</button>
      <h1>{t(lang, "prices")}</h1>
      <div className="notice">{t(lang, "pricesHint")}</div>
      {!items && <p>{t(lang, "loading")}</p>}
      {items?.length === 0 && <p className="hint">{t(lang, "pricesEmpty")}</p>}
      {groups.map((g) => (
        <div key={g}>
          {g && <h3>{g}</h3>}
          {items!.filter((p) => cat(p) === g).map((p) => (
            <div key={p.id} className="card price-item">
              <div className="spacer">
                <div>{lang === "uz" ? p.titleUz : p.titleRu}</div>
                <b>{priceLabel(p.priceType, p.price, p.unit, lang)}</b>
              </div>
              <button className="small" onClick={() => onOrder(p)}>{t(lang, "order")}</button>
            </div>
          ))}
        </div>
      ))}
    </div>
  );
}

interface PaymentsData {
  balances: { premiseId: number; balance: { debt: number; updatedAt: string } | null }[];
  requests: Request[];
}

function Payments({ lang, onBack, onOpen }: { lang: Lang; onBack: () => void; onOpen: (id: number) => void }) {
  const [data, setData] = useState<PaymentsData | null>(null);
  useEffect(() => {
    api<PaymentsData>("res", "/resident/payments").then(setData).catch(() => setData({ balances: [], requests: [] }));
  }, []);
  return (
    <div className="page">
      <button className="small secondary" onClick={onBack}>← {t(lang, "back")}</button>
      <h1>{t(lang, "payments")}</h1>
      {!data && <p>{t(lang, "loading")}</p>}
      {data && data.balances.every((b) => !b.balance) && <div className="notice">{t(lang, "balanceUnavailable")}</div>}
      {data?.balances.filter((b) => b.balance).map((b) => (
        <div key={b.premiseId} className="card">{fmtSum(b.balance!.debt, lang)}</div>
      ))}
      <h2>{t(lang, "paidServices")}</h2>
      {data && data.requests.length === 0 && <p className="hint">{t(lang, "noPaid")}</p>}
      {data?.requests.map((r) => (
        <div key={r.id} className="card clickable" onClick={() => onOpen(r.id)}>
          <div className="row">
            <b className="spacer">№{r.id} · {(lang === "uz" ? r.categoryUz : r.categoryRu) ?? ""}</b>
            {r.finalPrice != null && <b>{fmtSum(r.finalPrice, lang)}</b>}
          </div>
          <div className="hint">
            {fmtDateTime(r.createdAt)} ·{" "}
            {r.paymentStatus === "paid" ? `✓ ${t(lang, "paidOk")}` : r.paymentStatus === "pending" ? t(lang, "paymentPending") : statusText(r.status, lang)}
          </div>
        </div>
      ))}
    </div>
  );
}

const statusText = (s: string, lang: Lang) => statusLabel[s]?.[lang] ?? s;
