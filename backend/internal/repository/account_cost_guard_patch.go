package repository

import (
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func costGuardPatchDisables(extra map[string]any) bool {
	value, exists := extra[service.UpstreamCostGuardExtraKey]
	if !exists {
		return false
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return false
	}
	config, err := service.DecodeUpstreamCostGuardConfig(raw)
	return err == nil && !config.Enabled
}
