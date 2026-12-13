#!/usr/bin/env python3
"""P2-4 L3-A 第二轮验收：超期待确认清理 + 账号级配额（在生产机本机跑）。

两项都是 2026-12-12 补的服务端逻辑，替身测不出来的是「真的落库了吗 / 真的删对象了吗」，
所以这里连生产库与生产桶，只用一次性账号，跑完无条件清理。

覆盖：
  A. 超期清理
     A1 「PUT 成功但没确认」的行 → 25 h 后调 List 应消失（行 + 对象都删）
     A2 刚签地址的行（1 分钟内）不能被误伤（用户可能正在传）
     A3 已确认的老成片不受清理影响
  B. 账号级配额（20 GiB / 项目 owner）
     B1 已用 = 上限-1000 时申请 1001（越线 1 字节）→ 413，且**一行都不落**
     B2 刚好卡线（used+bytes == limit）→ 放行
     B3 同 owner 的第二个项目共用额度（跨项目记账）
     B4 申请时少报、实际传超 → 确认时按对象实际字节复判 413，对象与行都删
     C0/C1 账号额度只读接口：匿名 401、新账号 0、已用与真实 sum(bytes) 一致

安全边界：
  - 账号 email / 项目 client_key / 文件名都带 l3q- 前缀，一眼可辨；
  - 结尾无条件清理（成片行 + 对象 + 项目 + 成员 + 团队 + 用户），失败也清；
  - 只连 127.0.0.1:8080；直传地址由服务端签，对象落在生产桶。
"""
import base64
import hashlib
import hmac
import json
import os
import re
import subprocess
import time
import urllib.error
import urllib.request
from email import utils as email_utils

BASE = "http://127.0.0.1:8080"
CONFIG = "/opt/sub2api/config.yaml"
PREFIX = "l3q-"
RUN = str(int(time.time()))[-6:]

# 与 internal/domain/project_sync.go 对齐：改常量要同步改这里，否则断言会失真。
QUOTA_LIMIT = 20 << 30        # MaxProjectMediaAccountBytes
PENDING_TTL_HOURS = 24       # ProjectMediaPendingTTL

results = []


def rec(name, ok, detail=""):
    results.append((name, ok, detail))
    print(f"  {'PASS' if ok else 'FAIL'}  {name}" + (f"  [{detail}]" if detail else ""))


def read_db_password():
    """从 config.yaml 的 database 段取密码（不额外要求调用方导出 PGPASSWORD）。"""
    with open(CONFIG, encoding="utf-8") as f:
        in_db = False
        for line in f:
            if re.match(r'^database:', line):
                in_db = True
                continue
            if in_db:
                if line and not line.startswith((" ", "\t")):
                    break
                m = re.match(r'\s+password:\s*"([^"]*)"', line)
                if m:
                    return m.group(1)
    return os.environ.get("PGPASSWORD", "")


DB_PASSWORD = read_db_password()


def sql(statement):
    env = dict(os.environ)
    env["PGPASSWORD"] = DB_PASSWORD
    out = subprocess.run(
        ["psql", "-h", "127.0.0.1", "-U", "sub2api", "-d", "sub2api", "-tAF", "\t", "-c", statement],
        capture_output=True, text=True, env=env,
    )
    if out.returncode != 0:
        raise RuntimeError(f"SQL 失败: {statement}\n{out.stderr.strip()[:400]}")
    return [line.split("\t") for line in out.stdout.strip().split("\n") if line]


def read_jwt_secret():
    with open(CONFIG, encoding="utf-8") as f:
        for line in f:
            m = re.match(r'\s+secret:\s*"([^"]+)"', line)
            if m:
                return m.group(1)
    raise RuntimeError("config.yaml 里没找到 jwt.secret")


def read_review_storage():
    """review_storage 段的 bucket / endpoint / AK / SK（成片对象就落在这个桶）。

    只在段内找：全文件正则的 `secret:` 会先撞上 jwt.secret；段内键名是
    `secret_access_key`。
    """
    import yaml
    with open(CONFIG, encoding="utf-8") as f:
        cfg = yaml.safe_load(f) or {}
    st = cfg.get("review_storage") or {}
    host = str(st.get("endpoint", "")).replace("https://", "").replace("http://", "").rstrip("/")
    return st.get("bucket", ""), host, st.get("access_key_id", ""), st.get("secret_access_key", "")


