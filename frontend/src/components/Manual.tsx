import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import ruText from "../../../docs/STAFF_MANUAL.md?raw";
import uzText from "../../../docs/WORKER_MANUAL_UZ.md?raw";
import type { Lang } from "../lib/i18n";
import { chaptersFor, find, parseManual, search, type Chapter } from "../lib/manual";

// The lessons are the staff manual itself (docs/): edit the .md file and rebuild the frontend.
// Load this file only through Lessons.tsx: the texts are heavy and residents never need them.

const IMAGES: Record<string, string> = Object.fromEntries(
  Object.entries(import.meta.glob<string>("../../../docs/manual/img/*.{png,svg}", { eager: true, query: "?url", import: "default" }))
    .map(([path, url]) => [path.split("/").pop()!, url]));

export type Role = "admin" | "dispatcher" | "worker";

// Own chapters first; the dispatcher also reads how the worker's app works.
const PARTS: Record<Role, string[]> = {
  admin: ["Для всех", "Диспетчеру", "Администратору", "Справочник", "Мастеру"],
  dispatcher: ["Для всех", "Диспетчеру", "Справочник", "Мастеру"],
  worker: ["Для всех", "Мастеру", "Справочник"],
};

const TEXT = {
  ru: { search: "Поиск по учебнику", none: "Ничего не нашлось. Попробуйте другое слово.", all: "Все уроки", close: "Закрыть", zoom: "Увеличить картинку", lessons: "Уроки", missing: "Урок не найден." },
  uz: { search: "Darslikdan qidirish", none: "Hech narsa topilmadi. Boshqa so‘z bilan urinib ko‘ring.", all: "Barcha darslar", close: "Yopish", zoom: "Rasmni kattalashtirish", lessons: "Darslar", missing: "Dars topilmadi." },
};

function useChapters(lang: Lang, role: Role): Chapter[] {
  return useMemo(() => {
    if (role === "worker" && lang === "uz") return parseManual(uzText);
    return chaptersFor(parseManual(ruText), PARTS[role]);
  }, [lang, role]);
}

interface Ctx { chapters: Chapter[]; go: (slug: string) => void; zoom: (src: string) => void; text: (typeof TEXT)["ru"] }

// ManualBook: the whole manual — the list of lessons with a search and the chosen lesson.
export function ManualBook({ lang, role }: { lang: Lang; role: Role }) {
  const chapters = useChapters(lang, role);
  const [at, setAt] = useState<string | null>(null);
  const [query, setQuery] = useState("");
  const text = TEXT[lang];
  useEffect(() => setAt(null), [lang]);

  const parts = [...new Set(chapters.map((c) => c.part))];
  const hits = useMemo(() => search(chapters, query), [chapters, query]);
  const target = at ? find(chapters, at) : null;
  const i = target ? chapters.indexOf(target.chapter) : -1;
  const open = (slug: string) => setAt(slug);

  return (
    <div className={`manual ${target ? "has-lesson" : ""}`}>
      <div className="manual-list">
        <input type="search" value={query} onChange={(e) => setQuery(e.target.value)} placeholder={text.search} aria-label={text.search} />
        {query.trim() ? (
          <div className="manual-hits">
            {!hits.length && <p className="hint">{text.none}</p>}
            {hits.slice(0, 20).map((h) => (
              <button key={h.chapter.slug + h.section.slug} type="button" className="card clickable manual-hit" onClick={() => open(h.section.slug || h.chapter.slug)}>
                <b>{h.section.title || h.chapter.title}</b>
                {h.section.title && <span className="hint">{h.chapter.title}</span>}
                <span className="hint">{h.snippet}</span>
              </button>
            ))}
          </div>
        ) : (
          <nav className="manual-parts" aria-label={text.lessons}>
            {parts.map((p) => (
              <div key={p}>
                <div className="nav-group">{p}</div>
                {chapters.filter((c) => c.part === p).map((c) => (
                  <button key={c.slug} type="button" className={`nav-item ${target?.chapter === c ? "on" : ""}`}
                    aria-current={target?.chapter === c ? "page" : undefined} onClick={() => open(c.slug)}>{c.title}</button>
                ))}
              </div>
            ))}
          </nav>
        )}
      </div>
      {target && (
        <div className="manual-lesson">
          <button type="button" className="small secondary manual-back" onClick={() => setAt(null)}>← {text.all}</button>
          <Lesson chapters={chapters} slug={at!} onGo={open} lang={lang} />
          <div className="row manual-next">
            {i > 0 && <button type="button" className="secondary" onClick={() => open(chapters[i - 1].slug)}>← {chapters[i - 1].title}</button>}
            <span className="spacer" />
            {i < chapters.length - 1 && <button type="button" onClick={() => open(chapters[i + 1].slug)}>{chapters[i + 1].title} →</button>}
          </div>
        </div>
      )}
    </div>
  );
}

