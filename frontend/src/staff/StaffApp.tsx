import { useState } from "react";
import { RoleRedirect, StaffLogin, TelegramLinkButton, useStaffSession } from "../components/StaffLogin";
import { Queue, type QueuePreset } from "./Queue";
import { Dashboard } from "./Dashboard";
import { Reports } from "./Reports";
import { SystemSettings } from "./SystemSettings";
import { BotSettings } from "./BotSettings";
import { HouseInfoEditor } from "./HouseInfoEditor";
import { Verifications } from "./Verifications";
import { CreateByCall } from "./CreateByCall";
import { ImportRegistry } from "./ImportRegistry";
import { StaffAdmin } from "./StaffAdmin";
import { CatalogEditor } from "./CatalogEditor";
import { PriceList } from "./PriceList";
import { Inventory } from "./Inventory";
import { Calendar } from "./Calendar";
import { WorkSchedule } from "./WorkSchedule";
import { FAQEditor, Incidents } from "./Incidents";
import { Billing } from "./Billing";
import { Control } from "./Control";
import { Complexes } from "./Complexes";
import { Subscribers } from "./Subscribers";
import { AccessLog } from "./AccessLog";
import { LessonPanel, Lessons } from "../components/Lessons";
import { api } from "../lib/api";
import { useComplexes } from "../components/common";

type Tab = "manual" | "access" | "subscribers" | "complexes" | "control" | "shifts" | "houseinfo" | "dashboard" | "reports" | "settings" | "bot" | "queue" | "calendar" | "incidents" | "faq" | "billing" | "verify" | "create" | "stock" | "catalog" | "prices" | "import" | "staff";

// Page width: boards and lists use the whole screen, forms and settings a comfortable centred column.
const WIDE: Tab[] = ["manual", "dashboard", "queue", "control", "calendar", "reports", "stock", "catalog", "prices", "staff", "incidents", "subscribers", "access"];
const NARROW: Tab[] = ["create"];
const pageWidth = (t: Tab) => (WIDE.includes(t) ? "w-wide" : NARROW.includes(t) ? "w-narrow" : "w-mid");

// The lesson about each page: an anchor in docs/STAFF_MANUAL.md. scripts/e2e_ui.py checks that every one opens.
const LESSON: Record<Exclude<Tab, "manual">, string> = {
  dashboard: "10-сводка", queue: "11-очередь-заявок", control: "контроль-закрытых", calendar: "13-календарь-и-автоматическое-планирование",
  incidents: "15-инциденты-и-объявления", create: "12-заявка-по-звонку", verify: "16-верификация-жителей", subscribers: "17-абоненты",
  shifts: "19-график-мастеров", stock: "20-склад", reports: "22-отчёты-и-табель", catalog: "каталог", prices: "прайс",
  houseinfo: "мой-дом-информация", faq: "faq", staff: "25-сотрудники", access: "журнал-доступа", complexes: "жк-и-дома",
  import: "импорт-реестра", billing: "биллинг", bot: "бот-тексты-и-политика", settings: "29-настройки-системы",
};

const ROLE_LABEL: Record<string, string> = { admin: "Администратор", dispatcher: "Диспетчер" };

