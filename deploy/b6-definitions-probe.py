#!/usr/bin/env python3
"""B6 云端散条技能的线上契约探针（在生产机本机跑）。

替身里可以随便塞 prompt / labels，证明不了真服务端会回什么。这个脚本用一次性
账号打真实的 `GET /api/v1/skills/definitions?limit=1000`，逐项核对插件
`definitionFrom()` 依赖的字段形状，报告条目数、正文长度、kind/label 分布。

用法：
    python3 b6-definitions-probe.py            # 建临时账号 → 探测 → 立即清理
    python3 b6-definitions-probe.py --cleanup  # 只清理残留临时账号

退出码 0 = 契约满足；1 = 有字段不符合插件假设（会打印具体条目）。
"""
import base64
import collections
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
CONFIG = "/opt/sub2api/config.yaml"
PREFIX = "b6probe-"
RUN = str(int(time.time()))[-6:]
EMAIL = f"{PREFIX}{RUN}@example.com"
PASSWORD = "b6probe123"
# bcrypt(PASSWORD, cost=10)，本地生成，生产机不需要 bcrypt 依赖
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


def get_definitions(token=None):
    req = urllib.request.Request(BASE + "/api/v1/skills/definitions?limit=1000", method="GET")
    if token:
        req.add_header("authorization", "Bearer " + token)
    try:
        with urllib.request.urlopen(req, timeout=120) as resp:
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
        f"('{EMAIL}', '{PW_HASH}', 'user', 'b6probe', 'B6 云端条目契约探针临时账号，可删') RETURNING id;"
    )
    uid = int(rows[0][0])
    token = sign(secret, {"user_id": uid, "email": EMAIL, "role": "user",
                          "token_version": token_version(EMAIL, PW_HASH), "sid": f"{PREFIX}{RUN}"})
    ok = True
    try:
        st, unauth = get_definitions()
        print(f"未登录 GET /definitions: {st} (期望 401)")
        if st != 401:
            ok = False

        st, raw = get_definitions(token)
        print(f"登录 GET /definitions?limit=1000: {st}, {len(raw)} bytes")
        if st != 200:
            print(f"  body: {raw[:300]!r}")
            return False
        body = json.loads(raw)
        skills = body.get("skills", [])
        print(f"  total={body.get('total')} len(skills)={len(skills)}")
        if len(skills) < 900:
            print("  ! limit=1000 没取满生产库条目，插件界面会漏条目")
            ok = False

        kinds = collections.Counter()
        labels = collections.Counter()
        origins = collections.Counter()
        bad = []
        for index, entry in enumerate(skills):
            for key in ("slug", "kind", "name", "prompt"):
                if not isinstance(entry.get(key), str) or entry[key] == "":
                    bad.append((index, f"缺 {key}", str(entry.get(key))[:40]))
                    break
            else:
                if entry["kind"] not in ("director", "reverse"):
                    bad.append((index, "kind 非法", entry["kind"]))
                if not isinstance(entry.get("labels", []), list):
                    bad.append((index, "labels 不是数组", str(entry.get("labels"))[:40]))
                kinds[entry["kind"]] += 1
                origins[entry.get("origin", "")] += 1
                for label in entry.get("labels") or []:
                    labels[str(label)] += 1
        print(f"  kind: {dict(kinds)}")
        print(f"  origin: {dict(origins)}")
        print(f"  label top10: {labels.most_common(10)}")
        prompts = [len(entry.get("prompt", "")) for entry in skills if isinstance(entry, dict)]
        if prompts:
            print(f"  prompt 长度: min={min(prompts)} max={max(prompts)} avg={sum(prompts)//len(prompts)}")
        if bad:
            print(f"  ! {len(bad)} 条不满足插件 definitionFrom() 的假设，前 5 条：{bad[:5]}")
            ok = False
        else:
            print("  字段形状全部满足插件 definitionFrom()（slug/kind/name/prompt 非空，labels 数组）")
        return ok
    finally:
        cleanup()


if __name__ == "__main__":
    if len(sys.argv) > 1 and sys.argv[1] == "--cleanup":
        sys.exit(0 if cleanup() else 1)
    sys.exit(0 if probe() else 1)
