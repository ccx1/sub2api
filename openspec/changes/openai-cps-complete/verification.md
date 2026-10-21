# CPS 请求模式集成验收

日期：2026-10-11。参考源码：`zyycn/codex-proxy-rs@a51c4cd6407e380622d7592feab3141fb63b5a19`。本地：`develop@f2c3e2165` 未提交工作区，版本文件为 `0.2.15.2`，包含本次之外的既有改动。

## 如何开启

1. 账号管理中编辑常规 OpenAI OAuth / Setup Token 账号，打开 **CPS 请求模式**。
2. **CPS 参与借票**独立控制；关闭时 CPS 不参与原生票据或 Astra 来源出口借用。
3. 默认保留账号/全局 TLS。需要参考 CPS 握手时，在账号 CPS TLS 选项选择 **CPS 握手兼容策略**，或在保护策略页面对该账号应用 **CPS TLS 兼容策略**。
4. CPS TLS 是叠加配置，不作为全局默认保护策略。关闭 CPS 后偏好保留但不生效。
5. 创建、单编辑、批量编辑、列表开关、导入默认均提供 CPS；客户端 profile/TLS 提供创建、编辑、批量和导入默认入口。批量的“不修改”不写入对应字段，Profile 可独立预配置；TLS compat 选择要求同时启用 CPS。

需要部署包含当前改动的新源码构建后，线上页面和运行时才会出现这些行为；旧 `sub2api-linux-amd64-v0.2.15.1-f2c3e2165` 未包含 CPS。

## 运行时证据

- HTTP 与 WS 共用 CPS 正文适配：缺省 store、字符串 input、system/developer、reasoning 历史和三个顶层参数。工具 schema、未知业务字段及加密历史保留。
- Profile 在请求/WS 握手时冻结；账号路由指纹与 scheduler metadata 包含 profile/TLS，排队或慢握手后重新核验账号、分组、路由和票据。
- 普通 Cookie 按账号身份与最终代理/区域出口隔离；借票 Cookie 跳过普通 jar。内部 Cookie 状态从 DTO、导出/导入、复制、审计和插件快照排除。
- HTTP 请求可在原 WSv2 门禁内优先走池化 WS；800ms 等待耗尽后冷预连接只完成握手，不发送正文。origin breaker 为三次失败/30秒窗口/30秒 open，半开单探针；已有匹配连接绕过冷握手 breaker。
- 根会话连续 WS 失败按参考默认五次重试预算记录，允许 HTTP 的后续请求可固定到 HTTP，八小时空闲保留；成功终态清零。不确定执行不重放；明确拒绝仅通过 CPS 有界提交前恢复处理，通用错误重试机制对 CPS 请求停用。
- 原生 IDE WS 与 HTTP→池化 WS 使用同一线程作用域，兼容 header/body/client_metadata 的会话与子线程；发送前瞬时握手失败同账号指数退避，鉴权/额度/权限拒绝直接失败。取消、本地构造错误和 close 1009 不消耗传输预算。可回退请求有 800ms 快路径；普通非持久新链、显式非持久预热和原连接续接保持 WS。
- origin 熔断在连接池实际冷拨号点准入，忙碌热连接和 ForceNewConn 不能绕过；热连接复用不消耗许可。每次许可只报告一次，后台晚成功不抹掉快路径超时，新半开探针不受旧回调影响。
- CPS 账号聊天、compact v2 和 JSON 生图测试复用实际 CPS 协议、Cookie/出口及 TLS；管理员入站头隔离，普通模式继续旧路径。NativeQuality 禁借票并保留本模型终态检查，不执行错误保护/额度记录副作用。
- HTTP SSE、池化 WS、JSON 错误统一保存原始错误、实际请求模型及最新响应头；重复错误只执行一次账号保护。Spark 模型限流保持精确 reset，不误冷却其他模型；已提交或含执行结果的错误不转成 failover。
- persisted 续接保存到现有 Redis cache，带用户/分组/账号归属及路由指纹；connection-local 必须原进程/原连接。借用出口回收的连接、失败或未确认中断归 replay-required。
- WS 队列上限32帧，response.interrupt 校验响应 ID 和 discard_partial_items，立即发给原连接并去重。下一 create 等上一终态处理和写出结束再准入。
- 15 MiB 大 WS 新链发送前切 CPS HTTP，仍向 WS 客户端逐帧返回 SSE data；精确原连接续接及非持久化显式预热不静默回退。
- Responses 生图工具走 CPS；独立 Images 使用原版 `/backend-api/codex/images/generations` 与 `/images/edits`，保持原始非流式 JSON。multipart/流式 Images 明确报错。已确认图片没有 token totals 时仍按现有图片价格结算；普通聊天未知用量继续拒绝计费。
- 固定/随机代理、区域出口、并发、分组权限、利润复核及费用归属复用原链路。TLS 模板覆盖只作用于明确选择 compat 的 CPS 实际发送。

