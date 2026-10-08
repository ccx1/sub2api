-- Persist the billing and exclusive-grant snapshot selected at batch submission.
-- The worker must never infer an old job's ownership from a later account state.
ALTER TABLE batch_image_jobs
    ADD COLUMN IF NOT EXISTS billing_mode VARCHAR(32) NOT NULL DEFAULT 'image',
    ADD COLUMN IF NOT EXISTS exclusive_event_id BIGINT,
    ADD COLUMN IF NOT EXISTS exclusive_group_id BIGINT,
    ADD COLUMN IF NOT EXISTS exclusive_grant_version BIGINT,
    ADD COLUMN IF NOT EXISTS api_key_rate_limit_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS exclusive_with_proxy BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS exclusive_identity TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS batch_image_jobs_exclusive_snapshot_idx
    ON batch_image_jobs (billing_mode, exclusive_event_id)
    WHERE billing_mode = 'exclusive';

COMMENT ON COLUMN batch_image_jobs.billing_mode IS '提交时计费模式：image 或 exclusive';
COMMENT ON COLUMN batch_image_jobs.exclusive_event_id IS '提交时绑定的独享权益事件 ID；仅 billing_mode=exclusive 使用';
COMMENT ON COLUMN batch_image_jobs.exclusive_group_id IS '提交时绑定的独享私有分组 ID';
COMMENT ON COLUMN batch_image_jobs.exclusive_grant_version IS '提交时绑定的独享权益版本，用于拒绝旧任务复用新权益';
COMMENT ON COLUMN batch_image_jobs.api_key_rate_limit_enabled IS '提交时 API Key 是否启用限额窗口；用于保持异步结算幂等输入稳定';
