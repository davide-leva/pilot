import assert from 'node:assert/strict'
import { existsSync, writeFileSync, renameSync } from 'node:fs'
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
    if (!response.ok)
      throw Error(`${method} ${base}${path} HTTP ${response.status}`)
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
const key = bootstrap.sandboxes.find((s) => s.name === 'main')?.secretKey
assert(key)
const cf = client(cloudflare, key)
let [domain] = (await cf('/zones?name=' + zone)).result
if (!domain) domain = (await cf('/zones', { name: zone })).result
assert.equal(domain.name, zone)
const records = '/zones/' + domain.id + '/dns_records'
const existing = (await cf(records)).result
for (const [name, type, content] of [
  ['release.pilot.test', 'A', '192.0.2.12'],
  ['studio.pilot.test', 'A', '192.0.2.10'],
  ['gitea.pilot.test', 'A', '192.0.2.11'],
  ['www.pilot.test', 'CNAME', 'studio.pilot.test'],
]) {
  if (!existing.some((r) => r.name === name))
    await cf(records, { name, type, content, ttl: 300 })
}

const { token } = await ready(() =>
  client(npm)('/api/tokens', {
    identity: 'admin@pilot.test',
    secret: process.env.LAB_NPM,
  }),
)
assert(token)
const proxy = client(npm, token)
const certsPath = '/api/nginx/certificates'
const pairs = (await new Response(process.stdin).text())
  .split(/(?=-----BEGIN (?:PRIVATE KEY|CERTIFICATE)-----)/)
  .filter((s) => s.trim())
const certificates = {}
for (const domain of [
  'studio.pilot.test',
  'gitea.pilot.test',
  'release.pilot.test',
]) {
  const certName = 'Pilot Lab · ' + domain
  const pem = pairs.splice(0, 2).join('')
  let cert = (await proxy(certsPath)).find(
    (c) => c.nice_name === certName && c.provider === 'other',
  )
  if (
    !cert?.domain_names.includes(domain) ||
    Date.parse(cert.expires_on) <= Date.now()
  ) {
    const form = new FormData()
    for (const [field, label] of [
      ['certificate_key', 'PRIVATE KEY'],
      ['certificate', 'CERTIFICATE'],
    ]) {
      const part = pem.match(
        new RegExp(
          '-----BEGIN ' + label + '-----[^-]+-----END ' + label + '-----',
        ),
      )
      assert(part, 'Certificato di prova non disponibile')
      form.append(field, new Blob([part[0] + '\n']), field + '.pem')
    }
    cert ??= await proxy(certsPath, { provider: 'other', nice_name: certName })
    const result = await fetch(npm + certsPath + '/' + cert.id + '/upload', {
      method: 'POST',
      headers: { Authorization: 'Bearer ' + token },
      body: form,
      redirect: 'error',
      signal: AbortSignal.timeout(15000),
    })
    if (!result.ok)
      throw Error('Caricamento certificato NPM fallito HTTP ' + result.status)
    await result.body.cancel()
  }
  certificates[domain] = cert.id
}
const hosts = '/api/nginx/proxy-hosts'
const locations = ['/api/', '/assets/'].map((path, i) => ({
  path,
  forward_scheme: 'http',
  forward_host: 'studio',
  forward_port: 9000 + i,
  advanced_config:
    'add_header X-Pilot-Location ' + (i ? 'assets' : 'api') + ' always;',
}))
const existingStudio = (await proxy(hosts)).find((h) =>
  h.domain_names.includes('studio.pilot.test'),
)
if (!existingStudio) {
  await proxy(hosts, {
    domain_names: ['studio.pilot.test'],
    forward_scheme: 'http',
    forward_host: 'server',
    forward_port: 8090,
    allow_websocket_upgrade: true,
    block_exploits: true,
    access_list_id: 0,
    certificate_id: 0,
    locations,
  })
} else if (
  !existingStudio.locations?.length &&
  existingStudio.forward_host === 'server' &&
  !existingStudio.advanced_config
) {
  await proxy(hosts + '/' + existingStudio.id, { locations }, 'PUT')
}
if (
  !(await proxy(hosts)).some((h) => h.domain_names.includes('gitea.pilot.test'))
)
  await proxy(hosts, {
    domain_names: ['gitea.pilot.test'],
    forward_scheme: 'http',
    forward_host: 'gitea',
    forward_port: 3000,
    certificate_id: certificates['gitea.pilot.test'],
    access_list_id: 0,
    locations: [],
  })
