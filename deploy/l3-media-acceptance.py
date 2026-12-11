#!/usr/bin/env python3
"""P2-4 L3-A 云端成片库服务端验收（在生产机本机跑，只用一次性测试账号）。

与 l2-acceptance.py 同一套造号手法（自签 HS256 + 一次性用户，跑完无条件清理），
覆盖「上传 → 确认 → 列表 → 删除」全链路、权限矩阵、413/409/422 与保留裁剪。

安全边界：
  - 用户 email / 项目 client_key / 文件名都带 l3drill- 前缀，一眼可辨；
  - 结尾无条件清理（成片行 + 对象 + 项目 + 成员 + 版本 + 用户），失败也清；
  - 只连 127.0.0.1:8080；直传地址由服务端签，走对象存储。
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
PREFIX = "l3drill-"
RUN = str(int(time.time()))[-6:]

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

    只在段内找：全文件正则的 `secret:` 会先撞上 jwt.secret，签名永远对不上；
    段内的键名是 `secret_access_key`。
    """
    import yaml
    with open(CONFIG, encoding="utf-8") as f:
        cfg = yaml.safe_load(f) or {}
    st = cfg.get("review_storage") or {}
    host = str(st.get("endpoint", "")).replace("https://", "").replace("http://", "").rstrip("/")
    return st.get("bucket", ""), host, st.get("access_key_id", ""), st.get("secret_access_key", "")


def oss_delete(keys):
    """按精确 key 删对象（V1 签名，虚拟主机风格）。

    生产桶 RAM 只放开 reviews/* 的对象级 Put/Get/Delete，ListObjects 是
    ImplicitDeny——列不出来，只能点名删。
    """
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
        f"('{email}', '{pw_hash}', 'user', 'l3drill', 'L3-A 验收临时账号，可删') RETURNING id;"
    )
    return int(rows[0][0]), email, pw_hash


def err_code(body):
    return (body.get("error") or {}).get("code", "")


def upload(token, pid, name, payload, kind="video", extra=None):
    body = {"kind": kind, "fileName": name, "bytes": len(payload)}
    if extra:
        body.update(extra)
    st, res = api("POST", f"/v1/projects/{pid}/media/upload-url", token, body)
    if st != 200:
        return st, res, None
    put_st, put_detail = put_bytes(res["uploadUrl"], payload)
    if put_st not in (200, 201, 204):
        print(f"    [PUT 失败] status={put_st} body={put_detail[:300]}")
        print(f"    [PUT url] {res['uploadUrl'][:160]}")
        return put_st, {"putDetail": put_detail}, None
    st2, res2 = api("POST", f"/v1/projects/{pid}/media", token, {"mediaId": res["mediaId"]})
    return st2, res2, res["mediaId"]


def cleanup():
    print("\n=== 清理")
    ids = sql(f"SELECT id FROM projects WHERE client_key LIKE '{PREFIX}%';")
    if ids:
        plist = ",".join("'" + r[0] + "'" for r in ids)
        rows = sql(f"SELECT object_key FROM project_media WHERE project_id IN ({plist});")
        keys = [r[0] for r in rows if r and r[0]]
        # 对象必须在删行之前删：object_key 只存在这张表里，行一没就再也捞不回来
        # （桶不放 ListObjects，列不出来；2026-12-11 因此留下过一批不可考的测试对象）。
        oss_delete(keys)
        sql(f"DELETE FROM project_media WHERE project_id IN ({plist});")
        sql(f"DELETE FROM project_revisions WHERE project_id IN ({plist});")
        sql(f"DELETE FROM project_members WHERE project_id IN ({plist});")
        sql(f"DELETE FROM projects WHERE id IN ({plist});")
    else:
        keys = []
    # 临时账号可能带着自动创建的团队，先清外键再删用户
    sql(f"DELETE FROM team_members WHERE user_id IN (SELECT id FROM users WHERE email LIKE '{PREFIX}%')"
        f" OR team_id IN (SELECT id FROM teams WHERE owner_user_id IN (SELECT id FROM users WHERE email LIKE '{PREFIX}%'));")
    sql(f"DELETE FROM teams WHERE owner_user_id IN (SELECT id FROM users WHERE email LIKE '{PREFIX}%');")
    sql(f"DELETE FROM users WHERE email LIKE '{PREFIX}%';")
    left_m = sql(f"SELECT count(*) FROM project_media WHERE object_key LIKE 'reviews/project-media/%';")[0][0]
    left_p = sql(f"SELECT count(*) FROM projects WHERE client_key LIKE '{PREFIX}%';")[0][0]
    left_u = sql(f"SELECT count(*) FROM users WHERE email LIKE '{PREFIX}%';")[0][0]
    print(f"  残留: projects={left_p} users={left_u}（project_media 全表={left_m}，仅统计不删除他人）")
    print(f"  已删对象: {len(keys)} 个")
    return left_p == "0" and left_u == "0"


