-- MCP 同意快照使用 updated_at 作为修订号，仅安全状态转换推进此 fence。
-- 保持现有浏览器 JWT 指纹及已应用迁移不变。
CREATE OR REPLACE FUNCTION mcp_oauth_user_lifecycle_fence() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at := GREATEST(NEW.updated_at, clock_timestamp(), OLD.updated_at + INTERVAL '1 microsecond');

    -- 与授权创建使用同一用户行锁，直接 SQL 停用后再恢复也不能复活旧授权。
    IF (NEW.status IS DISTINCT FROM OLD.status AND NEW.status <> 'active')
       OR (NEW.deleted_at IS DISTINCT FROM OLD.deleted_at AND NEW.deleted_at IS NOT NULL)
       OR NEW.email IS DISTINCT FROM OLD.email
       OR NEW.password_hash IS DISTINCT FROM OLD.password_hash THEN
        UPDATE mcp_oauth_grants SET revoked_at=COALESCE(revoked_at,clock_timestamp())
        WHERE user_id=OLD.id AND revoked_at IS NULL;
    ELSIF NEW.role IS DISTINCT FROM OLD.role AND NEW.role <> 'admin' THEN
        UPDATE mcp_oauth_grants SET revoked_at=COALESCE(revoked_at,clock_timestamp())
        WHERE user_id=OLD.id AND scope='admin' AND revoked_at IS NULL;
    END IF;
    RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS mcp_oauth_user_lifecycle_fence ON users;
CREATE TRIGGER mcp_oauth_user_lifecycle_fence
BEFORE UPDATE OF status,role,email,password_hash,deleted_at ON users
FOR EACH ROW
WHEN (NEW.status IS DISTINCT FROM OLD.status
      OR NEW.role IS DISTINCT FROM OLD.role
      OR NEW.email IS DISTINCT FROM OLD.email
      OR NEW.password_hash IS DISTINCT FROM OLD.password_hash
      OR NEW.deleted_at IS DISTINCT FROM OLD.deleted_at)
EXECUTE FUNCTION mcp_oauth_user_lifecycle_fence();

-- 封闭已失去资格的授权，后续恢复用户状态不会恢复授权家族。
UPDATE mcp_oauth_grants g SET revoked_at=clock_timestamp()
FROM users u
WHERE g.user_id=u.id AND g.revoked_at IS NULL
  AND (u.status <> 'active' OR u.deleted_at IS NOT NULL
       OR (g.scope='admin' AND u.role <> 'admin'));
