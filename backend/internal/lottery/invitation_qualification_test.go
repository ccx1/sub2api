package lottery

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLotteryInvitationConfigValidation(t *testing.T) {
	require.NoError(t, validateInvitationConfig(InvitationConfig{}))
	valid := InvitationConfig{Enabled: true, RequiredInvitees: 1, RewardChances: 10000, MinRechargeCNY: .01}
	require.NoError(t, validateInvitationConfig(valid))
	for _, name := range []string{"zero-required", "negative-required", "large-required", "zero-reward", "large-reward", "zero-minimum", "negative-minimum", "large-minimum", "fraction-minimum", "nan", "infinity"} {
		t.Run(name, func(t *testing.T) {
			cfg := valid
			switch name {
			case "zero-required":
				cfg.RequiredInvitees = 0
			case "negative-required":
				cfg.RequiredInvitees = -1
			case "large-required":
				cfg.RequiredInvitees = 10001
			case "zero-reward":
				cfg.RewardChances = 0
			case "large-reward":
				cfg.RewardChances = 10001
			case "zero-minimum":
				cfg.MinRechargeCNY = 0
			case "negative-minimum":
				cfg.MinRechargeCNY = -1
			case "large-minimum":
				cfg.MinRechargeCNY = 1e12 + 1
			case "fraction-minimum":
				cfg.MinRechargeCNY = .001
			case "nan":
				cfg.MinRechargeCNY = math.NaN()
			case "infinity":
				cfg.MinRechargeCNY = math.Inf(1)
			}
			require.Error(t, validateInvitationConfig(cfg))
		})
	}
	valid.MinRechargeCNY = 1e12
	require.NoError(t, validateInvitationConfig(valid))
}

func TestLotteryInvitationRewardsRequireTransactionAndDisabledProgressDoesNotQuery(t *testing.T) {
	s, _, _ := testService(t)
	cfg := purchaseConfig()
	cfg.Invitation = InvitationConfig{Enabled: true, RequiredInvitees: 1, RewardChances: 1, MinRechargeCNY: 50}
	require.ErrorContains(t, s.awardInvitationRewards(t.Context(), 2, cfg), "owning transaction")
	cfg.Invitation.Enabled = false
	progress, err := s.invitationProgress(t.Context(), 2, cfg)
	require.NoError(t, err)
	require.Nil(t, progress)
}

func TestPostgresLotteryInvitationQualificationUsesPrincipalAndDirectActiveInvitees(t *testing.T) {
	s, db, cfg := invitationPostgres(t, 100, 1)
	for id := int64(10); id <= 22; id++ {
		inviter := int64(2)
		if id == 22 {
			inviter = 10
		}
		seedInvitationUser(t, db, id, inviter, 0)
	}
	_, err := db.Exec(`INSERT INTO user_affiliates(user_id,inviter_id) VALUES(2,2);
		UPDATE users SET status='disabled' WHERE id=20;
		UPDATE users SET deleted_at=NOW() WHERE id=21;
		INSERT INTO payment_orders(user_id,order_type,completed_at,amount,pay_amount,fee_rate,refund_amount,status,refund_at,provider_snapshot) VALUES
		(11,'balance',NOW(),200,30,0,0,'COMPLETED',NULL,NULL),
		(12,'balance',NOW(),200,51.52,3,0,'COMPLETED',NULL,NULL),
		(13,'balance',NOW(),100,100,0,100,'REFUNDED',NOW(),NULL),
		(14,'balance',NOW(),200,100,0,150,'PARTIALLY_REFUNDED',NOW(),NULL),
		(15,'balance',NOW(),100,100,0,0,'COMPLETED',NULL,'{"currency":"USD"}'),
		(16,'balance',NOW(),100,100,0,0,'COMPLETED',NULL,'{"currency":"USD","lottery_qualification":{"version":1,"currency":"USD","principal_cny":"720.00","principal":"100","cny_rate":"7.2"}}'),
		(17,'subscription',NOW(),100,100,0,0,'COMPLETED',NULL,NULL),
		(18,'balance',NULL,100,100,0,0,'PAID',NULL,NULL),
		(19,'balance',NOW(),100,50,0,100,'REFUND_REQUESTED',NULL,NULL),
		(20,'balance',NOW(),100,100,0,0,'COMPLETED',NULL,NULL),
		(21,'balance',NOW(),100,100,0,0,'COMPLETED',NULL,NULL),
		(22,'balance',NOW(),100,100,0,0,'COMPLETED',NULL,NULL),
		(2,'balance',NOW(),100,100,0,0,'COMPLETED',NULL,NULL)`)
	require.NoError(t, err)
	qualification, err := s.qualifiedInvitees(t.Context(), 2, cfg)
	require.NoError(t, err)
	require.Equal(t, int64(3), qualification.Qualified)
	require.Equal(t, []int64{12, 16, 19}, qualification.Pending)
	require.NoError(t, s.syncInvitationRewards(t.Context(), 2))
	progress, err := s.invitationProgress(t.Context(), 2, cfg)
	require.NoError(t, err)
	require.Equal(t, int64(97), progress.NextInvitees)
	require.Zero(t, progress.EarnedChances)
}

func TestPostgresLotteryInvitationPeriodUsesCompletedWindowAndSumsPayments(t *testing.T) {
	s, db, cfg := invitationPostgres(t, 1, 2)
	for _, id := range []int64{10, 11, 12} {
		seedInvitationUser(t, db, id, 2, 0)
	}
	start, end := s.now().AddDate(0, 0, -1), s.now().AddDate(0, 0, 1)
	cfg.StartsAt, cfg.EndsAt, cfg.RechargeBasis = &start, &end, "period"
	_, err := db.Exec(`INSERT INTO payment_orders(user_id,order_type,completed_at,amount,pay_amount,fee_rate,refund_amount,status) VALUES
		(10,'balance',NOW()-INTERVAL '2 days',100,100,0,0,'COMPLETED'),
		(11,'balance',NOW(),25,25,0,0,'COMPLETED'),(11,'balance',NOW(),25,25,0,0,'COMPLETED'),
		(12,'balance',NOW()+INTERVAL '2 days',100,100,0,0,'COMPLETED')`)
	require.NoError(t, err)
	qualification, err := s.qualifiedInvitees(t.Context(), 2, cfg)
	require.NoError(t, err)
	require.Equal(t, []int64{11}, qualification.Pending)
}

func TestPostgresLotteryInvitationActivityWindowDoesNotGrantUntilReady(t *testing.T) {
	for _, name := range []string{"not-started", "ended", "disabled"} {
		t.Run(name, func(t *testing.T) {
			s, db, cfg := invitationPostgres(t, 1, 2)
			seedInvitationUser(t, db, 10, 2, 50)
			when := s.now().AddDate(0, 0, 1)
			switch name {
			case "not-started":
				cfg.StartsAt = &when
			case "ended":
				when = s.now().AddDate(0, 0, -1)
				cfg.EndsAt = &when
			case "disabled":
				cfg.Enabled = false
			}
			// 隔离夹具模拟活动时间边界，不改已锁定资格规则的应用行为。
			raw, err := json.Marshal(cfg)
			require.NoError(t, err)
			_, err = db.Exec(`UPDATE lottery_config SET config=$1 WHERE id=1`, string(raw))
			require.NoError(t, err)
			require.NoError(t, s.syncInvitationRewards(t.Context(), 2))
			chances, grants, credits := invitationTotals(t, db, 2)
			require.Zero(t, chances)
			require.Zero(t, grants)
			require.Zero(t, credits)
		})
	}
}
