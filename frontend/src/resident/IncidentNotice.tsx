import { useState, type ReactNode } from "react";
import type { Incident } from "../lib/api";
import { t, type Lang } from "../lib/i18n";
import { fmtDateFull } from "../lib/format";
import { useAction } from "../components/common";

// IncidentNotice: one line (icon, title, "✓ we will notify") that opens to details and the follow button.
// The follow state comes from the server list, so it is the same on every screen.
export function IncidentNotice({ i, lang, open, label, onFollow, children }: {
  i: Incident;
  lang: Lang;
  open?: boolean;
  label?: string; // e.g. "This problem is already known"
  onFollow: (id: number) => Promise<void>;
  children?: ReactNode;
}) {
  const a = useAction();
  const title = lang === "uz" ? i.titleUz : i.titleRu;
  const body = lang === "uz" ? i.bodyUz : i.bodyRu;
  const incident = i.kind === "incident";
  return (
    <details className={`notice incident ${incident ? "danger" : ""}`} open={open}>
      <summary>
        <span aria-hidden>{incident ? "⚠️" : "📢"}</span>
        <b className="spacer">{label ? `${label}: ${title}` : title}</b>
        {i.following && <span className="tag">{t(lang, "followingShort")}</span>}
        <span className="chev" aria-hidden>▶</span>
      </summary>
      <div className="incident-body">
        {body && <div>{body}</div>}
        {i.endsAt && <div className="hint">{t(lang, "until")}: {fmtDateFull(i.endsAt, lang)}</div>}
        {incident && (i.following ? (
          <p className="success" style={{ margin: "8px 0 0" }}>{t(lang, "willNotify")}</p>
        ) : (
          <p style={{ margin: "8px 0 0" }}>
            <button className="block secondary" disabled={a.busy} onClick={() => a.run(() => onFollow(i.id))}>
              {t(lang, "notifyWhenFixed")}
            </button>
          </p>
        ))}
        {a.error && <p className="error">{a.error}</p>}
        {children}
      </div>
    </details>
  );
}

const SHOWN = 2;

// IncidentList: incidents first, then announcements; more than two fold behind "Show N more".
export function IncidentList({ list, lang, onFollow }: { list: Incident[]; lang: Lang; onFollow: (id: number) => Promise<void> }) {
  const [all, setAll] = useState(false);
  if (list.length === 0) return null;
  const sorted = [...list].sort((x, y) => (x.kind === "incident" ? 0 : 1) - (y.kind === "incident" ? 0 : 1));
  const shown = all ? sorted : sorted.slice(0, SHOWN);
  return (
    <div className="incident-list">
      {shown.map((i) => <IncidentNotice key={i.id} i={i} lang={lang} open={list.length === 1} onFollow={onFollow} />)}
      {sorted.length > SHOWN && (
        <button className="small secondary" onClick={() => setAll(!all)}>
          {all ? t(lang, "showLess") : `${t(lang, "showMoreNotices")} (${sorted.length - SHOWN})`}
        </button>
      )}
    </div>
  );
}
