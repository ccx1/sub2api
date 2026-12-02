package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/dgraph-io/ristretto"
	"github.com/stretchr/testify/require"
)

type lotterySubscriptionGroups struct {
	groupRepoNoop
	t     *testing.T
	tx    *ent.Tx
	group *Group
	err   error
	calls int
}

func (r *lotterySubscriptionGroups) GetByID(ctx context.Context, id int64) (*Group, error) {
	r.calls++
	require.Same(r.t, r.tx, ent.TxFromContext(ctx))
	require.Equal(r.t, int64(13), id)
	return r.group, r.err
}

// 仓储替身只保存订阅状态；期限计算、续期与缓存时序均执行真实服务逻辑。
type lotterySubscriptionRepo struct {
	userSubRepoNoop
	t              *testing.T
	tx             *ent.Tx
	current        *UserSubscription
	creates, locks int
}

func (r *lotterySubscriptionRepo) check(ctx context.Context) {
	require.Same(r.t, r.tx, ent.TxFromContext(ctx))
}
func (r *lotterySubscriptionRepo) GetByUserIDAndGroupID(ctx context.Context, userID, groupID int64) (*UserSubscription, error) {
	r.check(ctx)
	require.Equal(r.t, int64(7), userID)
	require.Equal(r.t, int64(13), groupID)
	if r.current == nil {
		return nil, ErrSubscriptionNotFound
	}
	value := *r.current
	return &value, nil
}
func (r *lotterySubscriptionRepo) Create(ctx context.Context, sub *UserSubscription) error {
	r.check(ctx)
	require.Nil(r.t, r.current)
	r.creates++
	sub.ID = 42
	value := *sub
	r.current = &value
	return nil
}
func (r *lotterySubscriptionRepo) GetByID(ctx context.Context, id int64) (*UserSubscription, error) {
	r.check(ctx)
	require.NotNil(r.t, r.current)
	require.Equal(r.t, int64(42), id)
	value := *r.current
	return &value, nil
}
func (r *lotterySubscriptionRepo) GetByIDForUpdate(ctx context.Context, id int64) (*UserSubscription, error) {
	r.check(ctx)
	r.locks++
	return r.GetByID(ctx, id)
}
func (r *lotterySubscriptionRepo) ExtendExpiry(ctx context.Context, id int64, expires time.Time) error {
	r.check(ctx)
	require.Equal(r.t, int64(42), id)
	r.current.ExpiresAt = expires
	return nil
}
func (r *lotterySubscriptionRepo) UpdateStatus(ctx context.Context, id int64, status string) error {
	r.check(ctx)
	require.Equal(r.t, int64(42), id)
	r.current.Status = status
	return nil
}
func (r *lotterySubscriptionRepo) UpdateNotes(ctx context.Context, id int64, notes string) error {
	r.check(ctx)
	require.Equal(r.t, int64(42), id)
	r.current.Notes = notes
	return nil
}
func (r *lotterySubscriptionRepo) Update(ctx context.Context, sub *UserSubscription) error {
	r.check(ctx)
	require.Equal(r.t, int64(42), sub.ID)
	value := *sub
	r.current = &value
	return nil
}

type lotterySubscriptionHarness struct {
	client        *ent.Client
	tx            *ent.Tx
	ctx           context.Context
	mock          sqlmock.Sqlmock
	groups        *lotterySubscriptionGroups
	repo          *lotterySubscriptionRepo
	subscriptions *SubscriptionService
	rewards       *LotteryRewards
}

func newLotterySubscriptionHarness(t *testing.T) *lotterySubscriptionHarness {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	mock.ExpectBegin()
	tx, err := client.Tx(context.Background())
	require.NoError(t, err)
	groups := &lotterySubscriptionGroups{t: t, tx: tx, group: &Group{ID: 13, Name: "真实订阅组", SubscriptionType: SubscriptionTypeSubscription, Status: StatusActive}}
	repo := &lotterySubscriptionRepo{t: t, tx: tx}
	subs := NewSubscriptionService(groups, repo, nil, client, nil)
	cache, err := ristretto.NewCache(&ristretto.Config{NumCounters: 1000, MaxCost: 100, BufferItems: 64})
	require.NoError(t, err)
	subs.subCacheL1 = cache
	require.True(t, cache.Set(subCacheKey(7, 13), &UserSubscription{ID: 99}, 1))
	cache.Wait()
	h := &lotterySubscriptionHarness{client: client, tx: tx, ctx: ent.NewTxContext(context.Background(), tx), mock: mock, groups: groups, repo: repo, subscriptions: subs, rewards: NewLotteryRewards(client, groups, subs, nil, nil)}
	t.Cleanup(func() { require.NoError(t, mock.ExpectationsWereMet()); cache.Close(); subs.Stop(); _ = db.Close() })
	return h
}

func lotterySubscriptionPrize() lottery.Prize {
	id := int64(13)
	return lottery.Prize{ID: "seven-days", Name: "7 天订阅", Type: lottery.PrizeSubscription, GroupID: &id, Days: 7}
}

func (h *lotterySubscriptionHarness) commitAndCheckCache(t *testing.T) {
	t.Helper()
	h.subscriptions.subCacheL1.Wait()
	_, exists := h.subscriptions.subCacheL1.Get(subCacheKey(7, 13))
	require.True(t, exists, "owning transaction must not evict caches before commit")
	h.mock.ExpectCommit()
	require.NoError(t, h.tx.Commit())
	h.rewards.AfterCommit(context.Background(), 7, []lottery.Prize{lotterySubscriptionPrize()})
	_, exists = h.subscriptions.subCacheL1.Get(subCacheKey(7, 13))
	require.False(t, exists, "cache must be evicted after committed rewards")
}

