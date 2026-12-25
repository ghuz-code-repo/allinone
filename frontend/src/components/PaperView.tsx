import { useEffect, useRef, useState } from "react";
import { downloadFile, fetchBlob, type Area } from "../lib/api";
import { t, type Lang } from "../lib/i18n";
import { useAction } from "./common";

export interface Paper {
  title: string;
  path: string; // returns a printable page
  body?: unknown; // POST body, if any
  word?: { path: string; filename: string };
}

// PaperView shows a generated document over the page. A frame instead of a new tab: pop-up blockers do not touch it
// and it also works inside Telegram.
export function PaperView({ area, paper, lang = "ru", onClose }: { area: Area; paper: Paper; lang?: Lang; onClose: () => void }) {
  const [url, setUrl] = useState("");
  const frame = useRef<HTMLIFrameElement>(null);
  const a = useAction();
  useEffect(() => {
    let made = "";
    let gone = false;
    a.run(async () => {
      const blob = await fetchBlob(area, paper.path, { body: paper.body });
      if (gone) return;
      made = URL.createObjectURL(blob);
      setUrl(made);
    });
    const esc = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", esc);
    return () => {
      gone = true;
      if (made) URL.revokeObjectURL(made);
      window.removeEventListener("keydown", esc);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [area, paper]);
  return (
    <div className="overlay" role="dialog" aria-modal="true" aria-label={paper.title}>
      <div className="overlay-bar row">
        <b className="spacer clamp">{paper.title}</b>
        <button className="small" disabled={!url} onClick={() => frame.current?.contentWindow?.print()}>{t(lang, "print")}</button>
        {paper.word && (
          <button className="small secondary" disabled={a.busy}
            onClick={() => a.run(() => downloadFile(area, paper.word!.path, paper.word!.filename, "GET"))}>⬇ Word</button>
        )}
        <button className="small secondary" onClick={onClose}>{t(lang, "close")}</button>
      </div>
      {a.error && <p className="error" style={{ padding: "0 16px" }}>{a.error}</p>}
      {url ? <iframe ref={frame} src={url} title={paper.title} /> : !a.error && <p className="hint" style={{ padding: 16 }}>{t(lang, "loading")}</p>}
    </div>
  );
}