def _oss_request(method, key):
    bucket, host, ak, sk = read_review_storage()
    if not (bucket and host and ak and sk):
        return None
    date = email_utils.formatdate(usegmt=True)
    to_sign = f"{method}\n\n\n{date}\n/{bucket}/{key}"
    sig = base64.b64encode(hmac.new(sk.encode(), to_sign.encode(), hashlib.sha1).digest()).decode()
    req = urllib.request.Request(f"https://{bucket}.{host}/{key}", method=method)
    req.add_header("Authorization", f"OSS {ak}:{sig}")
    req.add_header("Date", date)
    return req


def oss_delete(keys):
    """按精确 key 删对象（V1 签名，虚拟主机风格）。

    桶 RAM 只放开 reviews/* 的对象级 Put/Get/Delete，ListObjects 是 ImplicitDeny——
    列不出来，只能点名删。
    """
    for key in keys:
        if not key:
            continue
        req = _oss_request("DELETE", key)
        if req is None:
            print("  ! review_storage 配置不全，跳过对象清理（会留垃圾）")
            return
        try:
            with urllib.request.urlopen(req, timeout=30) as resp:
                print(f"  删对象 {resp.status} {key}")
        except urllib.error.HTTPError as e:
            print(f"  ! 删对象失败 {e.code} {key} {e.read().decode('utf-8', 'replace')[:160]}")


def oss_exists(key):
    """HEAD 不保证被 RAM 放开，用 GET 探：404 = 真没了，200 = 还在。"""
    req = _oss_request("GET", key)
    if req is None:
        return None
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:
            resp.read(16)
            return resp.status == 200
    except urllib.error.HTTPError as e:
        e.read()
        if e.code == 404:
            return False
        return None


def b64(raw):
    return base64.urlsafe_b64encode(raw).rstrip(b"=").decode()


def token_version(email, password_hash):
    material = (email.lower().strip() + "\n" + password_hash).encode()
    digest = hashlib.sha256(material).digest()
    return int.from_bytes(digest[:8], "big") & 0x7FFFFFFFFFFFFFFF


def sign(secret, claims):
    header = {"alg": "HS256", "typ": "JWT"}
    now = int(time.time())
    payload = dict(claims, iat=now, nbf=now - 5, exp=now + 3600, sub=str(claims["user_id"]))
    signing_input = b64(json.dumps(header, separators=(",", ":")).encode()) + "." + \
        b64(json.dumps(payload, separators=(",", ":")).encode())
    sig = hmac.new(secret.encode(), signing_input.encode(), hashlib.sha256).digest()
    return signing_input + "." + b64(sig)


