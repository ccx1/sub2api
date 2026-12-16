//go:build unit

package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func pelicanBankTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("REMAINING_TEST_DSN")
	if dsn == "" {
		t.Skip("requires task-owned loopback REMAINING_TEST_DSN")
	}
	require.Contains(t, dsn, "host=127.0.0.1")
	require.Contains(t, dsn, "dbname=sub2api_ranxi_ae_20261213")
	db, _ := remainingPostgresDB(t)
	for _, name := range []string{"343_pelican_question_banks.sql", "344_pelican_question_bank_rounds.sql"} {
		raw, err := os.ReadFile("../../migrations/" + name)
		require.NoError(t, err)
		for range 2 {
			_, err = db.Exec(string(raw))
			require.NoError(t, err)
		}
	}
	return db
}

func pelicanBankRecord(revision int64, prompt string) *service.PelicanQuestionBank {
	return &service.PelicanQuestionBank{Revision: revision, Questions: []service.PelicanQuestionEntry{{ID: "q", Prompt: prompt, Criteria: []string{"two wheels"}}}}
}

func TestPelicanBankPostgresPublishCASAndRoundPersistence(t *testing.T) {
	db := pelicanBankTestDB(t)
	ctx := context.Background()
	repo := NewPelicanQuestionBankRepository(db)
	bank, err := repo.BankAt(ctx, time.Time{})
	require.NoError(t, err)
	require.Nil(t, bank)
	require.NoError(t, repo.Publish(ctx, pelicanBankRecord(1, "one")))
	var wins atomic.Int32
	var wg sync.WaitGroup
	for _, prompt := range []string{"two-a", "two-b"} {
		wg.Go(func() {
			err := repo.Publish(ctx, pelicanBankRecord(2, prompt))
			if err == nil {
				wins.Add(1)
			} else {
				require.ErrorIs(t, err, service.ErrPelicanBankConflict)
			}
		})
	}
	wg.Wait()
	require.EqualValues(t, 1, wins.Load())
	due := time.Now().UTC().Truncate(time.Microsecond)
	bank, err = repo.BankAt(ctx, due)
	require.NoError(t, err)
	require.EqualValues(t, 2, bank.Revision)
	require.NoError(t, repo.Publish(ctx, pelicanBankRecord(3, "three")))
	restarted := NewPelicanQuestionBankRepository(db)
	again, err := restarted.BankAt(ctx, due)
	require.NoError(t, err)
	require.Equal(t, bank, again)
	latest, err := restarted.BankAt(ctx, time.Time{})
	require.NoError(t, err)
	require.EqualValues(t, 3, latest.Revision)
	old, err := repo.BankAt(ctx, due.Add(-time.Hour))
	require.NoError(t, err)
	require.Nil(t, old)
}

func TestPelicanBankPostgresUncommittedPublicationCannotChangeResolvedRound(t *testing.T) {
	db := pelicanBankTestDB(t)
	ctx := context.Background()
	due := time.Now().UTC().Truncate(time.Microsecond)
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	raw, err := json.Marshal(pelicanBankRecord(1, "straddled publication").Questions)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `INSERT INTO pelican_question_banks (revision,published_at,questions) VALUES (1,$1,$2)`, due.Add(-time.Second), raw)
	require.NoError(t, err)
	repo := NewPelicanQuestionBankRepository(db)
	bank, err := repo.BankAt(ctx, due)
	require.NoError(t, err)
	require.Nil(t, bank)
	require.NoError(t, tx.Commit())
	restarted := NewPelicanQuestionBankRepository(db)
	bank, err = restarted.BankAt(ctx, due)
	require.NoError(t, err)
	require.Nil(t, bank, "a committed builtin assignment must survive publication and restart")
}

func TestPelicanBankPostgresConcurrentResolverReadsCommittedWinner(t *testing.T) {
	db := pelicanBankTestDB(t)
	ctx := context.Background()
	due := time.Now().UTC().Truncate(time.Microsecond)
	winner, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = winner.Rollback() }()
	bank, err := assignPelicanBankRound(ctx, winner, due)
	require.NoError(t, err)
	require.Nil(t, bank)
	repo := NewPelicanQuestionBankRepository(db)
	require.NoError(t, repo.Publish(ctx, pelicanBankRecord(1, "new candidate")))
	_, err = db.Exec(`UPDATE pelican_question_banks SET published_at=$1`, due.Add(-time.Second))
	require.NoError(t, err)
	type result struct {
		bank *service.PelicanQuestionBank
		err  error
	}
	done := make(chan result, 1)
	go func() { bank, err := repo.BankAt(ctx, due); done <- result{bank, err} }()
	require.Eventually(t, func() bool {
		var count int
		err := db.QueryRow(`SELECT COUNT(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%INSERT INTO pelican_question_bank_rounds%'`).Scan(&count)
		return err == nil && count > 0
	}, time.Second, 10*time.Millisecond)
	require.NoError(t, winner.Commit())
	got := <-done
	require.NoError(t, got.err)
	require.Nil(t, got.bank, "the losing insert cannot return its own newer candidate")
}

func TestPelicanBankPostgresStorageFailureAndInvalidJSON(t *testing.T) {
	db := pelicanBankTestDB(t)
	ctx := context.Background()
	repo := NewPelicanQuestionBankRepository(db)
	_, err := db.Exec(`INSERT INTO pelican_question_banks(revision,questions) VALUES(1,'[]')`)
	require.Error(t, err)
	_, err = db.Exec(`INSERT INTO pelican_question_banks(revision,questions) VALUES(0,'[{}]')`)
	require.Error(t, err)
	require.NoError(t, repo.Publish(ctx, pelicanBankRecord(1, strings.Repeat("x", 5))))
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = repo.BankAt(cancelled, time.Now())
	require.Error(t, err)
}
