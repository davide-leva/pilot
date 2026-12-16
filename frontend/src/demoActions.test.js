import test from 'node:test'
import assert from 'node:assert/strict'
globalThis.__DEMO__ = true
const { overview, reconcile, containerAction, setMaintenance } =
  await import('./api.js')
const { audit } = await import('./operations.js')
test('Demo changes persist and do not send provider requests or modify external resources', async (t) => {
  const store = new Map()
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: { setItem: (k, v) => store.set(k, v), getItem: (k) => store.get(k) ?? null },
  })
  const fetch = t.mock.method(globalThis, 'fetch', () => {
    throw Error('Network access')
  })
  const snapshot = async () => (await overview('dashboard')).data
  const before = await snapshot()
  const external = (data) =>
    ['records', 'routes', 'certs'].flatMap((k) =>
      data[k].filter((r) => r.type === 'external'),
    )
  await containerAction(
    before.docker[0],
    before.docker[0].containers[0],
    'stop',
  )
  const stopped = await snapshot()
  assert.equal(stopped.services[0].status.code, 'down')
  const original = external(stopped)
  await reconcile()
  const after = await snapshot()
  assert.deepEqual(external(after), original)
  assert.equal(
    audit(after).filter((r) => r.service && r.state !== 'ok').length,
    0,
  )
  await setMaintenance(after.services[0], true)
  assert.equal((await snapshot()).services[0].status.code, 'maintenance')
  assert.equal(fetch.mock.callCount(), 0)
})
