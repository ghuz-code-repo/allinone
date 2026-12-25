// Small fetch wrapper. Residents and staff keep separate tokens; the worker app and the dispatcher
// cabinet share one staff session, so a login on either page works for both.
export type Area = "res" | "worker" | "staff";

const storage = (area: Area) => (area === "res" ? sessionStorage : localStorage);
const key = (area: Area) => (area === "res" ? "allinone_res_token" : "allinone_staff_token");

export const getToken = (area: Area) => storage(area).getItem(key(area));
export const setToken = (area: Area, t: string) => storage(area).setItem(key(area), t);
export const clearToken = (area: Area) => storage(area).removeItem(key(area));

export class ApiError extends Error {
  // data is the whole answer: some errors carry a code and numbers besides the text
  constructor(public status: number, message: string, public data: { code?: string; minutes?: number } = {}) {
    super(message);
  }
}

// A session may end at any moment: 12 hours passed, the password was changed, the person was switched off.
// The app hears about it and shows the login form instead of errors on every button.
const SESSION_OVER = "allinone-session-over";
function sessionOver(area: Area) {
  if (!getToken(area)) return;
  clearToken(area);
  if (area !== "res") window.dispatchEvent(new Event(SESSION_OVER));
}
export function onSessionOver(fn: () => void) {
  window.addEventListener(SESSION_OVER, fn);
  return () => window.removeEventListener(SESSION_OVER, fn);
}

export async function api<T = unknown>(
  area: Area,
  path: string,
  opts: { method?: string; body?: unknown } = {},
): Promise<T> {
  const headers: Record<string, string> = {};
  const token = getToken(area);
  if (token) headers.Authorization = `Bearer ${token}`;
  let body: BodyInit | undefined;
  if (opts.body instanceof FormData) {
    body = opts.body;
  } else if (opts.body !== undefined) {
    headers["Content-Type"] = "application/json";
    body = JSON.stringify(opts.body);
  }
  const res = await fetch(`/api${path}`, { method: opts.method ?? (body ? "POST" : "GET"), headers, body });
  if (res.status === 401 && !path.startsWith("/auth/")) sessionOver(area);
  if (!res.ok) {
    let msg = res.statusText;
    let data = {};
    try {
      const body = await res.json();
      msg = body.error ?? msg;
      data = body;
    } catch {
      /* not json */
    }
    throw new ApiError(res.status, msg, data);
  }
  if (res.status === 204) return undefined as T;
  return res.json() as Promise<T>;
}

// fetchBlob loads a generated file (a printable page, Word, Excel, CSV) with the session token.
export async function fetchBlob(area: Area, path: string, opts: { method?: string; body?: unknown } = {}): Promise<Blob> {
  const headers: Record<string, string> = { Authorization: `Bearer ${getToken(area) ?? ""}` };
  if (opts.body !== undefined) headers["Content-Type"] = "application/json";
  const res = await fetch(`/api${path}`, { method: opts.method ?? (opts.body !== undefined ? "POST" : "GET"), headers, body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined });
  if (res.status === 401) sessionOver(area);
  if (!res.ok) {
    const msg = await res.json().then((x: { error?: string }) => x.error).catch(() => undefined);
    throw new ApiError(res.status, msg ?? res.statusText);
  }
  return res.blob();
}

// downloadFile calls an export endpoint and saves the returned file.
export async function downloadFile(area: Area, path: string, filename: string, method: "GET" | "POST" = "POST") {
  const url = URL.createObjectURL(await fetchBlob(area, path, { method }));
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
}

export const fileUrl = (area: Area, id: string) => `/api/files/${id}?t=${encodeURIComponent(getToken(area) ?? "")}`;

// uploadMedia sends one file to a FAQ answer or a "My house" section, reporting progress (0..1):
// videos can be large and the admin should see that the upload is moving.
export function uploadMedia(owner: MediaOwner, ownerId: number, file: File, onProgress?: (p: number) => void): Promise<Media> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open("POST", `/api/staff/admin/media?owner=${owner}&ownerId=${ownerId}`);
    xhr.setRequestHeader("Authorization", `Bearer ${getToken("staff") ?? ""}`);
    xhr.upload.onprogress = (e) => e.lengthComputable && onProgress?.(e.loaded / e.total);
    xhr.onload = () => {
      let body: { error?: string } & Partial<Media> = {};
      try {
        body = JSON.parse(xhr.responseText);
      } catch {
        /* not json */
      }
      if (xhr.status === 401) sessionOver("staff");
      if (xhr.status >= 200 && xhr.status < 300) resolve(body as Media);
      else reject(new ApiError(xhr.status, body.error ?? (xhr.status === 413 ? "Файл слишком большой" : xhr.statusText || "Ошибка загрузки")));
    };
    xhr.onerror = () => reject(new ApiError(0, "Нет связи с сервером"));
    const fd = new FormData();
    fd.append("file", file, file.name);
    xhr.send(fd);
  });
}

