export default {
  executionMode: '账号执行方式', inherit: '继承导入默认', local: '本地执行', vm: 'VM 托管', connection: 'vm2api 连接', selectConnection: '请选择连接', unavailable: '不可用',
  exclusiveHint: '该账号由独立 VM 请求上游；打票、借票、CPS、BPS、Prism 和本地代理策略关闭。共享与独享权限继续由本平台控制。',
  emptyConnections: '暂无可用连接，请先配置 vm2api。', connectionRequired: '请选择 VM 托管连接', loadFailed: '连接加载失败',
  connectionsTitle: 'vm2api 连接管理', addConnection: '新增连接', name: '名称', address: '服务地址', managementKey: '管理密钥', keyPreserve: '留空保留现有密钥', tenant: '技术租户 ID', runtime: '运行方式', proxy: '远端代理 ID（可选）', enabled: '启用', test: '测试连接', testPassed: '连接测试通过', saved: '连接已保存',
  applyBulk: '修改所选账号的执行方式', status: 'VM 托管状态', retry: '重新同步', noStatus: '等待同步', vmId: 'VM ID', state: '状态', error: '最近错误',
  accountState: '账号状态', syncState: '同步状态', refreshStatus: '刷新状态', syncQueued: '同步已排队，稍后刷新查看结果。',
  statusLoadFailed: '状态加载失败：{message}', syncQueueFailed: '重新同步失败：{message}', requestFailed: '请求失败，请稍后重试',
  recentReason: '最近原因', recoveredError: '历史原因（已恢复）', failedStage: '失败步骤', occurredAt: '失败时间', nextRetryAt: '下次重试', lastSyncAt: '最近同步成功', syncAttempts: '连续失败次数',
  accountStates: { ready: '已就绪', pending: '准备中', retrying: '准备中，等待重试', stopped: '已停止', deleted: '已删除', error: '未就绪，需要处理' },
  syncStates: { ok: '同步正常', pending: '等待同步', retrying: '暂时受阻，等待重试', blocked: '同步受阻，需要处理' },
  syncStages: {
    validate_tenant: '验证技术租户', inspect_vm: '检查 VM', verify_owner: '验证账号归属', configure_proxy: '配置代理',
    import_credentials: '导入账号凭据', verify_key: '验证密钥', create_vm: '创建 VM', isolate_owner: '隔离账号归属',
    start_vm: '启动 VM', set_schedule: '更新调度', set_key_status: '更新密钥状态', stop_vm: '停止 VM', delete_vm: '删除 VM',
    handoff: '移交账号', reconcile: '同步账号', complete_ready: '完成就绪检查'
  },
  syncCodes: {
    rate_limited: '管理接口限流', timeout: '管理请求超时', connection_failed: '连接失败', upstream_unavailable: '管理服务暂不可用',
    unauthorized: '管理密钥验证失败', forbidden: '管理权限不足', invalid_response: '管理响应无效', credential_invalid: '账号凭据无效',
    binding_mismatch: '账号绑定不匹配', proxy_unavailable: '代理不可用', vm_not_ready: 'VM 尚未就绪', state_changed: '账号状态已变化', sync_failed: '同步失败',
    tenant_invalid: '技术租户配置无效', credentials_invalid: '账号凭据无效', credentials_missing: '账号凭据缺失', vm_unavailable: 'VM 尚未就绪', connection_invalid: '托管连接配置无效',
    import_pending: '凭据导入中', duplicate_account: '同一上游账号重复托管'
  },
  managementTitle: 'VM 管理', managementDescription: '管理 VM 托管连接，导入默认设置中选择要使用的连接。',
  noConnections: '暂无 VM 连接', noConnectionsHint: '点击上方新增按钮配置第一个连接。', editConnection: '编辑 VM 连接',
  disable: '停用', enable: '启用', testRunning: '测试中…', testFailed: '连接测试失败', saveFailed: '连接保存失败',
  deleteTitle: '删除 VM 连接', deleteConfirm: '确定删除连接「{name}」？', deleteHint: '有关联账号、历史绑定或被导入默认设置引用的连接无法删除。',
  deleted: '连接已删除', deleteFailed: '连接删除失败', deleting: '删除中…', nameRequired: '请输入连接名称', addressInvalid: '请输入有效的 HTTP 或 HTTPS 服务地址',
  tenantRequired: '请输入技术租户 ID', keyRequired: '请输入管理密钥',
  featureTitle: '启用 VM 托管', featureEnabled: '启用 VM 托管', featureDescription: '关闭后停止 VM 托管与调度，保留连接和账号配置；重新开启后恢复符合条件的账号。',
  featureSaved: 'VM 托管设置已保存', featureSaveFailed: 'VM 托管设置保存失败', featureDisabled: 'VM 托管已关闭，请在系统设置中开启。',
  switchToLocalHint: '切回本地后：OAuth 凭证留在 VM 中无法取回，账号会标记为需要重新授权，授权后再开启调度；VM 在后台停止并删除，确认停止前不会调度。',
  cleanupPending: 'VM 停止中', cleanupPendingHint: '已切回本地执行，残留 VM 确认停止前不会调度。'
}
