-- 仅保存明确的客户端边界证据；不从历史状态猜测，也不回填请求正文。
ALTER TABLE ops_error_logs ADD COLUMN IF NOT EXISTS report_metadata JSONB;
COMMENT ON COLUMN ops_error_logs.report_metadata IS
  'Allowlisted report evidence: wire_status, stream_error, code. NULL for legacy observations; no backfill from attempts.';
