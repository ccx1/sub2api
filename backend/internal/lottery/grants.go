package lottery

import (
	"context"
	"strings"
	"unicode/utf8"
)

func (s *Service) GrantChances(ctx context.Context, actorID int64, key string, input GrantRequest) (*GrantRecord, error) {
	input.Reason = strings.TrimSpace(input.Reason)
	if input.UserID <= 0 || input.Count < 1 || input.Count > 10000 {
		return nil, invalid("请选择用户，并填写 1–10000 的整数次数")
	}
	if n := utf8.RuneCountInString(input.Reason); n < 1 || n > 200 {
		return nil, invalid("发放原因不能为空，最多 200 字")
	}
	var record GrantRecord
	err := s.withTx(ctx, func(txCtx context.Context) error {
		op, err := s.claim(txCtx, "grant", actorID, key, input)
		if err != nil {
			return err
		}
		if len(op.Result) > 0 {
			record, err = decode[GrantRecord](op.Result)
			return err
		}
		email, err := s.user(txCtx, input.UserID, true)
		if err != nil {
			return err
		}
		a, err := s.account(txCtx, input.UserID, true)
		if err != nil {
			return err
		}
		if a.Granted > 9007199254740991-input.Count {
			return invalid("手工发放总次数超出安全范围")
		}
		record = GrantRecord{UserID: input.UserID, MaskedAccount: maskAccount(email), Count: input.Count, Reason: input.Reason, OperatorID: actorID}
		err = one(txCtx, s.conn(txCtx), `INSERT INTO lottery_grants(operation_id,user_id,masked_account,count,reason,operator_id)
			VALUES($1,$2,$3,$4,$5,$6) RETURNING id,created_at`, []any{op.ID, input.UserID, record.MaskedAccount, input.Count, input.Reason, actorID}, &record.ID, &record.CreatedAt)
		if err != nil {
			return err
		}
		if _, err = s.conn(txCtx).ExecContext(txCtx, `UPDATE lottery_accounts SET granted_chances=granted_chances+$1,updated_at=NOW() WHERE user_id=$2`, input.Count, input.UserID); err != nil {
			return err
		}
		return s.finish(txCtx, op.ID, record)
	})
	if err != nil {
		return nil, err
	}
	return &record, nil
}
