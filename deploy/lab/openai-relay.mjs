// Fixed destination, no TLS termination, no request or credential logging.
import { createServer } from 'node:http'
import { connect } from 'node:net'

const server = createServer((_, res) => res.writeHead(405).end())
server.on('connect', (req, client, head) => {
  if (req.url !== 'api.openai.com:443') {
    client.end('HTTP/1.1 403 Forbidden\r\n\r\n')
    return
  }
  const upstream = connect({ host: 'api.openai.com', port: 443 })
  const close = () => {
    upstream.destroy()
    client.destroy()
  }
  for (const socket of [client, upstream]) {
    socket.setTimeout(65000, close)
    socket.on('error', close).on('close', close)
  }
  upstream.once('connect', () => {
    client.write('HTTP/1.1 200 Connection Established\r\n\r\n')
    if (head.length) upstream.write(head)
    client.pipe(upstream).pipe(client)
  })
})
server.listen(8080, '0.0.0.0')