def main():
    print(f"=== L3-A 成片库验收开始 run={RUN}")
    secret = read_jwt_secret()
    a_id, a_email, a_pw = make_user("a")   # owner
    b_id, b_email, b_pw = make_user("b")   # editor → 后面改成 viewer
    c_id, c_email, c_pw = make_user("c")   # 非成员
    print(f"  测试账号: A(owner)={a_id} B={b_id} C(非成员)={c_id}")

    def tk(uid, email, pw, sid):
        return sign(secret, {
            "user_id": uid, "email": email, "role": "user",
            "token_version": token_version(email, pw), "sid": sid,
        })

    ta = tk(a_id, a_email, a_pw, f"{PREFIX}a")
    tb = tk(b_id, b_email, b_pw, f"{PREFIX}b")
    tc = tk(c_id, c_email, c_pw, f"{PREFIX}c")

    ck = f"{PREFIX}{RUN}-main"
    st, body = api("POST", "/v1/projects", ta, {"name": "成片验收项目", "clientKey": ck})
    pid = (body.get("project") or {}).get("id", "")
    rec("建项目", st in (200, 201) and pid != "", f"status={st} id={pid}")
    if not pid:
        return 1

    st, _ = api("POST", f"/v1/projects/{pid}/members", ta, {"email": b_email, "role": "editor"})
    rec("owner 加 editor", st in (200, 201), f"status={st}")

    # --- 1. 全链路：申请地址 → 直传 → 确认
    payload = b"\x00" * (256 * 1024)  # 256 KB 假字节：只验链路，不落真片
    st, res, mid = upload(ta, pid, f"{PREFIX}first.mp4", payload, extra={"revision": 7})
    media = res.get("media") or {}
    rec("上传→确认成功", st == 200 and mid is not None, f"status={st} code={err_code(res)}")
    rec("确认回填真实字节数", media.get("bytes") == len(payload), f"bytes={media.get('bytes')}")
    rec("确认带回 revision 与文件名", media.get("revision") == 7 and media.get("fileName", "").endswith(".mp4"),
        f"revision={media.get('revision')} name={media.get('fileName')}")
    rec("确认带回现签下载地址", isinstance(media.get("url"), str) and "X-Amz" in (media.get("url") or ""), "url 已签")
    # 对象 key 必须落在桶已授权的 reviews/ 前缀下（顶层 projects/ 会被 bucket acl 拒）
    rows = sql(f"SELECT object_key FROM project_media WHERE project_id = '{pid}';")
    key = rows[0][0] if rows else ""
    rec("object_key 落在 reviews/ 前缀", key.startswith("reviews/project-media/"), f"key={key}")

    # --- 2. 列表：owner / editor / 非成员
    st, body = api("GET", f"/v1/projects/{pid}/media", ta)
    listed = body.get("media") or []
    rec("owner 列表 1 条且带 url", st == 200 and len(listed) == 1 and bool(listed[0].get("url")), f"count={len(listed)}")
    st, body = api("GET", f"/v1/projects/{pid}/media", tb)
    rec("editor 可读列表", st == 200 and len(body.get("media") or []) == 1, f"status={st}")
    st, body = api("GET", f"/v1/projects/{pid}/media", tc)
    rec("非成员读列表 → 404（不泄露存在性）", st == 404, f"status={st} code={err_code(body)}")
    st, body = api("POST", f"/v1/projects/{pid}/media/upload-url", tc,
                   {"kind": "video", "fileName": f"{PREFIX}c.mp4", "bytes": 1024})
    rec("非成员申请上传 → 404", st == 404, f"status={st} code={err_code(body)}")

    # --- 3. 校验分支
    st, body = api("POST", f"/v1/projects/{pid}/media/upload-url", ta,
                   {"kind": "video", "fileName": "big.mp4", "bytes": 2 * 1024 * 1024 * 1024})
    rec("超 1 GB → 413 MEDIA_TOO_LARGE", st == 413 and err_code(body) == "MEDIA_TOO_LARGE", f"status={st} code={err_code(body)}")
    st, body = api("POST", f"/v1/projects/{pid}/media/upload-url", ta,
                   {"kind": "video", "fileName": "a.exe", "bytes": 1024})
    rec("坏扩展名 → 422 MEDIA_BAD_NAME", st == 422 and err_code(body) == "MEDIA_BAD_NAME", f"status={st} code={err_code(body)}")
    # 有扩展名但不在该 kind 白名单 → 也必须拒（曾经回落成 mp4 就放行了）
    for bad_kind, bad_name in (("video", "clip.mkv"), ("video", "cover.png"), ("subtitle", "a.txt")):
        st, body = api("POST", f"/v1/projects/{pid}/media/upload-url", ta,
                       {"kind": bad_kind, "fileName": bad_name, "bytes": 1024})
        rec(f"{bad_kind} 收 {bad_name} → 422", st == 422 and err_code(body) == "MEDIA_BAD_NAME",
            f"status={st} code={err_code(body)}")
    # 无扩展名仍按 kind 兜底，不能被上面的收紧误伤
    st, body = api("POST", f"/v1/projects/{pid}/media/upload-url", ta,
                   {"kind": "video", "fileName": f"{PREFIX}无扩展名", "bytes": 1024})
    rec("无扩展名 → 按 kind 兜底 mp4", st == 200, f"status={st} code={err_code(body)}")
    if st == 200:
        api("DELETE", f"/v1/projects/{pid}/media/{body.get('mediaId','')}", ta)
    st, body = api("POST", f"/v1/projects/{pid}/media/upload-url", ta,
                   {"kind": "audio", "fileName": "x.mp4", "bytes": 1024})
    rec("非法 kind → 422 MISSING_FIELD", st == 422 and err_code(body) == "MISSING_FIELD", f"status={st} code={err_code(body)}")

    # 签了地址不传 → 确认应 409，且列表里不出现 0 字节幽灵
    st, body = api("POST", f"/v1/projects/{pid}/media/upload-url", ta,
                   {"kind": "video", "fileName": f"{PREFIX}ghost.mp4", "bytes": 4096})
    ghost = body.get("mediaId", "")
    st, body = api("POST", f"/v1/projects/{pid}/media", ta, {"mediaId": ghost})
    rec("未直传就确认 → 409 MEDIA_NOT_UPLOADED", st == 409 and err_code(body) == "MEDIA_NOT_UPLOADED", f"status={st} code={err_code(body)}")
    st, body = api("GET", f"/v1/projects/{pid}/media", ta)
    rec("待确认行不进列表（无 0 字节幽灵）", len(body.get("media") or []) == 1, f"count={len(body.get('media') or [])}")
    # 收掉这条待确认行
    api("DELETE", f"/v1/projects/{pid}/media/{ghost}", ta)

    # --- 4. 保留策略：再传 5 个（累计 6），只留最近 5 个，最老的被裁
    oldest = mid
    for i in range(5):
        st, res, _ = upload(ta, pid, f"{PREFIX}clip-{i}.mp4", payload[:4096])
        if st != 200:
            rec(f"第 {i+2} 个成片上传", False, f"status={st}")
            break
    st, body = api("GET", f"/v1/projects/{pid}/media", ta)
    listed = body.get("media") or []
    ids = [item.get("id") for item in listed]
    rec("保留策略只留 5 个", len(listed) == 5, f"count={len(listed)}")
    rec("最老的那个被裁掉", oldest not in ids, f"oldest={oldest} in_list={oldest in ids}")
    rows = sql(f"SELECT count(*) FROM project_media WHERE project_id = '{pid}';")
    rec("DB 行同步裁到 5", rows[0][0] == "5", f"rows={rows[0][0]}")

    # --- 5. 权限：viewer 能看不能删
    st, body = api("POST", f"/v1/projects/{pid}/members", ta, {"email": c_email, "role": "viewer"})
    rec("owner 加 viewer", st in (200, 201) and (body.get("member") or {}).get("role") == "viewer", f"status={st}")
    target = ids[0]
    st, body = api("GET", f"/v1/projects/{pid}/media", tc)
    rec("viewer 仍可读列表", st == 200, f"status={st}")
    st, body = api("DELETE", f"/v1/projects/{pid}/media/{target}", tc)
    rec("viewer 删成片 → 403 FORBIDDEN_ROLE", st == 403 and err_code(body) == "FORBIDDEN_ROLE", f"status={st} code={err_code(body)}")

    # --- 6. 删除
    st, body = api("DELETE", f"/v1/projects/{pid}/media/{target}", ta)
    rec("owner 删除成功", st == 200 and body.get("success") is True, f"status={st}")
    st, body = api("DELETE", f"/v1/projects/{pid}/media/{target}", ta)
    rec("重复删除 → 404", st == 404, f"status={st} code={err_code(body)}")
    st, body = api("GET", f"/v1/projects/{pid}/media", ta)
    rec("删除后列表减一", len(body.get("media") or []) == 4, f"count={len(body.get('media') or [])}")

    # 收尾：把剩下的成片通过接口删掉（连带对象），再走 SQL 兜底
    st, body = api("GET", f"/v1/projects/{pid}/media", ta)
    for item in body.get("media") or []:
        api("DELETE", f"/v1/projects/{pid}/media/{item['id']}", ta)

    ok_all = all(ok for _, ok, _ in results)
    print(f"\n=== 结果：{sum(1 for _, ok, _ in results if ok)}/{len(results)} 通过")
    clean = cleanup()
    print("=== 清理干净" if clean else "=== 清理有残留，请手工核对")
    return 0 if ok_all and clean else 1


if __name__ == "__main__":
    raise SystemExit(main())
