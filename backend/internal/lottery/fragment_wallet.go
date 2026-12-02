package lottery

import (
	"context"
	"sort"
)

func (s *Service) fragmentWallets(ctx context.Context, userID, defaultBalance int64) ([]FragmentWallet, error) {
	rows, err := s.conn(ctx).QueryContext(ctx, `SELECT t.fragment_id,t.name,t.enabled,COALESCE(w.balance,0)
		FROM lottery_fragment_types t LEFT JOIN lottery_fragment_wallets w ON w.fragment_id=t.fragment_id AND w.user_id=$1
		ORDER BY t.fragment_id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FragmentWallet{}
	for rows.Next() {
		var w FragmentWallet
		if err = rows.Scan(&w.FragmentID, &w.FragmentName, &w.Enabled, &w.Balance); err != nil {
			return nil, err
		}
		if w.FragmentID == DefaultFragmentID {
			w.Balance = defaultBalance
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *Service) addTypedFragments(ctx context.Context, userID int64, id, name string, delta int64, entrySource string) error {
	id, name = fragmentIdentity(id, name)
	result, err := s.conn(ctx).ExecContext(ctx, `INSERT INTO lottery_wallet_entries(user_id,source,delta,fragment_id,fragment_name)
		VALUES($1,$2,$3,$4,$5) ON CONFLICT(source) DO NOTHING`, userID, entrySource, delta, id, name)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	if id == DefaultFragmentID {
		result, err = s.conn(ctx).ExecContext(ctx, `UPDATE lottery_accounts SET fragments=fragments+$1,updated_at=NOW()
			WHERE user_id=$2 AND fragments+$1>=0 AND fragments+$1<=9007199254740991`, delta, userID)
	} else {
		result, err = s.conn(ctx).ExecContext(ctx, `UPDATE lottery_fragment_wallets SET balance=balance+$1,updated_at=NOW()
			WHERE user_id=$2 AND fragment_id=$3 AND balance+$1>=0 AND balance+$1<=9007199254740991`, delta, userID, id)
	}
	if err != nil {
		return err
	}
	n, err = result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return conflict("指定种类碎片不足或余额超过安全范围")
	}
	return nil
}

// 用户账户先串行锁定，多个种类再按稳定编号锁定；禁止 A→B 与 B→A 的顺序反转。
func (s *Service) lockFragmentWallets(ctx context.Context, userID int64, ids ...string) (map[string]int64, error) {
	ordered := append([]string(nil), ids...)
	sort.Strings(ordered)
	out := map[string]int64{}
	for _, id := range ordered {
		if _, ok := out[id]; ok {
			continue
		}
		if id == DefaultFragmentID {
			var amount int64
			if err := one(ctx, s.conn(ctx), `SELECT fragments FROM lottery_accounts WHERE user_id=$1 FOR UPDATE`, []any{userID}, &amount); err != nil {
				return nil, err
			}
			out[id] = amount
			continue
		}
		if _, err := s.conn(ctx).ExecContext(ctx, `INSERT INTO lottery_fragment_wallets(user_id,fragment_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, userID, id); err != nil {
			return nil, err
		}
		var amount int64
		if err := one(ctx, s.conn(ctx), `SELECT balance FROM lottery_fragment_wallets WHERE user_id=$1 AND fragment_id=$2 FOR UPDATE`, []any{userID, id}, &amount); err != nil {
			return nil, err
		}
		out[id] = amount
	}
	return out, nil
}