## 验证

后端在 `backend` 目录，使用本机 Go 1.27.2 amd64：

```powershell
go test -tags unit -p 1 ./internal/service ./internal/repository ./internal/handler ./internal/handler/admin ./internal/handler/dto ./internal/pkg/tlsfingerprint -run '^Test(OpenAICPS|CPSCompatibility|ProtectionSettings|ProtectionAllowsRandomProxy|AccountImportCPS|AccountImportSettings|AdminCreateAccountImport|OpenAIHTTPContinuation|OpenAIGatewayServiceRecordUsage|Configured|PassthroughLifecycle|ExplicitFinalEgressCPSCookie|RegionalFinalEgressCPSCookie|AccountFromServiceShallowRedactsCPSCookieState|SchedulerMetadataExcludesCPSCookieState|ExportData)' -count=1 -timeout 180s
go test -tags unit ./internal/service -run '^Test(OpenAICPS|CPSCompatibility|OpenAIGatewayServiceRecordUsage|Configured)' -count=1 -timeout 120s
go test -tags embed ./cmd/server -run '^$'
```

实际结果以 `.codex-run/cps-runtime-final-20261011.log`、`cps-runtime-service-final-20261011.log`、`cps-embed-compile-20261011.log` 记录。覆盖原互斥、压缩路径、首输出超时，以及 Cookie、代理、TLS、WS 队列/中断、续接归属、HTTP→WS、不重放、大新链和生图计费。

最终结果均退出0：六包分别28.612s / 0.618s / 1.765s / 5.671s / 7.510s / 0.450s；后续最后源码 service 复跑16.158s；embed 编译通过（最后重复检查命中缓存）。大新链原失败由测试 helper 默认 WebSocket 读取上限4KiB导致，已按真实 ingress 配置上限修正测试，原大请求与精确续接反例通过；没有修改生产读取上限或放宽身份校验。

前端实际执行并退出0：

- Profile helper/component、导入默认、导入执行、批量和保护策略：六文件181项；新增 overlay 专项后保护策略10项通过。
- 创建73项、编辑146项、账号页批量39项：三文件258项通过。
- `pnpm --dir frontend typecheck`、`pnpm --dir frontend build`；locale完整性3项，Vite1449模块，生产构建成功。
- `.codex-run/cps-profile-ui-qa` 独立实际组件交互6项通过；临时资源 HTTP 200，服务已停止。
- `git diff --check` 退出0，CPS 源码冲突标记扫描无命中。

## 账号测试、IDE 恢复与流式错误补修验证

本批次仍为尚未部署的 CPS `0.2.15.2` 工作区修正，没有新增正式产物。新增33个顶层回归函数（子场景另计），覆盖聊天/compact/图片测试、独立借票、native quality、线程预算、取消、close1009、鉴权不回退、发送后不重放、忙碌热连接不能绕过熔断、半开/晚回调、800ms超时、Spark流式错误以及2.5秒错误收尾。

```powershell
go test -tags unit -p 1 ./internal/service ./internal/handler ./internal/handler/admin ./internal/pkg/tlsfingerprint -run '^Test(OpenAICPS|AccountTestCPS|OpenAIStream429|OpenAIWSConnPool|PassthroughLifecycle|CPSCompatibility|Configured)' -count=1 -timeout 180s
go test -tags unit -p 1 ./internal/service -run '^Test(OpenAICPS|AccountTestCPS|OpenAIStream429)' -count=1 -timeout 180s
go test -tags unit -p 1 ./internal/service -run '^TestOpenAICPSHTTPBareErrorWithOpenStream' -v -count=1 -timeout 20s
go test -tags embed ./cmd/server -run '^$'
```

