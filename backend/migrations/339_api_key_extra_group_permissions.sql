-- 补充附加组权限/用户倍率变更的持久缓存失效，保留已有主组触发器。
CREATE OR REPLACE FUNCTION enqueue_extra_group_user_auth_invalidation(target_user BIGINT, target_group BIGINT)
RETURNS VOID LANGUAGE plpgsql AS $$
BEGIN
    PERFORM enqueue_auth_cache_invalidation(k.key)
    FROM api_keys k JOIN api_key_groups b ON b.api_key_id = k.id
    WHERE k.user_id = target_user AND b.group_id = target_group
      AND k.deleted_at IS NULL AND k.key <> '';
END;
$$;

CREATE OR REPLACE FUNCTION enqueue_allowed_extra_group_auth_invalidation()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.user_id IS NOT DISTINCT FROM NEW.user_id
       AND OLD.group_id IS NOT DISTINCT FROM NEW.group_id THEN
        RETURN NEW;
    END IF;
    IF TG_OP <> 'INSERT' THEN
        PERFORM enqueue_extra_group_user_auth_invalidation(OLD.user_id, OLD.group_id);
    END IF;
    IF TG_OP <> 'DELETE' THEN
        PERFORM enqueue_extra_group_user_auth_invalidation(NEW.user_id, NEW.group_id);
        RETURN NEW;
    END IF;
    RETURN OLD;
END;
$$;

CREATE TRIGGER trg_user_allowed_extra_groups_auth_invalidation
AFTER INSERT OR UPDATE OR DELETE ON user_allowed_groups
FOR EACH ROW EXECUTE FUNCTION enqueue_allowed_extra_group_auth_invalidation();

CREATE OR REPLACE FUNCTION enqueue_user_extra_group_rate_auth_invalidation()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.user_id IS NOT DISTINCT FROM NEW.user_id
       AND OLD.group_id IS NOT DISTINCT FROM NEW.group_id
       AND OLD.rate_multiplier IS NOT DISTINCT FROM NEW.rate_multiplier
       AND OLD.rpm_override IS NOT DISTINCT FROM NEW.rpm_override
       AND OLD.denied_models IS NOT DISTINCT FROM NEW.denied_models THEN
        RETURN NEW;
    END IF;
    IF TG_OP = 'DELETE' OR (TG_OP = 'UPDATE' AND
       (OLD.user_id IS DISTINCT FROM NEW.user_id OR OLD.group_id IS DISTINCT FROM NEW.group_id)) THEN
        PERFORM enqueue_extra_group_user_auth_invalidation(OLD.user_id, OLD.group_id);
    END IF;
    IF TG_OP <> 'DELETE' THEN
        PERFORM enqueue_extra_group_user_auth_invalidation(NEW.user_id, NEW.group_id);
        RETURN NEW;
    END IF;
    RETURN OLD;
END;
$$;

CREATE TRIGGER trg_user_extra_group_rates_auth_invalidation
AFTER INSERT OR UPDATE OR DELETE ON user_group_rate_multipliers
FOR EACH ROW EXECUTE FUNCTION enqueue_user_extra_group_rate_auth_invalidation();
