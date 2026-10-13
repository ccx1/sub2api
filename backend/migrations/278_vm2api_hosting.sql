-- VM 托管绑定独立于账号软删除，保存远端清理墓碑，避免删除账号后丢失 VM。
CREATE TABLE IF NOT EXISTS vm2api_connections (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL DEFAULT '',
    base_url TEXT NOT NULL,
    management_key_ciphertext TEXT NOT NULL,
    tenant_user_id TEXT NOT NULL,
    runtime_type TEXT NOT NULL DEFAULT 'docker' CHECK (runtime_type IN ('docker','kvm')),
    proxy_id TEXT NOT NULL DEFAULT '',
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS vm2api_account_bindings (
    account_id BIGINT PRIMARY KEY,
    connection_id TEXT NOT NULL REFERENCES vm2api_connections(id),
    vm_id TEXT NOT NULL,
    key_id TEXT NOT NULL DEFAULT '',
    key_ciphertext TEXT NOT NULL DEFAULT '',
    handoff_ciphertext TEXT NOT NULL DEFAULT '',
    credential_digest TEXT NOT NULL DEFAULT '',
    imported_digest TEXT NOT NULL DEFAULT '',
    identity_digest TEXT NOT NULL DEFAULT '',
    desired_state TEXT NOT NULL DEFAULT 'ready' CHECK (desired_state IN ('ready','stopped','deleted')),
    observed_state TEXT NOT NULL DEFAULT 'pending',
    generation BIGINT NOT NULL DEFAULT 1,
    attempts INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    last_sync_at TIMESTAMPTZ,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    lease_owner TEXT NOT NULL DEFAULT '',
    lease_until TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(connection_id,vm_id)
);
CREATE INDEX IF NOT EXISTS vm2api_binding_work_idx ON vm2api_account_bindings(next_attempt_at,lease_until);

-- 业务事务内变更 generation。轮询只负责发现任务，不承担删除/停用事件的可靠性。
CREATE OR REPLACE FUNCTION vm2api_account_changed() RETURNS TRIGGER AS $$
BEGIN
    IF current_setting('sub2api.vm2api_worker_update',TRUE)='true' THEN
        RETURN NEW;
    END IF;
    IF TG_OP='DELETE' THEN
        UPDATE vm2api_account_bindings SET desired_state='deleted',observed_state='pending',
            generation=generation+1,next_attempt_at=NOW(),updated_at=NOW() WHERE account_id=OLD.id;
        RETURN OLD;
    END IF;
    IF OLD.status IS DISTINCT FROM NEW.status OR OLD.schedulable IS DISTINCT FROM NEW.schedulable
       OR OLD.deleted_at IS DISTINCT FROM NEW.deleted_at OR OLD.credentials IS DISTINCT FROM NEW.credentials
       OR (OLD.extra->'execution_mode') IS DISTINCT FROM (NEW.extra->'execution_mode')
       OR (OLD.extra->'vm2api_connection_id') IS DISTINCT FROM (NEW.extra->'vm2api_connection_id')
       OR (OLD.extra->'shared_pool_enabled') IS DISTINCT FROM (NEW.extra->'shared_pool_enabled')
       OR (OLD.extra->'shared_pool_admin_disabled') IS DISTINCT FROM (NEW.extra->'shared_pool_admin_disabled')
       OR (OLD.extra->'exclusive_mode') IS DISTINCT FROM (NEW.extra->'exclusive_mode')
       OR (OLD.extra->'exclusive_active') IS DISTINCT FROM (NEW.extra->'exclusive_active')
       OR (OLD.extra->'exclusive_expires_at') IS DISTINCT FROM (NEW.extra->'exclusive_expires_at') THEN
        UPDATE vm2api_account_bindings SET
            desired_state=CASE
                WHEN NEW.deleted_at IS NOT NULL OR COALESCE(NEW.extra->>'execution_mode','local')<>'vm2api'
                     OR COALESCE(NEW.extra->>'vm2api_connection_id','')<>connection_id THEN 'deleted'
                WHEN NEW.status<>'active' OR NOT NEW.schedulable
                     OR NOT COALESCE((SELECT enabled FROM vm2api_connections WHERE id=connection_id),FALSE)
                     OR NEW.extra->'shared_pool_admin_disabled'='true'::jsonb THEN 'stopped'
                ELSE 'ready' END,
            observed_state='pending',generation=generation+1,next_attempt_at=NOW(),updated_at=NOW()
            WHERE account_id=NEW.id;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS vm2api_account_changed_trigger ON accounts;
CREATE TRIGGER vm2api_account_changed_trigger AFTER UPDATE OR DELETE ON accounts
FOR EACH ROW EXECUTE FUNCTION vm2api_account_changed();

-- 保留在途租约。旧任务退出后再清理，避免删除后迟到的创建请求留下孤儿 VM。
CREATE OR REPLACE FUNCTION vm2api_connection_changed() RETURNS TRIGGER AS $$
BEGIN
    IF OLD.enabled IS DISTINCT FROM NEW.enabled THEN
        UPDATE vm2api_account_bindings SET
            desired_state=CASE
                WHEN desired_state='deleted' THEN 'deleted'
                WHEN NOT NEW.enabled THEN 'stopped'
                ELSE desired_state END,
            observed_state='pending',generation=generation+1,next_attempt_at=NOW(),updated_at=NOW()
            WHERE connection_id=NEW.id AND observed_state<>'deleted';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS vm2api_connection_changed_trigger ON vm2api_connections;
CREATE TRIGGER vm2api_connection_changed_trigger AFTER UPDATE ON vm2api_connections
FOR EACH ROW EXECUTE FUNCTION vm2api_connection_changed();