// ---------- shared types (mirror backend JSON) ----------

export interface CatalogNode {
  id: number;
  parentId: number | null;
  titleUz: string;
  titleRu: string;
  hintUz: string | null;
  hintRu: string | null;
  urgentQuestionUz: string | null;
  urgentQuestionRu: string | null;
  emergencyNoticeUz: string | null;
  emergencyNoticeRu: string | null;
  priority: string;
  requiresPhoto: boolean;
  responsibility: "uk" | "owner" | "supplier";
  supplierContactUz: string | null;
  supplierContactRu: string | null;
  serviceId: number | null;
  serviceTitleUz: string | null;
  serviceTitleRu: string | null;
  priceType: string | null;
  price: number | null;
  unit: string | null;
  slaReactMin: number;
  slaResolveMin: number;
  specialization: string | null;
  durationMin: number;
  sort: number;
  active: boolean;
  dedupeScope: "none" | "entrance" | "house";
  children?: CatalogNode[];
}

export interface PriceItem {
  id: number;
  titleUz: string;
  titleRu: string;
  category: string;
  categoryUz: string;
  priceType: "fixed" | "per_unit" | "from" | "free";
  price: number;
  unit: string;
  ikpu: string | null;
  vatPercent: number;
  durationMin: number;
  active: boolean;
}

export interface PaymentLink {
  provider: "payme" | "click";
  url: string;
}

export interface Request {
  id: number;
  premiseId: number;
  houseName: string;
  complexId: number; // residential complex (ЖК)
  complexName: string;
  premiseNumber: string;
  premiseKind: string;
  entrance: string | null;
  floor: number | null;
  catalogNodeId: number | null;
  categoryUz: string | null;
  categoryRu: string | null;
  description: string;
  language: string;
  priority: string;
  status: string;
  workStage: string | null;
  pauseReason: string | null;
  assigneeId: number | null;
  assigneeName: string | null;
  unverified: boolean;
  source: string;
  contactPhone: string | null;
  residentName: string | null;
  residentPhone: string | null;
  reactDeadline: string;
  resolveDeadline: string;
  reactedAt: string | null;
  residentReviewAt: string | null;
  closedAt: string | null;
  rating: number | null;
  ratingComment: string | null;
  reopenCount: number;
  createdAt: string;
  updatedAt: string;
  overdue: boolean;
  paid: boolean;
  serviceTitleUz: string | null;
  serviceTitleRu: string | null;
  priceType: string | null;
  agreedPrice: number | null;
  finalPrice: number | null;
  offerAcceptedAt: string | null;
  paymentStatus: "none" | "pending" | "paid";
  paymentMethod: string | null;
  paidAt: string | null;
  visitAt: string | null;
  visitDurationMin: number;
  incidentId: number | null;
  incidentTitleUz: string | null;
  incidentTitleRu: string | null;
  preferredFrom: string | null;
  preferredTo: string | null;
  visitAsap: boolean;
  ratingReasons: string[] | null;
  pauseReasonUz: string | null;
  pauseReasonRu: string | null;
  residentInTelegram: boolean; // the resident can accept the work in the bot
  // the dispatcher's review after closing (staff only)
  checkedAt?: string | null;
  checkedByName?: string | null;
  checkRemark?: string | null;
}

// ControlItem: a closed request in the dispatcher's review list.
export interface ControlItem extends Request {
  closedBy: string; // resident_accept | auto_close | close | incident_resolved
  afterPhotos: number;
}

export interface ControlList {
  day: string;
  items: ControlItem[];
  unchecked: number;
  uncheckedBefore: number;
}

export interface Incident {
  id: number;
  kind: "incident" | "announcement";
  complexId: number | null; // null with houseId null: every house
  complexName: string | null;
  houseId: number | null;
  houseName: string | null;
  entrance: string | null;
  catalogNodeId: number | null;
  categoryRu: string | null;
  titleUz: string;
  titleRu: string;
  bodyUz: string | null;
  bodyRu: string | null;
  endsAt: string | null;
  status: "active" | "resolved";
  notified: boolean;
  resolutionUz: string | null;
  resolutionRu: string | null;
  createdAt: string;
  resolvedAt: string | null;
  requests: number;
  followers: number;
  following: boolean;
}

export type MediaOwner = "faq" | "house_info";

// Media: a photo, video or PDF attached to a FAQ answer or a "My house" section.
export interface Media { id: string; mime: string; name: string; size: number }

export interface FAQItem {
  id: number;
  questionUz: string;
  questionRu: string;
  answerUz: string;
  answerRu: string;
  sort: number;
  active: boolean;
  media?: Media[];
}

