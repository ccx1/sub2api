package lottery

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

type PurchaseRecord struct {
	ID            int64     `json:"id"`
	UserID        int64     `json:"user_id"`
	UserEmail     string    `json:"user_email"`
	OptionID      string    `json:"option_id"`
	Count         int       `json:"count"`
	Cost          float64   `json:"cost"`
	BalanceAfter  float64   `json:"balance_after"`
	ConfigVersion int64     `json:"config_version"`
	CreatedAt     time.Time `json:"created_at"`
}

type PurchaseListFilter struct {
	Page     int
	PageSize int
	UserID   int64
	Search   string
}

func (s *Service) Purchases(ctx context.Context, input PurchaseListFilter) (*Page[PurchaseRecord], error) {
	filter, err := listFilter(0, ListFilter{Page: input.Page, PageSize: input.PageSize, UserID: input.UserID})
	if err != nil {
		return nil, err
	}
	search := strings.TrimSpace(input.Search)
	if input.UserID > 9007199254740991 || utf8.RuneCountInString(search) > 254 {
		return nil, invalid("用户编号或邮箱筛选无效")
	}
	where, args := purchaseHistoryWhere(filter.UserID, search)
	// 保留停用及软删除用户的历史流水；当前档位删除或活动关闭不影响查询。
	from := ` FROM lottery_chance_purchases p LEFT JOIN users u ON u.id=p.user_id WHERE ` + where
	var total int64
	if err = one(ctx, s.conn(ctx), `SELECT COUNT(*)`+from, args, &total); err != nil {
		return nil, err
	}
	out := pageOf[PurchaseRecord](filter, total)
	query := `SELECT p.id,p.user_id,COALESCE(u.email,''),p.option_id,p.count,p.cost,p.balance_after,p.config_version,p.created_at` + from
	query += fmt.Sprintf(` ORDER BY p.id DESC LIMIT $%d OFFSET $%d`, len(args)+1, len(args)+2)
	args = append(args, filter.PageSize, (filter.Page-1)*filter.PageSize)
	rows, err := s.conn(ctx).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var record PurchaseRecord
		if err = rows.Scan(&record.ID, &record.UserID, &record.UserEmail, &record.OptionID, &record.Count, &record.Cost, &record.BalanceAfter, &record.ConfigVersion, &record.CreatedAt); err != nil {
			return nil, err
		}
		out.Items = append(out.Items, record)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func purchaseHistoryWhere(userID int64, search string) (string, []any) {
	where, args := "TRUE", []any{}
	if userID > 0 {
		args = append(args, userID)
		where += fmt.Sprintf(" AND p.user_id=$%d", len(args))
	}
	if search != "" {
		search = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(search)
		args = append(args, "%"+search+"%")
		where += fmt.Sprintf(" AND u.email ILIKE $%d", len(args))
	}
	return where, args
}
