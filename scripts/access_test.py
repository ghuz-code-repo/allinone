"""Access test: who can sign in and what they reach. The bot runs for real against a stand-in Telegram server started
by this script, so the binding of accounts, the login codes and the registration of residents go through the bot's own code.

Needs an ISOLATED backend with an empty database (see "Тесты" in README.md):
    TELEGRAM_API_URL=http://host.docker.internal:18099  STAFF_LOGIN_CODE=true  SEED_DEMO=true  ADMIN_PASSWORD=admin-test-pass
Start this script first (it waits for the backend up to a minute):
    python scripts/access_test.py http://127.0.0.1:18084 123456:TEST allinone_access [port of the stand-in, 18099]
"""
import base64
import concurrent.futures
import hashlib
import hmac
import json
import re
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

BASE = sys.argv[1].rstrip("/") + "/api"
BOT_TOKEN = sys.argv[2]
DB = sys.argv[3]
PORT = int(sys.argv[4]) if len(sys.argv) > 4 else 18099
ADMIN_PASSWORD = "admin-test-pass"
PNG = bytes.fromhex("89504e470d0a1a0a0000000d49484452000000010000000108060000001f15c489"
                    "0000000d49444154789c6360f8cf00000301010018dd8db40000000049454e44ae426082")
assert DB != "allinone", "never against the working database"

FAILS, PASSES = [], 0


def ok(cond, msg):
    global PASSES
    if cond:
        PASSES += 1
    else:
        FAILS.append(msg)
        print(f"  ✗ {msg}")


# ---------- the stand-in Telegram server ----------

class Telegram:
    def __init__(self):
        self.updates, self.sent, self.refuse, self.n = [], [], set(), 0
        self.cv = threading.Condition()

    def push(self, update):
        with self.cv:
            self.n += 1
            self.updates.append({"update_id": self.n, **update})
            self.cv.notify_all()

    def handle(self, method, p):
        if method == "getMe":
            return {"id": 1, "is_bot": True, "first_name": "Test", "username": "allinone_test_bot"}
        if method == "getUpdates":
            offset = int(p.get("offset") or 0)
            with self.cv:
                self.cv.wait_for(lambda: any(u["update_id"] >= offset for u in self.updates), timeout=2)
                return [u for u in self.updates if u["update_id"] >= offset]
        if method == "sendMessage":
            chat = int(p["chat_id"])
            if chat in self.refuse:
                return None
            markup = p.get("reply_markup") or "{}"
            with self.cv:
                self.sent.append({"chat": chat, "text": p["text"], "markup": json.loads(markup) if isinstance(markup, str) else markup})
                self.cv.notify_all()
            return {"message_id": len(self.sent), "date": 1, "chat": {"id": chat, "type": "private"}, "text": p["text"]}
        return True

    def wait(self, chat, pattern, since=0, timeout=8.0):
        """The first message to chat matching pattern after the first `since` messages, or None."""
        def find():
            return next((m for m in self.sent[since:] if m["chat"] == chat and re.search(pattern, m["text"], re.S)), None)
        with self.cv:
            self.cv.wait_for(find, timeout=timeout)
            return find()


TG = Telegram()


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def do_POST(self):  # noqa: N802
        raw = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        ctype = self.headers.get("Content-Type", "")
        if "json" in ctype:
            p = json.loads(raw or b"{}")
        elif "multipart" in ctype:
            sep = b"--" + ctype.split("boundary=")[1].encode()
            p = {}
            for part in raw.split(sep):
                m = re.search(rb'name="([^"]+)"\r\n\r\n(.*)\r\n$', part, re.S)
                if m:
                    p[m[1].decode()] = m[2].decode()
        else:
            p = {k: v[0] for k, v in urllib.parse.parse_qs(raw.decode()).items()}
        res = TG.handle(self.path.rsplit("/", 1)[-1], p)
        code = 200 if res is not None else 403
        body = json.dumps({"ok": True, "result": res} if res is not None
                          else {"ok": False, "error_code": 403, "description": "Forbidden: bot was blocked by the user"}).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    do_GET = do_POST

    def log_message(self, *_):
        pass


