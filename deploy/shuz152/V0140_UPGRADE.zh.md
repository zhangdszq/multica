# SHUZ-158 v0.14.0 升级技术设计

## 目标与审批范围

将已部署的 v0.13.0 升级至 [官方稳定版 v0.14.0](https://github.com/multica-ai/multica/releases/tag/v0.14.0)。上游 tag 提交为 `3d2dbf62ad2030b0617ce0db2ba1d88496f94e69`，fork 基线（`origin/main`）为 `95e34c44c59352d6222441c29598ccfa51096ac4`。

本批拟应用 **7 项数据库迁移，fork 762–768，对应官方 756–762**。本批包含表结构变更，按工作区 AGENTS.md 要求须经人工审批后才可修改测试及正式库表结构。上一版本的审批范围仅覆盖 `703–761`。

新增 14 个 up/down SQL 文件的批次 SHA-256 为 `f157ee15746d9ab26b0a84b975bcc8c1f4152b6d24ac21d37fe018a27f750d88`。计算方式为按文件名排序，依次拼接文件名、NUL 字节和原始内容后取摘要。候选保留 fork 已有迁移文件与历史编号，重编号仅用于本批新增 SQL；并发建索引迁移 `764_verification_code_lockout_email_idx` 已同步注册至 `server/cmd/migrate/main.go` 的 `concurrentIndexCleanups`，编译期嵌入式清单 `server/migrations/manifest.go` 自动覆盖至 `768`。

## 迁移内容与数据风险

| Fork 编号 | 官方编号 | 主要内容 | 数据与兼容性评估 |
| --- | --- | --- | --- |
| `762_task_transcript_purge` | `756` | `agent_task_queue` 新增可空列 `transcript_purged_at`、`transcript_purged_by` | 纯元数据追加，无表重写；支持管理员清空已完成运行的日志且避免重复入库。 |
| `763_verification_code_hash_and_lockout` | `757` | `verification_code` 新增 `code_hash`（默认 `''`）并将 `code` 设默认 `''`；新建 `verification_code_lockout` 表 | 保留 `code` 默认值兼容旧副本滚动升级；跨验证码连续失败锁定按邮箱计数。 |
| `764_verification_code_lockout_email_idx` | `758` | `CREATE UNIQUE INDEX CONCURRENTLY uq_verification_code_lockout_email ON verification_code_lockout (email)` | 在线并发建索引，已在 `concurrentIndexCleanups` 注册异常中断清理钩子。 |
| `765_agent_secret_sealed_columns` | `759` | `agent` 新增可空字节列 `custom_env_sealed`、`custom_args_sealed`、`mcp_config_sealed`；`workspace_mcp_server` 新增 `config_sealed` 并去掉 `config` 非空约束 | 纯元数据追加，不改写现有明文列（生产当前 52 个 agent 中 3 个含 `custom_env`、2 个含 `mcp_config`，0 条 `workspace_mcp_server`）。 |
| `766_data_encryption_key` | `760` | 新建只追加表 `data_encryption_key` 及禁止 UPDATE/DELETE/TRUNCATE 触发器 `data_encryption_key_append_only()` | 当前测试和正式环境均未配置 `MULTICA_DATA_KEY_KMS_KEY_ID` 且该表为空，后端自动保持现有明文读写模式并每 5 分钟巡检一次该表是否出现密钥。 |
| `767_agent_tool_details_visibility` | `761` | `agent` 新增 `tool_details_visibility TEXT NOT NULL DEFAULT 'everyone'` | 纯元数据追加，存量 agent 默认保持 `everyone` 与原可见行为一致，支持按需收紧为 `restricted`。 |
| `768_issue_blocker_stage_covers_manual` | `762` | `CREATE OR REPLACE VIEW effective_issue_blocker` | 仅调整同父任务阶段顺序与手动阻塞边重叠时的 `via` 展示（优先显示为 `stage`），不改变返回阻塞对集合。 |

风险与回退约束：`765` 与 `766` 的反向迁移脚本包含防误删保护，只要数据库中存在非空 `*_sealed` 密文列即拒绝回滚（需先 `agent_secrets decrypt` 解密还原）。由于当前自托管环境不启用 AWS KMS 密钥写入，`data_encryption_key` 为空、不会产生密文列；但仍坚持上线开放写入后不直接执行批量 `down`，回退前须先备份当前库并确认增量数据策略。

## 需要保留的业务行为与 v0.14.0 默认变化

- **任务正文宽度与图片布局（保留）**：合并保留 `packages/views/issues/components/issue-detail.tsx` 的正文窄/正常/宽三档（默认正常）与 `stickyComposer` 短内容贴底布局；在 `packages/views/rich-content/rich-content.tsx` 保留图片布局画廊的同时兼容 v0.14.0 的超长正文纯文本降级渲染；为 v0.14.0 新增语言 `pt-BR` 补齐 9 条自定义词条，保持全语种词条一致。
- **项目访问模型（保留）**：沿用官方 `project_member` 授权与私有项目可见性（当前生产 36 项目 / 19 私有 / 89 条授权，测试 19 项目 / 2 私有 / 19 条授权）；`server/pkg/db/generated/models.go` 保留历史回滚字段。
- **微信 Bot（保留）**：v0.14.0 未改动 `server/internal/channel/weixin/`；正式 Compose 继续仅切换镜像、保留原加密密钥与现有 1 条微信安装及 1 条绑定账户状态。
- **CLI 附件下载超时（保留）**：保留 fork 的附件下载超时语义修复（`server/cmd/multica/cmd_attachment.go`、`server/internal/cli/client.go`）。
- **知识库（Docs）默认开启（v0.14.0 上游变化）**：v0.14.0 移除了 `FF_DOCS_V1` 开关，Docs 入口与 API 默认启用并通过 API 保存；实时多人协作 `collab` 服务仍默认关闭（未配置 `COLLAB_SECRET` 与 `COLLAB_URL`）。
- **无 Redis 时的认证限流（v0.14.0 上游变化）**：当前测试与正式环境均未配置 `REDIS_URL`。v0.14.0 起认证路由（`/auth/send-code`、`/auth/verify-code`、`/auth/google`）不再关闭限流，而是回退到有界内存每 IP 限流器（IPv6 `/64` 聚合），叠加 `verification_code_lockout` 防暴力尝试。

## 只读预检与预备备份结果

已通过阿里云 CLI `szxh` 云助手对 ECS 实例 `i-2zegq4fjvocge9a39gm6` 完成只读状态检查与全量逻辑备份（零数据库写入，零表结构变更），所有备份均已通过 `pg_restore -l` 校验且受限存储（目录 `0700`、文件 `0600`）：

- 备份目录：`/opt/multica-shuz158-build/v0140-preflight-20261203T161023Z`（磁盘剩余 `16G`，可用内存 `2559 MiB`）
- 测试环境（`multica-shuz152-backend` / `multica-shuz152-postgres`）：
  - 当前镜像 `multica-shuz158-backend:b932892`（v0.13.0），`/health` 与 `/readyz` 均正常
  - 当前迁移终点 `761_task_usage_hourly_rollup_hour_key`；19 项目（2 私有）、19 条授权、18 名成员、34 个 Agent
  - 备份大小 `46,554,789` 字节，SHA-256 `0ece1aac2093dce7650f3bfe946e7ba76a15ae24661e5f153105c1a53a360584`
- 正式环境（`multica-production-shuz152-backend` / `multica-postgres-1`）：
  - 当前镜像 `multica-shuz158-backend:b932892`（v0.13.0），`/health` 与 `/readyz` 均正常
  - 当前迁移终点 `761_task_usage_hourly_rollup_hour_key`；36 项目（19 私有）、89 条授权、34 名成员、1 条微信安装、1 条微信账户、52 个 Agent（3 个带 `custom_env`、2 个带 `mcp_config`）
  - 备份大小 `203,493,914` 字节，SHA-256 `2e67a02b79a9db32139755a00ebc8fa00463daeac828349070e7c9b2475a58fc`

## 审批后的演练、发布与回退方案

1. **业务库副本演练**：从上述测试与生产备份恢复到独立临时库，执行 `762–768` 迁移并执行第二次 `up` 验证幂等；检查 0 个无效索引、逐条比对项目授权/微信/Agent 快照，并验证旧版 v0.13.0（`b932892`）后端在升级后库结构上的启动、就绪与读写兼容性。
2. **测试环境切换与浏览器验收**：构建固定候选前后端镜像部署测试环境，按 SHUZ-158 要求在浏览器实测正文窄/正常/宽三档（默认正常）、图片布局、私有项目访问、Docs 默认开启、超长正文展示以及附件上传下载与 SHA-256 校验。
3. **合并 PR 与生产停写切换**：测试验收与 CI 通过后合并候选 PR 至 `main`；正式切换前停止前后端写入，执行停写 `pg_dump -Fc` 并校验 `pg_restore -l` 与 SHA-256，保留旧镜像、完整 `compose.json` 与一键回退脚本；应用同批 `762–768` 迁移并逐条核对 36 项目 / 89 条授权与微信快照；启动已在测试验收的同源镜像，校验公网 `/health`、`/readyz`、页面、既有附件下载与微信服务连通性。
4. **回退机制**：
   - 开放写入前出现异常：自动恢复停写快照数据库并切回旧版 `b932892` 镜像重启服务。
   - 开放写入后需要回退：先对当前库做逻辑备份；在副本已实测 v0.13.0 兼容 `762–768` 的前提下，优先仅回退应用镜像以保留切换后新数据；如需恢复停写快照，须先评估切换后数据增量与补偿方案。

## 本地构建与回归校验

- Go 全量编译：`cd server && go build ./...` 通过。
- Go 单元测试：`./cmd/migrate/...`、`./internal/migrations/...`、`./internal/cli/...`、`./internal/agentsecret/...`、`./internal/datakey/...`、`./internal/util/secretbox/...`、`./internal/auth/...`、`./pkg/redact/...` 全部通过（含并发建索引清理校验与嵌入式迁移清单校验）。
- TypeScript 类型检查：`@multica/web`、`@multica/views`、`@multica/core` 全部通过。
- 前端生产构建：`pnpm --filter @multica/web build` 通过（Next.js 16.4.5，65/65 静态页生成）。
- 前端定向单测：`@multica/views` 23 个测试文件共 402 项用例通过（首轮与 `tsc` 并行时 6 个文件因默认 5s 超时失败，单独以 `--maxWorkers=2 --testTimeout=15000` 复跑 291/291 全通，覆盖 `issue-detail` 164 项、`issue-actions-menu` 37 项、`rich-content`、正文宽度/图片布局及全语种 `copy-hygiene`）；`@multica/core` 正文宽度与图片布局 Store 9/9 通过。

## 当前上线前置条件

本批变更包含 **762–768 共 7 项表结构迁移**，当前仅完成候选代码整合、本地校验与只读预检备份，**尚未修改任何业务库或部署线上服务**。请审批确认 `762–768` 迁移批次；获批后立即执行副本演练、测试环境部署与浏览器验收、合并 PR 并上线正式环境。
