export default {
  title: '持票时长统计',
  refresh: '刷新统计',
  hint: '每 5 秒采样当前实例的可用门票，不发起模型请求。超过 15 秒的采样空档不计时；重启、参与范围或策略变化后重置，不代表历史持票率或服务 SLA。',
  overall: '参与账号 {count} 个 · 平均持票占比 {percent}',
  account: '账号',
  ready: '持票时长',
  missing: '缺票时长',
  ratio: '持票占比',
  empty: '暂无参与账号或有效采样，请稍后刷新。',
  failed: '持票统计读取失败，可手动重试。',
}
