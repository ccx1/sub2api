# 独享账号托管验收记录

日期：2026-10-08（Asia/Shanghai）。本记录接续原对话“整理共享池独享记忆方案”。

## 授权、源码与范围

- 用户已明确实施独享方案，并修订为“默认共享、显式独享；质检失败允许本人使用；优选组只允许借票”，随后追加“当前独享账号”概览卡。
- 开始实施前的本地备份提交：`3c40d052df9df79abc47c783a5757d883e748924`。当前仍在 `develop`；本批独享实现为未提交工作区，不包含推送或部署操作。
- 本批版本沿用原对话已确定的 `0.2.14.3`，相对 HEAD 的 `0.2.14.2` 只递增一次；本次续做是同批修正，不另增版本。
- 保留进入本对话前全部已有修改及无关临时文件。没有运行业务数据库迁移、回填、上游拉取或 Git 提交/推送。
- 支持 OpenAI、Anthropic、Gemini、Antigravity 托管。Grok 不在当前托管入口支持范围。

## 已验证的核心规则

| 范围 | 证据 |
| --- | --- |
| 默认共享、显式独享；创建/导入互斥 | `shared_pool_*`、`SharedImport*` 单测与前端账号组件测试 |
| 激活次数、同码统一到期、幂等、并发、失败回滚 | `exclusive_postgres_test.go` 与 `exclusive_lifecycle_postgres_test.go` |
| 私有组归属与真实创建/激活/删除 | `exclusive_shared_postgres_test.go`、私有组 guards |
| 质检失败仍可自用，私有组和质检组共存 | `quality_admission_exclusive_postgres_test.go`、`exclusive_state_postgres_test.go` |
| 优选仅借票，HTTP/WS 缓存失效与晚回调 | `astra_donor_test.go`、`astra_donor_postgres_test.go` |
| 本人免余额计费，API Key 限额保留 | `exclusive_dispatch_test.go` |
| Live 和 Anthropic count_tokens 准入 | `exclusive_dispatch_test.go`、Live 定向回归 |
| 到期/撤销保护人工变更分组关系 | `exclusive_membership_lifecycle_postgres_test.go`：16 个子场景 |
| 全站独享总数，不公开账号/用户身份 | `shared_pool_exclusive_count*test.go`、概览 handler 和前端卡片测试 |
| 身份缺失筛选在分页前执行 | `exclusive_shared_filter_postgres_test.go`，含空/null、删除、跨 owner、搜索及分页 |

## 本次复核修正

1. 原最后一次 PostgreSQL 回归失败于 `shared_pool_reimport_postgres_test.go:78`：测试夹具缺少真实删除路径需要的 `scheduled_test_plans`。补入生产迁移 `066_add_scheduled_test_tables.sql`，原失败用例通过。没有删掉断言或绕过删除逻辑。
2. 本机默认 Go 是 32 位，直接运行会出现 JS 堆大小常量 int 溢出或链接内存不足。最终验证使用 `C:\Users\ZJGC\.cache\codex-go1.27.0\go\bin\go.exe`（windows/amd64），设置 `GOTOOLCHAIN=local`、`GOARCH=amd64`；无需修改 OAuth 源码规避工具链问题。
3. 质检阶段关系收尾改为完整指纹核对，保留人工冲突及重激活后的本人私有使用。
4. 增加管理员身份缺失筛选；独享发码/设置拒绝托管入口不支持的平台。
5. 补齐存量身份回填 CLI，默认只读；重复、未知或手动登记的身份不被自动覆盖，应用前锁内复核，发生唯一冲突逐项跳过，其他错误回滚事务。
6. 管理员可区分身份自动识别、管理员设置与缺失；兼容旧响应缺少来源字段。补齐质检 `conflict` 的中英文展示，身份原文/hash 不随状态响应公开。
7. 修复复核发现的跨层问题：用户独享码预览不再返回管理员备注；普通共享账号也返回身份状态并可补录；独享账号相同分组保存不再重建质检关系；私有组页面可调整已有图片、批量图片和 Live 开关；批量任务保留 Key 额度快照、提交并发槽和历史权益回收语义。
8. 独立的跨任务 Key 金额预留尚未接入：当前保留提交时 `quota_enabled`/窗口快照、Key 并发槽和结算幂等，但额度预留表及取消/失败/完成的预留释放仍需后续账务契约实现。

