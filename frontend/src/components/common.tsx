import { useCallback, useEffect, useRef, useState, type MouseEvent, type ReactNode } from "react";
import { api, fileUrl, type Area, type Attachment, type Complex, type Reason, type ReasonKind, type RequestEvent, type UsedMaterial } from "../lib/api";
import { actionLabel, pauseReasons, statusLabel, t, type Lang } from "../lib/i18n";
import { eventDetail, fmtDateTime, unitLabel } from "../lib/format";

export function Photos({ area, items }: { area: Area; items: Attachment[] | null }) {
  if (!items?.length) return null;
  return (
    <div className="photos">
      {items.map((a) => (
        <a key={a.id} href={fileUrl(area, a.id)} target="_blank" rel="noreferrer">
          <img src={fileUrl(area, a.id)} alt="" loading="lazy" />
        </a>
      ))}
    </div>
  );
}

export function Timeline({ events, lang }: { events: RequestEvent[] | null; lang: Lang }) {
  return (
    <ul className="timeline">
      {(events ?? []).map((e) => {
        let comment = eventDetail(e.action, e.comment, lang);
        if (e.action === "pause" && comment) {
          // older events start with the reason code ("no_access ..."); newer ones carry the reason text
          const [code, ...rest] = comment.split(" ");
          if (pauseReasons[code]) comment = [pauseReasons[code][lang], rest.join(" ")].filter(Boolean).join(". ");
        }
        return (
          <li key={e.id}>
            <span className="hint">{fmtDateTime(e.createdAt)}</span> — {actionLabel[e.action]?.[lang] ?? e.action}
            {e.actorName ? <span className="hint"> ({e.actorName})</span> : null}
            {comment ? <div>{comment}</div> : null}
          </li>
        );
      })}
    </ul>
  );
}

// Status tone: needs attention (new, returned) / in progress / done. The label always carries the meaning.
const STATUS_TONE: Record<string, string> = {
  new: "warning", assigned: "violet", in_progress: "info", paused: "neutral",
  resident_review: "info", returned: "danger", closed: "success", cancelled: "neutral",
};

export const statusTone = (status: string) => STATUS_TONE[status] ?? "neutral";

// Staff see "resident_review" from the other side: it is the resident who has to confirm.
const STAFF_STATUS: Record<string, Record<Lang, string>> = {
  resident_review: { uz: "Yashovchi qabulida", ru: "Приёмка жителем" },
};

export const staffStatusLabel = (status: string, lang: Lang = "ru") =>
  STAFF_STATUS[status]?.[lang] ?? statusLabel[status]?.[lang] ?? status;

export function StatusBadge({ status, lang, staff }: { status: string; lang: Lang; staff?: boolean }) {
  const label = staff ? staffStatusLabel(status, lang) : statusLabel[status]?.[lang] ?? status;
  return <span className={`badge tone-${STATUS_TONE[status] ?? "neutral"}`}>{label}</span>;
}

export function Stars({ value, onChange }: { value: number; onChange: (v: number) => void }) {
  return (
    <div className="stars">
      {[1, 2, 3, 4, 5].map((n) => (
        <button key={n} type="button" className={n <= value ? "on" : ""} onClick={() => onChange(n)} aria-label={String(n)}>
          ★
        </button>
      ))}
    </div>
  );
}

// useAsync runs an action, keeps busy/error state, and returns a wrapped callback.
export function useAction() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const run = async (fn: () => Promise<void>) => {
    setBusy(true);
    setError("");
    try {
      await fn();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };
  return { busy, error, setError, run };
}

// useLatest protects a screen from answers that come back out of order (a filter changed while the previous list was loading):
// call it before a request and apply the answer only if the returned check still says true.
export function useLatest() {
  const n = useRef(0);
  return useCallback(() => {
    const my = ++n.current;
    return () => my === n.current;
  }, []);
}

export function UsedMaterials({ items, lang }: { items: UsedMaterial[] | null; lang: Lang }) {
  if (!items?.length) return null;
  return (
    <div>
      <h3>{t(lang, "usedMaterials")}</h3>
      <ul>
        {items.map((m) => (
          <li key={m.materialId}>{lang === "uz" ? m.nameUz : m.nameRu}{m.brand && ` ${m.brand}`} — {String(m.qty).replace(".", ",")} {unitLabel(m.unit, lang)}</li>
        ))}
      </ul>
    </div>
  );
}

// GuardButton never sits grey and silent: when something is missing, a click says what exactly
// (instead of a disabled button the user cannot explain). It is disabled only while the request runs.
export function GuardButton({ missing, onClick, busy, className, children, type = "button" }: {
  missing?: string | false | null;
  onClick?: () => void;
  busy?: boolean;
  className?: string;
  children: ReactNode;
  type?: "button" | "submit";
}) {
  const [shown, setShown] = useState(false);
  useEffect(() => {
    if (!missing) setShown(false);
  }, [missing]);
  const click = (e: MouseEvent) => {
    if (missing) {
      e.preventDefault();
      setShown(true);
      return;
    }
    onClick?.();
  };
  return (
    <>
      <button type={type} className={className} disabled={busy} onClick={click}>{children}</button>
      {missing && shown && <span className="error guard-msg" role="alert">{missing}</span>}
    </>
  );
}

