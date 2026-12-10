-- 默认关闭，保持既有监控请求行为；仅支持的平台在探测时发送 SSE 请求。
ALTER TABLE channel_monitors
    ADD COLUMN IF NOT EXISTS stream BOOLEAN NOT NULL DEFAULT FALSE;

COMMENT ON COLUMN channel_monitors.stream IS
    'Probe request uses streaming SSE when the provider supports it';
