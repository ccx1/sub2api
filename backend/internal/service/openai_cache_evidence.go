package service

import (
	"github.com/tidwall/gjson"
	"math"
)

func openAICacheReadKnownFromUsage(value gjson.Result) bool {
	valid := func(field gjson.Result) bool {
		return field.Type == gjson.Number && field.Num >= 0 &&
			field.Num < float64(int(^uint(0)>>1)) && !math.IsNaN(field.Num) &&
			!math.IsInf(field.Num, 0) && math.Trunc(field.Num) == field.Num
	}
	// Match billing's canonical-field priority, including explicit zero.
	for _, path := range []string{"input_tokens_details.cached_tokens", "prompt_tokens_details.cached_tokens"} {
		if field := value.Get(path); field.Exists() {
			return valid(field)
		}
	}
	// Billing accepts positive legacy aliases. Conflicting aliases are too
	// ambiguous to use as protection evidence, even if billing can recover one.
	known := false
	var tokens int64
	for _, path := range []string{"cache_read_input_tokens", "cache_read_tokens", "cached_tokens", "prompt_cache_hit_tokens"} {
		field := value.Get(path)
		if !field.Exists() {
			continue
		}
		if !valid(field) || known && field.Int() != tokens {
			return false
		}
		known = true
		tokens = field.Int()
	}
	return known
}

func mergeOpenAIProtectionUsageEvidence(previous OpenAIUsage, next *OpenAIUsage) {
	if next == nil {
		return
	}
	next.cacheReadMediaObserved = previous.cacheReadMediaObserved || next.cacheReadMediaObserved ||
		previous.ImageInputTokens > 0 || previous.ImageOutputTokens > 0 || previous.ImageCacheReadTokens > 0 ||
		next.ImageInputTokens > 0 || next.ImageOutputTokens > 0 || next.ImageCacheReadTokens > 0
	if next.cacheReadMediaObserved {
		next.CacheReadKnown = false
	}
}
