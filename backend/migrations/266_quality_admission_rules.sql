-- 保留原规则、分组所有权与审计；旧策略停用，补齐待选组后才能恢复。
CREATE TABLE IF NOT EXISTS quality_admission_rules (
    id BIGSERIAL PRIMARY KEY,
    config JSONB NOT NULL DEFAULT '{}'::jsonb,
    deleted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
INSERT INTO quality_admission_rules(id,config)
SELECT 1,config || jsonb_build_object('id',1,'name','原自动筛选规则','enabled',false,
    'source_group_id',0,'failure_mode','original','failure_group_id',0,
    'precheck_enabled',false,'match_group_ids','[]'::jsonb)
FROM quality_admission_policy WHERE id=1
ON CONFLICT(id) DO NOTHING;
SELECT setval(pg_get_serial_sequence('quality_admission_rules','id'),
    GREATEST((SELECT COALESCE(MAX(id),1) FROM quality_admission_rules),1));
ALTER TABLE quality_admission_candidates ADD COLUMN IF NOT EXISTS rule_id BIGINT NOT NULL DEFAULT 1
    REFERENCES quality_admission_rules(id);
CREATE INDEX IF NOT EXISTS quality_admission_candidates_rule_status_idx
    ON quality_admission_candidates(rule_id,status,next_check_at,account_id);