上述命令均退出0：共享回归 service37.901s、handler0.444s、admin5.560s（当前选择器没有匹配测试）、tlsfingerprint0.243s；新增错误收尾后最终 service11.976s；错误持续连接的独立回归0.593s。最初新增快路径计数和native握手重试两用例均实际失败，修正后通过；账号测试两处错误fixture期望也已按实际CPS profile与beta头核对修正。未删除失败测试或放宽生产验证。

embed入口编译检查退出0，首次6.375s，最后源码复核命中缓存；`-run '^$'`只证明编译成功，没有执行服务器运行测试。

原生可回退请求的冷拨号在超时后取消握手；池化 opening 可继续建立热连接。两条路径均在业务正文发送前决定 HTTP 回退；后台预连接不发送正文。2.5 秒错误收尾允许后续 failed 补充细节和 usage，超时后关闭读取并应用一次保护；本轮补修将该收尾覆盖到 HTTP→WS 帧适配。

本次源码格式/冲突扫描与范围diffcheck通过。未修改前端，沿用此前前端证据；没有浏览器、真实OAuth/借票/代理联调或部署验证。

## 限制

- 没有真实 OAuth 账号/代理/借票上游联调，模拟上游和本地 TLS 握手不能替代生产 smoke。
- 本轮 IAB unavailable，Edge 返回 `unsupported Codex auth method: apikey`，无法提供最新桌面/移动端截图；未冒称视觉验收通过。
- Profile 已通过 `NewOpenAICPSProfileResolverWithCache(nil, s.cache)` 接到现有 gateway Redis，正常 Resolve/Refresh 路径恢复和保存 latest/lag 历史、检查时间，并通过 CAS 合并防止并发迟到写入回滚；旧 schema 1 可恢复，新 schema 2 最多保存 11 项历史。缓存失败及发布核验失败保留已核验身份，不写账号 extra 或新增数据库迁移。
- Linux Desktop amd64/arm64 自动核验源码已实现：固定官方 DEB → 有界 indexed XZ → 同包 ASAR package 与 ELF bundled Core；新增纯 Go `github.com/ulikunitz/xz v0.5.15`，无外部解包命令。HTTP strong ETag/If-Match、identity 编码、精确 Range 和资源上限接在实际路径。本地 fixture 覆盖两架构、损坏、跳块/跨块、超限、ETag/编码、PAX 以及重启/lag/CAS/过期。另已通过一次真实官方 amd64 包核验，详见下文；arm64 尚无实包 smoke。未知非 LZMA2 filter 保守拒绝并沿用旧元组；macOS x86_64 自动资料仍不可用。
- TLS 为 Go/uTLS 对参考 ClientHello 的兼容模板，HTTP 向量基于 Linux native-tls；不是将 Rust native-tls/rustls 引擎移植到 Go。
- 大新链切到 HTTP 后不能对不存在的原 WS socket 中断，当前明确要求重连并携带完整上下文。既有 socket 后续超大帧受原连接及上游限制，不假定允许无损切换。
- 未复制 CPS 管理后台、Client Key 系统或主动额度窗口 worker；仅吸收请求执行。原账号/分组、代理和费用体系保留。
- Cookie challenge、空 404、`codex.rate_limits` 与 `response.metadata` 运行时已补齐，最终回归见下文。原版主动额度/窗口 worker 与容量冻结后台探测继续采用本地机制；此前导入默认身份开关关闭和保护 overlay 名称显示问题未纳入本次请求侧修复，不宣称全部 CPS 管理/UI 机制复刻。
- 未提交、推送、部署或执行真实数据库写入；未生成正式部署包。

## 本轮请求完整性补修