## 实际验证

下列命令在 `backend/` 执行，`go` 指上述 64 位 Go 1.27.0。隔离 PostgreSQL 仅监听 `127.0.0.1:55468`，测试数据库为 `codex_quality_admission_test`、`codex_shared_pool_test`，各测试自行创建和清理专用 schema。

```powershell
go test -tags unit -p 1 ./internal/service ./internal/repository ./internal/handler ./internal/handler/admin ./internal/server/middleware ./internal/server/routes ./cmd/server -run 'Test(Exclusive|Shared|ImportData|AccountImport|AdminCreateAccountImport|QualityAdmission|AccountAdmission|Astra|APIKey.*Group|AdminService_DeleteGroup|Redeem.*Batch|.*Live)' -count=1 -timeout 240s
go test -json -tags 'unit,sharedpoolintegration' -p 1 ./internal/repository -run 'Test(Exclusive|Shared|QualityAdmission|AccountAdmission|Astra|APIKey.*Group|Redeem.*Batch)' -count=1 -timeout 240s
go test -tags unit ./internal/repository -run '^(TestExclusivePostgres|TestQualityAdmissionExclusivePostgres)' -count=1
go test -tags 'unit,sharedpoolintegration' -p 1 ./internal/repository -run '^TestExclusiveSharedPostgresIdentityFilterBeforePagination$' -count=1
go test -tags unit -p 1 ./internal/service ./internal/handler -run 'TestExclusive(RejectsUnsupported|AdminIdentity)' -count=1
```

以上退出码均为 0。整组 repository 回归为 665 项通过（包含子测试），无 skip；之后新增人工关系 16 场景和身份筛选分别通过。七包定向中的 `cmd/server` 没有匹配项，接线测试另以 `go test ./cmd/server` 执行并通过。

可复查日志在仓库 `backend/.codex-run/`：`exclusive-final-tests-rerun.log`、`exclusive-resume-reimport.log`、`exclusive-resume-postgres.jsonl`、`exclusive-resume-filter-unit.log`、`exclusive-resume-filter-postgres.log`。临时日志不纳入源码提交。

## 存量身份核对与回填

入口：`backend/cmd/exclusive-identity-backfill/`。在 `backend/` 使用已设置的私有环境变量 `EXCLUSIVE_IDENTITY_DATABASE_URL`，不要把连接串写进命令历史或本文件。

```powershell
go run ./cmd/exclusive-identity-backfill -help
go run ./cmd/exclusive-identity-backfill
# 管理员核对预览并明确决定回填后，才使用：
go run ./cmd/exclusive-identity-backfill -apply
```

默认预览扫描所有未删除账号，包括非托管账号，避免漏掉跨用户/普通账号重复。输出仅含账号 ID、状态、重复账号 ID，不含凭据、身份 hash、邮箱或连接串。`-apply` 会短暂阻止 `accounts/shared_pool_accounts` 写入后重新扫描，默认全程超时 30 秒（可配置，最多 5 分钟）；只补无冲突且预览后未变化的缺失身份。删除、人工身份、归属、凭据和状态变更不会被覆盖。

实际验证：设置隔离 `QUALITY_ADMISSION_TEST_POSTGRES_URL` 后执行 `go test ./cmd/exclusive-identity-backfill -count=1 -v`，退出 0（7.015 秒）；覆盖预览零写入、正常回填、非托管账号重复、手填保护、唯一冲突继续与并发凭据变化。`go run ./cmd/exclusive-identity-backfill -help` 退出 0。本次没有连接业务库执行预览或回填。

## 前端与 HTTP 验证

