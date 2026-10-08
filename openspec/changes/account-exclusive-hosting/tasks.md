本清单于 2026-10-08 开始实施：默认共享，独享开关默认关闭；私有组与优选组并存，优选独享账号仅作借票来源；质检不影响本人使用。复选框仅在对应实现与验证完成后勾选。

实际源码映射、命令结果及尚未执行的上线验证见 [验收记录](verification.md)。原草案中的通用兑换码列扩展改为一对一 `exclusive_code_specs`；用量复用已有 `billing_mode`，没有重复新增字段。

## 1. 数据模型与迁移

- [x] 1.1 使用 `268_exclusive_hosting.sql` 新增独享迁移（261 已被 Astra 历史迁移占用）：
  - 新表（权益表含 `revoke_kind`，事件表含 `status`、`revoked_at`、`revoked_by_admin_id`、`revoke_reason`）：`exclusive_account_grants`、`exclusive_grant_events`（含部分唯一索引 `(redeem_code_id, upstream_identity) WHERE status <> 'revoked'`）、`exclusive_code_adjustments`、`exclusive_user_groups`、`shared_pool_identity_audits`
  - `groups` 新增 `exclusive_owner_user_id`
  - 新增 `exclusive_code_specs`，保存 `platform`、`tiers`、`with_proxy`、`max_activations`、`used_activations`、`bound_user_id`、`service_started_at`、`service_expires_at` 及规格约束；一对一关联 `redeem_codes`，有效天数复用 `validity_days`
  - `shared_pool_accounts` 新增 `upstream_identity`、`upstream_identity_source`，并为未删除账号建部分唯一索引
  - `usage_logs` 复用已有 `billing_mode`
  - 全部使用 `IF NOT EXISTS`，列可空或有默认值
- [x] 1.2 ent schema：`group.go` 增加 `exclusive_owner_user_id` 并同步生成文件；独享码使用独立 SQL 仓储，不额外扩展兑换码/用量 Ent 字段
- [x] 1.3 `service.Group` 增加 `ExclusiveOwnerUserID`，并贯通以下映射：`group_repo` 创建与更新、`api_key_repo` 分组投影、`api_key_auth_cache` 两处快照、调度快照 Lite 读取；复制分组时置空
- [x] 1.4 `service/exclusive_types.go` 定义 `RedeemTypeExclusiveAccount = "exclusive_account"`，独享仓储统一计算 `active`、`expired`、`disabled` 等状态
- [ ] 1.5 迁移测试：
  - 新列默认值
  - 删除让位后，部分唯一索引允许重新导入
  - 同码同身份唯一约束对 `active`、`expired`、`account_deleted` 生效，对 `revoked` 不生效

## 2. 上游身份

- [x] 2.1 新增 `backend/internal/service/exclusive_identity.go`，实现 `ExclusiveUpstreamIdentity(platform, credentials, kind)`：
  - 覆盖 OpenAI、Anthropic、Gemini、Antigravity 的 OAuth 与 API Key
  - OpenAI 只有 token 时复用 `sharedOpenAIPlanClaims` 解析，并校验 `chatgpt_account_id` 一致
- [x] 2.2 `SharedPoolService.Create`、导入、OAuth finish 复用创建仓储写入 `upstream_identity`，重复返回明确的身份冲突错误
- [x] 2.3 `SharedPoolService.Update` 替换凭证时：
  - 有权益（含已到期未删除）：要求身份一致，否则返回 `EXCLUSIVE_IDENTITY_MISMATCH`
  - 无权益：更新身份并校验唯一
- [x] 2.4 `prepareSharedAccountReimport` 与 `RemoveSharedAccount` 同步释放身份占位；普通后台软删除也通过迁移触发器收尾
- [x] 2.5 管理员手动设置身份：
  - 接口：`PUT /admin/shared-pool/accounts/:id/upstream-identity {fields, reason}`，按平台填写与自动提取相同的字段
  - 身份计算：复用 `sharedUpstreamIdentity`，来源记为 `admin`，并做全局唯一校验
  - 限制：有效独享期内拒绝修改
  - 审计：写入 `shared_pool_identity_audits`
  - 管理端共享池账号列表：返回身份状态，并支持按「缺失」筛选