class User:
    """A Telegram account that writes to the bot and opens the apps."""

    def __init__(self, tid, name, lang="ru"):
        self.id, self.name, self.lang = tid, name, lang
        self.frm = {"id": tid, "is_bot": False, "first_name": name, "username": f"user{tid}", "language_code": lang}

    def write(self, text="", **extra):
        n = len(TG.sent)
        TG.push({"message": {"message_id": 1, "date": 1, "chat": {"id": self.id, "type": "private"}, "from": self.frm, "text": text, **extra}})
        return n

    def press(self, data):
        n = len(TG.sent)
        TG.push({"callback_query": {"id": "1", "from": self.frm, "chat_instance": "1", "data": data,
                                    "message": {"message_id": 1, "date": 1, "chat": {"id": self.id, "type": "private"}, "text": "x"}}})
        return n

    def contact(self, phone, owner=None):
        return self.write(contact={"phone_number": phone, "first_name": self.name, "user_id": owner or self.id})

    def init_data(self):
        f = {"auth_date": str(int(time.time())), "user": json.dumps(self.frm, separators=(",", ":"))}
        secret = hmac.new(b"WebAppData", BOT_TOKEN.encode(), hashlib.sha256).digest()
        f["hash"] = hmac.new(secret, "\n".join(f"{k}={f[k]}" for k in sorted(f)).encode(), hashlib.sha256).hexdigest()
        return urllib.parse.urlencode(f)

    def register(self, phone):
        """/start, language, policy, phone — the way a resident goes through the bot; returns the app session."""
        n = self.write("/start")
        ok(TG.wait(self.id, "Tilni tanlang", n), f"{self.name}: /start asks the language")
        n = self.press("lang:ru")
        m = TG.wait(self.id, "политикой обработки", n)
        ok(m, f"{self.name}: the policy comes before the phone")
        n = self.press(m["markup"]["inline_keyboard"][1][0]["callback_data"])
        ok(TG.wait(self.id, "отправьте свой номер", n), f"{self.name}: after «Принимаю» the bot asks for the phone")
        n = self.contact(phone)
        ok(TG.wait(self.id, "кадастровый номер", n), f"{self.name}: after the phone the bot opens the app")
        return self.app()

    def app(self):
        return call("POST", "/auth/telegram", body={"initData": self.init_data()})[1]["token"]


# ---------- helpers ----------

def call(method, path, token=None, body=None, expect=None, msg="", headers=None, form=None):
    data, h = None, dict(headers or {})
    if form is not None:
        b = "accessboundary"
        data = b"".join(f'--{b}\r\nContent-Disposition: form-data; name="{k}"\r\n\r\n{v}\r\n'.encode() for k, v in form.items())
        data += f'--{b}\r\nContent-Disposition: form-data; name="photos"; filename="a.png"\r\nContent-Type: image/png\r\n\r\n'.encode() + PNG + f"\r\n--{b}--\r\n".encode()
        h["Content-Type"] = f"multipart/form-data; boundary={b}"
    elif body is not None:
        data, h["Content-Type"] = json.dumps(body).encode(), "application/json"
    if token:
        h["Authorization"] = "Bearer " + token
    req = urllib.request.Request(BASE + path, method=method, data=data, headers=h)
    try:
        with urllib.request.urlopen(req, timeout=30) as r:
            st, raw = r.status, r.read()
    except urllib.error.HTTPError as e:
        st, raw = e.code, e.read()
    try:
        out = json.loads(raw) if raw else None
    except ValueError:
        out = raw
    if expect is not None:
        ok(st == expect, f"{msg or method + ' ' + path}: HTTP {st}, expected {expect}: {str(out)[:160]}")
    return st, out


def sql(q):
    r = subprocess.run(["docker", "compose", "exec", "-T", "db", "psql", "-U", "allinone", "-d", DB, "-tAc", q], capture_output=True, text=True, encoding="utf-8")
    assert r.returncode == 0, r.stderr
    return r.stdout.strip()


