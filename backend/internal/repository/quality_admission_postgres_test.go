//go:build unit

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

type admissionPGFixture struct {
	db     *sql.DB
	repo   *qualityAdmissionRepository
	policy *service.QualityAdmissionPolicy
}

func newAdmissionPGFixture(t *testing.T) *admissionPGFixture {
	f := newAdmissionPGDatabase(t)
	f.migrate(t, "266_quality_admission_rules.sql")
	f.migrate(t, "267_quality_admission_continuous.sql")
	policy := service.DefaultQualityAdmissionPolicy()
	policy.Enabled, policy.TargetGroupID, policy.ModelID = true, 2, "gpt-5.5"
	policy.SourceGroupID, policy.FailureMode, policy.Name = 1, "original", "测试规则"
	policy.RequiredPasses, policy.MaxAttempts, policy.MaxMembers = 2, 5, 2
	var err error
	f.policy, err = f.repo.SavePolicy(context.Background(), &policy)
	require.NoError(t, err)
	return f
}

func newAdmissionPGDatabase(t *testing.T) *admissionPGFixture {
	t.Helper()
	dsn := os.Getenv("QUALITY_ADMISSION_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("QUALITY_ADMISSION_TEST_POSTGRES_URL is not set; isolated PostgreSQL required")
	}
	parsed, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", parsed.Hostname())
	require.Equal(t, "/codex_quality_admission_test", parsed.Path)
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	require.NoError(t, admin.PingContext(context.Background()))
	schema := fmt.Sprintf("admission_%d", admissionSchemaSequence.Add(1))
	_, err = admin.Exec(`CREATE SCHEMA ` + pq.QuoteIdentifier(schema))
	require.NoError(t, err)
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	db, err := sql.Open("postgres", parsed.String())
	require.NoError(t, err)
	t.Cleanup(func() {
		db.Close()
		_, cleanupErr := admin.Exec(`DROP SCHEMA ` + pq.QuoteIdentifier(schema) + ` CASCADE`)
		require.NoError(t, cleanupErr)
		admin.Close()
	})
	_, err = db.Exec(admissionFixtureDDL)
	require.NoError(t, err)
	f := &admissionPGFixture{db: db, repo: NewQualityAdmissionRepository(db).(*qualityAdmissionRepository)}
	f.migrate(t, "265_quality_admission.sql")
	return f
}

func (f *admissionPGFixture) migrate(t *testing.T, name string) {
	t.Helper()
	migration, err := os.ReadFile(filepath.Join("..", "..", "migrations", name))
	require.NoError(t, err)
	f.exec(t, string(migration))
}