- [x] 2.6 来源为 `admin` 的账号在凭证更新时：自动提取出不同身份则拒绝；提取不出则保留手动值
- [ ] 2.7 单元测试：
  - 身份提取：各平台身份提取；token 刷新后身份不变；缺字段返回空
  - 导入去重：跨用户重复导入被拒；删除后可重新导入
  - 手动设置：设置成功后可激活；重复被拒；有效期内修改被拒；审计完整；手动身份账号的凭证刷新行为

## 3. 独享兑换码

- [x] 3.1 独立的 `ExclusiveGenerateInput` 与 `exclusive_admin_handler.go` 支持生成 `exclusive_account` 类型，挂载于 `/admin/exclusive/codes`：
  - 必填 `exclusive_platform`、`validity_days`（≥1）、`max_activations`（1–1000）、`exclusive_with_proxy`
  - 选填 `exclusive_tiers`（按平台用 `canonicalSharedSubscriptionTier` 校验）、`expires_at`
- [x] 3.2 兑换码状态计算 `exclusiveCodeStatus`，按以下优先级判定，列表、预览、激活与调整统一使用：
  1. disabled
  2. expired（`service_expires_at` 已过）
  3. used（剩余为 0）
  4. active（已启用）
  5. unused
- [ ] 3.3 管理接口：
  - `PATCH /admin/exclusive/codes/:id`：
    - 可修改次数上限，不能低于已用次数、不能超过 1000
    - 档次、天数、是否含代理只在 unused 状态下可改
    - 可以停用或启用码，可以清空 `bound_user_id`
    - expired 的码拒绝修改
  - `POST /admin/exclusive/codes/batch`：支持设置、增量、作废剩余、停用，逐项返回结果
  - `GET /admin/exclusive/codes/:id/activations`：激活明细
  - 修改与激活对同一兑换码行加锁，并写入审计表（包含修改前后值）
- [x] 3.4 用户端 `GET /shared-pool/exclusive/codes/:code/preview`：
  - 返回平台、档次、天数、是否含代理、剩余次数和状态；已启用的码额外返回 `service_expires_at` 和剩余天数
  - 受兑换限流保护；绑定给他人的码不返回详情
- [x] 3.5 `RedeemService.redeem` 对该类型返回 `EXCLUSIVE_CODE_ACCOUNT_REQUIRED`，不消耗次数、不启动计时、不计失败次数
- [ ] 3.6 测试：
  - 生成：按规格生成、不限档次、次数或天数越界、档次与平台不符
  - 通用兑换接口拒绝独享码
  - 修改规格：unused 可改，active 不可改
  - 停用：停用后不能激活，已激活账号不受影响
  - 次数：调高后恢复为 active；调低不能低于已用；作废剩余后已激活账号不受影响；expired 的码不可调整；批量调整逐项返回结果
  - 并发：调整与激活同时进行时不超用
  - 审计记录完整
  - 清空绑定后他人可用，且到期时间不变

## 4. 激活

- [x] 4.1 `backend/internal/service/exclusive_hosting.go` 的 `Activate` 复用 `checkRedeemRateLimit` 与 `acquireRedeemLock`，校验幂等键
- [x] 4.2 新增 `backend/internal/repository/exclusive_activation.go`，按 D13「规则/容量 → 兑换码 → 账号/归属 → 权益 → 关系」统一锁序，单事务执行：
  1. 校验兑换码：类型、未停用、绑定用户、剩余次数；未启用码检查 `expires_at`，已启用码检查 `service_expires_at > now`
  2. 校验账号：归属、未删除、未被停用、平台与码一致、档次在码的档次范围内（码限定档次而账号档次未知时拒绝）、`upstream_identity` 非空（为空时提示联系管理员）、未开启共享
  3. 校验权益与身份占位；质检配置缺失仅标记待配置/不可借票，不阻止合法激活及本人使用
  4. 首次使用时写入 `service_started_at` 与 `service_expires_at`，多次码同时写入 `bound_user_id`
  5. 插入或覆盖权益、写事件，撤销当前共享 consent 并记审计；保留旧授权/收益历史，再开启共享须重新授权
  6. 扣减次数，建立私有关系并保留/建立合法质检阶段关系，只清理无关业务组；更新镜像与 outbox，防止旧租约写回
