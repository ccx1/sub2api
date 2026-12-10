//go:build integration

package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type sharedSchedulingPGDefaults struct{}

func (sharedSchedulingPGDefaults) GetAccountImportSettings(context.Context) (*service.AccountImportSettings, error) {
	settings := service.DefaultAccountImportSettings()
	settings.Enabled, settings.ProtectionEnabled, settings.CodexTicketEnabled = true, false, false
	settings.Credentials = map[string]any{sharedImportSchedulingThresholdKey: 80}
	settings.Extra = map[string]any{service.OpenAIChatSessionIDExtraKey: true}
	return &settings, nil
}

func sharedSchedulingPGDatabase(t *testing.T) (*ent.Client, *sql.DB) {
	t.Helper()
	dsn := os.Getenv("SUB2API_SHARED_POOL_TEST_DSN")
	if dsn == "" {
		dsn = os.Getenv("SUB2API_OFFICIAL_TEST_DSN")
	}
	if dsn == "" {
		t.Skip("dedicated PostgreSQL fixture database is not configured")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	// 只允许本任务启动的隔离集群，避免误连业务数据。
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "55452", u.Port())
	require.Equal(t, "/sub2api_official_20261202", u.Path)
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, repository.ApplyMigrations(t.Context(), db))
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	return client, db
}

func TestSharedImportSchedulingAndSessionPostgresCreateUpdateAndIsolation(t *testing.T) {
	client, db := sharedSchedulingPGDatabase(t)
	ctx := t.Context()
	owner, err := client.User.Create().SetEmail(uuid.NewString() + "@example.test").SetPasswordHash("fixture-only").Save(ctx)
	require.NoError(t, err)
	group, err := client.Group.Create().SetName(uuid.NewString()).SetPlatform(service.PlatformOpenAI).SetIsSharedPool(true).Save(ctx)
	require.NoError(t, err)
	realRepo := repository.NewSharedPoolRepository(client, db, nil)
	repo := &sharedModelPGRepo{SharedPoolRepository: realRepo, groupID: group.ID}
	accounts := repository.NewAccountRepository(client, db, nil)
	pool := service.NewSharedPoolService(repo, accounts, repository.NewGroupRepository(client, db), sharedModelPGAdmin{}, nil,
		repository.NewSharedPoolEarningsRepository(db), nil)
	h := NewSharedPoolHandler(pool, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	h.importSettings = sharedSchedulingPGDefaults{}
	for _, tc := range []struct {
		name, choice, want         string
		fileValue                  any
		fileConfigured             bool
		fileSession, choiceSession *bool
		wantSession                bool
	}{
		{name: "global", want: `80`, wantSession: true},
		{name: "choice", choice: `90`, want: `90`, choiceSession: new(false)},
		{name: "file_null_false", choice: `90`, fileConfigured: true, want: `null`, fileSession: new(false), choiceSession: new(true)},
		{name: "file_sentinel_true", choice: `90`, fileConfigured: true, fileValue: 100, want: `100`, fileSession: new(true), choiceSession: new(false), wantSession: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			credentials := map[string]any{"api_key": "fixture-key-" + uuid.NewString()}
			if tc.fileConfigured {
				credentials[sharedImportSchedulingThresholdKey] = tc.fileValue
			}
			extra := map[string]any{service.SharedPoolOwnerKey: owner.ID + 1}
			if tc.fileSession != nil {
				extra[service.OpenAIChatSessionIDExtraKey] = *tc.fileSession
			}
			item := map[string]any{"name": "scheduling-" + uuid.NewString(), "platform": "openai", "type": "apikey", "credentials": credentials, "extra": extra}
			body, err := json.Marshal(map[string]any{"type": "sub2api-data", "version": 1, "accounts": []any{item}})
			require.NoError(t, err)
			req := sharedImportRequest{Sources: []sharedImportSource{{Content: string(body)}}, Defaults: sharedImportDefaults{
				Concurrency: 2, Enabled: true, DispatchConsent: true, AccountSchedulingThreshold: json.RawMessage(tc.choice), OpenAIChatSessionID: tc.choiceSession}}
			status, result := sharedModelPGImport(t, h, owner.ID, req)
			require.Equal(t, http.StatusOK, status)
			require.Equal(t, 1, result.Created, result.Items)
			id := result.Items[0].AccountID
			saved, err := accounts.GetByID(ctx, id)
			require.NoError(t, err)
			stored, err := json.Marshal(saved.Credentials[sharedImportSchedulingThresholdKey])
			require.NoError(t, err)
			require.JSONEq(t, tc.want, string(stored))
			require.Equal(t, tc.wantSession, saved.Extra[service.OpenAIChatSessionIDExtraKey])
			view, err := pool.Get(ctx, owner.ID, id)
			require.NoError(t, err)
			require.Equal(t, tc.wantSession, *view.OpenAIChatSessionID)
			sharedModelPGAssertRows(t, db, id, owner.ID, group.ID, true)
			assertSharedSchedulingPGUpdates(t, pool, accounts, saved, owner.ID)
		})
	}
	// 实际accounts INSERT之后让归属外键写入失败，四条链路必须一起回滚。
	repo.failOwner = true
	_, err = pool.Create(ctx, owner.ID, service.SharedPoolAccountInput{Name: "rollback-" + uuid.NewString(), Platform: service.PlatformOpenAI,
		Type: service.AccountTypeAPIKey, Concurrency: 2, Enabled: true, DispatchConsent: true, Credentials: map[string]any{"api_key": "fixture-rollback-" + uuid.NewString()},
		AccountSchedulingThreshold: json.RawMessage(`100`), OpenAIChatSessionID: new(false)})
	require.Error(t, err)
	require.Positive(t, repo.attemptedID.Load())
	sharedModelPGAssertRows(t, db, repo.attemptedID.Load(), owner.ID, group.ID, false)
}

