import assert from 'node:assert/strict'
import { setTimeout as sleep } from 'node:timers/promises'

const lookalyke = 'http://cloudflare:4100'
const cloudflare = lookalyke + '/cloudflare/client/v4'
const npm = 'http://npm:81'
const pilot = 'http://server:8090/api'
const zone = 'pilot.test'

function client(base, token) {
  return async (path, body, method = body ? 'POST' : 'GET') => {
    const response = await fetch(base + path, {
      method,
      redirect: 'error',
      signal: AbortSignal.timeout(10000),
      headers: {
        ...(token && { Authorization: 'Bearer ' + token }),
        ...(body && { 'Content-Type': 'application/json' }),
      },
      body: JSON.stringify(body),
    })
    // Never log provider responses or credentials.
    if (!response.ok) throw Error(`${method} ${base}${path} HTTP ${response.status}`)
    if (response.status !== 204) return response.json()
  }
}

async function ready(login) {
  for (let attempt = 0; ; attempt++) {
    try {
      return await login()
    } catch (error) {
      if (attempt >= 45 || /HTTP 4/.test(error.message)) throw error
      await sleep(1000)
    }
  }
}

const bootstrap = await ready(() =>
  client(lookalyke, process.env.LAB_LOOKALYKE)('/_lookalyke/api/bootstrap'),
)
const key = bootstrap.sandboxes.find(s => s.name === 'main')?.secretKey
assert(key)
const cf = client(cloudflare, key)
let [domain] = (await cf('/zones?name=' + zone)).result
if (!domain) domain = (await cf('/zones', { name: zone })).result
assert.equal(domain.name, zone)
const records = '/zones/' + domain.id + '/dns_records'
const existing = (await cf(records)).result
for (const [name, type, content] of [
  ['studio.pilot.test', 'A', '192.0.2.10'],
  ['gitea.pilot.test', 'A', '192.0.2.11'],
  ['www.pilot.test', 'CNAME', 'studio.pilot.test'],
]) {
  if (!existing.some(r => r.name === name))
    await cf(records, { name, type, content, ttl: 300 })
}

const { token } = await ready(() => client(npm)('/api/tokens', {
  identity: 'admin@pilot.test', secret: process.env.LAB_NPM,
}))
assert(token)
const proxy = client(npm, token)
const certsPath = '/api/nginx/certificates'
const certName = 'Pilot Lab · studio.pilot.test'
const pem = await new Response(process.stdin).text()
let cert = (await proxy(certsPath)).find(c => c.nice_name === certName && c.provider === 'other')
if (!cert?.domain_names.includes('studio.pilot.test') || Date.parse(cert.expires_on) <= Date.now()) {
  const form = new FormData()
  for (const [field, label] of [['certificate_key', 'PRIVATE KEY'], ['certificate', 'CERTIFICATE']]) {
    const part = pem.match(new RegExp('-----BEGIN ' + label + '-----[^-]+-----END ' + label + '-----'))
    assert(part, 'Certificato di prova non disponibile')
    form.append(field, new Blob([part[0] + '\n']), field + '.pem')
  }
  cert ??= await proxy(certsPath, {provider:'other', nice_name:certName})
  const result = await fetch(npm + certsPath + '/' + cert.id + '/upload', {
    method:'POST', headers:{ Authorization:'Bearer ' + token }, body:form,
    redirect:'error', signal:AbortSignal.timeout(15000),
  })
  if (!result.ok) throw Error('Caricamento certificato NPM fallito HTTP ' + result.status)
  await result.body.cancel()
}
const hosts = '/api/nginx/proxy-hosts'
if (!(await proxy(hosts)).some(h => h.domain_names.includes('studio.pilot.test'))) {
  await proxy(hosts, {
    domain_names: ['studio.pilot.test'],
    forward_scheme: 'http', forward_host: 'server', forward_port: 8090,
    allow_websocket_upgrade: true, block_exploits: true,
    access_list_id: 0, certificate_id: 0, locations: [],
  })
}

const session = await ready(() => client(pilot)('/login', {
  username: 'admin', password: process.env.LAB_ADMIN,
}))
assert(session.token)
const api = client(pilot, session.token)
try {
  const providers = await api('/providers')
  const secrets = await api('/secrets')
  for (const [kind, endpoint, value] of [
    ['cloudflare', cloudflare, key],
    ['npm', npm, token],
  ]) {
    const provider = providers.find(p => p.kind === kind)
    assert.equal(provider.endpoint, endpoint)
    const ref = 'secret://lab/' + kind
    let secret = secrets.find(s => s.ref === ref)
    if (provider.secret_id) assert.equal(provider.secret_id, secret?.id)
    if (!secret) secret = await api('/secrets', { ref, value })
    else if (kind === 'npm')
      await api('/secrets/' + secret.id + '/rotate', { revision: secret.revision, value })
    const path = '/providers/' + kind
    if (!provider.secret_id)
      await api(path, { secret_id: secret.id, zone: kind === 'cloudflare' ? zone : '' }, 'PUT')
    await api(path + '/sync', {})
  }
  const verified = await api('/providers')
  for (const kind of ['cloudflare', 'npm']) {
    const provider = verified.find(p => p.kind === kind)
    assert.equal(provider?.status, 'ready', kind + ' non verificato')
    assert.equal(provider.ref, 'secret://lab/' + kind)
    if (kind === 'cloudflare') assert.equal(provider.zone, zone)
  }
  const dns = await api('/resources/records')
  const routes = await api('/resources/routes')
  const certs = await api('/resources/certs')
  assert(dns.some(r => r.name === 'studio.pilot.test'))
  assert(routes.some(r => r.domain === 'studio.pilot.test'))
  console.log(`Pilot lab · ${dns.length} record DNS, ${routes.length} proxy, ${certs.length} certificati`)
  console.log('Cloudflare (pilot.test) e Nginx Proxy Manager configurati e verificati')
} finally {
  await api('/logout', {})
}
