import type { Request } from "./api";
import type { Lang } from "./i18n";

const TZ = "Asia/Tashkent";

export const fmtDateTime = (iso: string | null) =>
  iso
    ? new Date(iso).toLocaleString("ru-RU", { timeZone: TZ, day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" })
    : "—";

const MONTHS: Record<Lang, string[]> = {
  ru: ["января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"],
  uz: ["yanvar", "fevral", "mart", "aprel", "may", "iyun", "iyul", "avgust", "sentabr", "oktabr", "noyabr", "dekabr"],
};

// fmtDateFull: "1 января 2027, 17:21" / "1-yanvar 2027, 17:21" for notices read days later.
export function fmtDateFull(iso: string | null, lang: Lang = "ru") {
  if (!iso) return "—";
  const p = Object.fromEntries(
    new Intl.DateTimeFormat("en-GB", { timeZone: TZ, day: "numeric", month: "numeric", year: "numeric", hour: "2-digit", minute: "2-digit", hourCycle: "h23" })
      .formatToParts(new Date(iso)).map((x) => [x.type, x.value]),
  );
  const month = MONTHS[lang][Number(p.month) - 1];
  return `${Number(p.day)}${lang === "uz" ? "-" : " "}${month} ${p.year}, ${p.hour}:${p.minute}`;
}

// today: the calendar day in Tashkent as "2026-12-08", whatever the clock of the computer says.
export const today = () => new Date().toLocaleDateString("sv-SE", { timeZone: TZ });

// fmtDay: a calendar day "2026-12-08" as "08.12.2026" (no time zone involved).
export const fmtDay = (ymd: string | null) => (ymd ? ymd.slice(0, 10).split("-").reverse().join(".") : "—");

export const fmtPhone = (digits: string | null) => {
  if (!digits) return "";
  const m = digits.match(/^998(\d{2})(\d{3})(\d{2})(\d{2})$/);
  return m ? `+998 ${m[1]} ${m[2]}-${m[3]}-${m[4]}` : `+${digits}`;
};

export const premiseLabel = (r: Pick<Request, "houseName" | "premiseNumber" | "premiseKind">, lang: Lang = "ru") => {
  const kind: Record<string, Record<Lang, string>> = {
    apartment: { uz: "xonadon", ru: "кв." },
    storage: { uz: "omborxona", ru: "кладовка" },
    parking: { uz: "avtoturargoh", ru: "машиноместо" },
    commercial: { uz: "tijorat", ru: "коммерция" },
  };
  return `${r.houseName}, ${kind[r.premiseKind]?.[lang] ?? ""} ${r.premiseNumber}`;
};

export const fmtSum = (n: number, lang: Lang = "ru") =>
  `${new Intl.NumberFormat("ru-RU").format(n).replace(/\s/g, " ")} ${lang === "uz" ? "so‘m" : "сум"}`;

// Units are typed in Russian in the price list and the warehouse; residents and workers see them in their language.
const UNITS_UZ: Record<string, string> = {
  "шт": "dona", "м": "m", "пог. м": "pog. m", "м²": "m²", "м2": "m²", "м³": "m³", "кг": "kg", "г": "g", "л": "l",
  "ч": "soat", "час": "soat", "компл": "to‘plam", "упак": "qadoq", "рулон": "rulon", "выезд": "tashrif",
};
export const unitLabel = (unit: string | null | undefined, lang: Lang = "ru") => {
  const u = unit || "шт";
  return lang === "uz" ? UNITS_UZ[u.trim().toLowerCase().replace(/^(шт|компл|упак|ч)\.$/, "$1")] ?? u : u;
};

// eventDetail: the system writes the details of history events in Russian; the known ones are shown in Uzbek.
export function eventDetail(action: string, comment: string | null, lang: Lang) {
  if (!comment || lang !== "uz") return comment;
  if (action === "resident_asap") return null; // repeats the event's title
  if (action === "resident_slot") return comment.replace(/^(\d\d\.\d\d) с (\d\d:\d\d) до (\d\d:\d\d)$/, "$1, $2–$3");
  if (action === "schedule")
    return comment.replace(/^(\d\d\.\d\d) в (\d\d:\d\d)/, "$1, $2").replace(/ \(автоплан\)$/, " (avtomatik)");
  return comment;
}

// priceLabel: "150 000 сум", "от 100 000 сум", "60 000 сум / шт", "бесплатно", "по смете мастера".
export function priceLabel(priceType: string | null, price: number | null, unit: string | null, lang: Lang = "ru") {
  const uz = lang === "uz";
  if (priceType === "free") return uz ? "bepul" : "бесплатно";
  if (priceType === "estimate" || price == null) return uz ? "narxni usta joyida aytadi" : "цена по смете мастера";
  const sum = fmtSum(price, lang);
  if (priceType === "from") return uz ? `${sum} dan` : `от ${sum}`;
  if (priceType === "per_unit") return `${sum} / ${unitLabel(unit, lang)}`;
  return sum;
}

export const paymentMethods: Record<string, string> = {
  cash: "Наличные", click: "Click", payme: "Payme", uzum: "Uzum", transfer: "Перевод на счёт",
};

const WEEKDAYS: Record<Lang, string[]> = {
  ru: ["вс", "пн", "вт", "ср", "чт", "пт", "сб"],
  uz: ["yak", "dush", "sesh", "chor", "pay", "jum", "shan"],
};

// fmtWindow: "ср, 03.12 · 14:00–16:00" / "chor, 03.12 · 14:00–16:00".
// The names are our own: Chrome has no Uzbek dates and shows "12-03, Wed".
export function fmtWindow(from: string, to: string, lang: Lang = "ru") {
  const opts = { timeZone: TZ } as const;
  const [y, m, d] = new Date(from).toLocaleDateString("sv-SE", opts).split("-").map(Number);
  const pad = (n: number) => String(n).padStart(2, "0");
  const day = `${WEEKDAYS[lang][new Date(Date.UTC(y, m - 1, d)).getUTCDay()]}, ${pad(d)}.${pad(m)}`;
  const hm = (iso: string) => new Date(iso).toLocaleTimeString("ru-RU", { ...opts, hour: "2-digit", minute: "2-digit" });
  return `${day} · ${hm(from)}–${hm(to)}`;
}

export type SlaState = "ok" | "warn" | "late" | "done";

// SLA traffic light: red after the deadline, yellow when less than 25% of the time is left.
export function slaState(r: Request, now = Date.now()): SlaState {
  // the work is done and waits for the resident: the deadline is no longer the company's concern
  if (r.status === "closed" || r.status === "cancelled" || r.status === "resident_review") return "done";
  const end = Date.parse(r.resolveDeadline);
  const start = Date.parse(r.createdAt);
  if (now > end) return "late";
  return (end - now) / (end - start) < 0.25 ? "warn" : "ok";
}

export function timeLeft(iso: string, lang: Lang = "ru", now = Date.now()) {
  const diff = Date.parse(iso) - now;
  const abs = Math.abs(diff);
  const h = Math.floor(abs / 3_600_000);
  const m = Math.floor((abs % 3_600_000) / 60_000);
  const u = lang === "uz" ? { d: "kun", h: "soat", m: "daq" } : { d: "д", h: "ч", m: "мин" };
  const s = h >= 24 ? `${Math.floor(h / 24)} ${u.d} ${h % 24} ${u.h}` : `${h} ${u.h} ${m} ${u.m}`;
  if (lang === "uz") return diff < 0 ? `${s} kechikdi` : `${s} qoldi`;
  return diff < 0 ? `просрочено на ${s}` : `осталось ${s}`;
}
