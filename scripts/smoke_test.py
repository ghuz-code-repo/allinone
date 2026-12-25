"""End-to-end smoke test of the MVP API.

Requires the stack running with SEED_DEMO=true (DEV_AUTH may be on or off):
    docker compose up --build
    python scripts/smoke_test.py [base_url] [admin_password]
Residents sign in with Telegram initData signed by TELEGRAM_BOT_TOKEN from .env (never printed);
the phone, which normally comes from the bot's contact button, is written to the database directly.
Against an isolated backend (see api_full_test.py) set SMOKE_DB=allinone_test and SMOKE_BOT_TOKEN=<its bot token>.
"""
import hashlib
import hmac
import io
import json
import os
import subprocess
import sys
import time
import urllib.parse
import urllib.error
import urllib.request
import uuid

BASE = (sys.argv[1] if len(sys.argv) > 1 else "http://localhost:8090").rstrip("/") + "/api"
ADMIN_PASSWORD = sys.argv[2] if len(sys.argv) > 2 else "change-me-admin"
RUN = uuid.uuid4().int % 10_000_000  # unique Telegram ids per run

# 1x1 PNG
PNG = bytes.fromhex(
    "89504e470d0a1a0a0000000d49484452000000010000000108060000001f15c489"
    "0000000d49444154789c6360f8cf00000301010018dd8db40000000049454e44ae426082"
)


def call(method, path, token=None, body=None, files=None, expect=200):
    headers = {}
    data = None
    if token:
        headers["Authorization"] = f"Bearer {token}"
    if files is not None:
        boundary = uuid.uuid4().hex
        buf = io.BytesIO()
        for k, v in (body or {}).items():
            buf.write(f'--{boundary}\r\nContent-Disposition: form-data; name="{k}"\r\n\r\n{v}\r\n'.encode())
        for field, name, content in files:
            buf.write(f'--{boundary}\r\nContent-Disposition: form-data; name="{field}"; filename="{name}"\r\n'
                      f"Content-Type: application/octet-stream\r\n\r\n".encode())
            buf.write(content + b"\r\n")
        buf.write(f"--{boundary}--\r\n".encode())
        data = buf.getvalue()
        headers["Content-Type"] = f"multipart/form-data; boundary={boundary}"
    elif body is not None:
        data = json.dumps(body).encode()
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(BASE + path, data=data, method=method, headers=headers)
    try:
        with urllib.request.urlopen(req) as r:
            status, raw = r.status, r.read()
    except urllib.error.HTTPError as e:
        status, raw = e.code, e.read()
    expected = expect if isinstance(expect, tuple) else (expect,)
    if status not in expected:
        raise AssertionError(f"{method} {path}: HTTP {status}, expected {expect}: {raw[:300]!r}")
    if raw and raw[:1] in (b"{", b"["):
        return json.loads(raw)
    return raw


def step(msg):
    print(f"  ✓ {msg}")


ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def bot_token():
    if os.environ.get("SMOKE_BOT_TOKEN"):
        return os.environ["SMOKE_BOT_TOKEN"]
    with open(os.path.join(ROOT, ".env"), encoding="utf-8") as f:
        for line in f:
            k, _, v = line.partition("=")
            if k.strip() == "TELEGRAM_BOT_TOKEN":
                return v.strip()
    raise SystemExit("TELEGRAM_BOT_TOKEN not found in .env")


def init_data(user):
    fields = {"auth_date": str(int(time.time())), "user": json.dumps(user, separators=(",", ":"))}
    check = "\n".join(f"{k}={fields[k]}" for k in sorted(fields))
    secret = hmac.new(b"WebAppData", bot_token().encode(), hashlib.sha256).digest()
    fields["hash"] = hmac.new(secret, check.encode(), hashlib.sha256).hexdigest()
    return urllib.parse.urlencode(fields)


def sql(query):
    subprocess.run(["docker", "compose", "exec", "-T", "db", "psql", "-U", "allinone", "-d", os.environ.get("SMOKE_DB", "allinone"), "-tAc", query],
                   cwd=ROOT, capture_output=True, text=True, check=True)


def resident(tid, name, phone):
    tid = 980_000_000_000 + tid  # outside the range of real Telegram ids
    tok = call("POST", "/auth/telegram", body={"initData": init_data({"id": tid, "first_name": name, "language_code": "ru"})})["token"]
    digits = "".join(c for c in phone if c.isdigit())
    sql(f"UPDATE tg_users SET phone = '{digits}' WHERE telegram_id = {tid}")
    call("GET", "/resident/requests", tok, expect=403)  # closed until the privacy policy is accepted
    call("POST", "/resident/privacy/accept", tok, {"version": call("GET", "/privacy")["version"]}, expect=204)
    return tok


def cad(flat, sep=":"):
    """Cadastral number of a premise of the demo house, see backend/internal/db/seed/demo.sql."""
    return f"10:08:01:01:01:00001{sep}{flat:03d}"


TEMP_WORKERS: list[str] = []


def cleanup():
    """Return what the temporary workers hold and switch them off; hide test price items from residents."""
    sql("UPDATE services SET active = false WHERE title_ru LIKE 'Смоук-услуга %' AND active")
    sql("DELETE FROM reasons WHERE title_ru LIKE 'Смоук %' AND NOT builtin")
    sql("DELETE FROM house_info WHERE title_ru LIKE 'Смоук %'")
    sql("DELETE FROM faq WHERE question_ru LIKE 'Смоук %' AND NOT active")
    if not TEMP_WORKERS:
        return
    logins = ",".join(f"'{x}'" for x in TEMP_WORKERS)
    sql(f"""WITH h AS (DELETE FROM stock s USING staff st WHERE s.holder_id = st.id AND st.login IN ({logins})
                       RETURNING s.material_id, s.qty)
            UPDATE stock w SET qty = w.qty + h.qty FROM h WHERE w.material_id = h.material_id AND w.holder_id IS NULL""")
    sql(f"UPDATE staff SET active = false WHERE login IN ({logins})")


SETTINGS0: dict = {}


def restore_settings():
    """The run switches automatic planning off (the old steps plan by hand); put the admin's settings back."""
    if SETTINGS0:
        tok = call("POST", "/auth/staff", body={"login": "admin", "password": ADMIN_PASSWORD})["token"]
        call("PUT", "/staff/admin/settings", tok, SETTINGS0)


