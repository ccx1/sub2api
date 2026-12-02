package lottery

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func invitationPostgres(t *testing.T, required, reward int64) (*Service, *sql.DB, Config) {
	t.Helper()
	s, db := postgresService(t)
	_, err := db.Exec(`CREATE TABLE user_affiliates(user_id BIGINT PRIMARY KEY REFERENCES users(id),inviter_id BIGINT REFERENCES users(id))`)
	require.NoError(t, err)
	ddl, err := migrations.FS.ReadFile("322_lottery_invitation_rewards.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(ddl))
	require.NoError(t, err)
	cfg, err := s.Config(t.Context())
	require.NoError(t, err)
	cfg.Enabled = true
	cfg.Invitation = InvitationConfig{Enabled: true, RequiredInvitees: required, RewardChances: reward, MinRechargeCNY: 50}
	cfg, err = s.SaveConfig(t.Context(), 1, *cfg)
	require.NoError(t, err)
	return s, db, *cfg
}

func seedInvitationUser(t *testing.T, db *sql.DB, userID, inviterID int64, paid float64) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO users(id,email,balance,total_recharged) VALUES($1,$2,100,1000)`, userID, fmt.Sprintf("invitee%d@example.test", userID))
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO user_affiliates(user_id,inviter_id) VALUES($1,$2)`, userID, inviterID)
	require.NoError(t, err)
	if paid > 0 {
		_, err = db.Exec(`INSERT INTO payment_orders(user_id,order_type,completed_at,amount,pay_amount,fee_rate,refund_amount,status)
			VALUES($1,'balance',NOW(),$2,$2,0,0,'COMPLETED')`, userID, paid)
		require.NoError(t, err)
	}
}

func invitationTotals(t *testing.T, db *sql.DB, userID int64) (chances, grants, credits int64) {
	t.Helper()
	require.NoError(t, db.QueryRow(`SELECT COALESCE((SELECT granted_chances FROM lottery_accounts WHERE user_id=$1),0)`, userID).Scan(&chances))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_invitation_grants WHERE user_id=$1`, userID).Scan(&grants))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_invitation_credits WHERE inviter_id=$1`, userID).Scan(&credits))
	return
}

