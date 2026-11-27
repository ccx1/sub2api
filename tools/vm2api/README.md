# OpenAI VM 重置结果与幂等修复

`openai-quota-reset.patch` 是 vm2api **1.3.179** 的配套源码补丁，需与 Sub2API 0.2.17.9 一起部署。源码工作目录位于 `remoteTemp/vm2api-1.3.179-optimization-20261017`；补丁只包含本次重置修复，不包含该参考目录已有的其它定制。

在对应 vm2api 源码目录先执行：

```powershell
git apply --check D:/Codes/sub2api/tools/vm2api/openai-quota-reset.patch
git apply D:/Codes/sub2api/tools/vm2api/openai-quota-reset.patch
node --test test/unit/openai-quota.test.mjs test/unit/openai-quota-reset-recovery.test.mjs
```

新增 `redeem_request_id` 请求字段（UUID），并兼容 `Idempotency-Key` 请求头；旧调用方不传时仍生成新 ID。成功响应保留 `code`、`windows_reset`，可携带原有额度快照；回读失败仍返回 `ok=true` 与 `warning=reset_credit_cache_refresh_failed`。发出消费后无法确认结果时返回 `outcome=unknown`，不会自动重发。同一操作的记录保存在 VM 持久化目录 `openai-reset-operations/`，不能在普通重试时删除。

未确认记录需要根据实际额度和服务日志人工核对；同一 ID 的后续请求只回放，不会再次消费。快照缓存或操作结果落盘失败不会把已确认的消费改判为失败；消费前无法保存待确认记录则拒绝发出请求。该补丁没有数据库迁移，部署时仍须保留原 VM 数据目录。

Sub2API 的真实 HTTP 客户端模拟验证：

```powershell
postman simulation run postman/simulations/vm2api-quota.sim.yaml --port 49170 --output ndjson
# 另一个终端，在 backend 目录：
$env:VM2API_RESET_SIMULATION_URL='http://127.0.0.1:49170/vm2api'
go test -tags unit ./internal/service -run '^TestVM2APIResetSimulation$' -count=1 -v
```

Mock 来自本地核对的 vm2api 管理接口契约，未查询云端团队 Mock，也未发布外部资源。测试使用假账号与假凭证，不连接业务 VM。Mock 只验证 Sub2API 的 HTTP、解析与错误处理，vm2api 的实际消费和持久化通过独立回归验证；线上实例尚需配套更新后进行隔离账号验收。
