"""Loads realistic demo data for showing Allinone CRM to a customer. WIPES ALL BUSINESS DATA of the database.

    python scripts/demo_data.py --yes                 # the docker compose database "allinone", then restarts the backend
    python scripts/demo_data.py --yes --db allinone_test --no-restart

What it creates (dates are relative to the moment of loading, so the demo always looks fresh):
  * 3 houses in Tashkent, ~300 premises with cadastral numbers (residents sign in with them; some also have the old form)
    and personal accounts for the accounting system, owners with phones;
  * residents registered in Telegram (demo ids, the bot never writes to them), family members and a tenant;
  * staff: the administrator from .env (ADMIN_LOGIN / ADMIN_PASSWORD), 2 dispatchers, 8 workers with shifts;
  * 90 days of request history with consistent events, SLA, ratings, paid services, payments and billing journal;
  * open requests in every status for "today", an active incident, announcements, a verification queue;
  * warehouse with goods of different makers, waybills of the past months, a regrade, bar codes and serial numbers;
  * tools, "My house" sections, FAQ, price list, system settings.

Demo passwords and the presenter's phones come from .env: DEMO_DISPATCHER_PASSWORD, DEMO_WORKER_PASSWORD (required),
DEMO_WORKER_PHONE, DEMO_RESIDENT_PHONE (see .env.example and docs/DEMO_GUIDE.md).
Reference data that comes with the migrations (problem catalog, reasons, holidays) is kept; test leftovers are removed.
"""
import argparse
import datetime as dt
import json
import os
import random
import shutil
import subprocess
import sys
import tempfile
import uuid

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
TZ = dt.timezone(dt.timedelta(hours=5))
DEMO_TG = 900_000_000_000  # demo Telegram ids start here: the backend never sends messages to them
# Apartments for the live resident login (house id, number); the first one gets the presenter's phone. They are named
# in docs/DEMO_GUIDE.md and docs/PRESENTATION_PLAN.md, so they are fixed and kept out of the generated history,
# which depends on the day of loading.
LIVE_FLATS = ((1, "39"), (1, "41"), (1, "10"), (2, "16"), (3, "23"))
rnd = random.Random(2026)


# ---------------------------------------------------------------- helpers

def env_value(key, default=""):
    try:
        with open(os.path.join(ROOT, ".env"), encoding="utf-8") as f:
            for line in f:
                k, _, v = line.strip().partition("=")
                if k == key and v:
                    return v
    except FileNotFoundError:
        pass
    return default


DISPATCHER_PASSWORD = env_value("DEMO_DISPATCHER_PASSWORD")
WORKER_PASSWORD = env_value("DEMO_WORKER_PASSWORD")
# The presenter's own Telegram accounts: a worker and an apartment owner with real phones, so the live demo reaches
# real chats (unlike the demo residents). The worker is a plumber on duty every day, so the planner gives him the
# plumbing request of the live scenario; the apartment's owner gets the resident phone, so the login by the cadastral
# number passes at once, without the dispatcher. Without phones in .env both are made up.
PRESENTER_WORKER = dict(name="Дамир Усманов", login="usta", phone=env_value("DEMO_WORKER_PHONE", "998900000001"), spec="plumber")
PRESENTER_RESIDENT_PHONE = env_value("DEMO_RESIDENT_PHONE", "998900000039")


def psql(db, sql, capture=True):
    r = subprocess.run(["docker", "compose", "exec", "-T", "db", "psql", "-U", "allinone", "-d", db, "-v", "ON_ERROR_STOP=1", "-q", "-tA"],
                       input=sql, capture_output=capture, text=True, encoding="utf-8", cwd=ROOT)
    if r.returncode != 0:
        sys.exit(f"psql failed:\n{r.stderr[-3000:]}")
    return r.stdout


def lit(v):
    if v is None:
        return "NULL"
    if isinstance(v, bool):
        return "true" if v else "false"
    if isinstance(v, (int, float)):
        return repr(v)
    if isinstance(v, dt.datetime):
        return f"'{v.isoformat()}'::timestamptz"
    if isinstance(v, dt.date):
        return f"'{v.isoformat()}'::date"
    if isinstance(v, list):
        return "ARRAY[" + ",".join(lit(x) for x in v) + "]::text[]" if v else "NULL"
    if isinstance(v, Raw):
        return v.sql
    return "'" + str(v).replace("'", "''") + "'"


class Raw:
    def __init__(self, sql):
        self.sql = sql


OUT: list[str] = []
# Demo "after" photos (placeholders marked «демо-фото»): only for the compose database, whose backend serves the files.
PHOTOS: list[dict] = []
WITH_PHOTOS = False
FONTS = ["C:/Windows/Fonts/arial.ttf", "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf", "/System/Library/Fonts/Supplemental/Arial.ttf"]


def insert(table, rows, cols=None):
    if not rows:
        return
    cols = cols or list(rows[0].keys())
    for i in range(0, len(rows), 300):
        chunk = rows[i:i + 300]
        values = ",\n".join("(" + ",".join(lit(r.get(c)) for c in cols) + ")" for r in chunk)
        OUT.append(f"INSERT INTO {table} ({','.join(cols)}) VALUES\n{values};")


def norm_account(s):
    out = "".join(c for c in s.upper() if c.isalnum())
    if out.isdigit():
        out = out.lstrip("0") or "0"
    return out


def cadastre(house, flat, sep=":"):
    """New form (resolution No. 555): region 10 (Tashkent) and made-up district, zone and building codes."""
    return f"10:{house['cad']:02d}:01:01:01:{house['code']:05d}{sep}{flat:03d}"


def cadastre_old(house, flat):
    """Old form with 21 digits, still printed in many ownership documents."""
    return f"10:{house['cad']:02d}:01:01:01:{5000 + house['code']}:0001:{flat:03d}"


def cad_row(premise_id, value):
    return {"premise_id": premise_id, "kind": "cadastre", "value": value, "value_norm": "".join(c for c in value if c.isdigit())}


def ean13(digits12):
    return digits12 + str((10 - sum(int(c) * (3 if i % 2 else 1) for i, c in enumerate(digits12))) % 10)


def phone():
    return "998" + rnd.choice(["90", "91", "93", "94", "97", "99", "88", "33", "95", "98"]) + f"{rnd.randint(0, 9_999_999):07d}"


NOW = dt.datetime.now(TZ).replace(second=0, microsecond=0)
TODAY = NOW.replace(hour=0, minute=0)
HOLIDAYS: set[dt.date] = set()


def working_day(d):
    return d.isoweekday() != 7 and d not in HOLIDAYS


def next_slot(t, min_hour=9, max_hour=17):
    """Next working time at or after t inside [min_hour, max_hour), on a 30-minute grid."""
    t = t.replace(second=0, microsecond=0)
    if t.minute % 30:
        t += dt.timedelta(minutes=30 - t.minute % 30)
    while True:
        if not working_day(t.date()) or t.hour >= max_hour:
            t = (t + dt.timedelta(days=1)).replace(hour=min_hour, minute=0)
            continue
        if t.hour < min_hour:
            t = t.replace(hour=min_hour, minute=0)
        return t


# ---------------------------------------------------------------- names

UZ_MALE = ["Aziz", "Bobur", "Sardor", "Jasur", "Otabek", "Sherzod", "Rustam", "Farrux", "Ulug‘bek", "Doniyor", "Javlon", "Sanjar",
           "Shoxrux", "Islom", "Akmal", "Bekzod", "Jamshid", "Nodir", "Temur", "Abdulla", "Anvar", "Dilshod", "Eldor", "Murod"]
UZ_FEMALE = ["Dilnoza", "Malika", "Nilufar", "Gulnora", "Madina", "Zarina", "Shahzoda", "Feruza", "Kamola", "Nodira", "Sevara",
             "Barno", "Dildora", "Mohira", "Laylo", "Gulchehra", "Nargiza", "Umida"]
UZ_SURN = ["Karimov", "Rahimov", "Toshmatov", "Yusupov", "Abdullayev", "Mirzayev", "Nazarov", "Xolmatov", "Safarov", "Qodirov",
           "Ismoilov", "Ergashev", "Raximov", "Usmonov", "Saidov", "Aliyev", "Hasanov", "Sobirov", "Jo‘rayev", "Tursunov",
           "Normatov", "Xudoyberdiyev", "Ahmedov", "Rasulov", "Mahmudov", "Sultonov", "Valiyev", "Zokirov"]
UZ_PATR_M = ["Baxtiyor o‘g‘li", "Anvar o‘g‘li", "Rustam o‘g‘li", "Shavkat o‘g‘li", "Alisher o‘g‘li", "Ilhom o‘g‘li"]
UZ_PATR_F = ["Baxtiyor qizi", "Anvar qizi", "Rustam qizi", "Shavkat qizi", "Alisher qizi", "Ilhom qizi"]
RU_MALE = ["Алексей", "Дмитрий", "Сергей", "Андрей", "Игорь", "Олег", "Владимир", "Михаил", "Евгений", "Руслан", "Артём", "Тимур"]
RU_FEMALE = ["Анна", "Елена", "Ольга", "Наталья", "Ирина", "Татьяна", "Светлана", "Марина", "Юлия", "Екатерина", "Виктория"]
RU_SURN = ["Петров", "Иванов", "Ким", "Пак", "Смирнов", "Кузнецов", "Ли", "Цой", "Васильев", "Попов", "Новиков", "Морозов",
           "Волков", "Хван", "Тен", "Николаев"]
RU_PATR_M = ["Сергеевич", "Александрович", "Викторович", "Игоревич", "Олегович", "Владимирович"]
RU_PATR_F = ["Сергеевна", "Александровна", "Викторовна", "Игоревна", "Олеговна", "Владимировна"]


def person():
    """(full name for the registry, first name for Telegram, language)."""
    if rnd.random() < 0.72:
        if rnd.random() < 0.55:
            first, surn, patr = rnd.choice(UZ_MALE), rnd.choice(UZ_SURN), rnd.choice(UZ_PATR_M)
        else:
            first, surn, patr = rnd.choice(UZ_FEMALE), rnd.choice(UZ_SURN) + "a", rnd.choice(UZ_PATR_F)
        return f"{surn} {first} {patr}", first, "uz" if rnd.random() < 0.8 else "ru"
    if rnd.random() < 0.5:
        first, surn, patr = rnd.choice(RU_MALE), rnd.choice(RU_SURN), rnd.choice(RU_PATR_M)
    else:
        first, surn = rnd.choice(RU_FEMALE), rnd.choice(RU_SURN)
        surn = surn if surn in ("Ким", "Пак", "Ли", "Цой", "Хван", "Тен") else surn + "а"
        patr = rnd.choice(RU_PATR_F)
    return f"{surn} {first} {patr}", first, "ru"


# ---------------------------------------------------------------- texts of requests

