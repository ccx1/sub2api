package lottery

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/lib/pq"
)

const (
	GuaranteeInterval = "interval"
	GuaranteeMiss     = "miss"
)

type guaranteeProgress struct {
	Key   string `json:"key"`
	Count int64  `json:"count"`
}

func normalizeGuarantee(cfg *GuaranteeConfig) {
	if cfg.Mode == "" {
		cfg.Mode = GuaranteeInterval
	}
	if !cfg.Enabled && cfg.Threshold == 0 {
		cfg.Threshold = 50
	}
	if cfg.PrizeIDs == nil {
		cfg.PrizeIDs = []string{}
	}
}

func validateGuarantee(cfg Config) error {
	g := cfg.Guarantee
	if !g.Enabled {
		return nil
	}
	if (g.Mode != GuaranteeInterval && g.Mode != GuaranteeMiss) || g.Threshold < 1 || g.Threshold > 1000000 {
		return invalid("请选择有效保底模式及 1–1000000 的整数抽数")
	}
	if len(g.PrizeIDs) == 0 || len(g.PrizeIDs) > 100 {
		return invalid("保底须选择 1–100 个奖品")
	}
	eligible := map[string]bool{}
	for _, p := range cfg.Prizes {
		eligible[p.ID] = p.Enabled && !p.DisplayOnly && p.Type != PrizeNone
	}
	seen := map[string]bool{}
	for _, id := range g.PrizeIDs {
		if !eligible[id] || seen[id] {
			return invalid("保底奖品须唯一，且为已启用、参与抽取的有效奖品")
		}
		seen[id] = true
	}
	return nil
}

func guaranteeKey(cfg GuaranteeConfig) string {
	// 停用和奖品排序不影响进度，实质规则变化后从零开始。
	cfg.Enabled = false
	cfg.PrizeIDs = slices.Clone(cfg.PrizeIDs)
	slices.Sort(cfg.PrizeIDs)
	raw, _ := json.Marshal(cfg)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func reconcileGuarantee(input *GuaranteeConfig, old GuaranteeConfig) {
	input.Revision = old.Revision
	if guaranteeKey(*input) != guaranteeKey(old) {
		input.Revision++
	}
}

func (s *Service) loadGuarantee(ctx context.Context, userID int64, cfg GuaranteeConfig) (*guaranteeProgress, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	var raw []byte
	if err := one(ctx, s.conn(ctx), `SELECT guarantee_progress FROM lottery_accounts WHERE user_id=$1`, []any{userID}, &raw); err != nil {
		return nil, err
	}
	progress, err := decode[guaranteeProgress](raw)
	if err != nil {
		return nil, err
	}
	key := guaranteeKey(cfg)
	if progress.Key != key {
		progress = guaranteeProgress{Key: key}
	}
	if progress.Count < 0 || progress.Count >= cfg.Threshold {
		return nil, invalid("保底进度无效")
	}
	return &progress, nil
}

func (s *Service) saveGuarantee(ctx context.Context, userID int64, progress *guaranteeProgress) error {
	if progress == nil {
		return nil
	}
	raw, err := json.Marshal(progress)
	if err != nil {
		return err
	}
	_, err = s.conn(ctx).ExecContext(ctx, `UPDATE lottery_accounts SET guarantee_progress=$1 WHERE user_id=$2`, string(raw), userID)
	return err
}

func (p *guaranteeProgress) advance(cfg GuaranteeConfig, record DrawRecord) {
	if p == nil {
		return
	}
	p.Count++
	if record.Prize.GuaranteeMode != "" || cfg.Mode == GuaranteeMiss && record.Won && slices.Contains(cfg.PrizeIDs, record.Prize.ID) {
		p.Count = 0
	}
}

func (s *Service) guaranteePrize(ctx context.Context, cfg Config) (Prize, error) {
	rows, err := s.conn(ctx).QueryContext(ctx, `SELECT prize_id FROM lottery_prize_inventory
		WHERE prize_id = ANY($1) AND (stock IS NULL OR awarded<stock) ORDER BY prize_id FOR UPDATE`, pq.Array(cfg.Guarantee.PrizeIDs))
	if err != nil {
		return Prize{}, err
	}
	available := map[string]bool{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			break
		}
		available[id] = true
	}
	rowErr := rows.Err()
	_ = rows.Close()
	if err != nil {
		return Prize{}, err
	}
	if rowErr != nil {
		return Prize{}, rowErr
	}
	prizes := []Prize{}
	for _, p := range cfg.Prizes {
		if available[p.ID] && p.Enabled && !p.DisplayOnly && p.Type != PrizeNone {
			prizes = append(prizes, p)
		}
	}
	if len(prizes) == 0 {
		return Prize{}, conflict("保底奖品库存不足，本次未扣除抽奖次数，请稍后重试")
	}
	index, err := s.uniformPrizeIndex(len(prizes))
	if err != nil {
		return Prize{}, err
	}
	prize, err := s.reserve(ctx, prizes[index])
	if err == nil && prize.Type == PrizeNone {
		err = conflict("保底奖品库存不足，本次未扣除抽奖次数，请稍后重试")
	}
	return prize, err
}

func (s *Service) uniformPrizeIndex(count int) (int, error) {
	// 拒绝不能均分的尾数，保底池独立等概率，不复用普通奖池概率。
	limit := 10000 - 10000%count
	for {
		roll, err := s.random()
		if err != nil {
			return 0, err
		}
		if roll < 0 || roll >= 10000 {
			return 0, invalid("抽奖随机数无效")
		}
		if roll < limit {
			return roll % count, nil
		}
	}
}
