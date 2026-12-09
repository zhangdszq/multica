# SHUZ-158 v0.14.2 升级技术设计

## 目标与审批范围

将已部署的 v0.14.0 升级至 [官方稳定版 v0.14.2](https://github.com/multica-ai/multica/releases/tag/v0.14.2)（含 v0.14.1 与 v0.14.2 共 123 个提交）。上游 tag 提交为 `f496e547c504969b17d565783910449a5c1535f5`，fork 基线（`origin/main`）为 `f008e4f8d0ca2ef54ccacc2acd95610667d81db4`。

本批拟应用 **23 项数据库迁移，fork 769–791，对应官方 763–785**。本批包含表结构与索引变更，按工作区 AGENTS.md 要求须经人工审批后才可修改测试及正式库表结构。上一版本的审批范围仅覆盖 `762–768`。

新增 46 个 up/down SQL 文件的批次 SHA-256 为 `bcb09a8cefbdb76c88bf8b10a435945fdb35250a40fd8d3a694180ab64d07cd7`。计算方式为按文件名排序，依次拼接文件名、NUL 字节和原始内容后取摘要。候选保留 fork 已有迁移文件与历史编号，重编号仅用于本批新增 SQL；全部 14 项在线并发建索引迁移（`771–773`、`776–784`、`786`、`790`）及 1 项并发删索引回滚钩子（`791`）均已同步注册至 `server/cmd/migrate/main.go` 的 `concurrentIndexCleanups` 与 `concurrentDownIndexCleanups`，编译期嵌入式清单 `server/migrations/manifest.go` 自动覆盖至 `791`。

## 迁移内容与数据风险

| Fork 编号 | 官方编号 | 主要内容 | 数据与兼容性评估 |
| --- | --- | --- | --- |
| `769` | `763` | 新建 `workspace_object_purge` 表 | 记录已删除工作区的待清理对象存储任务，新建表无存量影响。 |
| `770–774` | `764–768` | `"user"` 新增可空 `deleted_at`、`verification_code` 新增 `purpose`（默认 `'login'`）、新建 `account_deletion` 表及其 2 个并发索引、`agent_task_queue` 新增 `cancelled_by_id` 部分并发索引、`workspace` 新增可空 `deletion_pending_at` | 支持自助注销账号与异步清理；存量验证码默认为 `login`，兼容旧副本滚动升级。 |
| `775` | `769` | `agent_task_queue` 新增可空列 `first_dispatched_at` | 纯元数据追加，修复失联任务无限重派发无法超时问题；存量 NULL 保持原行为。 |
| `776–784` | `770–778` | 为 `task_token`、`daemon_token`、`cloud_agent_connection`、`issue_unread`、`pinned_item`、`notification_preference`、`member_search_access`、`plugin_storage`、`chat_pinned_agent` 共 9 张表并发新增按用户/拥有者检索索引 | 全部使用 `CREATE INDEX CONCURRENTLY`，已在 `concurrentIndexCleanups` 注册中断清理钩子，不阻塞线上读写。 |
| `785–787` | `779–781` | `comment` 新增可空 `pinned_at`/`pinned_by_type`/`pinned_by_id` 与 `NOT VALID` 一致性约束、并发建 `comment_issue_pinned_idx` 索引、分步 `VALIDATE CONSTRAINT` | 支持任务评论置顶；生产当前 5302 条评论，采用两段式 `NOT VALID` + 独立 `VALIDATE` 避免长耗时排他锁。 |
| `788` | `782` | `doc_folder` 与 `doc` 新增可空列 `position DOUBLE PRECISION` | 支持知识库文档与目录手动排序；纯元数据追加，NULL 保持按标题自然排序。 |
| `789–791` | `783–785` | `project_folder` 新增可空列 `parent_id`、并发建 `(workspace_id, parent_id, LOWER(name)) NULLS NOT DISTINCT` 唯一索引、并发删除旧 `uq_project_folder_workspace_name` 索引 | 支持嵌套项目目录；两环境数据库均为 PostgreSQL 17.11，完全支持 `NULLS NOT DISTINCT`，且当前 `project_folder` 为 0 行无重名冲突风险；回滚钩子已注册至 `concurrentDownIndexCleanups`。 |

风险与回退约束：`769–790` 均为增量表/列/索引变更；`791` 删除旧的 `uq_project_folder_workspace_name` 索引但由 `790` 的 `uq_project_folder_parent_name`（含 `NULLS NOT DISTINCT`）继续保障顶层目录名称唯一，对旧版 v0.14.0（`805a7de`）完全兼容。上线开放写入后若需回退，先对当前库执行逻辑备份，经副本验证旧版兼容后优先仅回退应用镜像，不直接执行批量 `down`。

## 需要保留的业务行为与 v0.14.1–v0.14.2 重要变化

- **任务正文宽度与图片布局（保留）**：`issue-detail.tsx`、`comment-card.tsx`、`packages/core/issues/stores/index.ts` 及全 9 语种 `issues.json`（含 `pt-BR`）均无冲突合入，完整保留正文窄/正常/宽三档（默认正常）与图片布局四档。
- **项目访问与数据库生成代码（保留）**：沿用官方 `project_member` 授权与私有项目可见性（生产当前 36 项目 / 19 私有 / 89 条授权）；`server/pkg/db/generated/models.go` 保留历史回滚字段。
- **微信 Bot 与 CLI 附件下载（保留）**：v0.14.1–v0.14.2 未改动 `server/internal/channel/weixin/` 与 fork 的 CLI 附件下载超时修复；生产 Compose 继续仅切换镜像标签并保留原 32 字节 `MULTICA_WEIXIN_SECRET_KEY` 及现有 1 条活跃微信绑定。
- **上游功能与行为变化**：
  - 评论写入统一上限 **65,536 字符**（所有写路径一致）；新增**评论置顶**（Pin comment）、**连续无评论运行自动折叠**、**文档/目录手动拖拽排序**、**嵌套项目文件夹**、**隐藏收件箱操作栏设置**；
  - 新增**设置 → 个人资料自助注销账号**（自托管未接入 Cloud 时自动跳过账单校验）；
  - 修复任务重复派发超时、WebSocket/重连及只读副本路由等稳定性与性能问题；Web 镜像补充随包分发 `packages/ee/LICENSE`。

## 只读预检与预备备份结果

已通过阿里云 CLI `szxh` 云助手对 ECS 实例 `i-2zegq4fjvocge9a39gm6` 完成只读状态检查与全量逻辑备份（零数据库写入，零表结构变更），所有备份均已通过 `pg_restore -l` 校验且受限存储（目录 `0700`、文件 `0600`）：

- 备份目录：`/opt/multica-shuz158-build/v0142-preflight-20261209T035136Z`（磁盘剩余 `14G` / 使用率 `86%`，可用内存 `2498 MiB`）
- 测试环境（`multica-shuz152-backend` / `multica-shuz152-postgres`）：
  - PostgreSQL `17.11`，当前镜像 `multica-shuz158-backend:805a7de`（v0.14.0），`/health` 与 `/readyz` 均正常
  - 当前迁移终点 `768_issue_blocker_stage_covers_manual`；19 项目（2 私有）、0 项目目录、19 条授权、18 名成员、687 条评论、0 篇文档
  - 备份大小 `49,900,354` 字节，SHA-256 `db8e344f4502a230a14cb398a62dea6eb6499fbea60b8d85265c889897b7a142`
- 正式环境（`multica-production-shuz152-backend` / `multica-postgres-1`）：
  - PostgreSQL `17.11`，当前镜像 `multica-shuz158-backend:805a7de`（v0.14.0），`/health` 与 `/readyz` 均正常
  - 当前迁移终点 `768_issue_blocker_stage_covers_manual`；36 项目（19 私有）、0 项目目录、89 条授权、35 名成员、5302 条评论、1 篇文档、1 条微信安装、1 条微信账户
  - 备份大小 `210,045,067` 字节，SHA-256 `dfabf8eadfb84b4940391ac190374b034cf56553526a5e2777e7ab8e87d666a4`

## 本地构建与回归校验

- Go 全量编译：`cd server && go build ./...` 通过。
- Go 单元测试：`./cmd/migrate/...`、`./internal/migrations/...`、`./internal/cli/...`、`./internal/agentsecret/...`、`./internal/auth/...`、`./internal/datakey/...`、`./internal/projectaccess/...`、`./internal/util/...`、`./pkg/protocol/...`、`./pkg/redact/...` 全部通过（含 14 项并发建索引与 1 项并发删索引回滚清理校验，以及嵌入式迁移清单校验）。
- 脚本与缓存校验：`pnpm test:scripts`（183/183 通过）及 `check-test-cache-inputs.mjs` 通过。
- TypeScript 类型检查：`@multica/web`、`@multica/views`、`@multica/core` 全部通过。
- 前端定向单测：`@multica/views` 5 个核心测试文件 236/236 全通（含 `issue-detail` 175 项、`issue-actions-menu` 37 项、`comment-card-actions-menu` 13 项、`issue-image-layout-context` 4 项、全 9 语种 `copy-hygiene` 7 项）；`@multica/core` 3 个核心测试文件 10/10 全通（含正文宽度、图片布局、评论置顶）。
- 前端独立生产构建：`STANDALONE=true NEXT_PUBLIC_APP_VERSION=0.14.2 pnpm --filter @multica/web build` 通过。

## 审批后的演练、发布与回退方案

1. **业务库副本演练**：从测试与生产预检备份恢复至独立临时库，执行 `769–791` 迁移与二次 `up` 幂等复跑；校验 0 个无效索引、逐条比对项目授权/微信/Agent/评论/文档快照，并验证旧版 v0.14.0（`805a7de`）后端在升级至 `791` 的生产副本上通过启动与 `/readyz` 探针。
2. **测试环境切换与浏览器验收**：构建固定候选前后端镜像（含 `packages/ee/LICENSE` 与 musl `sharp`）部署测试环境；浏览器实测正文窄/正常/宽三档（默认正常）、图片布局、评论置顶、Docs 排序、私有项目访问及附件上传下载 SHA-256 校验。
3. **合并 PR 与生产停写切换**：测试验收与 CI 全通后合并 PR 至 `main`；正式切换前停止写入、执行停写 `pg_dump -Fc` 并校验 `pg_restore -l` 与 SHA-256，保留旧镜像、原 `compose.json` 与 `rollback-app.sh`；应用 `769–791` 迁移并逐条核对快照；启动同源镜像，验证公网 `/health`、`/readyz`、页面、既有附件下载与微信连通性，并清理临时演练库与中转制品。
4. **回退机制**：开放写入前故障自动恢复停写库快照并切回 `805a7de` 镜像；开放写入后如需回退，先备份当前库，基于副本实测兼容结论优先仅回退应用镜像保留新数据。

## 当前上线前置条件

本批变更包含 **769–791 共 23 项表结构与索引迁移**，当前仅完成候选代码整合、本地校验与只读预检备份，**尚未修改任何业务库或部署线上服务**。请审批确认 `769–791` 迁移批次；获批后立即执行副本演练、测试部署验收、合并 PR 并发布正式环境。
