import test from 'node:test'
import assert from 'node:assert/strict'
const { list, login, change, inspectContainer } = await import('./api.ts')
test('Use the session token and the Pilot ID, never the Cloudflare ID', async (t) => {
  const store = new Map([['pilot.files.workspace', 'old']])
  Object.defineProperty(globalThis, 'sessionStorage', {
    configurable: true,
    value: {
      removeItem: (k) => store.delete(k),
      setItem: (k, v) => store.set(k, v),
      getItem: (k) => store.get(k),
    },
  })
  const record = {
    name: 'nas.example.org',
    record_type: 'A',
    value: '192.0.2.1',
    ttl: 300,
  }
  const requests = []
  t.mock.method(globalThis, 'fetch', async (path, options) => {
    requests.push([options.method, path])
    if (path === '/api/login') return Response.json({ token: 'test-token' })
    assert.equal(options.headers.Authorization, 'Bearer test-token')
    if (options.method === 'DELETE') return new Response(null, { status: 204 })
    if (path === '/api/records')
      return Response.json([
        { ...record, provider_id: 'cf-id', type: 'static' },
      ])
    return Response.json([{ ...record, id: 8, enabled: true }])
  })
  await login({ username: 'test', password: 'test' })
  assert.equal(store.has('pilot.files.workspace'), false)
  const [row] = await list('records')
  await change('records', null, record)
  await change('records', row, { ...record, enabled: false })
  await change('records', row, null)
  await assert.rejects(change('records', { ...row, type: 'external' }, null))
  assert.deepEqual(requests, [
    ['POST', '/api/login'],
    ['GET', '/api/records'],
    ['GET', '/api/static-records'],
    ['POST', '/api/static-records'],
    ['PUT', '/api/static-records/8'],
    ['DELETE', '/api/static-records/8'],
  ])
})

test('Inspect keeps display fields and excludes sensitive Docker configuration', async (t) => {
  Object.defineProperty(globalThis, 'sessionStorage', {
    configurable: true,
    value: { getItem: () => null },
  })
  const raw = {
    Id: 'abc123',
    Config: {
      Image: 'app:stable',
      Env: ['TOKEN=private-value'],
      Cmd: ['private-value'],
      Labels: { token: 'private-value' },
    },
    State: {
      Status: 'running',
      Health: { Status: 'healthy', Log: [{ Output: 'private-value' }] },
    },
    Mounts: [{ Type: 'volume', Name: 'data', Destination: '/data', RW: false }],
    NetworkSettings: { Networks: { lan: { IPAddress: '10.0.5.20' } } },
  }
  t.mock.method(globalThis, 'fetch', async (path, options) => {
    assert.equal(path, '/api/docker-envs/3/containers/abc')
    assert.equal(options.method, 'GET')
    return Response.json(raw)
  })
  const read = () => inspectContainer({ id: 3 }, { id: 'abc' })
  const result = await read()
  assert.equal(result.image, 'app:stable')
  assert.equal(result.health, 'healthy')
  assert.equal(result.mounts[0].writable, false)
  assert.equal(result.networks[0].ip, '10.0.5.20')
  assert.ok(!JSON.stringify(result).includes('private-value'))
  raw.Id = 'other'
  await assert.rejects(read, /container has changed/)
})

test('Pilot mutations use the selected environment, explicit actions and the global queue', async (t) => {
  Object.defineProperty(globalThis, 'sessionStorage', {
    configurable: true,
    value: { getItem: () => null },
  })
  const { containerAction, reconcile, setMaintenance } = await import(
    './api.ts'
  )
  const requests = []
  t.mock.method(globalThis, 'fetch', async (path, options) => {
    requests.push([path, options.method, JSON.parse(options.body)])
    return Response.json({ status: 'queued', id: 'abc', maintenance: true })
  })
  await containerAction({ id: 42 }, { id: 'abc' }, 'restart')
  await assert.rejects(containerAction({ id: 42 }, { id: 'abc' }, 'delete'))
  await setMaintenance({ id: 4 }, true)
  await reconcile()
  assert.deepEqual(requests, [
    ['/api/docker-envs/42/containers/abc/restart', 'POST', {}],
    ['/api/services/4/maintenance', 'PATCH', { enabled: true }],
    ['/api/reconcile', 'POST', {}],
  ])
})

test('Chat sends the selected language independently of the prompt', async (t) => {
  Object.defineProperty(globalThis, 'sessionStorage', {
    configurable: true,
    value: { getItem: () => 'test-token' },
  })
  const { sendChat } = await import('./api.ts')
  t.mock.method(globalThis, 'fetch', async (path, options) => {
    assert.equal(path, '/api/assistant/messages')
    assert.equal(options.headers['X-Pilot-Language'], 'en')
    assert.equal(JSON.parse(options.body).message, 'Stato host')
    return Response.json({ task_id: 'task' })
  })
  const task = await sendChat('Stato host', 'existing', 'observer', 'view')
  assert.equal(task.task_id, 'task')
})