def api(method, path, token=None, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(BASE + path, data=data, method=method)
    req.add_header("content-type", "application/json")
    if token:
        req.add_header("authorization", "Bearer " + token)
    try:
        with urllib.request.urlopen(req, timeout=60) as resp:
            text = resp.read().decode("utf-8", "replace")
            return resp.status, (json.loads(text) if text else {})
    except urllib.error.HTTPError as e:
        text = e.read().decode("utf-8", "replace")
        try:
            return e.code, json.loads(text)
        except json.JSONDecodeError:
            return e.code, {"raw": text[:300]}


def put_bytes(url, payload):
    """直传 presigned PUT：不带 Authorization（签名字段里没有它）。"""
    req = urllib.request.Request(url, data=payload, method="PUT")
    req.add_header("content-type", "video/mp4")
    try:
        with urllib.request.urlopen(req, timeout=120) as resp:
            return resp.status, ""
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode("utf-8", "replace")[:200]


def make_user(tag):
    email = f"{PREFIX}{RUN}-{tag}@local.invalid"
    pw_hash = "$2a$10$" + "x" * 53
    rows = sql(
        "INSERT INTO users (email, password_hash, role, username, notes) VALUES "
        f"('{email}', '{pw_hash}', 'user', 'l3qdrill', 'L3-A 配额/清理验收临时账号，可删') RETURNING id;"
    )
    return int(rows[0][0]), email, pw_hash


def err_code(body):
    return (body.get("error") or {}).get("code", "")


def err_msg(body):
    return (body.get("error") or {}).get("message", "")


def request_upload(token, pid, name, size, kind="video"):
    """只签地址，不传、不确认。返回 (status, body)。"""
    st, res = api("POST", f"/v1/projects/{pid}/media/upload-url", token,
                  {"kind": kind, "fileName": name, "bytes": size})
    return st, res


def row_count(where):
    return int(sql(f"SELECT count(*) FROM project_media WHERE {where};")[0][0])


def main():
    print(f"=== L3-A 第二轮验收开始 run={RUN}")
    secret = read_jwt_secret()
    a_id, a_email, a_pw = make_user("a")   # owner
    c_id, c_email, c_pw = make_user("c")   # 非成员
    print(f"  测试账号: A(owner)={a_id} C={c_id}")

    def tk(uid, email, pw, sid):
        return sign(secret, {
            "user_id": uid, "email": email, "role": "user",
            "token_version": token_version(email, pw), "sid": sid,
        })

    ta = tk(a_id, a_email, a_pw, f"{PREFIX}a")
    tc = tk(c_id, c_email, c_pw, f"{PREFIX}c")

    # C0 额度接口（网页 /projects 顶部用量条的数据源）：匿名 401、新账号 0 用量。
    st, body = api("GET", "/v1/projects/usage")
    rec("C0 匿名读额度 → 401", st == 401, f"status={st}")
    st, body = api("GET", "/v1/projects/usage", ta)
    rec("C0 新账号用量 = 0，上限 = 20 GiB",
        st == 200 and body.get("usedBytes") == 0 and body.get("limitBytes") == QUOTA_LIMIT,
        f"status={st} body={body}")

    ck = f"{PREFIX}{RUN}-main"
    st, body = api("POST", "/v1/projects", ta, {"name": "配额清理验收", "clientKey": ck})
    pid = (body.get("project") or {}).get("id", "")
    rec("建项目", st in (200, 201) and pid != "", f"status={st} id={pid}")
    if not pid:
        return 1

    # ---------------------------------------------------------------- A. 超期清理
    print("\n--- A. 超期待确认清理")
    payload = b"\x00" * 4096

    # A1 模拟「PUT 成功、确认没调」：对象真的进桶，行还是 bytes=0。
    st, res = request_upload(ta, pid, f"{PREFIX}stale.mp4", len(payload))
    stale_id = res.get("mediaId", "")
    rec("A1 签地址（超期样本）", st == 200 and stale_id != "", f"status={st} code={err_code(res)}")
    if stale_id:
        put_st, _ = put_bytes(res["uploadUrl"], payload)
        rec("A1 直传成功（对象已落桶，故意不确认）", put_st in (200, 201, 204), f"put={put_st}")
        stale_key = sql(f"SELECT object_key FROM project_media WHERE id = '{stale_id}';")[0][0]
        # 把时间拨回 25 h 前：服务端只看 created_at。
        sql(f"UPDATE project_media SET created_at = now() - interval '{PENDING_TTL_HOURS + 1} hours' "
            f"WHERE id = '{stale_id}';")
        rec("A1 对象确实在桶里（前置条件）", oss_exists(stale_key) is True, f"key={stale_key}")

    # 非成员先打一次：连清理都不该触发，否则等于开了「删别人项目残留」的入口。
    st_c, _ = api("GET", f"/v1/projects/{pid}/media", tc)
    rec("A0 非成员读列表 → 404", st_c == 404, f"status={st_c}")
    if stale_id:
        rec("A0 非成员请求不触发清理（超期行仍在）", row_count(f"id = '{stale_id}'") == 1)

    # 触发清理：owner 读一次列表。
    st, body = api("GET", f"/v1/projects/{pid}/media", ta)
    listed = body.get("media") or []
    rec("A 列表请求成功", st == 200, f"status={st}")

    if stale_id:
        left = row_count(f"id = '{stale_id}'")
        rec("A1 超期未确认的行被真的删掉（不只是看不见）", left == 0, f"rows={left}")
        if left == 0:
            rec("A1 残留对象跟着一起删", oss_exists(stale_key) is False, f"key={stale_key}")

    # A2 刚签地址的行（用户可能正在传）——清理不能误伤。
    st, res = request_upload(ta, pid, f"{PREFIX}fresh.mp4", len(payload))
    fresh_id = res.get("mediaId", "")
    rec("A2 签地址（新鲜样本）", st == 200 and fresh_id != "", f"status={st}")
    api("GET", f"/v1/projects/{pid}/media", ta)  # 再清一次，新鲜行必须活下来
    if fresh_id:
        rec("A2 刚签地址的行没被误伤", row_count(f"id = '{fresh_id}'") == 1)

    # A3 已确认的老成片：一个月前，不该被当残留清掉。
    st, res = request_upload(ta, pid, f"{PREFIX}old.mp4", 2048)
    old_id = res.get("mediaId", "")
    if st == 200:
        put_st, _ = put_bytes(res["uploadUrl"], b"\x00" * 2048)
        st2, _ = api("POST", f"/v1/projects/{pid}/media", ta, {"mediaId": old_id})
        sql(f"UPDATE project_media SET created_at = now() - interval '30 days' WHERE id = '{old_id}';")
        rec("A3 造一条一个月前的已确认成片", st2 == 200 and put_st in (200, 201, 204),
            f"put={put_st} confirm={st2}")
    st, body = api("GET", f"/v1/projects/{pid}/media", ta)
    listed = body.get("media") or []
    if old_id:
        rec("A3 一个月前的已确认成片还在", row_count(f"id = '{old_id}'") == 1)
        rec("A3 老成片仍出现在列表里", any(item.get("id") == old_id for item in listed))

    # 收掉新鲜样本（没传对象，删行即可）
    if fresh_id:
        api("DELETE", f"/v1/projects/{pid}/media/{fresh_id}", ta)
    if old_id:
        api("DELETE", f"/v1/projects/{pid}/media/{old_id}", ta)

    # ---------------------------------------------------------------- B. 账号级配额
    print("\n--- B. 账号级配额（%.0f GiB）" % (QUOTA_LIMIT / (1 << 30)))
    # 直接造一条「已确认的大成片」把额度顶到只剩 1000 字节：不真传 20 GiB，
    # 配额判的是 sum(bytes)，行里的字节数就是账本。
    filler_id = "pm_l3qfill" + RUN
    filler_key = f"reviews/project-media/{pid}/{filler_id}.png"
    filler_bytes = QUOTA_LIMIT - 1000
    sql(
        "INSERT INTO project_media (id, project_id, media_kind, object_key, file_name, bytes, "
        "duration_ms, width, height, revision, account_name, created_at) VALUES "
        f"('{filler_id}', '{pid}', 'cover', '{filler_key}', 'filler.png', {filler_bytes}, "
        f"0, 0, 0, 0, 'l3qdrill', now());"
    )
    used = int(sql(f"SELECT sum(bytes) FROM project_media WHERE project_id = '{pid}';")[0][0])
    rec("B 前置：owner 已用额度 = 上限 - 1000", used == filler_bytes, f"used={used}")

    st, body = api("GET", "/v1/projects/usage", ta)
    rec("C1 额度接口回的数与真实 sum(bytes) 一致（不是前端估的）",
        st == 200 and body.get("usedBytes") == used and body.get("limitBytes") == QUOTA_LIMIT,
        f"status={st} used={body.get('usedBytes')} sql={used}")
    rec("C1 已用 99.995% → 前端会走 80% 提醒分支",
        body.get("usedBytes", 0) * 100 >= body.get("limitBytes", 1) * 80,
        f"percent={body.get('usedBytes', 0) / max(1, body.get('limitBytes', 1)) * 100:.2f}")

    # B1 多要 1001 字节（余量只有 1000）→ 越线 1 字节也要拒，且一行都不落。
    before = row_count(f"project_id = '{pid}'")
    st, body = request_upload(ta, pid, f"{PREFIX}over.mp4", 1001)
    after = row_count(f"project_id = '{pid}'")
    rec("B1 超额申请 → 413 MEDIA_QUOTA_EXCEEDED",
        st == 413 and err_code(body) == "MEDIA_QUOTA_EXCEEDED", f"status={st} code={err_code(body)}")
    rec("B1 被拒时一行都不落（不靠 24h 清理兜）", after == before, f"before={before} after={after}")
    msg = err_msg(body)
    rec("B1 报错带已用量与上限", ("已用" in msg and "上限" in msg), msg[:80])

    # B2 刚好卡线：1000 全用上 → 放行（边界不能拒）。
    st, body = request_upload(ta, pid, f"{PREFIX}fit.mp4", 1000)
    fit_id = body.get("mediaId", "")
    rec("B2 刚好卡线放行（used+bytes == 上限）", st == 200 and fit_id != "", f"status={st} code={err_code(body)}")
    if fit_id:
        api("DELETE", f"/v1/projects/{pid}/media/{fit_id}", ta)

    # B3 同 owner 的第二个项目共用同一份额度。
    ck2 = f"{PREFIX}{RUN}-second"
    st, body = api("POST", "/v1/projects", ta, {"name": "配额验收二", "clientKey": ck2})
    pid2 = (body.get("project") or {}).get("id", "")
    rec("B3 建第二个项目", st in (200, 201) and pid2 != "", f"status={st} id={pid2}")
    if pid2:
        before2 = row_count(f"project_id = '{pid2}'")
        st, body = request_upload(ta, pid2, f"{PREFIX}over2.mp4", 1001)
        after2 = row_count(f"project_id = '{pid2}'")
        rec("B3 另一个项目同样被同一额度挡住",
            st == 413 and err_code(body) == "MEDIA_QUOTA_EXCEEDED" and after2 == before2,
            f"status={st} code={err_code(body)} rows={before2}->{after2}")

    # B4 申请时少报（10 字节），实际传 2000 → 确认时按对象实际字节复判，超了就删干净。
    st, res = request_upload(ta, pid, f"{PREFIX}lie.mp4", 10)
    lie_id = res.get("mediaId", "")
    rec("B4 按 10 字节申请（预检放行）", st == 200 and lie_id != "", f"status={st} code={err_code(res)}")
    if lie_id:
        put_st, _ = put_bytes(res["uploadUrl"], b"\x00" * 2000)
        lie_key = sql(f"SELECT object_key FROM project_media WHERE id = '{lie_id}';")[0][0]
        st, body = api("POST", f"/v1/projects/{pid}/media", ta, {"mediaId": lie_id})
        rec("B4 实际超额度 → 确认时 413",
            st == 413 and err_code(body) == "MEDIA_QUOTA_EXCEEDED", f"status={st} code={err_code(body)}")
        rec("B4 超额的行被删掉（不留已确认的超额成片）", row_count(f"id = '{lie_id}'") == 0)
        rec("B4 超额的对象也被删掉", oss_exists(lie_key) is False, f"key={lie_key}")

    ok_all = all(ok for _, ok, _ in results)
    print(f"\n=== 结果：{sum(1 for _, ok, _ in results if ok)}/{len(results)} 通过")
    clean = cleanup()
    print("=== 清理干净" if clean else "=== 清理有残留，请手工核对")
    return 0 if ok_all and clean else 1


def cleanup():
    print("\n=== 清理")
    ids = sql(f"SELECT id FROM projects WHERE client_key LIKE '{PREFIX}%';")
    keys = []
    if ids:
        plist = ",".join("'" + r[0] + "'" for r in ids)
        rows = sql(f"SELECT object_key FROM project_media WHERE project_id IN ({plist});")
        keys = [r[0] for r in rows if r and r[0]]
        # 对象必须在删行之前删：object_key 只存在这张表里，行一没就再也捞不回来
        # （桶不放 ListObjects，列不出来）。
        oss_delete(keys)
        sql(f"DELETE FROM project_media WHERE project_id IN ({plist});")
        sql(f"DELETE FROM project_revisions WHERE project_id IN ({plist});")
        sql(f"DELETE FROM project_members WHERE project_id IN ({plist});")
        sql(f"DELETE FROM projects WHERE id IN ({plist});")
    # 临时账号可能带着自动创建的团队，先清外键再删用户
    sql(f"DELETE FROM team_members WHERE user_id IN (SELECT id FROM users WHERE email LIKE '{PREFIX}%')"
        f" OR team_id IN (SELECT id FROM teams WHERE owner_user_id IN (SELECT id FROM users WHERE email LIKE '{PREFIX}%'));")
    sql(f"DELETE FROM teams WHERE owner_user_id IN (SELECT id FROM users WHERE email LIKE '{PREFIX}%');")
    sql(f"DELETE FROM users WHERE email LIKE '{PREFIX}%';")
    left_p = sql(f"SELECT count(*) FROM projects WHERE client_key LIKE '{PREFIX}%';")[0][0]
    left_u = sql(f"SELECT count(*) FROM users WHERE email LIKE '{PREFIX}%';")[0][0]
    left_m = sql(f"SELECT count(*) FROM project_media WHERE file_name LIKE '%l3q%' OR id LIKE 'pm_l3q%';")[0][0]
    print(f"  残留: projects={left_p} users={left_u} project_media(l3q)={left_m}")
    print(f"  已请求删除对象: {len(keys)} 个")
    return left_p == "0" and left_u == "0" and left_m == "0"


if __name__ == "__main__":
    raise SystemExit(main())
