import test from 'node:test'
import assert from 'node:assert/strict'
import { demoHosts, demoInterfaces, demoNetwork, initial } from './demo.js'
import { initial as config } from './demoConfig.js'
import { answer, sensitive, snapshot, modelContext } from './assistant.js'
import { assistantServer } from '../assistant-server.js'
function fixture() {
  const resources = initial()
  return snapshot({
    hosts: demoHosts(),
    nodes: demoNetwork(),
    interfaces: demoInterfaces(),
    apps: resources.services,
    rules: config.rules,
    resources: { ...resources, ingress: '203.0.113.42' },
  })
}
test('Network queries retain host context and use actual inventory and audit results', () => {
  const s = fixture()
  const result = answer('Come sta Harbor?', s)
  assert.equal(result.host, 1)
  assert.equal(answer('E le interfacce?', s, result).rows.length, 3)
  assert.equal(answer('Chi usa la rete di Gluetun?', s).rows.length, 3)
  assert.match(
    answer('Proponi una modifica per Jellyfin', s).rows[0][1],
    /Proxy/,
  )
  assert.match(answer('Come sta la rete?', s).text, /6 nodi/)
  s.hosts[0].stats.reachable = false
  assert.match(answer('Come sta Harbor?', s).text, /offline/)
})
test('Proposals use shared port and redirect checks and never write inventory', () => {
  const s = fixture(),
    before = JSON.stringify(s.rules)
  const tcp = (ip) => 'Crea uno stream TCP da ' + ip + ':22 a 10.0.5.102:2222'
  for (const ip of ['10.0.5.101', '10.0.20.101', '10.0.20.102']) {
    const reply = answer(tcp(ip), s)
    assert.ok(reply.blocked)
    assert.equal(reply.draft, undefined)
  }
  assert.equal(answer(tcp('10.0.30.101'), s).draft.kind, 'TCP')
  assert.equal(
    answer(
      'Crea un redirect 301 per web.example.org verso https://new.example.org/',
      s,
    ).draft.status,
    '301',
  )
  assert.ok(
    answer(
      'Crea un proxy per studio.avel.space/mcp verso http://10.0.5.101:8080',
      s,
    ).blocked,
  )
  assert.equal(JSON.stringify(s.rules), before)
})
test('Model context excludes vault, environment, headers and raw upstream URLs', () => {
  const s = fixture()
  s.vault = 'hidden'
  s.hosts[0].containers[0].env = ['hidden']
  s.rules[0] = { ...s.rules[0], headers: 'hidden', target: 'hidden' }
  assert.ok(!JSON.stringify(modelContext(s)).includes('hidden'))
  assert.ok(sensitive('token=foo'))
  assert.ok(sensitive('http://me:password@host/'))
})
test('Ollama adapter accepts same-origin JSON only and only returns text', async (t) => {
  let handler
  assistantServer('test').configureServer({
    middlewares: {
      use: (path, fn) => {
        handler = fn
      },
    },
  })
  const f = t.mock.method(globalThis, 'fetch', async (url, params) => {
    assert.equal(url, 'http://127.0.0.1:11434/api/chat')
    assert.equal(JSON.parse(params.body).model, 'test')
    return Response.json({ message: { content: 'Risposta', tool_calls: [{}] } })
  })
  let code, body
  const res = {
    writeHead: (c) => (code = c),
    end: (v) => (body = JSON.parse(v)),
  }
  const req = {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    async *[Symbol.asyncIterator]() {
      yield JSON.stringify({ message: 'Domanda', history: [], context: {} })
    },
    setEncoding() {},
  }
  await handler(req, res)
  assert.equal(code, 403)
  assert.equal(f.mock.callCount(), 0)
  req.headers['sec-fetch-site'] = 'same-origin'
  await handler(req, res)
  assert.equal(code, 200)
  assert.deepEqual(body, { answer: 'Risposta' })
})
