-- 云端技能库投稿审核（B5）：方案 docs/实施方案-审片并入www与云端双库-2026-12-08.md §3.5。
--
-- 只给 skill_packs 加审核字段，不新建表：投稿的产物就是一个包（包 + 成员 + 三类条目），
-- 状态挂在包上最省事——条目本身不需要各自的状态机，它们随包一起过审。
--
-- 状态取值 pending / approved / rejected：
--   pending  作者已提交，只有作者能看（visibility=private），等团队成员审
--   approved 审核通过（visibility 由 service 翻成 team 或 official）
--   rejected 驳回，正文留在库里但仍是 private，作者改完可重新投稿
--
-- 存量数据（B2 种子与官方包）一律 approved：默认值直接给 approved，
-- 不给"历史数据全变成待审"这种要人工回填的坑。

ALTER TABLE skill_packs
  ADD COLUMN IF NOT EXISTS status      varchar(20) NOT NULL DEFAULT 'approved',
  ADD COLUMN IF NOT EXISTS review_note text        NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS reviewed_by bigint      NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS reviewed_at timestamptz;

-- 待审区按 (团队, 状态) 取；不加这条索引就是全表扫。
CREATE INDEX IF NOT EXISTS idx_skill_packs_status_team
  ON skill_packs (status, team_id);
