package service

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"
)

// 登录任务只返回操作结果，不向浏览器返回密码、2FA 或新令牌。
type AccountTokenGuardLoginJob struct {
	ID              string `json:"id"`
	Email           string `json:"email"`
	Status          string `json:"status"`
	AccountID       int64  `json:"account_id,omitempty"`
	Created         bool   `json:"created"`
	Error           string `json:"error,omitempty"`
	CancelRequested bool   `json:"cancel_requested,omitempty"`
	cancel          context.CancelFunc
	expiresAt       time.Time
}

func (s *AccountTokenGuardService) StartCredentialLogin(ctx context.Context, email string) (*AccountTokenGuardLoginJob, error) {
	if _, restricted := ObserverGroupIDs(ctx); restricted {
		return nil, ErrObserverScope
	}
	email = strings.ToLower(strings.TrimSpace(email))
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 320 {
		return nil, errors.New("请填写有效的邮箱")
	}
	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return nil, errors.New("无法读取凭证守护配置")
	}
	entry, ok := findGuardReloginAccount(cfg, email)
	if !ok || strings.TrimSpace(entry.Password) == "" {
		return nil, errors.New("请先保存该邮箱的登录凭证")
	}
	if !entry.IsActiveAt(time.Now().Unix()) {
		return nil, errors.New("该凭据已停用或已过期")
	}
	if cfg.ActivationMode != AccountTokenGuardModeBuiltin {
		if err := validateGuardHTTPURL(cfg.ReloginEndpoint, "relogin_endpoint"); err != nil {
			return nil, err
		}
	}
	return s.startCredentialLoginJob(ctx, cfg, entry)
}

func (s *AccountTokenGuardService) startCredentialLoginJob(ctx context.Context, cfg AccountTokenGuardConfig, entry AccountTokenGuardReloginAccount) (*AccountTokenGuardLoginJob, error) {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	if s.stopped {
		return nil, errors.New("凭证守护服务已停止")
	}
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	s.pruneCredentialLogins(time.Now())
	s.evictCompletedCredentialLogin()
	for _, job := range s.loginJobs {
		if job.Email == entry.Email && job.Status == AccountTokenGuardJobRunning {
			return nil, ErrAccountTokenGuardBusy
		}
	}
	if len(s.loginJobs) >= 32 {
		return nil, errors.New("登录任务过多，请稍后重试")
	}
	if s.loginJobs == nil {
		s.loginJobs = make(map[string]*AccountTokenGuardLoginJob)
	}
	loginCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Minute)
	job := &AccountTokenGuardLoginJob{ID: guardRandomID(), Email: entry.Email,
		Status: AccountTokenGuardJobRunning, cancel: cancel, expiresAt: time.Now().Add(30 * time.Minute)}
	s.loginJobs[job.ID] = job
	s.wg.Add(1)
	go s.runCredentialLoginJob(loginCtx, cfg, entry, job)
	return credentialLoginSnapshot(job), nil
}

func (s *AccountTokenGuardService) runCredentialLoginJob(ctx context.Context, cfg AccountTokenGuardConfig, entry AccountTokenGuardReloginAccount, job *AccountTokenGuardLoginJob) {
	defer s.wg.Done()
	defer job.cancel()
	id, created, err := s.loginCredential(ctx, cfg, entry)
	if err != nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	job.Status, job.AccountID, job.Created = AccountTokenGuardJobSucceeded, id, created
	if err != nil {
		job.Status, job.Error = AccountTokenGuardJobFailed, err.Error()
		if errors.Is(err, context.Canceled) {
			job.Status, job.Error = AccountTokenGuardJobCanceled, ""
		}
	}
}

func credentialLoginSnapshot(job *AccountTokenGuardLoginJob) *AccountTokenGuardLoginJob {
	copy := *job
	copy.cancel = nil
	return &copy
}

func (s *AccountTokenGuardService) CredentialLoginJob(id string) (*AccountTokenGuardLoginJob, bool) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	s.pruneCredentialLogins(time.Now())
	job, ok := s.loginJobs[id]
	if !ok {
		return nil, false
	}
	return credentialLoginSnapshot(job), true
}

// 完成的任务保留半小时供页面查询；达到容量时淘汰最早的完成任务。
func (s *AccountTokenGuardService) pruneCredentialLogins(now time.Time) {
	for id, job := range s.loginJobs {
		if !job.expiresAt.After(now) {
			job.cancel()
			delete(s.loginJobs, id)
			continue
		}
	}
}

func (s *AccountTokenGuardService) evictCompletedCredentialLogin() {
	var oldest *AccountTokenGuardLoginJob
	for _, job := range s.loginJobs {
		if job.Status != AccountTokenGuardJobRunning && (oldest == nil || job.expiresAt.Before(oldest.expiresAt)) {
			oldest = job
		}
	}
	if len(s.loginJobs) >= 32 && oldest != nil {
		delete(s.loginJobs, oldest.ID)
	}
}

func (s *AccountTokenGuardService) CancelCredentialLogin(id string) (*AccountTokenGuardLoginJob, bool) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	job, ok := s.loginJobs[id]
	if !ok {
		return nil, false
	}
	if job.Status == AccountTokenGuardJobRunning {
		job.CancelRequested = true
		job.cancel()
	}
	return credentialLoginSnapshot(job), true
}

func (s *AccountTokenGuardService) cancelCredentialLogins() {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	for _, job := range s.loginJobs {
		job.cancel()
	}
}