- Profile 使用共享 Redis 持久化版本、11 项历史与检查时间，CAS 防迟到覆盖；损坏缓存中的零值或溢出 Desktop build 被拒绝。
- Linux Desktop amd64/arm64 DEB/XZ 自动提取已实现；Windows artifact 文件避免 `_windows.go` 平台后缀误排除，Linux 构建包含全部提取逻辑。
- 全局冷建连上限 16；原生/池化实际拨号及后台 prewarm 都取得并释放 slot。强制 WS 豁免普通 origin breaker，但受 slot 和取消约束；普通 IDE store=false 新链保持 WS。
- HTTP 回退保留 SSE `event:` 类型、真实响应头和 Spark reset；WS 内部 metadata/配额帧消费且不污染空闲连接。嵌套/多值 metadata 头受白名单及单行校验，静态握手头不能覆盖流内最新状态。
- header/body/client_metadata/turn metadata 统一解析上下文，补 Responses Lite 官方键和 body-only 子线程隔离，跨账号清理账号绑定状态，保留工具 schema 与加密输入。
- Cookie 403 challenge 使用 10/30/90/120 秒退避并尊重更长 Retry-After；完整空 404 清 jar，截断/非空/读取失败不误清。身份/最终出口/恢复 epoch 隔离，借票不进入普通 jar；A→B→A 后旧回复拒收。
- 128 KiB / 2.5 秒提交前恢复：只接受明确拒绝、无语义输出/工具调用/usage 的证明；容量最多重试 3 次、连接上限最多 1 次。原生 WS 仅 fresh 首 create 可恢复，后续 turn、会话控制写入或服务端状态禁重放。首缓存帧启动 grace，重试不延长该窗口；恢复连接使用长期上下文，取消/Close join 读泵和一次性释放。换连接即失效旧 connection-local，并保留代理观察/请求捕获。
- HTTP 非 2xx 同样要求明确拒绝证明，未知 5xx、flex_unavailable 和含执行结果的失败不进入通用换号。CPS 特有凭据码按 401/403/429 处理并复用原账号保护；普通模式分类不变。
- HTTP→WS 的裸 error 保留 2.5 秒收尾，可接收后续 failed/usage；超时关闭，避免立即截断计费证据。

真实 Linux amd64 资料 smoke：2026-10-11 15:32（本机 UTC+08），官方 `https://persistent.oaistatic.com/codex-app-prod/linux/deb/latest/chatgpt_amd64.deb`，HEAD 200、Content-Length 497075610、ETag `"0x8DF25A02E885EEA"`、Accept-Ranges bytes。临时 Go 入口调用实际 `NewOpenAICPSProfileResolver(...).Refresh(...)`，使用已配置本机 HTTP 代理注入诊断 client，得到 Desktop `26.1007.21434` / build `13901` / Core `0.162.0-alpha.17.2`，`resolve_error=null`。临时入口已删除；未修改应用代理或 updater 默认设置。默认直连同源超时，实际验证保留旧核验元组；服务器部署网络仍需自行具备官方源可达性。arm64 仅本地 fixture，真实 OAuth/Cloudflare 未联调。

首次七包统一回归实际失败一项：`TestOpenAICPSNativeFirstTurnAccountProofReachesHandlerWithoutClientOutput` 期望 401，实际 502。原因是通用错误分类未识别 `token_revoked`；已在 CPS 分类和保护适配中修复，未修改断言。中途并行编译与新增文件时间重叠还出现一次 vet `undefined: openAICPSHTTPRejectionProof`，后续以稳定完整源码重新验证；该失败不记为既有问题或通过。

本轮定向前端命令 `pnpm --dir frontend test:run src/components/account/__tests__/CPSProfileSettings.spec.ts src/utils/__tests__/openaiCPSProfile.spec.ts src/i18n/__tests__/localeKeyCompleteness.spec.ts`：3 文件、21 项通过，退出 0。最终 typecheck 退出 0；生产构建沿用同批次 2026-10-11 15:05 实际成功结果（Vite 1449 modules，构建输出在 backend/internal/web/dist）。

本次使用 xiaochi、xiaochi-sub2api-icode、xiaochi-code-debug、xiaochi-frontend-ui；`update_plan` 未在当前工具环境暴露，使用 plan.md/verification.md 记录计划和验收。

