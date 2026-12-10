export default {
  poolTitle: 'OAuth 池备用调度', poolHint: '监测 OpenAI OAuth 池，按显式目标启用本地 API Key 备用账号。默认关闭并仅观察。',
  observeOnly: '仅观察，不修改调度', source_account_ids: '来源 OAuth 账号 ID', source_group_ids: '来源分组 ID', target_account_ids: '目标 API Key 账号 ID',
  idsHint: 'ID 以逗号或空格分隔', sourceHint: '来源账号与分组取并集；两者留空时观察全部本地 OpenAI OAuth。目标必须明确选择，不包含影子、独享和外部托管账号。',
  capacity_enabled: '按账号容量触发', metric_enabled: '按用量指标触发', combination: '条件组合', any: '任一条件', all: '全部条件', capacity_mode: '容量口径',
  available: '可调度账号数', quota: '额度可用账号数', recovery_action: '恢复后处理备用账号', keep: '保持开启', disable: '关闭调度', pause: '临时暂停',
  available_threshold: '触发账号数上限', recovery_available: '恢复账号数下限', minimum_samples: '最少指标样本', metric_threshold: '用量指标阈值（%）',
  window_seconds: '统计窗口（秒）', trigger_seconds: '持续触发时间（秒）', recovery_seconds: '持续恢复时间（秒）', pause_minutes: '临时暂停（分钟）', cooldown_seconds: '动作冷却（秒）',
  timezone: '时区', invalid: '请检查 ID、数值范围和时区；恢复阈值必须大于触发阈值。', failed: '读取或保存失败；保存结果不确定时请重新读取后重试。',
  phase: '策略状态', phases: { unknown: '无法判定', watching: '观察中', waiting_trigger: '等待触发', waiting_recovery: '等待恢复', clear: '正常', trigger: '等待触发', triggered: '已触发', recovering: '等待恢复', recovered: '已恢复', observing: '观察中', disabled: '已关闭' },
  total: '来源总数', exhausted: '额度耗尽', unknown: '状态未知', metric: '用量指标（%）', samples: '指标样本数', observedAt: '观测时间',
  ownershipHint: '未知或过期数据不会证明恢复。只恢复本策略持有且未被人工修改的账号；现有人工、质量、鉴权和消费限制继续生效。指标均值不代表 Token 容量。',
  proxyTitle: 'OAuth 初始静态代理池', proxyHint: '为明确范围的 OAuth 账号分配静态公网 IP 代理，按时区原子计数；池耗尽或代理失效时不会直连。',
  apply_to_new: '应用于后续新建 OAuth 账号', group_ids: '新建账号分组范围 ID', account_ids: '现有 OAuth 账号 ID', proxy_ids: '静态代理池 ID',
  daily_limit: '每个代理每日分配上限', proxyEligibility: '仅使用已启用、未过期的静态公网 IP 代理；随机代理、外部托管和冲突出口会被拒绝。现有账号仅按明确 ID 应用。',
  proxyHost: '代理主机', used_today: '今日已分配', eligible: '可分配', emptyPool: '代理池暂无条目；启用前请选择合格代理。'
}
