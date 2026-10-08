ALTER TABLE groups ADD COLUMN IF NOT EXISTS exclusive_owner_user_id BIGINT REFERENCES users(id);
ALTER TABLE shared_pool_accounts ADD COLUMN IF NOT EXISTS exclusive_mode BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE shared_pool_accounts ADD COLUMN IF NOT EXISTS upstream_identity VARCHAR(128);
ALTER TABLE shared_pool_accounts ADD COLUMN IF NOT EXISTS upstream_identity_source VARCHAR(16);
ALTER TABLE shared_pool_accounts ADD COLUMN IF NOT EXISTS identity_released BOOLEAN NOT NULL DEFAULT FALSE;
CREATE UNIQUE INDEX IF NOT EXISTS shared_pool_upstream_identity_active_idx
 ON shared_pool_accounts(upstream_identity) WHERE upstream_identity IS NOT NULL AND NOT identity_released;
CREATE UNIQUE INDEX IF NOT EXISTS exclusive_user_platform_group_idx ON groups(exclusive_owner_user_id,platform)
 WHERE exclusive_owner_user_id IS NOT NULL AND deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS exclusive_hosting_settings (
 id SMALLINT PRIMARY KEY CHECK(id=1), config JSONB NOT NULL DEFAULT '{"enabled":false,"quality_rule_ids":{}}', updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
INSERT INTO exclusive_hosting_settings(id) VALUES(1) ON CONFLICT DO NOTHING;
CREATE TABLE IF NOT EXISTS exclusive_code_specs (
 redeem_code_id BIGINT PRIMARY KEY REFERENCES redeem_codes(id) ON DELETE RESTRICT,
 platform VARCHAR(32) NOT NULL, tiers JSONB NOT NULL DEFAULT '[]', with_proxy BOOLEAN NOT NULL,
 max_activations INTEGER NOT NULL CHECK(max_activations BETWEEN 0 AND 1000),
 used_activations INTEGER NOT NULL DEFAULT 0 CHECK(used_activations>=0 AND used_activations<=max_activations),
 bound_user_id BIGINT REFERENCES users(id), service_started_at TIMESTAMPTZ, service_expires_at TIMESTAMPTZ,
 disabled BOOLEAN NOT NULL DEFAULT FALSE, updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 CHECK ((service_started_at IS NULL)=(service_expires_at IS NULL))
);
CREATE TABLE IF NOT EXISTS exclusive_user_groups (
 user_id BIGINT NOT NULL REFERENCES users(id), platform VARCHAR(32) NOT NULL,
 group_id BIGINT NOT NULL UNIQUE REFERENCES groups(id), PRIMARY KEY(user_id,platform)
);
CREATE TABLE IF NOT EXISTS exclusive_grant_events (
 id BIGSERIAL PRIMARY KEY, account_id BIGINT NOT NULL REFERENCES accounts(id), owner_user_id BIGINT NOT NULL REFERENCES users(id),
 redeem_code_id BIGINT NOT NULL REFERENCES redeem_codes(id), upstream_identity VARCHAR(128) NOT NULL,
 account_tier VARCHAR(64) NOT NULL DEFAULT '', with_proxy BOOLEAN NOT NULL,
 activated_at TIMESTAMPTZ NOT NULL, expires_at TIMESTAMPTZ NOT NULL,
 status VARCHAR(24) NOT NULL DEFAULT 'active' CHECK(status IN ('active','expired','revoked','account_deleted')),
 revoked_at TIMESTAMPTZ, revoked_by BIGINT REFERENCES users(id), revoke_reason TEXT NOT NULL DEFAULT '',
 idempotency_key VARCHAR(128), created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS exclusive_code_identity_once_idx
 ON exclusive_grant_events(redeem_code_id,upstream_identity) WHERE status<>'revoked';
CREATE UNIQUE INDEX IF NOT EXISTS exclusive_activation_idempotency_idx
 ON exclusive_grant_events(owner_user_id,idempotency_key) WHERE idempotency_key IS NOT NULL;
CREATE TABLE IF NOT EXISTS exclusive_account_grants (
 account_id BIGINT PRIMARY KEY REFERENCES accounts(id), owner_user_id BIGINT NOT NULL REFERENCES users(id),
 redeem_code_id BIGINT NOT NULL REFERENCES redeem_codes(id), event_id BIGINT NOT NULL REFERENCES exclusive_grant_events(id),
 upstream_identity VARCHAR(128) NOT NULL, with_proxy BOOLEAN NOT NULL, group_id BIGINT NOT NULL REFERENCES groups(id),
 activated_at TIMESTAMPTZ NOT NULL, expires_at TIMESTAMPTZ NOT NULL, revoked_at TIMESTAMPTZ,
 revoke_kind VARCHAR(24), finalized_at TIMESTAMPTZ, version BIGINT NOT NULL DEFAULT 1,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS exclusive_grants_expiry_idx ON exclusive_account_grants(expires_at) WHERE finalized_at IS NULL;
CREATE TABLE IF NOT EXISTS exclusive_code_adjustments (
 id BIGSERIAL PRIMARY KEY, redeem_code_id BIGINT NOT NULL REFERENCES redeem_codes(id),
 actor_user_id BIGINT NOT NULL REFERENCES users(id), operation VARCHAR(40) NOT NULL,
 before_value JSONB NOT NULL, after_value JSONB NOT NULL, reason TEXT NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS shared_pool_identity_audits (
 id BIGSERIAL PRIMARY KEY, account_id BIGINT NOT NULL REFERENCES accounts(id), actor_user_id BIGINT NOT NULL REFERENCES users(id),
 old_identity VARCHAR(128), new_identity VARCHAR(128) NOT NULL, reason TEXT NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 软删除释放身份占位，但保留原归属及激活事件用于审计和禁止原码重复激活。
CREATE OR REPLACE FUNCTION release_deleted_shared_identity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.deleted_at IS NOT NULL AND OLD.deleted_at IS NULL THEN
  UPDATE shared_pool_accounts SET identity_released=TRUE WHERE account_id=NEW.id;
  UPDATE exclusive_grant_events e SET status='account_deleted',revoked_at=NOW(),revoke_reason='账号已删除'
   FROM exclusive_account_grants g WHERE g.account_id=NEW.id AND e.id=g.event_id
   AND g.revoked_at IS NULL AND g.expires_at>NOW() AND g.finalized_at IS NULL AND e.status='active';
  UPDATE exclusive_account_grants SET revoked_at=NOW(),revoke_kind='account_deleted',finalized_at=NOW(),version=version+1,updated_at=NOW()
   WHERE account_id=NEW.id AND revoked_at IS NULL AND expires_at>NOW() AND finalized_at IS NULL;
  UPDATE quality_admission_candidates SET status='ineligible',qualified_at=NULL,admitted_at=NULL,
   lease='',lease_until=NULL,lease_revision=lease_revision+1,next_check_at=NULL,membership='{}'::jsonb,
   reason='账号已删除',updated_at=NOW() WHERE account_id=NEW.id;
  UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb)-'exclusive_active'-'exclusive_expires_at'-'exclusive_group_id'-'exclusive_with_proxy'
   WHERE id=NEW.id;
 END IF;
 RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS accounts_release_shared_identity ON accounts;
CREATE TRIGGER accounts_release_shared_identity AFTER UPDATE OF deleted_at ON accounts
 FOR EACH ROW EXECUTE FUNCTION release_deleted_shared_identity();
