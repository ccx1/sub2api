package lottery

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/ent"
	app "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type Service struct {
	client  *ent.Client
	db      *sql.DB
	rewards Rewards
	now     func() time.Time
	random  func() (int, error)
}

func NewService(client *ent.Client, db *sql.DB, rewards Rewards) *Service {
	return &Service{client: client, db: db, rewards: rewards, now: time.Now, random: secureRoll}
}

func secureRoll() (int, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(10000))
	if err != nil {
		return 0, err
	}
	return int(n.Int64()), nil
}

func (s *Service) conn(ctx context.Context) executor {
	if tx := ent.TxFromContext(ctx); tx != nil {
		return tx.Client()
	}
	if s.db != nil {
		return s.db
	}
	return s.client
}

func (s *Service) withTx(ctx context.Context, fn func(context.Context) error) error {
	if s.client == nil {
		return app.ServiceUnavailable("LOTTERY_UNAVAILABLE", "抽奖服务未配置")
	}
	for attempt := 0; attempt < 3; attempt++ {
		tx, err := s.client.Tx(ctx)
		if err != nil {
			return err
		}
		err = fn(ent.NewTxContext(ctx, tx))
		if err == nil {
			err = tx.Commit()
		} else {
			_ = tx.Rollback()
		}
		if err == nil {
			return nil
		}
		_ = tx.Rollback()
		var pg *pq.Error
		if !errors.As(err, &pg) || (pg.Code != "40P01" && pg.Code != "40001") {
			return err
		}
	}
	return app.Conflict("LOTTERY_CONCURRENT_UPDATE", "操作繁忙，请使用原请求重试")
}

func one(ctx context.Context, db executor, query string, args []any, values ...any) error {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err = rows.Err(); err != nil {
			return err
		}
		return sql.ErrNoRows
	}
	if err = rows.Scan(values...); err != nil {
		return err
	}
	return rows.Err()
}

func invalid(message string) error  { return app.BadRequest("LOTTERY_INVALID", message) }
func conflict(message string) error { return app.Conflict("LOTTERY_CONFLICT", message) }
func missing() error                { return app.NotFound("LOTTERY_NOT_FOUND", "记录不存在") }

type operation struct {
	ID     string
	Result []byte
}

func operationHashes(key string, payload any) (string, string, error) {
	key = strings.TrimSpace(key)
	if key == "" || len(key) > 128 {
		return "", "", invalid("请提供有效的 Idempotency-Key")
	}
	for _, r := range key {
		if r < 33 || r > 126 {
			return "", "", invalid("幂等键包含非法字符")
		}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", "", invalid("操作参数无效")
	}
	a, b := sha256.Sum256([]byte(key)), sha256.Sum256(raw)
	return hex.EncodeToString(a[:]), hex.EncodeToString(b[:]), nil
}

func (s *Service) claim(ctx context.Context, kind string, actor int64, key string, payload any) (operation, error) {
	if actor <= 0 {
		return operation{}, invalid("用户无效")
	}
	kh, rh, err := operationHashes(key, payload)
	if err != nil {
		return operation{}, err
	}
	op := operation{ID: uuid.NewString()}
	_, err = s.conn(ctx).ExecContext(ctx, `INSERT INTO lottery_operations(id,kind,actor_id,key_hash,request_hash)
		VALUES($1,$2,$3,$4,$5) ON CONFLICT(kind,actor_id,key_hash) DO NOTHING`, op.ID, kind, actor, kh, rh)
	if err != nil {
		return operation{}, err
	}
	var stored string
	err = one(ctx, s.conn(ctx), `SELECT id,request_hash,result FROM lottery_operations
		WHERE kind=$1 AND actor_id=$2 AND key_hash=$3 FOR UPDATE`, []any{kind, actor, kh}, &op.ID, &stored, &op.Result)
	if err != nil {
		return operation{}, err
	}
	if stored != rh {
		return operation{}, app.Conflict("IDEMPOTENCY_KEY_CONFLICT", "该幂等键已用于其他操作")
	}
	return op, nil
}

func (s *Service) finish(ctx context.Context, id string, result any) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = s.conn(ctx).ExecContext(ctx, `UPDATE lottery_operations SET result=$1 WHERE id=$2`, string(raw), id)
	return err
}

func decode[T any](raw []byte) (T, error) {
	var out T
	err := json.Unmarshal(raw, &out)
	return out, err
}

func snapshot(p Prize) PrizeSnapshot {
	return PrizeSnapshot{IsGrandPrize: p.IsGrandPrize && p.Type != PrizeNone, ID: p.ID, Name: p.Name, Type: p.Type, Amount: p.Amount, GroupID: p.GroupID, GroupName: p.GroupName, Days: p.Days, CouponTemplateID: p.CouponTemplateID, CouponName: p.CouponName, FragmentCount: p.FragmentCount, FragmentID: p.FragmentID, FragmentName: p.FragmentName, Description: p.Description}
}

func rewardPrize(p PrizeSnapshot) Prize {
	return Prize{IsGrandPrize: p.IsGrandPrize && p.Type != PrizeNone, ID: p.ID, Name: p.Name, Type: p.Type, Amount: p.Amount, GroupID: p.GroupID, GroupName: p.GroupName, Days: p.Days, CouponTemplateID: p.CouponTemplateID, CouponName: p.CouponName, FragmentCount: p.FragmentCount, FragmentID: p.FragmentID, FragmentName: p.FragmentName, Description: p.Description}
}

func maskAccount(email string) string {
	parts := strings.SplitN(strings.TrimSpace(email), "@", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "***"
	}
	local := []rune(parts[0])
	domain := strings.SplitN(parts[1], ".", 2)
	first := []rune(domain[0])
	if len(first) == 0 {
		return "***"
	}
	suffix := ""
	if len(domain) == 2 {
		suffix = "." + domain[1]
	}
	return string(local[0]) + "***@" + string(first[0]) + "***" + suffix
}

func (s *Service) user(ctx context.Context, id int64, lock bool) (string, error) {
	query := `SELECT email FROM users WHERE id=$1 AND deleted_at IS NULL AND status='active'`
	if lock {
		// 与新操作的外键 KEY SHARE 兼容，避免同用户并发插入后的锁升级死锁。
		query += " FOR NO KEY UPDATE"
	}
	var email string
	err := one(ctx, s.conn(ctx), query, []any{id}, &email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", app.NotFound("LOTTERY_USER_NOT_FOUND", "用户不存在或已停用")
	}
	return email, err
}

func (s *Service) ready(cfg Config) error {
	now := s.now()
	if !cfg.Enabled {
		return app.Forbidden("LOTTERY_DISABLED", "活动未启用或已暂停")
	}
	if cfg.StartsAt != nil && now.Before(*cfg.StartsAt) {
		return app.Forbidden("LOTTERY_NOT_STARTED", "活动尚未开始")
	}
	if cfg.EndsAt != nil && !now.Before(*cfg.EndsAt) {
		return app.Forbidden("LOTTERY_ENDED", "活动已结束")
	}
	return nil
}

func source(kind string, id int64) string { return fmt.Sprintf("lottery:%s:%d", kind, id) }