- [x] 4.3 私有分组创建 `ensureExclusiveUserGroup`：创建分组、写入 `exclusive_user_groups`、追加到 `allowed_groups`；分组已停用时拒绝激活
- [x] 4.4 用户端路由 `POST /shared-pool/accounts/:id/exclusive/redeem`（要求 `Idempotency-Key`）与 `GET /shared-pool/exclusive/groups`
- [x] 4.5 `SharedPoolAccountView` 增加 `exclusive` 字段，包含权益、用途、本人可用性、质检和借票状态；`expires_at` 即同码统一到期时间
- [ ] 4.6 测试：
  - 首次激活启动计时
  - 同码两个账号在不同时间激活，`expires_at` 相同
  - 码到期后剩余次数不可用；码未启用时超过兑换截止时间被拒
  - 有效期内再次兑换返回 `EXCLUSIVE_ALREADY_ACTIVE`
  - 到期后用新码重新激活，覆盖权益行并保留事件
  - 同码同身份二次使用被拒，包括删号重导后的情况
  - 同码不同身份都能激活
  - 平台或档次不符、档次未知、身份缺失、共享中均被拒
  - 多次码绑定用户
  - 并发使用同一码时，成功次数不超过剩余次数
  - 已删除账号被拒
  - 上述所有失败场景下，兑换码都不被消耗、不启动计时

## 4a. 管理员撤销激活

- [ ] 4a.1 新增 `ExclusiveActivationService.AdminRevoke(ctx, adminID, eventID, reason)`，仓储层单事务处理：
  - 加锁顺序与 D13 一致：规则/容量 → 兑换码 → 账号/归属 → 权益 → 关系
  - 校验：事件状态为 `active`、对应权益生效且未到期；`reason` 非空
  - 权益写入 `revoked_at`、`revoke_kind='admin_revoked'`
  - 事件写入 `status='revoked'` 以及撤销人、时间、原因
  - 解绑私有组，结束质检租约、规则自动阶段关系与借票资格，清除镜像，账号保持闲置
  - 写入审计，发送 outbox，让准入缓存失效
  - 不修改 `used_activations`、`service_started_at`、`service_expires_at`
- [ ] 4a.2 管理端路由 `POST /admin/exclusive/activations/:event_id/revoke`，只挂在 admin 路由组；用户端不提供任何撤销入口
- [ ] 4a.3 激活流程允许对 `revoked_at IS NOT NULL` 的权益行覆盖重新激活，并清空 `revoked_at`、`revoke_kind`、`finalized_at`
- [ ] 4a.4 `SharedPoolAccountView.exclusive` 增加 `revoked_at` 与 `revoke_reason`，用于账号卡片展示
- [ ] 4a.5 测试：
  - 撤销后立即失去独享、账号回到闲置、私有分组保留
  - 次数不退、到期时间不变、撤销首次激活也不重新计时
  - 撤销后用原码再激活同一上游号成功，并再消耗一次（3 次码：激活 → 撤销 → 再激活，已用 2、剩余 1）
  - 原码剩余次数仍可激活其它账号
  - 多次撤销后，事件表中允许存在多条 revoked 记录
  - 撤销后用新码激活成功
  - 单次码撤销后变为 used
  - 普通用户调用返回 403；缺少原因返回 400
  - 已到期、已撤销、已删除的记录不可撤销
  - 撤销与激活、撤销与到期 worker 并发时状态一致
  - 撤销后新请求被准入否决，多实例缓存经 outbox 失效

