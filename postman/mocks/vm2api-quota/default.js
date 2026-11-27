const http = require('http')
const operations = new Map()
http.createServer((req, res) => {
  const pathname = new URL(req.url, 'http://127.0.0.1').pathname
  const id = pathname.match(/\/vms\/([^/]+)/)?.[1]
  const reply = (status, data) => {
    res.writeHead(status, { 'content-type': 'application/json' })
    res.end(JSON.stringify(data))
  }
  if (req.method === 'GET' && (pathname === `/api/panel/vms/${id}` || pathname === `/admin/vms/${id}`)) {
    return reply(200, { ok: true, data: { vm: { id, platform: 'openai', owner_user_id: 'tenant' } } })
  }
  if (req.method !== 'POST' || pathname !== `/api/panel/vms/${id}/openai-quota/reset`) {
    return reply(501, { ok: false, error: { code: 'endpoint_not_modeled' } })
  }
  if (id === 'lost') return req.socket.destroy()
  if (id === 'unavailable') return reply(503, { ok: false, error: { code: 'reset_store_unavailable' } })
  const key = req.headers['idempotency-key']
  if (!key) return reply(400, { ok: false, error: { code: 'operation_key_required' } })
  const operation = `${id}:${key}`
  const count = operations.has(operation) ? 1 : 0
  operations.set(operation, true)
  const data = { code: 'ok', windows_reset: 2, windows: [], reset_credits: { available_count: 0 },
    fetched_at: '2026-10-23T00:00:00Z', replayed: count === 1 }
  if (id === 'unknown') Object.assign(data, { outcome: 'unknown', code: 'reset_unconfirmed' })
  if (id === 'cache-failed') data.warning = 'reset_credit_cache_refresh_failed'
  reply(200, { ok: true, data })
}).listen(process.env.PORT || 49171, '127.0.0.1')
