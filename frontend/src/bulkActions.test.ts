import test from 'node:test'
import assert from 'node:assert/strict'
import { queueUpdates, updateTargets } from './agentUpdates.ts'
import { applicableChanges, applyBatch } from './reconciliation.ts'

test('agent updates pin the reviewed repository and continue after a host goes offline', async () => {
  const agent = {
    online: true, agent_upstream: 'https://github.com/example/pilot',
    capabilities: ['agent.manual-update.v1'], agent_id: 'a', hostname: 'alpha',
  }
  const selection = updateTargets([
    agent, agent, { ...agent, agent_id: 'b', online: false },
    { ...agent, agent_id: 'c', capabilities: [] },
    { ...agent, agent_id: 'd', update_status: 'checking' },
    { ...agent, agent_id: 'e', update_status: 'queued' },
    { ...agent, agent_id: 'f', agent_upstream: '' },
    { ...agent, agent_id: 'g', update_status: 'expired' },
    { ...agent, agent_id: undefined },
  ])
  const repo = agent.agent_upstream
  agent.agent_upstream = 'different'
  const sent = []
  const result = await queueUpdates(selection, async (id, upstream) => {
    sent.push([id, upstream])
    if (id === 'a') throw Error('offline')
  })
  assert.deepEqual(sent, [['a', repo], ['g', repo]])
  assert.deepEqual(result, { queued: 1, failed: ['alpha · offline'] })
})

const record = { kind: 'records', status: 'changed', desired: { key: 'one' } }
const managed = { ...record, service: 'Studio', service_id: 7 }
const report = {
  kind: 'cloudflare', revision: 'r1', writable: true, ready: true, service_writable: true,
  items: [record, managed, ...['aligned', 'unknown', 'conflict', 'missing'].map(status => ({ ...record, status }))],
}

test('global reconciliation includes writable service resources on all ready providers', () => {
  const reports = [
    report, { ...report, kind: 'technitium', items: [managed] },
    { ...report, kind: 'npm', items: [{ ...managed, kind: 'routes' }] },
    { ...report, ready: false }, { ...report, writable: false },
    { ...report, service_writable: false, items: [managed] },
  ]
  assert.deepEqual(applicableChanges(reports, true).map(c => [c.provider, c.row.service_id]),
    [['cloudflare', undefined], ['cloudflare', 7], ['technitium', 7], ['npm', 7]])
  assert.deepEqual(applicableChanges(reports, false).map(c => c.row), [record])
})

test('confirmation rechecks each revision, service ID and provider and stops on drift', async () => {
  const plan = { provider: 'cloudflare', expires_at: new Date(Date.now() + 60000).toISOString(), writes: 1, comparison: record }
  const plans = [plan, { ...plan, comparison: managed }, plan, plan]
  const calls = []
  let count = 0
  await assert.rejects(applyBatch(plans,
    async () => [{ ...report, revision: 'rev' + count }],
    async (kind, key, revision, id) => {
      calls.push([kind, key, revision, id])
      return { ...plans[count], id: count, provider: count === 2 ? 'technitium' : 'cloudflare' }
    },
    async (token, id) => calls.push([token, id]),
    () => count++, { changed: 'drift' }), /drift/)
  assert.deepEqual(calls, [
    ['records', 'one', 'rev0', undefined], [0, undefined],
    ['records', 'one', 'rev1', 7], [1, 7],
    ['records', 'one', 'rev2', undefined],
  ])
})