DESCR = {
    101: [("Капает из-под мойки на кухне, подставил тазик", "Oshxonada rakovina ostidan tomchilayapti"),
          ("Течёт кран в ванной, не закрывается до конца", "Vannaxonadagi jo‘mrak oxirigacha yopilmayapti"),
          ("Подтекает соединение у счётчика холодной воды", "Sovuq suv hisoblagichi yonidagi ulanishdan oqyapti")],
    102: [("Засор в ванной, вода не уходит", "Vannada suv ketmayapti, tiqilib qolgan"),
          ("На кухне раковина забилась, вантуз не помогает", "Oshxona rakovinasi tiqildi, vantuz yordam bermadi"),
          ("Унитаз плохо смывает, булькает", "Unitaz yaxshi yuvmayapti")],
    100: [("С потолка в коридоре капает вода, соседи сверху не открывают", "Koridorda shiftdan suv tomyapti, yuqoridagi qo‘shnilar eshikni ochmayapti"),
          ("Мокрое пятно на потолке в ванной растёт", "Vannaxona shiftida ho‘l dog‘ kattalashyapti")],
    103: [("С утра нет холодной воды", "Ertalabdan beri sovuq suv yo‘q"),
          ("Нет горячей воды второй день", "Ikkinchi kun issiq suv yo‘q")],
    104: [("Нужно заменить смеситель на кухне, свой куплю сам", "Oshxonadagi jo‘mrakni almashtirish kerak, o‘zim sotib olaman"),
          ("Смеситель в ванной сломался, прошу заменить", "Vannadagi jo‘mrak buzildi, almashtirib bering")],
    110: [("Выбило автомат и не включается", "Avtomat o‘chib qoldi, yoqilmayapti"),
          ("Нет света в половине квартиры", "Xonadonning yarmida svet yo‘q")],
    111: [("Розетка на кухне искрит", "Oshxonadagi rozetka uchqun chiqaryapti"),
          ("Не работает выключатель в спальне", "Yotoqxonadagi kalit ishlamayapti"),
          ("Розетка выпала из стены", "Rozetka devordan chiqib qoldi")],
    120: [("Сильно пахнет газом на кухне", "Oshxonada gaz hidi kuchli"),
          ("Запах газа на лестничной площадке", "Zinapoyada gaz hidi kelyapti")],
    130: [("Входная дверь не закрывается, замок заедает", "Kirish eshigi yopilmayapti, qulf tiqilib qoladi"),
          ("Сломался замок входной двери", "Kirish eshigining qulfi buzildi")],
    131: [("Сильно дует из окна в детской", "Bolalar xonasidagi derazadan shamol kiryapti"),
          ("Окно на балконе не закрывается плотно", "Balkon derazasi zich yopilmayapti")],
    140: [("Домофон не открывает дверь подъезда", "Domofon podyezd eshigini ochmayapti"),
          ("Трубка домофона не звонит", "Domofon trubkasi jiringlamayapti")],
    200: [("Не горит свет на 5 этаже", "5-qavatda chiroq yonmayapti"),
          ("Темно на лестнице между 2 и 3 этажом", "2 va 3-qavat orasidagi zinapoyada qorong‘i"),
          ("Лампочка у лифта мигает", "Lift yonidagi lampa miltillayapti")],
    201: [("Грязно в подъезде после ремонта у соседей", "Qo‘shnilar ta’miridan keyin podyezd iflos"),
          ("Не моют лестницу уже неделю", "Bir haftadan beri zinapoya yuvilmagan")],
    202: [("Дверь подъезда не закрывается, сломан доводчик", "Podyezd eshigi yopilmayapti, dovodchik buzilgan"),
          ("Магнитный замок на двери подъезда не держит", "Podyezd eshigidagi magnit qulf ushlamayapti")],
    300: [("Ребёнок застрял в лифте между 4 и 5 этажом!", "Bola lift ichida 4 va 5-qavat orasida qolib ketdi!"),
          ("Застрял в лифте, кнопка вызова не работает", "Liftda qolib ketdim, chaqiruv tugmasi ishlamayapti")],
    301: [("Лифт не едет, стоит на первом этаже", "Lift yurmayapti, birinchi qavatda turibdi"),
          ("Лифт останавливается между этажами", "Lift qavatlar orasida to‘xtab qolyapti"),
          ("Не работает кнопка вызова лифта на 7 этаже", "7-qavatda lift chaqiruv tugmasi ishlamayapti")],
    400: [("Шлагбаум не открывается с пульта", "Shlagbaum pult bilan ochilmayapti"),
          ("Шлагбаум закрывается на машину", "Shlagbaum mashinaning ustiga yopilyapti")],
    401: [("Мусор не вывозили три дня, контейнеры переполнены", "Uch kundan beri chiqindi olib ketilmadi, konteynerlar to‘la"),
          ("Возле контейнеров разбросан мусор", "Konteynerlar atrofida chiqindi sochilib yotibdi")],
    900: [("Шумят соседи после 23:00", "Qo‘shnilar soat 23:00 dan keyin shovqin qilishyapti"),
          ("Во дворе сломана скамейка у детской площадки", "Bolalar maydonchasi yonidagi skameyka singan"),
          ("Прошу проверить вентиляцию, в ванной сыро", "Ventilyatsiyani tekshirib bering, vannada nam")],
}

REPORTS = {
    101: ["Заменил прокладку, течь устранена", "Подтянул соединение, заменил подводку", "Заменил кран-буксу"],
    102: ["Прочистил сифон и трубу тросом", "Устранил засор, проверил слив", "Прочистил стояк до тройника"],
    100: ["Перекрыли стояк, течь в квартире сверху устранена, потолок просох", "Нашли течь у соседей сверху, заменили участок трубы"],
    103: ["Открыли задвижку после ремонта, вода есть", "Устранили воздух в стояке"],
    104: ["Установил новый смеситель, проверил на протечку"],
    110: ["Заменил автомат 16 А, свет есть", "Нашёл обрыв в распредкоробке, восстановил"],
    111: ["Заменил розетку", "Заменил выключатель, проверил линию"],
    120: ["Утечки газа не обнаружено, проверили плиту и счётчик", "Подтянули соединение у плиты, утечка устранена"],
    130: ["Смазал и отрегулировал замок", "Заменил личинку замка"],
    131: ["Отрегулировал створку, заменил уплотнитель", "Перевёл окно в зимний режим"],
    140: ["Заменил трубку домофона", "Восстановил линию домофона в щите"],
    200: ["Заменил лампы на этаже", "Установил светильник с датчиком движения"],
    201: ["Провели внеплановую уборку подъезда", "Вымыли лестницу и площадки"],
    202: ["Заменил доводчик", "Отрегулировал магнитный замок"],
    300: ["Освободили пассажира, лифт проверен", "Эвакуировали человека, лифт запущен после проверки"],
    301: ["Заменили кнопку вызова", "Отрегулировали двери кабины, лифт работает", "Перезапустили контроллер, лифт работает"],
    400: ["Перепрограммировал пульты, шлагбаум работает", "Отрегулировал датчик безопасности"],
    401: ["Вывоз мусора выполнен, территория убрана", "Убрали территорию у контейнеров"],
    900: ["Провёл беседу с соседями, предупредил о правилах тишины", "Заменили доску на скамейке", "Прочистили вентканал"],
    13: ["Отрегулировал балконную дверь, смазал петли"],
}

GOOD_COMMENTS = [("Спасибо, всё быстро и аккуратно!", "Rahmat, tez va sifatli!"), ("Мастер вежливый, всё объяснил", "Usta xushmuomala, hammasini tushuntirdi"),
                 ("Отлично", "Zo‘r"), ("Спасибо!", "Rahmat!"), (None, None), (None, None), (None, None)]
MID_COMMENTS = [("Сделали, но пришли позже, чем обещали", "Qilishdi, lekin va’da qilingandan kech kelishdi"), (None, None)]
LOW = [("late", "Ждали два дня", "Ikki kun kutdik"), ("dirty", "Оставили мусор после работы", "Ishdan keyin axlat qoldirishdi"),
       ("not_fixed", "Через день снова течёт", "Bir kundan keyin yana oqyapti")]

NODE_WEIGHTS = {101: 8, 102: 10, 100: 4, 103: 3, 104: 3, 110: 4, 111: 4, 120: 1, 130: 2, 131: 4, 140: 4, 200: 6, 201: 4,
                202: 3, 300: 1, 301: 4, 400: 2, 401: 3, 900: 3, 13: 1}
COMMON = {200, 201, 202, 300, 301, 400, 401}
MATERIALS_FOR = {101: [(1, 2), (2, 1), (8, 1)], 102: [(3, 1)], 104: [(8, 2), (2, 1)], 110: [(5, 1)], 111: [(9, 1), (10, 1)],
                 200: [(4, 2), (11, 1)], 202: [(13, 1)], 131: [(12, 1)], 13: [(12, 1)]}


def descr(node, lang):
    opts = DESCR.get(node)
    if not opts or rnd.random() < 0.18 and node not in (900, 13):
        return ""
    ru, uz = rnd.choice(opts)
    return uz if lang == "uz" else ru


# ---------------------------------------------------------------- build