func assertSharedSchedulingPGUpdates(t *testing.T, pool *service.SharedPoolService, accounts service.AccountRepository, saved *service.Account, owner int64) {
	t.Helper()
	ctx, id := t.Context(), saved.ID
	input := service.SharedPoolAccountInput{Name: saved.Name, Platform: saved.Platform, Type: saved.Type, Concurrency: saved.Concurrency,
		Enabled: true, DispatchConsent: true, AccountSchedulingThreshold: json.RawMessage(`100`), OpenAIChatSessionID: new(false)}
	view, err := pool.Update(ctx, owner, id, input)
	require.NoError(t, err)
	require.Equal(t, 100, *view.AccountSchedulingThreshold)
	require.False(t, *view.OpenAIChatSessionID)
	updated, err := accounts.GetByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, saved.Credentials["_token_version"], updated.Credentials["_token_version"], "调度阈值修改不属于重授权")
	decision := service.EvaluateAccountSchedulingThreshold(updated, map[string]int{service.PlatformOpenAI: 50}, time.Now())
	require.Equal(t, 100, decision.ThresholdPercent)
	input.AccountSchedulingThreshold = json.RawMessage(`null`)
	view, err = pool.Update(ctx, owner, id, input)
	require.NoError(t, err)
	require.Nil(t, view.AccountSchedulingThreshold)
	input.AccountSchedulingThreshold, input.OpenAIChatSessionID = nil, nil
	view, err = pool.Update(ctx, owner, id, input)
	require.NoError(t, err)
	require.Nil(t, view.AccountSchedulingThreshold)
	require.False(t, *view.OpenAIChatSessionID)
	input.AccountSchedulingThreshold = json.RawMessage(`88`)
	_, err = pool.Update(ctx, owner, id, input)
	require.NoError(t, err)
	input.AccountSchedulingThreshold = nil
	input.Credentials = map[string]any{"api_key": "fixture-rotated-" + uuid.NewString()}
	view, err = pool.Update(ctx, owner, id, input)
	require.NoError(t, err)
	require.Equal(t, 88, *view.AccountSchedulingThreshold, "重授权缺少阈值字段须在事务中保留现有值")
	_, err = pool.Update(ctx, owner+1, id, input)
	require.ErrorIs(t, err, service.ErrSharedPoolAccountNotFound)
	updated, err = accounts.GetByID(ctx, id)
	require.NoError(t, err)
	decision = service.EvaluateAccountSchedulingThreshold(updated, map[string]int{service.PlatformOpenAI: 50}, time.Now())
	require.Equal(t, 88, decision.ThresholdPercent)
	encoded, err := json.Marshal(view)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "fixture-rotated-")
}
