package service

// 旧链路只接受固定诊断文案；仓储、网络或远端原文不得直接回传。
func vm2apiKnownFailure(err error) *vm2apiFailureError {
	message := err.Error()
	stage, code, retryable := "reconcile", "sync_failed", false
	switch message {
	case "vm2api 连接不存在", "vm2api 连接已停用", "vm2api 连接配置不可用",
		"vm2api 地址必须是无凭证、无查询参数的 HTTP(S) 地址":
		code = "connection_invalid"
	case "vm2api 管理密钥不可用":
		code = "credentials_invalid"
	case "vm2api 请求编码失败", "vm2api 请求构造失败":
		code = "invalid_response"
	case "vm2api VM 摘要身份不一致":
		stage, code = "verify_owner", "binding_mismatch"
	case "VM 专属密钥生成失败", "VM 专属密钥加密失败", "VM 专属密钥解密失败":
		stage, code = "verify_key", "credentials_invalid"
	case "远端 VM 专属密钥 scope 或属主不匹配", "远端同名密钥不是当前持久化密钥，禁止覆盖",
		"vm2api 创建的 Key scope 不符合单 VM 要求", "远端清理 Key scope 或属主不匹配", "远端同名 Key 身份不匹配",
		"VM 清理 Key 身份凭证缺失，禁止操作未知密钥":
		stage, code = "verify_key", "binding_mismatch"
	case "VM 专属密钥状态或 scope 尚未确认":
		stage, code = "set_key_status", "binding_mismatch"
	case "VM 专属密钥删除状态未知", "VM 专属密钥删除尚未确认":
		stage, retryable = "verify_key", true
	case "VM 已绑定的出口当前不可用，请检查 vm2api 代理池", "VM 代理分配连接不可用",
		"VM 无可用代理或代理容量已满，补充代理后自动重试", "VM 出口绑定尚未确认，暂不导入账号凭证":
		stage, code, retryable = "configure_proxy", "proxy_unavailable", true
	case "远端 VM 属主不匹配，禁止清理未知资源", "VM 活动槽切换身份尚未确认，保留清理墓碑":
		stage, code = "verify_owner", "binding_mismatch"
	case "VM 容器停止尚未确认", "VM 停止状态尚未确认":
		stage, code, retryable = "stop_vm", "vm_unavailable", true
	case "VM 删除尚未确认", "VM 删除被远端拒绝，保留清理墓碑等待重试",
		"VM 活动槽切换尚未确认，保留清理墓碑", "VM 是远端活动槽，没有同租户且就绪的受托管替代槽；保留清理墓碑":
		stage, code, retryable = "delete_vm", "vm_unavailable", true
	case "VM 清理连接不可用":
		code = "connection_invalid"
	default:
		return nil
	}
	return &vm2apiFailureError{stage: stage, code: code, message: message, retryable: retryable}
}
