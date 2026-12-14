# 项目规则

## 先加载 Playbook（用户明确要求，必须遵守）
- 动手前先读 `.workbuddy/skills/sub2api-dev-playbook/SKILL.md` 及按需加载其 `references/`；所有 agent 共用这一份开发/运维手册。
- 发现新约定、新踩坑、新决策时，增量维护该 skill（而不是只写在本次对话里）。

## 部署约束（用户明确要求，必须遵守）
- 本项目**不使用 Docker**：不要编写或修改 Dockerfile / docker-compose，不要建议 Docker 相关的部署或功能方案。部署一律采用传统方式（后端编译二进制直接运行 + 前端静态资源）。
- **不要自己部署服务器**：不上服务器、不 `git pull`、不重新构建线上二进制、不 `systemctl restart`、不执行 `deploy/` 下任何脚本；即使用户说「部署/上线」也只交付代码并提示用户自行部署。线上排查仅限只读（curl / journalctl / psql 查询）。
- 代码改动只在用户明确要求时 `git push`；未要求就停在本地 commit，并如实说明「未 push、未部署」。

## 验证命令
- 后端：`cd backend && go build ./... && go test ./internal/service/ ./internal/handler/ -count=1`
- 前端：`cd frontend &&  npx vue-tsc --noEmit`

## 本地开发环境启动命令
- 后端：`cd backend && go run ./cmd/server    ==== go build ./... && go test ./internal/service/ ./internal/handler/ -count=1`
- 前端：`cd frontend &&  npx vite`