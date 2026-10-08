## Purpose

规定独享账号的质检、多组归属和优选来源借票。2026-10-08 已确认：质检不影响本人使用，只影响优选和借票；默认共享，显式开独享；私有组与优选组并存，优选独享账号不对外执行业务。

## ADDED Requirements

### Requirement: 独享账号拥有独立质检资格
系统 MUST 允许 owner 有效、权益有效且账号/代理可用的独享账号参加质检，MUST NOT 要求它开启共享或同意对外业务调度。发现、前置事务复核、Claim、执行、Complete 和容量查询 MUST 使用一致资格。每个账号 MUST 只由一条规则接管。

#### Scenario: 关闭共享的独享账号入检
- **WHEN** 独享账号 enabled=false、dispatch_consent=false，但权益有效且规则/原生通道可用
- **THEN** 系统 MUST 能创建候选并执行检测，MUST NOT 修改两个共享标记

#### Scenario: 缺规则或不支持原生检测
- **WHEN** 激活时缺少适用规则，或平台/通道不支持原生检测
- **THEN** 合法权益 MUST 可激活并供本人使用，质检 MUST 标记待配置且不开放借票，MUST NOT 因 precheck 跳过认定合格

### Requirement: 质检结果不限制本人业务
本人私有业务 MUST 仅受独享权益、owner、正常账号和代理条件约束，MUST NOT 因质检失败、待检、候补、unknown 或缺规则而被拒绝。

#### Scenario: 质检未通过本人继续使用
- **WHEN** 独享账号质检失败退出优选，但权益、owner、账号和代理均有效
- **THEN** 本人私有 Key MUST 仍可调用，系统借票来源 MUST 不可用，私有组关系 MUST 保留

#### Scenario: 代理尚未配置好
- **WHEN** 规则和通道可用，但不含平台代理权益的账号尚未配置自有代理
- **THEN** MUST 允许按代理规格激活并显示待配置原因，MUST 暂停检测、业务与来源采集；预览 MUST 说明托管期限仍在计时

### Requirement: 私有分组与质检阶段组并存
独享权益有效期间 MUST 保留受保护的私有组关系。待检/候补 MUST 关联待选组，入选 MUST 关联优选组，失败 MUST 关联配置的失败组或回到私有组并保存失败状态。append/replace MUST 只操作规则拥有的阶段关系，MUST NOT 删除或重建私有组绑定的优先级、模型限制及创建时间。

#### Scenario: 前置质检双组事务
- **WHEN** 激活建立私有组与待选组
- **THEN** 前置 fence 与候选落库 MUST 接受这两个合法组，MUST 拒绝额外未授权业务组，MUST NOT 使用单组长度断言

#### Scenario: 替换模式入选
- **WHEN** replace 规则使独享账号通过并入选
- **THEN** 账号 MUST 从「私有 + 待选」变为「私有 + 优选」，MUST NOT 只剩优选组

#### Scenario: 未通过按原规则恢复
- **WHEN** 独享账号次数耗尽失败且规则选择恢复原去向
- **THEN** 系统 MUST 保留私有组与失败状态，MUST NOT 使用共享池套餐默认组恢复对外供号

#### Scenario: 人工改组冲突
- **WHEN** 人工改动与自动阶段关系冲突
- **THEN** 系统 MUST 保留人工结果并提示冲突，MUST NOT 删除私有关系；来源资格无法确认时 MUST 停止借票

### Requirement: 质检合格与优选占位分别记录
系统 MUST 区分质量合格结论与是否获得优选名额。合格候补 MUST 保留合格时间但不得作为优选借票来源。持续复检明确 incorrect MUST 撤回借票资格并退回待选重新累计；unknown MUST 沿用仍有效的上一结论及现有重试策略，MUST NOT 冒充新增通过。

#### Scenario: 合格但优选满员
- **WHEN** 独享账号合格而名额满
- **THEN** MUST 保留私有组与待选组、进入候补，MUST NOT 开放来源借票

#### Scenario: 持续复检明确失败
- **WHEN** 优选独享账号复检 incorrect
- **THEN** MUST 保留私有组、退出优选并进入待选，停止来源路由复用，旧合格记录 MUST NOT 继续授权借票

#### Scenario: 复检超时或判题不确定
- **WHEN** 复检 unknown 且上一合格结论、权益及来源租约仍有效
- **THEN** MUST 保留「私有 + 优选」并安排重试；来源可沿用有效资格，MUST NOT 额外累加通过次数

