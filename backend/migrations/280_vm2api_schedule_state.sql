-- VM 托管调度镜像跟随绑定状态。
-- accounts.extra.vm2api_state 是调度器唯一读取的 VM 就绪标记：只有核验通过才写 ready，
-- 账号或连接变化把绑定打回 pending 时，必须在同一事务里同步降级，否则调度器会继续选中未就绪的 VM。
-- 已切回本地的账号要等残留 VM 确认停止（stopped/deleted）后才允许本地执行。

-- 账号字段里会影响 VM 期望状态的部分；与 278 的触发器保持同一组字段。
CREATE OR REPLACE FUNCTION vm2api_account_watch_changed(o accounts, n accounts) RETURNS BOOLEAN AS $$
    SELECT o.status IS DISTINCT FROM n.status OR o.schedulable IS DISTINCT FROM n.schedulable
        OR o.deleted_at IS DISTINCT FROM n.deleted_at OR o.credentials IS DISTINCT FROM n.credentials
        OR (o.extra->'execution_mode') IS DISTINCT FROM (n.extra->'execution_mode')
        OR (o.extra->'vm2api_connection_id') IS DISTINCT FROM (n.extra->'vm2api_connection_id')
        OR (o.extra->'shared_pool_enabled') IS DISTINCT FROM (n.extra->'shared_pool_enabled')
        OR (o.extra->'shared_pool_admin_disabled') IS DISTINCT FROM (n.extra->'shared_pool_admin_disabled')
        OR (o.extra->'exclusive_mode') IS DISTINCT FROM (n.extra->'exclusive_mode')
        OR (o.extra->'exclusive_active') IS DISTINCT FROM (n.extra->'exclusive_active')
        OR (o.extra->'exclusive_expires_at') IS DISTINCT FROM (n.extra->'exclusive_expires_at')
$$ LANGUAGE sql IMMUTABLE;

CREATE OR REPLACE FUNCTION vm2api_account_desired_state(acc accounts, binding_connection TEXT) RETURNS TEXT AS $$
    SELECT CASE
        WHEN acc.deleted_at IS NOT NULL OR COALESCE(acc.extra->>'execution_mode','local')<>'vm2api'
             OR COALESCE(acc.extra->>'vm2api_connection_id','')<>binding_connection THEN 'deleted'
        WHEN acc.status<>'active' OR NOT acc.schedulable
             OR NOT COALESCE((SELECT enabled FROM vm2api_connections WHERE id=binding_connection),FALSE)
             OR acc.extra->'shared_pool_admin_disabled'='true'::jsonb THEN 'stopped'
        ELSE 'ready' END
$$ LANGUAGE sql STABLE;

-- 已在清理中的绑定（期望删除、仍期望删除）不再被账号编辑打回 pending：
-- 重新授权等编辑不会重启清理，也不会把已确认停止的 VM 再次挡住本地执行。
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
    IF vm2api_account_watch_changed(OLD, NEW) THEN
        UPDATE vm2api_account_bindings b SET
            desired_state=vm2api_account_desired_state(NEW,b.connection_id),
            observed_state='pending',generation=generation+1,next_attempt_at=NOW(),updated_at=NOW()
            WHERE b.account_id=NEW.id
              AND NOT (b.desired_state='deleted' AND vm2api_account_desired_state(NEW,b.connection_id)='deleted');
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- 与上面的绑定重置成对：同一行更新里把调度镜像降为 pending。
-- 退出 VM 模式且没有本地凭证时，凭证已交给 VM 无法取回，按 SetError 的约定标记为需要重新授权并关闭调度。
CREATE OR REPLACE FUNCTION vm2api_account_state_guard() RETURNS TRIGGER AS $$
DECLARE
    binding_desired TEXT;
    binding_connection TEXT;