统一验证（backend 目录，Go 1.27.2 windows/amd64；本机 go 不在默认 PATH，实际使用 `C:\Users\ZJGC\go\pkg\mod\golang.org\toolchain@v0.0.1-go1.27.2.windows-amd64\bin\go.exe`）：

```powershell
go test -tags unit -p 1 ./internal/service ./internal/repository ./internal/handler ./internal/handler/admin ./internal/handler/dto ./internal/pkg/tlsfingerprint ./internal/service/openai_ws_v2 -run '^Test(OpenAICPS|AccountTestCPS|CPSCookie|CPSCompatibility|ProtectionSettings|ProtectionAllowsRandomProxy|AccountImportCPS|AccountImportSettings|AdminCreateAccountImport|OpenAIHTTPContinuation|OpenAIGatewayServiceRecordUsage|Configured|PassthroughLifecycle|ExplicitFinalEgressCPSCookie|RegionalFinalEgressCPSCookie|AccountFromServiceShallowRedactsCPSCookieState|SchedulerMetadataExcludesCPSCookieState|ExportData|OpenAIStream429|OpenAIWSConnPool|Relay)' -count=1 -timeout 180s
go test -tags unit -p 1 ./internal/service -run '^Test(OpenAICPSPrecommit|OpenAICPSNative|OpenAICPSReleasedFrame|OpenAICPSHTTPFrame|OpenAICPSMetadata|OpenAICPSHTTPMetadata)' -count=1 -timeout 90s
```

实际退出 0：七包依次 39.647s / 1.457s / 2.079s / 5.558s / 6.370s / 0.402s / 3.199s，日志 `.codex-run/cps-request-final-pass-20261011.log`。恢复专项退出 0，2.655s，日志 `.codex-run/cps-precommit-final-20261011.log`。随后收紧 HTTP 错误体大于 128 KiB / 截断 JSON 的证明边界，稳定源码最终 service 复跑与 Linux embed 编译结果另记下方。

最终稳定源码：`go test -tags unit -p 1 ./internal/service -run '^Test(OpenAICPS|AccountTestCPS|OpenAIStream429|OpenAIWSConnPool)' -count=1 -timeout 180s` 退出 0，22.500s，日志 `.codex-run/cps-service-stable-final-20261011.log`；`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags embed -o NUL ./cmd/server` 退出 0，验证 Linux embed 编译且不生成正式交付包。最终 `git diff --check`、CPS gofmt 检查和冲突标记扫描均通过。前端 typecheck 退出 0，21 项定向测试通过，生产构建使用本批次已经验证的同一前端源码。

本轮请求侧验收通过。仍未做真实 OAuth、借票、Cloudflare 或生产部署联调；Linux arm64 未做官方实包验证，Profile 检查的默认直连网络在本机超时保旧；浏览器限制仍有效。本批次版本保持 `0.2.15.2`，未提交、未推送、未部署、未执行业务数据库写入。

## 2026-10-12 CPS 请求头与导入默认配置补修

上轮 0.2.15.2 包已交付。本次源码版本 0.2.15.3，不覆盖旧包，不提交/推送/部署，不连接真实数据库。此前“头部差异”具体为 Images Accept/Responses 头部复用、过宽 sec-* 过滤与缺失传输头过滤、WS 首帧 raw turn-state 回填。本次已按参考 a51c4cd6407e380622d7592feab3141fb63b5a19 的 headers.rs/client_json.rs/client.rs 对照修复：

- Images 独立构造模型身份和 image-turn-id，`Accept: */*`；不复制客户端鉴权/Cookie，不注入 Responses session、thread、routing、client-request 或 turn-state。
- HTTP/WS Responses 保留未知业务多值头；仅剥离明确环境/身份/逐跳字段。补剥离 accept-encoding、proxy-connection、x-request-id、x-codex-turn-id、x-grok/x-xai，sec-* 从整族过滤改为原版的三类前缀。session_id 只解析别名，统一输出 session-id。
- Lite HTTP 头只在 HTTP Responses 使用，WS 投影到官方 client_metadata key；池化 WS 实际发送回归验证 Lite 不丢失。
- Native WS 首帧只使用账号隔离后的 CPS 头部投影；未知、异账号、过期 turn-state 删除，同账号状态及 Lite/普通 metadata 保留，实际 Read/WriteFrame 回归。
- 额外启用 sub2api 全局地域/驻留/合规剥离/时区策略的最终发送回归证明 CPS 仍绕过其改写；所选账号鉴权和账户合规属性继续原体系，不复制下游身份。Astra Cookie 借用隔离回归继续通过。

