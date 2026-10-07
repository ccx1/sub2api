//go:build unit

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSelectedUpstreamGuardOrphansPostgres(t *testing.T) {
	db := upstreamSelectedFixtureDB(t)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `CREATE TEMP TABLE accounts(id bigint PRIMARY KEY,deleted_at timestamptz,
 platform text DEFAULT 'openai',type text DEFAULT 'oauth',parent_account_id bigint,
 status text DEFAULT 'active',updated_at timestamptz DEFAULT now(),credentials jsonb DEFAULT '{}',
 proxy_id bigint,schedulable boolean DEFAULT FALSE,auto_pause_on_expired boolean DEFAULT FALSE,expires_at timestamptz);
 CREATE TEMP TABLE account_token_guard_states(account_id bigint PRIMARY KEY,account_name text DEFAULT '',
 account_status text DEFAULT '',schedulable boolean DEFAULT FALSE,probe_state text DEFAULT '',probe_detail text DEFAULT '',
 latency_ms int DEFAULT 0,fail_streak int DEFAULT 0,last_probe_at timestamptz,last_fix_at timestamptz,
 last_fix_action text DEFAULT '',last_fix_result text DEFAULT '',updated_at timestamptz DEFAULT now());
 CREATE TEMP TABLE account_token_guard_events(account_id bigint);
 INSERT INTO accounts(id,status) VALUES(1,'active'),(2,'inactive'),(3,'error'),(4,'active'),(5,'active');
 UPDATE accounts SET deleted_at=now() WHERE id=4;
 INSERT INTO account_token_guard_states(account_id) VALUES(1),(2),(3),(4),(6);
 INSERT INTO account_token_guard_events(account_id) VALUES(1),(2),(3),(4),(6);`)
	require.NoError(t, err)
	repo := &accountTokenGuardRepository{db: db}
	for range 2 {
		require.NoError(t, repo.PruneDeletedAccountStates(ctx))
		states, err := repo.ListStates(ctx)
		require.NoError(t, err)
		var ids []int64
		for _, state := range states {
			ids = append(ids, state.AccountID)
		}
		require.Equal(t, []int64{1, 2, 3}, ids, "paused, authentication-failed and unselected accounts remain")
	}
	var events int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM account_token_guard_events").Scan(&events))
	require.Equal(t, 5, events)
	// 模拟探活在删号之前取得快照、删除清理之后才返回。
	for _, soft := range []bool{true, false} {
		var version time.Time
		require.NoError(t, db.QueryRowContext(ctx, "UPDATE accounts SET deleted_at=NULL WHERE id=5 RETURNING updated_at").Scan(&version))
		state := service.AccountTokenGuardState{AccountID: 5, AccountVersion: &service.Account{ID: 5, UpdatedAt: version, Status: "active", Credentials: map[string]any{}}}
		if soft {
			_, err = db.ExecContext(ctx, "UPDATE accounts SET deleted_at=now() WHERE id=5")
		} else {
			_, err = db.ExecContext(ctx, "DELETE FROM accounts WHERE id=5")
		}
		require.NoError(t, err)
		require.NoError(t, repo.PruneDeletedAccountStates(ctx))
		_, err = repo.UpsertStateIfUnchanged(ctx, state)
		require.ErrorIs(t, err, service.ErrAccountTokenGuardStale)
	}
	var count int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM account_token_guard_states WHERE account_id=5").Scan(&count))
	require.Zero(t, count)
}
