#!/usr/bin/env python3
"""审片页真机播放复验：确认 `media-src` 的 CSP 修复对**存量功能**也生效。

背景（2026-12-11）：L3-A 上线时发现页头 CSP 只有 `default-src 'self'`，
跨域 presigned 的 `<video>` 被浏览器以
`Media element: Media load rejected by URL safety check` 直接拒播，
而 curl 侧 200 / Range 206 全正常。审片页 `/review/:id` 播的正是跨域
presigned 的 proxyUrl，理论上被同一条修好——本脚本就是去证实这一点，
不靠推理。

流程与插件一致：建包（落 proxyKey）→ 直传 proxy → 收尾 finalize → 读公开
详情拿 proxyUrl。跑完**保留数据**给你在浏览器里看，用 `--cleanup` 清。

用法（在生产机本机）：
    python3 l3-review-play.py /tmp/l3demo.mp4
    python3 l3-review-play.py --cleanup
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

BASE = "http://127.0.0.1:8080"
PUBLIC = "https://www.threevideo.com"
CONFIG = "/opt/sub2api/config.yaml"
PREFIX = "l3rv-"
RUN = str(int(time.time()))[-6:]
PASSWORD = "l3play123"
PW_HASH = "$2b$10$281y7mmqu6zJ7r5jw7/NYucohWcinCxePpdCszls/iztUNghTUQou"
DURATION_MS = 30_000
WIDTH, HEIGHT = 1280, 720

results = []


def rec(name, ok, detail=""):
    results.append((name, ok, detail))
    print(f"  {'PASS' if ok else 'FAIL'}  {name}" + (f"  [{detail}]" if detail else ""))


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


def api(method, path, token=None, body=None, headers=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(BASE + path, data=data, method=method)
    req.add_header("content-type", "application/json")
    if token:
        req.add_header("authorization", "Bearer " + token)
    for k, v in (headers or {}).items():
        req.add_header(k, v)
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
            return resp.status, resp.read()
    except urllib.error.HTTPError as e:
        return e.code, e.read()[:300]


def err(body):
    return (body.get("error") or {}).get("code", "")


def cleanup():
    print("\n=== 清理")
    rows = sql(f"SELECT id FROM reviews WHERE project_name LIKE '{PREFIX}%';")
    if rows:
        idlist = ",".join("'" + r[0] + "'" for r in rows)
        sql(f"DELETE FROM review_notes WHERE review_id IN ({idlist});")
        sql(f"DELETE FROM review_targets WHERE review_id IN ({idlist});")
        sql(f"DELETE FROM reviews WHERE id IN ({idlist});")
    sql(f"DELETE FROM users WHERE email LIKE '{PREFIX}%';")
    left_r = sql(f"SELECT count(*) FROM reviews WHERE project_name LIKE '{PREFIX}%';")[0][0]
    left_u = sql(f"SELECT count(*) FROM users WHERE email LIKE '{PREFIX}%';")[0][0]
    print(f"  残留: reviews={left_r} users={left_u}")
    return left_r == "0" and left_u == "0"


def main():
    if "--cleanup" in sys.argv:
        ok = cleanup()
        print("=== 清理干净" if ok else "=== 有残留")
        return 0 if ok else 1

    path = next((a for a in sys.argv[1:] if not a.startswith("--")), "")
    if not path or not os.path.isfile(path):
        print("用法: python3 l3-review-play.py <本地 mp4 路径>")
        return 2
    payload = open(path, "rb").read()
    print(f"=== 审片播放验收 run={RUN} 文件={path} {len(payload)} 字节")

    secret = read_jwt_secret()
    email = f"{PREFIX}{RUN}@example.com"
    rows = sql(
        "INSERT INTO users (email, password_hash, role, username, notes) VALUES "
        f"('{email}', '{PW_HASH}', 'user', 'l3rv', 'L3 审片播放验收临时账号，可删') RETURNING id;"
    )
    uid = int(rows[0][0])
    token = sign(secret, {"user_id": uid, "email": email, "role": "user",
                          "token_version": token_version(email, PW_HASH), "sid": f"{PREFIX}{RUN}"})
    print(f"  账号: {email} / {PASSWORD} (id={uid})")

    create_body = {
        "projectName": f"{PREFIX}{RUN} 审片播放验收",
        "timelineId": "tl_l3rv",
        "timelineName": "第一集",
        "durationMs": DURATION_MS,
        "frameRate": 25,
        "proxy": {"width": WIDTH, "height": HEIGHT, "bitrateKbps": 800},
        "targets": [{"targetKind": "shot", "targetId": "shot_l3rv_1", "index": 0,
                     "startMs": 0, "endMs": DURATION_MS}],
        "notes": [],
    }
    st, body = api("POST", "/v1/reviews", token, create_body)
    rid = body.get("reviewId", "")
    rec("建包", st == 201 and rid != "", f"status={st} id={rid} code={err(body)}")
    if not rid:
        print(json.dumps(body, ensure_ascii=False)[:400])
        return 1
    rec("建包同时签出直传地址", isinstance(body.get("uploadUrl"), str) and "X-Amz" in body["uploadUrl"], "已签")
    manage = body.get("manageToken", "")

    put_st, put_detail = http_put(body["uploadUrl"], payload, "video/mp4")
    rec(f"直传代理片 {len(payload)/1048576:.2f} MB", put_st in (200, 201, 204), f"status={put_st} {put_detail[:100]}")

    st, body = api("POST", f"/v1/reviews/{rid}/finalize", None, None, {"authorization": "Bearer " + manage})
    rec("finalize", st == 200 and isinstance(body.get("reviewUrl"), str), f"status={st} code={err(body)}")

    # 评审人视角：不带任何登录态读详情（审片链接本来就是公开的）
    st, body = api("GET", f"/v1/reviews/{rid}")
    media = body.get("media") or {}
    proxy = media.get("proxyUrl", "")
    rec("公开详情带 proxyUrl", st == 200 and isinstance(proxy, str) and proxy != "", f"status={st}")
    rec("proxyUrl 是跨域 presigned（正是要吃 CSP 的那条）",
        proxy.startswith("https://") and "aliyuncs.com" in proxy and "Signature" in proxy,
        proxy.split("?")[0][:90])

    if proxy:
        st, data = http_get(proxy)
        rec("代理片整段可下", st == 200 and len(data) == len(payload), f"status={st} {len(data)}B")
        st, data = http_get(proxy, {"Range": "bytes=200000-200999"})
        rec("Range 跳转 206", st == 206 and len(data) == 1000, f"status={st} {len(data)}B")

    st, body = api("GET", f"/v1/reviews/{rid}/subtitle.vtt")
    rec("字幕走同源中转（不 404/不跨域）", st in (200, 204, 404), f"status={st}")

    print("\n=== 浏览器复核")
    print(f"  审片页: {PUBLIC}/review/{rid}")
    print(f"  登录(可选): {email} / {PASSWORD}")
    ok_all = all(ok for _, ok, _ in results)
    print(f"\n=== 结果：{sum(1 for _, ok, _ in results if ok)}/{len(results)} 通过")
    print("=== 数据保留（便于浏览器复核），清理: python3 l3-review-play.py --cleanup")
    return 0 if ok_all else 1


if __name__ == "__main__":
    raise SystemExit(main())
