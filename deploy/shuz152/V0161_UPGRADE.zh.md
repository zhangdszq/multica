# SHUZ-158 v0.16.1 升级技术设计

## 目标与审批范围

将已部署的 v0.14.2 升级至 [官方稳定版 v0.16.1](https://github.com/multica-ai/multica/releases/tag/v0.16.1)（跨越 v0.14.3、v0.15.0、v0.15.1、v0.16.0 至 v0.16.1 共 342 个上游提交）。上游 tag 提交为 `c0409c2666eeb36b8f8cad3ff52a5b09aa55f31b`，fork 基线（`origin/main`）为 `e123b5a69726eadc78fe45da783ed76d0695f55a`。

本批拟应用 **47 项数据库迁移，fork `792–838`，对应官方 `786–832`**。本批包含表结构、唯一约束调整、函数更新与并发索引变更，按工作区 AGENTS.md 约束须经人工审批后才可修改测试及正式库表结构。上一版本的审批范围仅覆盖 `769–791`。

新增 94 个 up/down SQL 文件的批次 SHA-256 为 `6b2717dc6f807d5fce96cf27e35d7bb9ca170fa8269ead4ea86a4ab39737b729`（按文件名排序，依次拼接文件名、NUL 字节和原始内容后取摘要）。候选完整保留 fork 已有迁移文件与历史编号，重编号（+6）仅用于本批新增 SQL；全部 **32 项在线并发建索引迁移**（`793–795`、`798–799`、`803–808`、`811–819`、`821–823`、`826`、`828–830`、`834–838`）及 **1 项并发删约束回滚钩子**（`832_agent_name_unique_rollback_idx`）均已同步注册至 `server/cmd/migrate/main.go` 的 `concurrentIndexCleanups` 与 `concurrentDownIndexCleanups`，编译期嵌入式清单 `server/migrations/manifest.go` 自动覆盖至 `838`。

## 迁移内容与数据风险

| Fork 编号 | 官方编号 | 主要内容 | 数据与兼容性评估 |
| --- | --- | --- | --- |
| `792–794` | `786–788` | 新建 `issue_notify_cursor` 表及 `pending_since`、`workspace_id` 2 个并发索引 | 统一 Agent / Squad 回合结算后的收件箱通知游标；新建表无存量数据影响。 |
| `795–796` | `789–790` | `agent_task_queue` 并发新建活跃任务覆盖索引（`INCLUDE (status)`）并调高 `status` 统计信息采样（`STATISTICS 1000; ANALYZE`） | 仅增量索引与统计信息优化，不改表结构与业务数据。 |
| `797–799` | `791–793` | `doc` 与 `doc_folder` 新增 `visibility`（默认 `'workspace'`）与可空 `owner_id`，并为私有文档/目录并发建 2 个部分索引 | 支持个人（仅自己可见）文档与发布/收回；存量文档默认保持 `'workspace'` 可见，向后兼容。 |
| `800` | `794` | `"user"` 新增可空 `github_user_id`、`github_login`、`git_name`、`git_email` | 支持 Managed Bot Git 身份与触发人归属；纯可空列追加。 |
| `801`、`814` | `795`、`808` | `personal_access_token` 新增可空 `scopes TEXT[]`、`workspace_id UUID` 及并发 `workspace_id` 索引 | 支持作用域化 PAT 与工作区删除清理；存量 PAT 保持 NULL 兼容旧行为。 |
| `802–808`、`810–813`、`815–819` | `796–802`、`804–807`、`809–813` | 新建 MCP OAuth 2.1 四表（`mcp_oauth_client`/`auth_code`/`grant`/`token`）、`mcp_call_log` 调用审计表及 14 个并发索引 | 支撑公开 Multica MCP 网关、OAuth 授权及调用审计；全新表无存量数据风险。 |
| `809` | `803` | `comment` 新增可空 `actor_source`、`actor_source_label` | 区分外部 MCP 评论来源；生产当前 5393 条评论，纯可空元数据追加无表重写。 |
| `820–824` | `814–818` | 新建 `lark_app_connection` 表（含 `auth_version`）及 2 个并发索引；为 `channel_chat_session_binding` 并发建 `(installation_id, channel_chat_id)` 索引 | 支撑原生飞书 / Lark CLI 应用连接及频道路由加速；不影响现有微信绑定。 |
| `825`、`833–837` | `819`、`827–831` | 新建 `cli_login_code` 表（含可空 `consumed_at`）及 4 个并发索引 | 支撑无浏览器终端 `multica login --remote` 一次性登录码与回收；全新表无存量风险。 |
| `826`、`828–829`、`838` | `820`、`822–823`、`832` | 为 `issue_wakeup`（PR 冲突）、`github_pull_request`（open/draft）、`github_pull_request_check_run`（未完成）、`activity_log`（`status_changed`）并发建 4 个部分性能索引 | 均为 `CREATE INDEX CONCURRENTLY`，不阻塞线上读写。 |
| `827` | `821` | `CREATE OR REPLACE FUNCTION rollup_task_usage_hourly_window` 改用时间范围索引扫描 | 仅更新统计聚合函数定义，保持既有小时汇总结果不变。 |
| `830–832` | `824–826` | `agent` 先并发建活跃 Agent 唯一索引 `agent_workspace_active_name_unique (workspace_id, name) WHERE archived_at IS NULL`，再删除旧全表约束 `agent_workspace_name_unique`（`lock_timeout=2s`），`832` 为回滚重建占位迁移 | 允许归档 Agent 释放名称；预检已确认测试库（34 Agent / 2 已归档）与生产库（52 Agent / 19 已归档）活跃 Agent 同名冲突均为 **0**；删除约束在停写窗口内无并发锁冲突。 |

风险与回退约束：`792–830` 与 `832–838` 均为增量表/列/函数/索引变更；`831` 移除全表 `agent_workspace_name_unique` 约束但由 `830` 的活跃部分唯一索引继续保障活跃 Agent 重名校验，对旧版 v0.14.2（`ef95b2a`）兼容（将在生产副本上实测旧版启动与 `/readyz`）。上线开放写入后若需回退，先对当前库执行逻辑备份，优先仅回退应用镜像保留新数据，不直接执行批量 `down`。

## 需要保留的业务行为与 v0.14.3–v0.16.1 重要变化

- **任务正文宽度与图片布局（保留）**：已合并解决 `issue-detail.tsx`、`issue-actions-dropdown.tsx`、`rich-content.tsx` 的冲突，完整保留正文窄/正常/宽三档（默认正常）、图片布局四档与 `IssueDescriptionImageLayout`，同时接入上游块级手柄所需左右留白（`md:px-[max(3.5rem,var(--space-xl,2rem))]`）与 `leadingItems`、`callout`、`attachmentsLoading`。
- **项目访问、微信 Bot 与 CLI 附件下载（保留）**：沿用官方 `project_member` 授权与私有项目可见性（生产当前 37 项目 / 20 私有 / 92 条授权）；生产 Compose 继续仅替换镜像标签并保留原 32 字节 `MULTICA_WEIXIN_SECRET_KEY` 及现有 1 条活跃微信绑定；保留 fork CLI 附件下载超时修复与 `server/pkg/db/generated/models.go` 历史字段。
- **上游核心功能与性能优化**：
  - **Notion 级块编辑器**：支持块拖拽手柄、代码块语言选择器、图片缩放、`#` 提及、Callout 提示框与 Toggle 折叠块；评论/文档乐观更新与工作区撤销栈；
  - **知识库增强**：个人（仅自己可见）文档与发布/收回、文档内行内转任务、文档上限提升至 256K 字符（协同编辑保持 64K）；
  - **公开 Multica MCP 网关**：支持 OAuth 2.1 零密钥授权、作用域化 PAT、CLI stdio 桥接与调用审计日志；
  - **飞书 / Lark CLI 原生集成**与无浏览器终端 **`multica login --remote`**；
  - **附件预览扩展**（Office、压缩包、diff、Mermaid、Notebook、代码）与**同任务同 Agent 按线程并发执行**；
  - **服务端与实时通信性能大幅优化**：Daemon 单心跳合并、按需推送运行日志、单次读取任务详情由 12 次往返降至 5 次、项目进度状态变更部分索引、归档 Agent 释放名称等。
  - **环境变量**：`.env.example` 无新增必填环境变量（仅在启用 `REDIS_URL` 时新增可选 `MULTICA_TASK_MESSAGE_SLOW_FLUSH_INTERVAL=2s`），`docker/Dockerfile.web` 与 `sharp@0.35.5` 无变化。

## 只读预检与预备备份结果

已通过阿里云 CLI `szxh` 云助手对 ECS 实例 `i-2zegq4fjvocge9a39gm6` 完成只读状态检查与全量逻辑备份（零数据库写入，零表结构变更），所有备份均已通过 `pg_restore -l` 校验且受限存储（目录 `0700`、文件 `0600`）：

- 备份目录：`/opt/multica-shuz158-build/v0161-preflight-20261216T150823Z`（磁盘剩余 `12G` / 使用率 `89%`，可用内存 `2465 MiB`）
- 测试环境（`multica-shuz152-backend` / `multica-shuz152-postgres`）：
  - PostgreSQL `17.11`，当前镜像 `multica-shuz158-backend:ef95b2a`（v0.14.2），`/health` 与 `/readyz` 均正常
  - 当前迁移终点 `791_project_folder_drop_workspace_name_idx`；19 项目（2 私有）、0 项目目录、19 条授权、18 名成员、688 条评论、0 篇文档、34 Agent（2 已归档，活跃同名冲突 **0**）
  - 备份大小 `55,311,973` 字节，SHA-256 `1a03a7fc35db7bdd2d6418cfe832c36cccb6e478497685724aca2adea4aab6a7`
- 正式环境（`multica-production-shuz152-backend` / `multica-postgres-1`）：
  - PostgreSQL `17.11`，当前镜像 `multica-shuz158-backend:ef95b2a`（v0.14.2），`/health` 与 `/readyz` 均正常
  - 当前迁移终点 `791_project_folder_drop_workspace_name_idx`；37 项目（20 私有）、0 项目目录、92 条授权、35 名成员、5393 条评论、1 篇文档、52 Agent（19 已归档，活跃同名冲突 **0**）、1 条微信安装、1 条微信账户
  - 备份大小 `219,484,894` 字节，SHA-256 `0eb8a922377deb92a30832edef5642e4d0c8e8e2fe4bbfc8ca4384d704ecc1fa`

## 本地构建与回归校验

- Go 全量编译：`cd server && go build ./...` 通过。
- Go 单元测试：14 个核心包（`./cmd/migrate/...`、`./internal/migrations/...`、`./internal/cli/...`、`./internal/agentsecret/...`、`./internal/auth/...`、`./internal/datakey/...`、`./internal/projectaccess/...`、`./internal/util/...`、`./pkg/protocol/...`、`./pkg/redact/...`、`./internal/realtime/...`、`./internal/logger/...`、`./internal/middleware/...`）全部通过（含全部 32 项并发建索引与 1 项并发删约束回滚清理校验、`gofmt` 校验、迁移无重号至 `838` 校验）。
- 脚本与缓存校验：`node --test "scripts/**/*.test.mjs"`（200/200 通过）及 `node scripts/check-test-cache-inputs.mjs` 通过。
- TypeScript 类型检查：`@multica/core`、`@multica/views`、`@multica/web` 全部 0 错误通过。
- 前端定向单测：`@multica/views` 10 个核心测试文件 322/322 全通（含 `issue-detail` 190 项、`readonly-content` 62 项、`issue-actions-menu` 37 项、`comment-card-actions-menu` 12 项、图片画廊与布局、全 9 语种 `copy-hygiene`）；`@multica/core` 2 个核心测试文件 9/9 全通（正文宽度与图片布局状态存储）。
- 前端独立生产构建：`STANDALONE=true NEXT_PUBLIC_APP_VERSION=0.16.1 pnpm --filter @multica/web build` 通过（69/69 路由构建与独立服务端产物生成成功）。

## 审批后的演练、发布与回退方案

1. **业务库副本演练**：从测试与生产预检备份恢复至独立临时库，执行 `792–838` 迁移与二次 `up` 幂等复跑；校验 0 个无效索引、`agent_workspace_active_name_unique` 存在且旧 `agent_workspace_name_unique` 约束已移除、逐条比对项目授权/微信/Agent（含归档状态）/评论/文档快照，并验证旧版 v0.14.2（`ef95b2a`）后端在升级至 `838` 的生产副本上通过启动与 `/readyz` 探针。
2. **测试环境切换与浏览器验收**：构建固定候选前后端镜像（含 `packages/ee/LICENSE` 与 musl `sharp@0.35.5`）部署测试环境；浏览器实测正文窄/正常/宽三档（默认正常）、图片布局、评论置顶、Docs（含个人文档入口）与项目页、及合成附件上传下载 SHA-256 校验。
3. **合并 PR 与生产停写切换**：测试验收与 CI 全通后合并 PR 至 `main`；正式切换前停止写入、执行停写 `pg_dump -Fc` 并校验 `pg_restore -l` 与 SHA-256，保留旧镜像、原 `compose.json` 与 `rollback-app.sh`；应用 `792–838` 迁移并逐条核对快照；启动同源镜像，验证公网 `/health`、`/readyz`、页面、既有附件下载与微信连通性，并清理临时演练库与中转制品。
4. **回退机制**：开放写入前故障自动恢复停写库快照并切回 `ef95b2a` 镜像；开放写入后如需回退，先备份当前库，基于副本实测兼容结论优先仅回退应用镜像保留新数据。

## 当前上线前置条件

本批变更包含 **`792–838` 共 47 项表结构、约束与索引迁移**，当前仅完成候选代码整合、本地校验与只读预检备份，**尚未修改任何业务库或部署线上服务**。请审批确认 `792–838` 迁移批次；获批后立即执行副本演练、测试部署验收、合并 PR 并发布正式环境。