export interface House {
  id: number;
  name: string;
  complexId: number;
  complexName: string;
  entrances: string[];
}

// Complex: a residential complex (ЖК) — a group of houses served by its own dispatchers and workers.
export interface Complex {
  id: number;
  name: string;
  houses: { id: number; name: string; premises: number }[];
  dispatchers: string[];
  workers: number;
}

// Week: working hours Monday … Sunday, null = day off.
export type Week = ([string, string] | null)[];

export interface ScheduleWorker {
  id: number;
  fullName: string;
  specialization: string | null;
  shiftStart: string;
  shiftEnd: string;
  week: Week;
  worksToday: boolean;
  absence: string | null;
  complexIds: number[];
}

export interface PlanItem {
  requestId: number;
  assigneeId: number | null;
  assigneeName: string | null;
  visitAt: string | null;
  durationMin: number;
  priority: string;
  status: string;
  categoryRu: string | null;
  description: string;
  address: string;
  specialization: string | null;
  resolveDeadline: string;
  preferredFrom: string | null;
  preferredTo: string | null;
  visitAsap: boolean;
  visitAuto: boolean; // placed by the planner
  autoplan: boolean;
  autoplanNote: string | null;
  complexId: number;
  foreign: boolean; // a visit in a complex the dispatcher does not serve: busy time only
}

export interface Schedule {
  date: string;
  holiday: string | null;
  workers: ScheduleWorker[];
  visits: PlanItem[];
  unscheduled: PlanItem[];
}

export interface RequestEvent {
  id: number;
  actorKind: string;
  actorName: string | null;
  action: string;
  fromStatus: string | null;
  toStatus: string | null;
  comment: string | null;
  createdAt: string;
}

export interface Attachment {
  id: string;
  kind: string;
  mime: string;
  createdAt: string;
}

export interface RequestDetail extends Request {
  events: RequestEvent[];
  attachments: Attachment[];
  paymentLinks: PaymentLink[] | null;
  materials: UsedMaterial[] | null;
  readOnly: boolean;
  acts?: RequestAct[] | null; // staff only
}

// RequestAct: a paper of the request — the defect act exists from the start, the act of completed work from the report.
export interface RequestAct {
  kind: "defect" | "completion";
  number: string;
  date: string;
  findings: string;
  cause: string;
  works: string;
  updatedAt: string | null;
}

export interface UsedMaterial {
  materialId: number;
  nameUz: string;
  nameRu: string;
  brand: string;
  article: string;
  unit: string;
  qty: number;
}

export interface Material {
  id: number;
  nameUz: string;
  nameRu: string;
  brand: string; // maker: the same goods of another maker are another item
  article: string;
  groupId: number | null; // analogues share a group
  groupName: string | null;
  unit: string;
  ikpu: string | null;
  price: number | null; // sale price
  cost: number | null; // purchase price
  codes: string[];
  minQty: number; // minimum of the common warehouse
  active: boolean;
  warehouseQty: number; // in the common warehouse
  onHandsQty: number;
  low: boolean;
  complexes: ComplexStock[]; // warehouses of the residential complexes the staff member works with
}

// ComplexStock: a material in the warehouse of one residential complex (ЖК).
export interface ComplexStock {
  complexId: number;
  complexName: string;
  qty: number;
  minQty: number;
  low: boolean;
}

export interface Holding {
  holderId: number;
  holderName: string;
  materialId: number;
  nameUz: string;
  nameRu: string;
  brand: string;
  groupId: number | null;
  unit: string;
  qty: number;
}

export interface Tool {
  id: number;
  invNumber: string;
  name: string;
  brand: string;
  serial: string;
  holderId: number | null;
  holderName: string | null;
  complexId: number | null; // without a holder: in this complex's warehouse; both empty — the common warehouse
  complexName: string | null;
  status: "ok" | "repair" | "written_off";
  nextCheck: string | null;
  checkDue: boolean;
  comment: string | null;
}

export interface Staff {
  id: number;
  fullName: string;
  login: string;
  role: "admin" | "dispatcher" | "worker";
  specialization: string | null;
  phone: string | null;
  language: string;
  active: boolean;
  telegramLinked: boolean;
  openRequests: number;
  itemsOnHands: number;
  complexIds: number[]; // residential complexes served (empty for administrators: all)
  lockedUntil?: string; // too many wrong passwords or codes (only in the administrator's list)
}

export interface PremiseAccess {
  owners: { id: number; name: string; phone: string | null; inBot: boolean }[]; // from the registry
  people: {
    residentId: number; name: string; username: string | null; phone: string | null;
    role: "owner" | "family" | "tenant"; verified: boolean; method: string | null; since: string; invitedBy: string | null;
    blocked: boolean; blockedReason: string | null;
    owner: boolean; // the phone is in the registry: the person gets in again by themselves
  }[];
}

