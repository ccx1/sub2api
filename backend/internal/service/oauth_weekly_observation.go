package service

import (
	"math"
	"strconv"
	"time"
)

const openAI429WeeklyEvidenceKey = "oauth_weekly_usage_evidence"

func openAI429WeeklyEvidence(used float64, at time.Time, reset *time.Time) map[string]any {
	result := map[string]any{"used_percent": used, "observed_at": at.Format(time.RFC3339Nano)}
	if reset != nil {
		result["reset_at"] = reset.Format(time.RFC3339Nano)
	}
	return result
}
func openAI429WeeklyUsage(a *Account, _ any, now time.Time) (float64, bool) {
	if a == nil || !openAICodexSnapshotIdentityTrusted(a) {
		return 0, false
	}
	if evidence, ok := a.Extra[openAI429WeeklyEvidenceKey].(map[string]any); ok {
		used, valid := resolveAccountExtraNumber(evidence, "used_percent")
		at := opsTime(evidence["observed_at"])
		return used, valid && at != nil && !at.After(now) && now.Sub(*at) <= opsOAuthCapacityFreshness && used >= 0 && used <= 100 && !math.IsNaN(used) && !math.IsInf(used, 0)
	}
	used, ok := resolveAccountExtraNumber(a.Extra, "codex_7d_used_percent")
	if !ok || used < 0 || used > 100 || math.IsNaN(used) || math.IsInf(used, 0) {
		return 0, false
	}
	if minutes, ok := resolveAccountExtraNumber(a.Extra, "codex_7d_window_minutes"); ok && minutes != 10080 {
		return 0, false
	}
	if versions, ok := a.Extra[CodexUsageFieldVersionsKey].(map[string]any); ok {
		for _, key := range []string{"codex_7d_used_percent", "codex_7d_window_minutes"} {
			stamp, err := strconv.ParseInt(stringValue(versions[key]), 10, 64)
			if err != nil || now.Sub(time.Unix(0, stamp)) > opsOAuthCapacityFreshness || time.Unix(0, stamp).After(now) {
				return 0, false
			}
		}
	}
	return used, true
}
