//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestVideoTaskHistoryOwnerFiltersAndIdempotence(t *testing.T) {
	ctx := context.Background()
	db := newVideoTaskTestDatabase(t)
	ownerID, keyID := int64(42), int64(17)
	otherID := int64(43)
	repo := NewVideoTaskRepository(db)
	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	first := service.VideoTask{ID: uuid.NewString(), TaskID: "video-first", UserID: ownerID, APIKeyID: keyID,
		AccountID: 123, Model: "fixture-model", Protocol: "openai_video_create", Endpoint: "/v1/videos", Status: "submitted", CreatedAt: created}
	require.NoError(t, repo.Create(ctx, &first))
	duplicate := first
	duplicate.ID, duplicate.Model = uuid.NewString(), "must-not-overwrite"
	require.NoError(t, repo.Create(ctx, &duplicate))
	second := first
	second.ID, second.TaskID, second.CreatedAt = uuid.NewString(), "video-second", created.Add(time.Hour)
	require.NoError(t, repo.Create(ctx, &second))
	foreign := first
	foreign.ID, foreign.UserID, foreign.APIKeyID = uuid.NewString(), otherID, keyID+1000
	require.NoError(t, repo.Create(ctx, &foreign))

	filter := service.VideoTaskFilter{UserID: ownerID, Page: 1, PageSize: 1}
	rows, total, err := repo.List(ctx, filter)
	require.NoError(t, err)
	require.Equal(t, int64(2), total)
	require.Len(t, rows, 1)
	require.Equal(t, second.ID, rows[0].ID)
	require.Equal(t, "video studio", rows[0].APIKeyName)
	require.Nil(t, rows[0].ActualCost)
	require.Equal(t, "unknown", rows[0].SettlementStatus)
	filter.Page = 2
	rows, _, err = repo.List(ctx, filter)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, first.ID, rows[0].ID)
	require.Equal(t, "fixture-model", rows[0].Model)
	filter.Page, filter.PageSize = 1, 20
	filter.TaskID, filter.Model, filter.Status, filter.APIKeyID = "video_"+first.ID, first.Model, "submitted", keyID
	filter.CreatedAfter, filter.CreatedBefore = &created, &second.CreatedAt
	rows, total, err = repo.List(ctx, filter)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, rows, 1)
	filter.TaskID, filter.CreatedAfter = "", &second.CreatedAt
	filter.CreatedBefore = nil
	rows, total, err = repo.List(ctx, filter)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Equal(t, second.ID, rows[0].ID)
	filter.APIKeyID = foreign.APIKeyID
	rows, total, err = repo.List(ctx, filter)
	require.NoError(t, err)
	require.Zero(t, total)
	require.Empty(t, rows)
	got, err := repo.Get(ctx, ownerID, first.ID)
	require.NoError(t, err)
	require.Equal(t, first.ID, got.ID)
	for _, id := range []string{foreign.ID, uuid.NewString()} {
		got, err := repo.Get(ctx, ownerID, id)
		require.NoError(t, err)
		require.Nil(t, got)
	}
	// Key deletion must not erase accepted task history or invent a key name.
	_, err = db.ExecContext(ctx, "UPDATE api_keys SET deleted_at=NOW() WHERE id=$1", keyID)
	require.NoError(t, err)
	got, err = repo.Get(ctx, ownerID, first.ID)
	require.NoError(t, err)
	require.Equal(t, keyID, got.APIKeyID)
	require.Equal(t, "video studio", got.APIKeyName)
	var debits int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM usage_billing_settlement_receipts").Scan(&debits))
	require.Zero(t, debits, "task metadata operations must not settle billing")
	claimed, err := repo.BeginRefresh(ctx, ownerID, first.ID)
	require.NoError(t, err)
	require.True(t, claimed)
	claimed, err = repo.BeginRefresh(ctx, ownerID, first.ID)
	require.NoError(t, err)
	require.False(t, claimed, "repeated refreshes must not amplify upstream reads")
	receipt := &service.VideoTaskReceipt{Status: "completed", Outputs: []service.VideoTaskOutput{{ID: "opaque-output", Availability: "unverified", SourceURL: "https://media.example/private?signature=secret"}}}
	require.NoError(t, repo.SaveReceipt(ctx, ownerID, first.ID, receipt, ""))
	require.NoError(t, repo.SaveReceipt(ctx, ownerID, first.ID, &service.VideoTaskReceipt{Status: "queued", Outputs: []service.VideoTaskOutput{}}, ""))
	got, err = repo.Get(ctx, ownerID, first.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", got.Status, "late running response must not undo terminal observation")
	require.Equal(t, "video_"+first.ID, got.DisplayTaskID)
	require.Empty(t, got.Outputs[0].SourceURL, "signed locations must not persist")
	// A usage estimate alone is not evidence of a committed charge.
	requestID := service.StableGrokVideoBillingRequestID(first.TaskID)
	_, err = db.ExecContext(ctx, `INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,video_count,actual_cost) VALUES($1,$2,$3,$4,1,1.23456789)`, ownerID, keyID, first.AccountID, requestID)
	require.NoError(t, err)
	got, err = repo.Get(ctx, ownerID, first.ID)
	require.NoError(t, err)
	require.Nil(t, got.ActualCost)
	r := map[string]any{"user_id": ownerID, "api_key_id": keyID, "account_id": first.AccountID, "task_id": first.TaskID}
	evidence, err := json.Marshal(map[string]any{"version": 1, "video": r})
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO usage_billing_settlement_receipts(request_id,api_key_id,request_fingerprint,receipt) VALUES($1,$2,'fixture',$3)`, requestID, keyID, string(evidence))
	require.NoError(t, err)
	got, err = repo.Get(ctx, ownerID, first.ID)
	require.NoError(t, err)
	require.NotNil(t, got.ActualCost)
	amount, err := strconv.ParseFloat(*got.ActualCost, 64)
	require.NoError(t, err)
	require.InDelta(t, 1.23456789, amount, 1e-10)
	require.Equal(t, "settled", got.SettlementStatus)
	_, err = db.ExecContext(ctx, `UPDATE usage_billing_settlement_receipts SET receipt=jsonb_set(receipt,'{video,user_id}',to_jsonb($1::bigint)) WHERE api_key_id=$2`, otherID, keyID)
	require.NoError(t, err)
	got, err = repo.Get(ctx, ownerID, first.ID)
	require.NoError(t, err)
	require.Nil(t, got.ActualCost, "foreign ledger facts must not be attributed to this task")
}
