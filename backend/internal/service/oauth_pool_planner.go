package service

import "time"

type OAuthPoolObservation struct {
	At          time.Time `json:"at"`
	Total       int       `json:"total"`
	Available   int       `json:"available"`
	Exhausted   int       `json:"exhausted"`
	Unknown     int       `json:"unknown"`
	InventoryOK bool      `json:"inventory_ok"`
	Samples     int64     `json:"samples"`
	Metric      *float64  `json:"metric,omitempty"`
}
type OAuthPoolState struct {
	Revision      string               `json:"revision"`
	Phase         string               `json:"phase"`
	Observation   OAuthPoolObservation `json:"observation"`
	Since         *time.Time           `json:"since,omitempty"`
	LastAction    *time.Time           `json:"last_action,omitempty"`
	Active        bool                 `json:"active"`
	Owned         map[int64]time.Time  `json:"owned,omitempty"`
	ResumeAt      map[int64]time.Time  `json:"resume_at,omitempty"`
	RecoveryReady bool                 `json:"recovery_ready"`
}
type OAuthPoolAction struct {
	AccountID int64
	Action    string
	Expected  time.Time
}

func PlanOAuthPoolCycle(state *OAuthPoolState, c OAuthPoolPolicyConfig, o OAuthPoolObservation, targets []*Account) []OAuthPoolAction {
	if !state.Observation.At.IsZero() && !o.At.After(state.Observation.At) {
		return nil
	}
	if state.Revision != c.Revision {
		state.Revision = c.Revision
		state.Since = nil
		state.Active = false
		state.Owned = map[int64]time.Time{}
		state.ResumeAt = map[int64]time.Time{}
	}
	if o.At.Sub(state.Observation.At) > 45*time.Second {
		state.Since = nil
	}
	state.Observation = o
	if !c.Enabled {
		state.Phase = "disabled"
		state.Since = nil
		return nil
	}
	trigger, recovered, known := oauthPoolConditions(c, o)
	state.RecoveryReady = false
	phase, delay := "watching", 0
	switch {
	case trigger:
		phase = "waiting_trigger"
		delay = c.TriggerSeconds
	case recovered && (state.Active || len(state.ResumeAt) > 0):
		phase = "waiting_recovery"
		delay = c.RecoverySeconds
	case !known:
		phase = "unknown"
	}
	if phase == "watching" || phase == "unknown" {
		state.Phase = phase
		state.Since = nil
		return nil
	}
	if state.Phase != phase || state.Since == nil {
		at := o.At
		state.Since = &at
	}
	state.Phase = phase
	if c.ObserveOnly || o.At.Sub(*state.Since) < time.Duration(delay)*time.Second {
		return nil
	}
	state.RecoveryReady = recovered
	if state.LastAction != nil && o.At.Sub(*state.LastAction) < time.Duration(c.CooldownSeconds)*time.Second {
		return nil
	}
	if recovered && !state.Active {
		return nil
	}
	actions := []OAuthPoolAction{}
	for _, a := range targets {
		if !ValidOAuthPoolTarget(a) {
			continue
		}
		owned, hasOwned := state.Owned[a.ID]
		if trigger && !a.Schedulable {
			expected := c.TargetVersions[a.ID]
			if hasOwned {
				expected = owned
			}
			if !expected.IsZero() && a.UpdatedAt.Equal(expected) {
				actions = append(actions, OAuthPoolAction{a.ID, "open", expected})
			}
		}
		if recovered && hasOwned && a.Schedulable && a.UpdatedAt.Equal(owned) && c.RecoveryAction != "keep" {
			actions = append(actions, OAuthPoolAction{a.ID, c.RecoveryAction, owned})
		}
	}
	state.Active = trigger
	return actions
}

func oauthPoolConditions(c OAuthPoolPolicyConfig, o OAuthPoolObservation) (trigger, recovered, known bool) {
	count, valid, hits := 0, 0, 0
	if c.CapacityEnabled {
		count++
		if o.InventoryOK && o.Total > 0 && (c.CapacityMode != "quota" || o.Unknown == 0) {
			valid++
			value := o.Available
			if c.CapacityMode == "quota" {
				value = o.Total - o.Exhausted
			}
			if value <= c.AvailableThreshold {
				hits++
			}
		}
	}
	if c.MetricEnabled {
		count++
		if o.Metric != nil && o.Samples >= c.MinimumSamples {
			valid++
			if *o.Metric < c.MetricThreshold {
				hits++
			}
		}
	}
	known = valid == count && count > 0
	trigger = hits > 0
	if c.Combination == "all" {
		trigger = known && hits == count
	}
	recovered = known && hits == 0 && o.InventoryOK && o.Total > 0 && o.Available >= c.RecoveryAvailable
	return
}