// ManualPanel: one lesson over the right side of the screen. The page under it stays as it is, with everything typed in.
export function ManualPanel({ lang, role, slug, onClose }: { lang: Lang; role: Role; slug: string; onClose: () => void }) {
  const chapters = useChapters(lang, role);
  const [at, setAt] = useState(slug);
  useEffect(() => setAt(slug), [slug]);
  useEffect(() => {
    // the enlarged picture is closed first, see Zoom
    const esc = (e: KeyboardEvent) => e.key === "Escape" && !document.querySelector(".lightbox") && onClose();
    window.addEventListener("keydown", esc);
    return () => window.removeEventListener("keydown", esc);
  }, [onClose]);
  return (
    <aside className="cal-detail manual-panel" aria-label={find(chapters, at)?.chapter.title}>
      <div className="cal-detail-head">
        <span className="spacer" />
        <button type="button" className="small secondary" onClick={onClose}>✕ {TEXT[lang].close}</button>
      </div>
      <div className="manual-panel-body"><Lesson chapters={chapters} slug={at} onGo={setAt} lang={lang} /></div>
    </aside>
  );
}

function Lesson({ chapters, slug, onGo, lang }: { chapters: Chapter[]; slug: string; onGo: (slug: string) => void; lang: Lang }) {
  const ref = useRef<HTMLElement>(null);
  const [zoom, setZoom] = useState("");
  const target = find(chapters, slug);
  const section = target?.section.slug ?? "";
  const text = TEXT[lang];

  // Show the asked section, and once more when the pictures above it have taken their place — unless the reader has moved on.
  useEffect(() => {
    const root = ref.current;
    if (!root) return;
    const spot = (section && [...root.querySelectorAll<HTMLElement>("h3")].find((h) => h.dataset.slug === section)) || root;
    const first = spot === root;
    spot.scrollIntoView({ block: "start" });
    let live = !first;
    const stop = () => { live = false; };
    const moves = ["wheel", "touchstart", "keydown", "mousedown"] as const;
    moves.forEach((m) => window.addEventListener(m, stop, { passive: true }));
    Promise.all([...root.querySelectorAll("img")].map((img) => img.decode().catch(() => {}))).then(() => live && spot.scrollIntoView({ block: "start" }));
    return () => { stop(); moves.forEach((m) => window.removeEventListener(m, stop)); };
  }, [chapters, slug, section]);

  if (!target) return <p className="hint">{text.missing}</p>;
  const { chapter } = target;
  const ctx: Ctx = { chapters, go: onGo, zoom: setZoom, text };
  const parts = chapter.sections.filter((s) => s.title);
  return (
    <article className="lesson" ref={ref}>
      <h2>{chapter.title}</h2>
      {parts.length > 2 && (
        <div className="chips">
          {parts.map((s) => (
            <button key={s.slug} type="button" className="chip" onClick={() =>
              [...ref.current!.querySelectorAll<HTMLElement>("h3")].find((h) => h.dataset.slug === s.slug)?.scrollIntoView({ block: "start", behavior: "smooth" })}>
              {s.title}
            </button>
          ))}
        </div>
      )}
      {chapter.sections.map((s) => (
        <section key={s.slug}>
          {s.title && <h3 data-slug={s.slug}>{s.title}</h3>}
          <Blocks lines={s.lines} ctx={ctx} />
        </section>
      ))}
      {zoom && <Zoom src={zoom} onClose={() => setZoom("")} label={text.close} />}
    </article>
  );
}

function Zoom({ src, onClose, label }: { src: string; onClose: () => void; label: string }) {
  useEffect(() => {
    const esc = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", esc);
    return () => window.removeEventListener("keydown", esc);
  }, [onClose]);
  return (
    <div className="lightbox" role="dialog" aria-modal onClick={onClose}>
      <img src={src} alt="" />
      <button type="button" className="lightbox-close" aria-label={label} onClick={onClose}>✕</button>
    </div>
  );
}

// ---------- Markdown of the manual ----------

