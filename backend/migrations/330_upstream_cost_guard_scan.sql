-- 默认关闭时不扫描所有账号；已有 hold 仍需评估是否释放。
CREATE INDEX IF NOT EXISTS idx_accounts_upstream_cost_guard_scan ON accounts(id)
WHERE deleted_at IS NULL AND status='active'
AND (extra#>>'{upstream_cost_guard,enabled}'='true'
 OR extra#>>'{upstream_cost_guard_state,held}'='true');
