-- 自动筛选规则、检测租约和分组变更所有权与账号关系在同一数据库内提交。
CREATE TABLE IF NOT EXISTS quality_admission_policy (
    id SMALLINT PRIMARY KEY CHECK (id = 1),
    config JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
INSERT INTO quality_admission_policy(id) VALUES (1) ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS quality_admission_candidates (
    account_id BIGINT PRIMARY KEY REFERENCES accounts(id),
    generation BIGINT NOT NULL,
    status VARCHAR(16) NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending','checking','standby','admitted','failed','ineligible','conflict')),
    consecutive_passes INTEGER NOT NULL DEFAULT 0 CHECK (consecutive_passes >= 0),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    reason TEXT NOT NULL DEFAULT '',
    last_checked_at TIMESTAMPTZ,
    next_check_at TIMESTAMPTZ,
    qualified_at TIMESTAMPTZ,
    admitted_at TIMESTAMPTZ,
    lease VARCHAR(64) NOT NULL DEFAULT '',
    lease_revision BIGINT NOT NULL DEFAULT 0,
    lease_until TIMESTAMPTZ,
    membership JSONB NOT NULL DEFAULT '{}'::jsonb,
    last_result JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS quality_admission_candidates_due_idx
    ON quality_admission_candidates(status, next_check_at, account_id);
CREATE INDEX IF NOT EXISTS quality_admission_candidates_standby_idx
    ON quality_admission_candidates(qualified_at, account_id) WHERE status='standby';
CREATE INDEX IF NOT EXISTS quality_admission_accounts_created_idx
    ON accounts(created_at, id) WHERE platform='openai' AND type='oauth' AND parent_account_id IS NULL;
