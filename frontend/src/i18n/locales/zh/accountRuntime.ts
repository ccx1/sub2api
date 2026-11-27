export default {
  title: '调度实时观测',
  hint: '展示当前实例近 5 分钟的调度观测。EWMA 为平滑后的调度信号；重启或无样本时显示未知，历史数据不代表当前状态。',
  unavailable: '观测暂不可用，请稍后刷新',
  status: '观测状态',
  unknown: '未知／暂无样本',
  stale: '观测已过期',
  ready: '观测有效',
  samples: '请求样本数',
  ttft: '首 Token 延迟（EWMA）',
  errorWeight: '错误信号（EWMA）',
  observedAt: '最近观测时间',
}
