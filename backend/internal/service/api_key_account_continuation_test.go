//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type apiKeyContinuationOwnerRepo struct {
	AccountRepository
	account *Account
	err     error
}

func (r *apiKeyContinuationOwnerRepo) GetByID(context.Context, int64) (*Account, error) {
	if r.err != nil {
		return nil, r.err
	}
	if r.account == nil {
		return nil, nil
	}
	copyAccount := *r.account
	copyAccount.GroupIDs = append([]int64{}, r.account.GroupIDs...)
	return &copyAccount, nil
}

type apiKeyContinuationFixture struct {
	svc   *OpenAIGatewayService
	repo  *apiKeyContinuationOwnerRepo
	store OpenAIWSStateStore
	ctx   context.Context
	group int64
}

func newAPIKeyContinuationFixture(t *testing.T, restricted, snapshot bool) *apiKeyContinuationFixture {
	t.Helper()
	f := &apiKeyContinuationFixture{group: 50, ctx: context.Background()}
	account := &Account{ID: 7, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive,
		Schedulable: true, Concurrency: 1, GroupIDs: []int64{50}, Credentials: map[string]any{"api_key": "fixture"}}
	f.repo = &apiKeyContinuationOwnerRepo{account: account}
	cfg := &config.Config{}
	if snapshot {
		cfg.RunMode = config.RunModeSimple
		cfg.SimpleMode.GroupIsolation = true
	}
	f.svc = &OpenAIGatewayService{cfg: cfg, accountRepo: f.repo, concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{})}
	if snapshot {
		cached := *account
		f.svc.schedulerSnapshot = &SchedulerSnapshotService{cache: &openAISnapshotCacheStub{accountsByID: map[int64]*Account{7: &cached}}}
	}
	if restricted {
		f.ctx = WithAPIKeyGroupConstraint(f.ctx, &APIKey{GroupID: &f.group, AllowedAccountIDs: []int64{7, 8}})
	}
	f.store = f.svc.getOpenAIWSStateStore()
	require.NoError(t, f.store.BindResponseAccount(f.ctx, f.group, "resp_policy_owner", 7, time.Minute))
	return f
}

func (f *apiKeyContinuationFixture) resolve(t *testing.T) *AccountSelectionResult {
	t.Helper()
	ctx, err := f.svc.restrictAPIKeyPreviousResponse(f.ctx, &f.group, "resp_policy_owner")
	require.NoError(t, err)
	selection, err := f.svc.selectAccountByPreviousResponseIDForCapability(ctx, &f.group,
		"resp_policy_owner", "", nil, OpenAIEndpointCapabilityResponses, false)
	require.NoError(t, err)
	return selection
}

func TestAPIKeyAccountContinuationTransientFailureKeepsOwnerAndRecovers(t *testing.T) {
	for _, snapshot := range []bool{false, true} {
		for _, failure := range []string{"account read unavailable", "group changed"} {
			t.Run(failure+"/snapshot="+map[bool]string{false: "off", true: "on"}[snapshot], func(t *testing.T) {
				f := newAPIKeyContinuationFixture(t, true, snapshot)
				if failure == "account read unavailable" {
					f.repo.err = errors.New("fixture temporary database read error")
				} else {
					f.repo.account.GroupIDs = []int64{51}
				}
				require.Nil(t, f.resolve(t), "暂时不可用不得改选其他账号")
				owner, err := f.store.GetResponseAccount(f.ctx, f.group, "resp_policy_owner")
				require.NoError(t, err)
				require.EqualValues(t, 7, owner, "受限续链必须保留原归属")
				f.repo.err, f.repo.account.GroupIDs = nil, []int64{50}
				selection := f.resolve(t)
				require.NotNil(t, selection)
				require.EqualValues(t, 7, selection.Account.ID)
				if selection.ReleaseFunc != nil {
					selection.ReleaseFunc()
				}
			})
		}
	}
}

func TestAPIKeyAccountContinuationUnrestrictedReadFailureKeepsLegacyDeletion(t *testing.T) {
	f := newAPIKeyContinuationFixture(t, false, false)
	f.repo.err = errors.New("fixture temporary database read error")
	require.Nil(t, f.resolve(t))
	owner, err := f.store.GetResponseAccount(f.ctx, f.group, "resp_policy_owner")
	require.NoError(t, err)
	require.Zero(t, owner, "无名单约束的旧续链仍沿用暂态删除语义")
}

func TestAPIKeyAccountContinuationPermanentOwnerRemovalStillDeletesBinding(t *testing.T) {
	for _, snapshot := range []bool{false, true} {
		for _, removed := range []string{"deleted", "disabled"} {
			t.Run(removed+"/snapshot="+map[bool]string{false: "off", true: "on"}[snapshot], func(t *testing.T) {
				f := newAPIKeyContinuationFixture(t, true, snapshot)
				if removed == "deleted" {
					f.repo.err = ErrAccountNotFound
				} else {
					f.repo.account.Status = StatusDisabled
				}
				require.Nil(t, f.resolve(t))
				owner, err := f.store.GetResponseAccount(f.ctx, f.group, "resp_policy_owner")
				require.NoError(t, err)
				require.Zero(t, owner, "永久不可用不能因名单限制保留可用归属")
			})
		}
	}
}
