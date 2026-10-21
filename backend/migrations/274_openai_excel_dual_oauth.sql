-- 独立 Excel grant 不覆盖账号的 Codex credentials；revision 隔离迟到回调。
CREATE TABLE IF NOT EXISTS openai_excel_oauth_credentials (
    account_id BIGINT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    credentials_ciphertext TEXT NOT NULL,
    revision TEXT NOT NULL,
    account_binding TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS openai_excel_oauth_configs (
    account_id BIGINT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    login_ciphertext TEXT NOT NULL,
    revision TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS openai_excel_oauth_tasks (
    id BIGSERIAL PRIMARY KEY,
    account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','running','succeeded','failed','cancelled')),
    worker_id TEXT NOT NULL DEFAULT '',
    stage TEXT NOT NULL DEFAULT 'pending',
    expected_revision TEXT NOT NULL DEFAULT '',
    account_binding TEXT NOT NULL DEFAULT '',
    config_revision TEXT NOT NULL,
    lease_until TIMESTAMPTZ,
    error_code TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_openai_excel_oauth_active_task ON openai_excel_oauth_tasks(account_id)
    WHERE status IN ('pending','running');
CREATE INDEX IF NOT EXISTS idx_openai_excel_oauth_task_retry ON openai_excel_oauth_tasks(account_id,updated_at DESC);

-- 旧 Codex 账号没有独立 Excel grant 时保留原生路由，待授权成功自动清除标记。
UPDATE accounts
SET extra = jsonb_set(COALESCE(extra, '{}'::jsonb), '{openai_excel_bps_authorization_pending}', 'true'::jsonb, true),
    updated_at = NOW()
WHERE platform = 'openai' AND type = 'oauth' AND deleted_at IS NULL
  AND extra->'openai_excel_bps' = 'true'::jsonb
  AND COALESCE(credentials->>'client_id', '') <> 'app_fnr0pYvVwwFDocDumLG3H2Bp'
  AND NOT EXISTS (SELECT 1 FROM openai_excel_oauth_credentials g WHERE g.account_id = accounts.id);