func TestPostgresLotteryInvitationGroupsCurrentReplayAndDisablePreserveChances(t *testing.T) {
	s, db, cfg := invitationPostgres(t, 2, 3)
	for _, id := range []int64{10, 11, 12} {
		seedInvitationUser(t, db, id, 2, 50)
	}
	for range 3 {
		state, err := s.Current(t.Context(), 2)
		require.NoError(t, err)
		require.Equal(t, int64(3), state.Account.AvailableChances)
		require.Equal(t, &InvitationProgress{QualifiedInvitees: 3, RewardedInvitees: 2, PendingInvitees: 1, NextInvitees: 1, EarnedChances: 3}, state.Account.Invitation)
	}
	seedInvitationUser(t, db, 13, 2, 50)
	require.NoError(t, s.syncInvitationRewards(t.Context(), 2))
	chances, grants, credits := invitationTotals(t, db, 2)
	require.Equal(t, int64(6), chances)
	require.Equal(t, int64(2), grants)
	require.Equal(t, int64(4), credits)
	cfg.Invitation.Enabled = false
	_, err := s.SaveConfig(t.Context(), 1, cfg)
	require.NoError(t, err)
	state, err := s.Current(t.Context(), 2)
	require.NoError(t, err)
	require.Nil(t, state.Account.Invitation)
	require.Equal(t, int64(6), state.Account.AvailableChances)
	var balance, recharge float64
	require.NoError(t, db.QueryRow(`SELECT balance,total_recharged FROM users WHERE id=2`).Scan(&balance, &recharge))
	require.Equal(t, -10.0, balance)
	require.Zero(t, recharge)
	var manual int64
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_grants`).Scan(&manual))
	require.Zero(t, manual)
}

func TestPostgresLotteryInvitationConcurrentDrawAwardsAndSpendsOnlyOnce(t *testing.T) {
	s, db, _ := invitationPostgres(t, 1, 1)
	seedInvitationUser(t, db, 10, 2, 50)
	var wg sync.WaitGroup
	failures := make([]error, 2)
	for i := range failures {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, failures[i] = s.Draw(context.Background(), 2, fmt.Sprintf("invitation-%d", i), 1)
		}(i)
	}
	wg.Wait()
	success := 0
	for _, err := range failures {
		if err == nil {
			success++
		}
	}
	require.Equal(t, 1, success)
	chances, grants, credits := invitationTotals(t, db, 2)
	require.Equal(t, int64(1), chances)
	require.Equal(t, int64(1), grants)
	require.Equal(t, int64(1), credits)
	var used int64
	require.NoError(t, db.QueryRow(`SELECT used_chances FROM lottery_accounts WHERE user_id=2`).Scan(&used))
	require.Equal(t, int64(1), used)
}

func TestPostgresLotteryInvitationChangedRulesAndInviterCannotReplayInvitees(t *testing.T) {
	s, db, cfg := invitationPostgres(t, 2, 3)
	seedInvitationUser(t, db, 10, 2, 50)
	seedInvitationUser(t, db, 11, 2, 50)
	require.NoError(t, s.syncInvitationRewards(t.Context(), 2))
	cfg.Invitation.RequiredInvitees, cfg.Invitation.RewardChances, cfg.Invitation.MinRechargeCNY = 1, 7, 25
	saved, err := s.SaveConfig(t.Context(), 1, cfg)
	require.NoError(t, err)
	require.NoError(t, s.syncInvitationRewards(t.Context(), 2))
	seedInvitationUser(t, db, 12, 2, 30)
	require.NoError(t, s.syncInvitationRewards(t.Context(), 2))
	chances, grants, credits := invitationTotals(t, db, 2)
	require.Equal(t, int64(10), chances)
	require.Equal(t, int64(2), grants)
	require.Equal(t, int64(3), credits)
	_, err = db.Exec(`UPDATE user_affiliates SET inviter_id=3 WHERE user_id IN (10,11);
		UPDATE payment_orders SET status='REFUNDED',refund_amount=amount,refund_at=NOW() WHERE user_id=12`)
	require.NoError(t, err)
	require.NoError(t, s.syncInvitationRewards(t.Context(), 3))
	otherChances, otherGrants, _ := invitationTotals(t, db, 3)
	require.Zero(t, otherChances)
	require.Zero(t, otherGrants)
	progress, err := s.invitationProgress(t.Context(), 2, *saved)
	require.NoError(t, err)
	require.Equal(t, int64(3), progress.RewardedInvitees)
	require.Equal(t, int64(10), progress.EarnedChances)
	require.Zero(t, progress.QualifiedInvitees)
}

func TestPostgresLotteryInvitationFailureRollsBackAllLedgersAndChances(t *testing.T) {
	for _, table := range []string{"lottery_invitation_grants", "lottery_invitation_credits", "lottery_accounts"} {
		t.Run(table, func(t *testing.T) {
			s, db, _ := invitationPostgres(t, 1, 3)
			seedInvitationUser(t, db, 10, 2, 50)
			_, err := db.Exec(`INSERT INTO lottery_accounts(user_id) VALUES(2);
				CREATE FUNCTION reject_invitation() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'forced invitation failure'; END $$;
				CREATE TRIGGER reject_invitation BEFORE INSERT OR UPDATE ON ` + table + ` FOR EACH ROW EXECUTE FUNCTION reject_invitation()`)
			require.NoError(t, err)
			err = s.syncInvitationRewards(t.Context(), 2)
			require.ErrorContains(t, err, "forced invitation failure")
			chances, grants, credits := invitationTotals(t, db, 2)
			require.Zero(t, chances)
			require.Zero(t, grants)
			require.Zero(t, credits)
			_, err = db.Exec(`DROP TRIGGER reject_invitation ON ` + table)
			require.NoError(t, err)
			require.NoError(t, s.syncInvitationRewards(t.Context(), 2))
			chances, grants, credits = invitationTotals(t, db, 2)
			require.Equal(t, int64(3), chances)
			require.Equal(t, int64(1), grants)
			require.Equal(t, int64(1), credits)
		})
	}
}

func TestPostgresLotteryInvitationOverflowIncludesRechargeQualification(t *testing.T) {
	s, db, _ := invitationPostgres(t, 1, 1)
	seedInvitationUser(t, db, 10, 2, 50)
	_, err := db.Exec(`INSERT INTO lottery_accounts(user_id,granted_chances) VALUES(2,9007199254740990);
		INSERT INTO payment_orders(user_id,order_type,completed_at,amount,pay_amount,fee_rate,refund_amount,status)
		VALUES(2,'balance',NOW(),50,50,0,0,'COMPLETED')`)
	require.NoError(t, err)
	err = s.syncInvitationRewards(t.Context(), 2)
	require.ErrorContains(t, err, "安全整数")
	chances, grants, credits := invitationTotals(t, db, 2)
	require.Equal(t, int64(9007199254740990), chances)
	require.Zero(t, grants)
	require.Zero(t, credits)
}

func TestPostgresLotteryInvitationConcurrentCurrentCommitsMultipleGroupsOnce(t *testing.T) {
	s, db, _ := invitationPostgres(t, 2, 3)
	for id := int64(10); id < 15; id++ {
		seedInvitationUser(t, db, id, 2, 50)
	}
	const requests = 8
	states := make([]*UserState, requests)
	failures := make([]error, requests)
	var wg sync.WaitGroup
	for i := range requests {
		wg.Add(1)
		go func(i int) { defer wg.Done(); states[i], failures[i] = s.Current(context.Background(), 2) }(i)
	}
	wg.Wait()
	for i, err := range failures {
		require.NoError(t, err)
		require.Equal(t, int64(6), states[i].Account.AvailableChances)
		require.Equal(t, int64(4), states[i].Account.Invitation.RewardedInvitees)
		require.Equal(t, int64(1), states[i].Account.Invitation.PendingInvitees)
	}
	chances, grants, credits := invitationTotals(t, db, 2)
	require.Equal(t, int64(6), chances)
	require.Equal(t, int64(1), grants)
	require.Equal(t, int64(4), credits)
}
