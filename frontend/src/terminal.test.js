import test from 'node:test'
import assert from 'node:assert/strict'
import { connectConsole } from './terminal.js'
test('An invalid host cannot open a terminal socket', () => {
  globalThis.window = { isSecureContext: true }
  try {
    let state
    const close = connectConsole({}, 'invalid', (next) => {
      state = next
    })
    assert.equal(state, 'error')
    close()
  } finally {
    delete globalThis.window
  }
})
