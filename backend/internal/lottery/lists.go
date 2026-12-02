package lottery

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func listFilter(userID int64, filter ListFilter) (ListFilter, error) {
	if userID < 0 || filter.UserID < 0 {
		return filter, invalid("用户筛选无效")
	}
	if userID > 0 {
		filter.UserID = userID
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PageSize < 1 {
		filter.PageSize = 20
	}
	if filter.PageSize > 100 {
		filter.PageSize = 100
	}
	if filter.Page > 10000000 {
		return filter, invalid("页码过大")
	}
	if filter.Status != "" && filter.Status != "pending" && filter.Status != "fulfilled" && filter.Status != "none" {
		return filter, invalid("发奖状态无效")
	}
	return filter, nil
}

func listWhere(filter ListFilter, draw bool) (string, []any) {
	terms := []string{"TRUE"}
	args := []any{}
	if filter.UserID > 0 {
		args = append(args, filter.UserID)
		terms = append(terms, fmt.Sprintf("user_id=$%d", len(args)))
	}
	if draw && filter.WinsOnly {
		terms = append(terms, "won=TRUE")
	}
	if draw && filter.Status != "" {
		args = append(args, filter.Status)
		terms = append(terms, fmt.Sprintf("status=$%d", len(args)))
	}
	return strings.Join(terms, " AND "), args
}

func pageOf[T any](filter ListFilter, total int64) *Page[T] {
	return &Page[T]{Items: []T{}, Total: total, Page: filter.Page, PageSize: filter.PageSize, Pages: (total + int64(filter.PageSize) - 1) / int64(filter.PageSize)}
}

func (s *Service) Records(ctx context.Context, userID int64, filter ListFilter) (*Page[DrawRecord], error) {
	filter, err := listFilter(userID, filter)
	if err != nil {
		return nil, err
	}
	where, args := listWhere(filter, true)
	var total int64
	if err = one(ctx, s.conn(ctx), `SELECT COUNT(*) FROM lottery_draws WHERE `+where, args, &total); err != nil {
		return nil, err
	}
	out := pageOf[DrawRecord](filter, total)
	query := fmt.Sprintf(`SELECT %s FROM lottery_draws WHERE %s ORDER BY id DESC LIMIT $%d OFFSET $%d`, drawColumns, where, len(args)+1, len(args)+2)
	args = append(args, filter.PageSize, (filter.Page-1)*filter.PageSize)
	rows, err := s.conn(ctx).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		record, err := scanDraw(rows)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, record)
	}
	return out, rows.Err()
}

func (s *Service) Winners(ctx context.Context, limit int) ([]Winner, error) {
	if limit < 1 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	rows, err := s.conn(ctx).QueryContext(ctx, `SELECT id,drawn_at,masked_account,prize->>'name' FROM lottery_draws WHERE won=TRUE ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Winner{}
	for rows.Next() {
		var record Winner
		if err = rows.Scan(&record.ID, &record.DrawnAt, &record.MaskedAccount, &record.PrizeName); err != nil {
			return nil, err
		}
		out = append(out, record)
	}
	return out, rows.Err()
}

func (s *Service) Grants(ctx context.Context, filter ListFilter) (*Page[GrantRecord], error) {
	filter, err := listFilter(0, filter)
	if err != nil {
		return nil, err
	}
	where, args := listWhere(filter, false)
	var total int64
	if err = one(ctx, s.conn(ctx), `SELECT COUNT(*) FROM lottery_grants WHERE `+where, args, &total); err != nil {
		return nil, err
	}
	out := pageOf[GrantRecord](filter, total)
	query := fmt.Sprintf(`SELECT id,user_id,masked_account,count,reason,operator_id,created_at FROM lottery_grants WHERE %s ORDER BY id DESC LIMIT $%d OFFSET $%d`, where, len(args)+1, len(args)+2)
	args = append(args, filter.PageSize, (filter.Page-1)*filter.PageSize)
	rows, err := s.conn(ctx).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r GrantRecord
		if err = rows.Scan(&r.ID, &r.UserID, &r.MaskedAccount, &r.Count, &r.Reason, &r.OperatorID, &r.CreatedAt); err != nil {
			return nil, err
		}
		out.Items = append(out.Items, r)
	}
	return out, rows.Err()
}

func (s *Service) Exchanges(ctx context.Context, userID int64, filter ListFilter) (*Page[ExchangeRecord], error) {
	filter, err := listFilter(userID, filter)
	if err != nil {
		return nil, err
	}
	where, args := listWhere(filter, false)
	var total int64
	if err = one(ctx, s.conn(ctx), `SELECT COUNT(*) FROM lottery_exchanges WHERE `+where, args, &total); err != nil {
		return nil, err
	}
	out := pageOf[ExchangeRecord](filter, total)
	query := fmt.Sprintf(`SELECT id,user_id,masked_account,fragments,balance,rule_version,status,created_at,rule_id,source_fragment_id,source_fragment_name,reward_type,target_fragment_id,target_fragment_name,target_fragment_count FROM lottery_exchanges WHERE %s ORDER BY id DESC LIMIT $%d OFFSET $%d`, where, len(args)+1, len(args)+2)
	args = append(args, filter.PageSize, (filter.Page-1)*filter.PageSize)
	rows, err := s.conn(ctx).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		record, err := scanExchange(rows)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, record)
	}
	return out, rows.Err()
}

func scanExchange(rows *sql.Rows) (ExchangeRecord, error) {
	var r ExchangeRecord
	err := rows.Scan(&r.ID, &r.UserID, &r.MaskedAccount, &r.Fragments, &r.Balance, &r.RuleVersion, &r.Status, &r.CreatedAt, &r.RuleID, &r.SourceFragmentID, &r.SourceFragmentName, &r.RewardType, &r.TargetFragmentID, &r.TargetFragmentName, &r.TargetFragmentCount)
	normalizeExchangeRecord(&r)
	return r, err
}
