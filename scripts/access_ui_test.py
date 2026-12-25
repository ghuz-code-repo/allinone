"""The access screens clicked through in Chrome: binding Telegram and the code at login, the lock, the residents' access
to a premise, the journal. Telegram is the stand-in server of access_test.py; the backend and the database are as there,
on an empty database of its own (see "Тесты" in README.md). The frontend is the built image, so its nginx is tested too:
    docker build -t allinone-web-test --build-context docs=docs frontend && docker network create webtest
    docker network connect --alias backend webtest <backend container>
    docker run -d --rm --name allinone-web-test --network webtest -p 127.0.0.1:18191:80 allinone-web-test
    python scripts/access_ui_test.py <backend url> <bot token> <db> <port of the stand-in> <frontend url>
"""
import os
import re
import sys
import tempfile
import threading
import time
import urllib.parse
import urllib.request
from http.server import ThreadingHTTPServer

import access_test as at
from access_test import TG, User, call, code_of
from playwright.sync_api import expect, sync_playwright

WEB = sys.argv[5].rstrip("/")
SHOTS = os.path.join(tempfile.gettempdir(), "allinone_access")
os.makedirs(SHOTS, exist_ok=True)
expect.set_options(timeout=10_000)
errors = []
CAD = "10:08:01:01:01:00001:001"


def shot(page, name):
    page.wait_for_timeout(250)
    page.screenshot(path=os.path.join(SHOTS, f"{name}.png"), full_page=True)
    wide = page.evaluate("document.documentElement.scrollWidth - document.documentElement.clientWidth")
    if wide > 0:
        errors.append(f"{name}: the page scrolls sideways by {wide}px")
    print(f"  ✓ {name}")


def telegram_url(path, user):
    return f"{WEB}{path}#" + urllib.parse.urlencode({"tgWebAppData": user.init_data(), "tgWebAppVersion": "8.0", "tgWebAppPlatform": "tdesktop"})


