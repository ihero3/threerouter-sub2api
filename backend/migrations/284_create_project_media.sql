-- P2-4 L3-A 云端成片库：项目成片 / 封面 / 字幕的对象引用台账。
-- 设计见 dsh-image-video/docs/P2-4-L3-云端成片库详细设计.md
--
-- 与审片（reviews）的区别只有一个但关键：审片是 90 天 TTL 的临时评审链接，
-- 成片是长期资产，所以单独一张表，不混 reviews、不受 ReviewTTL 清理影响。
-- 字节在对象存储（projects/<projectId>/media/<mediaId>.<ext>），这里只存 key 与元数据。
--
-- bytes = 0 表示「已签直传地址但客户端还没 PUT 完成」的待确认态：
-- 确认接口 HEAD 对象通过后回填真实字节数，读取时顺手清掉超期未确认的行。
--
-- 全部用 IF NOT EXISTS：迁移可重放，只建新表，旧二进制不认也不报错（回滚只需换二进制）。

CREATE TABLE IF NOT EXISTS project_media (
  id           varchar(40) PRIMARY KEY,
  project_id   varchar(40) NOT NULL,
  media_kind   varchar(16) NOT NULL,
  object_key   text        NOT NULL,
  file_name    text        NOT NULL DEFAULT '',
  bytes        bigint      NOT NULL DEFAULT 0,
  duration_ms  bigint      NOT NULL DEFAULT 0,
  width        integer     NOT NULL DEFAULT 0,
  height       integer     NOT NULL DEFAULT 0,
  revision     bigint      NOT NULL DEFAULT 0,
  account_name text        NOT NULL DEFAULT '',
  created_at   timestamptz NOT NULL DEFAULT now()
);

-- 列表按项目取、时间倒序；与查询同序，避免排序落盘。
CREATE INDEX IF NOT EXISTS idx_project_media_project
  ON project_media (project_id, created_at DESC);
