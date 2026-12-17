import http from 'node:http'
import dgram from 'node:dgram'

// Two distinguishable upstreams for path and datagram verification.
for (const port of [9000, 9001]) {
  http
    .createServer((req, res) => {
      res.setHeader('X-Studio-Port', String(port))
      res.end(req.url)
    })
    .listen(port)
  const socket = dgram.createSocket('udp4')
  socket.on('message', (data, peer) => {
    if (data.toString() === 'pilot-check')
      socket.send('studio-' + port, peer.port, peer.address)
  })
  socket.bind(port)
}
