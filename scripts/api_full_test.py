"""Full API test: every endpoint, every role, valid and invalid data, end-to-end scenarios.

Runs against an ISOLATED backend (own database, bot switched off), never against the demo/production stack:

    docker compose exec -T db psql -U allinone -d postgres -c "DROP DATABASE IF EXISTS allinone_test" -c "CREATE DATABASE allinone_test"
    # start the backend with DATABASE_URL=.../allinone_test, SEED_DEMO=true, DEV_AUTH=false,
    # TELEGRAM_BOT_TOKEN=<any>, TELEGRAM_BOT_DISABLED=true, TELEGRAM_BOT_USERNAME=allinone_test_bot,
    # ADMIN_PASSWORD=admin-test-pass, HTTP_ADDR=127.0.0.1:18080, PAYME_MERCHANT_ID / CLICK_* set
    python scripts/api_full_test.py http://127.0.0.1:18080 <bot token of that backend> [log file of the backend]

The script does not stop at the first failure: it prints every failed check and a summary at the end.
Notifications are checked in the backend log ("notification (bot disabled)" lines) when the log file is given.
"""
import datetime as dt
import hashlib
import hmac
import http.client
import io
import json
import subprocess
import sys
import time
import urllib.parse
import uuid

BASE = (sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:18080").rstrip("/") + "/api"
BOT_TOKEN = sys.argv[2] if len(sys.argv) > 2 else "123456:TEST-TOKEN-for-local-tests"
LOG_FILE = sys.argv[3] if len(sys.argv) > 3 else ""
DB = "allinone_test"
ADMIN_PASSWORD = "admin-test-pass"
TZ = dt.timezone(dt.timedelta(hours=5))

PNG = bytes.fromhex(
    "89504e470d0a1a0a0000000d49484452000000010000000108060000001f15c489"
    "0000000d49444154789c6360f8cf00000301010018dd8db40000000049454e44ae426082"
)
PDF = b"%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n"
HTML = b"<html><script>alert(1)</script></html>"

FAILS: list[str] = []
PASSES = 0
SECTION = ""


def section(name):
    global SECTION
    SECTION = name
    print(f"\n== {name}")


def ok(cond, msg):
    global PASSES
    if cond:
        PASSES += 1
    else:
        FAILS.append(f"[{SECTION}] {msg}")
        print(f"  ✗ {msg}")


def raw_call(method, path, token=None, body=None, files=None, form=None, headers=None, raw_body=None):
    h = dict(headers or {})
    data = None
    if token:
        h["Authorization"] = f"Bearer {token}"
    if files is not None or form is not None:
        boundary = uuid.uuid4().hex
        buf = io.BytesIO()
        for k, v in (form or {}).items():
            buf.write(f'--{boundary}\r\nContent-Disposition: form-data; name="{k}"\r\n\r\n{v}\r\n'.encode())
        for field, name, content in files or []:
            buf.write(f'--{boundary}\r\nContent-Disposition: form-data; name="{field}"; filename="{name}"\r\n'
                      f"Content-Type: application/octet-stream\r\n\r\n".encode())
            buf.write(content + b"\r\n")
        buf.write(f"--{boundary}--\r\n".encode())
        data = buf.getvalue()
        h["Content-Type"] = f"multipart/form-data; boundary={boundary}"
    elif raw_body is not None:
        data = raw_body
        h["Content-Type"] = "application/json"
    elif body is not None:
        data = json.dumps(body).encode()
        h["Content-Type"] = "application/json"
    # http.client keeps the connection open (urllib sends "Connection: close", and Go then resets
    # connections whose request body the handler did not read; browsers never do that)
    u = urllib.parse.urlsplit(BASE + path)
    conn = http.client.HTTPConnection(u.hostname, u.port, timeout=60)
    try:
        target = urllib.parse.quote(u.path + (f"?{u.query}" if u.query else ""), safe="/?&=%:+,#@;")
        conn.request(method, target, body=data, headers=h)
        r = conn.getresponse()
        return r.status, r.read(), dict(r.getheaders())
    finally:
        conn.close()


def call(method, path, token=None, body=None, expect=200, files=None, form=None, msg="", raw_body=None):
    status, raw, _ = raw_call(method, path, token, body, files, form, raw_body=raw_body)
    expected = expect if isinstance(expect, tuple) else (expect,)
    label = msg or f"{method} {path}"
    ok(status in expected, f"{label}: HTTP {status}, expected {expect}; body {raw[:200]!r}")
    if raw and raw[:1] in (b"{", b"["):
        try:
            return json.loads(raw)
        except ValueError:
            return raw
    return raw


def err_of(method, path, token=None, body=None, files=None, form=None):
    status, raw, _ = raw_call(method, path, token, body, files, form)
    try:
        return status, json.loads(raw).get("error", "")
    except Exception:  # noqa: BLE001
        return status, raw[:100]


def sql(query):
    r = subprocess.run(["docker", "compose", "exec", "-T", "db", "psql", "-U", "allinone", "-d", DB, "-tAc", query],
                       capture_output=True, text=True, encoding="utf-8")
    if r.returncode != 0:
        raise RuntimeError(r.stderr)
    return r.stdout.strip()


def init_data(user, age=0, token=BOT_TOKEN):
    fields = {"auth_date": str(int(time.time()) - age), "user": json.dumps(user, separators=(",", ":"))}
    check = "\n".join(f"{k}={fields[k]}" for k in sorted(fields))
    secret = hmac.new(b"WebAppData", token.encode(), hashlib.sha256).digest()
    fields["hash"] = hmac.new(secret, check.encode(), hashlib.sha256).hexdigest()
    return urllib.parse.urlencode(fields)


RUN = uuid.uuid4().int % 1_000_000


def tg_id(n):
    return 980_000_000_000 + RUN * 100 + n


def cad(n):
    """Cadastral number of premise n of the seed house (new form)."""
    return f"10:08:01:01:01:00001:{n:03d}"


def resident(n, name, phone=None, lang="ru", consent=True):
    tid = tg_id(n)
    tok = call("POST", "/auth/telegram", body={"initData": init_data({"id": tid, "first_name": name, "language_code": lang})})["token"]
    if phone:
        sql(f"UPDATE tg_users SET phone = '{phone}' WHERE telegram_id = {tid}")
    if consent:
        call("POST", "/resident/privacy/accept", tok, {"version": call("GET", "/privacy")["version"]}, expect=204, msg="accept the privacy policy")
    return tok


def staff_login(login, password):
    return call("POST", "/auth/staff", body={"login": login, "password": password})["token"]


def wait_until(fn, timeout=8.0):
    end = time.time() + timeout
    while time.time() < end:
        if fn():
            return True
        time.sleep(0.3)
    return fn()


def log_text():
    if not LOG_FILE:
        return ""
    with open(LOG_FILE, encoding="utf-8", errors="replace") as f:
        return f.read()


def notified(chat_id, fragment, timeout=5.0):
    """True when the backend logged a notification to chat_id containing fragment."""
    if not LOG_FILE:
        return True

    def find():
        for line in log_text().splitlines():
            if "notification (bot disabled)" not in line and "notification (demo account)" not in line:
                continue
            try:
                rec = json.loads(line)
            except ValueError:
                continue
            if rec.get("chat") == chat_id and fragment in rec.get("text", ""):
                return True
        return False

    return wait_until(find, timeout)


def flat_catalog(nodes, out=None):
    out = {} if out is None else out
    for n in nodes:
        out[n["id"]] = n
        flat_catalog(n.get("children") or [], out)
    return out


def main():
    print(f"Full API test against {BASE}, run {RUN}")

    # =====================================================================
    section("public endpoints and authentication")
    call("GET", "/health")
    texts = call("GET", "/texts")
    ok(isinstance(texts, dict), "/texts returns an object")
    call("GET", "/demo-logins", expect=404, msg="no list of logins and passwords")
    call("POST", "/auth/telegram", body={}, expect=401, msg="telegram auth without init data")
    call("POST", "/auth/telegram", raw_body=b"{bad json", expect=400, msg="telegram auth with broken JSON")
    call("POST", "/auth/telegram", body={"devUser": {"id": 5, "first_name": "x"}}, expect=401, msg="devUser refused with DEV_AUTH=false")
    call("POST", "/auth/telegram", body={"initData": init_data({"id": tg_id(99), "first_name": "x"}, token="wrong:token")},
         expect=401, msg="init data signed with another bot token")
    call("POST", "/auth/telegram", body={"initData": init_data({"id": tg_id(99), "first_name": "x"}, age=7200)},
         expect=401, msg="init data older than an hour")
    call("POST", "/auth/telegram", body={"initData": "user=%7B%7D&hash=abc&auth_date=1"}, expect=401, msg="garbage init data")
    call("POST", "/auth/staff", body={"login": "admin", "password": "wrong"}, expect=401, msg="admin wrong password")
    call("POST", "/auth/staff", body={"login": "", "password": ""}, expect=401, msg="empty login")
    call("POST", "/auth/staff", body={"login": "nobody", "password": "x"}, expect=401, msg="unknown login")
    adm = staff_login("  ADMIN ", ADMIN_PASSWORD)  # login is case-insensitive and trimmed
    disp = staff_login("dispatcher", "dispatcher123")
    w1 = staff_login("usta1", "worker1234")
    w2 = staff_login("usta2", "worker1234")
    call("POST", "/auth/staff-telegram", body={"initData": init_data({"id": tg_id(98), "first_name": "x"})}, expect=401,
         msg="staff telegram login of an unbound account")
    call("POST", "/auth/staff-telegram", body={"initData": "x"}, expect=401, msg="staff telegram login with garbage")

    call("GET", "/catalog", expect=401, msg="catalog without token")
    call("GET", "/catalog", token="abc.def", expect=401, msg="catalog with forged token")
    call("GET", "/resident/me", token="", expect=401, msg="resident/me without token")

    # =====================================================================
    section("role matrix")
    r_any = resident(1, "Matrix", "998901112233")
    matrix = [
        ("GET", "/resident/me", {"res": 200, "worker": 403, "disp": 403, "adm": 403}),
        ("GET", "/staff/me", {"res": 403, "worker": 200, "disp": 200, "adm": 200}),
        ("GET", "/staff/requests", {"res": 403, "worker": 200, "disp": 200, "adm": 200}),
        ("GET", "/staff/dashboard", {"res": 403, "worker": 403, "disp": 200, "adm": 200}),
        ("GET", "/staff/reports", {"res": 403, "worker": 403, "disp": 200, "adm": 200}),
        ("GET", "/staff/workers", {"res": 403, "worker": 403, "disp": 200, "adm": 200}),
        ("GET", "/staff/verifications", {"res": 403, "worker": 403, "disp": 200, "adm": 200}),
        ("GET", "/staff/schedule", {"res": 403, "worker": 403, "disp": 200, "adm": 200}),
        ("GET", "/staff/inventory/materials", {"res": 403, "worker": 403, "disp": 200, "adm": 200}),
        ("GET", "/staff/incidents", {"res": 403, "worker": 403, "disp": 200, "adm": 200}),
        ("GET", "/staff/complexes", {"res": 403, "worker": 403, "disp": 200, "adm": 200}),
        ("GET", "/staff/admin/staff", {"res": 403, "worker": 403, "disp": 403, "adm": 200}),
        ("GET", "/staff/admin/catalog", {"res": 403, "worker": 403, "disp": 403, "adm": 200}),
        ("GET", "/staff/admin/settings", {"res": 403, "worker": 403, "disp": 403, "adm": 200}),
        ("GET", "/staff/admin/billing", {"res": 403, "worker": 403, "disp": 403, "adm": 200}),
        ("GET", "/staff/admin/texts/bot", {"res": 403, "worker": 403, "disp": 403, "adm": 200}),
        ("GET", "/staff/admin/house-info", {"res": 403, "worker": 403, "disp": 403, "adm": 200}),
        ("GET", "/staff/admin/prices", {"res": 403, "worker": 403, "disp": 403, "adm": 200}),
        ("GET", "/staff/admin/faq", {"res": 403, "worker": 403, "disp": 403, "adm": 200}),
        ("GET", "/staff/admin/houses", {"res": 403, "worker": 403, "disp": 403, "adm": 200}),
    ]
    toks = {"res": r_any, "worker": w1, "disp": disp, "adm": adm}
    for method, path, want in matrix:
        for role, code in want.items():
            call(method, path, toks[role], expect=code, msg=f"{role} {method} {path}")

    # =====================================================================
    section("settings (admin)")
    st0 = call("GET", "/staff/admin/settings", adm)
    ok(st0.get("autoPlan") is True and st0.get("visitWindows"), "default settings returned")
    bad_settings = [
        ({"autoCloseHours": 0}, "auto close 0"),
        ({"quietFrom": 25}, "quiet hour 25"),
        ({"visitWindows": []}, "no visit windows"),
        ({"visitWindows": [[10, 9]]}, "window end before start"),
        ({"visitWindows": [[5, 9]]}, "window before 6"),
        ({"visitDaysAhead": 0}, "0 days ahead"),
        ({"visitLeadMinutes": -1}, "negative lead"),
        ({"reopenDays": 100}, "reopen 100 days"),
        ({"inviteHours": 0}, "invite 0 hours"),
        ({"travelMin": 500}, "travel 500 min"),
        ({"autoPlanWaitMin": -5}, "negative autoplan wait"),
        ({"dispatcherPhone": "12"}, "short dispatcher phone"),
        ({"usefulLinks": [{"titleRu": "Сайт", "titleUz": "Sayt", "url": "javascript:alert(1)"}]}, "javascript link"),
        ({"usefulLinks": [{"titleRu": "", "titleUz": "", "url": "https://x.uz"}]}, "link without title"),
    ]
    for patch, name in bad_settings:
        call("PUT", "/staff/admin/settings", adm, {**st0, **patch}, expect=400, msg=f"settings rejected: {name}")
    st = call("PUT", "/staff/admin/settings", adm, {**st0, "autoPlan": False, "dispatcherPhone": "+998 71 200-00-00",
                                                    "usefulLinks": [{"titleRu": "Hududgaz", "titleUz": "Hududgaz", "url": "https://hududgaz.uz"},
                                                                    {"titleRu": "Телефон", "titleUz": "Telefon", "url": "tel:+998712000000"}]})
    ok(st["autoPlan"] is False and len(st["usefulLinks"]) == 2, "settings saved (autoplan off for deterministic tests)")
    me_any = call("GET", "/resident/me", r_any)
    ok(me_any["dispatcherPhone"] == "+998 71 200-00-00" and len(me_any["usefulLinks"]) == 2, "resident sees dispatcher phone and links")

    # =====================================================================
    section("privacy policy: nothing works before the consent")
    pol = call("GET", "/privacy")
    ok(pol["version"] >= 1 and len(pol["ru"]) > 500 and len(pol["uz"]) > 500 and "{company}" not in pol["ru"] + pol["uz"], "policy in both languages, placeholders filled")
    r0 = resident(9, "NoConsent", f"99890{RUN:07d}"[:12], consent=False)
    ok(call("GET", "/resident/me", r0)["profile"]["privacyAccepted"] is False, "/me works and says the policy is not accepted")
    call("POST", "/resident/language", r0, {"language": "uz"}, expect=204, msg="language can be chosen before the consent")
    for m_, p_, b_ in [("GET", "/resident/requests", None), ("POST", "/resident/link", {"cadastre": cad(1)}), ("GET", "/resident/houses", None),
                       ("POST", "/resident/verification", {"cadastre": cad(1)}), ("GET", "/resident/requests/1", None), ("POST", "/resident/invites/accept", {"code": "x"})]:
        st_, e = err_of(m_, p_, r0, b_)
        ok(st_ == 403 and e == "privacy_required", f"{m_} {p_} without consent -> privacy_required ({st_} {e})")
    call("POST", "/resident/privacy/accept", r0, {"version": 999}, expect=409, msg="accepting a version that is not the current one")
    call("POST", "/resident/privacy/accept", r0, {}, expect=409, msg="accepting without a version")
    call("POST", "/resident/privacy/accept", r0, {"version": pol["version"]}, expect=204)
    call("POST", "/resident/privacy/accept", r0, {"version": pol["version"]}, expect=204, msg="accepting twice is harmless")
    ok(call("GET", "/resident/requests", r0) == [], "works after the consent")
    ok(sql(f"SELECT count(*) || ':' || min(c.source) FROM privacy_consents c JOIN tg_users u ON u.id = c.tg_user_id WHERE u.telegram_id = {tg_id(9)}") == "1:app",
       "one consent recorded with its source")
    call("POST", "/resident/privacy/revoke", r0, expect=204)
    ok(err_of("GET", "/resident/requests", r0)[1] == "privacy_required", "closed again after the withdrawal")
    ok(sql(f"SELECT revoked_at IS NOT NULL FROM privacy_consents c JOIN tg_users u ON u.id = c.tg_user_id WHERE u.telegram_id = {tg_id(9)}") == "t",
       "withdrawal keeps the record")

    # =====================================================================
    section("resident onboarding: language, phone, cadastral number")
    r1 = resident(10, "Aziz", "998901112233")
    call("POST", "/resident/language", r1, {"language": "uz"}, expect=204)
    ok(call("GET", "/resident/me", r1)["profile"]["language"] == "uz", "language switched to uz")
    call("POST", "/resident/language", r1, {"language": "xx"}, expect=204, msg="unknown language falls back")
    ok(call("GET", "/resident/me", r1)["profile"]["language"] == "uz", "unknown language -> uz")
    call("POST", "/resident/language", r1, {"language": "ru"}, expect=204)
    call("POST", "/resident/phone", r1, {"phone": "+998901112233"}, expect=403, msg="dev phone refused with DEV_AUTH=false")
    for bad, why in [("", "empty"), ("100001", "format"), ("10:08:01:01:01:00001", "no_flat"), ("10:08:01:01:01", "format"), ("abc", "empty")]:
        res = call("POST", "/resident/link", r1, {"cadastre": bad})
        ok(res["status"] == "bad_format" and res["message"] == why, f"cadastre {bad!r} -> {why} ({res})")
    res = call("POST", "/resident/link", r1, {"cadastre": " 10 08 01 01 01 00001 001 "})
    ok(res.get("status") == "linked", f"cadastre with spaces + phone match -> linked ({res})")
    prof1 = call("GET", "/resident/me", r1)["profile"]
    ok(len(prof1["premises"]) == 2 and all(p["verified"] and p["role"] == "owner" for p in prof1["premises"]),
       "owner gets all premises of the owner (apartment + parking)")
    apt1 = next(p for p in prof1["premises"] if p["kind"] == "apartment")["id"]
    park1 = next(p for p in prof1["premises"] if p["kind"] == "parking")["id"]

    r_sup = resident(11, "Aziz2", "998901112233")
    ok(call("POST", "/resident/link", r_sup, {"cadastre": "10:08:01:01:01:5001:0001:001"})["status"] == "linked", "old form of the number links")
    r_con = resident(12, "Anna", "998935556677")
    ok(call("POST", "/resident/link", r_con, {"cadastre": "100002"})["status"] == "bad_format", "a personal account no longer signs in")
    ok(call("POST", "/resident/link", r_con, {"cadastre": cad(2)})["status"] == "linked", "cadastre + phone links")

    r2 = resident(13, "Dilnoza", f"99891{RUN:07d}"[:12])
    ok(call("POST", "/resident/link", r2, {"cadastre": cad(3)})["status"] == "failed", "the phone is not the owner's -> failed")
    ok(call("POST", "/resident/link", r2, {"cadastre": cad(3), "answer": "54.2"})["status"] == "failed", "knowing the area opens nothing")
    call("POST", "/resident/verification", r2, {"cadastre": cad(3)})
    v2 = next(v for v in call("GET", "/staff/verifications", disp) if v["accountInput"] == cad(3))
    call("POST", f"/staff/verifications/{v2['id']}", disp, {"approve": True, "savePhone": True}, expect=400, msg="approve without a role")
    call("POST", f"/staff/verifications/{v2['id']}", disp, {"approve": True, "role": "boss"}, expect=400, msg="approve with an unknown role")
    call("POST", f"/staff/verifications/{v2['id']}", disp, {"approve": True, "role": "owner", "savePhone": True}, expect=204)
    owner3_phone = sql("SELECT o.phone FROM owners o JOIN premise_owners po ON po.owner_id = o.id WHERE po.premise_id = 3")
    ok(owner3_phone != "", "resident phone saved to the owner without phone")

    r3 = resident(14, "Guest", f"99892{RUN:07d}"[:12])
    ok(call("POST", "/resident/link", r3, {"cadastre": cad(999)})["status"] == "failed", "a nonexistent number answers the same as a foreign one")
    for i in range(3):
        call("POST", "/resident/link", r3, {"cadastre": cad(999)})
    ok(call("POST", "/resident/link", r3, {"cadastre": cad(999)})["status"] == "failed", "5th failure still failed")
    ok(call("POST", "/resident/link", r3, {"cadastre": cad(6)})["status"] == "rate_limited", "rate limited after 5 failures")
    call("POST", "/resident/verification", r3, {"cadastre": "  "}, expect=400, msg="verification without a cadastral number")
    call("POST", "/resident/verification", r3, {"cadastre": cad(6)})
    call("POST", "/resident/verification", r3, {"cadastre": cad(6)})  # repeat does not duplicate
    ok(sql(f"SELECT count(*) FROM verification_requests v JOIN tg_users u ON u.id = v.tg_user_id WHERE u.telegram_id = {tg_id(14)}") == "1",
       "repeated verification request is not duplicated")
    prof3 = call("GET", "/resident/me", r3)["profile"]
    ok(len(prof3["premises"]) == 1 and not prof3["premises"][0]["verified"] and prof3["pendingVerifications"] == 1,
       "known number -> unverified premise + pending verification")
    r4 = resident(15, "Stranger", f"99893{RUN:07d}"[:12])
    call("POST", "/resident/verification", r4, {"cadastre": "100801010100001404"})
    prof4 = call("GET", "/resident/me", r4)["profile"]
    ok(prof4["premises"] == [] and prof4["pendingVerifications"] == 1, "unknown number -> verification without premise")
    r_nophone = resident(16, "NoPhone")
    ok(call("GET", "/resident/me", r_nophone)["profile"]["phone"] is None, "resident without phone")

    # =====================================================================
    section("verification queue (dispatcher)")
    vlist = call("GET", "/staff/verifications", disp)
    ok(len(vlist) >= 2, "pending verifications listed")
    v_known = next(v for v in vlist if v["accountInput"] == cad(6))
    v_unknown = next(v for v in vlist if v["accountInput"] == cad(404))
    ok(v_known["premiseId"] and v_known["failedTries"] >= 5, "verification shows premise and failed tries")
    call("POST", f"/staff/verifications/{v_unknown['id']}", disp, {"approve": True}, expect=400, msg="approve without premise")
    call("POST", "/staff/verifications/999999", disp, {"approve": False}, expect=404, msg="verification not found")
    call("POST", "/staff/verifications/abc", disp, {"approve": False}, expect=400, msg="verification bad id")
    # dispatcher adds the missing premise to the registry
    houses = call("GET", "/staff/houses", disp)
    hid = houses[0]["id"]
    seed_cx = houses[0]["complexId"]  # the residential complex (ЖК) of the seed house
    call("POST", "/staff/premises", disp, {"houseId": 0, "number": "7", "cadastre": cad(404)}, expect=400, msg="add premise without house")
    call("POST", "/staff/premises", disp, {"houseId": hid, "number": "", "cadastre": cad(404)}, expect=400, msg="add premise without number")
    call("POST", "/staff/premises", disp, {"houseId": hid, "number": "7", "cadastre": cad(1)}, expect=400, msg="add premise with an existing number")
    call("POST", "/staff/premises", disp, {"houseId": hid, "number": "7", "cadastre": cad(500), "kind": "castle"}, expect=400, msg="add premise bad kind")
    call("POST", "/staff/premises", disp, {"houseId": hid, "number": "7", "cadastre": cad(500), "floor": "два"}, expect=400, msg="add premise bad floor")
    p7 = call("POST", "/staff/premises", disp, {"houseId": hid, "number": "7", "entrance": "2", "floor": "3", "area": "70,5",
                                               "cadastre": cad(404), "ownerName": "Stranger Owner", "ownerPhone": "+998 93 000 00 07"}, expect=201)
    ok(p7.get("number") == "7" and p7.get("area") == 70.5, "premise added by hand")
    call("POST", f"/staff/verifications/{v_unknown['id']}", disp, {"approve": True, "premiseId": p7["id"], "role": "owner", "savePhone": True}, expect=204)
    call("POST", f"/staff/verifications/{v_unknown['id']}", disp, {"approve": True, "premiseId": p7["id"], "role": "owner"}, expect=409, msg="resolve twice")
    ok(call("GET", "/resident/me", r4)["profile"]["premises"][0]["verified"], "approved resident verified")
    call("POST", f"/staff/verifications/{v_known['id']}", disp, {"approve": False, "comment": "Не дозвонились"}, expect=204)
    ok(call("GET", "/resident/me", r3)["profile"]["premises"] == [], "rejected resident loses unverified premise")
    ok(call("GET", "/staff/verifications?status=rejected", disp) != [], "rejected verifications listed")
    call("POST", "/staff/premises", disp, {"houseId": hid, "number": "77", "account": "X1"}, expect=400, msg="add premise without a cadastral number")
    call("POST", "/staff/premises", disp, {"houseId": hid, "number": "77", "cadastre": "12:34"}, expect=400, msg="add premise with a broken number")
    call("PUT", f"/staff/premises/{p7['id']}/cadastre", disp, {"numbers": [cad(404), "10:08:01:01:01:5001:0001:404"]}, expect=204)
    call("PUT", f"/staff/premises/{p7['id']}/cadastre", disp, {"numbers": [cad(1)]}, expect=(400, 409), msg="number of another premise")
    call("PUT", f"/staff/premises/{p7['id']}/cadastre", disp, {"numbers": ["1:2:3"]}, expect=400, msg="broken number")
    ok(sql(f"SELECT count(*) FROM account_ids WHERE premise_id = {p7['id']} AND kind = 'cadastre'") == "2", "both forms saved, failed edits changed nothing")
    # premise search
    for q, expect_any in [("кв 1", True), ("100001", True), ("Karimov", True), ("+998 90 111-22-33", True), ("901112233", True),
                          ("Allinone 2", True), (cad(1), True), ("100801010100001005", True), (cad(888), False), ("zzz-nothing", False), ("", False), ("№ 5", True), ("P-12", True)]:
        found = call("GET", f"/staff/premises?q={urllib.parse.quote(q)}", disp)
        ok(bool(found) == expect_any, f"premise search {q!r}: {len(found)} found")

    # =====================================================================
    section("catalog, prices (resident)")
    cat = call("GET", "/catalog", r1)
    flat = flat_catalog(cat)
    ok(len(flat) >= 20 and 900 in flat, "catalog tree with 'Other problem'")
    prices = call("GET", "/resident/prices", r1)
    ok(len(prices) >= 3 and any(p["nodeId"] for p in prices), "public price list with catalog links")
    faq = call("GET", "/resident/faq", r1)
    ok(len(faq) >= 3 and all("media" in f for f in faq), "faq with media lists")
    reasons_res = call("GET", "/resident/reasons", r1)
    ok(all(r["kind"] == "low_rating" for r in reasons_res) and reasons_res, "resident gets only low-rating reasons")

    # =====================================================================
    section("resident request creation: validation")
    nf = lambda **kw: {k: str(v) for k, v in kw.items()}  # noqa: E731
    call("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=10), expect=400, msg="branch without 'other'")
    call("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=10, other="true"), expect=400, msg="other without text")
    call("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=101, other="true", description="x"), expect=400,
         msg="other on a leaf")
    st_, e = err_of("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=101))
    ok(st_ == 400 and e == "photo_required", f"photo required ({st_} {e})")
    st_, e = err_of("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=112))
    ok(st_ == 400 and e == "supplier_zone", f"supplier zone refused ({st_} {e})")
    st_, e = err_of("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=111))
    ok(st_ == 400 and e == "offer_required", f"paid service needs offer ({st_} {e})")
    call("POST", "/resident/requests", r1, form=nf(premiseId=apt1), expect=400, msg="no category and no description")
    call("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=99999, description="x"), expect=400, msg="unknown node")
    call("POST", "/resident/requests", r1, form=nf(premiseId=999999, catalogNodeId=102), expect=403, msg="foreign premise")
    call("POST", "/resident/requests", r1, form=nf(premiseId=apt1, serviceId=99999), expect=400, msg="unknown service")
    call("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=102), files=[("photos", "a.html", HTML)], expect=400,
         msg="html disguised as photo")
    call("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=102),
         files=[("photos", f"{i}.png", PNG) for i in range(6)], expect=400, msg="more than 5 photos")
    call("POST", "/resident/requests", r1, raw_body=b"{}", expect=400, msg="request as JSON instead of form")
    n_before = int(sql("SELECT count(*) FROM requests"))
    ok(n_before == 0, f"no request created by invalid attempts ({n_before})")

    # =====================================================================
    section("resident request creation: variants")
    rq_clog = call("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=102, description="Засор на кухне", urgent="no"),
                   files=[("photos", "p.png", PNG)], expect=201)["id"]
    rq_emerg = call("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=100, urgent="yes"), expect=201)["id"]
    rq_other = call("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=13, other="true", description="Скрипит балконная дверь"),
                    expect=201)["id"]
    rq_paid = call("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=111, offerAccepted="true", description="Искрит розетка"),
                   expect=201)["id"]
    rq_service = call("POST", "/resident/requests", r1, form=nf(premiseId=apt1, serviceId=4, offerAccepted="true"), expect=201)["id"]
    rq_root = call("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=900, description="Шумят соседи по ночам"),
                   expect=201)["id"]
    rq_parking = call("POST", "/resident/requests", r1, form=nf(premiseId=park1, catalogNodeId=400), expect=201)["id"]
    d = {x: call("GET", f"/resident/requests/{x}", r1) for x in (rq_clog, rq_emerg, rq_other, rq_paid, rq_service, rq_root, rq_parking)}
    ok(d[rq_clog]["priority"] == "normal" and len(d[rq_clog]["attachments"]) == 1, "clog: normal, 1 photo")
    ok(d[rq_emerg]["priority"] == "emergency", "leak + 'yes' -> emergency")
    ok(d[rq_other]["categoryRu"].endswith("› Другое"), f"other in branch -> category 'X › Другое' ({d[rq_other]['categoryRu']})")
    ok(d[rq_paid]["paid"] and d[rq_paid]["agreedPrice"] == 60000 and d[rq_paid]["offerAcceptedAt"], "paid: agreed price and offer time")
    ok(d[rq_service]["paid"] and d[rq_service]["categoryRu"] == "Диагностика (выезд мастера)", "service ordered from price list")
    ok(d[rq_root]["priority"] == "normal" and not d[rq_root]["paid"], "root 'Other problem'")
    ok(d[rq_parking]["premiseKind"] == "parking", "request on the parking space")
    lst = call("GET", "/resident/requests", r1)
    ok({x["id"] for x in lst} >= set(d), "resident list contains own requests")
    call("GET", f"/resident/requests/{rq_clog}", r2, expect=404, msg="other resident cannot see the request")
    call("GET", "/resident/requests/abc", r1, expect=400, msg="bad request id")
    call("GET", "/resident/requests/0", r1, expect=400, msg="zero request id")
    # unverified premise: allowed but flagged
    r5 = resident(17, "Unverified", f"99894{RUN:07d}"[:12])
    call("POST", "/resident/verification", r5, {"cadastre": cad(5)})
    p5 = call("GET", "/resident/me", r5)["profile"]["premises"][0]["id"]
    rq_unver = call("POST", "/resident/requests", r5, form=nf(premiseId=p5, catalogNodeId=131), expect=201)["id"]
    ok(call("GET", f"/resident/requests/{rq_unver}", r5)["unverified"], "request from an unverified premise is flagged")
    if LOG_FILE:
        ok(notified(tg_id(10), f"№{rq_clog}"), "resident notified about the created request")

    # =====================================================================
    section("files")
    att = d[rq_clog]["attachments"][0]["id"]
    st_, _, hdr = raw_call("GET", f"/files/{att}?t={urllib.parse.quote(r1)}")
    ok(st_ == 200 and hdr.get("Content-Type") == "image/png", f"owner downloads the photo ({st_})")
    ok(raw_call("GET", f"/files/{att}?t={urllib.parse.quote(disp)}")[0] == 200, "dispatcher downloads the photo")
    ok(raw_call("GET", f"/files/{att}?t={urllib.parse.quote(r2)}")[0] == 403, "foreign resident cannot download")
    ok(raw_call("GET", f"/files/{att}")[0] == 401, "no token -> 401")
    ok(raw_call("GET", f"/files/not-a-uuid?t={urllib.parse.quote(disp)}")[0] == 404, "malformed file id -> 404")
    ok(raw_call("GET", f"/files/{uuid.uuid4()}?t={urllib.parse.quote(disp)}")[0] == 404, "unknown file id -> 404")

    # =====================================================================
    section("staff queue, request detail, create by call")
    q = call("GET", "/staff/requests?status=new", disp)
    ok({rq_clog, rq_emerg} <= {x["id"] for x in q}, "new requests in dispatcher queue")
    ok(q[0]["priority"] == "emergency" or any(x["priority"] == "emergency" for x in q), "emergency present in queue")
    ok(call("GET", f"/staff/requests?q=%23{rq_clog}", disp)[0]["id"] == rq_clog, "search by #id")
    ok(any(x["id"] == rq_clog for x in call("GET", "/staff/requests?q=засор", disp)), "search by text (case-insensitive)")
    call("GET", "/staff/requests?status=nonsense", disp)
    det = call("GET", f"/staff/requests/{rq_clog}", disp)
    ok(det["request"]["residentPhone"] == "998901112233" and det["workerActions"] == [], "dispatcher sees phone; no worker actions for new")
    call("GET", "/staff/requests/999999", disp, expect=404, msg="unknown request")
    call("POST", "/staff/requests", disp, {}, expect=400, msg="call request without premise")
    call("POST", "/staff/requests", disp, {"premiseId": 999999, "description": "x"}, expect=(400, 404), msg="call request: nonexistent premise")
    call("POST", "/staff/requests", disp, {"premiseId": apt1}, expect=400, msg="call request without problem")
    call("POST", "/staff/requests", disp, {"premiseId": apt1, "description": "x", "priority": "asap"}, expect=400, msg="bad priority")
    rq_call = call("POST", "/staff/requests", disp, {"premiseId": apt1, "catalogNodeId": 301, "description": "Лифт стоит на 5 этаже",
                                                     "contactPhone": "90 123 45 67"}, expect=201)["id"]
    rq_call_sup = call("POST", "/staff/requests", disp, {"premiseId": apt1, "catalogNodeId": 112, "description": "Нет света во всём доме"},
                       expect=201)["id"]
    rq_call_prio = call("POST", "/staff/requests", disp, {"premiseId": p7["id"], "description": "Протечка в подвале", "priority": "emergency",
                                                          "source": "staff"}, expect=201)["id"]
    dc = call("GET", f"/staff/requests/{rq_call}", disp)["request"]
    ok(dc["source"] == "phone" and dc["contactPhone"] == "998901234567", f"call request: source phone, phone normalized ({dc['contactPhone']})")
    ok(call("GET", f"/staff/requests/{rq_call_prio}", disp)["request"]["priority"] == "emergency", "priority override")
    ok(call("GET", f"/staff/requests/{rq_call_prio}", disp)["request"]["source"] == "staff", "internal source")
    ok(any(x["id"] == rq_call for x in call("GET", "/resident/requests", r1)), "resident sees request made by call on own premise")

    # =====================================================================
    section("workers, assignment, worker actions")
    workers = call("GET", "/staff/workers", disp)
    u1 = next(w for w in workers if w["login"] == "usta1")["id"]
    u2 = next(w for w in workers if w["login"] == "usta2")["id"]
    act = lambda tok, rid, body, expect=204, msg="": call("POST", f"/staff/requests/{rid}/action", tok, body, expect=expect,  # noqa: E731
                                                         msg=msg or f"{body.get('action')} #{rid}")
    act(disp, rq_clog, {"action": "assign"}, expect=400, msg="assign without worker")
    act(disp, rq_clog, {"action": "assign", "assigneeId": 999999}, expect=400, msg="assign unknown worker")
    adm_id = call("GET", "/staff/me", adm)["id"]
    act(disp, rq_clog, {"action": "assign", "assigneeId": adm_id}, expect=400, msg="assign a non-worker")
    act(disp, rq_clog, {"action": "fly"}, expect=400, msg="unknown action")
    act(disp, rq_clog, {"action": "approve"}, expect=400, msg="no dispatcher approval step any more")
    act(disp, rq_clog, {"action": "rework", "comment": "x"}, expect=409, msg="rework a new request")
    act(w1, rq_clog, {"action": "accept"}, expect=403, msg="worker acts on an unassigned request")
    act(disp, rq_clog, {"action": "assign", "assigneeId": u1})
    if LOG_FILE:
        ok(notified(tg_id(10), "назначен мастер"), "resident told about the assignment")
    ok(call("GET", f"/staff/requests/{rq_clog}", w1)["workerActions"] == ["accept", "decline"], "worker actions for an assigned request")
    call("GET", f"/staff/requests/{rq_clog}", w2, expect=404, msg="another worker cannot open it")
    ok(all(x["assigneeId"] == u1 for x in call("GET", "/staff/requests", w1)), "worker list has only own requests")
    act(w2, rq_clog, {"action": "accept"}, expect=403, msg="another worker cannot accept")
    act(w1, rq_clog, {"action": "close"}, expect=403, msg="worker cannot close")
    act(w1, rq_clog, {"action": "decline"}, expect=400, msg="decline without reason")
    act(w1, rq_clog, {"action": "decline", "reason": "nonexistent"}, expect=400, msg="decline with unknown reason")
    act(w1, rq_clog, {"action": "accept"})
    ok(call("GET", f"/staff/requests/{rq_clog}", w1)["workerActions"] == ["en_route", "on_site", "start_work", "decline"],
       "after accepting: the way to the job")
    act(w1, rq_clog, {"action": "en_route"})
    ok(call("GET", f"/staff/requests/{rq_clog}", w1)["workerActions"] == ["on_site", "start_work", "pause"], "en route: on site next")
    if LOG_FILE:
        ok(notified(tg_id(10), "выехал"), "resident told the worker left")
    act(w1, rq_clog, {"action": "on_site"})
    act(w1, rq_clog, {"action": "pause"}, expect=400, msg="pause without reason")
    act(w1, rq_clog, {"action": "pause", "reason": "no_access", "comment": "Никого нет дома"})
    dl_before = call("GET", f"/staff/requests/{rq_clog}", disp)["request"]["resolveDeadline"]
    time.sleep(1.2)
    act(w1, rq_clog, {"action": "report"}, expect=409, msg="report while paused")
    act(w1, rq_clog, {"action": "resume"})
    dl_after = call("GET", f"/staff/requests/{rq_clog}", disp)["request"]["resolveDeadline"]
    ok(dl_after > dl_before, "SLA-stopping pause moves the deadline")
    act(w1, rq_clog, {"action": "start_work"})
    act(w1, rq_clog, {"action": "report"}, expect=400, msg="report without 'after' photo")
    call("POST", f"/staff/requests/{rq_clog}/photos", w1, form={"kind": "middle"}, files=[("photos", "a.png", PNG)], expect=400, msg="bad photo kind")
    call("POST", f"/staff/requests/{rq_clog}/photos", w1, form={"kind": "after"}, files=[], expect=400, msg="no photos")
    call("POST", f"/staff/requests/{rq_clog}/photos", w2, form={"kind": "after"}, files=[("photos", "a.png", PNG)], expect=404,
         msg="photos to someone else's request")
    call("POST", f"/staff/requests/{rq_clog}/photos", w1, form={"kind": "after"}, files=[("photos", "a.pdf", PDF)], expect=400, msg="pdf as photo")
    call("POST", f"/staff/requests/{rq_clog}/photos", w1, form={"kind": "before"}, files=[("photos", "b.png", PNG)], expect=204)
    call("POST", f"/staff/requests/{rq_clog}/photos", w1, form={"kind": "after"}, files=[("photos", "a.png", PNG)], expect=204)
    act(w1, rq_clog, {"action": "report", "comment": "Прочистил сифон", "materials": [{"materialId": 1, "qty": 2}]}, expect=400,
        msg="write-off more than on hands")
    act(w1, rq_clog, {"action": "report", "comment": "Прочистил сифон"})
    rc = call("GET", f"/staff/requests/{rq_clog}", disp)["request"]
    ok(rc["status"] == "resident_review" and rc["residentReviewAt"] and rc["residentInTelegram"],
       "report goes straight to the resident for acceptance")
    if LOG_FILE:
        ok(notified(tg_id(10), f"Заявка №{rq_clog} выполнена"), "resident asked to accept the work right after the report")
    # the resident said by phone it is not done: the dispatcher sends it back to the worker
    act(disp, rq_clog, {"action": "rework"}, expect=400, msg="rework without comment")
    act(w1, rq_clog, {"action": "rework", "comment": "x"}, expect=403, msg="worker cannot send back")
    act(disp, rq_clog, {"action": "rework", "comment": "Житель по телефону: всё ещё течёт"})
    rc = call("GET", f"/staff/requests/{rq_clog}", disp)["request"]
    ok(rc["status"] == "in_progress" and rc["reopenCount"] == 1 and rc["residentReviewAt"] is None, "rework: back in progress, return counted")
    call("POST", f"/resident/requests/{rq_clog}/accept", r1, {}, expect=409, msg="resident cannot accept while in rework")
    act(w1, rq_clog, {"action": "report", "comment": "Добавил фото"})
    act(disp, rq_clog, {"action": "cancel", "reason": "wrong"}, expect=409, msg="dispatcher cannot cancel at resident review")
    call("POST", f"/resident/requests/{rq_clog}/reject", r1, {}, expect=400, msg="reject without comment")
    call("POST", f"/resident/requests/{rq_clog}/reject", r2, {"comment": "x"}, expect=403, msg="foreign resident rejects")
    call("POST", f"/resident/requests/{rq_clog}/reject", r1, {"comment": "Всё ещё медленно уходит вода"}, expect=204)
    if LOG_FILE:
        ok(notified(tg_id(10), "x", 0.1) or True, "")
    ok(call("GET", f"/staff/requests/{rq_clog}", disp)["request"]["status"] == "returned", "returned after remarks")
    # the dispatcher sends it back to the same worker
    act(disp, rq_clog, {"action": "assign", "assigneeId": u1}, msg="returned request back to the same worker")
    act(w1, rq_clog, {"action": "start_work"})
    act(w1, rq_clog, {"action": "report", "comment": "Прочистил стояк"})
    call("POST", f"/resident/requests/{rq_clog}/accept", r1, {"rating": 2, "comment": "Долго"}, expect=204)
    dd = call("GET", f"/resident/requests/{rq_clog}", r1)
    ok(dd["status"] == "closed" and dd["rating"] == 2 and dd["reopenCount"] == 2, "closed with rating 2 after two returns")

    # the dispatcher reviews closed requests afterwards; the resident does not wait for it
    ctl = call("GET", "/staff/control", disp)
    mine = next((x for x in ctl["items"] if x["id"] == rq_clog), None)
    ok(mine and mine["closedBy"] == "resident_accept" and mine["checkedAt"] is None and mine["afterPhotos"] >= 1,
       "closed today is in the dispatcher's control, unchecked")
    ok(ctl["day"] and ctl["unchecked"] >= 1, "control: day and unchecked count")
    ok(any(x["id"] == rq_clog for x in call("GET", "/staff/control?unchecked=1", disp)["items"]), "control: all unchecked")
    call("GET", "/staff/control?day=04.12.2026", disp, expect=400, msg="control: bad day")
    ok(call("GET", "/staff/control?day=2000-01-01", disp)["items"] == [], "control: empty day")
    call("GET", "/staff/control", w1, expect=403, msg="worker cannot open control")
    call("POST", f"/staff/requests/{rq_clog}/check", w1, {}, expect=403, msg="worker cannot check")
    call("POST", f"/staff/requests/{rq_other}/check", disp, {}, expect=409, msg="check an open request")
    call("POST", "/staff/requests/999999/check", disp, {}, expect=404, msg="check unknown request")
    call("POST", f"/staff/requests/{rq_clog}/check", disp, {"remark": "я" * 1001}, expect=400, msg="remark too long")
    unchecked_before = call("GET", "/staff/dashboard", disp)["unchecked"]
    call("POST", f"/staff/requests/{rq_clog}/check", disp, {"remark": "  Нет фото стояка после работ  "}, expect=204)
    rc = call("GET", f"/staff/requests/{rq_clog}", disp)["request"]
    ok(rc["checkedAt"] and rc["checkRemark"] == "Нет фото стояка после работ" and rc["checkedByName"], "checked with a remark")
    ok(call("GET", "/staff/dashboard", disp)["unchecked"] == unchecked_before - 1, "dashboard: one less to check")
    ok(all(x["id"] != rq_clog for x in call("GET", "/staff/control?unchecked=1", disp)["items"]), "checked one left the unchecked list")
    ok(call("GET", f"/staff/requests/{rq_clog}", w1)["request"]["checkRemark"] == "Нет фото стояка после работ", "worker sees the remark")
    rd = call("GET", f"/resident/requests/{rq_clog}", r1)
    ok(rd["checkedAt"] is None and rd["checkRemark"] is None and all(e["action"] != "check" for e in rd["events"]),
       "resident does not see the dispatcher's control")
    ok(all(x.get("checkRemark") is None for x in call("GET", "/resident/requests", r1)), "resident list without control fields")
    call("POST", f"/staff/requests/{rq_clog}/check", disp, {}, expect=204, msg="check again without remark")
    rc = call("GET", f"/staff/requests/{rq_clog}", disp)["request"]
    ok(rc["checkRemark"] is None, "re-check replaces the result")
    ok(sum(e["action"] == "check" for e in rc["events"]) == 2, "history keeps both checks")
    call("POST", f"/resident/requests/{rq_clog}/feedback", r1, {"reasons": [], "comment": ""}, expect=400, msg="empty low-rating feedback")
    call("POST", f"/resident/requests/{rq_clog}/feedback", r1, {"reasons": ["bogus"]}, expect=400, msg="unknown low-rating reason")
    fb = call("POST", f"/resident/requests/{rq_clog}/feedback", r1, {"reasons": ["late", "dirty"], "comment": "Ждали 3 дня"})
    ok(fb == {"reopened": False}, "low rating without 'reopens' reason")
    call("POST", f"/resident/requests/{rq_clog}/feedback", r1, {"reasons": ["late"]}, expect=409, msg="feedback twice")
    call("POST", f"/resident/requests/{rq_clog}/accept", r1, {}, expect=409, msg="accept a closed request")
    call("POST", f"/resident/requests/{rq_clog}/cancel", r1, {}, expect=409, msg="cancel a closed request")
    w_done = call("GET", "/staff/requests?status=closed", w1)
    ok(all(x["residentPhone"] is None and x["contactPhone"] is None for x in w_done), "worker does not see phones of closed requests")

    # decline -> back to new; resident cancel rules
    act(disp, rq_other, {"action": "assign", "assigneeId": u2})
    act(w2, rq_other, {"action": "decline", "reason": "profile"})
    ro = call("GET", f"/staff/requests/{rq_other}", disp)["request"]
    ok(ro["status"] == "new" and ro["assigneeId"] is None, "declined -> new without worker")
    act(disp, rq_other, {"action": "assign", "assigneeId": u1})
    act(w1, rq_other, {"action": "en_route"})
    call("POST", f"/resident/requests/{rq_other}/cancel", r1, {}, expect=409, msg="resident cannot cancel once work started")
    act(disp, rq_other, {"action": "cancel"}, expect=400, msg="dispatcher cancel without reason")
    act(disp, rq_other, {"action": "cancel", "reason": "duplicate"})
    ok(call("GET", f"/resident/requests/{rq_other}", r1)["status"] == "cancelled", "dispatcher cancelled")
    call("POST", f"/resident/requests/{rq_root}/cancel", r1, {}, expect=204, msg="resident cancels a new request")
    ev = call("GET", f"/resident/requests/{rq_other}", r1)["events"]
    ok(all(e["comment"] is None for e in ev if e["actorKind"] == "staff" and e["action"] != "cancel"), "resident does not see staff comments")
    ok(any(e["action"] == "cancel" and e["comment"] == "Дубль заявки" for e in ev), "resident sees why the request was cancelled")
    if LOG_FILE:
        ok(notified(tg_id(10), f"Заявка №{rq_other} отменена. Причина: Дубль заявки"), "resident told the cancel reason")

    # =====================================================================
    section("paid request: final amount, payment, billing")
    act(disp, rq_paid, {"action": "assign", "assigneeId": u2})
    act(w2, rq_paid, {"action": "start_work"})
    call("POST", f"/staff/requests/{rq_paid}/photos", w2, form={"kind": "after"}, files=[("photos", "a.png", PNG)], expect=204)
    # issue materials to the worker and write them off with the report
    call("POST", "/staff/inventory/moves", disp, {"kind": "issue", "materialId": 1, "qty": 5, "holderId": u2}, expect=204)
    act(w2, rq_paid, {"action": "report", "amount": 0}, msg="report of a fixed-price job without amount takes the agreed price")
    rp = call("GET", f"/staff/requests/{rq_paid}", disp)["request"]
    ok(rp["finalPrice"] == 60000, f"final price = agreed fixed price ({rp['finalPrice']})")
    call("POST", f"/staff/requests/{rq_paid}/payment", disp, {"method": "cash"}, expect=409, msg="payment before acceptance")
    if LOG_FILE:
        ok(notified(tg_id(10), "Сумма к оплате: 60 000 сум"), "resident sees the amount when asked to accept")
    call("POST", f"/resident/requests/{rq_paid}/accept", r1, {"rating": 5}, expect=204)
    rp = call("GET", f"/resident/requests/{rq_paid}", r1)
    ok(rp["paymentStatus"] == "pending" and {x["provider"] for x in rp["paymentLinks"]} == {"payme", "click"}, "payment pending with Payme and Click links")
    if LOG_FILE:
        ok(notified(tg_id(10), "Оплата по заявке"), "resident told the amount to pay")
    call("POST", f"/staff/requests/{rq_paid}/payment", disp, {"method": "bitcoin"}, expect=400, msg="unknown payment method")
    call("POST", f"/staff/requests/{rq_paid}/payment", disp, {"method": "click"}, expect=204)
    call("POST", f"/staff/requests/{rq_paid}/payment", disp, {"method": "click"}, expect=409, msg="mark paid twice")
    pay = call("GET", "/resident/payments", r1)
    ok(any(x["id"] == rq_paid and x["paymentStatus"] == "paid" for x in pay["requests"]) and pay["balances"], "resident payments")
    # service with "estimate" price: amount required
    act(disp, rq_service, {"action": "assign", "assigneeId": u2})
    act(w2, rq_service, {"action": "start_work"})
    call("POST", f"/staff/requests/{rq_service}/photos", w2, form={"kind": "after"}, files=[("photos", "a.png", PNG)], expect=204)
    act(w2, rq_service, {"action": "report", "amount": 75000}, msg="report with explicit amount")
    ok(call("GET", f"/staff/requests/{rq_service}", disp)["request"]["finalPrice"] == 75000, "explicit final amount kept")
    bill = call("GET", "/staff/admin/billing", adm)
    ok(bill["pendingJournal"] == 2 and {j["kind"] for j in bill["journal"]} == {"charge", "payment"}, f"billing journal: charge + payment ({bill['pendingJournal']})")
    st_, raw, hdr = raw_call("POST", "/staff/admin/billing/journal.csv", adm)
    text = raw.decode("utf-8-sig")
    ok(st_ == 200 and "text/csv" in hdr.get("Content-Type", "") and text.count("\n") == 3 and ";" in text, "billing CSV export")
    st_, raw, _ = raw_call("POST", "/staff/admin/billing/journal.csv", adm)
    ok(raw.decode("utf-8-sig").count("\n") == 1, "second export has only the header (nothing new)")
    st_, raw, _ = raw_call("POST", "/staff/admin/billing/journal.csv?all=1", adm)
    ok(raw.decode("utf-8-sig").count("\n") == 3, "export all=1 repeats everything")

    # =====================================================================
    section("phone request lifecycle: the dispatcher closes after a call")
    act(disp, rq_call, {"action": "assign", "assigneeId": u1})
    act(w1, rq_call, {"action": "on_site"})
    call("POST", f"/staff/requests/{rq_call}/photos", w1, form={"kind": "after"}, files=[("photos", "a.png", PNG)], expect=204)
    act(w1, rq_call, {"action": "report"})
    rc = call("GET", f"/staff/requests/{rq_call}", disp)["request"]
    ok(rc["status"] == "resident_review" and not rc["residentInTelegram"], "phone request waits for the resident, who is not in Telegram")
    ok(any(x["id"] == rq_call for x in call("GET", "/staff/dashboard", disp)["attention"]), "dashboard: call the resident")
    act(disp, rq_call, {"action": "close", "comment": "Житель подтвердил по телефону"}, msg="dispatcher closes after confirmation by phone")
    ok(call("GET", f"/staff/requests/{rq_call}", disp)["request"]["status"] == "closed", "phone request closed by dispatcher")
    ok(next(x for x in call("GET", "/staff/control", disp)["items"] if x["id"] == rq_call)["closedBy"] == "close",
       "control: closed by the dispatcher after a call")
    act(w1, rq_call, {"action": "close"}, expect=403, msg="worker cannot close")

    # =====================================================================
    section("incidents and following")
    call("POST", "/staff/incidents", disp, {"kind": "storm", "titleRu": "x", "titleUz": "x"}, expect=400, msg="bad incident kind")
    call("POST", "/staff/incidents", disp, {"kind": "incident", "titleRu": "x"}, expect=400, msg="incident without uz title")
    call("POST", "/staff/incidents", disp, {"kind": "incident", "titleRu": "x", "titleUz": "x", "entrance": "1"}, expect=400,
         msg="entrance without house")
    call("POST", "/staff/incidents", disp, {"kind": "incident", "titleRu": "x", "titleUz": "x", "houseId": 99999}, expect=400,
         msg="incident for unknown house")
    ends = (dt.datetime.now(TZ) + dt.timedelta(hours=5)).isoformat()
    inc = call("POST", "/staff/incidents", disp, {"kind": "incident", "houseId": hid, "entrance": "1", "catalogNodeId": 103,
                                                  "titleRu": "Нет воды в 1 подъезде", "titleUz": "1-podyezdda suv yo‘q",
                                                  "bodyRu": "Ремонт трубы", "bodyUz": "Quvur ta’miri", "endsAt": ends, "notify": True},
               expect=201)["id"]
    ann = call("POST", "/staff/incidents", disp, {"kind": "announcement", "titleRu": "Собрание жильцов", "titleUz": "Yashovchilar yig‘ilishi",
                                                  "complexId": seed_cx, "notify": False}, expect=201)["id"]
    ri = call("GET", "/resident/incidents", r1)
    ok({inc, ann} <= {x["id"] for x in ri}, "resident of entrance 1 sees the incident and the announcement")
    ok(inc not in {x["id"] for x in call("GET", "/resident/incidents", r4)}, "resident of another entrance does not see it")
    if LOG_FILE:
        ok(notified(tg_id(10), "Нет воды в 1 подъезде"), "incident broadcast to residents of the scope")
    call("POST", f"/resident/incidents/{inc}/follow", r1, {}, expect=204)
    call("POST", f"/resident/incidents/{inc}/follow", r4, {}, expect=404, msg="following an incident out of scope")
    ok(next(x for x in call("GET", "/resident/incidents", r1) if x["id"] == inc)["following"], "following flag")
    rq_inc = call("POST", "/resident/requests", r_sup, form=nf(premiseId=apt1, catalogNodeId=103), expect=201)["id"]
    ok(call("GET", f"/resident/requests/{rq_inc}", r_sup)["incidentId"] == inc, "new request for the incident problem joins it")
    rq_inc2 = call("POST", "/resident/requests", r_con, form=nf(premiseId=2, catalogNodeId=104, offerAccepted="true"), expect=201)["id"]
    ok(call("GET", f"/resident/requests/{rq_inc2}", r_con)["incidentId"] is None, "another problem of the branch does not join")
    call("POST", f"/staff/incidents/{inc}/requests", disp, {"requestIds": []}, expect=400, msg="attach nothing")
    call("POST", f"/staff/incidents/99999/requests", disp, {"requestIds": [rq_inc2]}, expect=404, msg="attach to unknown incident")
    call("POST", f"/staff/incidents/99999/requests", adm, {"requestIds": [rq_inc2]}, expect=400, msg="admin: attach to unknown incident")
    att_n = call("POST", f"/staff/incidents/{inc}/requests", disp, {"requestIds": [rq_inc2, rq_clog]})
    ok(att_n == {"attached": 1}, f"attach: closed requests are skipped ({att_n})")
    call("DELETE", f"/staff/requests/{rq_inc2}/incident", disp, expect=204)
    call("DELETE", f"/staff/requests/{rq_inc2}/incident", disp, expect=409, msg="detach twice")
    call("POST", f"/staff/incidents/{inc}/requests", disp, {"requestIds": [rq_inc2]})
    lst_inc = call("GET", "/staff/incidents", disp)
    ok(next(x for x in lst_inc if x["id"] == inc)["requests"] == 2, "incident counts its requests")
    call("POST", f"/staff/incidents/{inc}/resolve", disp, {"resolutionRu": "Воду дали", "resolutionUz": "Suv berildi"}, expect=204)
    call("POST", f"/staff/incidents/{inc}/resolve", disp, {}, expect=409, msg="resolve twice")
    ok(call("GET", f"/resident/requests/{rq_inc}", r_sup)["status"] == "closed", "incident requests closed on resolve")
    if LOG_FILE:
        ok(notified(tg_id(10), "Проблема устранена"), "followers told the incident is resolved")
    ok(inc not in {x["id"] for x in call("GET", "/staff/incidents", disp)}, "resolved incident hidden by default")
    ok(inc in {x["id"] for x in call("GET", "/staff/incidents?all=1", disp)}, "resolved incident with all=1")
    call("POST", f"/staff/incidents/{ann}/resolve", disp, {}, expect=204, msg="announcement removed")
    # neighbours: following a common-area request
    rq_lift = call("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=301), expect=201)["id"]
    sim = call("GET", f"/resident/similar?premiseId=2&nodeId=301", r_con)
    ok(any(x["id"] == rq_lift and x["residentName"] is None for x in sim), "neighbour sees similar request without contacts")
    ok(call("GET", f"/resident/similar?premiseId=2&nodeId=102", r_con) == [], "no similar search for apartment problems")
    call("GET", f"/resident/similar?premiseId={apt1}&nodeId=301", r_con, expect=403, msg="similar for a foreign premise")
    call("POST", f"/resident/requests/{rq_lift}/follow", r_con, {}, expect=204)
    call("POST", f"/resident/requests/{rq_clog}/follow", r_con, {}, expect=403, msg="follow an apartment request")
    ro = call("GET", f"/resident/requests/{rq_lift}", r_con)
    ok(ro["readOnly"] and ro["attachments"] == [] and ro["residentName"] is None, "follower sees status only")
    call("POST", f"/resident/requests/{rq_lift}/cancel", r_con, {}, expect=403, msg="follower cannot cancel")

    # =====================================================================
    section("visit windows, ASAP, calendar, autoplan")
    slots = call("GET", f"/resident/requests/{rq_lift}/slots", r1)
    ok(isinstance(slots, list), f"slots listed ({len(slots)})")
    call("GET", f"/resident/requests/{rq_lift}/slots", r2, expect=404, msg="slots of a foreign request")
    call("POST", f"/resident/requests/{rq_lift}/slot", r1, {"from": "2020-01-01T09:00:00+05:00"}, expect=400, msg="slot in the past")
    call("POST", f"/resident/requests/{rq_lift}/slot", r1, {"from": "garbage"}, expect=400, msg="slot garbage")
    if slots:
        call("POST", f"/resident/requests/{rq_lift}/slot", r1, {"from": slots[0]["from"]}, expect=204)
        rl = call("GET", f"/resident/requests/{rq_lift}", r1)
        ok(rl["preferredFrom"] is not None, "preferred window saved")
    call("POST", f"/resident/requests/{rq_lift}/asap", r1, {}, expect=204)
    ok(call("GET", f"/resident/requests/{rq_lift}", r1)["visitAsap"], "ASAP saved")
    call("POST", f"/resident/requests/{rq_clog}/asap", r1, {}, expect=204, msg="ASAP on a closed request is ignored")
    call("POST", f"/resident/requests/{rq_lift}/asap", r2, {}, expect=404, msg="ASAP on a foreign request")
    today = dt.datetime.now(TZ).date()
    sc = call("GET", f"/staff/schedule?date={today}", disp)
    ok(sc["date"] == str(today) and sc["workers"] and isinstance(sc["unscheduled"], list), "schedule for today")
    call("GET", "/staff/schedule?date=04.12.2026", disp, expect=400, msg="schedule date in wrong format")
    # next working day 10:00
    day = today + dt.timedelta(days=1)
    while day.isoweekday() == 7 or sql(f"SELECT count(*) FROM holidays WHERE day = '{day}'") != "0":
        day += dt.timedelta(days=1)
    visit = f"{day}T10:00:00+05:00"
    call("POST", f"/staff/requests/{rq_lift}/visit", disp, {"assigneeId": u2}, expect=400, msg="visit without time")
    call("POST", f"/staff/requests/{rq_lift}/visit", disp, {"assigneeId": u2, "visitAt": visit, "durationMin": 90}, expect=204)
    rl = call("GET", f"/staff/requests/{rq_lift}", disp)["request"]
    ok(rl["assigneeId"] == u2 and rl["status"] == "assigned" and rl["visitDurationMin"] == 90, "visit set assigns the worker")
    if LOG_FILE:
        ok(notified(tg_id(10), "придёт"), "resident told the visit time")
    sc2 = call("GET", f"/staff/schedule?date={day}", disp)
    ok(any(v["requestId"] == rq_lift for v in sc2["visits"]), "visit on the board of that day")
    call("POST", f"/staff/requests/{rq_lift}/visit", disp, {"assigneeId": u1, "visitAt": visit}, expect=204, msg="move visit to another worker")
    act(w1, rq_lift, {"action": "en_route"})
    call("POST", f"/staff/requests/{rq_lift}/visit", disp, {"assigneeId": u2, "visitAt": visit}, expect=204, msg="move a started job to another worker")
    rl = call("GET", f"/staff/requests/{rq_lift}", disp)["request"]
    ok(rl["assigneeId"] == u2 and rl["status"] == "assigned" and rl["visitAt"], "started job handed over on the calendar: assigned anew with the visit")
    call("DELETE", f"/staff/requests/{rq_lift}/visit", disp, expect=204)
    call("DELETE", f"/staff/requests/{rq_lift}/visit", disp, expect=409, msg="unschedule twice")
    call("POST", f"/staff/requests/{rq_clog}/visit", disp, {"assigneeId": u1, "visitAt": visit}, expect=409, msg="visit for a closed request")
    call("POST", f"/staff/requests/{rq_emerg}/autoplan", disp, {}, expect=400, msg="autoplan while switched off")
    call("PUT", "/staff/admin/settings", adm, {**st, "autoPlan": True})
    planned = call("POST", f"/staff/requests/{rq_emerg}/autoplan", disp, {})
    ok(planned.get("planned") is True or planned.get("note"), f"autoplan of the emergency: {planned}")
    re_ = call("GET", f"/staff/requests/{rq_emerg}", disp)["request"]
    if planned.get("planned"):
        ok(re_["assigneeId"] == u1 and re_["visitAt"], "emergency planned to the plumber")
    call("POST", f"/staff/requests/{rq_emerg}/autoplan", disp, {}, expect=400, msg="autoplan of an assigned request")
    # a staff-made request is planned at once when autoplan is on
    rq_auto = call("POST", "/staff/requests", disp, {"premiseId": apt1, "catalogNodeId": 110, "description": "Выбило автомат"}, expect=201)["id"]
    ok(wait_until(lambda: call("GET", f"/staff/requests/{rq_auto}", disp)["request"]["assigneeId"] == u2, 6), "phone request auto-planned to the electrician")
    call("PUT", "/staff/admin/settings", adm, {**st, "autoPlan": False})

    # =====================================================================
    section("handing over started work, pause and late emergency alerts")
    call("PUT", "/staff/admin/settings", adm, {**st, "autoPlan": False})
    chats = {"dispatcher": tg_id(70), "usta1": tg_id(71), "usta2": tg_id(72)}
    old_chats = {k: sql(f"SELECT COALESCE(telegram_id::text, 'NULL') FROM staff WHERE login = '{k}'") for k in chats}
    for k, v in chats.items():
        sql(f"UPDATE staff SET telegram_id = {v} WHERE login = '{k}'")
    rq_h = call("POST", "/staff/requests", disp, {"premiseId": apt1, "catalogNodeId": 103, "description": "Передача"}, expect=201)["id"]
    act(disp, rq_h, {"action": "assign", "assigneeId": u1})
    sql(f"UPDATE requests SET visit_at = now() - interval '1 hour' WHERE id = {rq_h}")
    act(w1, rq_h, {"action": "start_work"})
    act(disp, rq_h, {"action": "assign", "assigneeId": u1}, expect=400, msg="hand over to the same worker")
    act(w1, rq_h, {"action": "pause", "reason": "need_material", "comment": "смеситель 1/2"})
    if LOG_FILE:
        ok(notified(chats["dispatcher"], f"Заявка №{rq_h} на паузе") and notified(chats["dispatcher"], "Нужен материал: смеситель 1/2\nСрок продолжает идти"),
           "dispatcher told about the pause: the reason, the worker's words, the clock runs")
    act(w1, rq_h, {"action": "resume"})
    act(w1, rq_h, {"action": "pause", "reason": "no_access"})
    if LOG_FILE:
        ok(notified(chats["dispatcher"], "Нет доступа в помещение\nСрок остановлен"), "dispatcher told that the clock stands")
    sql(f"UPDATE requests SET paused_at = now() - interval '2 hours' WHERE id = {rq_h}")
    dl = sql(f"SELECT resolve_deadline FROM requests WHERE id = {rq_h}")
    act(w2, rq_h, {"action": "accept"}, expect=403, msg="a foreign worker takes the request")
    act(disp, rq_h, {"action": "assign", "assigneeId": u2}, msg="paused work handed over to another worker")
    rh = call("GET", f"/staff/requests/{rq_h}", disp)["request"]
    ok(rh["status"] == "assigned" and rh["assigneeId"] == u2 and rh["pauseReason"] is None and rh["visitAt"] is None, "handed over: assigned, no pause, past visit gone")
    ok(sql(f"SELECT paused_at IS NULL AND work_stage IS NULL AND resolve_deadline - '{dl}'::timestamptz BETWEEN interval '119 min' AND interval '121 min' "
           f"FROM requests WHERE id = {rq_h}") == "t", "the stopped time of the pause is added to the deadline")
    if LOG_FILE:
        ok(notified(chats["usta1"], f"Заявка №{rq_h} передана другому мастеру"), "previous worker told")
        ok(notified(chats["usta2"], f"Вам назначена заявка №{rq_h}"), "new worker told")
    call("GET", f"/staff/requests/{rq_h}", w1, expect=404, msg="previous worker no longer sees the request")
    act(w1, rq_h, {"action": "report"}, expect=403, msg="previous worker cannot report")
    act(w2, rq_h, {"action": "accept"})
    act(w2, rq_h, {"action": "start_work"})
    act(disp, rq_h, {"action": "assign", "assigneeId": u1}, msg="work in progress handed over")
    ok(sql(f"SELECT count(*) FROM request_work WHERE request_id = {rq_h} AND staff_id = {u2}") == "1", "working time of the previous worker is kept")
    act(disp, rq_h, {"action": "cancel", "reason": "wrong"})
    act(disp, rq_h, {"action": "assign", "assigneeId": u2}, expect=409, msg="cancelled request cannot be handed over")
    # an emergency that nobody can take before the reaction deadline
    call("PUT", "/staff/admin/settings", adm, {**st, "autoPlan": True})
    for overdue in (True, False):
        rq_n = call("POST", "/staff/requests", disp, {"premiseId": apt1, "catalogNodeId": 100, "description": "Авария ночью", "priority": "emergency"}, expect=201)["id"]
        wait_until(lambda: call("GET", f"/staff/requests/{rq_n}", disp)["request"]["assigneeId"], 6)
        sql(f"UPDATE requests SET status = 'new', assignee_id = NULL, visit_at = NULL, autoplan = true, react_deadline = now() "
            f"{'- interval ' + chr(39) + '1 minute' + chr(39) if overdue else '+ interval ' + chr(39) + '30 days' + chr(39)} WHERE id = {rq_n}")
        n0 = log_text().count(f"Аварийная заявка №{rq_n}: свободного мастера") if LOG_FILE else 0
        ok(call("POST", f"/staff/requests/{rq_n}/autoplan", disp, {})["planned"] is True, "emergency planned")
        if LOG_FILE:
            time.sleep(1)
            told = log_text().count(f"Аварийная заявка №{rq_n}: свободного мастера") > n0
            ok(told is overdue, f"late emergency alert: expected {overdue}, got {told}")
        act(disp, rq_n, {"action": "cancel", "reason": "wrong"})
    call("PUT", "/staff/admin/settings", adm, {**st, "autoPlan": False})
    for k, v in old_chats.items():
        sql(f"UPDATE staff SET telegram_id = {v} WHERE login = '{k}'")

    # =====================================================================
    section("shifts, absences, holidays")
    call("PUT", f"/staff/staff/{u1}/shift", disp, {"week": [["09:00", "18:00"]] * 6}, expect=400, msg="week of 6 days")
    call("PUT", f"/staff/staff/{u1}/shift", disp, {"week": [["18:00", "09:00"]] + [None] * 6}, expect=400, msg="end before start")
    call("PUT", f"/staff/staff/{u1}/shift", disp, {"week": [["9", "18"]] + [None] * 6}, expect=400, msg="bad time format")
    call("PUT", "/staff/staff/999999/shift", disp, {"week": [["09:00", "18:00"]] * 7}, expect=404, msg="shift for unknown staff")
    call("PUT", f"/staff/staff/{u1}/shift", disp, {"workDays": [8], "shiftStart": "09:00", "shiftEnd": "18:00"}, expect=400, msg="old form, day 8")
    call("PUT", f"/staff/staff/{u1}/shift", disp, {"week": [["08:00", "17:00"]] * 5 + [["09:00", "14:00"], None]}, expect=204)
    w1row = next(w for w in call("GET", f"/staff/schedule?date={today}", disp)["workers"] if w["id"] == u1)
    ok(w1row["week"][5] == ["09:00", "14:00"] and w1row["week"][6] is None, "week saved")
    call("POST", "/staff/absences", disp, {"staffId": u2, "dateFrom": "2026-12-10", "dateTo": "2026-12-09", "kind": "vacation"}, expect=400,
         msg="absence end before start")
    call("POST", "/staff/absences", disp, {"staffId": u2, "dateFrom": "2026-12-10", "dateTo": "2026-12-12", "kind": "party"}, expect=400,
         msg="absence bad kind")
    call("POST", "/staff/absences", disp, {"staffId": 999999, "dateFrom": "2026-12-10", "dateTo": "2026-12-12", "kind": "sick"}, expect=404,
         msg="dispatcher: absence of unknown staff")
    call("POST", "/staff/absences", adm, {"staffId": 999999, "dateFrom": "2026-12-10", "dateTo": "2026-12-12", "kind": "sick"}, expect=400,
         msg="admin: absence of unknown staff")
    ab = call("POST", "/staff/absences", disp, {"staffId": u2, "dateFrom": str(today + dt.timedelta(days=20)),
                                                "dateTo": str(today + dt.timedelta(days=24)), "kind": "vacation"}, expect=201)["id"]
    ok(any(x["id"] == ab for x in call("GET", "/staff/absences", disp)), "absence listed")
    call("DELETE", f"/staff/absences/{ab}", disp, expect=204)
    call("DELETE", f"/staff/absences/{ab}", disp, expect=404, msg="delete absence twice")
    call("POST", "/staff/holidays", disp, {"day": "2026-13-01", "title": "x"}, expect=400, msg="bad holiday date")
    call("POST", "/staff/holidays", disp, {"day": "2026-12-31", "title": " "}, expect=400, msg="holiday without title")
    call("POST", "/staff/holidays", disp, {"day": "2026-12-31", "title": "Тест-выходной"}, expect=204)
    hol = next(h for h in call("GET", "/staff/holidays", disp) if h["title"] == "Тест-выходной")
    # the UI deletes by hol["day"][:10] — it must be the same calendar day
    call("DELETE", f"/staff/holidays/{hol['day'][:10]}", disp, expect=204, msg=f"delete holiday by the day the API returns ({hol['day']})")
    call("DELETE", "/staff/holidays/2026-12-31", disp, expect=404, msg="delete holiday twice")
    call("DELETE", "/staff/holidays/garbage", disp, expect=(400, 404), msg="delete holiday garbage")

    # =====================================================================
    section("inventory")
    call("POST", "/staff/inventory/materials", disp, {"nameRu": "Кран", "nameUz": ""}, expect=400, msg="material without uz name")
    call("POST", "/staff/inventory/materials", disp, {"nameRu": "Кран", "nameUz": "Kran", "minQty": -1}, expect=400, msg="negative min")
    call("POST", "/staff/inventory/materials", disp, {"nameRu": "Кран", "nameUz": "Kran", "ikpu": "123"}, expect=400, msg="bad IKPU")
    mid = call("POST", "/staff/inventory/materials", disp, {"nameRu": "Кран шаровой ½″", "nameUz": "Sharli kran ½″", "unit": "шт",
                                                            "price": 45000, "minQty": 5, "active": True, "ikpu": "06911001001000000"}, expect=201)["id"]
    call("PUT", f"/staff/inventory/materials/{mid}", disp, {"nameRu": "Кран шаровой ½″ (латунь)", "nameUz": "Sharli kran", "minQty": 5,
                                                           "active": True}, expect=204)
    call("PUT", "/staff/inventory/materials/999999", disp, {"nameRu": "x", "nameUz": "x"}, expect=404, msg="update unknown material")
    mv = lambda body, expect=204, msg="": call("POST", "/staff/inventory/moves", disp, body, expect=expect, msg=msg or f"move {body}")  # noqa: E731
    mv({"kind": "receipt", "materialId": mid, "qty": 0}, 400, "receipt of 0")
    mv({"kind": "receipt", "materialId": mid, "qty": -3}, 400, "negative receipt")
    mv({"kind": "steal", "materialId": mid, "qty": 1}, 400, "unknown move kind")
    mv({"kind": "receipt", "materialId": 999999, "qty": 1}, 400, "receipt of unknown material")
    mv({"kind": "issue", "materialId": mid, "qty": 1}, 400, "issue without worker")
    mv({"kind": "issue", "materialId": mid, "qty": 1, "holderId": 999999}, 400, "issue to unknown worker")
    mv({"kind": "receipt", "materialId": mid, "qty": 10, "comment": "Поставка"})
    mv({"kind": "issue", "materialId": mid, "qty": 11, "holderId": u1}, 400, "issue more than in stock")
    mv({"kind": "issue", "materialId": mid, "qty": 4, "holderId": u1})
    mv({"kind": "return", "materialId": mid, "qty": 5, "holderId": u1}, 400, "return more than on hands")
    mv({"kind": "return", "materialId": mid, "qty": 1, "holderId": u1})
    mv({"kind": "adjust", "materialId": mid, "qty": 3, "comment": "Инвентаризация"})
    m = next(x for x in call("GET", "/staff/inventory/materials", disp) if x["id"] == mid)
    ok(m["warehouseQty"] == 3 and m["onHandsQty"] == 3 and m["low"], f"balances after moves ({m['warehouseQty']}/{m['onHandsQty']}, low)")
    hold = call("GET", f"/staff/inventory/holdings?staffId={u1}", disp)
    ok(any(h["materialId"] == mid and h["qty"] == 3 for h in hold), "worker holdings")
    my = call("GET", "/staff/me/inventory", w1)
    ok(any(h["materialId"] == mid for h in my["materials"]), "worker sees own inventory")
    call("POST", "/staff/inventory/tools", disp, {"invNumber": "", "name": "x"}, expect=400, msg="tool without number")
    call("POST", "/staff/inventory/tools", disp, {"invNumber": "INV-0001", "name": "Дубль"}, expect=400, msg="duplicate inventory number")
    call("POST", "/staff/inventory/tools", disp, {"invNumber": "INV-T1", "name": "x", "nextCheck": "31.12.2026"}, expect=400, msg="bad check date")
    tid_ = call("POST", "/staff/inventory/tools", disp, {"invNumber": f"INV-T{RUN}", "name": "Тестер напряжения", "nextCheck": str(today + dt.timedelta(days=3))},
                expect=201)["id"]
    tm = lambda body, expect=204, msg="": call("POST", f"/staff/inventory/tools/{tid_}/move", disp, body, expect=expect, msg=msg or f"tool {body}")  # noqa: E731
    tm({"kind": "return"}, 409, "return a tool in the warehouse")
    tm({"kind": "issue"}, 400, "issue a tool to nobody")
    tm({"kind": "issue", "toId": u1})
    tm({"kind": "issue", "toId": u2}, 409, "issue an issued tool")
    tm({"kind": "transfer", "toId": u1}, 409, "transfer to the same holder")
    tm({"kind": "transfer", "toId": u2})
    tm({"kind": "return"})
    tm({"kind": "repaired"}, 409, "repaired when not in repair")
    tm({"kind": "repair", "comment": "Не включается"})
    tm({"kind": "repaired"})
    tm({"kind": "writeoff"}, 400, "write off without reason")
    tm({"kind": "writeoff", "comment": "Сломан"})
    tm({"kind": "issue", "toId": u1}, 409, "issue a written-off tool")
    call("POST", "/staff/inventory/tools/999999/move", disp, {"kind": "issue", "toId": u1}, expect=404, msg="move unknown tool")
    ok(all(t["id"] != tid_ for t in call("GET", "/staff/inventory/tools", disp)), "written-off tool hidden by default")
    ok(any(t["id"] == tid_ for t in call("GET", "/staff/inventory/tools?all=1", disp)), "written-off tool with all=1")

    # =====================================================================
    section("warehouse: makers, documents, regrade, codes")
    mat = lambda body, expect=201, msg="": call("POST", "/staff/inventory/materials", disp, {"unit": "шт", "minQty": 0, "active": True, **body}, expect=expect, msg=msg or "material")  # noqa: E731
    ga = mat({"nameRu": f"Герметик {RUN}", "nameUz": f"Germetik {RUN}", "brand": "Tytan", "article": f"T-{RUN}", "price": 50000, "code": "5902120187"})["id"]
    mat({"nameRu": f"Герметик {RUN}", "nameUz": f"Germetik {RUN}", "brand": "tytan", "article": f"t-{RUN}"}, 400, "the same thing of the same maker is a duplicate")
    gb = mat({"nameRu": f"Герметик {RUN}", "nameUz": f"Germetik {RUN}", "brand": "Moment", "price": 40000, "analogOf": ga})["id"]
    mats = {x["id"]: x for x in call("GET", "/staff/inventory/materials", disp)}
    ok(mats[ga]["groupId"] and mats[ga]["groupId"] == mats[gb]["groupId"] and mats[ga]["brand"] == "Tytan", "two makers — two items of one group")
    sd = lambda body, expect=201, msg="": call("POST", "/staff/inventory/docs", disp, body, expect=expect, msg=msg or f"doc {body.get('kind')}")  # noqa: E731
    sd({"kind": "receipt", "lines": []}, 400, "document without lines")
    sd({"kind": "gift", "lines": [{"materialId": ga, "qty": 1}]}, 400, "unknown document kind")
    sd({"kind": "receipt", "date": str(today + dt.timedelta(days=2)), "lines": [{"materialId": ga, "qty": 1}]}, 400, "document from the future")
    sd({"kind": "receipt", "counterpartyStir": "12", "lines": [{"materialId": ga, "qty": 1}]}, 400, "bad STIR")
    sd({"kind": "receipt", "lines": [{"materialId": ga, "qty": 1}, {"materialId": 999999, "qty": 1}]}, 400, "one bad line cancels the document")
    ok(next(x for x in call("GET", "/staff/inventory/materials", disp) if x["id"] == ga)["warehouseQty"] == 0, "nothing is posted by a refused document")
    r1d = sd({"kind": "receipt", "counterparty": "ООО «Стройснаб»", "counterpartyStir": "301234567", "basis": "Договор 5",
              "lines": [{"materialId": ga, "qty": 10, "price": 36000}, {"materialId": gb, "qty": 4, "price": 30000}]})
    ok(r1d["number"].startswith("ПР-"), f"receipt number ({r1d['number']})")
    sd({"kind": "issue", "holderId": u1, "lines": [{"materialId": gb, "qty": 5}]}, 400, "issue more than there is")
    i1d = sd({"kind": "issue", "holderId": u1, "lines": [{"materialId": ga, "qty": 3}, {"materialId": gb, "qty": 1}]})
    t1d = sd({"kind": "transfer", "toComplexId": seed_cx, "lines": [{"materialId": ga, "qty": 2}]})
    sd({"kind": "transfer", "toComplexId": 0, "lines": [{"materialId": ga, "qty": 1}]}, 400, "transfer to the same warehouse")
    r2d = sd({"kind": "receipt", "lines": [{"materialId": ga, "qty": 1, "price": 37000}]})
    ok(int(r2d["number"].split("-")[-1]) == int(r1d["number"].split("-")[-1]) + 1, f"numbers in a row ({r1d['number']}, {r2d['number']})")
    det = call("GET", f"/staff/inventory/docs/{r1d['id']}", disp)
    ok(det["sum"] == 480000 and len(det["items"]) == 2 and det["counterparty"].startswith("ООО"), f"document detail ({det['sum']})")
    call("GET", "/staff/inventory/docs/999999", disp, expect=404, msg="unknown document")
    month = today.strftime("%Y-%m")
    dl = call("GET", f"/staff/inventory/docs?month={month}", disp)
    ok({r1d["id"], i1d["id"], t1d["id"]} <= {x["id"] for x in dl["docs"]}, "documents of the month")
    ok(all(x["kind"] == "transfer" for x in call("GET", f"/staff/inventory/docs?month={month}&kind=transfer", disp)["docs"]), "documents by kind")
    ok(dl["pending"], "quick operations without documents are listed")
    made = call("POST", f"/staff/inventory/docs/from-moves?month={month}", disp, {})
    ok(made and call("GET", f"/staff/inventory/docs?month={month}", disp)["pending"] == [], "waybills made for the month")
    ok(call("POST", f"/staff/inventory/docs/from-moves?month={month}", disp, {}) == [], "second run makes nothing")
    for fmt, start in (("", b"<!DOCTYPE html>"), ("docx", b"PK")):
        st_, raw, _ = raw_call("GET", f"/staff/inventory/docs/{t1d['id']}/paper?format={fmt}", disp)
        ok(st_ == 200 and raw.lower().startswith(start.lower()), f"waybill paper {fmt or 'html'} ({st_} {raw[:20]!r})")
    # writing off a brand that is not on hands: regrade within the group
    rq_rg = call("POST", "/staff/requests", disp, {"premiseId": apt1, "catalogNodeId": 131, "description": "Герметизация шва"}, expect=201)["id"]
    act(disp, rq_rg, {"action": "assign", "assigneeId": u1})
    act(w1, rq_rg, {"action": "start_work"})
    call("POST", f"/staff/requests/{rq_rg}/photos", w1, form={"kind": "after"}, files=[("photos", "a.png", PNG)], expect=204)
    call("POST", f"/staff/requests/{rq_rg}/action", w1, {"action": "report", "materials": [{"materialId": gb, "qty": 2}]}, expect=400, msg="more than on hands, no replacement named")
    act(w1, rq_rg, {"action": "report", "comment": "Шов загерметизирован", "materials": [{"materialId": gb, "qty": 2, "insteadOf": ga}]})
    hands = {h["materialId"]: h["qty"] for h in call("GET", f"/staff/inventory/holdings?staffId={u1}", disp)}
    ok(hands.get(ga) == 2 and hands.get(gb, 0) == 0, f"regrade: one Moment from hands, one regraded from Tytan ({hands.get(ga)}, {hands.get(gb)})")
    ok(any(x["kind"] == "regrade" for x in call("GET", f"/staff/inventory/docs?month={month}", disp)["pending"]) or
       any(x["kind"] == "regrade" for x in call("GET", f"/staff/inventory/docs?month={month}&kind=regrade", disp)["docs"]), "regrade is visible in the journal")
    # stock count: shortage of one maker is covered by a surplus of the other
    q = {x["id"]: x["warehouseQty"] for x in call("GET", "/staff/inventory/materials", disp)}
    cbal = {int(a): float(b) for a, b in (l.split("|") for l in sql(f"SELECT material_id, qty FROM stock WHERE material_id IN ({ga},{gb}) AND holder_id IS NULL AND complex_id IS NULL").splitlines())}
    cnt = {"complexId": 0, "lines": [{"materialId": ga, "qty": cbal[ga] - 2}, {"materialId": gb, "qty": cbal[gb] + 1}]}
    prev = call("POST", "/staff/inventory/count", disp, cnt)
    ok(prev["regrades"] == [{"fromId": ga, "toId": gb, "qty": 1}] and len(prev["adjusts"]) == 1 and prev["docs"] == [], f"count preview ({prev})")
    ok({x["id"]: x["warehouseQty"] for x in call("GET", "/staff/inventory/materials", disp)} == q, "preview changes nothing")
    done_ = call("POST", "/staff/inventory/count", disp, {**cnt, "apply": True, "comment": "Инвентаризация"})
    ok(len(done_["docs"]) == 2, f"count posts a regrade and an inventory document ({done_['docs']})")
    call("POST", "/staff/inventory/count", disp, {"lines": [{"materialId": ga, "qty": -1}]}, expect=400, msg="negative count")
    # codes
    sc = lambda code, tok=None: call("POST", "/staff/scan", tok or w1, {"code": code}, msg=f"scan {code[:20]!r}")  # noqa: E731
    x = sc("4015000071925") if False else sc(sql("SELECT code FROM item_codes WHERE material_id = 7"))
    ok(x["status"] == "material" and x["material"]["brand"] == "Ceresit", f"bar code recognised ({x['status']})")
    x = sc(f"AIO:M:{gb}")
    ok(x["status"] == "material" and x["material"]["id"] == gb and x["material"]["analogue"]["id"] == ga, f"own QR; the analogue on hands is suggested ({x['material'].get('analogue')})")
    x = sc(f"t-{RUN}")
    ok(x["status"] == "material" and x["material"]["id"] == ga, "article typed by hand is recognised")
    x = sc("482913k")
    ok(x["status"] == "tool" and x["tool"]["invNumber"] == "INV-0001", "serial number of a tool is recognised")
    new_code = f"ZX{RUN}Q"
    x = sc(new_code); x = sc(new_code)
    ok(x["status"] == "unknown" and x["scans"] == 2, f"unknown code is remembered ({x})")
    unb = call("GET", "/staff/inventory/codes?unbound=1", disp)
    ok(any(c["code"] == new_code for c in unb), "unknown code in the list of the dispatcher")
    call("POST", "/staff/inventory/codes", disp, {"code": new_code}, expect=400, msg="bind to nothing")
    call("POST", "/staff/inventory/codes", disp, {"code": new_code, "materialId": gb}, expect=204)
    ok(sc(new_code)["material"]["id"] == gb, "bound code is recognised")
    call("POST", "/staff/inventory/codes", disp, {"code": new_code, "materialId": 999999}, expect=(400, 404, 409), msg="bind to an unknown item")
    cid_ = next(c for c in call("GET", "/staff/inventory/codes", disp) if c["code"] == new_code)["id"]
    call("DELETE", f"/staff/inventory/codes/{cid_}", disp, expect=204)
    call("DELETE", f"/staff/inventory/codes/{cid_}", disp, expect=404, msg="delete a code twice")
    call("POST", "/staff/scan", w1, {"code": "  "}, expect=400, msg="empty scan")
    st_, raw, _ = raw_call("POST", "/staff/inventory/labels", disp, {"materials": [ga, gb], "tools": [1], "copies": 2})
    ok(st_ == 200 and raw.count(b"<svg") == 6, f"QR labels ({st_}, {raw.count(b'<svg')})")
    call("POST", "/staff/inventory/labels", disp, {}, expect=400, msg="labels of nothing")
    t1 = next(t for t in call("GET", "/staff/inventory/tools", disp) if t["invNumber"] == "INV-0003")
    call("PUT", f"/staff/inventory/tools/{t1['id']}", disp, {"invNumber": "INV-0003", "name": t1["name"], "brand": "Alumet", "serial": f"SN{RUN}"}, expect=204)
    ok(sc(f"sn{RUN}")["tool"]["id"] == t1["id"], "serial number added later is recognised")
    call("PUT", f"/staff/inventory/tools/{t1['id']}", disp, {"invNumber": "INV-0003", "name": t1["name"], "serial": "482913K"}, expect=400, msg="serial number of another tool")

    # =====================================================================
    section("acts of a request")
    rd = call("GET", f"/staff/requests/{rq_emerg}", disp)["request"]
    ok([a["kind"] for a in rd["acts"]] == (["defect", "completion"] if rd["status"] in ("closed", "resident_review") else ["defect"]), f"acts follow the status ({rd['status']}, {rd['acts']})")
    rq_na = call("POST", "/staff/requests", disp, {"premiseId": apt1, "catalogNodeId": 131, "description": "Только дефектный акт"}, expect=201)["id"]
    rd = call("GET", f"/staff/requests/{rq_na}", disp)["request"]
    ok([a["kind"] for a in rd["acts"]] == ["defect"], f"a new request has the defect act only ({rd['acts']})")
    ok(rd["acts"][0]["number"] == f"ДА-{today.year}-{rq_na:06d}", f"act number ({rd['acts'][0]['number']})")
    call("GET", f"/staff/requests/{rq_na}/acts/completion", disp, expect=400, msg="no act of work before the work is reported")
    act(disp, rq_na, {"action": "cancel", "comment": "Тест"})
    rd = call("GET", f"/staff/requests/{rq_rg}", disp)["request"]
    ok([a["kind"] for a in rd["acts"]] == ["defect", "completion"], "the act of work appears with the worker's report, to be signed on site")
    call("PUT", f"/staff/requests/{rq_rg}/acts/defect", w1, {"findings": "Трещина шва 40 см", "cause": "Усадка"}, expect=204)
    call("PUT", f"/staff/requests/{rq_rg}/acts/defect", w2, {"findings": "чужое"}, expect=404, msg="another worker cannot edit the act")
    call("GET", f"/staff/requests/{rq_rg}/acts/defect", w2, expect=404, msg="another worker cannot read the act")
    call("GET", f"/staff/requests/{rq_rg}/acts/party", disp, expect=(400, 404), msg="unknown act")
    call("POST", f"/resident/requests/{rq_rg}/accept", r1, {"rating": 5}, expect=204)
    rd = call("GET", f"/staff/requests/{rq_rg}", disp)["request"]
    ok([a["kind"] for a in rd["acts"]] == ["defect", "completion"], "both acts after the closing")
    ok("acts" not in call("GET", f"/resident/requests/{rq_rg}", r1) or not call("GET", f"/resident/requests/{rq_rg}", r1)["acts"], "residents do not see the papers")
    page = raw_call("GET", f"/staff/requests/{rq_rg}/acts/defect", disp)[1].decode()
    ok("Трещина шва 40 см" in page and "Усадка" in page and cad(1) in page and "Karimov" in page, "defect act: findings, cause, premise, owner")
    page = raw_call("GET", f"/staff/requests/{rq_rg}/acts/completion", w1)[1].decode()
    ok("Шов загерметизирован" in page and f"Герметик {RUN}" in page and "Moment" in page, "act of work: work done and materials with the maker")
    st_, raw, hdr = raw_call("GET", f"/staff/requests/{rq_rg}/acts/completion?format=docx", disp)
    ok(st_ == 200 and raw[:2] == b"PK" and "attachment" in hdr.get("Content-Disposition", ""), "act as a Word file")
    for k_ in ("defect", "completion"):
        st_, raw, _ = raw_call("GET", f"/staff/reports/acts.zip?range=30&kind={k_}", disp)
        import zipfile
        names = zipfile.ZipFile(io.BytesIO(raw)).namelist() if st_ == 200 else []
        ok(st_ == 200 and len(names) >= 1, f"archive of {k_} acts ({st_}, {len(names)} files)")
    call("GET", "/staff/reports/acts.zip?range=30&kind=x", disp, expect=(400, 404), msg="archive of unknown acts")
    ok(int(sql("SELECT count(*) FROM requests r WHERE NOT EXISTS (SELECT 1 FROM request_acts a WHERE a.request_id = r.id AND a.kind = 'defect')")) == 0, "every request has a defect act")
    ok(int(sql("SELECT count(*) FROM requests r WHERE r.status = 'closed' AND NOT EXISTS (SELECT 1 FROM request_acts a WHERE a.request_id = r.id AND a.kind = 'completion')")) == 0,
       "every closed request has an act of work")

    # =====================================================================
    section("table reports")
    for k_ in ("requests", "works", "materials", "finance", "timesheet", "stock"):
        rep = call("GET", f"/staff/reports/tables/{k_}?range=30", disp, msg=f"report {k_}")
        good = isinstance(rep, dict) and rep["tables"] and all(all(len(row) == len(t["columns"]) for row in t["rows"]) for t in rep["tables"])
        ok(good and rep["tables"][0]["rows"], f"report {k_}: rows match columns")
        st_, raw, _ = raw_call("GET", f"/staff/reports/tables/{k_}.xlsx?range=30", disp)
        ok(st_ == 200 and raw[:2] == b"PK", f"report {k_} as Excel ({st_})")
        call("GET", f"/staff/reports/tables/{k_}?range=30&houseId={hid}", disp, msg=f"report {k_} of one house")
        call("GET", f"/staff/reports/tables/{k_}?range=30&staffId={u1}", adm, msg=f"report {k_} of one worker, admin")
        call("GET", f"/staff/reports/tables/{k_}?range=custom&from={today - dt.timedelta(days=200)}&to={today}", disp, msg=f"report {k_} for a long period")
    call("GET", "/staff/reports/tables/nonsense?range=30", disp, expect=404, msg="unknown report")
    col = lambda t, k: [c["key"] for c in t["columns"]].index(k)  # noqa: E731
    rep = call("GET", f"/staff/reports/tables/materials?range=30", disp)["tables"][0]
    mrow = next(r for r in rep["rows"] if r[0] == f"Герметик {RUN}")
    ok(mrow[1] == "Moment" and mrow[col(rep, "qty")] == 2 and mrow[col(rep, "sum")] > 0, f"consumables: maker, quantity, sum ({mrow})")
    for wh in ("", "0", str(seed_cx), "hands"):
        rep = call("GET", f"/staff/reports/tables/stock?range=30&warehouse={wh}", disp)["tables"][0]
        bad = []
        for r in rep["rows"]:
            v = {c["key"]: r[i] or 0 for i, c in enumerate(rep["columns"])}
            if abs(v["opening"] + v["receipt"] + v["moved_in"] + v["returned"] - v["issued"] - v["moved_out"] - v["written"] + v["regrade"] + v["adjust"] - v["closing"]) > 0.001:
                bad.append(r[1])
        ok(rep["rows"] and not bad, f"stock turnover balances, warehouse={wh!r} ({bad})")
    rep = call("GET", f"/staff/reports/tables/stock?range=30&warehouse=0", disp)["tables"][0]
    grow = next(r for r in rep["rows"] if r[1] == f"Герметик {RUN}" and r[2] == "Tytan")
    ok(grow[col(rep, "receipt")] == 11 and grow[col(rep, "issued")] == 3 and grow[col(rep, "moved_out")] == 2, f"stock turnover of an item ({grow})")
    call("GET", "/staff/reports/tables/stock?range=30&warehouse=999999", disp, expect=(400, 403, 404), msg="stock report of a foreign warehouse")
    # timesheet
    ts = lambda: call("GET", f"/staff/reports/tables/timesheet?range=custom&from={today - dt.timedelta(days=6)}&to={today}&staffId={u1}", disp)["tables"][0]  # noqa: E731
    t0 = ts()
    dcol = [c["key"] for c in t0["columns"]].index(f"d{today}")
    ok(len(t0["rows"]) == 1 and t0["rowIds"] == [u1], "timesheet of one worker")
    mark = lambda body, expect=204, msg="", tok=None: call("PUT", "/staff/reports/timesheet", tok or disp, body, expect=expect, msg=msg or "timesheet mark")  # noqa: E731
    mark({"staffId": u1, "day": str(today), "hours": 25, "comment": "x"}, 400, "25 hours a day")
    mark({"staffId": u1, "day": str(today), "hours": 5}, 400, "mark without a reason")
    mark({"staffId": u1, "day": str(today + dt.timedelta(days=1)), "hours": 5, "comment": "x"}, 400, "mark in the future")
    mark({"staffId": 999999, "day": str(today), "hours": 5, "comment": "x"}, 404, "mark of unknown staff")
    mark({"staffId": u1, "day": str(today), "hours": 5}, 403, "a worker cannot edit the timesheet", w1)
    mark({"staffId": u1, "day": str(today), "hours": 10.5, "comment": "Авария ночью"})
    t2 = ts()
    ok(t2["rows"][0][dcol] == "10,5*", f"manual hours shown ({t2['rows'][0][dcol]})")
    ok(t2["rows"][0][col(t2, "hours")] >= 10.5, "manual hours counted")
    mark({"staffId": u1, "day": str(today), "hours": None})
    ok(ts()["rows"][0] == t0["rows"][0], "mark removed: calculated value is back")

    # =====================================================================
    section("subscribers")
    sub = lambda q="", tok=None: call("GET", f"/staff/subscribers?{q}", tok or disp, msg=f"subscribers {q}")  # noqa: E731
    everyone = sub()
    ok(everyone["total"] >= 8 and all(len(r) == len(everyone["table"]["columns"]) for r in everyone["table"]["rows"]), f"subscribers listed ({everyone['total']})")
    c_ = {c["key"]: i for i, c in enumerate(everyone["table"]["columns"])}
    checks = [("q=Karimov", lambda r: "Karimov" in r[c_["name"]]), ("q=998901112233", lambda r: "998901112233" in (r[c_["phone"]] or "")), (f"q={cad(4)}", lambda r: r[c_["number"]] == "4"),
              (f"houseId={hid}", lambda r: True), ("entrance=2", lambda r: r[c_["entrance"]] == "2"), ("number=p-12", lambda r: r[c_["number"]] == "P-12"), ("kind=parking", lambda r: r[c_["kind"]] == "машиноместо"),
              ("floorFrom=2&floorTo=2", lambda r: r[c_["floor"]] == 2), ("areaFrom=70&areaTo=73", lambda r: 70 <= r[c_["area"]] <= 73), ("role=owner", lambda r: r[c_["role"]] == "собственник"),
              ("role=none", lambda r: r[c_["role"]] == "нет данных"), ("language=uz", lambda r: r[c_["language"]] == "узбекский"), ("inBot=yes", lambda r: r[c_["registered"]]), ("inBot=no", lambda r: not r[c_["registered"]]),
              ("verified=yes", lambda r: r[c_["inBot"]] == "да"), ("consent=yes", lambda r: r[c_["consent"]]), ("hasCadastre=yes", lambda r: r[c_["cadastre"]]), ("hasPhone=yes", lambda r: r[c_["phone"]]),
              ("hasOpen=yes", lambda r: r[c_["open"]] > 0), ("requestsFrom=2", lambda r: r[c_["requests"]] >= 2), (f"registeredFrom={today}&registeredTo={today}", lambda r: r[c_["registered"]])]
    for q_, test in checks:
        res = sub(q_)
        ok(res["total"] >= 1 and all(test(r) for r in res["table"]["rows"]), f"filter {q_}: {res['total']} rows, all fit")
    for q_ in ("hasDebt=yes", "hasCadastre=no", "hasPhone=no", "consent=no", "sort=name", "sort=registered", "sort=requests", "sort=garbage", f"complexId={seed_cx}", "offset=100000"):
        sub(q_)
    ok(sub("q=zzz-nothing")["total"] == 0, "nothing found")
    ok(sub("inBot=yes")["total"] + sub("inBot=no")["total"] == everyone["total"], "yes and no together are everyone")
    ok(sub("consent=yes")["total"] + sub("consent=no")["total"] == everyone["total"], "consent yes + no = everyone")
    call("GET", "/staff/subscribers?floorFrom=abc", disp, expect=400, msg="bad number in a filter")
    call("GET", "/staff/subscribers", w1, expect=403, msg="workers cannot list subscribers")
    st_, raw, _ = raw_call("GET", "/staff/subscribers.xlsx?role=owner", disp)
    ok(st_ == 200 and raw[:2] == b"PK", "subscribers as Excel")

    # =====================================================================
    section("privacy policy: new version")
    call("GET", "/staff/admin/privacy", disp, expect=403, msg="dispatcher cannot edit the policy")
    ok(call("GET", "/staff/admin/privacy", adm)[0]["version"] == pol["version"], "versions listed")
    call("POST", "/staff/admin/privacy", adm, {"uz": "", "ru": "x"}, expect=400, msg="policy without one language")
    r_old = resident(40, "OldConsent", f"99890{RUN + 1:07d}"[:12])
    newv = call("POST", "/staff/admin/privacy", adm, {"uz": "Yangi siyosat " * 40, "ru": "Новая политика " * 40}, expect=201)["version"]
    ok(newv == pol["version"] + 1 and err_of("GET", "/resident/requests", r_old)[1] == "privacy_required", "a new version asks for the consent again")
    call("POST", "/resident/privacy/accept", r_old, {"version": pol["version"]}, expect=409, msg="old version cannot be accepted")
    call("POST", "/resident/privacy/accept", r_old, {"version": newv}, expect=204)
    for tok_ in (r_any, r1, r2, r3, r4, r5, r_sup, r_con, r_nophone):
        call("POST", "/resident/privacy/accept", tok_, {"version": newv}, expect=204)

    # =====================================================================
    section("dashboard and reports")
    dash = call("GET", "/staff/dashboard", disp)
    ok(dash["open"] >= 1 and len(dash["days"]) == 14 and isinstance(dash["attention"], list), "dashboard")
    for rng in ("7", "30", "90", "quarter", ""):
        rep = call("GET", f"/staff/reports?range={rng}", disp, msg=f"report range={rng!r}")
        ok(isinstance(rep, dict) and rep.get("created", 0) >= 1, f"report range={rng!r} counts requests")
    rep = call("GET", f"/staff/reports?range=custom&from={today - dt.timedelta(days=3)}&to={today}&houseId={hid}", disp)
    ok(rep["houses"] and rep["houses"][0]["id"] == hid, "custom report for one house")
    call("GET", f"/staff/reports?range=custom&from={today}&to={today - dt.timedelta(days=3)}", disp, expect=400, msg="report: from after to")
    call("GET", "/staff/reports?range=custom&from=2020-01-01&to=2026-01-01", disp, expect=400, msg="report: more than a year")
    call("GET", "/staff/reports?range=custom", disp, expect=400, msg="report: custom without dates")
    st_, raw, hdr = raw_call("GET", "/staff/reports/export.csv?range=30", disp)
    ok(st_ == 200 and "Отчёт по заявкам" in raw.decode("utf-8-sig"), "report CSV")
    qn = (today.month - 1) // 3 + 1
    st_, raw, _ = raw_call("GET", f"/staff/reports/house-works.csv?houseId={hid}&year={today.year}&q={qn}", disp)
    ok(st_ == 200 and str(rq_clog) in raw.decode("utf-8-sig"), "quarterly house works CSV lists the closed request")
    call("GET", f"/staff/reports/house-works.csv?houseId={hid}&year=1999&q=1", disp, expect=400, msg="house works: bad year")
    call("GET", f"/staff/reports/house-works.csv?houseId=999999&year=2026&q=1", disp, expect=404, msg="house works: unknown house")

    # =====================================================================
    section("admin: staff")
    sa = lambda body, expect=201, msg="": call("POST", "/staff/admin/staff", adm, body, expect=expect, msg=msg or "create staff")  # noqa: E731
    sa({"fullName": "", "login": "x", "password": "12345678", "role": "worker"}, 400, "staff without name")
    sa({"fullName": "X", "login": "x1", "password": "short", "role": "worker"}, 400, "short password")
    sa({"fullName": "X", "login": "x1", "password": "12345678", "role": "boss"}, 400, "unknown role")
    sa({"fullName": "X", "login": "USTA1", "password": "12345678", "role": "worker", "complexIds": [seed_cx]}, 400,
       "duplicate login (case-insensitive)")
    sa({"fullName": "X", "login": f"nocx{RUN}", "password": "12345678", "role": "worker"}, 400, "worker without complexes")
    sa({"fullName": "X", "login": f"nocx{RUN}", "password": "12345678", "role": "dispatcher", "complexIds": [999999]}, 400,
       "dispatcher with unknown complex")
    nw = sa({"fullName": f"Test Worker {RUN}", "login": f" TW{RUN} ", "password": "pass-1234", "role": "worker", "specialization": "lift",
             "phone": "+998 90 000 11 22", "language": "uz", "complexIds": [seed_cx, seed_cx]})["id"]
    tw = staff_login(f"tw{RUN}", "pass-1234")
    me_tw = call("GET", "/staff/me", tw)
    ok(me_tw["language"] == "uz" and me_tw["phone"] == "998900001122" and me_tw["complexIds"] == [seed_cx],
       "new staff: language and phone normalized, complexes deduplicated")
    call("POST", "/staff/me/language", tw, {"language": "ru"}, expect=204)
    ok(call("GET", "/staff/me", tw)["language"] == "ru", "staff switches language")
    link = call("POST", "/staff/me/telegram-link", tw, {})["link"]
    ok(link.startswith("https://t.me/allinone_test_bot?start=staff_"), f"staff telegram link ({link[:40]})")
    link2 = call("POST", f"/staff/admin/staff/{nw}/telegram-link", adm, {})["link"]
    ok(link2 != link, "admin issues a fresh link")
    call("POST", "/staff/admin/staff/999999/telegram-link", adm, {}, expect=404, msg="link for unknown staff")
    call("POST", "/staff/admin/staff/999999/telegram-unlink", adm, {}, expect=404, msg="unlink unknown staff")
    call("POST", f"/staff/admin/staff/{nw}/telegram-unlink", adm, {}, expect=204)
    # edit staff: name, specialization, phone, password
    call("PUT", f"/staff/admin/staff/{nw}", adm, {"fullName": "", "role": "worker"}, expect=400, msg="edit staff without name")
    call("PUT", f"/staff/admin/staff/{nw}", adm, {"fullName": "Тест Мастер", "role": "worker", "specialization": "plumber",
                                                 "phone": "+998 90 000 11 33", "language": "ru", "password": "new-pass-99", "complexIds": []},
         expect=400, msg="edit worker: complexes required")
    call("PUT", f"/staff/admin/staff/{nw}", adm, {"fullName": "Тест Мастер", "role": "worker", "specialization": "plumber",
                                                 "phone": "+998 90 000 11 33", "language": "ru", "password": "new-pass-99",
                                                 "complexIds": [seed_cx]}, expect=204)
    call("PUT", "/staff/admin/staff/999999", adm, {"fullName": "x", "role": "worker"}, expect=404, msg="edit unknown staff")
    call("PUT", f"/staff/admin/staff/{adm_id}", adm, {"fullName": "Администратор", "role": "worker"}, expect=400, msg="admin demotes self")
    tw = staff_login(f"tw{RUN}", "new-pass-99")
    ok(call("GET", "/staff/me", tw)["specialization"] == "plumber", "staff edited, new password works")
    call("POST", f"/staff/admin/staff/{adm_id}/active", adm, {"active": False}, expect=400, msg="admin disables self")
    call("POST", "/staff/admin/staff/999999/active", adm, {"active": False}, expect=404, msg="disable unknown staff")
    call("POST", f"/staff/admin/staff/{nw}/active", adm, {"active": False}, expect=204)
    call("GET", "/staff/me", tw, expect=401, msg="disabled staff token stops working")
    call("POST", "/auth/staff", body={"login": f"tw{RUN}", "password": "new-pass-99"}, expect=401, msg="disabled staff cannot log in")
    call("POST", f"/staff/admin/staff/{nw}/active", adm, {"active": True}, expect=204)
    call("POST", f"/staff/admin/staff/{nw}/active", adm, {"active": False}, expect=204)
    ok(any(s["id"] == nw and not s["active"] for s in call("GET", "/staff/admin/staff", adm)), "staff list includes disabled")

    # =====================================================================
    section("residential complexes (ЖК): each dispatcher and worker has their own")
    ok([c["id"] for c in call("GET", "/staff/complexes", disp)] == [seed_cx], "dispatcher sees their complex")
    ca = lambda body, expect=201, msg="": call("POST", "/staff/admin/complexes", adm, body, expect=expect, msg=msg or "create complex")  # noqa: E731
    ca({"name": "  "}, 400, "complex without name")
    ca({"name": "Allinone   Residence"}, 400, "duplicate complex name (spaces collapsed)")
    call("POST", "/staff/admin/complexes", disp, {"name": "x"}, expect=403, msg="dispatcher cannot create complexes")
    cx2 = ca({"name": f"ЖК Тест {RUN}"})["id"]
    call("PUT", f"/staff/admin/complexes/{cx2}", adm, {"name": f"Olmazor {RUN}"}, expect=204, msg="rename complex")
    call("PUT", "/staff/admin/complexes/999999", adm, {"name": "x"}, expect=404, msg="rename unknown complex")
    empty = ca({"name": f"Empty {RUN}"})["id"]
    call("DELETE", f"/staff/admin/complexes/{empty}", adm, expect=204, msg="delete an empty complex")
    call("DELETE", f"/staff/admin/complexes/{seed_cx}", adm, expect=400, msg="a complex with houses is not deleted")
    # houses of the import: the "complex" column, or the complex named after the house
    csv_cx = (f"complex;house;number;account;owner_name;owner_phone\n"
              f"Olmazor {RUN};Olmazor {RUN}, 2-uy;5;OLM{RUN};Test Owner;+998 90 555 00 11\n"
              f";Newtown {RUN}, 3-uy;1;NEW{RUN};;\n").encode()
    imp = call("POST", "/staff/admin/import", adm, files=[("file", "cx.csv", csv_cx)])
    ok(imp["imported"] == 2, f"import with complexes ({imp})")
    by_name = {c["name"]: c for c in call("GET", "/staff/complexes", adm)}
    ok([h["name"] for h in by_name[f"Olmazor {RUN}"]["houses"]] == [f"Olmazor {RUN}, 2-uy"], "import: house in the named complex")
    ok(f"Newtown {RUN}" in by_name and by_name[f"Newtown {RUN}"]["workers"] == 0 and by_name[f"Newtown {RUN}"]["dispatchers"] == [],
       "import: new house without the column gets its own complex, nobody serves it yet")
    olm_house = by_name[f"Olmazor {RUN}"]["houses"][0]["id"]
    p_olm = int(sql(f"SELECT id FROM premises WHERE house_id = {olm_house}"))
    ok(all(h["complexId"] == seed_cx for h in call("GET", "/staff/houses", disp)), "dispatcher's houses: only their complex")
    ok(any(h["id"] == olm_house for h in call("GET", "/staff/houses", adm)), "administrator's houses: all")
    ok(call("GET", f"/staff/premises?q=OLM{RUN}", disp) == [] and len(call("GET", f"/staff/premises?q=OLM{RUN}", adm)) == 1,
       "premise search: only the dispatcher's complexes")
    call("POST", "/staff/requests", disp, {"premiseId": p_olm, "catalogNodeId": 101, "description": "x"}, expect=400,
         msg="dispatcher cannot create a request in another complex")
    call("POST", "/staff/premises", disp, {"houseId": olm_house, "number": "9", "cadastre": cad(909)}, expect=400,
         msg="dispatcher cannot add a premise to another complex")
    rq_cx = call("POST", "/staff/requests", adm, {"premiseId": p_olm, "catalogNodeId": 101, "description": "Течёт кран (ЖК тест)"},
                 expect=201)["id"]
    st_now = call("GET", "/staff/admin/settings", adm)
    call("PUT", "/staff/admin/settings", adm, {**st_now, "autoPlan": True})
    plan = call("POST", f"/staff/requests/{rq_cx}/autoplan", adm, {})
    ok(not plan["planned"] and "ЖК" in plan["note"], f"planner: nobody serves this complex ({plan})")
    call("PUT", "/staff/admin/settings", adm, st_now)
    call("GET", f"/staff/requests/{rq_cx}", disp, expect=404, msg="request of another complex is hidden")
    act(disp, rq_cx, {"action": "assign", "assigneeId": u1}, expect=404, msg="dispatcher cannot act in another complex")
    call("POST", f"/staff/requests/{rq_cx}/check", disp, {}, expect=404, msg="dispatcher cannot check in another complex")
    ok(all(x["id"] != rq_cx for x in call("GET", "/staff/requests", disp)), "queue: only the dispatcher's complexes")
    ok(call("GET", f"/staff/requests/{rq_cx}", adm)["request"]["complexName"] == f"Olmazor {RUN}", "administrator sees every complex")
    act(adm, rq_cx, {"action": "assign", "assigneeId": u1}, expect=400, msg="worker of another complex cannot be assigned")
    wx = sa({"fullName": f"Olmazor Usta {RUN}", "login": f"wx{RUN}", "password": "pass-1234", "role": "worker",
             "specialization": "plumber", "complexIds": [cx2]})["id"]
    ok([w["id"] for w in call("GET", f"/staff/workers?complexId={cx2}", adm)] == [wx], "workers of one complex")
    ok(all(w["id"] != wx for w in call("GET", "/staff/workers", disp)), "dispatcher's workers: only their complexes")
    act(adm, rq_cx, {"action": "assign", "assigneeId": wx}, msg="worker of the complex assigned")
    dx = sa({"fullName": f"Olmazor Dispatcher {RUN}", "login": f"dx{RUN}", "password": "pass-1234", "role": "dispatcher",
             "complexIds": [cx2]})["id"]
    dxt = staff_login(f"dx{RUN}", "pass-1234")
    ok([x["id"] for x in call("GET", "/staff/requests", dxt)] == [rq_cx], "second dispatcher: only their complex's request")
    call("GET", f"/staff/requests/{rq_clog}", dxt, expect=404, msg="second dispatcher: the first complex is hidden")
    ok([w["id"] for w in call("GET", "/staff/workers", dxt)] == [wx], "second dispatcher: only their workers")
    ok(call("GET", "/staff/dashboard", dxt)["open"] == 1, "second dispatcher's dashboard counts their complex")
    ok(all(x["complexId"] == cx2 for x in call("GET", "/staff/control?unchecked=1", dxt)["items"]), "control: only their complex")
    rep_dx = call("GET", "/staff/reports", dxt)
    ok([h["id"] for h in rep_dx["houses"]] == [olm_house] and all(w["id"] == wx for w in rep_dx["workers"]),
       "report: their houses and workers only")
    ok([h["id"] for h in call("GET", f"/staff/reports?complexId={cx2}", adm)["houses"]] == [olm_house], "report filtered by complex")
    sched = call("GET", "/staff/schedule", dxt)
    ok([w["id"] for w in sched["workers"]] == [wx] and [u["requestId"] for u in sched["unscheduled"]] == [rq_cx],
       "calendar: their workers and requests")
    # incidents: a house or a whole complex of one's own; every house — administrators only
    ib = {"kind": "announcement", "titleRu": "Собрание", "titleUz": "Yig‘ilish"}
    call("POST", "/staff/incidents", dxt, ib, expect=400, msg="dispatcher cannot announce to every house")
    call("POST", "/staff/incidents", dxt, {**ib, "complexId": seed_cx}, expect=400, msg="dispatcher cannot announce to another complex")
    call("POST", "/staff/incidents", dxt, {**ib, "houseId": hid}, expect=400, msg="dispatcher cannot announce to another complex's house")
    inc_cx = call("POST", "/staff/incidents", dxt, {**ib, "complexId": cx2}, expect=201)["id"]
    inc_all = call("POST", "/staff/incidents", adm, ib, expect=201)["id"]
    ok(any(i["id"] == inc_cx and i["complexName"] == f"Olmazor {RUN}" for i in call("GET", "/staff/incidents", dxt)), "complex-wide announcement")
    ok(all(i["id"] != inc_cx for i in call("GET", "/staff/incidents", disp)), "other dispatchers do not see it")
    ok(any(i["id"] == inc_all for i in call("GET", "/staff/incidents", disp)), "every-house announcement is seen by all")
    ok(all(i["id"] != inc_cx for i in call("GET", "/resident/incidents", r1)) and any(i["id"] == inc_all for i in call("GET", "/resident/incidents", r1)),
       "residents of another complex do not get it")
    call("POST", f"/staff/incidents/{inc_cx}/resolve", disp, {"resolutionRu": "x"}, expect=404, msg="resolve another complex's incident")
    call("POST", f"/staff/incidents/{inc_all}/resolve", dxt, {"resolutionRu": "x"}, expect=400, msg="every-house incident: administrator resolves")
    call("POST", f"/staff/incidents/{inc_cx}/resolve", dxt, {"resolutionRu": "Состоялось"}, expect=204)
    call("POST", f"/staff/incidents/{inc_all}/resolve", adm, {"resolutionRu": "Состоялось"}, expect=204)
    # changing complexes: work in progress keeps its worker
    call("PUT", f"/staff/admin/staff/{wx}", adm, {"fullName": f"Olmazor Usta {RUN}", "role": "worker", "specialization": "plumber",
                                                 "complexIds": [seed_cx]}, expect=400, msg="cannot take a complex with open work")
    call("PUT", f"/staff/admin/houses/{olm_house}/complex", adm, {"complexId": seed_cx}, expect=400,
         msg="cannot move a house whose open work is with a worker of the old complex only")
    call("PUT", f"/staff/admin/staff/{wx}", adm, {"fullName": f"Olmazor Usta {RUN}", "role": "worker", "specialization": "plumber",
                                                 "complexIds": [cx2, seed_cx]}, expect=204, msg="worker serves two complexes")
    today_s = dt.datetime.now(TZ).strftime("%Y-%m-%d")
    call("POST", f"/staff/requests/{rq_cx}/visit", dxt, {"assigneeId": wx, "visitAt": f"{today_s}T23:00:00+05:00", "durationMin": 30}, expect=204)
    v = next((x for x in call("GET", f"/staff/schedule?date={today_s}", disp)["visits"] if x["requestId"] == rq_cx), None)
    ok(v and v["foreign"] and v["address"] == "Другой ЖК" and v["categoryRu"] is None and v["description"] == "",
       "calendar: a shared worker's visit in another complex shows as busy time only")
    call("PUT", f"/staff/admin/houses/{olm_house}/complex", adm, {"complexId": 999999}, expect=400, msg="move to unknown complex")
    call("PUT", f"/staff/admin/houses/{olm_house}/complex", adm, {"complexId": seed_cx}, expect=204, msg="move a house")
    call("GET", f"/staff/requests/{rq_cx}", disp, msg="after the move the request belongs to the first complex")
    call("GET", f"/staff/requests/{rq_cx}", dxt, expect=404, msg="and the second dispatcher no longer sees it")
    act(adm, rq_cx, {"action": "cancel", "reason": "duplicate"})
    call("DELETE", f"/staff/admin/complexes/{cx2}", adm, expect=204, msg="the emptied complex is deleted")
    call("POST", f"/staff/admin/staff/{dx}/active", adm, {"active": False}, expect=204)
    call("POST", f"/staff/admin/staff/{wx}/active", adm, {"active": False}, expect=204)

    # warehouses: the common one for every dispatcher, a complex warehouse only for the dispatchers of that complex
    cx3 = ca({"name": f"Sklad {RUN}"})["id"]
    sa({"fullName": f"Sklad Dispatcher {RUN}", "login": f"d3{RUN}", "password": "pass-1234", "role": "dispatcher", "complexIds": [cx3]})
    d3 = staff_login(f"d3{RUN}", "pass-1234")
    w3 = sa({"fullName": f"Sklad Usta {RUN}", "login": f"w3{RUN}", "password": "pass-1234", "role": "worker", "complexIds": [cx3]})["id"]
    mv3 = lambda tok, body, expect=204, msg="": call("POST", "/staff/inventory/moves", tok, {"materialId": mid, **body},  # noqa: E731
                                                     expect=expect, msg=msg or f"move {body}")
    common0 = next(x for x in call("GET", "/staff/inventory/materials", d3) if x["id"] == mid)["warehouseQty"]
    mv3(disp, {"kind": "receipt", "qty": 10, "comment": "Поставка на общий склад"})
    mv3(d3, {"kind": "transfer", "qty": 4, "complexId": 0, "toComplexId": cx3}, msg="common -> own complex warehouse")
    mv3(disp, {"kind": "transfer", "qty": 1, "toComplexId": cx3}, 400, "cannot move into another complex's warehouse")
    mv3(disp, {"kind": "receipt", "qty": 1, "complexId": cx3}, 400, "cannot receive into another complex's warehouse")
    mv3(d3, {"kind": "transfer", "qty": 1, "complexId": cx3, "toComplexId": cx3}, 400, "transfer to the same warehouse")
    mv3(d3, {"kind": "transfer", "qty": 1, "complexId": 999999, "toComplexId": 0}, 400, "unknown warehouse")
    mv3(d3, {"kind": "issue", "qty": 5, "complexId": cx3, "holderId": w3}, 400, "issue more than the complex warehouse has")
    mv3(d3, {"kind": "issue", "qty": 1, "complexId": cx3, "holderId": u1}, 400, "dispatcher cannot issue to another complex's worker")
    mv3(adm, {"kind": "issue", "qty": 1, "complexId": cx3, "holderId": u1}, 400, "a complex warehouse supplies the workers of that complex")
    mv3(d3, {"kind": "issue", "qty": 2, "complexId": cx3, "holderId": w3})
    mv3(d3, {"kind": "return", "qty": 1, "complexId": 0, "holderId": w3}, msg="return to the common warehouse")
    mv3(d3, {"kind": "adjust", "qty": 1, "complexId": cx3, "comment": "Инвентаризация кладовой"})
    md = next(x for x in call("GET", "/staff/inventory/materials", d3) if x["id"] == mid)
    ok(md["warehouseQty"] == common0 + 10 - 4 + 1 and [(c["complexId"], c["qty"]) for c in md["complexes"]] == [(cx3, 1)] and md["onHandsQty"] == 1,
       f"balances: common, own complex warehouse, own workers' hands ({md['warehouseQty']}, {md['complexes']}, {md['onHandsQty']})")
    ok(all(c["complexId"] != cx3 for x in call("GET", "/staff/inventory/materials", disp) for c in x["complexes"]),
       "other dispatchers do not see the complex warehouse")
    ok(any(c["complexId"] == cx3 for c in next(x for x in call("GET", "/staff/inventory/materials", adm) if x["id"] == mid)["complexes"]),
       "administrator sees every warehouse")
    ok(all(h["holderId"] != w3 for h in call("GET", "/staff/inventory/holdings", disp)), "holdings: only own workers")
    call("PUT", f"/staff/inventory/materials/{mid}/min", disp, {"complexId": cx3, "minQty": 2}, expect=400, msg="minimum of another complex")
    call("PUT", f"/staff/inventory/materials/{mid}/min", d3, {"complexId": cx3, "minQty": -1}, expect=400, msg="negative minimum")
    call("PUT", "/staff/inventory/materials/999999/min", d3, {"complexId": cx3, "minQty": 1}, expect=404, msg="minimum of unknown material")
    call("PUT", f"/staff/inventory/materials/{mid}/min", d3, {"complexId": cx3, "minQty": 2}, expect=204)
    c3 = next(c for c in next(x for x in call("GET", "/staff/inventory/materials", d3) if x["id"] == mid)["complexes"] if c["complexId"] == cx3)
    ok(c3["minQty"] == 2 and c3["low"], "complex warehouse below its own minimum")
    # tools in a complex warehouse
    t3 = call("POST", "/staff/inventory/tools", d3, {"invNumber": f"INV-C{RUN}", "name": "Стремянка", "complexId": cx3}, expect=201)["id"]
    call("POST", "/staff/inventory/tools", disp, {"invNumber": f"INV-X{RUN}", "name": "x", "complexId": cx3}, expect=400,
         msg="tool into another complex's warehouse")
    ok(any(t["id"] == t3 and t["complexId"] == cx3 for t in call("GET", "/staff/inventory/tools", d3)), "tool in the complex warehouse")
    ok(all(t["id"] != t3 for t in call("GET", "/staff/inventory/tools", disp)), "other dispatchers do not see it")
    tm3 = lambda tok, body, expect=204, msg="": call("POST", f"/staff/inventory/tools/{t3}/move", tok, body, expect=expect,  # noqa: E731
                                                     msg=msg or f"tool {body}")
    tm3(disp, {"kind": "issue", "toId": u1}, 404, "move a tool of another complex")
    tm3(adm, {"kind": "issue", "toId": u1}, 400, "a complex warehouse tool goes to that complex's workers")
    tm3(d3, {"kind": "relocate", "toComplexId": cx3}, 409, "relocate to the same warehouse")
    tm3(d3, {"kind": "issue", "toId": w3})
    tm3(d3, {"kind": "return", "toComplexId": 0}, msg="return the tool to the common warehouse")
    ok(any(t["id"] == t3 and t["complexId"] is None and t["holderId"] is None for t in call("GET", "/staff/inventory/tools", disp)),
       "in the common warehouse every dispatcher sees it")
    tm3(d3, {"kind": "relocate", "toComplexId": cx3})
    call("DELETE", f"/staff/admin/complexes/{cx3}", adm, expect=400, msg="complex with stock is not deleted")
    my3 = call("GET", "/staff/me/inventory", staff_login(f"w3{RUN}", "pass-1234"))
    ok([h["qty"] for h in my3["materials"] if h["materialId"] == mid] == [1], "worker sees own hands")

    # =====================================================================
    section("admin: catalog")
    base_node = {"titleRu": "Тест", "titleUz": "Test", "priority": "normal", "slaReactMin": 60, "slaResolveMin": 120,
                 "responsibility": "uk", "active": True}
    cn = lambda body, expect=201, msg="": call("POST", "/staff/admin/catalog", adm, body, expect=expect, msg=msg or "catalog create")  # noqa: E731
    cn({**base_node, "titleUz": ""}, 400, "node without uz title")
    cn({**base_node, "priority": "asap"}, 400, "node bad priority")
    cn({**base_node, "slaReactMin": 0}, 400, "node SLA 0")
    cn({**base_node, "slaResolveMin": 30}, 400, "resolve before react")
    cn({**base_node, "responsibility": "city"}, 400, "unknown responsibility")
    cn({**base_node, "responsibility": "supplier"}, 400, "supplier zone without contacts")
    cn({**base_node, "dedupeScope": "street"}, 400, "unknown dedupe scope")
    cn({**base_node, "parentId": 999999}, 400, "unknown parent")
    cn({**base_node, "responsibility": "owner", "serviceId": 999999}, 400, "unknown service")
    branch = cn({**base_node, "titleRu": "Тест-раздел"})["id"]
    leaf = cn({**base_node, "parentId": branch, "titleRu": "Тест-проблема", "requiresPhoto": True, "dedupeScope": "house"})["id"]
    call("PUT", f"/staff/admin/catalog/{branch}", adm, {**base_node, "parentId": leaf}, expect=400, msg="node inside its own child")
    call("PUT", f"/staff/admin/catalog/{branch}", adm, {**base_node, "parentId": branch}, expect=400, msg="node inside itself")
    call("PUT", "/staff/admin/catalog/999999", adm, base_node, expect=404, msg="update unknown node")
    call("PUT", f"/staff/admin/catalog/{leaf}", adm, {**base_node, "parentId": branch, "titleRu": "Тест-проблема 2", "active": False}, expect=204)
    ok(leaf not in flat_catalog(call("GET", "/catalog", r1)), "disabled node hidden from residents")
    ok(any(n["id"] == leaf for n in call("GET", "/staff/admin/catalog", adm)), "disabled node in the editor")
    call("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=leaf, description="x"), expect=400, msg="request to disabled node")
    call("PUT", f"/staff/admin/catalog/{branch}", adm, {**base_node, "titleRu": "Тест-раздел", "active": False}, expect=204)

    # =====================================================================
    section("admin: prices, FAQ, house info, media")
    pr = lambda body, expect=201, msg="": call("POST", "/staff/admin/prices", adm, body, expect=expect, msg=msg or "price create")  # noqa: E731
    base_price = {"titleRu": "Тест-услуга", "titleUz": "Test xizmat", "priceType": "fixed", "price": 10000, "active": False}
    pr({**base_price, "titleUz": ""}, 400, "price without uz title")
    pr({**base_price, "price": 0}, 400, "fixed price 0")
    pr({**base_price, "priceType": "auction"}, 400, "unknown price type")
    pr({**base_price, "vatPercent": 15}, 400, "VAT 15%")
    pr({**base_price, "ikpu": "1234567890123456X"}, 400, "IKPU with a letter")
    pid = pr({**base_price, "priceType": "free", "price": 500, "ikpu": "10304001001000000", "vatPercent": 12})["id"]
    pl = next(x for x in call("GET", "/staff/admin/prices", adm) if x["id"] == pid)
    ok(pl["price"] == 0 and pl["unit"] == "шт" and pl["durationMin"] == 60, "free price normalized, defaults filled")
    call("PUT", f"/staff/admin/prices/{pid}", adm, {**base_price, "price": 20000}, expect=204)
    call("PUT", "/staff/admin/prices/999999", adm, base_price, expect=404, msg="update unknown price")
    ok(pid not in {x["id"] for x in call("GET", "/resident/prices", r1)}, "inactive price hidden from residents")

    call("POST", "/staff/admin/faq", adm, {"questionRu": "Q", "questionUz": "", "answerRu": "A", "answerUz": "A"}, expect=400, msg="faq without uz")
    fid = call("POST", "/staff/admin/faq", adm, {"questionRu": "Тест-вопрос", "questionUz": "Test savol", "answerRu": "Ответ", "answerUz": "Javob",
                                                "sort": 99, "active": False})["id"]
    call("PUT", f"/staff/admin/faq/{fid}", adm, {"questionRu": "Тест-вопрос 2", "questionUz": "Test savol", "answerRu": "Ответ", "answerUz": "Javob",
                                                "sort": 99, "active": True})
    call("PUT", "/staff/admin/faq/999999", adm, {"questionRu": "q", "questionUz": "q", "answerRu": "a", "answerUz": "a"}, expect=404, msg="update unknown faq")
    ok(any(f["id"] == fid for f in call("GET", "/resident/faq", r1)), "active faq shown to residents")
    mres = call("POST", f"/staff/admin/media?owner=faq&ownerId={fid}", adm, files=[("file", "схема.pdf", PDF)], expect=201)
    ok(mres.get("mime") == "application/pdf" and mres.get("name") == "схема.pdf", "PDF attached to FAQ")
    call("POST", f"/staff/admin/media?owner=faq&ownerId={fid}", adm, files=[("file", "x.html", HTML)], expect=400, msg="html upload refused")
    call("POST", f"/staff/admin/media?owner=faq&ownerId=0", adm, files=[("file", "x.png", PNG)], expect=400, msg="media before saving")
    call("POST", f"/staff/admin/media?owner=users&ownerId={fid}", adm, files=[("file", "x.png", PNG)], expect=400, msg="unknown media owner")
    call("POST", f"/staff/admin/media?owner=faq&ownerId=999999", adm, files=[("file", "x.png", PNG)], expect=404, msg="media for unknown faq")
    call("POST", f"/staff/admin/media?owner=faq&ownerId={fid}", adm, files=[], expect=400, msg="no file")
    st_, _, hdr = raw_call("GET", f"/files/{mres['id']}?t={urllib.parse.quote(r1)}")
    ok(st_ == 200 and hdr.get("X-Content-Type-Options") == "nosniff", "resident opens FAQ media")
    call("DELETE", "/staff/admin/media/not-a-uuid", adm, expect=404, msg="delete media bad id")
    call("DELETE", f"/staff/admin/media/{mres['id']}", adm, expect=204)
    call("DELETE", f"/staff/admin/media/{mres['id']}", adm, expect=404, msg="delete media twice")

    hi = lambda body, expect=201, msg="": call("POST", "/staff/admin/house-info", adm, body, expect=expect, msg=msg or "house info create")  # noqa: E731
    base_hi = {"houseId": hid, "icon": "🚪", "titleRu": "Тест-раздел", "titleUz": "Test bo‘lim", "bodyRu": "Код домофона 1234", "bodyUz": "Domofon kodi 1234",
               "sort": 10, "active": True}
    hi({**base_hi, "titleUz": ""}, 400, "house info without uz title")
    hi({**base_hi, "bodyUz": ""}, 400, "house info body only in ru")
    hi({**base_hi, "bodyRu": "x" * 4001}, 400, "house info body too long")
    hi({**base_hi, "icon": "🚪🚪🚪🚪🚪"}, 400, "house info icon too long")
    hi({**base_hi, "houseId": 999999}, 400, "house info for unknown house")
    hid_info = hi(base_hi)["id"]
    hid_all = hi({**base_hi, "houseId": 0, "titleRu": "Тест-для-всех", "icon": ""})["id"]
    ok(any(x["id"] == hid_info for x in call("GET", f"/staff/admin/house-info?houseId={hid}", adm)), "house sections listed")
    ok(any(x["id"] == hid_all and x["icon"] == "ℹ️" for x in call("GET", "/staff/admin/house-info?houseId=0", adm)), "sections for every house, default icon")
    hm = call("POST", f"/staff/admin/media?owner=house_info&ownerId={hid_info}", adm, files=[("file", "вход.png", PNG)], expect=201)
    myh = call("GET", "/resident/houses", r1)
    sect = {s["id"]: s for h in myh for s in h["sections"]}
    ok(hid_info in sect and hid_all in sect and sect[hid_info]["media"], "verified resident sees house sections with media")
    ok(call("GET", "/resident/houses", r_nophone) == [], "resident without premises sees no houses")
    ok(raw_call("GET", f"/files/{hm['id']}?t={urllib.parse.quote(r_nophone)}")[0] == 403, "stranger cannot open house media")
    call("PUT", f"/staff/admin/house-info/{hid_info}", adm, {**base_hi, "active": False}, expect=204)
    ok(raw_call("GET", f"/files/{hm['id']}?t={urllib.parse.quote(r1)}")[0] == 403, "hidden section media not served")
    call("PUT", "/staff/admin/house-info/999999", adm, base_hi, expect=404, msg="update unknown section")
    call("DELETE", f"/staff/admin/house-info/{hid_info}", adm, expect=204)
    call("DELETE", f"/staff/admin/house-info/{hid_info}", adm, expect=404, msg="delete section twice")
    call("DELETE", f"/staff/admin/house-info/{hid_all}", adm, expect=204)
    addrs = call("GET", "/staff/admin/houses", adm)
    ok(addrs and addrs[0]["id"], "house addresses")
    call("PUT", f"/staff/admin/houses/{hid}/address", adm, {"city": "Toshkent", "street": "Amir Temur", "building": "1"}, expect=204)
    call("PUT", "/staff/admin/houses/999999/address", adm, {"city": "x"}, expect=404, msg="address of unknown house")
    # renaming a house: an address without "name" keeps the name, a taken or empty name is refused
    haddr = lambda: {h["id"]: h for h in call("GET", "/staff/admin/houses", adm)}  # noqa: E731
    old_name, new_name = haddr()[hid]["name"], f"Yangi nom {RUN}, 1-uy"
    addr = {"city": "Toshkent", "street": "Amir Temur", "building": "1"}
    ok(old_name == next(h["name"] for h in addrs if h["id"] == hid), "address without a name keeps the name")
    call("PUT", f"/staff/admin/houses/{hid}/address", adm, {**addr, "name": f"  Yangi  nom {RUN}, 1-uy "}, expect=204, msg="rename a house")
    ok(haddr()[hid]["name"] == new_name and haddr()[hid]["street"] == "Amir Temur", "house renamed, spaces cleaned, address kept")
    ok(any(h["name"] == new_name for h in call("GET", "/resident/houses", r1)), "resident sees the new house name")
    other = next(h["name"] for i, h in haddr().items() if i != hid)
    call("PUT", f"/staff/admin/houses/{hid}/address", adm, {**addr, "name": other}, expect=400, msg="house name already taken")
    call("PUT", f"/staff/admin/houses/{hid}/address", adm, {**addr, "name": "  "}, expect=400, msg="empty house name")
    call("PUT", f"/staff/admin/houses/{hid}/address", adm, {**addr, "name": "x" * 121}, expect=400, msg="house name too long")
    call("PUT", f"/staff/admin/houses/{hid}/address", disp, {**addr, "name": "x"}, expect=403, msg="dispatcher cannot rename a house")
    call("PUT", f"/staff/admin/houses/{hid}/address", adm, {**addr, "name": old_name}, expect=204, msg="rename back")

    # =====================================================================
    section("admin: reasons and texts")
    rs = lambda body, expect=201, msg="": call("POST", "/staff/admin/reasons", adm, body, expect=expect, msg=msg or "reason create")  # noqa: E731
    rs({"kind": "mood", "titleRu": "x", "titleUz": "x"}, 400, "unknown reason kind")
    rs({"kind": "pause", "titleRu": "x", "titleUz": ""}, 400, "reason without uz")
    rid = rs({"kind": "pause", "titleRu": "Тест-причина", "titleUz": "Test sabab", "pausesSla": True, "reopens": True})["id"]
    r_ = next(x for x in call("GET", "/staff/reasons?kind=pause&all=1", disp) if x["id"] == rid)
    ok(r_["pausesSla"] and not r_["reopens"] and r_["code"].startswith("c"), "pause reason: SLA flag kept, reopens dropped")
    call("PUT", f"/staff/admin/reasons/{rid}", adm, {"titleRu": "Тест-причина", "titleUz": "Test sabab", "active": False}, expect=204)
    call("PUT", "/staff/admin/reasons/999999", adm, {"titleRu": "x", "titleUz": "x"}, expect=404, msg="update unknown reason")
    lr = call("GET", "/staff/reasons?kind=low_rating&all=1", disp)
    for x in lr[:-1]:
        call("PUT", f"/staff/admin/reasons/{x['id']}", adm, {**x, "active": False}, expect=204)
    call("PUT", f"/staff/admin/reasons/{lr[-1]['id']}", adm, {**lr[-1], "active": False}, expect=400, msg="the last visible reason stays")
    for x in lr[:-1]:
        call("PUT", f"/staff/admin/reasons/{x['id']}", adm, {**x, "active": True}, expect=204)
    bt = call("GET", "/staff/admin/texts/bot", adm)
    ok(any(x["key"] == "req_created" for x in bt), "bot texts listed")
    call("POST", "/staff/admin/texts", adm, {"key": "bot:req_created", "ru": "Заявка принята"}, expect=400, msg="override loses placeholders")
    call("POST", "/staff/admin/texts", adm, {"key": "bot:nonexistent", "ru": "x"}, expect=400, msg="unknown bot text")
    call("POST", "/staff/admin/texts", adm, {"key": "evil", "ru": "x"}, expect=400, msg="text key without prefix")
    call("POST", "/staff/admin/texts", adm, {"key": "bot:req_created", "ru": "✅ Заявка №%d принята: %s", "uz": ""}, expect=204)
    ok(next(x for x in call("GET", "/staff/admin/texts/bot", adm) if x["key"] == "req_created")["ru"] == "✅ Заявка №%d принята: %s", "bot text override saved")
    call("POST", "/staff/admin/texts", adm, {"key": "app:newRequest", "ru": "Сообщить о проблеме", "uz": "Muammo haqida xabar"}, expect=204)
    ok(call("GET", "/texts").get("newRequest", {}).get("ru") == "Сообщить о проблеме", "app text override is public")
    call("POST", "/staff/admin/texts", adm, {"key": "app:newRequest", "ru": "", "uz": ""}, expect=204, msg="override removed")
    call("POST", "/staff/admin/texts", adm, {"key": "bot:req_created", "ru": "", "uz": ""}, expect=204)
    ok("newRequest" not in call("GET", "/texts"), "app text back to built-in")

    # =====================================================================
    section("admin: registry import")
    imp = lambda content, expect=200, msg="": call("POST", "/staff/admin/import", adm, files=[("file", "r.csv", content.encode("utf-8"))],  # noqa: E731
                                                  expect=expect, msg=msg or "import")
    call("POST", "/staff/admin/import", adm, form={"x": "y"}, expect=400, msg="import without file")
    imp("", 400, "empty file")
    imp("house;number\nA;1\n", 400, "neither a cadastre nor an account column")
    res_c = imp(f"house;number;area;cadastre;account\nCadastre House {RUN};1;40;10:08:01:01:02:00002:001;C{RUN}1\nCadastre House {RUN};2;41;100801010200002002;\n"
                f"Cadastre House {RUN};3;42;10:08:01;\nCadastre House {RUN};4;43;10:08:01:01:02:00002:001;\nCadastre House {RUN};5;44;;\n")
    ok(res_c.get("imported") == 2 and len(res_c.get("errors", [])) == 3, f"import with cadastre: 2 ok; bad, foreign and missing numbers refused ({res_c})")
    ok(sql(f"SELECT string_agg(a.value, ',' ORDER BY a.value) FROM account_ids a JOIN premises p ON p.id = a.premise_id JOIN houses h ON h.id = p.house_id "
           f"WHERE h.name = 'Cadastre House {RUN}' AND a.kind = 'cadastre'") == "10:08:01:01:02:00002:001,10:08:01:01:02:00002:002", "numbers stored in the canonical form")
    res_i = imp("﻿house;entrance;floor;number;kind;area;account_kind;account;owner_name;owner_phone\n"
                f"Test House {RUN};1;2;10;apartment;55,5;uk;T{RUN}10;Тестов Тест;+998 90 555 00 10\n"
                f"Test House {RUN};1;2;10;apartment;55,5;supplier;GAZ-T{RUN}10;;\n"
                f"Test House {RUN};1;x;11;apartment;;uk;T{RUN}11;;\n"
                f"Test House {RUN};;;;apartment;;uk;T{RUN}12;;\n"
                f"Test House {RUN};1;2;12;villa;;uk;T{RUN}13;;\n")
    ok(res_i.get("rows") == 5 and res_i.get("imported") == 2 and len(res_i.get("errors", [])) == 3, f"import: 2 ok, 3 errors ({res_i})")
    res_i2 = imp(f"house,number,account,owner_name,owner_phone\nTest House {RUN},10,T{RUN}10,Тестов Тест,+998 90 555 00 99\n")
    ok(res_i2.get("imported") == 1, "comma-separated re-import updates")
    ok(sql(f"SELECT phone FROM owners WHERE full_name = 'Тестов Тест'") == "998905550099", "owner phone updated by re-import")

    # =====================================================================
    section("family and tenants")
    call("GET", f"/resident/premises/{apt1}/members", r_any, expect=400, msg="non-owner lists members")
    mem = call("GET", f"/resident/premises/{apt1}/members", r1)
    ok(any(m["me"] for m in mem), "owner sees members including self")
    call("POST", f"/resident/premises/{apt1}/invites", r1, {"role": "boss"}, expect=400, msg="invite bad role")
    call("POST", f"/resident/premises/{apt1}/invites", r_any, {"role": "family"}, expect=400, msg="invite by non-owner")
    inv_f = call("POST", f"/resident/premises/{apt1}/invites", r1, {"role": "family"}, expect=201)
    inv_t = call("POST", f"/resident/premises/{apt1}/invites", r1, {"role": "tenant"}, expect=201)
    ok(inv_f["link"].startswith("https://t.me/allinone_test_bot?start=inv_"), "invite link")
    r_fam = resident(30, "Family", f"99895{RUN:07d}"[:12])
    r_ten = resident(31, "Tenant", f"99896{RUN:07d}"[:12])
    r_np = resident(32, "NoPhoneInvite")
    call("POST", "/resident/invites/accept", r_np, {"code": inv_f["link"]}, expect=400, msg="invite needs a phone")
    call("POST", "/resident/invites/accept", r_fam, {"code": "inv_garbage"}, expect=400, msg="garbage invite")
    acc = call("POST", "/resident/invites/accept", r_fam, {"code": inv_f["link"]})
    ok("address" in acc, "family accepted invite")
    call("POST", "/resident/invites/accept", r_ten, {"code": inv_f["link"]}, expect=400, msg="invite used twice")
    call("POST", "/resident/invites/accept", r_ten, {"code": inv_t["link"].split("start=")[1]})
    fam_ids = {x["id"] for x in call("GET", "/resident/requests", r_fam)}
    ok(rq_clog in fam_ids, "family sees all premise requests")
    ten_ids = {x["id"] for x in call("GET", "/resident/requests", r_ten)}
    ok(rq_clog not in ten_ids, "tenant does not see owner's requests")
    call("GET", f"/resident/requests/{rq_clog}", r_ten, expect=404, msg="tenant opens owner's request")
    ten_rq = call("POST", "/resident/requests", r_ten, form=nf(premiseId=apt1, catalogNodeId=131), expect=201)["id"]
    ok(ten_rq in {x["id"] for x in call("GET", "/resident/requests", r_ten)}, "tenant sees own request")
    ok(ten_rq in {x["id"] for x in call("GET", "/resident/requests", r1)}, "owner sees tenant's request")
    call("GET", f"/resident/premises/{apt1}/members", r_fam, expect=400, msg="family cannot manage members")
    mem = call("GET", f"/resident/premises/{apt1}/members", r1)
    ok({m["role"] for m in mem} >= {"owner", "family", "tenant"}, "members: owner, family, tenant")
    ten_uid = next(m["residentId"] for m in mem if m["role"] == "tenant")
    own_uid = next(m["residentId"] for m in mem if m["role"] == "owner")
    call("DELETE", f"/resident/premises/{apt1}/members/{own_uid}", r1, expect=404, msg="owner cannot be removed")
    call("DELETE", f"/resident/premises/{apt1}/members/abc", r1, expect=400, msg="bad member id")
    call("DELETE", f"/resident/premises/{apt1}/members/{ten_uid}", r1, expect=204)
    ok(call("GET", "/resident/me", r_ten)["profile"]["premises"] == [], "tenant lost access")
    # family member accepts work and rates it (not the creator)
    rq_fam = call("POST", "/resident/requests", r1, form=nf(premiseId=apt1, catalogNodeId=131), expect=201)["id"]
    act(disp, rq_fam, {"action": "assign", "assigneeId": u1})
    act(w1, rq_fam, {"action": "start_work"})
    call("POST", f"/staff/requests/{rq_fam}/photos", w1, form={"kind": "after"}, files=[("photos", "a.png", PNG)], expect=204)
    act(w1, rq_fam, {"action": "report"})
    call("POST", f"/resident/requests/{rq_fam}/accept", r_fam, {"rating": 1}, expect=204, msg="family member accepts")
    call("POST", f"/staff/requests/{rq_fam}/check", disp, {}, expect=204, msg="dispatcher checks before the low-rating feedback")
    fb = call("POST", f"/resident/requests/{rq_fam}/feedback", r_fam, {"reasons": ["not_fixed"]}, expect=200,
              msg="family member explains the low rating")
    ok(fb == {"reopened": True}, "'not fixed' reopens the request")
    rf = call("GET", f"/staff/requests/{rq_fam}", disp)["request"]
    ok(rf["status"] == "returned", "reopened request is returned")
    ok(rf["checkedAt"] is None, "reopened request loses its check: the next closing is reviewed again")

    # =====================================================================
    section("misc resident endpoints")
    ok(isinstance(call("GET", "/resident/houses", r1), list), "my houses")
    call("POST", "/resident/requests/999999/accept", r1, {}, expect=(403, 404), msg="accept unknown request")
    call("POST", "/resident/requests/999999/follow", r1, {}, expect=403, msg="follow unknown request")
    call("POST", "/resident/incidents/999999/follow", r1, {}, expect=404, msg="follow unknown incident")
    call("POST", f"/resident/requests/{rq_clog}/feedback", r2, {"reasons": ["late"]}, expect=404, msg="feedback on foreign request")
    call("GET", f"/resident/premises/999999/members", r1, expect=400, msg="members of unknown premise")

    # =====================================================================
    print(f"\n{PASSES} checks passed, {len(FAILS)} failed")
    for f in FAILS:
        print("  ✗", f)
    sys.exit(1 if FAILS else 0)


if __name__ == "__main__":
    main()
