//go:build unit

package repository

import (
	"context"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestExclusivePostgresAdjustAndExpiry(t *testing.T) {
	f := newExclusivePG(t)
	ctx := context.Background()
	code := f.code(t, 3)
	id := f.shared(t, 1, "expiry")
	first := f.activate(t, code, id, "expiry")
	max := 0
	_, err := f.exclusive.AdjustCode(ctx, 1, code.ID, service.ExclusiveCodeAdjustment{MaxActivations: &max, Reason: "invalid"})
	require.Error(t, err)
	current, err := f.exclusive.PreviewCode(ctx, 1, code.Code)
	require.NoError(t, err)
	require.Equal(t, 3, current.MaxActivations)
	current, err = f.exclusive.AdjustCode(ctx, 1, code.ID, service.ExclusiveCodeAdjustment{VoidRemaining: true, Reason: "作废剩余"})
	require.NoError(t, err)
	require.Equal(t, 1, current.MaxActivations)
	require.Equal(t, "used", current.Status)
	f.exec(t, `UPDATE exclusive_account_grants SET expires_at=NOW()-INTERVAL '1 second' WHERE account_id=$1`, id)
	f.exec(t, `UPDATE exclusive_code_specs SET service_expires_at=NOW()-INTERVAL '1 second' WHERE redeem_code_id=$1`, code.ID)
	state, err := f.exclusive.ExclusiveAccountState(ctx, id)
	require.NoError(t, err)
	require.False(t, state.Active, "worker尚未执行也已过期")
	require.NoError(t, f.exclusive.SetMode(ctx, 1, id, false))
	n, err := f.exclusive.FinalizeExpired(ctx, 50)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	state, err = f.exclusive.ExclusiveAccountState(ctx, id)
	require.NoError(t, err)
	require.False(t, state.Selected, "worker不能恢复用户已关闭的用途")
	groups, err := f.exclusive.Groups(ctx, 1)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Equal(t, first.Exclusive.GroupID, groups[0].ID)
	current, err = f.exclusive.PreviewCode(ctx, 1, code.Code)
	require.NoError(t, err)
	require.Equal(t, "expired", current.Status)
	_, err = f.exclusive.AdjustCode(ctx, 1, code.ID, service.ExclusiveCodeAdjustment{ClearBinding: true, Reason: "不可调整"})
	require.Equal(t, "EXCLUSIVE_CODE_EXPIRED", infraerrors.Reason(err))
}

func TestExclusivePostgresExpandedSingleCodeBindsOriginalOwner(t *testing.T) {
	f := newExclusivePG(t)
	ctx := context.Background()
	code := f.code(t, 1)
	id := f.shared(t, 1, "expand")
	f.activate(t, code, id, "expand")
	max := 3
	updated, err := f.exclusive.AdjustCode(ctx, 1, code.ID, service.ExclusiveCodeAdjustment{MaxActivations: &max, Reason: "扩展次数"})
	require.NoError(t, err)
	require.NotNil(t, updated.BoundUserID)
	require.Equal(t, int64(1), *updated.BoundUserID)
	_, err = f.exclusive.PreviewCode(ctx, 2, code.Code)
	require.Equal(t, "EXCLUSIVE_CODE_BOUND", infraerrors.Reason(err))
	updated, err = f.exclusive.AdjustCode(ctx, 1, code.ID, service.ExclusiveCodeAdjustment{ClearBinding: true, Reason: "允许新用户"})
	require.NoError(t, err)
	require.Nil(t, updated.BoundUserID)
}
func TestExclusivePostgresIdentityAndDeletion(t *testing.T) {
	f := newExclusivePG(t)
	ctx := context.Background()
	a := f.shared(t, 1, "stable-a")
	code := f.code(t, 3)
	f.activate(t, code, a, "a")
	changed := map[string]any{"chatgpt_account_id": "other", "chatgpt_user_id": "fixture-user"}
	require.Error(t, ValidateExclusiveIdentityUpdate(ctx, f.db, a, changed))
	require.NoError(t, ValidateExclusiveIdentityUpdate(ctx, f.db, a, map[string]any{"chatgpt_account_id": "stable-a", "chatgpt_user_id": "fixture-user", "access_token": "rotated"}))
	err := f.exclusive.SetIdentity(ctx, 1, a, service.ExclusiveIdentityInput{Fields: map[string]string{"chatgpt_account_id": "other", "chatgpt_user_id": "fixture-user"}, Reason: "test"})
	require.Equal(t, "EXCLUSIVE_IDENTITY_LOCKED", infraerrors.Reason(err))
	b := f.shared(t, 2, "stable-a")
	err = f.exclusive.SetIdentity(ctx, 1, b, service.ExclusiveIdentityInput{Fields: map[string]string{"chatgpt_account_id": "stable-a", "chatgpt_user_id": "fixture-user"}, Reason: "duplicate"})
	require.Equal(t, "EXCLUSIVE_IDENTITY_EXISTS", infraerrors.Reason(err))
	tx, err := f.db.BeginTx(ctx, nil)
	require.NoError(t, err)
	require.NoError(t, lockAdmissionRules(ctx, tx))
	require.NoError(t, lockSharedAccount(ctx, tx, 1, a))
	require.NoError(t, FinishExclusiveAccountDeletion(ctx, tx, a))
	_, err = tx.Exec(`UPDATE accounts SET deleted_at=NOW() WHERE id=$1`, a)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	require.NoError(t, f.exclusive.SetIdentity(ctx, 1, b, service.ExclusiveIdentityInput{Fields: map[string]string{"chatgpt_account_id": "stable-a", "chatgpt_user_id": "fixture-user"}, Reason: "重新登记"}))
	_, err = f.exclusive.AdjustCode(ctx, 1, code.ID, service.ExclusiveCodeAdjustment{ClearBinding: true, Reason: "更换用户"})
	require.NoError(t, err)
	_, err = f.exclusive.Activate(ctx, service.ExclusiveActivationInput{UserID: 2, AccountID: b, Code: code.Code, IdempotencyKey: "same-identity"})
	require.Equal(t, "EXCLUSIVE_CODE_USED_FOR_ACCOUNT", infraerrors.Reason(err))
}
