export default {
  poolTitle: 'OAuth pool fallback scheduling', poolHint: 'Observe the OpenAI OAuth pool and enable explicitly selected local API key fallback accounts. Disabled and observation-only by default.',
  observeOnly: 'Observe without changing scheduling', source_account_ids: 'Source OAuth account IDs', source_group_ids: 'Source group IDs', target_account_ids: 'Target API key account IDs',
  idsHint: 'Comma or space separated IDs', sourceHint: 'Source accounts and groups are combined. Both empty observes all local OpenAI OAuth accounts. Targets are explicit and exclude shadow, exclusive and hosted accounts.',
  capacity_enabled: 'Trigger by account capacity', metric_enabled: 'Trigger by usage metric', combination: 'Combine conditions', any: 'Any condition', all: 'All conditions', capacity_mode: 'Capacity basis',
  available: 'Schedulable accounts', quota: 'Accounts with available quota', recovery_action: 'Fallback action after recovery', keep: 'Keep enabled', disable: 'Disable scheduling', pause: 'Pause temporarily',
  available_threshold: 'Trigger account ceiling', recovery_available: 'Recovery account floor', minimum_samples: 'Minimum metric samples', metric_threshold: 'Usage metric threshold (%)',
  window_seconds: 'Metric window (seconds)', trigger_seconds: 'Trigger duration (seconds)', recovery_seconds: 'Recovery duration (seconds)', pause_minutes: 'Pause (minutes)', cooldown_seconds: 'Action cooldown (seconds)',
  timezone: 'Time zone', invalid: 'Check IDs, numeric ranges and time zone. The recovery threshold must exceed the trigger threshold.', failed: 'Read or save failed. Reload before retrying an uncertain save.',
  phase: 'Policy phase', phases: { unknown: 'Unknown', watching: 'Observing', waiting_trigger: 'Awaiting trigger', waiting_recovery: 'Awaiting recovery', clear: 'Clear', trigger: 'Awaiting trigger', triggered: 'Triggered', recovering: 'Awaiting recovery', recovered: 'Recovered', observing: 'Observing', disabled: 'Disabled' },
  total: 'Source accounts', exhausted: 'Quota exhausted', unknown: 'Unknown state', metric: 'Usage metric (%)', samples: 'Metric samples', observedAt: 'Observed at',
  ownershipHint: 'Unknown or stale observations cannot prove recovery. Only accounts owned by this policy and unchanged by an operator can be restored. Manual, quality, authentication and spending restrictions remain effective. A metric average is not token capacity.',
  proxyTitle: 'Initial OAuth static proxy pool', proxyHint: 'Assign static public-IP proxies to explicitly scoped OAuth accounts with atomic daily counts. Pool exhaustion or invalid proxies never falls back to a direct connection.',
  apply_to_new: 'Apply to new OAuth accounts', group_ids: 'New account group IDs', account_ids: 'Existing OAuth account IDs', proxy_ids: 'Static proxy pool IDs',
  daily_limit: 'Daily assignments per proxy', proxyEligibility: 'Only active, unexpired static public-IP proxies are eligible. Random proxies, hosted accounts and conflicting egress are rejected. Existing accounts require explicit IDs.',
  proxyHost: 'Proxy host', used_today: 'Assigned today', eligible: 'Eligible', emptyPool: 'No pool entries. Select eligible proxies before enabling.'
}
