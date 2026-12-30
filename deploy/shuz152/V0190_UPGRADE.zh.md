# SHUZ-158 v0.19.0 升级技术设计

## 目标与审批范围

将已部署的 v0.17.0（fork `origin/main` `873debba49dd39fb03a91b04138a374d27c1af34`）升级至 [官方稳定版 v0.19.0](https://github.com/multica-ai/multica/releases/tag/v0.19.0)（跨越 `v0.17.1`、`v0.17.2`、`v0.17.3`、`v0.17.4`、`v0.18.0`、`v0.19.0`，相对 v0.17.0 `1d0a81802feb37dd60091fd7c365a6035c1ed99e` 新增 682 个上游提交，上游 tag 提交 `f1decae6d078061f91ef6b96245836139eb16ff7`）。

本批拟应用 **199 项数据库迁移，fork `865–1079`（按 +7 偏移映射官方 `858–1072`，保留上游编号间隔）**。本批包含 11 张新表创建、28 项表结构变更、94 项数据库外键约束移除、63 项在线并发索引增删（含 3 项条件删除）及 3 项聚合函数/触发器变更；按工作区 AGENTS.md 约束，**须经人工审批后才可修改测试及正式库表结构**。此前已审批范围仅覆盖至 `864_issue_requester_backfill`。

新增 398 个 up/down SQL 文件的批次 SHA-256 为 `4ffdcbb48f6aee1fa0014c4ff1e1c24e1b46c4b0d188aeee7e52ef038a22dd03`（按文件名排序，依次拼接文件名、换行符与原始内容后取摘要）。候选完整保留 fork 已有迁移文件与历史编号（`<= 864` 零改动），重编号（+7）仅用于本批新增 SQL：

- `server/internal/migrations/migrations.go` 已合并上游按数值前缀排序的 `SortFiles`（修复 `1000+` 四位编号按字典序排在 `100` 前的问题），并继续在 `AllVersions()` 中使用编译期嵌入式清单 `server/migrations/manifest.go` 并按数值应用顺序排序。
- `server/cmd/migrate/main.go` 已完整保留 fork 历史钩子，并将本批全部在线并发建/删索引清理钩子与条件迁移钩子（`877–879`）按 +7 同步注册至 `concurrentIndexCleanups`、`concurrentDownIndexCleanups` 与 `upMigrationConditions`。
- 19 个 Go 迁移单测文件中的迁移编号已全部同步 +7 偏移，并已使用 `sqlc@v1.31.1` 全量重生成 `server/pkg/db/generated/*.go`。

## 迁移内容与数据风险

| 类别 | Fork 编号（官方编号 -7） | 数量 | 主要内容与数据风险评估 |
| --- | --- | --- | --- |
| 移除数据库外键约束 | `913`、`915–957`、`973–988`、`1000–1033` | 94 | 落实上游应用层引用完整性与父记录加锁架构（`MUL-11569`/`MUL-11577`），移除全部外键约束以消除删除/写入热点锁争用。仅执行 `DROP CONSTRAINT IF EXISTS`，无表重写；fork 自有 `535_project_access` 本身无外键，符合上游无外键门禁。**注意回退风险见下方说明。** |
| 新建业务表 | `865`、`959`、`966`、`971`、`991`、`1035`、`1038`、`1043`、`1048`、`1054`、`1067` | 11 | 依次支撑敏感信息扫描（`secret_scan`）、通知清扫状态、项目对话 Agent 状态、存储清理预览、Qoder 会话清理、子任务待汇报记录、项目频道、双因素认证（2FA）、Passkeys、项目成员独立对话、浏览器离线推送（Web Push）。全部为全新表，无存量数据影响。 |
| 并发新建索引 | `866–868`、`875`、`880`、`911–912`、`958`、`961–962`、`969–970`、`989–990`、`992–993`、`996–997`、`999`、`1034`、`1039`、`1044–1045`、`1049–1050`、`1053`、`1055`、`1058`、`1061`、`1066`、`1068–1073`、`1077`、`1079` | 38 | 全部采用 `CREATE [UNIQUE] INDEX CONCURRENTLY`，不阻塞线上读写，且已注册失败重跑清理钩子。 |
| 并发清理冗余/低效索引 | `869`、`876`、`877–879`（条件删除 `pg_trgm` 索引）、`892–910`、`1059` | 25 | 全部采用 `DROP INDEX CONCURRENTLY`，清理前缀冗余索引及低效三元组/未命中索引以降低写入放大与磁盘占用。 |
| 表结构变更（重点关注 `1076`） | `960`、`964–965`、`967–968`、`972`、`994–995`、`998`、`1036–1037`、`1040–1042`、`1046–1047`、`1051–1052`、`1056–1057`、`1060`、`1062–1064`、`1074–1076`、`1078` | 28 | 支撑 Project Workbench、项目频道与滚动摘要、自动化静默时段、2FA/Passkey 字段、侧栏偏好、子任务交付事件、配额超限通知与账号停用（`1075_account_suspension`）。<br>**重点数据变更 `1076_share_link_code_hash`（`MUL-10316`）**：为 `workspace_share_link` 新增 `code_hash` / `code_sealed` 并放宽 `code` 非空约束；**会停用所有创建时间早于 `2026-11-29 00:00:00+00` 的活跃共享邀请链接（`is_active = false`）**，并将其余活跃链接补齐 `code_hash`、有效期收紧为最多 30 天（原无期限则设为 7 天）、使用次数上限在无上限时设为 `use_count + 100`。 |
| 聚合函数与触发器更新 | `914`、`963`、`1065` | 3 | `task_usage` 小时聚合分批刷写与未处理队列保留（`914`、`963`）；无阶段子任务跳过阻塞传播（`1065`）。 |

**关键回退与兼容性约束**：

1. **94 项外键移除对应用回退的影响**：应用 `865–1079` 后，数据库层不再保留 `ON DELETE CASCADE` 外键约束，由 v0.19.0 服务端代码统一负责级联清理。若直接把服务端镜像降级回 v0.17.0（`873debb`）而保留新表结构，旧版代码中的部分删除路径可能依赖数据库级联而产生孤儿记录。因此：**上线切换前必须先停写并执行完整 `pg_dump -Fc` 逻辑备份**；切换阶段若验证不通过，优先恢复停写前逻辑快照并切回 `873debb` 镜像，而非仅回退应用镜像或直接执行 199 项批量 `down`。
2. **存量共享邀请链接影响（`1076`）**：获批后执行只读预检时，将优先统计测试与生产库 `workspace_share_link` 中 `is_active = true` 且早于 `2026-11-29` 的存量条目数并在切换前同步确认；若无受影响或团队可重新生成，则按上游安全策略执行。

## 需要保留的业务行为与 v0.19.0 重要变化

- **保留的 Fork 定制功能**：
  - **跟进人（Follower）泳道与历史请求人回填**：完整保留 `packages/core/issues/stores/view-store.ts`（`SwimlaneGrouping` 含 `"follower"`）与既有 `864_issue_requester_backfill` 迁移，同时兼容上游列表视图的 `no grouping` 能力。
  - **T3 实时 Agent 状态指示（`T3PresenceChip`）**：完整保留任务详情、视图页头与看板中的实时状态展示及 `getT3Presence` API；由于上游 `MUL-11784` 移除了高噪点动画组件 `BorderBeam`，已将 `t3-presence-chip.tsx` 平滑适配为上游统一的 `Spinner` 图标，并在 `view-header.tsx` 同步适配上游 `role !== "guest"` 权限判断。
  - **任务正文宽度与图片布局/画廊**：完整保留窄/正常/宽三档正文宽度（默认正常、`data-issue-body-width` 与 `⋯` 菜单）、图片四档布局、图片画廊与全 9 语种词条，并无缝接入上游 v0.19.0 的未保存草稿保护（`descUnsaved` / `saveDescriptionDraft`）及流式 Markdown 渲染缓存。
  - **项目访问、微信 Bot 与 CLI 附件下载**：保留 `535_project_access`、`project_member` 权限模型、微信 Bot 绑定与 32 字节密钥配置、以及 CLI 附件下载超时修复。
- **上游 v0.17.1–v0.19.0 核心功能与性能变化**：
  - **Project Workbench 1.0 与成员独立 Lead Agent 对话**：项目内整合 Overview/Activity/共享讨论频道，每位成员拥有独立的 Lead Agent 对话与可编辑每日 Check-in 指令与静默时段（`960`、`972`、`1037–1040`、`1054`）。
  - **安全与账号治理**：全员开放双因素认证（2FA 认证器应用 + Passkeys，含恢复码，`1043`、`1048`、`1051`）；支持运行时账号停用（`1075`）；共享链接哈希查找与过期/次数收紧（`1076`）；评论与内容敏感凭证扫描（`865`）。
  - **通知与效率升级**：Inbox 1.0 拆分 Needs me / News、独立紧凑通知、浏览器离线 Web Push（`1067`）；统一 Automation 静默时段与静音规则（`1036`）；问题卡片支持最多 10 题、允许留空与附带文件/批注；对话支持引用特定消息回复与滚动摘要压缩；侧栏支持拖拽任务跨项目与经典布局切换。
  - **环境变量与容器基线**：`.env.example` **无新增必填环境变量**（仅新增可选 `MULTICA_TWO_FACTOR_SECRET_KEY`、`MULTICA_PASSKEY_RP_ID`、`WEB_PUSH_PRIVATE_KEY`、`WEB_PUSH_CONTACT`，以及统一客户端 IP 代理配置 `MULTICA_TRUSTED_PROXIES` 兼容旧 `RATE_LIMIT_TRUSTED_PROXIES`）；`Dockerfile.backend`、`Dockerfile.web`、`docker/` 及 `pnpm-lock.yaml`（`sharp@0.35.5`）均无变更。

## 只读预检与预备备份状态

- **当前状态：尚未执行（受外置凭证过期阻塞）**。
- 在尝试通过阿里云 CLI `szxh` 执行只读预检时，本机阿里云 CLI 返回令牌刷新失败：`ERROR: init client failed failed to refresh token, status code: 400`。
- 遵循“绝不绕过凭证/权限边界”原则，**本轮未连接 ECS、未读写任何测试或正式数据库、未对线上服务做任何改动**。待运行端刷新 `szxh` 登录态后，Phase 2 第一步将立即执行双库只读预检（含 `workspace_share_link` 存量盘点、磁盘与内存余量检查）及完整 `pg_dump -Fc` 预备备份（通过 `pg_restore -l` 与 SHA-256 校验）。

## 本地构建与回归校验

所有代码合并、冲突解决与静态/单测/生产构建校验均已在分支 `upgrade/shuz-158-v0190` 完成：

- **Go 编译与静态检查**：`cd server && go build ./...` 通过；涉改 Go 文件 `gofmt` 0 差异、`go vet` 通过。
- **Go 单元测试**：15 个核心包（`./cmd/migrate/...`、`./internal/migrations/...`、`./internal/cli/...`、`./internal/agentsecret/...`、`./internal/auth/...`、`./internal/datakey/...`、`./internal/projectaccess/...`、`./internal/util/...`、`./internal/util/secretbox`、`./pkg/protocol/...`、`./pkg/redact/...`、`./internal/realtime/...`、`./internal/logger/...`、`./internal/middleware/...`、`./pkg/taskfailure/...`）全部通过（覆盖 `1000+` 数值迁移排序、并发建/删索引清理钩子自检、外键与共享链接迁移单测）。
- **`sqlc` 一致性**：`sqlc@v1.31.1 generate` 执行通过，生成文件与 schema 100% 同步。
- **仓库脚本与前端质量门禁**：`node --test "scripts/**/*.test.mjs"`（249/249 通过）、`node scripts/check-test-cache-inputs.mjs` 通过、`pnpm knip`（0 问题）、前端静态质量检查（`run-frontend-quality.mjs`）全通。
- **TypeScript 类型检查**：`@multica/core`、`@multica/views`、`@multica/web`（含 `next typegen`）全部 0 错误通过。
- **前端定向单测**：
  - `@multica/core` 4 个核心测试文件 **213/213** 通过（`body-width-store`、`image-layout-store`、`follower`、`client.test.ts`）。
  - `@multica/views` 13 个核心测试文件 **278/278** 通过（`issue-detail.test.tsx` 61/61、`swimlane-view`、`t3-presence-chip`、`issue-image-layout-context`、`image-attachment-runs`、`issue-actions-menu`、`rich-content-render-cache`、`rehype-image-gallery`、`readonly-content`、`image-view`、`view-header`、`copy-hygiene`、`parity`）。
- **前端独立生产构建**：`STANDALONE=true NEXT_PUBLIC_APP_VERSION=0.19.0 pnpm --filter @multica/web build` 通过（69/69 路由与独立服务端产物生成成功）。

## 审批后的演练、发布与回退方案

1. **ECS 只读预检与全量预备备份**：`szxh` 登录恢复后，检查 ECS 磁盘与内存余量、测试/生产当前迁移终点（`864`）与 `workspace_share_link` 存量，并对测试库与生产库执行受限存储（`0700`/`0600`）的全量 `pg_dump -Fc` + `pg_restore -l` + SHA-256 校验。
2. **独立临时库副本演练**：从测试与生产预检备份恢复至独立临时库，执行 `865–1079` 全量 199 项迁移与二次 `up` 幂等复跑；核验 0 个无效索引、全部 11 张新表与索引就绪、外键约束完整移除、关键业务数据（项目授权/成员/评论/文档/微信绑定/请求人回填）计数一致。
3. **测试环境部署与浏览器验收**：构建固定候选前后端镜像部署测试环境（保留 `packages/ee/LICENSE` 与 musl `sharp@0.35.5`）；使用 `ego-browser` 实测登录、Project Workbench、跟进人泳道、T3 实时状态、任务正文宽度（默认正常）/图片布局、2FA/Passkeys 设置入口与附件上传下载校验。
4. **合并 PR 与生产停写切换及回退**：测试验收与 CI 全通后合并 PR 至 `main`；正式切换前停止写入、执行停写 `pg_dump -Fc` 并校验，保留 `873debb` 旧镜像与原 `compose.json`；应用 `865–1079` 迁移并核对快照；启动同源镜像，验证公网 `/health`、`/readyz`、核心页面、既有附件与微信连通性，并清理临时演练库与过期历史镜像。**回退机制**：切换阶段或上线初期如遇阻断故障，执行停写并优先恢复停写前 `pg_dump -Fc` 逻辑快照 + 切回 `873debb` 镜像，确保数据库外键一致性不受损。

## 当前上线前置条件

当前仅完成 `v0.19.0` 候选 PR 整合与本地全量校验，**尚未修改任何数据库或部署线上服务**。进入 Phase 2 前需完成以下两项：

1. **人工审批数据库迁移批次**：确认同意对测试及正式库执行 **`865–1079` 共 199 项迁移**（重点确认 94 项数据库外键移除及 `1076_share_link_code_hash` 停用 `2026-11-29` 前活跃共享邀请链接）。
2. **刷新本机阿里云 CLI `szxh` 登录态**：当前 OAuth 令牌已过期（`failed to refresh token, status code: 400`），请重新登录授权后告知，即可立即开展只读预检备份、副本演练、测试验收与正式发布。
