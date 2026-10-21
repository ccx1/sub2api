# CPS OpenAI 请求运行时适配吸收

来源固定并已核对为 `zyycn/codex-proxy-rs` 的 `a51c4cd6407e380622d7592feab3141fb63b5a19`。本地在 `develop`（HEAD `f2c3e2165`）现有工作区实施，保留其他未提交修改；不执行提交、推送、数据库迁移或部署。

## 用户约束

- 在 sub2api 内部实现，无独立 CPS 服务或第二跳。
- 账号级 CPS 和参与借票开关继续存在。
- 固定/随机代理、区域出口、TLS、并发、权限和计费复用 sub2api；借票凭据不能与其他出口 Cookie 混用。
- 最新范围：CPS 原版支持生图，因此启用后聊天和支持的生图均按 CPS 请求协议执行。原版不支持的格式明确拒绝。
- 完整吸收指 OpenAI OAuth 请求执行机制；sub2api 的用户、分组、余额、代理目录和后台架构保持原体系。

## 采用清单

| 机制 | 采用方式 | 验收 |
| --- | --- | --- |
| Responses 正文和头部合同 | 适配吸收：补 store、顶层参数过滤、字符串输入、system/developer 和 reasoning 历史；其余扩展保持 | HTTP/WS 同一合同，未知字段、工具参数不被误删 |
| 客户端身份 | 适配为账号级 CPS profile，默认官方 Desktop；固定、自定义和自动版本选择 | 校验、冻结、账号保存/导入、HTTP/WS 一致 |
| TLS | 保留 sub2api 默认；账号显式选择 CPS-only Go/uTLS 兼容 overlay | 未选择继承，关闭 CPS 保留偏好但不生效；HTTP/WS 各自模板、代理和证书校验 |
| 普通 Cookie | 按账号身份和实际出口隔离的 jar，借票时分离 | 域/路径/过期/并发/出口切换，脱敏 |
| WS 优先传输 | 原 WSv2 门禁内实现 800ms opening budget、origin breaker、全局 16 冷建连、会话失败预算和池化 | 强制 WS 绕过普通 origin breaker，仍受全局限流；非持久新链保留 WS |
| 提交前恢复 | 128 KiB / 2.5 秒有界预取，明确拒绝时有限恢复 | 语义输出、工具调用、usage、服务端状态和后续 WS turn 禁止重放；重连失效旧续接 |
| 续接分类 | Persisted / ConnectionLocal / ReplayRequired / Unknown | 同用户/分组/账号归属，重连、HTTP 接续和失效恢复 |
| WS 排队和中断 | 有界 32 帧、逐轮 hooks、response.interrupt 校验/去重/原连接发送 | 超载、取消、重叠 turn、终态、费用释放 |
| 生图 | Responses 工具及原版 JSON images/generations、images/edits | OAuth 原生端点、原 JSON、多轮图片计费、权限、借票和代理 |
| 客户端请求预热 | 吸收 `generate=false + store=false` 必须 WS、保留原连接 | 首次预热和后续 connection-local 续接不静默落 HTTP |
| 账号额度窗口后台 worker | 保留本地体系，不复制原版管理后台和定时主动请求 | 本次仅请求模式，不新增主动额度消费或后台 worker |
| 诊断 | 原有 requestcapture/ops 接入 CPS 传输决策和失败阶段 | 无 token/Cookie 泄漏，能区分发送前和不确定执行 |

## 进度

本轮请求完整性补修已实现，最终验证按 verification.md 记录。范围为 IDE store=false 原连接续接、HTTP 回退事件/真实头、WS metadata/配额、协议上下文与跨账号清理、Cookie challenge 恢复、Profile 持久化/Linux 自动核验、全局 16 冷建连、强制 WS 熔断豁免和 128 KiB/2.5 秒提交前安全恢复。账号、分组、代理、TLS 与费用体系继续复用原实现。

1. 来源合同与适配边界：已核对；CPS 原版也会适配正文，不能再宣传为请求正文完全不改。
2. 请求链路：已接 HTTP/SSE、WS 优先池、800ms 等待后无正文预连接、origin breaker、连续会话失败预算、续接分类、Cookie 最终出口和 JSON Images。15 MiB 大 WS 新链在发送前切 CPS HTTP，精确原连接续接/显式非持久预热不回退。
3. 账号配置：创建、编辑、批量、列表与导入默认已接；profile/TLS 投影和路由指纹同步，CPS TLS 可在保护策略选择且不成为全局基础策略。
4. 定向回归与本地完成门禁：已通过。六包定向回归退出0；最后源码 service 回归16.158s退出0、embed 编译退出0。前端 typecheck/build、440项配置回归和独立组件交互6项通过。审查发现的借票续接、准入、自动重放、null边界、共享续接缓存及图片计费问题均已补修。浏览器与真实 OAuth 验证限制见 verification.md。
5. 账号测试与 IDE 恢复：CPS 账号测试复用实际请求构造、出站及 TLS；裸 `error` 与 `response.failed` 使用实际模型和响应头统一保护。原生与池化 WS 共用线程失败预算、发送前退避及受限 HTTP 回退；origin 许可在实际冷拨号点取得，800ms 超时保留失败事实，晚回调与半开取消按许可代次隔离。最终验证见 verification.md。

