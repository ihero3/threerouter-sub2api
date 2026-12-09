-- 云端技能库订阅关系（B4）：方案 docs/实施方案-审片并入www与云端双库-2026-12-08.md §3.3。
-- 一行 = "某用户订阅了某个包"。订阅对象是包（有版本），不是单条目。
--
-- 业务键用 pack_slug 而不是 pack_id：slug 跨版本稳定，包发新版本时订阅不该断；
-- pack_id 只记录订阅当时指向哪一行，仅作参考，不参与唯一约束。
-- version 为空串表示"跟随最新"，非空表示订阅时锁定的版本。

CREATE TABLE IF NOT EXISTS skill_subscriptions (
  id         varchar(36) PRIMARY KEY,
  user_id    bigint      NOT NULL,
  pack_slug  varchar(64) NOT NULL,
  pack_id    varchar(36) NOT NULL DEFAULT '',
  version    varchar(20) NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- 重复订阅必须幂等：同一用户对同一个包只留一行。
CREATE UNIQUE INDEX IF NOT EXISTS skill_subscriptions_user_pack_key
  ON skill_subscriptions (user_id, pack_slug);
CREATE INDEX IF NOT EXISTS idx_skill_subscriptions_pack
  ON skill_subscriptions (pack_slug);
