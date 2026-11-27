package service

import (
	"context"
	"time"
)

// 保留已核实的归属记录，不重建缺失或变化的状态。
type OpenAIAgentRecoveryRetentionCache interface {
	RefreshOpenAIAgentRecovery(context.Context, string, string, time.Duration) (bool, error)
}