if (
  !(await proxy(hosts)).some((h) =>
    h.domain_names.includes('release.pilot.test'),
  )
)
  await proxy(hosts, {
    domain_names: ['release.pilot.test'],
    forward_scheme: 'http',
    forward_host: 'runtime',
    forward_port: 9000,
    certificate_id: certificates['release.pilot.test'],
    access_list_id: 0,
    locations: [],
  })
const redirects = '/api/nginx/redirection-hosts'
if (
  !(await proxy(redirects)).some((h) =>
    h.domain_names.includes('www.pilot.test'),
  )
)
  await proxy(redirects, {
    domain_names: ['www.pilot.test'],
    forward_scheme: 'http',
    forward_domain_name: 'studio.pilot.test',
    forward_http_code: 302,
    preserve_path: true,
    certificate_id: 0,
    block_exploits: false,
  })
const streams = '/api/nginx/streams'
for (const [
  incoming_port,
  forwarding_host,
  forwarding_port,
  tcp_forwarding,
] of [
  [2222, 'gitea', 2222, true],
  [19000, 'studio', 9000, false],
]) {
  if (
    !(await proxy(streams)).some(
      (h) =>
        h.forwarding_host === forwarding_host &&
        h.tcp_forwarding === tcp_forwarding,
    )
  ) {
    assert(
      !(await proxy(streams)).some((h) => h.incoming_port === incoming_port),
      'Porta NPM occupata',
    )
    await proxy(streams, {
      incoming_port,
      forwarding_host,
      forwarding_port,
      tcp_forwarding,
      udp_forwarding: !tcp_forwarding,
    })
  }
}

