# SHUZ-158 v0.17.0 升级技术设计

## 目标与审批范围

将已部署的 v0.16.1 升级至 [官方稳定版 v0.17.0](https://github.com/multica-ai/multica/releases/tag/v0.17.0)（相对 v0.16.1 新增 115 个上游提交）。上游 tag 提交为 `1d0a81802feb37dd60091fd7c365a6035c1ed99e`，fork 基线（`origin/main`）为 `009de6c1ff224f8d1435b08ba417d81e317d7e96`（当前线上镜像标签 `18a019a`）。

本批拟应用 **19 项数据库迁移，fork `839–863`（按 +6 偏移映射官方 `833–857`，保留上游编号间隔）**。本批包含新表创建、增量列追加、触发器及在线并发索引变更，按工作区 AGENTS.md 约束须经人工审批后才可修改测试及正式库表结构。上一版本的审批范围仅覆盖 `792–838`。

新增 38 个 up/down SQL 文件的批次 SHA-256 为 `2396fa50e46ffeee197141ca0aed9d5aefb135401f6e323680fc3206053e9f76`（按文件名排序，依次拼接文件名、换行符与原始内容后取摘要）。候选完整保留 fork 已有迁移文件与历史编号，重编号（+6）仅用于本批新增 SQL；全部 **13 项在线并发建索引迁移**（`839–844`、`846`、`853`、`855–857`、`862–863`）已同步注册至 `server/cmd/migrate/main.go` 的 `concurrentIndexCleanups`，5 个新增迁移单测文件中的版本号已同步偏移（+6），编译期嵌入式清单 `server/migrations/manifest.go` 自动覆盖至 `863`。

## 迁移内容与数据风险

| Fork 编号 | 官方编号 | 主要内容 | 数据与兼容性评估 |
| --- | --- | --- | --- |
| `839–843` | `833–837` | 为 `task_supplement_capability(issue_id)`、`task_supplement(issue_id)`、`issue_unread(issue_id)`、`issue_child_event(child_id)`、`issue_child_event(parent_id)` 并发建 5 个索引 | 均为 `CREATE INDEX CONCURRENTLY`，消除任务删除持有依赖图锁期间的全表扫描；不阻塞线上读写。 |
| `844` | `838` | `task_usage` 并发新建覆盖索引 `idx_task_usage_task_covering (task_id, model) INCLUDE (...)` | 纯并发索引优化（生产当前 5542 行），将任务用量查询优化为纯索引扫描并消除排序。 |
| `845` | `839` | `comment` 新增 4 个可空列：`question`、`question_answer`、`question_answered_at`、`question_answer_comment_id` | 支撑任意运行时在任务中发起结构化提问卡片；纯可空列无默认值、无外键，元数据变更无表重写（生产当前 5432 条评论）。 |
| `846` | `840` | `comment` 并发新建部分索引 `idx_comment_delegated_failure_unsettled_task (source_task_id) WHERE ...` | `CREATE INDEX CONCURRENTLY`，消除失败恢复检查对未结算集合的全扫描。 |
| `847` | `841` | `skill` 新增 `visibility TEXT NOT NULL DEFAULT 'workspace' CHECK (visibility IN ('workspace', 'members'))` 与 `visible_to UUID[] NOT NULL DEFAULT '{}'` | 支持按成员限定技能可见范围（仅控制 API 读取可见性，不影响 Agent 执行加载）；PG 17 快速默认值无表重写，存量技能（测试 4 / 生产 35）默认保持 `'workspace'` 全员可见。 |
| `848`、`859` | `842`、`853` | `issue_status` 新增可空 `parks_agent BOOLEAN`、`parks_agent_disabled_at TIMESTAMPTZ` 及 `BEFORE UPDATE` 触发器 `trg_issue_status_parks_agent_disabled_at`；`859` 为幂等规范化与触发器同步 | 支持按任务状态配置 Agent 自动启动 / 停驻（NULL 保持仅 `backlog` 停驻的既有默认行为，无需存量回填；测试 29 / 生产 61 条状态）；两项均设置 `SET LOCAL lock_timeout='2s'; statement_timeout='10s'` 防止排队阻塞流量，且在停写窗口内无锁竞争。 |
| `853` | `847` | `autopilot_run` 并发新建 `(autopilot_id, triggered_at DESC)` 索引 | `CREATE INDEX CONCURRENTLY`（生产当前 3076 条记录），消除列表查询每个定时任务最新状态时的全量排序。 |
| `854–856`、`862–863` | `848–850`、`856–857` | 新建 `comment_delivery_obligation` 表及 4 个并发索引（目标唯一索引、到期调度索引、`workspace_id/issue_id` 索引、`agent_id/comment_id` 索引） | 确保任务阻塞期间已接受的评论输入持久保留并可按任务/工作区/Agent 快速清理；全新表无存量数据影响。 |
| `857` | `851` | `runtime_rate_limit` 并发新建 `(workspace_id)` 索引 | `CREATE INDEX CONCURRENTLY`（生产当前 1 条记录），支撑底栏剩余配额浮层与运行端列表免 N+1 查询。 |
| `858` | `852` | `autopilot_trigger` 新增可空 `schedule_changed_at TIMESTAMPTZ` | 纯可空列追加（测试 1 / 生产 8 条触发器），NULL 保留既有补跑历史，防止修改定时配置后误触发历史补跑。 |

风险与回退约束：全部 19 项迁移均为纯增量变更（新增表、新增可空/快速默认值列、触发器与并发索引），**无任何删表、删列、删约束或破坏性数据回填**，理论上对旧版 v0.16.1（`18a019a`）向后兼容（将在生产副本上实测旧版 v0.16.1 后端在升级至 `863` 后的启动与 `/readyz` 探针）。上线开放写入后若需回退，先对当前库执行逻辑备份，优先仅回退应用镜像保留新数据，不直接执行批量 `down`。

## 需要保留的业务行为与 v0.17.0 重要变化

- **任务正文宽度与图片布局（保留并增强）**：已合并解决 `packages/views/issues/components/issue-detail.tsx` 冲突，完整保留 fork 的任务详情正文窄/正常/宽三档（默认正常、`data-issue-body-width` 与 `⋯` 菜单切换）、图片布局四档、图片画廊与全 9 语种自定义词条；同时接入上游 v0.17.0 的容器自适应边距 `ISSUE_READING_GUTTER`（彻底避免窄屏分栏下右侧 `ThreadMinimap` 遮挡正文与链接）与 `--detail-page-padding-y` 垂直密度，并兼容全局 Appearance › Page width 与 `Shift+W` 快捷键。
- **项目访问、微信 Bot 与 CLI 附件下载（保留）**：沿用官方 `project_member` 授权与私有项目可见性（生产当前 37 项目 / 20 私有）；生产 Compose 继续仅替换镜像标签并保留原 32 字节 `MULTICA_WEIXIN_SECRET_KEY` 及现有 1 条活跃微信绑定；保留 fork CLI 附件下载超时修复与 `server/pkg/db/generated/models.go` 历史字段。
- **上游 v0.17.0 核心功能与性能优化**：
  - **Agent 结构化提问卡片（全员默认开启）**：任意运行时均可在任务中向成员发起结构化单选/多选/补充回答提问卡片（`845`）；
  - **可配置的按状态 Agent 自动启动与停驻（Standby UX）**：可按工作流状态控制指派 Agent 后是否自动启动（`848`、`859`）；
  - **技能可见范围控制**：支持将 Skill 设为全工作区可见或仅指定成员可见，不影响已绑定 Agent 执行（`847`）；
  - **编辑器与效率增强**：`$skill` 独立按需临时挂载触发、净化 `/` 命令、`@` 分类标签页；Inbox 一键「标记完成并归档」与双层 Snooze 预设；底栏多运行端剩余配额浮层；`Antigravity` 托管 MCP 支持；
  - **可靠性与安全增强**：阻塞任务期间评论输入持久化投递保障（`854–856`、`862–863`）、可选按调用方漏桶 API 限流、可选整点/半点 Autopilot 触发抖动、搜索索引跨逻辑恢复 xid 循环重建修复、Redis 请求路径快速失败、VCS 拒绝回环/元数据地址；
  - **服务端与数据库性能优化**：任务删除 5 个查找索引、运行用量覆盖索引、Autopilot 最新运行索引、任务详情字段按需投影、时间线读取跳过完整运行输出等。
  - **环境变量与容器基线**：`.env.example` 无新增必填环境变量（仅新增可选 `MULTICA_AUTOPILOT_SCHEDULE_JITTER` 与默认 `0` 不限流的 `RATE_LIMIT_API_*`）；`Dockerfile.backend`、`Dockerfile.web` 与 `pnpm-lock.yaml`（`sharp@0.35.5`）均无变化。

## 只读预检与预备备份结果

已通过阿里云 CLI `szxh` 云助手对 ECS 实例 `i-2zegq4fjvocge9a39gm6` 完成只读状态检查与全量逻辑备份（零数据库写入，零表结构变更），所有备份均已通过 `pg_restore -l` 校验且受限存储（目录 `0700`、文件 `0600`）：

- 备份目录：`/opt/multica-shuz158-build/v0170-preflight-20261220T111729Z`（磁盘剩余 `9.4G` / 使用率 `91%`，满足 `>= 5G` 阈值，部署演练时将同步清理早于上一回退版本的历史旧镜像与过期演练残留以释放空间；可用内存 `2481 MiB`）
- 测试环境（`multica-shuz152-backend` / `multica-shuz152-postgres`）：
  - PostgreSQL `17.11`，当前镜像 `multica-shuz158-backend:18a019a`（v0.16.1），`/health` 与 `/readyz` 均正常
  - 当前迁移终点 `838_activity_log_status_changed_idx`；19 项目（2 私有）、18 名成员、689 条评论、0 篇文档、4 条技能、29 条任务状态、519 条用量、11 条定时运行、1 条定时触发器、34 Agent（2 已归档）
  - 备份大小 `58,219,177` 字节，SHA-256 `0cb18de93650d3921d02abf2885c13368de73b216586635cb3bf953ba6a92331`
- 正式环境（`multica-production-shuz152-backend` / `multica-postgres-1`）：
  - PostgreSQL `17.11`，当前镜像 `multica-shuz158-backend:18a019a`（v0.16.1），`/health` 与 `/readyz` 均正常
  - 当前迁移终点 `838_activity_log_status_changed_idx`；37 项目（20 私有）、35 名成员、5432 条评论、2 篇文档、35 条技能、61 条任务状态、5542 条用量、3076 条定时运行、8 条定时触发器、1 条配额快照、48 条补充记录、8 条未读、5 条子任务事件、52 Agent（19 已归档）、1 条微信安装、1 条微信账户
  - 备份大小 `224,972,326` 字节，SHA-256 `fee6d62ad55e6fbdca29e733107142b474e55c33d90ad3093f8691347ab4a1b3`

## 本地构建与回归校验

- Go 全量编译：`cd server && go build ./...` 通过。
- Go 单元测试：15 个核心包（`./cmd/migrate/...`、`./internal/migrations/...`、`./internal/cli/...`、`./internal/agentsecret/...`、`./internal/auth/...`、`./internal/datakey/...`、`./internal/projectaccess/...`、`./internal/util/...`、`./internal/util/secretbox`、`./pkg/protocol/...`、`./pkg/redact/...`、`./internal/realtime/...`、`./internal/logger/...`、`./internal/middleware/...`、`./pkg/taskfailure/...`）全部通过（含全部 13 项新增并发建索引清理钩子校验、`gofmt` 校验、迁移无重号至 `863` 校验）。
- 脚本与缓存校验：`node --test "scripts/**/*.test.mjs"`（200/200 通过）及 `node scripts/check-test-cache-inputs.mjs` 通过。
- TypeScript 类型检查：`@multica/core`、`@multica/views`、`@multica/web` 全部 0 错误通过。
- 前端定向单测：`@multica/core` 2 个核心测试文件 9/9 全通（正文宽度与图片布局状态存储）；`@multica/views` 12 个核心测试文件 356/356 全通（含 `issue-detail` 191 项、`readonly-content` 62 项、`issue-actions-menu` 37 项、`appearance-tab`、`agent-question-card`、`reading-column`、`global-shortcuts.page-width`、`comment-card-actions-menu`、图片画廊与布局、主题变量及全 9 语种 `copy-hygiene`）。
- 前端独立生产构建：`STANDALONE=true NEXT_PUBLIC_APP_VERSION=0.17.0 pnpm --filter @multica/web build` 通过（69/69 路由构建与独立服务端产物生成成功）。

## 审批后的演练、发布与回退方案

1. **业务库副本演练**：从测试与生产预检备份恢复至独立临时库，执行 `839–863` 迁移与二次 `up` 幂等复跑；校验 0 个无效索引、全部 13 个新并发索引与 `comment_delivery_obligation` 表及 `trg_issue_status_parks_agent_disabled_at` 触发器就绪、逐条比对项目授权/微信/技能/任务状态/评论/文档快照，并验证旧版 v0.16.1（`18a019a`）后端在升级至 `863` 的生产副本上通过启动与 `/readyz` 探针。
2. **测试环境切换与浏览器验收**：构建固定候选前后端镜像（含 `packages/ee/LICENSE` 与 musl `sharp@0.35.5`）部署测试环境；使用 `ego-browser` 实测正文窄/正常/宽三档（默认正常）、图片布局、评论置顶、Appearance 页面宽度/密度设置、Skills 可见范围入口与合成附件上传下载 SHA-256 校验。
3. **合并 PR 与生产停写切换**：测试验收与 CI 全通后合并 PR 至 `main`；正式切换前停止写入、执行停写 `pg_dump -Fc` 并校验 `pg_restore -l` 与 SHA-256，保留 `18a019a` 旧镜像、原 `compose.json` 与 `rollback-app.sh`；应用 `839–863` 迁移并逐条核对快照；启动同源镜像，验证公网 `/health`、`/readyz`、页面、既有附件下载与微信连通性，并清理临时演练库与早于 `18a019a` 的历史残留镜像/中转包以保持磁盘余量充足。
4. **回退机制**：开放写入前故障自动恢复停写库快照并切回 `18a019a` 镜像；开放写入后如需回退，先备份当前库，基于副本实测兼容结论优先仅回退应用镜像保留新数据。

## 当前上线前置条件

本批变更包含 **`839–863` 共 19 项表结构、触发器与并发索引迁移**，当前仅完成候选代码整合、本地校验与只读预检备份，**尚未修改任何业务库或部署线上服务**。请审批确认 `839–863` 迁移批次；获批后立即执行副本演练、测试部署验收、合并 PR 并发布正式环境。
