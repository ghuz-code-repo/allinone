"""End-to-end UI test: the full request cycle clicked through the real interface in Chrome.

Covers the resident Mini App, the dispatcher cabinet and the worker app, including sign-in from
Telegram (signed initData, exactly as the Telegram client passes it in the URL fragment).

Requires: pip install playwright; Google Chrome; the stack running with DEV_AUTH=true and SEED_DEMO=true.
    python scripts/e2e_ui.py [base_url] [admin_password]
Reads TELEGRAM_BOT_TOKEN from .env to sign test initData; never prints it.
Against an isolated backend (a Vite dev server with API_TARGET pointing to it) set E2E_DB and E2E_BOT_TOKEN.
"""
import atexit
import hashlib
import hmac
import json
import os
import random
import re
import struct
import subprocess
import sys
import tempfile
import time
import urllib.parse
import zlib

from playwright.sync_api import expect, sync_playwright

BASE = (sys.argv[1] if len(sys.argv) > 1 else "http://localhost:8090").rstrip("/")
ADMIN_PASSWORD = sys.argv[2] if len(sys.argv) > 2 else "change-me-admin"
ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
RUN = random.randint(100_000, 999_999)
SHOTS = os.path.join(tempfile.gettempdir(), "allinone_e2e")
os.makedirs(SHOTS, exist_ok=True)
expect.set_options(timeout=10_000)

def solid_png(w: int, h: int, rgb: tuple[int, int, int]) -> bytes:
    """A visible test photo: solid-colour RGB PNG."""
    def chunk(kind: bytes, data: bytes) -> bytes:
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))
    raw = b"".join(b"\x00" + bytes(rgb) * w for _ in range(h))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(raw)) + chunk(b"IEND", b""))


PNG = solid_png(80, 80, (230, 120, 40))
PHOTO = os.path.join(SHOTS, "photo.png")
with open(PHOTO, "wb") as f:
    f.write(PNG)

errors: list[str] = []


def bot_token() -> str:
    if os.environ.get("E2E_BOT_TOKEN"):
        return os.environ["E2E_BOT_TOKEN"]
    with open(os.path.join(ROOT, ".env"), encoding="utf-8") as f:
        for line in f:
            k, _, v = line.partition("=")
            if k.strip() == "TELEGRAM_BOT_TOKEN":
                return v.strip()
    raise SystemExit("TELEGRAM_BOT_TOKEN not found in .env")


def init_data(user: dict) -> str:
    """Builds Telegram WebApp initData signed with the bot token."""
    fields = {"auth_date": str(int(time.time())), "query_id": f"e2e{RUN}", "user": json.dumps(user, separators=(",", ":"))}
    check = "\n".join(f"{k}={fields[k]}" for k in sorted(fields))
    secret = hmac.new(b"WebAppData", bot_token().encode(), hashlib.sha256).digest()
    fields["hash"] = hmac.new(secret, check.encode(), hashlib.sha256).hexdigest()
    return urllib.parse.urlencode(fields)


def telegram_url(path: str, user: dict) -> str:
    frag = urllib.parse.urlencode({"tgWebAppData": init_data(user), "tgWebAppVersion": "8.0", "tgWebAppPlatform": "tdesktop"})
    return f"{BASE}{path}#{frag}"


def sql(query: str) -> str:
    out = subprocess.run(["docker", "compose", "exec", "-T", "db", "psql", "-U", "allinone", "-d", os.environ.get("E2E_DB", "allinone"), "-tAc",
                          query], cwd=ROOT, capture_output=True, text=True, encoding="utf-8", check=True)
    return out.stdout.strip()


# validation checks below send bad data on purpose: the browser logs those 400 answers as errors
EXPECTED_400 = {}


def expect_400(tag):
    EXPECTED_400[tag] = EXPECTED_400.get(tag, 0) + 1


def expected_400(tag, text):
    if "status of 400" in text and EXPECTED_400.get(tag, 0) > 0:
        EXPECTED_400[tag] -= 1
        return True
    return False


def page_in(ctx, tag):
    p = ctx.new_page()
    p.on("pageerror", lambda e: errors.append(f"[{tag}] pageerror: {e}"))
    p.on("console", lambda m: m.type == "error" and "favicon" not in m.text and not expected_400(tag, m.text)
         and errors.append(f"[{tag}] console: {m.text}"))
    return p


def step(page, name):
    page.screenshot(path=os.path.join(SHOTS, f"{name}.png"), full_page=True)
    print(f"  ✓ {name}")


def telegram_resident(page, tid, phone, lang):
    """Opens the Mini App as Telegram user tid. The phone normally comes from the bot's contact button;
    the test writes it straight to the database, then reopens the app."""
    page.goto(telegram_url("/app", {"id": tid, "first_name": "E2E", "language_code": lang}))
    expect(page.locator("body")).to_contain_text(re.compile("номер|raqam", re.I))  # "share your phone number"
    sql(f"UPDATE tg_users SET phone = '{phone}', language = '{lang}' WHERE telegram_id = {tid}")
    page.reload()
    expect(page.locator(".policy")).to_contain_text("O‘RQ-547" if lang == "uz" else "ЗРУ-547")  # the privacy policy comes first
    click(page, "Qabul qilaman" if lang == "uz" else "Принимаю")


CADASTRE = "input[placeholder='10:01:01:01:01:00012:045']"


def cad(flat):
    """Cadastral number of a premise of the demo house, see backend/internal/db/seed/demo.sql."""
    return f"10:08:01:01:01:00001:{flat:03d}"


def tab(page, name):
    page.get_by_role("tab", name=name, exact=True).click()


def download(page, button):
    with page.expect_download() as d:
        button.click()
    with open(d.value.path(), "rb") as fh:
        return d.value.suggested_filename, fh.read()


def click(page, text):
    page.get_by_role("button", name=text, exact=True).click()


def cleanup():
    """Test staff must not keep fake Telegram bindings (the bot would try to message them)."""
    sql("UPDATE staff SET telegram_id = NULL, active = false WHERE login LIKE 'e2e%'")
    # test incidents must not stay visible to residents
    sql("UPDATE incidents SET status = 'resolved', resolved_at = now() WHERE title_ru LIKE 'E2E %' AND status = 'active'")
    sql("DELETE FROM reasons WHERE title_ru LIKE 'E2E причина %' AND NOT builtin")  # test reasons
    sql("DELETE FROM house_info WHERE title_ru LIKE 'E2E раздел %'")
    # materials left on the test worker's hands go back to the warehouse
    sql("""WITH h AS (DELETE FROM stock s USING staff st WHERE s.holder_id = st.id AND st.login LIKE 'e2e%'
                      RETURNING s.material_id, s.qty)
           UPDATE stock w SET qty = w.qty + h.qty FROM h WHERE w.material_id = h.material_id AND w.holder_id IS NULL""")


# the admin's system settings are changed through the UI below and restored afterwards
ORIG_SETTINGS = sql("SELECT value::text FROM settings WHERE key = 'system'")


def api_call(method, path, token=None, body=None):
    import urllib.request
    req = urllib.request.Request(BASE + "/api" + path, method=method, data=json.dumps(body).encode() if body is not None else None,
                                 headers={"Content-Type": "application/json", **({"Authorization": "Bearer " + token} if token else {})})
    with urllib.request.urlopen(req) as r:
        return json.loads(r.read() or b"null")


def admin_token():
    return api_call("POST", "/auth/staff", body={"login": "admin", "password": ADMIN_PASSWORD})["token"]


