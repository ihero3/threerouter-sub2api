#!/usr/bin/env python3
"""GetPack uuid+version 线上复现探针（在生产机本机跑）。

面板「同步此包」传的是 packs 列表里的 uuid + version。旧 handler 只要 version
非空就拿 uuid 当 slug 查，稳定 404「技能包不存在」。这个脚本用一次性账号打
真实生产，分别验证四种取法：

    GET /packs/:uuid?version=<真版本>   → 期望 200（修复前 404）
    GET /packs/:uuid?version=9.9.9      → 期望 404（版本锁定）
    GET /packs/:uuid                    → 期望 200（无版本）
    GET /packs/:slug?version=<真版本>   → 期望 200（slug 老路径不能 regress）

用法：
    python3 getpack-uuid-probe.py            # 造账号 → 探测 → 清理
    python3 getpack-uuid-probe.py --cleanup  # 只清理残留

退出码 0 = 四条全符合期望；1 = 有不符合（会打印实际状态码）。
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

BASE = "http://127.0.0.1:8080/api/v1/skills"
CONFIG = "/opt/sub2api/config.yaml"
PREFIX = "gppack-"
RUN = str(int(time.time()))[-6:]
EMAIL = f"{PREFIX}{RUN}@example.com"
PASSWORD = "gppack123"
# bcrypt(PASSWORD, cost=10)
PW_HASH = "$2b$10$281y7mmqu6zJ7r5jw7/NYucohWcinCxePpdCszls/iztUNghTUQou"


def read_db_password():
    with open(CONFIG, encoding="utf-8") as f:
        in_db = False
        for line in f:
            if re.match(r"^database:", line):
                in_db = True
                continue
            if in_db:
                if line and not line.startswith((" ", "\t")):
                    break
                m = re.match(r'\s+password:\s*"([^"]*)"', line)
                if m:
                    return m.group(1)
    return ""


DB_PASSWORD = read_db_password()


def sql(statement):
    env = dict(os.environ, PGPASSWORD=DB_PASSWORD)
    out = subprocess.run(
        ["psql", "-h", "127.0.0.1", "-U", "sub2api", "-d", "sub2api", "-tAF", "\t", "-c", statement],
        capture_output=True, text=True, env=env,
    )
    if out.returncode != 0:
        raise RuntimeError(f"SQL 失败: {statement}\n{out.stderr.strip()[:300]}")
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


def get(path, token):
    req = urllib.request.Request(BASE + path, method="GET")
    req.add_header("authorization", "Bearer " + token)
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:
            return resp.status, resp.read()
    except urllib.error.HTTPError as e:
        return e.code, e.read()


def cleanup():
    print("=== 清理")
    sql(f"DELETE FROM team_members WHERE user_id IN (SELECT id FROM users WHERE email LIKE '{PREFIX}%')"
        f" OR team_id IN (SELECT id FROM teams WHERE owner_user_id IN (SELECT id FROM users WHERE email LIKE '{PREFIX}%'));")
    sql(f"DELETE FROM teams WHERE owner_user_id IN (SELECT id FROM users WHERE email LIKE '{PREFIX}%');")
    sql(f"DELETE FROM users WHERE email LIKE '{PREFIX}%';")
    left = sql(f"SELECT count(*) FROM users WHERE email LIKE '{PREFIX}%';")[0][0]
    print(f"  残留临时账号: {left}")
    return left == "0"


def probe():
    secret = read_jwt_secret()
    rows = sql(
        "INSERT INTO users (email, password_hash, role, username, notes) VALUES "
        f"('{EMAIL}', '{PW_HASH}', 'user', 'gppack', 'GetPack uuid+version 探针临时账号，可删') RETURNING id;"
    )
    uid = int(rows[0][0])
    token = sign(secret, {"user_id": uid, "email": EMAIL, "role": "user",
                          "token_version": token_version(EMAIL, PW_HASH), "sid": f"{PREFIX}{RUN}"})
    ok = True
    try:
        st, raw = get("/packs?limit=10", token)
        if st != 200:
            print(f"GET /packs: {st} {raw[:200]!r}")
            return False
        packs = json.loads(raw).get("packs", [])
        if not packs:
            print("生产没有可见包，探针无法继续")
            return False
        pack = packs[0]
        pid, slug, version = pack["id"], pack["slug"], pack["version"]
        print(f"取样包: id={pid} slug={slug} version={version} name={pack.get('name', '')}")

        from urllib.parse import quote
        cases = [
            ("uuid + 真版本", f"/packs/{quote(pid)}?version={quote(version)}", 200),
            ("uuid + 错版本", f"/packs/{quote(pid)}?version=9.9.9", 404),
            ("uuid 无版本", f"/packs/{quote(pid)}", 200),
            ("slug + 真版本", f"/packs/{quote(slug)}?version={quote(version)}", 200),
        ]
        for label, path, want in cases:
            status, body = get(path, token)
            mark = "OK" if status == want else "!!"
            print(f"  {mark} {label}: {status} (期望 {want})")
            if status != want:
                print(f"      body: {body[:200]!r}")
                ok = False
        return ok
    finally:
        cleanup()


if __name__ == "__main__":
    if len(sys.argv) > 1 and sys.argv[1] == "--cleanup":
        sys.exit(0 if cleanup() else 1)
    sys.exit(0 if probe() else 1)
