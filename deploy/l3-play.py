#!/usr/bin/env python3
"""L3-A 真机播放验收：用一部真成片走「申请→直传→确认→播放」全链路。

与 l3-media-acceptance.py 的区别：那个用假字节验协议，这个用真 30 秒 720p
mp4 验「网页上真能播」。为了能用浏览器登录看效果，账号用的是真实 bcrypt
密码（默认 l3play123），所以跑完不自动清理——要清理就带 --cleanup。

用法（在生产机本机）：
    python3 l3-play.py /tmp/l3demo.mp4
    python3 l3-play.py --cleanup            # 只清 l3play- 残留
"""
import base64
import hashlib
import hmac
import json
import os
import re
import subprocess
import sys
import time
import urllib.error
import urllib.request
from email import utils as email_utils

BASE = "http://127.0.0.1:8080"
PUBLIC = "https://www.threevideo.com"
CONFIG = "/opt/sub2api/config.yaml"
PREFIX = "l3play-"
RUN = str(int(time.time()))[-6:]
PASSWORD = "l3play123"
# 本地 python3 -c "import bcrypt;bcrypt.hashpw(b'l3play123', bcrypt.gensalt(10))" 生成的
PW_HASH = sys.argv[2] if len(sys.argv) > 2 and sys.argv[2].startswith("$2") else \
    "$2b$10$9OoQSILg.TIWBUGXnQNnx.8eNU4eWEal47fDsNVRYN4sJB/Lxyhwe"
DURATION_MS = 30_000
WIDTH, HEIGHT = 1280, 720

results = []


def rec(name, ok, detail=""):
    results.append((name, ok, detail))
    print(f"  {'PASS' if ok else 'FAIL'}  {name}" + (f"  [{detail}]" if detail else ""))


def read_review_storage():
    """review_storage 段的 bucket / endpoint / AK / SK。只在段内找——全文件正则的
    `secret:` 会先撞上 jwt.secret，段内键名是 `secret_access_key`。"""
    import yaml
    with open(CONFIG, encoding="utf-8") as f:
        cfg = yaml.safe_load(f) or {}
    st = cfg.get("review_storage") or {}
    host = str(st.get("endpoint", "")).replace("https://", "").replace("http://", "").rstrip("/")
    return st.get("bucket", ""), host, st.get("access_key_id", ""), st.get("secret_access_key", "")


def oss_delete(keys):
    """按精确 key 删对象（V1 签名，虚拟主机风格）。桶不放 ListObjects，只能点名删。"""
    if not keys:
        return
    bucket, host, ak, sk = read_review_storage()
    if not (bucket and host and ak and sk):
        print("  ! review_storage 配置不全，跳过对象清理（会留垃圾）")
        return
    for key in keys:
        date = email_utils.formatdate(usegmt=True)
        to_sign = f"DELETE\n\n\n{date}\n/{bucket}/{key}"
        sig = base64.b64encode(hmac.new(sk.encode(), to_sign.encode(), hashlib.sha1).digest()).decode()
        req = urllib.request.Request(f"https://{bucket}.{host}/{key}", method="DELETE")
        req.add_header("Authorization", f"OSS {ak}:{sig}")
        req.add_header("Date", date)
        try:
            with urllib.request.urlopen(req, timeout=30) as resp:
                print(f"  删对象 {resp.status} {key}")
        except urllib.error.HTTPError as e:
            print(f"  ! 删对象失败 {e.code} {key} {e.read().decode('utf-8', 'replace')[:160]}")


def read_db_password():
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
    env = dict(os.environ, PGPASSWORD=DB_PASSWORD)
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


def b64(raw):
    return base64.urlsafe_b64encode(raw).rstrip(b"=").decode()


def token_version(email, password_hash):
    digest = hashlib.sha256((email.lower().strip() + "\n" + password_hash).encode()).digest()
    return int.from_bytes(digest[:8], "big") & 0x7FFFFFFFFFFFFFFF


