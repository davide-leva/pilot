import test from 'node:test'
import assert from 'node:assert/strict'
import { connectConsole } from './terminal.ts'
test('An invalid host cannot open a terminal socket', () => {
  Object.defineProperty(globalThis, 'window', {
    configurable: true,
    value: { isSecureContext: true },
  })
  try {
    let state
    const close = connectConsole(
      {
        cols: 80,
        rows: 24,
        options: {},
        write() {},
        writeln() {},
        onData: () => ({ dispose() {} }),
        onResize: () => ({ dispose() {} }),
      },
      'invalid',
      (next) => {
        state = next
      },
    )
    assert.equal(state, 'error')
    close()
  } finally {
    delete globalThis.window
  }
})
