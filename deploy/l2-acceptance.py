#!/usr/bin/env python3
"""L2-1~L2-6 服务端验收（在生产机本机跑，只用专用测试账号）。

为什么这样做：真机界面验收需要两份真实 www 登录态，而 JWT 除签名外还校验
TokenVersion（email+password_hash 指纹，可精确计算）与会话绑定（bnd 为空则跳过）。
所以造 3 个一次性测试用户 + 自签 HS256 token，就能把 §5 矩阵的服务端部分跑完，
完全不碰真实用户、不落地任何生产 token。

安全边界：
  - 测试用户 email 前缀 l2drill-、项目 client_key 前缀 l2drill-，一眼可辨；
  - 脚本结尾无条件清理（用户 / 项目 / 版本 / 成员），失败也清；
  - 只连 127.0.0.1:8080，不碰外网。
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
CONFIG = "/opt/sub2api/config.yaml"
PREFIX = "l2drill-"
RUN = str(int(time.time()))[-6:]

results = []


def rec(name, ok, detail=""):
    results.append((name, ok, detail))
    print(f"  {'PASS' if ok else 'FAIL'}  {name}" + (f"  [{detail}]" if detail else ""))


def sql(statement):
    """以 sub2api 用户执行 SQL，返回行（tab 分隔）。密码从环境变量取。"""
    env = dict(os.environ)
    env["PGPASSWORD"] = os.environ.get("PGPASSWORD", "")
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
    """与 Go resolvedTokenVersion 完全一致：sha256(lower(email)+'\\n'+hash) 前 8 字节。"""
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


def api(method, path, token=None, body=None, raw=None):
    data = raw if raw is not None else (None if body is None else json.dumps(body).encode())
    req = urllib.request.Request(BASE + path, data=data, method=method)
    req.add_header("content-type", "application/json")
    if token:
        req.add_header("authorization", "Bearer " + token)
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:
            text = resp.read().decode("utf-8", "replace")
            return resp.status, (json.loads(text) if text else {})
    except urllib.error.HTTPError as e:
        text = e.read().decode("utf-8", "replace")
        try:
            return e.code, json.loads(text)
        except json.JSONDecodeError:
            return e.code, {"raw": text[:200]}


def make_user(tag):
    email = f"{PREFIX}{RUN}-{tag}@local.invalid"
    pw_hash = "$2a$10$" + "x" * 53  # 不用于登录，只参与 token_version 指纹
    rows = sql(
        "INSERT INTO users (email, password_hash, role, username, notes) VALUES "
        f"('{email}', '{pw_hash}', 'user', 'l2drill', 'L2 验收临时账号，可删') "
        "RETURNING id;"
    )
    return int(rows[0][0]), email, pw_hash


def cleanup():
    print("\n=== 清理")
    ids = sql(f"SELECT id FROM projects WHERE client_key LIKE '{PREFIX}%';")
    if ids:
        plist = ",".join("'" + r[0] + "'" for r in ids)
        sql(f"DELETE FROM project_revisions WHERE project_id IN ({plist});")
        sql(f"DELETE FROM project_members WHERE project_id IN ({plist});")
        sql(f"DELETE FROM projects WHERE id IN ({plist});")
    sql(f"DELETE FROM users WHERE email LIKE '{PREFIX}%';")
    left_p = sql(f"SELECT count(*) FROM projects WHERE client_key LIKE '{PREFIX}%';")[0][0]
    left_u = sql(f"SELECT count(*) FROM users WHERE email LIKE '{PREFIX}%';")[0][0]
    print(f"  残留: projects={left_p} users={left_u}")
    return left_p == "0" and left_u == "0"


def sync_json(name, marker):
    return json.dumps({
        "version": 2,
        "project": {"name": name, "id": f"{PREFIX}{RUN}"},
        "episodes": [{"id": "ep-1", "name": "第一集", "segments": []}],
        "marker": marker,
    }, ensure_ascii=False)


def main():
    print(f"=== L2 验收开始 run={RUN}")
    secret = read_jwt_secret()
    a_id, a_email, a_pw = make_user("a")
    b_id, b_email, b_pw = make_user("b")
    c_id, c_email, c_pw = make_user("c")
    print(f"  测试账号: A={a_id} B={b_id} C={c_id}")

    def tk(uid, email, pw, sid):
        return sign(secret, {
            "user_id": uid, "email": email, "role": "user",
            "token_version": token_version(email, pw), "sid": sid,
        })

    ta, tb, tc = tk(a_id, a_email, a_pw, f"{PREFIX}a"), tk(b_id, b_email, b_pw, f"{PREFIX}b"), tk(c_id, c_email, c_pw, f"{PREFIX}c")

    # --- 建项目
    ck = f"{PREFIX}{RUN}-main"
    st, body = api("POST", "/v1/projects", ta, {"name": "验收项目", "clientKey": ck})
    pid = body.get("project", {}).get("id", "")
    rec("建项目 201/200", st in (200, 201) and pid != "", f"status={st} id={pid}")
    if not pid:
        return 1

    # 幂等：同 clientKey 再建一次应返回同一 id
    st2, body2 = api("POST", "/v1/projects", ta, {"name": "验收项目", "clientKey": ck})
    rec("建项目幂等", body2.get("project", {}).get("id") == pid, f"status={st2}")

    # B 必须是成员才能读写（否则 404 是对的，但 L2-1/L2-2 验的是协作方）
    st, body = api("POST", f"/v1/projects/{pid}/members", ta, {"email": b_email, "role": "editor"})
    rec("owner 加 editor 成功", st in (200, 201) and body.get("member", {}).get("role") == "editor", f"status={st}")

    # --- L2-1 连续提交 v1..v3，B 按 revision 拉取
    revs = []
    for i in (1, 2, 3):
        st, body = api("PUT", f"/v1/projects/{pid}/sync", ta, {
            "baseRevision": i - 1, "contentHash": f"h{i}",
            "summary": {"episodes": 1, "assets": 0}, "syncJson": sync_json("验收项目", f"v{i}"),
        })
        revs.append(body.get("revision"))
    rec("L2-1 A 连提 3 次得到 revision 1/2/3", revs == [1, 2, 3], f"revs={revs}")

    st, body = api("GET", f"/v1/projects/{pid}/sync?revision=2", tb)
    got = body.get("revision")
    rec("L2-1 B ?revision=2 拿到更新的 v3", st == 200 and got == 3, f"status={st} revision={got}")
    rec("L2-1 B 拉到的是 A 提交的正文", "v3" in (body.get("syncJson") or ""), "marker=v3 在 syncJson 里")

    st, body = api("GET", f"/v1/projects/{pid}/sync?revision=3", tb)
    rec("L2-1 B ?revision=3 返回 304", st == 304, f"status={st}")

    # --- L2-2 冲突：B 用过期 baseRevision=2
    st, body = api("PUT", f"/v1/projects/{pid}/sync", tb, {
        "baseRevision": 2, "contentHash": "hb", "summary": {"episodes": 1},
        "syncJson": sync_json("验收项目", "b-edit"),
    })
    err = body.get("error", {})
    cur = body.get("current", {})
    rec("L2-2 过期 baseRevision → 409 SYNC_CONFLICT", st == 409 and err.get("code") == "SYNC_CONFLICT", f"status={st} code={err.get('code')}")
    rec("L2-2 409 带远端 current.revision=3", cur.get("revision") == 3, f"current.revision={cur.get('revision')}")
    rec("L2-2 409 带双方 summary", cur.get("summary") is not None and body.get("yours", {}).get("summary") is not None,
        f"theirs={cur.get('summary')} yours={body.get('yours', {}).get('summary')}")
    rec("L2-2 409 带回远端 syncJson 正文", isinstance(cur.get("syncJson"), str) and "v3" in (cur.get("syncJson") or ""),
        "syncJson 可用于只读差异")

    # --- L2-3 重放冲突请求 3 次，远端 revision 不变
    before = api("GET", f"/v1/projects/{pid}/sync", ta)[1].get("revision")
    for _ in range(3):
        api("PUT", f"/v1/projects/{pid}/sync", tb, {
            "baseRevision": 2, "contentHash": "hb", "summary": {"episodes": 1},
            "syncJson": sync_json("验收项目", "b-edit"),
        })
    after = api("GET", f"/v1/projects/{pid}/sync", ta)[1].get("revision")
    rec("L2-3 冲突重放 3 次远端 revision 不变", before == after == 3, f"before={before} after={after}")

    # --- L2-4 权限：非成员 GET 404、viewer 提交 403
    st, body = api("GET", f"/v1/projects/{pid}/sync", tc)
    rec("L2-4 非成员 GET → 404（不泄露存在性）", st == 404, f"status={st}")
    st, body = api("POST", f"/v1/projects/{pid}/members", ta, {"email": c_email, "role": "viewer"})
    rec("L2-4 owner 加 viewer 成功", st in (200, 201), f"status={st} role={body.get('member', {}).get('role')}")
    st, body = api("PUT", f"/v1/projects/{pid}/sync", tc, {
        "baseRevision": 3, "contentHash": "hc", "summary": {}, "syncJson": sync_json("验收项目", "c"),
    })
    rec("L2-4 viewer 提交 → 403", st == 403, f"status={st} code={body.get('error', {}).get('code')}")
    st, body = api("GET", f"/v1/projects/{pid}/sync", tc)
    rec("L2-4 viewer 可以读", st == 200 and body.get("revision") == 3, f"status={st}")

    # --- L2-5 连提 12 次 → revisions 只留 10 条
    ck2 = f"{PREFIX}{RUN}-trim"
    p2 = api("POST", "/v1/projects", ta, {"name": "裁剪验证", "clientKey": ck2})[1]["project"]["id"]
    for i in range(1, 13):
        st, _ = api("PUT", f"/v1/projects/{p2}/sync", ta, {
            "baseRevision": i - 1, "contentHash": f"t{i}", "summary": {"n": i},
            "syncJson": sync_json("裁剪验证", f"t{i}"),
        })
    st, body = api("GET", f"/v1/projects/{p2}/revisions", ta)
    lst = body.get("revisions", [])
    revs = [r.get("revision") for r in lst]
    rec("L2-5 连提 12 次，revisions 返回 10 条", st == 200 and len(lst) == 10, f"count={len(lst)}")
    rec("L2-5 保留的是最近 10 条(3..12)", revs == list(range(12, 2, -1)), f"revs={revs}")
    rec("L2-5 revisions 响应不含正文", all("syncJson" not in r for r in lst), "只回摘要")

    # --- L2-6 2MB / 2.1MB
    ck3 = f"{PREFIX}{RUN}-size"
    p3 = api("POST", "/v1/projects", ta, {"name": "体积验证", "clientKey": ck3})[1]["project"]["id"]

    def payload_of(nbytes):
        """按 UTF-8 字节数精确构造（中文名 4 字 = 12 字节，按字符算会短 8 字节）。"""
        head = '{"version":2,"project":{"name":"体积验证"},"pad":"'.encode()
        tail = b'"}'
        return head + (b"a" * (nbytes - len(head) - len(tail))) + tail

    raw2 = payload_of(2 * 1024 * 1024)
    st, _ = api("PUT", f"/v1/projects/{p3}/sync", ta, raw=json.dumps({
        "baseRevision": 0, "contentHash": "s1", "summary": {},
        "syncJson": raw2.decode(),
    }).encode())
    rec("L2-6 恰好 2 MB 接受", st == 200, f"bytes={len(raw2)} status={st}")

    big = payload_of(2 * 1024 * 1024 + 2048)
    st, body = api("PUT", f"/v1/projects/{p3}/sync", ta, raw=json.dumps({
        "baseRevision": 1, "contentHash": "s2", "summary": {},
        "syncJson": big.decode(),
    }).encode())
    rec("L2-6 超 2 MB → 413", st == 413, f"bytes={len(big)} status={st} code={body.get('error', {}).get('code')}")

    # --- 附：未登录三条
    for path, method in [("/v1/projects", "GET"), ("/v1/projects", "POST")]:
        st, _ = api(method, path, None, {} if method == "POST" else None)
        rec(f"未登录 {method} {path} → 401", st == 401, f"status={st}")

    return 0


try:
    rc = main()
finally:
    clean_ok = cleanup()

print("\n=== 汇总")
fails = [r for r in results if not r[1]]
for name, ok, detail in results:
    print(f"  {'PASS' if ok else 'FAIL'}  {name}" + (f"  [{detail}]" if detail and not ok else ""))
print(f"\n共 {len(results)} 项，通过 {len(results) - len(fails)}，失败 {len(fails)}")
print("清理:", "干净" if clean_ok else "有残留!")
sys.exit(1 if fails or not clean_ok else 0)
