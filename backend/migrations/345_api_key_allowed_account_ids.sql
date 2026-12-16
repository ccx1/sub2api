ALTER TABLE api_keys
    ADD COLUMN IF NOT EXISTS allowed_account_ids JSONB NOT NULL DEFAULT '[]'::JSONB;

COMMENT ON COLUMN api_keys.allowed_account_ids IS
    'Administrator-managed account constraint; empty preserves ordinary scheduling';
