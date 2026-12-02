-- 缺省提供方保持 vm2api，既有连接和账号绑定不变。
ALTER TABLE vm2api_connections
    ADD COLUMN IF NOT EXISTS provider TEXT NOT NULL DEFAULT 'vm2api'
    CHECK (provider IN ('vm2api', 'cps'));

-- 只保存外部账号/分组等资源标识；管理密钥和专属 Key 继续独立加密。
ALTER TABLE vm2api_account_bindings
    ADD COLUMN IF NOT EXISTS provider_state JSONB NOT NULL DEFAULT '{}'::jsonb;
