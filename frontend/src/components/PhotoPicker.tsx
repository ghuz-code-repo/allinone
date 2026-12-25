import { useEffect, useMemo, useRef, type ChangeEvent } from "react";
import { t, type Lang } from "../lib/i18n";

// PhotoPicker: photos chosen before sending (the resident's new request). Thumbnails with "×" instead of the
// browser's "Choose files / No file chosen", which looks foreign in the Mini App and is not translated.
export function PhotoPicker({ files, onChange, lang, max = 5 }: {
  files: File[];
  onChange: (files: File[]) => void;
  lang: Lang;
  max?: number;
}) {
  const urls = useMemo(() => files.map((f) => URL.createObjectURL(f)), [files]);
  useEffect(() => () => urls.forEach((u) => URL.revokeObjectURL(u)), [urls]);
  const add = (e: ChangeEvent<HTMLInputElement>) => {
    const picked = Array.from(e.target.files ?? []).filter((f) => f.type.startsWith("image/"));
    onChange([...files, ...picked].slice(0, max));
    e.target.value = ""; // the same photo can be picked again after removing it
  };
  return (
    <div className="photo-picker">
      {files.map((f, i) => (
        <div key={`${f.name}-${f.size}-${i}`} className="photo-thumb">
          <img src={urls[i]} alt="" />
          <button type="button" className="photo-remove" aria-label={t(lang, "removePhoto")}
            onClick={() => onChange(files.filter((_, j) => j !== i))}>×</button>
        </div>
      ))}
      {files.length < max && (
        <label className="photo-add">
          <span aria-hidden className="photo-add-icon">📷</span>
          <span>{t(lang, "addPhoto")}</span>
          <input type="file" accept="image/*" multiple onChange={add} />
        </label>
      )}
    </div>
  );
}

// UploadButton: takes photos with the camera (or the gallery) and hands them over at once — the worker's
// "before" / "after" photos go to the server right away.
export function UploadButton({ lang, busy, onFiles }: { lang: Lang; busy?: boolean; onFiles: (files: FileList) => void }) {
  const ref = useRef<HTMLInputElement>(null);
  return (
    <label className={`btn secondary upload-btn ${busy ? "busy" : ""}`} aria-disabled={busy}>
      📷 {busy ? t(lang, "uploading") : t(lang, "addPhoto")}
      <input ref={ref} type="file" accept="image/*" capture="environment" multiple disabled={busy}
        onChange={(e) => { if (e.target.files?.length) onFiles(e.target.files); e.target.value = ""; }} />
    </label>
  );
}
