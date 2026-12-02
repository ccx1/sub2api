//go:build integration

package handler

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync/atomic"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

type sharedModelPGRepo struct {
	service.SharedPoolRepository
	groupID     int64
	failOwner   bool
	attemptedID atomic.Int64
	lastError   error
}

func (r *sharedModelPGRepo) SharedSettings(context.Context) (*service.SharedPoolSettings, error) {
	return &service.SharedPoolSettings{MaxConcurrency: 10, DefaultPriority: 17, SettlementMultiplier: 1,
		DefaultGroupIDs: service.SharedPoolDefaultGroupIDs{"openai": {r.groupID}}}, nil
}

func (r *sharedModelPGRepo) SharedUserRates(context.Context) ([]service.SharedPoolUserRate, error) {
	return nil, nil
}

func (r *sharedModelPGRepo) CreateSharedAccount(ctx context.Context, a *service.Account, owner int64, fingerprint string) error {
	if r.failOwner {
		// 真实事务先插入accounts，再在shared_pool_accounts外键处失败；不改表或触发器。
		owner = -1
	}
	err := r.SharedPoolRepository.CreateSharedAccount(ctx, a, owner, fingerprint)
	r.attemptedID.Store(a.ID)
	r.lastError = err
	return err
}

type sharedModelPGDefaults struct{}

func (sharedModelPGDefaults) GetAccountImportSettings(context.Context) (*service.AccountImportSettings, error) {
	settings := service.DefaultAccountImportSettings()
	settings.Enabled, settings.ProtectionEnabled, settings.CodexTicketEnabled = true, false, false
	settings.Extra = map[string]any{service.ImageInputModelsExtraKey: []string{"global-model"}}
	return &settings, nil
}

type sharedModelPGAdmin struct{ service.AdminService }

func (sharedModelPGAdmin) EnsureOpenAIPrivacy(context.Context, *service.Account) string {
	return "fixture"
}

func sharedModelPGDatabase(t *testing.T) (*ent.Client, *sql.DB) {
	t.Helper()
	dsn := os.Getenv("SUB2API_OFFICIAL_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated official PostgreSQL regression database is not configured")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Contains(t, []string{"postgres", "postgresql"}, u.Scheme)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "55449", u.Port())
	require.Equal(t, "/sub2api_official_20261129", u.Path)
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, repository.ApplyMigrations(t.Context(), db))
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	return client, db
}

func sharedModelPGImport(t *testing.T, h *SharedPoolHandler, owner int64, req sharedImportRequest) (int, sharedImportResult) {
	t.Helper()
	body, err := json.Marshal(req)
	require.NoError(t, err)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if owner > 0 {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: owner})
		}
	})
	router.POST("/shared-pool/accounts/import", h.ImportAccounts)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/shared-pool/accounts/import", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", uuid.NewString())
	router.ServeHTTP(w, r)
	var response struct {
		Code int                `json:"code"`
		Data sharedImportResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response), w.Body.String())
	if w.Code == http.StatusOK {
		require.Zero(t, response.Code, w.Body.String())
	}
	require.NotContains(t, w.Body.String(), "fixture-only-token")
	return w.Code, response.Data
}

func sharedModelPGBundle(t *testing.T, name string, extra map[string]any) string {
	t.Helper()
	item := map[string]any{"name": name, "platform": "openai", "type": "oauth",
		"credentials": map[string]any{"access_token": "fixture-only-token-" + uuid.NewString(), "plan_type": "prolite"},
		"extra":       extra, "group_ids": []int64{999999}, "priority": 0}
	body, err := json.Marshal(map[string]any{"type": "sub2api-data", "version": 1, "proxies": []any{}, "accounts": []any{item}})
	require.NoError(t, err)
	return string(body)
}

func sharedModelPGAssertRows(t *testing.T, db *sql.DB, id, owner, group int64, present bool) {
	t.Helper()
	want := 0
	if present {
		want = 1
	}
	for _, query := range []string{
		"SELECT COUNT(*) FROM accounts WHERE id=$1",
		"SELECT COUNT(*) FROM shared_pool_accounts WHERE account_id=$1",
		"SELECT COUNT(*) FROM account_groups WHERE account_id=$1",
		"SELECT COUNT(*) FROM scheduler_outbox WHERE account_id=$1",
	} {
		var count int
		require.NoError(t, db.QueryRowContext(t.Context(), query, id).Scan(&count))
		require.Equal(t, want, count, query)
	}
	if present {
		var gotOwner, gotGroup int64
		require.NoError(t, db.QueryRowContext(t.Context(), "SELECT owner_user_id FROM shared_pool_accounts WHERE account_id=$1", id).Scan(&gotOwner))
		require.NoError(t, db.QueryRowContext(t.Context(), "SELECT group_id FROM account_groups WHERE account_id=$1", id).Scan(&gotGroup))
		require.Equal(t, owner, gotOwner)
		require.Equal(t, group, gotGroup)
	}
}

