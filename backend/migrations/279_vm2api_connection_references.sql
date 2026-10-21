-- JSON 中的连接引用也须与删除互斥，避免预校验后连接被删除、随后保存悬空 ID。
-- BEFORE 行触发器运行前已持有写表锁，再取连接 KEY SHARE，与删除的表锁顺序一致。
CREATE OR REPLACE FUNCTION enforce_vm2api_connection_reference() RETURNS TRIGGER AS $$
DECLARE
    connection_ref TEXT;
    previous_ref TEXT;
BEGIN
    IF TG_TABLE_NAME = 'accounts' THEN
        IF NEW.deleted_at IS NOT NULL THEN
            RETURN NEW;
        END IF;
        connection_ref := NULLIF(BTRIM(NEW.extra->>'vm2api_connection_id'), '');
        IF TG_OP = 'UPDATE' AND OLD.deleted_at IS NULL THEN
            previous_ref := NULLIF(BTRIM(OLD.extra->>'vm2api_connection_id'), '');
            IF connection_ref IS NOT DISTINCT FROM previous_ref THEN
                RETURN NEW;
            END IF;
        END IF;
    ELSE
        IF NEW.key <> 'account_import_settings' THEN
            RETURN NEW;
        END IF;
        connection_ref := NULLIF(BTRIM(NEW.value::jsonb->>'vm2api_connection_id'), '');
    END IF;
    IF connection_ref IS NULL THEN
        RETURN NEW;
    END IF;
    PERFORM id FROM vm2api_connections WHERE id = connection_ref FOR KEY SHARE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'VM connection does not exist: %', connection_ref
            USING ERRCODE = '23503', CONSTRAINT = 'vm2api_connection_json_reference';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS vm2api_account_reference_guard ON accounts;
CREATE TRIGGER vm2api_account_reference_guard
BEFORE INSERT OR UPDATE OF extra, deleted_at ON accounts
FOR EACH ROW EXECUTE FUNCTION enforce_vm2api_connection_reference();

DROP TRIGGER IF EXISTS vm2api_import_default_reference_guard ON settings;
CREATE TRIGGER vm2api_import_default_reference_guard
BEFORE INSERT OR UPDATE OF key, value ON settings
FOR EACH ROW EXECUTE FUNCTION enforce_vm2api_connection_reference();