def password(login, pw, user=None, headers=None):
    return call("POST", "/auth/staff", body={"login": login, "password": pw, **({"initData": user.init_data()} if user else {})}, headers=headers)


def code_of(user, since):
    m = TG.wait(user.id, r"Код для входа.*\d{6}", since)
    return re.search(r"\d{6}", m["text"])[0] if m else "000000"


def second_step(challenge, code):
    return call("POST", "/auth/staff/code", body={"challenge": challenge, "code": code})


def sign_in(login, pw, user):
    """The full login of a person whose Telegram is bound."""
    n = len(TG.sent)
    st, r = password(login, pw)
    assert st == 200 and r["step"] == "code", (st, r)
    st, r = second_step(r["challenge"], code_of(user, n))
    assert st == 200, (st, r)
    return r["token"]


def alive(token):
    return call("GET", "/staff/me", token)[0] == 200


def hours_left(token):
    p = token.split(".")[0]
    return (json.loads(base64.urlsafe_b64decode(p + "=" * (-len(p) % 4)))["exp"] - time.time()) / 3600


def main():
    srv = ThreadingHTTPServer(("127.0.0.1", PORT), Handler)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    for _ in range(60):
        try:
            if call("GET", "/health")[0] == 200:
                break
        except OSError:
            pass
        time.sleep(1)
    else:
        sys.exit("the backend did not start")
    boss, malika, thief = User(700_000_001, "Boss"), User(700_000_002, "Malika"), User(700_000_003, "Thief")

    print("== binding Telegram during the first login")
    st, r = password("admin", ADMIN_PASSWORD)
    ok(st == 200 and r["step"] == "link" and "token" not in r, f"admin without Telegram: no session, a link instead ({str(r)[:80]})")
    ok(r["link"].startswith("https://t.me/allinone_test_bot?start=staff_") and r["qr"].startswith("data:image/png;base64,"), "the link and its QR")
    st, e = second_step(r["challenge"], "123456")
    ok(st == 409 and e["code"] == "link_first", "a code before the binding is refused")
    n = boss.write("/start " + r["link"].split("start=")[1])
    ok(TG.wait(boss.id, "Telegram привязан|bog‘landi", n), "the bot confirms the binding")
    code = code_of(boss, n)
    st, e = second_step(r["challenge"], f"{(int(code) + 1) % 1_000_000:06d}")
    ok(st == 401 and e["code"] == "bad_code", "a wrong code is refused")
    st, e = second_step("somebody-elses-challenge", code)
    ok(st == 401 and e["code"] == "code_expired", "the code works only in its own login")
    st, s = second_step(r["challenge"], code[:3] + " " + code[3:])
    ok(st == 200 and s["staff"]["role"] == "admin", "the right code opens the cabinet")
    adm = s["token"]
    ok(second_step(r["challenge"], code)[0] == 401, "the code works once")
    ok(11.9 < hours_left(adm) <= 12, "the cabinet session lives 12 hours")
    n = thief.write("/start " + r["link"].split("start=")[1])
    ok(TG.wait(thief.id, "eskirgan|устарела", n), "the binding link works once")
    call("POST", "/staff/me/telegram-link", adm, {}, 400, "one's own session cannot replace the bound Telegram")

    print("== second factor on the next logins")
    n = len(TG.sent)
    st, r = password("admin", ADMIN_PASSWORD)
    ok(st == 200 and r["step"] == "code" and "link" not in r and "token" not in r, "now the password leads to a code")
    first, first_code = r["challenge"], code_of(boss, n)
    n = len(TG.sent)
    st, r = password("admin", ADMIN_PASSWORD)
    second = code_of(boss, n)
    ok(second_step(first, first_code)[0] == 401, "a new code cancels the previous one")
    ok(second_step(r["challenge"], second)[0] == 200, "the new code works")
    n = len(TG.sent)
    st, r = password("admin", ADMIN_PASSWORD)
    sql("UPDATE staff_login_codes SET expires_at = now() - interval '1 second'")
    ok(second_step(r["challenge"], code_of(boss, n))[1]["code"] == "code_expired", "a code older than 5 minutes is refused")
    st, r = call("POST", "/auth/staff-telegram", body={"initData": boss.init_data()})
    ok(st == 200 and r == {"step": "password", "login": "admin"}, "the cabinet opened in the bot still asks the admin's password")
    st, r = password("admin", ADMIN_PASSWORD, boss)
    ok(st == 200 and "token" in r, "the password from the own Telegram needs no code")
    st, r = password("admin", ADMIN_PASSWORD, thief)
    ok(st == 200 and r.get("step") == "code", "somebody else's Telegram does not replace the code")
    TG.refuse.add(boss.id)
    st, r = password("admin", ADMIN_PASSWORD)
    ok(st == 502 and r["code"] == "code_not_sent", "an undelivered code is reported, not swallowed")
    TG.refuse.clear()

    print("== workers and the binding link of the administrator")
    st, r = password("usta1", "worker1234")
    ok(st == 200 and "token" in r and 160 < hours_left(r["token"]) <= 168, "a worker signs in with the password for a week")
    wrk = r["token"]
    ids = {s["login"]: s["id"] for s in call("GET", "/staff/admin/staff", adm)[1]}
    usta = User(700_000_010, "Bobur")
    link = call("POST", f"/staff/admin/staff/{ids['usta1']}/telegram-link", adm, {})[1]["link"]
    sql("UPDATE staff SET tg_link_expires = now() - interval '1 minute' WHERE login = 'usta1'")
    n = usta.write("/start " + link.split("start=")[1])
    ok(TG.wait(usta.id, "eskirgan|устарела", n), "an expired binding link is refused")
    link = call("POST", f"/staff/admin/staff/{ids['usta1']}/telegram-link", adm, {})[1]["link"]
    n = usta.write("/start " + link.split("start=")[1])
    ok(TG.wait(usta.id, "привязан|bog‘landi", n), "the worker binds Telegram")
    ok(not TG.wait(usta.id, "Код для входа", n, 0.7), "no login code without a login")
    st, r = call("POST", "/auth/staff-telegram", body={"initData": usta.init_data()})
    ok(st == 200 and "token" in r, "the worker's app in Telegram opens without a password")

    n = len(TG.sent)
    st, r = password("dispatcher", "dispatcher123")
    malika.write("/start " + r["link"].split("start=")[1])
    st, s = second_step(r["challenge"], code_of(malika, n))
    disp = s["token"]
    ok(st == 200 and s["staff"]["role"] == "dispatcher", "the dispatcher binds Telegram and signs in")
    ok(TG.wait(boss.id, "привязан Telegram: @user700000002", n), "the administrator hears about a new Telegram of a dispatcher")
    ok(call("GET", "/staff/admin/access-log", disp)[0] == 403, "the journal is for the administrator only")

    print("== guessing")
    for i in range(5):
        st, r = password("dispatcher", f"wrong{i}")
        ok(st == 401 and r["code"] == "bad_credentials", f"wrong password {i + 1}")
    st, r = password("dispatcher", "dispatcher123")
    ok(st == 429 and r["code"] == "locked" and 1 <= r["minutes"] <= 15, f"after 5 mistakes even the right password waits ({r})")
    ok(any(s["login"] == "dispatcher" and s.get("lockedUntil") for s in call("GET", "/staff/admin/staff", adm)[1]), "the administrator sees the lock")
    ok(alive(disp), "the open session of the owner goes on")
    st, r = password("dispatcher", "dispatcher123", malika)
    ok(st == 200 and "token" in r, "the owner still gets in from their own Telegram")
    ok(password("dispatcher", "dispatcher123")[0] == 429, "which does not reopen the browser login")
    call("POST", f"/staff/admin/staff/{ids['dispatcher']}/unlock", disp, {}, 403, "a dispatcher cannot unlock")
    call("POST", f"/staff/admin/staff/{ids['dispatcher']}/unlock", adm, {}, 204)
    ok(password("dispatcher", "dispatcher123")[1].get("step") == "code", "after the unlock the login works at once")
    ghost = [password("ghost", "x")[0] for _ in range(6)]
    ok(ghost == [401] * 5 + [429], f"a login that does not exist behaves the same ({ghost})")
    with concurrent.futures.ThreadPoolExecutor(20) as ex:
        got = list(ex.map(lambda i: password("usta2", f"guess{i}")[0], range(40)))
    ok(got.count(401) <= 5 and got.count(401) + got.count(429) == 40, f"40 guesses at once: only 5 are checked ({got.count(401)} checked)")
    ok(int(sql("SELECT count(*) FROM access_log WHERE login = 'usta2' AND kind = 'login_locked'")) <= 20, "the lock does not flood the journal")
    call("POST", f"/staff/admin/staff/{ids['dispatcher']}/unlock", adm, {}, 204)
    n = len(TG.sent)
    st, r = password("dispatcher", "dispatcher123")
    right = code_of(malika, n)
    tries = [second_step(r["challenge"], f"{(int(right) + k) % 1_000_000:06d}")[0] for k in range(1, 7)]
    ok(tries == [401] * 5 + [429], f"codes are not guessed either ({tries})")
    ok(second_step(r["challenge"], right)[0] == 429, "the right code waits too")
    call("POST", f"/staff/admin/staff/{ids['dispatcher']}/unlock", adm, {}, 204)
    flood = [password("dispatcher", "dispatcher123")[0] for _ in range(6)]
    ok(flood == [200] * 5 + [429], f"a stolen password does not flood the owner with codes ({flood})")
    call("POST", f"/staff/admin/staff/{ids['dispatcher']}/unlock", adm, {}, 204)

    print("== files and sessions")
    owner = User(700_000_100, "Aziz")
    own = owner.register("+998901112233")
    ok(call("POST", "/resident/link", own, {"cadastre": "10:08:01:01:01:00001:001"})[1]["status"] == "linked", "the phone from the bot is the owner's: linked")
    flat = 1
    st, rq = call("POST", "/resident/requests", own, form={"premiseId": flat, "description": "Течёт кран"}, expect=201)
    att = call("GET", f"/resident/requests/{rq['id']}", own)[1]["attachments"][0]["id"]
    file = lambda tok: call("GET", f"/files/{att}?t={urllib.parse.quote(tok)}")[0]  # noqa: E731
    sql(f"UPDATE requests SET assignee_id = {ids['usta1']}, status = 'assigned' WHERE id = {rq['id']}")
    w2 = None
    call("POST", f"/staff/admin/staff/{ids['usta2']}/unlock", adm, {}, 204)
    w2 = password("usta2", "worker1234")[1]["token"]
    cx = call("POST", "/staff/admin/complexes", adm, {"name": "Другой ЖК"})[1]["id"]
    call("POST", "/staff/admin/staff", adm, {"fullName": "Чужой", "login": "foreign", "password": "foreign-123", "role": "dispatcher", "complexIds": [cx]}, 201)
    alien = User(700_000_004, "Alien")
    n = len(TG.sent)
    r = password("foreign", "foreign-123")[1]
    alien.write("/start " + r["link"].split("start=")[1])
    foreign = second_step(r["challenge"], code_of(alien, n))[1]["token"]
    ok([file(t) for t in (own, adm, disp, wrk)] == [200] * 4, "the photo opens to the resident, the administrator, the dispatcher and the assigned worker")
    ok([file(t) for t in (w2, foreign)] == [404, 404], "but not to another worker or a dispatcher of another complex")
    call("POST", f"/staff/admin/staff/{ids['usta1']}/active", adm, {"active": False}, 204)
    ok(file(wrk) == 401 and not alive(wrk), "a dismissed worker loses the files at once")
    call("POST", f"/staff/admin/staff/{ids['usta1']}/active", adm, {"active": True}, 204)
    ok(not alive(wrk), "the old session does not come back with the person")
    body = {"fullName": "Usta Sardor", "role": "worker", "specialization": "electrician", "complexIds": [1], "language": "ru"}
    call("PUT", f"/staff/admin/staff/{ids['usta2']}", adm, body, 204)
    ok(alive(w2), "an edit without a password keeps the session")
    call("PUT", f"/staff/admin/staff/{ids['usta2']}", adm, {**body, "password": "new-worker-1"}, 204)
    ok(not alive(w2), "a new password ends the sessions")
    w2 = password("usta2", "new-worker-1")[1]["token"]
    call("POST", f"/staff/admin/staff/{ids['usta2']}/end-sessions", adm, {}, 204)
    ok(not alive(w2), "the administrator ends the sessions")
    second_disp = sign_in("dispatcher", "dispatcher123", malika)
    call("POST", "/staff/me/end-sessions", disp, {}, 204)
    ok(not alive(disp) and not alive(second_disp), "«Выйти везде» ends all the sessions of the person")
    disp = sign_in("dispatcher", "dispatcher123", malika)
    call("POST", f"/staff/admin/staff/{ids['usta1']}/telegram-unlink", adm, {}, 204)
    ok(call("POST", "/auth/staff-telegram", body={"initData": usta.init_data()})[0] == 401, "an unbound Telegram no longer opens the app")
    old = adm.split(".")[0]
    ok(call("GET", "/staff/me", old + "." + "A" * 43)[0] == 401, "a forged signature is refused")

    print("== residents: the dispatcher, family and tenants")
    stranger = User(700_000_101, "Stranger")
    n = stranger.write("/start")
    TG.wait(stranger.id, "Tilni", n)
    n = stranger.press("lang:ru")
    n = stranger.press(TG.wait(stranger.id, "политикой", n)["markup"]["inline_keyboard"][1][0]["callback_data"])
    TG.wait(stranger.id, "свой номер", n)
    n = stranger.contact("+998901112233", owner=owner.id)
    ok(TG.wait(stranger.id, "собственный номер", n), "somebody else's contact is refused by the bot")
    n = stranger.contact("+998900000001")
    TG.wait(stranger.id, "кадастровый номер", n)
    str_ = stranger.app()
    ok(call("POST", "/resident/link", str_, {"cadastre": "10:08:01:01:01:00001:001", "answer": "54.2"})[1] == {"status": "failed"},
       "the number and the area of a neighbour open nothing")
    ok(call("POST", "/resident/link", str_, {"cadastre": "10:08:01:01:01:00001:999"})[1] == {"status": "failed"}, "a number out of the registry answers the same")
    call("POST", "/resident/verification", str_, {"cadastre": "10:08:01:01:01:00001:001"}, 200)
    v = call("GET", "/staff/verifications", disp)[1][0]
    call("POST", f"/staff/verifications/{v['id']}", foreign, {"approve": True, "role": "owner"}, 404, "a dispatcher of another complex cannot approve")
    call("POST", f"/staff/verifications/{v['id']}", disp, {"approve": True, "role": "tenant", "savePhone": True}, 204)
    prof = call("GET", "/resident/me", str_)[1]["profile"]["premises"]
    ok([(p["verified"], p["role"]) for p in prof] == [(True, "tenant")], f"approved as a tenant ({prof})")
    call("POST", f"/resident/premises/{flat}/invites", str_, {"role": "family"}, 400, "a tenant cannot invite")
    ok(call("GET", "/resident/requests", str_)[1] == [], "a tenant does not see the owner's requests")
    fam = User(700_000_102, "Madina")
    f = fam.register("+998900000002")
    link = call("POST", f"/resident/premises/{flat}/invites", own, {"role": "family"})[1]["link"]
    spare = call("POST", f"/resident/premises/{flat}/invites", own, {"role": "family"})[1]["link"]
    n = fam.write("/start " + link.split("start=")[1])
    ok(TG.wait(fam.id, "открыт доступ", n), "a family member joins by the owner's link")
    ok([x["id"] for x in call("GET", "/resident/requests", f)[1]] == [rq["id"]], "and sees the requests of the flat")

    print("== the flat is sold")
    acc = call("GET", f"/staff/premises/{flat}/access", disp)[1]
    ok([(o["name"], o["inBot"]) for o in acc["owners"]] == [("Karimov Aziz", True)] and len(acc["people"]) == 3, f"who has access ({acc})")
    people = {p["name"]: p for p in acc["people"]}
    ok(people["Aziz"]["method"] == "phone" and people["Aziz"]["owner"] and people["Madina"]["invitedBy"] == "Aziz" and people["Stranger"]["role"] == "tenant", "on what grounds")
    call("GET", f"/staff/premises/{flat}/access", foreign, expect=404, msg="access of another complex")
    call("DELETE", f"/staff/premises/{flat}/owners/1", foreign, expect=404, msg="owner of another complex")
    call("GET", f"/staff/premises/{flat}/access", password("usta1", "worker1234")[1]["token"], expect=403, msg="a worker does not see who has access")
    n = len(TG.sent)
    call("DELETE", f"/staff/premises/{flat}/owners/1", disp, expect=204)
    ok(TG.wait(owner.id, "закрыла вам доступ", n) and TG.wait(fam.id, "закрыла вам доступ", n), "the former owner and the family are told")
    ok([p["name"] for p in call("GET", f"/staff/premises/{flat}/access", disp)[1]["people"]] == ["Stranger"], "the owner and the invited one are out, the tenant approved by the dispatcher stays")
    ok([p["kind"] for p in call("GET", "/resident/me", own)[1]["profile"]["premises"]] == ["parking"], "the other premise of the owner stays")
    ok(call("GET", "/resident/requests", f)[1] == [], "the family no longer sees the requests")
    ok(file(f) == 403, "nor the photos")
    ok(call("POST", "/resident/link", own, {"cadastre": "10:08:01:01:01:00001:001"})[1]["status"] == "failed", "the former owner cannot come back by the number")
    n = fam.write("/start " + spare.split("start=")[1])
    ok(TG.wait(fam.id, "устарела", n), "an unused invitation of the former owner is void")
    call("DELETE", f"/staff/premises/{flat}/owners/1", disp, expect=404, msg="remove the owner twice")
    call("POST", f"/staff/premises/{flat}/owners", disp, {"fullName": "", "phone": ""}, 400, "owner without a name")
    call("POST", f"/staff/premises/{flat}/owners", disp, {"fullName": "Yangi Egasi", "phone": "12"}, 400, "owner with a bad phone")
    call("POST", f"/staff/premises/{flat}/owners", disp, {"fullName": "Yangi Egasi", "phone": "+998 90 000 00 55"}, 204)
    call("POST", f"/staff/premises/{flat}/owners", disp, {"fullName": "yangi  egasi", "phone": ""}, 400, "the same owner twice")
    buyer = User(700_000_103, "Buyer")
    b = buyer.register("998900000055")
    ok(call("POST", "/resident/link", b, {"cadastre": "10:08:01:01:01:5001:0001:001"})[1]["status"] == "linked", "the new owner signs in by themselves")
    call("DELETE", f"/staff/premises/{flat}/access/{people['Stranger']['residentId']}", disp, expect=204)
    ok(call("GET", "/resident/me", str_)[1]["profile"]["premises"] == [], "access closed to one person")
    # the phone of an owner opens all their premises, so a dispatcher of one complex cannot change it for another
    hid = sql(f"INSERT INTO houses (name, complex_id) VALUES ('Чужой дом', {cx}) RETURNING id").split()[0]
    pid = sql(f"INSERT INTO premises (house_id, number) VALUES ({hid}, '1') RETURNING id").split()[0]
    sql(f"INSERT INTO premise_owners VALUES ({pid}, 2)")
    phone = {"ownerId": 2, "fullName": "Петрова Анна", "phone": "+998935550000"}
    call("POST", "/staff/premises/2/owners", disp, phone, 400, "the phone of an owner from two complexes: not by a dispatcher")
    call("POST", "/staff/premises/2/owners", adm, phone, 204, "but by the administrator")
    call("POST", "/staff/premises/3/owners", disp, phone, 404, "an owner of another flat")

    print("== blocking")
    rid = people["Aziz"]["residentId"]
    call("POST", f"/staff/residents/{rid}/blocked", disp, {"blocked": True, "reason": " "}, 400, "block without a reason")
    call("POST", f"/staff/residents/{rid}/blocked", foreign, {"blocked": True, "reason": "x"}, 404, "a resident of another complex")
    n = len(TG.sent)
    call("POST", f"/staff/residents/{rid}/blocked", disp, {"blocked": True, "reason": "Ложные вызовы"}, 204)
    ok(TG.wait(owner.id, "закрыла вам доступ к приложению", n), "the blocked one is told")
    ok(call("GET", "/resident/me", own) == (403, {"error": "blocked"}) and file(own) == 403, "the open session and the files stop at once")
    ok(call("POST", "/auth/telegram", body={"initData": owner.init_data()}) == (403, {"error": "blocked"}), "a new session is not given")
    n = owner.write("/start")
    ok(TG.wait(owner.id, "закрыла вам доступ к приложению", n), "the bot answers only that")
    n = len(TG.sent)
    call("POST", f"/staff/requests/{rq['id']}/action", adm, {"action": "cancel", "comment": "Проверка", "reason": "duplicate"})
    ok(sql(f"SELECT status FROM requests WHERE id = {rq['id']}") == "cancelled" and not TG.wait(owner.id, "отменена", n, 1), "no more notifications")
    ok([x["reason"] for x in call("GET", "/staff/admin/blocked-residents", adm)[1]] == ["Ложные вызовы"], "the list of the blocked")
    ok(call("GET", "/staff/subscribers?blocked=yes", adm)[1]["total"] == 1, "the filter of subscribers")
    call("POST", f"/staff/residents/{rid}/blocked", disp, {"blocked": False}, 204)
    call("GET", "/resident/me", own, expect=200, msg="unblocked")

    print("== the journal")
    log = lambda q="": call("GET", "/staff/admin/access-log?" + q, adm)[1]  # noqa: E731
    events = {row[1] for row in log()["table"]["rows"]} | {row[1] for row in log("offset=100")["table"]["rows"]}
    for want in ["Вход", "Неверный логин или пароль", "Неверный код", "Вход закрыт после 5 ошибок", "Снята блокировка входа", "Привязан Telegram", "Отвязан Telegram",
                 "Сменён пароль", "Выход на всех устройствах", "Сотрудник отключён", "Доступ открыт", "Доступ не подтверждён", "Доступ закрыт", "Снят собственник",
                 "Изменён собственник", "Житель заблокирован", "Житель разблокирован"]:
        ok(want in events, f"the journal has «{want}»")
    row = next(r for r in log("group=residents&q=Stranger")["table"]["rows"] if r[1] == "Доступ открыт")
    ok(row[4] == "арендатор: проверил диспетчер" and row[5] == "Диспетчер Малика" and "кв. 1" in row[3], f"who, to what, on what grounds, by whom ({row})")
    ok(log("group=failures&q=ghost")["total"] == 6, "search by a login")
    password("nobody", "x", headers={"X-Real-IP": "203.0.113.7", "True-Client-IP": "198.51.100.1"})
    ok(log("q=nobody")["table"]["rows"][0][6] == "203.0.113.7", "the address comes from nginx only")
    call("GET", "/staff/admin/access-log?from=bad", adm, expect=400)
    ok(ADMIN_PASSWORD not in sql("SELECT coalesce(string_agg(l::text, ' '), '') FROM access_log l"), "no passwords in the journal")

    print(f"\n{PASSES} passed, {len(FAILS)} failed")
    for f_ in FAILS:
        print("  ✗", f_)
    sys.exit(1 if FAILS else 0)


if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf-8")
    main()