BEGIN
    IF current_setting('sub2api.vm2api_worker_update',TRUE)='true' OR NOT vm2api_account_watch_changed(OLD, NEW) THEN
        RETURN NEW;
    END IF;
    SELECT desired_state,connection_id INTO binding_desired,binding_connection
        FROM vm2api_account_bindings WHERE account_id=NEW.id;
    IF NOT FOUND OR (binding_desired='deleted' AND vm2api_account_desired_state(NEW,binding_connection)='deleted') THEN
        RETURN NEW;
    END IF;
    NEW.extra := COALESCE(NEW.extra,'{}'::jsonb)||jsonb_build_object('vm2api_state','pending');
    IF COALESCE(OLD.extra->>'execution_mode','local')='vm2api'
       AND COALESCE(NEW.extra->>'execution_mode','local')<>'vm2api'
       AND NEW.deleted_at IS NULL AND NEW.status='active'
       AND COALESCE(NULLIF(BTRIM(NEW.credentials->>'access_token'),''),NULLIF(BTRIM(NEW.credentials->>'refresh_token'),''),
                    NULLIF(BTRIM(NEW.credentials->>'api_key'),''),NULLIF(BTRIM(NEW.credentials->>'session_key'),''),
                    NULLIF(BTRIM(NEW.credentials->>'sessionKey'),'')) IS NULL THEN
        NEW.status := 'error';
        NEW.schedulable := FALSE;
        NEW.error_message := '已切回本地执行：OAuth 凭证留在 VM 中无法取回，请重新授权后再开启调度（VM 确认停止前不会调度）';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS vm2api_account_state_guard_trigger ON accounts;
CREATE TRIGGER vm2api_account_state_guard_trigger
BEFORE UPDATE OF status, schedulable, deleted_at, credentials, extra ON accounts
FOR EACH ROW EXECUTE FUNCTION vm2api_account_state_guard();

-- 连接启停：先降级 VM 模式账号的调度镜像并通知调度器，再重置绑定。
-- 连接行已被本语句锁住，而 worker 路径是先锁账号再读连接；这里用 SKIP LOCKED 避免反向等待造成死锁，
-- 被跳过的账号会在 worker 本轮 FinishWork 时按绑定状态降级。已确认停止、只差删除的清理绑定保留 stopped。
CREATE OR REPLACE FUNCTION vm2api_connection_changed() RETURNS TRIGGER AS $$
BEGIN
    IF OLD.enabled IS DISTINCT FROM NEW.enabled THEN
        WITH targets AS (
            SELECT a.id FROM accounts a
            JOIN vm2api_account_bindings b ON b.account_id=a.id
            WHERE b.connection_id=NEW.id AND b.desired_state<>'deleted' AND b.observed_state<>'deleted'
              AND a.deleted_at IS NULL AND COALESCE(a.extra->>'vm2api_state','')<>'pending'
            FOR UPDATE OF a SKIP LOCKED
        ), demoted AS (
            UPDATE accounts a SET extra=COALESCE(a.extra,'{}'::jsonb)||jsonb_build_object('vm2api_state','pending'),updated_at=NOW()
            FROM targets t WHERE a.id=t.id
            RETURNING a.id)
        INSERT INTO scheduler_outbox(event_type,account_id) SELECT 'account_changed',id FROM demoted;
        UPDATE vm2api_account_bindings SET
            desired_state=CASE
                WHEN desired_state='deleted' THEN 'deleted'
                WHEN NOT NEW.enabled THEN 'stopped'
                ELSE desired_state END,
            observed_state=CASE WHEN desired_state='deleted' AND observed_state='stopped' THEN 'stopped' ELSE 'pending' END,
            generation=generation+1,next_attempt_at=NOW(),updated_at=NOW()
            WHERE connection_id=NEW.id AND observed_state<>'deleted';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- 以绑定为准重建现有镜像：只有期望与实际都 ready、连接启用且仍是 VM 模式才保留 ready。
WITH expected AS (
    SELECT a.id,
        CASE WHEN b.desired_state='ready' AND b.observed_state='ready' AND c.enabled
                  AND COALESCE(a.extra->>'execution_mode','local')='vm2api' THEN 'ready'
             WHEN b.observed_state='ready' THEN 'pending'
             ELSE b.observed_state END AS state
    FROM accounts a
    JOIN vm2api_account_bindings b ON b.account_id=a.id
    JOIN vm2api_connections c ON c.id=b.connection_id
    WHERE a.deleted_at IS NULL
), repaired AS (
    UPDATE accounts a SET extra=COALESCE(a.extra,'{}'::jsonb)||jsonb_build_object('vm2api_state',e.state),updated_at=NOW()
    FROM expected e
    WHERE a.id=e.id AND COALESCE(a.extra->>'vm2api_state','')<>e.state
    RETURNING a.id
), orphaned AS (
    UPDATE accounts a SET extra=a.extra-'vm2api_state',updated_at=NOW()
    WHERE a.deleted_at IS NULL AND a.extra->'vm2api_state' IS NOT NULL
      AND NOT EXISTS (SELECT 1 FROM vm2api_account_bindings b WHERE b.account_id=a.id)
    RETURNING a.id
)
INSERT INTO scheduler_outbox(event_type,account_id)
SELECT 'account_changed',id FROM repaired
UNION ALL
SELECT 'account_changed',id FROM orphaned;