def main():
    srv = ThreadingHTTPServer(("127.0.0.1", at.PORT), at.Handler)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    for _ in range(60):
        try:
            if call("GET", "/health")[0] == 200 and urllib.request.urlopen(WEB + "/api/health", timeout=5).status == 200:
                break
        except OSError:
            pass
        time.sleep(1)
    boss, malika = User(700_000_001, "Boss"), User(700_000_002, "Malika")

    with sync_playwright() as pw:
        browser = pw.chromium.launch(channel="chrome")

        def window(name, phone=False, dark=False):
            ctx = browser.new_context(locale="ru-RU", viewport={"width": 390, "height": 844} if phone else {"width": 1400, "height": 900},
                                      color_scheme="dark" if dark else "light")
            ctx.set_default_timeout(10_000)
            p = ctx.new_page()
            p.on("pageerror", lambda e: errors.append(f"[{name}] {e}"))
            # refused logins and closed sessions are part of the test: the browser logs those answers as errors
            p.on("console", lambda m: m.type == "error" and not re.search(r"status of (401|403|409|429)|favicon", m.text) and errors.append(f"[{name}] {m.text}"))
            return p

        def login(p, name, password, press="Войти"):
            p.fill("input[autocomplete=username]", name)
            p.fill("input[type=password]", password)
            p.get_by_role("button", name=press, exact=True).click()

        # ---------- the first login of the administrator: Telegram is bound on the way
        adm = window("admin")
        adm.goto(WEB + "/")  # the front page is the login form and nothing else: no choice of apps, no list of accounts
        expect(adm.locator("input[type=password]")).to_be_visible()
        assert adm.locator("a").count() == 0 and "dispatcher" not in adm.content(), "the front page must not list anything"
        shot(adm, "00-front-page")
        login(adm, "admin", at.ADMIN_PASSWORD)
        expect(adm.get_by_role("heading", name="Привяжите Telegram")).to_be_visible()
        expect(adm.locator(".login-qr")).to_be_visible()
        assert adm.locator(".login-qr").evaluate("i => i.complete && i.naturalWidth > 100"), "the QR code is a picture"
        shot(adm, "01-link-step")
        adm.fill("#login-code", "123456")
        adm.get_by_role("button", name="Войти", exact=True).click()
        expect(adm.locator(".error")).to_contain_text("Сначала откройте бота")
        n = boss.write("/start " + adm.get_by_role("link", name="Открыть бота").get_attribute("href").split("start=")[1])
        code = code_of(boss, n)
        adm.fill("#login-code", f"{(int(code) + 1) % 1_000_000:06d}")
        adm.get_by_role("button", name="Войти", exact=True).click()
        expect(adm.locator(".error")).to_have_text("Неверный код")
        adm.fill("#login-code", code[:3] + " " + code[3:])
        adm.get_by_role("button", name="Войти", exact=True).click()
        adm.wait_for_url("**/admin")
        expect(adm.get_by_role("button", name="Очередь заявок")).to_be_visible()
        adm.goto(WEB + "/")  # signed in already: straight to the cabinet
        adm.wait_for_url("**/admin")
        print("  ✓ admin bound Telegram and signed in from the front page")
        usta = window("worker", phone=True)
        usta.goto(WEB + "/")
        shot(usta, "00-front-page-phone")
        login(usta, "usta1", "worker1234")
        usta.wait_for_url("**/worker")
        expect(usta.get_by_role("heading", name="Usta Bobur")).to_be_visible()
        print("  ✓ a worker gets the worker app from the same form")

        # ---------- the second device: a code, on a phone in the dark theme, in Uzbek
        two = window("phone", phone=True, dark=True)
        two.goto(WEB + "/admin")
        shot(two, "02-login-phone-dark")
        n = len(TG.sent)
        login(two, "admin", at.ADMIN_PASSWORD)
        expect(two.get_by_text("Бот отправил вам в Telegram код")).to_be_visible()
        first = code_of(boss, n)
        n = len(TG.sent)
        two.get_by_role("button", name="Отправить новый код").click()
        second = code_of(boss, n)
        assert first != second
        two.get_by_role("button", name=re.compile("^UZ$|O‘zbek", re.I)).first.click()
        shot(two, "03-code-step-phone-dark-uz")
        two.fill("#login-code", second)
        two.locator("button[type=submit]").click()
        expect(two.get_by_text("Allinone")).to_be_visible()

        # ---------- the cabinet opened from the bot by its owner: only the password
        mine = window("telegram", phone=True)
        mine.goto(telegram_url("/admin", boss))
        expect(mine.locator("input[autocomplete=username]")).to_have_value("admin")
        expect(mine.get_by_text("достаточно пароля")).to_be_visible()
        shot(mine, "04-login-from-telegram")
        mine.fill("input[type=password]", at.ADMIN_PASSWORD)
        mine.locator("button[type=submit]").click()
        expect(mine.get_by_text("Allinone")).to_be_visible()

        # ---------- guessing locks the login; the administrator unlocks
        thief = window("thief")
        thief.goto(WEB + "/admin")
        for i in range(6):
            login(thief, "dispatcher", f"wrong-{i}")
            expect(thief.locator(".error")).to_contain_text("Слишком много попыток" if i == 5 else "Неверный логин или пароль")
        shot(thief, "05-locked")
        adm.get_by_role("button", name="Сотрудники").click()
        row = adm.locator("tbody tr", has=adm.get_by_role("cell", name="dispatcher", exact=True))
        expect(row).to_contain_text("вход закрыт")
        shot(adm, "06-staff-locked")
        row.get_by_role("button", name="Снять блокировку").click()
        expect(row).not_to_contain_text("вход закрыт")
        n = len(TG.sent)
        login(thief, "dispatcher", "dispatcher123")
        malika.write("/start " + thief.get_by_role("link", name="Открыть бота").get_attribute("href").split("start=")[1])
        thief.fill("#login-code", code_of(malika, n))
        thief.get_by_role("button", name="Войти", exact=True).click()
        disp = thief
        expect(disp.get_by_role("button", name="Абоненты")).to_be_visible()
        expect(disp.get_by_role("button", name="Журнал доступа")).to_have_count(0)
        print("  ✓ unlocked, the dispatcher signed in")

        # ---------- residents: one is the owner by phone, the other is checked by the dispatcher
        owner, tenant = User(700_000_100, "Aziz"), User(700_000_101, "Jasur")
        call("POST", "/resident/link", owner.register("+998901112233"), {"cadastre": CAD}, 200)
        ten = window("tenant", phone=True)
        tenant.register("+998900000001")
        ten.goto(telegram_url("/app", tenant))
        ten.locator("input[placeholder='10:01:01:01:01:00012:045']").fill(CAD)
        ten.get_by_role("button", name="Продолжить").click()
        expect(ten.get_by_role("button", name=re.compile("Отправить"))).to_be_visible()
        shot(ten, "07-resident-not-confirmed")
        ten.get_by_role("button", name=re.compile("Отправить")).click()
        expect(ten.get_by_role("button", name="OK", exact=True)).to_be_visible()  # the dispatcher has it
        disp.get_by_role("button", name="Верификация жителей").click()
        card = disp.locator(".card", has_text="Jasur")
        expect(card).to_be_visible()
        shot(disp, "08-verification")
        card.get_by_role("button", name="Подтвердить").click()
        expect(card).to_contain_text("Выберите, кто это по документам")
        card.get_by_role("button", name="Арендатор").click()
        card.get_by_role("button", name="Подтвердить").click()
        expect(disp.get_by_text("Jasur")).to_have_count(0)

        disp.get_by_role("button", name="Абоненты").click()
        disp.get_by_placeholder("ФИО, @username, телефон, кадастровый номер, лицевой счёт").fill(CAD)
        disp.locator("tbody tr", has_text=CAD).first.click()
        panel = disp.locator(".card", has=disp.locator("h3", has_text="Доступ в боте"))
        expect(panel).to_contain_text("телефон совпал с реестром")
        expect(panel).to_contain_text("проверил диспетчер")
        shot(disp, "09-premise-access")

        # ---------- blocked: the app of the resident closes
        person = panel.locator(".person-row", has_text="Jasur")
        person.get_by_role("button", name="Заблокировать").click()
        panel.get_by_label("Причина блокировки").fill("Ложные аварийные вызовы")
        shot(disp, "10-block-form")
        panel.locator(".person-form").get_by_role("button", name="Заблокировать").click()
        expect(person).to_contain_text("заблокирован")
        ten.reload()
        expect(ten.get_by_text("закрыла", exact=False)).to_be_visible()
        shot(ten, "11-resident-blocked")

        # ---------- the flat is sold
        disp.on("dialog", lambda d: d.accept())
        panel.get_by_role("button", name="Снять: продал").first.click()
        expect(panel.get_by_text("Собственник не указан.")).to_be_visible()
        expect(panel.locator(".person-row", has_text="Aziz")).to_have_count(0)
        panel.get_by_role("button", name="+ Собственник").click()
        panel.get_by_label("ФИО собственника").fill("Yangi Egasi")
        panel.get_by_label("Телефон собственника").fill("+998 90 000 00 55")
        panel.get_by_role("button", name="Сохранить", exact=True).last.click()
        expect(panel).to_contain_text("Yangi Egasi")
        shot(disp, "12-new-owner")
        disp.set_viewport_size({"width": 390, "height": 844})
        shot(disp, "13-premise-access-phone")
        disp.set_viewport_size({"width": 1400, "height": 900})

        # ---------- the journal; the address of the visitor comes through nginx
        req = urllib.request.Request(WEB + "/api/auth/staff", method="POST", data=b'{"login":"via-tunnel","password":"x"}',
                                     headers={"Content-Type": "application/json", "CF-Connecting-IP": "203.0.113.9", "X-Real-IP": "198.51.100.1"})
        try:
            urllib.request.urlopen(req)
        except urllib.error.HTTPError as e:
            assert e.code == 401, e.code
        adm.get_by_role("button", name="Журнал доступа").click()
        for text in ("Снят собственник", "Житель заблокирован", "Вход закрыт после 5 ошибок"):
            expect(adm.locator("tbody")).to_contain_text(text)
        adm.get_by_label("Поиск по журналу").fill("via-tunnel")
        expect(adm.locator("tbody tr")).to_have_count(1)
        expect(adm.locator("tbody tr")).to_contain_text("203.0.113.9")
        adm.get_by_label("Поиск по журналу").fill("")
        adm.get_by_label("События").select_option("residents")
        expect(adm.locator("tbody")).not_to_contain_text("Неверный логин")
        adm.locator("summary", has_text="Заблокированные жители: 1").click()
        shot(adm, "14-journal")
        adm.get_by_role("button", name="Разблокировать").click()
        expect(adm.get_by_text("Заблокированные жители")).to_have_count(0)

        # ---------- «Выйти везде» closes the other devices, which say why
        adm.on("dialog", lambda d: d.accept())
        adm.get_by_role("button", name="Выйти везде").click()
        expect(adm.locator("input[type=password]")).to_be_visible()
        two.locator("nav button.nav-item").nth(1).click()
        expect(two.locator(".notice")).to_be_visible()
        shot(two, "15-session-over")
        browser.close()

    print("\nerrors:", *(errors + at.FAILS or ["none"]), sep="\n  ")
    sys.exit(1 if errors or at.FAILS else 0)


if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf-8")
    main()