func TestSharedImportModelCapabilitiesPostgresHTTPPriorityAndRollback(t *testing.T) {
	client, db := sharedModelPGDatabase(t)
	ctx := t.Context()
	owner, err := client.User.Create().SetEmail(uuid.NewString() + "@example.test").SetPasswordHash("fixture-hash").Save(ctx)
	require.NoError(t, err)
	group, err := client.Group.Create().SetName(uuid.NewString()).SetPlatform(service.PlatformOpenAI).SetIsSharedPool(true).Save(ctx)
	require.NoError(t, err)
	realRepo := repository.NewSharedPoolRepository(client, db, nil)
	repo := &sharedModelPGRepo{SharedPoolRepository: realRepo, groupID: group.ID}
	accounts := repository.NewAccountRepository(client, db, nil)
	pool := service.NewSharedPoolService(repo, accounts, repository.NewGroupRepository(client, db), sharedModelPGAdmin{}, nil, repository.NewSharedPoolEarningsRepository(db), nil)
	h := NewSharedPoolHandler(pool, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	h.importSettings = sharedModelPGDefaults{}
	for _, scenario := range []struct {
		name    string
		extra   map[string]any
		choices *[]string
		want    []string
	}{
		{"file_over_choice", map[string]any{service.ImageInputModelsExtraKey: []string{" vision-a ", "VISION-A"}}, new([]string{"choice-model"}), []string{"vision-a"}},
		{"empty_file_over_global", map[string]any{service.ImageInputModelsExtraKey: []string{}}, nil, []string{}},
		{"choice_over_global", map[string]any{}, new([]string{"choice-model"}), []string{"choice-model"}},
		{"global_fallback", map[string]any{}, nil, []string{"global-model"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			name := "image-import-" + uuid.NewString()
			scenario.extra[service.SharedPoolOwnerKey] = owner.ID + 1
			req := sharedImportRequest{Sources: []sharedImportSource{{Name: "fixture.json", Content: sharedModelPGBundle(t, name, scenario.extra)}},
				Defaults: sharedImportDefaults{Concurrency: 2, Enabled: true, DispatchConsent: true, ImageInputModels: scenario.choices}}
			status, result := sharedModelPGImport(t, h, owner.ID, req)
			require.Equal(t, http.StatusOK, status)
			require.Equal(t, 1, result.Created, result.Items)
			require.Zero(t, result.Failed)
			saved, err := accounts.GetByID(ctx, result.Items[0].AccountID)
			require.NoError(t, err)
			require.Equal(t, scenario.want, service.AccountDeclaredImageInputModels(saved))
			require.Equal(t, 17, saved.Priority)
			sharedModelPGAssertRows(t, db, saved.ID, owner.ID, group.ID, true)
			_, err = realRepo.GetSharedAccount(ctx, owner.ID+1, saved.ID)
			require.ErrorIs(t, err, service.ErrSharedPoolAccountNotFound)
			status, _ = sharedModelPGImport(t, h, 0, req)
			require.Equal(t, http.StatusUnauthorized, status)
			require.Equal(t, saved.ID, repo.attemptedID.Load())
		})
	}
	t.Run("invalid_file_and_missing_consent", func(t *testing.T) {
		before := repo.attemptedID.Load()
		for _, invalid := range []bool{true, false} {
			extra := map[string]any{}
			if invalid {
				extra[service.ImageInputModelsExtraKey] = "invalid-array"
			}
			req := sharedImportRequest{Sources: []sharedImportSource{{Content: sharedModelPGBundle(t, "reject-"+uuid.NewString(), extra)}},
				Defaults: sharedImportDefaults{Concurrency: 2, Enabled: true, DispatchConsent: invalid}}
			status, result := sharedModelPGImport(t, h, owner.ID, req)
			require.Equal(t, http.StatusOK, status)
			require.Zero(t, result.Created)
			require.Equal(t, 1, result.Failed)
			require.NotEmpty(t, result.Items[0].Message)
			require.Equal(t, before, repo.attemptedID.Load(), "rejected requests must not reach persistence")
		}
	})
	repo.failOwner = true
	req := sharedImportRequest{Sources: []sharedImportSource{{Content: sharedModelPGBundle(t, "rollback-"+uuid.NewString(), nil)}},
		Defaults: sharedImportDefaults{Concurrency: 2, Enabled: true, DispatchConsent: true}}
	status, result := sharedModelPGImport(t, h, owner.ID, req)
	require.Equal(t, http.StatusOK, status)
	require.Zero(t, result.Created)
	require.Equal(t, 1, result.Failed)
	require.Equal(t, "账号导入失败，请稍后重试", result.Items[0].Message)
	var foreignKeyError *pq.Error
	require.ErrorAs(t, repo.lastError, &foreignKeyError)
	require.Equal(t, pq.ErrorCode("23503"), foreignKeyError.Code)
	require.Positive(t, repo.attemptedID.Load(), "actual account INSERT must run before the injected FK failure")
	sharedModelPGAssertRows(t, db, repo.attemptedID.Load(), owner.ID, group.ID, false)
}
