package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestLotteryPostgresHTTPInvitationRewardsRefreshAndDraw(t *testing.T) {
	client, db := lotteryHTTPDatabase(t)
	ddl, err := migrations.FS.ReadFile("322_lottery_invitation_rewards.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(ddl))
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE user_affiliates(user_id BIGINT PRIMARY KEY REFERENCES users(id),inviter_id BIGINT REFERENCES users(id));
		INSERT INTO users(id,email,balance) VALUES(3,'invited-a@example.test',0),(4,'invited-b@example.test',0);
		INSERT INTO user_affiliates(user_id,inviter_id) VALUES(3,2),(4,2);
		INSERT INTO payment_orders(user_id,order_type,completed_at,amount,pay_amount,fee_rate,refund_amount,status)
		VALUES(3,'balance',NOW(),50,50,0,0,'COMPLETED'),(4,'balance',NOW(),50,50,0,0,'COMPLETED')`)
	require.NoError(t, err)
	svc := lottery.NewService(client, db, nil)
	cfg, err := svc.Config(t.Context())
	require.NoError(t, err)
	cfg.Enabled = true
	cfg.Invitation = lottery.InvitationConfig{Enabled: true, RequiredInvitees: 2, RewardChances: 3, MinRechargeCNY: 50}
	_, err = svc.SaveConfig(t.Context(), 1, *cfg)
	require.NoError(t, err)
	h := NewLotteryHandler(svc)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2}) })
	router.GET("/lottery", h.Current)
	for range 2 {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest("GET", "/lottery?user_id=1", nil))
		require.Equal(t, 200, recorder.Code)
		var envelope struct {
			Code int               `json:"code"`
			Data lottery.UserState `json:"data"`
		}
		require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &envelope))
		require.Zero(t, envelope.Code)
		require.Equal(t, int64(3), envelope.Data.Account.AvailableChances)
		require.Equal(t, int64(3), envelope.Data.Account.Invitation.EarnedChances)
		require.Equal(t, int64(2), envelope.Data.Account.Invitation.RewardedInvitees)
		require.NotContains(t, recorder.Body.String(), "invited-a@example.test")
	}
	batch, err := svc.Draw(t.Context(), 2, "invitation-draw", 1)
	require.NoError(t, err)
	require.Equal(t, int64(2), batch.Account.AvailableChances)
	var grants, credits int64
	var balance, recharge float64
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_invitation_grants WHERE user_id=2`).Scan(&grants))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_invitation_credits WHERE inviter_id=2`).Scan(&credits))
	require.Equal(t, int64(1), grants)
	require.Equal(t, int64(2), credits)
	require.NoError(t, db.QueryRow(`SELECT balance,total_recharged FROM users WHERE id=2`).Scan(&balance, &recharge))
	require.Equal(t, -10.0, balance)
	require.Zero(t, recharge)
}
