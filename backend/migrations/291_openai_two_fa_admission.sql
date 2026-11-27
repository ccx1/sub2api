-- 首次 2FA 准入沿用定时检测，但不与普通质量规则共用唯一槽位。
DROP INDEX IF EXISTS scheduled_test_quality_account_unique;
CREATE UNIQUE INDEX IF NOT EXISTS scheduled_test_quality_account_unique
ON scheduled_test_plans(account_id)
WHERE pelican_config->'quality' IS NOT NULL
AND COALESCE(pelican_config->'quality'->>'action','') <> 'openai_two_fa_admission';
CREATE UNIQUE INDEX IF NOT EXISTS scheduled_test_two_fa_admission_unique
ON scheduled_test_plans(account_id)
WHERE pelican_config->'quality'->>'action' = 'openai_two_fa_admission';
