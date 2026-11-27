ALTER TABLE groups ADD COLUMN IF NOT EXISTS free_openai_ultrafast boolean NOT NULL DEFAULT false;
ALTER TABLE groups ADD COLUMN IF NOT EXISTS bill_openai_header_timeout_retries boolean NOT NULL DEFAULT false;
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS customer_cost_details jsonb;
