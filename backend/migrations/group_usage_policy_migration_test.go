package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGroupUsagePolicyMigrationPreservesHistoryAndCountsPositiveTokens(t *testing.T) {
	content, err := FS.ReadFile("331_group_usage_policy.sql")
	require.NoError(t, err)
	sql := strings.Join(strings.Fields(string(content)), " ")
	require.Contains(t, sql, "usage_id BIGINT PRIMARY KEY")
	require.NotContains(t, sql, "REFERENCES usage_logs")
	require.Contains(t, sql, "REFERENCES users(id) ON DELETE CASCADE")
	require.Contains(t, sql, "REFERENCES groups(id) ON DELETE CASCADE")
	require.Contains(t, sql, "tokens BIGINT NOT NULL CHECK (tokens > 0)")
	require.Contains(t, sql, "ON group_usage_policy_events(user_id, group_id, created_at)")
	require.Contains(t, sql, "assessment_days INTEGER CHECK (assessment_days BETWEEN 0 AND 3650)")
	require.Contains(t, sql, "assessed_deadline TIMESTAMPTZ")
	require.Contains(t, sql, "assessment_passed BOOLEAN")
	require.Contains(t, sql, "PERFORM pg_advisory_xact_lock_shared(hashtextextended('group_usage_policy:' || NEW.group_id::text, 0))")
	require.NotContains(t, sql, "LOCK TABLE")
	require.Contains(t, sql, "value::jsonb -> 'enabled' = 'true'::jsonb")
	require.Contains(t, sql, "token_count := NEW.input_tokens::bigint + NEW.output_tokens::bigint + NEW.cache_creation_tokens::bigint + NEW.cache_read_tokens::bigint")
	require.Contains(t, sql, "IF token_count <= 0 THEN RETURN NEW;")
	require.Contains(t, sql, "ON CONFLICT (usage_id) DO NOTHING")
	require.Contains(t, sql, "SET last_used_at = GREATEST(group_usage_policy_activity.last_used_at, EXCLUDED.last_used_at)")
	require.NotContains(t, sql, "SET restored_at")
	require.Contains(t, sql, "previous_prune < statement_timestamp() - INTERVAL '1 day'")
	require.Contains(t, sql, "IF saved_deadline IS DISTINCT FROM current_deadline OR saved_passed IS DISTINCT FROM TRUE THEN RETURN NEW;")
	require.Contains(t, sql, "created_at < statement_timestamp() - INTERVAL '365 days'")
	require.Contains(t, sql, "UPDATE group_usage_policy_activity SET assessment_passed = TRUE")
	require.Contains(t, sql, "AFTER INSERT ON usage_logs FOR EACH ROW EXECUTE FUNCTION record_group_usage_policy_event()")
}