# the steps below plan visits by hand: automatic planning is off during the run
SETTINGS0 = api_call("GET", "/staff/admin/settings", admin_token())
api_call("PUT", "/staff/admin/settings", admin_token(), {**SETTINGS0, "autoPlan": False})


def restore_settings():
    """Put the admin's settings back through the API (the backend caches them), even when a step failed."""
    try:
        api_call("PUT", "/staff/admin/settings", admin_token(), SETTINGS0)
    except Exception as e:  # noqa: BLE001 - best effort at exit
        print("settings not restored:", e)


atexit.register(restore_settings)
atexit.register(cleanup)

with sync_playwright() as pw:
    browser = pw.chromium.launch(channel="chrome")
    print(f"E2E UI against {BASE}, run {RUN}, screenshots in {SHOTS}")

    # ---------- admin: create a worker through the UI
    admin_ctx = browser.new_context(locale="ru-RU", viewport={"width": 1400, "height": 900})
    adm = page_in(admin_ctx, "admin")
    adm.goto(BASE + "/admin")
    adm.fill("input[autocomplete=username]", "admin")
    adm.fill("input[type=password]", ADMIN_PASSWORD)
    click(adm, "Войти")
    expect(adm.get_by_role("button", name="Очередь заявок")).to_be_visible()
    adm.get_by_role("button", name="Сотрудники").click()
    adm.get_by_role("button", name="+ Сотрудник").click()
    adm.get_by_text("Новый сотрудник").wait_for()
    worker_login = f"e2e{RUN}"
    form = adm.locator(".card", has=adm.locator("h3", has_text="Новый сотрудник"))
    form.locator("input").nth(0).fill(f"E2E Usta {RUN}")
    form.locator("input").nth(1).fill(worker_login)
    form.locator("input").nth(2).fill("worker1234")
    form.locator("select").nth(1).select_option("plumber")
    chip = adm.get_by_role("button", name="Allinone Residence", exact=True)
    if chip.get_attribute("aria-pressed") != "true":  # a single ЖК is chosen already
        chip.click()
    click(adm, "Создать")
    expect(adm.get_by_role("cell", name=worker_login, exact=True)).to_be_visible()
    row = adm.locator("tbody tr", has=adm.get_by_role("cell", name=worker_login, exact=True))
    row.get_by_role("button", name="Ссылка для Telegram").click()
    expect(row.locator("input")).to_have_value(re.compile(r"^https://t\.me/\w+\?start=staff_[0-9a-f]+$"))
    step(adm, "01-admin-created-worker")

    # admin opening the worker app is sent to the cabinet (shared staff session)
    adm.goto(BASE + "/worker")
    adm.wait_for_url("**/admin**")
    expect(adm.get_by_role("button", name="Очередь заявок")).to_be_visible()
    step(adm, "02-admin-on-worker-redirected")

    # ---------- resident: phone, privacy policy, cadastral number, new request with photo
    res_ctx = browser.new_context(locale="ru-RU", viewport={"width": 420, "height": 860})
    res = page_in(res_ctx, "resident")
    telegram_resident(res, 991_000_000_000 + RUN, "998901112233", "ru")
    res.locator(CADASTRE).fill("100001")  # a personal account no longer signs in
    click(res, "Продолжить")
    expect(res.locator(".error")).to_contain_text("18")
    step(res, "02b-resident-cadastre")
    res.locator(CADASTRE).fill("")
    res.locator(CADASTRE).press_sequentially("100801010100001001")  # colons appear by themselves
    expect(res.locator(CADASTRE)).to_have_value(cad(1))
    click(res, "Продолжить")
    expect(res.get_by_role("button", name="Новая заявка")).to_be_visible()
    step(res, "03-resident-home")
    click(res, "Новая заявка")
    for choice in ("Квартира", "Сантехника", "Нужно заменить смеситель"):  # paid service, 150 000 sum
        res.get_by_role("button", name=choice, exact=True).click()
    res.locator("select").select_option(index=0)  # apartment, not parking
    expect(res.get_by_text("Платная услуга: Замена смесителя — 150 000 сум")).to_be_visible()
    click(res, "Отправить")  # offer not accepted yet: the button says what is missing
    expect(res.locator(".guard-msg", has_text="Отметьте согласие с ценой")).to_be_visible()
    res.get_by_label("Согласен с ценой и условиями").check()
    res.locator("textarea").fill(f"E2E {RUN}: течёт смеситель на кухне")
    res.locator("input[type=file]").set_input_files(PHOTO)
    click(res, "Отправить")
    expect(res.get_by_text("Новая", exact=True)).to_be_visible()
    title = res.locator("h1").inner_text()
    req_id = int(title.split("·")[0].strip().lstrip("№"))
    step(res, "04-resident-request-created")
    click(res, "🕑 Выбрать удобное время")
    expect(res.locator(".card button.choice").first).to_contain_text("Как можно скорее")  # always on top
    res.locator(".card button.choice:not(.choice-asap)").first.click()
    expect(res.get_by_text("Вы выбрали время:")).to_be_visible()
    step(res, "04b-resident-chose-window")

    # ---------- dispatcher: the dashboard is the start page; its tile opens the filtered queue
    adm.get_by_role("button", name="Сводка").click()
    expect(adm.locator(".kpi", has_text="ждут исполнителя")).to_be_visible()
    expect(adm.locator("figure", has_text="14 дней: принято и выполнено")).to_be_visible()
    step(adm, "04c-dashboard")
    adm.locator(".kpi", has_text="ждут исполнителя").click()
    expect(adm.get_by_text("Без исполнителя", exact=True)).to_be_visible()
    expect(adm.locator("tbody tr", has_text=f"E2E {RUN}").first).to_be_visible()
    adm.get_by_role("button", name="Показать все").click()

    # ---------- dispatcher: assign the new worker
    adm.get_by_placeholder("Поиск: №, адрес, текст").fill(str(req_id))
    adm.locator("tbody tr", has_text=f"E2E {RUN}").first.click()
    panel = adm.locator(".panel")
    expect(panel.get_by_text(f"№{req_id}")).to_be_visible()
    expect(panel.get_by_text("Житель просит время:")).to_be_visible()
    panel.locator("select").select_option(label=next(
        o for o in panel.locator("select option").all_inner_texts() if o.startswith(f"E2E Usta {RUN}")))
    click(adm, "Назначить")
    expect(panel.get_by_text("Назначена").first).to_be_visible()
    step(adm, "05-dispatcher-assigned")

    # ---------- dispatcher issues 3 gaskets to the worker
    # every run writes one gasket off: keep the demo warehouse stocked so the test does not drain it
    sql("""UPDATE stock SET qty = GREATEST(qty, 10) WHERE holder_id IS NULL AND complex_id IS NULL
           AND material_id IN (SELECT id FROM materials WHERE name_ru LIKE 'Прокладка резиновая%')""")
    sql("""INSERT INTO stock (material_id, holder_id, qty) SELECT m.id, NULL, 10 FROM materials m
           WHERE m.name_ru LIKE 'Прокладка резиновая%'
             AND NOT EXISTS (SELECT 1 FROM stock s WHERE s.material_id = m.id AND s.holder_id IS NULL AND s.complex_id IS NULL)""")
    adm.get_by_role("button", name="Склад", exact=True).click()
    adm.get_by_role("cell", name=re.compile("Прокладка резиновая")).click()
    ops = adm.locator(".panel .card").first
    ops.locator("select").first.select_option("issue")
    ops.locator("input").first.fill("3")
    ops.locator("select[aria-label='Склад']").select_option(label="Общий склад")
    ops.locator("select").nth(2).select_option(label=f"E2E Usta {RUN}")  # operation, warehouse, worker
    ops.get_by_role("button", name="Провести").click()
    expect(ops.locator("input").first).to_have_value("")  # cleared once the operation is saved
    expect(adm.get_by_role("tab", name="На руках")).to_be_visible()
    tab(adm, "На руках")
    expect(adm.locator(".card", has_text=f"E2E Usta {RUN}")).to_contain_text("Прокладка резиновая ½″ — 3 шт")
    step(adm, "05b-dispatcher-issued-materials")
    adm.get_by_role("button", name="Очередь заявок").click()
    adm.get_by_placeholder("Поиск: №, адрес, текст").fill(str(req_id))

    # ---------- worker: signs in from Telegram (no password) and does the job
    worker_tg = 990_000_000_000 + RUN
    sql(f"UPDATE staff SET telegram_id = {worker_tg} WHERE login = '{worker_login}'")
    wrk_ctx = browser.new_context(locale="ru-RU", viewport={"width": 420, "height": 860})
    wrk = page_in(wrk_ctx, "worker")
    wrk.goto(telegram_url(f"/worker?r={req_id}", {"id": worker_tg, "first_name": "Usta", "language_code": "ru"}))
    expect(wrk.get_by_text(f"№{req_id}")).to_be_visible()
    step(wrk, "06-worker-telegram-login")
    for action in ("Принять", "Выехал", "На месте", "Начал работу"):
        click(wrk, action)
        wrk.wait_for_timeout(300)
    wrk.locator("input[type=file]").nth(1).set_input_files(PHOTO)  # photo "after"
    wrk.wait_for_timeout(500)
    click(wrk, "Отправить отчёт")
    wrk.locator(".card textarea").fill("Заменил смеситель")
    wrk.locator(".card .row", has_text="Прокладка резиновая").locator("input").fill("1")  # write off 1 of 3
    wrk.locator(".card").get_by_role("button", name="Отправить отчёт").click()
    expect(wrk.get_by_text("Приёмка жителем").first).to_be_visible()  # the report goes straight to the resident
    loaded = wrk.eval_on_selector_all(".photos img", "imgs => imgs.map(i => i.complete && i.naturalWidth > 0)")
    assert loaded and all(loaded), f"worker photos not loaded: {loaded}"
    step(wrk, "07-worker-reported")

    # ---------- no approval step: the dispatcher only sees it waiting for the resident
    adm.locator("tbody tr", has_text=f"E2E {RUN}").first.click()
    adm.wait_for_timeout(500)
    expect(panel.get_by_text("Ждёт приёмки жителем")).to_be_visible()
    expect(panel.get_by_role("button", name="Вернуть мастеру")).to_be_visible()
    expect(panel).to_contain_text("Прокладка резиновая ½″ — 1 шт")
    step(adm, "08-dispatcher-sees-resident-review")

    # ---------- resident accepts with rating
    res.reload()
    res.get_by_text(f"№{req_id}").first.click()
    expect(res.get_by_text("Ждёт вашего подтверждения")).to_be_visible()
    res.locator(".stars button").nth(3).click()
    click(res, "Принять работу")
    expect(res.get_by_text("Закрыта", exact=True)).to_be_visible()
    expect(res.get_by_text("К оплате: 150 000 сум")).to_be_visible()
    step(res, "09-resident-accepted")

    # ---------- dispatcher marks the payment, resident sees it
    adm.locator("select").first.select_option(label="Все")
    adm.locator("tbody tr", has_text=f"E2E {RUN}").first.click()
    expect(panel.get_by_text("ждёт оплаты")).to_be_visible()
    click(adm, "Отметить оплату")
    expect(panel.get_by_text("оплачено (Наличные")).to_be_visible()
    res.reload()
    res.get_by_text(re.compile(r"^Завершённые \(\d+\)$")).click()  # closed requests are collapsed on the home screen
    res.get_by_text(f"№{req_id}").first.click()
    expect(res.get_by_text("✓ Оплачено")).to_be_visible()
    step(res, "09b-resident-paid")

    # ---------- the dispatcher reviews the closed request afterwards; the remark goes to the worker only
    adm.get_by_role("button", name="Контроль закрытых").click()
    row = adm.locator("tbody tr").filter(has=adm.locator("td", has_text=re.compile(rf"^{req_id}$")))
    expect(row.get_by_text("ждёт")).to_be_visible()
    row.click()
    expect(panel.get_by_text("Контроль диспетчера")).to_be_visible()
    panel.get_by_placeholder(re.compile("Замечание мастеру")).fill("Уберите упаковку от смесителя")
    click(adm, "Проверено — отправить замечание")
    expect(row.get_by_text("замечание")).to_be_visible()
    step(adm, "09c-dispatcher-control")
    wrk.reload()
    expect(wrk.get_by_text("Замечание диспетчера: Уберите упаковку от смесителя")).to_be_visible()
    res.reload()
    expect(res.get_by_text("Уберите упаковку")).to_have_count(0)

    # ---------- resident opened from Telegram (signed initData) with UZ language
    tgres_ctx = browser.new_context(viewport={"width": 420, "height": 860})
    tgres = page_in(tgres_ctx, "resident-tg")
    tgres.goto(telegram_url("/app", {"id": 992_000_000_000 + RUN, "first_name": "Tg", "language_code": "uz"}))
    expect(tgres.locator("body")).to_contain_text(re.compile("telefon", re.I))
    step(tgres, "10-resident-telegram-uz")

    # ---------- resident fails verification -> dispatcher approves
    v_ctx = browser.new_context(locale="ru-RU", viewport={"width": 420, "height": 860})
    v = page_in(v_ctx, "resident-verify")
    v_phone = f"99895{RUN:07d}"
    telegram_resident(v, 993_000_000_000 + RUN, v_phone, "ru")
    v.locator(CADASTRE).fill(cad(4))
    click(v, "Продолжить")
    click(v, "Отправить диспетчеру на проверку")
    expect(v.get_by_text("Запрос отправлен диспетчеру")).to_be_visible()
    step(v, "11-resident-sent-to-verification")
    adm.get_by_role("button", name="Верификация жителей").click()
    v_shown = f"+998 {v_phone[3:5]} {v_phone[5:8]}-{v_phone[8:10]}-{v_phone[10:]}"
    vc = adm.locator(".card", has_text=v_shown).first
    vc.get_by_role("button", name="Подтвердить").click()  # not without saying who it is
    expect(vc.locator(".error", has_text="Выберите, кто это")).to_be_visible()
    vc.get_by_role("button", name="Собственник", exact=True).click()
    vc.get_by_role("button", name="Подтвердить").click()
    expect(adm.locator(".card", has_text=v_shown)).to_have_count(0)
    step(adm, "12-dispatcher-verified")

    # ---------- number missing from the registry: no dead end, the dispatcher adds the premise from the card
    n = page_in(browser.new_context(locale="ru-RU", viewport={"width": 420, "height": 860}), "resident-new")
    telegram_resident(n, 994_000_000_000 + RUN, f"99897{RUN:07d}", "ru")
    new_cad = f"10:09:01:01:02:{RUN % 100000:05d}:{RUN // 100000:03d}"
    n.locator(CADASTRE).fill(new_cad)
    click(n, "Продолжить")
    click(n, "Отправить диспетчеру на проверку")
    expect(n.get_by_text("Запрос отправлен диспетчеру")).to_be_visible()
    adm.get_by_role("button", name="Очередь заявок").click()
    adm.get_by_role("button", name="Верификация жителей").click()
    vcard = adm.locator(".card", has_text=f"Введённый кадастровый номер: {new_cad}")
    vcard.get_by_role("button", name="Подтвердить").click()  # no premise yet: the card says what to do
    expect(vcard.locator(".error", has_text="Сначала выберите помещение")).to_be_visible()
    vcard.get_by_role("button", name="Помещения нет в реестре — добавить").click()
    vcard.get_by_role("button", name="Добавить и выбрать").click()  # empty form: says what to fill first
    # with a single house it is preselected, so the first missing field is the number
    expect(vcard.locator(".guard-msg", has_text=re.compile("Выберите дом|Укажите номер помещения"))).to_be_visible()
    vcard.locator("label:has-text('Дом') + select").select_option(label="Allinone Residence, 1-uy")
    vcard.locator("label:text-is('Номер') + input").fill(f"E{RUN}")
    vcard.get_by_role("button", name="Добавить и выбрать").click()
    expect(vcard.get_by_text(f"кв. E{RUN}")).to_be_visible()
    vcard.get_by_role("button", name="Собственник", exact=True).click()
    vcard.get_by_role("button", name="Подтвердить").click()
    expect(adm.locator(".card", has_text=f"Введённый кадастровый номер: {new_cad}")).to_have_count(0)
    step(adm, "12b-dispatcher-added-premise")

    # ---------- dispatcher: request by phone call
    adm.get_by_role("button", name="Заявка по звонку").click()
    adm.get_by_placeholder("Кадастровый номер, ЛС, телефон, ФИО собственника или номер квартиры").fill(cad(2))
    adm.locator(".card.clickable").first.click()
    adm.locator("select").first.select_option(value="140")  # Квартира › Домофон › Не работает домофон
    adm.locator("textarea").fill(f"E2E {RUN}: звонок, домофон")
    click(adm, "Создать заявку")
    expect(adm.locator("tbody tr", has_text=f"E2E {RUN}: звонок")).to_be_visible()
    step(adm, "13-dispatcher-call-request")

    # ---------- calendar: drag the call request onto the worker's row at 11:00
    adm.on("dialog", lambda d: d.accept())  # warnings (specialization, shift) are confirmed
    adm.get_by_role("button", name="Календарь").click()
    adm.get_by_placeholder("Фильтр: №, адрес, текст").fill(f"E2E {RUN}")
    card = adm.locator(".cal-card", has_text=f"E2E {RUN}: звонок")
    expect(card).to_be_visible()
    row = adm.locator(".cal-row", has_text=f"E2E Usta {RUN}").locator(".cal-track")
    card.drag_to(row, target_position={"x": (11 - 7) * 72 + 5, "y": 20})
    block = adm.locator(".cal-block", has_text="11:00")
    expect(block).to_be_visible()
    expect(adm.locator(".cal-card", has_text=f"E2E {RUN}: звонок")).to_have_count(0)
    expect(adm.locator(".cal-detail")).to_have_count(0)  # the request card opens only on a click
    block.click()
    expect(adm.locator(".cal-detail")).to_be_visible()
    assert adm.locator(".cal-detail").evaluate("e => getComputedStyle(e).position") == "fixed"  # floats over the board
    adm.wait_for_timeout(400)  # slide-in animation
    step(adm, "13b2-calendar-card-floating")
    expect(adm.get_by_text(re.compile(r"Визит №\d+: \d\d\.\d\d, 11:00"))).to_be_visible()
    step(adm, "13b-calendar-dragged")
    # move it with "Перенести": the preview has the real length (one hour = one hour cell), then click at 14:00
    adm.get_by_role("button", name="Перенести").click()
    expect(adm.locator(".notice", has_text="Щёлкните по строке мастера")).to_be_visible()
    expect(adm.locator(".cal-detail")).to_have_count(0)  # steps aside while the time is chosen
    row.hover(position={"x": (14 - 7) * 72 + 10, "y": 20})
    ghost = adm.locator(".cal-ghost")
    expect(ghost).to_have_text("14:00–15:00")
    gw = ghost.bounding_box()["width"]
    assert 60 <= gw <= 72, f"one-hour preview is {gw}px wide"
    step(adm, "13c-calendar-move-preview")
    row.click(position={"x": (14 - 7) * 72 + 10, "y": 20})
    expect(adm.get_by_text(re.compile(r"Визит №\d+: \d\d\.\d\d, 14:00"))).to_be_visible()
    moved = adm.locator(".cal-block", has_text="14:00")
    assert 60 <= moved.bounding_box()["width"] <= 72
    adm.get_by_role("button", name="Закрыть карточку заявки").click()
    expect(adm.locator(".cal-detail")).to_have_count(0)
    # shifts have their own page
    adm.get_by_role("button", name="График мастеров").first.click()
    expect(adm.get_by_role("heading", name="Часы работы")).to_be_visible()
    wrow = adm.locator(".week-row", has=adm.locator(".week-name", has_text=f"E2E Usta {RUN}"))
    expect(wrow).to_be_visible()
    # a ready-made week, then Saturday 9–14 by hand, saved for this worker only
    wrow.get_by_label(f"Шаблон для E2E Usta {RUN}").select_option(label="пн–пт 9–18")
    expect(wrow.locator(".week-cell").nth(5)).to_have_text("—")
    wrow.locator(".week-cell").nth(5).click()
    pop = adm.locator(".day-pop")
    pop.get_by_label("Начало").fill("09:00")
    pop.get_by_label("Конец").fill("14:00")
    pop.get_by_role("button", name="Готово").click()
    expect(wrow.locator(".week-cell").nth(5)).to_have_text("9–14")
    step(adm, "13d-work-schedule")
    adm.get_by_role("button", name="Сохранить (1)").click()
    expect(adm.get_by_text("✓ Сохранено")).to_be_visible()
    adm.reload()
    adm.get_by_role("button", name="График мастеров").first.click()
    wrow = adm.locator(".week-row", has=adm.locator(".week-name", has_text=f"E2E Usta {RUN}"))
    expect(wrow.locator(".week-cell").nth(5)).to_have_text("9–14")
    expect(wrow.locator(".week-cell").nth(6)).to_have_text("—")

    # ---------- mass incident: dispatcher publishes, resident sees it and subscribes, dispatcher resolves
    adm.get_by_role("button", name="Инциденты").click()
    adm.get_by_role("button", name="+ Инцидент или объявление").click()
    form = adm.locator(".panel")
    form.locator("select").nth(0).select_option(label="Allinone Residence, 1-uy")
    form.locator("select").nth(1).select_option("1")
    form.locator("select").nth(2).select_option(label="Квартира › Сантехника › Нет воды")
    inc_title = f"E2E {RUN}: нет воды в подъезде 1"
    form.get_by_placeholder("Отключена холодная вода в подъезде 1").fill(inc_title)
    form.get_by_placeholder("1-podyezdda sovuq suv o‘chirilgan").fill(f"E2E {RUN}: suv yo‘q")
    form.locator("input[type=datetime-local]").fill("2031-01-15T17:21")
    form.get_by_label("Разослать жителям зоны в Telegram (каждому на его языке)").uncheck()  # do not message real people
    click(adm, "Опубликовать")
    inc_card = adm.locator(".card", has_text=inc_title)
    expect(inc_card).to_be_visible()
    step(adm, "15-incident-published")

    res.goto(telegram_url("/app?home=1", {"id": 991_000_000_000 + RUN, "first_name": "E2E", "language_code": "ru"}))
    expect(res.locator(".notice", has_text=inc_title)).to_contain_text(re.compile(r"Ожидаемое окончание: \d{1,2} января 2031, \d\d:\d\d"))
    click(res, "Новая заявка")
    for choice in ("Квартира", "Сантехника", "Нет воды"):
        res.get_by_role("button", name=choice, exact=True).click()
    expect(res.get_by_text(f"Об этой проблеме уже известно: {inc_title}")).to_be_visible()
    known = res.locator(".notice", has_text=inc_title)
    known.get_by_role("button", name="Сообщите, когда устраните").click()
    expect(known.get_by_text("✓ Сообщим, когда устраним")).to_be_visible()
    step(res, "16-resident-known-issue")
    # the follow state is the same everywhere and survives leaving the screen
    res.goto(telegram_url("/app?home=6", {"id": 991_000_000_000 + RUN, "first_name": "E2E", "language_code": "ru"}))
    home_inc = res.locator(".incident", has_text=inc_title)
    expect(home_inc.locator("summary")).to_contain_text("✓ Сообщим")
    click(res, "Новая заявка")
    for choice in ("Квартира", "Сантехника", "Нет воды"):
        res.get_by_role("button", name=choice, exact=True).click()
    known = res.locator(".incident", has_text=inc_title)
    expect(known.get_by_text("✓ Сообщим, когда устраним")).to_be_visible()
    expect(known.get_by_role("button", name="Сообщите, когда устраните")).to_have_count(0)
    step(res, "16b-resident-known-issue-again")

    inc_card.get_by_role("button", name="Устранено").click()
    inc_card.get_by_placeholder("Водоснабжение восстановлено").fill("Вода подана")
    inc_card.get_by_role("button", name="Подтвердить").click()
    expect(adm.locator(".card", has_text=inc_title)).to_have_count(0)
    res.goto(telegram_url("/app?home=2", {"id": 991_000_000_000 + RUN, "first_name": "E2E", "language_code": "ru"}))
    expect(res.get_by_role("button", name="Новая заявка")).to_be_visible()
    expect(res.locator(".notice", has_text=inc_title)).to_have_count(0)
    step(adm, "17-incident-resolved")

    click(res, "Частые вопросы")
    res.get_by_text("Где найти кадастровый номер квартиры?").click()
    expect(res.get_by_text("davreestr.uz", exact=False)).to_be_visible()
    step(res, "18-resident-faq")

    # ---------- "Other" in a catalog branch: free-text request
    res.get_by_role("button", name="← Назад").click()
    click(res, "Новая заявка")
    for choice in ("Квартира", "Сантехника"):
        res.get_by_role("button", name=choice, exact=True).click()
    res.get_by_role("button", name=re.compile("^Другое")).click()
    expect(res.locator("h1")).to_have_text("Проблемы нет в списке")
    click(res, "Отправить")  # empty description: the button says what is missing
    expect(res.locator(".guard-msg", has_text="Опишите проблему")).to_be_visible()
    res.locator("textarea").fill(f"E2E {RUN}: гудят трубы по ночам")
    click(res, "Отправить")
    expect(res.locator("h1")).to_have_text(re.compile(r"^№\d+ · Сантехника › Другое"))
    other_id = int(res.locator("h1").inner_text().split("·")[0].strip().lstrip("№"))
    sql(f"UPDATE requests SET status = 'cancelled' WHERE id = {other_id}")
    step(res, "18b-resident-other")

    # ---------- price list in the resident menu: order a service straight from it
    res.goto(telegram_url("/app?home=3", {"id": 991_000_000_000 + RUN, "first_name": "E2E", "language_code": "ru"}))
    click(res, "Прайс на услуги")
    diag = res.locator(".price-item", has_text="Диагностика (выезд мастера)")
    expect(diag).to_contain_text("50 000 сум")
    step(res, "18c-resident-prices")
    diag.get_by_role("button", name="Заказать").click()
    expect(res.get_by_text("Платная услуга: Диагностика (выезд мастера) — 50 000 сум")).to_be_visible()
    res.locator("select").select_option(index=0)
    res.get_by_label("Согласен с ценой и условиями").check()
    click(res, "Отправить")
    expect(res.locator("h1")).to_have_text(re.compile(r"^№\d+ · Диагностика \(выезд мастера\)"))
    svc_id = int(res.locator("h1").inner_text().split("·")[0].strip().lstrip("№"))
    sql(f"UPDATE requests SET status = 'cancelled' WHERE id = {svc_id}")
    res.goto(telegram_url("/app?home=4", {"id": 991_000_000_000 + RUN, "first_name": "E2E", "language_code": "ru"}))
    click(res, "Прайс на услуги")
    res.locator(".price-item", has_text="Замена смесителя").get_by_role("button", name="Заказать").click()
    expect(res.locator("h1")).to_have_text("Нужно заменить смеситель")  # linked catalog problem: its questions and rules apply
    res.get_by_role("button", name="← Назад").click()
    expect(res.locator("h1")).to_have_text("Прайс на услуги")
    step(res, "18d-resident-order-from-prices")

    # ---------- billing stub: my payments, CSV export
    res.goto(telegram_url("/app?home=5", {"id": 991_000_000_000 + RUN, "first_name": "E2E", "language_code": "ru"}))
    click(res, "Мои платежи")
    expect(res.get_by_text("Данные о начислениях и задолженности появятся", exact=False)).to_be_visible()
    expect(res.locator(".card", has_text=f"№{req_id}")).to_contain_text("✓ Оплачено")
    step(res, "19-resident-payments")
    res.get_by_role("button", name="← Назад").click()
    expect(res.get_by_role("button", name="Показания счётчиков")).to_have_count(0)  # removed: not the company's job

    # ---------- admin: system settings — dispatcher phone, useful links
    adm.get_by_role("button", name="Настройки системы").click()
    st = adm.locator("section", has_text="Связь с диспетчерской")
    st.get_by_placeholder("+998 71 200-00-00").fill("+998 71 200-00-00")
    util = adm.locator("section", has_text="Коммунальные услуги")
    util.get_by_role("button", name="+ Ссылка").click()
    util.get_by_placeholder("Название (ru)").fill("Оплата газа")
    util.get_by_placeholder("Nomi (uz)").fill("Gaz to‘lovi")
    util.get_by_placeholder("https://…").fill("ftp://bad")
    expect_400("admin")
    adm.get_by_role("button", name="Сохранить", exact=True).click()
    expect(adm.get_by_text("адрес должен начинаться с https://", exact=False)).to_be_visible()
    util.get_by_placeholder("https://…").fill("https://example.uz/gas")
    adm.get_by_role("button", name="Сохранить", exact=True).click()
    expect(adm.get_by_text("✓ Сохранено")).to_be_visible()
    step(adm, "19a-admin-system-settings")

    res.goto(telegram_url("/app?home=6", {"id": 991_000_000_000 + RUN, "first_name": "E2E", "language_code": "ru"}))
    expect(res.locator("a", has_text="Позвонить в диспетчерскую")).to_have_attribute("href", "tel:+998712000000")
    click(res, "Коммунальные услуги")
    expect(res.locator("a.link-card", has_text="Оплата газа")).to_have_attribute("href", "https://example.uz/gas")
    step(res, "19b-resident-utilities")

    adm.get_by_role("button", name="Биллинг").click()
    with adm.expect_download() as dl:
        adm.get_by_role("button", name=re.compile("Начисления и оплаты")).click()
    content = open(dl.value.path(), encoding="utf-8-sig").read()
    assert content.startswith("id;date;kind;account"), content[:100]
    step(adm, "21-admin-billing")

    adm.get_by_role("button", name="Очередь заявок").click()
    adm.get_by_placeholder("Поиск: №, адрес, текст").fill("")
    adm.locator("tbody tr input[type=checkbox]").first.check()
    expect(adm.get_by_text("Выбрано: 1")).to_be_visible()
    adm.get_by_role("button", name="Объединить в инцидент").click()  # no incident chosen: explained, nothing happens
    expect(adm.locator(".guard-msg", has_text="Выберите инцидент")).to_be_visible()
    adm.locator("tbody tr input[type=checkbox]").first.uncheck()

    # ---------- admin: catalog editor and price list open and show data
    adm.get_by_role("button", name="Каталог проблем").click()
    adm.get_by_role("cell", name=re.compile("Нужно заменить смеситель")).click()
    expect(adm.locator(".panel select").last).to_have_value("1")  # linked price item "Замена смесителя"
    step(adm, "14a-admin-catalog")
    adm.get_by_role("button", name="Прайс", exact=True).click()
    adm.get_by_role("cell", name=re.compile("Замена смесителя")).first.click()
    expect(adm.locator(".panel input").nth(3)).to_have_value("Santexnika")  # Uzbek category for the resident price list
    expect(adm.locator(".panel input").nth(4)).to_have_value("150000")
    step(adm, "14b-admin-prices")

    # ---------- admin: registry import
    adm.get_by_role("button", name="Импорт реестра").click()
    csv = os.path.join(SHOTS, "registry.csv")
    with open(csv, "w", encoding="utf-8") as f:
        f.write("house;entrance;floor;number;kind;area;cadastre;account_kind;account;owner_name;owner_phone\n"
                f"E2E house {RUN};1;1;1;apartment;40;10:09:01:01:03:{RUN % 100000:05d}:{RUN // 100000:03d};uk;E2E-{RUN};E2E Owner;\n")
    adm.locator("input[type=file]").set_input_files(csv)
    adm.get_by_role("button", name="Импортировать").click()
    expect(adm.get_by_text("импортировано")).to_be_visible()
    step(adm, "14-admin-import")

    # ---------- resident: 1–2 stars ask what went wrong
    sql(f"UPDATE requests SET status = 'closed', closed_at = now(), rating = 2, rated_at = now(), rating_reasons = NULL WHERE id = {svc_id}")
    res.goto(telegram_url(f"/app?r={svc_id}", {"id": 991_000_000_000 + RUN, "first_name": "E2E", "language_code": "ru"}))
    low = res.locator(".card", has_text="Что не так?")
    low.get_by_role("button", name="Отправить").click()
    expect(low.locator(".guard-msg", has_text="Выберите причину или напишите")).to_be_visible()
    low.get_by_role("button", name="Долго / опоздали").click()
    low.get_by_role("button", name="Не убрали за собой").click()
    low.get_by_role("button", name="Отправить").click()
    expect(res.get_by_text("Спасибо, передали руководству")).to_be_visible()
    step(res, "22-resident-low-rating")

    # ---------- admin writes "My house", the resident reads it
    adm.get_by_role("button", name="Мой дом: информация").click()
    adm.get_by_role("button", name="+ Раздел").click()
    form = adm.locator(".panel", has_text="Новый раздел")
    form.locator("input").nth(0).fill(f"E2E раздел {RUN}")
    form.get_by_role("button", name="Сохранить").click()
    expect(form.locator(".guard-msg", has_text="Укажите заголовок на обоих языках")).to_be_visible()
    form.locator("input").nth(1).fill(f"E2E bo‘lim {RUN}")
    form.locator("textarea").nth(0).fill("Грузовой лифт — по записи.\n\n- Охрана: +998 71 200-00-00\n- Сайт: https://example.uz")
    form.locator("textarea").nth(1).fill("Yuk lifti — yozilish orqali.")
    form.get_by_role("button", name="Как увидит житель (ru)").click()
    expect(form.locator(".phone-preview a[href='tel:+998712000000']")).to_be_visible()
    form.locator(".media-pick input[type=file]").set_input_files(PHOTO)  # waits in the queue until the section exists
    expect(form.locator(".media-admin-item.queued")).to_contain_text("загрузится после сохранения")
    form.get_by_role("button", name="Сохранить").click()
    card = adm.locator(".house-admin", has_text=f"E2E раздел {RUN}")
    expect(card).to_be_visible()
    expect(card).to_contain_text("📎 файлов: 1")
    step(adm, "26-admin-house-info")
    res.goto(telegram_url("/app?home=9", {"id": 991_000_000_000 + RUN, "first_name": "E2E", "language_code": "ru"}))
    click(res, "🏠 Мой дом")
    sec = res.locator(".house-section", has_text=f"E2E раздел {RUN}")
    if not sec.evaluate("d => d.open"):  # only the first two sections start open
        sec.locator("summary").click()
    expect(sec.locator("li", has_text="Охрана")).to_be_visible()
    expect(sec.locator("a[href='https://example.uz']")).to_be_visible()
    thumb = sec.locator(".media-thumb img")
    expect(thumb).to_be_visible()
    res.wait_for_function("i => i.complete && i.naturalWidth > 0", arg=thumb.element_handle(), timeout=10_000)  # really loaded
    step(res, "26b-resident-my-house")
    sec.locator(".media-thumb").click()
    expect(res.locator(".lightbox img")).to_be_visible()
    step(res, "26c-resident-photo-full-screen")
    res.get_by_role("button", name="Закрыть").click()
    expect(res.locator(".lightbox")).to_have_count(0)

    # ---------- resident: invite a tenant to the apartment
    res.goto(telegram_url("/app?home=8", {"id": 991_000_000_000 + RUN, "first_name": "E2E", "language_code": "ru"}))
    click(res, "Добавить жильцов")
    res.get_by_role("button", name=re.compile("Пригласить арендатора")).click()
    expect(res.locator(".invite-link")).to_contain_text("?start=inv_")
    expect(res.locator(".card", has_text="владелец").first).to_be_visible()
    step(res, "22b-resident-invite")
    sql(f"UPDATE requests SET status = 'cancelled' WHERE id = {svc_id}")

    # ---------- admin: reports
    adm.get_by_role("button", name="Отчёты").click()
    expect(adm.locator(".kpi", has_text="принято заявок")).to_be_visible()
    expect(adm.locator("table", has_text="Исполнитель").locator("tr", has_text=f"E2E Usta {RUN}")).to_be_visible()
    adm.locator("select").first.select_option("custom")
    expect(adm.locator("input[type=date]")).to_have_count(2)
    adm.locator("select").first.select_option("7")
    with adm.expect_download() as dl:
        adm.get_by_role("button", name="⬇ Скачать для Excel").click()
    assert open(dl.value.path(), encoding="utf-8-sig").read().startswith("Отчёт по заявкам")
    step(adm, "23-admin-reports")

    # ---------- admin: bot settings — reasons and texts
    adm.get_by_role("button", name="Бот: тексты и политика").click()
    decline = adm.locator("section", has_text="Отказ исполнителя от заявки")
    decline.get_by_placeholder("Новая причина по-русски").fill(f"E2E причина {RUN}")
    decline.get_by_role("button", name="Добавить").click()
    expect(decline.locator(".guard-msg", has_text="Напишите причину по-узбекски")).to_be_visible()
    decline.get_by_placeholder("Yangi sabab o‘zbekcha").fill(f"E2E sabab {RUN}")
    decline.get_by_role("button", name="Добавить").click()
    row = decline.locator(".reason-row", has=adm.locator(f"input[value='E2E причина {RUN}']"))
    expect(row).to_be_visible()
    row.get_by_label("показывать").uncheck()
    row.get_by_role("button", name="Сохранить").click()
    expect(row).to_have_class(re.compile("off"))
    step(adm, "24-admin-bot-reasons")
    adm.get_by_role("tab", name="Тексты и кнопки").click()
    adm.get_by_placeholder("слово из текста или ключ").fill("req_created")
    item = adm.locator(".text-row", has_text="req_created")
    item.locator("textarea").first.fill("Заявка принята")
    expect_400("admin")
    item.get_by_role("button", name="Сохранить").click()
    expect(item.get_by_text("должен сохранить подстановки", exact=False)).to_be_visible()
    adm.get_by_placeholder("слово из текста или ключ").fill("newRequest")
    item = adm.locator(".text-row", has_text="newRequest")
    item.locator("textarea").first.fill(f"Оставить заявку {RUN}")
    item.get_by_role("button", name="Сохранить").click()
    expect(item.get_by_text("изменён")).to_be_visible()
    res.goto(telegram_url("/app?home=7", {"id": 991_000_000_000 + RUN, "first_name": "E2E", "language_code": "ru"}))
    expect(res.get_by_role("button", name=f"Оставить заявку {RUN}")).to_be_visible()  # the resident app picks the edit up
    item.get_by_role("button", name="Сбросить к исходному").click()
    expect(item.get_by_text("изменён")).to_have_count(0)
    step(adm, "25-admin-bot-texts")

    # ---------- privacy policy editor
    adm.get_by_role("tab", name=re.compile("Политика")).click()
    expect(adm.locator("textarea").nth(0)).to_have_value(re.compile("547"))
    expect(adm.locator("textarea").nth(1)).to_have_value(re.compile("547"))
    step(adm, "27-admin-privacy-policy")

    # ---------- acts of the request: both papers open and download as Word
    # the unfiltered list answers late on purpose: it must not replace the result of the search
    adm.evaluate("""() => { const f = window.fetch; window.fetch = (u, o) => /staff\\/requests\\?(?!.*q=)/.test(String(u))
        ? new Promise((r) => setTimeout(r, 1200)).then(() => f(u, o)) : f(u, o); window.restoreFetch = () => { window.fetch = f; }; }""")
    adm.get_by_role("button", name="Очередь заявок").click()
    adm.locator("select").first.select_option(label="Все")
    adm.get_by_placeholder("Поиск: №, адрес, текст").fill(str(req_id))
    adm.wait_for_timeout(1800)
    adm.evaluate("() => window.restoreFetch()")
    adm.locator("tbody tr").filter(has=adm.locator("td", has_text=re.compile(rf"^{req_id}$"))).click()
    acts = panel.locator(".card", has_text="Дефектный акт")
    for i, (kind, words) in enumerate((("Дефектный акт", "ДЕФЕКТНЫЙ АКТ"), ("Акт выполненных работ", "АКТ ВЫПОЛНЕННЫХ РАБОТ"))):
        acts.get_by_role("button", name="Открыть", exact=True).nth(i).click()
        paper = adm.locator(".overlay")
        expect(paper.frame_locator("iframe").locator("body")).to_contain_text(words)
        if i == 1:  # works and materials
            expect(paper.frame_locator("iframe").locator("body")).to_contain_text("Прокладка резиновая")
        adm.wait_for_timeout(300)
        adm.screenshot(path=os.path.join(SHOTS, f"28-act-{i + 1}.png"))
        fname, data = download(adm, paper.get_by_role("button", name="⬇ Word"))
        assert fname.endswith(".docx") and data[:2] == b"PK", fname
        paper.get_by_role("button", name="Закрыть").click()
    step(adm, "28-request-acts")

    # ---------- warehouse: waybill with a scanned position, regrade by the count, labels that the scanner reads back
    adm.get_by_role("button", name="Склад", exact=True).click()
    tab(adm, "Накладные")
    adm.get_by_role("button", name="+ Накладная").click()
    form = adm.locator(".card", has_text="Новая накладная")
    form.get_by_role("button", name="Провести накладную").click()
    expect(form.locator(".guard-msg", has_text="Добавьте хотя бы один товар")).to_be_visible()
    form.locator("label:has-text('Поставщик') + input").first.fill(f"E2E поставщик {RUN}")
    form.get_by_label("Добавить товар").select_option(label=next(
        o for o in form.get_by_label("Добавить товар").locator("option").all_inner_texts() if "Soudal" in o))
    form.get_by_label("Количество").fill("2")
    form.get_by_label("Цена").fill("30000")
    step(adm, "29-waybill-form")
    form.get_by_role("button", name="Провести накладную").click()
    doc = adm.locator(".overlay")
    expect(doc).to_contain_text("Приход № ПР-")
    doc.get_by_role("button", name="Печать / Word").click()
    expect(adm.locator(".overlay iframe")).to_be_visible()
    expect(adm.frame_locator(".overlay iframe").locator("body")).to_contain_text(f"E2E поставщик {RUN}")
    adm.wait_for_timeout(300)
    adm.screenshot(path=os.path.join(SHOTS, "29b-waybill-paper.png"))
    adm.locator(".overlay").get_by_role("button", name="Закрыть").click()
    adm.locator(".overlay").get_by_role("button", name="Закрыть").click()
    expect(adm.locator(".overlay")).to_have_count(0)
    if adm.get_by_text("Операции без накладных").count():
        adm.get_by_role("button", name="Создать накладные за месяц").click()
        expect(adm.locator(".success", has_text="Создано накладных")).to_be_visible()
        expect(adm.get_by_text("Операции без накладных")).to_have_count(0)
    step(adm, "29c-waybills")

    tab(adm, "Пересчёт и пересорт")
    names = [x.get_attribute("aria-label") for x in adm.locator("input[aria-label^='Факт: ']").all()]
    one, two = next(x for x in names if "Ceresit" in x), next(x for x in names if "Soudal" in x)
    book = lambda label: int(re.sub(r"\D", "", adm.locator("tr", has=adm.get_by_label(label, exact=True)).locator("td").nth(1).inner_text()))
    b1, b2 = book(one), book(two)
    adm.get_by_label(one, exact=True).fill(str(b1 - 1))  # one tube fewer of one maker, one more of the other
    adm.get_by_label(two, exact=True).fill(str(b2 + 1))
    adm.get_by_role("button", name="Проверить").click()
    expect(adm.locator(".card", has_text="Пересорт")).to_contain_text("Ceresit")
    expect(adm.get_by_text("Недостача и излишек")).to_have_count(0)
    step(adm, "30-stock-count-regrade")
    adm.get_by_role("button", name="Провести и исправить остатки").click()
    expect(adm.locator(".success", has_text="Проведено: ПС-")).to_be_visible()
    for label, want in ((one, b1 - 1), (two, b2 + 1)):
        expect(adm.locator("tr", has=adm.get_by_label(label, exact=True)).locator("td").nth(1)).to_have_text(re.compile(rf"^{want}\D"))

    tab(adm, "Коды и QR")
    adm.locator(".chip", has_text="Soudal").click()
    adm.get_by_role("button", name="Показать этикетки").click()
    sheet = adm.frame_locator(".overlay iframe")
    expect(sheet.locator("svg").first).to_be_visible()
    qr = os.path.join(SHOTS, "31-label.png")
    sheet.locator("svg").first.locator("xpath=..").screenshot(path=qr)
    adm.locator(".overlay").get_by_role("button", name="Закрыть").click()
    adm.get_by_role("button", name="▦ Сканировать").click()
    adm.locator(".scanner input[type=file]").set_input_files(qr)  # the scanner reads our own label from a photo
    expect(adm.locator(".notice, .card", has_text="Soudal").first).to_be_visible(timeout=20_000)
    step(adm, "31-codes-and-labels")
    adm.locator(".scanner").get_by_role("button", name="Закрыть").click()

    # ---------- reports: every table opens and downloads
    adm.get_by_role("button", name="Отчёты").click()
    for i, name in enumerate(("Заявки", "Выполненные работы", "Табель", "Расходники", "Склад", "Финансы")):
        adm.locator("[aria-label='Отчёт']").get_by_role("tab", name=name, exact=True).click()
        expect(adm.locator("table").first).to_be_visible()
        fname, data = download(adm, adm.get_by_role("button", name="⬇ Excel"))
        assert fname.endswith(".xlsx") and data[:2] == b"PK", fname
        step(adm, f"32-{i + 1}-report")
    adm.locator("[aria-label='Отчёт']").get_by_role("tab", name="Выполненные работы", exact=True).click()
    fname, data = download(adm, adm.get_by_role("button", name="⬇ Акты работ (Word)"))
    assert fname.startswith("work_acts") and data[:2] == b"PK", fname
    adm.locator("[aria-label='Отчёт']").get_by_role("tab", name="Табель", exact=True).click()
    trow = adm.locator("tbody tr", has_text=f"E2E Usta {RUN}")
    trow.locator("td.day").nth(int(time.strftime("%d", time.gmtime(time.time() + 5 * 3600))) - 1).click()  # today in Tashkent
    adm.locator("label:has-text('Часов отработано') + input").fill("6,5")
    adm.locator("label:has-text('Причина исправления') + input").fill("E2E: отгул после обеда")
    adm.get_by_role("button", name="Сохранить", exact=True).click()
    expect(trow).to_contain_text("6,5*")
    step(adm, "33-timesheet-corrected")

    # ---------- subscribers: filters, Excel, cadastral number
    adm.get_by_role("button", name="Абоненты").click()
    expect(adm.get_by_text("Найдено:")).to_be_visible()
    adm.get_by_placeholder("ФИО, @username, телефон, кадастровый номер, лицевой счёт").fill(cad(1))
    expect(adm.locator("tbody tr").first).to_contain_text(cad(1))
    adm.locator("summary", has_text="Все фильтры").click()
    adm.get_by_label("Тип помещения", exact=True).select_option("parking")
    expect(adm.get_by_text("Никого не нашлось")).to_be_visible()
    adm.get_by_role("button", name="Сбросить").click()  # clears the search as well
    adm.get_by_label("Кадастровый номер", exact=True).select_option("yes")
    expect(adm.get_by_text("включено: 1")).to_be_visible()
    fname, data = download(adm, adm.get_by_role("button", name="⬇ Excel"))
    assert fname == "subscribers.xlsx" and data[:2] == b"PK", fname
    adm.wait_for_timeout(500)
    step(adm, "34-subscribers")

    # ---------- manual: every lesson opens for every role, nothing is left unrendered, all pictures load
    def read_all_lessons(page, titles):
        """Opens the lessons one by one; returns nothing, fails on raw Markdown or a broken picture."""
        for title in titles:
            page.locator(".manual-list .nav-item", has_text=re.compile("^" + re.escape(title) + "$")).evaluate("e => e.click()")
            expect(page.locator(".lesson h2")).to_have_text(title)
            page.locator(".lesson details").evaluate_all("l => l.forEach(d => { d.open = true })")
            left = re.search(r"\*\*|\]\(|```|^\||<!--|</?\w+>|^#+ ", page.locator(".lesson").inner_text(), re.M)
            assert not left, f"{title}: raw markup {left.group()!r}"
            broken = page.locator(".lesson img").evaluate_all(
                "l => Promise.all(l.map(i => i.decode().then(() => '', () => i.alt || 'no name'))).then(r => r.filter(Boolean))")
            assert not broken, f"{title}: pictures not loaded: {broken}"

    adm.get_by_role("button", name="Учебник", exact=True).click()
    expect(adm.get_by_placeholder("Поиск по учебнику")).to_be_visible()  # loaded on demand
    titles = adm.locator(".manual-list .nav-item").all_inner_texts()
    assert len(titles) == 35, f"the administrator sees {len(titles)} lessons"
    read_all_lessons(adm, titles)
    adm.get_by_placeholder("Поиск по учебнику").fill("отменить заявку")
    adm.locator(".manual-hit").first.click()
    expect(adm.locator(".lesson h3", has_text="Отменить заявку")).to_be_in_viewport()
    step(adm, "35-manual-search")
    # the lesson about the page opens beside it and keeps what is typed
    adm.get_by_role("button", name="Заявка по звонку", exact=True).click()
    adm.locator("textarea").fill("E2E: не потерять")
    adm.get_by_role("button", name="Урок по разделу").click()
    lesson = adm.locator(".manual-panel")
    expect(lesson.locator("h2")).to_have_text("12. Заявка по звонку")
    step(adm, "35b-lesson-beside-page")
    adm.keyboard.press("Escape")
    expect(lesson).to_have_count(0)
    expect(adm.locator("textarea")).to_have_value("E2E: не потерять")
    # every page of the cabinet has its lesson; the panel follows the page
    adm.get_by_role("button", name="Урок по разделу").click()
    for item in adm.locator("nav.sidebar .nav-item").all_inner_texts():
        if item != "Учебник":
            adm.locator("nav.sidebar").get_by_role("button", name=item, exact=True).click()
            expect(lesson.locator("h2")).to_be_visible()
    adm.keyboard.press("Escape")
    # the worker reads own lessons in both languages, without the chapters of the cabinet
    for name, search, first, count in (("Учебник", "Поиск по учебнику", "1. Что читать", 12), ("Darslik", "Darslikdan qidirish", "1. Tizim", 8)):
        wrk.goto(BASE + "/worker")
        if name == "Darslik":
            wrk.get_by_role("button", name="UZ", exact=True).click()
        wrk.get_by_role("button", name=name, exact=True).click()
        expect(wrk.get_by_placeholder(search)).to_be_visible()
        titles = wrk.locator(".manual-list .nav-item").all_inner_texts()
        assert len(titles) == count and titles[0].startswith(first), titles
        read_all_lessons(wrk, titles)
        step(wrk, f"36-worker-manual-{count}")
    wrk.goto(BASE + f"/worker?r={req_id}")
    wrk.get_by_role("button", name="? Dars").click()
    expect(wrk.locator(".manual-panel h2")).to_contain_text("4. Arizani")
    wrk.locator(".manual-panel").get_by_role("button", name="Yopish").click()

    browser.close()

print("==== JS errors ====")
print("\n".join(errors) or "none")
if errors:
    sys.exit(1)
print("E2E UI OK")
