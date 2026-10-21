package service

import (
	"sort"
	"strings"
)

// 线路只影响尝试顺序；同线路的其它凭据可能具有不同模型权限，不能一并排除。
func qualityJudgeCandidates(accounts []Account, testedAccount int64, judge *QualityJudgeConfig) []Account {
	candidates := make([]Account, 0, len(accounts))
	seen := make(map[int64]bool, len(accounts))
	for _, account := range accounts {
		if seen[account.ID] || account.ID == testedAccount || !account.IsSchedulable() ||
			!account.IsModelSupportedInGroup(&judge.GroupID, judge.ModelID) {
			continue
		}
		seen[account.ID] = true
		candidates = append(candidates, account)
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].Priority < candidates[j].Priority })
	type route struct{ platform, accountType, baseURL string }
	routes := make(map[route]int)
	buckets := make([][]Account, 0)
	for _, account := range candidates {
		baseURL := account.GetBaseURL()
		if account.Platform == PlatformOpenAI {
			baseURL = account.GetOpenAIBaseURL()
		}
		key := route{account.Platform, account.Type, strings.TrimRight(baseURL, "/")}
		bucket, ok := routes[key]
		if !ok {
			bucket = len(buckets)
			routes[key] = bucket
			buckets = append(buckets, nil)
		}
		buckets[bucket] = append(buckets[bucket], account)
	}
	ordered := make([]Account, 0, len(candidates))
	for round := 0; len(ordered) < len(candidates); round++ {
		for _, bucket := range buckets {
			if round < len(bucket) {
				ordered = append(ordered, bucket[round])
			}
		}
	}
	return ordered
}