// useReasons loads the reasons the admin set up in "Bot settings → Reasons".
export function useReasons(area: Area, kind: ReasonKind) {
  const [list, setList] = useState<Reason[]>([]);
  useEffect(() => {
    const path = area === "res" ? "/resident/reasons" : `/staff/reasons?kind=${kind}`;
    api<Reason[]>(area, path).then((l) => setList(l ?? [])).catch(() => setList([]));
  }, [area, kind]);
  return list;
}

// ReasonChips: one-tap reasons; multiple=true lets the person pick several.
export function ReasonChips({ reasons, value, onChange, lang, multiple }: {
  reasons: Reason[];
  value: string[];
  onChange: (codes: string[]) => void;
  lang: Lang;
  multiple?: boolean;
}) {
  return (
    <div className="chips" role="group">
      {reasons.map((r) => {
        const on = value.includes(r.code);
        return (
          <button key={r.code} type="button" className={`chip ${on ? "on" : ""}`} aria-pressed={on}
            onClick={() => onChange(multiple ? (on ? value.filter((c) => c !== r.code) : [...value, r.code]) : on ? [] : [r.code])}>
            {lang === "uz" ? r.titleUz : r.titleRu}
          </button>
        );
      })}
    </div>
  );
}

// RichText shows admin-written text safely: paragraphs, "- " bullet lists, **bold**, clickable links and phone numbers.
// No HTML is interpreted — everything is plain text turned into React elements.
const TOKEN = /(https?:\/\/[^\s<>()]+[^\s<>().,;:!?»"'])|(\+?998[\d\s()-]{9,16}\d|\+\d[\d\s()-]{8,16}\d)/g;

function linkify(line: string, keyBase: string): ReactNode[] {
  const out: ReactNode[] = [];
  let last = 0;
  for (const m of line.matchAll(TOKEN)) {
    const i = m.index ?? 0;
    if (i > last) out.push(line.slice(last, i));
    if (m[1]) out.push(<a key={`${keyBase}-${i}`} href={m[1]} target="_blank" rel="noreferrer">{m[1]}</a>);
    else out.push(<a key={`${keyBase}-${i}`} href={`tel:${m[2].replace(/[^+\d]/g, "")}`}>{m[2]}</a>);
    last = i + m[0].length;
  }
  if (last < line.length) out.push(line.slice(last));
  return out;
}

// a line with **bold** parts
const inline = (line: string, key: string): ReactNode[] =>
  line.split(/\*\*(.+?)\*\*/g).flatMap((part, i) => (i % 2 ? [<b key={`${key}-b${i}`}>{part}</b>] : linkify(part, `${key}-${i}`)));

export function RichText({ text }: { text: string }) {
  const blocks = text.replace(/\r/g, "").split(/\n{2,}/).map((b) => b.split("\n"));
  return (
    <div className="rich">
      {blocks.map((lines, bi) => {
        const isList = lines.every((l) => /^\s*[-•*]\s+/.test(l));
        if (isList)
          return (
            <ul key={bi}>
              {lines.map((l, li) => <li key={li}>{inline(l.replace(/^\s*[-•*]\s+/, ""), `${bi}-${li}`)}</li>)}
            </ul>
          );
        return (
          <p key={bi}>
            {lines.map((l, li) => (
              <span key={li}>{li > 0 && <br />}{inline(l, `${bi}-${li}`)}</span>
            ))}
          </p>
        );
      })}
    </div>
  );
}

// useComplexes: the residential complexes (ЖК) the staff member works with (administrators: all). reload() after changes.
export function useComplexes() {
  const [list, setList] = useState<Complex[]>([]);
  const [tick, setTick] = useState(0);
  useEffect(() => {
    api<Complex[]>("staff", "/staff/complexes").then((l) => setList(l ?? [])).catch(() => {});
  }, [tick]);
  return { list, reload: () => setTick((t) => t + 1) };
}

// ComplexChecks: pick the complexes a dispatcher or worker serves.
export function ComplexChecks({ all, value, onChange }: { all: Complex[]; value: number[]; onChange: (v: number[]) => void }) {
  if (!all.length) return <p className="hint">ЖК ещё нет — создайте их в разделе «ЖК и дома».</p>;
  return (
    <div className="chips" role="group" aria-label="ЖК">
      {all.map((c) => {
        const on = value.includes(c.id);
        return (
          <button key={c.id} type="button" className={`chip ${on ? "on" : ""}`} aria-pressed={on}
            onClick={() => onChange(on ? value.filter((x) => x !== c.id) : [...value, c.id])}>
            {c.name}
          </button>
        );
      })}
    </div>
  );
}
