import { useEffect, useRef, useState, type FormEvent } from "react";
import { t, type Lang } from "../lib/i18n";
import { haptic } from "../lib/telegram";

// Bar code reading. Chrome on Android reads codes itself (BarcodeDetector); other browsers — iPhone, desktop —
// load a JavaScript reader, and only when the scanner is opened.
type Frame = HTMLVideoElement | HTMLImageElement;
type Reader = (src: Frame) => Promise<string>; // "" — nothing found

const FORMATS = ["ean_13", "ean_8", "upc_a", "upc_e", "code_128", "code_39", "itf", "qr_code", "data_matrix"];

interface NativeDetector { detect(src: Frame): Promise<{ rawValue: string }[]> }
type NativeCtor = { new (o: { formats: string[] }): NativeDetector; getSupportedFormats(): Promise<string[]> };

async function makeReader(): Promise<Reader> {
  const Native = (window as unknown as { BarcodeDetector?: NativeCtor }).BarcodeDetector;
  if (Native) {
    const have = await Native.getSupportedFormats().catch(() => [] as string[]);
    if (have.includes("ean_13") && have.includes("qr_code")) {
      const d = new Native({ formats: FORMATS.filter((f) => have.includes(f)) });
      return async (src) => (await d.detect(src).catch(() => []))[0]?.rawValue ?? "";
    }
  }
  const z = await import("@zxing/library");
  const reader = new z.MultiFormatReader();
  reader.setHints(new Map<number, unknown>([
    [z.DecodeHintType.POSSIBLE_FORMATS, [z.BarcodeFormat.EAN_13, z.BarcodeFormat.EAN_8, z.BarcodeFormat.UPC_A, z.BarcodeFormat.UPC_E,
      z.BarcodeFormat.CODE_128, z.BarcodeFormat.CODE_39, z.BarcodeFormat.ITF, z.BarcodeFormat.QR_CODE, z.BarcodeFormat.DATA_MATRIX]],
    [z.DecodeHintType.TRY_HARDER, true],
  ]));
  const canvas = document.createElement("canvas");
  return async (src) => {
    const w = src instanceof HTMLVideoElement ? src.videoWidth : src.naturalWidth;
    const h = src instanceof HTMLVideoElement ? src.videoHeight : src.naturalHeight;
    if (!w || !h) return "";
    const k = Math.min(1, 1280 / Math.max(w, h)); // enough for a code, and quick on a phone
    canvas.width = Math.round(w * k);
    canvas.height = Math.round(h * k);
    canvas.getContext("2d", { willReadFrequently: true })!.drawImage(src, 0, 0, canvas.width, canvas.height);
    try {
      return reader.decodeWithState(new z.BinaryBitmap(new z.HybridBinarizer(new z.HTMLCanvasElementLuminanceSource(canvas)))).getText();
    } catch {
      return ""; // no code in this frame
    }
  };
}

// Scanner: camera, a photo when there is no live camera, and a field for typing — a hand scanner types there too.
// The same code is not reported twice in a row while it stays in front of the camera.
export function Scanner({ lang = "ru", onCode, onClose, busy }: { lang?: Lang; onCode: (code: string) => void; onClose: () => void; busy?: boolean }) {
  const video = useRef<HTMLVideoElement>(null);
  const reader = useRef<Promise<Reader> | null>(null);
  const last = useRef({ code: "", at: 0 });
  const cb = useRef(onCode);
  cb.current = onCode;
  const [camera, setCamera] = useState<"starting" | "on" | "off">("starting");
  const [manual, setManual] = useState("");
  const [note, setNote] = useState("");

  const report = (code: string) => {
    const now = Date.now();
    if (code === last.current.code && now - last.current.at < 2500) {
      last.current.at = now;
      return;
    }
    last.current = { code, at: now };
    setNote("");
    haptic("success");
    cb.current(code);
  };

  useEffect(() => {
    let stop = false;
    let stream: MediaStream | undefined;
    let timer = 0;
    reader.current = makeReader();
    (async () => {
      try {
        stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: "environment", width: { ideal: 1280 }, height: { ideal: 720 } }, audio: false });
      } catch {
        if (!stop) setCamera("off"); // no camera, no permission, or the page is not https
        return;
      }
      const v = video.current;
      if (stop || !v) {
        stream.getTracks().forEach((x) => x.stop());
        return;
      }
      v.srcObject = stream;
      await v.play().catch(() => {});
      setCamera("on");
      const read = await reader.current!;
      const tick = async () => {
        if (stop) return;
        const code = await read(v);
        if (code && !stop) report(code);
        timer = window.setTimeout(tick, 180);
      };
      tick();
    })();
    return () => {
      stop = true;
      clearTimeout(timer);
      stream?.getTracks().forEach((x) => x.stop());
    };
  }, []);

  const fromPhoto = async (file: File | undefined) => {
    if (!file) return;
    const img = new Image();
    const url = URL.createObjectURL(file);
    img.src = url;
    try {
      await img.decode();
      const code = await (await reader.current!)(img);
      if (code) report(code);
      else setNote(t(lang, "scanNotRead"));
    } catch {
      setNote(t(lang, "scanNotRead"));
    } finally {
      URL.revokeObjectURL(url);
    }
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!manual.trim()) return;
    last.current.code = "";
    report(manual.trim());
    setManual("");
  };

  return (
    <div className="card scanner">
      <div className="row">
        <span className="hint spacer">{camera === "off" ? t(lang, "scanNoCamera") : t(lang, "scanHint")}</span>
        <button type="button" className="small secondary" onClick={onClose}>{t(lang, "close")}</button>
      </div>
      {camera !== "off" && <div className="scanner-view"><video ref={video} muted playsInline /><span className="scanner-line" /></div>}
      <form className="row" onSubmit={submit} style={{ marginTop: 8 }}>
        <input value={manual} onChange={(e) => setManual(e.target.value)} placeholder={t(lang, "scanManual")} aria-label={t(lang, "scanManual")} style={{ flex: 1 }} autoFocus={camera === "off"} />
        <button type="submit" className="small" disabled={busy}>OK</button>
      </form>
      <label className="btn small secondary upload-btn" style={{ marginTop: 8 }}>
        📷 {t(lang, "scanPhoto")}
        <input type="file" accept="image/*" capture="environment" onChange={(e) => { fromPhoto(e.target.files?.[0]); e.target.value = ""; }} />
      </label>
      {note && <p className="error">{note}</p>}
    </div>
  );
}