const session = await ready(() =>
  client(pilot)('/login', {
    username: 'admin',
    password: process.env.LAB_ADMIN,
  }),
)
assert(session.token)
const api = client(pilot, session.token)
try {
  // Only a one-use invitation crosses into the agent. Its certificate and
  // private key are stored on a separate volume inaccessible to setup.
  await ready(async () => {
    if (existsSync('/invite/request') && !existsSync('/invite/code')) {
      const { code } = await api('/agents/invitations', {})
      writeFileSync('/invite/code.new', code + '\n', { mode: 0o600 })
      renameSync('/invite/code.new', '/invite/code')
    }
    if (existsSync('/tmp/request') && !existsSync('/tmp/code')) {
      const { code } = await api('/agents/invitations', {})
      writeFileSync('/tmp/code.new', code + '\n', { mode: 0o600 })
      renameSync('/tmp/code.new', '/tmp/code')
    }
    const hosts = await api('/network/nodes')
    assert(
      hosts.some((h) => h.name === 'pilot-console-lab' && h.online && h.fresh) &&
      hosts.some((h) => h.name === 'pilot-lab-agent' && h.online && h.fresh),
      'Agent di laboratorio non disponibile',
    )
  })
  const providers = await api('/providers')
  const secrets = await api('/secrets')
  for (const [kind, endpoint, value] of [
    ['cloudflare', cloudflare, key],
    ['npm', npm, token],
  ]) {
    const provider = providers.find((p) => p.kind === kind)
    assert.equal(provider.endpoint, endpoint)
    const ref = 'secret://lab/' + kind
    let secret = secrets.find((s) => s.ref === ref)
    if (provider.secret_id) assert.equal(provider.secret_id, secret?.id)
    if (!secret) secret = await api('/secrets', { ref, value })
    else if (kind === 'npm')
      await api('/secrets/' + secret.id + '/rotate', {
        revision: secret.revision,
        value,
      })
    const path = '/providers/' + kind
    if (!provider.secret_id)
      await api(
        path,
        { secret_id: secret.id, zone: kind === 'cloudflare' ? zone : '' },
        'PUT',
      )
    await api(path + '/sync', {})
  }
  const verified = await api('/providers')
  for (const kind of ['cloudflare', 'npm']) {
    const provider = verified.find((p) => p.kind === kind)
    assert.equal(provider?.status, 'ready', kind + ' non verificato')
    assert.equal(provider.ref, 'secret://lab/' + kind)
    if (kind === 'cloudflare') assert.equal(provider.zone, zone)
  }
  const dns = await api('/resources/records')
  const routes = await api('/resources/routes')
  const certs = await api('/resources/certs')
  assert(dns.some((r) => r.name === 'studio.pilot.test'))
  assert(routes.some((r) => r.domain === 'studio.pilot.test'))
  const git = async (path, body, method = body ? 'POST' : 'GET') => {
    const res = await fetch('http://gitea:3000/api/v1' + path, {
      method,
      headers: {
        Authorization:
          'Basic ' +
          Buffer.from('pilotlab:' + process.env.LAB_GITEA).toString('base64'),
        'Content-Type': 'application/json',
      },
      body: JSON.stringify(body),
      redirect: 'error',
      signal: AbortSignal.timeout(10000),
    })
    if (res.status === 404 && method === 'GET') return null
    if (!res.ok) throw Error(method + ' ' + path + ' HTTP ' + res.status)
    return res.status === 204 ? null : res.json()
  }
  const repo = '/repos/pilotlab/studio'
  if (!(await git(repo)))
    await git('/user/repos', {
      name: 'studio',
      private: false,
      auto_init: true,
      default_branch: 'main',
    })
  const url = 'http://server:8090/api/lab/gitea/push'
  const hook = (await git(repo + '/hooks')).find((h) => h.config.url === url)
  const config = {
    type: 'gitea',
    active: true,
    events: ['push'],
    config: { url, content_type: 'json', secret: process.env.LAB_HOOK },
  }
  if (!hook) await git(repo + '/hooks', config)
  if (!(await api('/lab/gitea')).sha) {
    const file = repo + '/contents/pilot-lab.txt'
    assert(
      !(await git(file)),
      'File di prova già presente. Verificare il webhook prima di riprovare.',
    )
    const result = await git(
      file,
      {
        branch: 'main',
        message: 'Verifica collegamento Pilot',
        content: Buffer.from('Pilot lab ' + new Date().toISOString()).toString(
          'base64',
        ),
      },
      'POST',
    )
    await ready(async () =>
      assert.equal((await api('/lab/gitea')).sha, result.commit.sha),
    )
  }
  // Migrate only the exact original B12 lab template.
  const previous = await git(repo + '/contents/.pilot/pilot.yml')
  const stack = await git(repo + '/contents/.pilot/compose.yml')
  const declarations = {
    'pilot.yml': `version: 1
name: studio
deploy:
  host: pilot-lab-agent
  stack: studio
  compose: compose.yml
  triggers:
    - {event: build.success, workflow: build, branch: main}
secrets:
  API_KEY: secret://studio/api-key
`,
    'compose.yml': `services:
  studio:
    image: registry:5000/pilotlab/studio
    environment:
      API_KEY: \${API_KEY}
`,
  }
  const original = (file, text) =>
    file && Buffer.from(file.content, 'base64').toString() === text
  if (
    ((!previous && !stack) ||
      (original(previous, declarations['pilot.yml']) &&
        original(stack, declarations['compose.yml']))) &&
    !(await git(repo + '/contents/.pilot/proxy.yml')) &&
    !(await git(repo + '/contents/.pilot/monitoring.yml'))
  ) {
    declarations['pilot.yml'] =
      declarations['pilot.yml'].replace(
        '  triggers:',
        `  healthcheck: {url: https://release.pilot.test/api/health, timeout: 60s, retries: 5}
  rollback: {enabled: true, on_failure: true}
  triggers:`,
      ) + 'resources: {proxy: proxy.yml, monitoring: monitoring.yml}\n'
    declarations['compose.yml'] += '    ports: ["9000:9000"]\n'
    declarations['proxy.yml'] = `hosts:
  - domain: release.pilot.test
    provider: npm
    ssl: automatic
    routes: [{path: /, service: studio, port: 9000}]
`
    declarations['monitoring.yml'] =
      'url: https://release.pilot.test/api/health\ninterval: 60s\n'
    const old = { 'pilot.yml': previous, 'compose.yml': stack }
    const result = await git(repo + '/contents', {
      branch: 'main',
      message: 'Distribuisce Studio con proxy, monitoraggio e rollback',
      files: Object.entries(declarations).map(([name, text]) => ({
        operation: old[name] ? 'update' : 'create',
        sha: old[name]?.sha,
        path: '.pilot/' + name,
        content: Buffer.from(text).toString('base64'),
      })),
    })
    await ready(async () => {
      const [project] = await api('/lab/projects')
      assert.equal(project?.sha, result.commit.sha)
      assert.equal(project.issue, '')
    })
  }
  const releaseDomain = 'release.pilot.test'
  let release = (await api('/services')).find((s) => s.domain === releaseDomain)
  if (!release) {
    await api('/services', {
      name: 'Studio Release',
      domain: releaseDomain,
      upstream: 'http://runtime:9000',
      tls: true,
      websocket: false,
    })
    release = (await api('/services')).find((s) => s.domain === releaseDomain)
  }
  let service = (await api('/services')).find(
    (s) => s.domain === 'gitea.pilot.test',
  )
  if (!service) {
    await api('/services', {
      name: 'Gitea',
      domain: 'gitea.pilot.test',
      upstream: 'http://gitea:3000',
      tls: true,
      websocket: false,
    })
    service = (await api('/services')).find(
      (s) => s.domain === 'gitea.pilot.test',
    )
  }
  for (const kind of [
    'routes',
    'certs',
    'records',
    'locations',
    'redirects',
    'streams',
  ]) {
    for (const r of await api('/resources/' + kind)) {
      const deployment =
        (r.domain || r.name) === releaseDomain &&
        ['routes', 'certs', 'records'].includes(kind)
      const managed =
        deployment ||
        (r.domain || r.name) === 'gitea.pilot.test' ||
        (kind === 'streams' && r.upstream === 'gitea:2222')
      const fixture =
        (kind === 'locations' && r.domain === 'studio.pilot.test') ||
        (kind === 'redirects' && r.domain === 'www.pilot.test') ||
        (kind === 'streams' && r.upstream.startsWith('studio:'))
      if (r.type === 'external' && (managed || fixture))
        await api(
          '/resources/' + kind + '/binding',
          {
            key: r.key,
            revision: r.revision,
            type: managed ? 'managed' : 'static',
            service_id: deployment ? release.id : managed ? service.id : 0,
          },
          'PUT',
        )
    }
  }
  const checks = await api('/lab/gitea')
  assert(checks.https, 'Gitea HTTPS non raggiungibile tramite NPM')
  assert(checks.ssh, 'Gitea SSH non raggiungibile tramite NPM')
  console.log('Gitea · API e webhook push verificati · pilotlab/studio')
  console.log(
    `Pilot lab · ${dns.length} record DNS, ${routes.length} proxy, ${certs.length} certificati`,
  )
  console.log(
    'Cloudflare (pilot.test) e Nginx Proxy Manager configurati e verificati',
  )
} finally {
  await api('/logout', {})
}