def build(db, admin_login, admin_password):
    global HOLIDAYS
    cat = {n["id"]: n for n in json.loads(psql(db, "SELECT json_agg(c) FROM (SELECT id, parent_id, title_uz, title_ru, priority, sla_react_min, "
                                                   "sla_resolve_min, specialization, responsibility, service_id, duration_min FROM catalog_nodes "
                                                   "WHERE id < 1000) c;") or "[]")}
    HOLIDAYS = {dt.date.fromisoformat(d) for d in psql(db, "SELECT day FROM holidays;").split()}
    for need in NODE_WEIGHTS:
        if need not in cat:
            sys.exit(f"catalog node {need} is missing: the problem catalog differs from the migrations")

    OUT.append("""BEGIN;
CREATE EXTENSION IF NOT EXISTS pgcrypto;
TRUNCATE access_log, staff_login_codes, privacy_consents, request_acts, timesheet_marks, item_codes, stock_docs, doc_counters, material_groups, billing_journal, content_media, house_info, followers, request_events, attachments, stock_moves, stock, tool_moves, tools,
         materials, premise_invites, link_attempts, verification_requests, resident_premises, requests, incidents, tg_users,
         staff_absences, account_ids, premise_owners, owners, premises, houses, complexes, text_overrides, settings RESTART IDENTITY CASCADE;
UPDATE catalog_nodes SET service_id = NULL WHERE service_id IS NOT NULL;
DELETE FROM catalog_nodes WHERE id >= 1000;
DELETE FROM services;
DELETE FROM reasons WHERE NOT builtin;
UPDATE reasons SET active = true;
UPDATE privacy_policies SET published_by = NULL;
DELETE FROM faq WHERE id > 5;
DELETE FROM staff;""")

    # ---------- staff
    week = lambda days, a="09:00", b="18:00", sat=None: [[a, b] if i in days else ([sat[0], sat[1]] if sat and i == 5 else None) for i in range(7)]  # noqa: E731
    staff_rows = []
    sid = 0

    def add_staff(name, login, role, spec=None, phone_=None, lang="ru", pw=None, wk=None, since=120):
        nonlocal sid
        sid += 1
        wk = wk or week({0, 1, 2, 3, 4, 5})
        days = [i + 1 for i, h in enumerate(wk) if h]
        staff_rows.append({"id": sid, "full_name": name, "login": login, "password_hash": Raw(f"crypt({lit(pw)}, gen_salt('bf', 10))"),
                           "role": role, "specialization": spec, "phone": phone_, "language": lang, "active": True,
                           "week_hours": Raw(f"'{json.dumps(wk)}'::jsonb"), "work_days": Raw("ARRAY[" + ",".join(map(str, days)) + "]::int[]"),
                           "shift_start": min(h[0] for h in wk if h), "shift_end": max(h[1] for h in wk if h),
                           "created_at": NOW - dt.timedelta(days=since)})
        return sid

    ADMIN = add_staff("Администратор УК", admin_login.lower(), "admin", pw=admin_password)
    MALIKA = add_staff("Малика Юсупова", "dispatcher", "dispatcher", phone_="998901234001", pw=DISPATCHER_PASSWORD, wk=week({0, 1, 2, 3, 4}, "08:00", "20:00"))
    DILNOZA = add_staff("Дилноза Хасанова", "dispatcher2", "dispatcher", phone_="998901234002", lang="uz", pw=DISPATCHER_PASSWORD,
                        wk=week({5, 6}, "08:00", "20:00"))
    W = {}
    W["bobur"] = add_staff("Бобур Рахимов", "bobur", "worker", "plumber", "998935550101", "uz", WORKER_PASSWORD)
    W["sherzod"] = add_staff("Шерзод Каримов", "sherzod", "worker", "plumber", "998935550102", "uz", WORKER_PASSWORD,
                             week({1, 2, 3, 4, 5, 6}, "08:00", "17:00"))
    W["sardor"] = add_staff("Сардор Тошматов", "sardor", "worker", "electrician", "998935550103", "ru", WORKER_PASSWORD)
    W["alisher"] = add_staff("Алишер Назаров", "alisher", "worker", "electrician", "998935550104", "uz", WORKER_PASSWORD,
                             week({0, 1, 2, 3, 4}, "09:00", "18:00", sat=("09:00", "14:00")))
    W["rustam"] = add_staff("Рустам Холматов", "rustam", "worker", "carpenter", "998935550105", "ru", WORKER_PASSWORD)
    W["jasur"] = add_staff("Жасур Абдуллаев", "jasur", "worker", "lift", "998935550106", "uz", WORKER_PASSWORD, week({0, 1, 2, 3, 4, 5}, "08:00", "17:00"))
    W["otabek"] = add_staff("Отабек Мирзаев", "otabek", "worker", "intercom", "998935550107", "uz", WORKER_PASSWORD)
    W["gulnora"] = add_staff("Гульнора Сафарова", "gulnora", "worker", "cleaner", "998935550108", "uz", WORKER_PASSWORD,
                             week({0, 1, 2, 3, 4, 5}, "07:00", "16:00"))
    # the presenter: hired a week ago, so no history; not in BY_SPEC, so the generated requests never go to him
    PRESENTER = add_staff(PRESENTER_WORKER["name"], PRESENTER_WORKER["login"], "worker", PRESENTER_WORKER["spec"], PRESENTER_WORKER["phone"],
                          "ru", WORKER_PASSWORD, week(set(range(7)), "08:00", "20:00"), since=7)
    insert("staff", staff_rows)
    BY_SPEC = {"plumber": [W["bobur"], W["sherzod"]], "electrician": [W["sardor"], W["alisher"]], "carpenter": [W["rustam"]],
               "lift": [W["jasur"]], "intercom": [W["otabek"]], "cleaner": [W["gulnora"]], None: [W["bobur"], W["rustam"]],
               "gas": [W["sherzod"], W["bobur"]]}
    WORKER_NAME = {r["id"]: r["full_name"] for r in staff_rows}
    ABSENT = {W["alisher"]: (TODAY.date() - dt.timedelta(days=1), TODAY.date() + dt.timedelta(days=1)),
              W["sherzod"]: (TODAY.date() + dt.timedelta(days=10), TODAY.date() + dt.timedelta(days=23))}
    insert("staff_absences", [
        {"staff_id": W["alisher"], "date_from": TODAY.date() - dt.timedelta(days=1), "date_to": TODAY.date() + dt.timedelta(days=1), "kind": "sick",
         "comment": "Больничный лист"},
        {"staff_id": W["sherzod"], "date_from": TODAY.date() + dt.timedelta(days=10), "date_to": TODAY.date() + dt.timedelta(days=23),
         "kind": "vacation", "comment": "Ежегодный отпуск"},
    ])

    # ---------- residential complexes (ЖК), houses, premises, owners, accounts
    # One house per complex in the demo. The dispatchers are split: Malika serves Yunusobod and Chilonzor, Dilnoza —
    # Mirzo Ulug‘bek; the workers serve every complex, the presenter's worker only Yunusobod (where his flat is).
    complexes = [dict(id=1, name="Yunusobod 4-kvartal"), dict(id=2, name="Chilonzor 9-kvartal"), dict(id=3, name="Mirzo Ulug‘bek")]
    insert("complexes", complexes)
    serves = {MALIKA: [1, 2], DILNOZA: [3], PRESENTER: [1]}
    insert("staff_complexes", [{"staff_id": r["id"], "complex_id": c} for r in staff_rows if r["role"] != "admin"
                               for c in serves.get(r["id"], [1, 2, 3])])
    houses = [
        dict(id=1, name="Yunusobod 4-kvartal, 12-uy", region="Toshkent shahri", city="Toshkent, Yunusobod tumani", mahalla="Bog‘ishamol MFY",
             street="Amir Temur shoh ko‘chasi", building="108", entrances=3, floors=9, per_floor=4, parking=36, code=12, cad=8),
        dict(id=2, name="Chilonzor 9-kvartal, 3-uy", region="Toshkent shahri", city="Toshkent, Chilonzor tumani", mahalla="Qatortol MFY",
             street="Bunyodkor shoh ko‘chasi", building="24", entrances=2, floors=12, per_floor=4, parking=0, code=23, cad=5),
        dict(id=3, name="Mirzo Ulug‘bek, Buyuk Ipak Yo‘li 158", region="Toshkent shahri", city="Toshkent, Mirzo Ulug‘bek tumani",
             mahalla="Feruza MFY", street="Buyuk Ipak Yo‘li ko‘chasi", building="158", entrances=2, floors=16, per_floor=3, parking=40, code=35, cad=6),
    ]
    for h in houses:
        h["complex_id"] = h["id"]
    insert("houses", [{k: h[k] for k in ("id", "name", "complex_id", "region", "city", "mahalla", "street", "building")} for h in houses])
    premises, owners, links, accounts = [], [], [], []
    pid = oid = 0
    apartments = []  # (premise id, house, entrance, floor, number, area)
    for h in houses:
        n = 0
        for e in range(1, h["entrances"] + 1):
            for fl in range(1, h["floors"] + 1):
                for k in range(h["per_floor"]):
                    n += 1
                    pid += 1
                    lo, hi = [(42, 48), (58, 68), (78, 92), (105, 120)][k % 4 if h["per_floor"] == 4 else k + 1]
                    area = round(rnd.uniform(lo, hi), 1)
                    premises.append({"id": pid, "house_id": h["id"], "kind": "apartment", "entrance": str(e), "floor": fl, "number": str(n), "area": area})
                    apartments.append((pid, h, str(e), fl, str(n), area))
                    accounts.append({"premise_id": pid, "kind": "uk", "value": f"{h['code']}{n:05d}", "value_norm": norm_account(f"{h['code']}{n:05d}")})
                    accounts.append(cad_row(pid, cadastre(h, n)))
                    if n % 4 == 3:  # the ownership document was issued before September 2024
                        accounts.append(cad_row(pid, cadastre_old(h, n)))
                    if rnd.random() < 0.6:
                        v = f"40{rnd.randint(10_000_000, 99_999_999)}"
                        accounts.append({"premise_id": pid, "kind": "supplier", "value": v, "value_norm": norm_account(v)})
                    if rnd.random() < 0.4:
                        v = f"5{rnd.randint(10_000_000, 99_999_999)}"
                        accounts.append({"premise_id": pid, "kind": "supplier", "value": v, "value_norm": norm_account(v)})
        for p in range(1, h["parking"] + 1):
            pid += 1
            premises.append({"id": pid, "house_id": h["id"], "kind": "parking", "entrance": None, "floor": -1, "number": f"P-{p}", "area": 13.25})
            v = f"{h['code']}9{p:04d}"
            accounts.append({"premise_id": pid, "kind": "uk", "value": v, "value_norm": norm_account(v)})
            accounts.append(cad_row(pid, cadastre(h, 500 + p, "/")))  # non-residential parts are written with a slash
        if h["id"] == 2:
            for c in (1, 2):
                pid += 1
                premises.append({"id": pid, "house_id": 2, "kind": "commercial", "entrance": None, "floor": 1, "number": f"N-{c}",
                                 "area": rnd.choice([86.4, 112.0])})
                v = f"{h['code']}8{c:04d}"
                accounts.append({"premise_id": pid, "kind": "uk", "value": v, "value_norm": norm_account(v)})
                accounts.append(cad_row(pid, cadastre(h, 800 + c, "/")))
    insert("premises", premises)
    owner_of = {}
    people = {}  # owner id -> (first name, language, phone)
    parking_left = {h["id"]: [p for p in premises if p["house_id"] == h["id"] and p["kind"] == "parking"] for h in houses}
    for p in premises:
        if p["kind"] == "parking":
            continue
        oid += 1
        full, first, lang = person()
        if p["kind"] == "commercial":
            full, first, lang = rnd.choice([("OOO «Navbahor Savdo»", "Navbahor", "uz"), ("ЧП «Мир аптек»", "Аптека", "ru")])
        ph = phone() if rnd.random() < 0.87 else None
        owners.append({"id": oid, "full_name": full, "phone": ph, "language": lang})
        people[oid] = (first, lang, ph)
        links.append({"premise_id": p["id"], "owner_id": oid})
        owner_of[p["id"]] = oid
        if p["kind"] == "apartment" and parking_left[p["house_id"]] and rnd.random() < 0.3:
            pk = parking_left[p["house_id"]].pop(rnd.randrange(len(parking_left[p["house_id"]])))
            links.append({"premise_id": pk["id"], "owner_id": oid})
            owner_of[pk["id"]] = oid
        if p["kind"] == "apartment" and rnd.random() < 0.08:  # spouses own together
            oid += 1
            full2, first2, lang2 = person()
            owners.append({"id": oid, "full_name": full2, "phone": phone() if rnd.random() < 0.7 else None, "language": lang2})
            links.append({"premise_id": p["id"], "owner_id": oid})
    for left in parking_left.values():  # the rest of the parking spaces belong to their own owners
        for pk in left:
            oid += 1
            full, first, lang = person()
            ph = phone()
            owners.append({"id": oid, "full_name": full, "phone": ph, "language": lang})
            people[oid] = (first, lang, ph)
            links.append({"premise_id": pk["id"], "owner_id": oid})
            owner_of[pk["id"]] = oid
    insert("owners", owners)
    insert("premise_owners", links)
    insert("account_ids", accounts)

    # ---------- residents in Telegram
    tg_rows, rp_rows = [], []
    uid = 0
    resident_of = {}   # premise id -> tg user id (owner)
    lang_of = {}
    usernames = set()
    reg_premises = [a for a in apartments if owner_of.get(a[0]) and people[owner_of[a[0]]][2] and rnd.random() < 0.5]
    for a in reg_premises:
        o = owner_of[a[0]]
        first, lang, ph = people[o]
        uid += 1
        uname = None
        if rnd.random() < 0.5:
            uname = first.lower().replace("‘", "").replace("ё", "e")[:10] + str(rnd.randint(10, 999))
            uname = uname if uname.isascii() and uname not in usernames else None
            if uname:
                usernames.add(uname)
        created = NOW - dt.timedelta(days=rnd.randint(60, 150), hours=rnd.randint(0, 23))
        tg_rows.append({"id": uid, "telegram_id": DEMO_TG + uid, "first_name": first, "username": uname, "phone": ph, "language": lang,
                        "owner_id": o, "created_at": created})
        lang_of[uid] = lang
        for pr in [x["premise_id"] for x in links if x["owner_id"] == o]:
            rp_rows.append({"tg_user_id": uid, "premise_id": pr, "verified": True, "method": "phone", "role": "owner", "created_at": created})
            resident_of.setdefault(pr, uid)
    # family members and a tenant invited by owners
    invites = []
    for i, a in enumerate(rnd.sample([a for a in apartments if a[0] in resident_of], 12)):
        inviter = resident_of[a[0]]
        full, first, lang = person()
        uid += 1
        role = "tenant" if i == 0 else "family"
        created = NOW - dt.timedelta(days=rnd.randint(5, 50))
        tg_rows.append({"id": uid, "telegram_id": DEMO_TG + uid, "first_name": first, "username": None, "phone": phone(), "language": lang,
                        "owner_id": None, "created_at": created})
        lang_of[uid] = lang
        rp_rows.append({"tg_user_id": uid, "premise_id": a[0], "verified": True, "method": "invite", "role": role, "invited_by": inviter,
                        "created_at": created})
        invites.append({"token": f"demo{i:02d}{rnd.randint(10**9, 10**10)}", "premise_id": a[0], "role": role, "created_by": inviter,
                        "created_at": created - dt.timedelta(minutes=20), "expires_at": created + dt.timedelta(hours=47), "used_by": uid, "used_at": created})
    # verification queue: phone not in the registry
    pending, attempts = [], []
    flat57 = cadastre(houses[1], 57)
    for k, acc in enumerate([flat57, cadastre(houses[1], 957)]):  # the second one is not in the registry
        full, first, lang = person()
        uid += 1
        tg_rows.append({"id": uid, "telegram_id": DEMO_TG + uid, "first_name": first, "username": None, "phone": phone(), "language": lang,
                        "owner_id": None, "created_at": NOW - dt.timedelta(hours=3 + k * 5)})
        lang_of[uid] = lang
        prem = next((p["id"] for p in premises if p["house_id"] == 2 and p["number"] == "57"), None) if acc == flat57 else None
        if prem:
            rp_rows.append({"tg_user_id": uid, "premise_id": prem, "verified": False, "method": None, "role": "owner",
                            "created_at": NOW - dt.timedelta(hours=3)})
        pending.append({"tg_user_id": uid, "premise_id": prem, "account_input": acc, "phone": tg_rows[-1]["phone"], "status": "pending",
                        "created_at": NOW - dt.timedelta(hours=3 + k * 5)})
        for j in range(2 + k):
            attempts.append({"tg_user_id": uid, "account_input": acc, "success": False,
                             "created_at": NOW - dt.timedelta(hours=3 + k * 5, minutes=10 - j)})
    insert("tg_users", tg_rows)
    # everybody accepted the current privacy policy in the bot when they registered
    OUT.append("INSERT INTO privacy_consents (tg_user_id, version, source, language, accepted_at) "
               "SELECT u.id, (SELECT max(version) FROM privacy_policies), 'bot', u.language, u.created_at FROM tg_users u;")
    insert("resident_premises", rp_rows, ["tg_user_id", "premise_id", "verified", "method", "role", "invited_by", "created_at"])
    insert("premise_invites", invites)
    insert("verification_requests", pending)
    insert("link_attempts", attempts)

    # ---------- price list
    services = [
        (1, "Jo‘mrakni almashtirish", "Замена смесителя", "Сантехника", "Santexnika", "fixed", 150000, "шт", 60),
        (2, "Rozetka yoki kalitni almashtirish", "Замена розетки или выключателя", "Электрика", "Elektr", "fixed", 60000, "шт", 30),
        (3, "Eshik qulfini ta’mirlash", "Ремонт или замена замка двери", "Окна и двери", "Deraza va eshiklar", "from", 100000, "шт", 60),
        (4, "Diagnostika", "Диагностика (выезд мастера)", "Общее", "Umumiy", "fixed", 50000, "выезд", 30),
        (5, "Kanalizatsiya tiqilishini tozalash", "Прочистка засора в квартире", "Сантехника", "Santexnika", "fixed", 80000, "шт", 45),
        (6, "Unitazni o‘rnatish", "Установка унитаза", "Сантехника", "Santexnika", "fixed", 250000, "шт", 120),
        (7, "Suv isitgichni o‘rnatish", "Монтаж водонагревателя", "Сантехника", "Santexnika", "from", 300000, "шт", 120),
        (8, "Lyustra o‘rnatish", "Установка люстры или светильника", "Электрика", "Elektr", "fixed", 120000, "шт", 60),
        (9, "Avtomatni almashtirish", "Замена автомата в квартирном щите", "Электрика", "Elektr", "fixed", 80000, "шт", 30),
        (10, "Elektr simini tortish", "Прокладка кабеля", "Электрика", "Elektr", "per_unit", 15000, "м", 60),
        (11, "Plastik derazani sozlash", "Регулировка пластикового окна", "Окна и двери", "Deraza va eshiklar", "fixed", 100000, "створка", 45),
        (12, "Deraza zichlagichini almashtirish", "Замена уплотнителя окна", "Окна и двери", "Deraza va eshiklar", "per_unit", 25000, "м", 60),
        (13, "Devorni teshish", "Сверление отверстия в стене", "Общее", "Umumiy", "per_unit", 20000, "шт", 15),
        (14, "Kirish eshigi qulfini almashtirish", "Замена личинки замка входной двери", "Окна и двери", "Deraza va eshiklar", "fixed", 180000, "шт", 45),
    ]
    insert("services", [{"id": s[0], "title_uz": s[1], "title_ru": s[2], "category": s[3], "category_uz": s[4], "price_type": s[5], "price": s[6],
                         "unit": s[7], "ikpu": None, "vat_percent": 0, "duration_min": s[8], "active": True, "updated_at": NOW - dt.timedelta(days=30)}
                        for s in services])
    SERVICE = {s[0]: s for s in services}
    OUT.append("UPDATE catalog_nodes SET service_id = 1 WHERE id = 104; UPDATE catalog_nodes SET service_id = 2 WHERE id = 111;"
               " UPDATE catalog_nodes SET service_id = 3 WHERE id = 130; SELECT setval('services_id_seq', 100);")

    # ---------- materials and tools
    # name uz, name ru, unit, sale price, minimum, maker, article, purchase price, group of analogues.
    # 15 and 16 are the same goods as 12 and 5 made by another company: separate items with their own balances.
    mats = [(1, "Rezina prokladka ½″", "Прокладка резиновая ½″", "шт", 3000, 30, "", "", 2000, None),
            (2, "FUM lenta", "Лента ФУМ", "шт", 10000, 10, "", "", 6500, None),
            (3, "Sifon (rakovina uchun)", "Сифон для раковины", "шт", 45000, 5, "Ani Plast", "A0115", 31000, None),
            (4, "LED lampa E27 10 Vt", "Лампа LED E27 10 Вт", "шт", 18000, 20, "Akfa Lighting", "AK-10E27", 11500, None),
            (5, "Avtomat 16 A", "Автомат 16 А", "шт", 60000, 5, "IEK", "MVA20-1-016-C", 41000, 2),
            (6, "Kabel VVG 3×2,5", "Кабель ВВГ 3×2,5", "м", 12000, 50, "", "", 8800, None),
            (7, "Oshxona jo‘mragi", "Смеситель для кухни", "шт", 280000, 2, "", "", 205000, None),
            (8, "Egiluvchan shlang 60 sm", "Гибкая подводка 60 см", "шт", 25000, 10, "", "", 16000, None),
            (9, "Ikkitalik rozetka", "Розетка двойная", "шт", 35000, 8, "Viko", "90961055", 24000, None),
            (10, "Bir klavishli kalit", "Выключатель одноклавишный", "шт", 25000, 8, "Viko", "90961001", 17000, None),
            (11, "Datchikli chiroq", "Светильник с датчиком движения", "шт", 95000, 6, "", "", 68000, None),
            (12, "Silikon germetik 280 ml", "Герметик силиконовый 280 мл", "шт", 48000, 5, "Ceresit", "CS25", 35000, 1),
            (13, "Eshik dovodchigi", "Доводчик дверной", "шт", 220000, 2, "", "", 160000, None),
            (14, "Chiqindi qoplari 120 l", "Мешки для мусора 120 л", "упак", 30000, 10, "", "", 19000, None),
            (15, "Silikon germetik 280 ml", "Герметик силиконовый 280 мл", "шт", 42000, 3, "Soudal", "SIL-U280", 30000, 1),
            (16, "Avtomat 16 A", "Автомат 16 А", "шт", 48000, 3, "EKF", "mcb4763-1-16C", 32000, 2)]
    insert("material_groups", [{"id": 1, "name_uz": mats[11][1], "name_ru": mats[11][2]}, {"id": 2, "name_uz": mats[4][1], "name_ru": mats[4][2]}])
    insert("materials", [{"id": m[0], "name_uz": m[1], "name_ru": m[2], "unit": m[3], "price": m[4], "min_qty": m[5], "active": True,
                          "brand": m[6], "article": m[7], "cost": m[8], "group_id": m[9]} for m in mats])
    COST = {m[0]: m[8] for m in mats}
    MAT_NAME = {m[0]: m[2] for m in mats}
    warehouse = {m[0]: 0.0 for m in mats}
    hands: dict[tuple[int, int], float] = {}
    moves = []
    t0 = NOW - dt.timedelta(days=92)
    initial = {1: 200, 2: 40, 3: 15, 4: 120, 5: 20, 6: 300, 7: 4, 8: 40, 9: 30, 10: 30, 11: 20, 12: 20, 13: 6, 14: 40, 15: 0, 16: 0}
    for m, q in initial.items():
        if not q:
            continue
        warehouse[m] += q
        moves.append({"material_id": m, "kind": "receipt", "qty": q, "actor_id": ADMIN, "comment": "Начальный остаток", "created_at": t0})
    issue_plan = {W["bobur"]: {1: 40, 2: 10, 3: 5, 8: 10, 7: 2, 12: 4}, W["sherzod"]: {1: 40, 2: 10, 3: 5, 8: 10, 12: 4},
                  W["sardor"]: {4: 30, 5: 6, 9: 10, 10: 10, 11: 6, 6: 50}, W["alisher"]: {4: 30, 5: 6, 9: 8, 10: 8, 11: 6},
                  W["rustam"]: {12: 6, 13: 3}, W["gulnora"]: {14: 15}}
    for w_, items in issue_plan.items():
        for m, q in items.items():
            warehouse[m] -= q
            hands[(w_, m)] = hands.get((w_, m), 0) + q
            moves.append({"material_id": m, "kind": "issue", "qty": q, "holder_id": w_, "actor_id": MALIKA, "created_at": t0 + dt.timedelta(days=1, hours=2)})
    for m, q in {1: 10, 2: 3, 3: 1, 8: 4}.items():  # the presenter's own stock for the live report
        warehouse[m] -= q
        hands[(PRESENTER, m)] = q
        moves.append({"material_id": m, "kind": "issue", "qty": q, "holder_id": PRESENTER, "actor_id": MALIKA,
                      "created_at": NOW - dt.timedelta(days=6, hours=3)})
    # monthly deliveries; sealant and circuit breakers came from other makers than before
    for days, items in ((35, {1: 150, 4: 80, 8: 20, 3: 10, 15: 12, 16: 10}), (4, {2: 20, 9: 10, 12: 6})):
        for m, q in items.items():
            warehouse[m] += q
            moves.append({"material_id": m, "kind": "receipt", "qty": q, "actor_id": ADMIN, "comment": "Поставка ООО «Qurilish Savdo»",
                          "created_at": NOW - dt.timedelta(days=days)})
    # the storerooms of the complexes (ЖК): the everyday consumables moved there from the common warehouse;
    # their own minimum — Chilonzor is short of sealant, the dispatcher sees it in red
    cx_stock = {1: {1: (30, 20), 4: (20, 10), 8: (6, 4), 14: (10, 5)}, 2: {1: (20, 15), 4: (15, 10), 12: (3, 4)},
                3: {1: (25, 15), 4: (10, 10), 2: (5, 3)}}
    for cx, items in cx_stock.items():
        for m, (q, _) in items.items():
            warehouse[m] -= q
            moves.append({"material_id": m, "kind": "transfer", "qty": q, "complex_id": None, "to_complex_id": cx,
                          "actor_id": DILNOZA if cx == 3 else MALIKA, "comment": "В кладовую ЖК", "created_at": NOW - dt.timedelta(days=20)})

    tools = [("INV-0001", "Перфоратор HR2470", W["sardor"], "ok", None, "Makita", "482913K"),
             ("INV-0002", "Прочистная машина K-45", W["bobur"], "ok", None, "Ridgid", "K45-77310"),
             ("INV-0003", "Стремянка 7 ступеней", None, "ok", None, "", ""),
             ("INV-0004", "Мультиметр 117", W["alisher"], "ok", 12, "Fluke", "39940218"),
             ("INV-0005", "Набор ключей, 40 предметов", W["sherzod"], "ok", None, "Stanley", ""),
             ("INV-0006", "Шуруповёрт GSR 120", W["rustam"], "ok", None, "Bosch", "3601JF7000-512"),
             ("INV-0007", "Детектор утечки газа", W["sherzod"], "ok", 5, "Testo", "0632-31734"),
             ("INV-0008", "Клещи токоизмерительные", None, "repair", 40, "UNI-T", "UT203-20491"),
             ("INV-0009", "Пылесос строительный", W["gulnora"], "ok", None, "Karcher", "1629-880-112"),
             ("INV-0010", "Лестница-трансформер 4×4", None, "ok", None, "", "")]
    tool_rows, tool_moves = [], []
    tool_place = {"INV-0003": 1, "INV-0010": 3}  # ladders kept in the storerooms of Yunusobod and Mirzo Ulug‘bek
    for i, (inv, name, holder, status, check, brand, serial) in enumerate(tools, 1):
        tool_rows.append({"id": i, "inv_number": inv, "name": name, "brand": brand, "serial_number": serial, "holder_id": holder, "complex_id": tool_place.get(inv), "status": status,
                          "next_check": (TODAY + dt.timedelta(days=check)).date() if check else None,
                          "comment": "Не держит заряд" if status == "repair" else None, "created_at": t0})
        if inv in tool_place:
            tool_moves.append({"tool_id": i, "kind": "relocate", "to_complex_id": tool_place[inv], "actor_id": ADMIN, "created_at": t0 + dt.timedelta(days=1)})
        if holder:
            tool_moves.append({"tool_id": i, "kind": "issue", "to_id": holder, "actor_id": MALIKA, "created_at": t0 + dt.timedelta(days=1)})
        if status == "repair":
            tool_moves.append({"tool_id": i, "kind": "repair", "actor_id": MALIKA, "comment": "Не держит заряд", "created_at": NOW - dt.timedelta(days=4)})
    insert("tools", tool_rows)
    # what the scanners know: in-store bar codes (prefix 2) of the goods, serial numbers of the tools, two codes nobody has bound yet
    codes = [{"code": c, "code_key": "G:0" + c, "material_id": m, "scans": 1 + m % 4} for m, c in
             ((m, ean13(f"2{26:03d}{m:08d}")) for m in (3, 4, 5, 9, 10, 12, 15, 16))]
    codes += [{"code": t["serial_number"], "code_key": "S:" + "".join(c for c in t["serial_number"].upper() if c.isalnum()), "tool_id": t["id"], "scans": 1}
              for t in tool_rows if t["serial_number"]]
    codes += [{"code": c, "code_key": k, "scans": n, "seen_by": W["bobur"]} for c, k, n in
              ((ean13("202600000777"), "G:0" + ean13("202600000777"), 3), ("TQ-88213-A", "S:TQ88213A", 1))]
    insert("item_codes", codes, ["code", "code_key", "material_id", "tool_id", "scans", "seen_by"])

    # ---------- requests
    req_rows, events, billing, followers = [], [], [], []
    rid = 0
    nodes, weights = zip(*NODE_WEIGHTS.items())

    def cat_titles(node, other=False):
        n = cat[node]
        if other:
            return n["title_uz"] + " › Boshqa", n["title_ru"] + " › Другое"
        return n["title_uz"], n["title_ru"]

    class NotYet(Exception):
        """The next step of a request lies in the future: the request stays where it is now."""

    def ev(r, kind, actor, action, frm, to, at, comment=None, target=None):
        if at > NOW:
            raise NotYet
        events.append({"request_id": r, "actor_kind": kind, "actor_id": actor, "action": action, "from_status": frm, "to_status": to,
                       "comment": comment, "created_at": at, "target_staff_id": target})

    def absent(worker, day):
        a = ABSENT.get(worker)
        return bool(a) and a[0] <= day <= a[1]

    def pick_worker(node, at=None, exclude=()):
        spec = cat[node]["specialization"] if node in cat else None
        day = (at or NOW).date()
        free = [w_ for w_ in BY_SPEC.get(spec, BY_SPEC[None]) if not absent(w_, day) and w_ not in exclude]
        return rnd.choice(free or [w_ for w_ in BY_SPEC[None] if w_ not in exclude] or BY_SPEC[None])

    bookings: dict[int, list] = {}

    def book(worker, earliest, minutes, **kw):
        """The first time from earliest when the worker is at work and free (15 minutes for the road between visits)."""
        t = next_slot(earliest, **kw)
        for _ in range(400):
            end = t + dt.timedelta(minutes=minutes)
            busy = any(t < b_end + dt.timedelta(minutes=15) and b_start < end + dt.timedelta(minutes=15) for b_start, b_end in bookings.get(worker, []))
            if not busy and not absent(worker, t.date()):
                bookings.setdefault(worker, []).append((t, end))
                return t
            t = next_slot(t + dt.timedelta(minutes=30), **kw)
        return t

    prem_by_id = {p["id"]: p for p in premises}
    resident_apartments = [a[0] for a in apartments if a[0] in resident_of]

    # requests taken by phone come from any apartment except those kept for the live login
    callers = [a for a in apartments if (a[1]["id"], a[4]) not in LIVE_FLATS]

    def pick_premise(node):
        """A premise and its Telegram resident (None for requests taken by phone)."""
        if rnd.random() < 0.78:
            pr = rnd.choice(resident_apartments)
            return pr, resident_of[pr], "telegram"
        pr = rnd.choice(callers)[0]
        return pr, None, "phone"

    house_of = {p["id"]: p["house_id"] for p in premises}

    def disp_of(premise_id):
        """The dispatcher of the premise's complex: Dilnoza serves Mirzo Ulug‘bek, Malika the other two."""
        return DILNOZA if house_of[premise_id] == 3 else MALIKA

    def new_request(created, node, status, *, premise=None, resident=None, source=None, other=False, priority=None, desc=None):
        nonlocal rid
        rid += 1
        if premise is None:
            premise, resident, source = pick_premise(node)
        n = cat[node]
        lang = lang_of.get(resident, rnd.choice(["uz", "ru"])) if resident else rnd.choice(["uz", "ru"])
        prio = priority or n["priority"]
        if node == 100 and rnd.random() < 0.4:
            prio = "emergency"
        sla = {"emergency": (30, 1440)}.get(prio, (n["sla_react_min"], n["sla_resolve_min"]))
        cu, cr = cat_titles(node, other)
        r = {"id": rid, "premise_id": premise, "tg_user_id": resident, "created_by_staff": None if source == "telegram" else disp_of(premise),
             "source": source, "catalog_node_id": node, "description": desc if desc is not None else descr(node, lang), "language": lang,
             "priority": prio, "status": status, "unverified": False, "react_deadline": created + dt.timedelta(minutes=sla[0]),
             "resolve_deadline": created + dt.timedelta(minutes=sla[1]), "created_at": created, "updated_at": created,
             "category_uz": cu, "category_ru": cr, "visit_duration_min": n["duration_min"] or 60, "autoplan": False,
             "payment_status": "none", "paid": False, "reopen_count": 0, "overdue_notified": False, "emergency_alerted": prio == "emergency",
             "contact_phone": None if source == "telegram" else people.get(owner_of.get(premise), (None, None, None))[2]}
        if n["responsibility"] == "owner" and not other:
            svc = SERVICE.get(n["service_id"]) if n["service_id"] else None
            r.update(paid=True, service_id=svc[0] if svc else None, price_type=svc[5] if svc else "estimate", agreed_price=svc[6] if svc else None,
                     offer_accepted_at=created)
        actor = ("resident", resident) if source == "telegram" else ("staff", disp_of(premise))
        ev(rid, actor[0], actor[1], "create", None, "new", created)
        req_rows.append(r)
        return r

    def run_work(r, start, worker, **kw):
        """Plays the request through: assign, accept, visit, work, report (straight to the resident), acceptance — up to now."""
        try:
            play(r, start, worker, **kw)
        except NotYet:
            pass

    def play(r, start, worker, *, until="closed", late=False, rejected=False, rating=None):
        node = r["catalog_node_id"]
        created = r["created_at"]
        disp = disp_of(r["premise_id"])
        t_assign = start + dt.timedelta(minutes=rnd.randint(4, 45))
        if until == "closed" and rnd.random() < 0.035:  # the first worker refuses, the dispatcher gives it to another one
            ev(r["id"], "staff", disp, "assign", "new", "assigned", t_assign, target=worker)
            reason = rnd.choice(["Занят другой заявкой", "Далеко от адреса", "Не мой профиль"])
            ev(r["id"], "staff", worker, "decline", "assigned", "new", t_assign + dt.timedelta(minutes=rnd.randint(5, 20)), comment=reason)
            t_assign += dt.timedelta(minutes=rnd.randint(25, 40))
            worker = pick_worker(node, t_assign, exclude=(worker,))
        ev(r["id"], "staff", disp, "assign", "new", "assigned", t_assign, target=worker)
        r.update(assignee_id=worker, status="assigned")
        if until == "assigned":
            return
        t_accept = t_assign + dt.timedelta(minutes=rnd.randint(3, 25 if r["priority"] == "normal" else 12))
        ev(r["id"], "staff", worker, "accept", "assigned", "assigned", t_accept)
        r["reacted_at"] = t_accept
        r["work_stage"] = "accepted"
        if r["priority"] == "emergency":
            visit = t_accept + dt.timedelta(minutes=rnd.randint(10, 30))
        elif r["priority"] == "urgent":  # the same day when it can be done in working hours, else the first thing in the morning
            visit = book(worker, t_accept + dt.timedelta(minutes=rnd.randint(30, 150)), r["visit_duration_min"], min_hour=8, max_hour=19)
        else:
            visit = book(worker, t_accept + dt.timedelta(minutes=rnd.randint(60, 900)), r["visit_duration_min"])
        if late:
            visit = book(worker, r["resolve_deadline"] + dt.timedelta(hours=rnd.randint(2, 20)), r["visit_duration_min"])
        r["visit_at"] = visit
        ev(r["id"], "staff", disp, "schedule", None, None, t_accept + dt.timedelta(minutes=2), comment=visit.strftime("%d.%m в %H:%M"))
        if until == "accepted":
            return
        t_route = max(t_accept + dt.timedelta(minutes=2), visit - dt.timedelta(minutes=rnd.randint(15, 30)))
        ev(r["id"], "staff", worker, "en_route", "assigned", "in_progress", t_route)
        r.update(status="in_progress", work_stage="en_route")
        if until == "en_route":
            return
        t_site = max(t_route + dt.timedelta(minutes=5), visit + dt.timedelta(minutes=rnd.randint(-5, 10)))
        ev(r["id"], "staff", worker, "on_site", "in_progress", "in_progress", t_site)
        r["work_stage"] = "on_site"
        if until == "on_site":
            return
        t_start = t_site + dt.timedelta(minutes=rnd.randint(3, 10))
        ev(r["id"], "staff", worker, "start_work", "in_progress", "in_progress", t_start)
        r["work_stage"] = "working"
        if until == "working":
            return
        if until == "paused":
            reason = rnd.choice(["need_material", "no_access"])
            ev(r["id"], "staff", worker, "pause", "in_progress", "paused", t_start + dt.timedelta(minutes=20),
               comment={"need_material": "Нужен материал: заказали на складе", "no_access": "Нет доступа в помещение: никого нет дома"}[reason])
            r.update(status="paused", pause_reason=reason, paused_at=t_start + dt.timedelta(minutes=20))
            return
        t_report = t_start + dt.timedelta(minutes=(r["visit_duration_min"] or 60) + rnd.randint(-15, 25))
        if t_report > NOW:  # still working: no write-offs and no final price yet
            raise NotYet
        if node in MATERIALS_FOR and rnd.random() < 0.55:
            for m, q in MATERIALS_FOR[node]:
                if hands.get((worker, m), 0) < q and warehouse[m] >= q * 6:  # ran out: the warehouse issues more
                    hands[(worker, m)] = hands.get((worker, m), 0) + q * 5
                    warehouse[m] -= q * 5
                    moves.append({"material_id": m, "kind": "issue", "qty": q * 5, "holder_id": worker, "actor_id": MALIKA,
                                  "created_at": t_report - dt.timedelta(hours=3)})
                if hands.get((worker, m), 0) >= q:
                    hands[(worker, m)] -= q
                    moves.append({"material_id": m, "kind": "writeoff", "qty": q, "holder_id": worker, "request_id": r["id"], "actor_id": worker,
                                  "created_at": t_report})
        if r["paid"]:
            amount = r.get("agreed_price") or rnd.choice([70000, 90000, 120000])
            if r.get("price_type") == "from":
                amount += rnd.choice([0, 20000, 50000])
            r["final_price"] = amount
        # the report goes straight to the resident for acceptance
        ev(r["id"], "staff", worker, "report", "in_progress", "resident_review", t_report, comment=rnd.choice(REPORTS.get(node, ["Работа выполнена"])))
        r.update(status="resident_review", work_stage="working", resident_review_at=t_report)
        t_review = t_report
        if rejected:
            t_rej = t_review + dt.timedelta(hours=rnd.randint(1, 6))
            lang = r["language"]
            ev(r["id"], "resident", r["tg_user_id"], "resident_reject", "resident_review", "returned", t_rej,
               comment="Через день снова подтекает" if lang == "ru" else "Bir kundan keyin yana oqyapti")
            r.update(status="returned", resident_review_at=None, reopen_count=1)
            if until == "returned":
                return
            t_back = t_rej + dt.timedelta(minutes=rnd.randint(20, 90))
            ev(r["id"], "staff", disp, "assign", "returned", "assigned", t_back, target=worker)
            ev(r["id"], "staff", worker, "accept", "assigned", "assigned", t_back + dt.timedelta(minutes=10))
            v2 = book(worker, t_back + dt.timedelta(hours=2), r["visit_duration_min"])
            ev(r["id"], "staff", worker, "start_work", "assigned", "in_progress", v2)
            t_review = v2 + dt.timedelta(minutes=40)
            ev(r["id"], "staff", worker, "report", "in_progress", "resident_review", t_review, comment="Переделал соединение, проверил")
            r.update(status="resident_review", resident_review_at=t_review)
        if until == "resident_review":
            return
        # acceptance: by the resident, by the dispatcher after a call (phone requests) or automatically after 72 h
        if r["source"] == "telegram" and rnd.random() < 0.97:
            t_close = t_review + dt.timedelta(minutes=rnd.choices([rnd.randint(5, 90), rnd.randint(90, 300), rnd.randint(300, 900)], [62, 28, 10])[0])
            if rating is None:
                rating = rnd.choices([5, 4, 3, 2, 1, None], [55, 22, 6, 3, 2, 12])[0]
            comment = None
            if rating:
                ru, uz = rnd.choice(GOOD_COMMENTS if rating >= 4 else MID_COMMENTS if rating == 3 else [(None, None)])
                comment = uz if r["language"] == "uz" else ru
            ev(r["id"], "resident", r["tg_user_id"], "resident_accept", "resident_review", "closed", t_close, comment=comment)
            r.update(rating=rating, rating_comment=comment, rated_at=t_close if rating else None)
            if rating and rating <= 2:
                code, ru, uz = rnd.choice(LOW)
                r["rating_reasons"] = [code]
                r["rating_comment"] = uz if r["language"] == "uz" else ru
                title = {"late": "Долго / опоздали", "dirty": "Не убрали за собой", "not_fixed": "Проблема не решена"}[code]
                ev(r["id"], "resident", r["tg_user_id"], "low_rating", None, None, t_close + dt.timedelta(minutes=2),
                   comment=f"{rating}★ {title}: {r['rating_comment']}")
        elif r["source"] == "telegram":
            t_close = t_review + dt.timedelta(hours=72, minutes=1)
            ev(r["id"], "system", None, "auto_close", "resident_review", "closed", t_close)
        else:
            t_close = t_review + dt.timedelta(minutes=rnd.randint(20, 150))
            ev(r["id"], "staff", disp, "close", "resident_review", "closed", t_close, comment="Житель подтвердил по телефону")
        r.update(status="closed", closed_at=t_close, updated_at=t_close)
        if t_close > r["resolve_deadline"] or late:
            r["overdue_notified"] = True
            ev(r["id"], "system", None, "overdue", None, None, r["resolve_deadline"] + dt.timedelta(minutes=1))
        if r["paid"] and r.get("final_price"):
            r["payment_status"] = "pending"
            billing.append({"kind": "charge", "premise_id": r["premise_id"], "request_id": r["id"], "amount": r["final_price"], "created_at": t_close,
                            "exported_at": t_close + dt.timedelta(days=rnd.randint(2, 6)) if t_close < NOW - dt.timedelta(days=8) else None})
            if t_close < NOW - dt.timedelta(hours=20) and rnd.random() < 0.88:
                method = rnd.choices(["cash", "click", "payme", "uzum", "transfer"], [35, 25, 28, 7, 5])[0]
                t_paid = t_close + dt.timedelta(hours=rnd.randint(1, 30))
                if t_paid < NOW:
                    r.update(payment_status="paid", payment_method=method, paid_at=t_paid)
                    ev(r["id"], "staff", disp_of(r["premise_id"]), "payment", None, None, t_paid, comment=method)
                    billing.append({"kind": "payment", "premise_id": r["premise_id"], "request_id": r["id"], "amount": r["final_price"],
                                    "method": method, "created_at": t_paid,
                                    "exported_at": t_paid + dt.timedelta(days=rnd.randint(2, 6)) if t_paid < NOW - dt.timedelta(days=8) else None})

    # history: 90 days, 3–7 requests a day (fewer on Sundays)
    incidents, inc_id = [], 0
    for day in range(90, 0, -1):
        d0 = TODAY - dt.timedelta(days=day)
        count = rnd.randint(1, 3) if d0.isoweekday() == 7 else rnd.randint(3, 7)
        for _ in range(count):
            created = d0 + dt.timedelta(minutes=rnd.choice([rnd.randint(7 * 60, 22 * 60), rnd.randint(8 * 60, 20 * 60)]))
            node = rnd.choices(nodes, weights)[0]
            other = node == 13
            r = new_request(created, node, "new", other=other)
            roll = rnd.random()
            if roll < 0.04 and r["source"] == "telegram":  # the resident changed their mind
                t = created + dt.timedelta(minutes=rnd.randint(10, 120))
                ev(r["id"], "resident", r["tg_user_id"], "cancel", "new", "cancelled", t)
                r.update(status="cancelled", closed_at=t, updated_at=t)
            elif roll < 0.075:  # rejected by the dispatcher with a reason
                reason = rnd.choice([("duplicate", "Дубль заявки"), ("owner_zone", "Зона собственника — можем выполнить как платную услугу"),
                                     ("supplier_zone", "Вопрос к поставщику ресурса")])
                t = created + dt.timedelta(minutes=rnd.randint(10, 90))
                ev(r["id"], "staff", disp_of(r["premise_id"]), "cancel", "new", "cancelled", t, comment=reason[1])
                r.update(status="cancelled", closed_at=t, updated_at=t)
            else:
                run_work(r, created, pick_worker(node, created), late=rnd.random() < 0.06,
                         rejected=r["source"] == "telegram" and rnd.random() < 0.04)
        # occasional mass incidents in the history
        if day in (74, 51, 23):
            h = rnd.choice(houses)
            inc_id += 1
            node, title_ru, title_uz, res_ru, res_uz = {
                74: (103, "Нет холодной воды во всём доме", "Butun uyda sovuq suv yo‘q", "Водоканал устранил аварию на вводе, вода подана",
                     "Suvoqova kirishdagi avariyani bartaraf etdi, suv berildi"),
                51: (112, "Отключение электроэнергии по всему кварталу", "Butun kvartalda elektr o‘chirildi", "Электросети восстановили питание",
                     "Elektr tarmoqlari ta’minotni tikladi"),
                23: (140, "Не работает домофон в подъездах", "Podyezdlarda domofon ishlamayapti", "Заменили блок питания домофона",
                     "Domofon quvvat bloki almashtirildi")}[day]
            t_inc = d0 + dt.timedelta(hours=8, minutes=40)
            incidents.append({"id": inc_id, "kind": "incident", "house_id": h["id"], "catalog_node_id": node, "title_ru": title_ru, "title_uz": title_uz,
                              "status": "resolved", "notified": True, "resolution_ru": res_ru, "resolution_uz": res_uz,
                              "created_by": DILNOZA if h["id"] == 3 else MALIKA,
                              "created_at": t_inc, "resolved_at": t_inc + dt.timedelta(hours=rnd.randint(3, 7)), "ends_at": t_inc + dt.timedelta(hours=6)})
            for _ in range(rnd.randint(2, 4)):
                cands = [a for a in apartments if a[1]["id"] == h["id"] and a[0] in resident_of]
                a = rnd.choice(cands)
                r = new_request(t_inc + dt.timedelta(minutes=rnd.randint(5, 90)), node if node != 112 else 110, "new", premise=a[0],
                                resident=resident_of[a[0]], source="telegram")
                r.update(incident_id=inc_id, status="closed", closed_at=incidents[-1]["resolved_at"], updated_at=incidents[-1]["resolved_at"])
                ev(r["id"], "staff", disp_of(r["premise_id"]), "incident_resolved", "new", "closed", incidents[-1]["resolved_at"], comment=res_ru)

    # ---------- today and open requests: something in every status
    def recent(hours_ago_min, hours_ago_max):
        return NOW - dt.timedelta(minutes=rnd.randint(int(hours_ago_min * 60), int(hours_ago_max * 60)))

    def resident_req(node, created, status="new", **kw):
        a = rnd.choice([a for a in apartments if a[0] in resident_of])
        return new_request(created, node, status, premise=a[0], resident=resident_of[a[0]], source="telegram", **kw)

    # new, waiting for the dispatcher (planned by hand: autoplan = false)
    r = resident_req(102, recent(0.3, 0.6))
    r = resident_req(131, recent(0.8, 1.5))
    tomorrow = next_slot((TODAY + dt.timedelta(days=1)).replace(hour=14))
    r.update(preferred_from=tomorrow, preferred_to=tomorrow + dt.timedelta(hours=2))
    ev(r["id"], "resident", r["tg_user_id"], "resident_slot", None, None, r["created_at"] + dt.timedelta(minutes=3),
       comment=tomorrow.strftime("%d.%m с %H:%M") + " до " + (tomorrow + dt.timedelta(hours=2)).strftime("%H:%M"))
    r = resident_req(200, recent(1.5, 2.5))
    r.update(visit_asap=True)
    ev(r["id"], "resident", r["tg_user_id"], "resident_asap", None, None, r["created_at"] + dt.timedelta(minutes=2), comment="как можно скорее")
    r = new_request(recent(2, 3), 401, "new", premise=rnd.choice(callers)[0], resident=None, source="phone",
                    desc="Звонок: у контейнеров со стороны парковки не вывезли мусор")
    r = resident_req(104, recent(3, 4))  # paid: replace a mixer
    # assigned with a visit later today / tomorrow
    for node in (101, 111, 140):
        r = resident_req(node, recent(5, 20))
        run_work(r, r["created_at"], pick_worker(node), until="accepted")
        if r["visit_at"] < NOW:
            r["visit_at"] = book(r["assignee_id"], NOW + dt.timedelta(hours=1), r["visit_duration_min"])
    r = resident_req(130, recent(6, 10))
    run_work(r, r["created_at"], W["rustam"], until="assigned")
    r["visit_at"] = book(W["rustam"], (TODAY + dt.timedelta(days=1)).replace(hour=10), r["visit_duration_min"])
    # in progress right now: the visit started 40 minutes ago
    for node, stage in ((102, "en_route"), (110, "working"), (201, "on_site")):
        r = resident_req(node, NOW - dt.timedelta(hours=rnd.randint(3, 5)))
        worker = W["sardor"] if node == 110 else pick_worker(node)
        t_assign = r["created_at"] + dt.timedelta(minutes=10)
        ev(r["id"], "staff", disp_of(r["premise_id"]), "assign", "new", "assigned", t_assign, target=worker)
        ev(r["id"], "staff", worker, "accept", "assigned", "assigned", t_assign + dt.timedelta(minutes=7))
        visit = NOW - dt.timedelta(minutes=40)
        bookings.setdefault(worker, []).append((visit, visit + dt.timedelta(minutes=r["visit_duration_min"])))
        r.update(assignee_id=worker, reacted_at=t_assign + dt.timedelta(minutes=7), visit_at=visit)
        steps = [("en_route", "en_route", visit - dt.timedelta(minutes=20)), ("on_site", "on_site", visit),
                 ("start_work", "working", visit + dt.timedelta(minutes=6))]
        for action, st, t in steps:
            ev(r["id"], "staff", worker, action, "assigned" if action == "en_route" else "in_progress", "in_progress", t)
            r.update(status="in_progress", work_stage=st)
            if st == stage:
                break
    # emergency: leak from above, a plumber who is not busy right now is on the way
    busy_now = {w_ for w_, bs in bookings.items() if any(b0 <= NOW <= b1 for b0, b1 in bs)}
    em_w = next((w_ for w_ in BY_SPEC["plumber"] if w_ not in busy_now and not absent(w_, NOW.date())), W["bobur"])
    r = resident_req(100, NOW - dt.timedelta(minutes=35), priority="emergency", desc="С потолка в ванной льёт вода, соседей сверху нет дома")
    ev(r["id"], "staff", disp_of(r["premise_id"]), "assign", "new", "assigned", r["created_at"] + dt.timedelta(minutes=4), target=em_w)
    ev(r["id"], "staff", em_w, "accept", "assigned", "assigned", r["created_at"] + dt.timedelta(minutes=6))
    ev(r["id"], "staff", em_w, "en_route", "assigned", "in_progress", r["created_at"] + dt.timedelta(minutes=8))
    r.update(status="in_progress", work_stage="en_route", assignee_id=em_w, reacted_at=r["created_at"] + dt.timedelta(minutes=6),
             visit_at=r["created_at"] + dt.timedelta(minutes=30), visit_duration_min=60)
    def reach(node, worker, until, hours_ago, phone=False, **kw):
        """A request that has really got to `until` by now: if its visit would still be ahead, it is made earlier."""
        nonlocal rid
        for extra in range(0, 96, 12):
            mark = (rid, len(req_rows), len(events), len(moves), len(billing), dict(hands), dict(warehouse))
            t = NOW - dt.timedelta(hours=hours_ago + extra)
            r = (new_request(t, node, "new", premise=rnd.choice(callers)[0], resident=None, source="phone") if phone
                 else resident_req(node, t))
            run_work(r, r["created_at"], worker or pick_worker(node, r["created_at"]), until=until, **kw)
            if r["status"] == until:
                return r
            rid = mark[0]  # undo the attempt and try with an earlier creation time
            del req_rows[mark[1]:], events[mark[2]:], moves[mark[3]:], billing[mark[4]:]
            hands.clear(), hands.update(mark[5]), warehouse.clear(), warehouse.update(mark[6])
        raise SystemExit(f"could not build a request in status {until}")

    # paused
    for node in (101, 202):
        reach(node, None, "paused", 26)
    # waiting for the resident's acceptance
    for node in (111, 200):
        reach(node, None, "resident_review", 24)
    # done on a request taken by phone: the resident is not in Telegram, the dispatcher calls and closes it
    reach(102, W["sherzod"], "resident_review", 8, phone=True)
    # returned by the resident with remarks
    reach(101, W["bobur"], "returned", 51, rejected=True)
    # overdue: lift button and a window, the deadline has passed
    r = resident_req(131, NOW - dt.timedelta(days=4))
    run_work(r, r["created_at"], W["rustam"], until="assigned")
    r["visit_at"] = book(W["rustam"], NOW + dt.timedelta(hours=2), r["visit_duration_min"])
    r["overdue_notified"] = True
    ev(r["id"], "system", None, "overdue", None, None, r["resolve_deadline"] + dt.timedelta(minutes=1))
    # closed today with ratings (dashboard "closed today")
    for node in (102, 200, 140):
        # reach(): on a Monday or in the morning yesterday's job may not be done yet — then it is made earlier
        r = reach(node, None, "resident_review", rnd.randint(26, 40))
        t_close = max(r["resident_review_at"] + dt.timedelta(minutes=10), TODAY + dt.timedelta(minutes=10), NOW - dt.timedelta(minutes=rnd.randint(20, 200)))
        t_close = max(r["resident_review_at"], min(t_close, NOW - dt.timedelta(minutes=1)))  # after the report, never in the future
        ev(r["id"], "resident", r["tg_user_id"], "resident_accept", "resident_review", "closed", t_close)
        r.update(status="closed", closed_at=t_close, rating=5, rated_at=t_close, updated_at=t_close)

    # active incident: lift in house 1, entrance 2 — two requests joined, neighbours follow it
    inc_id += 1
    t_inc = NOW - dt.timedelta(hours=2, minutes=40)
    lift_inc = inc_id
    incidents.append({"id": inc_id, "kind": "incident", "house_id": 1, "entrance": "2", "catalog_node_id": 301,
                      "title_ru": "Не работает лифт во 2 подъезде", "title_uz": "2-podyezdda lift ishlamayapti",
                      "body_ru": "Лифтёр на месте, ждём запчасть для контроллера. Пользуйтесь лестницей.",
                      "body_uz": "Liftchi joyida, kontroller uchun ehtiyot qism kutilmoqda. Zinapoyadan foydalaning.",
                      "ends_at": next_slot(NOW + dt.timedelta(hours=4)), "status": "active", "notified": True, "created_by": MALIKA, "created_at": t_inc})
    ent2 = [a for a in apartments if a[1]["id"] == 1 and a[2] == "2" and a[0] in resident_of]
    lift_req = None
    for a in rnd.sample(ent2, 2):
        r = new_request(t_inc - dt.timedelta(minutes=rnd.randint(5, 40)), 301, "new", premise=a[0], resident=resident_of[a[0]], source="telegram")
        r["incident_id"] = lift_inc
        if lift_req is None:
            lift_req = r
            run_work(r, r["created_at"], W["jasur"], until="working")
            r["visit_at"] = t_inc + dt.timedelta(minutes=20)
        else:
            ev(r["id"], "staff", MALIKA, "incident", None, None, t_inc + dt.timedelta(minutes=3), comment=f"#{lift_inc} Не работает лифт во 2 подъезде")
    tg_ent2 = {resident_of[a[0]] for a in ent2}
    for u in rnd.sample(sorted(tg_ent2), min(5, len(tg_ent2))):
        followers.append({"tg_user_id": u, "incident_id": lift_inc, "created_at": t_inc + dt.timedelta(minutes=rnd.randint(5, 120))})
    # announcements
    inc_id += 1
    hw_day = next_slot((TODAY + dt.timedelta(days=4)).replace(hour=9))
    incidents.append({"id": inc_id, "kind": "announcement", "house_id": 2, "title_ru": f"Отключение горячей воды {hw_day.strftime('%d.%m')} с 9:00 до 17:00",
                      "title_uz": f"{hw_day.strftime('%d.%m')} kuni soat 9:00 dan 17:00 gacha issiq suv o‘chiriladi",
                      "body_ru": "Плановая промывка системы горячего водоснабжения. Просим заранее запастись водой.",
                      "body_uz": "Issiq suv tizimini rejali yuvish. Oldindan suv g‘amlab qo‘yishingizni so‘raymiz.",
                      "ends_at": hw_day.replace(hour=17), "status": "active", "notified": True, "created_by": MALIKA, "created_at": NOW - dt.timedelta(days=1)})
    inc_id += 1
    meet = next_slot((TODAY + dt.timedelta(days=9)).replace(hour=9)).replace(hour=18)
    incidents.append({"id": inc_id, "kind": "announcement", "house_id": None,
                      "title_ru": f"Общее собрание собственников {meet.strftime('%d.%m')} в 18:00",
                      "title_uz": f"Mulkdorlarning umumiy yig‘ilishi {meet.strftime('%d.%m')} soat 18:00 da",
                      "body_ru": "Офис УК, 1 этаж дома Yunusobod 4-kvartal, 12-uy. Повестка: тариф на 2027 год, ремонт кровли, видеонаблюдение во дворе.",
                      "body_uz": "UK ofisi, Yunusobod 4-kvartal, 12-uy, 1-qavat. Kun tartibi: 2027 yil tarifi, tom ta’miri, hovlida videokuzatuv.",
                      "ends_at": meet, "status": "active", "notified": True, "created_by": ADMIN, "created_at": NOW - dt.timedelta(days=2)})

    # a neighbour follows an open common-area request
    common_open = [r for r in req_rows if r["catalog_node_id"] in COMMON and r["status"] not in ("closed", "cancelled") and r["tg_user_id"]]
    for r in common_open[:2]:
        h = prem_by_id[r["premise_id"]]["house_id"]
        neigh = [u for p, u in resident_of.items() if prem_by_id[p]["house_id"] == h and u != r["tg_user_id"]]
        if neigh:
            followers.append({"tg_user_id": rnd.choice(neigh), "request_id": r["id"], "created_at": r["created_at"] + dt.timedelta(minutes=30)})

    # requests made by family members / the tenant belong to them
    fam = [x for x in rp_rows if x["role"] in ("family", "tenant")]
    for x in fam[:4]:
        r = new_request(NOW - dt.timedelta(days=rnd.randint(3, 20), hours=3), rnd.choice([102, 131, 111]), "new", premise=x["premise_id"],
                        resident=x["tg_user_id"], source="telegram")
        run_work(r, r["created_at"], pick_worker(r["catalog_node_id"]))

    # the dispatcher's control of closed requests: earlier days are checked (a few with remarks to the worker);
    # today's closures and the last two of yesterday still wait, so «Контроль закрытых» has work to show
    REMARKS = ["Нет фото после работ — в следующий раз снимайте результат", "Мусор после работ остался у щитка — уберите",
               "Списаны материалы, но на фото их не видно — уточните", "Житель поставил 3★ за сроки — предупреждайте об опоздании"]
    closed = sorted((r for r in req_rows if r["status"] == "closed"), key=lambda r: r["closed_at"])
    left_yesterday = {r["id"] for r in [r for r in closed if r["closed_at"] < TODAY][-2:]}
    for r in closed:
        if r["id"] in left_yesterday or (r["closed_at"] >= TODAY and r["closed_at"] > NOW - dt.timedelta(minutes=90)):
            continue
        if r["closed_at"] >= TODAY and any(x["closed_at"] >= TODAY and x.get("checked_at") for x in closed):
            continue  # today: only the first closure is already checked
        at = min(r["closed_at"] + dt.timedelta(minutes=rnd.randint(20, 16 * 60)), NOW - dt.timedelta(minutes=5))
        by = disp_of(r["premise_id"])
        remark = None
        if r.get("assignee_id") and (rnd.random() < 0.04 or (r.get("rating") == 3 and rnd.random() < 0.4)):
            remark = REMARKS[3] if r.get("rating") == 3 else rnd.choice(REMARKS[:3])
        r.update(checked_at=at, checked_by=by, check_remark=remark)
        ev(r["id"], "staff", by, "check", None, None, at, comment=remark)

    for r in req_rows:  # the SLA watcher must not report the seeded history as fresh news on startup
        if r["status"] not in ("closed", "cancelled") and r["resolve_deadline"] < NOW:
            r["overdue_notified"] = True
    cols = ["id", "premise_id", "tg_user_id", "created_by_staff", "source", "catalog_node_id", "description", "language", "priority", "status",
            "work_stage", "pause_reason", "paused_at", "assignee_id", "unverified", "contact_phone", "react_deadline", "resolve_deadline",
            "reacted_at", "resident_review_at", "closed_at", "rating", "rating_comment", "reopen_count", "overdue_notified", "emergency_alerted",
            "created_at", "updated_at", "category_uz", "category_ru", "paid", "service_id", "price_type", "agreed_price", "final_price",
            "offer_accepted_at", "payment_status", "payment_method", "paid_at", "visit_at", "visit_duration_min", "incident_id",
            "preferred_from", "preferred_to", "visit_asap", "rating_reasons", "rated_at", "autoplan", "checked_at", "checked_by", "check_remark"]
    for r in req_rows:
        last = max([e["created_at"] for e in events if e["request_id"] == r["id"]] + [r["created_at"]])
        r["updated_at"] = max(r.get("updated_at") or r["created_at"], last)
        r.setdefault("visit_asap", False)
    by_req: dict[int, list] = {}
    for e in events:
        by_req.setdefault(e["request_id"], []).append(e)
    for r in req_rows:
        evs = by_req.get(r["id"], [])
        assert evs and evs[0]["action"] == "create", f"request {r['id']}: no create event"
        for e in evs:
            assert e["created_at"] >= r["created_at"], f"request {r['id']}: event {e['action']} before creation"
            assert e["created_at"] <= NOW + dt.timedelta(minutes=1), f"request {r['id']}: event {e['action']} in the future"
        if r["status"] == "closed":
            assert r.get("closed_at") and r["closed_at"] <= NOW, f"request {r['id']}: closed in the future"
    for i in incidents:
        i["complex_id"] = next((h["complex_id"] for h in houses if h["id"] == i.get("house_id")), None)
    insert("incidents", incidents, ["id", "kind", "complex_id", "house_id", "entrance", "catalog_node_id", "title_uz", "title_ru", "body_uz", "body_ru", "ends_at",
                                    "status", "notified", "resolution_uz", "resolution_ru", "created_by", "created_at", "resolved_at"])
    insert("requests", req_rows, cols)
    # a report needs an "after" photo: placeholders for the work of the last three days (queue, acceptance, control)
    if WITH_PHOTOS:
        last_report: dict[int, dt.datetime] = {}
        for e in events:
            if e["action"] == "report":
                last_report[e["request_id"]] = max(e["created_at"], last_report.get(e["request_id"], e["created_at"]))
        by_id = {r["id"]: r for r in req_rows}
        for req_id, at in sorted(last_report.items()):
            if at >= NOW - dt.timedelta(days=3):
                PHOTOS.append({"id": str(uuid.uuid4()), "request_id": req_id, "kind": "after", "mime": "image/jpeg", "created_at": at,
                               "title": by_id[req_id]["category_ru"] or "Работа выполнена"})
        insert("attachments", PHOTOS, ["id", "request_id", "kind", "mime", "created_at"])
    insert("request_events", sorted(events, key=lambda e: (e["created_at"], e["request_id"])),
           ["request_id", "actor_kind", "actor_id", "action", "from_status", "to_status", "comment", "created_at", "target_staff_id"])
    insert("followers", followers, ["tg_user_id", "request_id", "incident_id", "created_at"])
    insert("billing_journal", billing, ["kind", "premise_id", "request_id", "amount", "method", "created_at", "exported_at"])

    # stock: returns, an inventory count and the final balances
    moves.append({"material_id": 14, "kind": "return", "qty": 3, "holder_id": W["gulnora"], "actor_id": MALIKA,
                  "comment": "Возврат остатка", "created_at": NOW - dt.timedelta(days=6)})
    hands[(W["gulnora"], 14)] -= 3
    warehouse[14] += 3
    warehouse[7] = 1  # kitchen mixers: below the minimum — the warehouse shows a warning
    moves.append({"material_id": 7, "kind": "adjust", "qty": 1 - (initial[7] - issue_plan[W["bobur"]].get(7, 0)), "actor_id": MALIKA,
                  "comment": "Инвентаризация", "created_at": NOW - dt.timedelta(days=3)})
    warehouse[13] = 1
    moves.append({"material_id": 13, "kind": "adjust", "qty": 1 - (initial[13] - issue_plan[W["rustam"]].get(13, 0)), "actor_id": MALIKA,
                  "comment": "Инвентаризация", "created_at": NOW - dt.timedelta(days=3)})
    if hands.get((W["bobur"], 12), 0) >= 2:  # the plumber took Soudal for Ceresit: a regrade on his hands, posted by the dispatcher
        hands[(W["bobur"], 12)] -= 1
        hands[(W["bobur"], 15)] = 1
        for m, pair, q in ((12, 15, -1), (15, 12, 1)):
            moves.append({"material_id": m, "pair_material_id": pair, "kind": "regrade", "qty": q, "holder_id": W["bobur"], "actor_id": MALIKA,
                          "comment": "Сверка: на руках Soudal вместо Ceresit", "created_at": NOW - dt.timedelta(days=2)})
    # waybills of the past months are in place; the operations of the current month still wait for theirs —
    # the presenter shows how the system makes them
    moves.sort(key=lambda m: m["created_at"])
    docs, numbers, by_key = [], {}, {}
    prefix = {"receipt": "ПР", "issue": "РС", "return": "ВЗ", "transfer": "ПМ", "adjust": "ИН"}
    for m in moves:
        m["price"] = COST[m["material_id"]]
        month = m["created_at"].astimezone(TZ).strftime("%Y-%m")
        if m["kind"] not in prefix or month == TODAY.strftime("%Y-%m"):
            continue
        key = (month, m["kind"], m.get("complex_id"), m.get("to_complex_id"), m.get("holder_id"), m["created_at"].date() if m["kind"] == "receipt" else None)
        if key not in by_key:
            year = int(month[:4])
            numbers[(m["kind"], year)] = numbers.get((m["kind"], year), 0) + 1
            supplier = "ООО «Qurilish Savdo»" if "Поставка" in (m.get("comment") or "") else None
            by_key[key] = {"id": len(docs) + 1, "kind": m["kind"], "number": f"{prefix[m['kind']]}-{year}-{numbers[(m['kind'], year)]:04d}", "complex_id": m.get("complex_id"),
                           "to_complex_id": m.get("to_complex_id"), "holder_id": m.get("holder_id"), "counterparty": supplier,
                           "basis": "Договор поставки № 14" if supplier else None, "comment": None if supplier else m.get("comment"), "created_by": m["actor_id"]}
            docs.append(by_key[key])
        by_key[key].update(doc_date=m["created_at"].astimezone(TZ).date(), created_at=m["created_at"])  # dated by the last operation
        m["doc_id"] = by_key[key]["id"]
    insert("stock_docs", docs, ["id", "kind", "number", "doc_date", "complex_id", "to_complex_id", "holder_id", "counterparty", "basis", "comment", "created_by", "created_at"])
    insert("doc_counters", [{"code": k, "year": y, "last": n} for (k, y), n in numbers.items()])
    insert("stock_moves", moves,
           ["material_id", "kind", "qty", "holder_id", "complex_id", "to_complex_id", "request_id", "actor_id", "comment", "created_at", "price", "doc_id", "pair_material_id"])
    # the timesheet: one day corrected by hand
    insert("timesheet_marks", [{"staff_id": W["sardor"], "day": (TODAY - dt.timedelta(days=1)).date(), "hours": 11, "comment": "Авария в щитовой: работал до 21:00",
                                "updated_by": MALIKA}])
    short = {MAT_NAME[m]: q for m, q in warehouse.items() if q < 0}
    if short:
        sys.exit(f"self-check: more issued than the warehouse had: {short}")
    stock = [{"material_id": m, "holder_id": None, "qty": q, "min_qty": 0} for m, q in warehouse.items()]
    stock += [{"material_id": m, "holder_id": w_, "qty": q, "min_qty": 0} for (w_, m), q in hands.items() if q > 0]
    stock += [{"material_id": m, "complex_id": cx, "qty": q, "min_qty": mn} for cx, items in cx_stock.items() for m, (q, mn) in items.items()]
    insert("stock", stock, ["material_id", "holder_id", "complex_id", "qty", "min_qty"])
    insert("tool_moves", tool_moves, ["tool_id", "kind", "from_id", "to_id", "complex_id", "to_complex_id", "actor_id", "comment", "created_at"])

    # ---------- "My house"
    sections = []
    for h in houses:
        hid = h["id"]
        sections += [
            (hid, "🏢", "Подъезды и этажность", "Podyezdlar va qavatlar",
             f"- Подъездов: {h['entrances']}\n- Этажей: {h['floors']}\n- Квартир на этаже: {h['per_floor']}" + ("\n- Подземная парковка: въезд со двора" if h["parking"] else ""),
             f"- Podyezdlar: {h['entrances']}\n- Qavatlar: {h['floors']}\n- Har qavatda xonadonlar: {h['per_floor']}" + ("\n- Yer osti avtoturargohi: hovli tomondan kirish" if h["parking"] else ""), 10),
            (hid, "🛗", "Лифты", "Liftlar",
             "В каждом подъезде пассажирский и грузовой лифт. Грузовой — для переезда и ремонта, заранее предупредите диспетчера.\n\nЕсли застряли — нажмите кнопку вызова в кабине.",
             "Har bir podyezdda yo‘lovchi va yuk lifti bor. Yuk lifti ko‘chish va ta’mir uchun — dispetcherni oldindan ogohlantiring.\n\nLiftda qolib ketsangiz — kabinadagi chaqiruv tugmasini bosing.", 20),
            (hid, "🗑", "Вывоз мусора", "Chiqindi olib ketish",
             "Контейнерная площадка — за домом, у въезда на парковку.\nВывоз ежедневно в 7:00. Крупногабаритный мусор — по субботам, предварительно заявка диспетчеру.",
             "Konteyner maydonchasi — uy orqasida, avtoturargoh kirishida.\nHar kuni soat 7:00 da olib ketiladi. Katta hajmli chiqindi — shanba kunlari, dispetcherga oldindan ariza bering.", 30),
        ]
        if hid == 1:
            sections.append((1, "🚗", "Парковка и шлагбаум", "Avtoturargoh va shlagbaum",
                             "Въезд во двор по пульту или по звонку на номер шлагбаума — номер выдаёт офис УК.\nГостевая парковка — у 3 подъезда, не более 2 часов.",
                             "Hovliga pult yoki shlagbaum raqamiga qo‘ng‘iroq orqali kiriladi — raqamni UK ofisi beradi.\nMehmonlar uchun joy — 3-podyezd yonida, 2 soatgacha.", 40))
        if hid == 3:
            sections.append((3, "🛡", "Охрана и консьерж", "Qo‘riqlash va konsyerj",
                             "Консьерж на первом этаже каждого подъезда с 8:00 до 22:00, ночью — охрана на посту у въезда.",
                             "Har bir podyezdning birinchi qavatida konsyerj 8:00 dan 22:00 gacha, kechasi — kirishdagi postda qo‘riqchi.", 40))
    sections += [
        (None, "🏠", "Офис управляющей компании", "Boshqaruv kompaniyasi ofisi",
         "Yunusobod 4-kvartal, 12-uy, 1 этаж.\nПн–Пт 9:00–18:00, Сб 9:00–14:00.\nДиспетчерская — круглосуточно, заявки принимаем в приложении.",
         "Yunusobod 4-kvartal, 12-uy, 1-qavat.\nDu–Ju 9:00–18:00, Sh 9:00–14:00.\nDispetcherlik — kecha-kunduz, arizalar ilovada qabul qilinadi.", 90),
        (None, "☎️", "Экстренные службы", "Favqulodda xizmatlar",
         "- Пожарная служба: 101\n- Полиция: 102\n- Скорая помощь: 103\n- Аварийная газовая служба: 104",
         "- Yong‘in xizmati: 101\n- Politsiya: 102\n- Tez yordam: 103\n- Gaz avariya xizmati: 104", 95),
        (None, "🤫", "Правила тишины", "Sokinlik qoidalari",
         "Шумные работы — по будням с 9:00 до 19:00, в субботу с 10:00 до 16:00. В воскресенье и праздники ремонт запрещён.",
         "Shovqinli ishlar — ish kunlari 9:00 dan 19:00 gacha, shanba 10:00 dan 16:00 gacha. Yakshanba va bayram kunlari ta’mir taqiqlanadi.", 99),
    ]
    insert("house_info", [{"house_id": s[0], "icon": s[1], "title_ru": s[2], "title_uz": s[3], "body_ru": s[4], "body_uz": s[5], "sort": s[6], "active": True,
                           "updated_at": NOW - dt.timedelta(days=20), "updated_by": ADMIN} for s in sections])
    insert("faq", [
        {"question_ru": "Как пригласить членов семьи или арендатора?", "question_uz": "Oila a’zolari yoki ijarachini qanday taklif qilaman?",
         "answer_ru": "На главном экране нажмите «Добавить жильцов» и отправьте ссылку. Член семьи увидит все заявки квартиры, арендатор — только свои. Ссылка одноразовая.",
         "answer_uz": "Bosh sahifada «Yashovchilarni qo‘shish» tugmasini bosing va havolani yuboring. Oila a’zosi xonadonning barcha arizalarini, ijarachi esa faqat o‘zinikini ko‘radi. Havola bir martalik.",
         "sort": 6, "active": True},
        {"question_ru": "Как оплатить платную услугу?", "question_uz": "Pullik xizmat uchun qanday to‘layman?",
         "answer_ru": "После того как вы примете работу, в заявке появится сумма. Оплатить можно наличными мастеру, через Click, Payme или Uzum — диспетчер отметит оплату.",
         "answer_uz": "Ishni qabul qilganingizdan so‘ng arizada summa paydo bo‘ladi. Ustaga naqd, Click, Payme yoki Uzum orqali to‘lash mumkin — dispetcher to‘lovni belgilaydi.",
         "sort": 7, "active": True},
        {"question_ru": "Когда работает офис УК?", "question_uz": "UK ofisi qachon ishlaydi?",
         "answer_ru": "Пн–Пт 9:00–18:00, Сб 9:00–14:00. Диспетчерская принимает заявки круглосуточно.",
         "answer_uz": "Du–Ju 9:00–18:00, Sh 9:00–14:00. Dispetcherlik arizalarni kecha-kunduz qabul qiladi.", "sort": 8, "active": True},
    ])

    settings = {"dispatcherPhone": "+998 71 200-00-00", "autoCloseHours": 72, "quietFrom": 22, "quietTo": 8,
                "visitWindows": [[9, 11], [11, 13], [14, 16], [16, 18]], "visitDaysAhead": 7, "visitLeadMinutes": 120, "reopenDays": 7,
                "inviteHours": 48, "autoPlan": True, "autoPlanWaitMin": 15, "travelMin": 15, "breakMin": 60,
                "company": {"name": "ООО «Allinone Servis» (демо)", "address": "г. Ташкент, Юнусабад, 4-й квартал, 12-й дом", "stir": "300000000",
                            "director": "Демо-директор А. А."},
                "usefulLinks": [{"titleRu": "Госуслуги: my.gov.uz", "titleUz": "Davlat xizmatlari: my.gov.uz", "url": "https://my.gov.uz"},
                                {"titleRu": "Оплата коммунальных услуг в Payme", "titleUz": "Kommunal to‘lovlar — Payme", "url": "https://payme.uz"},
                                {"titleRu": "Оплата коммунальных услуг в Click", "titleUz": "Kommunal to‘lovlar — Click", "url": "https://click.uz"}]}
    OUT.append(f"INSERT INTO settings (key, value, updated_by) VALUES ('system', {lit(json.dumps(settings, ensure_ascii=False))}::jsonb, {ADMIN});")

    # ---------- apartments for a live resident login, listed in docs/DEMO_GUIDE.md
    taken = {x["premise_id"] for x in rp_rows}
    owners_of = {}
    for x in links:
        owners_of.setdefault(x["premise_id"], []).append(x["owner_id"])
    if any(o["phone"] == PRESENTER_RESIDENT_PHONE for o in owners):
        sys.exit("self-check: a generated owner has the presenter's phone")
    # the presenter's apartment: entrance 2 of the first house (the lift incident is there), one owner
    with_requests = {r["premise_id"] for r in req_rows}
    mine = next(a for a in apartments if (a[1]["id"], a[4]) == LIVE_FLATS[0])
    if mine[2] != "2" or len(owners_of.get(mine[0], [])) != 1:
        sys.exit(f"self-check: the presenter's apartment {LIVE_FLATS[0]} must be in entrance 2 and have one owner")
    OUT.append(f"UPDATE owners SET phone = {lit(PRESENTER_RESIDENT_PHONE)} WHERE id = {owners_of[mine[0]][0]};")
    for house_id, number in LIVE_FLATS:
        p = next(p for p in premises if p["house_id"] == house_id and p["kind"] == "apartment" and p["number"] == number)
        if p["id"] in taken or p["id"] in with_requests:
            sys.exit(f"self-check: demo apartment {house_id}/{number} got a resident or a request: pick another one for the live login")

    for seq, val in (("complexes_id_seq", 100), ("houses_id_seq", 100), ("premises_id_seq", 10000), ("owners_id_seq", 10000), ("staff_id_seq", 100), ("tg_users_id_seq", 10000),
                     ("requests_id_seq", rid + 1), ("incidents_id_seq", inc_id + 10), ("materials_id_seq", 100), ("tools_id_seq", 100),
                     ("material_groups_id_seq", 100), ("stock_docs_id_seq", len(docs) + 100)):
        OUT.append(f"SELECT setval('{seq}', {val});")
    OUT.append("COMMIT;")
    stats = {"houses": len(houses), "premises": len(premises), "owners": len(owners), "residents": len(tg_rows), "staff": len(staff_rows),
             "requests": len(req_rows), "open": sum(r["status"] not in ("closed", "cancelled") for r in req_rows), "events": len(events),
             "incidents": len(incidents)}
    return stats


