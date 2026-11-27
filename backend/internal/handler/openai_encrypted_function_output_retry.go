package handler

import "github.com/Wei-Shaw/sub2api/internal/service"

type encryptedFunctionOutputRetryBudget struct {
	active      bool
	switchLimit int
}

// 首次解密失败后最多换号两次；后续错误变化也不能重新开启同账号重试。
func (b *encryptedFunctionOutputRetryBudget) canRetry(failure *service.UpstreamFailoverError, switches int) bool {
	if failure == nil {
		return false
	}
	if failure.IsOpenAIEncryptedFunctionOutput() && !b.active {
		b.active = true
		b.switchLimit = switches + 2
	}
	if b.active {
		failure.RetryableOnSameAccount = false
		failure.ConfiguredRetryUnsafe = true
	}
	return !b.active || switches < b.switchLimit
}
