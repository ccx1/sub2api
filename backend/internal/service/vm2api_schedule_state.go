package service

import "strings"

// VM2APIStateExtraKey 是账号快照里的 VM 就绪镜像，调度只读这个字段，不逐个查询绑定表。
// 只有核验通过（CompleteReady）才写 ready；绑定离开 ready、账号或连接变化时，
// 仓储层和数据库触发器在同一事务里把它降级并通知调度器。
const VM2APIStateExtraKey = "vm2api_state"

// vm2apiSchedulingBlocked 判断 VM 状态是否阻止调度。
// VM 模式必须是已核验的 ready；已切回本地的账号要等残留 VM 确认停止后才能本地执行，
// 避免同一个上游账号同时在 VM 出口和本地出口在线。
func (a *Account) vm2apiSchedulingBlocked() bool {
	if a == nil {
		return false
	}
	state := strings.TrimSpace(a.GetExtraString(VM2APIStateExtraKey))
	if a.IsVM2APIExecution() {
		return state != "ready"
	}
	return !VM2APILocalExecutionAllowed(state)
}

// VM2APILocalExecutionAllowed 报告切回本地后的残留 VM 是否已确认停止；从未托管过的账号没有镜像，直接放行。
func VM2APILocalExecutionAllowed(state string) bool {
	switch strings.TrimSpace(state) {
	case "", "stopped", "deleted":
		return true
	default:
		return false
	}
}

// vm2apiHasLocalExecutionCredentials 判断退出 VM 后账号是否还有可直接使用的本地凭证。
func vm2apiHasLocalExecutionCredentials(a *Account) bool {
	if a == nil {
		return false
	}
	for _, key := range []string{"access_token", "refresh_token", "api_key", "session_key", "sessionKey"} {
		if strings.TrimSpace(a.GetCredential(key)) != "" {
			return true
		}
	}
	return false
}
