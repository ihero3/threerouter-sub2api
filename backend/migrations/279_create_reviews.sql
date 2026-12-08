-- 审片（review）三张表：方案 docs/实施方案-审片并入www与云端双库-2026-12-08.md §2.3。
-- 列与 dsh-image-video/deploy/p2-3-server/server.mjs 的 SQLite 表逐列对应；
-- 新增 team_id / owner_user_id 用于归属 www 团队。
-- 字段上限与 reason 字符串由 internal/domain/review_rules.go 统一定义。

CREATE TABLE IF NOT EXISTS reviews (
  id                 varchar(32) PRIMARY KEY,
  project_name       text        NOT NULL,
  timeline_id        text        NOT NULL,
  timeline_name      text        NOT NULL,
  duration_ms        bigint      NOT NULL CHECK (duration_ms > 0),
  frame_rate         integer     NOT NULL CHECK (frame_rate > 0),
  proxy_width        integer     NOT NULL CHECK (proxy_width > 0),
  proxy_height       integer     NOT NULL CHECK (proxy_height > 0),
  proxy_bitrate_kbps integer     NOT NULL CHECK (proxy_bitrate_kbps > 0),
  proxy_key          text,
  subtitle_key       text,
  vtt_key            text,
  bytes              bigint      NOT NULL DEFAULT 0 CHECK (bytes >= 0),
  status             varchar(20) NOT NULL DEFAULT 'pending',
  created_at         timestamptz NOT NULL DEFAULT now(),
  expires_at         timestamptz NOT NULL,
  manage_token_hash  text        NOT NULL,
  team_id            bigint      NOT NULL,
  owner_user_id      bigint      NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_reviews_team_created_at ON reviews (team_id, created_at);
CREATE INDEX IF NOT EXISTS idx_reviews_expires_at ON reviews (expires_at);

-- SQLite 原表是 (review_id, target_kind, target_id) 复合主键；ent 只支持单字段 ID，
-- 因此用稳定的 id 列，同时保留三列 UNIQUE 约束（不依赖上层正确生成 id）。
CREATE TABLE IF NOT EXISTS review_targets (
  id          text        PRIMARY KEY,
  review_id   text        NOT NULL REFERENCES reviews (id) ON DELETE CASCADE,
  target_kind varchar(20) NOT NULL,
  target_id   text        NOT NULL,
  idx         integer     NOT NULL CHECK (idx > 0),
  start_ms    bigint      NOT NULL CHECK (start_ms >= 0),
  end_ms      bigint      NOT NULL CHECK (end_ms >= 0),
  CONSTRAINT review_targets_review_kind_target_key UNIQUE (review_id, target_kind, target_id)
);

CREATE INDEX IF NOT EXISTS idx_review_targets_review_id ON review_targets (review_id);

CREATE TABLE IF NOT EXISTS review_notes (
  id          varchar(48) PRIMARY KEY,
  review_id   text        NOT NULL REFERENCES reviews (id) ON DELETE CASCADE,
  target_kind varchar(20) NOT NULL,
  target_id   text        NOT NULL,
  at_ms       bigint      CHECK (at_ms >= 0),
  author      varchar(60) NOT NULL,
  body        text        NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  resolved    boolean     NOT NULL DEFAULT false,
  source      varchar(20) NOT NULL DEFAULT 'web',
  team_id     bigint      NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_review_notes_review_at_ms ON review_notes (review_id, at_ms);
CREATE INDEX IF NOT EXISTS idx_review_notes_team_id ON review_notes (team_id);
