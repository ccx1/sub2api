export const NEW_FEATURE_NOTICES = {
  loadBalancer: 'load-balancer-control-panel-20261211',
  geminiUpstreamProtocols: 'gemini-multiple-upstream-protocols-20261211',
  poolErrorGuard: 'pool-error-rate-guard-20261210',
	bepusdtPayment: 'bepusdt-embedded-payment-20261210',
	cryptoRateBinance: 'bepusdt-rate-binance-20261210',
	cryptoRateLock: 'bepusdt-rate-lock-20261210',
	cryptoRateAdjustment: 'bepusdt-rate-adjustment-20261210',
  binanceUIDPayment: 'binance-uid-payment-20261210',
  okxUIDPayment: 'okx-uid-payment-20261210',
  channelMonitorStreamProbe: 'channel-monitor-stream-probe-20261210',
  opsErrorReportDetails: 'ops-error-report-details-20261205',
  qqConnectLogin: 'qq-connect-login-20261205',
  upstreamCostGuard: 'upstream-cost-guard-20261206',
  mediaGeneration: 'media-generation-workspace-20261208',
  nativeCNPlatforms: 'native-mimo-doubao-hunyuan-platforms-v1',
  upstreamBalanceRecovery: 'upstream-balance-recovery-20261210',
  agentReseller: 'agent-group-reseller-20261209',
  moderationExcludedAccounts: 'moderation-excluded-accounts-20261202',
  codexHiddenAutoModes: 'codex-hidden-auto-modes-20261202',
  accountSchedulingThresholds: 'account-scheduling-thresholds-20261202'
} as const

export type NewFeatureNoticeId = typeof NEW_FEATURE_NOTICES[keyof typeof NEW_FEATURE_NOTICES]
