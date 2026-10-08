//go:build unit

package repository

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestExclusivePostgresIdentitySourceIsPublicWithoutIdentity(t *testing.T) {
	f := newExclusivePG(t)
	id := f.shared(t, 1, "identity-source")
	state, err := f.exclusive.ExclusiveAccountState(t.Context(), id)
	require.NoError(t, err)
	require.True(t, state.IdentityRequired)
	require.Empty(t, state.IdentitySource)
	activated := f.activate(t, f.code(t, 1), id, "source")
	require.Equal(t, "automatic", activated.Exclusive.IdentitySource)
	require.NoError(t, f.exclusive.Revoke(t.Context(), 1, activated.Activation.ID, "verify identity source"))
	require.NoError(t, f.exclusive.SetIdentity(t.Context(), 1, id, service.ExclusiveIdentityInput{
		Fields: map[string]string{"chatgpt_account_id": "identity-source", "chatgpt_user_id": "fixture-user"}, Reason: "确认身份",
	}))
	state, err = f.exclusive.ExclusiveAccountState(t.Context(), id)
	require.NoError(t, err)
	require.Equal(t, "admin", state.IdentitySource)
	require.False(t, state.IdentityRequired)
	encoded, err := json.Marshal(state)
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"identity_source":"admin"`)
	require.NotContains(t, string(encoded), state.UpstreamIdentity)
	require.NotContains(t, string(encoded), "upstream_identity")
}

func TestExclusivePostgresModeAndAuthoritativeState(t *testing.T) {
	f := newExclusivePG(t)
	ctx := context.Background()
	id := f.shared(t, 1, "mode")
	state, err := f.exclusive.ExclusiveAccountState(ctx, id)
	require.NoError(t, err)
	require.True(t, state.Selected)
	require.False(t, state.Active)
	f.exec(t, `UPDATE accounts SET extra=extra||'{"shared_pool_dispatch_consent":true}'::jsonb WHERE id=$1`, id)
	require.NoError(t, f.exclusive.SetMode(ctx, 1, id, true))
	var consent bool
	require.NoError(t, f.db.QueryRow(`SELECT (extra->>'shared_pool_dispatch_consent')::boolean FROM accounts WHERE id=$1`, id).Scan(&consent))
	require.False(t, consent)
	code := f.code(t, 2)
	result := f.activate(t, code, id, "mode")
	require.True(t, result.Exclusive.Usable)
	f.exec(t, `UPDATE groups SET status='disabled' WHERE id=$1`, result.Exclusive.GroupID)
	state, err = f.exclusive.ExclusiveAccountState(ctx, id)
	require.NoError(t, err)
	require.True(t, state.Active, "分组停用不使权益失效")
	require.False(t, state.Usable)
	require.False(t, state.PrivateGroupActive)
	f.exec(t, `UPDATE groups SET status='active' WHERE id=$1`, result.Exclusive.GroupID)
	f.exec(t, `UPDATE users SET status='disabled' WHERE id=1`)
	state, err = f.exclusive.ExclusiveAccountState(ctx, id)
	require.NoError(t, err)
	require.True(t, state.Active)
	require.False(t, state.OwnerActive)
	require.False(t, state.Usable)
	f.exec(t, `UPDATE users SET status='active' WHERE id=1`)
	f.exec(t, `UPDATE accounts SET credentials=credentials||'{"chatgpt_account_id":"changed-without-validator"}'::jsonb WHERE id=$1`, id)
	state, err = f.exclusive.ExclusiveAccountState(ctx, id)
	require.NoError(t, err)
	require.False(t, state.Active, "权威检查检测到实际凭据身份变化")
}

func TestExclusivePostgresQualityDoesNotBlockOwner(t *testing.T) {
	f := newExclusivePG(t)
	ctx := context.Background()
	id := f.shared(t, 1, "quality")
	result := f.activate(t, f.code(t, 1), id, "quality")
	f.exec(t, `INSERT INTO quality_admission_rules(id,config) VALUES(91,'{"enabled":true,"generation":8,"target_group_id":2}')`)
	f.exec(t, `INSERT INTO quality_admission_candidates(account_id,rule_id,generation,status,qualified_at,admitted_at,membership) VALUES($1,91,8,'failed',NULL,NULL,'{}')`, id)
	f.exec(t, `UPDATE accounts SET extra=extra-'exclusive_quality_status' WHERE id=$1`, id)
	state, err := f.exclusive.ExclusiveAccountState(ctx, id)
	require.NoError(t, err)
	require.True(t, state.Usable)
	require.False(t, state.BorrowReady)
	f.exec(t, `INSERT INTO account_groups(account_id,group_id) VALUES($1,2)`, id)
	f.exec(t, `UPDATE quality_admission_candidates SET status='admitted',qualified_at=NOW(),admitted_at=NOW() WHERE account_id=$1`, id)
	state, err = f.exclusive.ExclusiveAccountState(ctx, id)
	require.NoError(t, err)
	require.True(t, state.BorrowReady)
	f.exec(t, `UPDATE quality_admission_candidates SET status='checking',membership='{"continuous_checking":true}' WHERE account_id=$1`, id)
	state, err = f.exclusive.ExclusiveAccountState(ctx, id)
	require.NoError(t, err)
	require.True(t, state.BorrowReady)
	require.NotNil(t, state.QualityAdmittedAt)
	f.exec(t, `UPDATE quality_admission_rules SET config=config||'{"generation":9}' WHERE id=91`)
	state, err = f.exclusive.ExclusiveAccountState(ctx, id)
	require.NoError(t, err)
	require.False(t, state.BorrowReady)
	require.True(t, state.Usable)
	require.NoError(t, f.exclusive.Revoke(ctx, 1, result.Activation.ID, "停止权益"))
	state, err = f.exclusive.ExclusiveAccountState(ctx, id)
	require.NoError(t, err)
	require.False(t, state.Active)
	require.False(t, state.BorrowReady)
	require.NotNil(t, state.RevokedAt)
}

func TestExclusivePostgresProxyMustBelongToOwner(t *testing.T) {
	f := newExclusivePG(t)
	ctx := context.Background()
	id := f.shared(t, 1, "proxy-owner")
	code := f.code(t, 1)
	withoutProxy := false
	_, err := f.exclusive.AdjustCode(ctx, 1, code.ID, service.ExclusiveCodeAdjustment{WithProxy: &withoutProxy, Reason: "自有代理"})
	require.NoError(t, err)
	result := f.activate(t, code, id, "proxy-owner")
	require.True(t, result.Exclusive.Active)
	require.False(t, result.Exclusive.Usable)
	f.exec(t, `INSERT INTO shared_pool_proxies(proxy_id,owner_user_id) VALUES(700,2)`)
	f.exec(t, `UPDATE accounts SET proxy_id=700 WHERE id=$1`, id)
	state, err := f.exclusive.ExclusiveAccountState(ctx, id)
	require.NoError(t, err)
	require.False(t, state.ProxyAllowed)
	f.exec(t, `UPDATE shared_pool_proxies SET owner_user_id=1 WHERE proxy_id=700`)
	state, err = f.exclusive.ExclusiveAccountState(ctx, id)
	require.NoError(t, err)
	require.True(t, state.ProxyAllowed)
	require.True(t, state.Usable)
	f.exec(t, `UPDATE accounts SET extra=extra||'{"proxy_mode":"random"}' WHERE id=$1`, id)
	state, err = f.exclusive.ExclusiveAccountState(ctx, id)
	require.NoError(t, err)
	require.False(t, state.ProxyAllowed)
}

func TestExclusivePostgresAdminSoftDeleteClosesGrant(t *testing.T) {
	f := newExclusivePG(t)
	ctx := context.Background()
	id := f.shared(t, 1, "admin-delete")
	code := f.code(t, 2)
	result := f.activate(t, code, id, "admin-delete")
	f.exec(t, `UPDATE accounts SET deleted_at=NOW() WHERE id=$1`, id)
	state, err := f.exclusive.ExclusiveAccountState(ctx, id)
	require.NoError(t, err)
	require.False(t, state.Active)
	require.True(t, state.Deleted)
	require.Greater(t, state.Version, result.Exclusive.Version)
	page, err := f.exclusive.ListActivations(ctx, code.ID, 1, 10)
	require.NoError(t, err)
	require.Equal(t, "account_deleted", page.Items[0].Status)
	var active, released bool
	require.NoError(t, f.db.QueryRow(`SELECT COALESCE((a.extra->>'exclusive_active')::boolean,FALSE),s.identity_released FROM accounts a JOIN shared_pool_accounts s ON s.account_id=a.id WHERE a.id=$1`, id).Scan(&active, &released))
	require.False(t, active)
	require.True(t, released)
}