def sign(secret, claims):
    header = {"alg": "HS256", "typ": "JWT"}
    now = int(time.time())
    payload = dict(claims, iat=now, nbf=now - 5, exp=now + 7200, sub=str(claims["user_id"]))
    si = b64(json.dumps(header, separators=(",", ":")).encode()) + "." + \
        b64(json.dumps(payload, separators=(",", ":")).encode())
    return si + "." + b64(hmac.new(secret.encode(), si.encode(), hashlib.sha256).digest())


def api(method, path, token=None, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(BASE + path, data=data, method=method)
    req.add_header("content-type", "application/json")
    if token:
        req.add_header("authorization", "Bearer " + token)
    try:
        with urllib.request.urlopen(req, timeout=120) as resp:
            text = resp.read().decode("utf-8", "replace")
            return resp.status, (json.loads(text) if text else {})
    except urllib.error.HTTPError as e:
        text = e.read().decode("utf-8", "replace")
        try:
            return e.code, json.loads(text)
        except json.JSONDecodeError:
            return e.code, {"raw": text[:300]}


def http_put(url, payload, content_type):
    req = urllib.request.Request(url, data=payload, method="PUT")
    req.add_header("content-type", content_type)
    try:
        with urllib.request.urlopen(req, timeout=300) as resp:
            return resp.status, ""
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode("utf-8", "replace")[:300]


def http_get(url, headers=None):
    req = urllib.request.Request(url, method="GET")
    for k, v in (headers or {}).items():
        req.add_header(k, v)
    try:
        with urllib.request.urlopen(req, timeout=300) as resp:
            return resp.status, resp.headers, resp.read()
    except urllib.error.HTTPError as e:
        return e.code, e.headers, e.read()[:300]


def cleanup():
    print("\n=== 清理")
    rows = sql(f"SELECT id FROM projects WHERE client_key LIKE '{PREFIX}%';")
    if rows:
        plist = ",".join("'" + r[0] + "'" for r in rows)
        # 先取 object_key 再删行：key 只存在这张表里，行一没就再也捞不回来
        # （桶不放 ListObjects）。删行不删对象正是 2026-12-11 留下孤儿的原因。
        keys = [r[0] for r in sql(f"SELECT object_key FROM project_media WHERE project_id IN ({plist});") if r and r[0]]
        oss_delete(keys)
        sql(f"DELETE FROM project_media WHERE project_id IN ({plist});")
        sql(f"DELETE FROM project_revisions WHERE project_id IN ({plist});")
        sql(f"DELETE FROM project_members WHERE project_id IN ({plist});")
        sql(f"DELETE FROM projects WHERE id IN ({plist});")
    else:
        keys = []
    # 临时账号带的自动团队会挡住删用户的外键
    sql(f"DELETE FROM team_members WHERE user_id IN (SELECT id FROM users WHERE email LIKE '{PREFIX}%')"
        f" OR team_id IN (SELECT id FROM teams WHERE owner_user_id IN (SELECT id FROM users WHERE email LIKE '{PREFIX}%'));")
    sql(f"DELETE FROM teams WHERE owner_user_id IN (SELECT id FROM users WHERE email LIKE '{PREFIX}%');")
    sql(f"DELETE FROM users WHERE email LIKE '{PREFIX}%';")
    left_p = sql(f"SELECT count(*) FROM projects WHERE client_key LIKE '{PREFIX}%';")[0][0]
    left_u = sql(f"SELECT count(*) FROM users WHERE email LIKE '{PREFIX}%';")[0][0]
    media = sql(f"SELECT count(*) FROM project_media WHERE object_key LIKE 'reviews/project-media/%';")[0][0]
    print(f"  残留: projects={left_p} users={left_u}（成片全表={media}，仅统计不删他人）")
    print(f"  已删对象: {len(keys)} 个")
    return left_p == "0" and left_u == "0"


def main():
    if "--cleanup" in sys.argv:
        ok = cleanup()
        print("=== 清理干净" if ok else "=== 有残留")
        return 0 if ok else 1

    path = next((a for a in sys.argv[1:] if not a.startswith("--") and not a.startswith("$2")), "")
    if not path or not os.path.isfile(path):
        print("用法: python3 l3-play.py <本地 mp4 路径>")
        return 2
    payload = open(path, "rb").read()
    print(f"=== L3-A 真机播放验收 run={RUN} 文件={path} {len(payload)} 字节")

    secret = read_jwt_secret()
    email = f"{PREFIX}{RUN}@example.com"
    rows = sql(
        "INSERT INTO users (email, password_hash, role, username, notes) VALUES "
        f"('{email}', '{PW_HASH}', 'user', 'l3play', 'L3-A 播放验收临时账号，可删') RETURNING id;"
    )
    uid = int(rows[0][0])
    token = sign(secret, {"user_id": uid, "email": email, "role": "user",
                          "token_version": token_version(email, PW_HASH), "sid": f"{PREFIX}{RUN}"})
    print(f"  账号: {email} / {PASSWORD} (id={uid})")

    st, body = api("POST", "/v1/projects", token, {"name": "L3 播放验收", "clientKey": f"{PREFIX}{RUN}"})
    pid = (body.get("project") or {}).get("id", "")
    rec("建项目", st in (200, 201) and bool(pid), f"status={st} id={pid}")
    if not pid:
        return 1

    st, body = api("POST", f"/v1/projects/{pid}/media/upload-url", token, {
        "kind": "video", "fileName": os.path.basename(path), "bytes": len(payload),
        "durationMs": DURATION_MS, "width": WIDTH, "height": HEIGHT, "revision": 12,
    })
    rec("申请直传地址", st == 200 and "uploadUrl" in body, f"status={st}")
    if st != 200:
        print(json.dumps(body, ensure_ascii=False)[:400])
        return 1
    mid = body["mediaId"]

    t0 = time.time()
    put_st, put_detail = http_put(body["uploadUrl"], payload, "video/mp4")
    rec(f"直传 {len(payload)/1048576:.2f} MB", put_st in (200, 201, 204),
        f"status={put_st} {time.time()-t0:.1f}s {put_detail[:120]}")

    st, body = api("POST", f"/v1/projects/{pid}/media", token, {"mediaId": mid})
    media = body.get("media") or {}
    rec("确认登记", st == 200, f"status={st}")
    rec("回填真实字节", media.get("bytes") == len(payload), f"bytes={media.get('bytes')}")
    # 注意这条**不是**在验探测：服务端 Confirm 只做 HEAD（拿字节数），时长/分辨率
    # 是客户端在申请体里送的，这里只是"送什么回来什么"。真正的探测由插件的
    # `tests/live-project-media.test.ts` 验（本地 ffmpeg 探 → 送 → 网页显示 0:02 · 640×360）。
    rec("申请体里的时长/分辨率原样回读", media.get("durationMs") == DURATION_MS
        and media.get("width") == WIDTH and media.get("height") == HEIGHT,
        f"{media.get('durationMs')}ms {media.get('width')}x{media.get('height')}")

    # 播放器要能整段拉、也要能 Range 跳转（拖进度条靠 206）
    st, body = api("GET", f"/v1/projects/{pid}/media", token)
    listed = body.get("media") or []
    rec("列表有新成片", len(listed) == 1, f"count={len(listed)}")
    url = (listed[0] if listed else {}).get("url", "")
    st, headers, data = http_get(url)
    rec("成片整段可下", st == 200 and len(data) == len(payload), f"status={st} {len(data)}B")
    st, headers, data = http_get(url, {"Range": "bytes=100000-100999"})
    rec("Range 跳转 206", st == 206 and len(data) == 1000, f"status={st} {len(data)}B")

    print("\n=== 网页验收地址")
    print(f"  列表: {PUBLIC}/projects")
    print(f"  详情: {PUBLIC}/projects/{pid}")
    print(f"  登录: {email} / {PASSWORD}")

    ok_all = all(ok for _, ok, _ in results)
    print(f"\n=== 结果：{sum(1 for _, ok, _ in results if ok)}/{len(results)} 通过")
    print("=== 数据保留（便于浏览器复核），清理: python3 l3-play.py --cleanup")
    return 0 if ok_all else 1


if __name__ == "__main__":
    raise SystemExit(main())
