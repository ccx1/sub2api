package provider

import (
	"fmt"
	"regexp"

	"github.com/shopspring/decimal"
)

var bepusdtRatePattern = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,12})?$`)

func (b *BEpusdt) addFrozenRate(fields map[string]any, rate string) error {
	if b.config["rateMode"] == "local" && rate == "" {
		return fmt.Errorf("bepusdt local rate mode requires a frozen exchange rate")
	}
	if rate == "" {
		return nil
	}
	value, err := decimal.NewFromString(rate)
	if !bepusdtRatePattern.MatchString(rate) || err != nil || !value.IsPositive() || value.GreaterThan(decimal.NewFromInt(1_000_000_000)) {
		return fmt.Errorf("bepusdt invalid frozen exchange rate")
	}
	fields["rate"] = value.String()
	return nil
}

func validateBEpusdtFrozenRate(fields map[string]any, frozen string) error {
	if frozen == "" {
		return nil
	}
	expected, err := decimal.NewFromString(frozen)
	if err != nil || !expected.IsPositive() {
		return fmt.Errorf("bepusdt invalid frozen exchange rate")
	}
	found := false
	for _, key := range []string{"exchange_rate", "rate"} {
		raw := bepusdtField(fields, key)
		if raw == "" {
			continue
		}
		actual, err := decimal.NewFromString(raw)
		if !bepusdtRatePattern.MatchString(raw) || err != nil || !actual.Equal(expected) {
			return fmt.Errorf("bepusdt gateway did not adopt the frozen exchange rate")
		}
		found = true
	}
	if !found {
		return fmt.Errorf("bepusdt gateway must return its applied exchange rate in local rate mode")
	}
	return nil
}
