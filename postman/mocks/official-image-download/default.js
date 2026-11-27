const http = require('http')
const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=', 'base64')
http.createServer((req, res) => {
  const route = new URL(req.url, 'http://127.0.0.1').pathname
  if (req.method === 'GET' && route === '/result.png') {
    res.writeHead(200, { 'content-type': 'image/png' })
    return res.end(png)
  }
  if (req.method === 'GET' && route === '/non-image') {
    res.writeHead(200, { 'content-type': 'application/json' })
    return res.end(JSON.stringify({ error: 'not an image' }))
  }
  if (req.method === 'GET' && route === '/unavailable') {
    res.writeHead(503, { 'content-type': 'text/html' })
    return res.end('<html>upstream unavailable</html>')
  }
  res.writeHead(501, { 'content-type': 'application/json' })
  res.end(JSON.stringify({ error: 'endpoint_not_modeled' }))
}).listen(process.env.PORT, '127.0.0.1')
