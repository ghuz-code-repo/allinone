import { useEffect, useState } from "react";
import { api, fileUrl, uploadMedia, type Area, type Media, type MediaOwner } from "../lib/api";
import { t, type Lang } from "../lib/i18n";

const kindOf = (m: { mime: string }) => (m.mime.startsWith("image/") ? "image" : m.mime.startsWith("video/") ? "video" : "file");

export const fmtSize = (n: number) =>
  n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1).replace(".", ",")} МБ` : `${Math.max(1, Math.round(n / 1024))} КБ`;

// MediaGallery shows the photos, videos and PDF files of a FAQ answer or a "My house" section.
// Photos open full screen inside the app; videos play in place.
export function MediaGallery({ area, items, lang }: { area: Area; items?: Media[] | null; lang: Lang }) {
  const [open, setOpen] = useState<number | null>(null);
  if (!items?.length) return null;
  const images = items.filter((m) => kindOf(m) === "image");
  const videos = items.filter((m) => kindOf(m) === "video");
  const files = items.filter((m) => kindOf(m) === "file");
  return (
    <div className="media">
      {images.length > 0 && (
        <div className={`media-grid ${images.length === 1 ? "single" : ""}`}>
          {images.map((m, i) => (
            <button key={m.id} type="button" className="media-thumb" onClick={() => setOpen(i)} aria-label={m.name || t(lang, "mediaOpen")}>
              <img src={fileUrl(area, m.id)} alt={m.name} loading="lazy" />
            </button>
          ))}
        </div>
      )}
      {videos.map((m) => (
        <video key={m.id} className="media-video" src={fileUrl(area, m.id)} controls playsInline preload="metadata" />
      ))}
      {files.map((m) => (
        <a key={m.id} className="media-file" href={fileUrl(area, m.id)} target="_blank" rel="noreferrer">
          <span aria-hidden>📄</span>
          <span className="spacer">{m.name || "PDF"}</span>
          <span className="hint">{fmtSize(m.size)}</span>
        </a>
      ))}
      {open !== null && images[open] && (
        <Lightbox area={area} images={images} index={open} onIndex={setOpen} onClose={() => setOpen(null)} lang={lang} />
      )}
    </div>
  );
}

function Lightbox({ area, images, index, onIndex, onClose, lang }: {
  area: Area; images: Media[]; index: number; onIndex: (i: number) => void; onClose: () => void; lang: Lang;
}) {
  const go = (d: number) => onIndex((index + d + images.length) % images.length);
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
      if (e.key === "ArrowRight") go(1);
      if (e.key === "ArrowLeft") go(-1);
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  });
  const [x0, setX0] = useState<number | null>(null);
  return (
    <div className="lightbox" role="dialog" aria-modal onClick={onClose}
      onTouchStart={(e) => setX0(e.touches[0].clientX)}
      onTouchEnd={(e) => {
        if (x0 === null) return;
        const dx = e.changedTouches[0].clientX - x0;
        if (Math.abs(dx) > 50) go(dx < 0 ? 1 : -1);
        setX0(null);
      }}>
      <img src={fileUrl(area, images[index].id)} alt={images[index].name} />
      <button type="button" className="lightbox-close" onClick={onClose} aria-label={t(lang, "mediaClose")}>✕</button>
      {images.length > 1 && (
        <>
          <button type="button" className="lightbox-nav prev" onClick={(e) => { e.stopPropagation(); go(-1); }} aria-label="←">‹</button>
          <button type="button" className="lightbox-nav next" onClick={(e) => { e.stopPropagation(); go(1); }} aria-label="→">›</button>
          <span className="lightbox-count">{index + 1} / {images.length}</span>
        </>
      )}
    </div>
  );
}

// ---------- admin side ----------

const ACCEPT = "image/jpeg,image/png,image/webp,image/gif,video/mp4,video/webm,video/quicktime,.mov,application/pdf";
const MAX_FILES = 10;
const limitMB = (f: File) => (f.type.startsWith("video/") || /\.mov$/i.test(f.name) ? 50 : f.type === "application/pdf" ? 20 : 15);

// checkFile catches the obvious problems before a long upload starts; the server checks again by content.
function checkFile(f: File): string {
  const okType = /^(image\/(jpeg|png|webp|gif)|video\/(mp4|webm|quicktime)|application\/pdf)$/.test(f.type) || /\.mov$/i.test(f.name);
  if (!okType) return `«${f.name}»: можно фото (JPEG, PNG, WebP, GIF), видео (MP4, WebM, MOV) или PDF`;
  if (f.size > limitMB(f) << 20) return `«${f.name}»: больше ${limitMB(f)} МБ`;
  return "";
}

type Upload = { key: string; name: string; progress: number; error?: string };

// uploadQueued sends the files chosen while the section did not exist yet; onDone drops each sent file
// from the queue, so a retry after an error does not upload it twice.
export async function uploadQueued(owner: MediaOwner, ownerId: number, files: File[], onDone: (f: File) => void) {
  for (const f of files) {
    await uploadMedia(owner, ownerId, f);
    onDone(f);
  }
}

// MediaEditor: attach photos, videos and PDF files. For an item that is not saved yet the files wait
// in `queued` and the parent uploads them right after saving (uploadQueued).
export function MediaEditor({ owner, ownerId, items, onChange, queued, onQueued }: {
  owner: MediaOwner;
  ownerId: number;
  items: Media[];
  onChange: (items: Media[]) => void;
  queued: File[];
  onQueued: (files: File[]) => void;
}) {
  const [uploads, setUploads] = useState<Upload[]>([]);
  const [error, setError] = useState("");
  const total = items.length + queued.length + uploads.filter((u) => !u.error).length;

  const pick = async (list: FileList | null) => {
    setError("");
    const files = Array.from(list ?? []);
    const bad = files.map(checkFile).filter(Boolean);
    const good = files.filter((f) => !checkFile(f)).slice(0, Math.max(0, MAX_FILES - total));
    if (bad.length) setError(bad.join("\n"));
    else if (good.length < files.length) setError(`Не больше ${MAX_FILES} файлов в одном разделе`);
    if (!ownerId) {
      onQueued([...queued, ...good]);
      return;
    }
    let current = items;
    for (const f of good) {
      const key = `${f.name}-${f.size}-${Math.random()}`;
      setUploads((u) => [...u, { key, name: f.name, progress: 0 }]);
      try {
        const m = await uploadMedia(owner, ownerId, f, (p) =>
          setUploads((u) => u.map((x) => (x.key === key ? { ...x, progress: p } : x))));
        current = [...current, m];
        onChange(current);
        setUploads((u) => u.filter((x) => x.key !== key));
      } catch (e) {
        setUploads((u) => u.map((x) => (x.key === key ? { ...x, error: e instanceof Error ? e.message : String(e) } : x)));
      }
    }
  };

  const remove = async (m: Media) => {
    if (!window.confirm(`Удалить файл «${m.name || "без имени"}»?`)) return;
    try {
      await api("staff", `/staff/admin/media/${m.id}`, { method: "DELETE" });
      onChange(items.filter((x) => x.id !== m.id));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  return (
    <div className="media-editor">
      <label>Фото, видео, PDF</label>
      <div className="media-admin-list">
        {items.map((m) => (
          <div key={m.id} className="media-admin-item">
            {kindOf(m) === "image"
              ? <img src={fileUrl("staff", m.id)} alt="" />
              : <span className="media-admin-icon" aria-hidden>{kindOf(m) === "video" ? "🎬" : "📄"}</span>}
            <span className="media-admin-name" title={m.name}>{m.name || "без имени"}<span className="hint"> · {fmtSize(m.size)}</span></span>
            <button type="button" className="small secondary" onClick={() => remove(m)} aria-label={`Удалить ${m.name}`}>✕</button>
          </div>
        ))}
        {queued.map((f, i) => (
          <div key={`q-${i}`} className="media-admin-item queued">
            <span className="media-admin-icon" aria-hidden>{f.type.startsWith("image/") ? "🖼" : f.type.startsWith("video/") ? "🎬" : "📄"}</span>
            <span className="media-admin-name" title={f.name}>{f.name}<span className="hint"> · загрузится после сохранения</span></span>
            <button type="button" className="small secondary" onClick={() => onQueued(queued.filter((_, j) => j !== i))} aria-label={`Убрать ${f.name}`}>✕</button>
          </div>
        ))}
        {uploads.map((u) => (
          <div key={u.key} className="media-admin-item">
            <span className="media-admin-icon" aria-hidden>⏳</span>
            <span className="media-admin-name">
              {u.name}
              {u.error
                ? <span className="error"> · {u.error}</span>
                : <progress value={u.progress} max={1} aria-label={`Загрузка ${u.name}`} />}
            </span>
            {u.error && <button type="button" className="small secondary" onClick={() => setUploads((l) => l.filter((x) => x.key !== u.key))}>✕</button>}
          </div>
        ))}
      </div>
      {total < MAX_FILES && (
        <label className="btn media-pick">
          + Добавить файлы
          <input type="file" multiple accept={ACCEPT} onChange={(e) => { pick(e.target.files); e.target.value = ""; }} />
        </label>
      )}
      <p className="hint">Фото до 15 МБ, видео MP4/MOV до 50 МБ, PDF до 20 МБ; до {MAX_FILES} файлов. Жители увидят их под текстом.</p>
      {error && <p className="error" style={{ whiteSpace: "pre-line" }}>{error}</p>}
    </div>
  );
}
