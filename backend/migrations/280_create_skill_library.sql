-- 云端技能库（B1）：方案 docs/实施方案-审片并入www与云端双库-2026-12-08.md §3.3。
-- 列与本地 dsh-image-video/src/workbench/skill-pack.ts 的 SkillPack*Entry 逐字段对应；
-- 上限与枚举在 internal/domain/skill_library.go 统一定义。
--
-- 为什么分五张表：技能有 kind（导演/反推）、提示词有 fields 占位表、工作流有
-- nodes/edges 自由结构，三者字段形状不同，挤一张判别列表会长期留一半 NULL 列。
-- skill_packs 是"有版本的包"，skill_pack_items 承载包内成员与顺序（三类共用
-- 一张关系表，顺序只存一处）。
--
-- 不加 ent edges（与 reviews / review_targets 一致），关联由 service 层显式维护。

CREATE TABLE IF NOT EXISTS skill_definitions (
  id             varchar(36)  PRIMARY KEY,
  slug           varchar(64)  NOT NULL,
  kind           varchar(20)  NOT NULL,
  name           text         NOT NULL,
  description    text         NOT NULL DEFAULT '',
  prompt         text         NOT NULL,
  version        varchar(20)  NOT NULL,
  content_sha256 varchar(64)  NOT NULL,
  visibility     varchar(20)  NOT NULL DEFAULT 'private',
  team_id        bigint,
  author_user_id bigint       NOT NULL,
  origin         varchar(20)  NOT NULL DEFAULT 'user',
  source_url     text,
  labels         jsonb,
  created_at     timestamptz  NOT NULL DEFAULT now(),
  updated_at     timestamptz  NOT NULL DEFAULT now()
);

-- 同一技能的多个版本共享 slug；一条技能在一个版本上只能有一份。
CREATE UNIQUE INDEX IF NOT EXISTS skill_definitions_kind_slug_version_key
  ON skill_definitions (kind, slug, version);
CREATE INDEX IF NOT EXISTS idx_skill_definitions_visibility_team
  ON skill_definitions (visibility, team_id);
CREATE INDEX IF NOT EXISTS idx_skill_definitions_kind_visibility
  ON skill_definitions (kind, visibility);
CREATE INDEX IF NOT EXISTS idx_skill_definitions_author
  ON skill_definitions (author_user_id);

CREATE TABLE IF NOT EXISTS skill_presets (
  id             varchar(36)  PRIMARY KEY,
  slug           varchar(64)  NOT NULL,
  name           varchar(100) NOT NULL,
  text           text         NOT NULL,
  category       varchar(40),
  fields         jsonb,
  version        varchar(20)  NOT NULL,
  content_sha256 varchar(64)  NOT NULL,
  visibility     varchar(20)  NOT NULL DEFAULT 'private',
  team_id        bigint,
  author_user_id bigint       NOT NULL,
  origin         varchar(20)  NOT NULL DEFAULT 'user',
  source_url     text,
  labels         jsonb,
  created_at     timestamptz  NOT NULL DEFAULT now(),
  updated_at     timestamptz  NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS skill_presets_slug_version_key
  ON skill_presets (slug, version);
CREATE INDEX IF NOT EXISTS idx_skill_presets_visibility_team
  ON skill_presets (visibility, team_id);
CREATE INDEX IF NOT EXISTS idx_skill_presets_author
  ON skill_presets (author_user_id);

CREATE TABLE IF NOT EXISTS skill_workflows (
  id             varchar(36)  PRIMARY KEY,
  slug           varchar(64)  NOT NULL,
  name           varchar(100) NOT NULL,
  description    text         NOT NULL DEFAULT '',
  nodes          jsonb        NOT NULL DEFAULT '[]'::jsonb,
  edges          jsonb        NOT NULL DEFAULT '[]'::jsonb,
  version        varchar(20)  NOT NULL,
  content_sha256 varchar(64)  NOT NULL,
  visibility     varchar(20)  NOT NULL DEFAULT 'private',
  team_id        bigint,
  author_user_id bigint       NOT NULL,
  origin         varchar(20)  NOT NULL DEFAULT 'user',
  source_url     text,
  labels         jsonb,
  created_at     timestamptz  NOT NULL DEFAULT now(),
  updated_at     timestamptz  NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS skill_workflows_slug_version_key
  ON skill_workflows (slug, version);
CREATE INDEX IF NOT EXISTS idx_skill_workflows_visibility_team
  ON skill_workflows (visibility, team_id);
CREATE INDEX IF NOT EXISTS idx_skill_workflows_author
  ON skill_workflows (author_user_id);

-- 一份"有版本的包"。包本身不算 content_sha256：checksum 由插件 buildSkillPack
-- 现算（覆盖 skills/prompts/workflows 三段 + name/version），云端再存一份就有两套口径。
CREATE TABLE IF NOT EXISTS skill_packs (
  id             varchar(36)  PRIMARY KEY,
  slug           varchar(64)  NOT NULL,
  name           varchar(80)  NOT NULL,
  description    text         NOT NULL DEFAULT '',
  version        varchar(20)  NOT NULL,
  visibility     varchar(20)  NOT NULL DEFAULT 'private',
  team_id        bigint,
  author_user_id bigint       NOT NULL,
  origin         varchar(20)  NOT NULL DEFAULT 'user',
  labels         jsonb,
  created_at     timestamptz  NOT NULL DEFAULT now(),
  updated_at     timestamptz  NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS skill_packs_slug_version_key
  ON skill_packs (slug, version);
CREATE INDEX IF NOT EXISTS idx_skill_packs_visibility_team
  ON skill_packs (visibility, team_id);
CREATE INDEX IF NOT EXISTS idx_skill_packs_author
  ON skill_packs (author_user_id);

-- 包内成员关系。item_id 指向三张条目表之一的主键，因此**不能**建外键
-- （PostgreSQL 的 FK 只能指一张表）；删条目时由 service 按 (item_type, item_id) 清理。
CREATE TABLE IF NOT EXISTS skill_pack_items (
  id         varchar(36) PRIMARY KEY,
  pack_id    varchar(36) NOT NULL,
  item_type  varchar(20) NOT NULL,
  item_id    varchar(36) NOT NULL,
  sort_order integer     NOT NULL DEFAULT 0 CHECK (sort_order >= 0)
);

CREATE UNIQUE INDEX IF NOT EXISTS skill_pack_items_pack_type_item_key
  ON skill_pack_items (pack_id, item_type, item_id);
CREATE INDEX IF NOT EXISTS idx_skill_pack_items_pack_sort
  ON skill_pack_items (pack_id, sort_order);
CREATE INDEX IF NOT EXISTS idx_skill_pack_items_item
  ON skill_pack_items (item_type, item_id);
