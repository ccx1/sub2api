//go:build unit

package repository

import (
	"context"
	"fmt"
	"sync"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type exclusivePGFixture struct {
	*admissionPGFixture
	exclusive *exclusiveHostingRepository
}

func newExclusivePG(t *testing.T) *exclusivePGFixture {
	f := newAdmissionPGDatabase(t)
	f.migrate(t, "266_quality_admission_rules.sql")
	f.migrate(t, "267_quality_admission_continuous.sql")
	f.exec(t, `DROP TABLE IF EXISTS exclusive_account_grants; DROP TABLE IF EXISTS exclusive_hosting_settings;
 ALTER TABLE accounts ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(); ALTER TABLE accounts ADD COLUMN proxy_id BIGINT;
 ALTER TABLE groups ADD COLUMN name TEXT NOT NULL DEFAULT ''; ALTER TABLE groups ADD COLUMN rate_multiplier NUMERIC NOT NULL DEFAULT 1;
 ALTER TABLE groups ADD COLUMN created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(); ALTER TABLE groups ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();
 ALTER TABLE groups ADD COLUMN supported_model_scopes JSONB NOT NULL DEFAULT '[]'; ALTER TABLE groups ALTER COLUMN supported_model_scopes DROP DEFAULT;
 ALTER TABLE groups ADD COLUMN messages_dispatch_model_config JSONB NOT NULL DEFAULT '{}'; ALTER TABLE groups ALTER COLUMN messages_dispatch_model_config DROP DEFAULT;
 ALTER TABLE groups ADD COLUMN codex_models_manifest_config JSONB NOT NULL DEFAULT '{}'; ALTER TABLE groups ALTER COLUMN codex_models_manifest_config DROP DEFAULT;
 ALTER TABLE groups ADD COLUMN reasoning_effort_mappings JSONB NOT NULL DEFAULT '[]'; ALTER TABLE groups ALTER COLUMN reasoning_effort_mappings DROP DEFAULT;
 CREATE SEQUENCE exclusive_group_test_seq START 100; ALTER TABLE groups ALTER COLUMN id SET DEFAULT nextval('exclusive_group_test_seq');
 CREATE TABLE redeem_codes(id BIGSERIAL PRIMARY KEY,code TEXT NOT NULL UNIQUE,type TEXT NOT NULL,value NUMERIC NOT NULL DEFAULT 0,status TEXT NOT NULL DEFAULT 'unused',notes TEXT,validity_days INTEGER NOT NULL DEFAULT 30,expires_at TIMESTAMPTZ,created_at TIMESTAMPTZ NOT NULL DEFAULT NOW());
 CREATE TABLE user_allowed_groups(user_id BIGINT REFERENCES users(id),group_id BIGINT REFERENCES groups(id),created_at TIMESTAMPTZ NOT NULL,PRIMARY KEY(user_id,group_id));
 CREATE TABLE shared_pool_proxies(proxy_id BIGINT PRIMARY KEY,owner_user_id BIGINT NOT NULL);
 INSERT INTO users(id) VALUES(2);`)
	f.migrate(t, "268_exclusive_hosting.sql")
	r := NewExclusiveHostingRepository(f.db).(*exclusiveHostingRepository)
	require.NoError(t, r.SaveSettings(context.Background(), service.ExclusiveHostingSettings{Enabled: true}))
	return &exclusivePGFixture{admissionPGFixture: f, exclusive: r}
}
func (f *exclusivePGFixture) shared(t *testing.T, owner int64, identity string) int64 {
	id := f.account(t)
	f.exec(t, `UPDATE accounts SET credentials=jsonb_build_object('chatgpt_account_id',$2::text,'chatgpt_user_id','fixture-user','plan_type','pro','access_token','fixture-only'),extra='{"shared_pool_enabled":false,"shared_pool_dispatch_consent":false,"exclusive_mode":true}' WHERE id=$1`, id, identity)
	f.exec(t, `INSERT INTO shared_pool_accounts(account_id,owner_user_id,enabled,exclusive_mode) VALUES($1,$2,FALSE,TRUE)`, id, owner)
	return id
}
func (f *exclusivePGFixture) code(t *testing.T, count int) service.ExclusiveCode {
	items, err := f.exclusive.GenerateCodes(context.Background(), 1, service.ExclusiveGenerateInput{Count: 1, Platform: service.PlatformOpenAI, MaxActivations: count, ValidityDays: 30, WithProxy: true, Tiers: []string{}})
	require.NoError(t, err)
	require.Len(t, items, 1)
	return items[0]
}
func (f *exclusivePGFixture) activate(t *testing.T, code service.ExclusiveCode, id int64, key string) *service.ExclusiveActivationResult {
	result, err := f.exclusive.Activate(context.Background(), service.ExclusiveActivationInput{UserID: 1, AccountID: id, Code: code.Code, IdempotencyKey: key})
	require.NoError(t, err)
	require.True(t, result.Exclusive.Active)
	return result
}
func TestExclusivePostgresActivationRevokeLifecycle(t *testing.T) {
	f := newExclusivePG(t)
	ctx := context.Background()
	a, b := f.shared(t, 1, "a"), f.shared(t, 1, "b")
	code := f.code(t, 3)
	first := f.activate(t, code, a, "first")
	retry := f.activate(t, code, a, "first")
	require.Equal(t, first.Activation.ID, retry.Activation.ID)
	_, err := f.exclusive.Activate(ctx, service.ExclusiveActivationInput{UserID: 1, AccountID: a, Code: code.Code, IdempotencyKey: "another"})
	require.Equal(t, "EXCLUSIVE_ALREADY_ACTIVE", infraerrors.Reason(err))
	second := f.activate(t, code, b, "second")
	require.True(t, first.Activation.ExpiresAt.Equal(second.Activation.ExpiresAt))
	require.Equal(t, first.Exclusive.GroupID, second.Exclusive.GroupID)
	require.False(t, first.Exclusive.BorrowReady)
	require.Equal(t, "unconfigured", first.Exclusive.QualityStatus)
	_, err = f.exclusive.PreviewCode(ctx, 2, code.Code)
	require.Equal(t, "EXCLUSIVE_CODE_BOUND", infraerrors.Reason(err))
	require.Error(t, f.exclusive.SetMode(ctx, 1, a, false))
	require.NoError(t, f.exclusive.Revoke(ctx, 1, first.Activation.ID, "误激活"))
	preview, err := f.exclusive.PreviewCode(ctx, 1, code.Code)
	require.NoError(t, err)
	require.Equal(t, 2, preview.UsedActivations)
	third := f.activate(t, code, a, "third")
	require.True(t, first.Activation.ExpiresAt.Equal(third.Activation.ExpiresAt))
	preview, err = f.exclusive.PreviewCode(ctx, 1, code.Code)
	require.NoError(t, err)
	require.Equal(t, "used", preview.Status)
	events, err := f.exclusive.ListActivations(ctx, code.ID, 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(3), events.Total)
	require.Equal(t, "revoked", events.Items[2].Status)
}
func TestExclusivePostgresActivationRollback(t *testing.T) {
	f := newExclusivePG(t)
	ctx := context.Background()
	id := f.shared(t, 1, "rollback")
	code := f.code(t, 2)
	f.exec(t, `CREATE FUNCTION fail_exclusive_outbox() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'fixture outbox failure'; END $$;
 CREATE TRIGGER fail_exclusive_outbox BEFORE INSERT ON scheduler_outbox FOR EACH ROW EXECUTE FUNCTION fail_exclusive_outbox();`)
	_, err := f.exclusive.Activate(ctx, service.ExclusiveActivationInput{UserID: 1, AccountID: id, Code: code.Code, IdempotencyKey: "rollback"})
	require.ErrorContains(t, err, "fixture outbox failure")
	preview, err := f.exclusive.PreviewCode(ctx, 1, code.Code)
	require.NoError(t, err)
	require.Zero(t, preview.UsedActivations)
	require.Nil(t, preview.ServiceStartedAt)
	var count int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM exclusive_account_grants`).Scan(&count))
	require.Zero(t, count)
	f.exec(t, `DROP TRIGGER fail_exclusive_outbox ON scheduler_outbox`)
	f.activate(t, code, id, "rollback")
}
func TestExclusivePostgresLastActivationConcurrent(t *testing.T) {
	f := newExclusivePG(t)
	code := f.code(t, 1)
	ids := []int64{f.shared(t, 1, "race-a"), f.shared(t, 1, "race-b")}
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			_, err := f.exclusive.Activate(context.Background(), service.ExclusiveActivationInput{UserID: 1, AccountID: id, Code: code.Code, IdempotencyKey: fmt.Sprint(id)})
			results <- err
		}(id)
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		} else {
			require.Equal(t, "EXCLUSIVE_CODE_USED", infraerrors.Reason(err))
		}
	}
	require.Equal(t, 1, success)
}
