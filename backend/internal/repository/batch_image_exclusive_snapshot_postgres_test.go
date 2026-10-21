//go:build unit

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func exclusiveBatchSnapshotFixture(t *testing.T) *admissionPGFixture {
	t.Helper()
	f := newAdmissionPGDatabase(t)
	f.exec(t, `CREATE TABLE usage_logs(id BIGINT PRIMARY KEY)`)
	for _, name := range []string{
		"159_batch_image_foundation.sql", "160_batch_image_provider_refs.sql",
		"161_batch_image_pricing_snapshot.sql", "164_batch_image_download_and_user_delete.sql",
		"166_batch_image_task_name.sql", "169_batch_image_parent_batch.sql", "187_add_usage_log_session_id.sql",
	} {
		f.migrate(t, name)
	}
	f.exec(t, `INSERT INTO batch_image_jobs(batch_id,user_id,provider,model,item_count,hold_amount)
	 VALUES('legacy-before-exclusive',1,'gemini_api','gemini-2.5-flash-image',1,0.6)`)
	f.migrate(t, "269_batch_image_exclusive_snapshot.sql")
	f.migrate(t, "269_batch_image_exclusive_snapshot.sql")
	f.migrate(t, "270_batch_image_exclusive_quota_snapshot.sql")
	return f
}

func TestBatchImageExclusivePostgresSnapshotSurvivesReloadAndLegacyMigration(t *testing.T) {
	f := exclusiveBatchSnapshotFixture(t)
	repo := NewBatchImageRepository(f.db)
	legacy, err := repo.GetBatchImageJobByBatchID(t.Context(), "legacy-before-exclusive")
	require.NoError(t, err)
	require.Equal(t, service.BatchImageBillingModeStandard, legacy.BillingMode)
	require.Zero(t, legacy.ExclusiveEventID)
	require.Zero(t, legacy.ExclusiveGroupID)
	require.Zero(t, legacy.ExclusiveGrantVersion)
	require.False(t, legacy.APIKeyRateLimitEnabled)
	require.InDelta(t, 0.6, *legacy.HoldAmount, 1e-10)

	input := service.CreateBatchImageJobParams{
		BatchID: "exclusive-persisted", UserID: 1, APIKeyID: new(int64(101)), AccountID: new(int64(202)),
		Provider: service.BatchImageProviderGeminiAPI, Model: "gemini-2.5-flash-image", ItemCount: 2,
		BillingMode: service.BatchImageBillingModeExclusive, ExclusiveEventID: 303, ExclusiveGroupID: 2,
		ExclusiveGrantVersion: 4, APIKeyRateLimitEnabled: true, HoldAmount: new(float64(0)),
		ExclusiveWithProxy: true, ExclusiveIdentity: "fixture-identity",
		BillableUnitPrice: 0.2, PricingSnapshotVersion: 1, SessionID: new("fixture-session"),
	}
	created, err := repo.CreateBatchImageJob(t.Context(), input)
	require.NoError(t, err)
	assertExclusiveBatchSnapshot(t, created, input)

	// 用新的仓储实例读取，验证依赖持久化字段而非提交请求的内存上下文。
	reloadedRepo := NewBatchImageRepository(f.db)
	reloaded, err := reloadedRepo.GetBatchImageJobByBatchID(t.Context(), input.BatchID)
	require.NoError(t, err)
	assertExclusiveBatchSnapshot(t, reloaded, input)
	items, err := reloadedRepo.ListBatchImageJobsForOwner(t.Context(), 1, 101, service.BatchImageJobFilter{})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assertExclusiveBatchSnapshot(t, items[0], input)
	require.NoError(t, reloadedRepo.TransitionBatchImageJobStatus(t.Context(), input.BatchID,
		service.BatchImageJobStatusUploading, service.BatchImageTransitionOptions{}))
	reloaded, err = reloadedRepo.GetBatchImageJobByBatchID(t.Context(), input.BatchID)
	require.NoError(t, err)
	assertExclusiveBatchSnapshot(t, reloaded, input)
}

func assertExclusiveBatchSnapshot(t *testing.T, job *service.BatchImageJob, expected service.CreateBatchImageJobParams) {
	t.Helper()
	require.Equal(t, expected.BillingMode, job.BillingMode)
	require.Equal(t, expected.ExclusiveEventID, job.ExclusiveEventID)
	require.Equal(t, expected.ExclusiveGroupID, job.ExclusiveGroupID)
	require.Equal(t, expected.ExclusiveGrantVersion, job.ExclusiveGrantVersion)
	require.Equal(t, expected.APIKeyRateLimitEnabled, job.APIKeyRateLimitEnabled)
	require.Equal(t, expected.ExclusiveWithProxy, job.ExclusiveWithProxy)
	require.Equal(t, expected.ExclusiveIdentity, job.ExclusiveIdentity)
	require.Equal(t, expected.UserID, job.UserID)
	require.Equal(t, expected.APIKeyID, job.APIKeyID)
	require.Equal(t, expected.AccountID, job.AccountID)
	require.Equal(t, expected.SessionID, job.SessionID)
	require.NotNil(t, job.HoldAmount)
	require.Zero(t, *job.HoldAmount)
	require.InDelta(t, expected.BillableUnitPrice, job.BillableUnitPrice, 1e-10)
}

func TestBatchImageExclusivePostgresStandardCreateKeepsBillingMode(t *testing.T) {
	f := exclusiveBatchSnapshotFixture(t)
	repo := NewBatchImageRepository(f.db)
	job, err := repo.CreateBatchImageJob(t.Context(), service.CreateBatchImageJobParams{
		BatchID: "standard-after-exclusive", UserID: 1, Provider: service.BatchImageProviderGeminiAPI,
		Model: "gemini-2.5-flash-image", ItemCount: 1, HoldAmount: new(0.6),
	})
	require.NoError(t, err)
	require.Equal(t, service.BatchImageBillingModeStandard, job.BillingMode)
	require.Zero(t, job.ExclusiveEventID)
	require.False(t, job.APIKeyRateLimitEnabled)
	require.InDelta(t, 0.6, *job.HoldAmount, 1e-10)
}
