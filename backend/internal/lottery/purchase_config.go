package lottery

import (
	"regexp"
	"strconv"

	"github.com/shopspring/decimal"
)

var purchaseOptionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$`)

func normalizeBalancePurchase(cfg *BalancePurchaseConfig) {
	if cfg.Options != nil || !precise(cfg.UnitPrice, 8) {
		return
	}
	cfg.Options = make([]BalancePurchaseOption, 0, 6)
	for _, count := range []int{1, 5, 10, 20, 50, 100} {
		cost := decimal.NewFromFloat(cfg.UnitPrice).Mul(decimal.NewFromInt(int64(count))).InexactFloat64()
		cfg.Options = append(cfg.Options, BalancePurchaseOption{ID: "legacy-" + strconv.Itoa(count), Count: count, Cost: cost})
	}
}

func validateBalancePurchase(cfg BalancePurchaseConfig) error {
	if !precise(cfg.UnitPrice, 8) || cfg.UnitPrice < 0 || cfg.UnitPrice > 1e8 {
		return invalid("原兑换单价无效，最多八位小数")
	}
	normalizeBalancePurchase(&cfg)
	if len(cfg.Options) > 100 || cfg.Enabled && len(cfg.Options) == 0 {
		return invalid("启用时至少配置一个兑换档位，最多 100 个")
	}
	seen := map[string]bool{}
	for _, option := range cfg.Options {
		if !purchaseOptionID.MatchString(option.ID) || seen[option.ID] {
			return invalid("兑换档位编号不能为空或重复，最多 100 字节")
		}
		seen[option.ID] = true
		if !validPurchaseCount(option.Count) || !precise(option.Cost, 8) || option.Cost < 0 || option.Cost > 1e10 || cfg.Enabled && option.Cost == 0 {
			return invalid("每档次数须为 1–10000 的整数，站内额度须为正数且不超过 10000000000，最多八位小数")
		}
	}
	return nil
}

func purchaseOption(cfg BalancePurchaseConfig, input PurchaseRequest) (BalancePurchaseOption, error) {
	var selected BalancePurchaseOption
	matches := 0
	for _, option := range cfg.Options {
		if option.Count == input.Count && (input.OptionID == "" || input.OptionID == option.ID) {
			selected = option
			matches++
		}
	}
	if matches != 1 {
		return selected, conflict("兑换档位不存在或已变更，请刷新并重新选择")
	}
	return selected, nil
}
