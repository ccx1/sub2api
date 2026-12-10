//go:build unit

package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func awaitGroupUsagePolicyAdvisoryWait(t *testing.T, db *sql.DB, pid int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting bool
		err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM pg_locks WHERE pid=$1 AND locktype='advisory' AND NOT granted)`, pid).Scan(&waiting)
		return err == nil && waiting
	}, 3*time.Second, 5*time.Millisecond)
}

func TestGroupUsagePolicyPostgresActivationBlocksOnlyItsGroup(t *testing.T) {
	db := newGroupUsagePolicyPG(t)
	repo := NewGroupUsagePolicyRepository(db)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := db.ExecContext(ctx, `UPDATE settings SET value='{"enabled":false,"assessment_days":0}' WHERE key='group_usage_policy:1'`)
	require.NoError(t, err)
	activation, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer activation.Rollback()
	_, err = activation.ExecContext(ctx, groupUsagePolicyConfigLockSQL, int64(1))
	require.NoError(t, err)
	_, err = activation.ExecContext(ctx, `SELECT id FROM groups WHERE id=1 FOR NO KEY UPDATE`)
	require.NoError(t, err)
	conn, err := db.Conn(ctx)
	require.NoError(t, err)
	defer conn.Close()
	var pid int
	require.NoError(t, conn.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid))
	now := time.Now().UTC().Truncate(time.Microsecond)
	finished := make(chan error, 1)
	go func() {
		_, insertErr := conn.ExecContext(ctx, `INSERT INTO usage_logs VALUES(1,1,1,$1,100,0,0,0)`, now)
		finished <- insertErr
	}()
	awaitGroupUsagePolicyAdvisoryWait(t, db, pid)
	unrelatedCtx, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	_, err = db.ExecContext(unrelatedCtx, `INSERT INTO usage_logs VALUES(2,1,2,$1,50,0,0,0)`, now)
	require.NoError(t, err, "另一分组写入不得等待本分组配置发布")
	_, err = activation.ExecContext(ctx, `UPDATE settings SET value='{"enabled":true,"assessment_days":0}' WHERE key='group_usage_policy:1'`)
	require.NoError(t, err)
	_, err = activation.ExecContext(ctx, groupUsagePolicyBackfillSQL, int64(1), now.Add(-365*24*time.Hour))
	require.NoError(t, err)
	require.NoError(t, activation.Commit())
	require.NoError(t, <-finished)
	got, err := repo.Usage(ctx, 1, 1, now.Add(-time.Hour))
	require.NoError(t, err)
	require.Equal(t, int64(100), got.Tokens, "等待中的触发器必须读取启用后配置并记账")
}

func TestGroupUsagePolicyPostgresConfigWaitsEarlierGroupWriter(t *testing.T) {
	db := newGroupUsagePolicyPG(t)
	repo := NewGroupUsagePolicyRepository(db).(*groupUsagePolicyRepository)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	before, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer before.Rollback()
	now := time.Now().UTC().Truncate(time.Microsecond)
	_, err = before.ExecContext(ctx, `INSERT INTO usage_logs VALUES(1,1,2,$1,100,0,0,0)`, now)
	require.NoError(t, err)
	finished := make(chan error, 1)
	cfg := service.DefaultGroupUsagePolicyConfig()
	cfg.Enabled, cfg.EnabledAt = true, &now
	go func() { _, saveErr := repo.SaveConfig(ctx, 2, cfg); finished <- saveErr }()
	require.Eventually(t, func() bool {
		var waiting bool
		err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_locks WHERE locktype='advisory' AND NOT granted)`).Scan(&waiting)
		return err == nil && waiting
	}, 3*time.Second, 5*time.Millisecond)
	_, err = before.ExecContext(ctx, `INSERT INTO usage_logs VALUES(3,1,2,clock_timestamp(),25,0,0,0)`)
	require.NoError(t, err, "该记录发生在配置事务启动之后，补账不能使用事务起始时间作为上界")
	unrelatedCtx, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	_, err = db.ExecContext(unrelatedCtx, `INSERT INTO usage_logs VALUES(2,1,1,$1,50,0,0,0)`, now)
	require.NoError(t, err)
	require.NoError(t, before.Commit())
	require.NoError(t, <-finished)
	got, err := repo.Usage(ctx, 1, 2, now.Add(-time.Hour))
	require.NoError(t, err)
	require.Equal(t, int64(125), got.Tokens, "启用事务必须补齐先前已提交但未启用的写入")
}
