#!/usr/bin/env python3
"""为插件侧线上契约用例准备一次性凭据：临时账号 + 一个云端项目。

只在生产机本机跑；输出 TOKEN/PROJECT/USER_ID/TEAM_ID 四行，供本地 `source` 用。
清理时反过来用 --cleanup（先删项目/团队，再删用户）。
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
CONFIG = "/opt/sub2api/config.yaml"
PREFIX = "l3plug-"
RUN = str(int(time.time()))[-6:]
EMAIL = f"{PREFIX}{RUN}@example.com"
PASSWORD = "l3plug123"
# bcrypt(PASSWORD, cost=10)，本地生成，避免生产机装 bcrypt 依赖
PW_HASH = "$2b$10$0SJlQohSZmgypy5Vyzgwoez0cMwC2sP..ggZIiGT8EWtUBfBV6kvC"
CLIENT_KEY = f"{PREFIX}{RUN}"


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


def api(method, path, token=None, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(BASE + path, data=data, method=method)
    req.add_header("content-type", "application/json")
    if token:
        req.add_header("authorization", "Bearer " + token)
    try:
        with urllib.request.urlopen(req, timeout=60) as resp:
            return resp.status, json.loads(resp.read() or b"{}")
    except urllib.error.HTTPError as e:
        raw = e.read().decode("utf-8", "replace")
        try:
            return e.code, json.loads(raw or "{}")
        except json.JSONDecodeError:
            return e.code, {"raw": raw[:300]}


def verify_password():
    """用真实登录端点验一次密码。

    PW_HASH 是写死的 bcrypt 串，一旦它与 PASSWORD 不是一对（历史上就发生过：
    抄来的 hash 对应的是别的口令），插件在界面上会永远登不进去，而脚本本身
    一切正常——错误只在几十步之外的 UI 里冒出来。建号后当场验一次最便宜。
    """
    req = urllib.request.Request(
        f"{BASE}/api/v1/auth/login",
        data=json.dumps({"email": EMAIL, "password": PASSWORD}).encode(),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:
            return resp.status == 200, resp.status
    except urllib.error.HTTPError as e:
        return False, e.code


def main():
    secret = read_jwt_secret()
    rows = sql(
        "INSERT INTO users (email, password_hash, role, username, notes) VALUES "
        f"('{EMAIL}', '{PW_HASH}', 'user', 'l3plug', 'L3 插件上传线上用例临时账号，可删') RETURNING id;"
    )
    uid = int(rows[0][0])

    ok, st = verify_password()
    if not ok:
        print(f"密码自检失败 status={st}：PW_HASH 与 PASSWORD({PASSWORD}) 不匹配，"
              f"插件将无法登录。用 `python3 -c \"import bcrypt;print(bcrypt.hashpw(b'{PASSWORD}', bcrypt.gensalt(10)).decode())\"` "
              f"重新生成后替换脚本里的 PW_HASH。", file=sys.stderr)
        sql(f"DELETE FROM users WHERE id = {uid};")
        return 1

    token = sign(secret, {"user_id": uid, "email": EMAIL, "role": "user",
                          "token_version": token_version(EMAIL, PW_HASH), "sid": f"{PREFIX}{RUN}"})

    st, body = api("POST", "/v1/projects", token,
                   {"name": f"{PREFIX}{RUN} 插件上传验收", "clientKey": CLIENT_KEY})
    proj = (body.get("project") or {})
    pid = proj.get("id", "")
    if st not in (200, 201) or pid == "":
        print(f"建项目失败 status={st} {json.dumps(body, ensure_ascii=False)[:300]}", file=sys.stderr)
        sql(f"DELETE FROM users WHERE id = {uid};")
        return 1

    team = sql(f"SELECT id FROM teams WHERE owner_user_id = {uid};")
    team_id = team[0][0] if team else ""

    print(f"DSH_CLOUD_LIVE_TOKEN={token}")
    print(f"DSH_CLOUD_LIVE_PROJECT={pid}")
    print(f"# email={EMAIL} password={PASSWORD} user_id={uid} team_id={team_id} client_key={CLIENT_KEY}")
    return 0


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
    keys = [k for k in keys if k]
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


def cleanup():
    print("=== 清理")
    ids = sql(f"SELECT id FROM projects WHERE client_key LIKE '{PREFIX}%';")
    if ids:
        plist = ",".join("'" + r[0] + "'" for r in ids)
        # 先取 key 再删行：object_key 只存在这张表里，行一没就不可考（桶列不出来）
        keys = [r[0] for r in sql(f"SELECT object_key FROM project_media WHERE project_id IN ({plist});") if r and r[0]]
        oss_delete(keys)
        sql(f"DELETE FROM project_media WHERE project_id IN ({plist});")
        sql(f"DELETE FROM project_revisions WHERE project_id IN ({plist});")
        sql(f"DELETE FROM project_members WHERE project_id IN ({plist});")
        sql(f"DELETE FROM projects WHERE id IN ({plist});")
    sql(f"DELETE FROM team_members WHERE user_id IN (SELECT id FROM users WHERE email LIKE '{PREFIX}%')"
        f" OR team_id IN (SELECT id FROM teams WHERE owner_user_id IN (SELECT id FROM users WHERE email LIKE '{PREFIX}%'));")
    sql(f"DELETE FROM teams WHERE owner_user_id IN (SELECT id FROM users WHERE email LIKE '{PREFIX}%');")
    sql(f"DELETE FROM users WHERE email LIKE '{PREFIX}%';")
    left_p = sql(f"SELECT count(*) FROM projects WHERE client_key LIKE '{PREFIX}%';")[0][0]
    left_u = sql(f"SELECT count(*) FROM users WHERE email LIKE '{PREFIX}%';")[0][0]
    left_media = sql(f"SELECT count(*) FROM project_media WHERE project_id NOT IN (SELECT id FROM projects);")[0][0]
    print(f"  残留: projects={left_p} users={left_u} 孤儿成片行={left_media}")
    return left_p == "0" and left_u == "0"


if __name__ == "__main__":
    if "--cleanup" in sys.argv:
        ok = cleanup()
        print("=== 清理干净" if ok else "=== 有残留")
        raise SystemExit(0 if ok else 1)
    raise SystemExit(main())
