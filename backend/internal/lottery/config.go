package lottery

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

func (s *Service) Config(ctx context.Context) (*Config, error) {
	return s.loadConfig(ctx, false)
}

func (s *Service) loadConfig(ctx context.Context, lock bool) (*Config, error) {
	query := `SELECT version,config FROM lottery_config WHERE id=1`
	if lock {
		query += " FOR UPDATE"
	}
	var version int64
	var raw []byte
	if err := one(ctx, s.conn(ctx), query, nil, &version, &raw); err != nil {
		return nil, err
	}
	cfg, err := decode[Config](raw)
	if err != nil {
		return nil, err
	}
	cfg.Version = version
	if cfg.Enabled && (cfg.StartsAt == nil || !s.now().Before(*cfg.StartsAt)) {
		cfg.RulesLocked = true
	}
	if cfg.Prizes == nil {
		cfg.Prizes = []Prize{}
	}
	normalizeFragments(&cfg)
	normalizeBalancePurchase(&cfg.BalancePurchase)
	normalizeGuarantee(&cfg.Guarantee)
	return &cfg, nil
}

func precise(value float64, places int32) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && decimal.NewFromFloat(value).Equal(decimal.NewFromFloat(value).Round(places))
}

func validatePrize(p Prize) error {
	if p.ID == "" || len(p.ID) > 100 || utf8.RuneCountInString(p.Name) < 1 || utf8.RuneCountInString(p.Name) > 100 {
		return invalid("奖品名称或编号无效")
	}
	if !precise(p.Probability, 2) || p.Probability < 0 || p.Probability > 100 {
		return invalid("中奖概率须为 0–100，最多两位小数")
	}
	if p.DisplayProbability != nil && (!precise(*p.DisplayProbability, 2) || *p.DisplayProbability < 0 || *p.DisplayProbability > 100) {
		return invalid("展示概率须为 0–100，最多两位小数，留空表示不展示")
	}
	if p.DisplayOnly && (p.Type == PrizeNone || p.Probability != 0) {
		return invalid("仅展示奖品概率须为 0，未中奖不可设为仅展示")
	}
	if p.DisplayOnly && p.HideFromPool {
		return invalid("仅展示奖品不能同时隐藏")
	}
	if p.Stock != nil && (*p.Stock < 0 || *p.Stock > 9007199254740991) {
		return invalid("库存须为非负安全整数")
	}
	switch p.Type {
	case PrizeBalance:
		if !precise(p.Amount, 8) || p.Amount <= 0 || p.Amount > 100000000 {
			return invalid("余额奖须为正数，最多八位小数")
		}
	case PrizeSubscription:
		if p.GroupID == nil || *p.GroupID <= 0 || p.Days < 1 || p.Days > 36500 {
			return invalid("请选择有效订阅分组和 1–36500 天")
		}
	case PrizeFragment:
		if p.FragmentCount < 1 || p.FragmentCount > 1000000 {
			return invalid("碎片数量须为 1–1000000")
		}
	case PrizeCoupon:
		if p.CouponTemplateID == nil || *p.CouponTemplateID <= 0 || *p.CouponTemplateID > 9007199254740991 {
			return invalid("请选择有效优惠券模板")
		}
	case PrizeCustom:
		if n := utf8.RuneCountInString(strings.TrimSpace(p.Description)); n < 1 || n > 500 {
			return invalid("自定义描述不能为空，最多 500 字")
		}
	case PrizeNone:
	default:
		return invalid("不支持的奖品类型")
	}
	return nil
}

