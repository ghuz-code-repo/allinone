import { useEffect, useState } from "react";
import { t, type Lang } from "../lib/i18n";
import type { Role } from "./Manual";

type Manual = typeof import("./Manual");

// The manual is a separate chunk, loaded when somebody opens it. A failure (no network, or the site was updated and
// the old chunk is gone) is shown in place: the page around may hold a half-filled form.
function useManual() {
  const [manual, setManual] = useState<Manual | "failed" | null>(null);
  useEffect(() => {
    let live = true;
    import("./Manual").then((m) => live && setManual(m), () => live && setManual("failed"));
    return () => { live = false; };
  }, []);
  return manual;
}

// Lessons: the whole manual as a page.
export function Lessons({ lang, role }: { lang: Lang; role: Role }) {
  const m = useManual();
  if (m === "failed") return <p className="error">{t(lang, "manualFailed")}</p>;
  return m ? <m.ManualBook lang={lang} role={role} /> : <p className="hint">{t(lang, "loading")}</p>;
}

// LessonPanel: one lesson beside the page it explains.
export function LessonPanel({ lang, role, slug, onClose }: { lang: Lang; role: Role; slug: string; onClose: () => void }) {
  const m = useManual();
  if (m && m !== "failed") return <m.ManualPanel lang={lang} role={role} slug={slug} onClose={onClose} />;
  return (
    <aside className="cal-detail manual-panel">
      <div className="cal-detail-head">
        <span className="spacer">{t(lang, m ? "manualFailed" : "loading")}</span>
        <button type="button" className="small secondary" onClick={onClose}>✕</button>
      </div>
    </aside>
  );
}
