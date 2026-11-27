package config

import "fmt"

type GatewayOpenAIWSSmartProtocolConfig struct {
	Enabled              bool   `mapstructure:"enabled"`
	Mode                 string `mapstructure:"mode"`
	LargeOutputThreshold int    `mapstructure:"large_output_threshold"`
	LongContextBytes     int    `mapstructure:"long_context_bytes"`
}

func (c *Config) OpenAIWSClientHistoryRecoveryEnabled() bool {
	return c != nil && c.Gateway.OpenAIWS.ClientHistoryRecoveryEnabled
}

func (c *Config) OpenAILossyHistoryRestartEnabled() bool {
	return c != nil && c.Gateway.OpenAIWS.LossyHistoryRestartEnabled
}

func (c *Config) validateOpenAIContinuation() error {
	ids := c.Gateway.OpenAIScheduler.StrictSessionAffinityGroupIDs
	if len(ids) > 100 {
		return fmt.Errorf("gateway.openai_scheduler.strict_session_affinity_group_ids exceeds 100 groups")
	}
	for _, id := range ids {
		if id <= 0 {
			return fmt.Errorf("strict_session_affinity_group_ids must contain positive IDs")
		}
	}
	smart := c.Gateway.OpenAIWS.SmartProtocol
	switch smart.Mode {
	case "", "auto", "shadow", "http", "ws":
	default:
		return fmt.Errorf("gateway.openai_ws.smart_protocol.mode must be auto|shadow|http|ws")
	}
	if smart.LargeOutputThreshold < 0 || smart.LongContextBytes < 0 {
		return fmt.Errorf("smart_protocol thresholds must not be negative")
	}
	return nil
}