func cleanPrize(p Prize) Prize {
	p.Name = strings.TrimSpace(p.Name)
	p.Description = strings.TrimSpace(p.Description)
	if p.Type != PrizeBalance {
		p.Amount = 0
	}
	if p.Type != PrizeSubscription {
		p.GroupID = nil
		p.GroupName = ""
		p.Days = 0
	}
	if p.Type != PrizeFragment {
		p.FragmentCount = 0
		p.FragmentID = ""
		p.FragmentName = ""
	}
	if p.Type != PrizeCustom {
		p.Description = ""
	}
	if p.Type != PrizeCoupon {
		p.CouponTemplateID = nil
		p.CouponName = ""
	}
	if p.Type == PrizeNone {
		p.Stock = nil
		p.IsGrandPrize = false
	}
	return p
}

func validateConfig(cfg Config) error {
	if err := validateGuarantee(cfg); err != nil {
		return err
	}
	if err := validateInvitationConfig(cfg.Invitation); err != nil {
		return err
	}
	if err := validateBalancePurchase(cfg.BalancePurchase); err != nil {
		return err
	}
	if cfg.Title == "" || utf8.RuneCountInString(cfg.Title) > 100 {
		return invalid("活动名称不能为空，最多 100 字")
	}
	if !precise(cfg.ThresholdCNY, 2) || cfg.ThresholdCNY <= 0 || cfg.ThresholdCNY > 1e12 {
		return invalid("充值门槛须为正数，最多两位小数")
	}
	if cfg.RechargeBasis != "lifetime" && cfg.RechargeBasis != "period" {
		return invalid("充值统计范围无效")
	}
	if cfg.StartsAt != nil && cfg.EndsAt != nil && !cfg.EndsAt.After(*cfg.StartsAt) {
		return invalid("结束时间须晚于开始时间")
	}
	if cfg.RechargeBasis == "period" && cfg.StartsAt == nil {
		return invalid("活动期间统计须设置开始时间")
	}
	if utf8.RuneCountInString(cfg.Rules) > 20000 {
		return invalid("活动规则过长")
	}
	if cfg.FragmentRules == nil && (cfg.FragmentRule.Required < 1 || cfg.FragmentRule.Required > 1000000 || !precise(cfg.FragmentRule.Balance, 8) || cfg.FragmentRule.Balance <= 0 || cfg.FragmentRule.Balance > 1e8) {
		return invalid("碎片兑换数量或余额金额无效")
	}
	if len(cfg.Prizes) < 1 || len(cfg.Prizes) > 100 {
		return invalid("奖池须包含 1–100 个奖项")
	}
	seen := map[string]bool{}
	sum := int64(0)
	for _, p := range cfg.Prizes {
		if err := validatePrize(p); err != nil {
			return err
		}
		if seen[p.ID] {
			return invalid("奖品编号重复")
		}
		seen[p.ID] = true
		if p.Enabled && !p.DisplayOnly {
			sum += int64(math.Round(p.Probability * 100))
		}
	}
	if sum != 10000 {
		return invalid("启用且参与抽取的奖项概率合计必须为 100%")
	}
	return validateFragmentConfig(cfg)
}

func equalTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func (s *Service) SaveConfig(ctx context.Context, actorID int64, input Config) (*Config, error) {
	requestedVersion := input.Version
	requestedLegacy := input.FragmentRule
	prepareFragments(&input)
	normalizeBalancePurchase(&input.BalancePurchase)
	normalizeGuarantee(&input.Guarantee)
	input.Title = strings.TrimSpace(input.Title)
	for i, p := range input.Prizes {
		if p.ID == "" {
			p.ID = uuid.NewString()
		}
		p = cleanPrize(p)
		if err := validatePrize(p); err != nil {
			return nil, err
		}
		if s.rewards != nil {
			var err error
			p, err = s.rewards.ValidatePrize(ctx, p)
			if err != nil {
				return nil, err
			}
		}
		input.Prizes[i] = p
	}
	if err := validateConfig(input); err != nil {
		return nil, err
	}
	err := s.withTx(ctx, func(txCtx context.Context) error {
		if _, err := s.user(txCtx, actorID, false); err != nil {
			return err
		}
		old, err := s.loadConfig(txCtx, true)
		if err != nil {
			return err
		}
		if old.Version != requestedVersion {
			return conflict("配置已变更，请刷新后重试")
		}
		reconcileGuarantee(&input.Guarantee, old.Guarantee)
		reconcileLegacyInput(&input, *old, requestedLegacy)
		if err = validateFragmentConfig(input); err != nil {
			return err
		}
		locked := old.RulesLocked || old.Enabled && (old.StartsAt == nil || !s.now().Before(*old.StartsAt))
		if locked && (old.ThresholdCNY != input.ThresholdCNY || old.RechargeBasis != input.RechargeBasis || !equalTime(old.StartsAt, input.StartsAt) || !equalTime(old.EndsAt, input.EndsAt)) {
			return conflict("已开始活动的资格规则已锁定")
		}
		input.Version = old.Version + 1
		input.RulesLocked = locked || input.Enabled && (input.StartsAt == nil || !s.now().Before(*input.StartsAt))
		if err = s.saveFragmentConfig(txCtx, &input, *old); err != nil {
			return err
		}
		if err = s.saveInventory(txCtx, input.Prizes); err != nil {
			return err
		}
		raw, err := json.Marshal(input)
		if err != nil {
			return err
		}
		if _, err = s.conn(txCtx).ExecContext(txCtx, `UPDATE lottery_config SET version=$1,config=$2,updated_by=$3,updated_at=NOW() WHERE id=1`, input.Version, string(raw), actorID); err != nil {
			return err
		}
		_, err = s.conn(txCtx).ExecContext(txCtx, `INSERT INTO lottery_config_history(version,config,operator_id) VALUES($1,$2,$3)`, input.Version, string(raw), actorID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &input, nil
}

func (s *Service) saveInventory(ctx context.Context, prizes []Prize) error {
	ordered := append([]Prize(nil), prizes...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	for _, p := range ordered {
		result, err := s.conn(ctx).ExecContext(ctx, `INSERT INTO lottery_prize_inventory(prize_id,stock) VALUES($1,$2)
			ON CONFLICT(prize_id) DO UPDATE SET stock=EXCLUDED.stock
			WHERE EXCLUDED.stock IS NULL OR lottery_prize_inventory.awarded<=EXCLUDED.stock`, p.ID, p.Stock)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return conflict("总库存不能少于已发出的奖品数量")
		}
	}
	return nil
}

func (s *Service) publicConfig(ctx context.Context, cfg Config) (PublicConfig, error) {
	out := PublicConfig{Version: cfg.Version, Enabled: cfg.Enabled, Title: cfg.Title, StartsAt: cfg.StartsAt, EndsAt: cfg.EndsAt, RechargeBasis: cfg.RechargeBasis, ThresholdCNY: cfg.ThresholdCNY, Rules: cfg.Rules, FragmentRule: cfg.FragmentRule, FragmentTypes: cfg.FragmentTypes, FragmentRules: cfg.FragmentRules, Prizes: []PublicPrize{}}
	out.BalancePurchase = cfg.BalancePurchase
	out.Invitation = cfg.Invitation
	rows, err := s.conn(ctx).QueryContext(ctx, `SELECT prize_id,stock,awarded FROM lottery_prize_inventory`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	remaining := map[string]*int64{}
	for rows.Next() {
		var id string
		var stock sql.NullInt64
		var awarded int64
		if err = rows.Scan(&id, &stock, &awarded); err != nil {
			return out, err
		}
		if stock.Valid {
			v := stock.Int64 - awarded
			remaining[id] = &v
		} else {
			remaining[id] = nil
		}
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	for _, p := range cfg.Prizes {
		if p.Enabled && !p.HideFromPool {
			out.Prizes = append(out.Prizes, PublicPrize{PrizeSnapshot: snapshot(p), Stock: remaining[p.ID], DisplayProbability: p.DisplayProbability})
		}
	}
	return out, nil
}
