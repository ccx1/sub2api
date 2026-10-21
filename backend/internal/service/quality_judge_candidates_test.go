package service

import (
	"context"
	"fmt"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestQualityJudgeContinuesPastRejectedRoutes(t *testing.T) {
	svc, cfg, accounts, slots := judgeFixture()
	accounts.accounts = nil
	for id := int64(1); id <= 5; id++ {
		accounts.accounts = append(accounts.accounts, Account{ID: id, Status: StatusActive, Schedulable: true})
	}
	var called []int64
	svc.request = func(_ context.Context, id int64, _, _ string) (string, error) {
		called = append(called, id)
		if id == 4 {
			return "", fmt.Errorf("API returned 404: model is not available for this group")
		}
		if id < 5 {
			return "", fmt.Errorf("servers overloaded")
		}
		return `{"verdict":"correct","reason":"equivalent"}`, nil
	}
	result := svc.Judge(context.Background(), 1, cfg, "21")
	require.Equal(t, "correct", result.Verdict)
	require.Equal(t, []int64{2, 3, 4, 5}, called)
	require.Equal(t, called, slots.released)
}

func TestQualityJudgeDiversifiesRoutesAndRetainsPeerCredentials(t *testing.T) {
	svc, cfg, accounts, slots := judgeFixture()
	accounts.accounts = nil
	for i, endpoint := range []string{"https://a.example/v1", "https://a.example/v1/", "https://b.example/v1", "https://c.example/v1"} {
		accounts.accounts = append(accounts.accounts, Account{
			ID: int64(i + 10), Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
			Status: StatusActive, Schedulable: true, Priority: i,
			Credentials: map[string]any{"base_url": endpoint},
		})
	}
	var called []int64
	svc.request = func(_ context.Context, id int64, _, _ string) (string, error) {
		called = append(called, id)
		if id != 11 {
			return "", fmt.Errorf("model unavailable")
		}
		return `{"verdict":"correct","reason":"equivalent"}`, nil
	}
	result := svc.Judge(context.Background(), 1, cfg, "21")
	require.Equal(t, "correct", result.Verdict)
	require.Equal(t, []int64{10, 12, 13, 11}, called)
	require.Equal(t, called, slots.released)
	require.Equal(t, int64(11), accounts.accounts[1].ID, "do not reorder repository-owned storage")
}

func TestQualityJudgeExhaustionAttemptsEachAccountOnce(t *testing.T) {
	svc, cfg, accounts, slots := judgeFixture()
	accounts.accounts = append(accounts.accounts, accounts.accounts[1])
	svc.request = func(context.Context, int64, string, string) (string, error) {
		return "", fmt.Errorf("model unavailable")
	}
	result := svc.Judge(context.Background(), 1, cfg, "21")
	require.Equal(t, "unknown", result.Verdict)
	require.Equal(t, "judge_request_failed", result.Reason)
	require.Equal(t, []int64{2, 3}, slots.acquired)
	require.Equal(t, slots.acquired, slots.released)
}

func TestQualityJudgeCancellationAndAttemptDeadline(t *testing.T) {
	t.Run("already cancelled", func(t *testing.T) {
		svc, cfg, _, slots := judgeFixture()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		svc.request = func(context.Context, int64, string, string) (string, error) {
			t.Fatal("cancelled judge must not send requests")
			return "", nil
		}
		require.Equal(t, "unknown", svc.Judge(ctx, 1, cfg, "21").Verdict)
		require.Empty(t, slots.acquired)
	})
	t.Run("cancel during request", func(t *testing.T) {
		svc, cfg, _, slots := judgeFixture()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var attempt context.Context
		svc.request = func(ctx context.Context, _ int64, _, _ string) (string, error) {
			attempt = ctx
			deadline, ok := ctx.Deadline()
			require.True(t, ok)
			require.LessOrEqual(t, time.Until(deadline), 30*time.Second)
			cancel()
			return "", ctx.Err()
		}
		require.Equal(t, "unknown", svc.Judge(ctx, 1, cfg, "21").Verdict)
		require.Equal(t, []int64{2}, slots.acquired)
		require.Equal(t, slots.acquired, slots.released)
		require.ErrorIs(t, attempt.Err(), context.Canceled)
	})
}