const admissionFixtureDDL = `
CREATE TABLE users (id BIGINT PRIMARY KEY,status TEXT NOT NULL DEFAULT 'active',deleted_at TIMESTAMPTZ);
INSERT INTO users(id) VALUES(1);
CREATE TABLE shared_pool_settings(id INTEGER PRIMARY KEY,default_group_ids JSONB NOT NULL DEFAULT '{"openai":[3]}',
 subscription_group_ids JSONB NOT NULL DEFAULT '{"openai":{"pro":[2,3]}}');
INSERT INTO shared_pool_settings(id) VALUES(1);
CREATE TABLE accounts (
 id BIGSERIAL PRIMARY KEY,name TEXT NOT NULL DEFAULT 'fixture',platform TEXT NOT NULL DEFAULT 'openai',type TEXT NOT NULL DEFAULT 'oauth',
 status TEXT NOT NULL DEFAULT 'active',schedulable BOOLEAN NOT NULL DEFAULT TRUE,priority INTEGER NOT NULL DEFAULT 50,
 credentials JSONB NOT NULL DEFAULT '{"access_token":"fixture-only","plan_type":"pro"}',extra JSONB NOT NULL DEFAULT '{}',parent_account_id BIGINT,
 expires_at TIMESTAMPTZ,auto_pause_on_expired BOOLEAN NOT NULL DEFAULT TRUE,rate_limit_reset_at TIMESTAMPTZ,
 overload_until TIMESTAMPTZ,temp_unschedulable_until TIMESTAMPTZ,deleted_at TIMESTAMPTZ,created_at TIMESTAMPTZ NOT NULL DEFAULT NOW());
CREATE TABLE groups (
 id BIGINT PRIMARY KEY,platform TEXT NOT NULL DEFAULT 'openai',status TEXT NOT NULL DEFAULT 'active',subscription_type TEXT NOT NULL DEFAULT 'standard',
 is_exclusive BOOLEAN NOT NULL DEFAULT FALSE,is_shared_pool BOOLEAN NOT NULL DEFAULT FALSE,require_oauth_only BOOLEAN NOT NULL DEFAULT FALSE,
 require_privacy_set BOOLEAN NOT NULL DEFAULT FALSE,model_allowlist JSONB NOT NULL DEFAULT '{}',deleted_at TIMESTAMPTZ,exclusive_owner_user_id BIGINT);
INSERT INTO groups(id) VALUES(1),(2),(3);
CREATE TABLE account_groups (
 account_id BIGINT NOT NULL REFERENCES accounts(id),group_id BIGINT NOT NULL REFERENCES groups(id),priority INTEGER NOT NULL DEFAULT 50,
 allowed_models JSONB,created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),PRIMARY KEY(account_id,group_id));
CREATE TABLE shared_pool_accounts (
 account_id BIGINT PRIMARY KEY REFERENCES accounts(id),owner_user_id BIGINT NOT NULL DEFAULT 1,
 enabled BOOLEAN NOT NULL DEFAULT TRUE,admin_disabled BOOLEAN NOT NULL DEFAULT FALSE,assigned BOOLEAN NOT NULL DEFAULT TRUE,
 exclusive_mode BOOLEAN NOT NULL DEFAULT FALSE,upstream_identity TEXT,upstream_identity_source TEXT,
 updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW());
CREATE TABLE exclusive_account_grants(account_id BIGINT PRIMARY KEY,owner_user_id BIGINT NOT NULL,group_id BIGINT NOT NULL,
 upstream_identity TEXT NOT NULL,expires_at TIMESTAMPTZ NOT NULL,revoked_at TIMESTAMPTZ,finalized_at TIMESTAMPTZ);
CREATE TABLE exclusive_hosting_settings(id SMALLINT PRIMARY KEY,config JSONB NOT NULL);
INSERT INTO exclusive_hosting_settings(id,config) VALUES(1,'{"enabled":true,"quality_rule_ids":{}}');
CREATE TABLE scheduler_outbox (
 id BIGSERIAL PRIMARY KEY,event_type TEXT NOT NULL,account_id BIGINT,group_id BIGINT,payload JSONB,dedup_key TEXT);
CREATE UNIQUE INDEX admission_outbox_dedup ON scheduler_outbox(dedup_key) WHERE dedup_key IS NOT NULL;`

func (f *admissionPGFixture) account(t *testing.T) int64 {
	t.Helper()
	var id int64
	require.NoError(t, f.db.QueryRow(`INSERT INTO accounts DEFAULT VALUES RETURNING id`).Scan(&id))
	_, err := f.db.Exec(`INSERT INTO account_groups(account_id,group_id,priority,allowed_models,created_at)
		VALUES($1,1,37,'["gpt-5.5"]','2026-01-01T00:00:00Z')`, id)
	require.NoError(t, err)
	return id
}

func (f *admissionPGFixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	_, err := f.db.Exec(query, args...)
	require.NoError(t, err)
}

func (f *admissionPGFixture) save(t *testing.T, change func(*service.QualityAdmissionPolicy)) {
	t.Helper()
	next := *f.policy
	change(&next)
	var err error
	f.policy, err = f.repo.SavePolicy(context.Background(), &next)
	require.NoError(t, err)
}

func (f *admissionPGFixture) candidate(t *testing.T, id int64) *admissionCandidate {
	t.Helper()
	items, err := admissionCandidates(context.Background(), f.db, `WHERE account_id=$1`, id)
	require.NoError(t, err)
	require.Len(t, items, 1)
	return items[0]
}

func (f *admissionPGFixture) claim(t *testing.T) *service.QualityAdmissionClaim {
	t.Helper()
	f.exec(t, `UPDATE quality_admission_candidates SET next_check_at=NOW() WHERE status IN ('pending','ineligible')`)
	claim, err := f.repo.Claim(context.Background())
	require.NoError(t, err)
	require.NotNil(t, claim)
	return claim
}

func (f *admissionPGFixture) qualify(t *testing.T, id int64) {
	t.Helper()
	require.NoError(t, f.repo.Reconcile(context.Background()))
	for n := 0; n < f.policy.RequiredPasses; n++ {
		claim := f.claim(t)
		require.Equal(t, id, claim.AccountID)
		require.NoError(t, f.repo.Complete(context.Background(), claim, &service.QualityAdmissionResult{Verdict: "correct"}))
	}
	require.Equal(t, "standby", f.candidate(t, id).Status)
}

func (f *admissionPGFixture) groupIDs(t *testing.T, id int64) []int64 {
	t.Helper()
	var ids pq.Int64Array
	require.NoError(t, f.db.QueryRow(`SELECT COALESCE(array_agg(group_id ORDER BY group_id),'{}') FROM account_groups WHERE account_id=$1`, id).Scan(&ids))
	return []int64(ids)
}
