import { test } from 'node:test'
import assert from 'node:assert/strict'
import { configure } from './subnets.ts'
import { availability, observe, day } from './monitor.ts'
test('Network settings reject invalid gateway and DNS servers', () => {
  for (const args of [
    { gateway: '10.1.1.0' },
    { gateway: '10.2.1.1' },
    { dns: 'foo' },
  ])
    assert.throws(() =>
      configure({ cidr: '10.1.1.0/24', ips: {} }, new URLSearchParams(args)),
    )
})
test('Availability ignores missing readings, maintenance and gaps', () => {
  let data = {}
  for (const [i, code] of [
    'up',
    'up',
    'maintenance',
    'unknown',
    'down',
  ].entries())
    data = observe(data, [{ id: 2, status: { code } }], i * 30000)
  assert.equal(availability(data[2], 0, 130000), 200 / 3)
  assert.equal(availability(data[2], 50000, 110000), null)
  assert.equal(availability(data[2], 200000, day), null)
})
import { blank, condition, loadRules, sources, matches } from './rules.ts'
test('Existing rules keep thresholds, channel, severity and enabled state', () => {
  const [rule] = loadRules([
    {
      key: 'disk',
      limit: 77,
      channel: 'Email',
      severity: 'Alta',
      enabled: false,
    },
  ])
  assert.equal(rule.conditions[0].value, 77)
  assert.equal(rule.channel, 'Email')
  assert.equal(rule.enabled, false)
  assert.equal(rule.severity, 'Alta')
  assert.deepEqual(loadRules([rule]), [rule])
  assert.deepEqual(loadRules([]), [])
})
test('Conditions apply to the same host, support any/all and target one host', () => {
  const resources = sources(
    {
      docker: [
        {
          id: 1,
          stats: {
            reachable: true,
            cpu_usage: 91,
            ram_usage: 20,
            ram_total: 100,
          },
        },
        {
          id: 2,
          stats: {
            reachable: true,
            cpu_usage: 40,
            ram_usage: 99,
            ram_total: 100,
          },
        },
      ],
    },
    0,
    {},
  )
  const rule = {
    ...blank(),
    group: 'host',
    conditions: [condition('host', 'cpu'), condition('host', 'memory')],
  }
  assert.equal(matches(rule, resources).length, 0)
  assert.equal(matches({ ...rule, join: 'any' }, resources).length, 2)
  assert.deepEqual(
    matches({ ...rule, join: 'any', target: '2' }, resources).map((r) => r.id),
    ['2'],
  )
})
test('Maintenance, stale image data and missing measurements do not raise alarms', () => {
  const resources = sources(
    {
      services: [{ id: 1, maintenance: true, status: { code: 'down' } }],
      docker: [
        {
          id: 1,
          stats: { reachable: true },
          containers: [
            { id: 'one', image_update: { available: true, stale: true } },
          ],
        },
      ],
    },
    0,
    {},
  )
  for (const rule of loadRules([
    { key: 'service' },
    { key: 'disk' },
    { key: 'image' },
  ]))
    assert.equal(matches(rule, resources).length, 0)
})
test('Offline duration and certificate thresholds include the boundary', () => {
  const now = Date.now()
  const resources = sources(
    {
      docker: [{ id: 1, stats: { reachable: false } }],
      certs: [
        { domain: 'test', expires_at: new Date(now + day * 15).toISOString() },
      ],
    },
    now,
    { 1: now - 120000 },
  )
  for (const rule of loadRules([{ key: 'host' }, { key: 'expiry' }]))
    assert.equal(matches(rule, resources).length, 1)
})
