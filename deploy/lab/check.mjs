// Run explicitly against the local lab. Only exercise aligned, static fixtures.
import assert from 'node:assert/strict'
let token
async function api(path, body, method = body ? 'POST' : 'GET', expected = 200) {
  const response = await fetch('http://127.0.0.1:8190/api/' + path, {
    method,
    headers: {
      Authorization: 'Bearer ' + token,
      'Content-Type': 'application/json',
    },
    redirect: 'error',
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(60000),
  })
  if (response.status === 204 && path === 'logout') return
  const data = await response.json()
  assert.equal(
    response.status,
    expected,
    path + ' · ' + (data.message || response.status),
  )
  return data
}

async function exercise(kind, match, changes, rollback = false) {
  const original = (await api('resources/' + kind)).find(match)
  assert.equal(original?.type, 'static')
  const key = original.key
  async function read() {
    const report = (await api('reconcile')).find((p) => p.kind === 'npm')
    assert(report.ready)
    const row = report.items.find(
      (r) => r.kind === kind && r.desired.key === key,
    )
    return { revision: report.revision, kind, key, previous: row.desired }
  }
  async function plan() {
    const { revision } = await read()
    return api('reconcile/plan', { kind, key, revision })
  }
  assert.equal((await plan()).writes, 0)
  async function change(values, fail = false) {
    await api(
      'reconcile/static',
      { ...(await read()), value: original.upstream, ...values },
      'PUT',
    )
    const p = await plan()
    if (p.writes === 0) return false
    const result = await api(
      'reconcile/confirm',
      { id: p.id },
      'POST',
      fail ? 502 : 200,
    )
    if (fail) assert.match(result.message, /ripristinata/)
    else assert.equal(result.status, 'verified')
    return true
  }
  try {
    assert(await change(changes, rollback))
    if (!rollback) assert.equal((await plan()).writes, 0)
  } finally {
    await change({
      code: original.code,
      preserve: original.preserve,
      listen: original.listen,
    })
    assert.equal((await plan()).writes, 0)
  }
  console.log('OK', kind, key, rollback ? 'ripristino' : 'convergenza')
}

token = (
  await api('login', { username: 'admin', password: process.env.LAB_ADMIN })
).token
try {
  await api('providers/npm/sync', {})
  const git = await api('lab/gitea')
  assert(git.https && git.ssh && git.sha)
  await api('lab/gitea/push', {}, 'POST', 403)
  const path = (r) =>
    r.domain === 'studio.pilot.test' &&
    r.path === '/api/' &&
    r.upstream === 'http://studio:9000'
  await exercise('locations', path, { value: 'http://studio:9001' })
  await exercise(
    'redirects',
    (r) => r.domain === 'www.pilot.test' && r.code === 302,
    { code: 307, preserve: true },
  )
  await exercise(
    'streams',
    (r) => r.protocol === 'udp' && r.upstream === 'studio:9000',
    { value: 'studio:9001' },
  )
  await exercise('locations', path, { value: 'http://studio:9999' }, true)
} finally {
  await api('logout', {})
}
