-- 仅保存已提交扣费的规范回执；不引入事件队列或自动恢复任务。
CREATE TABLE IF NOT EXISTS usage_billing_settlement_receipts (
    request_id VARCHAR(255) NOT NULL,
    api_key_id BIGINT NOT NULL,
    request_fingerprint VARCHAR(64) NOT NULL,
    receipt JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (request_id, api_key_id)
);
