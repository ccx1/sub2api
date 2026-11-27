package repository

// 仅更新参与批量修改的Videos项，不把其它账号的独立能力列表重置为表单默认值。
func bulkVideoCapabilityCredentialsSQL(parameter string) string {
	patch := parameter + "::jsonb"
	return `jsonb_set(COALESCE(credentials,'{}'::jsonb),'{openai_capabilities}',
 CASE WHEN credentials->'openai_capabilities'='{}'::jsonb OR credentials->'openai_capabilities'='[]'::jsonb THEN
 '{"chat_completions":true,"embeddings":true}'::jsonb || (` + patch + `->'openai_capabilities')
 WHEN jsonb_typeof(credentials->'openai_capabilities')='array' THEN
 (SELECT COALESCE(jsonb_agg(value),'[]'::jsonb) FROM jsonb_array_elements(credentials->'openai_capabilities') WHERE value <> '"videos"'::jsonb)
 || CASE WHEN ` + patch + `->'openai_capabilities'->'videos'='true'::jsonb THEN '["videos"]'::jsonb ELSE '[]'::jsonb END
 WHEN jsonb_typeof(credentials->'openai_capabilities')='object' THEN (credentials->'openai_capabilities') || (` + patch + `->'openai_capabilities')
 ELSE '{"chat_completions":true,"embeddings":true}'::jsonb || (` + patch + `->'openai_capabilities') END)
 || (` + patch + `-'openai_capabilities')`
}
