import test from 'node:test'
import assert from 'node:assert/strict'
import { sensitive } from './assistant.ts'
test('Credential-like messages are blocked before sending to the server', () => {
  assert.ok(sensitive('token=foo'))
  assert.ok(sensitive('http://me:password@host/'))
  assert.ok(!sensitive('Verifica lo stato del servizio'))
})
