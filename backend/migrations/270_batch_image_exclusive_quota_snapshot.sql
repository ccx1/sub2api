ALTER TABLE batch_image_jobs
    ADD COLUMN IF NOT EXISTS api_key_quota_enabled BOOLEAN NOT NULL DEFAULT FALSE;

COMMENT ON COLUMN batch_image_jobs.api_key_quota_enabled IS '提交时 API Key 是否有金额额度；用于异步独享结算幂等';