export interface BlockedResident { id: number; name: string; username: string | null; phone: string | null; at: string; by: string | null; reason: string | null }

// ---------- reasons, settings, dashboard, reports ----------

export type ReasonKind = "pause" | "decline" | "cancel" | "low_rating";

export interface Reason {
  id: number;
  kind: ReasonKind;
  code: string;
  titleUz: string;
  titleRu: string;
  active: boolean;
  sort: number;
  pausesSla: boolean;
  reopens: boolean;
  builtin: boolean;
}

export interface UsefulLink { titleUz: string; titleRu: string; url: string }

export interface Settings {
  dispatcherPhone: string;
  autoCloseHours: number;
  quietFrom: number;
  quietTo: number;
  visitWindows: [number, number][];
  visitDaysAhead: number;
  visitLeadMinutes: number;
  reopenDays: number;
  inviteHours: number;
  usefulLinks: UsefulLink[];
  autoPlan: boolean;
  autoPlanWaitMin: number;
  travelMin: number;
  breakMin: number;
  company: { name: string; address: string; stir: string; director: string };
}

// Table: a report as the server built it — typed columns, rows, totals. Excel gets the same data.
export type CellType = "text" | "int" | "qty" | "sum" | "date" | "datetime";
export type Cell = string | number | null;

export interface Table {
  title: string;
  columns: { key: string; title: string; type: CellType }[];
  rows: Cell[][];
  totals: Cell[] | null;
  note?: string;
  rowKind?: "request" | "staff" | "doc" | "premise";
  rowIds?: number[];
}

export interface TableReport { kind: string; title: string; from: string; to: string; tables: Table[] }

export interface ScanResult {
  code: string;
  kind: "barcode" | "gs1" | "label" | "text";
  status: "material" | "tool" | "unknown";
  serial?: string;
  material?: {
    id: number; nameUz: string; nameRu: string; brand: string; article: string; unit: string; groupId: number | null; onHands: number;
    analogue: { id: number; name: string; brand: string; qty: number } | null;
  };
  tool?: Tool;
  codeId?: number;
  scans?: number;
  brandHint?: string;
  suggest?: number[];
}

export interface PrivacyPolicy { version: number; uz: string; ru: string; publishedAt: string }

export interface DayCount { day: string; created: number; closed: number }
export interface NamedCount { name: string; count: number }

export interface Dashboard {
  emergency: number;
  overdue: number;
  unassigned: number;
  paused: number;
  open: number;
  createdToday: number;
  closedToday: number;
  verifications: number;
  incidents: number;
  onShift: number;
  returned: number;
  lowRatings: number;
  unchecked: number;
  attention: Request[];
  days: DayCount[];
  sections: NamedCount[];
  houses: { houseId: number; name: string; count: number }[];
}

export interface Report {
  from: string;
  to: string;
  created: number;
  closed: number;
  cancelled: number;
  reactedInTime: number | null;
  reactMedianMin: number | null;
  doneInTime: number | null;
  doneMedianMin: number | null;
  avgRating: number | null;
  ratings: number;
  reopened: number;
  emergencies: number;
  emergencyArrive: number | null;
  overdueNow: number;
  openNow: number;
  weeks: { week: string; created: number; closed: number }[];
  stars: number[];
  sources: NamedCount[];
  statuses: NamedCount[];
  sections: { name: string; created: number; closed: number; doneMedianMin: number | null; doneInTime: number | null; avgRating: number | null }[];
  workers: {
    id: number; name: string; assigned: number; accepted: number; declined: number; closed: number; arriveMedianMin: number | null;
    doneInTime: number | null; avgRating: number | null; ratings: number; lowRatings: number; reopened: number; openNow: number;
  }[];
  houses: { id: number; name: string; created: number; closed: number; openNow: number; overdueNow: number; doneInTime: number | null; avgRating: number | null }[];
}

export interface BotText { key: string; defaultUz: string; defaultRu: string; uz: string | null; ru: string | null }

export interface PremiseMember { residentId: number; name: string; phone: string | null; role: "owner" | "family" | "tenant"; me: boolean }

// ---------- "My house" ----------

export interface HouseInfo {
  id: number;
  houseId: number | null; // null = every house
  icon: string;
  titleUz: string;
  titleRu: string;
  bodyUz: string;
  bodyRu: string;
  sort: number;
  active: boolean;
  updatedAt: string;
  media?: Media[];
}

export interface MyHouse { id: number; name: string; address: string; sections: HouseInfo[] }

export interface HouseAddress { id: number; name: string; city: string | null; street: string | null; building: string | null }