- SharedPool/Exclusive 定向全套：23 个测试文件、324 项通过，覆盖创建、导入、权益状态、管理员控件、身份来源三态/旧响应、分页筛选和 Key 分组。
- 新增独享兑换码平台/剩余次数筛选和批量图片权益快照后，相关前端 API/控件定向测试及后端 BatchImage/Exclusive 定向测试均通过；隔离 PostgreSQL 快照、筛选和身份来源回归通过。
- `pnpm --dir frontend typecheck`：退出 0。
- `pnpm --dir frontend build`：退出 0；包括 i18n 完整性 3 项检查和生产 Vite 构建，输出到 `backend/internal/web/dist`。Browserslist、动态导入与 chunk 大小提示不影响成功结果。
- 后端统一定向回归：`go test -tags 'unit,sharedpoolintegration' -p 1 ./internal/service ./internal/repository ./internal/handler ./internal/handler/admin ./internal/server/middleware ./internal/server/routes ./cmd/server -run 'Test(BatchImage|Exclusive|Shared|ImportData|AccountImport|AdminCreateAccountImport|QualityAdmission|AccountAdmission|Astra|APIKey.*Group|AdminService_DeleteGroup|Redeem.*Batch|.*Live|Provide)'` 退出 0；service 10.119s、repository 152.206s、handler 4.202s、admin 5.464s、middleware 5.678s、routes 5.255s、cmd/server 4.951s。
- 本轮修复后的定向回归：后端 `service/repository/handler` 的 BatchImage/Exclusive/SharedPool/QualityAdmission 相关测试退出 0；前端 SharedPool/Exclusive/身份状态测试 20 项通过，`vue-tsc --noEmit` 退出 0。
- Linux embed 编译：`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -p 1 -tags embed ./...` 退出 0；构建日志为 `backend/.codex-run/exclusive-final-linux-embed.log`。未生成正式发布二进制。
- 全量 `pnpm --dir frontend test:run` 共 460 个测试文件、4374 项测试，其中 457 个测试文件/4368 项通过，6 项失败均位于既有账户/订阅/平台类型变更的旧测试（`settings.authSourceDefaults`、`codexTicketSelections`、`AccountsView.lite`），与本次独享/共享池文件无关；本次受影响测试集全部通过。
- 使用本任务启动的 `vite preview --host 127.0.0.1 --port 45173 --strictPort` 提供构建产物。`/home`、`/login`、`/register`、`/shared-pool`、`/admin/shared-pool` 均返回 HTTP 200，含 `id="app"` 与模块入口，入口 JS/CSS 返回 200 且非空。记录为 `backend/.codex-run/exclusive-frontend-http-smoke.json`。
- 这只是 SPA 产物与路由 fallback 的 HTTP 验证，不等价于已登录页面交互或后端端到端验收。浏览器连接器返回 `unsupported Codex auth method: apikey`，本地 Node/Python Playwright 也不可用；未安装依赖，没有生成新桌面/移动截图。

## 工具与限制

- 实际使用 skill：`xiaochi`、`xiaochi-sub2api-icode`、`xiaochi-code-debug`、`xiaochi-frontend-ui`、`xiaochi-project-docs`。
- 当前未暴露数据库 MCP/语义搜索工具，数据库验证仅用专用本地 PostgreSQL；没有连接业务数据库。
- `golangci-lint` 和 `openspec` 未在当前 PATH 中找到，因此未运行这两个 CLI；已做实际 Go 定向测试、前端类型/文案/构建、Markdown UTF-8 与相对链接检查及 `git diff --check`。未将定向回归表述为整个仓库全部测试通过。
- 未使用真实上游账号进行请求或执行部署。持久化迁移、正式回填、浏览器视觉与上线后真实调用仍须在对应环境验收。

## 待最终统一记录

批量图片独享链路已完成提交快照、Key 额度启用快照、提交并发槽、代理传输、撤销/到期旧任务回收保护，并通过后端定向回归。独立的异步金额预留仍需接入现有账务预留契约后才能宣称完全覆盖跨任务限额；当前记录不代表正式出包或线上验收。
