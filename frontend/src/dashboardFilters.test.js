import test from 'node:test'
import assert from 'node:assert/strict'
import { cardOptions, cardRows, dashboardSources } from './dashboardFilters.js'

test('each card selects its own hosts and history uses network node IDs', () => {
  const docker = [1, 2].map((id) => ({
    id,
    hostNodeId: id + 10,
    stats: { reachable: true },
  }))
  const sources = dashboardSources({ docker }, {})
  const settings = { cpu: [2], memory: [1], cpuHistory: [11] }
  assert.deepEqual(cardRows('cpu', sources, settings), [docker[1]])
  assert.deepEqual(cardRows('memory', sources, settings), [docker[0]])
  assert.deepEqual(cardRows('cpuHistory', sources, settings), [docker[0]])
  assert.deepEqual(cardRows('hostStatus', sources, settings), docker)
})

test('only an unrestricted selection includes new agents automatically', () => {
  const agents = ['a', 'b'].map((id) => ({ id, hostname: 'same' }))
  const sources = { agents }
  assert.equal(cardOptions('agents', sources).items.length, 2)
  assert.deepEqual(cardRows('agents', sources, {}), agents)
  assert.deepEqual(cardRows('agents', sources, { agents: ['a'] }), [agents[0]])
  for (const ids of [[], ['removed']])
    assert.deepEqual(cardRows('agents', sources, { agents: ids }), [])
})

test('options identify resources, activity sources and router devices', () => {
  const sources = dashboardSources(
    {
      activities: [{ source: 'operation' }, { source: 'secret' }],
      providers: [{ kind: 'npm' }, { kind: 'cloudflare' }],
      records: [
        { key: 'A', domain: 'same' },
        { key: 'AAAA', domain: 'same' },
      ],
      certs: [{ key: 'abc' }, { key: 'def' }],
    },
    {
      router: {
        snapshot: {
          data: {
            network: {
              devices: [{ mac: 'Aa-BB-CC-00-11-22' }, { ip: '192.0.2.1' }],
            },
          },
        },
      },
    },
  )
  for (const [id, key, rows] of [
    ['activity', 'operation', sources.activities],
    ['providers', 'npm', sources.providers],
    ['dns', 'A', sources.records],
    ['expiry', 'abc', sources.certs],
    ['router', 'aabbcc001122', sources.devices],
  ]) {
    assert.ok(cardOptions(id, sources).items.some((item) => item.id === key))
    assert.deepEqual(cardRows(id, sources, { [id]: [key] }), [rows[0]])
  }
})
