-- 独立于可清理的 usage_logs，保留分组滚动用量和最后有效使用时间。
CREATE TABLE IF NOT EXISTS group_usage_policy_events (
    usage_id BIGINT PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    group_id BIGINT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL,
    tokens BIGINT NOT NULL CHECK (tokens > 0)
);

CREATE INDEX IF NOT EXISTS idx_group_usage_policy_events_pair_created
    ON group_usage_policy_events(user_id, group_id, created_at);

CREATE TABLE IF NOT EXISTS group_usage_policy_activity (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    group_id BIGINT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    last_used_at TIMESTAMPTZ,
    restored_at TIMESTAMPTZ,
    assessment_days INTEGER CHECK (assessment_days BETWEEN 0 AND 3650),
    assessed_deadline TIMESTAMPTZ,
    assessment_passed BOOLEAN,
    pruned_at TIMESTAMPTZ,
    PRIMARY KEY (user_id, group_id)
);

CREATE OR REPLACE FUNCTION record_group_usage_policy_event()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    token_count BIGINT;
    previous_prune TIMESTAMPTZ;
    policy_config JSONB;
    effective_days INTEGER;
    grace_start TIMESTAMPTZ;
    user_override INTEGER;
    restored TIMESTAMPTZ;
    saved_deadline TIMESTAMPTZ;
    saved_passed BOOLEAN;
    current_deadline TIMESTAMPTZ;
    assessment_tokens NUMERIC;
BEGIN
    IF NEW.group_id IS NULL THEN
        RETURN NEW;
    END IF;
    -- 与该分组的规则发布串行；即使尚未启用也先加锁，避免首次启用漏记。
    PERFORM pg_advisory_xact_lock_shared(hashtextextended('group_usage_policy:' || NEW.group_id::text, 0));
    SELECT value::jsonb INTO policy_config FROM settings
    WHERE key = 'group_usage_policy:' || NEW.group_id::text
        AND value::jsonb -> 'enabled' = 'true'::jsonb;
    IF NOT FOUND THEN
        RETURN NEW;
    END IF;

    token_count := NEW.input_tokens::bigint + NEW.output_tokens::bigint
        + NEW.cache_creation_tokens::bigint + NEW.cache_read_tokens::bigint;
    IF token_count <= 0 THEN
        RETURN NEW;
    END IF;

    INSERT INTO group_usage_policy_events (usage_id, user_id, group_id, created_at, tokens)
    VALUES (NEW.id, NEW.user_id, NEW.group_id, NEW.created_at, token_count)
    ON CONFLICT (usage_id) DO NOTHING;
    IF NOT FOUND THEN
        RETURN NEW;
    END IF;

    INSERT INTO group_usage_policy_activity (user_id, group_id, last_used_at)
    VALUES (NEW.user_id, NEW.group_id, NEW.created_at)
    ON CONFLICT (user_id, group_id) DO UPDATE
    SET last_used_at = GREATEST(group_usage_policy_activity.last_used_at, EXCLUDED.last_used_at)
    RETURNING pruned_at, assessment_days, restored_at, assessed_deadline, assessment_passed
    INTO previous_prune, user_override, restored, saved_deadline, saved_passed;

    effective_days := COALESCE(user_override, (policy_config ->> 'assessment_days')::integer, 30);
    IF effective_days > 0 THEN
        SELECT GREATEST(created_at, (policy_config ->> 'enabled_at')::timestamptz, restored)
        INTO grace_start FROM users WHERE id = NEW.user_id;
        current_deadline := grace_start + effective_days * INTERVAL '24 hours';
        IF saved_deadline = current_deadline AND saved_passed = FALSE
            AND NEW.created_at >= current_deadline - COALESCE((policy_config ->> 'window_days')::integer, 30) * INTERVAL '24 hours'
            AND NEW.created_at < current_deadline THEN
            SELECT COALESCE(SUM(tokens), 0) INTO assessment_tokens FROM group_usage_policy_events
            WHERE user_id = NEW.user_id AND group_id = NEW.group_id
                AND created_at >= current_deadline - COALESCE((policy_config ->> 'window_days')::integer, 30) * INTERVAL '24 hours'
                AND created_at < current_deadline;
            IF assessment_tokens >= CEIL((policy_config ->> 'threshold_m')::numeric * 1000000) THEN
                UPDATE group_usage_policy_activity SET assessment_passed = TRUE
                WHERE user_id = NEW.user_id AND group_id = NEW.group_id;
                saved_passed := TRUE;
            END IF;
        END IF;
        -- 未作出当前轮考核结论前，保留其历史窗口，防止长时间未访问导致证据被清理。
        IF saved_deadline IS DISTINCT FROM current_deadline OR saved_passed IS DISTINCT FROM TRUE THEN
            RETURN NEW;
        END IF;
    END IF;

    -- 同一用户分组每天至多清理一次；活动行锁使并发请求不会重复启动清理。
    IF previous_prune IS NULL OR previous_prune < statement_timestamp() - INTERVAL '1 day' THEN
        DELETE FROM group_usage_policy_events
        WHERE user_id = NEW.user_id AND group_id = NEW.group_id
            AND created_at < statement_timestamp() - INTERVAL '365 days';
        UPDATE group_usage_policy_activity SET pruned_at = statement_timestamp()
        WHERE user_id = NEW.user_id AND group_id = NEW.group_id;
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS usage_logs_group_usage_policy_insert ON usage_logs;
CREATE TRIGGER usage_logs_group_usage_policy_insert
    AFTER INSERT ON usage_logs
    FOR EACH ROW EXECUTE FUNCTION record_group_usage_policy_event();
