-- 288_create_registration_risk_snapshots.sql
--
-- 背景：住宅代理池每注册换一个出口 IP 和一份随机前端指纹，单 IP / 单设备计数全部失效。
-- 本迁移建立注册风险快照：建号成功时固化邮箱域、注册 IP、/24、/16、ASN、UA 摘要、
-- 设备信号摘要与验证码引用，供首用高风险硬阻断与「单 IP/网段多新号」扫描复用。
--
-- 同时给 users 增加 /24、/16 前缀表达式索引，避免注册预检在百万级用户表全表扫描。
-- 只覆盖 IPv4；IPv6 地址由服务层跳过网段聚合（fail-open，不影响注册）。
--
-- 幂等：全部 IF NOT EXISTS；新表无存量数据。

CREATE TABLE IF NOT EXISTS registration_risk_snapshots (
    user_id            BIGINT       PRIMARY KEY,
    email_domain       VARCHAR(255) NOT NULL DEFAULT '',
    register_ip        VARCHAR(64)  NOT NULL DEFAULT '',
    prefix24           VARCHAR(64)  NOT NULL DEFAULT '',
    prefix16           VARCHAR(64)  NOT NULL DEFAULT '',
    asn                VARCHAR(64)  NOT NULL DEFAULT '',
    ua_hash            VARCHAR(64)  NOT NULL DEFAULT '',
    device_signal_hash VARCHAR(64)  NOT NULL DEFAULT '',
    captcha_ref        VARCHAR(128) NOT NULL DEFAULT '',
    risk_score         INTEGER      NOT NULL DEFAULT 0,
    created_at         TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_registration_risk_snapshots_prefix24_created
    ON registration_risk_snapshots (prefix24, created_at)
    WHERE prefix24 <> '';

CREATE INDEX IF NOT EXISTS idx_registration_risk_snapshots_risky_prefix16
    ON registration_risk_snapshots (prefix16, created_at)
    WHERE risk_score > 0 AND prefix16 <> '';

CREATE INDEX IF NOT EXISTS idx_users_register_prefix24_created_at
    ON users (
        (split_part(register_ip, '.', 1) || '.' ||
         split_part(register_ip, '.', 2) || '.' ||
         split_part(register_ip, '.', 3)),
        created_at
    )
    WHERE register_ip <> '' AND register_ip NOT LIKE '%:%';

CREATE INDEX IF NOT EXISTS idx_users_register_prefix16_created_at
    ON users (
        (split_part(register_ip, '.', 1) || '.' ||
         split_part(register_ip, '.', 2)),
        created_at
    )
    WHERE register_ip <> '' AND register_ip NOT LIKE '%:%';

COMMENT ON TABLE registration_risk_snapshots IS '注册风险快照：注册成功时固化 IP 段/指纹/验证码引用，供首用与团伙扫描复用';
COMMENT ON COLUMN registration_risk_snapshots.risk_score IS '0=普通；1=注册时命中 /16 高风险集群，首用需强校验';