## 5. 互斥与分组保护

- [x] 5.1 公共共享授权继续拒绝独享，私有业务采用独立准入；`PreserveSharedPoolExtra` 与 `account_protection.go` 的共享键列表加入独享镜像键，防止管理员编辑时覆盖
- [ ] 5.2 在仓储锁内维护独享与对外业务共享互斥；允许受控质检入口管理阶段组，不能从普通分组分配扩大业务权限
- [ ] 5.3 `admin_group.go`：更新与删除时保护私有分组的受保护字段；另在两个入口校验私有分组归属：`admin_account` 的分组绑定，以及用户 `allowed_groups` 更新
- [ ] 5.4 分组分类：
  - `ListGroups` 与 `/admin/groups/all` 支持 `kind=platform|private`；`/all` 默认只返回 platform
  - 普通选择器只列平台组；独享编辑展示受保护只读私有关系，质检组通过质检入口管理，完整保存不误删私有组
  - 用户端可用分组接口返回分组类型，供 API Key 下拉分组显示
  - 私有分组的用量在统计中单独汇总
- [ ] 5.5 测试：双向互斥、开共享与激活并发、各分组保护入口、`kind` 筛选、`/all` 默认不含私有分组

## 6. 运行时准入

- [ ] 6.1 候选允许缓存，出站前读取最新权益；到期、撤销、停用时业务与来源复用均拒绝，outbox 更新各实例但不替代终检
- [ ] 6.2 增加私有业务分支，校验 owner、权益、身份、状态与代理；非私有组普通业务拒绝独享账号，系统质检与借票走独立内部用途授权
- [ ] 6.3 确认以下路径都经过该分支：Gateway 与 OpenAI 两条准入入口（`gateway_profit_control.go:84`、`openai_profit_control.go:341`）、WebSocket、长连接复用、粘性会话
- [ ] 6.4 测试：
  - 到期未收尾的账号被否决（包括同码的晚激活账号）
  - 非 owner 被否决
  - 身份不一致被否决
  - 全部否决时返回 503 `No available accounts`，且不回退
  - 独享账号合法出现在优选组时，普通业务被拒绝、合法来源借票可用

## 7. 免计费

- [ ] 7.1 `CheckBillingEligibility`：私有分组且用户为 owner 时，跳过余额、平台额度与订阅检查，保留 API Key 限额检查
- [ ] 7.2 `buildUsageBillingCommand`：私有分组下把 `BalanceCost`、`SubscriptionCost`、`AccountQuotaCost` 置 0，并跳过 `applySharedPoolBillingSnapshot`
- [x] 7.3 统一接入支持平台的计费路径：Gateway、OpenAI、`openai_live`、批量图片预扣与结算；用量日志写入 `billing_mode='exclusive'`。批量图片保存提交时权益事件、版本、私有组、身份、代理和 Key 窗口快照；Grok 尚不支持托管，发码/规则入口拒绝该平台
- [ ] 7.4 测试：余额为 0 仍可用；结算后余额不变；不产生收益记录；日志 `actual_cost=0`；修改分组倍率后仍不扣费；API Key 限额仍生效

## 8. 并发

- [ ] 8.1 用户级并发不改：私有分组请求照常调用 `AcquireUserSlotWithWait(c, userID, subject.Concurrency, ...)`，与其它分组共用用户管理中的并发额度
- [ ] 8.2 `gateway_helper.go` 新增 `effectiveAccountConcurrency(ctx, account)`，私有分组下返回 0，即不获取账号槽位
- [ ] 8.3 替换以下文件中的账号槽位调用点：`gateway_handler.go`、`gateway_handler_chat_completions.go`、`gateway_handler_responses.go`、`gateway_web_search.go`、`gemini_v1beta_handler.go`、`openai_gateway_handler.go`、`openai_live.go`
- [ ] 8.4 测试：
  - 私有分组受用户原有并发限制，排队与拒绝行为与现有一致
  - 私有分组与平台分组共用同一额度
  - 私有分组不受账号并发限制
  - 排队超时被拒时不扣费