func TestLotterySubscriptionCreatesExactlySevenDaysInOwningTransaction(t *testing.T) {
	h := newLotterySubscriptionHarness(t)
	prize := lotterySubscriptionPrize()
	validated, err := h.rewards.ValidatePrize(h.ctx, prize)
	require.NoError(t, err)
	require.Equal(t, "真实订阅组", validated.GroupName)
	require.NoError(t, h.rewards.Grant(h.ctx, lottery.RewardGrant{UserID: 7, Prize: prize, Source: "draw:1"}))
	sub := h.repo.current
	require.NotNil(t, sub)
	require.Equal(t, 1, h.repo.creates)
	require.Zero(t, h.repo.locks)
	require.Equal(t, int64(7), sub.UserID)
	require.Equal(t, int64(13), sub.GroupID)
	require.Equal(t, SubscriptionStatusActive, sub.Status)
	require.True(t, sub.ExpiresAt.Equal(sub.StartsAt.AddDate(0, 0, 7)), "reward must not fall back to 30 days")
	require.Nil(t, sub.AssignedBy)
	require.Equal(t, "lottery:draw:1", sub.Notes)
	require.GreaterOrEqual(t, h.groups.calls, 3)
	h.commitAndCheckCache(t)
}

func TestLotterySubscriptionExistingTermAddsSevenDaysPerReward(t *testing.T) {
	h := newLotterySubscriptionHarness(t)
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	h.subscriptions.now = func() time.Time { return now }
	initialExpiry := now.AddDate(0, 0, 20)
	h.repo.current = &UserSubscription{ID: 42, UserID: 7, GroupID: 13, StartsAt: now.AddDate(0, 0, -10), ExpiresAt: initialExpiry, Status: SubscriptionStatusActive, Notes: "原订阅", DailyUsageUSD: 5}
	for _, source := range []string{"draw:1", "draw:2"} {
		require.NoError(t, h.rewards.Grant(h.ctx, lottery.RewardGrant{UserID: 7, Prize: lotterySubscriptionPrize(), Source: source}))
	}
	require.Equal(t, initialExpiry.AddDate(0, 0, 14), h.repo.current.ExpiresAt)
	require.Equal(t, 2, h.repo.locks)
	require.Zero(t, h.repo.creates)
	require.Equal(t, 5.0, h.repo.current.DailyUsageUSD)
	require.Contains(t, h.repo.current.Notes, "原订阅\nlottery:draw:1\nlottery:draw:2")
	h.commitAndCheckCache(t)
}

func TestLotterySubscriptionExpiredTermRestartsAtSevenDays(t *testing.T) {
	h := newLotterySubscriptionHarness(t)
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	h.subscriptions.now = func() time.Time { return now }
	h.repo.current = &UserSubscription{ID: 42, UserID: 7, GroupID: 13, StartsAt: now.AddDate(0, 0, -40), ExpiresAt: now.AddDate(0, 0, -10), Status: SubscriptionStatusExpired, DailyUsageUSD: 5}
	require.NoError(t, h.rewards.Grant(h.ctx, lottery.RewardGrant{UserID: 7, Prize: lotterySubscriptionPrize(), Source: "draw:3"}))
	require.Equal(t, now, h.repo.current.StartsAt)
	require.Equal(t, now.AddDate(0, 0, 7), h.repo.current.ExpiresAt)
	require.Equal(t, SubscriptionStatusActive, h.repo.current.Status)
	require.Zero(t, h.repo.current.DailyUsageUSD)
	h.commitAndCheckCache(t)
}

func TestLotterySubscriptionRejectsInvalidEntitlementsBeforeRepositoryWrites(t *testing.T) {
	owner := int64(7)
	tests := []struct {
		name   string
		mutate func(*lotterySubscriptionHarness, *lottery.Prize)
	}{
		{"zero days", func(_ *lotterySubscriptionHarness, p *lottery.Prize) { p.Days = 0 }},
		{"nil group", func(_ *lotterySubscriptionHarness, p *lottery.Prize) { p.GroupID = nil }},
		{"group lookup error", func(h *lotterySubscriptionHarness, _ *lottery.Prize) { h.groups.err = errors.New("missing group") }},
		{"inactive group", func(h *lotterySubscriptionHarness, _ *lottery.Prize) { h.groups.group.Status = StatusDisabled }},
		{"balance group", func(h *lotterySubscriptionHarness, _ *lottery.Prize) {
			h.groups.group.SubscriptionType = SubscriptionTypeStandard
		}},
		{"owned group", func(h *lotterySubscriptionHarness, _ *lottery.Prize) { h.groups.group.ExclusiveOwnerUserID = &owner }},
		{"shared pool", func(h *lotterySubscriptionHarness, _ *lottery.Prize) { h.groups.group.IsSharedPool = true }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newLotterySubscriptionHarness(t)
			prize := lotterySubscriptionPrize()
			tt.mutate(h, &prize)
			require.Error(t, h.rewards.Grant(h.ctx, lottery.RewardGrant{UserID: 7, Prize: prize}))
			require.Nil(t, h.repo.current)
			require.Zero(t, h.repo.creates)
			require.Zero(t, h.repo.locks)
			h.mock.ExpectRollback()
			require.NoError(t, h.tx.Rollback())
		})
	}
}

func TestLotterySubscriptionRejectsGrantOutsideTransaction(t *testing.T) {
	r := &LotteryRewards{}
	require.ErrorContains(t, r.Grant(context.Background(), lottery.RewardGrant{UserID: 7, Prize: lotterySubscriptionPrize()}), "owning transaction")
}