def main():
    print(f"Smoke test against {BASE}")
    call("GET", "/health")
    step("health")
    adm0 = call("POST", "/auth/staff", body={"login": "admin", "password": ADMIN_PASSWORD})["token"]
    SETTINGS0.update(call("GET", "/staff/admin/settings", adm0))
    call("PUT", "/staff/admin/settings", adm0, {**SETTINGS0, "autoPlan": False})

    # --- resident 1: phone matches owner -> linked with all owner's premises
    r1 = resident(RUN * 10 + 1, "Aziz", "+998 90 111-22-33")
    assert call("POST", "/resident/link", r1, {"cadastre": "10 08 01 01 01 00001 001"})["status"] == "linked"
    me = call("GET", "/resident/me", r1)["profile"]
    assert len(me["premises"]) == 2 and all(p["verified"] for p in me["premises"]), me
    step("login by cadastral number + phone match links all owner's premises (apartment + parking)")

    # the old 21-digit form of the same premise works too; a personal account does not
    r1b = resident(RUN * 10 + 2, "Aziz2", "+998901112233")
    assert call("POST", "/resident/link", r1b, {"cadastre": "100001"})["status"] == "bad_format"
    assert call("POST", "/resident/link", r1b, {"cadastre": "10:08:01:01:01:5001:0001:001"})["status"] == "linked"
    step("login by the old form of the cadastral number; a personal account is refused")

    # --- resident 2: the phone is not in the registry -> the dispatcher checks the documents
    r2 = resident(RUN * 10 + 3, "Dilnoza", f"+99891{RUN:07d}")
    # premise 3: owner without phone in the demo registry (a previous run may have saved one)
    first = call("POST", "/resident/link", r2, {"cadastre": cad(3)})["status"]
    assert first in ("failed", "linked"), first
    if first == "failed":
        call("POST", "/resident/verification", r2, {"cadastre": cad(3)})
        v2 = next(x for x in call("GET", "/staff/verifications", adm0) if x["accountInput"] == cad(3) and x["phone"] == f"99891{RUN:07d}")
        call("POST", f"/staff/verifications/{v2['id']}", adm0, {"approve": True, "role": "owner", "savePhone": True}, expect=204)
    step("the phone does not match: the dispatcher opens the access by the documents")

    # --- resident 3: unknown number -> the same answer, then dispatcher verification
    r3 = resident(RUN * 10 + 4, "Guest", f"+99892{RUN:07d}")
    assert call("POST", "/resident/link", r3, {"cadastre": cad(999)})["status"] == "failed"
    assert call("POST", "/resident/link", r3, {"cadastre": cad(6)})["status"] == "failed"
    call("POST", "/resident/verification", r3, {"cadastre": cad(6)})
    me3 = call("GET", "/resident/me", r3)["profile"]
    assert len(me3["premises"]) == 1 and not me3["premises"][0]["verified"]
    step("an unknown number and a foreign one answer the same; verification request, limited access")

    # --- catalog and request creation
    catalog = call("GET", "/catalog", r1)
    flat = {}

    def walk(nodes):
        for n in nodes:
            flat[n["id"]] = n
            walk(n.get("children") or [])

    walk(catalog)
    assert 102 in flat and 101 in flat
    premise = next(p for p in me["premises"] if p["kind"] == "apartment")["id"]
    call("POST", "/resident/requests", r1, {"premiseId": premise, "catalogNodeId": 101}, files=[], expect=400)
    step("photo-required category rejects request without photo")
    req_id = call("POST", "/resident/requests", r1,
                  {"premiseId": premise, "catalogNodeId": 102, "description": "Засор на кухне", "urgent": "no"},
                  files=[("photos", "p.png", PNG)], expect=201)["id"]
    call("POST", "/resident/requests", r1, {"premiseId": 999999, "catalogNodeId": 102}, files=[], expect=403)
    step(f"request #{req_id} created; foreign premise rejected")

    # --- dispatcher assigns
    d = call("POST", "/auth/staff", body={"login": "dispatcher", "password": "dispatcher123"})["token"]
    # Temporary workers: the demo ones (usta1/usta2) may be bound to a real Telegram account,
    # and the test must not spam it. They are switched off at the end.
    adm = call("POST", "/auth/staff", body={"login": "admin", "password": ADMIN_PASSWORD})["token"]
    all_cx = [c["id"] for c in call("GET", "/staff/complexes", adm)]  # temporary workers serve every complex
    for suffix, spec in (("a", "plumber"), ("b", "electrician")):
        call("POST", "/staff/admin/staff", adm, {"fullName": f"Smoke {suffix.upper()} {RUN}", "login": f"smoke_{suffix}{RUN}",
                                                  "password": "smoke-pass-1", "role": "worker", "specialization": spec,
                                                  "complexIds": all_cx}, expect=201)
    TEMP_WORKERS.extend([f"smoke_a{RUN}", f"smoke_b{RUN}"])
    queue = call("GET", "/staff/requests?status=new", d)
    assert any(r["id"] == req_id for r in queue)
    workers = call("GET", "/staff/workers", d)
    usta1 = next(w for w in workers if w["login"] == f"smoke_a{RUN}")
    call("POST", f"/staff/requests/{req_id}/action", d, {"action": "assign", "assigneeId": usta1["id"]}, expect=204)
    step("dispatcher assigned usta1")

    # --- worker executes
    w = call("POST", "/auth/staff", body={"login": f"smoke_a{RUN}", "password": "smoke-pass-1"})["token"]
    assert any(r["id"] == req_id for r in call("GET", "/staff/requests", w))
    w2 = call("POST", "/auth/staff", body={"login": f"smoke_b{RUN}", "password": "smoke-pass-1"})["token"]
    call("GET", f"/staff/requests/{req_id}", w2, expect=404)
    call("POST", f"/staff/requests/{req_id}/action", w2, {"action": "accept"}, expect=403)
    step("other worker cannot see or act on the request")
    for action in ("accept", "en_route", "on_site", "start_work"):
        call("POST", f"/staff/requests/{req_id}/action", w, {"action": action}, expect=204)
    call("POST", f"/staff/requests/{req_id}/action", w, {"action": "pause", "reason": "no_access"}, expect=204)
    call("POST", f"/staff/requests/{req_id}/action", w, {"action": "resume"}, expect=204)
    call("POST", f"/staff/requests/{req_id}/action", w, {"action": "report"}, expect=400)
    call("POST", f"/staff/requests/{req_id}/photos", w, {"kind": "after"}, files=[("photos", "a.png", PNG)], expect=204)
    call("POST", f"/staff/requests/{req_id}/action", w, {"action": "report", "comment": "Прочистил сифон"}, expect=204)
    step("worker: accept → en route → on site → work → pause/resume → report (photo required)")

    # --- the report goes straight to the resident; the dispatcher may send it back after a call
    assert call("GET", f"/staff/requests/{req_id}", d)["request"]["status"] == "resident_review"
    call("POST", f"/staff/requests/{req_id}/action", d, {"action": "approve"}, expect=400)  # no approval step
    call("POST", f"/staff/requests/{req_id}/action", d, {"action": "rework"}, expect=400)
    call("POST", f"/staff/requests/{req_id}/action", d, {"action": "rework", "comment": "Житель по телефону: течёт"}, expect=204)
    call("POST", f"/staff/requests/{req_id}/action", w, {"action": "report"}, expect=204)
    step("report → resident review at once; dispatcher rework after a call → report again")

    # --- resident rejects, dispatcher reassigns, ... resident accepts
    detail = call("GET", f"/resident/requests/{req_id}", r1)
    assert detail["status"] == "resident_review"
    file_id = detail["attachments"][0]["id"]
    call("GET", f"/files/{file_id}?t={r1}")
    call("GET", f"/files/{file_id}?t={r3}", expect=403)
    step("attachments visible to owner, hidden from other residents")
    call("POST", f"/resident/requests/{req_id}/reject", r1, {"comment": "Всё ещё течёт"}, expect=204)
    call("POST", f"/staff/requests/{req_id}/action", d, {"action": "assign", "assigneeId": usta1["id"]}, expect=204)
    for action in ("start_work", "report"):
        call("POST", f"/staff/requests/{req_id}/action", w, {"action": action}, expect=204)
    call("POST", f"/resident/requests/{req_id}/accept", r1, {"rating": 5, "comment": "Спасибо"}, expect=204)
    final = call("GET", f"/staff/requests/{req_id}", d)["request"]
    assert final["status"] == "closed" and final["rating"] == 5 and final["reopenCount"] == 2 and final["checkedAt"] is None, final
    step("resident remark → reassign → accept with rating 5 → closed (reopenCount=2)")
    assert any(x["id"] == req_id and x["closedBy"] == "resident_accept" for x in call("GET", "/staff/control", d)["items"])
    call("POST", f"/staff/requests/{req_id}/check", w, expect=403)  # no body: refused before it is read
    call("POST", f"/staff/requests/{req_id}/check", d, {"remark": "Убрать мусор после работ"}, expect=204)
    assert call("GET", f"/staff/requests/{req_id}", w)["request"]["checkRemark"] == "Убрать мусор после работ"
    assert call("GET", f"/resident/requests/{req_id}", r1)["checkRemark"] is None
    step("control: closed request reviewed by the dispatcher afterwards, remark to the worker, hidden from the resident")

    call("POST", f"/staff/requests/{req_id}/action", d, {"action": "cancel", "comment": "x"}, expect=409)
    step("closed request cannot be cancelled")

    # lists are JSON arrays, never null (null blanked the worker screens)
    closed = call("GET", f"/staff/requests/{req_id}", w)
    assert closed["workerActions"] == [] and isinstance(closed["request"]["events"], list), closed["workerActions"]
    call("POST", "/staff/me/language", w, {"language": "uz"}, expect=204)
    assert call("GET", "/staff/me", w)["language"] == "uz"
    call("POST", "/staff/me/language", w, {"language": "ru"}, expect=204)
    call("POST", "/auth/staff-telegram", body={"initData": "user=%7B%22id%22%3A1%7D&hash=00"}, expect=401)
    step("closed request: workerActions=[]; staff language switch; forged Telegram staff login rejected")

    # --- verification queue
    pending = call("GET", "/staff/verifications", d)
    v = next(x for x in pending if x["accountInput"] == cad(6) and x["phone"] == f"99892{RUN:07d}")
    call("POST", f"/staff/verifications/{v['id']}", d, {"approve": True, "role": "owner", "savePhone": True}, expect=204)
    me3 = call("GET", "/resident/me", r3)["profile"]
    assert me3["premises"][0]["verified"]
    step("dispatcher approved verification")

    # --- verification of a number missing from the registry: the dispatcher adds the premise by hand
    new_cad = f"10:09:01:01:01:{RUN % 100000:05d}:{RUN // 100000 + 1:03d}"
    r5 = resident(RUN * 10 + 5, "Newcomer", f"+99893{RUN:07d}")
    assert call("POST", "/resident/link", r5, {"cadastre": new_cad})["status"] == "failed"
    call("POST", "/resident/verification", r5, {"cadastre": new_cad})
    v5 = next(x for x in call("GET", "/staff/verifications", d) if x["accountInput"] == new_cad)
    assert v5["premiseId"] is None
    new_premise = {"houseId": 1, "entrance": "2", "floor": "3", "number": f"N{RUN}", "kind": "apartment", "area": "45,5",
                   "cadastre": cad(1), "ownerName": "Newcomer Owner"}
    call("POST", "/staff/premises", d, new_premise, expect=400)  # this number already belongs to flat 1
    call("POST", "/staff/premises", w, {**new_premise, "cadastre": new_cad}, expect=403)
    added = call("POST", "/staff/premises", d, {**new_premise, "cadastre": new_cad}, expect=201)
    assert added["number"] == f"N{RUN}" and new_cad in added["cadastre"], added
    call("POST", f"/staff/verifications/{v5['id']}", d, {"approve": True, "premiseId": added["id"], "role": "owner", "savePhone": True}, expect=204)
    p5 = call("GET", "/resident/me", r5)["profile"]["premises"]
    assert [(x["id"], x["verified"]) for x in p5] == [(added["id"], True)], p5
    step("unknown number: dispatcher adds the premise to the registry from the card (duplicate number refused) and approves")

    # --- dispatcher: request by phone call, premise search
    found = call("GET", "/staff/premises?q=%2B998935556677", d)
    assert found and found[0]["number"] == "2", found
    call_id = call("POST", "/staff/requests", d,
                   {"premiseId": found[0]["id"], "description": "Звонок: не работает домофон", "priority": "urgent",
                    "contactPhone": "+998935556677"}, expect=201)["id"]
    step(f"premise found by phone; request #{call_id} created by call")

    # --- admin import
    if adm:
        csv_data = ("house;entrance;floor;number;kind;area;account_kind;account;owner_name;owner_phone\n"
                    f"Smoke house {RUN};1;2;7;apartment;40,5;uk;SM-{RUN};Smoke Owner;901234567\n"
                    f"Smoke house {RUN};1;2;7;apartment;;supplier;GZ-{RUN};;\n"
                    f"Smoke house {RUN};1;x;8;apartment;;uk;SM2-{RUN};;\n").encode()
        res = call("POST", "/staff/admin/import", adm, {}, files=[("file", "r.csv", csv_data)])
        assert res["imported"] == 2 and len(res["errors"]) == 1, res
        call("POST", "/staff/admin/import", d, {}, files=[("file", "r.csv", csv_data)], expect=403)
        step("admin CSV import: 2 rows imported, 1 error reported; dispatcher forbidden")

    # --- paid request: offer, final amount, payment
    paid_form = {"premiseId": premise, "catalogNodeId": 104, "description": "Смеситель течёт"}
    call("POST", "/resident/requests", r1, paid_form, files=[], expect=400)  # offer not accepted
    paid_id = call("POST", "/resident/requests", r1, {**paid_form, "offerAccepted": "true"}, files=[], expect=201)["id"]
    p = call("GET", f"/resident/requests/{paid_id}", r1)
    assert p["paid"] and p["agreedPrice"] == 150000 and p["priceType"] == "fixed" and p["offerAcceptedAt"], p
    call("POST", "/resident/requests", r1, {"premiseId": premise, "catalogNodeId": 112}, files=[], expect=400)
    step("paid service needs the accepted offer; supplier zone does not create a request")

    call("POST", f"/staff/requests/{paid_id}/action", d, {"action": "assign", "assigneeId": usta1["id"]}, expect=204)
    for action in ("accept", "start_work"):
        call("POST", f"/staff/requests/{paid_id}/action", w, {"action": action}, expect=204)
    call("POST", f"/staff/requests/{paid_id}/photos", w, {"kind": "after"}, files=[("photos", "a.png", PNG)], expect=204)
    # warehouse: issue gaskets to the worker, then he writes them off in the report
    def on_hands(token, material_id):
        inv = call("GET", "/staff/me/inventory", token)
        return next((h["qty"] for h in inv["materials"] if h["materialId"] == material_id), 0)
    before = on_hands(w, 1)
    call("POST", "/staff/inventory/moves", d, {"kind": "issue", "materialId": 1, "qty": 5, "holderId": usta1["id"]}, expect=204)
    call("POST", "/staff/inventory/moves", d, {"kind": "issue", "materialId": 1, "qty": 100000, "holderId": usta1["id"]}, expect=400)
    assert on_hands(w, 1) == before + 5
    call("POST", f"/staff/requests/{paid_id}/action", w,
         {"action": "report", "amount": 180000, "materials": [{"materialId": 1, "qty": before + 6}]}, expect=400)
    assert call("GET", f"/staff/requests/{paid_id}", w)["request"]["status"] == "in_progress"  # rolled back
    call("POST", f"/staff/requests/{paid_id}/action", w,
         {"action": "report", "amount": 180000, "materials": [{"materialId": 1, "qty": 2}]}, expect=204)
    assert on_hands(w, 1) == before + 3
    used = call("GET", f"/staff/requests/{paid_id}", d)["request"]["materials"]
    assert [(x["materialId"], x["nameRu"], x["qty"]) for x in used] == [(1, "Прокладка резиновая ½″", 2)], used
    step("stock: issue 5 to worker; over-issue and over-write-off rejected (report rolled back); 2 written off to the request")
    call("POST", f"/staff/requests/{paid_id}/payment", d, {"method": "cash"}, expect=409)  # not accepted yet
    call("POST", f"/resident/requests/{paid_id}/accept", r1, {"rating": 5}, expect=204)
    p = call("GET", f"/resident/requests/{paid_id}", r1)
    assert p["finalPrice"] == 180000 and p["paymentStatus"] == "pending" and p["paymentLinks"] == [], p
    call("POST", f"/staff/requests/{paid_id}/payment", w, {"method": "cash"}, expect=403)
    call("POST", f"/staff/requests/{paid_id}/payment", d, {"method": "bitcoin"}, expect=400)
    call("POST", f"/staff/requests/{paid_id}/payment", d, {"method": "cash"}, expect=204)
    call("POST", f"/staff/requests/{paid_id}/payment", d, {"method": "cash"}, expect=409)
    assert call("GET", f"/resident/requests/{paid_id}", r1)["paymentStatus"] == "paid"
    step(f"paid request #{paid_id}: final amount 180 000 in report → pending after acceptance → marked paid (cash)")

    if adm:
        # price list
        call("POST", "/staff/admin/prices", adm, {"titleUz": "x", "titleRu": "x", "priceType": "fixed", "price": 1000, "ikpu": "123"}, expect=400)
        price_id = call("POST", "/staff/admin/prices", adm, {
            "titleUz": f"Smoke xizmat {RUN}", "titleRu": f"Смоук-услуга {RUN}", "category": "Тест", "priceType": "from",
            "price": 70000, "unit": "шт", "ikpu": "10101001001000000", "vatPercent": 12, "durationMin": 45, "active": True}, expect=201)["id"]
        call("GET", "/staff/admin/prices", d, expect=403)
        step("price list: IKPU validated (17 digits), item created; dispatcher has no access")

        # catalog editor: new paid leaf, category snapshot, cycle protection
        node = {"parentId": 10, "titleUz": f"Smoke {RUN}", "titleRu": f"Смоук {RUN}", "priority": "normal",
                "slaReactMin": 60, "slaResolveMin": 120, "responsibility": "owner", "serviceId": price_id,
                "durationMin": 45, "sort": 99, "active": True}
        node_id = call("POST", "/staff/admin/catalog", adm, node, expect=201)["id"]
        leaf = next(n for n in call("GET", "/catalog", r1)[0]["children"][0]["children"] if n["id"] == node_id)
        assert leaf["price"] == 70000 and leaf["priceType"] == "from", leaf
        snap_id = call("POST", "/resident/requests", r1, {"premiseId": premise, "catalogNodeId": node_id, "offerAccepted": "true"},
                       files=[], expect=201)["id"]
        call("PUT", f"/staff/admin/catalog/{node_id}", adm, {**node, "titleRu": "Переименовано", "active": False}, expect=204)
        assert call("GET", f"/resident/requests/{snap_id}", r1)["categoryRu"] == f"Смоук {RUN}"
        assert all(n["id"] != node_id for n in call("GET", "/catalog", r1)[0]["children"][0]["children"])
        call("PUT", "/staff/admin/catalog/10", adm, {**node, "parentId": 104, "titleRu": "Сантехника", "titleUz": "Santexnika",
                                                    "responsibility": "uk"}, expect=400)  # 104 is a child of 10
        call("POST", "/staff/admin/catalog", adm, {**node, "responsibility": "supplier"}, expect=400)  # no contacts
        call("POST", f"/staff/requests/{snap_id}/action", d, {"action": "cancel", "comment": "smoke"}, expect=204)
        call("PUT", f"/staff/admin/prices/{price_id}", adm, {
            "titleUz": f"Smoke xizmat {RUN}", "titleRu": f"Смоук-услуга {RUN}", "priceType": "from", "price": 70000,
            "active": False}, expect=204)  # keep the demo price list clean
        step("catalog editor: paid leaf with price; rename keeps request category; disabled node hidden; cycles rejected")

    # --- billing adapter stub: journal, CSV export, "my payments"
    summary = call("GET", "/staff/admin/billing", adm)
    kinds = {j["kind"] for j in summary["journal"] if j["requestId"] == paid_id}
    assert kinds == {"charge", "payment"}, summary["journal"][:3]
    csv_text = call("POST", "/staff/admin/billing/journal.csv", adm).decode("utf-8-sig")
    assert csv_text.startswith("id;date;kind;account") and f";{paid_id};180000;" in csv_text, csv_text[:300]
    assert call("POST", "/staff/admin/billing/journal.csv", adm).decode("utf-8-sig").strip().count("\n") == 0  # nothing new
    call("GET", "/staff/admin/billing", d, expect=403)
    pay = call("GET", "/resident/payments", r1)
    assert all(b["balance"] is None for b in pay["balances"]) and any(x["id"] == paid_id and x["paymentStatus"] == "paid" for x in pay["requests"])
    call("GET", "/resident/meters", r1, expect=404)  # meter readings removed: not the company's job
    call("POST", "/staff/admin/billing/readings.csv", adm, expect=404)
    step("billing stub: charge + payment journaled and exported once as CSV; balance unavailable; no meter readings")

    # --- warehouse operations and tools
    mats = {m["id"]: m for m in call("GET", "/staff/inventory/materials", d)}
    call("POST", "/staff/inventory/moves", d, {"kind": "receipt", "materialId": 2, "qty": 10, "comment": "накладная 1"}, expect=204)
    assert call("GET", "/staff/inventory/materials", d)[0] is not None
    stock2 = {m["id"]: m for m in call("GET", "/staff/inventory/materials", d)}[2]["warehouseQty"]
    assert stock2 == mats[2]["warehouseQty"] + 10
    call("POST", "/staff/inventory/moves", d, {"kind": "adjust", "materialId": 2, "qty": stock2 - 1, "comment": "инвентаризация"}, expect=204)
    assert {m["id"]: m for m in call("GET", "/staff/inventory/materials", d)}[2]["warehouseQty"] == stock2 - 1
    call("POST", "/staff/inventory/moves", d, {"kind": "return", "materialId": 1, "qty": 1, "holderId": usta1["id"]}, expect=204)
    call("GET", "/staff/inventory/materials", w, expect=403)
    step("stock: receipt, inventory count (adjust), return from worker; worker has no warehouse access")

    tool_id = call("POST", "/staff/inventory/tools", d, {"invNumber": f"SMOKE-{RUN}", "name": "Smoke drill"}, expect=201)["id"]
    call("POST", "/staff/inventory/tools", d, {"invNumber": f"SMOKE-{RUN}", "name": "dup"}, expect=400)
    usta2 = next(x for x in workers if x["login"] == f"smoke_b{RUN}")
    call("POST", f"/staff/inventory/tools/{tool_id}/move", d, {"kind": "issue", "toId": usta1["id"]}, expect=204)
    call("POST", f"/staff/inventory/tools/{tool_id}/move", d, {"kind": "issue", "toId": usta2["id"]}, expect=409)
    assert any(t["id"] == tool_id for t in call("GET", "/staff/me/inventory", w)["tools"])
    call("POST", f"/staff/inventory/tools/{tool_id}/move", d, {"kind": "transfer", "toId": usta2["id"]}, expect=204)
    call("POST", f"/staff/inventory/tools/{tool_id}/move", d, {"kind": "return"}, expect=204)
    call("POST", f"/staff/inventory/tools/{tool_id}/move", d, {"kind": "writeoff"}, expect=400)
    call("POST", f"/staff/inventory/tools/{tool_id}/move", d, {"kind": "writeoff", "comment": "smoke"}, expect=204)
    call("POST", f"/staff/inventory/tools/{tool_id}/move", d, {"kind": "issue", "toId": usta1["id"]}, expect=409)
    step("tools: issue → double issue rejected → transfer → return → write-off needs a reason → written off is final")

    # --- calendar: visit = assignment + time; holidays shift non-emergency SLA
    import datetime as dt
    tz = dt.timezone(dt.timedelta(hours=5))
    day = dt.datetime.now(tz).date()
    usta2 = next(x for x in workers if x["login"] == f"smoke_b{RUN}")
    cal_id = call("POST", "/staff/requests", d, {"premiseId": found[0]["id"], "catalogNodeId": 140, "description": f"calendar {RUN}"}, expect=201)["id"]
    at = f"{day}T10:00:00+05:00"
    call("POST", f"/staff/requests/{cal_id}/visit", d, {"assigneeId": usta1["id"], "visitAt": at, "durationMin": 90}, expect=204)
    rq = call("GET", f"/staff/requests/{cal_id}", d)["request"]
    assert rq["status"] == "assigned" and rq["assigneeId"] == usta1["id"] and rq["visitDurationMin"] == 90, rq
    sched = call("GET", f"/staff/schedule?date={day}", d)
    assert any(v["requestId"] == cal_id for v in sched["visits"]) and all(u["requestId"] != cal_id for u in sched["unscheduled"])
    call("POST", f"/staff/requests/{cal_id}/visit", d, {"assigneeId": usta2["id"], "visitAt": f"{day}T14:30:00+05:00"}, expect=204)
    assert call("GET", f"/staff/requests/{cal_id}", d)["request"]["assigneeId"] == usta2["id"]
    call("GET", f"/staff/schedule?date={day}", w, expect=403)
    call("DELETE", f"/staff/requests/{cal_id}/visit", d, expect=204)
    assert any(u["requestId"] == cal_id for u in call("GET", f"/staff/schedule?date={day}", d)["unscheduled"])
    call("POST", f"/staff/requests/{cal_id}/action", d, {"action": "cancel", "comment": "smoke"}, expect=204)
    step("calendar: drop on a worker row assigns and sets the visit; move to another worker; unschedule")

    existing = {h["day"][:10] for h in call("GET", "/staff/holidays", d)}
    extra = [str(day + dt.timedelta(days=i)) for i in (1, 2) if str(day + dt.timedelta(days=i)) not in existing]
    base = call("POST", "/staff/requests", d, {"premiseId": found[0]["id"], "description": f"sla base {RUN}", "priority": "normal"}, expect=201)["id"]
    for h in extra:
        call("POST", "/staff/holidays", d, {"day": h, "title": "smoke"}, expect=204)
    shifted = call("POST", "/staff/requests", d, {"premiseId": found[0]["id"], "description": f"sla holiday {RUN}", "priority": "normal"}, expect=201)["id"]
    for h in extra:
        call("DELETE", f"/staff/holidays/{h}", d, expect=204)
    t1 = dt.datetime.fromisoformat(call("GET", f"/staff/requests/{base}", d)["request"]["resolveDeadline"])
    t2 = dt.datetime.fromisoformat(call("GET", f"/staff/requests/{shifted}", d)["request"]["resolveDeadline"])
    # the moved deadline may reach a real holiday already in the calendar (e.g. 8 December) — one more day each
    tash = dt.timezone(dt.timedelta(hours=5))
    reached = sum(1 for h in existing if t1.astimezone(tash).date() < dt.date.fromisoformat(h) <= t2.astimezone(tash).date())
    assert abs((t2 - t1).total_seconds() - 86400 * (len(extra) + reached)) < 120, (t1, t2, extra, reached)
    for rid in (base, shifted):
        call("POST", f"/staff/requests/{rid}/action", d, {"action": "cancel", "comment": "smoke"}, expect=204)
    step(f"holidays: {len(extra)} public holiday(s) inside the SLA window move a normal deadline by {len(extra)} day(s)")

    abs_id = call("POST", "/staff/absences", d, {"staffId": usta2["id"], "dateFrom": str(day), "dateTo": str(day), "kind": "sick"}, expect=201)["id"]
    w2row = next(x for x in call("GET", f"/staff/schedule?date={day}", d)["workers"] if x["id"] == usta2["id"])
    assert w2row["absence"] == "sick", w2row
    call("DELETE", f"/staff/absences/{abs_id}", d, expect=204)
    call("PUT", f"/staff/staff/{usta2['id']}/shift", d, {"shiftStart": "18:00", "shiftEnd": "09:00", "workDays": [1]}, expect=400)
    call("PUT", f"/staff/staff/{usta2['id']}/shift", d, {"shiftStart": "08:00", "shiftEnd": "17:00", "workDays": [1, 2, 3, 4, 5]}, expect=204)
    w2row = next(x for x in call("GET", f"/staff/schedule?date={day}", d)["workers"] if x["id"] == usta2["id"])
    assert w2row["week"] == [["08:00", "17:00"]] * 5 + [None, None], w2row  # the older form still works
    # each day its own hours; a bad day is named in the error
    week = [["09:00", "18:00"]] * 5 + [["09:00", "14:00"], None]
    call("PUT", f"/staff/staff/{usta2['id']}/shift", d, {"week": week[:5] + [["14:00", "09:00"], None]}, expect=400)
    call("PUT", f"/staff/staff/{usta2['id']}/shift", d, {"week": week[:6]}, expect=400)
    call("PUT", f"/staff/staff/{usta2['id']}/shift", d, {"week": week}, expect=204)
    w2row = next(x for x in call("GET", f"/staff/schedule?date={day}", d)["workers"] if x["id"] == usta2["id"])
    assert w2row["week"] == week, w2row
    sat = day + dt.timedelta(days=(5 - day.weekday()) % 7)
    w2sat = next(x for x in call("GET", f"/staff/schedule?date={sat}", d)["workers"] if x["id"] == usta2["id"])
    assert (w2sat["shiftStart"], w2sat["shiftEnd"]) == ("09:00", "14:00") or w2sat["worksToday"] is False, w2sat
    call("PUT", f"/staff/staff/{usta2['id']}/shift", d, {"shiftStart": "09:00", "shiftEnd": "18:00", "workDays": [1, 2, 3, 4, 5, 6]}, expect=204)
    step("absence shows on the board; shift validated and saved")

    # --- mass incident: scope, auto-link, merge, resolve
    inc_id = call("POST", "/staff/incidents", d, {
        "kind": "incident", "houseId": 1, "entrance": "1", "catalogNodeId": 103,
        "titleRu": f"Нет воды в подъезде 1 ({RUN})", "titleUz": f"1-podyezdda suv yo‘q ({RUN})", "notify": False}, expect=201)["id"]
    call("POST", "/staff/incidents", w, {"kind": "incident", "titleRu": "x", "titleUz": "x"}, expect=403)
    assert any(i["id"] == inc_id for i in call("GET", "/resident/incidents", r1))
    assert all(i["id"] != inc_id for i in call("GET", "/resident/incidents", r3))  # entrance 2
    call("POST", f"/resident/incidents/{inc_id}/follow", r1, expect=204)
    call("POST", f"/resident/incidents/{inc_id}/follow", r3, expect=404)
    assert next(i for i in call("GET", "/resident/incidents", r1) if i["id"] == inc_id)["following"]
    auto_id = call("POST", "/resident/requests", r1, {"premiseId": premise, "catalogNodeId": 103}, files=[], expect=201)["id"]
    assert call("GET", f"/resident/requests/{auto_id}", r1)["incidentId"] == inc_id
    call_req = call("POST", "/staff/requests", d, {"premiseId": found[0]["id"], "description": f"нет воды, звонок {RUN}"}, expect=201)["id"]
    assert call("POST", f"/staff/incidents/{inc_id}/requests", d, {"requestIds": [call_req, auto_id]})["attached"] == 1
    call("POST", f"/staff/incidents/{inc_id}/resolve", d, {"resolutionRu": "Вода есть", "resolutionUz": "Suv bor"}, expect=204)
    call("POST", f"/staff/incidents/{inc_id}/resolve", d, {}, expect=409)
    for rid in (auto_id, call_req):
        assert call("GET", f"/staff/requests/{rid}", d)["request"]["status"] == "closed"
    step("incident: entrance scope, follow, new request auto-linked, merge by dispatcher, resolve closes linked requests")

    # an incident on a whole branch does not swallow other problems of that branch
    br_inc = call("POST", "/staff/incidents", d, {
        "kind": "incident", "houseId": 1, "catalogNodeId": 10,
        "titleRu": f"Плановые работы на сантехнике ({RUN})", "titleUz": f"Santexnika ishlari ({RUN})", "notify": False}, expect=201)["id"]
    own = call("POST", "/resident/requests", r1, {"premiseId": premise, "catalogNodeId": 102, "urgent": "no"}, files=[], expect=201)["id"]
    own_other = call("POST", "/resident/requests", r1, {"premiseId": premise, "catalogNodeId": 10, "other": "true", "description": "свищ"},
                     files=[], expect=201)["id"]
    for rid in (own, own_other):
        assert call("GET", f"/resident/requests/{rid}", r1)["incidentId"] is None
    call("POST", f"/staff/incidents/{br_inc}/resolve", d, {}, expect=204)
    for rid in (own, own_other):
        assert call("GET", f"/staff/requests/{rid}", d)["request"]["status"] == "new"
        call("POST", f"/staff/requests/{rid}/action", d, {"action": "cancel", "comment": "smoke"}, expect=204)
    step("incident on a branch: other problems of the branch are not linked and stay open after it is resolved")

    # --- neighbours: join an open common-area request instead of a duplicate
    lift_id = call("POST", "/resident/requests", r1, {"premiseId": premise, "catalogNodeId": 301, "description": "лифт стоит"},
                   files=[("photos", "l.png", PNG)], expect=201)["id"]
    r2_premise = call("GET", "/resident/me", r2)["profile"]["premises"][0]["id"]  # flat 3, same entrance
    sim = call("GET", f"/resident/similar?premiseId={r2_premise}&nodeId=301", r2)
    assert [x["id"] for x in sim] == [lift_id] and sim[0]["residentName"] is None, sim
    assert call("GET", f"/resident/similar?premiseId={r2_premise}&nodeId=102", r2) == []  # flat problem: no dedupe
    call("POST", f"/resident/requests/{lift_id}/follow", r2, expect=204)
    view = call("GET", f"/resident/requests/{lift_id}", r2)
    assert view["readOnly"] and view["attachments"] == [] and view["residentPhone"] is None, view
    assert any(x["id"] == lift_id for x in call("GET", "/resident/requests", r2))
    call("POST", f"/resident/requests/{lift_id}/cancel", r2, expect=403)
    r3_premise = call("GET", "/resident/me", r3)["profile"]["premises"][0]["id"]  # entrance 2
    assert call("GET", f"/resident/similar?premiseId={r3_premise}&nodeId=301", r3) == []
    call("POST", f"/staff/requests/{lift_id}/action", d, {"action": "cancel", "comment": "smoke"}, expect=204)
    step("neighbour in the same entrance sees the open lift request, joins it read-only; other entrance does not")

    # --- resident picks a visit window from really free slots
    slot_req = call("POST", "/resident/requests", r1, {"premiseId": premise, "catalogNodeId": 102, "urgent": "no"},
                    files=[], expect=201)["id"]
    slots = call("GET", f"/resident/requests/{slot_req}/slots", r1)
    assert slots, "plumbers are free in the next 7 days"
    call("GET", f"/resident/requests/{slot_req}/slots", r3, expect=404)
    call("POST", f"/resident/requests/{slot_req}/slot", r1, {"from": "2020-01-01T09:00:00+05:00"}, expect=400)
    call("POST", f"/resident/requests/{slot_req}/slot", r1, {"from": slots[0]["from"]}, expect=204)
    got = call("GET", f"/resident/requests/{slot_req}", r1)
    assert got["preferredFrom"] and got["visitAt"] is None, got  # not assigned yet: a wish for the dispatcher
    call("POST", f"/staff/requests/{slot_req}/action", d, {"action": "assign", "assigneeId": usta1["id"]}, expect=204)
    mine = call("GET", f"/resident/requests/{slot_req}/slots", r1)
    call("POST", f"/resident/requests/{slot_req}/slot", r1, {"from": mine[0]["from"]}, expect=204)
    got = call("GET", f"/resident/requests/{slot_req}", r1)
    assert got["visitAt"] and dt.datetime.fromisoformat(mine[0]["from"]) <= dt.datetime.fromisoformat(got["visitAt"])         < dt.datetime.fromisoformat(mine[0]["to"]), (got["visitAt"], mine[0])
    # the worker's booked window is not offered to another 2-hour job of the same worker
    other = call("POST", "/resident/requests", r1, {"premiseId": premise, "catalogNodeId": 102, "urgent": "no"}, files=[], expect=201)["id"]
    call("POST", f"/staff/requests/{other}/action", d, {"action": "assign", "assigneeId": usta1["id"]}, expect=204)
    call("POST", f"/staff/requests/{other}/visit", d, {"assigneeId": usta1["id"], "visitAt": "2030-01-01T09:00:00+05:00", "durationMin": 120}, expect=204)
    call("DELETE", f"/staff/requests/{other}/visit", d, expect=204)  # keeps the 2-hour duration
    other_slots = [x["from"] for x in call("GET", f"/resident/requests/{other}/slots", r1)]
    assert mine[0]["from"] not in other_slots and other_slots, (mine[0], other_slots[:3])
    for rid in (slot_req, other):
        call("POST", f"/staff/requests/{rid}/action", d, {"action": "cancel", "comment": "smoke"}, expect=204)
    step("visit window: wish before assignment, booked visit after; fake time rejected; others cannot see slots")

    faq = call("GET", "/resident/faq", r1)
    assert len(faq) >= 5 and faq[0]["questionRu"], faq
    if adm:
        fid = call("POST", "/staff/admin/faq", adm, {"questionUz": "q", "questionRu": f"Смоук {RUN}?", "answerUz": "a", "answerRu": "a",
                                                    "sort": 999, "active": False})["id"]
        assert all(f["id"] != fid for f in call("GET", "/resident/faq", r1))  # hidden
        call("GET", "/staff/admin/faq", d, expect=403)
        fm = call("POST", f"/staff/admin/media?owner=faq&ownerId={fid}", adm, files=[("file", "схема.png", PNG)], expect=201)
        assert fm["mime"] == "image/png" and fm["name"] == "схема.png" and fm["size"] == len(PNG), fm
        assert next(f for f in call("GET", "/staff/admin/faq", adm) if f["id"] == fid)["media"][0]["id"] == fm["id"]
        call("GET", f"/files/{fm['id']}?t={r1}", expect=403)  # the question is hidden
        assert call("GET", f"/files/{fm['id']}?t={adm}") == PNG
        call("POST", f"/staff/admin/media?owner=faq&ownerId={fid}", d, files=[("file", "a.png", PNG)], expect=403)
    step("FAQ for residents; hidden items not shown; editing is admin-only; photos attached")

    # --- "Other" in a catalog branch, ordering from the price list
    other_form = {"premiseId": premise, "catalogNodeId": 10, "other": "true"}
    call("POST", "/resident/requests", r1, other_form, files=[], expect=400)  # description required
    call("POST", "/resident/requests", r1, {"premiseId": premise, "catalogNodeId": 102, "other": "true", "description": "x"},
         files=[], expect=400)  # "Other" only on a branch
    oth = call("POST", "/resident/requests", r1, {**other_form, "description": f"Шумят трубы {RUN}"}, files=[], expect=201)["id"]
    o = call("GET", f"/resident/requests/{oth}", r1)
    assert o["categoryRu"].endswith("› Другое") and not o["paid"] and o["catalogNodeId"] == 10, o
    st_oth = call("POST", "/staff/requests", d, {"premiseId": premise, "catalogNodeId": 10, "other": True, "description": f"по звонку {RUN}"},
                  expect=201)["id"]
    prices = call("GET", "/resident/prices", r1)
    by_id = {x["id"]: x for x in prices}
    assert by_id[1]["nodeId"] == 104 and by_id[4]["nodeId"] == 0 and by_id[4]["categoryUz"], prices
    call("POST", "/resident/requests", r1, {"premiseId": premise, "serviceId": 4}, files=[], expect=400)  # offer not accepted
    svc = call("POST", "/resident/requests", r1, {"premiseId": premise, "serviceId": 4, "offerAccepted": "true"}, files=[], expect=201)["id"]
    sv = call("GET", f"/resident/requests/{svc}", r1)
    assert sv["paid"] and sv["agreedPrice"] == 50000 and sv["categoryRu"] == by_id[4]["titleRu"], sv
    for rid in (oth, st_oth, svc):
        call("POST", f"/staff/requests/{rid}/action", d, {"action": "cancel", "comment": "smoke"}, expect=204)
    step("'Other' in a branch needs a description; price list for residents; ordering a service with the offer")

    # --- reasons: pause with "SLA stops", custom reason, hidden reasons, last visible reason protected
    pause_reasons = call("GET", "/staff/reasons?kind=pause", w)
    assert any(x["code"] == "approval" and x["pausesSla"] for x in pause_reasons), pause_reasons
    custom = call("POST", "/staff/admin/reasons", adm, {"kind": "decline", "titleRu": f"Смоук {RUN}", "titleUz": f"Smoke {RUN}",
                                                      "sort": 99}, expect=201)["id"]
    call("POST", "/staff/admin/reasons", d, {"kind": "decline", "titleRu": "x", "titleUz": "x"}, expect=403)
    assert any(x["id"] == custom for x in call("GET", "/staff/reasons?kind=decline", w))
    call("PUT", f"/staff/admin/reasons/{custom}", adm, {"titleRu": f"Смоук {RUN}", "titleUz": f"Smoke {RUN}", "active": False, "sort": 99},
         expect=204)
    assert all(x["id"] != custom for x in call("GET", "/staff/reasons?kind=decline", w))
    step("reasons: list for workers, custom reason added and hidden; editing is admin-only")

    def finished_request(desc):
        rid = call("POST", "/resident/requests", r1, {"premiseId": premise, "catalogNodeId": 102, "urgent": "no", "description": desc},
                   files=[], expect=201)["id"]
        call("POST", f"/staff/requests/{rid}/action", d, {"action": "assign", "assigneeId": usta1["id"]}, expect=204)
        for action in ("accept", "start_work"):
            call("POST", f"/staff/requests/{rid}/action", w, {"action": action}, expect=204)
        return rid

    # pause with a reason that stops the deadline, unknown reason rejected
    rid = finished_request(f"pause {RUN}")
    call("POST", f"/staff/requests/{rid}/action", w, {"action": "pause", "reason": "nope"}, expect=400)
    before = call("GET", f"/staff/requests/{rid}", d)["request"]["resolveDeadline"]
    call("POST", f"/staff/requests/{rid}/action", w, {"action": "pause", "reason": "approval", "comment": "ждём УК"}, expect=204)
    time.sleep(1.2)
    call("POST", f"/staff/requests/{rid}/action", w, {"action": "resume"}, expect=204)
    after = call("GET", f"/staff/requests/{rid}", d)["request"]["resolveDeadline"]
    assert after > before, (before, after)
    events = call("GET", f"/staff/requests/{rid}", d)["request"]["events"]
    assert any(e["action"] == "pause" and e["comment"].startswith("Нужно согласование руководства: ждём УК") for e in events), events
    step("pause reason from the list: the deadline stands still while paused for an 'SLA stops' reason")

    # --- rating: 1–2 stars ask what went wrong; "not fixed" reopens, other reasons go to managers
    for action in ("report",):
        call("POST", f"/staff/requests/{rid}/photos", w, {"kind": "after"}, files=[("photos", "a.png", PNG)], expect=204)
        call("POST", f"/staff/requests/{rid}/action", w, {"action": action}, expect=204)
    call("POST", f"/resident/requests/{rid}/accept", r1, {"rating": 2}, expect=204)
    assert {x["code"] for x in call("GET", "/resident/reasons", r1)} >= {"not_fixed", "late"}
    call("POST", f"/resident/requests/{rid}/feedback", r1, {"reasons": ["bogus"]}, expect=400)
    assert call("POST", f"/resident/requests/{rid}/feedback", r1, {"reasons": ["late"], "comment": "ждал 3 часа"})["reopened"] is False
    call("POST", f"/resident/requests/{rid}/feedback", r1, {"reasons": ["late"]}, expect=409)  # only once
    low = call("GET", f"/staff/requests/{rid}", d)["request"]
    assert low["status"] == "closed" and low["rating"] == 2, low

    rid2 = finished_request(f"reopen {RUN}")
    call("POST", f"/staff/requests/{rid2}/photos", w, {"kind": "after"}, files=[("photos", "a.png", PNG)], expect=204)
    call("POST", f"/staff/requests/{rid2}/action", w, {"action": "report"}, expect=204)
    call("POST", f"/resident/requests/{rid2}/accept", r1, {"rating": 5}, expect=204)
    call("POST", f"/resident/requests/{rid2}/feedback", r1, {"reasons": ["not_fixed"]}, expect=409)  # 5 stars: no complaint
    sql(f"UPDATE requests SET rating = 1, rating_reasons = NULL WHERE id = {rid2}")
    assert call("POST", f"/resident/requests/{rid2}/feedback", r1, {"reasons": ["not_fixed"]})["reopened"] is True
    re2 = call("GET", f"/staff/requests/{rid2}", d)["request"]
    assert re2["status"] == "returned" and re2["reopenCount"] == 1 and re2["closedAt"] is None, re2
    call("POST", f"/staff/requests/{rid2}/action", d, {"action": "cancel", "reason": "wrong"}, expect=204)
    cancel_ev = call("GET", f"/staff/requests/{rid2}", d)["request"]["events"]
    assert any(e["action"] == "cancel" and e["comment"] == "Ошибочная заявка" for e in cancel_ev), cancel_ev
    step("low rating: reasons asked; 'late' goes to managers, 'not fixed' reopens; cancel with a reason from the list")

    # --- dashboard and reports
    dash = call("GET", "/staff/dashboard", d)
    assert dash["lowRatings"] >= 1 and len(dash["days"]) == 14 and "attention" in dash, {k: dash[k] for k in ("lowRatings", "open")}
    call("GET", "/staff/dashboard", w, expect=403)
    rep = call("GET", "/staff/reports?range=30", d)
    assert rep["created"] >= 3 and rep["stars"][1] >= 1 and rep["workers"] and rep["sections"], {k: rep[k] for k in ("created", "stars")}
    me_w = next(x for x in rep["workers"] if x["id"] == usta1["id"])
    assert me_w["assigned"] >= 2 and me_w["accepted"] >= 2 and me_w["lowRatings"] >= 1, me_w
    call("GET", "/staff/reports?range=custom&from=2026-02-01&to=2026-01-01", d, expect=400)
    raw = call("GET", "/staff/reports/export.csv?range=7", d)
    assert raw.startswith("\ufeffОтчёт по заявкам".encode()), raw[:60]
    q = (time.localtime().tm_mon - 1) // 3 + 1
    raw = call("GET", f"/staff/reports/house-works.csv?houseId=1&year={time.localtime().tm_year}&q={q}", d)
    assert "Фото «после»".encode() in raw and f"reopen {RUN}".encode() not in raw  # reopened: not a completed work
    step("dashboard tiles and charts; report with workers, ratings, sections; CSV export; quarterly house works")

    # --- texts: bot override keeps placeholders, app override is public, reset returns the built-in text
    call("POST", "/staff/admin/texts", adm, {"key": "bot:req_created", "ru": "Заявка принята"}, expect=400)  # lost %d and %s
    call("POST", "/staff/admin/texts", adm, {"key": "bot:req_created", "ru": "Заявка №%d зарегистрирована: %s"}, expect=204)
    bt = next(x for x in call("GET", "/staff/admin/texts/bot", adm) if x["key"] == "req_created")
    assert bt["ru"] == "Заявка №%d зарегистрирована: %s" and bt["defaultRu"].startswith("Заявка №%d"), bt
    call("POST", "/staff/admin/texts", adm, {"key": "app:newRequest", "ru": f"Оставить заявку {RUN}"}, expect=204)
    assert call("GET", "/texts")["newRequest"]["ru"] == f"Оставить заявку {RUN}"
    for key in ("bot:req_created", "app:newRequest"):
        call("POST", "/staff/admin/texts", adm, {"key": key}, expect=204)
    assert "newRequest" not in call("GET", "/texts")
    step("texts: bot text must keep placeholders; app texts public; empty = back to the built-in text")

    # --- settings: validation, dispatcher phone and links reach the resident
    orig = call("GET", "/staff/admin/settings", adm)
    call("PUT", "/staff/admin/settings", adm, {**orig, "visitWindows": [[14, 10]]}, expect=400)
    call("PUT", "/staff/admin/settings", adm, {**orig, "usefulLinks": [{"titleRu": "x", "titleUz": "x", "url": "javascript:alert(1)"}]},
         expect=400)
    call("PUT", "/staff/admin/settings", d, orig, expect=403)
    try:
        call("PUT", "/staff/admin/settings", adm, {**orig, "dispatcherPhone": "+998 71 200-00-00",
             "usefulLinks": [{"titleRu": "Оплата газа", "titleUz": "Gaz to‘lovi", "url": "https://example.uz/gas"}]})
        mer = call("GET", "/resident/me", r1)
        assert mer["dispatcherPhone"] == "+998 71 200-00-00" and mer["usefulLinks"][0]["url"] == "https://example.uz/gas", mer
    finally:
        call("PUT", "/staff/admin/settings", adm, orig)
    step("settings: validated; dispatcher phone and useful links shown to residents")

    # --- visit "as soon as possible"
    asap = call("POST", "/resident/requests", r1, {"premiseId": premise, "catalogNodeId": 102, "urgent": "no"}, files=[], expect=201)["id"]
    call("POST", f"/resident/requests/{asap}/asap", r1, {}, expect=204)
    call("POST", f"/resident/requests/{asap}/asap", r3, {}, expect=404)
    assert call("GET", f"/resident/requests/{asap}", r1)["visitAsap"] is True
    slot = call("GET", f"/resident/requests/{asap}/slots", r1)[0]["from"]
    call("POST", f"/resident/requests/{asap}/slot", r1, {"from": slot}, expect=204)
    assert call("GET", f"/resident/requests/{asap}", r1)["visitAsap"] is False  # a window replaces "ASAP"
    call("POST", f"/staff/requests/{asap}/action", d, {"action": "cancel", "reason": "duplicate"}, expect=204)
    step("visit 'as soon as possible'; choosing a window replaces it")

    # --- family and tenants: owner invites, tenant sees only own requests, owner revokes
    inv = call("POST", f"/resident/premises/{premise}/invites", r1, {"role": "tenant"}, expect=201)
    assert "?start=inv_" in inv["link"], inv
    call("POST", f"/resident/premises/{premise}/invites", r3, {"role": "tenant"}, expect=400)  # not the owner
    call("POST", f"/resident/premises/{premise}/invites", r1, {"role": "boss"}, expect=400)
    rt = resident(RUN * 10 + 7, "Tenant", f"+99893{RUN:07d}")
    assert call("POST", "/resident/invites/accept", rt, {"code": inv["link"]})["address"]
    call("POST", "/resident/invites/accept", rt, {"code": inv["link"]}, expect=400)  # one-time
    tp = call("GET", "/resident/me", rt)["profile"]["premises"]
    assert len(tp) == 1 and tp[0]["role"] == "tenant" and tp[0]["verified"], tp
    t_req = call("POST", "/resident/requests", rt, {"premiseId": premise, "catalogNodeId": 102, "urgent": "no"}, files=[], expect=201)["id"]
    assert all(x["id"] != req_id for x in call("GET", "/resident/requests", rt))  # the owner's requests stay private
    assert any(x["id"] == t_req for x in call("GET", "/resident/requests", r1))  # the owner sees the tenant's request
    call("GET", f"/resident/requests/{req_id}", rt, expect=404)
    call("POST", f"/resident/premises/{premise}/invites", rt, {"role": "family"}, expect=400)  # tenants cannot invite
    members = call("GET", f"/resident/premises/{premise}/members", r1)
    tenant = next(m for m in members if m["role"] == "tenant" and m["name"] == "Tenant")
    call("DELETE", f"/resident/premises/{premise}/members/{tenant['residentId']}", r1, expect=204)
    assert call("GET", "/resident/me", rt)["profile"]["premises"] == []
    call("POST", f"/staff/requests/{t_req}/action", d, {"action": "cancel", "reason": "wrong"}, expect=204)
    step("invite: owner invites a tenant by link; tenant sees only own requests; owner revokes access")

    # --- "My house": sections per house and for every house, only for confirmed residents
    sec = {"titleRu": f"Смоук лифты {RUN}", "titleUz": f"Smoke liftlar {RUN}", "bodyRu": "Застряли — звоните +998 71 200-00-00",
           "bodyUz": "Qolib ketsangiz — +998 71 200-00-00", "icon": "🛗", "sort": 1, "active": True, "houseId": 1}
    call("POST", "/staff/admin/house-info", adm, {**sec, "bodyUz": ""}, expect=400)  # both languages required
    call("POST", "/staff/admin/house-info", adm, {**sec, "houseId": 999999}, expect=400)
    call("POST", "/staff/admin/house-info", d, sec, expect=403)
    s1 = call("POST", "/staff/admin/house-info", adm, sec, expect=201)["id"]
    s_all = call("POST", "/staff/admin/house-info", adm, {**sec, "houseId": 0, "titleRu": f"Смоук офис {RUN}", "sort": 0},
                 expect=201)["id"]
    s_hidden = call("POST", "/staff/admin/house-info", adm, {**sec, "titleRu": f"Смоук скрыт {RUN}", "active": False}, expect=201)["id"]
    assert any(x["id"] == s_all for x in call("GET", "/staff/admin/house-info?houseId=0", adm))
    assert all(x["id"] != s_all for x in call("GET", "/staff/admin/house-info?houseId=1", adm))
    houses = call("GET", "/resident/houses", r1)
    h1 = next(h for h in houses if h["id"] == 1)
    ids = [x["id"] for x in h1["sections"]]
    assert s1 in ids and s_all in ids and s_hidden not in ids and ids.index(s1) < ids.index(s_all), ids  # own house first
    rv = resident(RUN * 10 + 8, "Unverified", f"+99894{RUN:07d}")
    assert call("POST", "/resident/link", rv, {"cadastre": cad(6)})["status"] == "failed"
    call("POST", "/resident/verification", rv, {"cadastre": cad(6)})
    assert call("GET", "/resident/houses", rv) == []  # not confirmed: nothing (entry codes may be inside)
    call("PUT", f"/staff/admin/house-info/{s1}", adm, {**sec, "titleRu": f"Смоук лифты и грузовой {RUN}"}, expect=204)

    # media: type by content, access like the section itself, Range for videos, removal
    up = lambda sid, name, data, expect=201: call("POST", f"/staff/admin/media?owner=house_info&ownerId={sid}", adm,
                                                   files=[("file", name, data)], expect=expect)
    img = up(s1, "лифт.png", PNG)
    up(s1, "notes.txt", b"just text, not media", expect=400)
    up(s1, "fake.png", b"MZ\x90\x00" + b"\x00" * 600, expect=400)  # an .exe named .png
    mov = up(s1, "IMG_0001.MOV", b"\x00\x00\x00\x14ftypqt  \x00\x00\x02\x00qt  " + b"\x00" * 2048)
    assert mov["mime"] == "video/quicktime", mov
    pdf = up(s_all, "правила.pdf", b"%PDF-1.4\n" + b"0" * 1000)
    assert pdf["mime"] == "application/pdf", pdf
    hid = up(s_hidden, "h.png", PNG)
    up(999999, "a.png", PNG, expect=404)
    call("POST", "/staff/admin/media?owner=requests&ownerId=1", adm, files=[("file", "a.png", PNG)], expect=400)
    h1 = next(h for h in call("GET", "/resident/houses", r1) if h["id"] == 1)
    sec1 = next(x for x in h1["sections"] if x["id"] == s1)
    assert [m["id"] for m in sec1["media"]] == [img["id"], mov["id"]], sec1["media"]
    assert next(x for x in h1["sections"] if x["id"] == s_all)["media"][0]["id"] == pdf["id"]
    assert call("GET", f"/files/{img['id']}?t={r1}") == PNG
    call("GET", f"/files/{pdf['id']}?t={r1}")
    call("GET", f"/files/{img['id']}?t={rv}", expect=403)  # not confirmed
    call("GET", f"/files/{hid['id']}?t={r1}", expect=403)  # hidden section
    call("GET", f"/files/{img['id']}?t=bad", expect=401)
    rq = urllib.request.Request(f"{BASE}/files/{mov['id']}?t={urllib.parse.quote(r1)}", headers={"Range": "bytes=0-99"})
    with urllib.request.urlopen(rq) as r:
        assert r.status == 206 and len(r.read()) == 100 and r.headers["Content-Type"] == "video/quicktime"
    call("DELETE", f"/staff/admin/media/{mov['id']}", adm, expect=204)
    call("DELETE", f"/staff/admin/media/{mov['id']}", adm, expect=404)
    call("DELETE", f"/staff/admin/media/{img['id']}", d, expect=403)
    call("GET", f"/files/{mov['id']}?t={adm}", expect=404)
    for i in range(9):  # 1 left + 9 = the limit of 10
        up(s1, f"p{i}.png", PNG)
    up(s1, "eleventh.png", PNG, expect=400)
    orig_addr = next(x for x in call("GET", "/staff/admin/houses", adm) if x["id"] == 1)
    call("PUT", "/staff/admin/houses/1/address", adm, {"city": "Ташкент", "street": "ул. Смоук", "building": str(RUN)}, expect=204)
    assert next(h for h in call("GET", "/resident/houses", r1) if h["id"] == 1)["address"] == f"Ташкент, ул. Смоук, {RUN}"
    call("PUT", "/staff/admin/houses/1/address", adm, {k: orig_addr[k] or "" for k in ("city", "street", "building")}, expect=204)
    for sid in (s1, s_all, s_hidden):
        call("DELETE", f"/staff/admin/house-info/{sid}", adm, expect=204)
    step("my house: sections per house and for all houses, hidden ones and unconfirmed residents excluded; address editable; photos/video/PDF by content type, same access, Range, limit 10")

    # --- automatic planning. Only temporary lift workers can be chosen: no real worker has that specialization.
    for suffix in ("c", "e"):
        call("POST", "/staff/admin/staff", adm, {"fullName": f"Smoke {suffix.upper()} {RUN}", "login": f"smoke_{suffix}{RUN}",
                                                  "password": "smoke-pass-1", "role": "worker", "specialization": "lift",
                                                  "complexIds": [c["id"] for c in call("GET", "/staff/complexes", adm)]}, expect=201)
    TEMP_WORKERS.extend([f"smoke_c{RUN}", f"smoke_e{RUN}"])
    lift = {x["id"]: x for x in call("GET", "/staff/workers", d) if x.get("specialization") == "lift" and x["active"]}
    assert {x["login"] for x in lift.values()} == {f"smoke_c{RUN}", f"smoke_e{RUN}"}, "a real lift worker exists: the test would message them"
    for wid in lift:
        call("PUT", f"/staff/staff/{wid}/shift", d, {"shiftStart": "00:00", "shiftEnd": "23:30", "workDays": [1, 2, 3, 4, 5, 6, 7]}, expect=204)
    off_req = call("POST", "/staff/requests", d, {"premiseId": premise, "catalogNodeId": 301, "description": f"made while off {RUN}"}, expect=201)["id"]
    st0 = call("GET", "/staff/admin/settings", adm)
    call("PUT", "/staff/admin/settings", adm, {**st0, "autoPlan": True, "travelMin": 15, "autoPlanWaitMin": 15, "visitLeadMinutes": 120})

    def planned(rid):
        for _ in range(60):
            rq = call("GET", f"/staff/requests/{rid}", d)["request"]
            if rq.get("visitAt") and rq.get("assigneeId"):
                return rq
            time.sleep(0.1)
        raise AssertionError(f"#{rid} was not planned: {rq}")

    made = [off_req]
    try:
        # a resident's request waits for the window choice; "as soon as possible" plans it at once
        a1 = call("POST", "/resident/requests", r1, {"premiseId": premise, "catalogNodeId": 301, "description": f"autoplan 1 {RUN}"},
                  files=[], expect=201)["id"]
        made.append(a1)
        time.sleep(0.5)
        assert call("GET", f"/staff/requests/{a1}", d)["request"]["status"] == "new"  # the resident may still choose a window
        call("POST", f"/resident/requests/{a1}/asap", r1, {}, expect=204)
        p1 = planned(a1)
        v1 = dt.datetime.fromisoformat(p1["visitAt"])
        assert p1["status"] == "assigned" and p1["assigneeId"] in lift, p1
        assert v1 >= dt.datetime.now(dt.timezone.utc) + dt.timedelta(minutes=119), v1  # the lead time is kept
        assert v1.minute in (0, 30) and p1["visitDurationMin"] == 60, p1  # half-hour grid, one hour as in the catalog

        # a request by phone is planned at once: the other lift worker is free at the same time (even spread)
        a2 = call("POST", "/staff/requests", d, {"premiseId": premise, "catalogNodeId": 301, "description": f"autoplan 2 {RUN}"}, expect=201)["id"]
        made.append(a2)
        p2 = planned(a2)
        assert p2["assigneeId"] in lift and p2["assigneeId"] != p1["assigneeId"], (p1, p2)
        assert dt.datetime.fromisoformat(p2["visitAt"]) == v1, (p1["visitAt"], p2["visitAt"])
        # the third one goes after a visit plus the travel time
        a3 = call("POST", "/staff/requests", d, {"premiseId": premise, "catalogNodeId": 301, "description": f"autoplan 3 {RUN}"}, expect=201)["id"]
        made.append(a3)
        p3 = planned(a3)
        assert dt.datetime.fromisoformat(p3["visitAt"]) >= v1 + dt.timedelta(minutes=60 + 15), p3["visitAt"]
        day = v1.astimezone(dt.timezone(dt.timedelta(hours=5))).date()
        board = call("GET", f"/staff/schedule?date={day}", d)
        assert next(v for v in board["visits"] if v["requestId"] == a1)["visitAuto"] is True
        ev = call("GET", f"/staff/requests/{a1}", d)["request"]["events"]
        assert any(e["action"] == "schedule" and "автоплан" in (e["comment"] or "") for e in ev), ev
        assert call("GET", f"/staff/requests/{off_req}", d)["request"]["status"] == "new"  # made while off: left alone

        # the dispatcher moves the visit: no longer "auto"
        later = (v1 + dt.timedelta(hours=1)).isoformat()
        call("POST", f"/staff/requests/{a1}/visit", d, {"assigneeId": p1["assigneeId"], "visitAt": later}, expect=204)
        board = call("GET", f"/staff/schedule?date={day}", d)
        assert next(v for v in board["visits"] if v["requestId"] == a1)["visitAuto"] is False

        # the worker declines: the request goes to the other lift worker, never back to the one who declined
        wtok = call("POST", "/auth/staff", body={"login": lift[p2["assigneeId"]]["login"], "password": "smoke-pass-1"})["token"]
        call("POST", f"/staff/requests/{a2}/action", wtok, {"action": "decline", "reason": "busy", "comment": "занят"}, expect=204)
        p2b = planned(a2)
        assert p2b["assigneeId"] != p2["assigneeId"] and p2b["assigneeId"] in lift, p2b

        # taken off the calendar by hand: the planner leaves it; "plan automatically" only for unassigned requests
        call("DELETE", f"/staff/requests/{a3}/visit", d, expect=204)
        time.sleep(0.5)
        r3q = call("GET", f"/staff/requests/{a3}", d)["request"]
        assert r3q["visitAt"] is None and r3q["assigneeId"], r3q
        call("POST", f"/staff/requests/{a3}/autoplan", d, expect=400)
        call("POST", f"/staff/requests/{off_req}/autoplan", d, expect=200)
        assert planned(off_req)["assigneeId"] in lift
        call("POST", f"/staff/requests/{a1}/autoplan", w, expect=403)
    finally:
        call("PUT", "/staff/admin/settings", adm, st0)
        for rid in made:
            call("POST", f"/staff/requests/{rid}/action", d, {"action": "cancel", "reason": "duplicate"}, expect=(204, 409))
    call("POST", f"/staff/requests/{off_req}/autoplan", d, expect=400)  # planning switched off
    step("autoplan: waits for the resident's choice; ASAP and phone requests planned at once; lead time, half-hour grid, "
         "even spread, travel time; dispatcher's move clears 'auto'; decline goes to another worker; manual removal respected")

    print("ALL OK")


if __name__ == "__main__":
    try:
        main()
    finally:
        cleanup()
        restore_settings()
