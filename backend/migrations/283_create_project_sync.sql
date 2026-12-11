-- P2-3 L2 云端元数据镜像：项目、版本快照、成员三张表。
-- 设计见 dsh-image-video/docs/P2-3-L2-云端同步详细设计.md §3.1（已复核版）。
--
-- 只存 JSON 元数据，不传媒体（媒体仍走 L0 项目包人工补）。
-- projects 只做"当前版本指针"，sync.json 正文只在 project_revisions 里有一份，
-- 两处各存一份迟早会漂。
-- revision 单调递增靠条件 UPDATE 乐观锁（WHERE revision = baseRevision），
-- 不用 SELECT ... FOR UPDATE 两步读——并发下两步读会让两个请求都通过校验。
--
-- 全部用 IF NOT EXISTS：迁移可重放，本地测试库可 BEGIN/ROLLBACK 反复验。

CREATE TABLE IF NOT EXISTS projects (
  id            varchar(40) PRIMARY KEY,
  owner_user_id bigint      NOT NULL,
  client_key    varchar(64) NOT NULL,
  name          text        NOT NULL,
  revision      bigint      NOT NULL DEFAULT 0,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now()
);

-- 同一 owner 下 client_key 唯一：建项目幂等，换机/重装找回同一个云端项目。
-- 不同账号各自可以有同名的本地项目 id，所以唯一键带上 owner_user_id。
CREATE UNIQUE INDEX IF NOT EXISTS projects_owner_client_key
  ON projects (owner_user_id, client_key);
CREATE INDEX IF NOT EXISTS idx_projects_owner
  ON projects (owner_user_id);

CREATE TABLE IF NOT EXISTS project_revisions (
  id           varchar(40) PRIMARY KEY,
  project_id   varchar(40) NOT NULL,
  revision     bigint      NOT NULL CHECK (revision > 0),
  content_hash varchar(64) NOT NULL,
  summary_json text        NOT NULL DEFAULT '',
  sync_json    text        NOT NULL,
  account_name text        NOT NULL DEFAULT '',
  created_at   timestamptz NOT NULL DEFAULT now()
);

-- (project_id, revision) 唯一：配合乐观锁，同一版本号插不进第二行。
CREATE UNIQUE INDEX IF NOT EXISTS project_revisions_project_revision
  ON project_revisions (project_id, revision);
CREATE INDEX IF NOT EXISTS idx_project_revisions_project
  ON project_revisions (project_id);

CREATE TABLE IF NOT EXISTS project_members (
  id         bigserial   PRIMARY KEY,
  project_id varchar(40) NOT NULL,
  user_id    bigint      NOT NULL,
  role       varchar(16) NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

-- 同一项目同一用户只有一行权限；user_id 索引用于"拉我所有的项目"。
CREATE UNIQUE INDEX IF NOT EXISTS project_members_project_user
  ON project_members (project_id, user_id);
CREATE INDEX IF NOT EXISTS idx_project_members_user
  ON project_members (user_id);
