-- 主组继续使用 api_keys.group_id，本表只保存附加组。
CREATE TABLE IF NOT EXISTS api_key_groups (
    api_key_id BIGINT NOT NULL REFERENCES api_keys(id) ON DELETE CASCADE,
    group_id BIGINT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    PRIMARY KEY (api_key_id, group_id)
);

CREATE INDEX IF NOT EXISTS idx_api_key_groups_group_id
    ON api_key_groups (group_id, api_key_id);

CREATE OR REPLACE FUNCTION enqueue_api_key_group_binding_invalidation()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE
    target_id BIGINT;
BEGIN
    IF TG_OP = 'DELETE' THEN
        target_id := OLD.api_key_id;
    ELSE
        target_id := NEW.api_key_id;
    END IF;
    PERFORM enqueue_auth_cache_invalidation(k.key)
    FROM api_keys k WHERE k.id = target_id AND k.deleted_at IS NULL;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_api_key_groups_auth_cache_invalidation
AFTER INSERT OR DELETE ON api_key_groups
FOR EACH ROW EXECUTE FUNCTION enqueue_api_key_group_binding_invalidation();

-- 不替换原有主组触发器，附加绑定也接入原持久化失效队列。
CREATE OR REPLACE FUNCTION enqueue_additional_group_auth_cache_invalidation()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    PERFORM enqueue_auth_cache_invalidation(k.key)
    FROM api_keys k JOIN api_key_groups b ON b.api_key_id = k.id
    WHERE b.group_id = OLD.id AND k.deleted_at IS NULL;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_groups_additional_auth_cache_invalidation
AFTER UPDATE OR DELETE ON groups
FOR EACH ROW EXECUTE FUNCTION enqueue_additional_group_auth_cache_invalidation();