## 9. 代理

- [ ] 9.1 `applyProxy`：`with_proxy=false` 的独享账号不允许切到随机池，返回 `EXCLUSIVE_PROXY_NOT_PURCHASED`
- [ ] 9.2 准入层代理校验：随机模式要求权益 `with_proxy=true`；固定代理要求代理归属 owner
- [ ] 9.3 激活时，如果码不含代理而账号是随机模式，激活成功但返回警告
- [ ] 9.4 确认 OpenAI 插件出站目录（`openai_plugin_account_directory.go`）与 TLS 指纹路径同样受约束，不会直连
- [ ] 9.5 测试：
  - 不含代理且未配置代理时被否决
  - 含代理的码到期后，改用不含代理的码重新激活，随机模式被否决
  - 清空代理被拒
  - 含代理时可以使用随机池
  - 空池 `reject` 语义不变

## 10. 到期与删除

- [x] 10.1 `exclusive_expiry.go` 中的 worker 每分钟执行，并在 wire 中注入与停止：
  - 收尾到期权益：解绑私有关系、结束质检租约和自动阶段关系、释放名额并撤回借票资格，清除镜像与 outbox
  - 把 `service_expires_at` 已过的码置为 expired
- [ ] 10.2 删除事务内撤销权益、解绑私有组、结束质检/借票资格；旧检测或采集回调不得复活状态；保留历史事件
- [ ] 10.3 测试：
  - 同码的多个账号同时收尾
  - 收尾后私有分组保留
  - 用新码重新激活后，原 API Key 可用
  - 删除后权益被撤销
  - 管理员停用不影响计时

## 11. 前端

- [x] 11.1 `frontend/src/api/sharedPool.ts`：增加预览/激活、独享用途/权益、质检阶段与借票资格视图；类型与后端响应同步
- [x] 11.2 `views/user/SharedPoolView.vue` 账号卡片：
  - 显示独享状态、到期时间、是否含平台代理，到期前 3 天提醒
  - 未独享或已到期时显示「激活独享」按钮，有效期内不显示
  - 激活弹窗：先预览（平台、档次、天数、代理、剩余次数；未启用码提示“激活后开始计时，X 天后全部到期”，已启用码提示“可用至 X，剩余 N 天”），再确认
  - 身份缺失或档次未知的账号显示「请联系管理员设置」
  - 被管理员撤销的账号显示「独享已被管理员撤销」、撤销时间与原因，并显示「激活独享」按钮
  - 独享期间禁用共享开关并提示原因；码不含代理且未填写代理时提示
  - 分别展示本人业务可用性与借票来源状态；说明系统质检及来源采集会使用账号作探测，候补不代表质检失败
- [x] 11.3 `KeysView.vue`：分组下拉分「平台分组」「我的私有分组」两组，私有分组显示为「独享 · 平台」
- [x] 11.4 管理端：
  - 兑换码页面：
    - 生成 `exclusive_account` 类型时设置平台、订阅档次（多选，随平台变化）、激活次数、有效天数、是否含代理、兑换截止时间
    - 列表显示规格、「已用/上限」、服务到期时间和状态，支持筛选
    - 行内与批量操作：调整次数、作废剩余、停用、清空绑定、查看激活明细；未启用码可修改规格
    - 激活明细：每条显示状态；生效中的记录提供「撤销」按钮，二次确认，必须填写原因，并提示「这次次数不退；账号可以重新激活，用原码会再消耗一次」
  - 分组页面：分「平台分组」「私有分组」两个标签页；私有分组显示所属用户，受保护字段置灰
  - 其它分组选择器只列平台分组
  - 共享池账号管理：显示身份状态，支持按缺失筛选，提供「设置上游身份」弹窗（需填写原因）；独享账号行提供「撤销独享」入口，调用同一个撤销接口