def demo_photo(path, title, req_id):
    """A plain placeholder picture, clearly marked as a demo, standing in for the worker's photo of the result."""
    from PIL import Image, ImageDraw, ImageFont
    font_file = next((f for f in FONTS if os.path.exists(f)), None)

    def font(size):
        return ImageFont.truetype(font_file, size) if font_file else ImageFont.load_default(size)

    w, h = 960, 720
    img = Image.new("RGB", (w, h))
    d = ImageDraw.Draw(img)
    for y in range(h):
        c = 190 - y * 70 // h
        d.line([(0, y), (w, y)], fill=(c - 30, c - 10, c + 20))
    title = title if len(title) <= 34 else title[:33] + "…"
    d.rounded_rectangle([60, 250, w - 60, 470], radius=24, fill=(255, 255, 255))
    d.text((w // 2, 325), title, font=font(42), fill=(30, 41, 59), anchor="mm")
    d.text((w // 2, 400), f"Заявка №{req_id} · фото после работ", font=font(28), fill=(100, 116, 139), anchor="mm")
    d.text((w - 24, h - 20), "демо-фото", font=font(26), fill=(255, 255, 255), anchor="rd")
    img.save(path, "JPEG", quality=80)


def upload_photos():
    """Writes the placeholder photos into the files volume of the compose backend."""
    tmp = tempfile.mkdtemp(prefix="allinone_demo_photos_")
    try:
        for p in PHOTOS:
            demo_photo(os.path.join(tmp, p["id"]), p["title"], p["request_id"])
        r = subprocess.run(["docker", "compose", "cp", tmp + "/.", "backend:/data/files/"], cwd=ROOT, capture_output=True, text=True)
        print(f"Demo photos: {len(PHOTOS)}" if r.returncode == 0 else f"Demo photos not copied: {r.stderr.strip()[:200]}")
    finally:
        shutil.rmtree(tmp, ignore_errors=True)


def main():
    global WITH_PHOTOS
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--db", default="allinone")
    ap.add_argument("--yes", action="store_true", help="confirm: all business data of the database is deleted")
    ap.add_argument("--no-restart", action="store_true", help="do not restart the backend container (it caches the settings)")
    ap.add_argument("--admin-password", help="password of the administrator (default: ADMIN_PASSWORD from .env)")
    args = ap.parse_args()
    if not args.yes:
        sys.exit("This deletes all requests, residents, staff and the registry of the database. Run with --yes to confirm.")
    admin_login = env_value("ADMIN_LOGIN", "admin")
    admin_password = args.admin_password or env_value("ADMIN_PASSWORD")
    if not admin_password or admin_password.startswith("change-me"):
        sys.exit("Set a real ADMIN_PASSWORD in .env first: the administrator is recreated with it.")
    if len(DISPATCHER_PASSWORD) < 8 or len(WORKER_PASSWORD) < 8:
        sys.exit("Set DEMO_DISPATCHER_PASSWORD and DEMO_WORKER_PASSWORD in .env first (8+ characters each).")
    compose_db = args.db == env_value("POSTGRES_DB", "allinone")
    try:
        import PIL  # noqa: F401
        WITH_PHOTOS = compose_db
    except ImportError:
        print("Pillow is not installed: demo data without photos (pip install pillow)")
    stats = build(args.db, admin_login, admin_password)
    psql(args.db, "\n".join(OUT))  # the administrator's password goes only through stdin, never to a file
    print("Demo data loaded:", ", ".join(f"{k} {v}" for k, v in stats.items()))
    if compose_db:
        # every attachment row is gone: remove the uploaded files of the compose backend (volume "files") as well
        r = subprocess.run(["docker", "compose", "exec", "-T", "backend", "sh", "-c", "rm -f /data/files/* && ls /data/files | wc -l"],
                           cwd=ROOT, capture_output=True, text=True)
        print("Uploaded files removed" if r.returncode == 0 else f"Uploaded files not removed: {r.stderr.strip()[:200]}")
        if PHOTOS:
            upload_photos()
    if not args.no_restart:
        subprocess.run(["docker", "compose", "restart", "backend"], cwd=ROOT, check=True)
        print("Backend restarted (settings and texts reloaded).")


if __name__ == "__main__":
    main()
