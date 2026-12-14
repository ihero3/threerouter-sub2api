-- 垃圾邮箱域库（risk_email_domains）：2026-12-14 新增。
--
-- 背景（线上实证）：2026-12-09 18:33–20:10 的 42 分钟内，一批账号用
-- 「8 位随机字母用户名 + 一次性邮箱域」注册了 20+ 个号，域名每个只用 1~2 次就换掉，
-- 出口 IP 走代理池轮换。三套既有防御全部失效：
--   1) MX 聚类拦截——这批域名的 MX 全部指向 Cloudflare Email Routing，
--      与正常小域名无法区分，聚类表永远追不上；
--   2) 同域每日配额——每个域只注册 1~2 个，永远打不到配额；
--   3) 模板化用户名正则——用户名是「纯字母 + 单个数字」，不匹配既有模板。
--
-- 结论：IP 是易变维度，域名同样易变，但「域名被禁用账号用过」这件事本身是可沉淀的。
-- 所以给 IP 库补上另一半：邮箱域维度的结论 + 域名 × 用户 维度的证据。
--
-- 两张表的分工与 IP 库完全对称：
--   risk_email_domains            —— 域维度的结论（是否拦截、证据数量、命中次数）
--   risk_email_domain_user_links  —— 域 × 用户 维度的证据
--
-- 另：risk_ip_blacklist 增加 attempt_count，用于记录「同一个 IP 反复注册失败」的累计次数。
-- 代理池可以换 IP，但换不掉「已经被拒过 N 次」这件事；attempt_count 达标即可自动入库，
-- 不需要真的有过一个被禁用的账号。

CREATE TABLE IF NOT EXISTS risk_email_domains (
    -- 统一小写、仅主机部分（不含 @），例如 hotmail.college
    domain         VARCHAR(255) PRIMARY KEY,
    -- active   = 命中即拒绝注册；
    -- watch    = 只记录不拦（自动学习未达阈值时的中间态）；
    -- released = 保留证据但放行（误伤纠正）
    status         VARCHAR(16) NOT NULL DEFAULT 'active',
    -- 入库原因：disabled_user / suspect_user / temp_mail_mx / abuse_cluster / manual / backfill
    reason         VARCHAR(64) NOT NULL DEFAULT '',
    -- 触发来源：admin_disable / auto_risk / backfill / manual / mx_cluster
    source         VARCHAR(64) NOT NULL DEFAULT '',
    -- 该域贡献证据的账号数（由 risk_email_domain_user_links 精确反算，可重入）
    evidence_users INTEGER NOT NULL DEFAULT 0,
    -- 注册时被该域拦下的次数，用于识别持续对抗的域
    hit_count      INTEGER NOT NULL DEFAULT 0,
    note           TEXT NOT NULL DEFAULT '',
    created_by     BIGINT,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_hit_at    TIMESTAMPTZ,
    last_seen_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 管理端默认按「状态 + 更新时间」翻页。
CREATE INDEX IF NOT EXISTS idx_risk_email_domains_status_updated
    ON risk_email_domains (status, updated_at DESC);

-- 找出被反复撞的高危域。
CREATE INDEX IF NOT EXISTS idx_risk_email_domains_hit
    ON risk_email_domains (hit_count DESC)
    WHERE status = 'active';

CREATE TABLE IF NOT EXISTS risk_email_domain_user_links (
    domain     VARCHAR(255) NOT NULL,
    user_id    BIGINT NOT NULL,
    reason     VARCHAR(64) NOT NULL DEFAULT '',
    source     VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (domain, user_id)
);

-- 反查：某个用户贡献了哪些域（回填去重用）。
CREATE INDEX IF NOT EXISTS idx_risk_email_domain_user_links_user
    ON risk_email_domain_user_links (user_id);

-- 注册失败尝试累计：0 表示没有失败尝试记录。
-- 与 evidence_users 的关系：evidence_users 需要「真的有过一个坏账号」，
-- attempt_count 只需要「在这个 IP 上反复被拒」，两者任一达标都可拦截。
ALTER TABLE risk_ip_blacklist
    ADD COLUMN IF NOT EXISTS attempt_count INTEGER NOT NULL DEFAULT 0;

-- 开关与阈值：默认开启；证据数 2 个起拦截（1 个容易误伤共用域名的公司/学校）；
-- 同一 IP 24h 内被拒 5 次自动入库。
-- 与既有 registration_* 设置同表同风格，缺失时由代码回退默认值，这里只做初始播种。
INSERT INTO settings (key, value, updated_at)
VALUES
    ('registration_email_domain_reputation_enabled', 'true', NOW()),
    ('registration_email_domain_reputation_min_users', '2', NOW()),
    ('registration_ip_attempt_limit', '5', NOW())
ON CONFLICT (key) DO NOTHING;