- [x] 11.5 中英文 i18n
- [x] 11.6 组件测试：
  - 开关互斥
  - 预览文案
  - 兑换成功与各类失败提示（含联系管理员）
  - 代理提示与到期提醒
  - 分组两个标签页
  - API Key 分组分组显示
  - 兑换码规格表单联动
  - 撤销弹窗必须填写原因，用户端不出现撤销入口
- [x] 11.7 创建/导入/导入默认/编辑/适用批量入口统一用途：独享意向不自动共享、不依赖共享结算倍率、不接受导入文件伪造权益；保存回显与旧客户端缺字段兼容
- [x] 11.8 质量运维显示独享归属、私有与阶段双组，配置适用质检规则；优选名额、借票来源、公共业务容量分别展示

## 12. 开关与验证

- [ ] 12.1 默认关闭新增激活入口；运行隔离必须始终识别已有独享权益。应急停用私有业务及借票显式执行，禁止回滚到忽略独享状态的旧版本
- [x] 12.2 `cmd/exclusive-identity-backfill` 存量回填任务：默认只读预览，显式 `-apply` 才回填；输出重复账号与无法提取身份的账号 ID 清单，已通过隔离数据库验证，未执行线上回填
- [ ] 12.3 执行 `go test -tags=unit ./...`、相关 postgres 集成测试、`golangci-lint`、前端 `vitest` 与 `vue-tsc`、`openspec validate account-exclusive-hosting --strict`，结果写入 `verification.md`
- [ ] 12.4 回归：共享池现有的导入、共享、收益、自动转入、订阅分组派发，普通兑换码、用户并发，以及管理端现有分组选择均不受影响

## 13. 独享质检与优选组借票

- [ ] 13.1 实现已确认策略：任何质检结果不影响本人自用；借票须有效权益、合格且已入优选
- [ ] 13.2 按平台/档位绑定质检规则；缺规则/能力允许激活并自用但不可借票，代理待配置可激活且提示运行不可用/仍计时
- [ ] 13.3 统一锁序与并发：规则/容量 → 兑换码 → 账号/归属 → 权益 → 关系；覆盖激活、检测完成、规则修改、到期、撤销和删除并发
- [ ] 13.4 `account_admission_precheck*.go` 及 fence 改为合法集合校验，允许私有组 + 阶段组，拒绝额外业务组；服务前置不得伪造共享 consent
- [ ] 13.5 `quality_admission_eligibility.go`、service 执行资格与 capacity 增加独享分支，发现/Claim/Complete 一致，保持 owner、停用、代理限制
- [ ] 13.6 membership/routing/restore 将私有关系从质检变更归属中分离；append/replace 全阶段保留私有组，失败不恢复共享池默认组，冲突保留人工关系
- [ ] 13.7 实现受控原生质检用途，禁止借票或插件代答；保留检测 worker 并发与采集预算，业务免账号槽位不传播到系统探测
- [ ] 13.8 接入动态来源组、手工 source、Astra source prepare/proxy validation 的独享资格；合格优选可供其他合法 target 借票，普通业务与通用插件不得消费 source 身份
- [ ] 13.9 路由/验证缓存绑定来源、权益版本、规则代次和出口；HTTP/WS 新轮次复核，降级/退出/到期/撤销取消复用，晚到回调不得恢复资格
- [ ] 13.10 target 使用自己的凭据、出口验证与计费链路；source 探测单列审计，不产生独享共享收益；无平台代理权益不自动开启随机池
- [ ] 13.11 优选 MaxMembers 按质检占位条件与账号 ID 去重；独享计一次优选名额、公共业务容量为零，donor/Cookie 未就绪不漏占位；覆盖人工成员、多规则、满员、补位及调低上限
- [ ] 13.12 独立 PostgreSQL 验证「私有+待选→私有+优选→复检降级」及失败/恢复/人工冲突；覆盖未开启共享、双组 fence、旧版本租约、事务失败回滚
- [ ] 13.13 两用户交叉验收：本人私有 Key 可用、他人优选 Key 不可直调、合法 target 可借来源；覆盖粘性、HTTP、WS、缓存失效、固定/随机代理与来源探测计费归属
