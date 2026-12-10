package repository

import (
	"context"
	"database/sql"
	"errors"
	"github.com/shopspring/decimal"
	"math"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// GetAgentBillingTerms captures prices at API-key admission. The request carries
// this immutable snapshot through forwarding and settlement, so later edits do
// not change an in-flight request.
func (r *userGroupRateRepository) GetAgentBillingTerms(ctx context.Context, userID, groupID int64) (*service.AgentBillingSnapshot, error) {
	var terms service.AgentBillingSnapshot
	err := r.db.QueryRowContext(ctx, `
   SELECT a.user_id, agr.group_id, agr.purchase_multiplier::double precision, agr.sell_multiplier::double precision,
          COALESCE(personal.rate_multiplier,g.rate_multiplier)::double precision
   FROM settings feature
   JOIN user_affiliates invitee ON invitee.user_id=$1
   JOIN user_affiliates a ON a.user_id=invitee.inviter_id AND a.is_agent
   JOIN users agent ON agent.id=a.user_id AND agent.deleted_at IS NULL AND agent.status='active'
   JOIN agent_group_rates agr ON agr.agent_user_id=a.user_id AND agr.group_id=$2 AND agr.enabled
   JOIN groups g ON g.id=agr.group_id AND g.deleted_at IS NULL AND g.subscription_type='standard' AND g.exclusive_owner_user_id IS NULL
   LEFT JOIN user_group_rate_multipliers personal ON personal.user_id=$1 AND personal.group_id=g.id AND personal.rate_multiplier IS NOT NULL
   WHERE feature.key='agent_reseller_enabled' AND feature.value='true' AND invitee.user_id<>a.user_id
 `, userID, groupID).Scan(&terms.AgentUserID, &terms.GroupID, &terms.PurchaseMultiplier, &terms.SellMultiplier, &terms.CustomerRateMultiplier)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &terms, nil
}

func (r *userGroupRateRepository) GetAgentSellingMultipliers(ctx context.Context, userID int64) (map[int64]float64, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT agr.group_id,agr.sell_multiplier::double precision FROM user_affiliates ua
 JOIN user_affiliates a ON a.user_id=ua.inviter_id AND a.is_agent
 JOIN users agent ON agent.id=a.user_id AND agent.deleted_at IS NULL AND agent.status='active'
 JOIN agent_group_rates agr ON agr.agent_user_id=a.user_id AND agr.enabled
 JOIN groups g ON g.id=agr.group_id AND g.deleted_at IS NULL AND g.subscription_type='standard' AND g.exclusive_owner_user_id IS NULL
 WHERE ua.user_id=$1 AND ua.user_id<>a.user_id
 AND EXISTS(SELECT 1 FROM settings WHERE key='agent_reseller_enabled' AND value='true')`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[int64]float64{}
	for rows.Next() {
		var id int64
		var rate float64
		if err := rows.Scan(&id, &rate); err != nil {
			return nil, err
		}
		out[id] = rate
	}
	return out, rows.Err()
}

// This is called only after the deduplicated debit was applied in this tx.
// There is deliberately no trigger on usage_logs: a usage log is not proof of payment.
func insertAgentSettlement(ctx context.Context, tx *sql.Tx, cmd *service.UsageBillingCommand) error {
	s := cmd.AgentPricing
	if s == nil {
		return nil
	}
	if !validAgentSettlement(cmd) {
		return service.ErrUsageBillingRequestConflict
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO agent_usage_settlements(request_id,api_key_id,user_id,agent_user_id,group_id,
 actual_cost,purchase_multiplier,sell_multiplier,base_cost,purchase_amount,commission_amount)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, cmd.RequestID, cmd.APIKeyID, cmd.UserID, s.AgentUserID, s.GroupID,
		s.CustomerCost, s.PurchaseMultiplier, s.SellMultiplier, s.BaseCost, s.PurchaseAmount, s.CommissionAmount)
	return err
}

func validAgentSettlement(cmd *service.UsageBillingCommand) bool {
	s := cmd.AgentPricing
	for _, value := range []float64{s.BaseCost, s.CustomerCost, s.PurchaseAmount, s.CommissionAmount, s.PurchaseMultiplier, s.SellMultiplier} {
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			return false
		}
	}
	if cmd.BalanceCost != s.CustomerCost || cmd.SubscriptionCost != 0 || s.AgentUserID <= 0 || s.AgentUserID == cmd.UserID || s.GroupID <= 0 ||
		cmd.APIKeyID <= 0 || cmd.UserID <= 0 || s.PurchaseMultiplier > s.SellMultiplier || s.SellMultiplier > 100 {
		return false
	}
	if usage := cmd.Usage; usage != nil && (usage.GroupID == nil || *usage.GroupID != s.GroupID || usage.UserID != cmd.UserID || usage.APIKeyID != cmd.APIKeyID) {
		return false
	}
	base := decimal.NewFromFloat(s.BaseCost)
	return base.Mul(decimal.NewFromFloat(s.SellMultiplier)).Round(service.UsageBillingMonetaryScale).Equal(decimal.NewFromFloat(s.CustomerCost)) &&
		base.Mul(decimal.NewFromFloat(s.PurchaseMultiplier)).Round(service.UsageBillingMonetaryScale).Equal(decimal.NewFromFloat(s.PurchaseAmount)) &&
		decimal.NewFromFloat(s.PurchaseAmount).Add(decimal.NewFromFloat(s.CommissionAmount)).Equal(decimal.NewFromFloat(s.CustomerCost))
}
