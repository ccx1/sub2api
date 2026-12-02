package lottery

import (
	"context"

	"github.com/shopspring/decimal"
)

type invitationQualification struct {
	Qualified int64
	Pending   []int64
}

func (s *Service) qualifiedInvitees(ctx context.Context, userID int64, cfg Config) (invitationQualification, error) {
	query := `SELECT a.user_id,c.invitee_id IS NOT NULL,p.amount::text,p.pay_amount::text,p.fee_rate::text,
		p.refund_amount::text,p.status,p.refund_at,p.provider_snapshot
		FROM user_affiliates a JOIN users u ON u.id=a.user_id
		JOIN payment_orders p ON p.user_id=a.user_id
		LEFT JOIN lottery_invitation_credits c ON c.invitee_id=a.user_id
		WHERE a.inviter_id=$1 AND a.user_id<>$1 AND u.deleted_at IS NULL AND u.status='active'
		AND p.order_type='balance' AND p.completed_at IS NOT NULL`
	args := []any{userID}
	if cfg.RechargeBasis == "period" {
		query += " AND p.completed_at >= $2"
		args = append(args, cfg.StartsAt)
		if cfg.EndsAt != nil {
			query += " AND p.completed_at < $3"
			args = append(args, cfg.EndsAt)
		}
	}
	query += " ORDER BY a.user_id"
	rows, err := s.conn(ctx).QueryContext(ctx, query, args...)
	if err != nil {
		return invitationQualification{}, err
	}
	defer rows.Close()
	threshold := decimal.NewFromFloat(cfg.Invitation.MinRechargeCNY).Mul(decimal.NewFromInt(100)).IntPart()
	var out invitationQualification
	var currentID, total int64
	var credited bool
	collect := func() {
		if currentID > 0 && total >= threshold {
			out.Qualified++
			if !credited {
				out.Pending = append(out.Pending, currentID)
			}
		}
	}
	for rows.Next() {
		var id int64
		var paid bool
		var order rechargeOrder
		if err = rows.Scan(&id, &paid, &order.Amount, &order.Pay, &order.Fee, &order.Refund, &order.Status, &order.RefundAt, &order.Snapshot); err != nil {
			return invitationQualification{}, err
		}
		if id != currentID {
			collect()
			currentID, total, credited = id, 0, paid
		}
		cents, valid := qualificationCents(order)
		if !valid {
			continue
		}
		if cents > 9007199254740991-total {
			return invitationQualification{}, invalid("受邀用户累计充值超出安全范围")
		}
		total += cents
	}
	if err = rows.Err(); err != nil {
		return invitationQualification{}, err
	}
	collect()
	return out, nil
}

func (s *Service) invitationProgress(ctx context.Context, userID int64, cfg Config) (*InvitationProgress, error) {
	if !cfg.Invitation.Enabled {
		return nil, nil
	}
	if err := validateInvitationConfig(cfg.Invitation); err != nil {
		return nil, err
	}
	qualified, err := s.qualifiedInvitees(ctx, userID, cfg)
	if err != nil {
		return nil, err
	}
	progress := &InvitationProgress{QualifiedInvitees: qualified.Qualified, PendingInvitees: int64(len(qualified.Pending))}
	progress.NextInvitees = max(0, cfg.Invitation.RequiredInvitees-progress.PendingInvitees)
	err = one(ctx, s.conn(ctx), `SELECT COALESCE(SUM(qualified_invitees),0),COALESCE(SUM(count),0)
		FROM lottery_invitation_grants WHERE user_id=$1`, []any{userID}, &progress.RewardedInvitees, &progress.EarnedChances)
	return progress, err
}
