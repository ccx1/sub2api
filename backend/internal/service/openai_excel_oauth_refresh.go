package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/google/uuid"
)

var excelGrantRefreshLocks sync.Map

func (s *OpenAIExcelOAuthService) lockGrant(ctx context.Context, id int64, wait bool, primary ...bool) (func(), error) {
	key := fmt.Sprintf("openai:excel:account:%d", id)
	if len(primary) > 0 && primary[0] {
		key = OpenAITokenCacheKey(&Account{ID: id})
	}
	actual, _ := excelGrantRefreshLocks.LoadOrStore(key, newContextMutex())
	mu := actual.(*contextMutex)
	if wait {
		if err := mu.Lock(ctx); err != nil {
			return nil, err
		}
	} else {
		select {
		case mu.token <- struct{}{}:
		default:
			return nil, nil
		}
	}
	if s.cache == nil {
		mu.Unlock()
		return nil, errors.New("distributed Excel credential lock is unavailable")
	}
	acquired, err := s.cache.AcquireRefreshLock(ctx, key, 60*time.Second)
	if err != nil || !acquired {
		mu.Unlock()
		if !wait && err == nil {
			return nil, nil
		}
		return nil, errors.New("Excel credential refresh lock is unavailable")
	}
	return func() {
		defer mu.Unlock()
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_ = s.cache.ReleaseRefreshLock(cleanup, key)
	}, nil
}

func (s *OpenAIExcelOAuthService) AccessToken(ctx context.Context, account *Account) (string, error) {
	latest, err := s.accounts.GetByID(ctx, account.ID)
	if err != nil {
		return "", err
	}
	account = latest
	record, grant, err := s.readGrant(ctx, account)
	if err != nil {
		return "", err
	}
	info, _ := validateExcelGrant(account, grant, true)
	if grant[excelAccessTokenRejectedKey] != true && info.ExpiresAt > time.Now().Add(openAITokenRefreshSkew).Unix() {
		return info.AccessToken, nil
	}
	unlock, err := s.lockGrant(ctx, account.ID, true)
	if err != nil {
		return "", err
	}
	defer unlock()
	lockedCtx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	record, grant, err = s.readGrant(lockedCtx, account)
	if err != nil {
		return "", err
	}
	info, _ = validateExcelGrant(account, grant, true)
	if grant[excelAccessTokenRejectedKey] != true && info.ExpiresAt > time.Now().Add(openAITokenRefreshSkew).Unix() {
		return info.AccessToken, nil
	}
	proxy, err := s.resolveProxy(lockedCtx, account)
	if err != nil {
		return "", err
	}
	if s.oauth == nil || s.oauth.oauthClient == nil {
		return "", errors.New("Excel OAuth refresh is unavailable")
	}
	response, err := s.oauth.oauthClient.RefreshTokenWithClientID(lockedCtx, info.RefreshToken, proxy, openai.ExcelClientID)
	if err != nil {
		if isInvalidGrantError(err) {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(lockedCtx), 5*time.Second)
			defer cancel()
			return s.recoverGrantRace(cleanup, account, record, true)
		}
		return "", errors.New("Excel OAuth refresh failed; credentials were retained")
	}
	if response == nil {
		return "", errors.New("Excel OAuth refresh returned no credentials")
	}
	updated := map[string]any{"access_token": response.AccessToken, "refresh_token": info.RefreshToken, "client_id": openai.ExcelClientID}
	if response.RefreshToken != "" {
		updated["refresh_token"] = response.RefreshToken
	}
	if response.IDToken != "" {
		updated["id_token"] = response.IDToken
	} else if info.IDToken != "" {
		updated["id_token"] = info.IDToken
	}
	fresh, err := validateExcelGrant(account, updated, false)
	if err != nil {
		return "", err
	}
	updated = s.oauth.BuildAccountCredentials(fresh)
	replacement, err := s.encodeGrant(account, updated)
	if err != nil {
		return "", err
	}
	saveCtx, saveCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer saveCancel()
	changed, err := s.repo.MutateExcelGrant(saveCtx, OpenAIExcelGrantMutation{AccountID: account.ID, ExpectedRevision: record.Revision, Binding: record.AccountBinding, Record: replacement, State: ExcelBPSGrantState(fresh.ExpiresAt)})
	if err != nil {
		return "", errors.New("Excel credentials could not be saved")
	}
	if !changed {
		return s.recoverGrantRace(saveCtx, account, record, false)
	}
	return fresh.AccessToken, nil
}

func (s *OpenAIExcelOAuthService) recoverGrantRace(ctx context.Context, account *Account, old *OpenAIExcelGrantRecord, invalid bool) (string, error) {
	current, err := s.repo.GetExcelGrant(ctx, account.ID)
	if err != nil {
		return "", errors.New("Excel credentials could not be reread")
	}
	if current != nil && current.Revision != old.Revision {
		_, grant, err := s.readGrant(ctx, account)
		if err != nil {
			return "", err
		}
		info, err := validateExcelGrant(account, grant, false)
		if err == nil && grant[excelAccessTokenRejectedKey] != true {
			return info.AccessToken, nil
		}
		return "", errors.New("Excel grant changed and needs refresh; retry later")
	}
	if invalid {
		changed, err := s.repo.MutateExcelGrant(ctx, OpenAIExcelGrantMutation{AccountID: account.ID, ExpectedRevision: old.Revision, Binding: old.AccountBinding, State: ExcelBPSGrantFailure(""), Ready: false})
		if err != nil {
			return "", errors.New("Excel invalid grant could not be cleared; retry later")
		}
		if !changed {
			return s.recoverGrantRace(ctx, account, old, false)
		}
		return "", errors.New("Excel refresh token is invalid; reauthorization is required")
	}
	return "", errors.New("Excel credentials changed; retry later")
}

func (s *OpenAIExcelOAuthService) RejectAccessToken(ctx context.Context, id int64, used string) error {
	if used == "" {
		return nil
	}
	account, err := s.accounts.GetByID(ctx, id)
	if err != nil {
		return err
	}
	unlock, err := s.lockGrant(ctx, id, false, account.IsExcelOAuth())
	if err != nil || unlock == nil {
		return err
	}
	defer unlock()
	account, err = s.accounts.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if account.IsExcelOAuth() {
		changed, err := s.repo.RejectPrimaryExcelAccessToken(ctx, id, used)
		if err == nil && changed && s.cache != nil {
			err = s.cache.DeleteAccessToken(ctx, OpenAITokenCacheKey(account))
		}
		return err
	}
	record, grant, err := s.readGrant(ctx, account)
	if err != nil {
		return err
	}
	if excelGrantString(grant, "access_token") != used || grant[excelAccessTokenRejectedKey] == true {
		return nil
	}
	grant[excelAccessTokenRejectedKey] = true
	raw, err := json.Marshal(grant)
	if err != nil {
		return err
	}
	ciphertext, err := s.encryptor.Encrypt(string(raw))
	if err != nil {
		return err
	}
	replacement := &OpenAIExcelGrantRecord{Revision: uuid.NewString(), Ciphertext: ciphertext, AccountBinding: record.AccountBinding}
	_, err = s.repo.MutateExcelGrant(ctx, OpenAIExcelGrantMutation{AccountID: id, ExpectedRevision: record.Revision, Binding: record.AccountBinding, Record: replacement, State: ExcelBPSGrantFailure("")})
	return err
}