### Requirement: 本人业务、系统质检与来源借票分离授权
本人业务 MUST 经过私有组并匹配 owner。系统质检 MUST 使用 worker 内部签发的 account/rule/generation/lease 上下文，检测必须使用被测账号自己的原生传输，MUST NOT 由借票或插件代答。用户输入 MUST NOT 能伪造内部用途授权。

#### Scenario: 他人通过优选组发业务请求
- **WHEN** 他人的普通请求命中优选组内独享账号
- **THEN** 候选与出站准入 MUST 拒绝该账号，即使调用者拥有该优选组权限

#### Scenario: 用户伪造质检或借票标志
- **WHEN** 普通请求头、extra 或导入字段声称自己是系统质检/借票
- **THEN** MUST 不改变业务授权，MUST NOT 放行独享源账号业务调用

### Requirement: 优选独享账号可以作为借票来源
来源 MUST 同时满足有效权益、owner 有效、账号与代理可用、当前规则合格且已在配置的优选来源组。动态来源组、手工 source ID、采集前、来源代理校验与复用前 MUST 一致检查。该来源 MAY 服务其他用户的合法 target，但 MUST NOT 开启共享授权或代替 target 完成业务。

#### Scenario: 合法独享来源给其它 target 借票
- **WHEN** 来源通过质检并在优选组，target 自身授权和验证通过
- **THEN** 系统 MUST 能通过受控流程复用路由 Cookie/票；target Authorization、ChatGPT-Account-ID 和业务计费归属 MUST 保持 target

#### Scenario: 来源采集使用自身凭据
- **WHEN** 系统为独享 source 采集路由 Cookie
- **THEN** MAY 用 source 凭据作有限探测，MUST 记录来源探测，MUST NOT 把源凭据交给 target 普通转发或通用插件

#### Scenario: 手工指定不合格来源
- **WHEN** 手工 source ID 指向候补、失败、到期、停用或不在优选组的独享账号
- **THEN** MUST 拒绝并给出原因，MUST NOT 因手工指定绕过资格

### Requirement: 来源路由失效覆盖缓存与长连接
路由/验证缓存 MUST 绑定来源 ID、权益版本、规则代次与实际出口，租约 MUST 不晚于权益期限。退出优选、明确降级、撤销、到期、停用 MUST 使后续采集和复用被拒绝。HTTP 新请求、WS 握手及下一轮 MUST 复核；outbox 仅用于缓存刷新，MUST NOT 代替终检。

#### Scenario: 降级后路由缓存仍存在
- **WHEN** source 已失去资格但 Cookie 尚未到期
- **THEN** 新请求 MUST NOT 复用该路由，target MUST 按已有受控选源/失败策略处理，MUST NOT 改用 source 凭据代答

#### Scenario: 旧检测或采集回调晚到
- **WHEN** 回调对应的权益或规则代次已经结束
- **THEN** MUST 拒绝写回有效资格，MUST NOT 恢复私有组、优选组或可复用路由

#### Scenario: WS 下一轮来源失效
- **WHEN** 已存在的 WS 连接在下一轮前发现来源资格失效
- **THEN** MUST 拒绝继续沿用并要求重连，MUST NOT 在旧响应中换源或重放已发送输出

### Requirement: 代理、并发和统计不因独享放宽
来源采集与 target 验证 MUST 保持现有出口/TLS一致性。无平台代理权益时 MUST NOT 为满足随机代理借票模式偷偷开启平台池；不兼容模式 MUST 提示不可借票。系统质检/采集 MUST 保留独立并发和保护预算。

#### Scenario: 自有固定代理不支持当前来源模式
- **WHEN** 独享仅有固定代理，而借票模式要求随机来源代理
- **THEN** MUST 拒绝该来源模式并说明不兼容，MUST NOT 直连或开启未购买的平台代理

#### Scenario: 同一账号关联两个组
- **WHEN** 独享账号同时在私有组与优选组
- **THEN** 优选名额 MUST 按账号 ID 计一次；可借票容量 MAY 计入，公共业务可用账号数和并发 MUST 不计入

#### Scenario: 优选账号尚未准备好借票
- **WHEN** 成员符合质检占位条件，但未开启借票、没有 Cookie 或借票代理模式不兼容
- **THEN** MUST 继续占用一个优选名额，借票就绪数量单独统计，MUST NOT 因漏计占位超量补位

#### Scenario: 目标请求完成结算
- **WHEN** 合法 target 使用独享来源路由完成业务
- **THEN** 业务记录和结算 MUST 归 target/实际调用者，来源探测 MUST 单独审计，MUST NOT 新增独享供号共享收益或把业务记为 owner 自用
