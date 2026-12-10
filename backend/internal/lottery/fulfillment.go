package lottery

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

const drawColumns = `id,batch_id,user_id,masked_account,drawn_at,prize,won,status,error,config_version`

func scanDraw(rows *sql.Rows) (DrawRecord, error) {
	var record DrawRecord
	var raw []byte
	err := rows.Scan(&record.ID, &record.BatchID, &record.UserID, &record.MaskedAccount, &record.DrawnAt, &raw, &record.Won, &record.Status, &record.Error, &record.ConfigVersion)
	if err == nil {
		err = json.Unmarshal(raw, &record.Prize)
		if record.Prize.Type == PrizeFragment {
			record.Prize.FragmentID, record.Prize.FragmentName = fragmentIdentity(record.Prize.FragmentID, record.Prize.FragmentName)
		}
	}
	return record, err
}

func (s *Service) drawRecord(ctx context.Context, id int64, lock bool) (*DrawRecord, error) {
	query := `SELECT ` + drawColumns + ` FROM lottery_draws WHERE id=$1`
	if lock {
		query += " FOR UPDATE"
	}
	rows, err := s.conn(ctx).QueryContext(ctx, query, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err = rows.Err(); err != nil {
			return nil, err
		}
		return nil, missing()
	}
	record, err := scanDraw(rows)
	return &record, err
}

func (s *Service) grantDraw(ctx context.Context, record *DrawRecord, actor int64, manual bool) error {
	if record.Status != "pending" {
		return nil
	}
	if record.Prize.Type == PrizeCustom && !manual {
		return nil
	}
	if record.Prize.Type == PrizeBalance || record.Prize.Type == PrizeSubscription || record.Prize.Type == PrizeCoupon {
		if s.rewards == nil {
			return errors.New("lottery rewards adapter is unavailable")
		}
		if err := s.rewards.Grant(ctx, RewardGrant{UserID: record.UserID, Prize: rewardPrize(record.Prize), Source: source("draw", record.ID)}); err != nil {
			return err
		}
	}
	var operator any
	if actor > 0 {
		operator = actor
	}
	_, err := s.conn(ctx).ExecContext(ctx, `UPDATE lottery_draws SET status='fulfilled',error='',fulfilled_by=$1,fulfilled_at=NOW() WHERE id=$2 AND status='pending'`, operator, record.ID)
	if err == nil {
		record.Status = "fulfilled"
		record.Error = ""
	}
	return err
}

func (s *Service) fulfillAutomatic(ctx context.Context, id int64) error {
	var record *DrawRecord
	var granted bool
	err := s.withTx(ctx, func(txCtx context.Context) error {
		granted = false
		initial, err := s.drawRecord(txCtx, id, false)
		if err != nil {
			return err
		}
		if _, err = s.user(txCtx, initial.UserID, true); err != nil {
			return err
		}
		record, err = s.drawRecord(txCtx, id, true)
		if err != nil {
			return err
		}
		granted = record.Status == "pending"
		return s.grantDraw(txCtx, record, 0, false)
	})
	if err != nil {
		_, _ = s.conn(ctx).ExecContext(ctx, `UPDATE lottery_draws SET error=$1 WHERE id=$2 AND status='pending'`, "自动发奖暂未完成，请管理员重试", id)
		return err
	}
	if granted && record.Status == "fulfilled" && s.rewards != nil {
		s.rewards.AfterCommit(ctx, record.UserID, []Prize{rewardPrize(record.Prize)})
	}
	return nil
}

func (s *Service) Fulfill(ctx context.Context, actorID, recordID int64, key string) (*DrawRecord, error) {
	if recordID <= 0 {
		return nil, invalid("抽奖记录无效")
	}
	var record DrawRecord
	var granted bool
	err := s.withTx(ctx, func(txCtx context.Context) error {
		granted = false
		op, err := s.claim(txCtx, "fulfill", actorID, key, struct {
			ID int64 `json:"id"`
		}{recordID})
		if err != nil {
			return err
		}
		if len(op.Result) > 0 {
			record, err = decode[DrawRecord](op.Result)
			return err
		}
		initial, err := s.drawRecord(txCtx, recordID, false)
		if err != nil {
			return err
		}
		if _, err = s.user(txCtx, initial.UserID, true); err != nil {
			return err
		}
		locked, err := s.drawRecord(txCtx, recordID, true)
		if err != nil {
			return err
		}
		granted = locked.Status == "pending"
		if err = s.grantDraw(txCtx, locked, actorID, true); err != nil {
			return err
		}
		record = *locked
		return s.finish(txCtx, op.ID, record)
	})
	if err != nil {
		return nil, err
	}
	if granted && record.Status == "fulfilled" && s.rewards != nil {
		s.rewards.AfterCommit(ctx, record.UserID, []Prize{rewardPrize(record.Prize)})
	}
	return &record, nil
}
