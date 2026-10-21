package service

import (
	"context"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAccountTokenGuardLoginSurvivesBrowserDisconnect(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{})
	svc, _, admin := guardLoginService(t, nil, func(w http.ResponseWriter, _ *http.Request) {
		entered <- struct{}{}
		<-release
		_, _ = io.WriteString(w, guardSuccessCredentials)
	})
	ctx, cancel := context.WithCancel(context.Background())
	job, err := svc.StartCredentialLogin(ctx, "user@example.com")
	require.NoError(t, err)
	awaitGuardSignal(t, entered)
	cancel()
	job.Status = "tampered"
	close(release)
	finished := awaitCredentialLogin(t, svc, job.ID)
	require.Equal(t, AccountTokenGuardJobSucceeded, finished.Status)
	require.NotNil(t, admin.input)
}

func TestAccountTokenGuardLoginCancelAndStopPreventAccountCreation(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancel", true: "stop"}[stop], func(t *testing.T) {
			entered, release := make(chan struct{}, 1), make(chan struct{})
			svc, _, admin := guardLoginService(t, nil, func(w http.ResponseWriter, r *http.Request) {
				entered <- struct{}{}
				select {
				case <-release:
				case <-r.Context().Done():
				}
				_, _ = io.WriteString(w, guardSuccessCredentials)
			})
			job, err := svc.StartCredentialLogin(context.Background(), "user@example.com")
			require.NoError(t, err)
			awaitGuardSignal(t, entered)
			if stop {
				svc.Stop()
			} else {
				canceled, ok := svc.CancelCredentialLogin(job.ID)
				require.True(t, ok)
				require.True(t, canceled.CancelRequested)
			}
			close(release)
			finished := awaitCredentialLogin(t, svc, job.ID)
			require.Equal(t, AccountTokenGuardJobCanceled, finished.Status)
			require.Nil(t, admin.input)
		})
	}
}

func TestAccountTokenGuardLoginRejectsChangedCredentialAndAccount(t *testing.T) {
	for _, target := range []string{"credential", "account"} {
		t.Run(target, func(t *testing.T) {
			entered, release := make(chan struct{}, 1), make(chan struct{})
			account := guardTestAccount(1)
			account.Name = "user@example.com"
			svc, accounts, admin := guardLoginService(t, []Account{account}, func(w http.ResponseWriter, _ *http.Request) {
				entered <- struct{}{}
				<-release
				_, _ = io.WriteString(w, guardSuccessCredentials)
			})
			job, err := svc.StartCredentialLogin(context.Background(), "user@example.com")
			require.NoError(t, err)
			awaitGuardSignal(t, entered)
			if target == "credential" {
				cfg := svc.currentConfig()
				cfg.ReloginAccounts[0].Disabled = true
				_, err := svc.SaveConfig(context.Background(), cfg)
				require.NoError(t, err)
			} else {
				accounts.mu.Lock()
				accounts.items[0].UpdatedAt = time.Now().Add(time.Second)
				accounts.mu.Unlock()
			}
			close(release)
			finished := awaitCredentialLogin(t, svc, job.ID)
			require.Equal(t, AccountTokenGuardJobFailed, finished.Status)
			require.Zero(t, accounts.updates)
			require.Nil(t, admin.input)
		})
	}
}

func TestAccountTokenGuardLoginSharesAccountLockWithInspection(t *testing.T) {
	var calls atomic.Int64
	account := guardTestAccount(1)
	account.Name = "user@example.com"
	svc, _, _ := guardLoginService(t, []Account{account}, func(http.ResponseWriter, *http.Request) { calls.Add(1) })
	_, finish, err := svc.beginGuardAccount(context.Background(), account.ID)
	require.NoError(t, err)
	defer finish()
	job, err := svc.StartCredentialLogin(context.Background(), "user@example.com")
	require.NoError(t, err)
	finished := awaitCredentialLogin(t, svc, job.ID)
	require.Equal(t, AccountTokenGuardJobFailed, finished.Status)
	require.Zero(t, calls.Load())
}

func TestAccountTokenGuardLoginPrunesOnlyExpiredJobsDuringPolling(t *testing.T) {
	svc := &AccountTokenGuardService{loginJobs: map[string]*AccountTokenGuardLoginJob{}}
	for i := range 32 {
		id := string(rune('a' + i))
		svc.loginJobs[id] = &AccountTokenGuardLoginJob{ID: id, Status: AccountTokenGuardJobSucceeded,
			expiresAt: time.Now().Add(time.Minute), cancel: func() {}}
	}
	_, ok := svc.CredentialLoginJob("a")
	require.True(t, ok)
	require.Len(t, svc.loginJobs, 32)
	svc.loginJobs["a"].expiresAt = time.Now().Add(-time.Minute)
	_, ok = svc.CredentialLoginJob("a")
	require.False(t, ok)
	require.Len(t, svc.loginJobs, 31)
}