export function StaffApp() {
  const { me, setMe, checking, logout, known, ended } = useStaffSession("staff");
  const [tab, setTab] = useState<Tab>("dashboard");
  const [preset, setPreset] = useState<QueuePreset | null>(null);
  const [lesson, setLesson] = useState(false); // the lesson about the open page, beside it
  const [queueKey, setQueueKey] = useState(0); // remounts the queue when a dashboard tile applies a new filter
  const openQueue = (p: QueuePreset | null) => { setPreset(p); setQueueKey((k) => k + 1); setTab("queue"); };

  if (checking) return <div className="page hint">Загрузка…</div>;
  if (!me) return <StaffLogin area="staff" title="staffTitle" known={known} ended={ended} onDone={setMe} />;
  if (me.role === "worker") return <RoleRedirect to="/worker" />;

  // Grouped navigation instead of a long row of tabs: daily work first, settings last.
  const groups: [string, [Tab, string][]][] = [
    ["Работа", [
      ["dashboard", "Сводка"],
      ["queue", "Очередь заявок"],
      ["control", "Контроль закрытых"],
      ["calendar", "Календарь"],
      ["incidents", "Инциденты"],
      ["create", "Заявка по звонку"],
      ["verify", "Верификация жителей"],
      ["subscribers", "Абоненты"],
    ]],
    ["Ресурсы", [["shifts", "График мастеров"], ["stock", "Склад"], ["reports", "Отчёты"]]],
  ];
  const role = me.role === "admin" ? "admin" : "dispatcher";
  if (me.role === "admin")
    groups.push(["Настройки", [
      ["catalog", "Каталог проблем"],
      ["prices", "Прайс"],
      ["houseinfo", "Мой дом: информация"],
      ["faq", "FAQ"],
      ["staff", "Сотрудники"],
      ["access", "Журнал доступа"],
      ["complexes", "ЖК и дома"],
      ["import", "Импорт реестра"],
      ["billing", "Биллинг"],
      ["bot", "Бот: тексты и политика"],
      ["settings", "Настройки системы"],
    ]]);
  groups.push(["Помощь", [["manual", "Учебник"]]]);
  const title = groups.flatMap(([, items]) => items).find(([k]) => k === tab)?.[1] ?? "";

  return (
    <div className="shell">
      <nav className="sidebar" aria-label="Разделы">
        <div className="brand">Allinone<span>·</span>CRM</div>
        {groups.map(([group, items]) => (
          <div key={group} style={{ display: "contents" }}>
            <div className="nav-group">{group}</div>
            {items.map(([k, label]) => (
              <button key={k} className={`nav-item ${tab === k ? "on" : ""}`} aria-current={tab === k ? "page" : undefined}
                onClick={() => (k === "queue" ? openQueue(null) : setTab(k))}>
                {label}
              </button>
            ))}
          </div>
        ))}
        <div className="sidebar-foot">
          <div><b>{me.fullName}</b></div>
          <div className="hint">{ROLE_LABEL[me.role] ?? me.role}</div>
          <MyComplexes admin={me.role === "admin"} />
          <div className="row" style={{ marginTop: 10 }}>
            {!me.telegramLinked && <TelegramLinkButton area="staff" label="Привязать Telegram" />}
            <button className="small secondary" onClick={logout}>Выйти</button>
            <button className="small secondary" title="Если забыли выйти на чужом компьютере или потеряли телефон"
              onClick={() => window.confirm("Выйти на всех устройствах, включая это?") && api("staff", "/staff/me/end-sessions", { body: {} }).then(logout, (e) => window.alert(`Не получилось выйти: ${e.message}`))}>
              Выйти везде
            </button>
          </div>
        </div>
      </nav>
      <main className="main">
        <div className={`main-inner ${pageWidth(tab)}`}>
        <div className="main-head">
          <h1 className="spacer">{title}</h1>
          {tab !== "manual" && <button className="small secondary" aria-expanded={lesson} onClick={() => setLesson(!lesson)}>? Урок по разделу</button>}
        </div>
        {lesson && tab !== "manual" && <LessonPanel lang="ru" role={role} slug={LESSON[tab]} onClose={() => setLesson(false)} />}
        {tab === "manual" && <Lessons lang="ru" role={role} />}
        {tab === "dashboard" && <Dashboard onQueue={openQueue} onTab={setTab} />}
        {tab === "queue" && <Queue key={queueKey} preset={preset} onClearPreset={() => openQueue(null)} />}
        {tab === "control" && <Control />}
        {tab === "reports" && <Reports />}
        {tab === "settings" && <SystemSettings />}
        {tab === "bot" && <BotSettings />}
        {tab === "houseinfo" && <HouseInfoEditor />}
        {tab === "verify" && <Verifications />}
        {tab === "subscribers" && <Subscribers />}
        {tab === "create" && <CreateByCall onCreated={() => setTab("queue")} />}
        {tab === "calendar" && <Calendar onShifts={() => setTab("shifts")} />}
        {tab === "shifts" && <WorkSchedule />}
        {tab === "incidents" && <Incidents admin={me.role === "admin"} />}
        {tab === "faq" && <FAQEditor />}
        {tab === "billing" && <Billing />}
        {tab === "stock" && <Inventory />}
        {tab === "catalog" && <CatalogEditor />}
        {tab === "prices" && <PriceList />}
        {tab === "import" && <ImportRegistry />}
        {tab === "staff" && <StaffAdmin me={me} />}
        {tab === "access" && <AccessLog />}
        {tab === "complexes" && <Complexes onStaff={() => setTab("staff")} />}
        </div>
      </main>
    </div>
  );
}

// MyComplexes: the residential complexes the signed-in dispatcher works with.
function MyComplexes({ admin }: { admin: boolean }) {
  const complexes = useComplexes().list;
  return (
    <div className="hint" title="ЖК, которые вы обслуживаете">
      {admin ? "все ЖК" : complexes.length ? `ЖК: ${complexes.map((c) => c.name).join(", ")}` : "ЖК не назначены — обратитесь к администратору"}
    </div>
  );
}