导入默认 CPS 原本已存在于 AccountImportSettingsForm.vue；入口为账号管理 → 导入 → 账号导入默认配置。实际包含模式、参与借票、Profile、TLS。修复 null Profile 被写回 DEFAULT 导致开关关不掉；关闭 CPS 清除未应用草稿错误但保留有效偏好；显式文件模式优先，默认不制造 CPS/BPS/Prism 冲突，文件自身显式冲突仍拒绝。

新增 CreateAccount → repository.Create 成功路径回归，读取已保存默认值并验证 OAuth/SetupToken 的运行时 CPS、Profile、TLS，显式 false/覆盖、不兼容类型、随机/固定代理及 opt-out；仓储为 mock，无真实业务写入。前端 JSON array/accounts/bundle 与文件导入字段保留、保存重开、清空 Profile、互斥及 TLS 继承测试通过。

实际验证：

```powershell
go test -tags unit -p 1 ./internal/service ./internal/repository ./internal/handler ./internal/handler/admin ./internal/pkg/tlsfingerprint -run '^Test(OpenAICPS|AccountTestCPS|AccountImportCPS|AccountImportExplicitCPS|AccountImportExplicitConflicting|AccountImportSettings|AccountImportDefaults|AdminCreateAccountImport|ImportData|CodexGatewayPinAccountIsolation|CPSCookie|CPSCompatibility|ProtectionSettings|ProtectionAllowsRandomProxy|Configured|OpenAIHTTPContinuation|OpenAIStream429)' -count=1 -timeout 180s
pnpm --dir frontend test:run src/components/admin/account/__tests__/AccountImportSettingsModal.spec.ts src/components/admin/account/__tests__/ImportDataModal.spec.ts src/components/account/__tests__/CPSProfileSettings.spec.ts src/utils/__tests__/openaiCPSProfile.spec.ts
pnpm --dir frontend typecheck
pnpm --dir frontend build
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags embed -o NUL ./cmd/server
```

后端五包退出0（20.826s / 0.647s / 1.022s / 5.859s / 0.474s），日志 .codex-run/cps-headers-import-final-20261012.log；专项 service 5.733s 退出0。首次新增最终发送测试的 fixture 使用非法 global-route，实际失败后按合法 us_cr 修正，未改变生产校验。前端4文件73项通过；typecheck/build均退出0，locale完整性3项通过，Vite1449模块，构建1m31s。Linux embed编译退出0，只证明编译可用，无新产物交付。

浏览器验收：本轮 IAB 可用，http://127.0.0.1:31993/__cps_profile_qa.html 挂载实际 AccountImportSettingsForm。CPS开关显示；开启Profile后 extra包含配置，关闭后键消失且开关为false；关闭CPS后Profile/借票隐藏、TLS disabled，重新开启恢复。QA stub隔离后台，未写真实账号或设置。此前Edge仍为apikey连接错误；本轮不再把IAB列为不可用。

独立只读 Review 核对参考源码完整调用链后，未发现本次范围新增问题。Images 的 execute_image 明确传 turn_metadata=None，Search 才使用共享 JSON client 的可选 turn metadata，因此本次生图不透传该字段是原版合同。临时浏览器页和31993 QA服务已关闭，端口不再监听。最终 gofmt及git diff --check通过。

剩余范围：组合分组中间件提前改 model、入站宽松 JSON 修复、multipart 等此前差异未在本次修复，不能宣称全部 CPS 原版分支字节一致；TLS为已批准的Go/uTLS兼容，真实OAuth/Cloudflare未联调。使用 xiaochi、xiaochi-sub2api-icode、xiaochi-code-debug、xiaochi-frontend-ui。