## 已明确的适配与限制

- 保留 sub2api 用户/分组权限、账号调度、代理/区域出口、并发、费用及借票；unknown response ID 不绕过已有租户归属校验。
- CPS 的安装身份使用账号 ID 与上游账号身份稳定派生 UUID；不同账号不继承客户端安装身份。已知同账号 turn state 保留，未知/跨账号身份元数据按源码合同清理；工具 schema 和加密历史不做递归清洗。
- Images 保持原始非流式 JSON；multipart/流式 Images 明确报错。Responses image tool 仍按流式事件及原有图片计费体系处理。
- 普通 Cookie jar 值属于内部凭据，从管理员 DTO、导入导出、复制、审计和插件快照排除；借票与普通 jar 不混用。
- persisted 续接分类保存到现有 Redis cache；connection-local 仅在原进程/原连接有效；缓存读取失败或无法确认归属要求完整上下文，不重放已发送正文。
- Profile 自动维护已接入现有 gateway Redis：保存最新版本、最多 11 项滞后历史与检查时间，重启恢复 latest/lag；CAS 防迟到写入回滚，缓存失败保留已核验元组。Linux Desktop amd64/arm64 从固定官方 DEB 同一制品读取 ASAR package 与 ELF Core，使用有界 indexed XZ 跳过无关块，不用 CLI 推断 Desktop。新增纯 Go `github.com/ulikunitz/xz v0.5.15`，不执行系统解包命令；未知非 LZMA2 filter 明确拒绝保旧。HTTP 校验 strong ETag、If-Match、identity 编码和精确 Range；压缩读取上限 256 MiB、XZ 单块 64 MiB、索引 1 MiB/4096 块、总解压 4 GiB。已通过本地制品/重启/lag/CAS 回归及一次真实官方 amd64 DEB 在线核验（使用本机既有代理，直连超时保旧），版本证据见 verification.md；arm64 仅本地制品验证，macOS x86_64 仍需固定版本。
- Go/uTLS 模板已对照原版 HTTP/WS ClientHello 向量，不能宣称 Rust native-tls/rustls 引擎被原样移植。
- 独立下游 WS 继续绑定本次上游 socket；非持久化响应关闭后要求完整上下文。大请求切 HTTP 后，interrupt 无可用原 WS socket，当前明确要求客户端重连并带完整上下文；没有模拟确认中断或擅自重放。
- 原生 IDE 可回退请求的冷握手使用 800ms 快路径预算，发送前超时取消握手并切 HTTP；池化冷握手可继续完成供后续复用，两者均不后台发送业务正文。普通 store=false 新链、原连接续接和 `generate=false/store=false` 必须 WS；强制请求绕过普通 origin breaker，仍等待全局 opening slot。已发送不确定失败不重放，明确拒绝仅在尚未提交且无语义执行的有界窗口内恢复。
- Cookie challenge/空 404 恢复、业务 `codex.rate_limits` 快照、`response.metadata` 动态头、Lite/子线程/账号身份上下文已补齐；流内更新不能被静态握手头覆盖。主动额度窗口 worker、容量冻结后台探测仍沿用本地体系，不复制原版后台。此前导入默认身份开关和保护 overlay 名称 UI 问题不在本次请求侧修复中，不能宣称所有原版及 UI 机制已完全复刻。
- 复用现有 entrypoint 和 hooks 的参数约定；大请求生命周期函数保持集中以避免破坏既有计费/释放顺序，未为了函数行数拆分无关模块。

生产 OAuth 联调与部署另行记录，源码单元验证不冒称已在生产生效。

## 2026-10-12 请求头与导入默认补修

- 上一验证包 0.2.15.2 已交付，本批次源码版本递增到 0.2.15.3，未生成新部署包。
- 生图从 Responses 通用 header builder 分离：Accept 使用原版 */*，只构造账号/Profile 身份、Content-Type 和 image-turn-id，不额外注入 Responses 会话头。
- Responses 过滤按原版区分 sec-ch-ua、sec-fetch、sec-websocket 与未知业务 sec-*；补剥离 accept-encoding、x-request-id、proxy-connection、x-codex-turn-id、Grok/XAI 环境头。会话别名统一输出 session-id；未知业务多值头保留。鉴权凭据、账号属性由所选账号生成。
- WS Lite 仅投影进 response.create metadata，不加入握手头；原生首帧投影使用完成账号隔离的 CPS 请求头，避免原始入站 turn-state 被重新引入。
- 导入默认配置原本已有 CPS/借票/Profile/TLS；修复 Profile null setter 不能真正关闭、CPS 隐藏后草稿错误阻止保存。导入文件明确选择请求模式时优先，不让缺省 CPS/BPS/Prism 开关制造冲突，显式冲突仍拒绝。
- 代理、TLS、分组、费用和 Astra 只借 __oailb 的链路保留；不扩大到 multipart 生图、组合分组正文改写或宽松 JSON 修复。
