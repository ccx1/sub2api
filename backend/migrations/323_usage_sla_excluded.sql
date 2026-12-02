-- 已计量的输入超限保留费用与 Token，但不计入 SLA 成功请求；旧记录沿用原口径。
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS sla_excluded BOOLEAN NOT NULL DEFAULT FALSE;