const PICTURE = /^!\[(.*?)\]\((.+?)\)$|^<img src="(.+?)" alt="(.*?)"/;
const KINDS: [string, RegExp][] = [["table", /^\|/], ["quote", /^>/], ["ul", /^- /], ["ol", /^\d+\. /]];
const kindOf = (line: string) => KINDS.find(([, re]) => re.test(line))?.[0] ?? "";

function Blocks({ lines, ctx }: { lines: string[]; ctx: Ctx }) {
  const out: ReactNode[] = [];
  let i = 0;
  const take = (ok: (line: string) => boolean) => {
    const from = i;
    while (i < lines.length && ok(lines[i])) i++;
    return lines.slice(from, i);
  };
  while (i < lines.length) {
    const line = lines[i];
    const kind = kindOf(line);
    const pic = PICTURE.exec(line);
    if (!line.trim() || line === "---") i++;
    else if (pic) {
      i++;
      const src = IMAGES[(pic[2] ?? pic[3]).split("/").pop()!];
      out.push(
        <button key={i} type="button" className={`lesson-pic ${pic[3] ? "phone" : ""}`} title={ctx.text.zoom} onClick={() => ctx.zoom(src)}>
          <img src={src} alt={pic[1] ?? pic[4]} />
        </button>);
    } else if (line === "<details>") {
      const inner = take((l) => l !== "</details>").slice(1);
      i++;
      const title = /<summary>(.*)<\/summary>/.exec(inner[0])?.[1] ?? "";
      out.push(<details key={i}><summary>{title}</summary><Blocks lines={inner.slice(1)} ctx={ctx} /></details>);
    } else if (kind) {
      const rows = take((l) => kindOf(l) === kind);
      if (kind === "quote") out.push(<div key={i} className="notice"><Blocks lines={rows.map((l) => l.replace(/^> ?/, ""))} ctx={ctx} /></div>);
      else if (kind === "table") out.push(<Table key={i} rows={rows} ctx={ctx} />);
      else {
        const items = rows.map((l, n) => <li key={n}>{inline(l.replace(/^(- |\d+\. )/, ""), ctx)}</li>);
        out.push(kind === "ul" ? <ul key={i}>{items}</ul> : <ol key={i} start={parseInt(rows[0], 10)}>{items}</ol>);
      }
    } else {
      const rows = take((l) => !!l.trim() && !kindOf(l) && !PICTURE.test(l) && !l.startsWith("<"));
      if (!rows.length) i++; // an unknown tag: skipped
      else out.push(<p key={i}>{inline(rows.join(" "), ctx)}</p>);
    }
  }
  return <>{out}</>;
}

function Table({ rows, ctx }: { rows: string[]; ctx: Ctx }) {
  const cells = (row: string) => row.trim().slice(1, -1).split("|").map((c) => c.trim());
  const [head, , ...body] = rows;
  return (
    <div className="lesson-table">
      <table>
        <thead><tr>{cells(head).map((c, n) => <th key={n}>{inline(c, ctx)}</th>)}</tr></thead>
        <tbody>{body.map((r, n) => <tr key={n}>{cells(r).map((c, m) => <td key={m}>{inline(c, ctx)}</td>)}</tr>)}</tbody>
      </table>
    </div>
  );
}

// **bold**, `code`, [link](#anchor), *italic* and mentions of another chapter: "глава 11", "4-bob"
const INLINE = /(\*\*.+?\*\*|`[^`]+`|\[[^\]]+\]\([^)]+\)|\*[^*]+\*|[Гг]лав[аеуы] \d+(?![\d–])|\d+-bob)/;

function inline(text: string, ctx: Ctx): ReactNode[] {
  return text.split(INLINE).map((s, n) => {
    if (n % 2 === 0) return s;
    if (s.startsWith("**")) return <b key={n}>{inline(s.slice(2, -2), ctx)}</b>;
    if (s.startsWith("`")) return <code key={n}>{s.slice(1, -1)}</code>;
    if (s.startsWith("*")) return <i key={n}>{inline(s.slice(1, -1), ctx)}</i>;
    const [, label, href] = /^\[(.+)\]\((.+)\)$/.exec(s) ?? [];
    const num = /\d+/.exec(s)?.[0];
    const slug = href ? href.slice(1) : ctx.chapters.find((c) => c.title.startsWith(`${num}. `))?.slug;
    // a chapter for another role is not in the list: plain text then
    if (!slug || !find(ctx.chapters, slug)) return label ?? s;
    return <button key={n} type="button" className="lesson-link" onClick={() => ctx.go(slug)}>{label ?? s}</button>;
  });
}
