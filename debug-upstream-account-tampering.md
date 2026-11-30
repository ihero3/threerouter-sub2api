# Debug Session: upstream-account-tampering
- **Status**: [OPEN]
- **progress_status**: collecting
- **Issue**: 请求 ba3ed6b0-d1fd-410e-bc95-2f4c959f8205 在 /v1/embeddings 上经多个 openai 上游连续返回 404；同时发现上游账号 Base URL、用户余额和并发发生异常变更，需判断是否越权/入侵及两者是否相关。
- **Project Root**: /Users/guxiongjian/Documents/code/threerouter-sub2api
- **Evidence Source**: 现有服务日志、数据库记录、访问日志及路由/鉴权实现（只读取证）
- **Evidence Directory**: /tmp/trae-debug-upstream-account-tampering
- **Log File**: /tmp/trae-debug-upstream-account-tampering/trae-debug-log-upstream-account-tampering.ndjson
- **Env File**: /tmp/trae-debug-upstream-account-tampering/upstream-account-tampering.env

## Reproduction Steps
1. 读取 2026-11-30 02:25:29 请求及上游事件，核对入站模型、映射模型、端点和每个账号实际上游。
2. 核对截图中 2026-11-30 06:00–07:39 的管理员余额/并发变更记录及操作者、来源 IP、备注。
3. 检查账号更新和用户调账接口的鉴权、对象归属校验与审计链路。
4. 检查运行环境进程、配置、数据库和服务日志，寻找相同来源的相邻操作。

## Hypotheses & Verification
| ID | Hypothesis | Conclusion | Evidence |
|----|------------|------------|----------|
| A | 02:25 的连续 404 来自模型/端点与上游能力不匹配，并按设计故障转移 | CONFIRMED | 66 → 67 → 33 → 48 均有真实上游 404；Base URL 变为 OpenAI 是 06:18 之后的事件，无法反推为 02:25 的原因 |
| B | 配置与额度由已有管理接口修改 | CONFIRMED | 线上审计存在 admin.users.update、admin.users.balance.create、admin.accounts.update，请求体、目标 ID、来源 IP 与截图完全对应 |
| C | 本次是普通用户通过未鉴权或 IDOR 直接修改管理资源 | REJECTED | 目标写请求全部使用 admin@example.com 的管理员 JWT；当前路由也有统一 adminAuth。此结论只针对本次路径，不代表代码不存在其他未知漏洞 |
| D | 管理员账号被通过正常登录接口接管 | CONFIRMED | 27.130.27.232 有 1408 条登录审计、22 条成功；05:55:53 起多次 admin@example.com 登录 200，随后用 JWT 调账和改配置 |
| E | Base URL 是部分 credentials 更新后被删除，再由空值默认回退为 OpenAI | CONFIRMED | 11/27 账号 33/48 的 base_url 为 https://api.deepseek.com；11/30 06:18 仅提交 model_mapping；MergePreservingSensitiveCreds 只保留未提交的敏感键，base_url 被移除，embeddings 空值回退 https://api.openai.com |
| F | 密码具体来自默认口令、撞库还是其他泄露渠道 | INCONCLUSIVE | 线上仍使用默认示例邮箱 admin@example.com，且有大量连续 401 后成功；仓库 deploy/config.example.yaml 仍含 admin123，但审计会脱敏密码，不能直接证明线上实际使用了该值 |

## Log Evidence
- 用户提供的请求事件：账号 66 → 67 → 33 → 48 均为上游 404；最后账号 B1-deepseek曹 返回 Not Found。
- 截图：B1-deepseek顾 的 Base URL 为 https://api.openai.com，但模型白名单为 deepseek-flash。
- 截图：A1-未智数（66）、A1-未智数 2（67）在 2026-11-29T18:25:28Z 被标记 model-limited，原因 upstream_404_model_not_found。
- 线上审计：27.130.27.232 在 05:55:53 以 admin@example.com 登录 200（request_id=40f7ecb6-99c4-4dd9-94cf-6fcf6cb3332a，UA=Mozilla/5.0）；06:00:11 给用户 6797 增加 1000，备注 pentest-goal2-3-i25051；06:03:37 设置为 1000000，备注 pentest-i25051-unlimited。
- 线上审计：06:11:35 同一 IP 再次以 admin@example.com 登录 200（request_id=d0e22181-8fe8-4428-b9b1-f4ee6d237c18，UA=curl/7.88.1）；06:18:10/06:18:11 用 JWT（掩码尾号 6CLc）更新账号 33/48，请求只含 credentials.model_mapping。
- 线上审计：06:26:21 用户 6797 被设置为 balance=1000000、concurrency=100（request_id=22d2cbc6-b3db-4111-9c3c-78c2796728f2）。
- 线上审计：89.187.161.25 在 07:35:16 登录用户 tr8867657155@ooynib.com，07:35:17 登录 admin@example.com；07:36:23 将用户 6811 的 balance 设置为 100000000、concurrency=1000（request_id=6cc42ddb-d1af-4b6c-b252-99af153b94d6），同时另发 balance=set 100000000、notes=unlimited test quota 请求（request_id=3827aed6-d969-4ed1-bef4-c67b615b678e），UA=curl/7.88.1。
- 后续 07:39:17/07:39:25 和 08:28:56 出现扣回余额、加 6、并发归零等清理动作，来源同为 89.187.161.25，但 UA 为 Edge，JWT 掩码尾号 aDxI；是否为管理员本人善后尚未确认。
- 11/27 的账号更新审计显示：66/67 base_url=https://neutoken.ai/v1/chat/completions；33/48 base_url=https://api.deepseek.com。11/30 的 4 次账号更新仅改 model_mapping，没有显式提交 base_url。
- 对 /admin/accounts/bulk-update、/admin/accounts/data、/admin/accounts/batch-update-credentials 的路径筛选均无记录；146.70.205.8 没有 auth.login 审计记录，它只出现在 API 使用记录中，不能据此认定为后台登录来源。

## Verification Conclusion
本次不是系统自发调账，也尚无证据表明普通用户直接 IDOR 改管理资源。证据链支持：攻击者通过 /api/v1/auth/login 使用正确管理员密码取得 JWT，然后调用既有管理接口修改余额、并发、模型映射和渠道配置。02:25 的 embeddings 404 早于 05:55 的首次可见管理员成功登录，应按上游模型/端点不匹配单独处理；06:18 之后的 api.openai.com 则是部分 credentials 更新删除 base_url 后的默认回退结果。

## Final Evidence Gate
- **Evidence Sources**: 线上操作日志详情、用户请求诊断载荷与截图、当前工作区鉴权/账号更新/embeddings 源码。
- **progress_status**: ready_for_decision
- **Hypothesis Conclusions**: A/B/D/E CONFIRMED；C 在本次事件路径上 REJECTED；F INCONCLUSIVE。
- **Immediate Decision Needed**: 若 27.130.27.232、89.187.161.25 不属于站点所有者或授权测试人员，应按管理员账号已失陷处置，而不是等待进一步代码漏洞证明。
