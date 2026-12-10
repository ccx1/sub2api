package lottery

import (
	"context"
	"encoding/json"
	"math"
)

func selectPrize(prizes []Prize, roll int) (Prize, error) {
	if roll < 0 || roll >= 10000 {
		return Prize{}, invalid("抽奖随机数无效")
	}
	for _, p := range prizes {
		if !p.Enabled || p.DisplayOnly || p.Probability <= 0 {
			continue
		}
		weight := int(math.Round(p.Probability * 100))
		if roll < weight {
			return p, nil
		}
		roll -= weight
	}
	return Prize{}, invalid("奖池概率配置无效")
}

func (s *Service) reserve(ctx context.Context, p Prize) (Prize, error) {
	if p.Type == PrizeNone {
		return p, nil
	}
	result, err := s.conn(ctx).ExecContext(ctx, `UPDATE lottery_prize_inventory SET awarded=awarded+1
		WHERE prize_id=$1 AND (stock IS NULL OR awarded<stock)`, p.ID)
	if err != nil {
		return Prize{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return Prize{}, err
	}
	if n == 0 {
		return Prize{ID: "stock-exhausted", Name: "谢谢参与", Type: PrizeNone}, nil
	}
	return p, nil
}

func (s *Service) insertDraw(ctx context.Context, userID int64, email string, cfg Config, batch string, ordinal int, progress *guaranteeProgress) (DrawRecord, error) {
	prize, mode, err := s.drawPrize(ctx, cfg, progress)
	if err != nil {
		return DrawRecord{}, err
	}
	record := DrawRecord{BatchID: batch, UserID: userID, MaskedAccount: maskAccount(email), Prize: snapshot(prize), Won: prize.Type != PrizeNone, Status: "pending", ConfigVersion: cfg.Version}
	record.Prize.GuaranteeMode = mode
	if prize.Type == PrizeNone {
		record.Status = "none"
	}
	if prize.Type == PrizeFragment {
		record.Status = "fulfilled"
	}
	raw, err := json.Marshal(record.Prize)
	if err != nil {
		return record, err
	}
	err = one(ctx, s.conn(ctx), `INSERT INTO lottery_draws(batch_id,ordinal,user_id,masked_account,prize,won,status,config_version)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id,drawn_at`, []any{batch, ordinal, userID, record.MaskedAccount, string(raw), record.Won, record.Status, cfg.Version}, &record.ID, &record.DrawnAt)
	if err != nil {
		return record, err
	}
	// 券发放与次数、库存及结果同事务，限领或停发时不能留下无法兑现的中奖记录。
	if prize.Type == PrizeCoupon {
		if err = s.grantDraw(ctx, &record, 0, false); err != nil {
			return record, err
		}
	}
	if prize.Type == PrizeFragment {
		id, name := fragmentIdentity(prize.FragmentID, prize.FragmentName)
		if id != DefaultFragmentID {
			if _, err = s.lockFragmentWallets(ctx, userID, id); err != nil {
				return record, err
			}
		}
		err = s.addTypedFragments(ctx, userID, id, name, prize.FragmentCount, source("draw", record.ID))
	}
	return record, err
}

func (s *Service) Draw(ctx context.Context, userID int64, key string, count int) (*DrawBatch, error) {
	if count != 1 && count != 10 {
		return nil, invalid("抽奖数量仅支持 1 或 10")
	}
	var batch DrawBatch
	err := s.withTx(ctx, func(txCtx context.Context) error {
		op, err := s.claim(txCtx, "draw", userID, key, struct {
			Count int `json:"count"`
		}{count})
		if err != nil {
			return err
		}
		if len(op.Result) > 0 {
			batch, err = decode[DrawBatch](op.Result)
			batch.Replayed = true
			return err
		}
		cfg, err := s.loadConfig(txCtx, true)
		if err != nil {
			return err
		}
		if err = s.ready(*cfg); err != nil {
			return err
		}
		email, err := s.user(txCtx, userID, true)
		if err != nil {
			return err
		}
		if err = s.awardInvitationRewards(txCtx, userID, *cfg); err != nil {
			return err
		}
		a, err := s.account(txCtx, userID, true)
		if err != nil {
			return err
		}
		before, err := s.summary(txCtx, userID, *cfg, a)
		if err != nil {
			return err
		}
		if before.AvailableChances < int64(count) {
			return conflict("可用抽奖次数不足")
		}
		progress, err := s.loadGuarantee(txCtx, userID, cfg.Guarantee)
		if err != nil {
			return err
		}
		if _, err = s.conn(txCtx).ExecContext(txCtx, `UPDATE lottery_accounts SET used_chances=used_chances+$1,updated_at=NOW() WHERE user_id=$2`, count, userID); err != nil {
			return err
		}
		batch = DrawBatch{ID: op.ID, Count: count, Results: make([]DrawRecord, 0, count), Account: before}
		for i := 0; i < count; i++ {
			record, err := s.insertDraw(txCtx, userID, email, *cfg, op.ID, i, progress)
			if err != nil {
				return err
			}
			batch.Results = append(batch.Results, record)
			progress.advance(cfg.Guarantee, record)
			if record.Prize.Type == PrizeFragment && (record.Prize.FragmentID == "" || record.Prize.FragmentID == DefaultFragmentID) {
				batch.Account.Fragments += record.Prize.FragmentCount
			}
		}
		batch.Account.UsedChances += int64(count)
		batch.Account.AvailableChances -= int64(count)
		if err = s.saveGuarantee(txCtx, userID, progress); err != nil {
			return err
		}
		if _, err = s.conn(txCtx).ExecContext(txCtx, `UPDATE lottery_config SET config=jsonb_set(config,'{rules_locked}','true') WHERE id=1`); err != nil {
			return err
		}
		return s.finish(txCtx, op.ID, batch)
	})
	if err != nil {
		return nil, err
	}
	for i, record := range batch.Results {
		if record.Status == "pending" && (record.Prize.Type == PrizeBalance || record.Prize.Type == PrizeSubscription) {
			_ = s.fulfillAutomatic(ctx, record.ID)
		}
		if latest, getErr := s.drawRecord(ctx, record.ID, false); getErr == nil {
			batch.Results[i] = *latest
		}
	}
	if state, stateErr := s.Current(ctx, userID); stateErr == nil {
		batch.Account = state.Account
	}
	return &batch, nil
}
