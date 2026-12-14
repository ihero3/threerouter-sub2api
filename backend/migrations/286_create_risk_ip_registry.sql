-- 垃圾 IP 库（risk_ip_registry）：2026-12-14 新增。
--
-- 背景：代理池能让每次注册换一个出口 IP，但「被禁用/被判风险的账号用过的 IP」
-- 是可沉淀的资产。把禁用账号的全部网络痕迹（注册 IP、调用 IP、注册指纹 IP）
-- 落进 IP 库，后续注册命中即拒绝，避免同一批人反复注册薅免费额度。
--
-- 两张表的分工：
--   risk_ip_blacklist   —— IP 维度的结论（是否拦截、证据数量、命中的处置次数）
--   risk_ip_user_links  —— IP × 用户 维度的证据（一个 IP 被哪些禁用用户用过）
-- 分开的好处：入库可重入（同一用户重复禁用不会把证据数刷高），
-- 管理端也能直接看到「这个 IP 到底被哪些账号用过」。

CREATE TABLE IF NOT EXISTS risk_ip_blacklist (
    -- 统一按 netip 规范化后的字符串存储（IPv4 点分、IPv6 压缩形式），最长 45 字节，留余量到 64。
    ip_address   VARCHAR(64) PRIMARY KEY,
    -- active  = 命中即拒绝注册；released = 保留证据但不再拦截（人工放行/误伤纠正）
    status       VARCHAR(16) NOT NULL DEFAULT 'active',
    -- 入库原因：disabled_user / cluster_abuse / manual / backfill
    reason       VARCHAR(64) NOT NULL DEFAULT '',
    -- 触发来源：admin_disable / auto_risk / manual / backfill
    source       VARCHAR(64) NOT NULL DEFAULT '',
    -- 关联的禁用用户数（由 risk_ip_user_links 汇总，入库时增量维护）
    evidence_users INTEGER NOT NULL DEFAULT 0,
    -- 注册时被拦下的次数，用于识别持续对抗的 IP
    hit_count    INTEGER NOT NULL DEFAULT 0,
    note         TEXT NOT NULL DEFAULT '',
    created_by   BIGINT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_hit_at  TIMESTAMPTZ,
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 管理端默认按「状态 + 更新时间」翻页。
CREATE INDEX IF NOT EXISTS idx_risk_ip_blacklist_status_updated
    ON risk_ip_blacklist (status, updated_at DESC);

-- 命中次数排序（找出被反复撞的高危 IP）。
CREATE INDEX IF NOT EXISTS idx_risk_ip_blacklist_hit
    ON risk_ip_blacklist (hit_count DESC)
    WHERE status = 'active';

CREATE TABLE IF NOT EXISTS risk_ip_user_links (
    ip_address VARCHAR(64) NOT NULL,
    user_id    BIGINT NOT NULL,
    reason     VARCHAR(64) NOT NULL DEFAULT '',
    source     VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (ip_address, user_id)
);

-- 反查：某个用户贡献了哪些 IP。
CREATE INDEX IF NOT EXISTS idx_risk_ip_user_links_user
    ON risk_ip_user_links (user_id);

-- 开关与阈值：默认开启、阈值 1（一个禁用用户用过的 IP 即拦截）。
-- 与既有 registration_* 设置同表同风格，缺失时由代码回退默认值，这里只做初始播种，
-- 不覆盖管理员后续的自定义值。
INSERT INTO settings (key, value, updated_at)
VALUES
    ('registration_ip_blacklist_enabled', 'true', NOW()),
    ('registration_ip_blacklist_min_disabled_users', '1', NOW())
ON CONFLICT (key) DO NOTHING;
